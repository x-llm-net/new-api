package service

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupChannelSelectAutoGroupsTest(t *testing.T) *gorm.DB {
	t.Helper()

	originalDB := model.DB
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	originalRetryTimes := common.RetryTimes
	originalAutoGroups := setting.AutoGroups2JsonString()
	originalUsableGroups := setting.UserUsableGroups2JSONString()
	originalGroupRatios := ratio_setting.GroupRatio2JSONString()
	originalMaxTokenAutoGroups := setting.GetMaxTokenAutoGroups()

	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Ability{}))
	model.DB = db
	common.MemoryCacheEnabled = true
	common.RetryTimes = 0

	require.NoError(t, setting.UpdateAutoGroupsByJsonString(`[]`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default","vip":"VIP"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"vip":2}`))
	require.NoError(t, setting.UpdateMaxTokenAutoGroups("2"))

	t.Cleanup(func() {
		model.DB = originalDB
		common.MemoryCacheEnabled = originalMemoryCacheEnabled
		common.RetryTimes = originalRetryTimes
		require.NoError(t, setting.UpdateAutoGroupsByJsonString(originalAutoGroups))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(originalUsableGroups))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(originalGroupRatios))
		require.NoError(t, setting.UpdateMaxTokenAutoGroups(fmt.Sprintf("%d", originalMaxTokenAutoGroups)))

		if originalMemoryCacheEnabled && originalDB != nil &&
			originalDB.Migrator().HasTable(&model.Channel{}) && originalDB.Migrator().HasTable(&model.Ability{}) {
			model.InitChannelCache()
		}
		sqlDB, err := db.DB()
		if err == nil {
			require.NoError(t, sqlDB.Close())
		}
	})

	return db
}

func createChannelSelectAutoGroupsChannel(t *testing.T, db *gorm.DB, id int, group, modelName string) {
	t.Helper()
	priority := int64(0)
	weight := uint(100)
	require.NoError(t, db.Create(&model.Channel{
		Id:       id,
		Type:     constant.ChannelTypeOpenAI,
		Key:      fmt.Sprintf("key-%d", id),
		Status:   common.ChannelStatusEnabled,
		Name:     fmt.Sprintf("channel-%d", id),
		Weight:   &weight,
		Models:   modelName,
		Group:    group,
		Priority: &priority,
	}).Error)
	require.NoError(t, db.Create(&model.Ability{
		Group:     group,
		Model:     modelName,
		ChannelId: id,
		Enabled:   true,
		Priority:  &priority,
		Weight:    weight,
	}).Error)
}

func TestCacheGetRandomSatisfiedChannelUsesTokenAutoGroupsWhenGlobalAutoIsEmpty(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	const modelName = "auto-groups-runtime-model"
	createChannelSelectAutoGroupsChannel(t, db, 2101, "vip", modelName)
	createChannelSelectAutoGroupsChannel(t, db, 2102, "default", modelName)
	model.InitChannelCache()

	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	common.SetContextKey(ctx, constant.ContextKeyUserGroup, "default")
	common.SetContextKey(ctx, constant.ContextKeyTokenAutoGroups, []string{"vip", "default"})
	common.SetContextKey(ctx, constant.ContextKeyTokenCrossGroupRetry, true)

	retry := 0
	param := &RetryParam{
		Ctx:         ctx,
		TokenGroup:  "auto",
		ModelName:   modelName,
		RequestPath: "/v1/chat/completions",
		Retry:       &retry,
	}

	first, selectedGroup, err := CacheGetRandomSatisfiedChannel(param)
	require.NoError(t, err)
	require.NotNil(t, first)
	assert.Equal(t, 2101, first.Id)
	assert.Equal(t, "vip", selectedGroup)
	assert.Equal(t, "vip", common.GetContextKeyString(ctx, constant.ContextKeyAutoGroup))
	assert.Empty(t, setting.GetAutoGroups(), "the selection must not depend on the global Auto list")

	param.IncreaseRetry()
	second, selectedGroup, err := CacheGetRandomSatisfiedChannel(param)
	require.NoError(t, err)
	require.NotNil(t, second)
	assert.Equal(t, 2102, second.Id)
	assert.Equal(t, "default", selectedGroup)
	assert.Equal(t, "default", common.GetContextKeyString(ctx, constant.ContextKeyAutoGroup))
}

func TestRetryExclusionsAcrossAutoGroups(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	const modelName = "auto-group-retry"
	common.RetryTimes = 2
	createChannelSelectAutoGroupsChannel(t, db, 1, "vip", modelName)
	require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", 1).Update("group", "vip,default").Error)
	require.NoError(t, db.Create(&model.Ability{Group: "default", Model: modelName, ChannelId: 1, Enabled: true, Weight: 100}).Error)
	createChannelSelectAutoGroupsChannel(t, db, 2, "default", modelName)
	model.InitChannelCache()

	t.Run("affinity in a later group does not skip earlier groups when crossing is allowed", func(t *testing.T) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
		common.SetContextKey(c, constant.ContextKeyTokenAutoGroups, []string{"default", "vip"})
		common.SetContextKey(c, constant.ContextKeyTokenCrossGroupRetry, true)
		common.SetContextKey(c, constant.ContextKeyAutoGroup, "vip")
		p := &RetryParam{Ctx: c, TokenGroup: "auto", ModelName: modelName}
		require.Equal(t, "retry", p.PlanRetry(1, PolicyDecision{Action: "retry"}).Action)
		p.IncreaseRetry()
		next, group, err := CacheGetRandomSatisfiedChannel(p)
		require.NoError(t, err)
		require.NotNil(t, next)
		assert.Equal(t, "default", group)
		assert.Equal(t, 2, next.Id)
	})

	for _, cross := range []bool{false, true} {
		t.Run(fmt.Sprintf("cross=%t", cross), func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
			common.SetContextKey(c, constant.ContextKeyTokenAutoGroups, []string{"vip", "default"})
			common.SetContextKey(c, constant.ContextKeyTokenCrossGroupRetry, cross)
			p := &RetryParam{Ctx: c, TokenGroup: "auto", ModelName: modelName}
			first, group, err := CacheGetRandomSatisfiedChannel(p)
			require.NoError(t, err)
			require.NotNil(t, first)
			require.Equal(t, "vip", group)
			require.Equal(t, 1, first.Id)
			retry := PolicyDecision{Action: "retry", Reason: "retry_status_matched", Source: "global"}
			decision := p.PlanRetry(first.Id, retry)
			assert.Equal(t, "vip", common.GetContextKeyString(c, constant.ContextKeyAutoGroup), "failure log belongs to the original group")
			if !cross {
				assert.Equal(t, "stop", decision.Action)
				assert.Equal(t, "no_untried_channel", decision.Reason)
				return
			}
			require.Equal(t, retry, decision)
			p.IncreaseRetry()
			next, group, err := CacheGetRandomSatisfiedChannel(p)
			require.NoError(t, err)
			require.NotNil(t, next)
			assert.Equal(t, "default", group)
			assert.Equal(t, 0, p.GetRetry())
			assert.Equal(t, 2, next.Id)
			assert.Equal(t, "no_untried_channel", p.PlanRetry(next.Id, retry).Reason)
		})
	}
}

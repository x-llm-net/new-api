package controller

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestImageStudioProtocolsApplyAfterSaving(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "options.db")), &gorm.Config{})
	require.NoError(t, err)
	connection, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close() })
	require.NoError(t, db.AutoMigrate(&model.Option{}))
	previousDB, previousOptions := model.DB, common.OptionMap
	model.DB = db
	common.OptionMap = make(map[string]string)
	t.Cleanup(func() {
		model.DB = previousDB
		common.OptionMap = previousOptions
	})

	readProtocols := func() map[string]string {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/user/image_studio_protocols", nil)
		GetImageStudioProtocols(ctx)
		var response struct {
			Success bool              `json:"success"`
			Data    map[string]string `json:"data"`
		}
		require.Equal(t, http.StatusOK, recorder.Code)
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
		require.True(t, response.Success)
		return response.Data
	}

	require.Equal(t, "chat", readProtocols()["nano-banana"])
	key := system_setting.ImageStudioProtocolsOption
	require.NoError(t, model.UpdateOption(key, "custom-image=chat"))
	require.Equal(t, map[string]string{"custom-image": "chat"}, readProtocols())
	require.Error(t, model.UpdateOption(key, "custom-image=unsupported"))
	require.Equal(t, map[string]string{"custom-image": "chat"}, readProtocols())
	var persisted model.Option
	require.NoError(t, db.First(&persisted, "key = ?", key).Error)
	require.Equal(t, "custom-image=chat", persisted.Value)
	require.NoError(t, model.UpdateOption(key, ""))
	require.Empty(t, readProtocols())
}

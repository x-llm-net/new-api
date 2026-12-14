package service

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func contentFilterFixture() setting.ContentFilterConfig {
	return setting.ContentFilterConfig{
		Enabled: true, Mode: "block", ChannelIDs: []int{87}, ModelFamilies: []string{"gpt", "claude"},
		Rules: []setting.ContentFilterRule{{ID: "fixture", Text: "blocked-phrase", Enabled: true, Mode: "substring"}},
	}
}

func publishContentFilter(t *testing.T, cfg setting.ContentFilterConfig) {
	t.Helper()
	previous := setting.CurrentContentFilter()
	t.Cleanup(func() {
		restore := setting.ContentFilterConfig{Mode: "block"}
		if previous != nil {
			restore = previous.Config
		}
		data, err := common.Marshal(restore)
		require.NoError(t, err)
		require.NoError(t, setting.ApplyContentFilter(string(data)))
	})
	data, err := common.Marshal(cfg)
	require.NoError(t, err)
	require.NoError(t, setting.ApplyContentFilter(string(data)))
}

func TestContentFilterScopesAndProtocols(t *testing.T) {
	publishContentFilter(t, contentFilterFixture())
	for _, tc := range []struct {
		name    string
		channel int
		model   string
		mapping string
		request dto.Request
		blocked bool
	}{
		{"chat system text", 87, "gpt-6", "", &dto.GeneralOpenAIRequest{Messages: []dto.Message{{Role: "system", Content: "BLOCKED-PHRASE"}}}, true},
		{"excluded channel", 88, "gpt-6", "", &dto.GeneralOpenAIRequest{Messages: []dto.Message{{Content: "blocked-phrase"}}}, false},
		{"gemini over openai stays excluded", 87, "gemini-3.7-flash", "", &dto.GeneralOpenAIRequest{Messages: []dto.Message{{Content: "blocked-phrase"}}}, false},
		{"mapped alias", 87, "public-alias", `{"public-alias":"second-alias","second-alias":"claude-opus-5"}`, &dto.ClaudeRequest{System: "blocked-phrase"}, true},
		{"claude system", 87, "claude-opus-5", "", &dto.ClaudeRequest{System: []any{map[string]any{"type": "text", "text": "blocked-phrase"}}}, true},
		{"claude tool result", 87, "claude-opus-5", "", &dto.ClaudeRequest{Messages: []dto.ClaudeMessage{{Content: []any{map[string]any{"type": "tool_result", "content": []any{map[string]any{"type": "text", "text": "blocked-phrase"}}}}}}}, true},
		{"responses decoded instructions", 87, "gpt-6", "", &dto.OpenAIResponsesRequest{Instructions: []byte(`"blocked\u002dphrase"`)}, true},
		{"responses tool output", 87, "gpt-6", "", &dto.OpenAIResponsesRequest{Input: []byte(`[{"type":"function_call_output","output":"blocked-phrase"}]`)}, true},
		{"compaction text decoded", 87, "gpt-6", "", &dto.OpenAIResponsesCompactionRequest{Input: []byte(`"blocked\u002dphrase"`)}, true},
		{"compaction image skipped", 87, "gpt-6", "", &dto.OpenAIResponsesCompactionRequest{Input: []byte(`[{"type":"input_image","image_url":"data:image/png;base64,blocked-phrase"}]`)}, false},
		{"responses numeric schema is safe", 87, "gpt-6", "", &dto.OpenAIResponsesRequest{Tools: []byte(`[{"type":"function","parameters":{"type":"object","properties":{"a":{"type":"number","minimum":1}}}}]`)}, false},
		{"chat image payload skipped", 87, "gpt-6", "", &dto.GeneralOpenAIRequest{Messages: []dto.Message{{Content: []any{map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64,blocked-phrase"}}}}}}, false},
		{"claude signatures skipped", 87, "claude-opus-5", "", &dto.ClaudeRequest{Messages: []dto.ClaudeMessage{{Content: []any{map[string]any{"type": "thinking", "thinking": "normal", "signature": "blocked-phrase"}}}}}, false},
		{"image prompt", 87, "gpt-image-2", "", &dto.ImageRequest{Prompt: "blocked-phrase"}, true},
		{"openai reasoning family", 87, "o3", "", &dto.OpenAIResponsesRequest{Input: []byte(`"blocked-phrase"`)}, true},
		{"audio instructions", 87, "gpt-audio", "", &dto.AudioRequest{Instructions: "blocked-phrase"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Set("channel_id", tc.channel)
			c.Set("model_mapping", tc.mapping)
			check := NewContentFilterCheck()
			err := check.Check(c, tc.request, tc.model)
			if !tc.blocked {
				require.Nil(t, err)
				return
			}
			require.NotNil(t, err)
			assert.Equal(t, 403, err.StatusCode)
			assert.Equal(t, ContentFilterBlocked, err.GetErrorCode())
			assert.False(t, ShouldRetryRelayError(c, err, 2))
			assert.NotContains(t, err.Error(), "blocked-phrase")
		})
	}
}

func TestContentFilterRetrySelectionAndHotReload(t *testing.T) {
	cfg := contentFilterFixture()
	publishContentFilter(t, cfg)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	request := &dto.GeneralOpenAIRequest{Messages: []dto.Message{{Content: "blocked-phrase"}}}
	check := NewContentFilterCheck()
	c.Set("channel_id", 88)
	require.Nil(t, check.Check(c, request, "gpt-6"))
	assert.False(t, check.scanned, "excluded channels must not extract text")
	c.Set("channel_id", 87)
	require.NotNil(t, check.Check(c, request, "gpt-6"))
	assert.True(t, check.scanned)
	cfg.Enabled = false
	data, err := common.Marshal(cfg)
	require.NoError(t, err)
	require.NoError(t, setting.ApplyContentFilter(string(data)))
	assert.Nil(t, NewContentFilterCheck(), "new requests see the updated disabled policy")
	assert.NotNil(t, check.Check(c, request, "gpt-6"), "an in-flight request retains its policy snapshot")
}

func TestContentFilterUserScope(t *testing.T) {
	request := &dto.OpenAIResponsesRequest{Input: []byte(`"blocked-phrase"`)}
	for _, tc := range []struct {
		name    string
		users   []int
		user    int
		channel int
		model   string
		blocked bool
	}{
		{"legacy all users", nil, 7, 87, "gpt-6", true},
		{"included user", []int{42}, 42, 87, "gpt-6", true},
		{"other user", []int{42}, 7, 87, "gpt-6", false},
		{"no authenticated user", []int{42}, 0, 87, "gpt-6", false},
		{"empty user list", []int{}, 42, 87, "gpt-6", false},
		{"excluded channel", []int{42}, 42, 88, "gpt-6", false},
		{"excluded model", []int{42}, 42, 87, "gemini-test", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := contentFilterFixture()
			cfg.UserIDs = tc.users
			publishContentFilter(t, cfg)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Set("id", tc.user)
			c.Set("channel_id", tc.channel)
			check := NewContentFilterCheck()
			err := check.Check(c, request, tc.model)
			if !tc.blocked {
				require.Nil(t, err)
				assert.Empty(t, RequestPolicy(c).Events())
				return
			}
			require.NotNil(t, err)
			assert.Equal(t, ContentFilterBlocked, err.GetErrorCode())
			assert.Equal(t, http.StatusForbidden, err.StatusCode)
			assert.False(t, ShouldRetryRelayError(c, err, 2))
		})
	}
}

func TestContentFilterRejectsInvalidUserIDs(t *testing.T) {
	for _, raw := range []string{
		`{"mode":"block","user_ids":[0]}`,
		`{"mode":"block","user_ids":[-1]}`,
		`{"mode":"block","user_ids":["42"]}`,
		`{"mode":"block","user_ids":[9007199254740992]}`,
	} {
		_, err := setting.ParseContentFilter(raw)
		assert.Error(t, err, raw)
	}
}

func TestContentFilterObserveDoesNotDuplicateInitialAttempt(t *testing.T) {
	cfg := contentFilterFixture()
	cfg.Mode = "observe"
	publishContentFilter(t, cfg)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("channel_id", 87)
	check := NewContentFilterCheck()
	request := &dto.ClaudeRequest{System: "blocked-phrase"}
	require.Nil(t, check.Check(c, request, "claude-opus-5"))
	require.Nil(t, check.Check(c, request, "claude-opus-5"))
	assert.Len(t, RequestPolicy(c).Events(), 1)
	assert.Equal(t, "observe", RequestPolicy(c).Events()[0].Decision.Action)
}

func TestContentFilterMatcherBoundariesAndValidation(t *testing.T) {
	cfg := contentFilterFixture()
	cfg.Rules = append(cfg.Rules,
		setting.ContentFilterRule{ID: "word", Text: "cat", Enabled: true, Mode: "word"},
		setting.ContentFilterRule{ID: "disabled", Text: "disabled-phrase", Mode: "substring"},
		setting.ContentFilterRule{ID: "unicode", Text: "测试关键词", Enabled: true, Mode: "substring"},
	)
	raw, err := common.Marshal(cfg)
	require.NoError(t, err)
	s, err := setting.ParseContentFilter(string(raw))
	require.NoError(t, err)
	assert.Equal(t, "fixture", s.Match(strings.Repeat("a", 4090)+"BLOCKED-PHRASE"))
	assert.Equal(t, "unicode", s.Match(strings.Repeat("a", 4094)+"测试关键词"))
	assert.Equal(t, "word", s.Match("A CAT sleeps."))
	assert.Empty(t, s.Match("concatenate disabled-phrase"))
	assert.Empty(t, s.Match(""))
	cfg.Rules[1].Mode = "invalid"
	raw, err = common.Marshal(cfg)
	require.NoError(t, err)
	_, err = setting.ParseContentFilter(string(raw))
	require.Error(t, err)
}

func TestContentPolicyDenialDoesNotRetryButPermissionDenialCan(t *testing.T) {
	previousDisable := common.AutomaticDisableChannelEnabled
	common.AutomaticDisableChannelEnabled = true
	t.Cleanup(func() { common.AutomaticDisableChannelEnabled = previousDisable })
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	denied := types.NewErrorWithStatusCode(errors.New("内容审计命中风险规则"), types.ErrorCodeBadResponseStatusCode, 403)
	assert.Equal(t, "content_policy_rejection", DecideRelayRetry(c, denied, 2).Reason)
	assert.False(t, ShouldDisableChannel(denied))
	permission := types.NewErrorWithStatusCode(errors.New("permission denied"), types.ErrorCodeBadResponseStatusCode, 403)
	assert.False(t, IsContentPolicyRejection(permission))
}

func BenchmarkContentFilter(b *testing.B) {
	cfg := contentFilterFixture()
	cfg.Rules = nil
	for i := range 351 {
		cfg.Rules = append(cfg.Rules, setting.ContentFilterRule{ID: fmt.Sprint(i), Text: fmt.Sprintf("blocked-rule-%03d", i), Enabled: true, Mode: "substring"})
	}
	raw, err := common.Marshal(cfg)
	require.NoError(b, err)
	s, err := setting.ParseContentFilter(string(raw))
	require.NoError(b, err)
	for _, size := range []int{100 << 10, 1 << 20, 10 << 20} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			text := strings.Repeat("normal project context and code. ", size/32)
			b.SetBytes(int64(len(text)))
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if s.Match(text) != "" {
					b.Fatal("unexpected match")
				}
			}
		})
	}
}

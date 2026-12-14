package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const ContentFilterBlocked types.ErrorCode = "content_filter_blocked"

type ContentFilterHit struct {
	Time        time.Time `json:"time"`
	RequestID   string    `json:"request_id"`
	UserID      int       `json:"user_id"`
	ChannelID   int       `json:"channel_id"`
	Model       string    `json:"model"`
	MappedModel string    `json:"mapped_model"`
	Version     string    `json:"version"`
	RuleID      string    `json:"rule_id"`
	Field       string    `json:"field"`
	Mode        string    `json:"mode"`
	ElapsedUS   int64     `json:"elapsed_us"`
}

var contentFilterHits struct {
	sync.Mutex
	items [100]ContentFilterHit
	next  int
	count int
}

var contentFilterScans atomic.Uint64
var contentFilterBlocks atomic.Uint64
var contentFilterObservations atomic.Uint64

// One check belongs to one logical request, never to a connection or API key.
type ContentFilterCheck struct {
	snapshot        *setting.ContentFilterSnapshot
	scanned         bool
	ruleID          string
	field           string
	err             error
	reportedChannel int
}

func NewContentFilterCheck() *ContentFilterCheck {
	snapshot := setting.CurrentContentFilter()
	if snapshot == nil || !snapshot.Config.Enabled {
		return nil
	}
	return &ContentFilterCheck{snapshot: snapshot}
}

func (check *ContentFilterCheck) Check(c *gin.Context, request dto.Request, modelName string) *types.NewAPIError {
	if check == nil || !check.snapshot.IncludesUser(c.GetInt("id")) || !check.snapshot.IncludesChannel(c.GetInt("channel_id")) {
		return nil
	}
	mapped := modelName
	if mapping := c.GetString("model_mapping"); mapping != "" && mapping != "{}" {
		var models map[string]string
		if err := common.UnmarshalJsonStr(mapping, &models); err != nil {
			return types.NewErrorWithStatusCode(errors.New("invalid model mapping"), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
		seen := map[string]bool{}
		for !seen[mapped] {
			seen[mapped] = true
			next := models[mapped]
			if next == "" {
				next = models[hostreasoning.BaseModelName(mapped)]
			}
			if next == "" || next == mapped {
				break
			}
			mapped = next
		}
	}
	if !check.snapshot.Applies(c.GetInt("channel_id"), modelName) && !check.snapshot.Applies(c.GetInt("channel_id"), mapped) {
		return nil
	}
	started := time.Now()
	if !check.scanned {
		check.inspect(request)
		check.scanned = true
		contentFilterScans.Add(1)
	}
	if check.err != nil {
		return types.NewErrorWithStatusCode(check.err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	if check.ruleID == "" {
		return nil
	}
	if check.snapshot.Config.Mode == "observe" && check.reportedChannel == c.GetInt("channel_id") {
		return nil
	}
	check.reportedChannel = c.GetInt("channel_id")
	hit := ContentFilterHit{Time: time.Now(), RequestID: c.GetString(common.RequestIdKey), UserID: c.GetInt("id"), ChannelID: c.GetInt("channel_id"), Model: modelName, MappedModel: mapped, Version: check.snapshot.Version, RuleID: check.ruleID, Field: check.field, Mode: check.snapshot.Config.Mode, ElapsedUS: time.Since(started).Microseconds()}
	contentFilterHits.Lock()
	contentFilterHits.items[contentFilterHits.next] = hit
	contentFilterHits.next = (contentFilterHits.next + 1) % len(contentFilterHits.items)
	contentFilterHits.count = min(contentFilterHits.count+1, len(contentFilterHits.items))
	contentFilterHits.Unlock()
	decision := PolicyDecision{Action: "observe", Reason: "content_filter_matched", Source: "local"}
	if check.snapshot.Config.Mode == "block" {
		contentFilterBlocks.Add(1)
		decision.Action = "stop"
	} else {
		contentFilterObservations.Add(1)
	}
	RequestPolicy(c).AddEvent(PolicyEvent{ChannelID: hit.ChannelID, Rule: hit.Version + ":" + hit.RuleID, ErrorCode: string(ContentFilterBlocked), ErrorSource: "local", Decision: decision, Health: "unchanged"})
	if decision.Action == "observe" {
		return nil
	}
	return types.NewErrorWithStatusCode(errors.New("内容审计命中风险规则，请修改请求内容后重试"), ContentFilterBlocked, http.StatusForbidden, types.ErrOptionWithSkipRetry())
}

func ContentFilterStatus() map[string]any {
	contentFilterHits.Lock()
	hits := make([]ContentFilterHit, 0, contentFilterHits.count)
	for i := 0; i < contentFilterHits.count; i++ {
		index := (contentFilterHits.next - 1 - i + len(contentFilterHits.items)) % len(contentFilterHits.items)
		hits = append(hits, contentFilterHits.items[index])
	}
	contentFilterHits.Unlock()
	version := ""
	if s := setting.CurrentContentFilter(); s != nil {
		version = s.Version
	}
	return map[string]any{"version": version, "scanned": contentFilterScans.Load(), "blocked": contentFilterBlocks.Load(), "observed": contentFilterObservations.Load(), "hits": hits}
}

func (check *ContentFilterCheck) text(text, field string) {
	if check.ruleID != "" || check.err != nil {
		return
	}
	if ruleID := check.snapshot.Match(text); ruleID != "" {
		check.ruleID, check.field = ruleID, field
	}
}

func opaqueContentBlock(kind string) bool {
	switch kind {
	case "image", "image_url", "input_image", "input_audio", "input_file", "file", "video_url", "redacted_thinking":
		return true
	}
	return false
}

// Walk model-visible content, excluding media payloads and protocol signatures.
// Raw JSON stays lazy so a base64 image is never decoded merely to skip it.
func (check *ContentFilterCheck) raw(value gjson.Result, field string, depth int) {
	if check.ruleID != "" || check.err != nil {
		return
	}
	if depth > 128 {
		check.err = errors.New("content nesting exceeds the inspection limit")
		return
	}
	if value.Type == gjson.String {
		check.text(value.Str, field)
		return
	}
	if !value.IsArray() && !value.IsObject() {
		return
	}
	if value.IsObject() && opaqueContentBlock(value.Get("type").String()) {
		return
	}
	value.ForEach(func(key, child gjson.Result) bool {
		name := key.String()
		switch name {
		case "signature", "thoughtSignature", "thought_signature", "encrypted_content", "cache_control", "inlineData", "inline_data", "fileData", "file_data", "image_url", "input_audio":
			return true
		}
		check.raw(child, field, depth+1)
		return check.ruleID == "" && check.err == nil
	})
}

func (check *ContentFilterCheck) value(value any, field string) {
	check.decoded(value, field, 0)
}

func (check *ContentFilterCheck) decoded(value any, field string, depth int) {
	if value == nil || check.ruleID != "" || check.err != nil {
		return
	}
	if depth > 128 {
		check.err = errors.New("content nesting exceeds the inspection limit")
		return
	}
	switch v := value.(type) {
	case json.RawMessage:
		check.raw(gjson.ParseBytes(v), field, depth)
		return
	case *dto.GeminiChatContent:
		if v != nil {
			for i := range v.Parts {
				check.text(v.Parts[i].Text, fmt.Sprintf("%s.parts.%d.text", field, i))
				check.value(v.Parts[i].FunctionCall, field+".functionCall")
				check.value(v.Parts[i].FunctionResponse, field+".functionResponse")
			}
		}
		return
	case string:
		check.text(v, field)
		return
	case map[string]any:
		kind, _ := v["type"].(string)
		if opaqueContentBlock(kind) {
			return
		}
		for key, child := range v {
			switch key {
			case "signature", "thoughtSignature", "thought_signature", "encrypted_content", "cache_control", "inlineData", "inline_data", "fileData", "file_data", "image_url", "input_audio":
				continue
			}
			check.decoded(child, field, depth+1)
			if check.ruleID != "" || check.err != nil {
				return
			}
		}
		return
	case []any:
		for i, child := range v {
			check.decoded(child, fmt.Sprintf("%s.%d", field, i), depth+1)
			if check.ruleID != "" || check.err != nil {
				return
			}
		}
		return
	case bool, float64, int, uint:
		return
	}
	// Only typed tool/schema structures need encoding; decoded message content
	// above is visited in place, including Claude image/tool-result blocks.
	data, err := common.Marshal(value)
	if err != nil {
		check.err = errors.New("cannot inspect request content")
		return
	}
	check.raw(gjson.ParseBytes(data), field, 0)
}

func (check *ContentFilterCheck) inspect(request dto.Request) {
	switch r := request.(type) {
	case *dto.GeneralOpenAIRequest:
		check.value(r.Prompt, "prompt")
		check.value(r.Input, "input")
		for i := range r.Messages {
			message := &r.Messages[i]
			check.value(message.Content, fmt.Sprintf("messages.%d.content", i))
			check.value(message.ToolCalls, fmt.Sprintf("messages.%d.tool_calls", i))
			check.raw(gjson.ParseBytes(message.Tools), fmt.Sprintf("messages.%d.tools", i), 0)
		}
		check.value(r.Tools, "tools")
	case *dto.ClaudeRequest:
		check.value(r.System, "system")
		for i := range r.Messages {
			check.value(r.Messages[i].Content, fmt.Sprintf("messages.%d.content", i))
		}
		check.value(r.Tools, "tools")
	case *dto.OpenAIResponsesRequest:
		check.raw(gjson.ParseBytes(r.Instructions), "instructions", 0)
		check.raw(gjson.ParseBytes(r.Input), "input", 0)
		check.raw(gjson.ParseBytes(r.Tools), "tools", 0)
		check.raw(gjson.ParseBytes(r.Prompt), "prompt", 0)
	case *dto.OpenAIResponsesCompactionRequest:
		check.raw(gjson.ParseBytes(r.Instructions), "instructions", 0)
		check.raw(gjson.ParseBytes(r.Input), "input", 0)
		check.raw(gjson.ParseBytes(r.Tools), "tools", 0)
	case *dto.GeminiChatRequest:
		if r.SystemInstructions != nil {
			check.value(r.SystemInstructions, "systemInstruction")
		}
		for i := range r.Contents {
			for j := range r.Contents[i].Parts {
				part := &r.Contents[i].Parts[j]
				field := fmt.Sprintf("contents.%d.parts.%d", i, j)
				check.text(part.Text, field+".text")
				check.value(part.FunctionCall, field+".functionCall")
				check.value(part.FunctionResponse, field+".functionResponse")
			}
		}
		check.raw(gjson.ParseBytes(r.Tools), "tools", 0)
		for i := range r.Requests {
			check.inspect(&r.Requests[i])
		}
	case *dto.ImageRequest:
		check.text(r.Prompt, "prompt")
	case *dto.AudioRequest:
		check.text(r.Input, "input")
		check.text(r.Instructions, "instructions")
	case *dto.BaseRequest:
		check.err = errors.New("content filtering is not supported on the realtime audio protocol")
	default:
		// Other DTOs retain their existing text extraction contract.
		if request != nil {
			if meta := request.GetTokenCountMeta(); meta != nil {
				check.text(meta.CombineText, "input")
			}
		}
	}
}

func IsContentPolicyRejection(err *types.NewAPIError) bool {
	if err == nil {
		return false
	}
	code := strings.ToLower(string(err.GetErrorCode()))
	switch code {
	case string(ContentFilterBlocked), "content_policy_violation", "content_filter", "data_inspection_failed", "safety_policy_violation", "prompt_blocked", "prohibited_content":
		return true
	}
	if err.StatusCode != 400 && err.StatusCode != 403 && err.StatusCode != 429 && err.StatusCode != 502 {
		return false
	}
	message := strings.ToLower(err.Error())
	for _, marker := range []string{"内容审计命中风险规则", "this content was flagged for possible biological risk", "input text data may contain inappropriate content"} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

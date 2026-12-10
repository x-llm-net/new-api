package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
)

func GetContentFilterStatus(c *gin.Context) {
	common.ApiSuccess(c, service.ContentFilterStatus())
}

func PreviewContentFilter(c *gin.Context) {
	var request struct {
		Config setting.ContentFilterConfig `json:"config"`
		Text   string                      `json:"text"`
	}
	if err := common.DecodeJson(c.Request.Body, &request); err != nil || len(request.Text) > 1<<20 {
		common.ApiErrorMsg(c, "Invalid preview request; text must be at most 1 MiB")
		return
	}
	raw, err := common.Marshal(request.Config)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	snapshot, err := setting.ParseContentFilter(string(raw))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	ruleID := snapshot.Match(request.Text)
	common.ApiSuccess(c, gin.H{"matched": ruleID != "", "rule_id": ruleID, "version": snapshot.Version})
}

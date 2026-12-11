package controller

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

const fuguiWxpayMethod = "fugui_wxpay"

func RequestFuguiPayment(c *gin.Context) {
	if !isFuguiTopUpEnabled() {
		common.ApiErrorMsg(c, "微信支付当前不可用")
		return
	}
	var request AmountRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	if request.Amount < getMinTopup() {
		common.ApiErrorMsg(c, fmt.Sprintf("充值数量不能小于 %d", getMinTopup()))
		return
	}

	userID := c.GetInt("id")
	if rejectInvalidTopUpQuota(c, userID, request.Amount) {
		return
	}
	group, err := model.GetUserGroup(userID, true)
	if err != nil {
		common.ApiErrorMsg(c, "获取用户分组失败")
		return
	}
	calculatedPayMoney := getPayMoney(request.Amount, group)
	if math.IsNaN(calculatedPayMoney) || math.IsInf(calculatedPayMoney, 0) || calculatedPayMoney <= 0 {
		common.ApiErrorMsg(c, "充值金额无效")
		return
	}
	payMoney := decimal.NewFromFloat(calculatedPayMoney).Round(2)
	if !payMoney.IsPositive() || payMoney.LessThan(decimal.NewFromFloat(0.01)) {
		common.ApiErrorMsg(c, "充值金额过低")
		return
	}
	amount := request.Amount
	if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		amount = decimal.NewFromInt(request.Amount).Div(decimal.NewFromFloat(common.QuotaPerUnit)).IntPart()
	}
	settings := setting.GetFuguiPaymentSettings()
	client, err := service.NewFuguiPaymentClient(settings)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	callbackAddress := strings.TrimRight(system_setting.ServerAddress, "/")
	callbackURL, err := url.Parse(callbackAddress)
	if err != nil || callbackURL.Scheme != "https" || callbackURL.Host == "" {
		common.ApiErrorMsg(c, "未配置有效的 HTTPS 支付回调地址")
		return
	}

	tradeNo := fmt.Sprintf("USR%dFG%s%d", userID, common.GetRandomString(6), time.Now().Unix())
	topUp := &model.TopUp{
		UserId:          userID,
		Amount:          amount,
		Money:           payMoney.InexactFloat64(),
		TradeNo:         tradeNo,
		PaymentMethod:   model.PaymentMethodFuguiWxpay,
		PaymentProvider: model.PaymentProviderFugui,
		CreateTime:      time.Now().Unix(),
		Status:          common.TopUpStatusPending,
	}
	if err := topUp.Insert(); err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("富贵支付创建本地充值订单失败 user_id=%d trade_no=%s error=%q", userID, tradeNo, err.Error()))
		common.ApiErrorMsg(c, "创建订单失败")
		return
	}

	returnURL, _ := url.Parse(paymentReturnPath("/wallet?show_history=true"))
	params, err := client.PaymentParams(
		tradeNo,
		payMoney.StringFixed(2),
		callbackAddress+"/api/user/fugui/notify",
		returnURL.String(),
		time.Now(),
	)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("富贵支付生成收银台参数失败 user_id=%d trade_no=%s error=%q", userID, tradeNo, err.Error()))
		common.ApiErrorMsg(c, "生成支付请求失败，订单已保留待处理")
		return
	}
	logger.LogInfo(c.Request.Context(), fmt.Sprintf("富贵支付充值订单创建成功 user_id=%d trade_no=%s amount=%d money=%s", userID, tradeNo, request.Amount, payMoney.StringFixed(2)))
	c.JSON(http.StatusOK, gin.H{
		"message": "success",
		"data":    params,
		"url":     "https://pay.fugui.im/api/pay/submit",
	})
}

func FuguiNotify(c *gin.Context) {
	if !isFuguiWebhookConfigured() {
		logger.LogWarn(c.Request.Context(), "富贵支付通知被拒绝 reason=webhook_not_configured")
		c.String(http.StatusOK, "fail")
		return
	}
	if err := c.Request.ParseForm(); err != nil {
		logger.LogWarn(c.Request.Context(), "富贵支付通知被拒绝 reason=invalid_form")
		c.String(http.StatusOK, "fail")
		return
	}
	params := make(map[string]string, len(c.Request.Form))
	for key, values := range c.Request.Form {
		if len(values) != 1 {
			logger.LogWarn(c.Request.Context(), fmt.Sprintf("富贵支付通知被拒绝 reason=duplicate_parameter key=%q", key))
			c.String(http.StatusOK, "fail")
			return
		}
		params[key] = values[0]
	}
	settings := setting.GetFuguiPaymentSettings()
	client, err := service.NewFuguiPaymentClient(settings)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("富贵支付通知 client 初始化失败 error=%q", err.Error()))
		c.String(http.StatusOK, "fail")
		return
	}

	trade, err := client.VerifyNotification(params, time.Now())
	if errors.Is(err, service.ErrFuguiStaleNotification) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
		defer cancel()
		trade, err = client.QueryOrder(ctx, trade.TradeNo, time.Now())
		if err == nil && trade.Status != 1 {
			err = errors.New("富贵订单尚未支付")
		}
		if err == nil && trade.Type != "wxpay" {
			err = errors.New("富贵订单支付类型不匹配")
		}
	}
	if err != nil {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("富贵支付通知验证失败 trade_no=%q error=%q", trade.TradeNo, err.Error()))
		c.String(http.StatusOK, "fail")
		return
	}
	if err := model.CompleteFuguiTopUp(trade.TradeNo, trade.Money, c.ClientIP()); err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("富贵支付充值结算失败 trade_no=%s error=%q", trade.TradeNo, err.Error()))
		c.String(http.StatusOK, "fail")
		return
	}
	c.String(http.StatusOK, "success")
}

func FuguiReturn(c *gin.Context) {
	c.Redirect(http.StatusFound, paymentReturnPath("/wallet?show_history=true"))
}

type FuguiTopUpQueryRequest struct {
	TradeNo string `json:"trade_no"`
}

func AdminQueryFuguiTopUp(c *gin.Context) {
	var request FuguiTopUpQueryRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil || strings.TrimSpace(request.TradeNo) == "" {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	request.TradeNo = strings.TrimSpace(request.TradeNo)
	topUp := model.GetTopUpByTradeNo(request.TradeNo)
	if topUp == nil || topUp.PaymentProvider != model.PaymentProviderFugui {
		common.ApiErrorMsg(c, "微信支付订单不存在")
		return
	}
	settings := setting.GetFuguiPaymentSettings()
	client, err := service.NewFuguiPaymentClient(settings)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	trade, err := client.QueryOrder(c.Request.Context(), request.TradeNo, time.Now())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if trade.Status != 1 || trade.Type != "wxpay" {
		common.ApiErrorMsg(c, "微信支付订单尚未支付或支付类型不匹配")
		return
	}
	if err := model.CompleteFuguiTopUp(trade.TradeNo, trade.Money, c.ClientIP()); err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "topup.fugui.query", map[string]any{
		"trade_no": request.TradeNo,
		"status":   trade.Status,
		"money":    trade.Money,
	})
	common.ApiSuccess(c, gin.H{"trade_no": request.TradeNo, "status": trade.Status, "money": trade.Money})
}

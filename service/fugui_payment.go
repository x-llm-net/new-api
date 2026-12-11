package service

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
)

const (
	fuguiPaymentBaseURL = "https://pay.fugui.im"
	fuguiPaymentWindow  = 5 * time.Minute
)

var ErrFuguiStaleNotification = errors.New("富贵支付通知时间戳已过期")

type FuguiPaymentClient struct {
	merchantID string
	privateKey *rsa.PrivateKey
	publicKey  *rsa.PublicKey
	baseURL    string
	httpClient *http.Client
}

type FuguiTrade struct {
	MerchantID string
	TradeNo    string
	Type       string
	Money      string
	Status     int
}

func NewFuguiPaymentClient(settings setting.FuguiPaymentSettings) (*FuguiPaymentClient, error) {
	privateKey, err := ParseFuguiPrivateKey(settings.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("解析富贵商户私钥失败: %w", err)
	}
	publicKey, err := ParseFuguiPublicKey(settings.PlatformPublicKey)
	if err != nil {
		return nil, fmt.Errorf("解析富贵平台公钥失败: %w", err)
	}
	if strings.TrimSpace(settings.MerchantID) == "" {
		return nil, errors.New("未配置富贵商户 ID")
	}
	if err := validateFuguiMerchantID(settings.MerchantID); err != nil {
		return nil, err
	}

	return &FuguiPaymentClient{
		merchantID: strings.TrimSpace(settings.MerchantID),
		privateKey: privateKey,
		publicKey:  publicKey,
		baseURL:    fuguiPaymentBaseURL,
		httpClient: &http.Client{Timeout: 10 * time.Second},
	}, nil
}

func ValidateFuguiPaymentSettings(settings setting.FuguiPaymentSettings) error {
	if settings.Enabled && (strings.TrimSpace(settings.MerchantID) == "" ||
		strings.TrimSpace(settings.PrivateKey) == "" || strings.TrimSpace(settings.PlatformPublicKey) == "") {
		return errors.New("启用微信支付前，请配置商户 ID、商户私钥和平台公钥")
	}
	if strings.TrimSpace(settings.MerchantID) != "" {
		if err := validateFuguiMerchantID(settings.MerchantID); err != nil {
			return err
		}
	}
	if strings.TrimSpace(settings.PrivateKey) != "" {
		if _, err := ParseFuguiPrivateKey(settings.PrivateKey); err != nil {
			return fmt.Errorf("商户私钥格式无效: %w", err)
		}
	}
	if strings.TrimSpace(settings.PlatformPublicKey) != "" {
		if _, err := ParseFuguiPublicKey(settings.PlatformPublicKey); err != nil {
			return fmt.Errorf("平台公钥格式无效: %w", err)
		}
	}
	return nil
}

func validateFuguiMerchantID(value string) error {
	merchantID, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
	if err != nil || merchantID == 0 {
		return errors.New("富贵商户 ID 必须是正整数")
	}
	return nil
}

func ParseFuguiPrivateKey(raw string) (*rsa.PrivateKey, error) {
	contents, err := decodeFuguiKey(raw)
	if err != nil {
		return nil, err
	}
	if block, _ := pem.Decode(contents); block != nil {
		contents = block.Bytes
	}
	if key, err := x509.ParsePKCS8PrivateKey(contents); err == nil {
		rsaKey, ok := key.(*rsa.PrivateKey)
		if ok {
			return rsaKey, nil
		}
		return nil, errors.New("私钥必须是 RSA 格式")
	}
	return x509.ParsePKCS1PrivateKey(contents)
}

func ParseFuguiPublicKey(raw string) (*rsa.PublicKey, error) {
	contents, err := decodeFuguiKey(raw)
	if err != nil {
		return nil, err
	}
	if block, _ := pem.Decode(contents); block != nil {
		contents = block.Bytes
		if certificate, err := x509.ParseCertificate(contents); err == nil {
			publicKey, ok := certificate.PublicKey.(*rsa.PublicKey)
			if ok {
				return publicKey, nil
			}
			return nil, errors.New("证书公钥必须是 RSA 格式")
		}
	}
	if publicKey, err := x509.ParsePKIXPublicKey(contents); err == nil {
		rsaKey, ok := publicKey.(*rsa.PublicKey)
		if ok {
			return rsaKey, nil
		}
		return nil, errors.New("平台公钥必须是 RSA 格式")
	}
	return x509.ParsePKCS1PublicKey(contents)
}

func decodeFuguiKey(raw string) ([]byte, error) {
	contents := []byte(strings.TrimSpace(raw))
	if len(contents) == 0 {
		return nil, errors.New("密钥为空")
	}
	if bytes.HasPrefix(contents, []byte("-----BEGIN")) {
		return contents, nil
	}
	compact := strings.Join(strings.Fields(string(contents)), "")
	decoded, err := base64.StdEncoding.DecodeString(compact)
	if err != nil {
		return nil, errors.New("密钥必须是 PEM 或 Base64 编码内容")
	}
	if block, _ := pem.Decode(decoded); block != nil {
		return decoded, nil
	}
	return decoded, nil
}

func (client *FuguiPaymentClient) PaymentParams(tradeNo, money, notifyURL, returnURL string, now time.Time) (map[string]string, error) {
	params := map[string]string{
		"pid":          client.merchantID,
		"type":         "wxpay",
		"out_trade_no": tradeNo,
		"notify_url":   notifyURL,
		"return_url":   returnURL,
		"name":         "钱包余额充值",
		"money":        money,
		"timestamp":    strconv.FormatInt(now.Unix(), 10),
	}
	signature, err := client.sign(params)
	if err != nil {
		return nil, err
	}
	params["sign"] = signature
	params["sign_type"] = "RSA"
	return params, nil
}

func (client *FuguiPaymentClient) VerifyNotification(params map[string]string, now time.Time) (FuguiTrade, error) {
	trade := FuguiTrade{
		MerchantID: params["pid"],
		TradeNo:    params["out_trade_no"],
		Type:       params["type"],
		Money:      params["money"],
	}
	if params["sign_type"] != "RSA" || trade.MerchantID != client.merchantID ||
		trade.TradeNo == "" || trade.Type != "wxpay" || params["trade_status"] != "TRADE_SUCCESS" {
		return trade, errors.New("富贵支付通知字段无效")
	}
	if err := client.verify(params); err != nil {
		return trade, err
	}
	if err := verifyFuguiTimestamp(params["timestamp"], now); err != nil {
		return trade, err
	}
	return trade, nil
}

func (client *FuguiPaymentClient) QueryOrder(ctx context.Context, tradeNo string, now time.Time) (FuguiTrade, error) {
	params := map[string]string{
		"pid":          client.merchantID,
		"out_trade_no": tradeNo,
		"timestamp":    strconv.FormatInt(now.Unix(), 10),
	}
	signature, err := client.sign(params)
	if err != nil {
		return FuguiTrade{}, err
	}
	params["sign"] = signature
	params["sign_type"] = "RSA"

	form := url.Values{}
	for key, value := range params {
		form.Set(key, value)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, client.baseURL+"/api/pay/query", strings.NewReader(form.Encode()))
	if err != nil {
		return FuguiTrade{}, err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := client.httpClient.Do(request)
	if err != nil {
		return FuguiTrade{}, fmt.Errorf("请求富贵订单查询失败: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return FuguiTrade{}, fmt.Errorf("富贵订单查询返回 HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return FuguiTrade{}, err
	}
	var raw map[string]json.RawMessage
	if err := common.Unmarshal(body, &raw); err != nil {
		return FuguiTrade{}, fmt.Errorf("解析富贵订单查询响应失败: %w", err)
	}
	responseParams, err := fuguiResponseParams(raw)
	if err != nil {
		return FuguiTrade{}, err
	}
	if responseParams["sign_type"] != "RSA" {
		return FuguiTrade{}, errors.New("富贵订单查询签名类型无效")
	}
	if err := client.verify(responseParams); err != nil {
		return FuguiTrade{}, fmt.Errorf("富贵订单查询验签失败: %w", err)
	}
	if err := verifyFuguiTimestamp(responseParams["timestamp"], now); err != nil {
		return FuguiTrade{}, err
	}
	code, err := strconv.Atoi(responseParams["code"])
	if err != nil || code != 0 {
		return FuguiTrade{}, errors.New("富贵订单查询未成功")
	}
	status, err := strconv.Atoi(responseParams["status"])
	if err != nil || (status < 0 || status > 4) {
		return FuguiTrade{}, errors.New("富贵订单查询状态无效")
	}
	trade := FuguiTrade{
		MerchantID: responseParams["pid"],
		TradeNo:    responseParams["out_trade_no"],
		Type:       responseParams["type"],
		Money:      responseParams["money"],
		Status:     status,
	}
	if trade.MerchantID != client.merchantID || trade.TradeNo != tradeNo {
		return FuguiTrade{}, errors.New("富贵查询响应商户或订单不匹配")
	}
	return trade, nil
}

func (client *FuguiPaymentClient) sign(params map[string]string) (string, error) {
	content := fuguiSignContent(params)
	digest := sha256.Sum256([]byte(content))
	signature, err := rsa.SignPKCS1v15(rand.Reader, client.privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("生成富贵支付签名失败: %w", err)
	}
	return base64.StdEncoding.EncodeToString(signature), nil
}

func (client *FuguiPaymentClient) verify(params map[string]string) error {
	signature, err := base64.StdEncoding.DecodeString(params["sign"])
	if err != nil {
		return errors.New("富贵支付签名格式无效")
	}
	digest := sha256.Sum256([]byte(fuguiSignContent(params)))
	if err := rsa.VerifyPKCS1v15(client.publicKey, crypto.SHA256, digest[:], signature); err != nil {
		return errors.New("富贵支付验签失败")
	}
	return nil
}

func fuguiSignContent(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for key, value := range params {
		if key == "sign" || key == "sign_type" || strings.TrimSpace(value) == "" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+params[key])
	}
	return strings.Join(parts, "&")
}

func verifyFuguiTimestamp(value string, now time.Time) error {
	timestamp, err := strconv.ParseInt(value, 10, 64)
	if err != nil || timestamp <= 0 {
		return errors.New("富贵支付时间戳无效")
	}
	if delta := now.Unix() - timestamp; delta > int64(fuguiPaymentWindow.Seconds()) || delta < -int64(fuguiPaymentWindow.Seconds()) {
		return ErrFuguiStaleNotification
	}
	return nil
}

func fuguiResponseParams(raw map[string]json.RawMessage) (map[string]string, error) {
	params := make(map[string]string, len(raw))
	for key, value := range raw {
		trimmed := bytes.TrimSpace(value)
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			continue
		}
		if bytes.Equal(trimmed, []byte("true")) {
			params[key] = "1"
			continue
		}
		if bytes.Equal(trimmed, []byte("false")) {
			continue
		}
		if trimmed[0] == '{' || trimmed[0] == '[' {
			continue
		}
		if trimmed[0] == '"' {
			var text string
			if err := common.Unmarshal(trimmed, &text); err != nil {
				return nil, err
			}
			params[key] = text
			continue
		}
		params[key] = string(trimmed)
	}
	return params, nil
}

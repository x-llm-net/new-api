package service

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFuguiSignContentSortsFieldsAndPreservesScalarValues(t *testing.T) {
	params := map[string]string{
		"z":         "  keep  ",
		"amount":    "0",
		"empty":     "  ",
		"sign":      "ignored",
		"sign_type": "ignored",
		"中文":        "微信+",
	}

	assert.Equal(t, "amount=0&z=  keep  &中文=微信+", fuguiSignContent(params))
}

func TestFuguiPaymentParamsUsesMerchantFeeModeByOmittingFeeMode(t *testing.T) {
	merchantKey := generateFuguiTestKey(t)
	platformKey := generateFuguiTestKey(t)
	client := newFuguiTestClient(t, merchantKey, platformKey)

	params, err := client.PaymentParams(
		"USR7FGABC1231800000000",
		"10.00",
		"https://x-llm.net/api/user/fugui/notify",
		"https://x-llm.net/wallet",
		time.Unix(1_800_000_000, 0),
	)
	require.NoError(t, err)
	assert.NotContains(t, params, "fee_mode")
	require.NoError(t, verifyFuguiTestSignature(&merchantKey.PublicKey, params))
}

func TestFuguiResponseParamsKeepsZeroAndUsesPHPBooleanScalars(t *testing.T) {
	var raw map[string]json.RawMessage
	require.NoError(t, common.Unmarshal([]byte(`{"amount":0,"enabled":true,"disabled":false,"items":[1]}`), &raw))

	params, err := fuguiResponseParams(raw)
	require.NoError(t, err)
	assert.Equal(t, "0", params["amount"])
	assert.Equal(t, "1", params["enabled"])
	assert.NotContains(t, params, "disabled")
	assert.NotContains(t, params, "items")
}

func TestFuguiNotificationAcceptsValidSignatureAndMarksOldTimestamps(t *testing.T) {
	merchantKey := generateFuguiTestKey(t)
	platformKey := generateFuguiTestKey(t)
	client := newFuguiTestClient(t, merchantKey, platformKey)
	now := time.Unix(1_800_000_000, 0)

	params := map[string]string{
		"pid":          "12345",
		"type":         "wxpay",
		"out_trade_no": "USR7FGABC1231800000000",
		"money":        "1.00",
		"trade_status": "TRADE_SUCCESS",
		"timestamp":    strconv.FormatInt(now.Unix(), 10),
		"buyer":        "openid+value",
		"sign_type":    "RSA",
	}
	params["sign"] = signFuguiTestParams(t, platformKey, params)

	trade, err := client.VerifyNotification(params, now)
	require.NoError(t, err)
	assert.Equal(t, "USR7FGABC1231800000000", trade.TradeNo)
	assert.Equal(t, "1.00", trade.Money)

	params["timestamp"] = strconv.FormatInt(now.Unix()-301, 10)
	params["sign"] = signFuguiTestParams(t, platformKey, params)
	trade, err = client.VerifyNotification(params, now)
	assert.ErrorIs(t, err, ErrFuguiStaleNotification)
	assert.Equal(t, "USR7FGABC1231800000000", trade.TradeNo)
}

func TestFuguiKeyParsersAcceptBase64EncodedDER(t *testing.T) {
	key := generateFuguiTestKey(t)
	privateDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	publicDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	require.NoError(t, err)

	parsedPrivate, err := ParseFuguiPrivateKey(base64.StdEncoding.EncodeToString(privateDER))
	require.NoError(t, err)
	parsedPublic, err := ParseFuguiPublicKey(base64.StdEncoding.EncodeToString(publicDER))
	require.NoError(t, err)
	assert.Equal(t, key.N, parsedPrivate.N)
	assert.Equal(t, key.N, parsedPublic.N)
}

func TestFuguiQueryOrderVerifiesResponseAndRetainsMoneyPrecision(t *testing.T) {
	merchantKey := generateFuguiTestKey(t)
	platformKey := generateFuguiTestKey(t)
	now := time.Unix(1_800_000_000, 0)
	client := newFuguiTestClient(t, merchantKey, platformKey)
	orderNo := "USR7FGABC1231800000000"
	responseParams := map[string]string{
		"code":         "0",
		"msg":          "",
		"trade_no":     "FGPLATFORM001",
		"out_trade_no": orderNo,
		"api_trade_no": "WX123456",
		"type":         "wxpay",
		"status":       "1",
		"pid":          "12345",
		"name":         "钱包余额充值",
		"money":        "1.00",
		"timestamp":    strconv.FormatInt(now.Unix(), 10),
		"sign_type":    "RSA",
	}
	responseParams["sign"] = signFuguiTestParams(t, platformKey, responseParams)
	payload := map[string]any{
		"code":         json.Number(responseParams["code"]),
		"msg":          responseParams["msg"],
		"trade_no":     responseParams["trade_no"],
		"out_trade_no": responseParams["out_trade_no"],
		"api_trade_no": responseParams["api_trade_no"],
		"type":         responseParams["type"],
		"status":       json.Number(responseParams["status"]),
		"pid":          json.Number(responseParams["pid"]),
		"name":         responseParams["name"],
		"money":        responseParams["money"],
		"timestamp":    json.Number(responseParams["timestamp"]),
		"sign_type":    responseParams["sign_type"],
		"sign":         responseParams["sign"],
	}
	body, err := common.Marshal(payload)
	require.NoError(t, err)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/api/pay/query", r.URL.Path)
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse query request form: %v", err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		requestParams := fuguiValuesMap(r.Form)
		assert.Equal(t, client.merchantID, requestParams["pid"])
		assert.Equal(t, orderNo, requestParams["out_trade_no"])
		if err := verifyFuguiTestSignature(&merchantKey.PublicKey, requestParams); err != nil {
			t.Errorf("verify query request signature: %v", err)
			http.Error(w, "invalid signature", http.StatusBadRequest)
			return
		}
		if _, err := w.Write(body); err != nil {
			t.Errorf("write query response: %v", err)
		}
	}))
	defer server.Close()
	client.baseURL = server.URL
	client.httpClient = server.Client()

	trade, err := client.QueryOrder(context.Background(), orderNo, now)
	require.NoError(t, err)
	assert.Equal(t, "12345", trade.MerchantID)
	assert.Equal(t, orderNo, trade.TradeNo)
	assert.Equal(t, "wxpay", trade.Type)
	assert.Equal(t, "1.00", trade.Money)
	assert.Equal(t, 1, trade.Status)
}

func generateFuguiTestKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	return key
}

func newFuguiTestClient(t *testing.T, merchantKey, platformKey *rsa.PrivateKey) *FuguiPaymentClient {
	t.Helper()
	privateDER, err := x509.MarshalPKCS8PrivateKey(merchantKey)
	require.NoError(t, err)
	publicDER, err := x509.MarshalPKIXPublicKey(&platformKey.PublicKey)
	require.NoError(t, err)
	client, err := NewFuguiPaymentClient(setting.FuguiPaymentSettings{
		MerchantID:        "12345",
		PrivateKey:        string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateDER})),
		PlatformPublicKey: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicDER})),
	})
	require.NoError(t, err)
	return client
}

func signFuguiTestParams(t *testing.T, key *rsa.PrivateKey, params map[string]string) string {
	t.Helper()
	digest := sha256.Sum256([]byte(fuguiSignContent(params)))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(signature)
}

func verifyFuguiTestSignature(key *rsa.PublicKey, params map[string]string) error {
	signature, err := base64.StdEncoding.DecodeString(params["sign"])
	if err != nil {
		return err
	}
	digest := sha256.Sum256([]byte(fuguiSignContent(params)))
	return rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature)
}

func fuguiValuesMap(values url.Values) map[string]string {
	params := make(map[string]string, len(values))
	for key, items := range values {
		params[key] = strings.Join(items, "")
	}
	return params
}

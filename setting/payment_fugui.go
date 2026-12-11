package setting

import (
	"strings"
	"sync"
)

const FuguiPaymentSettingsOptionKey = "FuguiPaymentSettings"

// FuguiPaymentSettings keeps the complete merchant configuration in one
// option so admin updates publish a consistent runtime snapshot.
type FuguiPaymentSettings struct {
	Enabled           bool   `json:"enabled"`
	MerchantID        string `json:"merchant_id"`
	PrivateKey        string `json:"private_key"`
	PlatformPublicKey string `json:"platform_public_key"`
}

var (
	fuguiPaymentSettingsMu sync.RWMutex
	fuguiPaymentSettings   FuguiPaymentSettings
)

func GetFuguiPaymentSettings() FuguiPaymentSettings {
	fuguiPaymentSettingsMu.RLock()
	defer fuguiPaymentSettingsMu.RUnlock()
	return fuguiPaymentSettings
}

func SetFuguiPaymentSettings(settings FuguiPaymentSettings) {
	settings.MerchantID = strings.TrimSpace(settings.MerchantID)
	fuguiPaymentSettingsMu.Lock()
	fuguiPaymentSettings = settings
	fuguiPaymentSettingsMu.Unlock()
}

func FuguiPaymentSettingsForAdmin() map[string]any {
	settings := GetFuguiPaymentSettings()
	return map[string]any{
		"enabled":                        settings.Enabled,
		"merchant_id":                    settings.MerchantID,
		"private_key_configured":         strings.TrimSpace(settings.PrivateKey) != "",
		"platform_public_key_configured": strings.TrimSpace(settings.PlatformPublicKey) != "",
	}
}

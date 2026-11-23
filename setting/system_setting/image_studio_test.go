package system_setting

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseImageStudioProtocols(t *testing.T) {
	t.Run("default models use chat", func(t *testing.T) {
		protocols, err := ParseImageStudioProtocols(DefaultImageStudioProtocols)
		require.NoError(t, err)
		require.Equal(t, map[string]string{
			"nano-banana":                    "chat",
			"nano-banana-2":                  "chat",
			"nano-banana-pro":                "chat",
			"gemini-3-pro-image-preview":     "chat",
			"gemini-2.5-flash-image-preview": "chat",
			"gemini-3.1-flash-image-preview": "chat",
		}, protocols)
	})
	t.Run("accepts aliases with spaces around the separator and CRLF", func(t *testing.T) {
		protocols, err := ParseImageStudioProtocols(" vendor/custom-image = chat\r\n\r\ngpt-image-2=images\r\n")
		require.NoError(t, err)
		require.Equal(t, map[string]string{"vendor/custom-image": "chat", "gpt-image-2": "images"}, protocols)
	})
	t.Run("empty config clears overrides", func(t *testing.T) {
		protocols, err := ParseImageStudioProtocols("")
		require.NoError(t, err)
		require.NotNil(t, protocols)
		require.Empty(t, protocols)
	})
	for _, invalid := range []string{
		"custom=responses",
		"custom",
		"custom model=chat",
		"=chat",
		"custom=chat\ncustom=images",
	} {
		t.Run(invalid, func(t *testing.T) {
			_, err := ParseImageStudioProtocols(invalid)
			require.Error(t, err)
		})
	}
}

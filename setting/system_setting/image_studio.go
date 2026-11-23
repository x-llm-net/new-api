package system_setting

import (
	"fmt"
	"regexp"
	"strings"
)

const ImageStudioProtocolsOption = "ImageStudioProtocols"

const DefaultImageStudioProtocols = `nano-banana=chat
nano-banana-2=chat
nano-banana-pro=chat
gemini-3-pro-image-preview=chat
gemini-2.5-flash-image-preview=chat
gemini-3.1-flash-image-preview=chat`

var imageStudioModelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+~-]*$`)

func ParseImageStudioProtocols(value string) (map[string]string, error) {
	if len(value) > 16*1024 {
		return nil, fmt.Errorf("image studio protocols exceed the 16 KB limit")
	}
	protocols := make(map[string]string)
	for index, line := range strings.Split(value, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		name, protocol, found := strings.Cut(line, "=")
		name = strings.TrimSpace(name)
		protocol = strings.TrimSpace(protocol)
		if !found || !imageStudioModelID.MatchString(name) || (protocol != "chat" && protocol != "images") {
			return nil, fmt.Errorf("line %d: enter model=chat or model=images", index+1)
		}
		if _, duplicate := protocols[name]; duplicate {
			return nil, fmt.Errorf("line %d: duplicate model", index+1)
		}
		protocols[name] = protocol
	}
	return protocols, nil
}

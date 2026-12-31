//go:build darwin

package telemetry

import (
	"os"
	"strings"
)

// DetectOSVersion reads macOS ProductVersion from SystemVersion.plist without cgo.
func DetectOSVersion() string {
	data, err := os.ReadFile("/System/Library/CoreServices/SystemVersion.plist")
	if err != nil {
		return ""
	}
	return parseDarwinSystemVersionPlist(string(data))
}

func parseDarwinSystemVersionPlist(content string) string {
	const key = "<key>ProductVersion</key>"
	idx := strings.Index(content, key)
	if idx < 0 {
		return ""
	}
	rest := content[idx+len(key):]
	start := strings.Index(rest, "<string>")
	if start < 0 {
		return ""
	}
	rest = rest[start+len("<string>"):]
	end := strings.Index(rest, "</string>")
	if end < 0 {
		return ""
	}
	return sanitizeOSVersion(rest[:end])
}

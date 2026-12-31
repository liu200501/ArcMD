//go:build linux

package telemetry

import (
	"os"
	"strings"
)

// DetectOSVersion reads VERSION_ID from /etc/os-release (or /usr/lib/os-release) without cgo.
func DetectOSVersion() string {
	for _, p := range []string{"/etc/os-release", "/usr/lib/os-release"} {
		if data, err := os.ReadFile(p); err == nil {
			if v := parseLinuxOSReleaseVersion(string(data)); v != "" {
				return v
			}
		}
	}
	return ""
}

func parseLinuxOSReleaseVersion(content string) string {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "VERSION_ID=") {
			continue
		}
		val := strings.TrimPrefix(line, "VERSION_ID=")
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		return sanitizeOSVersion(val)
	}
	return ""
}

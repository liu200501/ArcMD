//go:build !darwin && !linux && !windows

package telemetry

// DetectOSVersion returns an empty string on platforms without a native version probe.
func DetectOSVersion() string {
	return ""
}

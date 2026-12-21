package app

import (
	"os"
	"runtime"
	"strings"
)

func niriCompositor() bool {
	if runtime.GOOS != "linux" || strings.TrimSpace(os.Getenv("NIRI_SOCKET")) == "" {
		return false
	}
	// GTK honors an explicit X11-only backend even inside a Wayland session.
	// Do not apply Wayland surface workarounds to such a window.
	backendSetting := strings.TrimSpace(strings.ToLower(os.Getenv("GDK_BACKEND")))
	if backendSetting == "" {
		return true
	}
	backends := strings.Split(backendSetting, ",")
	return strings.TrimSpace(backends[0]) == "wayland"
}

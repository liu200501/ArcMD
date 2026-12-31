//go:build windows

package telemetry

import (
	"fmt"
	"syscall"
	"unsafe"
)

type rtlOSVersionInfoW struct {
	osVersionInfoSize uint32
	majorVersion      uint32
	minorVersion      uint32
	buildNumber       uint32
	platformID        uint32
	csdVersion        [128]uint16
}

// DetectOSVersion queries ntdll.dll RtlGetVersion without cgo.
func DetectOSVersion() string {
	proc := syscall.NewLazyDLL("ntdll.dll").NewProc("RtlGetVersion")
	if err := proc.Find(); err != nil {
		return ""
	}
	var info rtlOSVersionInfoW
	info.osVersionInfoSize = uint32(unsafe.Sizeof(info))
	r1, _, _ := proc.Call(uintptr(unsafe.Pointer(&info)))
	if r1 != 0 || info.majorVersion == 0 {
		return ""
	}
	return sanitizeOSVersion(fmt.Sprintf("%d.%d.%d", info.majorVersion, info.minorVersion, info.buildNumber))
}

//go:build darwin && !ios

package uimenu

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var (
	dbIMEOnce          sync.Once
	dbIMECls           objc.Class
	dbSelCurrentIME    objc.SEL
	dbSelDiscardMarked objc.SEL
	dbSelDeactivate    objc.SEL
	dbSelActivate      objc.SEL
	dbIMEMainNPFn      uintptr
	dbIMENSApp         *uintptr
	dbIMEPoolPushFn    uintptr
	dbIMEPoolPopFn     uintptr
)

// DismissNativeIME closes macOS's floating IME candidate bar when an in-window
// popover opens or a non-native composition blurs so it never lingers on screen.
func DismissNativeIME() {
	dbIMEOnce.Do(func() {
		dbIMEMainNPFn, _ = purego.Dlsym(purego.RTLD_DEFAULT, "pthread_main_np")
		if p, err := purego.Dlsym(purego.RTLD_DEFAULT, "NSApp"); err == nil && p != 0 {
			dbIMENSApp = *(**uintptr)(unsafe.Pointer(&p))
		}
		dbIMEPoolPushFn, _ = purego.Dlsym(purego.RTLD_DEFAULT, "objc_autoreleasePoolPush")
		dbIMEPoolPopFn, _ = purego.Dlsym(purego.RTLD_DEFAULT, "objc_autoreleasePoolPop")
		dbIMECls = objc.GetClass("NSTextInputContext")
		if dbIMECls != 0 {
			dbSelCurrentIME = objc.RegisterName("currentInputContext")
			dbSelDiscardMarked = objc.RegisterName("discardMarkedText")
			dbSelDeactivate = objc.RegisterName("deactivate")
			dbSelActivate = objc.RegisterName("activate")
		}
	})
	if dbIMECls == 0 || dbIMEMainNPFn == 0 || dbIMENSApp == nil {
		return
	}
	if r, _, _ := purego.SyscallN(dbIMEMainNPFn); int32(r) == 0 {
		return
	}
	if *dbIMENSApp == 0 {
		return
	}
	var pool uintptr
	if dbIMEPoolPushFn != 0 && dbIMEPoolPopFn != 0 {
		pool, _, _ = purego.SyscallN(dbIMEPoolPushFn)
		defer purego.SyscallN(dbIMEPoolPopFn, pool)
	}
	ctx := objc.ID(dbIMECls).Send(dbSelCurrentIME)
	if ctx == 0 {
		return
	}
	ctx.Send(dbSelDiscardMarked)
	ctx.Send(dbSelDeactivate)
	ctx.Send(dbSelActivate)
}

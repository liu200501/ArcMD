package app

import (
	"os"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// kdeDesktop reports whether the session advertises KDE/Plasma.
//
// Before the GTK 4 migration this also probed GDK 3 for Wayland SSD
// preference. Loading GDK 3 into a GTK 4 process re-registers
// GdkDisplayManager in the shared GObject type system and SIGSEGVs on
// startup (#207), so KDE now always takes the frameless CSD path.
func kdeDesktop() bool {
	return strings.Contains(":"+strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP"))+":", ":kde:")
}

func newAppWindow(opts mygo.WindowOptions, view func()) *mygo.Window {
	opts = applyLinuxFrameOptions(opts)
	if !kdeDesktop() {
		opts.Content = ui.View(view)
		return mygo.NewWindow(opts)
	}
	// Frameless requests client decorations on KWin before mapping.
	opts.Transparent = true
	opts.Frameless = true
	// Keep the native menu accessible without a permanent row.
	opts.AutoHideMenuBar = true
	radius := ui.NewSignal(float32(12))
	opts.Content = ui.View(func() {
		c := ui.Current()
		c.Root().Style(s.Radius(radius), s.Overflow(s.Clip))
		view()
		ui.Box().Key("window-frame-outline").Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0),
			s.Radius(radius), s.BorderWidth(1), s.BorderColor(func() s.Color { return separator(c.Theme()) })).PassThrough(true)
	})
	win := mygo.NewWindow(opts)
	updateFrame := func() {
		// Drive corner radius from MyGo window state. Do not query GDK 3
		// window state bits: that required loading GTK 3 into this process.
		if win.IsMaximized() || win.IsFullScreen() {
			radius.Set(0)
		} else {
			radius.Set(12)
		}
	}
	win.OnShow(updateFrame)
	win.OnResize(updateFrame)
	win.OnMaximize(updateFrame)
	win.OnUnmaximize(updateFrame)
	win.OnEnterFullScreen(updateFrame)
	win.OnLeaveFullScreen(updateFrame)
	return win
}

func applyLinuxFrameOptions(opts mygo.WindowOptions) mygo.WindowOptions {
	// Niri applies opacity to each Wayland surface. Keep GTK's toplevel
	// backing surface transparent so its offloaded content surface does not
	// composite over an already faded copy of the window background.
	opts.Transparent = opts.Transparent || niriCompositor()
	return opts
}

func hasAppWindowControls() bool {
	return kdeDesktop()
}

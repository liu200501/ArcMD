//go:build linux

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

func TestKDEDesktop(t *testing.T) {
	cases := []struct {
		name    string
		desktop string
		want    bool
	}{
		{name: "empty", desktop: "", want: false},
		{name: "gnome", desktop: "GNOME", want: false},
		{name: "kde", desktop: "KDE", want: true},
		{name: "plasma lowercase", desktop: "kde", want: true},
		{name: "colon list with kde", desktop: "ubuntu:GNOME:KDE", want: true},
		{name: "kde plasma", desktop: "KDE:Plasma", want: true},
		{name: "substring trap", desktop: "NOTKDE", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CURRENT_DESKTOP", tc.desktop)
			if got := kdeDesktop(); got != tc.want {
				t.Fatalf("XDG_CURRENT_DESKTOP=%q: kdeDesktop() = %v, want %v", tc.desktop, got, tc.want)
			}
			if got := hasAppWindowControls(); got != tc.want {
				t.Fatalf("XDG_CURRENT_DESKTOP=%q: hasAppWindowControls() = %v, want %v", tc.desktop, got, tc.want)
			}
		})
	}
}

func TestNiriWindowsUseTransparentSurfaces(t *testing.T) {
	t.Setenv("GDK_BACKEND", "")
	for _, tc := range []struct {
		name        string
		socket      string
		transparent bool
	}{
		{name: "other compositor"},
		{name: "Niri", socket: "/run/user/1000/niri.wayland-1.sock", transparent: true},
		{name: "unset Niri socket", socket: " ", transparent: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("NIRI_SOCKET", tc.socket)
			opts := applyLinuxFrameOptions(mygo.WindowOptions{})
			if opts.Transparent != tc.transparent {
				t.Fatalf("NIRI_SOCKET=%q: Transparent = %v, want %v", tc.socket, opts.Transparent, tc.transparent)
			}
		})
	}
}

func TestNiriCompositorRequiresWaylandBackend(t *testing.T) {
	t.Setenv("NIRI_SOCKET", "/run/user/1000/niri.wayland-1.sock")
	for _, tc := range []struct {
		name    string
		backend string
		want    bool
	}{
		{name: "default", want: true},
		{name: "wayland", backend: "wayland", want: true},
		{name: "x11 only", backend: "x11", want: false},
		{name: "x11 then wayland", backend: "x11,wayland", want: false},
		{name: "wayland then x11", backend: "wayland,x11", want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GDK_BACKEND", tc.backend)
			if got := niriCompositor(); got != tc.want {
				t.Fatalf("GDK_BACKEND=%q: niriCompositor() = %v, want %v", tc.backend, got, tc.want)
			}
		})
	}
}

// Regression for #207: after the GTK 4 migration, loading GDK/GTK 3 in this
// process re-registers GdkDisplayManager and crashes on KDE startup.
func TestWindowFrameLinuxAvoidsGDK3(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile(filepath.Join("windowframe_linux.go"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)
	for _, banned := range []string{
		`"libgdk-3.so.0"`,
		`"libgtk-3.so.0"`,
		"gdk_display_get_default",
		"gdk_wayland_display_prefers_ssd",
		"purego.Dlopen",
		"purego.RegisterLibFunc",
		"purego.Dlsym",
	} {
		if strings.Contains(text, banned) {
			t.Fatalf("windowframe_linux.go must not contain %s in the GTK 4 process (issue #207)", banned)
		}
	}
	if strings.Contains(text, `"github.com/ebitengine/purego"`) {
		t.Fatal("windowframe_linux.go must not import purego after removing the GDK 3 probe")
	}
}

//go:build linux && !android

package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLinuxStartupDialog(t *testing.T) {
	message := formatStartupErrorMessage("run", errors.New("GTK 4.6.9 is too old: MyGo needs GTK 4.14 or later"), "/tmp/a & <b>/crash.log")
	for _, tc := range []struct {
		name, display, wayland string
		helpers                []string
		want                   string
	}{
		{"X11", ":1", "", []string{"zenity", "kdialog"}, "zenity"},
		{"Wayland", "", "wayland-0", []string{"kdialog"}, "kdialog"},
		{"headless", "", "", []string{"zenity", "kdialog"}, ""},
		{"no helper", ":1", "", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("PATH", dir)
			t.Setenv("DISPLAY", tc.display)
			t.Setenv("WAYLAND_DISPLAY", tc.wayland)
			for _, name := range tc.helpers {
				if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			cmd := linuxStartupDialog("ArcMD", message)
			if tc.want == "" {
				if cmd != nil {
					t.Fatalf("unexpected dialog: %v", cmd)
				}
				return
			}
			if cmd == nil || cmd.Path != filepath.Join(dir, tc.want) {
				t.Fatalf("got %v, want %s", cmd, tc.want)
			}
			switch tc.want {
			case "zenity":
				if !slices.Contains(cmd.Args, "--no-markup") || !slices.Contains(cmd.Args, "--text="+message) {
					t.Fatalf("missing plain-text diagnostic: %q", cmd.Args)
				}
			case "kdialog":
				text := cmd.Args[len(cmd.Args)-1]
				if !strings.Contains(text, "GTK 4.6.9") || !strings.Contains(text, "/tmp/a &amp; &lt;b&gt;/crash.log") {
					t.Fatalf("missing or unescaped diagnostic: %q", cmd.Args)
				}
			}
		})
	}
}

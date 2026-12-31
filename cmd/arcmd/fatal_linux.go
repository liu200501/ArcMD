//go:build linux && !android

package main

import (
	"html"
	"os"
	"os/exec"
	"strings"

	"golang.org/x/sys/unix"
)

func showStartupErrorDialog(title, message string) {
	if _, err := unix.IoctlGetTermios(int(os.Stderr.Fd()), unix.TCGETS); err == nil {
		return // The terminal already shows the error.
	}
	// The UI toolkit itself may have failed to load. Let a separate process
	// show the error without keeping ArcMD's single-instance lock alive.
	if cmd := linuxStartupDialog(title, message); cmd != nil && cmd.Start() == nil {
		_ = cmd.Process.Release()
	}
}

func linuxStartupDialog(title, message string) *exec.Cmd {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return nil
	}
	if path, err := exec.LookPath("zenity"); err == nil {
		return exec.Command(path, "--error", "--no-markup", "--title="+title, "--text="+message)
	}
	if path, err := exec.LookPath("kdialog"); err == nil {
		// Qt can interpret markup in error messages and file names.
		text := strings.ReplaceAll(html.EscapeString(message), "\n", "<br>")
		return exec.Command(path, "--title", title, "--error", "<qt>"+text+"</qt>")
	}
	return nil
}

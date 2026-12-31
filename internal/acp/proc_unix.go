//go:build !windows

package acp

import (
	"io/fs"
	"os"
	"syscall"
)

// sysProcAttr isolates the ACP subprocess in its own session and process group
// so child tools calling kill(0, SIGTERM) cannot signal ArcMD itself.
func sysProcAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }

func terminate(p *os.Process) error { return p.Signal(syscall.SIGTERM) }

func forceKill(p *os.Process) error { return p.Kill() }

func isExecutable(st fs.FileInfo) bool { return st.Mode()&0o111 != 0 }

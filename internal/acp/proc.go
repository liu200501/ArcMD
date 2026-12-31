// Copyright (c) 2025-2026 yetone (MIT License, adapted from github.com/yetone/alma)
// Copyright (c) 2026 ArcMD contributors

package acp

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// AgentProcess represents a running local ACP subprocess.
type AgentProcess struct {
	Stdout     io.ReadCloser
	Stdin      io.WriteCloser
	PID        int
	Exited     <-chan struct{}
	ExitStatus func() (code int, signal string)
	Kill       func() error
}

// SpawnFunc launches an external ACP agent process.
type SpawnFunc func(command string, args []string, cwd string, env []string, stderr io.Writer) (*AgentProcess, error)

// SpawnError wraps a process creation failure (such as binary not found).
type SpawnError struct {
	Command string
	Err     error
}

func (e *SpawnError) Error() string {
	return fmt.Sprintf("could not start %q: %v", e.Command, e.Err)
}

func (e *SpawnError) Unwrap() error { return e.Err }

// MergeEnv overlays overrides onto base environment variables (comparing keys
// case-insensitively on Windows). An empty string value sets KEY="", while new
// keys are appended in deterministic sorted order.
func MergeEnv(base []string, overrides map[string]string) []string {
	norm := func(k string) string {
		if runtime.GOOS == "windows" {
			return strings.ToUpper(k)
		}
		return k
	}
	byNorm := make(map[string]string, len(overrides))
	for k := range overrides {
		byNorm[norm(k)] = k
	}
	out := make([]string, 0, len(base)+len(overrides))
	seen := make(map[string]bool, len(overrides))
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		nk := norm(k)
		if origKey, has := byNorm[nk]; has {
			if !seen[nk] {
				out = append(out, k+"="+overrides[origKey])
				seen[nk] = true
			}
			continue
		}
		out = append(out, kv)
	}
	var extra []string
	for k := range overrides {
		if !seen[norm(k)] {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	for _, k := range extra {
		out = append(out, k+"="+overrides[k])
	}
	return out
}

func envValue(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		k, v, _ := strings.Cut(env[i], "=")
		if k == key || (runtime.GOOS == "windows" && strings.EqualFold(k, key)) {
			return v
		}
	}
	return ""
}

// LookPath resolves command using the child's PATH environment variable.
func LookPath(command string, env []string) (string, error) {
	if strings.ContainsAny(command, `/\`) {
		if st, err := os.Stat(command); err == nil && !st.IsDir() {
			return command, nil
		}
		return "", &exec.Error{Name: command, Err: exec.ErrNotFound}
	}
	exts := []string{""}
	if runtime.GOOS == "windows" && filepath.Ext(command) == "" {
		exts = []string{".exe", ".com", ".cmd", ".bat"}
	}
	for _, dir := range filepath.SplitList(envValue(env, "PATH")) {
		if dir == "" {
			dir = "."
		}
		for _, ext := range exts {
			p := filepath.Join(dir, command+ext)
			if st, err := os.Stat(p); err == nil && !st.IsDir() && isExecutable(st) {
				return p, nil
			}
		}
	}
	return "", &exec.Error{Name: command, Err: exec.ErrNotFound}
}

// SpawnProcess starts an ACP agent subprocess with piped stdin/stdout, hidden
// console window on Windows, and isolated session group on Unix.
func SpawnProcess(command string, args []string, cwd string, env []string, stderr io.Writer) (*AgentProcess, error) {
	path, err := LookPath(command, env)
	if err != nil {
		return nil, &SpawnError{Command: command, Err: err}
	}
	cmd := &exec.Cmd{
		Path:      path,
		Args:      append([]string{command}, args...),
		Dir:       cwd,
		Env:       env,
		Stderr:    stderr,
		WaitDelay: 2 * time.Second,
	}
	cmd.SysProcAttr = sysProcAttr()

	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, &SpawnError{Command: command, Err: err}
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		return nil, &SpawnError{Command: command, Err: err}
	}
	cmd.Stdin, cmd.Stdout = inR, outW
	if err := cmd.Start(); err != nil {
		inR.Close()
		inW.Close()
		outR.Close()
		outW.Close()
		return nil, &SpawnError{Command: command, Err: err}
	}
	inR.Close()
	outW.Close()

	exited := make(chan struct{})
	code, sig := -1, ""
	go func() {
		_ = cmd.Wait()
		if ps := cmd.ProcessState; ps != nil {
			if code = ps.ExitCode(); code < 0 {
				sig = strings.TrimPrefix(ps.String(), "signal: ")
			}
		}
		close(exited)
	}()

	proc := cmd.Process
	return &AgentProcess{
		Stdout: outR,
		Stdin:  inW,
		PID:    proc.Pid,
		Exited: exited,
		ExitStatus: func() (int, string) {
			<-exited
			return code, sig
		},
		Kill: func() error {
			_ = inW.Close()
			if err := terminate(proc); err != nil && !errors.Is(err, os.ErrProcessDone) {
				return err
			}
			select {
			case <-exited:
			case <-time.After(1500 * time.Millisecond):
				_ = forceKill(proc)
			}
			return nil
		},
	}, nil
}

// stderrRing retains the trailing 64 KiB of agent stderr output for diagnostics.
type stderrRing struct {
	mu  sync.Mutex
	buf []byte
}

func (b *stderrRing) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	const limit = 64 << 10
	if len(b.buf) > limit {
		b.buf = append([]byte(nil), b.buf[len(b.buf)-limit:]...)
	}
	return len(p), nil
}

func (b *stderrRing) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

var ansiEscapeRE = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

// StartupErrorText extracts a concise human-readable failure message from
// trailing stderr lines emitted by a failed ACP subprocess.
func StartupErrorText(stderr string) string {
	clean := ansiEscapeRE.ReplaceAllString(stderr, "")
	lines := strings.Split(strings.ReplaceAll(clean, "\r\n", "\n"), "\n")
	var kept []string
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		// Skip noisy stack-trace frames and npm notices when a main error line exists.
		if strings.HasPrefix(line, "at ") || strings.HasPrefix(lower, "npm warn") || strings.HasPrefix(lower, "npm notice") {
			continue
		}
		kept = append(kept, line)
	}
	if len(kept) == 0 {
		return ""
	}
	if len(kept) > 3 {
		kept = kept[len(kept)-3:]
	}
	msg := strings.Join(kept, " | ")
	if len(msg) > 400 {
		msg = msg[:400] + "…"
	}
	return msg
}

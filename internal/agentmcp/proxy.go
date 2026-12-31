package agentmcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
)

// Loopback proxy environment variables injected by ArcMD's ACP session manager
// when mounting `arcmd mcp` inside an external ACP agent's `mcpServers`.
const (
	EnvLoopbackAddr  = "ARCMD_ACP_MCP_ADDR"
	EnvLoopbackToken = "ARCMD_ACP_MCP_TOKEN"
)

// ResolveSessionBinary returns the concrete executable path to pass in live
// ACP `mcpServers` entries. Unlike ResolveBinaryCommand (which avoids baking
// ephemeral `go run` paths into persistent SKILL.md files), ResolveSessionBinary
// prefers companion `arcmd-cli(.exe)` or the running `arcmd` binary directly so
// ACP tool callbacks work even when `arcmd` has not been added to PATH.
func ResolveSessionBinary() string {
	exe, err := fsutil.Executable()
	if err == nil && strings.TrimSpace(exe) != "" {
		exe = strings.TrimSpace(exe)
		slash := filepath.ToSlash(exe)
		if !strings.HasSuffix(slash, ".test") && !strings.HasSuffix(slash, ".test.exe") {
			base := filepath.Base(exe)
			companion := "arcmd-cli"
			if strings.HasSuffix(strings.ToLower(base), ".exe") {
				companion = "arcmd-cli.exe"
			}
			if !strings.EqualFold(base, companion) {
				cand := filepath.Join(filepath.Dir(exe), companion)
				if fi, stErr := os.Stat(cand); stErr == nil && !fi.IsDir() {
					return cand
				}
			}
			return exe
		}
	}
	if lp, lerr := exec.LookPath("arcmd"); lerr == nil && strings.TrimSpace(lp) != "" {
		return lp
	}
	return "arcmd"
}

// ServeLoopbackProxy connects stdio (`r` and `w`) to a live in-process ACP
// ToolProxyHost listening on 127.0.0.1 (`addr`), authenticating on connect with
// `token` before streaming bidirectional MCP JSON-RPC 2.0 traffic.
func ServeLoopbackProxy(ctx context.Context, r io.Reader, w io.Writer, addr, token string) error {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return errors.New("missing loopback MCP proxy address")
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid loopback MCP proxy address %q: %w", addr, err)
	}
	ip := net.ParseIP(host)
	if !strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("refusing non-loopback MCP proxy address %q", addr)
	}

	dialer := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()

	hs, err := json.Marshal(map[string]string{"arcmdToken": token})
	if err != nil {
		return err
	}
	if _, err := conn.Write(append(hs, '\n')); err != nil {
		return err
	}

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()

	// Forward stdin -> TCP in background; close write half on stdin EOF.
	go func() {
		_, _ = io.Copy(conn, r)
		if tc, ok := conn.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()

	// Forward TCP -> stdout until server closes or ctx is cancelled.
	_, copyErr := io.Copy(w, conn)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return copyErr
}

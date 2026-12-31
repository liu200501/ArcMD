package acp

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/agent"
)

func TestACPReviewDetectLaunch(t *testing.T) {
	t.Chdir(t.TempDir())
	const dir = "."
	host := Host{GOOS: "darwin", Getenv: func(k string) string {
		if k == "PATH" {
			return dir
		}
		return ""
	}}
	for _, id := range []string{PresetCodex, PresetClaudeCode} {
		name := map[string]string{PresetCodex: "codex", PresetClaudeCode: "claude"}[id]
		if err := os.WriteFile(filepath.Join(dir, name), []byte("example"), 0o755); err != nil {
			t.Fatal(err)
		}
		status := host.DetectPresets()[id]
		resolved := host.ResolveLaunch(id, "", nil)
		if status.NativeBin != "" || resolved.Launcher != "npx" || status.HasNpx || status.Ready {
			t.Errorf("%s marked native even though launch needs missing npx", id)
		}
	}
}

func TestACPReviewFailedModelSwitch(t *testing.T) {
	host := Host{GOOS: "darwin"}
	cfg := RunConfig{Host: host, SpaceID: "space", ConversationID: "conversation", PresetID: PresetCustom, Command: "/example", Model: "wanted", History: []agent.Message{{Role: agent.User, Text: "example"}}}
	server, client := net.Pipe()
	defer client.Close()
	defer server.Close()
	switched := make(chan bool, 1)
	prompted := make(chan bool, 1)
	peer := NewConnection(server, server, func(ctx context.Context, method string, _ json.RawMessage) (any, error) {
		switch method {
		case MethodSessionSetModel:
			switched <- true
			return nil, InternalError("model not found")
		case MethodSessionPrompt:
			prompted <- true
			return map[string]any{"stopReason": "end_turn"}, nil
		case MethodSessionClose:
			return map[string]any{}, nil
		}
		return nil, MethodNotFound(method)
	}, nil)
	proxy, err := NewToolProxyHost(nil)
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager()
	defer m.CloseAll()
	m.sessions[sessionMapKey(cfg.SpaceID, cfg.ConversationID)] = &liveSession{
		sessionID: "example", proxy: proxy, sig: configSignature(cfg, host.ResolveLaunch(cfg.PresetID, cfg.Command, cfg.Args)),
		proc:   &AgentProcess{Stdin: client, Stdout: client, Exited: peer.Done(), Kill: server.Close},
		client: NewClient(client, client, ClientCallbacks{}),
	}
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	_, err = m.Run(ctx, cfg, nil)
	if len(switched) == 0 {
		t.Fatal("did not attempt model switch")
	}
	if err == nil || len(prompted) > 0 {
		t.Error("agent refused to switch models but received the prompt and the turn returned success")
	}
}

func TestACPNpxVersionsAndDetection(t *testing.T) {
	t.Chdir(t.TempDir())
	const dir = "."
	if err := os.WriteFile(filepath.Join(dir, "npx"), []byte("example"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := Host{GOOS: "darwin", Getenv: func(k string) string {
		if k == "PATH" {
			return dir
		}
		return ""
	}}
	status := h.DetectPresets()
	for _, p := range Presets {
		if p.PackageName == "" {
			if status[p.ID].HasNpx {
				t.Errorf("unexpected npx fallback for %q", p.ID)
			}
			continue
		}
		resolved := h.ResolveLaunch(p.ID, "", nil)
		if p.NpxVersion == "" || p.NpxVersion == "latest" || resolved.Launcher != "npx" || len(resolved.Args) < 2 || resolved.Args[1] != p.PackageName+"@"+p.NpxVersion || !status[p.ID].Ready || !status[p.ID].HasNpx {
			t.Errorf("bad npx preset %q: %+v, %+v", p.ID, resolved, status[p.ID])
		}
	}
}

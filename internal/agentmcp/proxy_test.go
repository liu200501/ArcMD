package agentmcp_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/acp"
	"github.com/Ciao1019/ArcMD/internal/agent"
	"github.com/Ciao1019/ArcMD/internal/agentmcp"
)

func TestServeLoopbackProxyWithACPToolProxyHost(t *testing.T) {
	imgBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	host, err := acp.NewToolProxyHost([]agent.Tool{
		{
			Spec: agent.ToolSpec{
				Name:        agent.ToolRead,
				Description: "Read space note",
				Parameters:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`),
			},
			Run: func(_ context.Context, raw json.RawMessage) (string, error) {
				var a struct {
					Path string `json:"path"`
				}
				_ = json.Unmarshal(raw, &a)
				return "1→# Title of " + a.Path, nil
			},
		},
		{
			Spec: agent.ToolSpec{
				Name:        agent.ToolReadImage,
				Description: "Read image",
				Parameters:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`),
			},
			RunResult: func(_ context.Context, _ json.RawMessage) (agent.ToolResult, error) {
				return agent.ToolResult{
					Text:   "Image diagram.png (100x80)",
					Images: []agent.Image{{MIMEType: "image/png", Data: imgBytes}},
				}, nil
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()

	addr, token, err := host.Start()
	if err != nil {
		t.Fatal(err)
	}

	// 1. Non-loopback rejection check.
	if err := agentmcp.ServeLoopbackProxy(context.Background(), strings.NewReader(""), io.Discard, "8.8.8.8:9999", token); err == nil {
		t.Fatal("expected non-loopback address to be rejected")
	}

	// 2. Wrong token closes immediately without exposing tools.
	badInR, badInW := io.Pipe()
	badOutR, badOutW := io.Pipe()
	go func() {
		_ = agentmcp.ServeLoopbackProxy(context.Background(), badInR, badOutW, addr, "wrong-token")
		_ = badOutW.Close()
	}()
	_, _ = badInW.Write([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n"))
	_ = badInW.Close()
	badBytes, _ := io.ReadAll(badOutR)
	if len(badBytes) != 0 {
		t.Fatalf("expected zero output for wrong token, got %q", string(badBytes))
	}

	// 3. Valid token full MCP round-trip (initialize -> tools/list -> tools/call text & image -> SetTools hot-swap).
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_ = agentmcp.ServeLoopbackProxy(ctx, inR, outW, addr, token)
		_ = outW.Close()
	}()

	br := bufio.NewReader(outR)
	sendAndRead := func(payload string) map[string]any {
		t.Helper()
		if _, err := inW.Write([]byte(payload + "\n")); err != nil {
			t.Fatal(err)
		}
		line, err := br.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		if err := json.Unmarshal(line, &out); err != nil {
			t.Fatalf("bad json %q: %v", string(line), err)
		}
		return out
	}

	initOut := sendAndRead(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`)
	if initOut["result"] == nil {
		t.Fatalf("expected initialize result, got %#v", initOut)
	}

	listOut := sendAndRead(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	resMap, _ := listOut["result"].(map[string]any)
	toolsArr, _ := resMap["tools"].([]any)
	if len(toolsArr) != 2 {
		t.Fatalf("expected 2 tools listed, got %#v", listOut)
	}

	readOut := sendAndRead(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"read","arguments":{"path":"Notes.md"}}}`)
	rawRead, _ := json.Marshal(readOut)
	if !strings.Contains(string(rawRead), "1→# Title of Notes.md") {
		t.Fatalf("unexpected read tool output: %s", rawRead)
	}

	imgOut := sendAndRead(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"read_image","arguments":{"path":"diagram.png"}}}`)
	rawImg, _ := json.Marshal(imgOut)
	if !strings.Contains(string(rawImg), `"type":"image"`) || !strings.Contains(string(rawImg), `"mimeType":"image/png"`) {
		t.Fatalf("expected multimodal image content block, got %s", rawImg)
	}

	// Hot-swap tools to empty (e.g. ModeAsk restricting write tools) -> emits notifications/tools/list_changed!
	host.SetTools(nil)
	noteLine, err := br.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(noteLine), "notifications/tools/list_changed") {
		t.Fatalf("expected tools/list_changed notification, got %q", string(noteLine))
	}
}

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/acp"
	"github.com/Ciao1019/ArcMD/internal/agentmcp"
	"github.com/Ciao1019/ArcMD/internal/app"
	"github.com/Ciao1019/ArcMD/internal/prefs"
)

// A question asked in the terminal searches, reads and answers, and the
// answer's citations are checked against the documents.
func TestAsk(t *testing.T) {
	dir := t.TempDir()
	spaceDir := filepath.Join(dir, "工作")
	os.MkdirAll(spaceDir, 0o755)
	os.WriteFile(filepath.Join(spaceDir, "评审.md"), []byte("# 评审纪要\n\n决定延期发布，原因是支付联调未完成。\n"), 0o644)
	var step atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []map[string]any `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "text/event-stream")
		switch step.Add(1) {
		case 1:
			fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"grep","arguments":"{\"pattern\":\"延期\"}"}}]},"finish_reason":"tool_calls"}]}`+"\n\n")
		case 2:
			last := req.Messages[len(req.Messages)-1]
			if !strings.Contains(fmt.Sprint(last["content"]), "评审.md:3:决定延期发布") {
				t.Errorf("the grep result did not reach the model: %v", last)
			}
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"因为支付联调 [评审.md#L3]，另见 [不存在.md#L1]。"},"finish_reason":"stop"}]}`+"\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	t.Setenv("ARCMD_AI_KEY", "")
	var out, errOut bytes.Buffer
	cfg := app.Config{ConfigDir: filepath.Join(dir, "config")}
	code := ask([]string{"-space", spaceDir, "-base-url", "http://127.0.0.1:" + strings.Split(srv.URL, ":")[2], "-model", "m", "为什么延期？"}, cfg, &out, &errOut)
	if code != 3 {
		t.Fatalf("exit %d, stderr:\n%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "因为支付联调 [评审.md#L3]") {
		t.Fatalf("answer: %q", out.String())
	}
	for _, want := range []string{`→ grep {"pattern":"延期"}`, "← 1 matches in 1 documents.", "1 tool calls, 2 model steps", "✗ [不存在.md#L1]"} {
		if !strings.Contains(errOut.String(), want) {
			t.Errorf("stderr lacks %q:\n%s", want, errOut.String())
		}
	}
	if strings.Contains(errOut.String(), "✗ [评审.md") {
		t.Errorf("a good citation was refused:\n%s", errOut.String())
	}
	errOut.Reset()
	if code := ask([]string{"-space", spaceDir, "q"}, cfg, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "cannot ask") {
		t.Fatalf("without settings: %d %s", code, errOut.String())
	}
}

func TestAskProtocolOverrides(t *testing.T) {
	for _, tc := range []struct{ name, env, flag, path string }{
		{"saved", "", "", "/responses"},
		{"environment", "chat-completions", "", "/chat/completions"},
		{"flag", "chat-completions", "responses", "/responses"},
		{"anthropic_flag", "chat-completions", "anthropic", "/v1/messages"},
		{"automatic", "responses", "auto", "/chat/completions"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "prefs.json"), []byte(`{"version":1,"ai":{"protocol":"responses"}}`), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("ARCMD_AI_PROTOCOL", tc.env)
			t.Setenv("ARCMD_AI_KEY", "")
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.path {
					t.Errorf("got %s, want %s", r.URL.Path, tc.path)
				}
				switch r.URL.Path {
				case "/responses":
					fmt.Fprintln(w, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]}}`)
				case "/v1/messages":
					fmt.Fprintln(w, `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":"ok"}}`)
					fmt.Fprintln(w, `data: {"type":"message_stop"}`)
				default:
					fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`)
				}
			}))
			defer server.Close()
			args := []string{"-space", dir, "-base-url", server.URL, "-model", "gpt-6.2-sol"}
			if tc.flag != "" {
				args = append(args, "-protocol", tc.flag)
			}
			var stdout, stderr bytes.Buffer
			if exit := ask(append(args, "q"), app.Config{ConfigDir: dir}, &stdout, &stderr); exit != 0 || strings.TrimSpace(stdout.String()) != "ok" {
				t.Fatalf("exit %d: %s / %s", exit, &stdout, &stderr)
			}
		})
	}
}

func TestHelperCLIFakeACPAgent(t *testing.T) {
	if os.Getenv("ARCMD_TEST_CLI_ACP") != "1" {
		return
	}
	var mcpAddr, mcpToken string
	var conn *acp.Connection
	conn = acp.NewConnection(os.Stdin, os.Stdout, func(ctx context.Context, method string, params json.RawMessage) (any, error) {
		switch method {
		case acp.MethodInitialize:
			return map[string]any{
				"protocolVersion": acp.ProtocolVersion,
				"agentInfo":       map[string]any{"name": "cli-fake-acp", "version": "1.0"},
			}, nil
		case acp.MethodSessionNew:
			var p struct {
				MCPServers []map[string]any `json:"mcpServers"`
			}
			_ = json.Unmarshal(params, &p)
			for _, srv := range p.MCPServers {
				if envs, ok := srv["env"].([]any); ok {
					for _, e := range envs {
						em, _ := e.(map[string]any)
						switch em["name"] {
						case acp.EnvMCPProxyAddr:
							mcpAddr, _ = em["value"].(string)
						case acp.EnvMCPProxyToken:
							mcpToken, _ = em["value"].(string)
						}
					}
				}
			}
			return map[string]any{"sessionId": "ses_cli_1"}, nil
		case acp.MethodSessionPrompt:
			// Invoke grep through ServeLoopbackProxy -> ToolProxyHost!
			inR, inW := io.Pipe()
			outR, outW := io.Pipe()
			pctx, pcancel := context.WithCancel(ctx)
			defer pcancel()
			go func() {
				_ = agentmcp.ServeLoopbackProxy(pctx, inR, outW, mcpAddr, mcpToken)
				_ = outW.Close()
			}()
			_, _ = inW.Write([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"grep","arguments":{"pattern":"延期"}}}` + "\n"))
			_ = inW.Close()
			respBytes, _ := io.ReadAll(outR)
			var mcpResp struct {
				Result struct {
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"result"`
			}
			grepOut := string(respBytes)
			if json.Unmarshal(bytes.TrimSpace(respBytes), &mcpResp) == nil && len(mcpResp.Result.Content) > 0 {
				grepOut = mcpResp.Result.Content[0].Text
			}

			_ = conn.SendNotification(acp.MethodSessionUpdate, map[string]any{
				"sessionId": "ses_cli_1",
				"update": map[string]any{
					"sessionUpdate": "tool_call",
					"toolCallId":    "c1",
					"title":         "mcp__arcmd__grep",
					"status":        "completed",
					"rawInput":      map[string]any{"pattern": "延期"},
					"rawOutput":     grepOut,
				},
			})
			_ = conn.SendNotification(acp.MethodSessionUpdate, map[string]any{
				"sessionId": "ses_cli_1",
				"update": map[string]any{
					"sessionUpdate": "agent_message_chunk",
					"content":       map[string]any{"type": "text", "text": "经 ACP 查询，原因是支付联调 [评审.md#L3]。"},
				},
			})
			return map[string]any{"stopReason": "end_turn"}, nil
		case acp.MethodSessionClose:
			return map[string]any{}, nil
		}
		return nil, acp.MethodNotFound(method)
	}, nil)
	<-conn.Done()
	os.Exit(0)
}

func TestAskViaACPBackend(t *testing.T) {
	dir := t.TempDir()
	spaceDir := filepath.Join(dir, "工作")
	if err := os.MkdirAll(spaceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(spaceDir, "评审.md"), []byte("# 评审纪要\n\n决定延期发布，原因是支付联调未完成。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARCMD_TEST_CLI_ACP", "1")

	var out, errOut bytes.Buffer
	cfg := app.Config{ConfigDir: filepath.Join(dir, "config")}
	code := ask([]string{
		"-v",
		"-space", spaceDir,
		"-backend", "acp",
		"-acp", exe,
		"-acp-args", "-test.run=^TestHelperCLIFakeACPAgent$",
		"为什么延期？",
	}, cfg, &out, &errOut)
	if code != 0 {
		t.Fatalf("ask via ACP exited %d; stdout=%q stderr=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "原因是支付联调 [评审.md#L3]") {
		t.Fatalf("unexpected ACP stdout: %q", out.String())
	}
	if !strings.Contains(errOut.String(), `→ grep {"pattern":"延期"}`) || !strings.Contains(errOut.String(), "评审.md:3:决定延期发布") {
		t.Fatalf("expected grep tool trace and spacefs match in stderr, got:\n%s", errOut.String())
	}
}

func TestACPCommandOverrideIsolation(t *testing.T) {
	ai := prefs.AI{ACPPreset: acp.PresetCodex, ACPArgs: []string{"--saved"}, ACPModel: "model", ACPEffort: "high", ACPAuthMethod: "chatgpt", ACPEnv: map[string]string{"PROFILE": "saved"}}
	for _, target := range []string{acp.PresetClaudeCode, "/example/custom-agent"} {
		got := acpTargetSettings(ai, target, "--override")
		if got.ACPModel != "" || got.ACPEffort != "" || got.ACPAuthMethod != "" || got.ACPEnv != nil || strings.Join(got.ACPArgs, " ") != "--override" {
			t.Fatalf("settings from another preset were reused for %q", target)
		}
	}
	ai.ACPPreset, ai.ACPCommand = acp.PresetCustom, "/example/saved"
	if acpTargetSettings(ai, "/example/other", "").ACPEnv != nil {
		t.Fatal("different custom command inherited the environment")
	}
	if acpTargetSettings(ai, "", "").ACPEnv["PROFILE"] != "saved" {
		t.Fatal("default target lost its configuration")
	}
}

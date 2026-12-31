package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/agent"
)

// TestHelperFakeACPAgent runs inside a spawned subprocess when
// ARCMD_TEST_FAKE_ACP=1 is set in the child environment.
func TestHelperFakeACPAgent(t *testing.T) {
	if os.Getenv("ARCMD_TEST_FAKE_ACP") != "1" {
		return
	}
	runFakeACPAgentProcess()
	os.Exit(0)
}

func runFakeACPAgentProcess() {
	scenario := os.Getenv("ARCMD_FAKE_SCENARIO")
	failMarker := os.Getenv("ARCMD_FAKE_FAIL_ONCE_FILE")
	if failMarker != "" {
		if _, err := os.Stat(failMarker); os.IsNotExist(err) {
			_ = os.WriteFile(failMarker, []byte("failed-once"), 0o600)
			fmt.Fprintln(os.Stderr, "Error: corrupt npx cache on first launch")
			os.Exit(1)
		}
	}

	var mcpAddr, mcpToken string
	currentModel := "sonnet-4"
	currentEffort := "medium"
	turnCount := 0
	cancelCh := make(chan struct{}, 1)

	var conn *Connection
	conn = NewConnection(os.Stdin, os.Stdout, func(ctx context.Context, method string, params json.RawMessage) (any, error) {
		switch method {
		case MethodInitialize:
			sysCaps := map[string]any{}
			agentName := "fake-acp-agent"
			switch scenario {
			case "claude-meta":
				agentName = "acp-extension-claude"
			case "agy-meta":
				sysCaps["_meta"] = map[string]any{
					"antigravity": map[string]any{
						"systemPrompt": map[string]any{"append": true},
					},
				}
			default:
				sysCaps["sessionCapabilities"] = map[string]any{
					"systemPrompt": map[string]any{},
					"resume":       map[string]any{},
				}
			}
			return map[string]any{
				"protocolVersion":   ProtocolVersion,
				"agentInfo":         map[string]any{"name": agentName, "version": "0.1.0"},
				"agentCapabilities": sysCaps,
			}, nil

		case MethodAuthenticate:
			return map[string]any{}, nil

		case MethodSessionNew:
			var p struct {
				Cwd        string           `json:"cwd"`
				MCPServers []map[string]any `json:"mcpServers"`
			}
			_ = json.Unmarshal(params, &p)
			for _, srv := range p.MCPServers {
				if envs, ok := srv["env"].([]any); ok {
					for _, rawEnv := range envs {
						em, _ := rawEnv.(map[string]any)
						switch em["name"] {
						case EnvMCPProxyAddr:
							mcpAddr, _ = em["value"].(string)
						case EnvMCPProxyToken:
							mcpToken, _ = em["value"].(string)
						}
					}
				}
			}
			return buildFakeSessionResponse("ses_fake_1", currentModel, currentEffort), nil

		case MethodSessionSetConfigOption:
			var p struct {
				ConfigID string `json:"configId"`
				Value    string `json:"value"`
			}
			_ = json.Unmarshal(params, &p)
			switch p.ConfigID {
			case "model":
				currentModel = p.Value
			case "reasoning_effort":
				currentEffort = p.Value
			}
			return buildFakeSessionResponse("ses_fake_1", currentModel, currentEffort), nil

		case MethodSessionClose:
			return map[string]any{}, nil

		case MethodSessionPrompt:
			turnCount++
			if scenario == "block-until-cancel" {
				_ = conn.SendNotification(MethodSessionUpdate, map[string]any{
					"sessionId": "ses_fake_1",
					"update": map[string]any{
						"sessionUpdate": "agent_thought_chunk",
						"content":       map[string]any{"type": "text", "text": "thinking..."},
					},
				})
				<-cancelCh
				return map[string]any{"stopReason": "cancelled"}, nil
			}

			// 1. Stream reasoning chunk.
			_ = conn.SendNotification(MethodSessionUpdate, map[string]any{
				"sessionId": "ses_fake_1",
				"update": map[string]any{
					"sessionUpdate": "agent_thought_chunk",
					"content":       map[string]any{"type": "text", "text": "Checking space notes"},
				},
			})

			// 2. Call back into ArcMD's loopback MCP ToolProxyHost if configured.
			readOut := ""
			if mcpAddr != "" && mcpToken != "" {
				readOut = callLoopbackMCPRead(mcpAddr, mcpToken, "Plans/one.md")
			}
			_ = conn.SendNotification(MethodSessionUpdate, map[string]any{
				"sessionId": "ses_fake_1",
				"update": map[string]any{
					"sessionUpdate": "tool_call",
					"toolCallId":    fmt.Sprintf("call_%d", turnCount),
					"title":         "mcp__arcmd__read",
					"status":        "in_progress",
					"rawInput":      map[string]any{"path": "Plans/one.md", "start_line": 1, "end_line": 3},
				},
			})
			_ = conn.SendNotification(MethodSessionUpdate, map[string]any{
				"sessionId": "ses_fake_1",
				"update": map[string]any{
					"sessionUpdate": "tool_call_update",
					"toolCallId":    fmt.Sprintf("call_%d", turnCount),
					"title":         "mcp__arcmd__read",
					"status":        "completed",
					"rawOutput":     readOut,
				},
			})

			// 3. Optional permission & elicitation roundtrip.
			permStatus := ""
			if scenario == "permission-and-question" {
				var permResp map[string]any
				_ = conn.SendRequest(ctx, MethodSessionRequestPermission, map[string]any{
					"sessionId": "ses_fake_1",
					"toolCall": map[string]any{
						"toolCallId": "perm_1",
						"title":      "Bash",
						"kind":       "execute",
						"rawInput":   map[string]any{"command": "ls"},
					},
					"options": []any{
						map[string]any{"optionId": "opt_once", "kind": "allow_once"},
						map[string]any{"optionId": "opt_always", "kind": "allow_always"},
						map[string]any{"optionId": "opt_reject", "kind": "reject_once"},
					},
				}, &permResp)
				if oc, ok := permResp["outcome"].(map[string]any); ok {
					permStatus, _ = oc["optionId"].(string)
				}

				var elicitResp map[string]any
				_ = conn.SendRequest(ctx, MethodElicitationCreate, map[string]any{
					"mode":    "form",
					"message": "Which section should I summarize?",
					"requestedSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"section": map[string]any{
								"type": "string",
								"enum": []any{"Overview", "Timeline"},
							},
						},
					},
				}, &elicitResp)
				if content, ok := elicitResp["content"].(map[string]any); ok {
					if sec, _ := content["section"].(string); sec != "" {
						permStatus += ":" + sec
					}
				}
			}

			answerText := fmt.Sprintf("Turn %d (%s/%s): read=%s perm=%s [Plans/one.md#L1]", turnCount, currentModel, currentEffort, strings.TrimSpace(readOut), permStatus)
			_ = conn.SendNotification(MethodSessionUpdate, map[string]any{
				"sessionId": "ses_fake_1",
				"update": map[string]any{
					"sessionUpdate": "agent_message_chunk",
					"content":       map[string]any{"type": "text", "text": answerText},
				},
			})

			return map[string]any{
				"stopReason": "end_turn",
				"usage": map[string]any{
					"inputTokens":  120,
					"outputTokens": 45,
				},
			}, nil
		}
		return nil, MethodNotFound(method)
	}, func(_ context.Context, method string, _ json.RawMessage) error {
		if method == MethodSessionCancel {
			select {
			case cancelCh <- struct{}{}:
			default:
			}
		}
		return nil
	})
	<-conn.Done()
}

func buildFakeSessionResponse(sessionID, model, effort string) map[string]any {
	efforts := []any{
		map[string]any{"value": "low"},
		map[string]any{"value": "medium"},
		map[string]any{"value": "high"},
	}
	if model == "opus-4" {
		efforts = append(efforts, map[string]any{"value": "xhigh"})
	}
	opts := []any{
		map[string]any{
			"id":           "model",
			"category":     "model",
			"type":         "select",
			"currentValue": model,
			"options": []any{
				map[string]any{"value": "sonnet-4"},
				map[string]any{"value": "opus-4"},
			},
		},
		map[string]any{
			"id":           "reasoning_effort",
			"category":     "thought_level",
			"type":         "select",
			"currentValue": effort,
			"options":      efforts,
		},
	}
	if model == "opus-4" {
		opts = append(opts, map[string]any{
			"id":           "fast",
			"type":         "boolean",
			"currentValue": false,
		})
	}
	return map[string]any{
		"sessionId":     sessionID,
		"configOptions": opts,
	}
}

func callLoopbackMCPRead(addr, token, docPath string) string {
	c, err := net.Dial("tcp", addr)
	if err != nil {
		return "dial-err:" + err.Error()
	}
	defer c.Close()

	hs, _ := json.Marshal(map[string]string{"arcmdToken": token})
	_, _ = c.Write(append(hs, '\n'))

	callReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "read",
			"arguments": map[string]any{"path": docPath},
		},
	})
	_, _ = c.Write(append(callReq, '\n'))

	br := bufio.NewReader(c)
	line, err := br.ReadBytes('\n')
	if err != nil {
		return "read-err:" + err.Error()
	}
	var resp struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if json.Unmarshal(line, &resp) == nil && len(resp.Result.Content) > 0 {
		return resp.Result.Content[0].Text
	}
	return string(bytes.TrimSpace(line))
}

func testFakeBinary(t *testing.T) (string, []string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe, []string{"-test.run=^TestHelperFakeACPAgent$"}
}

func TestPresetsAndHostLaunchResolution(t *testing.T) {
	if len(Presets) != 9 { // 8 built-ins + custom
		t.Fatalf("expected 9 presets (8 built-ins + custom), got %d", len(Presets))
	}

	// A synthetic Unix PATH must not contain a Windows drive separator.
	t.Chdir(t.TempDir())
	home := "home"
	nvmBin := filepath.Join(home, ".nvm", "versions", "node", "v22.14.0", "bin")
	localBin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(nvmBin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(localBin, 0o755); err != nil {
		t.Fatal(err)
	}

	// Write a fake npx in nvmBin and a fake native Mach-O agy binary in localBin,
	// plus an Electron IDE agy shim in /ide-bin to verify it is skipped.
	npxFile := filepath.Join(nvmBin, "npx")
	if err := os.WriteFile(npxFile, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ideDir := filepath.Join(home, "ide-bin")
	if err := os.MkdirAll(ideDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ideDir, "agy"), []byte("#!/bin/sh\nELECTRON_RUN_AS_NODE=1 exec node cli.js\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	nativeAgy := filepath.Join(localBin, "agy")
	if err := os.WriteFile(nativeAgy, []byte{0xcf, 0xfa, 0xed, 0xfe, 0x00}, 0o755); err != nil {
		t.Fatal(err)
	}

	// Also write a deprecated Zed codex-acp shim to verify fallback to the pinned Codex adapter via npx.
	legacyCodex := filepath.Join(nvmBin, "codex-acp")
	if err := os.WriteFile(legacyCodex, []byte("#!/bin/sh\n# @zed-industries/codex-acp\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	h := Host{
		GOOS:     "darwin",
		Home:     home,
		CacheDir: filepath.Join(home, "cache"),
		Getenv: func(k string) string {
			switch k {
			case "PATH":
				return ideDir + ":/usr/bin"
			case "CLAUDECODE":
				return "1"
			}
			return ""
		},
		Environ: func() []string { return []string{"PATH=" + ideDir + ":/usr/bin", "CLAUDECODE=1"} },
	}

	// 1. AugmentedPath finds nvmBin and localBin.
	_, augPath := h.AugmentedPath()
	if !strings.Contains(augPath, nvmBin) || !strings.Contains(augPath, localBin) {
		t.Fatalf("AugmentedPath missing nvm/local dirs: %s", augPath)
	}

	// 2. Antigravity preset skips Electron IDE shim and selects native Mach-O agy.
	agyLaunch := h.ResolveLaunch(PresetAntigravity, "", nil)
	if agyLaunch.Command != nativeAgy || !slices.Equal(agyLaunch.Args, []string{"acp"}) {
		t.Fatalf("unexpected agy launch: %+v", agyLaunch)
	}

	// 3. Codex preset skips deprecated @zed-industries/codex-acp and falls back to the pinned Codex adapter via npx.
	codexLaunch := h.ResolveLaunch(PresetCodex, "", nil)
	if codexLaunch.Launcher != "npx" || codexLaunch.Command != npxFile {
		t.Fatalf("expected npx fallback for legacy codex-acp, got %+v", codexLaunch)
	}
	if !slices.Contains(codexLaunch.Args, CodexAcpPackage+"@"+PresetOf(PresetCodex).NpxVersion) {
		t.Fatalf("expected maintained codex package in args: %+v", codexLaunch.Args)
	}

	// 4. BuildEnv scrubs CLAUDECODE and injects isolated npm cache + API key env.
	env := h.BuildEnv(PresetCodex, codexLaunch, "sk-openai-123", map[string]string{"CUSTOM_FLAG": "yes"})
	if got := envValue(env, "CLAUDECODE"); got != "" {
		t.Fatalf("expected CLAUDECODE scrubbed, got %q", got)
	}
	if got := envValue(env, "OPENAI_API_KEY"); got != "sk-openai-123" {
		t.Fatalf("expected OPENAI_API_KEY injected, got %q", got)
	}
	if got := envValue(env, "npm_config_cache"); got != h.NpmCacheDir() {
		t.Fatalf("expected isolated npm_config_cache, got %q", got)
	}
}

func TestSystemPromptAndQuestionParsing(t *testing.T) {
	// 3-channel system prompt detection.
	stdInit := map[string]any{
		"agentCapabilities": map[string]any{
			"sessionCapabilities": map[string]any{"systemPrompt": map[string]any{}},
		},
	}
	if ch := DetectSystemPromptChannel(stdInit); ch != SystemPromptStandard {
		t.Fatalf("got channel %q, want standard", ch)
	}
	agyInit := map[string]any{
		"agentCapabilities": map[string]any{
			"_meta": map[string]any{"antigravity": map[string]any{"systemPrompt": map[string]any{"append": true}}},
		},
	}
	if ch := DetectSystemPromptChannel(agyInit); ch != SystemPromptAgy {
		t.Fatalf("got channel %q, want agy", ch)
	}
	claudeInit := map[string]any{
		"agentInfo": map[string]any{"name": "acp-extension-claude"},
	}
	if ch := DetectSystemPromptChannel(claudeInit); ch != SystemPromptClaude {
		t.Fatalf("got channel %q, want claude", ch)
	}

	// Elicitation parsing with wire property ordering + const/title mapping + custom field.
	elicitRaw := json.RawMessage(`{
		"mode": "form",
		"message": "Configure export",
		"requestedSchema": {
			"type": "object",
			"properties": {
				"q_format": {
					"type": "string",
					"title": "Format",
					"oneOf": [
						{"const": "1", "title": "PDF Document"},
						{"const": "2", "title": "MDZip Archive"}
					]
				},
				"q_format_other": {"type": "string"},
				"q_tags": {
					"type": "array",
					"title": "Include tags",
					"items": {"enum": ["work", "plan"]}
				}
			}
		}
	}`)
	pq := ParseElicitation(elicitRaw)
	if pq == nil || len(pq.Questions) != 2 {
		t.Fatalf("unexpected parsed elicitation: %+v", pq)
	}
	if pq.Questions[0].Options[0].Label != "PDF Document" || !pq.Questions[0].AllowCustomAnswer {
		t.Fatalf("unexpected options on q0: %+v", pq.Questions[0])
	}
	if !pq.Questions[1].MultiSelect {
		t.Fatalf("expected q1 multiSelect")
	}
	encoded := BuildElicitationContent(pq, []QuestionAnswer{
		{Selected: []string{"MDZip Archive"}},
		{Selected: []string{"work", "plan"}},
	})
	if encoded["q_format"] != "2" {
		t.Fatalf("expected wire const '2' for MDZip Archive, got %#v", encoded["q_format"])
	}

	// Codex permission-wrapped requestUserInput parsing & encoding.
	codexMeta := map[string]any{
		"codex": map[string]any{
			"requestUserInput": map[string]any{
				"questions": []any{
					map[string]any{
						"id":       "scope",
						"header":   "Scope",
						"question": "Which folder?",
						"is_other": true,
						"options": []any{
							map[string]any{"label": "Plans", "description": "Planning docs"},
						},
					},
				},
			},
		},
	}
	cpq := ParsePermissionQuestion(codexMeta)
	if cpq == nil || cpq.Source != "codex" || len(cpq.Questions) != 1 || !cpq.Questions[0].AllowCustomAnswer {
		t.Fatalf("unexpected codex permission question: %+v", cpq)
	}
	cmeta := BuildPermissionQuestionMeta(cpq, []QuestionAnswer{{Custom: "Archive/2026"}})
	rawBytes, _ := json.Marshal(cmeta)
	if !strings.Contains(string(rawBytes), `"Archive/2026"`) {
		t.Fatalf("unexpected codex answer meta: %s", rawBytes)
	}
}

func TestDiscoverModelsCapsAndNpxRetry(t *testing.T) {
	exe, baseArgs := testFakeBinary(t)
	tmp := t.TempDir()
	failOnceMarker := filepath.Join(tmp, "npx-failed-once")

	// Pretend npx is resolved by creating a fake npx symlink/wrapper or overriding Spawn.
	spawns := 0
	purged := false
	fakeNpx := filepath.Join(tmp, "npx")
	if err := os.WriteFile(fakeNpx, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	host := Host{
		GOOS:     "darwin",
		Home:     tmp,
		CacheDir: filepath.Join(tmp, "cache"),
		Getenv: func(k string) string {
			if k == "PATH" {
				return tmp
			}
			return ""
		},
		Environ: func() []string { return []string{"PATH=" + tmp} },
	}
	// Seed _npx cache dir to verify PurgeNpxCache cleans it on retry.
	npxCacheSub := filepath.Join(host.NpmCacheDir(), "_npx", "broken")
	if err := os.MkdirAll(npxCacheSub, 0o755); err != nil {
		t.Fatal(err)
	}

	res, err := Discover(context.Background(), DiscoverConfig{
		Host:     host,
		PresetID: PresetClaudeCode,
		Env: map[string]string{
			"ARCMD_TEST_FAKE_ACP":       "1",
			"ARCMD_FAKE_FAIL_ONCE_FILE": failOnceMarker,
		},
		Cwd: tmp,
		Spawn: func(_ string, _ []string, cwd string, env []string, stderr io.Writer) (*AgentProcess, error) {
			spawns++
			if spawns == 2 {
				if _, stErr := os.Stat(npxCacheSub); os.IsNotExist(stErr) {
					purged = true
				}
			}
			return SpawnProcess(exe, baseArgs, cwd, env, stderr)
		},
	})
	if err != nil {
		t.Fatalf("Discover failed: %v", err)
	}
	if spawns != 2 || !purged {
		t.Fatalf("expected 2 spawns with npx cache purge between tries, got spawns=%d purged=%v", spawns, purged)
	}
	if !slices.Equal(res.Models, []string{"sonnet-4", "opus-4"}) || res.DefaultModel != "sonnet-4" {
		t.Fatalf("unexpected discovered models: %+v", res)
	}
	opusCaps := res.Capabilities["opus-4"]
	if !slices.Contains(opusCaps.EffortLevels, "xhigh") || !opusCaps.SupportsFast {
		t.Fatalf("expected opus-4 xhigh + fast capabilities, got %+v", opusCaps)
	}
}

func TestManagerWarmSessionToolProxyPermissionsAndCancel(t *testing.T) {
	exe, baseArgs := testFakeBinary(t)
	tmp := t.TempDir()

	mgr := NewManager()
	defer mgr.CloseAll()

	makeReadTool := func(replyText string) []agent.Tool {
		return []agent.Tool{{
			Spec: agent.ToolSpec{
				Name:       agent.ToolRead,
				Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`),
			},
			Run: func(_ context.Context, _ json.RawMessage) (string, error) {
				return replyText, nil
			},
		}}
	}

	// Turn 1: ModeAsk automatically denies external Bash permission, while AskUserQuestion elicitation is answered!
	var events1 []agent.Event
	questionAsked := 0
	permAsked := 0
	added1, err := mgr.Run(context.Background(), RunConfig{
		SpaceID:        "sp1",
		ConversationID: "conv1",
		Cwd:            tmp,
		PresetID:       PresetCustom,
		Command:        exe,
		Args:           baseArgs,
		Model:          "opus-4",
		Effort:         "xhigh",
		Mode:           agent.ModeAsk,
		System:         "You are testing ArcMD Space Assistant.",
		History:        []agent.Message{{Role: agent.User, Text: "What is in Plans/one.md?"}},
		Tools:          makeReadTool("1→# One Plan"),
		Env: map[string]string{
			"ARCMD_TEST_FAKE_ACP": "1",
			"ARCMD_FAKE_SCENARIO": "permission-and-question",
		},
		OnPermission: func(_ context.Context, _ PermissionRequest) (ApprovalDecision, error) {
			permAsked++
			return ApprovalAllowOnce, nil
		},
		OnQuestion: func(_ context.Context, q *ParsedQuestion) (QuestionResponse, error) {
			questionAsked++
			return QuestionResponse{
				Action:  QuestionAccept,
				Answers: []QuestionAnswer{{Selected: []string{"Timeline"}}},
			}, nil
		},
	}, func(ev agent.Event) {
		events1 = append(events1, ev)
	})
	if err != nil {
		t.Fatalf("Turn 1 Run failed: %v", err)
	}
	if permAsked != 0 {
		t.Fatalf("ModeAsk must auto-reject external permissions without prompting UI, got permAsked=%d", permAsked)
	}
	if questionAsked != 1 {
		t.Fatalf("expected 1 elicitation question callback, got %d", questionAsked)
	}
	final1 := added1[len(added1)-1].Text
	if !strings.Contains(final1, "Turn 1 (opus-4/xhigh): read=1→# One Plan perm=opt_reject:Timeline") {
		t.Fatalf("unexpected Turn 1 reply: %q", final1)
	}
	// Verify mcp__arcmd__read was normalized to agent.ToolRead ("read") in events.
	sawNormalizedRead := false
	for _, ev := range events1 {
		if ev.Kind == agent.ToolStart && ev.Call.Name == agent.ToolRead {
			sawNormalizedRead = true
		}
	}
	if !sawNormalizedRead {
		t.Fatalf("expected mcp__arcmd__read normalized to %q in ToolStart events", agent.ToolRead)
	}

	// Turn 2 on the SAME conversation: reuses warm process (Turn 2!), hot-swaps Tools, and in ModeAssistant prompts OnPermission (the legacy session response only selects opt_once).
	added2, err := mgr.Run(context.Background(), RunConfig{
		SpaceID:        "sp1",
		ConversationID: "conv1",
		Cwd:            tmp,
		PresetID:       PresetCustom,
		Command:        exe,
		Args:           baseArgs,
		Model:          "opus-4",
		Effort:         "high",
		Mode:           agent.ModeAssistant,
		System:         "You are testing ArcMD Space Assistant.",
		History: append(append([]agent.Message{{Role: agent.User, Text: "Q1"}}, added1...),
			agent.Message{Role: agent.User, Text: "Now run in assistant mode"}),
		Tools: makeReadTool("1→# Updated Live Buffer"),
		Env: map[string]string{
			"ARCMD_TEST_FAKE_ACP": "1",
			"ARCMD_FAKE_SCENARIO": "permission-and-question",
		},
		OnPermission: func(_ context.Context, req PermissionRequest) (ApprovalDecision, error) {
			permAsked++
			if req.Title != "Bash" {
				t.Errorf("unexpected permission title %q", req.Title)
			}
			return ApprovalAllowSession, nil
		},
		OnQuestion: func(_ context.Context, _ *ParsedQuestion) (QuestionResponse, error) {
			return QuestionResponse{
				Action:  QuestionAccept,
				Answers: []QuestionAnswer{{Selected: []string{"Overview"}}},
			}, nil
		},
	}, nil)
	if err != nil {
		t.Fatalf("Turn 2 Run failed: %v", err)
	}
	if permAsked != 1 {
		t.Fatalf("expected OnPermission called once in ModeAssistant, got %d", permAsked)
	}
	final2 := added2[len(added2)-1].Text
	// Notice Turn 2 proves the warm subprocess stayed alive, SetTools hot-swapped to Updated Live Buffer,
	// Effort switched to high, and ApprovalAllowSession sent safe opt_once (not opt_always)!
	if !strings.Contains(final2, "Turn 2 (opus-4/high): read=1→# Updated Live Buffer perm=opt_once:Overview") {
		t.Fatalf("unexpected Turn 2 reply: %q", final2)
	}

	// Cancellation test: cancelling ctx sends session/cancel immediately without hanging.
	cctx, cancel := context.WithCancel(context.Background())
	_, cerr := mgr.Run(cctx, RunConfig{
		SpaceID:        "sp1",
		ConversationID: "conv_cancel",
		Cwd:            tmp,
		PresetID:       PresetCustom,
		Command:        exe,
		Args:           baseArgs,
		History:        []agent.Message{{Role: agent.User, Text: "Wait forever"}},
		Env: map[string]string{
			"ARCMD_TEST_FAKE_ACP": "1",
			"ARCMD_FAKE_SCENARIO": "block-until-cancel",
		},
	}, func(ev agent.Event) {
		if ev.Kind == agent.ReasoningDelta {
			cancel()
		}
	})
	if !errors.Is(cerr, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", cerr)
	}
}

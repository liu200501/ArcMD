package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/acp"
	"github.com/Ciao1019/ArcMD/internal/agent"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/vault"
)

func TestHelperAppFakeACPAgent(t *testing.T) {
	if os.Getenv("ARCMD_TEST_APP_ACP") != "1" {
		return
	}
	var mcpAddr, mcpToken string
	var conn *acp.Connection
	conn = acp.NewConnection(os.Stdin, os.Stdout, func(ctx context.Context, method string, params json.RawMessage) (any, error) {
		switch method {
		case acp.MethodInitialize:
			return map[string]any{
				"protocolVersion": acp.ProtocolVersion,
				"agentInfo":       map[string]any{"name": "app-fake-acp", "version": "1.0"},
				"agentCapabilities": map[string]any{
					"sessionCapabilities": map[string]any{"systemPrompt": map[string]any{}},
				},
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
			return map[string]any{"sessionId": "ses_app_1"}, nil
		case acp.MethodSessionSetConfigOption:
			return map[string]any{}, nil
		case acp.MethodSessionClose:
			return map[string]any{}, nil
		case acp.MethodSessionPrompt:
			// 1. Ask user a multi-choice elicitation question first!
			var elicitResp map[string]any
			if err := conn.SendRequest(ctx, acp.MethodElicitationCreate, map[string]any{
				"mode":    "form",
				"message": "请选择要写入的小节标题",
				"requestedSchema": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"heading": map[string]any{
							"type": "string",
							"enum": []any{"进展更新", "风险记录"},
						},
					},
				},
			}, &elicitResp); err != nil {
				return nil, err
			}
			chosen := "进展更新"
			if content, ok := elicitResp["content"].(map[string]any); ok {
				if h, _ := content["heading"].(string); h != "" {
					chosen = h
				}
			}

			// 2. Call edit_doc via the loopback MCP ToolProxyHost to append to Notes.md!
			editOut := callAppTestLoopbackMCP(mcpAddr, mcpToken, agent.ToolEditDoc, map[string]any{
				"path":    "Notes.md",
				"mode":    "append",
				"content": "\n## " + chosen + "\n\nACP 已同步更新。",
			})

			_ = conn.SendNotification(acp.MethodSessionUpdate, map[string]any{
				"sessionId": "ses_app_1",
				"update": map[string]any{
					"sessionUpdate": "tool_call",
					"toolCallId":    "tc_edit_1",
					"title":         "mcp__arcmd__edit_doc",
					"status":        "completed",
					"rawInput":      map[string]any{"path": "Notes.md", "mode": "append"},
					"rawOutput":     editOut,
				},
			})
			_ = conn.SendNotification(acp.MethodSessionUpdate, map[string]any{
				"sessionId": "ses_app_1",
				"update": map[string]any{
					"sessionUpdate": "agent_message_chunk",
					"content":       map[string]any{"type": "text", "text": "已按你选择的「" + chosen + "」更新文档 [Notes.md#L1]。"},
				},
			})
			return map[string]any{"stopReason": "end_turn"}, nil
		}
		return nil, acp.MethodNotFound(method)
	}, nil)
	<-conn.Done()
	os.Exit(0)
}

func callAppTestLoopbackMCP(addr, token, toolName string, args map[string]any) string {
	c, err := net.Dial("tcp", addr)
	if err != nil {
		return "err:" + err.Error()
	}
	defer c.Close()
	hs, _ := json.Marshal(map[string]string{"arcmdToken": token})
	_, _ = c.Write(append(hs, '\n'))
	req, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": args,
		},
	})
	_, _ = c.Write(append(req, '\n'))
	line, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil {
		return "err:" + err.Error()
	}
	var out struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if json.Unmarshal(bytes.TrimSpace(line), &out) == nil && len(out.Result.Content) > 0 {
		return out.Result.Content[0].Text
	}
	return string(bytes.TrimSpace(line))
}

func TestSettingsAISwitchToACPAndFetchModels(t *testing.T) {
	a, tt := newTestApp(t)
	a.qa.secrets = memSecrets{}
	tmpBin := t.TempDir()
	// Place a fake codex-acp executable in tmpBin so DetectPresets marks Codex as installed.
	bin := "codex-acp"
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if err := os.WriteFile(filepath.Join(tmpBin, bin), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	st := a.acpState()
	st.hasCustomHost = true
	st.host = acp.Host{
		GOOS:     runtime.GOOS,
		CacheDir: filepath.Join(tmpBin, "cache"),
		Getenv: func(k string) string {
			if k == "PATH" {
				return tmpBin
			}
			return ""
		},
		Environ: func() []string { return []string{"PATH=" + tmpBin} },
	}
	st.discover = func(_ context.Context, cfg acp.DiscoverConfig) (*acp.DiscoveryResult, error) {
		return &acp.DiscoveryResult{
			Models:       []string{"gpt-5-codex", "o4-mini"},
			DefaultModel: "gpt-5-codex",
			Capabilities: map[string]acp.ModelCapabilities{
				"gpt-5-codex": {EffortLevels: []string{"low", "medium", "high", "xhigh"}},
			},
		}, nil
	}

	a.openSettings(tabAI)
	tt.Frame()

	// Switch segmented control to 本地 Agent (ACP).
	if err := tt.Click("本地 Agent (ACP)"); err != nil {
		t.Fatalf("click ACP segment: %v", err)
	}
	tt.Frame()
	if a.prefs.AI.EffectiveBackend() != prefs.AIBackendACP {
		t.Fatalf("expected backend=acp, got %q", a.prefs.AI.EffectiveBackend())
	}

	// Open preset picker and choose Codex CLI (which shows · 已安装).
	if err := tt.Click("Claude Code"); err != nil {
		t.Fatalf("click preset menu: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Codex CLI · 已安装"); err != nil {
		t.Fatalf("select Codex CLI: %v", err)
	}
	settle(tt)
	if !tt.HasText("本机已安装") {
		t.Fatalf("expected 本机已安装 status pill, texts=%v", tt.Texts())
	}

	// Click 获取模型 -> populates default model gpt-5-codex and effort options.
	if err := tt.Click("获取模型"); err != nil {
		t.Fatalf("click fetch ACP models: %v", err)
	}
	settle(tt)
	if a.prefs.AI.ACPModel != "gpt-5-codex" {
		t.Fatalf("expected default ACPModel=gpt-5-codex, got %q", a.prefs.AI.ACPModel)
	}

	// Select thinking depth 超高 (XHigh).
	if err := tt.Click("默认"); err != nil {
		t.Fatalf("open effort menu: %v", err)
	}
	settle(tt)
	if err := tt.Click("超高 (XHigh)"); err != nil {
		t.Fatalf("pick xhigh effort: %v", err)
	}
	settle(tt)

	saved, err := (prefs.Store{Path: a.prefStore.Path}).Load()
	if err != nil {
		t.Fatal(err)
	}
	if saved.AI.EffectiveBackend() != prefs.AIBackendACP ||
		saved.AI.ACPPreset != acp.PresetCodex ||
		saved.AI.ACPModel != "gpt-5-codex" ||
		saved.AI.ACPEffort != "xhigh" {
		t.Fatalf("unexpected persisted ACP prefs: %+v", saved.AI)
	}
}

func TestAssistantPanelACPElicitationWriteApprovalAndUndo(t *testing.T) {
	a, tt := newTestApp(t)
	t.Cleanup(a.closeACPSessions)

	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Notes.md", "# 项目笔记\n\n初始正文。\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Notes.md")
	tt.Frame()

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	// Enable async delivery queue for interactive elicitation + approval cards in ui.Tester (zero sleep).
	queueCh := make(chan func(), 64)
	a.qa.sync = false
	a.qa.deliver = func(fn func()) { queueCh <- fn }
	tctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	drain := func(cond func() bool) {
		t.Helper()
		for {
			settle(tt)
			if cond() {
				return
			}
			select {
			case fn := <-queueCh:
				fn()
			case <-tctx.Done():
				t.Fatalf("timed out waiting for condition; texts=%v", tt.Texts())
			}
		}
	}

	a.prefs.AI = prefs.AI{
		Backend:     prefs.AIBackendACP,
		ACPPreset:   acp.PresetCustom,
		ACPCommand:  exe,
		ACPArgs:     []string{"-test.run=^TestHelperAppFakeACPAgent$"},
		ACPEnv:      map[string]string{"ARCMD_TEST_APP_ACP": "1"},
		WritePolicy: prefs.AIWriteAsk,
	}
	st := a.acpState()
	st.spawn = func(cmd string, args []string, cwd string, env []string, stderr io.Writer) (*acp.AgentProcess, error) {
		return acp.SpawnProcess(cmd, args, cwd, env, stderr)
	}

	a.qa.open = true
	a.qa.mode = agent.ModeAssistant
	settle(tt)
	a.qa.input = "帮我补充一段笔记更新"
	a.askQA()
	settle(tt)

	sess := a.qaSession(sp.ID)
	// 1. Wait for interactive AskUserQuestion card ("请选择要写入的小节标题") to appear!
	drain(func() bool {
		return len(sess.turns) == 1 && sess.turns[0].pendingQuestion != nil && !sess.turns[0].pendingQuestion.resolved
	})
	if !tt.HasText("请选择要写入的小节标题") || !tt.HasText("风险记录") {
		t.Fatalf("expected elicitation card in chat panel, got texts=%v", tt.Texts())
	}
	if err := tt.Click("风险记录"); err != nil {
		t.Fatalf("click option 风险记录: %v", err)
	}
	tt.Frame()
	if err := tt.Click("提交回答"); err != nil {
		t.Fatalf("click 提交回答: %v", err)
	}
	tt.Frame()

	// 2. Wait for write approval card triggered by ACP agent calling arcmd mcp `edit_doc`!
	drain(func() bool {
		return sess.turns[0].pendingApproval != nil && !sess.turns[0].pendingApproval.resolved
	})
	if err := tt.Click("允许"); err != nil {
		t.Fatalf("click 允许 on edit_doc approval card: %v", err)
	}
	tt.Frame()

	// 3. Wait for turn completion and verify live document update + action undo card!
	drain(func() bool {
		return !sess.turns[0].running && strings.Contains(sess.turns[0].answer, "风险记录")
	})

	diskText, err := vault.Read(sp.Root, "Notes.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diskText, "## 风险记录") || !strings.Contains(diskText, "ACP 已同步更新。") {
		t.Fatalf("expected Notes.md updated via ACP -> arcmd mcp, got:\n%s", diskText)
	}
	if !tt.HasText("已回答 · 风险记录") {
		t.Fatalf("expected collapsed answered badge, got texts=%v", tt.Texts())
	}

	// 4. Click 撤销 on the generated qaActionCard and verify Notes.md reverts cleanly!
	if err := tt.Click("撤销"); err != nil {
		t.Fatalf("click 撤销 on action card: %v", err)
	}
	tt.Frame()
	revertedText, err := vault.Read(sp.Root, "Notes.md")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(revertedText, "ACP 已同步更新。") {
		t.Fatalf("expected undo card to revert ACP edit, got:\n%s", revertedText)
	}
}

func TestACPSnapshot(t *testing.T) {
	dir := os.Getenv("ARCMD_SNAPSHOT")
	if dir == "" {
		t.Skip("set ARCMD_SNAPSHOT to render ACP UI snapshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{false, true} {
		suffix := "light"
		if dark {
			suffix = "dark"
		}
		// 1. Settings › AI (Local Agent ACP mode)
		{
			a, first := newTestApp(t)
			first.Close()
			a.prefs.AI = prefs.AI{
				Backend:   prefs.AIBackendACP,
				ACPPreset: acp.PresetCodex,
				ACPModel:  "gpt-5-codex",
				ACPEffort: "xhigh",
			}
			st := a.acpState()
			st.detectedChecked = true
			st.detected = map[string]acp.PresetStatus{
				acp.PresetCodex:      {PresetID: acp.PresetCodex, NativeBin: "/opt/homebrew/bin/codex-acp", Ready: true},
				acp.PresetClaudeCode: {PresetID: acp.PresetClaudeCode, HasNpx: true, Ready: true},
			}
			st.models = []string{"gpt-5-codex", "o4-mini"}
			st.modelsFor = a.acpModelsKey()
			tt := colorsWindow(a.View, 1120, 760, dark)
			a.openSettings(tabAI)
			settle(tt)
			writePNG(t, filepath.Join(dir, "acp-settings-"+suffix+".png"), tt.Image())
			tt.Close()
		}
		// 2. Assistant Panel with ACP multi-choice AskUserQuestion card
		{
			a, first := newTestApp(t)
			first.Close()
			sp := a.state.ActiveSpace()
			_ = vault.Write(sp.Root, "Notes.md", "# 发布计划\n\n第一阶段设计已完成。\n")
			a.refreshTree()
			a.open("Notes.md")
			tt := colorsWindow(a.View, 1180, 760, dark)
			s := a.qaSession(sp.ID)
			s.turns = []*qaTurn{{
				question: "帮我整理这篇发布计划并补充新的小节",
				running:  true,
				steps: []*qaStep{{
					call:   agent.ToolCall{ID: "1", Name: agent.ToolRead, Args: `{"path":"Notes.md","start_line":1,"end_line":3}`},
					done:   true,
					result: "1→# 发布计划\n2→\n3→第一阶段设计已完成。",
				}},
				pendingQuestion: &qaPendingQuestion{
					parsed: &acp.ParsedQuestion{
						Source: "claude",
						Kind:   "elicitation",
						Questions: []acp.QuestionItem{{
							Header:            "写入范围",
							Question:          "你希望重点补充哪一部分的内容？",
							AllowCustomAnswer: true,
							Options: []acp.QuestionOption{
								{Label: "里程碑时间线", Description: "按周列出关键交付节点与负责人"},
								{Label: "风险与回滚预案", Description: "梳理外部依赖风险及应急降级方案"},
							},
						}},
					},
					selected: [][]string{{"里程碑时间线"}},
					custom:   []string{""},
				},
			}}
			a.qa.open = true
			a.modelChanged()
			settle(tt)
			writePNG(t, filepath.Join(dir, "acp-question-card-"+suffix+".png"), tt.Image())
			tt.Close()
		}
	}
}

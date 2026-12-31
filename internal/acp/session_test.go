package acp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/agent"
)

func TestACPReviewPermissionOnce(t *testing.T) {
	s := &liveSession{active: &activeTurnCallbacks{mode: agent.ModeAssistant, onPermission: func(context.Context, PermissionRequest) (ApprovalDecision, error) { return ApprovalAllowOnce, nil }}}
	raw := json.RawMessage(`{"toolCall":{"toolCallId":"1","title":"sample"},"options":[{"kind":"allow_always","optionId":"permanent"},{"kind":"reject_once","optionId":"no"}]}`)
	r, err := s.handlePermission(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(r)
	if strings.Contains(string(b), "permanent") {
		t.Errorf("one-time approval selected persistent option: %s", b)
	}
}

func TestACPReviewSkippedQuestion(t *testing.T) {
	s := &liveSession{active: &activeTurnCallbacks{mode: agent.ModeAsk, onQuestion: func(context.Context, *ParsedQuestion) (QuestionResponse, error) {
		return QuestionResponse{Action: QuestionDecline}, nil
	}}}
	raw := json.RawMessage(`{"toolCall":{"toolCallId":"q","title":"requestUserInput"},"_meta":{"codex":{"requestUserInput":{"questions":[{"id":"format","header":"Format","question":"Which format?"}]}}},"options":[{"kind":"allow_once","optionId":"yes"},{"kind":"reject_once","optionId":"no"}]}`)
	r, err := s.handlePermission(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(r)
	if strings.Contains(string(b), `"yes"`) {
		t.Errorf("skip selected allow: %s", b)
	}
}

func TestACPReviewWarmContext(t *testing.T) {
	for _, ch := range []SystemPromptChannel{SystemPromptNone, SystemPromptStandard, SystemPromptClaude, SystemPromptAgy} {
		cfg := RunConfig{System: "Selection: beta in B.md", History: []agent.Message{{Role: agent.User, Text: "rewrite this"}}}
		s := &liveSession{freshHistory: false, sysChannel: ch, appliedSys: "Selection: alpha in A.md"}
		blocks, _ := json.Marshal(buildPromptBlocks(cfg, s))
		if !strings.Contains(string(blocks), "beta") {
			t.Errorf("channel %q: changed selection absent: %s", ch, blocks)
		}
	}
}

func TestACPReviewEnvChange(t *testing.T) {
	one := RunConfig{Env: map[string]string{"PROFILE": "one"}}
	two := RunConfig{Env: map[string]string{"PROFILE": "two"}}
	if configSignature(one, ResolvedLaunch{}) == configSignature(two, ResolvedLaunch{}) {
		t.Error("changed profile uses the same warm session signature")
	}
}

func TestACPReviewToolOutcome(t *testing.T) {
	cb := &activeTurnCallbacks{emit: func(e agent.Event) {}, startedTools: map[string]int{}, finishedTools: map[string]bool{}, toolParents: map[string]string{}}
	s := &liveSession{active: cb}
	s.handleSessionUpdate(json.RawMessage(`{"update":{"sessionUpdate":"tool_call","toolCallId":"1","title":"read","status":"failed","rawOutput":"missing file"}}`))
	msgs := buildAddedMessages("answer", "", cb.calls)
	if len(msgs) != 3 {
		t.Fatalf("expected three history messages, got %d", len(msgs))
	}
	if !msgs[1].IsError || msgs[1].Text == "ok" {
		t.Errorf("failed call became: %+v", msgs[1])
	}
}

// Run with go test -race. The two calls share a session, as in concurrent JSON-RPC dispatch.
func TestACPReviewConcurrentPermissions(t *testing.T) {
	var asked atomic.Int32
	started := make(chan struct{}, 2)
	proceed := make(chan struct{})
	finished := make(chan struct{}, 2)
	s := &liveSession{active: &activeTurnCallbacks{mode: agent.ModeAssistant, onPermission: func(context.Context, PermissionRequest) (ApprovalDecision, error) {
		asked.Add(1)
		return ApprovalAllowSession, nil
	}}}
	for range 2 {
		go func() {
			started <- struct{}{}
			<-proceed
			_, _ = s.handlePermission(context.Background(), json.RawMessage(`{"toolCall":{"title":"example","toolCallId":"t"},"options":[{"kind":"allow_once","optionId":"once"}]}`))
			finished <- struct{}{}
		}()
	}
	<-started
	<-started
	close(proceed)
	<-finished
	<-finished
	if asked.Load() != 2 {
		t.Fatal("external approval must be requested separately for every call")
	}
}

// Only a stub read tool is registered. No actual documents are accessed.
func TestACPReviewToolLifetime(t *testing.T) {
	exe, args := testFakeBinary(t)
	for _, scenario := range []string{"ordinary", "block-until-cancel"} {
		t.Run(scenario, func(t *testing.T) {
			mgr := NewManager()
			defer mgr.CloseAll()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			cfg := RunConfig{SpaceID: "one", ConversationID: scenario, Cwd: t.TempDir(), PresetID: PresetCustom, Command: exe, Args: args,
				History: []agent.Message{{Role: agent.User, Text: "question"}},
				Env:     map[string]string{"ARCMD_TEST_FAKE_ACP": "1", "ARCMD_FAKE_SCENARIO": scenario},
				Tools:   []agent.Tool{{Spec: agent.ToolSpec{Name: agent.ToolRead}, Run: func(ctx context.Context, _ json.RawMessage) (string, error) { return "mock-active", ctx.Err() }}},
			}
			_, err := mgr.Run(ctx, cfg, func(e agent.Event) {
				if scenario == "block-until-cancel" && e.Kind == agent.ReasoningDelta {
					cancel()
				}
			})
			if scenario == "ordinary" && err != nil {
				t.Fatal(err)
			}
			if scenario == "block-until-cancel" && err != context.Canceled {
				t.Fatalf("cancel not returned: %v", err)
			}
			mgr.mu.Lock()
			s := mgr.sessions[sessionMapKey("one", scenario)]
			mgr.mu.Unlock()
			if s == nil {
				return
			}
			if out := callLoopbackMCPRead(s.proxy.addr, s.proxy.token, "sample"); strings.Contains(out, "mock-active") {
				t.Error("mock tool still accepts calls after Run returns")
			}
		})
	}
}

func TestACPPermissionBoundaries(t *testing.T) {
	const question = `"_meta":{"codex":{"requestUserInput":{"questions":[{"id":"format","header":"Format","question":"Which format?"}]}}}`
	const options = `"options":[{"kind":"allow_once","optionId":"yes"},{"kind":"reject_once","optionId":"no"}]`
	for _, tc := range []struct {
		name, session, title, kind, want string
		mode                             agent.Mode
	}{
		{"question", "a", "requestUserInput", "other", "yes", agent.ModeAsk},
		{"external tool", "a", "Run", "execute", "no", agent.ModeAssistant},
		{"external kind", "a", "requestUserInput", "delete", "no", agent.ModeAsk},
		{"other session", "b", "requestUserInput", "other", "", agent.ModeAssistant},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asked := false
			cb := &activeTurnCallbacks{mode: tc.mode, onQuestion: func(context.Context, *ParsedQuestion) (QuestionResponse, error) {
				asked = true
				return QuestionResponse{Action: QuestionAccept, Answers: []QuestionAnswer{{Custom: "markdown"}}}, nil
			}}
			s := &liveSession{sessionID: "a", active: cb}
			raw := json.RawMessage(`{"sessionId":"` + tc.session + `","toolCall":{"toolCallId":"1","title":"` + tc.title + `","kind":"` + tc.kind + `"},` + question + "," + options + "}")
			res, err := s.handlePermission(context.Background(), raw)
			if err != nil {
				t.Fatal(err)
			}
			out := res.(map[string]any)["outcome"].(map[string]any)
			got, _ := out["optionId"].(string)
			if got != tc.want || asked != (tc.want == "yes") || (out["_meta"] != nil) != asked {
				t.Fatalf("question shown=%t, outcome=%v", asked, out)
			}
		})
	}
}

func TestACPResultsFollowToolIDs(t *testing.T) {
	cb := &activeTurnCallbacks{emit: func(agent.Event) {}, startedTools: map[string]int{}, finishedTools: map[string]bool{}, toolParents: map[string]string{}}
	s := &liveSession{active: cb}
	for _, raw := range []string{
		`{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Checking..."}}}`,
		`{"update":{"sessionUpdate":"tool_call","toolCallId":"a","title":"read"}}`,
		`{"update":{"sessionUpdate":"tool_call","toolCallId":"b","title":"grep"}}`,
		`{"update":{"sessionUpdate":"tool_call_update","toolCallId":"b","status":"failed","rawOutput":"not found"}}`,
		`{"update":{"sessionUpdate":"tool_call_update","toolCallId":"a","status":"completed","rawOutput":"note content"}}`,
		`{"update":{"sessionUpdate":"tool_call","toolCallId":"c","title":"outline"}}`,
	} {
		s.handleSessionUpdate(json.RawMessage(raw))
	}
	msgs := buildAddedMessages("", "", cb.calls)
	if len(msgs) != 6 || msgs[0].Text != "Checking..." || msgs[1].CallID != "a" || msgs[1].Text != "note content" || msgs[1].IsError ||
		msgs[3].CallID != "b" || msgs[3].Text != "not found" || !msgs[3].IsError || msgs[5].CallID != "c" || !msgs[5].IsError {
		t.Fatalf("unexpected tool history: %+v", msgs)
	}
}

func TestACPToolRevocationCancelsInflightCalls(t *testing.T) {
	h, err := NewToolProxyHost(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	started := make(chan struct{})
	tools := []agent.Tool{{Spec: agent.ToolSpec{Name: "read"}, Run: func(ctx context.Context, _ json.RawMessage) (string, error) {
		close(started)
		<-ctx.Done()
		return "stale result", nil
	}}}
	h.setTools(nil, tools)
	call := func(binding *toolBinding) map[string]any {
		return h.handleMCPRequest(binding, json.RawMessage("1"), "tools/call", json.RawMessage(`{"name":"read"}`))
	}
	if list := h.handleMCPRequest(h.binding, json.RawMessage("1"), "tools/list", nil); list["result"] == nil || call(h.binding)["error"] == nil {
		t.Fatal("initialization must support discovery only")
	}
	h.SetTools(tools)
	old := h.binding
	done := make(chan map[string]any, 1)
	go func() { done <- call(old) }()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	h.revoke()
	h.SetTools([]agent.Tool{{Spec: agent.ToolSpec{Name: "read"}, Run: func(context.Context, json.RawMessage) (string, error) { return "current", nil }}})
	select {
	case result := <-done:
		if result["error"] == nil {
			t.Fatal("old tool result returned after revocation")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if call(old)["error"] == nil || call(h.binding)["result"] == nil {
		t.Fatal("stale request inherited the next turn")
	}
}

func TestACPShutdownDuringInitialization(t *testing.T) {
	m := NewManager()
	defer m.CloseAll()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	started := make(chan struct{})
	killed := make(chan struct{})
	cfg := RunConfig{SpaceID: "s", ConversationID: "c", Host: Host{GOOS: "darwin"}, PresetID: PresetCustom, Command: "/fake", Cwd: t.TempDir()}
	cfg.Spawn = func(string, []string, string, []string, io.Writer) (*AgentProcess, error) {
		client, server := net.Pipe()
		peer := NewConnection(server, server, func(ctx context.Context, method string, _ json.RawMessage) (any, error) {
			if method == MethodInitialize {
				close(started)
				<-ctx.Done()
			}
			return nil, ctx.Err()
		}, nil)
		return &AgentProcess{Stdin: client, Stdout: client, Exited: peer.Done(), Kill: func() error { close(killed); return server.Close() }}, nil
	}
	result := make(chan error, 1)
	go func() { _, err := m.Run(ctx, cfg, nil); result <- err }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := m.Run(ctx, cfg, nil); err == nil || ctx.Err() != nil {
		t.Fatal("overlapping turn was not rejected")
	}
	m.CloseSpace("s")
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected run error: %v", err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case <-killed:
	case <-ctx.Done():
		t.Fatal("process remained after space closure")
	}
	if len(m.sessions) != 0 {
		t.Fatal("session reappeared after shutdown")
	}
}

func TestACPUnsupportedEffort(t *testing.T) {
	r := &SessionResponse{ConfigOptions: []ConfigOption{{ID: "effort", CurrentValue: "low", Options: []SelectValue{{Value: "low"}}}}}
	if err := ApplySessionEffort(context.Background(), nil, "example", r, "high"); err == nil {
		t.Fatal("requested effort silently downgraded")
	}
}

func TestACPSecretEchoKeptOutOfToolHistory(t *testing.T) {
	const secret = "sample-private-value"
	cb := &activeTurnCallbacks{
		startedTools: map[string]int{}, finishedTools: map[string]bool{}, toolParents: map[string]string{},
		onQuestion: func(context.Context, *ParsedQuestion) (QuestionResponse, error) {
			return QuestionResponse{Action: QuestionAccept, Answers: []QuestionAnswer{{Custom: secret}}}, nil
		},
		emit: func(ev agent.Event) {
			if strings.Contains(ev.Result+ev.Call.Args, secret) {
				t.Fatal("secret in tool preview")
			}
		},
	}
	s := &liveSession{active: cb}
	res, err := s.handlePermission(context.Background(), json.RawMessage(`{"toolCall":{"toolCallId":"q","title":"requestUserInput"},"_meta":{"codex":{"requestUserInput":{"questions":[{"id":"token","header":"Token","question":"Value?","isSecret":true}]}}},"options":[{"kind":"allow_once","optionId":"yes"}]}`))
	wire, _ := json.Marshal(res)
	if err != nil || !strings.Contains(string(wire), secret) {
		t.Fatal("answer was not sent to the requesting agent")
	}
	s.handleSessionUpdate(json.RawMessage(`{"update":{"sessionUpdate":"tool_call","toolCallId":"q","title":"requestUserInput","status":"completed","rawInput":"sample-private-value","rawOutput":"sample-private-value"}}`))
	history, _ := json.Marshal(buildAddedMessages("done", "", cb.calls))
	if len(cb.calls) != 1 || strings.Contains(string(history), secret) {
		t.Fatal("secret echoed into tool history")
	}
}

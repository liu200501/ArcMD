package app

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/acp"
	"github.com/Ciao1019/ArcMD/internal/agent"
	"github.com/Ciao1019/ArcMD/internal/prefs"
)

// The peer exchanges only protocol messages in memory. It cannot execute tools.
func TestACPReviewDocumentTrustScope(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefs.AI = prefs.AI{Backend: prefs.AIBackendACP, ACPPreset: acp.PresetCustom, ACPCommand: "example"}
	st := a.acpState()
	id := a.state.ActiveSpace().ID
	s := a.qaSession(id)
	s.id = "demo"
	a.setQASessionAllowsWrites(s, true)
	defer a.setQASessionAllowsWrites(s, false)
	defer a.closeACPSessions()
	got := make(chan string, 1)
	st.spawn = func(_ string, _ []string, _ string, _ []string, _ io.Writer) (*acp.AgentProcess, error) {
		clientSide, serverSide := net.Pipe()
		ready := make(chan struct{})
		var peer *acp.Connection
		peer = acp.NewConnection(serverSide, serverSide, func(ctx context.Context, method string, p json.RawMessage) (any, error) {
			<-ready
			switch method {
			case acp.MethodInitialize:
				return map[string]any{"protocolVersion": 1}, nil
			case acp.MethodSessionNew:
				return map[string]any{"sessionId": "demo"}, nil
			case acp.MethodSessionPrompt:
				var result struct {
					Outcome struct {
						OptionID string `json:"optionId"`
					} `json:"outcome"`
				}
				err := peer.SendRequest(ctx, acp.MethodSessionRequestPermission, map[string]any{
					"sessionId": "demo", "toolCall": map[string]any{"kind": "execute", "toolCallId": "item1", "title": "Example external action"},
					"options": []any{map[string]any{"kind": "allow_once", "optionId": "allow"}, map[string]any{"kind": "reject_once", "optionId": "deny"}},
				}, &result)
				if err != nil {
					return nil, err
				}
				got <- result.Outcome.OptionID
				return map[string]any{"stopReason": "end_turn"}, nil
			case acp.MethodSessionClose:
				return map[string]any{}, nil
			}
			return nil, acp.MethodNotFound(method)
		}, nil)
		close(ready)
		return &acp.AgentProcess{Stdout: clientSide, Stdin: clientSide, Exited: peer.Done(), Kill: func() error { return serverSide.Close() }}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	turn := &qaTurn{running: true}
	bridge := a.newQAActionBridge(s, id, a.qaSpace(id), turn, func(f func()) {
		f()
		if turn.pendingApproval != nil {
			a.resolveQAApproval(turn, false)
		}
	}, true)
	run := a.prepareACPQuestion(ctx, bridge, []agent.Message{{Role: agent.User, Text: "example"}}, agent.ModeAssistant)
	_, err := run("", nil)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case choice := <-got:
		if choice != "deny" || turn.pendingApproval == nil || !turn.pendingApproval.Destructive {
			t.Error("document permission silently approved a separate example execute request")
		}
	default:
		t.Fatal("no permission outcome received")
	}
}

func TestACPApprovalQueue(t *testing.T) {
	a, _ := newTestApp(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	id := a.state.ActiveSpace().ID
	s := a.qaSession(id)
	turn := &qaTurn{running: true}
	s.turns = []*qaTurn{turn}
	queue := make(chan func(), 16)
	b := a.newQAActionBridge(s, id, a.qaSpace(id), turn, func(fn func()) { queue <- fn }, true)
	drain := func(ready func() bool) {
		t.Helper()
		for !ready() {
			select {
			case fn := <-queue:
				fn()
			case <-ctx.Done():
				t.Fatal("timed out waiting for approval")
			}
		}
	}
	external := make(chan acp.ApprovalDecision, 1)
	go func() {
		choice, _ := b.approveExternal(ctx, acp.PermissionRequest{ToolCallID: "external", Title: "External", Kind: "execute"})
		external <- choice
	}()
	drain(func() bool { return turn.pendingApproval != nil })
	if !turn.pendingApproval.Destructive || turn.pendingApproval.ID != "external" {
		t.Fatal("external request must require a one-time choice")
	}
	doc := make(chan bool, 1)
	go func() {
		ok, _ := b.approve(ctx, agent.ApprovalRequest{ID: "write", Tool: "edit_doc"})
		doc <- ok
	}()
	// The pending document request performs its initial trust check on the
	// window thread, then waits behind the external approval.
	select {
	case fn := <-queue:
		fn()
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if turn.pendingApproval.ID != "external" {
		t.Fatal("overlapping request replaced the approval card")
	}
	a.resolveQAApprovalWithSession(turn, true, true)
	if a.qaSessionAllowsWritesFor(s) {
		t.Fatal("external choice granted document access")
	}
	drain(func() bool { return turn.pendingApproval != nil && turn.pendingApproval.ID == "write" })
	a.resolveQAApproval(turn, false)
	select {
	case choice := <-external:
		if choice != acp.ApprovalAllowOnce {
			t.Fatalf("external outcome %v", choice)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case ok := <-doc:
		if ok {
			t.Fatal("rejected document action was approved")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func TestACPQueuedQuestionsCancelled(t *testing.T) {
	a, _ := newTestApp(t)
	id := a.state.ActiveSpace().ID
	turn := &qaTurn{running: true}
	queue := make(chan func(), 16)
	b := a.newQAActionBridge(a.qaSession(id), id, a.qaSpace(id), turn, func(fn func()) { queue <- fn }, true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	timeout, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	responses := make(chan acp.QuestionAction, 2)
	for range 2 {
		go func() {
			result, _ := b.askACPQuestion(ctx, &acp.ParsedQuestion{Questions: []acp.QuestionItem{{Question: "example", IsSecret: true, AllowCustomAnswer: true}}})
			responses <- result.Action
		}()
	}
	select {
	case fn := <-queue:
		fn()
	case <-timeout.Done():
		t.Fatal(timeout.Err())
	}
	first := turn.pendingQuestion
	first.custom[0] = "example-secret"
	cancel()
	for range 2 {
		select {
		case action := <-responses:
			if action != acp.QuestionCancel {
				t.Fatalf("response=%q", action)
			}
		case <-timeout.Done():
			t.Fatal(timeout.Err())
		}
	}
	for len(queue) > 0 {
		(<-queue)()
	}
	if turn.pendingQuestion != first || !first.resolved || first.custom[0] != "" {
		t.Fatal("cancelled question stayed visible or was overwritten")
	}
}

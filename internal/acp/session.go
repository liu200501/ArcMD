// Copyright (c) 2025-2026 yetone (MIT License, adapted from github.com/yetone/alma)
// Copyright (c) 2026 ArcMD contributors

package acp

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Ciao1019/ArcMD/internal/agent"
)

// ApprovalDecision represents the user's answer to an external ACP permission request.
type ApprovalDecision int

const (
	ApprovalDeny ApprovalDecision = iota
	ApprovalAllowOnce
	ApprovalAllowSession // Legacy callback response, honored for this request only.
)

// PermissionRequest describes a tool permission check initiated by an external
// ACP agent (such as running a shell command or editing a file outside MCP).
type PermissionRequest struct {
	ToolCallID string
	Title      string
	Kind       string
	Detail     string
}

// QuestionAction indicates whether the user submitted or dismissed an
// interactive AskUserQuestion card.
type QuestionAction string

const (
	QuestionAccept  QuestionAction = "accept"
	QuestionDecline QuestionAction = "decline"
	QuestionCancel  QuestionAction = "cancel"
)

// QuestionResponse carries the user's selections/inputs for a ParsedQuestion.
type QuestionResponse struct {
	Action  QuestionAction
	Answers []QuestionAnswer
}

// RunConfig configures one conversational turn executed via an ACP agent.
type RunConfig struct {
	Host           Host
	SpaceID        string
	ConversationID string
	Cwd            string

	PresetID   string
	Command    string
	Args       []string
	AuthMethod string
	APIKey     string
	Env        map[string]string

	Model  string
	Effort string

	Mode          agent.Mode
	System        string
	SessionSystem string // Optional stable instructions when System contains per-turn context.
	History       []agent.Message
	Tools         []agent.Tool
	MCPCommand    string

	Spawn  SpawnFunc
	Stderr io.Writer

	OnPermission func(ctx context.Context, req PermissionRequest) (ApprovalDecision, error)
	OnQuestion   func(ctx context.Context, q *ParsedQuestion) (QuestionResponse, error)
}

// Manager maintains warm ACP agent processes per (SpaceID, ConversationID) and
// coordinates session creation, resume/load fallback, tool proxy binding, and
// clean process teardown.
type Manager struct {
	mu       sync.Mutex
	sessions map[string]*liveSession
	running  map[string]*runningTurn
	cleanup  *sync.WaitGroup
}

// NewManager creates an ACP session manager.
func NewManager() *Manager {
	return &Manager{
		sessions: make(map[string]*liveSession),
		running:  make(map[string]*runningTurn),
		cleanup:  new(sync.WaitGroup),
	}
}

func sessionMapKey(spaceID, convID string) string {
	return spaceID + "\x00" + convID
}

type runningTurn struct {
	cancel context.CancelFunc
}

// LaunchSignature identifies process and discovery settings without retaining
// a second plaintext copy of credentials. JSON sorts environment keys.
func LaunchSignature(preset, command string, args []string, auth, key string, env map[string]string) string {
	raw, _ := json.Marshal([]any{preset, command, args, auth, key, env})
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func configSignature(cfg RunConfig, resolved ResolvedLaunch) string {
	return LaunchSignature(cfg.PresetID, resolved.Command, resolved.Args, cfg.AuthMethod, cfg.APIKey, cfg.Env) + "\x00" + cfg.Cwd + "\x00" + cfg.MCPCommand + "\x00" + cfg.SessionSystem
}

type toolRecord struct {
	call   agent.ToolCall
	prose  string
	output string
	status string
}

type activeTurnCallbacks struct {
	ctx          context.Context
	mode         agent.Mode
	emit         func(agent.Event)
	onPermission func(ctx context.Context, req PermissionRequest) (ApprovalDecision, error)
	onQuestion   func(ctx context.Context, q *ParsedQuestion) (QuestionResponse, error)

	mu            sync.Mutex
	startedTools  map[string]int // toolCallID -> index in calls
	finishedTools map[string]bool
	privateTools  map[string]bool   // secret answers must not be replayed as tool output
	toolParents   map[string]string // toolCallID -> parentToolUseId
	assistantText strings.Builder
	reasoningText strings.Builder
	calls         []toolRecord
	contextUsed   int
}

type liveSession struct {
	key       string
	sig       string
	proc      *AgentProcess
	client    *Client
	proxy     *ToolProxyHost
	stderr    *stderrRing
	sessionID string
	sessResp  SessionResponse

	canResume     bool
	canLoad       bool
	sysChannel    SystemPromptChannel
	appliedSys    string
	freshHistory  bool
	model, effort string

	turnMu sync.Mutex
	active *activeTurnCallbacks
}

func (s *liveSession) alive() bool {
	if s == nil || s.proc == nil || s.client == nil {
		return false
	}
	select {
	case <-s.proc.Exited:
		return false
	case <-s.client.Conn.Done():
		return false
	default:
		return true
	}
}

func (s *liveSession) close() {
	if s == nil {
		return
	}
	if s.proxy != nil {
		s.proxy.Close()
	}
	if s.client != nil && s.sessionID != "" && s.alive() {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		_ = s.client.CloseSession(ctx, s.sessionID)
		cancel()
	}
	if s.client != nil {
		s.client.Conn.Close()
	}
	if s.proc != nil {
		_ = s.proc.Kill()
		_ = s.proc.Stdout.Close()
	}
}

// CloseConversation immediately revokes the turn, including one still starting.
func (m *Manager) CloseConversation(spaceID, convID string) {
	key := sessionMapKey(spaceID, convID)
	m.closeMatching(func(k string) bool { return k == key })
}

func (m *Manager) CloseSpace(spaceID string) {
	m.closeMatching(func(k string) bool { return strings.HasPrefix(k, spaceID+"\x00") })
}

// Reset revokes access synchronously. Process shutdown can wait on a
// nonresponsive adapter, so never do that part on the window thread.
func (m *Manager) Reset() {
	m.closeMatching(func(string) bool { return true })
}

func (m *Manager) closeMatching(match func(string) bool) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, run := range m.running {
		if match(k) {
			run.cancel()
			delete(m.running, k)
		}
	}
	for k, s := range m.sessions {
		if match(k) {
			m.retireLocked(k, s)
		}
	}
}

func (m *Manager) retireLocked(key string, s *liveSession) {
	delete(m.sessions, key)
	s.proxy.revoke()
	m.cleanup.Go(s.close)
}

// CloseAll also waits for process cleanup at application or CLI shutdown.
func (m *Manager) CloseAll() {
	if m != nil {
		m.Reset()
		m.mu.Lock()
		cleanup := m.cleanup
		m.cleanup = new(sync.WaitGroup)
		m.mu.Unlock()
		cleanup.Wait()
	}
}

// Run executes the trailing user message in cfg.History against a persistent
// (or newly launched) ACP session, streaming events in the same agent.Event
// contract as ArcMD's built-in Agent.Run.
func (m *Manager) Run(ctx context.Context, cfg RunConfig, emit func(agent.Event)) ([]agent.Message, error) {
	if emit == nil {
		emit = func(agent.Event) {}
	}
	var emitMu sync.Mutex
	safeEmit := func(ev agent.Event) {
		emitMu.Lock()
		defer emitMu.Unlock()
		emit(ev)
	}

	key := sessionMapKey(cfg.SpaceID, cfg.ConversationID)
	m.mu.Lock()
	if m.running[key] != nil {
		m.mu.Unlock()
		return nil, errors.New("ACP conversation already has an active turn")
	}
	ctx, cancel := context.WithCancel(ctx)
	run := &runningTurn{cancel: cancel}
	m.running[key] = run
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.running[key] == run {
			delete(m.running, key)
		}
		cancel()
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	host := cfg.Host
	if host.GOOS == "" {
		host = DefaultHost()
	}
	resolved := host.ResolveLaunch(cfg.PresetID, cfg.Command, cfg.Args)
	if resolved.Command == "" {
		return nil, errors.New("ACP 启动命令不能为空")
	}

	displayCmd := cfg.Command
	if displayCmd == "" {
		displayCmd = PresetOf(cfg.PresetID).Command
	}
	if displayCmd == "" {
		displayCmd = resolved.Command
	}

	sig := configSignature(cfg, resolved)
	// Keep the read-only boundary even if a caller accidentally supplies
	// assistant tools along with the read-only set.
	if cfg.Mode == agent.ModeAsk {
		var readOnly []agent.Tool
		for _, tool := range cfg.Tools {
			switch tool.Spec.Name {
			case agent.ToolSearch, agent.ToolGlob, agent.ToolGrep, agent.ToolRead, agent.ToolReadImage, agent.ToolOutline, agent.ToolLinks:
				readOnly = append(readOnly, tool)
			}
		}
		cfg.Tools = readOnly
	}
	var resumeID string
	m.mu.Lock()
	if err := ctx.Err(); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	sess := m.sessions[key]
	if sess != nil {
		// Clearing a previously set option requires a fresh agent default.
		reset := (sess.model != "" && (cfg.Model == "" || cfg.Model == "default") && cfg.Model != sess.model) ||
			(sess.effort != "" && cfg.Effort == "")
		if sess.sig != sig || reset || !sess.alive() {
			if sess.sig == sig && !reset {
				resumeID = sess.sessionID
			}
			m.retireLocked(key, sess)
			sess = nil
		}
	}
	m.mu.Unlock()

	if sess == nil {
		var err error
		sess, err = m.startSession(ctx, host, cfg, resolved, displayCmd, key, sig, resumeID)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, err
		}
		m.mu.Lock()
		if err := ctx.Err(); err != nil {
			m.mu.Unlock()
			sess.close()
			return nil, err
		}
		m.sessions[key] = sess
		m.mu.Unlock()
	}

	// A failed or cancelled prompt can still be producing updates. Do not
	// route them, or a stale MCP connection, to the next user message.
	keep := false
	defer func() {
		if !keep || ctx.Err() != nil {
			m.mu.Lock()
			if m.sessions[key] == sess {
				m.retireLocked(key, sess)
			}
			m.mu.Unlock()
		}
	}()
	if err := ApplySessionModel(ctx, sess.client, sess.sessionID, &sess.sessResp, cfg.Model); err != nil {
		return nil, fmt.Errorf("ACP model %q: %w", cfg.Model, err)
	}
	if cfg.Effort != "" {
		if err := ApplySessionEffort(ctx, sess.client, sess.sessionID, &sess.sessResp, cfg.Effort); err != nil {
			return nil, fmt.Errorf("ACP effort %q: %w", cfg.Effort, err)
		}
	}
	sess.model, sess.effort = cfg.Model, cfg.Effort

	turnCB := &activeTurnCallbacks{
		ctx:           ctx,
		mode:          agent.NormalizeMode(cfg.Mode),
		emit:          safeEmit,
		onPermission:  cfg.OnPermission,
		onQuestion:    cfg.OnQuestion,
		startedTools:  make(map[string]int),
		finishedTools: make(map[string]bool),
		toolParents:   make(map[string]string),
	}

	contentBlocks := buildPromptBlocks(cfg, sess)
	sess.turnMu.Lock()
	sess.active = turnCB
	sess.turnMu.Unlock()
	sess.client.Conn.setRequestContext(ctx)
	sess.proxy.setTools(ctx, cfg.Tools)
	promptResp, promptErr := sess.client.Prompt(ctx, sess.sessionID, contentBlocks)
	sess.proxy.revoke()
	sess.client.Conn.setRequestContext(nil)
	sess.turnMu.Lock()
	sess.active = nil
	sess.turnMu.Unlock()
	if ctx.Err() != nil {
		go sess.client.Cancel(sess.sessionID)
		promptErr = ctx.Err()
	}
	turnCB.mu.Lock()
	finalText := turnCB.assistantText.String()
	finalReasoning := turnCB.reasoningText.String()
	calls := append([]toolRecord(nil), turnCB.calls...)
	ctxUsed := turnCB.contextUsed
	turnCB.mu.Unlock()

	usage := parsePromptUsage(promptResp, ctxUsed)

	if promptErr != nil {
		if ctx.Err() != nil {
			return buildAddedMessages(finalText, finalReasoning, calls), ctx.Err()
		}
		if !sess.alive() {
			var stderr string
			if sess.stderr != nil {
				stderr = sess.stderr.String()
			}
			return buildAddedMessages(finalText, finalReasoning, calls), formatStartupFailure(displayCmd, promptErr, stderr, false)
		}
		var re *RequestError
		if errors.As(promptErr, &re) {
			return buildAddedMessages(finalText, finalReasoning, calls), errors.New(re.Detail())
		}
		return buildAddedMessages(finalText, finalReasoning, calls), promptErr
	}

	if promptResp["stopReason"] == "cancelled" {
		return buildAddedMessages(finalText, finalReasoning, calls), context.Canceled
	}
	keep = true
	sess.freshHistory = false
	sess.appliedSys = cfg.System
	stopReason, _ := promptResp["stopReason"].(string)
	if finalText == "" && stopReason != "" && stopReason != "end_turn" {
		finalText = fmt.Sprintf("[ACP turn ended: %s]", stopReason)
	}

	msg := agent.Message{
		Role:      agent.Assistant,
		Text:      finalText,
		Reasoning: finalReasoning,
	}
	safeEmit(agent.Event{Kind: agent.StepDone, Message: msg, Usage: usage})
	return buildAddedMessages(finalText, finalReasoning, calls), nil
}

func buildAddedMessages(text, reasoning string, calls []toolRecord) []agent.Message {
	var out []agent.Message
	for _, c := range calls {
		result := c.output
		failed := c.status != "completed"
		if failed && c.status != "failed" {
			result = strings.TrimSpace("[Tool interrupted] " + result)
		} else if result == "" {
			result = "[Tool " + c.status + "]"
		}
		out = append(out,
			agent.Message{Role: agent.Assistant, Text: c.prose, Calls: []agent.ToolCall{c.call}},
			agent.Message{Role: agent.ToolRole, CallID: c.call.ID, Text: result, IsError: failed},
		)
	}
	if text != "" || reasoning != "" || len(out) == 0 {
		out = append(out, agent.Message{
			Role:      agent.Assistant,
			Text:      text,
			Reasoning: reasoning,
		})
	}
	return out
}

func buildPromptBlocks(cfg RunConfig, sess *liveSession) []any {
	var blocks []any

	// Session extensions only apply at creation. Refresh changed document,
	// selection and mode instructions when reusing a live session.
	if cfg.System != sess.appliedSys {
		blocks = append(blocks, map[string]any{
			"type": "text",
			"text": "<space_instructions>\n" + strings.TrimSpace(cfg.System) + "\n</space_instructions>",
		})
	}

	var userMsg agent.Message
	var prior []agent.Message
	if n := len(cfg.History); n > 0 {
		userMsg = cfg.History[n-1]
		prior = cfg.History[:n-1]
	}

	if sess.freshHistory && len(prior) > 0 {
		if replay := FormatReplayHistory(prior, agent.DefaultContextChars/2); replay != "" {
			blocks = append(blocks, map[string]any{
				"type": "text",
				"text": replay,
			})
		}
	}

	for _, img := range userMsg.Images {
		mime := strings.TrimSpace(img.MIMEType)
		if mime == "" {
			mime = "image/png"
		}
		blocks = append(blocks, map[string]any{
			"type":     "image",
			"mimeType": mime,
			"data":     base64.StdEncoding.EncodeToString(img.Data),
		})
	}

	blocks = append(blocks, map[string]any{
		"type": "text",
		"text": userMsg.Text,
	})
	return blocks
}

func (m *Manager) startSession(
	ctx context.Context,
	host Host,
	cfg RunConfig,
	resolved ResolvedLaunch,
	displayCmd, key, sig, resumeID string,
) (*liveSession, error) {
	timeout := time.Duration(InitTimeoutMs(resolved.Launcher)) * time.Millisecond
	tries := 1
	if resolved.Launcher == "npx" {
		tries = 2
	}
	for try := 1; ; try++ {
		sess, stderrText, timedOut, err := m.startSessionOnce(ctx, host, cfg, resolved, key, sig, resumeID, timeout)
		if err == nil {
			return sess, nil
		}
		var spawnErr *SpawnError
		if try >= tries || errors.As(err, &spawnErr) || ctx.Err() != nil {
			return nil, formatStartupFailure(displayCmd, err, stderrText, timedOut)
		}
		host.PurgeNpxCache()
	}
}

func (m *Manager) startSessionOnce(
	ctx context.Context,
	host Host,
	cfg RunConfig,
	resolved ResolvedLaunch,
	key, sig, resumeID string,
	timeout time.Duration,
) (*liveSession, string, bool, error) {
	spawn := cfg.Spawn
	if spawn == nil {
		spawn = SpawnProcess
	}
	cwd := cfg.Cwd
	if cwd == "" {
		cwd, _ = os.Getwd()
	}

	proxy, err := NewToolProxyHost(nil)
	if err != nil {
		return nil, "", false, err
	}

	proxy.setTools(nil, cfg.Tools)
	mcpServerEntry, err := proxy.MCPServerEntry("arcmd", cfg.MCPCommand, nil)
	if err != nil {
		proxy.Close()
		return nil, "", false, err
	}

	ring := &stderrRing{}
	var stderrW io.Writer = ring
	if cfg.Stderr != nil {
		stderrW = io.MultiWriter(cfg.Stderr, ring)
	}

	env := host.BuildEnv(cfg.PresetID, resolved, cfg.APIKey, cfg.Env)
	proc, err := spawn(resolved.Command, resolved.Args, cwd, env, stderrW)
	if err != nil {
		proxy.Close()
		return nil, ring.String(), false, err
	}

	sess := &liveSession{
		key:          key,
		sig:          sig,
		proc:         proc,
		proxy:        proxy,
		stderr:       ring,
		freshHistory: true,
	}

	client := NewClient(proc.Stdout, proc.Stdin, ClientCallbacks{
		OnSessionUpdate: func(_ context.Context, params json.RawMessage) error {
			sess.handleSessionUpdate(params)
			return nil
		},
		OnRequestPermission: func(rctx context.Context, params json.RawMessage) (any, error) {
			return sess.handlePermission(rctx, params)
		},
		OnElicitation: func(rctx context.Context, params json.RawMessage) (any, error) {
			return sess.handleElicitation(rctx, params)
		},
	})
	sess.client = client

	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	initResp, err := client.Initialize(tctx)
	if err != nil {
		timedOut := errors.Is(tctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil
		sess.close()
		return nil, ring.String(), timedOut, err
	}

	sess.sysChannel = DetectSystemPromptChannel(initResp)
	if caps, ok := initResp["agentCapabilities"].(map[string]any); ok {
		sess.canLoad, _ = caps["loadSession"].(bool)
		if sc, ok := caps["sessionCapabilities"].(map[string]any); ok {
			_, sess.canResume = sc["resume"].(map[string]any)
			if !sess.canResume {
				sess.canResume, _ = sc["resume"].(bool)
			}
		}
	}

	authID := EffectiveAuthMethod(cfg.PresetID, cfg.Command, cfg.AuthMethod, resolved)
	if authID != "" {
		if err := client.Authenticate(tctx, authID); err != nil {
			timedOut := errors.Is(tctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil
			sess.close()
			return nil, ring.String(), timedOut, err
		}
	}

	sessParams := map[string]any{
		"cwd":        cwd,
		"mcpServers": []any{mcpServerEntry},
	}
	system := cfg.SessionSystem
	if system == "" {
		system = cfg.System
	}
	if ApplySystemPrompt(sessParams, sess.sysChannel, system) {
		sess.appliedSys = system
	}

	var rawSess json.RawMessage
	restored := false
	if resumeID != "" {
		restoreParams := map[string]any{
			"sessionId":  resumeID,
			"cwd":        cwd,
			"mcpServers": []any{mcpServerEntry},
		}
		ApplySystemPrompt(restoreParams, sess.sysChannel, system)
		switch {
		case sess.canResume:
			if r, rerr := client.ResumeSession(tctx, restoreParams); rerr == nil {
				rawSess = r
				sess.sessionID = resumeID
				sess.freshHistory = false
				restored = true
			}
		case sess.canLoad:
			if r, lerr := client.LoadSession(tctx, restoreParams); lerr == nil {
				rawSess = r
				sess.sessionID = resumeID
				sess.freshHistory = false
				restored = true
			}
		}
	}

	if !restored {
		rawSess, err = client.NewSession(tctx, sessParams)
		if err != nil {
			timedOut := errors.Is(tctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil
			sess.close()
			return nil, ring.String(), timedOut, err
		}
	}
	_ = json.Unmarshal(rawSess, &sess.sessResp)
	if sess.sessResp.SessionID != "" {
		sess.sessionID = sess.sessResp.SessionID
	}
	if sess.sessionID == "" {
		var fallback struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(rawSess, &fallback)
		sess.sessionID = fallback.ID
	}

	if sess.sessionID == "" {
		sess.close()
		return nil, ring.String(), false, errors.New("ACP agent returned no session ID")
	}
	return sess, "", false, nil
}

// knownArcMDTools maps ArcMD's built-in tool names so MCP-prefixed tool names
// (`mcp__arcmd__read`, `arcmd__read`, `arcmd: read`, `arcmd.read`) map cleanly
// to native localized step cards and hit previews in qaview.go.
var knownArcMDTools = map[string]bool{
	agent.ToolSearch:          true,
	agent.ToolGlob:            true,
	agent.ToolGrep:            true,
	agent.ToolRead:            true,
	agent.ToolReadImage:       true,
	agent.ToolOutline:         true,
	agent.ToolLinks:           true,
	agent.ToolCreateDoc:       true,
	agent.ToolEditDoc:         true,
	agent.ToolOrganizeDoc:     true,
	agent.ToolDailyNote:       true,
	agent.ToolManageTasks:     true,
	agent.ToolSpaceGraph:      true,
	agent.ToolDocProperties:   true,
	agent.ToolWriteWhiteboard: true,
	agent.ToolManageDatabase:  true,
	agent.ToolHistoryExport:   true,
	"arcmd_format_guide":      true,
}

// NormalizeToolName strips MCP server prefixes for ArcMD's own tools while
// preserving external ACP tool titles (such as "Bash", "Task", "WebSearch").
func NormalizeToolName(raw string) string {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "tool"
	}
	for _, prefix := range []string{"mcp__arcmd__", "arcmd__", "arcmd:", "arcmd/", "arcmd."} {
		if stripped, ok := strings.CutPrefix(name, prefix); ok {
			trimmed := strings.TrimSpace(stripped)
			if knownArcMDTools[trimmed] {
				return trimmed
			}
		}
	}
	return name
}

func (s *liveSession) handleSessionUpdate(raw json.RawMessage) {
	s.turnMu.Lock()
	cb := s.active
	s.turnMu.Unlock()
	if cb == nil {
		return
	}

	var env struct {
		SessionID string         `json:"sessionId"`
		Update    map[string]any `json:"update"`
	}
	if json.Unmarshal(raw, &env) != nil || env.Update == nil || env.SessionID != s.sessionID || (cb.ctx != nil && cb.ctx.Err() != nil) {
		return
	}
	u := env.Update
	kind, _ := u["sessionUpdate"].(string)

	switch kind {
	case "usage_update":
		if used, ok := intFromAny(u["used"]); ok && used > 0 {
			cb.mu.Lock()
			cb.contextUsed = used
			cb.mu.Unlock()
		}

	case "agent_thought_chunk":
		text := extractContentText(u["content"])
		if text != "" {
			cb.mu.Lock()
			cb.reasoningText.WriteString(text)
			cb.mu.Unlock()
			cb.emit(agent.Event{Kind: agent.ReasoningDelta, Text: text})
		}

	case "agent_message_chunk":
		text := extractContentText(u["content"])
		if text != "" {
			cb.mu.Lock()
			// If tool calls already happened after prior assistant prose, archive
			// the pre-tool narrative cleanly via StepDone before streaming new prose.
			cb.assistantText.WriteString(text)
			cb.mu.Unlock()
			cb.emit(agent.Event{Kind: agent.TextDelta, Text: text})
		}

	case "tool_call", "tool_call_update":
		toolCallID, _ := u["toolCallId"].(string)
		if toolCallID == "" {
			return
		}
		title, _ := u["title"].(string)
		status, hasStatus := u["status"].(string)
		if !hasStatus || status == "" {
			status = "in_progress"
		}

		// Skip bare progress-tick updates that carry neither a title nor terminal status.
		if title == "" && status == "in_progress" && u["rawInput"] == nil && u["rawOutput"] == nil {
			cb.mu.Lock()
			_, known := cb.startedTools[toolCallID]
			cb.mu.Unlock()
			if !known {
				return
			}
		}

		parentID := extractParentToolUseID(u)
		normName := NormalizeToolName(firstNonEmptyStr(title, toolCallID))
		argsJSON := marshalToolArgs(u["rawInput"])

		output := formatToolOutput(u["rawOutput"], u["content"])
		const maxToolOutput = 16 << 10
		if len(output) > maxToolOutput {
			output = strings.ToValidUTF8(output[:maxToolOutput], "") + "…"
		}
		cb.mu.Lock()
		if parentID != "" {
			cb.toolParents[toolCallID] = parentID
		} else {
			parentID = cb.toolParents[toolCallID]
		}
		if parentID != "" && !knownArcMDTools[normName] && !strings.HasPrefix(normName, "↳ ") {
			normName = "↳ " + normName
		}

		if cb.privateTools[toolCallID] {
			argsJSON, output = "{}", ""
		}
		idx, wasStarted := cb.startedTools[toolCallID]
		if cb.finishedTools[toolCallID] {
			cb.mu.Unlock()
			return
		}
		var flushProse string
		if !wasStarted {
			idx = len(cb.calls)
			cb.startedTools[toolCallID] = idx
			flushProse = cb.assistantText.String()
			cb.assistantText.Reset()
			cb.calls = append(cb.calls, toolRecord{
				call:  agent.ToolCall{ID: toolCallID, Name: normName, Args: argsJSON},
				prose: flushProse,
			})
		}
		rec := &cb.calls[idx]
		if u["rawInput"] != nil {
			rec.call.Args = argsJSON
		}
		if output != "" {
			rec.output = output
		}
		rec.status = status
		call := rec.call
		output = rec.output
		terminal := status == "completed" || status == "failed" || status == "cancelled"
		if terminal {
			cb.finishedTools[toolCallID] = true
		}
		cb.mu.Unlock()

		if flushProse != "" {
			cb.emit(agent.Event{
				Kind:    agent.StepDone,
				Message: agent.Message{Role: agent.Assistant, Text: flushProse, Calls: []agent.ToolCall{call}},
			})
		}
		if !wasStarted {
			cb.emit(agent.Event{Kind: agent.ToolStart, Call: call})
		}
		if terminal {
			cb.emit(agent.Event{
				Kind:    agent.ToolDone,
				Call:    call,
				Result:  output,
				IsError: status != "completed",
			})
		}
	}
}

// matchTurn also rejects a queued request dispatched by an earlier turn.
func (s *liveSession) matchTurn(ctx context.Context) *activeTurnCallbacks {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	cb := s.active
	if cb == nil || ctx.Err() != nil || (cb.ctx != nil && cb.ctx != ctx) {
		return nil
	}
	return cb
}

func (s *liveSession) handlePermission(ctx context.Context, raw json.RawMessage) (any, error) {
	cancelled := map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}
	cb := s.matchTurn(ctx)
	var p struct {
		SessionID string `json:"sessionId"`
		ToolCall  struct {
			ID    string `json:"toolCallId"`
			Title string `json:"title"`
			Kind  string `json:"kind"`
			Input any    `json:"rawInput"`
		} `json:"toolCall"`
		Options []struct {
			ID   string `json:"optionId"`
			Kind string `json:"kind"`
		} `json:"options"`
		Meta any `json:"_meta"`
	}
	if cb == nil || json.Unmarshal(raw, &p) != nil || p.SessionID != s.sessionID {
		return cancelled, nil
	}

	// Never upgrade a one-time choice to a persistent allow or deny rule.
	var allow, reject string
	seen := make(map[string]bool)
	for _, opt := range p.Options {
		if strings.TrimSpace(opt.ID) == "" || seen[opt.ID] {
			return cancelled, nil
		}
		seen[opt.ID] = true
		switch opt.Kind {
		case "allow_once":
			allow = opt.ID
		case "reject_once":
			reject = opt.ID
		}
	}
	selectOnce := func(id string, meta map[string]any) any {
		if id == "" || s.matchTurn(ctx) != cb {
			return cancelled
		}
		outcome := map[string]any{"outcome": "selected", "optionId": id}
		if len(meta) != 0 {
			outcome["_meta"] = meta
		}
		return map[string]any{"outcome": outcome}
	}
	tc := p.ToolCall
	if allow == "" || strings.TrimSpace(tc.ID) == "" {
		return cancelled, nil
	}
	if pq := ParsePermissionQuestion(p.Meta); pq != nil {
		// Question metadata must not turn a file or shell permission into a
		// harmless-looking questionnaire.
		name := strings.NewReplacer("_", "", " ", "", "-", "").Replace(strings.ToLower(tc.Title))
		valid := (pq.Source == "codex" && name == "requestuserinput") ||
			(pq.Source == "claude" && name == "askuserquestion")
		if !valid || (tc.Kind != "" && tc.Kind != "other") || cb.onQuestion == nil {
			return selectOnce(reject, nil), nil
		}
		// Some adapters echo the answer in a later tool_call_update. Keep
		// that field out of both the step preview and persisted tool history.
		for _, item := range pq.Questions {
			if item.IsSecret {
				cb.mu.Lock()
				if cb.privateTools == nil {
					cb.privateTools = make(map[string]bool)
				}
				cb.privateTools[tc.ID] = true
				if idx, ok := cb.startedTools[tc.ID]; ok {
					cb.calls[idx].call.Args = "{}"
					cb.calls[idx].output = ""
				}
				cb.mu.Unlock()
				break
			}
		}
		res, err := cb.onQuestion(ctx, pq)
		if err != nil || res.Action == QuestionCancel {
			return cancelled, nil
		}
		if res.Action != QuestionAccept || len(res.Answers) != len(pq.Questions) {
			return selectOnce(reject, nil), nil
		}
		return selectOnce(allow, BuildPermissionQuestionMeta(pq, res.Answers)), nil
	}
	if cb.mode != agent.ModeAssistant || cb.onPermission == nil {
		return selectOnce(reject, nil), nil
	}
	detail := marshalToolArgs(tc.Input)
	if detail == "{}" {
		detail = ""
	}
	decision, err := cb.onPermission(ctx, PermissionRequest{
		ToolCallID: tc.ID,
		Title:      firstNonEmptyStr(tc.Title, tc.Kind, "External Tool"),
		Kind:       tc.Kind,
		Detail:     detail,
	})
	if err != nil {
		return cancelled, nil
	}
	if decision == ApprovalAllowOnce || decision == ApprovalAllowSession {
		return selectOnce(allow, nil), nil
	}
	return selectOnce(reject, nil), nil
}

func (s *liveSession) handleElicitation(ctx context.Context, raw json.RawMessage) (any, error) {
	cb := s.matchTurn(ctx)
	var envelope struct {
		SessionID *string `json:"sessionId"`
	}
	if cb == nil || cb.onQuestion == nil || json.Unmarshal(raw, &envelope) != nil ||
		(envelope.SessionID != nil && *envelope.SessionID != s.sessionID) {
		return map[string]any{"action": "decline"}, nil
	}
	pq := ParseElicitation(raw)
	if pq == nil {
		return map[string]any{"action": "decline"}, nil
	}
	qres, err := cb.onQuestion(ctx, pq)
	if err != nil || s.matchTurn(ctx) != cb || qres.Action == QuestionCancel {
		return map[string]any{"action": "cancel"}, nil
	}
	if qres.Action != QuestionAccept || len(qres.Answers) != len(pq.Questions) {
		return map[string]any{"action": "decline"}, nil
	}
	return map[string]any{
		"action":  "accept",
		"content": BuildElicitationContent(pq, qres.Answers),
	}, nil
}

func extractContentText(v any) string {
	m, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	if m["type"] == "text" {
		s, _ := m["text"].(string)
		return s
	}
	return ""
}

func extractParentToolUseID(update map[string]any) string {
	meta, ok := update["_meta"].(map[string]any)
	if !ok {
		return ""
	}
	cc, ok := meta["claudeCode"].(map[string]any)
	if !ok {
		return ""
	}
	p, _ := cc["parentToolUseId"].(string)
	return p
}

func marshalToolArgs(rawInput any) string {
	switch v := rawInput.(type) {
	case nil:
		return "{}"
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return "{}"
		}
		if strings.HasPrefix(trimmed, "{") {
			return trimmed
		}
		b, _ := json.Marshal(map[string]string{"input": trimmed})
		return string(b)
	default:
		b, err := json.Marshal(v)
		if err != nil || len(b) == 0 || string(b) == "null" {
			return "{}"
		}
		return string(b)
	}
}

func formatToolOutput(rawOutput, content any) string {
	if s, ok := rawOutput.(string); ok && strings.TrimSpace(s) != "" {
		return s
	}
	if items, ok := content.([]any); ok && len(items) > 0 {
		var parts []string
		for _, item := range items {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			switch m["type"] {
			case "text":
				if s, _ := m["text"].(string); s != "" {
					parts = append(parts, s)
				}
			case "content":
				if inner, ok := m["content"].(map[string]any); ok && inner["type"] == "text" {
					if s, _ := inner["text"].(string); s != "" {
						parts = append(parts, s)
					}
				}
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n")
		}
	}
	if rawOutput != nil {
		if m, ok := rawOutput.(map[string]any); ok {
			if items, ok := m["content"].([]any); ok {
				return formatToolOutput(nil, items)
			}
		}
		if b, err := json.Marshal(rawOutput); err == nil && string(b) != "null" && string(b) != "{}" {
			return string(b)
		}
	}
	return ""
}

func intFromAny(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		if n >= 0 {
			return int(n), true
		}
	case int:
		if n >= 0 {
			return n, true
		}
	case json.Number:
		if i, err := n.Int64(); err == nil && i >= 0 {
			return int(i), true
		}
	}
	return 0, false
}

func parsePromptUsage(resp map[string]any, contextUsed int) agent.Usage {
	var out agent.Usage
	if u, ok := resp["usage"].(map[string]any); ok {
		in, _ := intFromAny(u["inputTokens"])
		outTok, _ := intFromAny(u["outputTokens"])
		read, _ := intFromAny(u["cachedReadTokens"])
		write, _ := intFromAny(u["cachedWriteTokens"])
		total, hasTotal := intFromAny(u["totalTokens"])
		if read+write > 0 && hasTotal && total >= in+outTok+read+write {
			in += read + write
		}
		out.Input = in
		out.Output = outTok
	}
	if contextUsed > 0 && (out.Input == 0 || out.Input > contextUsed) {
		out.Input = contextUsed
	}
	return out
}

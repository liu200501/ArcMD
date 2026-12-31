package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/acp"
	"github.com/Ciao1019/ArcMD/internal/agent"
	"github.com/Ciao1019/ArcMD/internal/agentmcp"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// qaACPState holds runtime ACP process management, detected CLI status, model
// discovery caches, and temporary settings draft buffers. Stored behind a
// pointer on qaState so qaState remains copyable.
type qaACPState struct {
	mgr             *acp.Manager
	host            acp.Host
	hasCustomHost   bool
	spawn           acp.SpawnFunc
	discover        func(context.Context, acp.DiscoverConfig) (*acp.DiscoveryResult, error)
	detected        map[string]acp.PresetStatus
	detectedChecked bool

	keys     map[string]string
	keysRead map[string]bool
	keyInput string

	argsInput    string
	argsInputFor string
	envInput     string
	envInputFor  string
	advancedOpen bool

	discoveryCancel context.CancelFunc
	models          []string
	modelsFor       string
	modelsBusy      bool
	modelsErr       error
	manualModel     bool
	caps            map[string]acp.ModelCapabilities
}

// qaPendingQuestion represents an active AskUserQuestion / elicitation/create
// prompt requested by an ACP agent inside a conversation turn.
type qaPendingQuestion struct {
	parsed   *acp.ParsedQuestion
	selected [][]string
	custom   []string
	resolved bool
	accepted bool
	ch       chan acp.QuestionResponse
}

func (q *qaPendingQuestion) canSubmit() bool {
	if q == nil || q.parsed == nil || q.resolved {
		return false
	}
	for i, item := range q.parsed.Questions {
		hasSel := i < len(q.selected) && len(q.selected[i]) > 0
		hasCustom := item.AllowCustomAnswer && i < len(q.custom) && strings.TrimSpace(q.custom[i]) != ""
		if !hasSel && !hasCustom {
			return false
		}
	}
	return len(q.parsed.Questions) > 0
}

func (q *qaPendingQuestion) summaryText() string {
	if q == nil || q.parsed == nil {
		return ""
	}
	var parts []string
	for i, item := range q.parsed.Questions {
		if item.IsSecret {
			continue
		}
		if i < len(q.custom) && strings.TrimSpace(q.custom[i]) != "" {
			parts = append(parts, strings.TrimSpace(q.custom[i]))
			continue
		}
		if i < len(q.selected) && len(q.selected[i]) > 0 {
			parts = append(parts, strings.Join(q.selected[i], ", "))
		}
	}
	return strings.Join(parts, " · ")
}

func (q *qaPendingQuestion) clearSecrets() {
	if q.parsed == nil {
		return
	}
	for i, item := range q.parsed.Questions {
		if item.IsSecret {
			if i < len(q.custom) {
				q.custom[i] = ""
			}
			if i < len(q.selected) {
				q.selected[i] = nil
			}
		}
	}
}

func (a *App) acpState() *qaACPState {
	if a.qa.acp == nil {
		a.qa.acp = &qaACPState{
			mgr:      acp.NewManager(),
			keys:     map[string]string{},
			keysRead: map[string]bool{},
			caps:     map[string]acp.ModelCapabilities{},
		}
	}
	return a.qa.acp
}

func (a *App) acpHost() acp.Host {
	st := a.acpState()
	if st.hasCustomHost {
		return st.host
	}
	return acp.DefaultHost()
}

func (a *App) closeACPConversation(spaceID, convID string) {
	if a == nil || a.qa.acp == nil || a.qa.acp.mgr == nil || convID == "" {
		return
	}
	a.qa.acp.mgr.CloseConversation(spaceID, convID)
}

func (a *App) closeACPSessions() {
	if a == nil || a.qa.acp == nil || a.qa.acp.mgr == nil {
		return
	}
	a.resetACP()
	a.qa.acp.mgr.CloseAll()
}

// resetACP also cancels questions still preparing their space overview, before
// Manager.Run has registered a turn, and invalidates in-flight discovery.
func (a *App) resetACP() {
	st := a.qa.acp
	if st == nil {
		return
	}
	for _, s := range a.qa.sessions {
		if s != nil && s.cancel != nil && len(s.turns) > 0 && s.turns[len(s.turns)-1].usesACP {
			s.cancel()
		}
		a.setQASessionAllowsWrites(s, false)
	}
	st.mgr.Reset()
	st.clearModels()
}

func (a *App) detachQASpace(id string) {
	if s := a.qa.sessions[id]; s != nil {
		a.detachQASession(s)
		delete(a.qa.sessions, id)
	}
	if a.qa.acp != nil {
		a.qa.acp.mgr.CloseSpace(id)
	}
	delete(a.qa.spaces, id)
}

func (a *App) isACPBackend() bool {
	return a != nil && a.prefs != nil && a.prefs.AI.EffectiveBackend() == prefs.AIBackendACP
}

func (a *App) activeACPPreset() acp.Preset {
	if a == nil || a.prefs == nil {
		return acp.Presets[0]
	}
	return acp.PresetOf(a.prefs.AI.ACPPreset)
}

func acpKeySecretName(presetID string) string {
	presetID = strings.TrimSpace(presetID)
	if presetID == "" {
		presetID = acp.PresetClaudeCode
	}
	return "acp-api-key-" + presetID
}

func (a *App) acpAPIKey(presetID string) string {
	st := a.acpState()
	id := acp.PresetOf(presetID).ID
	if !st.keysRead[id] {
		st.keysRead[id] = true
		if a.qa.secrets != nil {
			if v, err := a.qa.secrets.Get(acpKeySecretName(id)); err == nil {
				st.keys[id] = string(v)
			} else if !errors.Is(err, os.ErrNotExist) {
				a.qa.keyErr = err
			}
		}
	}
	return st.keys[id]
}

func (a *App) saveACPKey(presetID string) error {
	st := a.acpState()
	key := strings.TrimSpace(st.keyInput)
	if key == "" {
		return nil
	}
	if a.qa.secrets == nil {
		return fmt.Errorf(i18n.T("无法保存 API Key：%s"), i18n.T("本地凭据存储不可用"))
	}
	id := acp.PresetOf(presetID).ID
	if err := a.qa.secrets.Set(acpKeySecretName(id), []byte(key)); err != nil {
		a.notify("无法保存 API Key：%s", err.Error())
		return err
	}
	st.keys[id] = key
	st.keysRead[id] = true
	st.keyInput = ""
	a.resetACP()
	return nil
}

func (a *App) removeACPKey(presetID string) {
	st := a.acpState()
	id := acp.PresetOf(presetID).ID
	if a.qa.secrets != nil {
		if err := a.qa.secrets.Delete(acpKeySecretName(id)); err != nil {
			a.notify("无法移除 API Key：%s", err.Error())
			return
		}
	}
	delete(st.keys, id)
	st.keysRead[id] = true
	a.resetACP()
}

func (a *App) qaACPReady() error {
	if a.prefs == nil {
		return errors.New(i18n.T("无法读取设置"))
	}
	preset := a.activeACPPreset()
	if preset.ID == acp.PresetCustom && strings.TrimSpace(a.prefs.AI.ACPCommand) == "" {
		return errors.New(i18n.T("还没有设置 ACP 启动命令"))
	}
	return nil
}

func (a *App) acpModelsKey() string {
	if a.prefs == nil {
		return ""
	}
	ai := a.prefs.AI
	preset := acp.PresetOf(ai.ACPPreset)
	key := a.acpAPIKey(preset.ID)
	return acp.LaunchSignature(preset.ID, ai.ACPCommand, ai.ACPArgs, ai.ACPAuthMethod, key, ai.ACPEnv)
}

func (st *qaACPState) clearModels() {
	if st.discoveryCancel != nil {
		st.discoveryCancel()
		st.discoveryCancel = nil
	}
	st.models = nil
	st.modelsFor = ""
	st.modelsBusy = false
	st.modelsErr = nil
	st.manualModel = false
	st.caps = map[string]acp.ModelCapabilities{}
}

func (a *App) dropStaleACPModels() {
	st := a.acpState()
	if st.modelsFor != "" && st.modelsFor != a.acpModelsKey() {
		st.clearModels()
	}
}

func (a *App) refreshACPDetected() {
	st := a.acpState()
	host := a.acpHost()
	if a.qa.sync || a.win == nil {
		st.detected = host.DetectPresets()
		st.detectedChecked = true
		return
	}
	st.detectedChecked = true
	win := a.win
	go func() {
		det := host.DetectPresets()
		win.Update(func() {
			st.detected = det
			a.modelChanged()
		})
	}()
}

func (a *App) fetchACPModels() {
	st := a.acpState()
	if st.modelsBusy || a.prefs == nil {
		return
	}
	ai := &a.prefs.AI
	preset := acp.PresetOf(ai.ACPPreset)
	if strings.TrimSpace(st.keyInput) != "" {
		if err := a.saveACPKey(preset.ID); err != nil {
			st.modelsErr = err
			return
		}
	}
	if err := a.qaACPReady(); err != nil {
		st.modelsErr = err
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	st.discoveryCancel = cancel
	key := a.acpModelsKey()
	st.models, st.modelsFor, st.modelsBusy, st.modelsErr = nil, key, true, nil
	st.caps = map[string]acp.ModelCapabilities{}

	cwd := ""
	if sp := a.state.ActiveSpace(); sp != nil {
		cwd = sp.Root
	}
	cfg := acp.DiscoverConfig{
		Host:       a.acpHost(),
		PresetID:   preset.ID,
		Command:    ai.ACPCommand,
		Args:       append([]string(nil), ai.ACPArgs...),
		AuthMethod: ai.ACPAuthMethod,
		APIKey:     a.acpAPIKey(preset.ID),
		Env:        maps.Clone(ai.ACPEnv),
		Cwd:        cwd,
		Spawn:      st.spawn,
	}
	discoverFn := st.discover
	if discoverFn == nil {
		discoverFn = acp.Discover
	}

	done := func(res *acp.DiscoveryResult, err error) {
		if ctx.Err() != nil {
			return
		}
		defer cancel()
		st.discoveryCancel = nil
		defer a.modelChanged()
		a.dropStaleACPModels()
		if st.modelsFor != key {
			return
		}
		st.modelsBusy = false
		st.modelsErr = err
		if err != nil || res == nil {
			return
		}
		st.models = res.Models
		if res.Capabilities != nil {
			st.caps = res.Capabilities
		}
		if len(res.Models) > 0 {
			st.manualModel = false
			if ai.ACPModel == "" && res.DefaultModel != "" {
				ai.ACPModel = res.DefaultModel
				a.savePrefs()
			}
		}
	}

	if a.qa.sync || a.win == nil {
		res, err := discoverFn(ctx, cfg)
		done(res, err)
		return
	}
	win := a.win
	go func() {
		res, err := discoverFn(ctx, cfg)
		win.Update(func() { done(res, err) })
	}()
}

func (a *App) resolveQAQuestion(turn *qaTurn, accept bool) {
	if turn == nil || turn.pendingQuestion == nil || turn.pendingQuestion.resolved {
		return
	}
	pq := turn.pendingQuestion
	pq.resolved = true
	pq.accepted = accept
	turn.actionVer++

	resp := acp.QuestionResponse{Action: acp.QuestionDecline}
	if accept && pq.parsed != nil {
		answers := make([]acp.QuestionAnswer, len(pq.parsed.Questions))
		for i := range pq.parsed.Questions {
			var sel []string
			if i < len(pq.selected) {
				sel = append([]string(nil), pq.selected[i]...)
			}
			var cust string
			if i < len(pq.custom) {
				cust = pq.custom[i]
				if !pq.parsed.Questions[i].IsSecret {
					cust = strings.TrimSpace(cust)
				}
			}
			answers[i] = acp.QuestionAnswer{Selected: sel, Custom: cust}
		}
		resp = acp.QuestionResponse{Action: acp.QuestionAccept, Answers: answers}
	}
	pq.clearSecrets()
	if pq.ch != nil {
		select {
		case pq.ch <- resp:
		default:
		}
	}
	a.modelChanged()
}

func (a *App) cancelQAQuestion(turn *qaTurn) {
	if turn == nil || turn.pendingQuestion == nil || turn.pendingQuestion.resolved {
		return
	}
	pq := turn.pendingQuestion
	pq.resolved = true
	pq.accepted = false
	turn.actionVer++
	pq.clearSecrets()
	if pq.ch != nil {
		select {
		case pq.ch <- acp.QuestionResponse{Action: acp.QuestionCancel}:
		default:
		}
	}
}

func acpSystemPrompt(baseSystem string, mode agent.Mode) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(baseSystem))
	b.WriteString("\n\nACP integration guidelines:\n")
	if mode == agent.ModeAsk {
		b.WriteString("- An MCP server named \"arcmd\" is connected with read-only space tools (search, glob, grep, read, read_image, outline, links). Always use these arcmd MCP tools to search and read space notes so unsaved editor changes and [path#L12-L18] line citations match the open window. Never modify files or run shell commands.")
	} else {
		b.WriteString("- An MCP server named \"arcmd\" is connected with space exploration and rich authoring tools (search, glob, grep, read, read_image, outline, links, create_doc, edit_doc, organize_doc, daily_note, manage_tasks, space_graph, doc_properties, write_whiteboard, manage_database, history_and_export, arcmd_format_guide). Always use these arcmd MCP tools for reading and modifying space notes, whiteboards (.excalidraw.svg), and databases (.db.md) instead of raw shell or filesystem edits, so open editor buffers, approval cards, and ⌘Z undo history stay synchronized.")
	}
	return b.String()
}

type qaACPRun func(system string, tools []agent.Tool) ([]agent.Message, error)

// Snapshot mutable settings, credentials and conversation identity on the
// window thread. The returned worker only uses the snapshot and the bridge.
func (a *App) prepareACPQuestion(ctx context.Context, b *qaActionBridge, history []agent.Message, mode agent.Mode) qaACPRun {
	st := a.acpState()
	mgr := st.mgr
	ai := a.prefs.AI
	preset := acp.PresetOf(ai.ACPPreset)
	cfg := acp.RunConfig{
		Host:           a.acpHost(),
		SpaceID:        b.spaceID,
		ConversationID: b.session.id,
		Cwd:            b.fs.Root,
		PresetID:       preset.ID,
		Command:        ai.ACPCommand,
		Args:           slices.Clone(ai.ACPArgs),
		AuthMethod:     ai.ACPAuthMethod,
		APIKey:         a.acpAPIKey(preset.ID),
		Env:            maps.Clone(ai.ACPEnv),
		Model:          ai.ACPModel,
		Effort:         ai.ACPEffort,
		Mode:           mode,
		History:        history,
		SessionSystem:  "Use the latest <space_instructions> from ArcMD for the current document, selection and mode. Access documents through the arcmd MCP tools. In read-only mode never modify files or run commands.",
		Spawn:          st.spawn,
		OnPermission:   b.approveExternal,
		OnQuestion:     b.askACPQuestion,
	}
	return func(system string, tools []agent.Tool) ([]agent.Message, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		cfg.System = acpSystemPrompt(system, mode)
		cfg.Tools = tools
		if mode == agent.ModeAssistant {
			cfg.Tools = append(cfg.Tools, acpFormatGuideTool())
		}
		cfg.MCPCommand = agentmcp.ResolveSessionBinary()
		return mgr.Run(ctx, cfg, func(e agent.Event) {
			b.deliver(func() { b.turn.apply(e) })
		})
	}
}

func (b *qaActionBridge) approveExternal(ctx context.Context, req acp.PermissionRequest) (acp.ApprovalDecision, error) {
	// External operations share the confirmation queue but never inherit or
	// grant automatic approval for ArcMD document writes.
	if !b.async {
		return acp.ApprovalDeny, nil
	}
	detail := strings.TrimSpace(req.Kind + "\n" + req.Detail)
	ok, err := b.approve(ctx, agent.ApprovalRequest{
		ID: req.ToolCallID, Tool: req.Title, Action: req.Kind,
		Title:  fmt.Sprintf(i18n.T("允许外部工具：%s"), req.Title),
		Detail: detail, Destructive: true,
	})
	if !ok || err != nil || ctx.Err() != nil {
		return acp.ApprovalDeny, err
	}
	return acp.ApprovalAllowOnce, nil
}

func (b *qaActionBridge) askACPQuestion(ctx context.Context, pq *acp.ParsedQuestion) (acp.QuestionResponse, error) {
	if pq == nil || len(pq.Questions) == 0 || !b.async {
		return acp.QuestionResponse{Action: acp.QuestionDecline}, nil
	}
	select {
	case b.approveSem <- struct{}{}:
		defer func() { <-b.approveSem }()
	case <-ctx.Done():
		return acp.QuestionResponse{Action: acp.QuestionCancel}, ctx.Err()
	}
	sel := make([][]string, len(pq.Questions))
	for i, q := range pq.Questions {
		if !q.MultiSelect && len(q.Options) > 0 {
			sel[i] = []string{q.Options[0].Label}
		}
	}
	pending := &qaPendingQuestion{
		parsed:   pq,
		selected: sel,
		custom:   make([]string, len(pq.Questions)),
		ch:       make(chan acp.QuestionResponse, 1),
	}
	b.deliver(func() {
		if ctx.Err() == nil {
			b.turn.pendingQuestion = pending
			b.turn.actionVer++
		}
	})
	select {
	case res := <-pending.ch:
		return res, nil
	case <-ctx.Done():
		b.deliver(func() {
			if b.turn.pendingQuestion == pending {
				b.app.cancelQAQuestion(b.turn)
			}
		})
		return acp.QuestionResponse{Action: acp.QuestionCancel}, ctx.Err()
	}
}

func acpFormatGuideTool() agent.Tool {
	return agent.Tool{
		Spec: agent.ToolSpec{
			Name:        "arcmd_format_guide",
			Description: "Read ArcMD's rich Markdown, Excalidraw whiteboard (.excalidraw.svg), and multi-view database (.db.md) authoring format specification.",
			Parameters:  []byte(`{"type":"object","properties":{"topic":{"type":"string","description":"all, frontmatter, inline, blocks, tables, whiteboard, or database"}}}`),
		},
		Run: func(_ context.Context, raw json.RawMessage) (string, error) {
			topic := "all"
			if strings.Contains(string(raw), `"topic"`) {
				for _, cand := range agentmcp.FormatTopics {
					if strings.Contains(string(raw), `"`+cand+`"`) {
						topic = cand
						break
					}
				}
			}
			return agentmcp.FormatGuide(topic), nil
		},
	}
}

func formatACPEnvLines(env map[string]string) string {
	if len(env) == 0 {
		return ""
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	lines := make([]string, 0, len(keys))
	for _, k := range keys {
		lines = append(lines, k+"="+env[k])
	}
	return strings.Join(lines, "\n")
}

func parseACPEnvLines(text string) map[string]string {
	var out map[string]string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[k] = strings.TrimSpace(v)
	}
	return out
}

func acpEffortLabel(lvl string) string {
	switch lvl {
	case "":
		return i18n.T("默认")
	case "off":
		return i18n.T("关闭思考")
	case "low":
		return i18n.T("低 (Low)")
	case "medium":
		return i18n.T("中 (Medium)")
	case "high":
		return i18n.T("高 (High)")
	case "xhigh":
		return i18n.T("超高 (XHigh)")
	case "max":
		return i18n.T("最大 (Max)")
	case "ultra":
		return i18n.T("极致 (Ultra)")
	default:
		return lvl
	}
}

// settingsACP renders the Local Agent (ACP) configuration section inside Settings › AI.
func (a *App) settingsACP(pal settingsLook, sep func(), row func(key, label, note string, control func())) {
	c := ui.Current()
	st := a.acpState()
	ai := &a.prefs.AI
	if ai.ACPPreset == "" {
		ai.ACPPreset = acp.PresetClaudeCode
	}
	if !st.detectedChecked {
		a.refreshACPDetected()
	}
	a.dropStaleACPModels()

	type presetViewState struct {
		presetID string
		native   string
		hasNpx   bool
		advOpen  bool
	}
	modelView(a, func() presetViewState {
		pr := acp.PresetOf(ai.ACPPreset)
		det := st.detected[pr.ID]
		return presetViewState{pr.ID, det.NativeBin, det.HasNpx, st.advancedOpen}
	}, func() {
		preset := acp.PresetOf(ai.ACPPreset)
		det := st.detected[preset.ID]

		ui.Column().Key("acp-preset-block").Style(style.Padding(14, 0), style.Gap(8)).Children(func() {
			ui.Column().Style(style.Gap(2.5)).Children(func() {
				ui.Row().Style(style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Text(i18n.T("本地 Agent")).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(pal.text))
					if preset.ID != acp.PresetCustom {
						switch {
						case det.NativeBin != "":
							settingsStatusPill(pal, "acp-ready-pill", statusOK, i18n.T("本机已安装"))
						case det.HasNpx:
							settingsStatusPill(pal, "acp-npx-pill", statusOK, i18n.T("将通过 npx 启动，可能下载软件包"))
						default:
							settingsStatusPill(pal, "acp-miss-pill", statusWarn, i18n.T("未检测到 CLI"))
						}
					}
				})
				desc := i18n.T(preset.Description)
				if det.HasNpx && det.NativeBin == "" && preset.PackageName != "" {
					desc += " · " + preset.PackageName
					if preset.NpxVersion != "" {
						desc += "@" + preset.NpxVersion
					}
				}
				if preset.LoginHint != "" {
					desc += " · " + i18n.T(preset.LoginHint)
				}
				ui.Text(desc).Style(style.FontSize(12), style.LineHeight(1.45), style.TextColor(pal.muted))
			})

			ui.Row().Style(style.MinWidth(0), style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
				a.settingsMenuBtn(pal, "acp-preset-menu", i18n.T(preset.Name), func(m *editor.PopupMenu) {
					for _, pr := range acp.Presets {
						label := i18n.T(pr.Name)
						if pr.ID != acp.PresetCustom {
							if d := st.detected[pr.ID]; d.NativeBin != "" {
								label += " · " + i18n.T("已安装")
							}
						}
						id := pr.ID
						menuChoiceItem(m, label, preset.ID == id).OnClick(func() {
							if ai.ACPPreset == id {
								return
							}
							ai.ACPPreset = id
							ai.ACPEnv = nil
							st.envInput, st.envInputFor = "", ""
							st.argsInput = ""
							ai.ACPCommand = ""
							ai.ACPArgs = nil
							ai.ACPAuthMethod = ""
							ai.ACPModel = ""
							ai.ACPEffort = ""
							st.keyInput = ""
							st.argsInputFor = ""
							a.resetACP()
							a.savePrefs()
						})
					}
				})

				if preset.InstallHint != "" && det.NativeBin == "" {
					settingsBtn(pal, "acp-copy-install", i18n.T("复制安装命令"), sbtnSecondary, false).
						Tooltip(preset.InstallHint).OnClick(func() {
						c.WriteClipboard(preset.InstallHint)
						a.notify("已复制安装命令：%s", preset.InstallHint)
					})
				}

				if preset.ID != acp.PresetCustom {
					advLabel := i18n.T("高级参数")
					if st.advancedOpen {
						advLabel = i18n.T("收起参数")
					}
					settingsBtn(pal, "acp-toggle-adv", advLabel, sbtnSecondary, false).OnClick(func() {
						st.advancedOpen = !st.advancedOpen
					})
				}

				settingsBtn(pal, "acp-rescan", i18n.T("重新检测"), sbtnSecondary, false).OnClick(func() {
					a.refreshACPDetected()
				})
			})
		})

		showCmdFields := preset.ID == acp.PresetCustom || st.advancedOpen
		if showCmdFields {
			sep()
			syncKey := preset.ID + "\x00" + strings.Join(ai.ACPArgs, " ")
			if st.argsInputFor != syncKey {
				st.argsInput = strings.Join(ai.ACPArgs, " ")
				st.argsInputFor = syncKey
			}
			cmdPh := preset.Command
			if cmdPh == "" {
				cmdPh = "my-agent-acp"
			}
			row("acp-command", i18n.T("启动命令"), i18n.T("可执行文件名称或绝对路径，通过 stdio JSON-RPC 2.0 通信"), func() {
				settingsInputStyle(a.textInput(&ai.ACPCommand), pal).Placeholder(cmdPh).
					Style(style.Grow(1), style.MinWidth(0)).Label(i18n.T("启动命令")).OnChange(func() {
					a.resetACP()
					a.savePrefs()
				})
			})
			sep()
			argsPh := strings.Join(preset.DefaultArgs, " ")
			if argsPh == "" {
				argsPh = i18n.T("可选启动参数（空格分隔）")
			}
			row("acp-args", i18n.T("启动参数"), i18n.T("留空使用预设默认参数"), func() {
				settingsInputStyle(a.textInput(&st.argsInput), pal).Placeholder(argsPh).
					Style(style.Grow(1), style.MinWidth(0)).Label(i18n.T("启动参数")).OnChange(func() {
					ai.ACPArgs = strings.Fields(st.argsInput)
					st.argsInputFor = preset.ID + "\x00" + strings.Join(ai.ACPArgs, " ")
					a.resetACP()
					a.savePrefs()
				})
			})
			sep()
			envKey := preset.ID + "\x00" + fmt.Sprint(len(ai.ACPEnv))
			if st.envInputFor != envKey {
				st.envInput = formatACPEnvLines(ai.ACPEnv)
				st.envInputFor = envKey
			}
			row("acp-env", i18n.T("环境变量"), i18n.T("每行一个 KEY=VALUE，传给本地 Agent 子进程"), func() {
				ta := a.textArea(&st.envInput).Placeholder("KEY=VALUE")
				ta.Style(
					style.Grow(1), style.MinWidth(0), style.MinHeight(64),
					style.Radius(8.5), style.Padding(7, 10), style.FontSize(13),
					style.Background(pal.inputBg),
					style.Shadow(style.BoxShadow{Y: 1, Blur: 2, Color: pal.inputShadow}),
					style.Focused(style.Shadow(style.BoxShadow{})),
				).Label(i18n.T("环境变量"))
				ta.OnChange(func() {
					ai.ACPEnv = parseACPEnvLines(st.envInput)
					a.resetACP()
					st.envInputFor = preset.ID + "\x00" + fmt.Sprint(len(ai.ACPEnv))
					a.savePrefs()
				})
			})
		}
	})

	sep()
	type acpModelViewState struct {
		presetID    string
		model       string
		effort      string
		ready       bool
		modelsCount int
		busy        bool
		manual      bool
		errText     string
	}
	modelView(a, func() acpModelViewState {
		errTxt := ""
		if st.modelsErr != nil {
			errTxt = st.modelsErr.Error()
		}
		return acpModelViewState{
			presetID:    ai.ACPPreset,
			model:       ai.ACPModel,
			effort:      ai.ACPEffort,
			ready:       a.qaACPReady() == nil,
			modelsCount: len(st.models),
			busy:        st.modelsBusy,
			manual:      st.manualModel,
			errText:     errTxt,
		}
	}, func() {
		modelNote := i18n.T("留空则使用该本地 Agent 的默认模型，也可点击「获取模型」动态探测")
		switch {
		case st.modelsBusy:
			modelNote = i18n.T("正在启动临时 ACP 会话探测模型与思考能力…")
		case len(st.models) > 0:
			modelNote = fmt.Sprintf(i18n.T("已从本地 Agent 探测到 %d 个可用模型"), len(st.models))
		case st.modelsFor != "" && st.modelsErr == nil:
			modelNote = i18n.T("该 Agent 未返回模型列表，可留空使用默认模型或手动输入")
		}
		row("acp-model", i18n.T("模型名称"), modelNote, func() {
			sig := ui.NewSignal(ai.ACPModel)
			if len(st.models) > 0 && !st.manualModel {
				opts := st.models
				if ai.ACPModel != "" && !slices.Contains(opts, ai.ACPModel) {
					opts = append([]string{ai.ACPModel}, opts...)
				}
				ui.Combobox(sig, opts).OnChange(func() {
					ai.ACPModel = sig.Peek()
					a.savePrefs()
				}).Placeholder(i18n.T("默认模型")).Key("acp-model-choice").
					Style(style.Height(32), style.Radius(8.5), style.Grow(1), style.MinWidth(0)).
					Label(i18n.T("选择模型"))
			} else {
				settingsInputStyle(a.textInput(&ai.ACPModel), pal).
					Placeholder(i18n.T("留空使用默认模型")).
					Style(style.Grow(1), style.MinWidth(0)).
					Label(i18n.T("模型名称")).OnChange(a.savePrefs)
			}
			if len(st.models) > 0 {
				toggleLbl := i18n.T("手动输入")
				if st.manualModel {
					toggleLbl = i18n.T("从列表选择")
				}
				settingsBtn(pal, "acp-model-manual", toggleLbl, sbtnSecondary, false).OnClick(func() {
					st.manualModel = !st.manualModel
				})
			}
			fetchLbl := i18n.T("获取模型")
			if st.modelsBusy {
				fetchLbl = i18n.T("探测中…")
			}
			settingsBtn(pal, "acp-model-fetch", fetchLbl, sbtnSecondary, st.modelsBusy || a.qaACPReady() != nil).
				Tooltip(i18n.T("启动临时 ACP 会话拉取可用模型与思考档位")).
				OnClick(func() { a.fetchACPModels() })
		})

		if st.modelsErr != nil {
			ui.Text(i18n.T("探测模型失败：")+st.modelsErr.Error()).Key("acp-models-error").
				Style(style.FontSize(12), style.TextColor(pal.errInk), style.Padding(4, 0)).Selectable()
		}

		efforts := []string{""}
		if capInfo, ok := st.caps[ai.ACPModel]; ok && len(capInfo.EffortLevels) > 0 {
			efforts = append(efforts, capInfo.EffortLevels...)
		} else {
			efforts = append(efforts, "off", "low", "medium", "high", "xhigh", "max")
		}
		if ai.ACPEffort != "" && !slices.Contains(efforts, ai.ACPEffort) {
			efforts = append(efforts, ai.ACPEffort)
		}
		sep()
		row("acp-effort", i18n.T("思考深度"), i18n.T("向支持 thought_level 的本地 Agent 同步推理强度"), func() {
			a.settingsMenuBtn(pal, "acp-effort-picker", acpEffortLabel(ai.ACPEffort), func(m *editor.PopupMenu) {
				for _, lvl := range efforts {
					v := lvl
					menuChoiceItem(m, acpEffortLabel(v), ai.ACPEffort == v).OnClick(func() {
						ai.ACPEffort = v
						a.savePrefs()
					})
				}
			})
		})
	})

	// Optional authentication & API Key overrides sit below model & effort so the
	// primary zero-key workflow (Preset -> Model -> Thinking Depth) stays above the fold.
	type acpAuthState struct {
		presetID   string
		authMethod string
		savedKey   string
	}
	modelView(a, func() acpAuthState {
		pr := acp.PresetOf(ai.ACPPreset)
		return acpAuthState{pr.ID, ai.ACPAuthMethod, a.acpAPIKey(pr.ID)}
	}, func() {
		preset := acp.PresetOf(ai.ACPPreset)
		if len(preset.AuthMethods) > 0 {
			sep()
			curAuth := ai.ACPAuthMethod
			curLabel := i18n.T("自动（使用 CLI 默认登录态）")
			curNote := i18n.T("选择本地 Agent 的认证方式")
			for _, m := range preset.AuthMethods {
				if m.ID == curAuth {
					curLabel = i18n.T(m.Name)
					curNote = i18n.T(m.Description)
					break
				}
			}
			row("acp-auth", i18n.T("认证方式"), curNote, func() {
				a.settingsMenuBtn(pal, "acp-auth-picker", curLabel, func(m *editor.PopupMenu) {
					menuChoiceItem(m, i18n.T("自动（使用 CLI 默认登录态）"), curAuth == "").OnClick(func() {
						ai.ACPAuthMethod = ""
						a.resetACP()
						a.savePrefs()
					})
					for _, opt := range preset.AuthMethods {
						optID := opt.ID
						menuChoiceItem(m, i18n.T(opt.Name), curAuth == optID).OnClick(func() {
							ai.ACPAuthMethod = optID
							a.resetACP()
							a.savePrefs()
						})
					}
				})
			})
		}
		if preset.KeyEnvVar != "" {
			sep()
			saved := a.acpAPIKey(preset.ID)
			note := fmt.Sprintf(i18n.T("可选：留空直接复用本机登录态；填写后将作为 %s 传入"), preset.KeyEnvVar)
			row("acp-key", i18n.T("API Key（可选）"), note, func() {
				if saved != "" {
					ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(7), style.Align(style.Center)).Children(func() {
						ui.Box().Style(style.Width(6.5), style.Height(6.5)).Style(style.Radius(3.5), style.Background(pal.okDot), style.NoShrink(true))
						ui.Text(i18n.T("已保存")+" ••••"+lastRunes(saved, 4)).Style(style.FontSize(12.5), style.TextColor(pal.muted), style.NoWrap(true))
					})
					settingsBtn(pal, "acp-key-remove", i18n.T("移除"), sbtnDanger, false).OnClick(func() {
						a.removeACPKey(preset.ID)
					})
					return
				}
				in := settingsInputStyle(a.textInput(&st.keyInput).Password(true), pal).
					Placeholder(i18n.T("留空复用 CLI 登录态，或粘贴 API Key"))
				in.Key("acp-key-field").Style(style.Grow(1), style.MinWidth(0)).Label(i18n.T("API Key（可选）"))
				in.OnSubmit(func() { _ = a.saveACPKey(preset.ID) })
				settingsBtn(pal, "acp-key-save", i18n.T("保存"), sbtnPrimary, false).
					Disabled(func() bool { a.watchModel(); return strings.TrimSpace(st.keyInput) == "" }).
					OnClick(func() { _ = a.saveACPKey(preset.ID) })
			})
		}
	})
}

// qaQuestionPrompt renders an interactive multi-choice / free-text AskUserQuestion
// card inside the assistant chat stream.
func (a *App) qaQuestionPrompt(turn *qaTurn) {
	pq := turn.pendingQuestion
	if pq == nil || pq.parsed == nil {
		return
	}

	if pq.resolved {
		statusText := i18n.T("已跳过追问")
		badgeIcon := iconX
		badgeInk := style.Palette.TextMuted
		if pq.accepted {
			sum := pq.summaryText()
			if sum != "" {
				statusText = fmt.Sprintf(i18n.T("已回答 · %s"), sum)
			} else {
				statusText = i18n.T("已提交回答")
			}
			badgeIcon = iconCheck
			badgeInk = style.Palette.Success
		}
		ui.Row().Key("question-done").Style(
			style.Gap(7), style.Padding(6, 10), style.Radius(9), style.Align(style.Center),
			style.Background(style.Palette.Text.Alpha(0.035)),
			style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.28)),
		).Children(func() {
			ui.Icon(badgeIcon).Style(style.FontSize(12.5), style.TextColor(badgeInk), style.NoShrink(true))
			ui.Text(statusText).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Tooltip(statusText)
		})
		return
	}

	tint := style.Palette.Accent

	ui.Column().Key("question-card").
		Style(style.Gap(10), style.Padding(11, 12), style.Radius(11), style.Background(tint.Alpha(0.075)), style.BorderWidth(1), style.BorderColor(tint.Alpha(0.32))).
		Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Y(4), style.Opacity(0)))).
		Children(func() {
			ui.Row().Key("head").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Box().Key("badge").Style(style.Width(22), style.Height(22), style.Radius(6), style.Background(tint.Alpha(0.14)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
					ui.Icon(iconAsk).Style(style.FontSize(13), style.TextColor(tint))
				})
				ui.Text(i18n.T("助手需要确认细节")).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
				ui.Box().Key("tag").Style(style.Padding(2, 6), style.Radius(5), style.Background(tint.Alpha(0.14)), style.NoShrink(true)).Children(func() {
					ui.Text(i18n.T("追问")).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(tint), style.NoWrap(true))
				})
			})

			for qi, q := range pq.parsed.Questions {
				qIdx := qi
				qItem := q
				ui.Column().Key(fmt.Sprintf("q-%d", qIdx)).Style(style.Gap(6)).Children(func() {
					if qItem.Header != "" {
						qaPlainText(qItem.Header).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
					}
					if qItem.Question != "" {
						qaPlainText(qItem.Question).Style(style.FontSize(12.5), style.FontWeight(500), style.LineHeight(1.45), style.TextColor(style.Palette.Text))
					}

					for oi, opt := range qItem.Options {
						optLbl := opt.Label
						optDesc := opt.Description
						isSelected := qIdx < len(pq.selected) && slices.Contains(pq.selected[qIdx], optLbl)
						rowBg := style.Palette.Text.Alpha(0.035)
						rowBorder := style.Palette.Border.Alpha(0.24)
						if isSelected {
							rowBg = tint.Alpha(0.14)
							rowBorder = tint.Alpha(0.48)
						}
						optRow := ui.Row().Key(fmt.Sprintf("opt-%d-%d", qIdx, oi)).
							Style(style.Padding(7, 10), style.Radius(8), style.Gap(8), style.Align(style.Center), style.Background(rowBg), style.BorderWidth(1), style.BorderColor(rowBorder), style.Cursor(style.CursorPointer)).
							Style(style.Hover(style.Background(hoverTone))).
							Focusable().Role(ui.RoleButton).Label(optLbl)
						optRow.Children(func() {
							markIcon := iconCheck
							if isSelected {
								ui.Icon(markIcon).Style(style.FontSize(12.5), style.TextColor(tint), style.NoShrink(true))
							} else {
								ui.Box().Style(style.Width(12.5), style.Height(12.5), style.Radius(6.25), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.55)), style.NoShrink(true))
							}
							ui.Column().Style(style.Gap(1.5), style.Grow(1), style.Shrink(1), style.MinWidth(0)).Children(func() {
								qaPlainText(optLbl).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.Text))
								if optDesc != "" {
									ui.Text(optDesc).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.LineHeight(1.35))
								}
							})
						})
						optRow.OnClick(func() {
							for len(pq.selected) <= qIdx {
								pq.selected = append(pq.selected, nil)
							}
							if qItem.MultiSelect {
								cur := pq.selected[qIdx]
								if idx := slices.Index(cur, optLbl); idx >= 0 {
									pq.selected[qIdx] = slices.Delete(cur, idx, idx+1)
								} else {
									pq.selected[qIdx] = append(cur, optLbl)
								}
							} else {
								pq.selected[qIdx] = []string{optLbl}
								if qIdx < len(pq.custom) {
									pq.custom[qIdx] = ""
								}
							}
							turn.actionVer++
							a.modelChanged()
						})
					}

					if qItem.AllowCustomAnswer {
						for len(pq.custom) <= qIdx {
							pq.custom = append(pq.custom, "")
						}
						ph := i18n.T("其他回答（可选）…")
						if len(qItem.Options) == 0 {
							ph = i18n.T("输入回答…")
						}
						in := a.textInput(&pq.custom[qIdx]).Placeholder(ph)
						if qItem.IsSecret {
							in.Password(true)
						}
						in.Key(fmt.Sprintf("custom-%d", qIdx)).
							Style(style.Height(30), style.Radius(7.5), style.Padding(0, 9), style.Background(fieldTone), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.38))).
							Label(ph)
						in.OnChange(func() {
							turn.actionVer++
							a.modelChanged()
						})
						in.OnSubmit(func() {
							if turn.pendingQuestion == pq && pq.canSubmit() {
								a.resolveQAQuestion(turn, true)
							}
						})
						a.trackQAInputFocus(in.Element)
					}
				})
			}

			ui.Row().Key("btns").Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
				a.button("qprompt-submit", i18n.T("提交回答"), sbtnPrimary, !pq.canSubmit()).OnClick(func() {
					if turn.pendingQuestion == pq && pq.canSubmit() {
						a.resolveQAQuestion(turn, true)
					}
				})
				a.button("qprompt-skip", i18n.T("跳过"), sbtnGhost, false).OnClick(func() {
					if turn.pendingQuestion == pq {
						a.resolveQAQuestion(turn, false)
					}
				})
			})
		})
}

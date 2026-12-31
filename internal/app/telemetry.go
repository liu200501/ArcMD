package app

import (
	"context"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/cards"
	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/telemetry"
	"github.com/Ciao1019/ArcMD/internal/update"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/wiki"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	telemetryFirstFlushDelay = telemetry.FirstUploadWait // 15s after launch
	telemetryCrashFlushDelay = 20 * time.Second          // 20s after launch
	telemetryTickInterval    = 5 * time.Minute
	telemetryActiveCap       = telemetryTickInterval + 30*time.Second
)

const (
	docFeatMath uint8 = 1 << iota
	docFeatMermaid
	docFeatTransclude
	docFeatAnnotation
)

type telemetryState struct {
	rec             *telemetry.Recorder
	crashSession    *telemetry.CrashSession
	previewOpen     bool
	previewJSON     string
	lastDBViewKey   string
	nextFlush       time.Time
	firstFlushed    bool
	crashFlushAt    time.Time
	crashFlushed    bool
	lastActiveTick  time.Time
	flushing        bool
	async           bool
	seenDocFeatures map[string]uint8
	cancelTimer     func()
	timerDue        time.Time
	testOpts        func(*telemetry.Options)
}

func (a *App) telemetryUpdateMode() string {
	switch a.updateDisableReason() {
	case update.DisableNone:
		return telemetry.UpdateModeSelf
	case update.DisableAppImage:
		return telemetry.UpdateModeAppImage
	case update.DisablePackageManager:
		return telemetry.UpdateModePackage
	default:
		return telemetry.UpdateModeOther
	}
}

func (a *App) initTelemetry(existingSpaces bool) {
	if a == nil || a.cfg.Phone {
		return
	}
	usageOn := a.prefs != nil && a.prefs.TelemetryOptIn && !a.prefs.TelemetryDisabled
	crashOn := a.prefs != nil && a.prefs.CrashReportOptIn && !a.prefs.CrashReportDisabled
	opts := telemetry.Options{
		ConfigDir:     a.cfg.ConfigDir,
		AppVersion:    Version,
		Locale:        i18n.Language(),
		UpdateMode:    a.telemetryUpdateMode(),
		Enabled:       usageOn,
		IsDevBuild:    mygo.IsDev(),
		ExistingState: existingSpaces,
	}
	if a.telemetry.testOpts != nil {
		a.telemetry.testOpts(&opts)
	}
	a.telemetry.rec = telemetry.Open(opts)
	a.telemetry.rec.RecordLaunch("gui")
	a.refreshTelemetrySnapshot()
	_ = a.telemetry.rec.Save()

	a.telemetry.crashSession = telemetry.StartCrashSession(a.cfg.ConfigDir, Version, "", crashOn)
}

func (a *App) telemetryEnabled() bool {
	if a == nil || a.prefs == nil || a.cfg.Phone {
		return false
	}
	return a.prefs.TelemetryOptIn && !a.prefs.TelemetryDisabled && !telemetry.EnvDisabled()
}

func (a *App) crashReportsEnabled() bool {
	if a == nil || a.prefs == nil || a.cfg.Phone {
		return false
	}
	return a.prefs.CrashReportOptIn && !a.prefs.CrashReportDisabled && !telemetry.EnvDisabled()
}

func (a *App) setTelemetryEnabled(on bool) {
	if a == nil || a.prefs == nil {
		return
	}
	defer a.modelChanged()
	wasOn := a.telemetryEnabled()
	var age string
	if wasOn && !on && a.telemetry.rec != nil {
		age = a.telemetry.rec.InstallAgeBucket()
	}
	a.prefs.TelemetryOptIn = on
	a.prefs.TelemetryDisabled = !on
	a.telemetry.lastActiveTick = time.Time{}
	if !a.prefsBroken {
		a.savePrefs()
	}
	if a.telemetry.rec != nil {
		a.telemetry.rec.SetEnabled(on)
		if on {
			a.telemetry.rec.RecordLaunch("gui")
			a.refreshTelemetrySnapshot()
			_ = a.telemetry.rec.Save()
		}
		if a.telemetry.previewOpen {
			a.telemetry.previewJSON = a.telemetry.rec.PreviewJSON()
		}
	}
	if wasOn && !on {
		a.sendTelemetryOptout(telemetry.OptoutToggleUsage, age, false)
	}
}

func (a *App) setCrashReportsEnabled(on bool) {
	if a == nil || a.prefs == nil {
		return
	}
	defer a.modelChanged()
	a.prefs.CrashReportOptIn = on
	a.prefs.CrashReportDisabled = !on
	if !a.prefsBroken {
		a.savePrefs()
	}
	if !on {
		if a.telemetry.crashSession != nil {
			a.telemetry.crashSession.Close()
			a.telemetry.crashSession = nil
		}
		_ = telemetry.DisableCrash(a.cfg.ConfigDir)
	} else if a.telemetry.crashSession == nil && !a.cfg.Phone {
		a.telemetry.crashSession = telemetry.StartCrashSession(a.cfg.ConfigDir, Version, "", true)
	}
}

func (a *App) telemetryInc(feature string) {
	if a == nil || a.telemetry.rec == nil || feature == "" {
		return
	}
	a.telemetry.rec.Inc(feature)
}

func (a *App) recordCrashOp(op string) {
	if a == nil || a.telemetry.crashSession == nil || op == "" {
		return
	}
	a.telemetry.crashSession.RecordOp(op)
}

func (a *App) telemetryRecordDocOpen(d *document) {
	if a == nil || d == nil || d.loadErr != nil {
		return
	}
	switch {
	case d.isPDF():
		a.recordCrashOp(telemetry.OpOpenReader)
		a.telemetryInc(telemetry.FeatReaderPDF)
	case d.isBook():
		a.recordCrashOp(telemetry.OpOpenReader)
		if vault.IsEPUB(d.rel) {
			a.telemetryInc(telemetry.FeatReaderEPUB)
		} else {
			a.telemetryInc(telemetry.FeatReaderHTML)
		}
	case d.isMDZ():
		a.recordCrashOp(telemetry.OpOpenReader)
		a.telemetryInc(telemetry.FeatArchiveMDZ)
	case d.isWhiteboard():
		a.recordCrashOp(telemetry.OpOpenBoard)
		a.telemetryInc(telemetry.FeatBoardOpen)
	case d.isDatabase():
		a.recordCrashOp(telemetry.OpOpenDatabase)
		// Database view open counted via telemetryTrackDBView.
	default:
		a.recordCrashOp(telemetry.OpOpenDoc)
		a.telemetryInc(telemetry.FeatMarkdownOpen)
	}
}

func (a *App) telemetryTrackDBView() {
	if a == nil || a.telemetry.rec == nil {
		return
	}
	if a.doc == nil || !a.doc.isDatabase() || a.doc.dbView == nil || a.doc.loadErr != nil {
		a.telemetry.lastDBViewKey = ""
		return
	}
	v := a.doc.dbView.ActiveView()
	if v == nil {
		return
	}
	key := a.doc.rel + ":" + v.ID
	if a.telemetry.lastDBViewKey == key {
		return
	}
	if a.telemetry.lastDBViewKey != "" {
		a.recordCrashOp(telemetry.OpSwitchDBView)
	}
	a.telemetry.lastDBViewKey = key
	if feat := telemetry.DBViewFeature(string(v.Type)); feat != "" {
		a.telemetry.rec.Inc(feat)
	}
}

func (a *App) telemetryInspectSavedDoc(d *document) {
	if a == nil || a.telemetry.rec == nil || d == nil || d.ed == nil || d.loadErr != nil {
		return
	}
	if d.isDatabase() || d.isWhiteboard() || d.isPDF() || d.isBook() || d.isMDZ() {
		return
	}
	doc := d.ed.Committed()
	if doc == nil {
		return
	}
	var mask uint8
	var walk func([]*model.Block)
	walk = func(blocks []*model.Block) {
		for _, b := range blocks {
			if b == nil {
				continue
			}
			switch b.Kind {
			case "math":
				mask |= docFeatMath
			case "code":
				if strings.EqualFold(strings.TrimSpace(b.Language), "mermaid") {
					mask |= docFeatMermaid
				}
			case "image":
				if _, _, ok := wiki.ParseSectionRef(b.URL); ok {
					mask |= docFeatTransclude
				}
			}
			for _, r := range b.Runs {
				if r.Style.Annotation != "" {
					mask |= docFeatAnnotation
				}
				if !r.Style.NoMath && strings.Count(r.Text, "$") >= 2 {
					mask |= docFeatMath
				}
			}
			if len(b.Children) > 0 {
				walk(b.Children)
			}
		}
	}
	walk(doc.Blocks)
	if mask == 0 {
		return
	}
	if a.telemetry.seenDocFeatures == nil {
		a.telemetry.seenDocFeatures = make(map[string]uint8)
	}
	docKey := d.rel
	if d.space != nil {
		docKey = d.space.ID + "/" + d.rel
	}
	prev := a.telemetry.seenDocFeatures[docKey]
	newly := mask &^ prev
	if newly == 0 {
		return
	}
	a.telemetry.seenDocFeatures[docKey] = prev | mask
	if newly&docFeatMath != 0 {
		a.telemetry.rec.Inc(telemetry.FeatEditorMath)
	}
	if newly&docFeatMermaid != 0 {
		a.telemetry.rec.Inc(telemetry.FeatEditorMermaid)
	}
	if newly&docFeatTransclude != 0 {
		a.telemetry.rec.Inc(telemetry.FeatEditorTransclude)
	}
	if newly&docFeatAnnotation != 0 {
		a.telemetry.rec.Inc(telemetry.FeatEditorAnnotation)
	}
}

// isTreeVisibleDocPath reports whether rel belongs to the space's visible
// sidebar document tree (matching readTree: excluding assets/, *.assets/,
// custom beside-document assets folders, the space attachment folder, and
// the cards directory).
func isTreeVisibleDocPath(sp *space.Space, rel string) bool {
	if sp == nil || rel == "" {
		return false
	}
	clean := path.Clean(strings.TrimPrefix(filepath.ToSlash(rel), "/"))
	if folder := attachmentFolder(sp); folder != "" && folder != "." {
		if clean == folder || strings.HasPrefix(clean, folder+"/") {
			return false
		}
	}
	if clean == cards.DirName || strings.HasPrefix(clean, cards.DirName+"/") {
		return false
	}
	dir := path.Dir(clean)
	if dir != "." && dir != "" {
		for _, seg := range strings.Split(dir, "/") {
			if vault.IsAssetsDirNameWith(seg, sp.AssetsDirName) {
				return false
			}
		}
	}
	return true
}

func countVisibleTreeFiles(sp *space.Space, nodes []*vault.Node) int {
	n := 0
	for _, node := range nodes {
		if node == nil {
			continue
		}
		if node.Dir {
			n += countVisibleTreeFiles(sp, node.Children)
		} else if isTreeVisibleDocPath(sp, node.Path) {
			n++
		}
	}
	return n
}

func (a *App) telemetrySpaceDocCount(sp *space.Space, indexed map[string]int, hasIndex bool) int {
	if sp == nil || sp.IsExternal() {
		return 0
	}
	if sp.ID == a.treeFor {
		return len(a.docs)
	}
	if hasIndex {
		return indexed[sp.ID]
	}
	if pt, ok := a.pageTrees[sp.ID]; ok && pt.err == nil {
		return countVisibleTreeFiles(sp, pt.nodes)
	}
	return 0
}

func (a *App) refreshTelemetrySnapshot() {
	if a == nil || a.telemetry.rec == nil {
		return
	}
	spacesByID := make(map[string]*space.Space)
	if a.state != nil {
		for _, sp := range a.state.Spaces {
			if sp != nil && !sp.IsExternal() {
				spacesByID[sp.ID] = sp
			}
		}
	}
	var indexed map[string]int
	hasIndex := a.search.index != nil
	if hasIndex {
		indexed = make(map[string]int, len(spacesByID))
		a.search.index.Paths(func(spaceID, rel string) bool {
			if sp := spacesByID[spaceID]; sp != nil && isTreeVisibleDocPath(sp, rel) {
				indexed[spaceID]++
			}
			return true
		})
	}
	spacesCount := len(spacesByID)
	maxDocs := 0
	if a.state != nil {
		for _, sp := range a.state.Spaces {
			if sp == nil || sp.IsExternal() {
				continue
			}
			if n := a.telemetrySpaceDocCount(sp, indexed, hasIndex); n > maxDocs {
				maxDocs = n
			}
		}
	}
	var aiProv string
	if a.prefs != nil {
		aiProv = telemetry.NormalizeAIProvider(a.prefs.AI.EffectiveBackend(), a.prefs.AI.Provider)
	}
	var officialPlugins []string
	for _, p := range a.installed {
		if p != nil && p.Enabled {
			officialPlugins = append(officialPlugins, p.Manifest.ID)
		}
	}
	a.telemetry.rec.UpdateSnapshot(telemetry.EnvSnapshot{
		AppVersion:      Version,
		Locale:          i18n.Language(),
		UpdateMode:      a.telemetryUpdateMode(),
		SpacesCount:     spacesCount,
		MaxSpaceDocs:    maxDocs,
		AIProvider:      aiProv,
		OfficialPlugins: officialPlugins,
	})
}

func (a *App) stopTelemetryTimer() {
	if a == nil {
		return
	}
	if a.telemetry.cancelTimer != nil {
		a.telemetry.cancelTimer()
		a.telemetry.cancelTimer = nil
	}
	a.telemetry.timerDue = time.Time{}
}

func (a *App) scheduleTelemetryTimer(c *ui.Context, now, due time.Time) {
	if c == nil {
		c = a.mainCtx
	}
	wait := due.Sub(now)
	if c == nil || !windowAwake(c) || due.IsZero() || wait <= 0 {
		a.stopTelemetryTimer()
		return
	}
	if a.telemetry.cancelTimer != nil && a.telemetry.timerDue.Equal(due) {
		return
	}
	a.stopTelemetryTimer()
	a.telemetry.timerDue = due
	a.telemetry.cancelTimer = c.After(wait, func() {
		a.telemetry.cancelTimer = nil
		a.telemetry.timerDue = time.Time{}
		if !windowAwake(c) {
			return
		}
		a.telemetryTick(c)
	})
}

func (a *App) bankTelemetryActiveTime(now time.Time) {
	if a == nil || a.telemetry.rec == nil || !a.telemetryEnabled() || now.IsZero() {
		return
	}
	if a.telemetry.lastActiveTick.IsZero() {
		a.telemetry.lastActiveTick = now
		a.telemetry.rec.AddActiveSeconds(0)
		return
	}
	dt := now.Sub(a.telemetry.lastActiveTick)
	switch {
	case dt < 0:
		a.telemetry.lastActiveTick = now
	case dt > telemetryActiveCap:
		a.telemetry.rec.AddActiveSeconds(int(telemetryActiveCap / time.Second))
		a.telemetry.lastActiveTick = now
	default:
		if sec := int(dt / time.Second); sec > 0 {
			a.telemetry.rec.AddActiveSeconds(sec)
			a.telemetry.lastActiveTick = a.telemetry.lastActiveTick.Add(time.Duration(sec) * time.Second)
		}
	}
}

func (a *App) pauseTelemetryActiveTime(now time.Time) {
	if a == nil {
		return
	}
	if !a.telemetry.lastActiveTick.IsZero() {
		a.bankTelemetryActiveTime(now)
		a.telemetry.lastActiveTick = time.Time{}
	}
	a.stopTelemetryTimer()
}

func (a *App) flushAwakeTelemetryActiveTime() {
	if a == nil || a.mainCtx == nil || !windowAwake(a.mainCtx) {
		return
	}
	a.bankTelemetryActiveTime(a.mainCtx.Now())
}

func (a *App) telemetryTick(c *ui.Context) {
	if a == nil || a.cfg.Phone || a.telemetry.rec == nil {
		return
	}
	a.telemetryTrackDBView()

	if !windowAwake(c) {
		a.pauseTelemetryActiveTime(c.Now())
		return
	}

	now := c.Now()
	var due time.Time
	wantDue := func(at time.Time) {
		if !at.After(now) {
			return
		}
		if due.IsZero() || at.Before(due) {
			due = at
		}
	}

	if a.telemetryEnabled() {
		a.bankTelemetryActiveTime(now)

		if a.telemetry.nextFlush.IsZero() {
			a.telemetry.nextFlush = now.Add(telemetryFirstFlushDelay)
		}
		if !now.Before(a.telemetry.nextFlush) {
			forceFirst := !a.telemetry.firstFlushed
			a.telemetry.firstFlushed = true
			a.telemetry.nextFlush = now.Add(telemetryTickInterval)
			a.flushTelemetry(forceFirst)
		}
		wantDue(a.telemetry.nextFlush)
	}

	if a.crashReportsEnabled() && !a.telemetry.crashFlushed {
		if a.telemetry.crashFlushAt.IsZero() {
			a.telemetry.crashFlushAt = now.Add(telemetryCrashFlushDelay)
		}
		if !now.Before(a.telemetry.crashFlushAt) {
			a.telemetry.crashFlushed = true
			a.flushCrashReports()
		} else {
			wantDue(a.telemetry.crashFlushAt)
		}
	}

	if !due.IsZero() {
		a.scheduleTelemetryTimer(c, now, due)
	} else {
		a.stopTelemetryTimer()
	}
}

func (a *App) flushTelemetry(forceFirst bool) {
	if a == nil || a.telemetry.rec == nil || !a.telemetryEnabled() || a.telemetry.flushing {
		return
	}
	a.refreshTelemetrySnapshot()
	_ = a.telemetry.rec.Save()

	rec := a.telemetry.rec
	if !a.telemetry.async || a.win == nil {
		ctx, cancel := context.WithTimeout(context.Background(), telemetry.DefaultTimeout)
		defer cancel()
		_ = rec.FlushUsage(ctx, forceFirst)
		return
	}

	a.telemetry.flushing = true
	win := a.win
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), telemetry.DefaultTimeout)
		defer cancel()
		_ = rec.FlushUsage(ctx, forceFirst)
		win.Update(func() {
			a.telemetry.flushing = false
		})
	}()
}

func (a *App) flushCrashReports() {
	if a == nil || !a.crashReportsEnabled() {
		return
	}
	opts := telemetry.Options{
		ConfigDir:  a.cfg.ConfigDir,
		AppVersion: Version,
		Enabled:    true,
		IsDevBuild: mygo.IsDev(),
	}
	if a.telemetry.testOpts != nil {
		a.telemetry.testOpts(&opts)
	}
	if !a.telemetry.async || a.win == nil {
		ctx, cancel := context.WithTimeout(context.Background(), telemetry.DefaultTimeout)
		defer cancel()
		_ = telemetry.FlushCrashes(ctx, opts)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), telemetry.DefaultTimeout)
		defer cancel()
		_ = telemetry.FlushCrashes(ctx, opts)
	}()
}

func (a *App) sendTelemetryPing() {
	if a == nil || a.telemetry.rec == nil || a.cfg.Phone || !a.telemetryEnabled() {
		return
	}
	rec := a.telemetry.rec
	autoCheck := a.autoCheckUpdatesEnabled()
	if !a.telemetry.async || a.win == nil {
		ctx, cancel := context.WithTimeout(context.Background(), telemetry.DefaultTimeout)
		defer cancel()
		_ = rec.SendPing(ctx, autoCheck)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), telemetry.DefaultTimeout)
		defer cancel()
		_ = rec.SendPing(ctx, autoCheck)
	}()
}

func (a *App) sendTelemetryOptout(toggle, installAge string, usageStillEnabled bool) {
	if a == nil || a.telemetry.rec == nil || a.cfg.Phone {
		return
	}
	rec := a.telemetry.rec
	if !a.telemetry.async || a.win == nil {
		ctx, cancel := context.WithTimeout(context.Background(), telemetry.DefaultTimeout)
		defer cancel()
		rec.SendOptout(ctx, toggle, installAge, usageStillEnabled)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), telemetry.DefaultTimeout)
		defer cancel()
		rec.SendOptout(ctx, toggle, installAge, usageStillEnabled)
	}()
}

func (a *App) saveTelemetryOnQuit() {
	if a == nil {
		return
	}
	if a.telemetry.crashSession != nil {
		a.telemetry.crashSession.Close()
		a.telemetry.crashSession = nil
	}
	if a.telemetry.rec != nil && a.telemetryEnabled() {
		a.flushAwakeTelemetryActiveTime()
		a.refreshTelemetrySnapshot()
		_ = a.telemetry.rec.Save()
	}
}

func (a *App) openTelemetryPreview() {
	if a == nil {
		return
	}
	defer a.modelChanged()
	a.flushAwakeTelemetryActiveTime()
	a.refreshTelemetrySnapshot()
	if a.telemetry.rec != nil {
		a.telemetry.previewJSON = a.telemetry.rec.PreviewJSON()
	} else {
		a.telemetry.previewJSON = "{}"
	}
	a.telemetry.previewOpen = true
}

func (a *App) settingsTelemetry(pal settingsLook) {
	settingsSection(pal, i18n.T("隐私与统计"), "")

	modelView(a, func() uint64 { return a.optionsRevision }, func() {
		usageOn := a.telemetryEnabled()
		usageNote := i18n.T("仅按 UTC 日期汇总版本、系统、更新方式与分档功能使用次数，绝不包含文档内容、标题、路径、空间名或个人信息。关闭后立即删除本地缓存与安装 ID，并发送一次不带 ID 的关闭计数；每日活跃 ping 由上方「自动检查更新」控制。")
		if telemetry.EnvDisabled() {
			usageNote = i18n.T("已通过环境变量（ARCMD_TELEMETRY=off、DO_NOT_TRACK=1 或 CI）强制关闭。")
		}
		settingsToggleRow(pal, "telemetry-enabled", i18n.T("发送匿名使用统计"), usageNote, &usageOn, func() {
			if telemetry.EnvDisabled() {
				a.optionsRevision++
				a.modelChanged()
				return
			}
			a.setTelemetryEnabled(usageOn)
		})

		settingsDivider(pal)
		crashOn := a.crashReportsEnabled()
		crashNote := i18n.T("使用与使用统计隔离的独立随机 ID，仅在发生崩溃后下次启动时静默发送脱敏堆栈、固定错误码与最近低频操作名，不含文档或路径。关闭后立即删除未发记录与崩溃 ID。")
		if telemetry.EnvDisabled() {
			crashNote = i18n.T("已通过环境变量（ARCMD_TELEMETRY=off、DO_NOT_TRACK=1 或 CI）强制关闭。")
		}
		settingsToggleRow(pal, "crash-reports-enabled", i18n.T("发送崩溃报告"), crashNote, &crashOn, func() {
			if telemetry.EnvDisabled() {
				a.optionsRevision++
				a.modelChanged()
				return
			}
			a.setCrashReportsEnabled(crashOn)
		})
	})

	settingsDivider(pal)
	ui.Row().Key("telemetry-inspect-row").Style(style.Padding(14, 0), style.Gap(12), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2.5)).Children(func() {
			ui.Text(i18n.T("待上报的匿名统计数据")).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(pal.text))
			ui.Text(i18n.T("查看下一次发送的完整明文 JSON，与实际发送内容逐字节一致。")).Style(style.FontSize(12), style.LineHeight(1.45), style.TextColor(pal.muted))
		})
		settingsBtn(pal, "telemetry-preview-btn", i18n.T("查看待上报数据…"), sbtnSecondary, false).OnClick(func() {
			a.openTelemetryPreview()
		})
	})
}

func (a *App) telemetryPreviewView() {
	modelView(a, a.currentShade, func() {
		a.spaceModal("telemetry-preview", &a.telemetry.previewOpen, func(mt *ui.Theme) {
			ui.Column().Style(style.Width(540), style.Gap(12)).Children(func() {
				ui.Text(i18n.T("待上报的匿名统计数据")).Style(style.FontSize(16), style.FontWeight(650), style.TextColor(mt.Text))
				ui.Text(i18n.T("以下为 ArcMD 下一次发送的完整明文 JSON，不含任何文档内容、文件名或个人身份信息。")).
					Style(style.FontSize(12), style.LineHeight(1.5), style.TextColor(mt.TextMuted))

				ui.Box().Key("telemetry-json-well").Style(
					style.Height(300),
					style.Radius(10),
					style.Background(mt.Surface.Alpha(0.75)),
					style.BorderWidth(1),
					style.BorderColor(mt.Border.Alpha(0.7)),
					style.Overflow(style.Clip),
				).Children(func() {
					ui.ScrollView().Key("telemetry-json-scroll").Style(
						style.Width(style.Fill),
						style.Height(style.Fill),
						style.Padding(12, 14),
					).Children(func() {
						ui.Text(a.telemetry.previewJSON).Style(
							style.Font("monospace"),
							style.FontSize(11.5),
							style.LineHeight(1.55),
							style.TextColor(mt.Text),
						)
					})
				})

				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Spacer()
					a.button("telemetry-copy", i18n.T("复制 JSON"), sbtnSecondary, false).OnClick(func() {
						mygo.Clipboard.WriteText(a.telemetry.previewJSON)
						a.notify("已复制统计 JSON。")
					})
					a.button("telemetry-close", i18n.T("关闭"), sbtnPrimary, false).OnClick(func() {
						a.telemetry.previewOpen = false
						a.modelChanged()
					})
				})
			})
		})
	})
}

// Keep unused import check satisfied when space is referenced via a.state.Spaces.
var _ *space.Space

func (a *App) ensureTelemetryRecorder() *telemetry.Recorder {
	if a == nil || a.cfg.Phone {
		return nil
	}
	if a.telemetry.rec != nil {
		return a.telemetry.rec
	}
	usageOn := a.prefs != nil && a.prefs.TelemetryOptIn && !a.prefs.TelemetryDisabled
	_, spacesStatErr := os.Stat(filepath.Join(a.cfg.ConfigDir, "spaces.json"))
	opts := telemetry.Options{
		ConfigDir:     a.cfg.ConfigDir,
		AppVersion:    Version,
		Locale:        i18n.Language(),
		UpdateMode:    a.telemetryUpdateMode(),
		Enabled:       usageOn,
		IsDevBuild:    mygo.IsDev(),
		ExistingState: spacesStatErr == nil,
	}
	if a.telemetry.testOpts != nil {
		a.telemetry.testOpts(&opts)
	}
	a.telemetry.rec = telemetry.Open(opts)
	return a.telemetry.rec
}

func (a *App) ctlTelemetryStatus() (any, error) {
	a.ensureTelemetryRecorder()
	a.flushAwakeTelemetryActiveTime()
	a.refreshTelemetrySnapshot()
	var preview string
	var retired bool
	if a.telemetry.rec != nil {
		preview = a.telemetry.rec.PreviewJSON()
		retired = a.telemetry.rec.IsRetired()
	}
	return map[string]any{
		"usage_enabled":      a.telemetryEnabled(),
		"crash_enabled":      a.crashReportsEnabled(),
		"auto_check_enabled": a.autoCheckUpdatesEnabled(),
		"env_disabled":       telemetry.EnvDisabled(),
		"retired":            retired,
		"preview_json":       preview,
	}, nil
}

func (a *App) ctlTelemetryOff(raw json.RawMessage) (any, error) {
	var params struct {
		IncludeAutoCheck bool `json:"include_auto_check"`
	}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &params)
	}
	a.ensureTelemetryRecorder()
	a.setTelemetryEnabled(false)
	a.setCrashReportsEnabled(false)
	if params.IncludeAutoCheck && a.autoCheckUpdatesEnabled() {
		a.toggleAutoCheckUpdate()
	}
	return a.ctlTelemetryStatus()
}

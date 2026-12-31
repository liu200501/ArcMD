package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/cards"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/telemetry"
	"github.com/Ciao1019/ArcMD/internal/update"
	"github.com/egoist/mygo/ui"
)

func clearTelemetryEnv(t *testing.T) {
	t.Helper()
	t.Setenv("ARCMD_TELEMETRY", "")
	t.Setenv("DO_NOT_TRACK", "")
	t.Setenv("CI", "")
	t.Setenv("ARCMD_HOME", "")
	t.Setenv("ARCMD_TELEMETRY_URL", "")
}

type recordedReq struct {
	Path string
	Body []byte
}

func newTelemetryMockServer(t *testing.T) (*httptest.Server, *sync.Mutex, *[]recordedReq) {
	t.Helper()
	var mu sync.Mutex
	var reqs []recordedReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		reqs = append(reqs, recordedReq{Path: r.URL.Path, Body: body})
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(srv.Close)
	return srv, &mu, &reqs
}

func TestTelemetryDefaultsAndNoTourPrompt(t *testing.T) {
	clearTelemetryEnv(t)
	a, tt := newTestApp(t)

	if a.telemetryEnabled() {
		t.Fatal("expected usage telemetry disabled by default")
	}
	if a.crashReportsEnabled() {
		t.Fatal("expected crash reporting disabled by default")
	}
	if !a.autoCheckUpdatesEnabled() {
		t.Fatal("expected auto check updates enabled by default")
	}

	// First-run tour must not show any telemetry checkbox or consent prompt.
	a.startTour()
	settle(tt)
	for _, forbidden := range []string{"发送匿名使用统计", "发送崩溃报告", "遥测"} {
		if tt.HasText(forbidden) {
			t.Fatalf("tour unexpectedly contains telemetry prompt text %q", forbidden)
		}
	}
}

func TestTelemetrySettingsTogglesAndPreviewMatchesUpload(t *testing.T) {
	clearTelemetryEnv(t)
	srv, mu, reqs := newTelemetryMockServer(t)

	a, tt := newTestApp(t)
	a.telemetry.testOpts = func(opts *telemetry.Options) {
		opts.BaseURL = srv.URL
		opts.Client = srv.Client()
		opts.AllowInTests = true
		opts.IsDevBuild = false
	}
	a.prefs.TelemetryOptIn = true
	a.prefs.CrashReportOptIn = true
	a.initTelemetry(false)

	// Trigger a few features to verify instrumentation lands in both preview and upload.
	a.toggleFocus()
	a.toggleFocus()
	a.toggleSource()
	a.toggleSource()
	a.openPalette()
	a.palette.open = false
	a.modelChanged()

	// Open Settings → General and scroll to Privacy & Telemetry.
	a.openSettings(tabGeneral)
	settle(tt)
	tt.Scroll(ui.Point{X: 600, Y: 420}, 0, 2400)
	settle(tt)

	for _, label := range []string{"自动检查更新", "隐私与统计", "发送匿名使用统计", "发送崩溃报告", "查看待上报数据…"} {
		if !tt.HasText(label) {
			t.Fatalf("missing expected settings text %q in %v", label, tt.Texts())
		}
	}

	// Click "查看待上报数据…" to open the preview modal.
	if err := tt.Click("查看待上报数据…"); err != nil {
		t.Fatalf("click inspect preview: %v", err)
	}
	settle(tt)
	if !a.telemetry.previewOpen {
		t.Fatal("expected telemetry preview modal to open")
	}
	previewRaw := a.telemetry.previewJSON
	if !strings.Contains(previewRaw, `"workspace.focus_mode"`) {
		t.Fatalf("expected preview JSON to contain workspace.focus_mode, got:\n%s", previewRaw)
	}
	if !strings.Contains(previewRaw, `"doc.source_mode": "1"`) {
		t.Fatalf("expected toggling source mode on+off to count once (\"1\"), got:\n%s", previewRaw)
	}

	// Flush usage and verify the uploaded JSON matches preview byte-for-byte after normalizing indentation.
	a.flushTelemetry(true)
	mu.Lock()
	var usageBody []byte
	for _, r := range *reqs {
		if r.Path == "/api/v1/usage" {
			usageBody = r.Body
			break
		}
	}
	mu.Unlock()
	if len(usageBody) == 0 {
		t.Fatal("expected /api/v1/usage upload request")
	}
	var previewObj, wireObj map[string]any
	if err := json.Unmarshal([]byte(previewRaw), &previewObj); err != nil {
		t.Fatalf("unmarshal preview: %v", err)
	}
	if err := json.Unmarshal(usageBody, &wireObj); err != nil {
		t.Fatalf("unmarshal wire body: %v", err)
	}
	previewCompact, _ := json.Marshal(previewObj)
	wireCompact, _ := json.Marshal(wireObj)
	if string(previewCompact) != string(wireCompact) {
		t.Fatalf("preview JSON differs from uploaded wire JSON:\npreview: %s\nwire:    %s", previewCompact, wireCompact)
	}

	// Escape closes preview modal without closing Settings underneath.
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.telemetry.previewOpen {
		t.Fatal("expected Escape to close telemetry preview modal")
	}
	if !a.settingsOpen {
		t.Fatal("expected Settings to stay open when preview closes")
	}

	// Click the three settings toggles via ui.Tester and verify state, prefs, and cleanup.
	if err := tt.Click("发送匿名使用统计"); err != nil {
		t.Fatalf("click usage toggle off: %v", err)
	}
	settle(tt)
	if a.telemetryEnabled() || !a.prefs.TelemetryDisabled {
		t.Fatal("expected clicking usage toggle to disable usage telemetry")
	}
	if _, err := os.Stat(filepath.Join(a.cfg.ConfigDir, "telemetry.json")); !os.IsNotExist(err) {
		t.Fatalf("expected telemetry.json deleted after clicking toggle off, err=%v", err)
	}
	if err := tt.Click("发送匿名使用统计"); err != nil {
		t.Fatalf("click usage toggle on: %v", err)
	}
	settle(tt)
	if !a.telemetryEnabled() || a.prefs.TelemetryDisabled {
		t.Fatal("expected clicking usage toggle again to re-enable usage telemetry")
	}

	if err := tt.Click("发送崩溃报告"); err != nil {
		t.Fatalf("click crash toggle off: %v", err)
	}
	settle(tt)
	if a.crashReportsEnabled() || !a.prefs.CrashReportDisabled {
		t.Fatal("expected clicking crash toggle to disable crash reporting")
	}
	if _, err := os.Stat(filepath.Join(a.cfg.ConfigDir, "crash-session.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("expected crash-session.jsonl deleted after clicking crash toggle off, err=%v", err)
	}
	if err := tt.Click("发送崩溃报告"); err != nil {
		t.Fatalf("click crash toggle on: %v", err)
	}
	settle(tt)
	if !a.crashReportsEnabled() || a.prefs.CrashReportDisabled {
		t.Fatal("expected clicking crash toggle again to re-enable crash reporting")
	}

	// Scroll slightly up to bring the Updates section ("自动检查更新") into the clickable viewport.
	tt.Scroll(ui.Point{X: 600, Y: 420}, 0, -450)
	settle(tt)
	if err := tt.Click("自动检查更新"); err != nil {
		t.Fatalf("click auto-check toggle off: %v", err)
	}
	settle(tt)
	if a.autoCheckUpdatesEnabled() || !a.prefs.NoAutoCheckUpdate {
		t.Fatal("expected clicking auto-check toggle to disable auto-check updates")
	}
	if err := tt.Click("自动检查更新"); err != nil {
		t.Fatalf("click auto-check toggle on: %v", err)
	}
	settle(tt)
	if !a.autoCheckUpdatesEnabled() || a.prefs.NoAutoCheckUpdate {
		t.Fatal("expected clicking auto-check toggle again to re-enable auto-check updates")
	}
}

func TestTelemetryMaxSpaceDocsAndPaletteSearchExecAndUpdateMode(t *testing.T) {
	clearTelemetryEnv(t)
	a, _ := newTestApp(t)
	a.setTelemetryEnabled(true)

	// Add a second (inactive) space containing 19 visible Markdown files plus hidden
	// docs under assets/, *.assets/, custom AssetsDirName, AttachmentsDir, and cards/.
	otherSpace := a.state.Add("Archive", t.TempDir())
	otherSpace.AttachmentsDir = "attachments"
	otherSpace.AssetsDirName = "media"
	writeDoc := func(rel, content string) {
		full := filepath.Join(otherSpace.Root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	for i := 0; i < 19; i++ {
		writeDoc("extra-"+string(rune('a'+i/10))+string(rune('0'+i%10))+".md", "# Note\n")
	}
	// Hidden documents indexed by search.Index (via vault.ListStat) but hidden from the sidebar tree.
	writeDoc("assets/inline.excalidraw.svg", "<svg></svg>")
	writeDoc("assets/embedded.pdf", "%PDF-1.4\n")
	writeDoc("extra-a0.assets/diagram.excalidraw.svg", "<svg></svg>")
	writeDoc("sub/media/attachment.md", "# Media note\n")
	writeDoc("attachments/spec.md", "# Attachment note\n")
	writeDoc(cards.DirName+"/card1.md", "# Card\n")

	// With search.index nil, refreshTelemetrySnapshot must NOT synchronously scan disk.
	a.search.index = nil
	a.pageTrees = nil
	a.refreshTelemetrySnapshot()
	raw, ok := a.telemetry.rec.NextUsageJSON()
	if !ok {
		t.Fatal("expected usage JSON")
	}
	var p telemetry.UsagePayload
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if p.Docs != "<20" {
		t.Fatalf("expected <20 before search index populates inactive space, got %q", p.Docs)
	}

	// After refreshSearch completes, hidden assets/attachments/cards must be excluded so 19 visible docs stay "<20".
	a.refreshSearch()
	raw, _ = a.telemetry.rec.NextUsageJSON()
	_ = json.Unmarshal(raw, &p)
	if p.Docs != "<20" {
		t.Fatalf("expected hidden assets/cards/attachments excluded (19 visible docs -> <20), got %q", p.Docs)
	}

	// Adding 1 more visible doc (total 20) flips the bucket to "20-99" automatically via refreshSearch.
	writeDoc("extra-20.md", "# Twentieth\n")
	a.refreshSearch()
	raw, _ = a.telemetry.rec.NextUsageJSON()
	_ = json.Unmarshal(raw, &p)
	if p.Docs != "20-99" {
		t.Fatalf("expected 20 visible docs across spaces to bucket as 20-99, got %q", p.Docs)
	}

	// Executing a non-content palette action while query != "" must NOT increment workspace.search_exec.
	a.palette.query = "focus"
	a.runPaletteAction(action{kind: i18n.T("命令"), title: "noop", run: func() {}})
	raw, _ = a.telemetry.rec.NextUsageJSON()
	_ = json.Unmarshal(raw, &p)
	if p.Features[telemetry.FeatWorkspacePaletteExec] != "1" {
		t.Fatalf("expected palette_exec=1, got %q", p.Features[telemetry.FeatWorkspacePaletteExec])
	}
	if p.Features[telemetry.FeatWorkspaceSearchExec] != "" {
		t.Fatalf("non-content palette command should not increment search_exec, got %q", p.Features[telemetry.FeatWorkspaceSearchExec])
	}

	// Executing a content hit action increments both palette_exec and search_exec.
	a.runPaletteAction(action{kind: i18n.T("内容"), title: "hit", run: func() {}})
	raw, _ = a.telemetry.rec.NextUsageJSON()
	_ = json.Unmarshal(raw, &p)
	if p.Features[telemetry.FeatWorkspaceSearchExec] != "1" {
		t.Fatalf("expected search_exec=1 after content hit, got %q", p.Features[telemetry.FeatWorkspaceSearchExec])
	}

	// Once updates.svc is attached and asked reset (as in Run), update_mode upgrades from "other" to "self".
	a.updates.svc = &fakeUpdates{reason: update.DisableNone}
	a.updates.asked = false
	a.refreshTelemetrySnapshot()
	_ = a.telemetry.rec.Save()
	raw, _ = a.telemetry.rec.NextUsageJSON()
	_ = json.Unmarshal(raw, &p)
	if p.UpdateMode != telemetry.UpdateModeSelf {
		t.Fatalf("expected update_mode=%q after updates.svc attached, got %q", telemetry.UpdateModeSelf, p.UpdateMode)
	}
}

func TestTelemetryDisableWipesIDAndOptoutMatrix(t *testing.T) {
	clearTelemetryEnv(t)

	// Case 1: disable usage first, then disable auto_check → only 1 optout ("usage"), NOT auto_check.
	t.Run("usage off then auto_check off", func(t *testing.T) {
		srv, mu, reqs := newTelemetryMockServer(t)
		a, _ := newTestApp(t)
		a.telemetry.testOpts = func(opts *telemetry.Options) {
			opts.BaseURL = srv.URL
			opts.Client = srv.Client()
			opts.AllowInTests = true
			opts.IsDevBuild = false
		}
		a.prefs.TelemetryOptIn = true
		a.prefs.CrashReportOptIn = true
		a.initTelemetry(false)

		beforePreview := a.telemetry.rec.PreviewJSON()
		var beforeDoc struct {
			InstallID   string `json:"install_id"`
			InstallKind string `json:"install_kind"`
		}
		if err := json.Unmarshal([]byte(beforePreview), &beforeDoc); err != nil {
			t.Fatalf("unmarshal before: %v", err)
		}
		if beforeDoc.InstallID == "" || beforeDoc.InstallKind != telemetry.InstallKindFresh {
			t.Fatalf("unexpected initial install fields: %+v", beforeDoc)
		}

		// Disable usage telemetry.
		a.setTelemetryEnabled(false)
		if _, err := os.Stat(filepath.Join(a.cfg.ConfigDir, "telemetry.json")); !os.IsNotExist(err) {
			t.Fatalf("expected telemetry.json deleted immediately on disable, stat err=%v", err)
		}

		// Disable auto_check while usage is already off → must NOT send auto_check optout.
		a.toggleAutoCheckUpdate()

		mu.Lock()
		var optouts []string
		for _, r := range *reqs {
			if r.Path == "/api/v1/optout" {
				var p struct {
					Toggle string `json:"toggle"`
				}
				_ = json.Unmarshal(r.Body, &p)
				optouts = append(optouts, p.Toggle)
			}
		}
		mu.Unlock()
		if len(optouts) != 1 || optouts[0] != telemetry.OptoutToggleUsage {
			t.Fatalf("expected exactly [usage] optout, got %v", optouts)
		}

		// Re-enabling usage must rotate install_id and mark install_kind="existing".
		a.setTelemetryEnabled(true)
		afterPreview := a.telemetry.rec.PreviewJSON()
		var afterDoc struct {
			InstallID   string `json:"install_id"`
			InstallKind string `json:"install_kind"`
		}
		if err := json.Unmarshal([]byte(afterPreview), &afterDoc); err != nil {
			t.Fatalf("unmarshal after: %v", err)
		}
		if afterDoc.InstallID == "" || afterDoc.InstallID == beforeDoc.InstallID {
			t.Fatalf("expected rotated install_id on re-enable; before=%q after=%q", beforeDoc.InstallID, afterDoc.InstallID)
		}
		if afterDoc.InstallKind != telemetry.InstallKindExisting {
			t.Fatalf("expected install_kind=existing after re-enable, got %q", afterDoc.InstallKind)
		}
	})

	// Case 2: disable auto_check first (while usage is on), then disable usage → sends both once.
	t.Run("auto_check off then usage off", func(t *testing.T) {
		srv, mu, reqs := newTelemetryMockServer(t)
		a, _ := newTestApp(t)
		a.telemetry.testOpts = func(opts *telemetry.Options) {
			opts.BaseURL = srv.URL
			opts.Client = srv.Client()
			opts.AllowInTests = true
			opts.IsDevBuild = false
		}
		a.prefs.TelemetryOptIn = true
		a.prefs.CrashReportOptIn = true
		a.initTelemetry(false)

		a.toggleAutoCheckUpdate()
		a.setTelemetryEnabled(false)
		// Toggling back on and off again must NOT duplicate optout.
		a.setTelemetryEnabled(true)
		a.setTelemetryEnabled(false)

		mu.Lock()
		var optouts []string
		for _, r := range *reqs {
			if r.Path == "/api/v1/optout" {
				var p struct {
					Toggle string `json:"toggle"`
				}
				_ = json.Unmarshal(r.Body, &p)
				optouts = append(optouts, p.Toggle)
			}
		}
		mu.Unlock()
		if len(optouts) != 2 || optouts[0] != telemetry.OptoutToggleAutoCheck || optouts[1] != telemetry.OptoutToggleUsage {
			t.Fatalf("expected [auto_check usage] optouts, got %v", optouts)
		}
	})
}

func TestTelemetryDisableCrashWipesSessionAndPending(t *testing.T) {
	clearTelemetryEnv(t)
	a, _ := newTestApp(t)
	a.setCrashReportsEnabled(true)
	a.recordCrashOp(telemetry.OpOpenSettings)

	sessionPath := filepath.Join(a.cfg.ConfigDir, "crash-session.jsonl")
	if _, err := os.Stat(sessionPath); err != nil {
		t.Fatalf("expected crash-session.jsonl to exist before disable: %v", err)
	}

	a.setCrashReportsEnabled(false)
	if _, err := os.Stat(sessionPath); !os.IsNotExist(err) {
		t.Fatalf("expected crash-session.jsonl deleted on disable, err=%v", err)
	}
	if !a.prefs.CrashReportDisabled {
		t.Fatal("expected CrashReportDisabled persisted in prefs")
	}
}

func TestTelemetryTickTriggersFirstFlushAfter15s(t *testing.T) {
	clearTelemetryEnv(t)
	srv, mu, reqs := newTelemetryMockServer(t)
	a, tt := newTestApp(t)
	a.telemetry.testOpts = func(opts *telemetry.Options) {
		opts.BaseURL = srv.URL
		opts.Client = srv.Client()
		opts.AllowInTests = true
		opts.IsDevBuild = false
	}
	a.prefs.TelemetryOptIn = true
	a.initTelemetry(false)
	a.telemetry.firstFlushed = false
	a.telemetry.nextFlush = time.Time{}
	a.modelChanged()
	settle(tt)

	tt.Advance(16 * time.Second)
	settle(tt)

	mu.Lock()
	found := false
	for _, r := range *reqs {
		if r.Path == "/api/v1/usage" {
			found = true
			break
		}
	}
	mu.Unlock()
	if !found {
		t.Fatal("expected /api/v1/usage flush after 15s tick")
	}
}

func TestTelemetryActiveTimeSubSecondAndIdleReadingAndBlur(t *testing.T) {
	clearTelemetryEnv(t)

	readActiveTime := func(t *testing.T, a *App) string {
		t.Helper()
		raw, ok := a.telemetry.rec.NextUsageJSON()
		if !ok {
			t.Fatal("expected usage payload")
		}
		var p telemetry.UsagePayload
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatalf("unmarshal usage payload: %v", err)
		}
		return p.ActiveTime
	}

	t.Run("sub-second high-frequency model updates accumulate accurately", func(t *testing.T) {
		a, tt := newTestApp(t)
		a.setTelemetryEnabled(true)
		settle(tt)

		// 1800 ticks * 200ms = 360s (6m). Every single tick is < 1s, which must not
		// truncate to 0s and discard the fractional remainder.
		for i := 0; i < 1800; i++ {
			tt.Advance(200 * time.Millisecond)
			a.modelChanged()
			tt.Frame()
		}
		if got := readActiveTime(t, a); got != "5-30m" {
			t.Fatalf("expected active_time=5-30m after 6m of 200ms ticks, got %q", got)
		}
	})

	t.Run("quiet 5m foreground reading tick is not truncated below 5m", func(t *testing.T) {
		a, tt := newTestApp(t)
		a.setTelemetryEnabled(true)
		settle(tt)

		// Advance across the 15s first flush, 20s crash check, and one full 5m periodic
		// heartbeat (total 5m20s = 320s >= 5m) with zero manual modelChanged() calls.
		tt.Advance(15 * time.Second)
		tt.Frame()
		tt.Advance(5 * time.Second)
		tt.Frame()
		tt.Advance(telemetryTickInterval)
		tt.Frame()

		if got := readActiveTime(t, a); got != "5-30m" {
			t.Fatalf("expected active_time=5-30m after 5m20s quiet foreground reading, got %q", got)
		}
	})

	t.Run("window blur banks pre-blur time and excludes inactive or sleep hours", func(t *testing.T) {
		a, tt := newTestApp(t)
		a.setTelemetryEnabled(true)
		settle(tt)

		// 4m active before blur, 3h inactive while unfocused, then 1m10s active after refocus -> 5m10s ("5-30m").
		tt.Advance(4 * time.Minute)
		tt.SetWindowActive(false)
		tt.SetFocused(false)
		tt.Frame()

		tt.Advance(3 * time.Hour)
		tt.SetWindowActive(true)
		tt.SetFocused(true)
		tt.Frame()

		tt.Advance(70 * time.Second)
		a.flushAwakeTelemetryActiveTime()
		if got := readActiveTime(t, a); got != "5-30m" {
			t.Fatalf("expected active_time=5-30m (4m + 1m10s, excluding 3h inactive), got %q", got)
		}

		// A single 4-hour OS suspend/resume jump between two ticks while focused
		// must be bounded by telemetryActiveCap rather than counted as 4h (120m+).
		a.telemetry.lastActiveTick = a.mainCtx.Now().Add(-4 * time.Hour)
		a.modelChanged()
		tt.Frame()
		if got := readActiveTime(t, a); got != "5-30m" {
			t.Fatalf("expected 4h OS sleep jump while focused to stay capped in 5-30m, got %q", got)
		}
	})

	t.Run("standalone preview modal blocks window caption snap controls", func(t *testing.T) {
		a, _ := newTestApp(t)
		a.settingsOpen = false
		a.openTelemetryPreview()
		if !a.captionBlocked() {
			t.Fatal("expected captionBlocked() == true when telemetry preview modal is open")
		}
	})
}

func TestTelemetrySettingsSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render telemetry settings and preview snapshots")
	clearTelemetryEnv(t)
	for _, tc := range []struct {
		name string
		dark bool
	}{
		{"light", false},
		{"dark", true},
	} {
		a, tt := colorsMain(t, followsDesktop, tc.dark)
		a.openSettings(tabGeneral)
		settle(tt)
		tt.Scroll(ui.Point{X: 760, Y: 500}, 0, 2400)
		settle(tt)
		writePNG(t, filepath.Join(dir, "telemetry-settings-"+tc.name+".png"), tt.Image())

		a.openTelemetryPreview()
		settle(tt)
		writePNG(t, filepath.Join(dir, "telemetry-preview-"+tc.name+".png"), tt.Image())
		tt.Close()
	}
}

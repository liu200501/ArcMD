package telemetry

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
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestContractEnumsMatchCodeWhitelist(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "contract", "enums.json"))
	if err != nil {
		t.Fatalf("read enums.json: %v", err)
	}
	var enums struct {
		Features []string `json:"features"`
		CrashOps []string `json:"crash_ops"`
		Plugins  []string `json:"plugins"`
		AI       []string `json:"ai_provider"`
	}
	if err := json.Unmarshal(data, &enums); err != nil {
		t.Fatalf("unmarshal enums.json: %v", err)
	}
	if len(enums.Features) != len(validFeatures) {
		t.Fatalf("feature count mismatch: enums=%d code=%d", len(enums.Features), len(validFeatures))
	}
	for _, k := range enums.Features {
		if !IsValidFeature(k) {
			t.Fatalf("missing feature %q in code whitelist", k)
		}
	}
	if len(enums.CrashOps) != len(validCrashOps) {
		t.Fatalf("crash_ops count mismatch: enums=%d code=%d", len(enums.CrashOps), len(validCrashOps))
	}
	for _, op := range enums.CrashOps {
		if !IsValidCrashOp(op) {
			t.Fatalf("missing crash op %q in code whitelist", op)
		}
	}
	for _, p := range enums.Plugins {
		if !validOfficialPlugins[p] {
			t.Fatalf("missing plugin %q in code whitelist", p)
		}
	}
	for _, ai := range enums.AI {
		if !validAIProviders[ai] {
			t.Fatalf("missing ai_provider %q in code whitelist", ai)
		}
	}
}

func clearTestEnv(t *testing.T) {
	t.Helper()
	t.Setenv("ARCMD_TELEMETRY", "")
	t.Setenv("DO_NOT_TRACK", "")
	t.Setenv("CI", "")
	t.Setenv("ARCMD_HOME", "")
	t.Setenv("ARCMD_TELEMETRY_URL", "")
}

func TestPreviewMatchesExactSentJSONAndConcurrentProcessesDoNotLoseCounts(t *testing.T) {
	clearTestEnv(t)
	dir := t.TempDir()
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)

	var receivedBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/usage" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		receivedBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	// Simulate Desktop + MCP + CLI concurrent writes into the same ConfigDir.
	desktop := Open(Options{
		ConfigDir:    dir,
		AppVersion:   "1.0.3",
		Locale:       "zh-Hans",
		UpdateMode:   UpdateModeSelf,
		Enabled:      true,
		BaseURL:      srv.URL,
		AllowInTests: true,
		NowFn:        func() time.Time { return now },
	})
	mcpRec := Open(Options{
		ConfigDir:    dir,
		AppVersion:   "1.0.3",
		Locale:       "zh-Hans",
		UpdateMode:   UpdateModeSelf,
		Enabled:      true,
		BaseURL:      srv.URL,
		AllowInTests: true,
		NowFn:        func() time.Time { return now },
	})

	desktop.RecordLaunch("gui")
	desktop.AddActiveSeconds(600)
	desktop.Inc(FeatMarkdownOpen)
	desktop.UpdateSnapshot(EnvSnapshot{SpacesCount: 2, MaxSpaceDocs: 120, AIProvider: "deepseek"})

	mcpRec.RecordLaunch("mcp")
	for i := 0; i < 5; i++ {
		mcpRec.Inc(FeatMCPCall)
	}
	if err := mcpRec.Save(); err != nil {
		t.Fatalf("mcp Save: %v", err)
	}
	// Desktop saves AFTER MCP: must merge rather than overwrite MCP's 5 calls.
	if err := desktop.Save(); err != nil {
		t.Fatalf("desktop Save: %v", err)
	}

	previewRaw, ok := desktop.NextUsageJSON()
	if !ok {
		t.Fatal("expected NextUsageJSON to be present")
	}
	if err := desktop.FlushUsage(context.Background(), true); err != nil {
		t.Fatalf("FlushUsage: %v", err)
	}
	if string(previewRaw) != string(receivedBody) {
		t.Fatalf("preview JSON != sent JSON:\npreview=%s\nsent=%s", previewRaw, receivedBody)
	}

	var parsed UsagePayload
	if err := json.Unmarshal(receivedBody, &parsed); err != nil {
		t.Fatalf("unmarshal sent payload: %v", err)
	}
	if parsed.Launches["gui"] != "1" || parsed.Launches["mcp"] != "1" {
		t.Fatalf("lost launch counts across processes: %#v", parsed.Launches)
	}
	if parsed.Features[FeatMCPCall] != "2-5" || parsed.Features[FeatMarkdownOpen] != "1" {
		t.Fatalf("lost feature counts across processes: %#v", parsed.Features)
	}
	if parsed.ActiveTime != "5-30m" || parsed.Spaces != "2-3" || parsed.Docs != "100-499" {
		t.Fatalf("unexpected buckets: %+v", parsed)
	}
}

func TestPingWMFlagsAndClockRollback(t *testing.T) {
	clearTestEnv(t)
	dir := t.TempDir()
	now := time.Date(2026, 12, 31, 8, 0, 0, 0, time.UTC) // 2026-W53 Thu

	var pings []PingPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p PingPayload
		_ = json.NewDecoder(r.Body).Decode(&p)
		pings = append(pings, p)
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	rec := Open(Options{
		ConfigDir:    dir,
		AppVersion:   "1.0.3",
		Enabled:      false, // Ping must still fire when usage telemetry is OFF!
		BaseURL:      srv.URL,
		AllowInTests: true,
		NowFn:        func() time.Time { return now },
	})

	// Day 1: first ever ping -> d=true, w=true, m=true
	if err := rec.SendPing(context.Background(), true); err != nil {
		t.Fatalf("ping 1: %v", err)
	}
	// Same day: must not resend
	if err := rec.SendPing(context.Background(), true); err != nil {
		t.Fatalf("ping same day: %v", err)
	}
	// Clock rollback to Dec 30: must not resend
	now = time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	if err := rec.SendPing(context.Background(), true); err != nil {
		t.Fatalf("ping rollback: %v", err)
	}
	// Next day Jan 1, 2027 (still 2026-W53 Fri, new month!) -> d=true, w=false, m=true
	now = time.Date(2027, 1, 1, 8, 0, 0, 0, time.UTC)
	if err := rec.SendPing(context.Background(), true); err != nil {
		t.Fatalf("ping new month: %v", err)
	}
	// Jan 4, 2027 (2027-W01 Mon, same month!) -> d=true, w=true, m=false
	now = time.Date(2027, 1, 4, 8, 0, 0, 0, time.UTC)
	if err := rec.SendPing(context.Background(), true); err != nil {
		t.Fatalf("ping new week: %v", err)
	}

	if len(pings) != 3 {
		t.Fatalf("expected 3 pings, got %d: %+v", len(pings), pings)
	}
	if !(pings[0].D && pings[0].W && pings[0].M) {
		t.Fatalf("ping 0 unexpected: %+v", pings[0])
	}
	if !(pings[1].D && !pings[1].W && pings[1].M) {
		t.Fatalf("ping 1 (new month same ISO week) unexpected: %+v", pings[1])
	}
	if !(pings[2].D && pings[2].W && !pings[2].M) {
		t.Fatalf("ping 2 (new ISO week same month) unexpected: %+v", pings[2])
	}
}

func TestOptoutOrderNoIDAndDisableReopenExisting(t *testing.T) {
	clearTestEnv(t)
	dir := t.TempDir()
	now := time.Date(2026, 12, 31, 8, 0, 0, 0, time.UTC)

	var optouts []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		optouts = append(optouts, m)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	rec := Open(Options{
		ConfigDir:    dir,
		AppVersion:   "1.0.3",
		Enabled:      true,
		BaseURL:      srv.URL,
		AllowInTests: true,
		NowFn:        func() time.Time { return now },
	})
	rec.RecordLaunch("gui")
	_ = rec.Save()

	// Disable usage first -> sends 1 optout (new, no install_id)
	age := rec.InstallAgeBucket()
	rec.SetEnabled(false)
	rec.SendOptout(context.Background(), OptoutToggleUsage, age, false)
	// Then disable auto_check while usage is already OFF -> must NOT send second optout
	rec.SendOptout(context.Background(), OptoutToggleAutoCheck, age, false)

	if len(optouts) != 1 {
		t.Fatalf("expected 1 optout when usage turned off first, got %d: %#v", len(optouts), optouts)
	}
	if _, hasID := optouts[0]["install_id"]; hasID {
		t.Fatal("optout payload must not contain install_id")
	}
	if optouts[0]["install_age"] != InstallAgeNew || optouts[0]["toggle"] != OptoutToggleUsage {
		t.Fatalf("unexpected optout body: %#v", optouts[0])
	}

	// Re-enabling usage must generate a new install_id marked "existing".
	rec.SetEnabled(true)
	rec.RecordLaunch("gui")
	_ = rec.Save()
	raw, ok := rec.NextUsageJSON()
	if !ok {
		t.Fatal("expected usage payload after re-enable")
	}
	var p UsagePayload
	_ = json.Unmarshal(raw, &p)
	if p.InstallKind != InstallKindExisting {
		t.Fatalf("expected re-enabled install_kind=existing, got %q", p.InstallKind)
	}
}

func TestRetired410StopsCurrentVersionAndRecoversOnUpgrade(t *testing.T) {
	clearTestEnv(t)
	dir := t.TempDir()
	now := time.Date(2026, 12, 31, 8, 0, 0, 0, time.UTC)

	var mu sync.Mutex
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		if r.URL.Path == "/api/v1/ping" {
			var p PingPayload
			_ = json.NewDecoder(r.Body).Decode(&p)
			if p.AppVersion == "1.0.3" {
				w.WriteHeader(http.StatusGone)
				_, _ = w.Write([]byte(`{"retired":true}`))
				return
			}
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	rec1 := Open(Options{
		ConfigDir:    dir,
		AppVersion:   "1.0.3",
		Enabled:      true,
		BaseURL:      srv.URL,
		AllowInTests: true,
		NowFn:        func() time.Time { return now },
	})
	_ = rec1.SendPing(context.Background(), true)
	if !rec1.IsRetired() {
		t.Fatal("expected version 1.0.3 to be marked retired")
	}
	// Further sends on 1.0.3 must do nothing.
	rec1.RecordLaunch("gui")
	_ = rec1.FlushUsage(context.Background(), true)
	_ = rec1.SendPing(context.Background(), true)
	if calls != 1 {
		t.Fatalf("expected no requests after 410 retired, got %d calls", calls)
	}

	// Upgrading to 1.0.4 automatically resumes telemetry.
	rec2 := Open(Options{
		ConfigDir:    dir,
		AppVersion:   "1.0.4",
		Enabled:      true,
		BaseURL:      srv.URL,
		AllowInTests: true,
		NowFn:        func() time.Time { return now },
	})
	if rec2.IsRetired() {
		t.Fatal("upgraded version 1.0.4 should not be retired")
	}
	_ = rec2.SendPing(context.Background(), true)
	if calls != 2 {
		t.Fatalf("expected upgraded version to resume sending, got %d calls", calls)
	}
}

func TestCrashLogParsingAndSessionHarvest(t *testing.T) {
	clearTestEnv(t)
	// 1. Go 1.27.5 fatal concurrent map (empty first line, internal/runtime/maps.fatal)
	fatalRaw := "\ngoroutine 1 [running]:\ninternal/runtime/maps.fatal({0x102a, 0x20})\n\truntime/panic.go:1195 +0x3c\ngithub.com/Ciao1019/ArcMD/internal/search.(*Index).Query(0x14000, {0x102b, 0x4})\n\tgithub.com/Ciao1019/ArcMD/internal/search/index.go:214 +0x120\n"
	kind, msg, frames, ok := ParseGoCrashLog(fatalRaw)
	if !ok || kind != CrashKindFatal || msg != "concurrent_map" || len(frames) != 2 {
		t.Fatalf("unexpected fatal parse: ok=%v kind=%q msg=%q frames=%+v", ok, kind, msg, frames)
	}
	if frames[1].Func != "github.com/Ciao1019/ArcMD/internal/search.(*Index).Query" {
		t.Fatalf("expected stripped args on func, got %q", frames[1].Func)
	}

	// 2. Panic with user path in message -> message must collapse to "other", absolute path frame stripped.
	panicRaw := "panic: open /Users/alice/secret.md: permission denied\n\ngoroutine 1 [running]:\ngithub.com/egoist/mygo/ui.For[...].func4.1(0x1?)\n\tgithub.com/egoist/mygo@v1.0.0-beta.15/ui/flow.go:590 +0x20\nmain.bad()\n\t/Users/alice/local.go:12 +0x10\n"
	kind, msg, frames, ok = ParseGoCrashLog(panicRaw)
	if !ok || kind != CrashKindPanic || msg != "other" || len(frames) != 1 {
		t.Fatalf("unexpected panic parse: ok=%v kind=%q msg=%q frames=%+v", ok, kind, msg, frames)
	}

	// 3. HarvestPreviousCrash reads version + ops from crash-session.jsonl before installCrashLog.
	dir := t.TempDir()
	sess := StartCrashSession(dir, "1.0.2", "15.2", true)
	sess.RecordOp(OpOpenDoc)
	sess.RecordOp("not_in_whitelist")
	sess.RecordOp(OpToggleMindmap)
	sess.Close()

	_ = os.WriteFile(filepath.Join(dir, "crash.log"), []byte(fatalRaw), 0o600)
	now := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	if err := HarvestPreviousCrash(dir, "1.0.3", true, now); err != nil {
		t.Fatalf("HarvestPreviousCrash: %v", err)
	}
	st := readCrashState(filepath.Join(dir, crashStateFileName))
	if len(st.Pending) != 1 {
		t.Fatalf("expected 1 harvested crash, got %d", len(st.Pending))
	}
	if st.Pending[0].AppVersion != "1.0.2" {
		t.Fatalf("expected version from crash-session.jsonl (1.0.2), got %q", st.Pending[0].AppVersion)
	}
	if len(st.Pending[0].Ops) != 2 || st.Pending[0].Ops[0] != OpOpenDoc || st.Pending[0].Ops[1] != OpToggleMindmap {
		t.Fatalf("unexpected harvested ops: %#v", st.Pending[0].Ops)
	}
}

func TestEnvDisabledSuppressesAllFourUploads(t *testing.T) {
	for _, env := range []struct{ k, v string }{
		{"ARCMD_TELEMETRY", "off"},
		{"DO_NOT_TRACK", "1"},
		{"CI", "true"},
	} {
		t.Run(env.k+"="+env.v, func(t *testing.T) {
			clearTestEnv(t)
			t.Setenv(env.k, env.v)
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(http.StatusAccepted)
			}))
			defer srv.Close()

			dir := t.TempDir()
			opts := Options{
				ConfigDir:    dir,
				AppVersion:   "1.0.3",
				Enabled:      true,
				BaseURL:      srv.URL,
				AllowInTests: true,
			}
			rec := Open(opts)
			rec.RecordLaunch("gui")
			_ = rec.Save()
			_ = rec.FlushUsage(context.Background(), true)
			_ = rec.SendPing(context.Background(), true)
			rec.SendOptout(context.Background(), OptoutToggleUsage, InstallAgeNew, true)
			_ = FlushCrashes(context.Background(), opts)

			if calls != 0 {
				t.Fatalf("expected 0 requests when %s=%s, got %d", env.k, env.v, calls)
			}
		})
	}
}

type contractEnums struct {
	OS                []string `json:"os"`
	Arch              []string `json:"arch"`
	Locale            []string `json:"locale"`
	InstallKind       []string `json:"install_kind"`
	UpdateMode        []string `json:"update_mode"`
	Entry             []string `json:"entry"`
	CountBuckets      []string `json:"count_buckets"`
	ActiveTimeBuckets []string `json:"active_time_buckets"`
	SpacesBuckets     []string `json:"spaces_buckets"`
	DocsBuckets       []string `json:"docs_buckets"`
	AIProvider        []string `json:"ai_provider"`
	Plugins           []string `json:"plugins"`
	Features          []string `json:"features"`
	OptoutToggle      []string `json:"optout_toggle"`
	InstallAge        []string `json:"install_age"`
	CrashKind         []string `json:"crash_kind"`
	CrashMessage      []string `json:"crash_message"`
	CrashDisplay      []string `json:"crash_display"`
	CrashOps          []string `json:"crash_ops"`
}

func decodeStrictJSON(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("unexpected trailing tokens")
	}
	return nil
}

func validateContractExample(name string, data []byte, enums contractEnums) error {
	switch {
	case strings.HasPrefix(name, "usage"):
		var p UsagePayload
		if err := decodeStrictJSON(data, &p); err != nil {
			return err
		}
		if _, err := time.Parse("2006-01-02", p.Day); err != nil {
			return fmt.Errorf("bad day: %w", err)
		}
		if p.InstallID == "" || !slices.Contains(enums.InstallKind, p.InstallKind) {
			return fmt.Errorf("invalid install fields")
		}
		if p.AppVersion == "" || !slices.Contains(enums.OS, p.OS) || !slices.Contains(enums.Arch, p.Arch) ||
			!slices.Contains(enums.Locale, p.Locale) || !slices.Contains(enums.UpdateMode, p.UpdateMode) {
			return fmt.Errorf("invalid env enums")
		}
		for k, v := range p.Launches {
			if !slices.Contains(enums.Entry, k) || !slices.Contains(enums.CountBuckets, v) {
				return fmt.Errorf("invalid launch %s=%s", k, v)
			}
		}
		if p.Launches["gui"] != "" && p.ActiveTime == "" {
			return fmt.Errorf("gui launch requires active_time")
		}
		if p.ActiveTime != "" && !slices.Contains(enums.ActiveTimeBuckets, p.ActiveTime) {
			return fmt.Errorf("invalid active_time %q", p.ActiveTime)
		}
		if p.Spaces != "" && !slices.Contains(enums.SpacesBuckets, p.Spaces) {
			return fmt.Errorf("invalid spaces %q", p.Spaces)
		}
		if p.Docs != "" && !slices.Contains(enums.DocsBuckets, p.Docs) {
			return fmt.Errorf("invalid docs %q", p.Docs)
		}
		if p.AIProvider != "" && !slices.Contains(enums.AIProvider, p.AIProvider) {
			return fmt.Errorf("invalid ai_provider %q", p.AIProvider)
		}
		for _, pl := range p.Plugins {
			if !slices.Contains(enums.Plugins, pl) {
				return fmt.Errorf("invalid plugin %q", pl)
			}
		}
		for k, v := range p.Features {
			if !slices.Contains(enums.Features, k) || !slices.Contains(enums.CountBuckets, v) {
				return fmt.Errorf("invalid feature %s=%s", k, v)
			}
		}
		if len(p.Launches) == 0 && p.ActiveTime == "" && len(p.Features) == 0 {
			return fmt.Errorf("usage payload has no activity")
		}
		return nil

	case strings.HasPrefix(name, "ping"):
		var p PingPayload
		if err := decodeStrictJSON(data, &p); err != nil {
			return err
		}
		if !slices.Contains(enums.OS, p.OS) || p.AppVersion == "" || !p.D {
			return fmt.Errorf("invalid ping payload")
		}
		return nil

	case strings.HasPrefix(name, "optout"):
		var p OptoutPayload
		if err := decodeStrictJSON(data, &p); err != nil {
			return err
		}
		if !slices.Contains(enums.OptoutToggle, p.Toggle) ||
			!slices.Contains(enums.InstallAge, p.InstallAge) ||
			!slices.Contains(enums.OS, p.OS) || p.AppVersion == "" {
			return fmt.Errorf("invalid optout payload")
		}
		return nil

	case strings.HasPrefix(name, "crash"):
		var p CrashPayload
		if err := decodeStrictJSON(data, &p); err != nil {
			return err
		}
		if p.CrashID == "" || p.AppVersion == "" {
			return fmt.Errorf("missing crash id/version")
		}
		if _, err := time.Parse("2006-01-02", p.Day); err != nil {
			return fmt.Errorf("invalid crash day: %w", err)
		}
		if !slices.Contains(enums.OS, p.OS) || !slices.Contains(enums.Arch, p.Arch) ||
			!slices.Contains(enums.CrashKind, p.Kind) || !slices.Contains(enums.CrashMessage, p.Message) {
			return fmt.Errorf("invalid crash enums")
		}
		if p.OSVersion != "" && sanitizeOSVersion(p.OSVersion) != p.OSVersion {
			return fmt.Errorf("invalid os_version %q", p.OSVersion)
		}
		if p.Display != "" && !slices.Contains(enums.CrashDisplay, p.Display) {
			return fmt.Errorf("invalid display %q", p.Display)
		}
		if len(p.Frames) == 0 || len(p.Frames) > maxCrashFrames {
			return fmt.Errorf("invalid frame count %d", len(p.Frames))
		}
		for _, f := range p.Frames {
			if !isValidSanitizedFrame(f.Func, f.File, f.Line) {
				return fmt.Errorf("unsanitized frame %+v", f)
			}
		}
		for _, op := range p.Ops {
			if !slices.Contains(enums.CrashOps, op) {
				return fmt.Errorf("invalid crash op %q", op)
			}
		}
		return nil

	default:
		return fmt.Errorf("unknown example prefix: %s", name)
	}
}

func TestContractExamples(t *testing.T) {
	rawEnums, err := os.ReadFile(filepath.Join("testdata", "contract", "enums.json"))
	if err != nil {
		t.Fatalf("read enums.json: %v", err)
	}
	var enums contractEnums
	if err := json.Unmarshal(rawEnums, &enums); err != nil {
		t.Fatalf("unmarshal enums.json: %v", err)
	}

	validDir := filepath.Join("testdata", "contract", "examples", "valid")
	validEntries, err := os.ReadDir(validDir)
	if err != nil || len(validEntries) == 0 {
		t.Fatalf("read valid examples: err=%v count=%d", err, len(validEntries))
	}
	for _, ent := range validEntries {
		if !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(validDir, ent.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", ent.Name(), err)
		}
		if err := validateContractExample(ent.Name(), data, enums); err != nil {
			t.Errorf("valid example %s failed validation: %v", ent.Name(), err)
		}
	}

	invalidDir := filepath.Join("testdata", "contract", "examples", "invalid")
	invalidEntries, err := os.ReadDir(invalidDir)
	if err != nil || len(invalidEntries) == 0 {
		t.Fatalf("read invalid examples: err=%v count=%d", err, len(invalidEntries))
	}
	for _, ent := range invalidEntries {
		if !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(invalidDir, ent.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", ent.Name(), err)
		}
		if err := validateContractExample(ent.Name(), data, enums); err == nil {
			t.Errorf("invalid example %s unexpectedly passed validation", ent.Name())
		}
	}

	retiredBytes, err := os.ReadFile(filepath.Join("testdata", "contract", "examples", "retired-response.json"))
	if err != nil {
		t.Fatalf("read retired-response.json: %v", err)
	}
	var retired struct {
		Retired bool `json:"retired"`
	}
	if err := decodeStrictJSON(retiredBytes, &retired); err != nil || !retired.Retired {
		t.Fatalf("invalid retired-response.json: err=%v retired=%v", err, retired.Retired)
	}
}

func TestCrashLogRuntimeStackAndElidedFrames(t *testing.T) {
	// 1. g0/system-stack fatal with only "runtime stack:" (no "goroutine" section) and fp/sp/pc metadata.
	g0StackOverflow := "\nruntime stack:\nruntime.throw({0x104abc, 0x16})\n\truntime/panic.go:1094 +0x48 fp=0x16b3b2c00 sp=0x16b3b2bd0 pc=0x102837218\nruntime.newstack()\n\truntime/stack.go:1107 +0x5a0 fp=0x16b3b2d00 sp=0x16b3b2c00 pc=0x102849100\nruntime.morestack()\n\truntime/asm_arm64.s:342 +0x70 fp=0x16b3b2d10 sp=0x16b3b2d00 pc=0x102861220\n"
	kind, msg, frames, ok := ParseGoCrashLog(g0StackOverflow)
	if !ok || kind != CrashKindFatal || msg != "stack_overflow" || len(frames) != 3 {
		t.Fatalf("unexpected g0 runtime stack parse: ok=%v kind=%q msg=%q frames=%+v", ok, kind, msg, frames)
	}
	if frames[0].Func != "runtime.throw" || frames[1].Func != "runtime.newstack" || frames[1].Line != 1107 {
		t.Fatalf("unexpected g0 frames: %+v", frames)
	}

	// 2. runtime stack + goroutine stack with elided frames line: goroutine frames preferred & elided line skipped cleanly.
	bothStacks := "fatal error: stack overflow\n\nruntime stack:\nruntime.throw({0x1, 0x2})\n\truntime/panic.go:1094 +0x48\nruntime.newstack()\n\truntime/stack.go:1107 +0x5a0\n\ngoroutine 1 [running]:\n...100 frames elided...\ngithub.com/Ciao1019/ArcMD/internal/editor.(*Editor).layout(0x14000)\n\tgithub.com/Ciao1019/ArcMD/internal/editor/layout.go:412 +0x20\n"
	kind, msg, frames, ok = ParseGoCrashLog(bothStacks)
	if !ok || kind != CrashKindFatal || msg != "stack_overflow" || len(frames) != 1 {
		t.Fatalf("unexpected combined stack parse: ok=%v kind=%q msg=%q frames=%+v", ok, kind, msg, frames)
	}
	if frames[0].Func != "github.com/Ciao1019/ArcMD/internal/editor.(*Editor).layout" {
		t.Fatalf("expected user frame after elided line, got %+v", frames)
	}
}

func TestFlushCrashesQueueCapPartialDropAnd410(t *testing.T) {
	clearTestEnv(t)
	dir := t.TempDir()
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)

	// Enqueue 7 crashes; pruneCrashQueue must cap the persisted queue to maxCrashQueue (5), keeping the latest 5.
	var initial []CrashPayload
	for i := 1; i <= 7; i++ {
		initial = append(initial, CrashPayload{
			CrashID:    "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d",
			Day:        "2026-12-31",
			AppVersion: "1.0.3",
			OS:         runtime.GOOS,
			Arch:       runtime.GOARCH,
			Kind:       CrashKindPanic,
			Message:    "nil_pointer",
			Frames: []CrashFrame{
				{Func: fmt.Sprintf("main.crash%d", i), File: "github.com/Ciao1019/ArcMD/cmd/arcmd/main.go", Line: i * 10},
			},
		})
	}
	statePath := filepath.Join(dir, crashStateFileName)
	if err := writeCrashState(statePath, crashState{
		CrashID: "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d",
		Pending: pruneCrashQueue(initial, now),
	}); err != nil {
		t.Fatalf("writeCrashState: %v", err)
	}
	st := readCrashState(statePath)
	if len(st.Pending) != maxCrashQueue || st.Pending[0].Frames[0].Func != "main.crash3" || st.Pending[4].Frames[0].Func != "main.crash7" {
		t.Fatalf("expected latest %d crashes [crash3..crash7], got %d: %+v", maxCrashQueue, len(st.Pending), st.Pending)
	}

	retiredBody, err := os.ReadFile(filepath.Join("testdata", "contract", "examples", "retired-response.json"))
	if err != nil {
		t.Fatalf("read retired-response.json: %v", err)
	}

	var mu sync.Mutex
	mode := "fail-on-3rd"
	var received []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p CrashPayload
		_ = json.NewDecoder(r.Body).Decode(&p)
		mu.Lock()
		curMode := mode
		callIdx := len(received) + 1
		if curMode == "fail-on-3rd" && callIdx == 3 {
			mu.Unlock()
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if curMode == "retire" {
			mu.Unlock()
			w.WriteHeader(http.StatusGone)
			_, _ = w.Write(retiredBody)
			return
		}
		received = append(received, p.Frames[0].Func)
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	opts := Options{
		ConfigDir:    dir,
		AppVersion:   "1.0.3",
		Enabled:      true,
		BaseURL:      srv.URL,
		AllowInTests: true,
		NowFn:        func() time.Time { return now },
	}

	// First flush: sends crash3 & crash4, fails with 500 on crash5 -> must drop first 2 and keep 3 pending.
	if err := FlushCrashes(context.Background(), opts); err == nil {
		t.Fatal("expected error when 3rd crash returns 500")
	}
	st = readCrashState(statePath)
	if len(st.Pending) != 3 || st.Pending[0].Frames[0].Func != "main.crash5" {
		t.Fatalf("expected 3 remaining crashes starting at main.crash5, got %d: %+v", len(st.Pending), st.Pending)
	}

	// Second flush: server returns 410 {"retired":true} -> must mark retired and wipe remaining pending crashes.
	mu.Lock()
	mode = "retire"
	mu.Unlock()
	if err := FlushCrashes(context.Background(), opts); err != nil {
		t.Fatalf("FlushCrashes on 410: %v", err)
	}
	st = readCrashState(statePath)
	if len(st.Pending) != 0 {
		t.Fatalf("expected pending crashes cleared after 410 retired, got %d", len(st.Pending))
	}
	if !Open(opts).IsRetired() {
		t.Fatal("expected version 1.0.3 to be marked retired after crash 410")
	}
}

func TestDesktopUpdateModeNotOverwrittenByCLI(t *testing.T) {
	clearTestEnv(t)
	dir := t.TempDir()
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)

	// Case 1: Desktop records "self", then CLI saves with "other" -> must keep "self".
	desktop := Open(Options{
		ConfigDir:  dir,
		AppVersion: "1.0.3",
		Locale:     "zh-Hans",
		UpdateMode: UpdateModeSelf,
		Enabled:    true,
		NowFn:      func() time.Time { return now },
	})
	desktop.RecordLaunch("gui")
	if err := desktop.Save(); err != nil {
		t.Fatalf("desktop Save: %v", err)
	}

	cliRec := Open(Options{
		ConfigDir:  dir,
		AppVersion: "1.0.3",
		Locale:     "zh-Hans",
		UpdateMode: UpdateModeOther,
		Enabled:    true,
		NowFn:      func() time.Time { return now },
	})
	cliRec.RecordLaunch("cli")
	if err := cliRec.Save(); err != nil {
		t.Fatalf("cli Save: %v", err)
	}

	raw, ok := desktop.NextUsageJSON()
	if !ok {
		t.Fatal("expected usage payload")
	}
	var p UsagePayload
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if p.UpdateMode != UpdateModeSelf {
		t.Fatalf("CLI clobbered desktop update_mode: got %q, want %q", p.UpdateMode, UpdateModeSelf)
	}

	// Case 2: CLI runs first ("other"), then Desktop updates snapshot to "self" -> upgrades to "self".
	dir2 := t.TempDir()
	cliFirst := Open(Options{
		ConfigDir:  dir2,
		AppVersion: "1.0.3",
		UpdateMode: UpdateModeOther,
		Enabled:    true,
		NowFn:      func() time.Time { return now },
	})
	cliFirst.RecordLaunch("cli")
	_ = cliFirst.Save()

	desktopSecond := Open(Options{
		ConfigDir:  dir2,
		AppVersion: "1.0.3",
		UpdateMode: UpdateModeOther,
		Enabled:    true,
		NowFn:      func() time.Time { return now },
	})
	desktopSecond.UpdateSnapshot(EnvSnapshot{UpdateMode: UpdateModeSelf, SpacesCount: 1})
	_ = desktopSecond.Save()

	raw2, ok := desktopSecond.NextUsageJSON()
	if !ok {
		t.Fatal("expected usage payload in dir2")
	}
	var p2 UsagePayload
	_ = json.Unmarshal(raw2, &p2)
	if p2.UpdateMode != UpdateModeSelf {
		t.Fatalf("desktop failed to upgrade update_mode from CLI's other: got %q, want %q", p2.UpdateMode, UpdateModeSelf)
	}
}

func TestDetectOSVersionAndAutoPopulatedInCrashSession(t *testing.T) {
	clearTestEnv(t)
	v := DetectOSVersion()
	if v != "" && sanitizeOSVersion(v) != v {
		t.Fatalf("DetectOSVersion returned invalid version %q", v)
	}
	if (runtime.GOOS == "darwin" || runtime.GOOS == "windows") && v == "" {
		t.Fatalf("expected non-empty DetectOSVersion on %s", runtime.GOOS)
	}

	dir := t.TempDir()
	sess := StartCrashSession(dir, "1.0.3", "", true)
	if sess == nil {
		t.Fatal("expected CrashSession")
	}
	sess.Close()
	hdr, _ := readPreviousCrashSession(filepath.Join(dir, crashSessionFileName))
	if hdr.OSVersion != v {
		t.Fatalf("expected crash-session os_version=%q, got %q", v, hdr.OSVersion)
	}
}

func TestIsDevCLIAndPeekPreviewReadOnly(t *testing.T) {
	clearTestEnv(t)
	t.Setenv("MYGO_ENV", "")
	if !IsDevCLI() {
		t.Fatal("expected IsDevCLI() == true for untrimmed test binary")
	}
	t.Setenv("MYGO_ENV", "production")
	if IsDevCLI() {
		t.Fatal("expected IsDevCLI() == false when MYGO_ENV=production")
	}

	dir := t.TempDir()
	rec := Open(Options{ConfigDir: dir, AppVersion: "1.0.3", Enabled: true})
	if got := rec.PeekPreviewJSON(); got != "{}" {
		t.Fatalf("expected empty preview on fresh dir, got %q", got)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("PeekPreviewJSON must not create files on disk, found %d entries", len(entries))
	}
}

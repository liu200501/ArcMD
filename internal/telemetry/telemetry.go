package telemetry

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
)

const (
	MaxPendingDays  = 7
	MinUploadGap    = 2 * time.Hour
	FirstUploadWait = 15 * time.Second
	DefaultTimeout  = 5 * time.Second
	CLIFlushTimeout = 2 * time.Second

	usageFileName = "telemetry.json"
	marksFileName = "telemetry-marks.json"
	lockFileName  = "telemetry.lock"
)

// EnvSnapshot captures non-private workspace metadata for bucketing.
type EnvSnapshot struct {
	AppVersion      string
	Locale          string
	UpdateMode      string
	SpacesCount     int
	MaxSpaceDocs    int
	AIProvider      string
	OfficialPlugins []string
}

type dayCounters struct {
	Day           string         `json:"day"`
	AppVersion    string         `json:"app_version"`
	OS            string         `json:"os"`
	Arch          string         `json:"arch"`
	Locale        string         `json:"locale"`
	UpdateMode    string         `json:"update_mode"`
	LaunchGUI     int            `json:"launch_gui,omitempty"`
	LaunchCLI     int            `json:"launch_cli,omitempty"`
	LaunchMCP     int            `json:"launch_mcp,omitempty"`
	DesktopRan    bool           `json:"desktop_ran,omitempty"`
	ActiveSeconds int            `json:"active_seconds,omitempty"`
	SpacesCount   int            `json:"spaces_count,omitempty"`
	MaxSpaceDocs  int            `json:"max_space_docs,omitempty"`
	HasScale      bool           `json:"has_scale,omitempty"`
	AIProvider    string         `json:"ai_provider,omitempty"`
	Plugins       []string       `json:"plugins,omitempty"`
	Features      map[string]int `json:"features,omitempty"`
	LastSentSig   string         `json:"last_sent_sig,omitempty"`
	LastSentAt    string         `json:"last_sent_at,omitempty"`
}

type usageState struct {
	InstallID         string        `json:"install_id"`
	InstallKind       string        `json:"install_kind"`
	FirstRecordedDate string        `json:"first_recorded_date"`
	Days              []dayCounters `json:"days,omitempty"`
}

// MarksState is stored in telemetry-marks.json with zero identifying IDs and
// persists across toggle disable/re-enable cycles.
type MarksState struct {
	LastPingDay          string `json:"last_ping_day,omitempty"`
	OptoutUsageSent      bool   `json:"optout_usage_sent,omitempty"`
	OptoutAutoCheckSent  bool   `json:"optout_auto_check_sent,omitempty"`
	StoppedVersion       string `json:"stopped_version,omitempty"`
	CLINoticeShown       bool   `json:"cli_notice_shown,omitempty"`
	UsageWasDisabledOnce bool   `json:"usage_was_disabled_once,omitempty"`
}

// Options configures a Recorder instance.
type Options struct {
	ConfigDir     string
	AppVersion    string
	Locale        string
	UpdateMode    string
	Enabled       bool
	BaseURL       string // optional test override; empty falls back to ARCMD_TELEMETRY_URL / DefaultBaseURL
	Client        *http.Client
	NowFn         func() time.Time
	AllowInTests  bool
	IsDevBuild    bool
	ExistingState bool // true when spaces.json already existed prior to first telemetry init
}

type pendingDelta struct {
	day           string
	launchGUI     int
	launchCLI     int
	launchMCP     int
	desktopRan    bool
	activeSeconds int
	features      map[string]int
}

// Recorder buffers local usage deltas and merges them safely across GUI, CLI,
// and MCP processes via cross-process file locking.
type Recorder struct {
	mu           sync.Mutex
	configDir    string
	usagePath    string
	marksPath    string
	lockPath     string
	appVersion   string
	locale       string
	updateMode   string
	osName       string
	arch         string
	enabled      bool
	existingInit bool
	baseURL      string
	allowInTests bool
	isDevBuild   bool
	client       *http.Client
	nowFn        func() time.Time

	snapshot EnvSnapshot
	hasSnap  bool
	delta    pendingDelta
}

// Open initializes a Recorder bound to configDir.
func Open(opts Options) *Recorder {
	nowFn := opts.NowFn
	if nowFn == nil {
		nowFn = time.Now
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: DefaultTimeout}
	}
	ver := strings.TrimPrefix(strings.TrimSpace(opts.AppVersion), "v")
	if ver == "" {
		ver = "0.0.0"
	}
	um := normalizeUpdateMode(opts.UpdateMode)
	r := &Recorder{
		configDir:    opts.ConfigDir,
		usagePath:    filepath.Join(opts.ConfigDir, usageFileName),
		marksPath:    filepath.Join(opts.ConfigDir, marksFileName),
		lockPath:     filepath.Join(opts.ConfigDir, lockFileName),
		appVersion:   ver,
		locale:       NormalizeLocale(opts.Locale),
		updateMode:   um,
		osName:       runtime.GOOS,
		arch:         runtime.GOARCH,
		enabled:      opts.Enabled,
		existingInit: opts.ExistingState,
		baseURL:      strings.TrimSpace(opts.BaseURL),
		allowInTests: opts.AllowInTests,
		isDevBuild:   opts.IsDevBuild,
		client:       client,
		nowFn:        nowFn,
	}
	return r
}

func normalizeUpdateMode(m string) string {
	switch m {
	case UpdateModeSelf, UpdateModeAppImage, UpdateModePackage, UpdateModeOther:
		return m
	default:
		return UpdateModeOther
	}
}

func newUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func (r *Recorder) todayStr() string {
	return r.nowFn().UTC().Format("2006-01-02")
}

func (r *Recorder) ensureDeltaDayLocked(day string) {
	if r.delta.day != day {
		r.delta = pendingDelta{day: day}
	}
}

func (r *Recorder) isStoppedLocked(marks *MarksState) bool {
	return marks != nil && marks.StoppedVersion != "" && marks.StoppedVersion == r.appVersion
}

// IsRetired reports whether the current version was stopped by a server 410 response.
func (r *Recorder) IsRetired() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	marks := r.readMarksUnlocked()
	return r.isStoppedLocked(&marks)
}

// RecordLaunch increments the launch counter for "gui", "cli", or "mcp".
func (r *Recorder) RecordLaunch(entry string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled || EnvDisabled() {
		return
	}
	r.ensureDeltaDayLocked(r.todayStr())
	switch entry {
	case "gui":
		r.delta.launchGUI++
		r.delta.desktopRan = true
	case "cli":
		r.delta.launchCLI++
	case "mcp":
		r.delta.launchMCP++
	}
}

// AddActiveSeconds records foreground desktop usage duration.
func (r *Recorder) AddActiveSeconds(sec int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled || EnvDisabled() {
		return
	}
	r.ensureDeltaDayLocked(r.todayStr())
	r.delta.desktopRan = true
	if sec > 0 {
		r.delta.activeSeconds += sec
	}
}

// Inc increments a whitelisted feature counter.
func (r *Recorder) Inc(feature string) {
	if !IsValidFeature(feature) {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled || EnvDisabled() {
		return
	}
	r.ensureDeltaDayLocked(r.todayStr())
	if r.delta.features == nil {
		r.delta.features = make(map[string]int)
	}
	r.delta.features[feature]++
}

// UpdateSnapshot refreshes non-identifying workspace metadata.
func (r *Recorder) UpdateSnapshot(snap EnvSnapshot) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if snap.AppVersion != "" {
		r.appVersion = strings.TrimPrefix(strings.TrimSpace(snap.AppVersion), "v")
	}
	if snap.Locale != "" {
		r.locale = NormalizeLocale(snap.Locale)
	}
	if snap.UpdateMode != "" {
		r.updateMode = normalizeUpdateMode(snap.UpdateMode)
	}
	var filtered []string
	seen := make(map[string]bool)
	for _, p := range snap.OfficialPlugins {
		if validOfficialPlugins[p] && !seen[p] {
			seen[p] = true
			filtered = append(filtered, p)
		}
	}
	slices.Sort(filtered)
	snap.OfficialPlugins = filtered
	r.snapshot = snap
	r.hasSnap = true
}

// SetEnabled enables or disables anonymous usage telemetry.
// Disabling immediately deletes telemetry.json (cache + install_id) and marks
// usage_was_disabled_once so any future re-enable starts with a fresh ID marked "existing".
func (r *Recorder) SetEnabled(on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.enabled = on
	r.delta = pendingDelta{}
	if !on {
		if r.configDir == "" {
			return
		}
		unlock, err := acquireFileLock(r.lockPath)
		if err == nil {
			defer unlock()
		}
		_ = os.Remove(r.usagePath)
		marks := r.readMarksUnlocked()
		marks.UsageWasDisabledOnce = true
		_ = r.writeMarksUnlocked(marks)
	}
}

// InstallAgeBucket computes install_age for POST /api/v1/optout before telemetry.json is deleted.
func (r *Recorder) InstallAgeBucket() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.configDir == "" {
		return InstallAgeUnknown
	}
	st, err := r.readUsageUnlocked()
	if err != nil || st == nil || st.InstallID == "" {
		return InstallAgeUnknown
	}
	if st.InstallKind != InstallKindFresh {
		return InstallAgeOld
	}
	first, err := time.Parse("2006-01-02", st.FirstRecordedDate)
	if err != nil {
		return InstallAgeUnknown
	}
	today := r.nowFn().UTC().Truncate(24 * time.Hour)
	if today.Sub(first) < 7*24*time.Hour {
		return InstallAgeNew
	}
	return InstallAgeOld
}

// Save merges pending in-memory deltas with on-disk telemetry.json under a
// cross-process lock so desktop, CLI, and MCP never overwrite each other.
func (r *Recorder) Save() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled || r.configDir == "" || EnvDisabled() {
		return nil
	}
	unlock, err := acquireFileLock(r.lockPath)
	if err != nil {
		return err
	}
	defer unlock()

	marks := r.readMarksUnlocked()
	if r.isStoppedLocked(&marks) {
		r.delta = pendingDelta{}
		return nil
	}

	st := r.loadOrInitUsageLocked(&marks)
	r.applyDeltaToStateLocked(st)
	r.pruneOldDaysLocked(st)
	return r.writeUsageUnlocked(st)
}

func (r *Recorder) loadOrInitUsageLocked(marks *MarksState) *usageState {
	st, err := r.readUsageUnlocked()
	if err == nil && st != nil && st.InstallID != "" {
		return st
	}
	kind := InstallKindFresh
	if r.existingInit || (marks != nil && marks.UsageWasDisabledOnce) {
		kind = InstallKindExisting
	}
	return &usageState{
		InstallID:         newUUIDv4(),
		InstallKind:       kind,
		FirstRecordedDate: r.todayStr(),
	}
}

func (r *Recorder) applyDeltaToStateLocked(st *usageState) {
	if r.delta.day == "" && !r.hasSnap {
		return
	}
	day := r.delta.day
	if day == "" {
		day = r.todayStr()
	}
	var buf *dayCounters
	for i := range st.Days {
		if st.Days[i].Day == day {
			buf = &st.Days[i]
			break
		}
	}
	if buf == nil {
		st.Days = append(st.Days, dayCounters{Day: day})
		buf = &st.Days[len(st.Days)-1]
	}

	buf.AppVersion = r.appVersion
	buf.OS = r.osName
	buf.Arch = r.arch
	buf.Locale = r.locale
	if buf.UpdateMode == "" || r.updateMode != UpdateModeOther {
		buf.UpdateMode = r.updateMode
	}

	buf.LaunchGUI += r.delta.launchGUI
	buf.LaunchCLI += r.delta.launchCLI
	buf.LaunchMCP += r.delta.launchMCP
	if r.delta.desktopRan || buf.LaunchGUI > 0 {
		buf.DesktopRan = true
	}
	buf.ActiveSeconds += r.delta.activeSeconds
	if len(r.delta.features) > 0 {
		if buf.Features == nil {
			buf.Features = make(map[string]int, len(r.delta.features))
		}
		for k, v := range r.delta.features {
			if IsValidFeature(k) && v > 0 {
				buf.Features[k] += v
			}
		}
	}
	if r.hasSnap {
		buf.HasScale = true
		buf.SpacesCount = r.snapshot.SpacesCount
		buf.MaxSpaceDocs = r.snapshot.MaxSpaceDocs
		if r.snapshot.AIProvider != "" {
			buf.AIProvider = r.snapshot.AIProvider
		}
		buf.Plugins = slices.Clone(r.snapshot.OfficialPlugins)
	}
	r.delta = pendingDelta{}
}

func (r *Recorder) pruneOldDaysLocked(st *usageState) {
	today := r.nowFn().UTC().Truncate(24 * time.Hour)
	cutoff := today.AddDate(0, 0, -MaxPendingDays)
	kept := st.Days[:0]
	for _, d := range st.Days {
		t, err := time.Parse("2006-01-02", d.Day)
		if err != nil {
			continue
		}
		if !t.Before(cutoff) {
			kept = append(kept, d)
		}
	}
	slices.SortFunc(kept, func(a, b dayCounters) int {
		return strings.Compare(a.Day, b.Day)
	})
	st.Days = kept
}

func buildUsagePayload(st *usageState, d *dayCounters) (UsagePayload, bool) {
	if st == nil || d == nil || st.InstallID == "" {
		return UsagePayload{}, false
	}
	launches := make(map[string]string)
	if b := CountBucket(d.LaunchGUI); b != "" {
		launches["gui"] = b
	}
	if b := CountBucket(d.LaunchCLI); b != "" {
		launches["cli"] = b
	}
	if b := CountBucket(d.LaunchMCP); b != "" {
		launches["mcp"] = b
	}
	if len(launches) == 0 {
		launches = nil
	}

	var activeTime string
	if d.DesktopRan || d.LaunchGUI > 0 {
		activeTime = ActiveTimeBucket(d.ActiveSeconds)
	}

	var feats map[string]string
	if len(d.Features) > 0 {
		feats = make(map[string]string, len(d.Features))
		for k, v := range d.Features {
			if IsValidFeature(k) {
				if b := CountBucket(v); b != "" {
					feats[k] = b
				}
			}
		}
		if len(feats) == 0 {
			feats = nil
		}
	}

	if launches == nil && activeTime == "" && feats == nil {
		return UsagePayload{}, false
	}

	p := UsagePayload{
		Day:         d.Day,
		InstallID:   st.InstallID,
		InstallKind: st.InstallKind,
		AppVersion:  d.AppVersion,
		OS:          d.OS,
		Arch:        d.Arch,
		Locale:      d.Locale,
		UpdateMode:  normalizeUpdateMode(d.UpdateMode),
		Launches:    launches,
		ActiveTime:  activeTime,
		AIProvider:  d.AIProvider,
		Features:    feats,
	}
	if d.HasScale {
		p.Spaces = SpacesBucket(d.SpacesCount)
		p.Docs = DocsBucket(d.MaxSpaceDocs)
	}
	if len(d.Plugins) > 0 {
		p.Plugins = slices.Clone(d.Plugins)
	}
	return p, true
}

func marshalCompactJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// NextUsageJSON encodes the exact JSON payload for today's usage report.
// Both the settings preview modal and the HTTP uploader use this exact encoding.
func (r *Recorder) NextUsageJSON() ([]byte, bool) {
	_ = r.Save()
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled || r.configDir == "" || EnvDisabled() {
		return nil, false
	}
	marks := r.readMarksUnlocked()
	if r.isStoppedLocked(&marks) {
		return nil, false
	}
	st, err := r.readUsageUnlocked()
	if err != nil || st == nil {
		return nil, false
	}
	today := r.todayStr()
	for i := range st.Days {
		if st.Days[i].Day == today {
			p, ok := buildUsagePayload(st, &st.Days[i])
			if !ok {
				return nil, false
			}
			b, err := marshalCompactJSON(p)
			if err != nil {
				return nil, false
			}
			return b, true
		}
	}
	return nil, false
}

// PreviewJSON returns pretty-printed JSON of the exact next usage payload
// (or a short status object when disabled or empty).
func (r *Recorder) PreviewJSON() string {
	raw, ok := r.NextUsageJSON()
	if !ok {
		return "{}"
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, raw, "", "  "); err != nil {
		return string(raw)
	}
	return pretty.String()
}

// PeekPreviewJSON returns pretty-printed JSON of today's existing on-disk usage payload
// without saving or creating any files on disk (used by read-only offline CLI status).
func (r *Recorder) PeekPreviewJSON() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled || r.configDir == "" || EnvDisabled() {
		return "{}"
	}
	marks := r.readMarksUnlocked()
	if r.isStoppedLocked(&marks) {
		return "{}"
	}
	st, err := r.readUsageUnlocked()
	if err != nil || st == nil {
		return "{}"
	}
	today := r.todayStr()
	for i := range st.Days {
		if st.Days[i].Day == today {
			p, ok := buildUsagePayload(st, &st.Days[i])
			if !ok {
				return "{}"
			}
			raw, err := marshalCompactJSON(p)
			if err != nil {
				return "{}"
			}
			var pretty bytes.Buffer
			if err := json.Indent(&pretty, raw, "", "  "); err != nil {
				return string(raw)
			}
			return pretty.String()
		}
	}
	return "{}"
}

// FlushUsage uploads pending prior-day usage reports and, when due, today's
// usage report (first launch after 15s, or when bucketed payload changed and >=2h elapsed).
func (r *Recorder) FlushUsage(ctx context.Context, forceToday bool) error {
	if err := r.Save(); err != nil {
		return err
	}
	r.mu.Lock()
	enabled := r.enabled
	baseURL, suppressed := ResolveBaseURL(r.baseURL, r.allowInTests, r.isDevBuild)
	configDir := r.configDir
	appVer := r.appVersion
	r.mu.Unlock()

	if !enabled || suppressed || configDir == "" {
		return nil
	}

	type pendingSend struct {
		day  string
		body []byte
		sig  string
	}

	var toSend []pendingSend
	today := r.todayStr()
	now := r.nowFn().UTC()

	unlock, err := acquireFileLock(r.lockPath)
	if err != nil {
		return err
	}
	marks := r.readMarksUnlocked()
	if r.isStoppedLocked(&marks) {
		unlock()
		return nil
	}
	st, err := r.readUsageUnlocked()
	unlock()
	if err != nil || st == nil {
		return nil
	}

	for i := range st.Days {
		d := &st.Days[i]
		p, ok := buildUsagePayload(st, d)
		if !ok {
			continue
		}
		body, err := marshalCompactJSON(p)
		if err != nil {
			continue
		}
		sig := string(body)
		if d.LastSentSig == sig {
			continue
		}
		if d.Day == today && d.LastSentAt != "" && !forceToday {
			if lastT, err := time.Parse(time.RFC3339, d.LastSentAt); err == nil && now.Sub(lastT) < MinUploadGap {
				continue
			}
		}
		toSend = append(toSend, pendingSend{day: d.Day, body: body, sig: sig})
	}

	if len(toSend) == 0 {
		return nil
	}

	endpoint := baseURL + "/api/v1/usage"
	for _, item := range toSend {
		outcome, sendErr := r.postJSON(ctx, endpoint, item.body)
		switch outcome {
		case sendAccepted, sendDrop:
			if err := r.markDayUploaded(item.day, item.sig, now); err != nil {
				return err
			}
		case sendRetired:
			_ = r.handleRetiredVersion(appVer)
			return nil
		default:
			if sendErr != nil {
				return sendErr
			}
			return errors.New("telemetry: temporary upload failure")
		}
	}
	return nil
}

func (r *Recorder) markDayUploaded(day, sig string, now time.Time) error {
	unlock, err := acquireFileLock(r.lockPath)
	if err != nil {
		return err
	}
	defer unlock()
	st, err := r.readUsageUnlocked()
	if err != nil || st == nil {
		return nil
	}
	today := now.UTC().Format("2006-01-02")
	kept := st.Days[:0]
	for i := range st.Days {
		d := st.Days[i]
		if d.Day == day {
			d.LastSentSig = sig
			d.LastSentAt = now.UTC().Format(time.RFC3339)
			// Past days once sent can be dropped to avoid resending.
			if d.Day < today {
				continue
			}
		}
		kept = append(kept, d)
	}
	st.Days = kept
	return r.writeUsageUnlocked(st)
}

// SendPing transmits the ID-less active ping on the first UTC day background update check.
// Independent of the usage telemetry switch; gated by autoCheckEnabled and self-update capability.
func (r *Recorder) SendPing(ctx context.Context, autoCheckEnabled bool) error {
	if !autoCheckEnabled {
		return nil
	}
	r.mu.Lock()
	baseURL, suppressed := ResolveBaseURL(r.baseURL, r.allowInTests, r.isDevBuild)
	configDir := r.configDir
	appVer := r.appVersion
	osName := r.osName
	r.mu.Unlock()

	if suppressed || configDir == "" {
		return nil
	}

	todayTime := r.nowFn().UTC().Truncate(24 * time.Hour)
	today := todayTime.Format("2006-01-02")

	unlock, err := acquireFileLock(r.lockPath)
	if err != nil {
		return err
	}
	marks := r.readMarksUnlocked()
	unlock()

	if r.isStoppedLocked(&marks) {
		return nil
	}
	if marks.LastPingDay != "" && today <= marks.LastPingDay {
		return nil
	}

	w, m := computeWMFlags(marks.LastPingDay, todayTime)
	payload := PingPayload{
		OS:         osName,
		AppVersion: appVer,
		D:          true,
		W:          w,
		M:          m,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	outcome, sendErr := r.postJSON(ctx, baseURL+"/api/v1/ping", body)
	switch outcome {
	case sendAccepted:
		unlock, err := acquireFileLock(r.lockPath)
		if err != nil {
			return err
		}
		defer unlock()
		cur := r.readMarksUnlocked()
		if today > cur.LastPingDay {
			cur.LastPingDay = today
		}
		return r.writeMarksUnlocked(cur)
	case sendRetired:
		_ = r.handleRetiredVersion(appVer)
		return nil
	default:
		return sendErr
	}
}

func computeWMFlags(lastDay string, today time.Time) (w bool, m bool) {
	if lastDay == "" {
		return true, true
	}
	prev, err := time.Parse("2006-01-02", lastDay)
	if err != nil {
		return true, true
	}
	py, pw := prev.ISOWeek()
	ty, tw := today.ISOWeek()
	w = py != ty || pw != tw
	m = prev.Year() != today.Year() || prev.Month() != today.Month()
	return w, m
}

// SendOptout records the at-most-once marker on disk FIRST and sends a single ID-less
// opt-out counter to POST /api/v1/optout. Offline or failed deliveries are never retried.
// When toggle == "auto_check" and usageStillEnabled is false, nothing is sent.
func (r *Recorder) SendOptout(ctx context.Context, toggle, installAge string, usageStillEnabled bool) {
	if toggle != OptoutToggleUsage && toggle != OptoutToggleAutoCheck {
		return
	}
	if toggle == OptoutToggleAutoCheck && !usageStillEnabled {
		return
	}
	r.mu.Lock()
	baseURL, suppressed := ResolveBaseURL(r.baseURL, r.allowInTests, r.isDevBuild)
	configDir := r.configDir
	appVer := r.appVersion
	osName := r.osName
	r.mu.Unlock()

	if suppressed || configDir == "" {
		return
	}

	unlock, err := acquireFileLock(r.lockPath)
	if err != nil {
		return
	}
	marks := r.readMarksUnlocked()
	if r.isStoppedLocked(&marks) {
		unlock()
		return
	}
	if toggle == OptoutToggleUsage {
		if marks.OptoutUsageSent {
			unlock()
			return
		}
		marks.OptoutUsageSent = true
	} else {
		if marks.OptoutAutoCheckSent {
			unlock()
			return
		}
		marks.OptoutAutoCheckSent = true
	}
	_ = r.writeMarksUnlocked(marks)
	unlock()

	if installAge != InstallAgeNew && installAge != InstallAgeOld {
		installAge = InstallAgeUnknown
	}
	payload := OptoutPayload{
		Toggle:     toggle,
		InstallAge: installAge,
		AppVersion: appVer,
		OS:         osName,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return
	}
	outcome, _ := r.postJSON(ctx, baseURL+"/api/v1/optout", body)
	if outcome == sendRetired {
		_ = r.handleRetiredVersion(appVer)
	}
}

// MarkCLINoticeShown atomically records that the one-time CLI stderr notice has been shown,
// returning true only on the very first call.
func MarkCLINoticeShown(configDir string) bool {
	if configDir == "" {
		return false
	}
	lockPath := filepath.Join(configDir, lockFileName)
	marksPath := filepath.Join(configDir, marksFileName)
	unlock, err := acquireFileLock(lockPath)
	if err != nil {
		return false
	}
	defer unlock()
	marks := readMarksAt(marksPath)
	if marks.CLINoticeShown {
		return false
	}
	marks.CLINoticeShown = true
	_ = writeMarksAt(marksPath, marks)
	return true
}

func (r *Recorder) handleRetiredVersion(version string) error {
	unlock, err := acquireFileLock(r.lockPath)
	if err != nil {
		return err
	}
	defer unlock()
	marks := r.readMarksUnlocked()
	marks.StoppedVersion = version
	_ = r.writeMarksUnlocked(marks)
	_ = os.Remove(r.usagePath)
	_ = ClearPendingCrashes(r.configDir)
	return nil
}

type sendOutcome int

const (
	sendRetry sendOutcome = iota
	sendAccepted
	sendDrop
	sendRetired
)

func (r *Recorder) postJSON(ctx context.Context, endpoint string, body []byte) (sendOutcome, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return sendDrop, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return sendRetry, err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))

	switch resp.StatusCode {
	case http.StatusAccepted, http.StatusOK, http.StatusNoContent:
		return sendAccepted, nil
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType:
		return sendDrop, nil
	case http.StatusGone:
		var retired struct {
			Retired bool `json:"retired"`
		}
		if json.Unmarshal(respBody, &retired) == nil && retired.Retired {
			return sendRetired, nil
		}
		// Non-confirming 410 (e.g. proxy error) treated as temporary 5xx.
		return sendRetry, fmt.Errorf("telemetry: unconfirmed 410")
	default:
		return sendRetry, fmt.Errorf("telemetry: status %d", resp.StatusCode)
	}
}

func (r *Recorder) readUsageUnlocked() (*usageState, error) {
	data, err := os.ReadFile(r.usagePath)
	if err != nil {
		return nil, err
	}
	var st usageState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

func (r *Recorder) writeUsageUnlocked(st *usageState) error {
	if err := os.MkdirAll(r.configDir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomicNoSync(r.usagePath, append(data, '\n'), 0o600)
}

func (r *Recorder) readMarksUnlocked() MarksState {
	return readMarksAt(r.marksPath)
}

func (r *Recorder) writeMarksUnlocked(m MarksState) error {
	return writeMarksAt(r.marksPath, m)
}

func readMarksAt(path string) MarksState {
	var m MarksState
	data, err := os.ReadFile(path)
	if err != nil {
		return m
	}
	_ = json.Unmarshal(data, &m)
	return m
}

func writeMarksAt(path string, m MarksState) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomicNoSync(path, append(data, '\n'), 0o600)
}

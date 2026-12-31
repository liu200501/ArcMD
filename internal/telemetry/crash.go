package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
)

const (
	crashStateFileName   = "telemetry-crash.json"
	crashSessionFileName = "crash-session.jsonl"
	crashLogFileName     = "crash.log"

	maxCrashQueue   = 5
	maxCrashAgeDays = 7
	maxCrashFrames  = 64
	maxCrashOps     = 20
	maxFrameLen     = 200
)

var (
	crashFuncRE    = regexp.MustCompile(`^[\p{L}\p{N}_./*()\[\]%·,-]+$`)
	crashFileRE    = regexp.MustCompile(`^[A-Za-z0-9_.@+~!%-][A-Za-z0-9_./@+~!%-]*$`)
	osVerDigitsRE  = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*$`)
	fileLineTailRE = regexp.MustCompile(`^(.*):([0-9]+)(?:\s+\+0x[0-9a-fA-F]+)?(?:\s+(?:fp|sp|pc)=0x[0-9a-fA-F]+)*$`)
)

type crashState struct {
	CrashID        string         `json:"crash_id,omitempty"`
	CrashLogOffset int64          `json:"crash_log_offset,omitempty"`
	Pending        []CrashPayload `json:"pending,omitempty"`
}

type crashSessionHeader struct {
	Version   string `json:"v"`
	OSVersion string `json:"os_version,omitempty"`
	Display   string `json:"display,omitempty"`
}

// CrashSession synchronously appends low-frequency whitelisted operation names
// to crash-session.jsonl (without fsync and without holding a long-lived FD).
type CrashSession struct {
	mu     sync.Mutex
	path   string
	closed bool
}

// StartCrashSession truncates and writes the running version header to crash-session.jsonl.
// Must be called AFTER HarvestPreviousCrash.
func StartCrashSession(configDir, appVersion, osVersion string, enabled bool) *CrashSession {
	if !enabled || configDir == "" || EnvDisabled() {
		return nil
	}
	marks := readMarksAt(filepath.Join(configDir, marksFileName))
	ver := strings.TrimPrefix(strings.TrimSpace(appVersion), "v")
	if marks.StoppedVersion != "" && marks.StoppedVersion == ver {
		return nil
	}
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		return nil
	}
	path := filepath.Join(configDir, crashSessionFileName)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil
	}
	if strings.TrimSpace(osVersion) == "" {
		osVersion = DetectOSVersion()
	}
	hdr := crashSessionHeader{
		Version:   ver,
		OSVersion: sanitizeOSVersion(osVersion),
		Display:   detectLinuxDisplay(),
	}
	if b, err := json.Marshal(hdr); err == nil {
		_, _ = f.Write(append(b, '\n'))
	}
	_ = f.Close()
	return &CrashSession{path: path}
}

// RecordOp synchronously appends one whitelisted operation name without fsync.
func (s *CrashSession) RecordOp(op string) {
	if s == nil || !IsValidCrashOp(op) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.path == "" {
		return
	}
	f, err := os.OpenFile(s.path, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	_, _ = f.WriteString(op + "\n")
	_ = f.Close()
}

// Close stops further appends to this session file.
func (s *CrashSession) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
}

// DisableCrash immediately removes pending crash reports, crash_id, and crash-session.jsonl,
// keeping only crash_log_offset so prior crash.log contents are not re-read if re-enabled.
func DisableCrash(configDir string) error {
	if configDir == "" {
		return nil
	}
	lockPath := filepath.Join(configDir, lockFileName)
	unlock, err := acquireFileLock(lockPath)
	if err == nil {
		defer unlock()
	}
	_ = os.Remove(filepath.Join(configDir, crashSessionFileName))
	st := readCrashState(filepath.Join(configDir, crashStateFileName))
	st.CrashID = ""
	st.Pending = nil
	return writeCrashState(filepath.Join(configDir, crashStateFileName), st)
}

// ClearPendingCrashes removes unsent crash reports (used on 410 retired).
func ClearPendingCrashes(configDir string) error {
	if configDir == "" {
		return nil
	}
	st := readCrashState(filepath.Join(configDir, crashStateFileName))
	st.Pending = nil
	return writeCrashState(filepath.Join(configDir, crashStateFileName), st)
}

// HarvestPreviousCrash reads any new Go crash trace from crash.log and the previous
// crash-session.jsonl BEFORE installCrashLog truncates/reopens crash.log.
func HarvestPreviousCrash(configDir, fallbackVersion string, enabled bool, now time.Time) error {
	if configDir == "" {
		return nil
	}
	if now.IsZero() {
		now = time.Now()
	}
	lockPath := filepath.Join(configDir, lockFileName)
	unlock, err := acquireFileLock(lockPath)
	if err != nil {
		return err
	}
	defer unlock()

	statePath := filepath.Join(configDir, crashStateFileName)
	logPath := filepath.Join(configDir, crashLogFileName)
	sessPath := filepath.Join(configDir, crashSessionFileName)

	st := readCrashState(statePath)
	info, err := os.Stat(logPath)
	if err != nil {
		return nil
	}
	size := info.Size()
	if size < st.CrashLogOffset {
		st.CrashLogOffset = 0
	}
	if size == st.CrashLogOffset {
		return nil
	}

	f, err := os.Open(logPath)
	if err != nil {
		return err
	}
	if _, err := f.Seek(st.CrashLogOffset, 0); err != nil {
		_ = f.Close()
		return err
	}
	// Cap single harvest read to 1 MiB.
	const maxRead = 1 << 20
	toRead := size - st.CrashLogOffset
	if toRead > maxRead {
		toRead = maxRead
	}
	chunk := make([]byte, toRead)
	n, _ := f.Read(chunk)
	_ = f.Close()
	st.CrashLogOffset += int64(n)

	marks := readMarksAt(filepath.Join(configDir, marksFileName))
	ver := strings.TrimPrefix(strings.TrimSpace(fallbackVersion), "v")
	if !enabled || EnvDisabled() || (marks.StoppedVersion != "" && marks.StoppedVersion == ver) {
		return writeCrashState(statePath, st)
	}

	hdr, ops := readPreviousCrashSession(sessPath)
	crashVer := hdr.Version
	if crashVer == "" {
		crashVer = ver
	}
	if crashVer == "" {
		crashVer = "0.0.0"
	}

	kind, msg, frames, ok := ParseGoCrashLog(string(chunk[:n]))
	if !ok {
		return writeCrashState(statePath, st)
	}

	if st.CrashID == "" {
		st.CrashID = newUUIDv4()
	}
	dayStr := info.ModTime().UTC().Format("2006-01-02")
	if info.ModTime().IsZero() {
		dayStr = now.UTC().Format("2006-01-02")
	}

	report := CrashPayload{
		CrashID:    st.CrashID,
		Day:        dayStr,
		AppVersion: crashVer,
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
		OSVersion:  sanitizeOSVersion(hdr.OSVersion),
		Kind:       kind,
		Message:    msg,
		Frames:     frames,
		Ops:        ops,
	}
	if runtime.GOOS == "linux" && (hdr.Display == "wayland" || hdr.Display == "x11") {
		report.Display = hdr.Display
	}

	st.Pending = append(st.Pending, report)
	st.Pending = pruneCrashQueue(st.Pending, now)
	return writeCrashState(statePath, st)
}

// FlushCrashes uploads queued sanitized crash reports to POST /api/v1/crash.
func FlushCrashes(ctx context.Context, opts Options) error {
	if !opts.Enabled || opts.ConfigDir == "" {
		return nil
	}
	baseURL, suppressed := ResolveBaseURL(opts.BaseURL, opts.AllowInTests, opts.IsDevBuild)
	if suppressed {
		return nil
	}
	nowFn := opts.NowFn
	if nowFn == nil {
		nowFn = time.Now
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: DefaultTimeout}
	}
	ver := strings.TrimPrefix(strings.TrimSpace(opts.AppVersion), "v")

	lockPath := filepath.Join(opts.ConfigDir, lockFileName)
	statePath := filepath.Join(opts.ConfigDir, crashStateFileName)
	marksPath := filepath.Join(opts.ConfigDir, marksFileName)

	unlock, err := acquireFileLock(lockPath)
	if err != nil {
		return err
	}
	marks := readMarksAt(marksPath)
	if marks.StoppedVersion != "" && marks.StoppedVersion == ver {
		unlock()
		return nil
	}
	st := readCrashState(statePath)
	st.Pending = pruneCrashQueue(st.Pending, nowFn())
	queue := append([]CrashPayload(nil), st.Pending...)
	unlock()

	if len(queue) == 0 {
		return nil
	}

	rec := Open(opts)
	rec.client = client
	endpoint := baseURL + "/api/v1/crash"
	sentCount := 0
	for _, item := range queue {
		body, err := json.Marshal(item)
		if err != nil {
			sentCount++
			continue
		}
		outcome, sendErr := rec.postJSON(ctx, endpoint, body)
		switch outcome {
		case sendAccepted, sendDrop:
			sentCount++
		case sendRetired:
			_ = rec.handleRetiredVersion(ver)
			return nil
		default:
			if sentCount > 0 {
				_ = dropSentCrashes(lockPath, statePath, sentCount)
			}
			return sendErr
		}
	}
	if sentCount > 0 {
		return dropSentCrashes(lockPath, statePath, sentCount)
	}
	return nil
}

func dropSentCrashes(lockPath, statePath string, count int) error {
	unlock, err := acquireFileLock(lockPath)
	if err != nil {
		return err
	}
	defer unlock()
	st := readCrashState(statePath)
	if count >= len(st.Pending) {
		st.Pending = nil
	} else {
		st.Pending = st.Pending[count:]
	}
	return writeCrashState(statePath, st)
}

func pruneCrashQueue(list []CrashPayload, now time.Time) []CrashPayload {
	cutoff := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, -maxCrashAgeDays)
	kept := make([]CrashPayload, 0, len(list))
	for _, item := range list {
		d, err := time.Parse("2006-01-02", item.Day)
		if err != nil || d.Before(cutoff) {
			continue
		}
		kept = append(kept, item)
	}
	if len(kept) > maxCrashQueue {
		kept = kept[len(kept)-maxCrashQueue:]
	}
	return kept
}

func readPreviousCrashSession(path string) (crashSessionHeader, []string) {
	var hdr crashSessionHeader
	data, err := os.ReadFile(path)
	if err != nil {
		return hdr, nil
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) == 0 {
		return hdr, nil
	}
	_ = json.Unmarshal([]byte(strings.TrimSpace(lines[0])), &hdr)
	// Ignore an incomplete trailing line without newline.
	limit := len(lines)
	if !strings.HasSuffix(string(data), "\n") && limit > 1 {
		limit--
	}
	var ops []string
	for i := 1; i < limit; i++ {
		op := strings.TrimSpace(lines[i])
		if IsValidCrashOp(op) {
			ops = append(ops, op)
		}
	}
	if len(ops) > maxCrashOps {
		ops = ops[len(ops)-maxCrashOps:]
	}
	return hdr, ops
}

// ParseGoCrashLog parses a Go runtime crash output chunk into (kind, whitelisted message code, sanitized frames)
// per docs/api-contract.md sections 5.1 and 5.2.
func ParseGoCrashLog(raw string) (kind, message string, frames []CrashFrame, ok bool) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(raw, "\n")

	// Skip recordFatalError startup failure lines (e.g. "2026-... [fatal:startup] ...")
	// which contain raw error text and must never be reported.
	start := 0
	for start < len(lines) {
		trimmed := strings.TrimSpace(lines[start])
		if strings.Contains(trimmed, " [fatal:") {
			start++
			continue
		}
		break
	}
	if start >= len(lines) {
		return "", "", nil, false
	}
	lines = lines[start:]
	first := lines[0]

	switch {
	case strings.HasPrefix(first, "panic:"):
		kind = CrashKindPanic
		message = classifyPanicLine(first)
	case strings.HasPrefix(first, "SIG"):
		if strings.HasPrefix(first, "SIGQUIT") {
			return "", "", nil, false
		}
		kind = CrashKindSignal
		message = "other"
	case strings.TrimSpace(first) == "" || strings.HasPrefix(first, "fatal error:"):
		// Go's debug.SetCrashOutput writes an empty first line for fatal runtime errors.
		kind = CrashKindFatal
		message = "other"
	default:
		return "", "", nil, false
	}

	frames = extractCrashFrames(lines)
	if len(frames) == 0 {
		return "", "", nil, false
	}
	if kind == CrashKindFatal {
		message = classifyFatal(lines, frames)
	}
	return kind, message, frames, true
}

func classifyPanicLine(line string) string {
	line = strings.TrimSpace(line)
	switch {
	case strings.HasPrefix(line, "panic: runtime error: index out of range"):
		return "index_out_of_range"
	case strings.HasPrefix(line, "panic: runtime error: slice bounds out of range"):
		return "slice_out_of_range"
	case line == "panic: runtime error: invalid memory address or nil pointer dereference":
		return "nil_pointer"
	case line == "panic: runtime error: integer divide by zero":
		return "divide_by_zero"
	case line == "panic: assignment to entry in nil map":
		return "nil_map_write"
	case strings.HasPrefix(line, "panic: interface conversion: "):
		return "interface_conversion"
	case line == "panic: send on closed channel" || line == "panic: close of closed channel":
		return "closed_channel"
	default:
		return "other"
	}
}

func classifyFatal(lines []string, frames []CrashFrame) string {
	if len(frames) > 0 && frames[0].Func == "internal/runtime/maps.fatal" {
		return "concurrent_map"
	}
	inRuntimeStack := false
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if t == "runtime stack:" {
			inRuntimeStack = true
			continue
		}
		if inRuntimeStack {
			if strings.HasPrefix(t, "goroutine ") {
				break
			}
			if strings.HasPrefix(t, "runtime.newstack") {
				return "stack_overflow"
			}
		}
	}
	return "other"
}

func extractCrashFrames(lines []string) []CrashFrame {
	// Prefer the first goroutine stack when present (preserves user call frames
	// for grouping); fall back to "runtime stack:" for g0/system-stack fatals
	// that terminate without printing a goroutine section.
	if frames := extractFramesAfterHeader(lines, func(line string) bool {
		return strings.HasPrefix(line, "goroutine ") && strings.HasSuffix(strings.TrimSpace(line), ":")
	}); len(frames) > 0 {
		return frames
	}
	return extractFramesAfterHeader(lines, func(line string) bool {
		return strings.TrimSpace(line) == "runtime stack:"
	})
}

func extractFramesAfterHeader(lines []string, isHeader func(string) bool) []CrashFrame {
	idx := -1
	for i, line := range lines {
		if isHeader(line) {
			idx = i + 1
			break
		}
	}
	if idx < 0 {
		return nil
	}

	var out []CrashFrame
	for i := idx; i < len(lines) && len(out) < maxCrashFrames; i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			break
		}
		if strings.HasPrefix(line, "created by ") || strings.HasPrefix(line, "goroutine ") {
			break
		}
		if strings.HasPrefix(line, "\t") || strings.HasPrefix(line, " ") {
			continue
		}
		fnName := stripFuncArgs(strings.TrimSpace(line))
		if i+1 >= len(lines) || !strings.HasPrefix(lines[i+1], "\t") {
			continue
		}
		locLine := strings.TrimSpace(lines[i+1])
		i++
		file, lineNo, ok := parseFileLine(locLine)
		if !ok {
			continue
		}
		if !isValidSanitizedFrame(fnName, file, lineNo) {
			continue
		}
		out = append(out, CrashFrame{Func: fnName, File: file, Line: lineNo})
	}
	return out
}

func stripFuncArgs(fn string) string {
	// Go prints method calls as "pkg.(*Type).Method(0x14000, ...)" or "pkg.Fn(...)".
	// Only strip the trailing argument list "(...)" at the end of the line.
	if !strings.HasSuffix(fn, ")") {
		return fn
	}
	depth := 0
	for i := len(fn) - 1; i >= 0; i-- {
		switch fn[i] {
		case ')':
			depth++
		case '(':
			depth--
			if depth == 0 {
				return fn[:i]
			}
		}
	}
	return fn
}

func parseFileLine(s string) (string, int, bool) {
	m := fileLineTailRE.FindStringSubmatch(s)
	if len(m) != 3 {
		return "", 0, false
	}
	lineNo, err := strconv.Atoi(m[2])
	if err != nil || lineNo <= 0 {
		return "", 0, false
	}
	return m[1], lineNo, true
}

func isValidSanitizedFrame(fn, file string, line int) bool {
	if line <= 0 || len(fn) == 0 || len(fn) > maxFrameLen || len(file) == 0 || len(file) > maxFrameLen {
		return false
	}
	if strings.HasSuffix(fn, ")") || !crashFuncRE.MatchString(fn) {
		return false
	}
	if strings.HasPrefix(file, "/") || strings.ContainsAny(file, `:\`) || !crashFileRE.MatchString(file) {
		return false
	}
	for _, seg := range strings.Split(file, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

func sanitizeOSVersion(v string) string {
	v = strings.TrimSpace(v)
	if len(v) == 0 || len(v) > 32 || !osVerDigitsRE.MatchString(v) {
		return ""
	}
	return v
}

func detectLinuxDisplay() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	if strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != "" || strings.EqualFold(os.Getenv("XDG_SESSION_TYPE"), "wayland") {
		return "wayland"
	}
	if strings.TrimSpace(os.Getenv("DISPLAY")) != "" || strings.EqualFold(os.Getenv("XDG_SESSION_TYPE"), "x11") {
		return "x11"
	}
	return ""
}

func readCrashState(path string) crashState {
	var st crashState
	data, err := os.ReadFile(path)
	if err != nil {
		return st
	}
	_ = json.Unmarshal(data, &st)
	return st
}

func writeCrashState(path string, st crashState) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	buf.Write(data)
	buf.WriteByte('\n')
	if err := fsutil.WriteFileAtomicNoSync(path, buf.Bytes(), 0o600); err != nil {
		return fmt.Errorf("telemetry: write crash state: %w", err)
	}
	return nil
}

// Package telemetry implements privacy-first, locally aggregated anonymous usage
// statistics, update-check active pings, one-time opt-out counters, and sanitized
// Go crash reporting for ArcMD per arcmd-telemetry contract v1.
//
// It has no UI dependency so desktop GUI, CLI, and MCP entry points share the
// exact same recorder, file locking, and wire encoding.
package telemetry

import (
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
)

// DefaultBaseURL is the production ingestion host for ArcMD releases.
// Override at build time via -ldflags or at runtime via ARCMD_TELEMETRY_URL.
var DefaultBaseURL = "https://telemetry.beyonder.cc"

const (
	InstallKindFresh    = "fresh"
	InstallKindExisting = "existing"

	UpdateModeSelf     = "self"
	UpdateModeAppImage = "appimage"
	UpdateModePackage  = "package"
	UpdateModeOther    = "other"

	OptoutToggleUsage     = "usage"
	OptoutToggleAutoCheck = "auto_check"

	InstallAgeNew     = "new"
	InstallAgeOld     = "old"
	InstallAgeUnknown = "unknown"

	CrashKindPanic  = "panic"
	CrashKindFatal  = "fatal"
	CrashKindSignal = "signal"
)

// Whitelisted 50 feature counter keys aligned 1:1 with contract/enums.json.
const (
	FeatMarkdownOpen   = "doc.markdown_open"
	FeatMarkdownCreate = "doc.markdown_create"
	FeatSourceMode     = "doc.source_mode"
	FeatMindMap        = "doc.mindmap"
	FeatDocComment     = "doc.comment"
	FeatReaderPDF      = "reader.pdf"
	FeatReaderEPUB     = "reader.epub"
	FeatReaderHTML     = "reader.html"
	FeatArchiveMDZ     = "archive.mdz"

	FeatBoardOpen   = "board.open"
	FeatBoardCreate = "board.create"
	FeatCardsOpen   = "cards.open"
	FeatCardsCreate = "cards.create"

	FeatDBCreate       = "db.create"
	FeatDBImport       = "db.import"
	FeatDBViewTable    = "db.view.table"
	FeatDBViewKanban   = "db.view.kanban"
	FeatDBViewCalendar = "db.view.calendar"
	FeatDBViewGantt    = "db.view.gantt"
	FeatDBViewList     = "db.view.list"
	FeatDBViewGallery  = "db.view.gallery"
	FeatDBViewChart    = "db.view.chart"
	FeatDBViewFeed     = "db.view.feed"
	FeatDBViewForm     = "db.view.form"

	FeatEditorMath       = "editor.math"
	FeatEditorMermaid    = "editor.mermaid"
	FeatEditorWikiLink   = "editor.wikilink"
	FeatEditorTransclude = "editor.transclude"
	FeatEditorAnnotation = "editor.annotation"

	FeatHistoryRestore = "history.restore"
	FeatHistoryMerge   = "history.merge"
	FeatTemplateApply  = "template.apply"
	FeatTemplateDaily  = "template.daily_note"

	FeatWorkspaceSplit        = "workspace.split"
	FeatWorkspaceFavoriteOpen = "workspace.favorite_open"
	FeatWorkspacePaletteExec  = "workspace.palette_exec"
	FeatWorkspaceSearchExec   = "workspace.search_exec"
	FeatWorkspaceOpenExternal = "workspace.open_external"
	FeatWorkspaceFocusMode    = "workspace.focus_mode"

	FeatExportPDF  = "export.pdf"
	FeatExportDocx = "export.docx"
	FeatExportHTML = "export.html"

	FeatGitCommit = "git.commit"
	FeatGitSync   = "git.sync"
	FeatCloudSync = "cloud.sync"

	FeatAIAsk       = "ai.ask"
	FeatAIAgent     = "ai.agent"
	FeatAIWrite     = "ai.write"
	FeatClipperSave = "clipper.save"
	FeatMCPCall     = "mcp.call"
)

// Whitelisted 16 low-frequency crash breadcrumb operation names (contract/enums.json).
const (
	OpOpenDoc          = "open_doc"
	OpOpenDatabase     = "open_database"
	OpOpenBoard        = "open_board"
	OpOpenCards        = "open_cards"
	OpOpenReader       = "open_reader"
	OpOpenSettings     = "open_settings"
	OpOpenLibrary      = "open_library"
	OpOpenPalette      = "open_palette"
	OpSwitchSpace      = "switch_space"
	OpSwitchDBView     = "switch_db_view"
	OpToggleSplit      = "toggle_split"
	OpToggleSourceMode = "toggle_source_mode"
	OpToggleMindmap    = "toggle_mindmap"
	OpStartExport      = "start_export"
	OpStartSync        = "start_sync"
	OpAskAI            = "ask_ai"
)

var validFeatures = map[string]bool{
	FeatMarkdownOpen: true, FeatMarkdownCreate: true, FeatSourceMode: true, FeatMindMap: true, FeatDocComment: true,
	FeatReaderPDF: true, FeatReaderEPUB: true, FeatReaderHTML: true, FeatArchiveMDZ: true,
	FeatBoardOpen: true, FeatBoardCreate: true, FeatCardsOpen: true, FeatCardsCreate: true,
	FeatDBCreate: true, FeatDBImport: true,
	FeatDBViewTable: true, FeatDBViewKanban: true, FeatDBViewCalendar: true, FeatDBViewGantt: true,
	FeatDBViewList: true, FeatDBViewGallery: true, FeatDBViewChart: true, FeatDBViewFeed: true, FeatDBViewForm: true,
	FeatEditorMath: true, FeatEditorMermaid: true, FeatEditorWikiLink: true, FeatEditorTransclude: true, FeatEditorAnnotation: true,
	FeatHistoryRestore: true, FeatHistoryMerge: true, FeatTemplateApply: true, FeatTemplateDaily: true,
	FeatWorkspaceSplit: true, FeatWorkspaceFavoriteOpen: true, FeatWorkspacePaletteExec: true, FeatWorkspaceSearchExec: true,
	FeatWorkspaceOpenExternal: true, FeatWorkspaceFocusMode: true,
	FeatExportPDF: true, FeatExportDocx: true, FeatExportHTML: true,
	FeatGitCommit: true, FeatGitSync: true, FeatCloudSync: true,
	FeatAIAsk: true, FeatAIAgent: true, FeatAIWrite: true, FeatClipperSave: true, FeatMCPCall: true,
}

var validCrashOps = map[string]bool{
	OpOpenDoc: true, OpOpenDatabase: true, OpOpenBoard: true, OpOpenCards: true, OpOpenReader: true,
	OpOpenSettings: true, OpOpenLibrary: true, OpOpenPalette: true, OpSwitchSpace: true, OpSwitchDBView: true,
	OpToggleSplit: true, OpToggleSourceMode: true, OpToggleMindmap: true, OpStartExport: true, OpStartSync: true, OpAskAI: true,
}

var validAIProviders = map[string]bool{
	"none": true, "openai": true, "deepseek": true, "openrouter": true,
	"ollama": true, "anthropic": true, "local_agent": true, "custom": true,
}

var validOfficialPlugins = map[string]bool{
	"dev.arcmd.cloud-sync": true,
	"dev.arcmd.image-host": true,
}

// IsValidFeature reports whether key is in the 50-feature privacy whitelist.
func IsValidFeature(key string) bool { return validFeatures[key] }

// IsValidCrashOp reports whether op is in the 16-op crash breadcrumb whitelist.
func IsValidCrashOp(op string) bool { return validCrashOps[op] }

// DBViewFeature maps a database view type string to its whitelisted feature key.
func DBViewFeature(viewType string) string {
	switch strings.ToLower(strings.TrimSpace(viewType)) {
	case "table":
		return FeatDBViewTable
	case "kanban", "board":
		return FeatDBViewKanban
	case "calendar":
		return FeatDBViewCalendar
	case "gantt", "timeline":
		return FeatDBViewGantt
	case "list":
		return FeatDBViewList
	case "gallery":
		return FeatDBViewGallery
	case "chart":
		return FeatDBViewChart
	case "feed":
		return FeatDBViewFeed
	case "form":
		return FeatDBViewForm
	default:
		return ""
	}
}

// CountBucket converts a positive integer count into its contract bucket.
func CountBucket(n int) string {
	switch {
	case n <= 0:
		return ""
	case n == 1:
		return "1"
	case n <= 5:
		return "2-5"
	case n <= 20:
		return "6-20"
	default:
		return "21+"
	}
}

// ActiveTimeBucket converts foreground seconds into its contract bucket.
// When desktop ran on that day, even 0 foreground seconds maps to "<5m".
func ActiveTimeBucket(seconds int) string {
	switch {
	case seconds < 5*60:
		return "<5m"
	case seconds < 30*60:
		return "5-30m"
	case seconds < 120*60:
		return "30-120m"
	default:
		return "120m+"
	}
}

// SpacesBucket converts regular space count into its contract bucket.
func SpacesBucket(n int) string {
	switch {
	case n <= 0:
		return ""
	case n == 1:
		return "1"
	case n <= 3:
		return "2-3"
	case n <= 10:
		return "4-10"
	default:
		return "11+"
	}
}

// DocsBucket converts maximum space document count into its contract bucket.
func DocsBucket(n int) string {
	switch {
	case n < 0:
		return ""
	case n < 20:
		return "<20"
	case n < 100:
		return "20-99"
	case n < 500:
		return "100-499"
	case n < 2000:
		return "500-1999"
	default:
		return "2000+"
	}
}

// NormalizeLocale maps an interface language string into the contract enum.
func NormalizeLocale(loc string) string {
	s := strings.ToLower(strings.TrimSpace(loc))
	switch {
	case strings.HasPrefix(s, "zh-hant") || strings.HasPrefix(s, "zh-tw") || strings.HasPrefix(s, "zh-hk") || strings.HasPrefix(s, "zh-mo"):
		return "zh-Hant"
	case strings.HasPrefix(s, "zh"):
		return "zh-Hans"
	default:
		return "en"
	}
}

// NormalizeAIProvider maps a provider name into the contract enum.
func NormalizeAIProvider(backend, provider string) string {
	if strings.EqualFold(strings.TrimSpace(backend), "acp") {
		return "local_agent"
	}
	p := strings.ToLower(strings.TrimSpace(provider))
	if p == "" {
		return "none"
	}
	if validAIProviders[p] {
		return p
	}
	return "custom"
}

// EnvDisabled reports whether all four telemetry types are disabled via environment variables.
func EnvDisabled() bool {
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("ARCMD_TELEMETRY"))); v == "off" || v == "0" || v == "false" || v == "no" {
		return true
	}
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("DO_NOT_TRACK"))); v == "1" || v == "true" {
		return true
	}
	if v := strings.TrimSpace(os.Getenv("CI")); v != "" && !strings.EqualFold(v, "false") && v != "0" {
		return true
	}
	return false
}

// RunningInTest reports whether the current binary is executing under `go test`.
func RunningInTest() bool {
	return flag.Lookup("test.v") != nil
}

// IsDevCLI reports whether a non-GUI CLI binary is running as a development build
// (e.g. `go run` or a local untrimmed `go build`), matching mygo.IsDev() semantics
// without importing mygo. Official release builds always pass -trimpath; setting
// MYGO_ENV=production explicitly opts into production behavior.
func IsDevCLI() bool {
	if os.Getenv("MYGO_ENV") == "production" {
		return false
	}
	if exe, err := os.Executable(); err == nil && strings.Contains(filepath.ToSlash(exe), "/go-build") {
		return true
	}
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return true
	}
	for _, s := range bi.Settings {
		if s.Key == "-trimpath" && s.Value == "true" {
			return false
		}
	}
	return true
}

// ResolveBaseURL returns the target base URL and whether transmission is suppressed
// per docs/api-contract.md section 1.5.
func ResolveBaseURL(explicitBaseURL string, allowInTests, isDevBuild bool) (baseURL string, suppressed bool) {
	if EnvDisabled() {
		return "", true
	}
	if !allowInTests && RunningInTest() {
		return "", true
	}
	if runtime.GOOS == "android" && !allowInTests {
		return "", true
	}
	if envURL := strings.TrimSpace(os.Getenv("ARCMD_TELEMETRY_URL")); envURL != "" {
		return strings.TrimRight(envURL, "/"), false
	}
	if explicitBaseURL != "" {
		return strings.TrimRight(strings.TrimSpace(explicitBaseURL), "/"), false
	}
	if isDevBuild || strings.TrimSpace(os.Getenv("ARCMD_HOME")) != "" {
		return "", true
	}
	return strings.TrimRight(DefaultBaseURL, "/"), false
}

// UsagePayload is the exact wire JSON sent to POST /api/v1/usage.
type UsagePayload struct {
	Day         string            `json:"day"`
	InstallID   string            `json:"install_id"`
	InstallKind string            `json:"install_kind"`
	AppVersion  string            `json:"app_version"`
	OS          string            `json:"os"`
	Arch        string            `json:"arch"`
	Locale      string            `json:"locale"`
	UpdateMode  string            `json:"update_mode"`
	Launches    map[string]string `json:"launches,omitempty"`
	ActiveTime  string            `json:"active_time,omitempty"`
	Spaces      string            `json:"spaces,omitempty"`
	Docs        string            `json:"docs,omitempty"`
	AIProvider  string            `json:"ai_provider,omitempty"`
	Plugins     []string          `json:"plugins,omitempty"`
	Features    map[string]string `json:"features,omitempty"`
}

// PingPayload is the exact wire JSON sent to POST /api/v1/ping (no ID).
type PingPayload struct {
	OS         string `json:"os"`
	AppVersion string `json:"app_version"`
	D          bool   `json:"d"`
	W          bool   `json:"w"`
	M          bool   `json:"m"`
}

// OptoutPayload is the exact wire JSON sent to POST /api/v1/optout (no ID).
type OptoutPayload struct {
	Toggle     string `json:"toggle"`
	InstallAge string `json:"install_age"`
	AppVersion string `json:"app_version"`
	OS         string `json:"os"`
}

// CrashFrame is one sanitized Go stack frame.
type CrashFrame struct {
	Func string `json:"func"`
	File string `json:"file"`
	Line int    `json:"line"`
}

// CrashPayload is the exact wire JSON sent to POST /api/v1/crash.
type CrashPayload struct {
	CrashID    string       `json:"crash_id"`
	Day        string       `json:"day"`
	AppVersion string       `json:"app_version"`
	OS         string       `json:"os"`
	Arch       string       `json:"arch"`
	OSVersion  string       `json:"os_version,omitempty"`
	Display    string       `json:"display,omitempty"`
	Kind       string       `json:"kind"`
	Message    string       `json:"message"`
	Frames     []CrashFrame `json:"frames"`
	Ops        []string     `json:"ops,omitempty"`
}

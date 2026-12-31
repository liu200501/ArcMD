// Package prefs keeps ArcMD's preferences beyond the spaces: how focus
// mode writes and the keyboard shortcuts rebound, in prefs.json beside
// spaces.json. The package has no dependency on the window.
package prefs

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
)

// CurrentVersion is the version of prefs.json this ArcMD writes.
const CurrentVersion = 1

// Page zoom bounds and discrete keyboard/menu step (10%).
const (
	MinPageZoom     float32 = 0.50
	MaxPageZoom     float32 = 2.00
	DefaultPageZoom float32 = 1.00
	PageZoomStep    float32 = 0.10
)

// Outline panel width bounds and default in DIPs; 0 in prefs.json means DefaultOutlineWidth.
const (
	MinOutlineWidth     float32 = 160
	MaxOutlineWidth     float32 = 400
	DefaultOutlineWidth float32 = 248
)

// Assistant reading sizes are in DIPs, independent of the document and its zoom.
const (
	MinAssistantFontSize     float32 = 12
	DefaultAssistantFontSize float32 = 14
	MaxAssistantFontSize     float32 = 28
)

// Heading size bounds in DIPs; a level left at 0 keeps its default.
const (
	MinHeadingSize float32 = 14
	MaxHeadingSize float32 = 48
)

// HeadingLevels is the number of heading levels, H1 to H6, that each have
// their own size.
const HeadingLevels = 6

// defaultHeadingSizes are H1–H6's sizes in DIPs as the editor laid them out
// before they were settings: 26, 22, 20, 18, 16 and 16. A first H1 that is the
// page title is drawn 8 DIP larger, so 34 by default.
var defaultHeadingSizes = [HeadingLevels]float32{26, 22, 20, 18, 16, 16}

// Assistant panel width bounds and default in DIPs; 0 in prefs.json means DefaultAssistantWidth.
const (
	MinAssistantWidth     float32 = 300
	MaxAssistantWidth     float32 = 720
	DefaultAssistantWidth float32 = 380
)

// Link preview bounds and defaults in DIPs; 0 in prefs.json means the default.
const (
	MinLinkPreviewWidth      float32 = 200
	MaxLinkPreviewWidth      float32 = 720
	DefaultLinkPreviewWidth  float32 = 360
	MinLinkPreviewHeight     float32 = 140
	MaxLinkPreviewHeight     float32 = 560
	DefaultLinkPreviewHeight float32 = 260
)

// DefaultLinkPreviewDomains are the hosts a network preview may fetch from
// until the reader edits the list. A leading dot matches subdomains only, so
// ".githubusercontent.com" covers raw. and objects. without covering an
// unrelated "evilgithubusercontent.com".
var DefaultLinkPreviewDomains = []string{
	"github.com",
	".githubusercontent.com",
	"img.shields.io",
	"upload.wikimedia.org",
	"images.unsplash.com",
}

// Right-side panel (search, outline, backlinks) width bounds and default in
// DIPs; 0 in prefs.json means DefaultRightbarWidth.
const (
	MinRightbarWidth     float32 = 320
	MaxRightbarWidth     float32 = 520
	DefaultRightbarWidth float32 = 438
)

// Side panel bounds and defaults in DIPs: its height below the document and its
// width beside it. 0 in prefs.json means the default.
const (
	MinGitPanelHeight     float32 = 210
	MaxGitPanelHeight     float32 = 520
	DefaultGitPanelHeight float32 = 310
	MinGitPanelWidth      float32 = 320
	MaxGitPanelWidth      float32 = 640
	DefaultGitPanelWidth  float32 = 420
)

// PanelBottom in Prefs.PanelPlace puts the side panel below the document. It
// is on the right by default.
const PanelBottom = "bottom"

// GitEach and GitShared in Prefs.GitRepository are which Git repositories keep
// the versions of the spaces: each space has its own, or the ones in the folder
// for new spaces share one.
const (
	GitEach   = "each"
	GitShared = "shared"
)

// File sidebar width bounds and default in DIPs; 0 in prefs.json means
// DefaultSidebarWidth, the Zen-aligned 230.
const (
	MinSidebarWidth     float32 = 180
	MaxSidebarWidth     float32 = 480
	DefaultSidebarWidth float32 = 230
)

// AssistantScrollMode controls how the assistant conversation responds to a
// newly sent question and streamed replies. The zero preference is smart.
type AssistantScrollMode string

const (
	AssistantScrollSmart  AssistantScrollMode = "smart"
	AssistantScrollAlways AssistantScrollMode = "always"
	AssistantScrollManual AssistantScrollMode = "manual"
)

// AutoSpace modes controlling spacing between Chinese and Latin letters/digits.
const (
	AutoSpaceVisual = "visual"
	AutoSpaceInsert = "insert"
	AutoSpaceOff    = "off"
)

// AutoSpaceModes lists the selectable CJK–Latin spacing modes in display order.
var AutoSpaceModes = []string{AutoSpaceVisual, AutoSpaceInsert, AutoSpaceOff}

// Prefs are the preferences.
type Prefs struct {
	RecentEmoji         []string            `json:"recentEmoji,omitempty"`
	Version             int                 `json:"version"`
	FontSize            float32             `json:"fontSize,omitempty"`
	AssistantFontSize   float32             `json:"assistantFontSize,omitempty"`
	AssistantScrollMode AssistantScrollMode `json:"assistantScrollMode,omitempty"`
	LineHeight          float32             `json:"lineHeight,omitempty"`
	// PageZoom scales the entire document page proportionally (0.50–2.00);
	// 0 means 100% (DefaultPageZoom).
	PageZoom float32 `json:"pageZoom,omitempty"`
	// DisableWheelZoom leaves modified scrolling to the page without disabling pinch zoom.
	DisableWheelZoom bool `json:"disableWheelZoom,omitempty"`
	// NoAutosave disables background automatic saving so edits stay in memory
	// until explicitly saved or confirmed when closing.
	NoAutosave bool `json:"noAutosave,omitempty"`
	// LineEnding selects the line terminator written to Markdown files:
	// "" (auto: preserve each existing file's style, defaulting to LF for new files),
	// "lf" (always \n), or "crlf" (always \r\n).
	LineEnding string `json:"lineEnding,omitempty"`
	NoAutoPair bool   `json:"noAutoPair,omitempty"`
	// NoDefaultTitle starts newly created blank documents with an empty
	// paragraph instead of a default H1 page title.
	NoDefaultTitle bool `json:"noDefaultTitle,omitempty"`
	// DefaultCenterAlign starts newly created blank documents center-aligned,
	// so following paragraphs inherit the centered layout as they are written.
	DefaultCenterAlign bool `json:"defaultCenterAlign,omitempty"`
	// ToolbarVersion distinguishes an intentionally empty unified toolbar
	// from an older toolbar whose fixed actions were never stored.
	ToolbarVersion int `json:"toolbarVersion,omitempty"`
	// ToolbarItems lists quick actions and group separators in display order.
	ToolbarItems       []string     `json:"toolbarItems,omitempty"`
	InlineColorPresets ColorPresets `json:"inlineColorPresets,omitempty"` // User presets by slot.
	// AutoSpace puts a space between Chinese and Latin text as it is typed.
	// AutoSpaceMode selects "visual" (lossless render-time gap, default),
	// "insert" (insert ASCII space on typing), or "off".
	AutoSpace       bool   `json:"autoSpace,omitempty"`
	AutoSpaceMode   string `json:"autoSpaceMode,omitempty"`
	NoSmartWrap     bool   `json:"noSmartWrap,omitempty"`
	ParagraphIndent bool   `json:"paragraphIndent,omitempty"`
	// CopyPlainText strips Markdown formatting and omits external HTML/Markdown
	// pasteboard formats on standard copy while keeping ArcMD's internal
	// fragment format for in-app rich paste.
	CopyPlainText    bool `json:"copyPlainText,omitempty"`
	DecodePastedURLs bool `json:"decodePastedURLs,omitempty"`
	// DisableTaskRowClick turns off toggling a task when its text is clicked,
	// leaving only the checkbox to toggle it. Clicking a row's blank area never
	// toggles, regardless.
	DisableTaskRowClick bool `json:"disableTaskRowClick,omitempty"`
	// CodeNoWrap disables soft wrapping in code blocks by default so long
	// lines scroll horizontally instead.
	CodeNoWrap bool `json:"codeNoWrap,omitempty"`
	// NoCodeAutoFormat disables automatic formatting when pasting into a code block.
	NoCodeAutoFormat bool `json:"noCodeAutoFormat,omitempty"`
	// CodeMaxHeight and ImageMaxHeight cap the display height (DIP) of long
	// code blocks and images in the editor with internal scrolling; 0 means full height.
	CodeMaxHeight  float32 `json:"codeMaxHeight,omitempty"`
	ImageMaxHeight float32 `json:"imageMaxHeight,omitempty"`
	// RecentCommands are the command bar's commands used last, latest
	// first, which it lists first.
	RecentCommands []string `json:"recentCommands,omitempty"`
	// Language is the interface's language, "zh-Hans", "zh-Hant" or "en"; "" follows
	// the system.
	Language string `json:"language,omitempty"`
	// Font is the legacy body typeface preset. FontFamily overrides it with
	// an installed or imported family. LatinFontFamily optionally precedes
	// FontFamily for Latin letters and digits when left non-empty. CodeFontFamily
	// is shared by Markdown source and code, with monospace as its default.
	// UIFontFamily sets the application chrome and controls without affecting
	// document prose.
	UIFontFamily    string `json:"uiFontFamily,omitempty"`
	FontFamily      string `json:"fontFamily,omitempty"`
	LatinFontFamily string `json:"latinFontFamily,omitempty"`
	CodeFontFamily  string `json:"codeFontFamily,omitempty"`
	// Font is one of Fonts ("" the system's);
	// Page the text column's width, one of Pages ("" the standard 820);
	// SidebarDensity the sidebar file tree row density, one of SidebarDensities
	// ("" the standard 32 DIP row height).
	Font string `json:"font,omitempty"`
	// FontCustom is a user-typed font family list that takes precedence over
	// Font when set, so any installed typeface can be the body text's.
	FontCustom      string  `json:"fontCustom,omitempty"`
	Page            string  `json:"page,omitempty"`
	PaperPreset     string  `json:"paperPreset,omitempty"`
	SidebarDensity  string  `json:"sidebarDensity,omitempty"`
	OutlineDensity  string  `json:"outlineDensity,omitempty"`
	OutlinePosition string  `json:"outlinePosition,omitempty"`
	OutlineWidth    float32 `json:"outlineWidth,omitempty"`
	AssistantWidth  float32 `json:"assistantWidth,omitempty"`
	// HeadingSizes are H1–H6's sizes in DIPs (14–48), H1 first; an empty list
	// keeps their defaults, 26, 22, 20, 18, 16 and 16. A document's first H1, its
	// page title, is drawn 8 DIP larger than H1, so 34 by default.
	HeadingSizes []float32 `json:"headingSizes,omitempty"`
	// NoLinkPreview turns off the hover preview of links and local paths.
	NoLinkPreview bool `json:"noLinkPreview,omitempty"`
	// DefaultCodeDeepSeek makes a newly created code block use the DeepSeek
	// web-chat card style. Existing code blocks keep their own style.
	DefaultCodeDeepSeek bool `json:"defaultCodeDeepSeek,omitempty"`
	// LinkPreviewWidth and LinkPreviewHeight size that card in DIPs; 0 keeps
	// the defaults 360 and 260.
	LinkPreviewWidth  float32 `json:"linkPreviewWidth,omitempty"`
	LinkPreviewHeight float32 `json:"linkPreviewHeight,omitempty"`
	// LinkPreviewDomains are hosts a network preview may fetch from. A nil list
	// keeps DefaultLinkPreviewDomains; an empty list fetches nothing, so a reader
	// can close the network side completely.
	LinkPreviewDomains []string `json:"linkPreviewDomains"`
	// The side panel sits right of the document, or below it with PanelPlace
	// PanelBottom, and keeps a size for each place.
	PanelPlace     string  `json:"panelPlace,omitempty"`
	GitPanelHeight float32 `json:"gitPanelHeight,omitempty"`
	GitPanelWidth  float32 `json:"gitPanelWidth,omitempty"`
	// GitRepository is GitEach or GitShared, empty while nobody chose one.
	GitRepository string `json:"gitRepository,omitempty"`
	// SidebarWidth is the docked file sidebar's width. 0 keeps the default 230.
	SidebarWidth float32 `json:"sidebarWidth,omitempty"`
	// RightbarWidth is the width of the right-side panel (search, outline and
	// backlinks). 0 keeps the default 438.
	RightbarWidth float32 `json:"rightbarWidth,omitempty"`
	// SidebarClosed folds the file sidebar away across launches; false keeps
	// the sidebar open by default.
	SidebarClosed bool `json:"sidebarClosed,omitempty"`
	// NoSidebarAutoPeek disables the floating sidebar peek when hovering the
	// window's left edge while the sidebar is folded; the sidebar then opens
	// only when explicitly toggled.
	NoSidebarAutoPeek bool `json:"noSidebarAutoPeek,omitempty"`
	// NoTopTabsOnFold disables switching to the top tab bar when the sidebar is
	// folded; when true, folding uses the classic pure-fold + left-edge auto-peek
	// behavior instead.
	NoTopTabsOnFold bool `json:"noTopTabsOnFold,omitempty"`
	// PreferPresetPaper uses the selected swatch's background even when
	// style.json specifies a paper color. Other style fields still apply.
	PreferPresetPaper bool `json:"preferPresetPaper,omitempty"`
	// Typewriter keeps the line being written in the middle of the page.
	Typewriter bool `json:"typewriter,omitempty"`
	// DrawAnnotations lets the hand-drawn marks in view draw themselves,
	// one after another, when a document opens.
	DrawAnnotations bool `json:"drawAnnotations,omitempty"`
	// NoDim keeps the other paragraphs bright in focus mode, which fades
	// them by default.
	NoDim bool `json:"noDim,omitempty"`
	// OutlineClosed collapses the outline left of the page, which is open
	// by default.
	OutlineClosed bool `json:"outlineClosed,omitempty"`
	// Minimap shows a scaled overview of the document at the editor's right
	// edge, with a viewport thumb for navigation.
	Minimap       bool `json:"minimap,omitempty"`
	HideBacklinks bool `json:"hideBacklinks,omitempty"`
	// LineNumbers shows a line-number gutter in the page margin beside the
	// text column, on the right when LineNumbersRight.
	LineNumbers      bool `json:"lineNumbers,omitempty"`
	LineNumbersRight bool `json:"lineNumbersRight,omitempty"`
	// TopBarMode selects what the toolbar strip above the document shows:
	// "address" (the document path pill, default) or "tabs" (an Obsidian-style
	// tab strip of the open documents).
	TopBarMode string `json:"topBarMode,omitempty"`
	// TabsFileNameOnly shows only the file name on each tab, hiding its folder.
	TabsFileNameOnly bool `json:"tabsFileNameOnly,omitempty"`
	// TabsEqualWidth makes every tab the same width; when false, tabs size to
	// their names. Pinned tabs always size to their names.
	TabsEqualWidth bool `json:"tabsEqualWidth,omitempty"`
	// TabsPinnable lets a tab be pinned, keeping it first and sized to its name.
	TabsPinnable bool `json:"tabsPinnable,omitempty"`
	// TabsTruncateName hides the characters after the tenth in a tab's name.
	TabsTruncateName   bool `json:"tabsTruncateName,omitempty"`
	MindMapBothSides   bool `json:"mindMapBothSides,omitempty"`
	MindMapOpen        bool `json:"mindMapOpen,omitempty"`
	SourceSplit        bool `json:"sourceSplit,omitempty"`
	SourceSplitSwapped bool `json:"sourceSplitSwapped,omitempty"`
	// Keys rebind commands, by their IDs, to shortcuts written as
	// "Cmd+Shift+K"; a command left out keeps its default.
	Keys map[string]string `json:"keys,omitempty"`
	// AutoDownloadUpdate downloads new versions in the background as soon as
	// a check finds one. When false (default), ArcMD notifies the user first
	// and downloads only after they confirm in the update dialog.
	AutoDownloadUpdate bool `json:"autoDownloadUpdate,omitempty"`
	// NoAutoCheckUpdate stops automatic background update checks and the
	// associated ID-less active ping. Manual checks still work.
	NoAutoCheckUpdate bool `json:"noAutoCheckUpdate,omitempty"`
	// TelemetryOptIn records that the user explicitly turned on anonymous usage
	// statistics. Usage reporting stays off by default: nothing is collected or
	// uploaded unless both TelemetryOptIn is true and TelemetryDisabled is false.
	TelemetryOptIn bool `json:"telemetryOptIn,omitempty"`
	// TelemetryDisabled disables anonymous usage statistics (default disabled).
	TelemetryDisabled bool `json:"telemetryDisabled,omitempty"`
	// CrashReportOptIn records that the user explicitly turned on sanitized Go
	// crash reporting. Crash reporting stays off by default.
	CrashReportOptIn bool `json:"crashReportOptIn,omitempty"`
	// CrashReportDisabled disables sanitized Go crash reporting (default disabled).
	CrashReportDisabled bool `json:"crashReportDisabled,omitempty"`
	// AutoUpdatePlugins checks the official plugin catalog in the background
	// and automatically installs newer versions of installed plugins that do
	// not request additional permissions.
	AutoUpdatePlugins bool `json:"autoUpdatePlugins,omitempty"`
	// PendingUpdate is the version ArcMD restarted to install; the launch
	// that runs it says ArcMD was updated, then clears it.
	PendingUpdate string `json:"pendingUpdate,omitempty"`
	// PendingUpdateFrom records the version ArcMD was running before restarting
	// to install PendingUpdate; cleared together with PendingUpdate.
	PendingUpdateFrom string `json:"pendingUpdateFrom,omitempty"`
	// TourSeen is set once the tour of the window was finished or skipped.
	// Until then every launch shows it: the first of a new installation,
	// and the first after an update from a version that had no tour.
	TourSeen bool `json:"tourSeen,omitempty"`
	// AI is the model the space's questions are asked of. Its API key is
	// not here but in a separate local file managed by Secrets.
	AI AI `json:"ai,omitzero"`
	// ClipperExtensionIDs holds optional additional Chromium extension IDs
	// allowed to connect to ArcMD's Native Messaging host alongside the built-in default.
	ClipperExtensionIDs []string `json:"clipperExtensionIds,omitempty"`
	// SpacesDir overrides the default parent folder for newly created spaces;
	// "" uses the built-in default (~/.arcmd/spaces).
	SpacesDir string `json:"spacesDir,omitempty"`
	// PetHidden hides the built-in beaver companion widget.
	PetHidden bool `json:"petHidden,omitempty"`
	// PetCustomPos, PetPosX, PetPosY store the user's dragged normalized position (0..1)
	// within the window's safe area; when PetCustomPos is false, it docks in the bottom-right corner.
	PetCustomPos bool    `json:"petCustomPos,omitempty"`
	PetPosX      float32 `json:"petPosX,omitempty"`
	PetPosY      float32 `json:"petPosY,omitempty"`
	// HideTrayIcon hides the system tray icon on Linux and Windows.
	HideTrayIcon bool `json:"hideTrayIcon,omitempty"`
	// ExternalRemember persists externally opened files in the built-in External
	// Space across restarts. When false (default), external files open in
	// temporary mode and are omitted from spaces.json unless explicitly kept.
	ExternalRemember bool `json:"externalRemember,omitempty"`
	// ExternalSiblingFolder shows a temporary folder tree of supported documents
	// in the same directory when opening an external file.
	ExternalSiblingFolder bool `json:"externalSiblingFolder,omitempty"`
	// CloseBehavior controls what closing the main window does on Linux and
	// Windows: "" or "tray" hides to the system tray (when the tray icon is
	// shown), while "quit" exits immediately.
	CloseBehavior string `json:"closeBehavior,omitempty"`
}

// Close-window behaviors on platforms with a system tray.
const (
	CloseBehaviorTray = "tray"
	CloseBehaviorQuit = "quit"
)

// EffectiveCloseBehavior returns CloseBehaviorQuit when CloseBehavior is
// "quit", otherwise CloseBehaviorTray.
func (p *Prefs) EffectiveCloseBehavior() string {
	if p != nil && p.CloseBehavior == CloseBehaviorQuit {
		return CloseBehaviorQuit
	}
	return CloseBehaviorTray
}

// AI write permission policies for the built-in Space Assistant.
const (
	AIWriteAsk  = "ask"
	AIWriteAuto = "auto"
)

// AISendShortcut controls how Enter and Cmd/Ctrl+Enter behave in the assistant composer.
type AISendShortcut string

const (
	// AISendEnter sends on Enter and inserts a newline on Shift+Enter (default).
	AISendEnter AISendShortcut = "enter"
	// AISendCmdEnterMultiline sends on Enter for single-line drafts, and requires
	// Cmd/Ctrl+Enter once the draft spans multiple lines (Enter inserts a newline).
	AISendCmdEnterMultiline AISendShortcut = "multiline"
	// AISendCmdEnter always inserts a newline on Enter and sends on Cmd/Ctrl+Enter.
	AISendCmdEnter AISendShortcut = "cmd-enter"
)

// AI backends selecting between direct HTTP model APIs and local ACP coding agents.
const (
	AIBackendAPI = "api"
	AIBackendACP = "acp"
)

// AI selects a model service (or local ACP coding agent), its streaming protocol,
// and assistant preferences.
type AI struct {
	// Backend is "" / "api" for direct HTTP model services (default), or "acp"
	// for a local Agent Client Protocol subprocess.
	Backend string `json:"backend,omitempty"`
	// Provider is a preset's ID (agent.Presets), "custom" for another.
	Provider string `json:"provider,omitempty"`
	Protocol string `json:"protocol,omitempty"`
	BaseURL  string `json:"baseURL,omitempty"`
	Model    string `json:"model,omitempty"`

	// ACP configuration fields (used when Backend == "acp"). API keys for ACP
	// presets stay in prefs.Secrets rather than prefs.json.
	ACPPreset  string   `json:"acpPreset,omitempty"`
	ACPCommand string   `json:"acpCommand,omitempty"`
	ACPArgs    []string `json:"acpArgs,omitempty"`
	// Environment overrides may contain tokens. Only the random credential
	// reference may appear in prefs.json or serialized preferences.
	ACPEnv        map[string]string `json:"-"`
	ACPEnvRef     string            `json:"acpEnvRef,omitempty"`
	ACPAuthMethod string            `json:"acpAuthMethod,omitempty"`
	ACPModel      string            `json:"acpModel,omitempty"`
	ACPEffort     string            `json:"acpEffort,omitempty"`

	// WritePolicy controls whether non-destructive assistant write actions ask
	// before mutating space files: "" or "ask" prompts every write (default),
	// while "auto" runs normal writes automatically (destructive ops still ask).
	WritePolicy string `json:"writePolicy,omitempty"`
	// SendShortcut controls how Enter vs Cmd/Ctrl+Enter sends assistant prompts:
	// "" or "enter" (default), "multiline", or "cmd-enter".
	SendShortcut AISendShortcut `json:"sendShortcut,omitempty"`
}

// IsZero reports whether every persisted AI preference is at its zero default,
// supporting encoding/json's omitzero tag even with slice and map fields.
func (a AI) IsZero() bool {
	return a.Backend == "" &&
		a.Provider == "" &&
		a.Protocol == "" &&
		a.BaseURL == "" &&
		a.Model == "" &&
		a.ACPPreset == "" &&
		a.ACPCommand == "" &&
		len(a.ACPArgs) == 0 &&
		len(a.ACPEnv) == 0 && a.ACPEnvRef == "" &&
		a.ACPAuthMethod == "" &&
		a.ACPModel == "" &&
		a.ACPEffort == "" &&
		a.WritePolicy == "" &&
		a.SendShortcut == ""
}

// EffectiveBackend returns AIBackendACP when Backend is "acp", otherwise AIBackendAPI.
func (a AI) EffectiveBackend() string {
	if a.Backend == AIBackendACP {
		return AIBackendACP
	}
	return AIBackendAPI
}

// EffectiveWritePolicy returns AIWriteAuto when WritePolicy is "auto",
// otherwise AIWriteAsk (the safe default).
func (a AI) EffectiveWritePolicy() string {
	if a.WritePolicy == AIWriteAuto {
		return AIWriteAuto
	}
	return AIWriteAsk
}

// EffectiveSendShortcut returns the active assistant send shortcut mode,
// defaulting to AISendEnter for unset or unrecognized values.
func (a AI) EffectiveSendShortcut() AISendShortcut {
	switch a.SendShortcut {
	case AISendCmdEnterMultiline, AISendCmdEnter:
		return a.SendShortcut
	default:
		return AISendEnter
	}
}

// Store reads and writes prefs.json.
type Store struct{ Path string }

// Load reads the preferences; none yet are the defaults. A newer version
// is refused rather than overwritten.
func (s Store) Load() (*Prefs, error) {
	return s.load(false)
}

func (s Store) load(upgradeToolbar bool) (*Prefs, error) {
	data, err := os.ReadFile(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		p := &Prefs{Version: CurrentVersion}
		if upgradeToolbar {
			return s.upgradeToolbar(p, nil)
		}
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	var p Prefs
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("prefs: %w", err)
	}
	if p.Version > CurrentVersion || p.Version < 1 {
		return nil, fmt.Errorf("prefs: unsupported version %d", p.Version)
	}
	if err := p.checkToolbarVersion(); err != nil {
		return nil, err
	}
	if ref := p.AI.ACPEnvRef; ref != "" {
		raw, err := s.secrets().Get("acp-env-" + ref)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("prefs: ACP environment: %w", err)
		}
		if err == nil {
			if err := json.Unmarshal(raw, &p.AI.ACPEnv); err != nil {
				return nil, fmt.Errorf("prefs: invalid ACP environment: %w", err)
			}
		}
	} else if bytes.Contains(data, []byte(`"acpEnv"`)) {
		// Read the pre-credential format. The next successful Save migrates it.
		var legacy struct {
			AI struct {
				Env map[string]string `json:"acpEnv"`
			} `json:"ai"`
		}
		if err := json.Unmarshal(data, &legacy); err != nil {
			return nil, fmt.Errorf("prefs: %w", err)
		}
		p.AI.ACPEnv = legacy.AI.Env
	}
	// Upgrade before the legacy filter drops any already present actions.
	if upgradeToolbar && p.ToolbarVersion == 0 {
		return s.upgradeToolbar(&p, data)
	}
	p.normalize()
	return &p, nil
}

func (s Store) secrets() Secrets {
	return Secrets{Dir: filepath.Join(filepath.Dir(s.Path), "credentials")}
}

// Stage changed environment values under a new reference. A failed prefs
// write must leave the old configuration and its credentials usable together.
func (s Store) stageACPEnv(ai AI) (string, error) {
	if len(ai.ACPEnv) == 0 {
		return "", nil
	}
	raw, err := json.Marshal(ai.ACPEnv)
	if err != nil {
		return "", err
	}
	secrets := s.secrets()
	if ref := ai.ACPEnvRef; ref != "" {
		prev, err := secrets.Get("acp-env-" + ref)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if bytes.Equal(prev, raw) {
			return ref, nil
		}
	}
	ref := rand.Text()
	return ref, secrets.Set("acp-env-"+ref, raw)
}

// Save writes the preferences.
func (s Store) Save(p *Prefs) error {
	if err := p.checkToolbarVersion(); err != nil {
		return err
	}
	p.normalize()
	p.Version = CurrentVersion
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
		return err
	}
	old := p.AI.ACPEnvRef
	next, err := s.stageACPEnv(p.AI)
	if err != nil {
		return fmt.Errorf("prefs: ACP environment: %w", err)
	}
	saved := *p
	saved.AI.ACPEnvRef = next
	data, err := json.MarshalIndent(&saved, "", "  ")
	if err == nil {
		err = fsutil.WriteFileAtomic(s.Path, append(data, '\n'), 0o644)
	}
	if err != nil {
		if next != "" && next != old {
			_ = s.secrets().Delete("acp-env-" + next)
		}
		return err
	}
	p.AI.ACPEnvRef = next
	if old != "" && old != next {
		return s.secrets().Delete("acp-env-" + old)
	}
	return nil
}

func (p *Prefs) ReadingSize() float32 {
	if p.FontSize >= 12 && p.FontSize <= 28 {
		return p.FontSize
	}
	return 16
}

// AssistantReadingSize preserves the existing 14 DIP type for older preferences.
func (p *Prefs) AssistantReadingSize() float32 {
	if p != nil && p.AssistantFontSize >= MinAssistantFontSize && p.AssistantFontSize <= MaxAssistantFontSize {
		return p.AssistantFontSize
	}
	return DefaultAssistantFontSize
}

// AssistantFollowMode defaults to smart for older or unrecognized preferences.
func (p *Prefs) AssistantFollowMode() AssistantScrollMode {
	if p != nil && (p.AssistantScrollMode == AssistantScrollAlways || p.AssistantScrollMode == AssistantScrollManual) {
		return p.AssistantScrollMode
	}
	return AssistantScrollSmart
}

func (p *Prefs) ReadingLine() float32 {
	if p.LineHeight >= 1.2 && p.LineHeight <= 2.2 {
		return p.LineHeight
	}
	return 26.0 / 16
}

// NormalizePageZoom clamps zoom to [MinPageZoom, MaxPageZoom] rounded to whole
// percents, returning DefaultPageZoom for invalid or non-positive values.
func NormalizePageZoom(z float32) float32 {
	if math.IsNaN(float64(z)) || math.IsInf(float64(z), 0) || z <= 0 {
		return DefaultPageZoom
	}
	pct := math.Round(float64(z) * 100)
	if pct < float64(MinPageZoom*100) {
		pct = float64(MinPageZoom * 100)
	}
	if pct > float64(MaxPageZoom*100) {
		pct = float64(MaxPageZoom * 100)
	}
	return float32(pct / 100)
}

// StepPageZoom moves cur up (delta > 0) or down (delta < 0) in PageZoomStep
// (10%) stops within [MinPageZoom, MaxPageZoom].
func StepPageZoom(cur float32, delta int) float32 {
	z := NormalizePageZoom(cur)
	if delta == 0 {
		return z
	}
	pct := int(math.Round(float64(z) * 100))
	step := int(math.Round(float64(PageZoomStep) * 100))
	minPct := int(math.Round(float64(MinPageZoom) * 100))
	maxPct := int(math.Round(float64(MaxPageZoom) * 100))
	if delta > 0 {
		next := ((pct / step) + 1) * step
		if delta > 1 {
			next += (delta - 1) * step
		}
		if next > maxPct {
			next = maxPct
		}
		return float32(next) / 100
	}
	next := ((pct - 1) / step) * step
	if delta < -1 {
		next += (delta + 1) * step
	}
	if next < minPct {
		next = minPct
	}
	return float32(next) / 100
}

// Zoom returns the document page zoom factor (1.0 when unset).
func (p *Prefs) Zoom() float32 {
	if p == nil {
		return DefaultPageZoom
	}
	return NormalizePageZoom(p.PageZoom)
}

// Fonts are the typefaces body text may be set in, Pages the widths
// of the text column, and SidebarDensities the sidebar row densities,
// by the names prefs.json keeps them under.
var (
	Fonts            = []string{"", "serif", "kai", "mono"}
	Pages            = []string{"narrow", "", "wide", "full"}
	SidebarDensities = []string{"compact", "", "comfortable"}
	OutlineDensities = []string{"compact", "", "comfortable"}
	OutlinePositions = []string{"", "right"}
	LineEndings      = []string{"", "lf", "crlf"}
	// TopBarModes are what the strip above the document shows: the address
	// pill ("" default) or an Obsidian-style tab strip.
	TopBarModes = []string{"", "tabs"}
)

// ToolbarSeparator is a visual divider. Each occurrence is an independent item.
const ToolbarSeparator = "separator"

// ValidToolbarItems are the item IDs supported in the customizable
// document toolbar.
var ValidToolbarItems = []string{
	"table", "code-block", "link", "image", "math", "inline-math",
	"callout", "task", "bullet", "numbered", "quote", "toggle",
	"rule", "columns", "mermaid", "whiteboard", "bold", "italic",
	"underline", "strike", "highlight", "inline-color", "inline-code", "annotate", "source", ToolbarSeparator,
}

var validToolbarItemSet = func() map[string]struct{} {
	m := make(map[string]struct{}, len(ValidToolbarItems))
	for _, id := range ValidToolbarItems {
		m[id] = struct{}{}
	}
	return m
}()

// IsValidToolbarItem reports whether id is a valid customizable toolbar item.
func IsValidToolbarItem(id string) bool {
	_, ok := validToolbarItemSet[id]
	return ok
}

// fontFamilies are the family lists of Fonts: the first a system has sets
// the text, Latin before CJK so each script gets a face of its kind.
var fontFamilies = map[string]string{
	"serif": "Georgia, Songti SC, STSong, Noto Serif CJK SC, Source Han Serif SC, SimSun, serif",
	"kai":   "Kaiti SC, STKaiti, KaiTi, Noto Serif CJK SC, serif",
	"mono":  "monospace",
}

// UIFamily is the family list the application's chrome and controls are set in,
// "" for the system's default UI font.
func (p *Prefs) UIFamily() string {
	if p.UIFontFamily != "" {
		return FontFamilyList(p.UIFontFamily, "system-ui")
	}
	return ""
}

// BodyBaseFamily is the family list non-Latin body text is set in, "" for the
// system's default font. It never prepends LatinFontFamily so a CJK-capable
// Latin font cannot hijack non-Latin prose.
func (p *Prefs) BodyBaseFamily() string {
	if p == nil {
		return ""
	}
	if custom := CleanFontFamily(p.FontCustom); custom != "" {
		return custom
	}
	if p.FontFamily != "" {
		return FontFamilyList(p.FontFamily, "system-ui")
	}
	return fontFamilies[p.Font]
}

// CleanFontFamily keeps a user-typed font family list safe for a CSS family
// value: it drops quotes, semicolons and control characters that could break
// out of the declaration, and trims the result.
func CleanFontFamily(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '"' || r == '\'' || r == ';' || r == '{' || r == '}' || r == '<' || r == '>' || r == '\\':
			continue
		case r == '\n' || r == '\r' || r == '\t':
			b.WriteByte(' ')
		case r < 0x20:
			continue
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

// BodyLatinFamily is the family list applied to Latin letters, digits, and
// ASCII punctuation in body text. It returns "" when Latin text follows the
// primary body font directly.
func (p *Prefs) BodyLatinFamily() string {
	if p.LatinFontFamily == "" {
		return ""
	}
	if p.FontFamily != "" {
		if strings.EqualFold(p.LatinFontFamily, p.FontFamily) {
			return ""
		}
		return FontFamilyChain("system-ui", p.LatinFontFamily, p.FontFamily)
	}
	fallback := p.BodyBaseFamily()
	if fallback == "" {
		fallback = "system-ui"
	}
	return FontFamilyChain(fallback, p.LatinFontFamily)
}

// BodyFamily is the combined fallback family list body text is set in, "" for
// the system's. Prefer BodyBaseFamily paired with BodyLatinFamily for renderers
// that can isolate Latin runs from non-Latin prose.
func (p *Prefs) BodyFamily() string {
	if latin := p.BodyLatinFamily(); latin != "" {
		return latin
	}
	return p.BodyBaseFamily()
}

func (p *Prefs) CodeFamily() string {
	if p.CodeFontFamily != "" {
		return FontFamilyList(p.CodeFontFamily, "monospace")
	}
	return "monospace"
}

func quoteFontFamily(family string) string {
	family = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, family)
	family = strings.TrimSpace(family)
	if family == "" {
		return ""
	}
	return `"` + strings.ReplaceAll(strings.ReplaceAll(family, `\`, `\\`), `"`, `\"`) + `"`
}

// FontFamilyChain quotes each non-empty family in order, deduplicates case-insensitively,
// and appends the fallback list.
func FontFamilyChain(fallback string, families ...string) string {
	parts := make([]string, 0, len(families)+1)
	seen := make(map[string]struct{}, len(families))
	for _, family := range families {
		quoted := quoteFontFamily(family)
		if quoted == "" {
			continue
		}
		key := strings.ToLower(quoted)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		parts = append(parts, quoted)
	}
	if fallback = strings.TrimSpace(fallback); fallback != "" {
		parts = append(parts, fallback)
	}
	return strings.Join(parts, ", ")
}

// FontFamilyList quotes a single family and preserves the system's fallback
// for scripts the selected font does not cover.
func FontFamilyList(family, fallback string) string {
	return FontFamilyChain(fallback, family)
}

func cleanFontFamily(name string) string {
	if len(name) > 512 || strings.ContainsFunc(name, unicode.IsControl) {
		return ""
	}
	return strings.TrimSpace(name)
}

// Column is the base width of the text column at 16px body type: 640 narrow
// (~40 Han characters, 40ic), 1040 wide, 0 for the standard 820 (FullWidth
// takes precedence when Page is "full"). The editor scales this width with
// FontSize / 16 so characters per line stay steady across type sizes.
func (p *Prefs) Column() float32 {
	switch p.Page {
	case "narrow":
		return 640
	case "wide":
		return 1040
	}
	return 0
}

// EffectiveColumnWidth returns the active prose column width in DIPs scaled by
// ReadingSize() / 16, or 0 when FullWidth() is active.
func (p *Prefs) EffectiveColumnWidth() float32 {
	if p.FullWidth() {
		return 0
	}
	base := p.Column()
	if base <= 0 {
		base = 820
	}
	return base * (p.ReadingSize() / 16)
}

// EffectiveAutoSpaceMode resolves AutoSpaceMode with legacy AutoSpace fallback,
// defaulting to AutoSpaceVisual (lossless render-time CJK–Latin spacing).
func (p *Prefs) EffectiveAutoSpaceMode() string {
	if p == nil {
		return AutoSpaceVisual
	}
	switch p.AutoSpaceMode {
	case AutoSpaceInsert:
		return AutoSpaceInsert
	case AutoSpaceOff:
		return AutoSpaceOff
	case AutoSpaceVisual:
		return AutoSpaceVisual
	}
	if p.AutoSpace {
		return AutoSpaceInsert
	}
	return AutoSpaceVisual
}

// SetAutoSpaceMode updates both AutoSpaceMode and the legacy AutoSpace flag.
func (p *Prefs) SetAutoSpaceMode(mode string) {
	if p == nil {
		return
	}
	switch mode {
	case AutoSpaceInsert:
		p.AutoSpace = true
		p.AutoSpaceMode = AutoSpaceInsert
	case AutoSpaceOff:
		p.AutoSpace = false
		p.AutoSpaceMode = AutoSpaceOff
	default:
		p.AutoSpace = false
		p.AutoSpaceMode = ""
	}
}

// InsertsAutoSpace reports whether typing inserts a literal ASCII space between
// Chinese and Latin letters or digits.
func (p *Prefs) InsertsAutoSpace() bool {
	return p.EffectiveAutoSpaceMode() == AutoSpaceInsert
}

// VisualAutoSpace reports whether layout renders a lossless visual gap between
// adjacent Chinese and Latin letters or digits.
func (p *Prefs) VisualAutoSpace() bool {
	return p.EffectiveAutoSpaceMode() == AutoSpaceVisual
}

// SmartWrap reports whether non-active blocks, read-only views, and PDF exports
// use balanced heading wraps and runt-free paragraph wraps.
func (p *Prefs) SmartWrap() bool {
	return p == nil || !p.NoSmartWrap
}

// FullWidth reports whether the reader chose to span the full editor viewport.
func (p *Prefs) FullWidth() bool { return p.Page == "full" }

// SidebarRowHeight returns the sidebar file tree row height in DIPs:
// 28 compact, 32 standard (default), 40 comfortable.
func (p *Prefs) SidebarRowHeight() float32 {
	if p == nil {
		return 32
	}
	switch p.SidebarDensity {
	case "compact":
		return 28
	case "comfortable":
		return 40
	default:
		return 32
	}
}

// NormalizeOutlineWidth clamps width to [MinOutlineWidth, MaxOutlineWidth]
// rounded to whole DIPs, returning DefaultOutlineWidth for invalid or non-positive values.
func NormalizeOutlineWidth(w float32) float32 {
	if math.IsNaN(float64(w)) || math.IsInf(float64(w), 0) || w <= 0 {
		return DefaultOutlineWidth
	}
	d := float32(math.Round(float64(w)))
	if d < MinOutlineWidth {
		return MinOutlineWidth
	}
	if d > MaxOutlineWidth {
		return MaxOutlineWidth
	}
	return d
}

// EffectiveOutlineWidth returns the outline panel width in DIPs (248 when unset).
func (p *Prefs) EffectiveOutlineWidth() float32 {
	if p == nil {
		return DefaultOutlineWidth
	}
	return NormalizeOutlineWidth(p.OutlineWidth)
}

// NormalizeAssistantWidth clamps width to [MinAssistantWidth, MaxAssistantWidth]
// rounded to whole DIPs, returning DefaultAssistantWidth for invalid or non-positive values.
func NormalizeAssistantWidth(w float32) float32 {
	if math.IsNaN(float64(w)) || math.IsInf(float64(w), 0) || w <= 0 {
		return DefaultAssistantWidth
	}
	d := float32(math.Round(float64(w)))
	if d < MinAssistantWidth {
		return MinAssistantWidth
	}
	if d > MaxAssistantWidth {
		return MaxAssistantWidth
	}
	return d
}

// EffectiveAssistantWidth returns the assistant panel width in DIPs (380 when unset).
func (p *Prefs) EffectiveAssistantWidth() float32 {
	if p == nil {
		return DefaultAssistantWidth
	}
	return NormalizeAssistantWidth(p.AssistantWidth)
}

// NormalizeGitPanelHeight clamps height to [MinGitPanelHeight, MaxGitPanelHeight]
// rounded to whole DIPs, returning DefaultGitPanelHeight for invalid or non-positive values.
func NormalizeGitPanelHeight(h float32) float32 {
	if math.IsNaN(float64(h)) || math.IsInf(float64(h), 0) || h <= 0 {
		return DefaultGitPanelHeight
	}
	d := float32(math.Round(float64(h)))
	if d < MinGitPanelHeight {
		return MinGitPanelHeight
	}
	if d > MaxGitPanelHeight {
		return MaxGitPanelHeight
	}
	return d
}

// EffectiveGitPanelHeight returns the bottom Git tool window height in DIPs (310 when unset).
func (p *Prefs) EffectiveGitPanelHeight() float32 {
	if p == nil {
		return DefaultGitPanelHeight
	}
	return NormalizeGitPanelHeight(p.GitPanelHeight)
}

// NormalizeGitPanelWidth clamps width to [MinGitPanelWidth, MaxGitPanelWidth]
// rounded to whole DIPs, returning DefaultGitPanelWidth for invalid or non-positive values.
func NormalizeGitPanelWidth(w float32) float32 {
	if math.IsNaN(float64(w)) || math.IsInf(float64(w), 0) || w <= 0 {
		return DefaultGitPanelWidth
	}
	return min(MaxGitPanelWidth, max(MinGitPanelWidth, float32(math.Round(float64(w)))))
}

// EffectiveGitPanelWidth returns the side panel's width in DIPs (420 when unset).
func (p *Prefs) EffectiveGitPanelWidth() float32 {
	if p == nil {
		return DefaultGitPanelWidth
	}
	return NormalizeGitPanelWidth(p.GitPanelWidth)
}

// NormalizeSidebarWidth clamps width to [MinSidebarWidth, MaxSidebarWidth]
// rounded to whole DIPs, returning DefaultSidebarWidth for invalid or non-positive values.
func NormalizeSidebarWidth(w float32) float32 {
	if math.IsNaN(float64(w)) || math.IsInf(float64(w), 0) || w <= 0 {
		return DefaultSidebarWidth
	}
	d := float32(math.Round(float64(w)))
	if d < MinSidebarWidth {
		return MinSidebarWidth
	}
	if d > MaxSidebarWidth {
		return MaxSidebarWidth
	}
	return d
}

// EffectiveSidebarWidth returns the file sidebar width in DIPs (230 when unset).
func (p *Prefs) EffectiveSidebarWidth() float32 {
	if p == nil {
		return DefaultSidebarWidth
	}
	return NormalizeSidebarWidth(p.SidebarWidth)
}

// DefaultHeadingSize returns level's (1–6) default size in DIPs.
func DefaultHeadingSize(level int) float32 {
	if level < 1 || level > HeadingLevels {
		return defaultHeadingSizes[0]
	}
	return defaultHeadingSizes[level-1]
}

// NormalizeHeadingSize clamps size to [MinHeadingSize, MaxHeadingSize] rounded
// to whole DIPs, returning level's default for invalid or non-positive values.
func NormalizeHeadingSize(level int, size float32) float32 {
	if math.IsNaN(float64(size)) || math.IsInf(float64(size), 0) || size <= 0 {
		return DefaultHeadingSize(level)
	}
	d := float32(math.Round(float64(size)))
	return min(MaxHeadingSize, max(MinHeadingSize, d))
}

// EffectiveHeadingSizes returns H1–H6's sizes in DIPs, each level's default
// where unset, so an old prefs.json renders exactly as before.
func (p *Prefs) EffectiveHeadingSizes() [HeadingLevels]float32 {
	var out [HeadingLevels]float32
	for i := range out {
		out[i] = defaultHeadingSizes[i]
		if p != nil && i < len(p.HeadingSizes) && p.HeadingSizes[i] > 0 {
			out[i] = NormalizeHeadingSize(i+1, p.HeadingSizes[i])
		}
	}
	return out
}

// SetHeadingSize sets level's (1–6) size in DIPs, clamped to the allowed range;
// a level left at its default is stored as 0, so the file only says what changed.
func (p *Prefs) SetHeadingSize(level int, size float32) {
	if p == nil || level < 1 || level > HeadingLevels {
		return
	}
	sizes := p.HeadingSizes
	if len(sizes) < HeadingLevels {
		grown := make([]float32, HeadingLevels)
		copy(grown, sizes)
		sizes = grown
	}
	sizes[level-1] = size
	p.HeadingSizes = normalizeHeadingSizes(sizes)
}

// normalizeHeadingSizes keeps six levels, writing 0 for a default one and
// dropping the trailing zeros, so the file only states what changed.
func normalizeHeadingSizes(sizes []float32) []float32 {
	if len(sizes) == 0 {
		return nil
	}
	out := make([]float32, HeadingLevels)
	for i := range out {
		if i >= len(sizes) {
			continue
		}
		v := sizes[i]
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) || v <= 0 {
			continue
		}
		if v = NormalizeHeadingSize(i+1, v); v == DefaultHeadingSize(i+1) {
			v = 0
		}
		out[i] = v
	}
	for len(out) > 0 && out[len(out)-1] == 0 {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// OutlineOnRight reports whether the outline panel sits on the right side of the page.
func (p *Prefs) OutlineOnRight() bool {
	return p != nil && p.OutlinePosition == "right"
}

// NormalizeRightbarWidth clamps width to [MinRightbarWidth, MaxRightbarWidth]
// rounded to whole DIPs, returning DefaultRightbarWidth for invalid or non-positive values.
func NormalizeRightbarWidth(w float32) float32 {
	if math.IsNaN(float64(w)) || math.IsInf(float64(w), 0) || w <= 0 {
		return DefaultRightbarWidth
	}
	d := float32(math.Round(float64(w)))
	if d < MinRightbarWidth {
		return MinRightbarWidth
	}
	if d > MaxRightbarWidth {
		return MaxRightbarWidth
	}
	return d
}

// EffectiveRightbarWidth returns the right-side panel width in DIPs (438 when unset).
func (p *Prefs) EffectiveRightbarWidth() float32 {
	if p == nil {
		return DefaultRightbarWidth
	}
	return NormalizeRightbarWidth(p.RightbarWidth)
}

// LinkPreviewEnabled reports whether hovering a link or a local path shows a
// preview card.
func (p *Prefs) LinkPreviewEnabled() bool { return p == nil || !p.NoLinkPreview }

// NormalizeLinkPreviewWidth clamps a hover card's width to the allowed range,
// returning DefaultLinkPreviewWidth for invalid or non-positive values.
func NormalizeLinkPreviewWidth(w float32) float32 {
	return normalizeLinkPreviewSize(w, MinLinkPreviewWidth, MaxLinkPreviewWidth, DefaultLinkPreviewWidth)
}

// NormalizeLinkPreviewHeight clamps a hover card's height to the allowed range.
func NormalizeLinkPreviewHeight(h float32) float32 {
	return normalizeLinkPreviewSize(h, MinLinkPreviewHeight, MaxLinkPreviewHeight, DefaultLinkPreviewHeight)
}

func normalizeLinkPreviewSize(v, lo, hi, def float32) float32 {
	if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) || v <= 0 {
		return def
	}
	d := float32(math.Round(float64(v)))
	return min(hi, max(lo, d))
}

// EffectiveLinkPreviewWidth returns the hover card's width (360 when unset).
func (p *Prefs) EffectiveLinkPreviewWidth() float32 {
	if p == nil {
		return DefaultLinkPreviewWidth
	}
	return NormalizeLinkPreviewWidth(p.LinkPreviewWidth)
}

// EffectiveLinkPreviewHeight returns the hover card's height (260 when unset).
func (p *Prefs) EffectiveLinkPreviewHeight() float32 {
	if p == nil {
		return DefaultLinkPreviewHeight
	}
	return NormalizeLinkPreviewHeight(p.LinkPreviewHeight)
}

// EffectiveLinkPreviewDomains returns the hosts a network preview may fetch
// from: the reader's list when set, DefaultLinkPreviewDomains when unset.
func (p *Prefs) EffectiveLinkPreviewDomains() []string {
	if p == nil || p.LinkPreviewDomains == nil {
		return append([]string(nil), DefaultLinkPreviewDomains...)
	}
	return p.LinkPreviewDomains
}

// LinkPreviewAllows reports whether host is covered by domains: a domain
// matches itself and its subdomains, a leading dot matches subdomains only.
func LinkPreviewAllows(host string, domains []string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if host == "" {
		return false
	}
	for _, raw := range domains {
		d := NormalizeLinkPreviewDomain(raw)
		if d == "" {
			continue
		}
		if strings.HasPrefix(d, ".") {
			if strings.HasSuffix(host, d) && len(host) > len(d) {
				return true
			}
			continue
		}
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

// NormalizeLinkPreviewDomain turns what a reader typed (a bare host, a URL or
// a leading-dot pattern) into the stored form: lower case, no scheme, path,
// port or trailing dot. An unusable entry returns "".
func NormalizeLinkPreviewDomain(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndexByte(s, '@'); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.LastIndexByte(s, ':'); i > 0 {
		if port := s[i+1:]; port != "" && strings.IndexFunc(port, func(r rune) bool { return r < '0' || r > '9' }) < 0 {
			s = s[:i]
		}
	}
	s = strings.TrimSuffix(s, ".")
	if s == "" || s == "." {
		return ""
	}
	return s
}

func (p *Prefs) normalize() {
	if p.AI.Backend != AIBackendACP {
		p.AI.Backend = ""
	}
	if p.AI.Protocol != "responses" && p.AI.Protocol != "chat-completions" && p.AI.Protocol != "anthropic" {
		p.AI.Protocol = ""
	}
	p.AI.ACPPreset = strings.TrimSpace(p.AI.ACPPreset)
	p.AI.ACPCommand = strings.TrimSpace(p.AI.ACPCommand)
	p.AI.ACPAuthMethod = strings.TrimSpace(p.AI.ACPAuthMethod)
	p.AI.ACPModel = strings.TrimSpace(p.AI.ACPModel)
	switch strings.ToLower(strings.TrimSpace(p.AI.ACPEffort)) {
	case "off", "low", "medium", "high", "xhigh", "max", "ultra":
		p.AI.ACPEffort = strings.ToLower(strings.TrimSpace(p.AI.ACPEffort))
	default:
		p.AI.ACPEffort = ""
	}
	if len(p.AI.ACPArgs) == 0 {
		p.AI.ACPArgs = nil
	}
	if len(p.AI.ACPEnv) > 0 {
		cleaned := make(map[string]string, len(p.AI.ACPEnv))
		for k, v := range p.AI.ACPEnv {
			if tk := strings.TrimSpace(k); tk != "" {
				cleaned[tk] = v
			}
		}
		if len(cleaned) == 0 {
			p.AI.ACPEnv = nil
		} else {
			p.AI.ACPEnv = cleaned
		}
	} else {
		p.AI.ACPEnv = nil
	}
	if p.AI.WritePolicy != AIWriteAsk && p.AI.WritePolicy != AIWriteAuto {
		p.AI.WritePolicy = ""
	}
	if p.AI.EffectiveSendShortcut() == AISendEnter {
		p.AI.SendShortcut = ""
	}
	if p.Language != "zh-Hans" && p.Language != "zh-Hant" && p.Language != "en" {
		p.Language = ""
	}
	if p.LineEnding != "lf" && p.LineEnding != "crlf" {
		p.LineEnding = ""
	}
	switch p.EffectiveAutoSpaceMode() {
	case AutoSpaceInsert:
		p.AutoSpace = true
		p.AutoSpaceMode = AutoSpaceInsert
	case AutoSpaceOff:
		p.AutoSpace = false
		p.AutoSpaceMode = AutoSpaceOff
	default:
		p.AutoSpace = false
		p.AutoSpaceMode = ""
	}
	if p.CloseBehavior != CloseBehaviorTray && p.CloseBehavior != CloseBehaviorQuit {
		p.CloseBehavior = ""
	}
	if _, ok := fontFamilies[p.Font]; !ok {
		p.Font = ""
	}
	if p.FontCustom != "" {
		p.FontCustom = CleanFontFamily(p.FontCustom)
	}
	p.UIFontFamily = cleanFontFamily(p.UIFontFamily)
	p.FontFamily = cleanFontFamily(p.FontFamily)
	p.LatinFontFamily = cleanFontFamily(p.LatinFontFamily)
	p.CodeFontFamily = cleanFontFamily(p.CodeFontFamily)
	if p.Page != "narrow" && p.Page != "wide" && p.Page != "full" {
		p.Page = ""
	}
	if !IsValidPaperPreset(p.PaperPreset) {
		p.PaperPreset = ""
	}
	if p.SidebarDensity != "compact" && p.SidebarDensity != "comfortable" {
		p.SidebarDensity = ""
	}
	if p.OutlineDensity != "compact" && p.OutlineDensity != "comfortable" {
		p.OutlineDensity = ""
	}
	if p.OutlinePosition != "right" {
		p.OutlinePosition = ""
	}
	if p.OutlineWidth != 0 {
		w := NormalizeOutlineWidth(p.OutlineWidth)
		if w == DefaultOutlineWidth {
			p.OutlineWidth = 0
		} else {
			p.OutlineWidth = w
		}
	}
	if p.AssistantWidth != 0 {
		w := NormalizeAssistantWidth(p.AssistantWidth)
		if w == DefaultAssistantWidth {
			p.AssistantWidth = 0
		} else {
			p.AssistantWidth = w
		}
	}
	if p.GitPanelHeight != 0 {
		h := NormalizeGitPanelHeight(p.GitPanelHeight)
		if h == DefaultGitPanelHeight {
			p.GitPanelHeight = 0
		} else {
			p.GitPanelHeight = h
		}
	}
	if p.GitPanelWidth != 0 {
		w := NormalizeGitPanelWidth(p.GitPanelWidth)
		if w == DefaultGitPanelWidth {
			p.GitPanelWidth = 0
		} else {
			p.GitPanelWidth = w
		}
	}
	if p.PanelPlace != PanelBottom {
		p.PanelPlace = ""
	}
	if p.SidebarWidth != 0 {
		w := NormalizeSidebarWidth(p.SidebarWidth)
		if w == DefaultSidebarWidth {
			p.SidebarWidth = 0
		} else {
			p.SidebarWidth = w
		}
	}
	if p.RightbarWidth != 0 {
		w := NormalizeRightbarWidth(p.RightbarWidth)
		if w == DefaultRightbarWidth {
			p.RightbarWidth = 0
		} else {
			p.RightbarWidth = w
		}
	}
	p.HeadingSizes = normalizeHeadingSizes(p.HeadingSizes)
	if p.LinkPreviewWidth != 0 {
		if w := NormalizeLinkPreviewWidth(p.LinkPreviewWidth); w == DefaultLinkPreviewWidth {
			p.LinkPreviewWidth = 0
		} else {
			p.LinkPreviewWidth = w
		}
	}
	if p.LinkPreviewHeight != 0 {
		if h := NormalizeLinkPreviewHeight(p.LinkPreviewHeight); h == DefaultLinkPreviewHeight {
			p.LinkPreviewHeight = 0
		} else {
			p.LinkPreviewHeight = h
		}
	}
	if p.LinkPreviewDomains != nil {
		cleaned := make([]string, 0, len(p.LinkPreviewDomains))
		seen := make(map[string]bool, len(p.LinkPreviewDomains))
		for _, raw := range p.LinkPreviewDomains {
			d := NormalizeLinkPreviewDomain(raw)
			if d == "" || seen[d] {
				continue
			}
			seen[d] = true
			cleaned = append(cleaned, d)
		}
		p.LinkPreviewDomains = cleaned
	}
	if !(p.FontSize >= 12 && p.FontSize <= 28) {
		p.FontSize = 0
	}
	if p.AssistantReadingSize() == DefaultAssistantFontSize {
		p.AssistantFontSize = 0
	}
	if p.AssistantFollowMode() == AssistantScrollSmart {
		p.AssistantScrollMode = ""
	}
	if !(p.LineHeight >= 1.2 && p.LineHeight <= 2.2) {
		p.LineHeight = 0
	}
	if p.PageZoom != 0 {
		z := NormalizePageZoom(p.PageZoom)
		if z == DefaultPageZoom {
			p.PageZoom = 0
		} else {
			p.PageZoom = z
		}
	}
	p.CodeMaxHeight = sanitizeMaxHeight(p.CodeMaxHeight)
	p.ImageMaxHeight = sanitizeMaxHeight(p.ImageMaxHeight)
	if p.ToolbarVersion == 0 {
		p.ToolbarItems = NormalizeToolbarItems(p.ToolbarItems)
	} else {
		p.ToolbarItems = normalizeToolbarItems(p.ToolbarItems, IsDocumentToolbarItem)
	}
	if d := strings.TrimSpace(p.SpacesDir); d != "" {
		d = filepath.Clean(d)
		if filepath.IsAbs(d) {
			p.SpacesDir = d
		} else {
			p.SpacesDir = ""
		}
	} else {
		p.SpacesDir = ""
	}
	if !p.PetCustomPos {
		p.PetPosX = 0
		p.PetPosY = 0
	} else {
		p.PetPosX = clampUnitFloat32(p.PetPosX)
		p.PetPosY = clampUnitFloat32(p.PetPosY)
	}
}

func clampUnitFloat32(v float32) float32 {
	if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// NormalizeToolbarItems copies the supported items in order. Actions occur at
// most once, while a separator can mark any number of group boundaries.
func NormalizeToolbarItems(items []string) []string {
	return normalizeToolbarItems(items, IsValidToolbarItem)
}

func normalizeToolbarItems(items []string, valid func(string) bool) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, id := range items {
		if !valid(id) {
			continue
		}
		if _, dup := seen[id]; dup && id != ToolbarSeparator {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func sanitizeMaxHeight(h float32) float32 {
	if !(h > 0) {
		return 0
	}
	if h > 2000 {
		return 2000
	}
	return h
}

// Copyright (c) 2025-2026 yetone (MIT License, adapted from github.com/yetone/alma)
// Copyright (c) 2026 ArcMD contributors

package acp

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

// Host captures OS and environment lookups for launching ACP agents; tests can
// supply an isolated Host without mutating global process state.
type Host struct {
	GOOS     string
	Home     string
	CacheDir string
	Getenv   func(string) string
	Environ  func() []string
}

// DefaultHost returns the real host environment for the running process.
func DefaultHost() Host {
	home, _ := os.UserHomeDir()
	cacheDir, err := os.UserCacheDir()
	if err != nil || cacheDir == "" {
		cacheDir = filepath.Join(home, ".arcmd", "cache")
	} else {
		cacheDir = filepath.Join(cacheDir, "arcmd")
	}
	return Host{
		GOOS:     runtime.GOOS,
		Home:     home,
		CacheDir: cacheDir,
		Getenv:   os.Getenv,
		Environ:  os.Environ,
	}
}

func (h Host) win() bool { return h.GOOS == "windows" }

func (h Host) delim() string {
	if h.win() {
		return ";"
	}
	return ":"
}

func (h Host) getenv(k string) string {
	if h.Getenv == nil {
		return ""
	}
	return h.Getenv(k)
}

func (h Host) pathEnvKey() string {
	if !h.win() {
		return "PATH"
	}
	if h.Environ != nil {
		for _, kv := range h.Environ() {
			if k, _, _ := strings.Cut(kv, "="); strings.EqualFold(k, "path") {
				return k
			}
		}
	}
	return "Path"
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// NpmCacheDir returns an isolated npm/npx cache folder so corrupt global npx
// caches can be purged safely without touching the user's primary ~/.npm.
func (h Host) NpmCacheDir() string {
	base := h.CacheDir
	if base == "" {
		base = filepath.Join(h.Home, ".arcmd", "cache")
	}
	return filepath.Join(base, "acp-npm-cache")
}

// PurgeNpxCache removes cached _npx packages after a transient npx launch error.
func (h Host) PurgeNpxCache() {
	_ = os.RemoveAll(filepath.Join(h.NpmCacheDir(), "_npx"))
}

// extraPathDirs collects common CLI & Node version-manager bin directories that
// are typically absent when a GUI app launches from Finder/Dock/Desktop.
func (h Host) extraPathDirs() []string {
	home := h.Home
	if home == "" {
		return nil
	}
	var dirs []string
	if h.win() {
		appData := h.getenv("APPDATA")
		if appData == "" {
			appData = filepath.Join(home, "AppData", "Roaming")
		}
		localAppData := h.getenv("LOCALAPPDATA")
		if localAppData == "" {
			localAppData = filepath.Join(home, "AppData", "Local")
		}
		dirs = append(dirs,
			filepath.Join(appData, "npm"),
			filepath.Join(localAppData, "pnpm"),
			filepath.Join(localAppData, "agy", "bin"),
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".volta", "bin"),
			filepath.Join(home, ".bun", "bin"),
			filepath.Join(home, ".cargo", "bin"),
			`C:\Program Files\nodejs`,
		)
		return dirs
	}

	// Scan version-managed Node installations (newest lexicographically first).
	for _, globPat := range []string{
		filepath.Join(home, ".nvm", "versions", "node", "*", "bin"),
		filepath.Join(home, ".local", "share", "fnm", "node-versions", "*", "installation", "bin"),
		filepath.Join(home, "Library", "Application Support", "fnm", "node-versions", "*", "installation", "bin"),
	} {
		if matches, err := filepath.Glob(globPat); err == nil && len(matches) > 0 {
			sort.Sort(sort.Reverse(sort.StringSlice(matches)))
			dirs = append(dirs, matches...)
		}
	}

	dirs = append(dirs,
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, "bin"),
		filepath.Join(home, ".claude", "local"),
		filepath.Join(home, ".volta", "bin"),
		filepath.Join(home, ".local", "share", "mise", "shims"),
		filepath.Join(home, "Library", "pnpm"),
		filepath.Join(home, ".local", "share", "pnpm"),
		filepath.Join(home, ".npm-global", "bin"),
		filepath.Join(home, ".bun", "bin"),
		filepath.Join(home, ".cargo", "bin"),
		"/opt/homebrew/bin",
		"/opt/homebrew/sbin",
		"/usr/local/bin",
	)
	return dirs
}

// AugmentedPath returns the OS PATH key and a widened PATH value including
// existing login-shell and Node manager directories.
func (h Host) AugmentedPath() (key, value string) {
	key = h.pathEnvKey()
	cur := h.getenv(key)
	delim := h.delim()
	var parts []string
	seen := map[string]bool{}
	norm := func(p string) string {
		if h.win() {
			return strings.ToLower(filepath.Clean(p))
		}
		return filepath.Clean(p)
	}
	for _, p := range strings.Split(cur, delim) {
		if p != "" {
			seen[norm(p)] = true
		}
	}
	var add []string
	for _, d := range h.extraPathDirs() {
		if d == "" || seen[norm(d)] {
			continue
		}
		if dirExists(d) {
			seen[norm(d)] = true
			add = append(add, d)
		}
	}
	if len(add) == 0 {
		return key, cur
	}
	parts = append(parts, add...)
	if cur != "" {
		parts = append(parts, cur)
	}
	return key, strings.Join(parts, delim)
}

func (h Host) pathExts(command string) []string {
	if !h.win() || filepath.Ext(command) != "" {
		return []string{""}
	}
	ext := h.getenv("PATHEXT")
	if ext == "" {
		ext = ".EXE;.CMD;.BAT;.COM"
	}
	return strings.Split(ext, ";")
}

func (h Host) candidatesInPath(command, pathVal string) []string {
	if command == "" {
		return nil
	}
	var out []string
	for _, dir := range strings.Split(pathVal, h.delim()) {
		if dir == "" {
			continue
		}
		for _, ext := range h.pathExts(command) {
			cand := filepath.Join(dir, command+ext)
			if info, err := os.Stat(cand); err == nil && info.Mode().IsRegular() && (h.win() || isExecutable(info)) {
				out = append(out, cand)
			}
		}
	}
	return out
}

// FindCommand returns the first resolved path for command on AugmentedPath, or "".
func (h Host) FindCommand(command string) string {
	if command == "" {
		return ""
	}
	if h.isAbsPath(command) {
		if fileExists(command) {
			return command
		}
		return ""
	}
	_, p := h.AugmentedPath()
	cands := h.candidatesInPath(command, p)
	if len(cands) == 0 {
		return ""
	}
	return cands[0]
}

var winAbsDriveRE = regexp.MustCompile(`(?i)^[a-z]:[\\/]`)

func (h Host) isAbsPath(p string) bool {
	if h.win() {
		return winAbsDriveRE.MatchString(p) || strings.HasPrefix(p, `\`) || strings.HasPrefix(p, "/")
	}
	return strings.HasPrefix(p, "/")
}

func readFileHead(path string, limit int) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	buf := make([]byte, limit)
	n, _ := io.ReadFull(f, buf)
	return buf[:n]
}

func isNativeExecutable(path string) bool {
	b := readFileHead(path, 4)
	if len(b) >= 2 && b[0] == 'M' && b[1] == 'Z' {
		return true
	}
	if len(b) < 4 {
		return false
	}
	switch binary.BigEndian.Uint32(b) {
	case 0xcffaedfe, 0xcefaedfe, 0xfeedfacf, 0xfeedface, 0xcafebabe, 0x7f454c46:
		return true
	}
	return false
}

var (
	agyIDEMarkerRE = regexp.MustCompile(`ELECTRON_RUN_AS_NODE|\bcli\.js\b`)
	agyExecRE      = regexp.MustCompile(`(?m)^\s*exec\s+(?:"([^"]+)"|'([^']+)'|([^\s"';&|]+))`)
)

func agyWrapperTarget(path string) string {
	head := readFileHead(path, 32*1024)
	if !bytes.HasPrefix(head, []byte("#!")) || agyIDEMarkerRE.Match(head) {
		return ""
	}
	for _, m := range agyExecRE.FindAllSubmatch(head, -1) {
		t := string(m[1]) + string(m[2]) + string(m[3])
		if filepath.IsAbs(t) && isNativeExecutable(t) {
			return t
		}
	}
	return ""
}

func (h Host) defaultAgyBinaryPath() string {
	if h.win() {
		local := h.getenv("LOCALAPPDATA")
		if local == "" {
			local = filepath.Join(h.Home, "AppData", "Local")
		}
		return filepath.Join(local, "agy", "bin", "agy.exe")
	}
	return filepath.Join(h.Home, ".local", "bin", "agy")
}

// ResolveAgyCLI locates the native Antigravity CLI binary while skipping the
// Antigravity IDE's Electron launcher script of the same name.
func (h Host) ResolveAgyCLI(pathValue string) string {
	if envBin := h.getenv("AGY_BIN"); envBin != "" && fileExists(envBin) {
		return envBin
	}
	if def := h.defaultAgyBinaryPath(); fileExists(def) {
		return def
	}
	names := []string{"agy"}
	if h.win() {
		names = []string{"agy.exe", "agy"}
	}
	for _, dir := range strings.Split(pathValue, h.delim()) {
		if dir == "" {
			continue
		}
		for _, n := range names {
			cand := filepath.Join(dir, n)
			if !fileExists(cand) {
				continue
			}
			head := readFileHead(cand, 2)
			if !bytes.HasPrefix(head, []byte("#!")) {
				return cand
			}
			if agyWrapperTarget(cand) != "" {
				return cand
			}
		}
	}
	return ""
}

// IsLegacyCodexAcp detects Zed's deprecated @zed-industries/codex-acp shim.
func IsLegacyCodexAcp(file string) bool {
	has := func(s string) bool {
		return strings.Contains(strings.ReplaceAll(s, `\`, "/"), LegacyCodexAcpPackage)
	}
	if has(file) {
		return true
	}
	real, err := filepath.EvalSymlinks(file)
	if err != nil {
		return false
	}
	return has(real) || has(string(readFileHead(real, 4096)))
}

// IsNpxCommand reports whether command invokes npx.
func IsNpxCommand(command string) bool {
	norm := strings.ReplaceAll(strings.TrimSpace(command), `\`, "/")
	base := strings.ToLower(norm[strings.LastIndex(norm, "/")+1:])
	return base == "npx" || base == "npx.cmd" || base == "npx.exe"
}

// ResolvedLaunch holds the concrete command/args to spawn and how it was found.
type ResolvedLaunch struct {
	Command  string
	Args     []string
	Launcher string // "local" or "npx"
	Source   string
}

func cmdExeWrapper(wrapper string, args []string) (string, []string) {
	return "cmd.exe", append([]string{"/d", "/s", "/c", "call", wrapper}, args...)
}

func (h Host) resolveSpawnable(command string, args []string, pathVal string) (string, []string) {
	if args == nil {
		args = []string{}
	}
	if !h.win() || command == "" {
		return command, args
	}
	lower := strings.ToLower(command)
	if strings.HasSuffix(lower, ".exe") {
		return command, args
	}
	if strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat") {
		return cmdExeWrapper(command, args)
	}
	if h.isAbsPath(command) {
		if fileExists(command + ".exe") {
			return command + ".exe", args
		}
		if fileExists(command + ".cmd") {
			return cmdExeWrapper(command+".cmd", args)
		}
		return command, args
	}
	cands := h.candidatesInPath(command, pathVal)
	for _, c := range cands {
		if strings.HasSuffix(strings.ToLower(c), ".exe") {
			return c, args
		}
	}
	for _, c := range cands {
		l := strings.ToLower(c)
		if strings.HasSuffix(l, ".cmd") || strings.HasSuffix(l, ".bat") {
			// Unwrap native codex-acp.exe when available to avoid extra cmd.exe shim.
			if strings.EqualFold(command, "codex-acp") {
				native := filepath.Join(filepath.Dir(c), "node_modules", "@agentclientprotocol", "codex-acp", "bin", "codex-acp.exe")
				if fileExists(native) {
					return native, args
				}
			}
			return cmdExeWrapper(c, args)
		}
	}
	if len(cands) > 0 {
		return cands[0], args
	}
	return command, args
}

// ResolveLaunch resolves an ACP preset or custom command into a directly
// spawnable binary (preferring installed local binaries, with automatic `npx -y`
// fallback for npm-backed built-in agents).
func (h Host) ResolveLaunch(presetID, customCmd string, customArgs []string) ResolvedLaunch {
	_, pathVal := h.AugmentedPath()
	preset := PresetOf(presetID)

	command := strings.TrimSpace(customCmd)
	args := customArgs
	if preset.ID != PresetCustom {
		if command == "" {
			command = preset.Command
		}
		if len(args) == 0 && command == preset.Command {
			args = append([]string(nil), preset.DefaultArgs...)
		}
	}
	if command == "" {
		return ResolvedLaunch{Launcher: "local", Source: "empty"}
	}

	if command == "agy" {
		if len(args) == 0 {
			args = []string{"acp"}
		}
		if bin := h.ResolveAgyCLI(pathVal); bin != "" {
			sc, sa := h.resolveSpawnable(bin, args, pathVal)
			return ResolvedLaunch{Command: sc, Args: sa, Launcher: "local", Source: "agy-cli"}
		}
		sc, sa := h.resolveSpawnable(command, args, pathVal)
		return ResolvedLaunch{Command: sc, Args: sa, Launcher: "local", Source: "unresolved"}
	}

	if h.isAbsPath(command) {
		sc, sa := h.resolveSpawnable(command, args, pathVal)
		return ResolvedLaunch{Command: sc, Args: sa, Launcher: "local", Source: "absolute-path"}
	}

	knownPreset, isKnown := PresetByCommand(command)
	if preset.ID != PresetCustom && command == preset.Command {
		knownPreset, isKnown = preset, true
	}

	bin := command
	if isKnown && knownPreset.BinName != "" {
		bin = knownPreset.BinName
	}

	// For Claude Code ACP, accept either acp-extension-claude or claude-agent-acp / claude-code-acp on PATH.
	var binCandidates []string
	if command == "claude-code-acp" {
		binCandidates = []string{"acp-extension-claude", "claude-agent-acp", "claude-code-acp"}
	} else {
		binCandidates = []string{bin}
	}

	for _, candName := range binCandidates {
		cands := h.candidatesInPath(candName, pathVal)
		for _, chosen := range cands {
			if command == "codex-acp" && IsLegacyCodexAcp(chosen) {
				continue
			}
			sc, sa := h.resolveSpawnable(chosen, args, pathVal)
			return ResolvedLaunch{Command: sc, Args: sa, Launcher: "local", Source: "path"}
		}
	}

	if isKnown && knownPreset.PackageName != "" && knownPreset.NpxVersion != "" {
		npxBin := "npx"
		if !h.win() {
			if npxCands := h.candidatesInPath("npx", pathVal); len(npxCands) > 0 {
				npxBin = npxCands[0]
			}
		}
		spec := knownPreset.PackageName + "@" + knownPreset.NpxVersion
		npxArgs := append([]string{"-y", spec}, args...)
		sc, sa := h.resolveSpawnable(npxBin, npxArgs, pathVal)
		return ResolvedLaunch{Command: sc, Args: sa, Launcher: "npx", Source: "npx:" + knownPreset.PackageName}
	}

	sc, sa := h.resolveSpawnable(command, args, pathVal)
	return ResolvedLaunch{Command: sc, Args: sa, Launcher: "local", Source: "unresolved"}
}

// PresetStatus summarizes whether a built-in ACP preset is immediately runnable
// on the current machine (either natively installed or runnable via npx).
type PresetStatus struct {
	PresetID  string
	NativeBin string // non-empty when the CLI/adapter binary is directly installed
	HasNpx    bool   // true when npx is available for npm-backed fallback
	Ready     bool
}

// DetectPresets probes which built-in ACP presets are ready on this host.
func (h Host) DetectPresets() map[string]PresetStatus {
	_, pathVal := h.AugmentedPath()
	hasNpx := len(h.candidatesInPath("npx", pathVal)) > 0
	out := make(map[string]PresetStatus, len(Presets))

	for _, p := range Presets {
		if p.ID == PresetCustom {
			continue
		}
		resolved := h.ResolveLaunch(p.ID, "", nil)
		st := PresetStatus{PresetID: p.ID, HasNpx: hasNpx && resolved.Launcher == "npx"}
		if resolved.Launcher == "local" && resolved.Source != "unresolved" {
			st.NativeBin = resolved.Command
		}
		st.Ready = st.NativeBin != "" || st.HasNpx
		out[p.ID] = st
	}
	return out
}

// EffectiveAuthMethod returns the wire authenticate methodId to pass to the ACP
// agent, translating legacy Codex auth method IDs for @agentclientprotocol/codex-acp.
func EffectiveAuthMethod(presetID, command, configured string, resolved ResolvedLaunch) string {
	auth := strings.TrimSpace(configured)
	if auth == "" {
		if command == "cursor-agent" || presetID == PresetCursor {
			return "cursor_login"
		}
		return ""
	}
	if command == "codex-acp" || presetID == PresetCodex {
		isCurrent := strings.Contains(resolved.Source, CodexAcpPackage) || !IsLegacyCodexAcp(resolved.Command)
		if isCurrent {
			switch auth {
			case "openai-api-key", "codex-api-key":
				return "api-key"
			case "chatgpt":
				return "chat-gpt"
			}
		}
	}
	return auth
}

// BuildEnv prepares the child process environment for an ACP launch, applying
// augmented PATH, isolated npx cache, nested Claude Code scrubbing, optional
// API key injection, and user overrides.
func (h Host) BuildEnv(presetID string, resolved ResolvedLaunch, apiKey string, userEnv map[string]string) []string {
	overrides := map[string]string{}
	pathKey, pathVal := h.AugmentedPath()
	overrides[pathKey] = pathVal

	if IsNpxCommand(resolved.Command) || strings.HasPrefix(resolved.Source, "npx:") {
		cache := h.NpmCacheDir()
		overrides["npm_config_cache"] = cache
		overrides["NPM_CONFIG_CACHE"] = cache
	}

	// Scrub nested Claude Code session markers so spawning Claude ACP from a
	// terminal-launched ArcMD instance never fails nested-session checks.
	for _, k := range []string{"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "CLAUDE_CODE_SSE_PORT"} {
		if h.getenv(k) != "" {
			overrides[k] = ""
		}
	}

	if presetID == PresetAntigravity || strings.Contains(resolved.Source, "agy") {
		if bin := h.ResolveAgyCLI(pathVal); bin != "" {
			overrides["AGY_BIN"] = bin
		}
	}

	preset := PresetOf(presetID)
	if trimmedKey := strings.TrimSpace(apiKey); trimmedKey != "" && preset.KeyEnvVar != "" {
		overrides[preset.KeyEnvVar] = trimmedKey
	}

	for k, v := range userEnv {
		k = strings.TrimSpace(k)
		if k != "" {
			overrides[k] = v
		}
	}

	var base []string
	if h.Environ != nil {
		base = h.Environ()
	}
	return MergeEnv(base, overrides)
}

// InitTimeoutMs returns the startup timeout in milliseconds (90s for npx cold
// download, 20s for local binaries).
func InitTimeoutMs(launcher string) int {
	if launcher == "npx" {
		return 90_000
	}
	return 20_000
}

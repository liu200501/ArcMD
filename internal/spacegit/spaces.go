package spacegit

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/fsutil"
)

// SpacesManifestFile is the repository-root JSON manifest tracking portable
// metadata (name, icon, theme, pins, sort, attachment layout) for each Space
// subfolder inside the shared ArcMD spaces Git repository.
const SpacesManifestFile = ".arcmd-spaces.json"

// SpacesManifestVersion is the current schema version of .arcmd-spaces.json.
const SpacesManifestVersion = 1

// SpacesManifest maps each repository-relative Space folder name (e.g.
// "Personal") to its portable metadata. Machine-local absolute paths are never
// stored here.
type SpacesManifest struct {
	Version int                           `json:"version"`
	Spaces  map[string]SpaceManifestEntry `json:"spaces"`
}

// SpaceThemeEntry is the portable representation of space.Theme.
type SpaceThemeEntry struct {
	Colors       []string `json:"colors,omitempty"`
	Intensity    float64  `json:"intensity"`
	Noise        float64  `json:"noise"`
	Appearance   string   `json:"appearance,omitempty"`
	TimeGradient bool     `json:"timeGradient,omitempty"`
}

// SpaceManifestEntry holds portable Space settings synchronized across devices.
type SpaceManifestEntry struct {
	ID              string              `json:"id,omitempty"`
	Name            string              `json:"name"`
	Icon            string              `json:"icon,omitempty"`
	Symbol          string              `json:"symbol,omitempty"`
	Color           string              `json:"color,omitempty"`
	Theme           *SpaceThemeEntry    `json:"theme,omitempty"`
	Pins            []string            `json:"pins,omitempty"`
	PinsCollapsed   bool                `json:"pinsCollapsed,omitempty"`
	Order           map[string][]string `json:"order,omitempty"`
	Sort            map[string]string   `json:"sort,omitempty"`
	AttachmentsDir  string              `json:"attachmentsDir,omitempty"`
	PerDocAssets    bool                `json:"perDocAssets,omitempty"`
	DocSubdirAssets bool                `json:"docSubdirAssets,omitempty"`
	AssetsDirName   string              `json:"assetsDirName,omitempty"`
}

// EncodeSpacesManifest serializes m into deterministic, newline-terminated JSON.
func EncodeSpacesManifest(m SpacesManifest) ([]byte, error) {
	if m.Version <= 0 {
		m.Version = SpacesManifestVersion
	}
	clean := make(map[string]SpaceManifestEntry, len(m.Spaces))
	for rawFolder, entry := range m.Spaces {
		folder := cleanSpaceFolderKey(rawFolder)
		if folder == "" {
			continue
		}
		clean[folder] = normalizeSpaceManifestEntry(entry, folder)
	}
	m.Spaces = clean
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// DecodeSpacesManifest parses data into a normalized SpacesManifest.
func DecodeSpacesManifest(data []byte) (SpacesManifest, error) {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\ufeff")))
	if len(trimmed) == 0 {
		return SpacesManifest{Version: SpacesManifestVersion, Spaces: map[string]SpaceManifestEntry{}}, nil
	}
	var m SpacesManifest
	if err := json.Unmarshal(trimmed, &m); err != nil {
		return SpacesManifest{}, err
	}
	if m.Version <= 0 {
		m.Version = SpacesManifestVersion
	}
	clean := make(map[string]SpaceManifestEntry, len(m.Spaces))
	for rawFolder, entry := range m.Spaces {
		folder := cleanSpaceFolderKey(rawFolder)
		if folder == "" {
			continue
		}
		clean[folder] = normalizeSpaceManifestEntry(entry, folder)
	}
	m.Spaces = clean
	return m, nil
}

// ReadSpacesManifest reads .arcmd-spaces.json from root if present.
func ReadSpacesManifest(root string) (SpacesManifest, bool, error) {
	if root == "" {
		return SpacesManifest{}, false, errors.New("empty repository root")
	}
	raw, err := os.ReadFile(filepath.Join(root, SpacesManifestFile))
	if errors.Is(err, os.ErrNotExist) {
		return SpacesManifest{Version: SpacesManifestVersion, Spaces: map[string]SpaceManifestEntry{}}, false, nil
	}
	if err != nil {
		return SpacesManifest{}, false, err
	}
	m, err := DecodeSpacesManifest(raw)
	if err != nil {
		return SpacesManifest{}, true, err
	}
	return m, true, nil
}

// WriteSpacesManifest writes m to root/.arcmd-spaces.json atomically only when
// the serialized contents differ from what is already on disk.
func WriteSpacesManifest(root string, m SpacesManifest) (bool, error) {
	if root == "" {
		return false, errors.New("empty repository root")
	}
	data, err := EncodeSpacesManifest(m)
	if err != nil {
		return false, err
	}
	dst := filepath.Join(root, SpacesManifestFile)
	if existing, err := os.ReadFile(dst); err == nil && bytes.Equal(existing, data) {
		return false, nil
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return false, err
	}
	if err := fsutil.WriteFileAtomic(dst, data, 0o644); err != nil {
		return false, err
	}
	return true, nil
}

// MergeSpacesManifest performs a structured three-way merge of .arcmd-spaces.json
// by Space folder and individual metadata fields so concurrent Space edits across
// devices merge without raw JSON line conflicts.
func MergeSpacesManifest(baseText, localText, remoteText string) (string, bool) {
	local, err := DecodeSpacesManifest([]byte(localText))
	if err != nil {
		return "", false
	}
	remote, err := DecodeSpacesManifest([]byte(remoteText))
	if err != nil {
		return "", false
	}
	base, err := DecodeSpacesManifest([]byte(baseText))
	if err != nil {
		base = SpacesManifest{Version: SpacesManifestVersion, Spaces: map[string]SpaceManifestEntry{}}
	}

	keys := map[string]bool{}
	for k := range base.Spaces {
		keys[k] = true
	}
	for k := range local.Spaces {
		keys[k] = true
	}
	for k := range remote.Spaces {
		keys[k] = true
	}

	out := SpacesManifest{
		Version: max(SpacesManifestVersion, max(local.Version, remote.Version)),
		Spaces:  make(map[string]SpaceManifestEntry, len(keys)),
	}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		bEntry, inB := base.Spaces[k]
		lEntry, inL := local.Spaces[k]
		rEntry, inR := remote.Spaces[k]
		switch {
		case !inL && !inR:
			continue
		case inL && !inR:
			// Deleted remotely and untouched locally -> honor deletion;
			// modified or newly added locally -> keep local.
			if inB && entryEqual(bEntry, lEntry) {
				continue
			}
			out.Spaces[k] = lEntry
		case !inL && inR:
			if inB && entryEqual(bEntry, rEntry) {
				continue
			}
			out.Spaces[k] = rEntry
		default:
			if entryEqual(lEntry, rEntry) || (inB && entryEqual(bEntry, rEntry)) {
				out.Spaces[k] = lEntry
			} else if inB && entryEqual(bEntry, lEntry) {
				out.Spaces[k] = rEntry
			} else if !inB {
				out.Spaces[k] = mergeUnrelatedSpaceManifestEntry(k, lEntry, rEntry)
			} else {
				out.Spaces[k] = mergeSpaceManifestEntry(bEntry, lEntry, rEntry)
			}
		}
	}

	encoded, err := EncodeSpacesManifest(out)
	if err != nil {
		return "", false
	}
	return string(encoded), true
}

func mergeUnrelatedSpaceManifestEntry(folder string, l, r SpaceManifestEntry) SpaceManifestEntry {
	out := r
	if (out.Name == "" || out.Name == folder) && l.Name != "" && l.Name != folder {
		out.Name = l.Name
	}
	if out.Icon == "" && out.Symbol == "" && (l.Icon != "" || l.Symbol != "") {
		out.Icon, out.Symbol = l.Icon, l.Symbol
	}
	if out.Color == "" && out.Theme == nil && (l.Color != "" || l.Theme != nil) {
		out.Color, out.Theme = l.Color, l.Theme
	}
	for _, p := range l.Pins {
		if !slices.Contains(out.Pins, p) {
			out.Pins = append(out.Pins, p)
		}
	}
	return out
}

func mergeSpaceManifestEntry(b, l, r SpaceManifestEntry) SpaceManifestEntry {
	out := l
	pickStr := func(bv, lv, rv string) string {
		if lv == bv && rv != bv {
			return rv
		}
		return lv
	}
	pickBool := func(bv, lv, rv bool) bool {
		if lv == bv && rv != bv {
			return rv
		}
		return lv
	}
	out.ID = pickStr(b.ID, l.ID, r.ID)
	out.Name = pickStr(b.Name, l.Name, r.Name)
	// Icon and Symbol form a mutually exclusive glyph choice.
	if l.Icon == b.Icon && l.Symbol == b.Symbol && (r.Icon != b.Icon || r.Symbol != b.Symbol) {
		out.Icon, out.Symbol = r.Icon, r.Symbol
	}
	// Color and Theme travel together.
	if l.Color == b.Color && jsonEqual(l.Theme, b.Theme) && (r.Color != b.Color || !jsonEqual(r.Theme, b.Theme)) {
		out.Color, out.Theme = r.Color, r.Theme
	}
	if jsonEqual(l.Pins, b.Pins) && !jsonEqual(r.Pins, b.Pins) {
		out.Pins = slices.Clone(r.Pins)
	}
	out.PinsCollapsed = pickBool(b.PinsCollapsed, l.PinsCollapsed, r.PinsCollapsed)
	if jsonEqual(l.Order, b.Order) && !jsonEqual(r.Order, b.Order) {
		out.Order = cloneOrderMap(r.Order)
	}
	if jsonEqual(l.Sort, b.Sort) && !jsonEqual(r.Sort, b.Sort) {
		out.Sort = maps.Clone(r.Sort)
	}
	if l.AttachmentsDir == b.AttachmentsDir && l.PerDocAssets == b.PerDocAssets &&
		l.DocSubdirAssets == b.DocSubdirAssets && l.AssetsDirName == b.AssetsDirName {
		out.AttachmentsDir = r.AttachmentsDir
		out.PerDocAssets = r.PerDocAssets
		out.DocSubdirAssets = r.DocSubdirAssets
		out.AssetsDirName = r.AssetsDirName
	}
	return out
}

func entryEqual(a, b SpaceManifestEntry) bool {
	return jsonEqual(a, b)
}

func jsonEqual(a, b any) bool {
	ab, err1 := json.Marshal(a)
	bb, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && bytes.Equal(ab, bb)
}

func cloneOrderMap(m map[string][]string) map[string][]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string][]string, len(m))
	for k, v := range m {
		out[k] = slices.Clone(v)
	}
	return out
}

func cleanSpaceFolderKey(raw string) string {
	s := strings.TrimSpace(strings.ReplaceAll(raw, `\`, "/"))
	s = strings.Trim(s, "/")
	if s == "" || s == "." || s == ".." || strings.Contains(s, "/") || strings.HasPrefix(s, ".") {
		return ""
	}
	return s
}

func normalizeSpaceManifestEntry(e SpaceManifestEntry, folder string) SpaceManifestEntry {
	e.ID = strings.TrimSpace(e.ID)
	e.Name = strings.TrimSpace(e.Name)
	if e.Name == "" {
		e.Name = folder
	}
	if e.Symbol != "" {
		e.Icon = ""
	}
	if len(e.Pins) == 0 {
		e.Pins = nil
	}
	if len(e.Order) == 0 {
		e.Order = nil
	}
	if len(e.Sort) == 0 {
		e.Sort = nil
	}
	return e
}

// spaceScopeOf splits a repository-relative path into its top-level Space folder
// prefix ("Personal/") and Space-internal path ("Tasks.db.md") when spaces
// contains that top-level folder. For legacy or single-root repositories where
// spaces is empty or has no match, prefix is "".
func spaceScopeOf(spaces map[string]bool, rel string) (prefix, subRel string) {
	if len(spaces) == 0 {
		return "", rel
	}
	first, rest, ok := strings.Cut(filepath.ToSlash(rel), "/")
	if !ok || first == "" || rest == "" || !spaces[first] {
		return "", rel
	}
	return first + "/", rest
}

// databaseScopeOf resolves a database file's Space folder prefix and
// Space-internal path. When .arcmd-spaces.json does not list the folder yet,
// it falls back to checking whether the database's Space-relative ManualOrder
// entries match the subfolder-stripped path rather than the repo-root path.
func databaseScopeOf(spaces map[string]bool, rel, rawText string) (prefix, subRel string) {
	if prefix, subRel = spaceScopeOf(spaces, rel); prefix != "" {
		return prefix, subRel
	}
	first, rest, ok := strings.Cut(filepath.ToSlash(rel), "/")
	if !ok || first == "" || rest == "" || rawText == "" {
		return "", rel
	}
	db, err := database.DecodeDatabaseMarkdown(rawText)
	if err != nil || db == nil {
		return "", rel
	}
	scopedDir := database.NewStore("", rest, db).ResolveSourceDir()
	unscopedDir := database.NewStore("", rel, db).ResolveSourceDir()
	for _, v := range db.Views {
		for _, entry := range v.ManualOrder {
			entry = strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(entry)), "/")
			if entry == "" {
				continue
			}
			if scopedDir != "" && strings.HasPrefix(entry, scopedDir+"/") && !strings.HasPrefix(entry, unscopedDir+"/") {
				return first + "/", rest
			}
			if db.Source.Type == database.SourceSpace && !strings.HasPrefix(entry, first+"/") {
				return first + "/", rest
			}
		}
	}
	return "", rel
}

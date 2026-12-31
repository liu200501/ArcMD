package prefs

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
)

// These actions join the original writing tools in the unified toolbar.
// Keep the original picker and phone editor restricted to their own catalog.
const (
	ToolbarFormat           = "format"
	ToolbarReadOnly         = "read-only"
	ToolbarComments         = "comments"
	ToolbarQA               = "qa"
	ToolbarGit              = "git"
	ToolbarHistory          = "history"
	ToolbarPageDisplay      = "page-display"
	ToolbarPageWidth        = "page-width"
	ToolbarPageZoom         = "page-zoom"
	ToolbarFocus            = "focus"
	ToolbarOutline          = "outline"
	ToolbarMindMap          = "mind-map"
	ToolbarAddSplit         = "add-split"
	ToolbarHeadingNumbering = "heading-numbering"
	ToolbarListNumbering    = "list-numbering"
)

// IsDocumentToolbarItem accepts stored actions and repeatable separators.
// Whether an action can run depends on the document and the window.
func IsDocumentToolbarItem(id string) bool {
	switch id {
	case ToolbarFormat, ToolbarReadOnly, ToolbarComments, ToolbarQA,
		ToolbarGit, ToolbarHistory, ToolbarPageDisplay, ToolbarPageWidth,
		ToolbarPageZoom, ToolbarFocus, ToolbarOutline, ToolbarMindMap,
		ToolbarAddSplit, ToolbarHeadingNumbering, ToolbarListNumbering:
		return true
	}
	return IsValidToolbarItem(id)
}

const documentToolbarVersion = 1

func (p *Prefs) checkToolbarVersion() error {
	if p.ToolbarVersion < 0 || p.ToolbarVersion > documentToolbarVersion {
		return fmt.Errorf("prefs: unsupported toolbar version %d", p.ToolbarVersion)
	}
	return nil
}

// DefaultDocumentToolbar returns a fresh layout so callers can reorder it.
func DefaultDocumentToolbar() []string {
	return []string{ToolbarFormat, ToolbarReadOnly, ToolbarGit, ToolbarComments, ToolbarQA}
}

// LoadWithDocumentToolbar upgrades desktop preferences. A non-nil result
// with an error is a usable layout whose save failed. A later Save can
// retry it. A nil result means the original preferences could not be read.
func (s Store) LoadWithDocumentToolbar() (*Prefs, error) {
	return s.load(true)
}

// Save the version even if migration leaves the list unchanged.
func (s Store) upgradeToolbar(p *Prefs, data []byte) (*Prefs, error) {
	next := *p
	next.ToolbarItems = migrateToolbarItems(p.ToolbarItems)
	next.ToolbarVersion = documentToolbarVersion
	if data == nil {
		return &next, s.Save(&next)
	}
	// An automatic upgrade must not rewrite unrelated settings or stage
	// credentials. A referenced credential may be temporarily unavailable.
	next.normalize()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	// Match the case-insensitive decoding of Prefs on the next load.
	for k := range fields {
		if strings.EqualFold(k, "toolbarItems") || strings.EqualFold(k, "toolbarVersion") {
			delete(fields, k)
		}
	}
	fields["toolbarItems"], _ = json.Marshal(next.ToolbarItems)
	fields["toolbarVersion"], _ = json.Marshal(next.ToolbarVersion)
	out, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return &next, err
	}
	return &next, fsutil.WriteFileAtomic(s.Path, append(out, '\n'), 0o600)
}

// SetDocumentToolbar applies an explicit choice, including an empty list.
func (p *Prefs) SetDocumentToolbar(items []string) bool {
	next := normalizeToolbarItems(items, IsDocumentToolbarItem)
	if p.ToolbarVersion == documentToolbarVersion && slices.Equal(p.ToolbarItems, next) {
		return false
	}
	p.ToolbarVersion = documentToolbarVersion
	p.ToolbarItems = next
	return true
}

func migrateToolbarItems(items []string) []string {
	items = normalizeToolbarItems(items, IsDocumentToolbarItem)
	defaults := DefaultDocumentToolbar()
	if !slices.ContainsFunc(items, func(id string) bool { return id != ToolbarSeparator }) {
		return defaults
	}
	// A trailing divider or an existing fixed button already separates
	// the writing tools from any remaining defaults.
	last := items[len(items)-1]
	missing := slices.DeleteFunc(slices.Clone(defaults), func(id string) bool {
		return slices.Contains(items, id)
	})
	if len(missing) > 0 && last != ToolbarSeparator && !slices.Contains(defaults, last) {
		items = append(items, ToolbarSeparator)
	}
	return append(items, missing...)
}

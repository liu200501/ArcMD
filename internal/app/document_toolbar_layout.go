package app

import (
	"slices"

	"github.com/Ciao1019/ArcMD/internal/prefs"
)

// Cloud is a status control, never a preference.
const toolbarCloud = "cloud"

type documentToolbarState struct {
	window, split, source, noComments                 bool
	locked, zoomed, gitConflict, cloudConflict, cloud bool
}

type toolbarLayout struct {
	inline, overflow []string
	dot, compactLock bool
}

func (s documentToolbarState) conflict(id string) bool {
	return id == prefs.ToolbarGit && s.gitConflict || id == toolbarCloud && s.cloudConflict
}

func (s documentToolbarState) priority(id string) int {
	switch {
	case id == prefs.ToolbarReadOnly && s.locked, id == prefs.ToolbarPageWidth && s.window:
		return 0
	case s.conflict(id):
		return 1
	default:
		return 2
	}
}

func (s documentToolbarState) supports(id string) bool {
	switch id {
	case prefs.ToolbarHistory, prefs.ToolbarFocus, prefs.ToolbarAddSplit:
		return !s.window
	case prefs.ToolbarHeadingNumbering, prefs.ToolbarListNumbering:
		return !s.source
	case prefs.ToolbarPageDisplay, prefs.ToolbarOutline, prefs.ToolbarMindMap, prefs.ToolbarFormat, prefs.ToolbarReadOnly, prefs.ToolbarPageWidth, prefs.ToolbarPageZoom:
		return !s.source
	case prefs.ToolbarGit, prefs.ToolbarQA, prefs.ToolbarComments:
		return !s.window && !s.split && (id != prefs.ToolbarComments || !s.noComments)
	}
	return prefs.IsValidToolbarItem(id)
}

// The preferences already contain unique actions. Prepend only missing
// controls, independently of the order in which their states changed.
func (s documentToolbarState) actions(items []string) []string {
	ids := make([]string, 0, len(items)+4)
	add := func(id string, needed bool) {
		if needed && s.supports(id) && !slices.Contains(items, id) {
			ids = append(ids, id)
		}
	}
	add(prefs.ToolbarPageWidth, s.window)
	add(prefs.ToolbarPageZoom, s.zoomed)
	add(prefs.ToolbarReadOnly, s.locked)
	add(prefs.ToolbarGit, s.gitConflict)
	if !s.window && !s.split && (s.cloud || s.cloudConflict) {
		ids = append(ids, toolbarCloud)
	}
	for _, id := range items {
		if s.supports(id) {
			ids = append(ids, id)
		}
	}
	return ids
}

const (
	toolbarZoomWidth = 56
	toolbarLockWidth = 78
)

// Compute each group's separators after partitioning. A divider belongs
// only between two actions on the same surface.
func toolbarGroup(ids []string, visible map[string]bool, inline bool) []string {
	var group []string
	divider := false
	for _, id := range ids {
		if id == prefs.ToolbarSeparator {
			divider = len(group) > 0
			continue
		}
		if visible[id] != inline {
			continue
		}
		if divider {
			group = append(group, prefs.ToolbarSeparator)
			divider = false
		}
		group = append(group, id)
	}
	return group
}

// available excludes navigation, the address, caption controls and More.
// Reserve overflow only when necessary. Priority decides what fits, never
// the relative order in which the surviving buttons appear.
func layoutDocumentToolbar(items []string, state documentToolbarState, available float32) toolbarLayout {
	ids := state.actions(items)
	temporaryLock := state.locked && state.supports(prefs.ToolbarReadOnly) && !slices.Contains(items, prefs.ToolbarReadOnly)
	width := func(id string, compact bool) float32 {
		switch {
		case id == prefs.ToolbarPageZoom && state.zoomed:
			return toolbarZoomWidth
		case id == prefs.ToolbarReadOnly && temporaryLock && !compact:
			return toolbarLockWidth
		}
		return toolbarItemWidth(id)
	}
	all := toolbarGroup(ids, nil, false)
	var total float32
	for i, id := range all {
		if i > 0 {
			total += toolbarGap
		}
		total += width(id, false)
	}
	compact := temporaryLock && total > available
	if compact {
		total -= toolbarLockWidth - toolbarButtonWidth
	}
	if total <= available {
		return toolbarLayout{inline: all, compactLock: compact}
	}
	visible := make(map[string]bool, len(all))
	represented := make([]bool, len(all))
	used := float32(toolbarButtonWidth)
	for priority := 0; priority <= 2; priority++ {
		group := 0
		for _, id := range all {
			if id == prefs.ToolbarSeparator {
				group++
				continue
			}
			if state.priority(id) != priority {
				continue
			}
			cost := width(id, compact) + toolbarGap
			if !represented[group] && len(visible) > 0 {
				cost += toolbarSeparatorWidth + toolbarGap
			}
			if used+cost > available {
				// Another conflict may fit without an extra divider.
				if priority < 2 {
					continue
				}
				break
			}
			visible[id] = true
			represented[group] = true
			used += cost
		}
	}
	result := toolbarLayout{inline: toolbarGroup(all, visible, true), overflow: toolbarGroup(all, visible, false), compactLock: compact}
	result.dot = slices.ContainsFunc(result.overflow, state.conflict)
	return result
}

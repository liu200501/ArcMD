package app

import (
	"slices"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/prefs"
)

func TestDocumentToolbarContextAndWindowCapabilities(t *testing.T) {
	const (
		zoom   = prefs.ToolbarPageZoom
		lock   = prefs.ToolbarReadOnly
		git    = prefs.ToolbarGit
		width  = prefs.ToolbarPageWidth
		format = prefs.ToolbarFormat
	)
	all := documentToolbarState{locked: true, zoomed: true, gitConflict: true, cloud: true, cloudConflict: true}
	for _, tc := range []struct {
		name  string
		items []string
		state documentToolbarState
		want  []string
	}{
		{"cleared", nil, documentToolbarState{}, nil},
		{"temporary", []string{format, "comments"}, all, []string{zoom, lock, git, toolbarCloud, format, "comments"}},
		{"pinned", []string{git, format, lock, zoom}, all, []string{toolbarCloud, git, format, lock, zoom}},
		{"partial", []string{format, git, zoom}, all, []string{lock, toolbarCloud, format, git, zoom}},
		{"cloud alone", nil, documentToolbarState{cloud: true}, []string{toolbarCloud}},
		{"unresolved cloud", nil, documentToolbarState{cloudConflict: true}, []string{toolbarCloud}},
		{"no comments", prefs.DefaultDocumentToolbar(), documentToolbarState{noComments: true}, []string{format, lock, git, "qa"}},
		{"source", []string{format, lock, zoom, width, "source"}, documentToolbarState{source: true, locked: true, zoomed: true}, []string{"source"}},
		{"window cleared", nil, documentToolbarState{window: true}, []string{width}},
		{"window fallback", prefs.DefaultDocumentToolbar(), documentToolbarState{window: true, cloud: true, gitConflict: true}, []string{width, format, lock}},
		{"window pinned", []string{format, width, lock}, documentToolbarState{window: true}, []string{format, width, lock}},
		{"window source", []string{width, "source"}, documentToolbarState{window: true, source: true}, []string{"source"}},
		{"split", prefs.DefaultDocumentToolbar(), documentToolbarState{split: true, gitConflict: true, cloudConflict: true}, []string{format, lock}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := slices.Clone(tc.items)
			got := layoutDocumentToolbar(tc.items, tc.state, 1200)
			if !slices.Equal(got.inline, tc.want) || len(got.overflow) != 0 || got.dot {
				t.Errorf("wide layout = %+v, want only %v inline", got, tc.want)
			}
			if !slices.Equal(tc.items, before) {
				t.Errorf("layout changed saved items from %v to %v", before, tc.items)
			}
		})
	}
}

func TestDocumentToolbarWidthBoundaries(t *testing.T) {
	const sep = prefs.ToolbarSeparator
	grouped := []string{sep, "table", sep, sep, "link", sep}
	for _, tc := range []struct {
		name             string
		items            []string
		state            documentToolbarState
		width            float32
		inline, overflow []string
		compact          bool
	}{
		{"only separators", []string{sep, sep}, documentToolbarState{}, 30, nil, nil, false},
		{"exact group", grouped, documentToolbarState{}, 78, []string{"table", sep, "link"}, nil, false},
		{"split group", grouped, documentToolbarState{}, 77, []string{"table"}, []string{"link"}, false},
		{"menu group", grouped, documentToolbarState{}, 61, nil, []string{"table", sep, "link"}, false},
		{"exact actions", []string{"table", "link", "bold"}, documentToolbarState{}, 94, []string{"table", "link", "bold"}, nil, false},
		{"reserve menu", []string{"table", "link", "bold"}, documentToolbarState{}, 93, []string{"table"}, []string{"link", "bold"}, false},
		{"source unlock lives elsewhere", []string{"source", "table", "bold"}, documentToolbarState{source: true, locked: true}, 62, []string{"source"}, []string{"table", "bold"}, false},
		{"full lock", []string{"bold"}, documentToolbarState{locked: true}, 110, []string{prefs.ToolbarReadOnly, "bold"}, nil, false},
		{"compact lock", []string{"bold"}, documentToolbarState{locked: true}, 62, []string{prefs.ToolbarReadOnly, "bold"}, nil, true},
		{"exact zoom", []string{"bold"}, documentToolbarState{zoomed: true}, 88, []string{prefs.ToolbarPageZoom, "bold"}, nil, false},
		{"pinned zoom", []string{"bold", prefs.ToolbarPageZoom}, documentToolbarState{zoomed: true}, 87, []string{"bold"}, []string{prefs.ToolbarPageZoom}, false},
		{"window width first", []string{"bold", "table", prefs.ToolbarPageWidth}, documentToolbarState{window: true}, 62, []string{prefs.ToolbarPageWidth}, []string{"bold", "table"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := layoutDocumentToolbar(tc.items, tc.state, tc.width)
			if !slices.Equal(got.inline, tc.inline) || !slices.Equal(got.overflow, tc.overflow) || got.dot || got.compactLock != tc.compact {
				t.Fatalf("at %g DIP got %+v, want inline %v, overflow %v, compact lock %v, no dot", tc.width, got, tc.inline, tc.overflow, tc.compact)
			}
		})
	}
}

func TestDocumentToolbarConflictPriorityAndRecovery(t *testing.T) {
	const lock, git = prefs.ToolbarReadOnly, prefs.ToolbarGit
	items := []string{"table", "link", git, lock, "bold"}
	before := slices.Clone(items)
	state := documentToolbarState{locked: true, gitConflict: true, cloudConflict: true}
	// Reserve the overflow button and unlock action before either conflict.
	// Keeping the same saved layout must restore its original order on resize.
	for _, width := range []float32{126, 94, 62, 94, 126} {
		got := layoutDocumentToolbar(items, state, width)
		hidden := 0
		for _, id := range []string{git, toolbarCloud} {
			if slices.Contains(got.overflow, id) {
				hidden++
			}
		}
		if !slices.Contains(got.inline, lock) || hidden != int((126-width)/32) || got.dot != (hidden > 0) {
			t.Fatalf("wrong unlock or hidden conflict state at %g DIP: %+v", width, got)
		}
		// Priority decides which buttons stay, never their order within a row.
		var inline, overflow []string
		for _, id := range []string{toolbarCloud, "table", "link", git, lock, "bold"} {
			if slices.Contains(got.inline, id) {
				inline = append(inline, id)
			} else {
				overflow = append(overflow, id)
			}
		}
		if !slices.Equal(got.inline, inline) || !slices.Equal(got.overflow, overflow) {
			t.Fatalf("lost, reordered or duplicated items at %g DIP: %+v", width, got)
		}
	}
	for _, s := range []documentToolbarState{
		{locked: true, gitConflict: true},
		{locked: true, cloudConflict: true},
		{locked: true, cloud: true, zoomed: true},
	} {
		got := layoutDocumentToolbar(items, s, 62)
		if got.dot != (s.gitConflict || s.cloudConflict) {
			t.Errorf("wrong dot after resolving conflicts: state %+v, layout %+v", s, got)
		}
	}
	wide := layoutDocumentToolbar(items, documentToolbarState{}, 1200)
	if !slices.Equal(wide.inline, before) || len(wide.overflow) > 0 || wide.dot || !slices.Equal(items, before) {
		t.Fatalf("did not restore saved order %v: %+v, saved %v", before, wide, items)
	}
}

func TestDocumentToolbarConflictAcrossGroups(t *testing.T) {
	items := []string{"table", prefs.ToolbarSeparator, prefs.ToolbarGit, prefs.ToolbarReadOnly, "bold"}
	state := documentToolbarState{locked: true, gitConflict: true, cloudConflict: true}
	got := layoutDocumentToolbar(items, state, 94)
	if !slices.Equal(got.inline, []string{prefs.ToolbarGit, prefs.ToolbarReadOnly}) || !got.dot {
		t.Fatalf("expected the conflict in the lock's group to fit: %+v", got)
	}
}

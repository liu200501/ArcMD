package app

import (
	"testing"

	"github.com/Ciao1019/ArcMD/internal/uitest"
)

// The sidebar's document menu opens a document as a tab without replacing the
// documents already open in the strip.
func TestOpenDocumentInNewTabFromMenu(t *testing.T) {
	a, tt := switchApp(t)
	a.state.Favorites = nil
	settle(tt)

	if err := tt.RightClick("Ideas"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("在新标签页打开") {
		t.Fatalf("sidebar menu has no new-tab item: %q", uitest.Menu(tt))
	}
	if err := uitest.ChooseMenuItem(tt, "在新标签页打开"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.doc == nil || a.doc.rel != "Journal/Ideas.md" {
		t.Fatalf("after opening in a new tab, shown document = %+v", a.doc)
	}
}

// Pinning a tab is the strip's own state: it neither pins the Space document
// (which moves its sidebar row) nor takes the row out of the list.
func TestTabPinDoesNotMoveSidebarRow(t *testing.T) {
	a, tt := switchApp(t)
	a.state.Favorites = nil
	a.prefs.TopBarMode = "tabs"
	a.prefs.TabsPinnable = true
	settle(tt)

	sp := a.state.ActiveSpace()
	const rel = "Journal/Ideas.md"
	a.openAnywhere(sp.ID, rel)
	settle(tt)

	a.toggleTabPin(sp, rel)
	settle(tt)

	if sp.IsPinned(rel) {
		t.Fatal("pinning a tab pinned the Space document too")
	}
	if !hasRow(a, rel) {
		t.Fatal("pinning a tab moved the document out of the sidebar")
	}
	pinned := false
	for _, e := range a.tabEntries() {
		if e.rel == rel {
			pinned = e.pinned
		}
	}
	if !pinned {
		t.Fatal("the tab is not marked pinned")
	}
}

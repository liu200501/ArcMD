package app

import (
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/vault"
)

// The toolbar keeps a reachable right-panel button in both address and tab
// strip modes, so the panel can always be opened and hidden from it.
func TestToolbarRightbarButtonVisibleAndToggles(t *testing.T) {
	for _, mode := range []string{"", "tabs"} {
		a, tt := newTestApp(t)
		settle(tt)
		a.prefs.TopBarMode = mode
		settle(tt)

		el, ok := tt.AccessNamed("右侧栏")
		if !ok {
			t.Fatalf("mode %q: toolbar right-panel button missing; texts=%q", mode, tt.Texts())
		}
		if el.Bounds.W < 10 || el.Bounds.H < 10 {
			t.Fatalf("mode %q: right-panel button too small: %+v", mode, el.Bounds)
		}
		before := a.rightbar.open
		if err := tt.Click("右侧栏"); err != nil {
			t.Fatalf("mode %q: click right-panel button: %v", mode, err)
		}
		settle(tt)
		if a.rightbar.open == before {
			t.Fatalf("mode %q: toolbar button did not toggle the panel", mode)
		}
	}
}

// The right-side panel opens on search, switches tabs, and closes, and its
// tabs are reachable from the command bar.
func TestRightbarOpensTabsAndCloses(t *testing.T) {
	a, tt := newTestApp(t)
	settle(tt)

	if a.rightbar.open {
		t.Fatal("the right panel should start closed")
	}
	a.toggleRightbar()
	settle(tt)
	if !a.rightbar.open || a.rightbar.tab != "search" {
		t.Fatalf("open=%v tab=%q; want open on search", a.rightbar.open, a.rightbar.tab)
	}
	if !tt.HasText("搜索") || !tt.HasText("大纲") || !tt.HasText("反向链接") {
		t.Fatalf("the panel's tabs are not shown: %q", tt.Texts())
	}

	a.openRightbarTab("outline")
	settle(tt)
	if a.rightbar.tab != "outline" {
		t.Fatalf("tab = %q, want outline", a.rightbar.tab)
	}

	a.openRightbarTab("backlinks")
	settle(tt)
	if a.rightbar.tab != "backlinks" {
		t.Fatalf("tab = %q, want backlinks", a.rightbar.tab)
	}

	if err := tt.Click("关闭侧栏"); err != nil {
		t.Fatalf("close button: %v", err)
	}
	settle(tt)
	if a.rightbar.open {
		t.Fatal("the close button did not close the panel")
	}
}

// A search in the right panel finds the open document's text.
func TestRightbarSearchFindsText(t *testing.T) {
	a, tt := newTestApp(t)
	settle(tt)
	if a.doc == nil {
		t.Skip("no document open")
	}
	a.doc.ed.ReplaceText(nil, "独特关键词 Zebra")
	settle(tt)

	a.openRightbarTab("search")
	a.rightbar.query = "Zebra"
	a.rightbar.resultsKey = ""
	settle(tt)
	hits := a.rightbarResults()
	if len(hits) == 0 {
		t.Fatalf("no hits for Zebra; texts=%q", tt.Texts())
	}
	// The matching line comes from the document text around the hit.
	ctx := a.resultContext(hits[0].Space, hits[0].Path, "Zebra")
	found := false
	for _, line := range ctx {
		if strings.Contains(line.text, "Zebra") {
			found = true
		}
	}
	if !found {
		t.Fatalf("context lines do not include Zebra: %+v", ctx)
	}
}

// Searching in a folder limits results to that folder's subtree.
func TestRightbarSearchInFolder(t *testing.T) {
	a, tt := newTestApp(t)
	settle(tt)
	sp := a.state.ActiveSpace()
	if sp == nil {
		t.Skip("no active space")
	}
	write := func(rel, text string) {
		doc := editor.ImportMarkdown(text)
		enc, err := doc.Encode()
		if err != nil {
			t.Fatal(err)
		}
		if err := vault.Write(root(a), rel, enc); err != nil {
			t.Fatal(err)
		}
	}
	write("A/one.md", "# One\n\nNeedle here\n")
	write("B/two.md", "# Two\n\nNeedle there\n")
	a.refreshTree()
	a.refreshSearch()
	settle(tt)

	a.searchInFolder(sp, "A")
	a.rightbar.query = "Needle"
	a.rightbar.resultsKey = ""
	settle(tt)

	hits := a.rightbarResults()
	if len(hits) != 1 {
		t.Fatalf("folder A search returned %d hits; want 1", len(hits))
	}
	if hits[0].Path != "A/one.md" {
		t.Fatalf("hit = %q; want A/one.md", hits[0].Path)
	}
	if !tt.HasText("正在搜索「A」") {
		t.Fatalf("folder scope banner missing: %q", tt.Texts())
	}
}

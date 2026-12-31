package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/egoist/mygo/ui"
)

func TestToolbarDisplayControls(t *testing.T) {
	for _, overflow := range []bool{false, true} {
		a, tt := titleBarTestApp(t, "folded-classic", 1200, ui.TitleBar{Height: 46, Left: 78})
		tt.Resize(1200, 780)
		a.setToolbarItems([]string{"page-display", "page-width", "heading-numbering", "list-numbering"})
		d := a.doc
		if overflow {
			tt.Resize(670, 780)
			a.setToolbarItems(append(slices.Clone(legacyWritingLayout), "bold", "italic", "page-display"))
		}
		settle(tt)
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			settle(tt)
		}
		if overflow {
			click("更多快捷工具")
		}
		click("页面显示")
		click("较宽")
		click("放大页面")
		click("放大页面")
		if a.pageZoomFor(d) != 1.2 || a.prefs.Page != "wide" || !tt.HasText("120%") {
			t.Fatalf("display did not update for overflow=%v, width %s zoom %v", overflow, a.prefs.Page, a.pageZoomFor(d))
		}
		if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
			name := "toolbar-display.png"
			if overflow {
				name = "toolbar-display-overflow.png"
			}
			savePNG(t, filepath.Join(dir, name), tt)
		}
		click("全宽")
		click("重置为 100%")
		tt.Key(0, ui.KeyEscape)
		settle(tt)
		if overflow {
			if !tt.HasText("自定义工具栏…") || tt.HasText("更多外观设置…") {
				t.Fatal("Escape did not return to overflow")
			}
			tt.Key(0, ui.KeyEscape)
			settle(tt)
		}
		if d.displayMenu != nil || a.pageZoomFor(d) != 1 || !a.prefs.FullWidth() {
			t.Fatal("display did not reset and dismiss")
		}
		a.toggleFullWidth()
		if a.prefs.Page != "wide" {
			t.Fatal("lost previous width")
		}
	}
}

func TestToolbarNumberingAndReadingActions(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1400, 840)
	items := []string{"heading-numbering", "list-numbering", "outline", "mind-map", "history", "focus", "add-split"}
	a.setToolbarItems(items)
	settle(tt)
	d := a.doc
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settle(tt)
	}
	click("标题编号")
	click("多级列表编号")
	if !d.ed.Doc.HeadingNumbering || !d.ed.Doc.ListNumbering {
		t.Fatal("missing numbering")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	settle(tt)
	if !d.ed.Doc.HeadingNumbering || d.ed.Doc.ListNumbering || !slices.Equal(items, a.activeToolbarItems()) {
		t.Fatal("undo changed the wrong state")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	settle(tt)
	if !d.ed.Doc.ListNumbering {
		t.Fatal("redo did not restore numbering")
	}
	a.setDocumentReadOnly(d, true)
	settle(tt)
	for _, id := range items {
		write := id == prefs.ToolbarHeadingNumbering || id == prefs.ToolbarListNumbering
		if a.writingToolDisabled(d, id) != write {
			t.Fatalf("incorrect permission %s", id)
		}
		if write {
			a.runToolbarItem(d, id)
		}
	}
	if !d.ed.Doc.HeadingNumbering || !d.ed.Doc.ListNumbering {
		t.Fatal("changed read-only metadata")
	}
	click("思维导图")
	if d.mindMap == nil {
		t.Fatal("missing map")
	}
	click("思维导图")
	click("专注模式")
	if !a.focus {
		t.Fatal("focus mode did not open")
	}
	a.toggleFocus()
	settle(tt)
	click("添加分屏")
	if !a.splitViewActive() {
		t.Fatal("no split")
	}
}

package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/egoist/mygo/ui"
)

func clickToolbarPicker(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatalf("click %q: %v", name, err)
	}
	settle(tt)
}

func checkToolbarPickerOrder(t *testing.T, a *App, want ...string) {
	t.Helper()
	if got := a.activeToolbarItems(); !slices.Equal(got, want) {
		t.Fatalf("live order = %v, want %v", got, want)
	}
	if a.toolbarModal.open {
		want = a.prefs.ToolbarItems
	}
	saved, err := a.prefStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	if saved.ToolbarVersion != 1 || !slices.Equal(saved.ToolbarItems, want) {
		t.Fatalf("saved version %d, order %v, want version 1 and %v", saved.ToolbarVersion, saved.ToolbarItems, want)
	}
}

func TestCustomToolbarPickerCrossCategoryDragAndReopen(t *testing.T) {
	a, tt := newTestApp(t)
	focusDocument(a, tt)
	ed := a.doc.ed
	ed.SetSelection(1, 3)
	revision := ed.Revision()
	a.openCustomToolbar()
	settle(tt)
	if !tt.HasText("文档工具") {
		t.Fatal("first open should show document tools")
	}
	click := func(name string) { t.Helper(); clickToolbarPicker(t, tt, name) }
	click("清空")
	checkToolbarPickerOrder(t, a)
	dragToolbarTool(t, tt, "版本历史", "暂未添加工具", .5)
	checkToolbarPickerOrder(t, a, "history")
	preview := toolbarToolBox(t, tt, "版本历史（工具栏预览）")
	done := toolbarToolBox(t, tt, "完成")
	switchTo := func(category, heading string) {
		t.Helper()
		click(category)
		if !tt.HasText(heading) || toolbarToolBox(t, tt, "完成") != done || toolbarToolBox(t, tt, "版本历史（工具栏预览）") != preview {
			t.Fatalf("switch to %q lost %q or moved the preview or footer", category, heading)
		}
	}
	switchTo("视图", "外观与页面")
	click("页面显示")
	checkToolbarPickerOrder(t, a, "history", "page-display")
	switchTo("插入", "常用内容")
	dragToolbarTool(t, tt, "表格", "页面显示（工具栏预览）", .2)
	checkToolbarPickerOrder(t, a, "history", "table", "page-display")
	switchTo("排版", "文字格式")
	dragToolbarTool(t, tt, "粗体", "表格（工具栏预览）", .8)
	checkToolbarPickerOrder(t, a, "history", "table", "bold", "page-display")
	// Drop into a different category from the one that supplied the tool.
	dragToolbarTool(t, tt, "表格（工具栏预览）", "斜体", .5)
	checkToolbarPickerOrder(t, a, "history", "bold", "page-display")
	click("粗体")
	checkToolbarPickerOrder(t, a, "history", "page-display")
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.toolbarModal.open || ed.Revision() != revision || ed.Anchor != 1 || ed.Caret != 3 {
		t.Fatalf("after Escape: open=%v, selection=%d:%d, revision=%d", a.toolbarModal.open, ed.Anchor, ed.Caret, ed.Revision())
	}
	a.openCustomToolbar()
	settle(tt)
	if !tt.HasText("文字格式") || tt.HasText("文档工具") {
		t.Fatal("reopening the picker lost the last category")
	}
	checkToolbarPickerOrder(t, a, prefs.DefaultDocumentToolbar()...)
	click("完成")
	if a.toolbarModal.open {
		t.Fatal("Done did not close the picker")
	}
}

func TestCustomToolbarPickerAdjacentSeparatorsByKeyboard(t *testing.T) {
	a, tt := newTestApp(t)
	a.setToolbarItems([]string{"format"})
	a.openCustomToolbar()
	settle(tt)
	clickToolbarPicker(t, tt, "分隔符")
	clickToolbarPicker(t, tt, "分隔符")
	clickToolbarPicker(t, tt, "版本历史")
	checkToolbarPickerOrder(t, a, "format", "separator", "separator", "history")

	const first = "工具栏分隔符 1（工具栏预览）"
	const second = "工具栏分隔符 2（工具栏预览）"
	if err := tt.Focus(first); err != nil {
		t.Fatal(err)
	}
	// Adjacent separators serialize identically, but focus must move.
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if !tt.Focused(second) {
		t.Fatal("Right did not move focus across adjacent separators")
	}
	tt.Key(0, ui.KeyRight)
	settle(tt)
	checkToolbarPickerOrder(t, a, "format", "separator", "history", "separator")
	if !tt.Focused(second) {
		t.Fatal("focus did not follow the moved separator")
	}
	tt.Key(0, ui.KeyDelete)
	settle(tt)
	checkToolbarPickerOrder(t, a, "format", "separator", "history")
	if !tt.Focused("版本历史（工具栏预览）") {
		t.Fatal("deleting the last separator did not focus the preceding tool")
	}
}

func TestCustomToolbarPickerExistingLayoutAcrossRestart(t *testing.T) {
	a, tt := newTestApp(t)
	a.setPageWidth("wide")
	a.setToolbarItems(legacyWritingLayout)
	a.openCustomToolbar()
	settle(tt)
	checkRestart := func(want ...string) {
		t.Helper()
		clickToolbarPicker(t, tt, "完成")
		checkToolbarPickerOrder(t, a, want...)
		next, err := New(a.cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(next.closePlugins)
		if got := next.activeToolbarItems(); !slices.Equal(got, want) || next.prefs.Page != "wide" {
			t.Fatalf("on restart: toolbar %v, page %q, want %v and wide", got, next.prefs.Page, want)
		}
	}
	checkToolbarPickerOrder(t, a, legacyWritingLayout...)
	checkRestart("table", "code-block", "link", "image", "math", "callout", "separator", "format", "read-only", "git", "comments", "qa")
	a.openCustomToolbar()
	settle(tt)
	clickToolbarPicker(t, tt, "恢复默认")
	checkRestart("format", "read-only", "git", "comments", "qa")
	a.openCustomToolbar()
	settle(tt)
	clickToolbarPicker(t, tt, "清空")
	checkRestart()
}

func TestCustomToolbarDraftDismissal(t *testing.T) {
	a, tt := newTestApp(t)
	initial := []string{"format", "separator", "separator", "page-width"}
	a.setToolbarItems(initial)
	open := func() { a.openCustomToolbar(); settle(tt) }
	outside := func() { tt.ClickAt(ui.Point{X: 15, Y: 100}); settle(tt) }
	click := func(name string) { clickToolbarPicker(t, tt, name) }
	open()
	click("清空")
	a.setPageWidth("wide")
	for range 2 {
		outside()
		if !a.toolbarModal.open || len(a.activeToolbarItems()) != 0 {
			t.Fatal("outside press discarded a draft")
		}
	}
	saved, err := a.prefStore.Load()
	if err != nil || saved.Page != "wide" || !slices.Equal(saved.ToolbarItems, initial) || !slices.Equal(a.prefs.ToolbarItems, initial) {
		t.Fatalf("draft leaked to preferences: %v", err)
	}
	click("取消")
	if a.toolbarModal.open {
		t.Fatal("Cancel did not close")
	}
	checkToolbarPickerOrder(t, a, initial...)
	open()
	click("恢复默认")
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.toolbarModal.open {
		t.Fatal("Escape did not cancel")
	}
	checkToolbarPickerOrder(t, a, initial...)
	open()
	click("版本历史")
	click("版本历史")
	outside()
	if a.toolbarModal.open {
		t.Fatal("unchanged toolbar blocked dismissal")
	}
	checkToolbarPickerOrder(t, a, initial...)
	open()
	outside()
	if a.toolbarModal.open {
		t.Fatal("clean toolbar blocked dismissal")
	}
}

func TestCustomToolbarDraftSaveFailure(t *testing.T) {
	a, tt := newTestApp(t)
	initial := slices.Clone(a.activeToolbarItems())
	a.openCustomToolbar()
	settle(tt)
	clickToolbarPicker(t, tt, "清空")
	path := a.prefStore.Path
	a.prefStore.Path = filepath.Join(t.TempDir(), "blocked")
	if err := os.Mkdir(a.prefStore.Path, 0700); err != nil {
		t.Fatal(err)
	}
	clickToolbarPicker(t, tt, "完成")
	a.prefStore.Path = path
	if !a.toolbarModal.open || len(a.activeToolbarItems()) != 0 || !slices.Equal(a.prefs.ToolbarItems, initial) {
		t.Fatal("failed save lost draft or committed it")
	}
	clickToolbarPicker(t, tt, "完成")
	if a.toolbarModal.open {
		t.Fatal("retry did not close")
	}
	checkToolbarPickerOrder(t, a)
}

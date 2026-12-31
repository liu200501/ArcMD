package app

import (
	"testing"

	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/egoist/mygo/ui"
)

func runToolbarLinkCommand(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Frame()
	tt.Type(label)
	tt.Frame()
	if !tt.HasText(label) {
		t.Fatalf("missing command %q", label)
	}
	tt.Key(0, ui.KeyEnter)
	settle(tt)
}

func TestToolbarLinkPageWidth(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1800, 860)
	focusDocument(a, tt)
	ed := a.doc.ed
	ed.SetSelection(1, 3)
	settle(tt)
	rev, selection, standard := ed.Revision(), ed.SelectedText(), ed.BodyWidth()
	click := func(name string) { t.Helper(); clickToolbarPicker(t, tt, name) }
	esc := func() { tt.Key(0, ui.KeyEscape); settle(tt) }
	defaults := prefs.DefaultDocumentToolbar()
	click("更多")
	click("自定义工具栏…")
	click("视图")
	click("页面宽度")
	if !tt.Checked("页面宽度") || tt.Checked("页面显示") || tt.Checked("页面缩放") || a.prefs.Page != "" || ed.BodyWidth() != standard {
		t.Fatal("adding width changed the page or another control")
	}
	checkToolbarPickerOrder(t, a, append(defaults, prefs.ToolbarPageWidth)...)
	dragToolbarTool(t, tt, "页面宽度（工具栏预览）", "格式（工具栏预览）", .15)
	click("完成")
	reordered := append([]string{prefs.ToolbarPageWidth}, defaults...)
	checkToolbarPickerOrder(t, a, reordered...)
	width := toolbarToolBox(t, tt, "页面宽度")
	if width.X+width.W > toolbarToolBox(t, tt, "格式").X {
		t.Fatal("live toolbar did not follow the preview order")
	}

	runToolbarLinkCommand(t, tt, "页面宽度：较宽")
	if a.palette.open || a.prefs.Page != "wide" || ed.BodyWidth() <= standard {
		t.Fatalf("command left page %q, body width %v (standard %v)", a.prefs.Page, ed.BodyWidth(), standard)
	}
	checkToolbarPickerOrder(t, a, reordered...)
	click("页面宽度")
	if !tt.Checked("较宽") || tt.Checked("标准") {
		t.Fatal("toolbar selector missed the width command")
	}
	esc()
	click("更多")
	click("页面显示")
	if !tt.Checked("较宽") || tt.Checked("标准") {
		t.Fatal("Page Display missed the width command")
	}
	esc()
	click("自定义工具栏…")
	click("页面宽度")
	if tt.Checked("页面宽度") {
		t.Fatal("stale width check in the picker")
	}
	click("完成")
	checkToolbarPickerOrder(t, a, defaults...)
	if _, ok := tt.Find("页面宽度"); ok || a.prefs.Page != "wide" || ed.BodyWidth() <= standard {
		t.Fatal("removing the selector failed or reset the chosen width")
	}
	click("更多")
	click("页面显示")
	if !tt.Checked("较宽") {
		t.Fatal("removal reset width")
	}
	esc()
	esc()
	runToolbarLinkCommand(t, tt, "页面宽度：标准")
	if a.prefs.Page != "" || ed.BodyWidth() != standard || ed.Revision() != rev || ed.Anchor != 1 || ed.Caret != 3 || ed.SelectedText() != selection {
		t.Fatalf("after restoring standard width: page %q, width %v, revision %d, selection %d:%d", a.prefs.Page, ed.BodyWidth(), ed.Revision(), ed.Anchor, ed.Caret)
	}
	checkToolbarPickerOrder(t, a, defaults...)
}

func TestToolbarLinkPageZoom(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1500, 860)
	focusDocument(a, tt)
	ed := a.doc.ed
	ed.SetSelection(1, 3)
	rev := ed.Revision()
	click := func(name string) { t.Helper(); clickToolbarPicker(t, tt, name) }
	check := func(pinned bool, zoom float32) {
		t.Helper()
		items := prefs.DefaultDocumentToolbar()
		if pinned {
			items = append(items, prefs.ToolbarPageZoom)
		}
		checkToolbarPickerOrder(t, a, items...)
		want := 0
		if pinned || zoom != 1 {
			want = 1
		}
		count := 0
		for _, item := range tt.AccessAll() {
			if item.Name == "页面缩放" && item.Role == ui.RoleMenuButton {
				count++
			}
		}
		if count != want || a.pageZoom() != zoom || tt.HasText("125%") != (zoom == 1.25) {
			t.Fatalf("pinned=%v zoom=%v: got %d zoom buttons at %v", pinned, zoom, count, a.pageZoom())
		}
		if zoom != 1 {
			zoomX := toolbarToolBox(t, tt, "页面缩放").X
			if (zoomX > toolbarToolBox(t, tt, "格式").X) != pinned {
				t.Fatal("zoom was not in its pinned or temporary position")
			}
		}
	}
	addZoom := func(exit string) {
		t.Helper()
		click("更多")
		click("自定义工具栏…")
		click("视图")
		click("页面缩放")
		if !tt.Checked("页面缩放") || tt.Checked("页面显示") || tt.Checked("页面宽度") {
			t.Fatal("incorrect zoom selection")
		}
		if exit == "Esc" {
			tt.Key(0, ui.KeyEscape)
			settle(tt)
		} else {
			click(exit)
		}
	}
	a.setPageZoom(1.25)
	settle(tt)
	check(false, 1.25)
	addZoom("取消")
	check(false, 1.25)
	addZoom("Esc")
	check(false, 1.25)
	addZoom("完成")
	check(true, 1.25)
	runToolbarLinkCommand(t, tt, "重置页面缩放")
	check(true, 1)
	click("页面缩放")
	click("125%")
	check(true, 1.25)
	if err := tt.RightClick("页面缩放"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	click("从工具栏移除")
	check(false, 1.25)
	click("页面缩放")
	click("重置为 100%")
	check(false, 1)
	if ed.Revision() != rev || ed.Anchor != 1 || ed.Caret != 3 {
		t.Fatalf("zoom changed the document: revision %d, selection %d:%d", ed.Revision(), ed.Anchor, ed.Caret)
	}
}

func TestToolbarPinnedZoomDraftRemoval(t *testing.T) {
	a, tt := newTestApp(t)
	initial := append(prefs.DefaultDocumentToolbar(), prefs.ToolbarPageZoom)
	a.setToolbarItems(initial)
	a.setPageZoom(1.25)
	settle(tt)
	for _, exit := range []string{"Esc", "取消", "完成"} {
		a.openCustomToolbar()
		settle(tt)
		clickToolbarPicker(t, tt, "视图")
		clickToolbarPicker(t, tt, "页面缩放")
		checkToolbarPickerOrder(t, a, prefs.DefaultDocumentToolbar()...)
		if exit == "Esc" {
			tt.Key(0, ui.KeyEscape)
			settle(tt)
		} else {
			clickToolbarPicker(t, tt, exit)
		}
		count := 0
		for _, item := range tt.AccessAll() {
			if item.Role == ui.RoleMenuButton && item.Name == "页面缩放" {
				count++
			}
		}
		if a.toolbarModal.open || count != 1 {
			t.Fatalf("after %s: open=%v zoom controls=%d", exit, a.toolbarModal.open, count)
		}
		pinned := exit != "完成"
		want := initial
		if !pinned {
			want = prefs.DefaultDocumentToolbar()
		}
		checkToolbarPickerOrder(t, a, want...)
		if a.pageZoom() != 1.25 || (toolbarToolBox(t, tt, "页面缩放").X > toolbarToolBox(t, tt, "格式").X) != pinned {
			t.Fatal("zoom or position changed after", exit)
		}
	}
}

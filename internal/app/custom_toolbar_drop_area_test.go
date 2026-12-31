package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestToolbarDropAreaLifecycle(t *testing.T) {
	a, tt := newTestApp(t)
	a.setToolbarItems([]string{"format"})
	a.openCustomToolbar()
	settle(tt)
	first := toolbarToolBox(t, tt, "格式（工具栏预览）")
	start := toolbarToolBox(t, tt, "版本历史").Center()
	x, y := int(first.X+150), int(first.Center().Y)
	idle := tt.Image().RGBAAt(x, y)

	tt.Press(start, 0)
	start.X += 12
	tt.MoveTo(start)
	tt.Frame()
	active := tt.Image().RGBAAt(x, y)
	if active == idle {
		t.Fatal("drop area did not light up before entering the toolbar")
	}
	if os.Getenv("ARCMD_SNAPSHOT") != "" {
		savePNG(t, filepath.Join(snapshotDir(t, ""), "toolbar-drag-start.png"), tt)
	}
	outside := ui.Point{X: 10, Y: 10}
	tt.MoveTo(outside)
	tt.Frame()
	if tt.Image().RGBAAt(x, y) != active {
		t.Fatal("leaving the dialog cleared an ongoing drag")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Release(outside)
	tt.Frame()
	if !a.toolbarModal.open || tt.Image().RGBAAt(x, y) != idle {
		t.Fatal("Escape did not clear just the drag")
	}
	checkToolbarPickerOrder(t, a, "format")

	// Compare the same empty space before and after the divider enters
	// the strip. Only its hairline should change, even with a distant pointer.
	tt.Press(toolbarToolBox(t, tt, "分隔符").Center(), 0)
	tt.MoveTo(outside)
	tt.Frame()
	before := tt.Image()
	end := ui.Point{X: first.X + 220, Y: first.Center().Y}
	tt.MoveTo(end)
	tt.Frame()
	tt.Advance(listAnim.Duration)
	after := tt.Image()
	if os.Getenv("ARCMD_SNAPSHOT") != "" {
		savePNG(t, filepath.Join(snapshotDir(t, ""), "toolbar-divider-landing.png"), tt)
	}
	left := int(first.X + first.W + toolbarGap)
	center := left + toolbarSeparatorWidth/2
	changed := 0
	for column := left; column < int(end.X)+20; column++ {
		if before.RGBAAt(column, y) != after.RGBAAt(column, y) {
			if column < center-1 || column > center+1 {
				t.Fatalf("unexpected divider decoration at x=%d, want line near %d", column, center)
			}
			changed++
		}
	}
	if changed < 1 || changed > 2 {
		t.Fatalf("divider occupied %d pixels, want one thin line", changed)
	}
	tt.Release(end)
	tt.Frame()
	if tt.Image().RGBAAt(x, y) != idle {
		t.Fatal("release left the drop area highlighted")
	}
	checkToolbarPickerOrder(t, a, "format", "separator")
}

func TestToolbarDropOnlyOnPreviewRow(t *testing.T) {
	a, tt := newTestApp(t)
	items := []string{"table", "link", "image"}
	a.setToolbarItems(items)
	a.openCustomToolbar()
	settle(tt)
	clickToolbarPicker(t, tt, "插入")
	center := func(label string) ui.Point { return toolbarToolBox(t, tt, label).Center() }
	title := center("当前工具栏")
	clear, divider := center("清空"), center("分隔符")
	first := toolbarToolBox(t, tt, "表格（工具栏预览）")
	inside := ui.Point{X: first.X + 3, Y: first.Center().Y}
	// The text element grows across the header; use the actual text position.
	title.X = first.X + 22
	invalid := []ui.Point{title, {X: (title.X + divider.X) / 2, Y: title.Y}, divider, clear, {X: title.X, Y: title.Y - 22}}
	for _, source := range []string{"代码块", "图片（工具栏预览）", "分隔符"} {
		for i, end := range invalid {
			start := center(source)
			tt.Press(start, 0)
			if source != "代码块" || i == 3 {
				tt.MoveTo(inside)
				tt.Frame()
				tt.Advance(listAnim.Duration)
				if center("表格（工具栏预览）").X <= first.Center().X {
					t.Fatalf("%s did not open an insertion slot", source)
				}
			}
			tt.MoveTo(end)
			tt.Frame()
			tt.Advance(listAnim.Duration)
			if got := center("表格（工具栏预览）"); got != first.Center() {
				t.Fatalf("%s left an insertion slot at %v: %v", source, end, got)
			}
			tt.Release(end)
			settle(tt)
			if a.toolbarChanged() {
				t.Fatalf("%s changed draft at %v: %v", source, end, a.activeToolbarItems())
			}
			checkToolbarPickerOrder(t, a, items...)
		}
	}
	dragToolbarTool(t, tt, "代码块", "表格（工具栏预览）", .1)
	checkToolbarPickerOrder(t, a, "code-block", "table", "link", "image")
	clickToolbarPicker(t, tt, "清空")
	checkToolbarPickerOrder(t, a)
	tt.Press(center("分隔符"), 0)
	tt.MoveTo(inside)
	tt.Frame()
	tt.Release(inside)
	settle(tt)
	checkToolbarPickerOrder(t, a, "separator")
	clickToolbarPicker(t, tt, "分隔符")
	checkToolbarPickerOrder(t, a, "separator", "separator")
}

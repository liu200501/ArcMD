package app

import (
	"image/color"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/egoist/mygo/ui"
)

// A hover preview is an image, never a second set of focusable buttons.
func checkToolbarGhosts(t *testing.T, tt *ui.Tester, want ...string) {
	t.Helper()
	const suffix = "（工具栏预览）"
	var got []string
	for _, item := range tt.AccessAll() {
		if item.Role == ui.RoleImage && strings.HasSuffix(item.Name, suffix) && !strings.Contains(item.Name, "分隔符") {
			got = append(got, strings.TrimSuffix(item.Name, suffix))
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("hover preview = %q, want %q", got, want)
	}
}

func hoverToolbarUntil(t *testing.T, tt *ui.Tester, name string, delay time.Duration, want ...string) {
	t.Helper()
	// MoveTo and Advance each paint one frame. Stop one millisecond short
	// of the deadline, then paint the first frame that can show the result.
	start := tt.Now()
	tt.MoveTo(toolbarToolBox(t, tt, name).Center())
	frame := tt.Now().Sub(start)
	tt.Advance(delay - 2*frame - time.Millisecond)
	checkToolbarGhosts(t, tt)
	tt.Advance(time.Millisecond)
	checkToolbarGhosts(t, tt, want...)
}

func TestCustomToolbarCPlusDefaultHover(t *testing.T) {
	a, tt := newTestApp(t)
	// Existing writing tools and custom groups must survive preview and cancel.
	initial := []string{"table", "code-block", "link", "image", "math", "callout", "separator", "separator", "page-width", "page-zoom"}
	a.setToolbarItems(initial)
	a.openCustomToolbar()
	settle(tt)
	click := func(name string) { t.Helper(); clickToolbarPicker(t, tt, name) }
	click("插入")
	click("分隔线")
	draft := append(slices.Clone(initial), "rule")
	const reset = "恢复默认"
	const delay = 500 * time.Millisecond
	standard := []string{"格式", "只读模式", "版本控制", "批注", "AI 问答"}
	checkDraft := func() {
		t.Helper()
		checkToolbarPickerOrder(t, a, draft...)
		if !tt.Checked("分隔线") || !tt.Checked("表格") || !slices.Equal(a.prefs.ToolbarItems, initial) {
			t.Fatal("hover changed a check mark or saved the draft")
		}
	}
	// A brief stop on another tool cancels the first timer. Moving back
	// starts a new full delay and must also cancel the single-tool preview.
	tt.MoveTo(toolbarToolBox(t, tt, reset).Center())
	tt.Advance(300 * time.Millisecond)
	tt.MoveTo(toolbarToolBox(t, tt, "分栏").Center())
	tt.Advance(100 * time.Millisecond)
	hoverToolbarUntil(t, tt, reset, delay, standard...)
	checkDraft()
	tt.MoveTo(toolbarToolBox(t, tt, "取消").Center())
	checkToolbarGhosts(t, tt)
	checkDraft()
	toolbarToolBox(t, tt, "分隔线（工具栏预览）")

	hoverToolbarUntil(t, tt, reset, delay, standard...)
	click(reset)
	checkToolbarGhosts(t, tt)
	checkToolbarPickerOrder(t, a, prefs.DefaultDocumentToolbar()...)
	if tt.Checked("表格") || !slices.Equal(a.prefs.ToolbarItems, initial) {
		t.Fatal("reset did not update only the draft")
	}
	click(reset)
	checkToolbarPickerOrder(t, a, prefs.DefaultDocumentToolbar()...)
	click("取消")
	checkToolbarPickerOrder(t, a, initial...)
}

func TestCustomToolbarCPlusSingleHover(t *testing.T) {
	a, tt := newTestApp(t)
	a.openCustomToolbar()
	settle(tt)
	clickToolbarPicker(t, tt, "插入")
	clickToolbarPicker(t, tt, "清空")
	if !tt.HasText("暂未添加工具") {
		t.Fatal("missing empty toolbar hint")
	}
	const delay = 220 * time.Millisecond
	hoverToolbarUntil(t, tt, "表格", delay, "表格")
	hoverToolbarUntil(t, tt, "链接", delay, "链接")
	if tt.Checked("链接") || tt.HasText("暂未添加工具") {
		t.Fatal("hover selected a tool or overlapped the empty hint")
	}
	checkToolbarPickerOrder(t, a)
	clickToolbarPicker(t, tt, "链接")
	checkToolbarGhosts(t, tt)
	checkToolbarPickerOrder(t, a, "link")
	hoverToolbarUntil(t, tt, "表格", delay, "表格")
	link := toolbarToolBox(t, tt, "链接（工具栏预览）")
	ghost := toolbarToolBox(t, tt, "表格（工具栏预览）")
	if ghost.X < link.X+link.W || ghost.Y != link.Y {
		t.Fatalf("single preview not appended to the row: %v after %v", ghost, link)
	}
	tt.MoveTo(toolbarToolBox(t, tt, "链接").Center())
	tt.Advance(delay)
	checkToolbarGhosts(t, tt)
	clickToolbarPicker(t, tt, "完成")
	checkToolbarPickerOrder(t, a, "link")
}

func TestCustomToolbarCPlusOutsidePress(t *testing.T) {
	a, tt := newTestApp(t)
	initial := []string{"page-width", "page-zoom", "separator", "separator"}
	a.setToolbarItems(initial)
	a.openCustomToolbar()
	settle(tt)
	outside := ui.Point{X: 15, Y: 100}
	tt.MoveTo(toolbarToolBox(t, tt, "恢复默认").Center())
	tt.Advance(550 * time.Millisecond)
	if a.toolbarChanged() {
		t.Fatal("hover alone made the toolbar dirty")
	}
	tt.ClickAt(outside)
	settle(tt)
	if a.toolbarModal.open {
		t.Fatal("hover alone blocked outside dismissal")
	}

	a.openCustomToolbar()
	settle(tt)
	clickToolbarPicker(t, tt, "版本历史")
	const focus = "页面宽度（工具栏预览）"
	if err := tt.Focus(focus); err != nil {
		t.Fatal(err)
	}
	tt.MoveTo(outside)
	settle(tt)
	// Compare the two button fills away from text. No theme colors are fixed.
	fills := func() [2]color.RGBA {
		img := tt.Image()
		var pair [2]color.RGBA
		for i, name := range []string{"取消", "完成"} {
			r := toolbarToolBox(t, tt, name)
			pair[i] = img.RGBAAt(int(r.X+6), int(r.Center().Y))
		}
		return pair
	}
	before := fills()
	tt.ClickAt(outside)
	tt.Advance(120 * time.Millisecond)
	during := fills()
	if before != during {
		t.Fatalf("outside press changed button fills: %v -> %v", before, during)
	}
	tt.ClickAt(outside)
	tt.Advance(700 * time.Millisecond)
	if !a.toolbarModal.open || !tt.Focused(focus) || fills() != before {
		t.Fatal("outside presses dismissed the draft, changed focus or left a persistent highlight")
	}
	checkToolbarPickerOrder(t, a, append(initial, "history")...)
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	checkToolbarPickerOrder(t, a, initial...)
}

func TestCustomToolbarCPlusScrolledPreview(t *testing.T) {
	a, tt := newTestApp(t)
	a.setToolbarItems(prefs.ValidToolbarItems)
	a.openCustomToolbar()
	settle(tt)
	strip, ok := tt.AccessByRole(ui.RoleToolbar, "当前工具栏")
	if !ok {
		t.Fatal("missing current toolbar")
	}
	const firstLabel = "表格（工具栏预览）"
	first := toolbarToolBox(t, tt, firstLabel)
	tt.Scroll(strip.Bounds.Center(), 1200, 0)
	settle(tt)
	const last = "源码模式（工具栏预览）"
	before := toolbarToolBox(t, tt, last)
	if !strip.Bounds.Contains(before.Center()) {
		t.Fatal("failed to scroll to the end")
	}
	tt.MoveTo(toolbarToolBox(t, tt, "恢复默认").Center())
	tt.Advance(550 * time.Millisecond)
	checkToolbarGhosts(t, tt, "格式", "只读模式", "版本控制", "批注", "AI 问答")
	tt.MoveTo(toolbarToolBox(t, tt, "取消").Center())
	settle(tt)
	if got := toolbarToolBox(t, tt, last); got != before {
		t.Fatalf("default preview shifted the original strip: %v -> %v", before, got)
	}
	tt.Scroll(strip.Bounds.Center(), -1200, 0)
	settle(tt)
	if got := toolbarToolBox(t, tt, firstLabel); got != first || got.X != toolbarToolBox(t, tt, "当前工具栏").X {
		t.Fatalf("scroll origin: %v -> %v, strip %v", first, got, strip.Bounds)
	}
}

func TestCustomToolbarCPlusSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to inspect toolbar hover previews")
	a, tt := newTestApp(t)
	a.openCustomToolbar()
	settle(tt)
	shot := func(name string) { savePNG(t, filepath.Join(dir, "cplus-"+name+".png"), tt) }
	shot("initial")
	tt.MoveTo(toolbarToolBox(t, tt, "格式（工具栏预览）").Center())
	settle(tt)
	shot("first-hover")
	tt.MoveTo(ui.Point{X: 15, Y: 100})
	for _, target := range []struct{ label, shot string }{{"格式（工具栏预览）", "preview-focus"}, {"格式", "tile-focus"}} {
		for range 16 {
			if tt.Focused(target.label) {
				break
			}
			tt.Key(0, ui.KeyTab)
		}
		if !tt.Focused(target.label) {
			t.Fatalf("cannot tab to %s", target.label)
		}
		shot(target.shot)
	}
	clickToolbarPicker(t, tt, "插入")
	tt.MoveTo(toolbarToolBox(t, tt, "表格").Center())
	tt.Advance(260 * time.Millisecond)
	shot("single")
	tt.MoveTo(toolbarToolBox(t, tt, "恢复默认").Center())
	tt.Advance(550 * time.Millisecond)
	shot("default")
	clickToolbarPicker(t, tt, "清空")
	tt.MoveTo(ui.Point{X: 15, Y: 100})
	settle(tt)
	shot("empty")
	if toolbarToolBox(t, tt, "暂未添加工具").X != toolbarToolBox(t, tt, "当前工具栏").X {
		t.Fatal("empty state is not aligned with its heading")
	}
	tt.ClickAt(ui.Point{X: 15, Y: 100})
	tt.Advance(120 * time.Millisecond)
	shot("outside")
}

func TestCustomToolbarCPlusAlignment(t *testing.T) {
	a, tt := newTestApp(t)
	a.openCustomToolbar()
	settle(tt)
	box := func(label string) ui.Rect { return toolbarToolBox(t, tt, label) }
	for _, w := range []float32{960, 480} {
		tt.Resize(w, 760)
		settle(tt)
		strip, _ := tt.AccessByRole(ui.RoleToolbar, "当前工具栏")
		r := strip.Bounds
		r.X += toolbarRingSpace
		r.W -= 2 * toolbarRingSpace
		checkFirst := func(name string) {
			t.Helper()
			b := box(name + "（工具栏预览）")
			// Catalog icons sit inside a 1 DIP border and 6 DIP padding.
			if b.X != r.X || b.Center().X != box(name).X+1+6+16/2 {
				t.Fatalf("preview %v and tile %v have different icon axes", b, box(name))
			}
		}
		checkFirst("格式")
		tt.MoveTo(box("格式（工具栏预览）").Center())
		settle(tt)
		checkFirst("格式")
		clickToolbarPicker(t, tt, "视图")
		dragToolbarTool(t, tt, "页面显示", "格式（工具栏预览）", .15)
		checkFirst("页面显示")
		clickToolbarPicker(t, tt, "页面显示")
		clickToolbarPicker(t, tt, "文档")
		for _, label := range []string{"自定义工具栏", "当前工具栏", "文档工具", "格式", "版本管理", "版本控制", "恢复默认"} {
			if b := box(label); b.X != r.X {
				t.Errorf("%s left edge %v, want %v", label, b, r)
			}
		}
		for _, label := range []string{"清空", "AI 问答", "完成"} {
			if b := box(label); b.X+b.W != r.X+r.W {
				t.Errorf("%s right edge %v, want %v", label, b, r)
			}
		}
		for _, pair := range [][2]string{{"取消", "完成"}, {"恢复默认", "完成"}, {"分隔符", "清空"}, {"格式", "只读模式"}} {
			l, right := box(pair[0]), box(pair[1])
			if l.Center().Y != right.Center().Y || math.Abs(float64(right.X-(l.X+l.W)-8)) > .01 && pair[0] != "恢复默认" {
				t.Errorf("%v spacing or centers %v %v", pair, l, right)
			}
		}
	}
}

func TestCustomToolbarCPlusHoverRetainsFocus(t *testing.T) {
	a, tt := newTestApp(t)
	a.setToolbarItems([]string{"page-width", "separator", "page-zoom"})
	a.openCustomToolbar()
	settle(tt)
	const focused = "工具栏分隔符 1（工具栏预览）"
	if err := tt.Focus(focused); err != nil {
		t.Fatal(err)
	}
	tt.MoveTo(toolbarToolBox(t, tt, "恢复默认").Center())
	tt.Advance(550 * time.Millisecond)
	tt.MoveTo(toolbarToolBox(t, tt, "取消").Center())
	settle(tt)
	if !tt.Focused(focused) {
		t.Fatal("default preview lost focus")
	}
	tt.Key(0, ui.KeyBackspace)
	checkToolbarPickerOrder(t, a, "page-width", "page-zoom")
}

func TestCustomToolbarCPlusClickFeedbackExpires(t *testing.T) {
	a, tt := newTestApp(t)
	a.openCustomToolbar()
	settle(tt)
	at := toolbarToolBox(t, tt, "版本历史").Center()
	tt.MoveTo(at)
	tt.Advance(250 * time.Millisecond)
	tt.ClickAt(at)
	tt.Advance(100 * time.Millisecond)
	if a.toolbarModal.highlight != "history" {
		t.Fatal("new item not highlighted")
	}
	tt.Advance(500 * time.Millisecond)
	if a.toolbarModal.highlight != "" {
		t.Fatal("highlight stuck under pointer")
	}
	checkToolbarGhosts(t, tt)
	if !tt.Checked("版本历史") {
		t.Fatal("item was not added")
	}
}

func TestCustomToolbarHoverFitsWholeRow(t *testing.T) {
	for _, tc := range []struct {
		name         string
		items        []string
		label, ghost string
		width        float32
	}{
		{"button", prefs.ValidToolbarItems[:15], "格式", "格式", 510},
		{"divider", prefs.ValidToolbarItems[:16], "分隔符", "工具栏分隔符", 526},
		{"mixed", append(slices.Clone(prefs.ValidToolbarItems[:13]), "separator", "separator"), "格式", "格式", 478},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			a.setToolbarItems(tc.items)
			tt.Resize(tc.width+toolbarWindowInset, 760)
			a.openCustomToolbar()
			settle(tt)
			tt.MoveTo(toolbarToolBox(t, tt, tc.label).Center())
			tt.Advance(250 * time.Millisecond)
			for _, delta := range []float32{0, -1, 0} {
				tt.Resize(tc.width+toolbarWindowInset+delta, 760)
				settle(tt)
				if _, ok := tt.AccessByRole(ui.RoleImage, tc.ghost+"（工具栏预览）"); ok != (delta == 0) {
					t.Fatalf("candidate at width %v: visible=%v", tc.width+delta, ok)
				}
				checkToolbarPickerOrder(t, a, tc.items...)
			}
		})
	}
}

func TestCustomToolbarLongHoverKeepsScroll(t *testing.T) {
	a, tt := newTestApp(t)
	items := prefs.ValidToolbarItems
	a.setToolbarItems(items)
	a.openCustomToolbar()
	settle(tt)
	strip, ok := tt.AccessByRole(ui.RoleToolbar, "当前工具栏")
	if !ok {
		t.Fatal("missing toolbar")
	}
	const first = "表格（工具栏预览）"
	for _, dx := range []float32{0, 1200, -128} {
		tt.Scroll(strip.Bounds.Center(), dx, 0)
		settle(tt)
		before := toolbarToolBox(t, tt, first)
		for _, label := range []string{"格式", "批注", "分隔符", "取消", "格式"} {
			tt.MoveTo(toolbarToolBox(t, tt, label).Center())
			tt.Advance(300 * time.Millisecond)
			checkToolbarGhosts(t, tt)
			if _, ok := tt.AccessByRole(ui.RoleImage, "工具栏分隔符（工具栏预览）"); ok || toolbarToolBox(t, tt, first) != before {
				t.Fatalf("preview moved while hovering %s at %v", label, before)
			}
			checkToolbarPickerOrder(t, a, items...)
		}
	}
	target := "分栏（工具栏预览）"
	if !strip.Bounds.Contains(toolbarToolBox(t, tt, target).Center()) {
		t.Fatal("expected a visible drop target in the middle")
	}
	dragToolbarTool(t, tt, "格式", target, .15)
	checkToolbarPickerOrder(t, a, slices.Insert(slices.Clone(items), slices.Index(items, "columns"), prefs.ToolbarFormat)...)
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	checkToolbarPickerOrder(t, a, items...)
}

func TestCustomToolbarLongHoverThenAdd(t *testing.T) {
	a, tt := newTestApp(t)
	items := prefs.ValidToolbarItems[:16]
	a.setToolbarItems(items)
	a.openCustomToolbar()
	settle(tt)
	strip, ok := tt.AccessByRole(ui.RoleToolbar, "当前工具栏")
	if !ok {
		t.Fatal("missing preview")
	}
	hoverToolbarUntil(t, tt, "格式", 220*time.Millisecond)
	tt.MoveTo(toolbarToolBox(t, tt, "分隔符").Center())
	tt.Advance(300 * time.Millisecond)
	if _, ok := tt.AccessByRole(ui.RoleImage, "工具栏分隔符（工具栏预览）"); !ok {
		t.Fatal("a divider fits after 16 buttons")
	}
	clickToolbarPicker(t, tt, "格式")
	checkToolbarPickerOrder(t, a, append(slices.Clone(items), "format")...)
	if !strip.Bounds.Contains(toolbarToolBox(t, tt, "格式（工具栏预览）").Center()) {
		t.Fatal("click did not reveal added item")
	}
	tt.Scroll(strip.Bounds.Center(), -1000, 0)
	settle(tt)
	first := toolbarToolBox(t, tt, "表格（工具栏预览）")
	tt.MoveTo(toolbarToolBox(t, tt, "格式").Center())
	tt.Advance(300 * time.Millisecond)
	clickToolbarPicker(t, tt, "视图")
	tt.MoveTo(toolbarToolBox(t, tt, "页面显示").Center())
	tt.Advance(300 * time.Millisecond)
	checkToolbarGhosts(t, tt)
	if toolbarToolBox(t, tt, "表格（工具栏预览）") != first {
		t.Fatal("category or hover shifted preview")
	}
	if err := tt.Focus("页面显示"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeySpace)
	settle(tt)
	const added = "页面显示（工具栏预览）"
	if !tt.Focused(added) || !strip.Bounds.Contains(toolbarToolBox(t, tt, added).Center()) {
		t.Fatal("keyboard add did not reveal and focus item")
	}
	clickToolbarPicker(t, tt, "取消")
	checkToolbarPickerOrder(t, a, items...)
}

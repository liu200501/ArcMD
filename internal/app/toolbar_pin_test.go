package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/egoist/mygo/ui"
)

// These ten actions used to expose extra buttons inside More and Page
// Display. The menu must now work identically for every toolbar layout.
func toolbarMenuActions() []string {
	return []string{"focus", "outline", "source", "mind-map", "page-display", "add-split", "comments", "history", "page-width", "page-zoom"}
}

func checkToolbarMenuWithoutPins(t *testing.T, tt *ui.Tester) {
	t.Helper()
	for _, item := range tt.AccessAll() {
		if strings.HasPrefix(item.Name, "添加到工具栏") || strings.HasPrefix(item.Name, "从工具栏移除") ||
			item.KeyShortcuts == i18n.Keys("⌥P") {
			t.Fatalf("unexpected toolbar command %q (%s)", item.Name, item.KeyShortcuts)
		}
	}
}

// Measure the chevron itself. Equal row bounds alone would miss a reserved
// column between the arrow and the edge of the menu.
func checkToolbarMenuArrows(t *testing.T, tt *ui.Tester) {
	t.Helper()
	img := tt.Image()
	rightmost := func(r ui.Rect) int {
		right := int(r.X + r.W)
		for x := right - 4; x >= right-24; x-- {
			for y := int(r.Y) + 5; y < int(r.Y+r.H)-5; y++ {
				c := img.RGBAAt(x, y)
				if c.R < 200 && c.G < 200 && c.B < 200 {
					return x
				}
			}
		}
		t.Fatalf("no submenu chevron at %v", r)
		return -1
	}
	ref := toolbarToolBox(t, tt, "导入数据")
	x := rightmost(ref)
	for _, name := range []string{"页面显示", "导出"} {
		row := toolbarToolBox(t, tt, name)
		if delta := rightmost(row) - x; row.X != ref.X || row.W != ref.W || delta < -1 || delta > 1 {
			t.Fatalf("%s row %v differs from Import %v, arrow offset %d", name, row, ref, delta)
		}
	}
}

func TestToolbarMenuWithoutPins(t *testing.T) {
	for _, tc := range []struct {
		name  string
		items []string
	}{
		{"empty", nil},
		{"partial", []string{"outline", "separator", "comments", "page-width"}},
		{"all", toolbarMenuActions()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.Resize(1250, 780)
			tt.SetDark(false)
			a.setToolbarItems(tc.items)
			a.setPageZoom(1.25)
			settle(tt)
			clickToolbarPicker(t, tt, "更多")
			checkToolbarMenuArrows(t, tt)
			for _, name := range []string{"专注模式", "目录", "Markdown 源码模式", "思维导图", "添加分屏", "批注…", "版本历史…", "页面显示", "较宽", "放大页面"} {
				tt.MoveTo(toolbarToolBox(t, tt, name).Center())
				settle(tt)
				checkToolbarMenuWithoutPins(t, tt)
				if name == "页面显示" {
					checkToolbarMenuArrows(t, tt)
					if !tt.HasText("更多外观设置…") || !tt.HasText("125%") {
						t.Fatal("hover did not open Page Display with the current zoom")
					}
				}
			}
			clickToolbarPicker(t, tt, "较宽")
			clickToolbarPicker(t, tt, "重置为 100%")
			if a.prefs.Page != "wide" || a.pageZoom() != 1 || !a.moreMenuOpen {
				t.Fatal("the width and zoom controls should remain usable together")
			}
			checkToolbarPickerOrder(t, a, tc.items...)
		})
	}
}

func TestToolbarMenuKeyboardWithoutPins(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1250, 780)
	items := []string{"page-display", "separator", "page-zoom"}
	a.setToolbarItems(items)
	a.setPageZoom(1.25)
	settle(tt)
	focusDocument(a, tt)
	ed := a.doc.ed
	ed.SetSelection(1, 3)
	rev := ed.Revision()
	clickToolbarPicker(t, tt, "更多")
	check := func(name string) {
		t.Helper()
		settle(tt)
		if !tt.Focused(name) {
			t.Fatalf("expected keyboard focus on %s", name)
		}
		checkToolbarMenuWithoutPins(t, tt)
		tt.Key(ui.Alt, ui.KeyP)
		settle(tt)
		checkToolbarPickerOrder(t, a, items...)
		if !a.moreMenuOpen || !tt.Focused(name) || a.pageZoom() != 1.25 || a.prefs.Page != "" {
			t.Fatalf("Option-P affected %s", name)
		}
	}
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeyDown)
	check("页面显示")
	tt.Key(0, ui.KeyRight)
	check("窄")
	for range 4 {
		tt.Key(0, ui.KeyDown)
	}
	check("缩小页面")
	tt.Key(0, ui.KeyLeft)
	settle(tt)
	if !tt.Focused("页面显示") {
		t.Fatal("Left did not return to Page Display")
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.moreMenuOpen || !ed.Focused() || ed.Anchor != 1 || ed.Caret != 3 || ed.Revision() != rev {
		t.Fatalf("after closing menus: open=%v focus=%v selection=%d:%d revision=%d want %d", a.moreMenuOpen, ed.Focused(), ed.Anchor, ed.Caret, ed.Revision(), rev)
	}
}

func TestToolbarMenuFormerPinTargets(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1250, 780)
	items := toolbarMenuActions()
	a.setToolbarItems(items)
	settle(tt)
	clickToolbarPicker(t, tt, "更多")
	// The former 22 DIP pin followed the four-character title.
	display := toolbarToolBox(t, tt, "页面显示")
	tt.ClickAt(ui.Point{X: display.X + 100, Y: display.Center().Y})
	settle(tt)
	if !tt.HasText("更多外观设置…") {
		t.Fatal("click beside the label did not reach Page Display")
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	// A touch in the former top-right pin must activate the tile itself.
	tile := toolbarToolBox(t, tt, "思维导图")
	pt := ui.Point{X: tile.X + tile.W - 10, Y: tile.Y + 10}
	tt.Touch(1, ui.TouchBegan, pt)
	tt.FingerDown(pt)
	tt.Touch(1, ui.TouchEnded, pt)
	tt.FingerUp(pt)
	settle(tt)
	if a.doc.mindMap == nil || a.moreMenuOpen {
		t.Fatal("tap on the corner did not activate the mind map")
	}
	checkToolbarPickerOrder(t, a, items...)
}

func TestToolbarMenuDisabledInSource(t *testing.T) {
	a, tt := newTestApp(t)
	items := toolbarMenuActions()
	a.setToolbarItems(items)
	a.toggleSource()
	settle(tt)
	clickToolbarPicker(t, tt, "更多")
	for _, name := range []string{"目录", "思维导图", "页面显示"} {
		role := ui.RoleMenuItemCheckBox
		if name == "页面显示" {
			role = ui.RoleMenuItem
		}
		item, ok := tt.AccessByRole(role, name)
		if !ok || !item.Disabled {
			t.Fatalf("%s should be disabled in source mode", name)
		}
		tt.MoveTo(item.Bounds.Center())
		settle(tt)
		tt.ClickAt(item.Bounds.Center())
		settle(tt)
		if !a.moreMenuOpen || !a.doc.source || a.doc.mindMap != nil || tt.HasText("更多外观设置…") {
			t.Fatalf("disabled %s changed the view", name)
		}
	}
	checkToolbarMenuWithoutPins(t, tt)
	checkToolbarPickerOrder(t, a, items...)
}

func TestToolbarMenuWithoutPinsSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT for the document menu")
	for _, lang := range []string{"zh-Hans", "zh-Hant", "en"} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(lang+"/"+theme, func(t *testing.T) {
				defer i18n.SetLanguage(i18n.Language())
				a, tt := newTestApp(t)
				a.prefs.Language = lang
				a.applyLanguage()
				tt.SetLocale(lang)
				tt.SetDark(theme == "dark")
				tt.Resize(1100, 760)
				a.setToolbarItems(toolbarMenuActions())
				a.setPageZoom(1.25)
				settle(tt)
				clickToolbarPicker(t, tt, i18n.T("更多"))
				tt.MoveTo(toolbarToolBox(t, tt, i18n.T("页面显示")).Center())
				settle(tt)
				if !tt.HasText(i18n.T("更多外观设置…")) || !tt.HasText("125%") {
					t.Fatal("missing Page Display or zoom")
				}
				savePNG(t, filepath.Join(dir, "toolbar-menu-"+lang+"-"+theme+".png"), tt)
			})
		}
	}
}

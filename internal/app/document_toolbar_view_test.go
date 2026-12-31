package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/spacegit"
	"github.com/Ciao1019/ArcMD/internal/templates"
	"github.com/Ciao1019/ArcMD/internal/uitest"
	"github.com/egoist/mygo/ui"
)

func TestDocumentToolbarDesktopMigrationAndClear(t *testing.T) {
	a, _ := newTestApp(t)
	raw := `{"version":1,"tourSeen":true,"toolbarItems":["link","separator","separator","source","link","bogus"]}`
	if err := os.WriteFile(a.prefStore.Path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	want := append([]string{"link", "separator", "separator", "source", "separator"}, prefs.DefaultDocumentToolbar()...)
	for range 2 {
		next, err := New(a.cfg)
		if err != nil {
			t.Fatal(err)
		}
		if next.prefs.ToolbarVersion != 1 || !slices.Equal(next.activeToolbarItems(), want) {
			t.Fatalf("startup: %v", next.activeToolbarItems())
		}
		next.setToolbarItems(nil)
		want = nil
	}
}

func TestDocumentToolbarTemporaryActions(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1240, 800)
	settle(tt)
	a.openCustomToolbar()
	settle(tt)
	dragToolbarTool(t, tt, "只读模式（工具栏预览）", "版本历史", .5)
	clickToolbarPicker(t, tt, "完成")
	saved := slices.Clone(a.activeToolbarItems())
	if slices.Contains(saved, prefs.ToolbarReadOnly) {
		t.Fatal("lock not removed")
	}
	git, ok := tt.Find("版本控制")
	if !ok {
		t.Fatal("missing Git")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("锁定文档")
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if !a.doc.locked() || !tt.HasText("只读") {
		t.Fatal("missing temporary unlock")
	}
	if err := tt.Click("只读，点击恢复编辑"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.doc.locked() {
		t.Fatal("temporary unlock did not restore editing")
	}
	tt.Key(ui.Cmd, ui.KeyEqual)
	settle(tt)
	if !tt.HasText("110%") {
		t.Fatal("missing zoom indicator")
	}
	if r, ok := tt.Find("版本控制"); !ok || r.X != git.X {
		t.Fatalf("zoom moved Git from %v to %v", git, r)
	}
	if err := tt.Click("页面缩放"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, "重置为 100%"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if _, ok := tt.Find("页面缩放"); ok {
		t.Fatal("zoom stayed after reset")
	}
	p, err := a.prefStore.Load()
	if err != nil || !slices.Equal(p.ToolbarItems, saved) {
		t.Fatalf("temporary controls were persisted: %v", err)
	}
}

func TestDocumentToolbarOverflowMenus(t *testing.T) {
	for _, target := range []string{"格式", "版本控制", "变更", "恢复编辑", "页面缩放"} {
		t.Run(target, func(t *testing.T) {
			a, _ := newTestApp(t)
			d := a.doc
			a.setToolbarItems(prefs.DefaultDocumentToolbar())
			d.conflict = true
			a.gitPanel.snap.PendingMerge = &spacegit.PendingMerge{}
			d.ed.SetReadOnly(target == "恢复编辑")
			a.setPageZoomFor(d, 1.25)
			tt := ui.NewTester(func() { a.documentToolbar(d, func() float32 { return 30 }, false) }, 800, 700)
			tt.Frame()
			if err := tt.Click("更多快捷工具"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			menu := uitest.Menu(tt)
			if !tt.HasText("合并待完成") || !tt.HasText("1 项冲突") {
				t.Fatalf("missing conflict states: %v", menu)
			}
			for _, label := range menu {
				if strings.HasPrefix(label, target) {
					if err := tt.Click(label); err != nil {
						t.Fatal(err)
					}
					settle(tt)
					switch target {
					case "格式":
						if _, ok := tt.Find("段落"); !ok {
							t.Fatal("format submenu missing")
						}
					case "版本控制":
						if !a.gitPanel.open {
							t.Fatal("Git panel did not open")
						}
					case "变更":
						if !a.cloud.open {
							t.Fatal("cloud panel did not open")
						}
					case "恢复编辑":
						if d.locked() {
							t.Fatal("still locked")
						}
					case "页面缩放":
						if err := tt.Click("重置为 100%"); err != nil {
							t.Fatal(err)
						}
						if a.pageZoomFor(d) != 1 {
							t.Fatal("zoom not reset")
						}
					}
					return
				}
			}
			t.Fatalf("%s missing from %v", target, menu)
		})
	}
}

func TestDocumentToolbarWindowWidthAndReturn(t *testing.T) {
	a, tt := newTestApp(t)
	var view func()
	a.newWindow = func(title string, v func(), cl func() bool) windowHandle { view = v; return &fakeWindow{} }
	tt.Frame()
	a.openInWindow(a.state.ActiveSpace(), "Journal/Ideas.md")
	wt := ui.NewTester(view, 480, 360)
	wt.SetTitleBar(ui.TitleBar{Height: 44, Left: 78})
	for _, items := range [][]string{nil, prefs.DefaultDocumentToolbar(), {"table", "link", "image", "source", "page-width", "git", "qa", "comments"}} {
		a.setToolbarItems(items)
		settle(wt)
		for _, label := range []string{"页面宽度", "在主窗口中打开"} {
			count := 0
			for _, item := range wt.AccessAll() {
				if item.Name == label && item.Bounds.Y < 44 {
					count++
					if item.Bounds.X < 78 || item.Bounds.X+item.Bounds.W > 480 {
						t.Fatalf("clipped %s: %v", label, item.Bounds)
					}
				}
			}
			if count != 1 {
				t.Fatalf("%d copies of %s for %v", count, label, items)
			}
		}
		for _, label := range []string{"版本控制", "问答", "批注"} {
			if _, ok := wt.Find(label); ok {
				t.Fatalf("main window control %s appeared", label)
			}
		}
	}
}

func TestDocumentToolbarSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT for the document toolbar")
	a, tt := titleBarTestApp(t, "folded-classic", 1240, ui.TitleBar{Height: 46, Left: 78})
	snap := func(name string) { settle(tt); savePNG(t, filepath.Join(dir, "document-toolbar-"+name+".png"), tt) }
	snap("default")
	a.setToolbarItems([]string{"format", "comments", "qa"})
	a.setPageZoomFor(a.doc, 1.25)
	a.setDocumentReadOnly(a.doc, true)
	snap("temporary")
	a.setDocumentReadOnly(a.doc, false)
	a.resetPageZoomFor(a.doc)
	a.setToolbarItems(legacyWritingLayout)
	tt.Resize(640, 420)
	snap("narrow")
	a.toggleQA()
	snap("qa")
	if err := tt.Click("更多快捷工具"); err != nil {
		t.Fatal(err)
	}
	snap("overflow")
	uitest.CloseMenu(tt)
	a.doc.conflict = true
	a.gitPanel.snap.PendingMerge = &spacegit.PendingMerge{Conflicts: []spacegit.MergeConflict{{}}}
	a.modelChanged()
	snap("conflicts")
	if err := tt.Click("更多快捷工具"); err != nil {
		t.Fatal(err)
	}
	snap("conflict-menu")
}

func TestDocumentToolbarOverflowScroll(t *testing.T) {
	a, tt := titleBarTestApp(t, "folded-classic", 640, ui.TitleBar{Height: 46, Left: 78})
	tt.Resize(640, 420)
	a.setToolbarItems(legacyWritingLayout)
	a.toggleQA()
	a.doc.conflict = true
	a.gitPanel.snap.PendingMerge = &spacegit.PendingMerge{Conflicts: []spacegit.MergeConflict{{}}}
	a.modelChanged()
	settle(tt)
	if err := tt.Click("更多快捷工具"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	first, ok := tt.Find("表格")
	if !ok {
		t.Fatal("missing table in overflow")
	}
	tt.Scroll(first.Center(), 0, 800)
	settle(tt)
	last, ok := tt.Find("自定义工具栏…")
	if !ok || last.Y+last.H > 420 {
		t.Fatalf("unreachable last menu item %v", last)
	}
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "document-toolbar-scrolled.png"), tt)
	}
	if err := tt.Click("问答"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.qa.open {
		t.Fatal("unable to close QA via overflow")
	}
}

func TestDocumentToolbarClearedConflictLifecycle(t *testing.T) {
	a, tt := newTestApp(t)
	a.setToolbarItems(nil)
	settle(tt)
	check := func(git, cloud bool) {
		t.Helper()
		a.modelChanged()
		settle(tt)
		for label, want := range map[string]bool{"版本控制": git, "变更": cloud, "格式": false, "问答": false, "更多": true} {
			if _, ok := tt.Find(label); ok != want {
				t.Fatalf("%s found %t, want %t", label, ok, want)
			}
		}
		if len(a.activeToolbarItems()) != 0 {
			t.Fatal("state changed cleared layout")
		}
	}
	check(false, false)
	a.gitPanel.busy = gitPulling
	check(false, false)
	a.gitPanel.snap.PendingMerge = &spacegit.PendingMerge{Conflicts: []spacegit.MergeConflict{{}}}
	a.doc.conflict = true
	check(true, true)
	a.gitPanel.snap.PendingMerge.Conflicts = nil
	check(true, true)
	if !strings.Contains(a.gitToolbarTooltip(), "合并还没有完成") {
		t.Fatal("pending merge hidden by busy state")
	}
	a.gitPanel.snap.PendingMerge = nil
	check(false, true)
	a.doc.conflict = false
	check(false, false)
}

func TestToolbarWindowRemovalDuringPreview(t *testing.T) {
	a, tt := newTestApp(t)
	var view func()
	a.newWindow = func(title string, v func(), cl func() bool) windowHandle { view = v; return &fakeWindow{} }
	tt.Frame()
	a.setToolbarItems([]string{"format", "link"})
	a.openInWindow(a.state.ActiveSpace(), "Journal/Ideas.md")
	wt := ui.NewTester(view, 900, 600)
	wt.SetTitleBar(ui.TitleBar{Height: 44, Left: 78})
	settle(wt)
	a.openCustomToolbar()
	settle(tt)
	clickToolbarPicker(t, tt, "版本历史")
	settle(wt)
	if err := wt.RightClick("格式"); err != nil {
		t.Fatal(err)
	}
	settle(wt)
	clickToolbarPicker(t, wt, "从工具栏移除")
	settle(tt)
	checkToolbarPickerOrder(t, a, "link", "history")
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	checkToolbarPickerOrder(t, a, "link")
}

func TestToolbarWindowPickerChanges(t *testing.T) {
	a, tt := newTestApp(t)
	var view func()
	a.newWindow = func(title string, v func(), cl func() bool) windowHandle { view = v; return &fakeWindow{} }
	tt.Frame()
	a.openInWindow(a.state.ActiveSpace(), "Journal/Ideas.md")
	wt := ui.NewTester(view, 480, 360)
	defer wt.Close()
	wt.SetTitleBar(ui.TitleBar{Height: 44, Left: 78})
	check := func(want []string) {
		checkToolbarPickerOrder(t, a, want...)
		t.Helper()
		settle(wt)
		count := 0
		for _, item := range wt.AccessAll() {
			if item.Bounds.Y >= 44 {
				continue
			}
			switch item.Name {
			case "页面宽度":
				count++
			case "更多":
				t.Fatal("unexpected More")
			}
		}
		format, hasFormat := wt.Find("格式")
		if hasFormat != slices.Contains(want, prefs.ToolbarFormat) {
			t.Fatalf("detached window missed draft %v", want)
		}
		if hasFormat {
			width := toolbarToolBox(t, wt, "页面宽度")
			if (width.X > format.X) != (slices.Index(want, prefs.ToolbarPageWidth) > 0) {
				t.Fatalf("detached window did not follow order %v", want)
			}
		}
		if count != 1 {
			t.Fatalf("width buttons %d for %v", count, a.activeToolbarItems())
		}
	}
	defaults := prefs.DefaultDocumentToolbar()
	check(defaults)
	a.openCustomToolbar()
	settle(tt)
	clickToolbarPicker(t, tt, "视图")
	clickToolbarPicker(t, tt, "页面显示")
	display := append(defaults, prefs.ToolbarPageDisplay)
	check(display)
	clickToolbarPicker(t, tt, "页面宽度")
	check(append(display, prefs.ToolbarPageWidth))
	dragToolbarTool(t, tt, "页面宽度（工具栏预览）", "格式（工具栏预览）", .15)
	check(append([]string{prefs.ToolbarPageWidth}, display...))
	clickToolbarPicker(t, tt, "页面宽度")
	check(display)
	clickToolbarPicker(t, tt, "清空")
	check(nil)
	clickToolbarPicker(t, tt, "完成")
	if a.toolbarModal.open {
		t.Fatal("picker stayed open")
	}
	check(nil)
}

func useOverflowLanguage(t *testing.T, a *App, lang string) {
	old, english, traditional := i18n.Language(), templates.English, templates.Traditional
	t.Cleanup(func() {
		i18n.SetLanguage(old)
		templates.English, templates.Traditional = english, traditional
	})
	a.prefs.Language = lang
	a.applyLanguage()
}

func TestToolbarOverflowPageDisplay(t *testing.T) {
	for _, lang := range []string{"zh-Hans", "en"} {
		t.Run(lang, func(t *testing.T) {
			a, tt := titleBarTestApp(t, "folded-classic", 640, ui.TitleBar{Height: 46, Left: 78})
			useOverflowLanguage(t, a, lang)
			tt.SetLocale(lang)
			tt.Resize(640, 420)
			a.setToolbarItems([]string{"page-display", "page-width", "page-zoom", "format", "comments", "qa"})
			a.toggleQA()
			settle(tt)
			click := func(label string) { t.Helper(); clickToolbarPicker(t, tt, i18n.T(label)) }
			click("更多快捷工具")
			click("页面显示")
			if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
				savePNG(t, filepath.Join(dir, "overflow-display-"+lang+".png"), tt)
			}
			click("放大页面")
			click("窄")
			if pageZoomPercent(a.pageZoom()) != 110 || a.prefs.Page != "narrow" {
				t.Fatal("display controls did not apply")
			}
			tt.Key(0, ui.KeyLeft)
			settle(tt)
			tt.Key(0, ui.KeyDown)
			settle(tt)
			if !tt.Focused(i18n.T("页面宽度")) {
				t.Fatal("missing keyboard focus on page width")
			}
			tt.Key(0, ui.KeyRight)
			settle(tt)
			if !tt.Checked(i18n.T("窄")) || tt.Checked(i18n.T("标准")) {
				t.Fatal("page width check did not follow the display menu")
			}
			if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
				savePNG(t, filepath.Join(dir, "overflow-width-"+lang+".png"), tt)
			}
		})
	}
}

func TestToolbarOverflowNarrowDocumentWindow(t *testing.T) {
	a, tt := newTestApp(t)
	useOverflowLanguage(t, a, "en")
	a.setToolbarItems([]string{"image", "link", "italic", "highlight", "underline", "bold", "table", "code-block", "read-only", "outline", "page-display", "page-width", "page-zoom"})
	var view func()
	a.newWindow = func(title string, v func(), cl func() bool) windowHandle { view = v; return &fakeWindow{} }
	settle(tt)
	a.openInWindow(a.state.ActiveSpace(), "Journal/Ideas.md")
	wt := ui.NewTester(view, 480, 420)
	defer wt.Close()
	wt.SetTitleBar(ui.TitleBar{Height: 44, Left: 78})
	wt.SetLocale("en")
	settle(wt)
	clickToolbarPicker(t, wt, i18n.T("更多快捷工具"))
	clickToolbarPicker(t, wt, i18n.T("页面显示"))
	for _, w := range []float32{480, 496, 480} {
		wt.Resize(w, 420)
		settle(wt)
		// Resizing rebuilds the detached title bar and its menu trigger.
		if _, ok := wt.Find(i18n.T("放大页面")); !ok {
			clickToolbarPicker(t, wt, i18n.T("更多快捷工具"))
			clickToolbarPicker(t, wt, i18n.T("页面显示"))
		}
		for _, label := range []string{"窄", "放大页面"} {
			r := toolbarToolBox(t, wt, i18n.T(label))
			if r.X < 0 || r.X+r.W > w {
				t.Fatalf("%s clipped at %v: %v", label, w, r)
			}
		}
	}
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "overflow-window-en.png"), wt)
	}
	clickToolbarPicker(t, wt, i18n.T("窄"))
	clickToolbarPicker(t, wt, i18n.T("放大页面"))
	if a.prefs.Page != "narrow" || pageZoomPercent(a.pageZoomFor(a.windows[0].doc)) != 110 {
		t.Fatal("misplaced submenu click targets")
	}
}

func TestToolbarStyleRadius(t *testing.T) {
	for _, tc := range []struct {
		name, config string
		square       bool
	}{
		{"default", "{}", false},
		{"square", `{"radius":0}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			path := a.styleConfigPath()
			if err := os.WriteFile(path, []byte(tc.config), 0600); err != nil {
				t.Fatal(err)
			}
			ts := time.Now().Add(2 * time.Second)
			if err := os.Chtimes(path, ts, ts); err != nil {
				t.Fatal(err)
			}
			a.reloadStyleConfigAction()
			a.setToolbarItems([]string{"page-display"})
			settle(tt)
			snap := func(name string) {
				if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
					savePNG(t, filepath.Join(dir, "toolbar-"+tc.name+"-"+name+".png"), tt)
				}
			}
			a.openCustomToolbar()
			settle(tt)
			snap("picker")
			clickToolbarPicker(t, tt, "取消")
			clickToolbarPicker(t, tt, "页面显示")
			for _, control := range []struct{ label, shot string }{{"更多外观设置…", "menu"}, {"放大页面", "zoom"}} {
				label := control.label
				r := toolbarToolBox(t, tt, label)
				// Compare the hover fill at the corner and along the straight edge,
				// independent of the active theme's colors.
				x, y := int(r.X+0.5), int(r.Y+0.5)
				before := tt.Image().RGBAAt(x+10, y)
				if err := tt.Hover(label); err != nil {
					t.Fatal(err)
				}
				settle(tt)
				after := tt.Image()
				corner, edge := after.RGBAAt(x, y), after.RGBAAt(x+10, y)
				if edge == before || (corner == edge) != tc.square {
					t.Errorf("%s hover: before=%v edge=%v corner=%v, want square=%t", label, before, edge, corner, tc.square)
				}
				snap(control.shot)
			}
		})
	}
}

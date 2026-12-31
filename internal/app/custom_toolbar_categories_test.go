package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

func TestToolbarPickerEntireCatalog(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1150, 760)
	a.setToolbarItems(nil)
	a.openCustomToolbar()
	settle(tt)
	var order []string
	for _, category := range toolbarCategories {
		clickToolbarPicker(t, tt, category)
		for _, section := range documentToolbarSections {
			if category != section.category {
				continue
			}
			for _, action := range section.actions {
				clickToolbarPicker(t, tt, action.label)
				if !tt.Checked(action.label) {
					t.Fatalf("missing check for %q", action.label)
				}
				order = append(order, action.id)
				checkToolbarPickerOrder(t, a, order...)
			}
		}
		if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
			savePNG(t, filepath.Join(dir, "picker-"+i18n.T(category)+".png"), tt)
		}
	}
	if len(order) != 40 {
		t.Fatalf("got %d actions", len(order))
	}
	last := toolbarToolBox(t, tt, "多级列表编号（工具栏预览）")
	strip, ok := tt.AccessByRole(ui.RoleToolbar, "当前工具栏")
	if !ok || last.X+last.W > strip.Bounds.X+strip.Bounds.W+1 || last.X < strip.Bounds.X {
		t.Fatalf("new item %v outside %v", last, strip)
	}
	clickToolbarPicker(t, tt, "完成")
	a2, err := New(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a2.closePlugins)
	if !slices.Equal(a2.activeToolbarItems(), order) {
		t.Fatalf("catalog did not persist: %v", a2.activeToolbarItems())
	}
	a.openCustomToolbar()
	settle(tt)
	for range 3 {
		clickToolbarPicker(t, tt, "粗体")
		if tt.Checked("粗体") {
			t.Fatal("stale check after removal")
		}
		clickToolbarPicker(t, tt, "粗体")
		if !tt.Checked("粗体") {
			t.Fatal("missing check after restoring tool")
		}
	}
	clickToolbarPicker(t, tt, "粗体")
	dragToolbarTool(t, tt, "粗体", "多级列表编号（工具栏预览）", .3)
	if !tt.Checked("粗体") {
		t.Fatal("repeated toggles lost the drag handle")
	}
}

func TestToolbarPickerLocalizedSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render the toolbar picker")
	for _, tc := range []struct {
		name, language       string
		width, height, scale float32
		dark                 bool
	}{
		{"short", "zh-Hans", 640, 420, 1, false},
		{"narrow-en", "en", 420, 600, 1, false},
		{"english", "en", 940, 760, 1, false},
		{"large", "en", 640, 480, 1.25, true},
		{"traditional", "zh-Hant", 980, 720, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prev := i18n.Language()
			defer i18n.SetLanguage(prev)
			a, tt := newTestApp(t)
			a.prefs.Language = tc.language
			a.applyLanguage()
			tt.SetLocale(tc.language)
			tt.SetDark(tc.dark)
			tt.SetPreferences(ui.Preferences{TextScale: tc.scale, ReduceMotion: true})
			tt.Resize(tc.width, tc.height)
			a.setToolbarItems([]string{"format", "list-numbering", "heading-numbering", "page-display", "inline-code", "numbered", "strike", "inline-color"})
			a.openCustomToolbar()
			settle(tt)
			clickToolbarPicker(t, tt, i18n.T("排版"))
			first := toolbarToolBox(t, tt, i18n.T("粗体"))
			tt.Scroll(first.Center(), 0, 850)
			tt.MoveTo(ui.Point{X: 1, Y: 1})
			settle(tt)
			savePNG(t, filepath.Join(dir, "picker-"+tc.name+".png"), tt)
			last := toolbarToolBox(t, tt, i18n.T("多级列表编号"))
			done := toolbarToolBox(t, tt, i18n.T("完成"))
			if last.Y+last.H > done.Y || done.Y+done.H > tc.height {
				t.Fatalf("unreachable final item %v or footer %v", last, done)
			}
			clickToolbarPicker(t, tt, i18n.T("多级列表编号"))
			if slices.Contains(a.activeToolbarItems(), "list-numbering") {
				t.Fatal("last tile cannot be removed")
			}
		})
	}
}

func TestToolbarPickerNumberingIsDocumentLocal(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1300, 820)
	a.setToolbarItems([]string{"heading-numbering", "list-numbering", "history", "outline"})
	settle(tt)
	d := a.doc
	clickToolbarPicker(t, tt, "标题编号")
	clickToolbarPicker(t, tt, "多级列表编号")
	// A document without headings or bookmarks has no outline to toggle.
	if err := vault.Write(root(a), "Outline.md", "# Outline\n\n## Section\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Outline.md")
	settle(tt)
	if a.doc == d || a.toolbarItemActive(a.doc, "heading-numbering") || a.toolbarItemActive(a.doc, "list-numbering") {
		t.Fatal("numbering leaked into the next document")
	}
	before := a.doc.ed.OutlineOpen()
	clickToolbarPicker(t, tt, "目录")
	if a.doc.ed.OutlineOpen() == before {
		t.Fatal("outline did not toggle")
	}
	clickToolbarPicker(t, tt, "版本历史")
	if !a.versions.open || a.versions.for_ != a.doc {
		t.Fatal("history opened on the wrong document")
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	a.open(d.rel)
	settle(tt)
	a.openCustomToolbar()
	settle(tt)
	clickToolbarPicker(t, tt, "清空")
	clickToolbarPicker(t, tt, "完成")
	if !a.doc.ed.Doc.HeadingNumbering || !a.doc.ed.Doc.ListNumbering || len(a.activeToolbarItems()) != 0 {
		t.Fatal("clearing toolbar changed document metadata")
	}
}

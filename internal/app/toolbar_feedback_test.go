package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/egoist/mygo/ui"
)

func TestToolbarContextRemoval(t *testing.T) {
	for _, tc := range []struct{ id, label string }{
		{"format", "格式"}, {"page-width", "页面宽度"}, {"heading-numbering", "标题编号"}, {"bold", "粗体"}, {"qa", "问答"}, {"git", "版本控制"}, {"comments", "批注"}, {"page-zoom", "页面缩放"}, {"read-only", "只读，点击恢复编辑"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.Resize(1200, 760)
			a.setToolbarItems([]string{tc.id})
			if tc.id == "page-zoom" {
				a.setPageZoom(1.25)
			}
			if tc.id == "read-only" {
				a.setDocumentReadOnly(a.doc, true)
			}
			settle(tt)
			ed := a.doc.ed
			rev := ed.Revision()
			if err := tt.RightClick(tc.label); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if !tt.HasText("自定义工具栏…") || !tt.HasText("从工具栏移除") {
				t.Fatalf("context menu missing for %s", tc.label)
			}
			clickToolbarPicker(t, tt, "从工具栏移除")
			checkToolbarPickerOrder(t, a)
			if ed.Revision() != rev || a.qa.open || a.doc.commentsOpen || a.gitPanel.open {
				t.Fatal("removal executed the action")
			}
			if tc.id == "page-zoom" && (!tt.HasText("125%") || a.pageZoom() != 1.25) {
				t.Fatal("lost temporary zoom")
			}
			if tc.id == "read-only" && (!tt.HasText("只读") || !a.doc.locked()) {
				t.Fatal("lost temporary lock")
			}
		})
	}
}

func TestToolbarAdditionFeedback(t *testing.T) {
	for _, name := range []string{"inline", "overflow", "reduced", "preview"} {
		t.Run(name, func(t *testing.T) {
			a, tt := titleBarTestApp(t, "folded-classic", 1100, ui.TitleBar{Height: 46, Left: 78})
			tt.SetPreferences(ui.Preferences{ReduceMotion: name == "reduced", TextScale: 1})
			if name == "overflow" {
				tt.Resize(670, 780)
				a.setToolbarItems(legacyWritingLayout)
			}
			settle(tt)
			before := slices.Clone(a.activeToolbarItems())
			a.openCustomToolbar()
			settle(tt)
			if err := tt.Click("版本历史"); err != nil {
				t.Fatal(err)
			}
			if name != "preview" {
				tt.Frame()
				if err := tt.Click("完成"); err != nil {
					t.Fatal(err)
				}
			}
			tt.Frame()
			tt.Advance(120 * time.Millisecond)
			tt.Frame()
			checkToolbarPickerOrder(t, a, append(before, prefs.ToolbarHistory)...)
			if (a.toolbarModal.highlight == "history") != (name != "reduced") {
				t.Fatalf("highlight %q", a.toolbarModal.highlight)
			}
			if name == "overflow" {
				toolbarToolBox(t, tt, "更多快捷工具")
			}
			if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
				savePNG(t, filepath.Join(dir, "feedback-"+name+".png"), tt)
			}
			tt.Advance(750 * time.Millisecond)
			tt.Frame()
			if a.toolbarModal.highlight != "" {
				t.Fatal("highlight did not expire")
			}
		})
	}
}

func TestToolbarContextRemovalRetry(t *testing.T) {
	a, tt := newTestApp(t)
	settle(tt)
	remove := func() {
		t.Helper()
		if err := tt.RightClick("格式"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		clickToolbarPicker(t, tt, "从工具栏移除")
	}
	path := a.prefStore.Path
	a.prefStore.Path = t.TempDir()
	remove()
	a.prefStore.Path = path
	if !strings.Contains(strings.Join(append(tt.Texts(), a.notices...), "\n"), "保存偏好设置失败") {
		t.Fatal("missing preference save error")
	}
	defaults := prefs.DefaultDocumentToolbar()
	checkToolbarPickerOrder(t, a, defaults...)
	remove()
	checkToolbarPickerOrder(t, a, defaults[1:]...)
}

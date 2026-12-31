package app

import (
	"slices"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/egoist/mygo/ui"
)

// Start in the editor with a selection. From the command shortcut onward,
// use only the keyboard, including Tab to reach the category selector.
func TestToolbarKeyboardFromCommandPalette(t *testing.T) {
	a, tt := newTestApp(t)
	focusDocument(a, tt)
	ed := a.doc.ed
	ed.SetSelection(1, 3)
	selection, revision := ed.SelectedText(), ed.Revision()
	checkReturn := func() {
		t.Helper()
		if !ed.Focused() || ed.Anchor != 1 || ed.Caret != 3 || ed.SelectedText() != selection || ed.Revision() != revision {
			t.Fatalf("lost editor focus, selection or revision: focused=%v selection=%q revision=%d", ed.Focused(), ed.SelectedText(), ed.Revision())
		}
	}
	open := func() {
		t.Helper()
		tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
		tt.Type("自定义工具栏")
		if !a.palette.open || !tt.HasText("自定义工具栏…") {
			t.Fatal("toolbar customization missing from commands")
		}
		tt.Key(0, ui.KeyEnter)
		settle(tt)
		if a.palette.open || !a.toolbarModal.open {
			t.Fatal("Enter did not switch from commands to the toolbar picker")
		}
	}
	tabTo := func(label string) {
		t.Helper()
		var stops []string
		for range 24 {
			if tt.Focused(label) {
				return
			}
			for _, item := range tt.AccessAll() {
				if item.Focused {
					stops = append(stops, item.Name)
				}
			}
			tt.Key(0, ui.KeyTab)
		}
		t.Fatalf("could not Tab to %q via %q", label, stops)
	}
	const preview = "页面宽度（工具栏预览）"
	open()
	tabTo("文档")
	tt.Key(0, ui.KeyRight)
	if !tt.Focused("视图") || !tt.HasText("外观与页面") {
		t.Fatal("Right did not switch from Document to View")
	}
	tabTo("页面宽度")
	tt.Key(0, ui.KeyEnter)
	if !tt.Focused(preview) || !tt.Checked("页面宽度") {
		t.Fatal("Enter did not add and focus the width selector")
	}
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyRight)
	want := []string{"format", "read-only", "git", "comments", "page-width", "qa"}
	checkToolbarPickerOrder(t, a, want...)
	if !tt.Focused(preview) || !slices.Equal(a.prefs.ToolbarItems, prefs.DefaultDocumentToolbar()) {
		t.Fatal("reordering lost focus or committed the draft early")
	}
	tabTo("完成")
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if a.toolbarModal.open {
		t.Fatal("Enter on Done did not close the picker")
	}
	checkToolbarPickerOrder(t, a, want...)
	checkReturn()

	open()
	tabTo(preview)
	tt.Key(0, ui.KeyDelete)
	checkToolbarPickerOrder(t, a, prefs.DefaultDocumentToolbar()...)
	if !tt.Focused("AI 问答（工具栏预览）") || tt.Checked("页面宽度") {
		t.Fatal("Delete did not clear the width check and focus its neighbor")
	}
	tabTo("页面缩放")
	tt.Key(0, ui.KeySpace)
	if !tt.Focused("页面缩放（工具栏预览）") || !tt.Checked("页面缩放") {
		t.Fatal("Space did not add and focus the zoom selector")
	}
	checkToolbarPickerOrder(t, a, append(prefs.DefaultDocumentToolbar(), prefs.ToolbarPageZoom)...)
	// Keyboard focus shows the preview tooltip. Escape must still cancel the
	// draft in one press rather than leaving the picker behind the tooltip.
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.toolbarModal.open {
		t.Fatal("Escape did not dismiss the picker")
	}
	checkToolbarPickerOrder(t, a, want...)
	checkReturn()
}

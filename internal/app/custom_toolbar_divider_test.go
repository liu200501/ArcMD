package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestToolbarDividerDragThenDelete(t *testing.T) {
	const first = "工具栏分隔符 1（工具栏预览）"
	const second = "工具栏分隔符 2（工具栏预览）"
	for _, tc := range []struct {
		name, from, target, focus string
		fraction                  float32
		want                      []string
	}{
		{"right", first, "图片（工具栏预览）", first, .85, []string{"table", "link", "image", "separator", "bold"}},
		{"left past divider", second, "表格（工具栏预览）", first, .15, []string{"table", "separator", "link", "image", "bold"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			a.setToolbarItems([]string{"table", "separator", "link", "image", "separator", "bold"})
			a.openCustomToolbar()
			settle(tt)
			dragToolbarTool(t, tt, tc.from, tc.target, tc.fraction)
			if !tt.Focused(tc.focus) {
				t.Errorf("focus did not follow divider to %q in %v", tc.focus, a.activeToolbarItems())
			}
			tt.Key(0, ui.KeyDelete)
			checkToolbarPickerOrder(t, a, tc.want...)
		})
	}
}

func TestToolbarDividerClickAndRepeat(t *testing.T) {
	a, tt := newTestApp(t)
	a.openCustomToolbar()
	settle(tt)
	const first = "工具栏分隔符 1（工具栏预览）"
	const second = "工具栏分隔符 2（工具栏预览）"
	for _, label := range []string{"分隔符", "分隔符", second} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if !tt.Focused(second) {
		t.Fatal("click did not focus the second divider")
	}
	// Keep the keys consecutive while the preview is still animating.
	tt.Key(0, ui.KeyLeft)
	if !tt.Focused(first) {
		t.Fatal("focus did not cross adjacent dividers")
	}
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyRight)
	checkToolbarPickerOrder(t, a, "format", "read-only", "git", "comments", "separator", "qa", "separator")
	if !tt.Focused(first) {
		t.Fatal("focus left the moved divider")
	}
	tt.Key(0, ui.KeyBackspace)
	checkToolbarPickerOrder(t, a, "format", "read-only", "git", "comments", "qa", "separator")
}

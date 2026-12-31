package editor

import (
	"slices"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/uitest"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestFormatMenuFollowsSelectionAndRestoresFocus(t *testing.T) {
	e := New("Body text\n\n| Name | Count |\n| --- | --- |\n| Cell | 2 |\n\n```go\nx := 1\n```\n\n> [!NOTE]\n> Note")
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Grow(1)).Children(func() {
			e.FormatButton()
			View(e, Options{Theme: ui.LightTheme()})
		})
	}, 1000, 780)
	tt.Frame()
	focus(e, tt)
	starts := map[string]int{}
	for _, leaf := range e.Doc.Leaves() {
		starts[leaf.Block.Text()] = leaf.Start
	}
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatalf("click %q: %v, menu %q", name, err, uitest.Menu(tt))
		}
		tt.Frame()
	}
	escape := func() {
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
	}
	revision := e.Revision()
	for _, tc := range []struct{ text, extra string }{
		{"Body text", ""},
		{"Cell", "表格"},
		{"x := 1", "格式化代码"},
		{"Note", "高亮块颜色"},
		{"Body text", ""},
	} {
		start, ok := starts[tc.text]
		if !ok {
			t.Fatalf("missing leaf %q in %v", tc.text, starts)
		}
		e.SetSelection(start, start+4)
		tt.Frame()
		click("格式")
		menu := uitest.Menu(tt)
		if len(menu) < 4 || !slices.Equal(menu[:4], []string{"文字", "手绘标注", "段落", "插入"}) {
			t.Fatalf("%q: common actions = %q", tc.text, menu)
		}
		for _, name := range []string{"表格", "格式化代码", "自动换行", "复制代码", "高亮块颜色"} {
			want := name == tc.extra || tc.extra == "格式化代码" && (name == "自动换行" || name == "复制代码")
			if slices.Contains(menu, name) != want {
				t.Fatalf("%q: expected %q present=%v in %q", tc.text, name, want, menu)
			}
		}
		if tc.extra == "表格" {
			click("表格")
			click("表格样式")
			if !slices.Contains(uitest.Menu(tt), "默认网格") {
				t.Fatal("missing table styles")
			}
			escape()
			if got := uitest.Menu(tt); slices.Contains(got, "默认网格") || !slices.Contains(got, "表格样式") {
				t.Fatalf("Escape did not return to table actions: %q", got)
			}
			escape()
			if got := uitest.Menu(tt); !slices.Equal(got, menu) {
				t.Fatalf("Escape did not return to format actions: %q", got)
			}
		}
		escape()
		if len(uitest.Menu(tt)) != 0 || !e.Focused() || e.Anchor != start || e.Caret != start+4 || e.Revision() != revision {
			t.Fatalf("%q: after Escape menu=%q focused=%v selection=%d:%d revision=%d", tc.text, uitest.Menu(tt), e.Focused(), e.Anchor, e.Caret, e.Revision())
		}
	}
	// No intervening click or explicit focus request should be necessary.
	tt.Type("New")
	tt.Frame()
	if got := e.Doc.Blocks[0].Text(); got != "New text" {
		t.Fatalf("typing after Escape replaced the wrong selection: %q", got)
	}
}

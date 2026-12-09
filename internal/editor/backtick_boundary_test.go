package editor

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// A backtick glued to a symbol run or CJK text must not turn the rest of the
// line into inline code.
func TestBacktickGluedToTextIsNotCode(t *testing.T) {
	newEd := func() (*Editor, *ui.Tester) {
		e := New("")
		tt := ui.NewTester(func() {
			c := ui.Current()
			View(e, Options{Width: c.Size().Get().Width, Theme: c.Theme()})
		}, 900, 650)
		tt.Frame()
		focus(e, tt)
		return e, tt
	}

	t.Run("glued backtick stays literal", func(t *testing.T) {
		e, tt := newEd()
		tt.Type("+260422+io`")
		tt.Type("x")
		tt.Frame()
		for _, r := range e.Doc.Blocks[0].Runs {
			if r.Style.Code {
				t.Fatalf("a glued backtick made inline code: %+v", e.Doc.Blocks[0].Runs)
			}
		}
	})

	t.Run("backtick after a space still opens code", func(t *testing.T) {
		e, tt := newEd()
		// Write the closing backtick first, then the opening one after a space,
		// as live inline code compiles when the opener is typed last.
		tt.Type("see code`")
		e.SetSelection(4, 4) // just before "code"
		tt.Frame()
		tt.Type("`")
		tt.Frame()
		hasCode := false
		for _, r := range e.Doc.Blocks[0].Runs {
			if r.Style.Code && r.Text == "code" {
				hasCode = true
			}
		}
		if !hasCode {
			t.Fatalf("inline code did not compile: %+v", e.Doc.Blocks[0].Runs)
		}
	})
}

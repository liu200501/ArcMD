package editor

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Typing "- [ ]" must make a task block however the brackets arrive: typed
// directly, or with a system input method that inserts "[]" on its own.
func TestTaskPrefixVariants(t *testing.T) {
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

	t.Run("typed", func(t *testing.T) {
		e, tt := newEd()
		for _, ch := range []string{"-", " ", "[", " ", "]"} {
			tt.Type(ch)
		}
		tt.Frame()
		if b := e.Doc.Blocks[0]; b.Kind != "task" || b.Checked || e.Text() != "" {
			t.Fatalf("typed -> kind=%s checked=%v text=%q", b.Kind, b.Checked, e.Text())
		}
	})

	t.Run("system auto-pairs the brackets", func(t *testing.T) {
		e, tt := newEd()
		// The input method hands over "[]" at once, as some do for "[".
		tt.Type("-")
		tt.Type(" ")
		tt.Type("[]")
		tt.Type(" ")
		tt.Frame()
		if b := e.Doc.Blocks[0]; b.Kind != "task" || b.Checked || e.Text() != "" {
			t.Fatalf("auto-paired -> kind=%s checked=%v text=%q", b.Kind, b.Checked, e.Text())
		}
	})
}

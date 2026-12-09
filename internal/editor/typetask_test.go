package editor

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func typeTaskTester(t *testing.T) (*Editor, *ui.Tester) {
	t.Helper()
	e := New("")
	tt := ui.NewTester(func() {
		c := ui.Current()
		View(e, Options{Width: c.Size().Get().Width, Theme: c.Theme()})
	}, 900, 650)
	tt.Frame()
	focus(e, tt)
	return e, tt
}

// Typing "- [ ]" character by character must make a task block, not leave the
// auto-paired "]" behind as "- [ ]]".
func TestTypeTaskPrefixLeavesNoStrayBracket(t *testing.T) {
	e, tt := typeTaskTester(t)
	for _, ch := range []string{"-", " ", "[", " ", "]"} {
		tt.Type(ch)
	}
	if got := e.Text(); got != "" {
		t.Fatalf("task prefix left text %q; want an empty task block", got)
	}
	b := e.Doc.Blocks[0]
	if b.Kind != "task" || b.Checked {
		t.Fatalf("block = %s checked=%v; want an unchecked task", b.Kind, b.Checked)
	}
	if len(e.pairs) != 0 {
		t.Fatalf("stale pairs survived the task prefix: %+v", e.pairs)
	}
	tt.Type("写周报")
	if got := e.Text(); got != "写周报" {
		t.Fatalf("text after the prefix = %q", got)
	}
	if b := e.Doc.Blocks[0]; b.Kind != "task" || b.Text() != "写周报" {
		t.Fatalf("block = %s %q", b.Kind, b.Text())
	}
}

// The same typed prefix before existing text converts that text to a task.
func TestTypeTaskPrefixBeforeTextLeavesNoStrayBracket(t *testing.T) {
	e, tt := typeTaskTester(t)
	tt.Type("写周报")
	e.SetSelection(0, 0)
	tt.Frame()
	for _, ch := range []string{"-", " ", "[", " ", "]"} {
		tt.Type(ch)
	}
	b := e.Doc.Blocks[0]
	if b.Kind != "task" || b.Text() != "写周报" {
		t.Fatalf("block = %s %q; want task %q", b.Kind, b.Text(), "写周报")
	}
}

// A shortcode-like run between plus signs must stay literal: only a closed
// ":name:" replaces, and only on a prefix match, so "+260422+io" is never
// taken for an emoji.
func TestShortcodeNeedsColonDelimiters(t *testing.T) {
	e := New("")
	emoji := func(typed string) []EmojiItem {
		var out []EmojiItem
		for _, it := range []EmojiItem{{"😄", "smile"}, {"👍", "+1"}} {
			if strings.HasPrefix(it.Name, strings.ToLower(typed)) {
				out = append(out, it)
			}
		}
		return out
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		View(e, Options{Width: c.Size().Get().Width, Theme: c.Theme(), EmojiSuggest: emoji})
	}, 900, 650)
	tt.Frame()
	focus(e, tt)
	tt.Type("【2026-04-22】+260422+io ")
	tt.Frame()
	if e.complete.open {
		t.Fatalf("a plus run opened emoji completion: %+v", e.complete.items)
	}
	if got := e.Text(); got != "【2026-04-22】+260422+io " {
		t.Fatalf("text = %q; want it literal", got)
	}
	tt.Type(":smile:")
	tt.Frame()
	if !strings.HasSuffix(e.Text(), "😄") {
		t.Fatalf("a real shortcode stopped completing: %q", e.Text())
	}
}

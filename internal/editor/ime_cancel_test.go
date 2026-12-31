package editor

import (
	"testing"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	"github.com/egoist/mygo/ui"
)

func TestCancelPreedit(t *testing.T) {
	for _, mode := range []string{"menu", "shortcut", "escape", "selection", "cell", "deletedRow", "empty", "commit", "system", "redo"} {
		t.Run(mode, func(t *testing.T) {
			const table = "text\n\n| A | B |\n|---|---|\n| a | b |\n| c | d |"
			md := "text"
			switch mode {
			case "cell", "deletedRow":
				md = table
			case "empty":
				md = ""
			}
			e, tt := newTester(md)
			focus(e, tt)
			e.SetSelection(0, 0)
			switch mode {
			case "selection":
				e.SetSelection(3, 1)
			case "cell":
				e.Engine.FocusBlock(e.Doc.Blocks[1].Children[1].Children[0].ID)
			case "deletedRow":
				id := e.Doc.Blocks[1].ID
				clickInputLine(t, e, tt, id, true, 1, 0)
				tt.Key(0, ui.KeyBackspace)
				tt.Frame()
				if len(e.Doc.Blocks[1].Children) != 2 {
					t.Fatal("row not deleted")
				}
				b, _ := tt.Find("文档")
				r, _, ok := e.BoundsForRange(ui.TextInputRange{Start: 1, End: 1})
				if !ok {
					t.Fatal("no paragraph")
				}
				tt.ClickAt(ui.Point{X: b.X + r.X + 1, Y: b.Y + r.Y + r.H/2})
			case "menu", "shortcut", "commit", "redo":
				tt.Type("!")
				if mode == "redo" {
					e.Undo()
				}
			}
			tt.Frame()
			before, anchor, caret := e.Doc.PlainText(), e.Anchor, e.Caret
			undo, redo := e.CanUndo(), e.CanRedo()
			calls := 0
			old := dismissCanceledIME
			t.Cleanup(func() { dismissCanceledIME = old })
			dismissCanceledIME = func() {
				calls++
				if _, active := e.MarkedRange(); active || e.Composing() || e.Doc.PlainText() != before {
					t.Error("native dismissal before restoring text and clearing mark")
				}
			}
			tt.Compose("pin", 3)
			if !e.Composing() {
				t.Fatal("no preedit")
			}
			switch mode {
			case "escape":
				// The native IME normally consumes Escape. Exercise the fallback when it reaches the editor.
				e.key(canvasinput.Event{Key: ui.KeyEscape}, nil, nil)
			case "shortcut":
				tt.Key(ui.Cmd, ui.KeyZ)
			case "system":
				tt.Compose("", 0)
			case "commit":
				tt.Type("拼")
				if !e.Command("undo", true) {
					t.Fatal("cannot undo committed text")
				}
			default:
				if !e.Command("undo", false) || !e.Composing() || calls != 0 {
					t.Fatal("menu query must enable undo without ending preedit")
				}
				if !e.Command("undo", true) {
					t.Fatal("undo not handled")
				}
			}
			tt.Frame()
			if e.Composing() || e.Doc.PlainText() != before || e.Anchor != anchor || e.Caret != caret || e.tableHint.ok {
				t.Fatalf("unexpected cancellation state: %q %d:%d composing=%v", e.Doc.PlainText(), e.Anchor, e.Caret, e.Composing())
			}
			want := 1
			if mode == "system" || mode == "commit" {
				want = 0
			}
			if calls != want {
				t.Fatalf("native dismissals = %d, want %d", calls, want)
			}
			if mode != "commit" && (e.CanUndo() != undo || e.CanRedo() != redo) {
				t.Fatal("preedit cancellation changed history")
			}
			switch mode {
			case "deletedRow":
				if !e.Command("undo", true) || len(e.Doc.Blocks[1].Children) != 3 || calls != 1 {
					t.Fatal("second undo should restore only the row")
				}
			case "redo":
				if !e.Command("redo", true) || e.Doc.PlainText() != "!text" || calls != 1 {
					t.Fatal("redo lost after cancellation")
				}
			case "empty":
				if e.Command("undo", false) {
					t.Fatal("empty history enabled after cancellation")
				}
			case "cell":
				tt.Type("X")
				if got := e.Doc.Blocks[1].Children[1].Children[0].Text(); got != "Xa" {
					t.Fatalf("cell: %q", got)
				}
			case "shortcut", "menu":
				tt.Compose("xin", 3)
				tt.Type("新")
				if got := e.Doc.PlainText(); got != "!新text" {
					t.Fatalf("fresh composition: %q", got)
				}
			}
		})
	}
}

// A press while an input method composes keeps the letters where they are, and
// ends the composition there too: it would put them in again at the new place.
func TestPressEndsPreedit(t *testing.T) {
	for _, button := range []string{"left", "right"} {
		t.Run(button, func(t *testing.T) {
			e, tt := newTester("one\n\ntwo")
			focus(e, tt)
			e.SetSelection(7, 7)
			tt.Frame()
			calls := 0
			old := dismissCanceledIME
			t.Cleanup(func() { dismissCanceledIME = old })
			dismissCanceledIME = func() {
				calls++
				if _, active := e.MarkedRange(); active || e.Doc.PlainText() != "one\ntwoce'shi" {
					t.Errorf("told before the text was left: %q", e.Doc.PlainText())
				}
			}
			tt.Compose("ce'shi", 6)
			b, _ := tt.Find("文档")
			r, _, ok := e.BoundsForRange(ui.TextInputRange{Start: 0, End: 0})
			if !ok {
				t.Fatal("no paragraph")
			}
			at := ui.Point{X: b.X + r.X + 1, Y: b.Y + r.Y + r.H/2}
			press := func() {
				if button == "left" {
					tt.ClickAt(at)
				} else {
					e.handleContextMenuPress(at.X-b.X, at.Y-b.Y)
				}
				tt.Frame()
			}
			press()
			if calls != 1 || e.Doc.PlainText() != "one\ntwoce'shi" || e.Caret != 0 {
				t.Fatalf("told %d times, text %q, caret %d", calls, e.Doc.PlainText(), e.Caret)
			}
			press()
			if calls != 1 {
				t.Fatal("told again with nothing composed")
			}
		})
	}
}

// A command of the native menus, as Command-B is, keeps the letters an input
// method composes and ends the composition: it would put its word in after them.
func TestMenuCommandEndsPreedit(t *testing.T) {
	for _, name := range []string{"bold", "selectAll"} {
		e, tt := newTester("one")
		focus(e, tt)
		e.SetSelection(3, 3)
		tt.Frame()
		calls := 0
		t.Cleanup(StubIMEDismissal(func() { calls++ }))
		tt.Compose("jia", 3)
		if !e.Command(name, false) || !e.Composing() || calls != 0 {
			t.Fatalf("%s: asking about the command ended the composition", name)
		}
		e.Command(name, true)
		if e.Composing() || e.Doc.PlainText() != "onejia" || calls != 1 {
			t.Fatalf("%s: composing %v, text %q, told %d times", name, e.Composing(), e.Doc.PlainText(), calls)
		}
	}
}

// Another document takes the place of the one an input method writes in. The word
// it composes goes on in the place of what is selected there, and is a step of its
// own to undo.
func TestSuspendEditing(t *testing.T) {
	const was, now = "one\n\ntwo three\n\nfour", "new\n\none\n\ntwo three\n\nfour" // with 4 more before "one"
	for _, tc := range []struct {
		name          string
		anchor, caret int
		want          string
	}{
		{"behind a word", 7, 7, "new\none\ntwo拼 three\nfour"},
		{"in the place of words", 4, 7, "new\none\n拼 three\nfour"},
		{"in the place of words selected backwards", 7, 4, "new\none\n拼 three\nfour"},
		{"in the place of paragraphs", 2, 15, "new\non拼our"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, tt := newTester(was)
			focus(e, tt)
			e.SetSelection(tc.anchor, tc.caret)
			tt.Frame()
			told := 0
			t.Cleanup(StubIMEDismissal(func() { told++ }))
			tt.Compose("pin", 2)
			resume := e.SuspendEditing()
			if r := e.Selection().Range; e.Composing() || e.Doc.PlainText() != "one\ntwo three\nfour" || r.Start != min(tc.anchor, tc.caret) || r.End != max(tc.anchor, tc.caret) {
				t.Fatalf("suspended it is %q with %v selected, composing %v", e.Doc.PlainText(), r, e.Composing())
			}
			e.Engine.Load(ImportMarkdown(now))
			e.SetSelection(tc.anchor+4, tc.caret+4)
			resume()
			tt.Frame()
			mark, ok := e.MarkedRange()
			if text, _ := e.TextForRange(mark); !ok || text != "pin" || e.Caret != mark.Start+2 || told != 0 {
				t.Fatalf("it goes on with %q and the caret at %d of it, told to stop %d times", text, e.Caret-mark.Start, told)
			}
			tt.Compose("pin'yin", 7)
			tt.Type("拼")
			if got := e.Doc.PlainText(); got != tc.want {
				t.Errorf("the text is %q", got)
			}
			e.Undo()
			if got := e.Doc.PlainText(); got != "new\none\ntwo three\nfour" || e.CanUndo() {
				t.Errorf("undone it is %q, with more to undo: %v", got, e.CanUndo())
			}
		})
	}

	// A word that was there is only marked. It is marked again if it is still
	// the word, and otherwise there is nothing to go on with.
	for _, there := range []bool{true, false} {
		e, tt := newTester(was)
		focus(e, tt)
		e.SetSelection(7, 7)
		two := ui.TextInputRange{Start: 4, End: 7}
		e.SetMarkedText(&two, "two", ui.TextInputRange{Start: 3, End: 3})
		resume := e.SuspendEditing()
		if there {
			e.Engine.Load(ImportMarkdown(now))
			e.SetSelection(8, 11)
		} else {
			e.Engine.Load(ImportMarkdown("new\n\none"))
			e.SetSelection(7, 7)
		}
		resume()
		mark, ok := e.MarkedRange()
		if ok != there || ok && mark != (ui.TextInputRange{Start: 8, End: 11}) || e.Anchor != e.Caret || e.CanUndo() {
			t.Errorf("there %v: %v is marked, %v, with the caret at %d:%d", there, mark, ok, e.Anchor, e.Caret)
		}
	}
}

// The second row that is selected may not be the second one of another document.
func TestSuspendEditingLetsGoOfRows(t *testing.T) {
	const table = "| A | B |\n|---|---|\n| a | b |\n| c | d |\n"
	e, tt := newTester(table)
	focus(e, tt)
	clickInputLine(t, e, tt, e.Doc.Blocks[0].ID, true, 1, 0)
	if !e.tableSel.ok {
		t.Fatal("no row is selected")
	}
	resume := e.SuspendEditing()
	next := ImportMarkdown("| A | B |\n|---|---|\n| new | row |\n| a | b |\n| c | d |\n")
	next.Blocks[0].ID = e.Doc.Blocks[0].ID
	e.Engine.Load(next)
	resume()
	tt.Frame()
	tt.Key(0, ui.KeyDelete)
	tt.Frame()
	if n := len(e.Doc.Blocks[0].Children); n != 4 {
		t.Errorf("a row went, %d are left", n)
	}
}

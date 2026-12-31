package editor

import (
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/egoist/mygo/ui"
)

// Each revealed slash takes one visual UTF-16 position, but no document space.
func checkEscapeLine(t *testing.T, e *Editor, tt *ui.Tester, counts ...int) {
	t.Helper()
	tt.Frame()
	for i, want := range counts {
		row := e.rows[i]
		n := document.Len(row.leaf.Block.Text())
		if got := row.layout.visual(n, false) - n; got != want {
			t.Fatalf("row %d %q at caret %d: got %d extra characters, want %d", i, row.leaf.Block.Text(), e.Caret, got, want)
		}
	}
}

func TestEscapeLineRevisit(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	typeKeys(tt, `\# demo`)
	checkEscapeLine(t, e, tt, 1)
	tt.Key(0, ui.KeyEnter)
	typeKeys(tt, `\*`)
	checkEscapeLine(t, e, tt, 0, 1)
	tt.Key(0, ui.KeyEnter)
	checkEscapeLine(t, e, tt, 0, 0, 0)
	rev := e.Revision()
	tt.Key(0, ui.KeyUp)
	checkEscapeLine(t, e, tt, 0, 1, 0)
	if e.Revision() != rev || e.Text() != "# demo\n*\n" {
		t.Fatal("navigation changed the document")
	}
	tt.Key(0, ui.KeyEnd)
	typeKeys(tt, " 123")
	checkEscapeLine(t, e, tt, 0, 1, 0)
	if b := e.Doc.Blocks[1]; b.Kind != "paragraph" || b.Text() != "* 123" {
		t.Fatalf("revisited marker became %s %q", b.Kind, b.Text())
	}
	tt.Key(0, ui.KeyUp)
	checkEscapeLine(t, e, tt, 1, 0, 0)

}

func TestEscapeLineCaret(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	typeKeys(tt, `😀\*`)
	checkEscapeLine(t, e, tt, 1)
	x := func() float32 {
		tt.Frame()
		r, _, ok := e.BoundsForRange(e.Selection().Range)
		if !ok {
			t.Fatal("missing caret")
		}
		return r.X
	}
	after := x()
	tt.Key(0, ui.KeyLeft)
	inner := x()
	tt.Key(0, ui.KeyLeft)
	before := x()
	if !(before < inner && inner < after) || e.Caret != 2 {
		t.Fatalf("positions %f %f %f caret %d", before, inner, after, e.Caret)
	}
	tt.Key(0, ui.KeyRight)
	if x() != inner {
		t.Fatal("could not go back inside escape")
	}
	tt.Key(0, ui.KeyBackspace)
	checkEscapeLine(t, e, tt, 0)
	if e.Text() != "😀*" {
		t.Fatal("backspace ate visible text")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	checkEscapeLine(t, e, tt, 1)
	tt.Key(0, ui.KeyRight)
	tt.Type("字")
	if e.Text() != `😀\字*` {
		t.Fatalf("insert inside pair: %q", e.Text())
	}
	checkEscapeLine(t, e, tt, 0)
	tt.Key(ui.Cmd, ui.KeyZ)
	checkEscapeLine(t, e, tt, 1)
	tt.Type("前")
	checkEscapeLine(t, e, tt, 1)
	if e.Text() != "😀前*" {
		t.Fatal(e.Text())
	}
}

func TestEscapeLineSplitAndJoin(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	typeKeys(tt, "\\# 😀\\*")
	checkEscapeLine(t, e, tt, 2)
	e.SetSelection(4, 4)
	tt.Key(0, ui.KeyEnter)
	checkEscapeLine(t, e, tt, 0, 1)
	tt.Key(0, ui.KeyBackspace)
	checkEscapeLine(t, e, tt, 2)
	tt.Key(ui.Shift, ui.KeyEnter)
	checkEscapeLine(t, e, tt, 1)
	if got := e.rows[0].layout.slashes[0].offset; got != 5 {
		t.Fatalf("wrong line %d", got)
	}
	e.SetSelection(0, 0)
	checkEscapeLine(t, e, tt, 1)
	if got := e.rows[0].layout.slashes[0].offset; got != 0 {
		t.Fatal(got)
	}
	e.SetSelection(0, e.Len())
	checkEscapeLine(t, e, tt, 0)
}

func TestEscapeLineImport(t *testing.T) {
	e, tt := newTester("\\# demo\n\n😀\\* 123\n\nplain #")
	focus(e, tt)
	e.SetSelection(0, 0)
	checkEscapeLine(t, e, tt, 1, 0, 0)
	e.SetSelection(8, 8)
	checkEscapeLine(t, e, tt, 0, 1, 0)
	e.SetSelection(e.Len(), e.Len())
	checkEscapeLine(t, e, tt, 0, 0, 0)
}

func TestEscapeLineClickAndIME(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	typeKeys(tt, `\*`)
	checkEscapeLine(t, e, tt, 1)
	row := e.rows[0]
	c := row.layout.TextLayout.Caret(1)
	tt.ClickAt(ui.Point{X: row.x + c.X, Y: row.y + c.Y + c.H/2})
	if !e.insideEscape() {
		t.Fatalf("click missed slash at %d", e.Caret)
	}
	tt.Compose("zi", 2)
	if e.Text() != "*" || e.displayText() != `\zi*` {
		t.Fatalf("preedit: %q committed %q", e.displayText(), e.Text())
	}
	tt.Type("字")
	if e.Text() != `\字*` {
		t.Fatalf("commit: %q", e.Text())
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	checkEscapeLine(t, e, tt, 1)
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyEnter)
	checkEscapeLine(t, e, tt, 0, 0)
	if e.Text() != "\\\n*" {
		t.Fatal(e.Text())
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	checkEscapeLine(t, e, tt, 1)
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyDelete)
	if e.Text() != `\` {
		t.Fatal(e.Text())
	}
	tt.Type("#")
	checkEscapeLine(t, e, tt, 1)
	if e.Text() != "#" {
		t.Fatal(e.Text())
	}
}

func TestEscapeLineRoundTrip(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	typeKeys(tt, "\\# 中文😀 \\`dw12pom")
	checkEscapeLine(t, e, tt, 2)
	md := ExportMarkdown(e.Committed())
	rev := e.Revision()
	e.SetSelection(0, e.Len())
	checkEscapeLine(t, e, tt, 0)
	if e.SelectedText() != "# 中文😀 `dw12pom" || md != ExportMarkdown(e.Committed()) || rev != e.Revision() {
		t.Fatal("markers affected selection or export")
	}
	e, tt = newTester(md)
	focus(e, tt)
	checkEscapeLine(t, e, tt, 2)
	e.SetReadOnly(true)
	checkEscapeLine(t, e, tt, 0)
	e.SetReadOnly(false)
	checkEscapeLine(t, e, tt, 2)
	e.blur()
	e.invalidate()
	checkEscapeLine(t, e, tt, 0)
}

func TestEscapeLineReinsertSlash(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	typeKeys(tt, `\#`)
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyBackspace)
	checkEscapeLine(t, e, tt, 0)
	tt.Type(`\`)
	checkEscapeLine(t, e, tt, 1)
	if !e.insideEscape() || e.showingEscape() {
		t.Fatal("expected the caret between the restored slash and the hash")
	}
	checkBackslashExport(t, e.Committed(), "\\#\n")
	tt.Key(ui.Cmd, ui.KeyZ)
	checkEscapeLine(t, e, tt, 0)
	e.Redo()
	checkEscapeLine(t, e, tt, 1)
	tt.Key(0, ui.KeyEnd)
	typeKeys(tt, " title")
	checkBackslashExport(t, e.Committed(), "\\# title\n")
}

func TestEscapeLinePaste(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	tt.SetClipboard(`\#`)
	tt.Key(ui.Cmd, ui.KeyV)
	checkEscapeLine(t, e, tt, 1)
	checkBackslashExport(t, e.Committed(), "\\#\n")
	tt.Key(ui.Cmd, ui.KeyZ)
	if e.Text() != "" {
		t.Fatal("paste was not a single undo step")
	}
	e.Redo()
	checkEscapeLine(t, e, tt, 1)
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyV)
	if e.Text() != `\#` {
		t.Fatal("paste as plain text consumed a literal slash")
	}
}

func TestEscapeLinePasteInPath(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	tt.Type(`C:\Users`)
	tt.SetClipboard(`\#`)
	tt.Key(ui.Cmd, ui.KeyV)
	checkEscapeLine(t, e, tt, 0)
	if e.Text() != `C:\Users\#` {
		t.Fatalf("changed a path to %q", e.Text())
	}
}

func TestEscapeLinePasteInsideFormatting(t *testing.T) {
	e, tt := newTester("**😀B**")
	focus(e, tt)
	e.SetSelection(2, 2)
	tt.SetClipboard(`\*`)
	tt.Key(ui.Cmd, ui.KeyV)
	b := e.Doc.Blocks[0]
	if b.Text() != "😀*B" || len(b.Runs) != 1 || !b.Runs[0].Style.Bold {
		t.Fatalf("paste split formatting: %+v", b.Runs)
	}
	if len(b.MarkdownEscapes) != 1 || b.MarkdownEscapes[0] != len("😀") {
		t.Fatalf("misplaced escape: %v", b.MarkdownEscapes)
	}
}

func TestEscapeLinePasteOverSameCharacter(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	tt.Type("#")
	e.SetSelection(0, 1)
	tt.SetClipboard(`\#`)
	tt.Key(ui.Cmd, ui.KeyV)
	checkEscapeLine(t, e, tt, 1)
	if e.Anchor != 1 || e.Caret != 1 {
		t.Fatalf("expected the caret after the hash, got %d..%d", e.Anchor, e.Caret)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if e.Text() != "#" || len(e.Doc.Blocks[0].MarkdownEscapes) != 0 {
		t.Fatalf("undo should restore the unescaped hash, got %q", e.Text())
	}
	e.Redo()
	checkEscapeLine(t, e, tt, 1)
	checkBackslashExport(t, e.Committed(), "\\#\n")
}

func TestEscapeLinePasteMarkers(t *testing.T) {
	for _, tc := range []struct{ input, visible, saved string }{
		{"\\#\n", "#", "\\#\n"},
		{"\\# Title", "# Title", "\\# Title\n"},
		{"\\- item", "- item", "\\- item\n"},
		{"12\\. 中文😀", "12. 中文😀", "12\\. 中文😀\n"},
		{"1\\. item", "1. item", "1\\. item\n"},
		{"\\> quote\r\n", "> quote", "\\> quote\n"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			e, tt := newTester("")
			focus(e, tt)
			tt.SetClipboard(tc.input)
			tt.Key(ui.Cmd, ui.KeyV)
			if got := e.Text(); got != tc.visible {
				t.Fatalf("got %q, want %q", got, tc.visible)
			}
			checkBackslashExport(t, e.Committed(), tc.saved)
			tt.Key(ui.Cmd, ui.KeyZ)
			if e.Text() != "" {
				t.Fatal("paste did not undo in one step")
			}
			e.Redo()
			checkBackslashExport(t, e.Committed(), tc.saved)
		})
	}
}

func TestEscapeLinePasteLiteral(t *testing.T) {
	for _, text := range []string{"a\\.b\\*c", "C:\\_work\\-x", "foo \\# bar", "1.2\\.3", "\\-not a list", "\\#fragment"} {
		e, tt := newTester("")
		focus(e, tt)
		tt.SetClipboard(text)
		tt.Key(ui.Cmd, ui.KeyV)
		if got := e.Text(); got != text {
			t.Errorf("pasted %q as %q", text, got)
		}
	}
}

func TestEscapeLinePasteUNC(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	tt.SetClipboard("\\\\")
	tt.Key(ui.Cmd, ui.KeyV)
	typeKeys(tt, "server")
	if got := e.Text(); got != "\\\\server" {
		t.Fatalf("UNC path became %q", got)
	}
}

func TestEscapeLinePasteOverNumberedText(t *testing.T) {
	e, tt := newTester("😀12. item")
	focus(e, tt)
	e.SetSelection(2, 10)
	tt.SetClipboard("12\\. item")
	tt.Key(ui.Cmd, ui.KeyV)
	b := e.Doc.Blocks[0]
	if b.Text() != "😀12. item" || len(b.MarkdownEscapes) != 1 || b.MarkdownEscapes[0] != len("😀12") {
		t.Fatalf("text %q, escapes %v", b.Text(), b.MarkdownEscapes)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if e.Text() != "😀12. item" || len(e.Doc.Blocks[0].MarkdownEscapes) != 0 {
		t.Fatal("undo did not restore literal text")
	}
}

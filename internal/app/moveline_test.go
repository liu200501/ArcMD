package app

import (
	"slices"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

func TestApplySourceMoveLines(t *testing.T) {
	// Single line move up & down with Unicode runes.
	text := "第一行\n😀第二行\n第三行"
	// Caret after "😀" on line 2 (rune index: 3 + 1 + 1 = 5).
	s, e, rep, ns, ne, ok := applySourceMoveLines(text, 5, 5, -1)
	if !ok {
		t.Fatal("move up returned ok=false")
	}
	got := string([]rune(text)[:s]) + rep + string([]rune(text)[e:])
	want := "😀第二行\n第一行\n第三行"
	if got != want || ns != 1 || ne != 1 {
		t.Fatalf("move up = %q sel=(%d,%d), want %q sel=(1,1)", got, ns, ne, want)
	}

	// Top boundary no-op.
	if _, _, _, _, _, ok := applySourceMoveLines(got, 1, 1, -1); ok {
		t.Fatal("expected top boundary no-op")
	}

	// Multi-line selection ending right at column 0 of line 3 moves only lines 1..2.
	// Line 1 "aaa\n" (0..4), line 2 "bbb\n" (4..8), line 3 "ccc" (8..11).
	src := "aaa\nbbb\nccc"
	s, e, rep, ns, ne, ok = applySourceMoveLines(src, 0, 8, 1)
	if !ok {
		t.Fatal("multi-line move down returned ok=false")
	}
	got = string([]rune(src)[:s]) + rep + string([]rune(src)[e:])
	want = "ccc\naaa\nbbb"
	if got != want || ns != 4 || ne != 11 {
		t.Fatalf("multi-line move down = %q sel=(%d,%d), want %q sel=(4,11)", got, ns, ne, want)
	}

	// Bottom boundary no-op.
	if _, _, _, _, _, ok := applySourceMoveLines(got, 4, 11, 1); ok {
		t.Fatal("expected bottom boundary no-op")
	}
}

func TestMoveLineShortcutsInAppRichSourceAndCustomBindings(t *testing.T) {
	a, tt := newTestApp(t)
	raw := "first line\n\nsecond line\n\nthird line"
	if err := vault.Write(root(a), "MoveLines.md", raw); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("MoveLines.md")
	tt.Frame()

	// 1. Rich text mode: Alt+Up moves "second line" above "first line".
	a.doc.ed.Focus()
	l1 := a.doc.ed.Engine.LeafAtIndex(1)
	a.doc.ed.SetSelection(l1.Start+3, l1.Start+3)
	tt.Frame()
	tt.Key(ui.Alt, ui.KeyUp)
	tt.Frame()
	gotBlocks := []string{
		a.doc.ed.Doc.Blocks[0].Text(),
		a.doc.ed.Doc.Blocks[1].Text(),
		a.doc.ed.Doc.Blocks[2].Text(),
	}
	if !slices.Equal(gotBlocks, []string{"second line", "first line", "third line"}) {
		t.Fatalf("rich mode Alt+Up blocks = %q", gotBlocks)
	}
	if !a.doc.dirty() {
		t.Fatal("rich mode Alt+Up did not mark doc dirty")
	}
	// Undo restores original order cleanly.
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if a.doc.ed.Doc.Blocks[0].Text() != "first line" {
		t.Fatalf("rich mode undo failed: blocks[0]=%q", a.doc.ed.Doc.Blocks[0].Text())
	}

	// 2. Source mode: Alt+Down / Alt+Up move physical lines and support Cmd+Z undo.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	if !a.doc.source {
		t.Fatal("failed to enter source mode")
	}
	if err := tt.Click("Markdown 源码编辑器"); err != nil {
		t.Fatal(err)
	}
	// Replace with clean 3-line source to test deterministic line swaps.
	tt.Key(ui.Cmd, ui.KeyA)
	tt.SetClipboard("line1\nline2\nline3")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	// Caret is at end of "line3"; press Alt+Up to move "line3" above "line2".
	tt.Key(ui.Alt, ui.KeyUp)
	tt.Frame()
	if a.doc.preview != "line1\nline3\nline2" {
		t.Fatalf("source mode Alt+Up = %q, want %q", a.doc.preview, "line1\nline3\nline2")
	}
	// Press Alt+Up again to reach the top, then one more time (boundary no-op).
	tt.Key(ui.Alt, ui.KeyUp)
	tt.Key(ui.Alt, ui.KeyUp)
	tt.Frame()
	if a.doc.preview != "line3\nline1\nline2" {
		t.Fatalf("source mode 2x Alt+Up = %q, want %q", a.doc.preview, "line3\nline1\nline2")
	}
	// Press Alt+Down moves "line3" back to line 2.
	tt.Key(ui.Alt, ui.KeyDown)
	tt.Frame()
	if a.doc.preview != "line1\nline3\nline2" {
		t.Fatalf("source mode Alt+Down = %q, want %q", a.doc.preview, "line1\nline3\nline2")
	}
	// Single Cmd+Z undoes the last move in source mode.
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if a.doc.preview != "line3\nline1\nline2" {
		t.Fatalf("source mode Cmd+Z = %q, want %q", a.doc.preview, "line3\nline1\nline2")
	}

	// 3. Rebinding move-line-down applies to source mode as well as rich mode.
	customDown := editor.Combo{Mods: ui.Ctrl | ui.Shift, Key: ui.KeyDown}
	if !a.rebind("move-line-down", &customDown) {
		t.Fatal("rebind move-line-down failed")
	}
	tt.Frame()
	// Old Alt+Down no longer moves line3; new Ctrl+Shift+Down does.
	tt.Key(ui.Alt, ui.KeyDown)
	tt.Frame()
	if a.doc.preview != "line3\nline1\nline2" {
		t.Fatalf("old Alt+Down still fired in source mode after rebind: %q", a.doc.preview)
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyDown)
	tt.Frame()
	if a.doc.preview != "line1\nline3\nline2" {
		t.Fatalf("rebound Ctrl+Shift+Down did not move line in source mode: %q", a.doc.preview)
	}

	// 4. ReadOnly prevents source mode move-line edits.
	a.doc.ed.SetReadOnly(true)
	a.modelChanged()
	tt.Frame()
	tt.Key(ui.Alt, ui.KeyUp)
	tt.Frame()
	if a.doc.preview != "line1\nline3\nline2" {
		t.Fatalf("ReadOnly allowed source move-line edit: %q", a.doc.preview)
	}

	// 5. Translations exist for English and Traditional Chinese fallback.
	prevLang := i18n.Language()
	defer i18n.SetLanguage(prevLang)
	i18n.SetLanguage("en")
	if i18n.T("上移行") != "Move Line Up" || i18n.T("下移行") != "Move Line Down" {
		t.Fatalf("en i18n mismatch: up=%q down=%q", i18n.T("上移行"), i18n.T("下移行"))
	}
	i18n.SetLanguage("zh-Hant")
	if i18n.T("上移行") != "上移行" || i18n.T("下移行") != "下移行" {
		t.Fatalf("zh-Hant i18n mismatch: up=%q down=%q", i18n.T("上移行"), i18n.T("下移行"))
	}
}

func TestSourceMoveLinesRetainsBackwardSelection(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	if err := tt.Click("Markdown 源码编辑器"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.SetClipboard("one\ntwo\nabc")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyLeft)
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyLeft)
	tt.Frame()
	d := a.doc
	if d.sourceCaret != 9 || d.sourceSelStart != 9 || d.sourceSelEnd != 11 {
		t.Fatalf("expected backward selection over bc, got %d..%d caret %d", d.sourceSelStart, d.sourceSelEnd, d.sourceCaret)
	}
	tt.Key(ui.Alt, ui.KeyUp)
	tt.Frame()
	if d.preview != "one\nabc\ntwo" || d.sourceSelStart != 5 || d.sourceSelEnd != 7 || d.sourceCaret != 5 {
		t.Fatalf("moved selection in %q = %d..%d caret %d", d.preview, d.sourceSelStart, d.sourceSelEnd, d.sourceCaret)
	}
	// Extending to the left must select all of abc, not shrink bc to b.
	tt.Key(ui.Shift, ui.KeyLeft)
	tt.Frame()
	if d.sourceSelStart != 4 || d.sourceSelEnd != 7 {
		t.Fatalf("extended selection = %d..%d, want 4..7", d.sourceSelStart, d.sourceSelEnd)
	}
}

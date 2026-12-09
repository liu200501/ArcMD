package editor

import (
	"runtime"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/egoist/mygo/ui"
)

func TestEditorDoesNotSwallowArrowWithUnexpectedMods(t *testing.T) {
	doc := document.New()
	doc.Blocks = []*document.Block{document.NewBlock("paragraph", "hello world")}
	e := FromOwnedDocument(doc)
	e.SetSelection(5, 5)

	ignored := []Combo{
		{ui.Ctrl | ui.Alt, ui.KeyLeft},
		{ui.Ctrl | ui.Alt, ui.KeyRight},
		{ui.Ctrl | ui.Alt, ui.KeyUp},
		{ui.Ctrl | ui.Alt, ui.KeyDown},
		{ui.Cmd | ui.Alt, ui.KeyLeft},
		{ui.Cmd | ui.Alt, ui.KeyRight},
		{ui.Cmd | ui.Alt, ui.KeyUp},
		{ui.Cmd | ui.Alt, ui.KeyDown},
		{ui.Ctrl | ui.Alt, ui.KeyBackspace},
		{ui.Ctrl | ui.Alt, ui.KeyDelete},
		{ui.Ctrl | ui.Alt, ui.KeyEnter},
		{ui.Ctrl | ui.Alt, ui.KeyHome},
		{ui.Ctrl | ui.Alt, ui.KeyEnd},
	}
	for _, c := range ignored {
		if e.key(canvasinput.Event{Kind: canvasinput.KeyDown, Mods: c.Mods, Key: c.Key}, nil, nil) {
			t.Fatalf("editor swallowed key %+v with unexpected modifiers", c)
		}
		if e.Caret != 5 {
			t.Fatalf("key %+v moved caret to %d, want 5", c, e.Caret)
		}
	}

	if !e.key(canvasinput.Event{Kind: canvasinput.KeyDown, Mods: 0, Key: ui.KeyLeft}, nil, nil) || e.Caret != 4 {
		t.Fatalf("plain KeyLeft failed: caret=%d", e.Caret)
	}
	if !e.key(canvasinput.Event{Kind: canvasinput.KeyDown, Mods: ui.Shift, Key: ui.KeyRight}, nil, nil) || e.Caret != 5 || e.Anchor != 4 {
		t.Fatalf("Shift+KeyRight failed: anchor=%d caret=%d", e.Anchor, e.Caret)
	}
}

func TestComboLabel(t *testing.T) {
	c := Combo{Mods: ui.Ctrl | ui.Shift, Key: ui.KeyK}
	if got := c.label(true); got != "⌃⇧K" {
		t.Errorf("darwin label = %q, want %q", got, "⌃⇧K")
	}
	if got := c.label(false); got != "Ctrl+Shift+K" {
		t.Errorf("non-darwin label = %q, want %q", got, "Ctrl+Shift+K")
	}
	up := Combo{Mods: ui.Ctrl | ui.Alt, Key: ui.KeyUp}
	if got := up.label(false); got != "Ctrl+Alt+Up" {
		t.Errorf("non-darwin arrow label = %q, want %q", got, "Ctrl+Alt+Up")
	}
	cmd := Combo{Mods: ui.Cmd | ui.Shift, Key: ui.KeyK}
	want := "Ctrl+Shift+K"
	if runtime.GOOS == "darwin" {
		want = "⇧⌘K"
	}
	if got := cmd.Label(); got != want {
		t.Errorf("Combo.Label() = %q, want %q", got, want)
	}
	if got := cmd.String(); got != "Cmd+Shift+K" {
		t.Errorf("Combo.String() = %q, want %q", got, "Cmd+Shift+K")
	}
}

package editor

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// After a centered paragraph is split with Enter, the new empty line inherits
// the centering; pressing Backspace at its start clears that inherited
// alignment before merging, so center can be canceled from the keyboard.
func TestBackspaceClearsInheritedCenterAlignment(t *testing.T) {
	e, tt := newTester("正文")
	focus(e, tt)

	e.Engine.Align("center")
	tt.Frame()
	if e.Doc.Blocks[0].Align != "center" {
		t.Fatalf("setup: first block align = %q", e.Doc.Blocks[0].Align)
	}

	e.SetSelection(e.Len(), e.Len())
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	if len(e.Doc.Blocks) != 2 {
		t.Fatalf("Enter produced %d blocks; want 2", len(e.Doc.Blocks))
	}
	if e.Doc.Blocks[1].Align != "center" {
		t.Fatalf("new line align = %q; want inherited center", e.Doc.Blocks[1].Align)
	}

	// Backspace at the start of the new empty line clears the inherited center
	// instead of merging the lines.
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if len(e.Doc.Blocks) != 2 {
		t.Fatalf("Backspace merged the lines (%d blocks); want the line kept", len(e.Doc.Blocks))
	}
	if e.Doc.Blocks[1].Align != "" {
		t.Fatalf("Backspace left align = %q; want it cleared", e.Doc.Blocks[1].Align)
	}
}

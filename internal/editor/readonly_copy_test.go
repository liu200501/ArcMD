package editor

import (
	"testing"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// Copying while editing keeps the rich fragment, Markdown and HTML formats;
// copying the same selection from a read-only page yields plain text only so
// no styling travels to other apps.
func TestReadOnlyCopyIsPlainEditingCopyKeepsFormat(t *testing.T) {
	e, tt := newTester("**加粗** 普通")
	focus(e, tt)
	e.SetSelection(0, e.Len())
	tt.Frame()

	tt.Key(ui.Cmd, ui.KeyC)
	if b, err := tt.ClipboardData().Read(fragmentFormat); err != nil || len(b) == 0 {
		t.Fatal("editing copy should keep the ArcMD rich fragment")
	}

	e.SetReadOnly(true)
	tt.Frame()
	e.SetSelection(0, e.Len())
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyC)

	data := tt.ClipboardData()
	if b, err := data.Read(fragmentFormat); err == nil && len(b) > 0 {
		t.Fatal("read-only copy must not carry the rich fragment")
	}
	if b, err := data.Read(transfer.Markdown); err == nil && len(b) > 0 {
		t.Fatal("read-only copy must not carry Markdown formatting")
	}
	if b, err := data.Read(transfer.HTML); err == nil && len(b) > 0 {
		t.Fatal("read-only copy must not carry HTML formatting")
	}
	if got := tt.Clipboard(); got == "" {
		t.Fatal("read-only copy produced no text")
	}
}

package editor

import (
	"testing"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	"github.com/egoist/mygo/ui"
)

// A single click anywhere on a task row toggles it; a double click enters the
// text to edit instead of toggling twice.
func TestTaskRowClickTogglesDoubleClickEdits(t *testing.T) {
	e, tt := newTester("- [ ] 写周报")
	focus(e, tt)
	tt.Frame()

	r := e.rows[0]
	cx, cy := r.x+40, r.rect.Y+r.rect.H/2
	tt.ClickAt(ui.Point{X: cx, Y: cy})
	tt.Frame()
	if !e.Doc.Blocks[0].Checked {
		t.Fatal("a single click on the row did not check the task")
	}

	tt.ClickAt(ui.Point{X: cx, Y: cy})
	tt.Frame()
	if e.Doc.Blocks[0].Checked {
		t.Fatal("a second single click did not uncheck the task")
	}

	before := e.Doc.Blocks[0].Checked
	tt.ClickAt(ui.Point{X: cx, Y: cy})
	tt.ClickAt(ui.Point{X: cx, Y: cy})
	tt.Frame()
	if e.Doc.Blocks[0].Checked != before {
		t.Fatal("a double click toggled the task; it should edit instead")
	}
	if e.Anchor != e.Caret {
		t.Fatal("a double click left a selection; it should place a caret to edit")
	}
}

// Dragging across a task's words selects them without toggling the task.
func TestTaskRowDragSelectsWithoutToggling(t *testing.T) {
	e, tt := newTester("- [ ] 写周报")
	focus(e, tt)
	tt.Frame()

	r := e.rows[0]
	y := r.rect.Y + r.rect.H/2
	noop := func() string { return "" }
	write := func(string) {}
	e.input(canvasinput.Event{Kind: canvasinput.PointerDown, X: r.x + 20, Y: y, Button: 0}, noop, write, nil)
	e.input(canvasinput.Event{Kind: canvasinput.PointerMove, X: r.x + 90, Y: y, Button: 0}, noop, write, nil)
	e.input(canvasinput.Event{Kind: canvasinput.PointerUp, X: r.x + 90, Y: y, Button: 0}, noop, write, nil)
	tt.Frame()
	if e.Doc.Blocks[0].Checked {
		t.Fatal("dragging to select toggled the task")
	}
	if e.Anchor == e.Caret {
		t.Fatal("dragging did not select the task's words")
	}
}

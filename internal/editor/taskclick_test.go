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

// Clicking the blank space after a task's text places a caret but does not
// toggle the task; only the text itself (or the checkbox) toggles.
func TestTaskRowBlankAreaClickDoesNotToggle(t *testing.T) {
	e, tt := newTester("- [ ] 写周报")
	focus(e, tt)
	tt.Frame()

	r := e.rows[0]
	cy := r.rect.Y + r.rect.H/2
	_, right := e.contentSpanAt(cy)
	tt.ClickAt(ui.Point{X: right - 2, Y: cy})
	tt.Frame()
	if e.Doc.Blocks[0].Checked {
		t.Fatal("clicking the row's blank area toggled the task")
	}
}

// The blank end of a task line accepts text and inline formatting: clicking it
// places the caret there, so more content can be inserted on the line.
func TestTaskRowBlankAreaClickInsertsText(t *testing.T) {
	e, tt := newTester("- [ ] 写周报")
	focus(e, tt)
	tt.Frame()

	r := e.rows[0]
	cy := r.rect.Y + r.rect.H/2
	_, right := e.contentSpanAt(cy)
	tt.ClickAt(ui.Point{X: right - 2, Y: cy})
	tt.Frame()
	if e.Doc.Blocks[0].Checked {
		t.Fatal("clicking the row's blank area toggled the task")
	}
	if e.Caret != e.Len() {
		t.Fatalf("blank click caret = %d; want end %d", e.Caret, e.Len())
	}
	tt.Type("补充")
	tt.Frame()
	if got := e.Doc.Blocks[0].Text(); got != "写周报补充" {
		t.Fatalf("typed text on task line = %q; want %q", got, "写周报补充")
	}

	// The appended text can take inline formatting like any other line.
	e.SetSelection(3, 5)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyB)
	tt.Frame()
	last := e.Doc.Blocks[0].Runs[len(e.Doc.Blocks[0].Runs)-1]
	if !last.Style.Bold {
		t.Fatalf("appended run is not bold: %+v", e.Doc.Blocks[0].Runs)
	}
}

// With the row click turned off, clicking the text does not toggle but
// clicking the checkbox still does.
func TestTaskRowClickOffOnlyCheckboxToggles(t *testing.T) {
	e, tt := newTester("- [ ] 写周报")
	changeOptions(e, func(o *Options) { o.TaskRowClickOff = true })
	focus(e, tt)
	tt.Frame()

	r := e.rows[0]
	cy := r.rect.Y + r.rect.H/2
	tt.ClickAt(ui.Point{X: r.x + 20, Y: cy})
	tt.Frame()
	if e.Doc.Blocks[0].Checked {
		t.Fatal("clicking the text toggled the task while row-click is off")
	}

	// The checkbox sits 24 DIPs before the text start (16 DIP wide).
	tt.ClickAt(ui.Point{X: r.x - 16, Y: cy})
	tt.Frame()
	if !e.Doc.Blocks[0].Checked {
		t.Fatal("clicking the checkbox did not toggle the task")
	}
}

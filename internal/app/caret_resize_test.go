package app

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/egoist/mygo/ui"
)

func assertAppCaretGlides(t *testing.T, stage string, a *App, tt *ui.Tester) {
	t.Helper()
	a.doc.ed.Focus()
	a.doc.ed.SetSelection(0, 0)
	tt.Frame()
	tt.Advance(260 * time.Millisecond)
	tt.Frame()
	pixStart := bytes.Clone(tt.Image().Pix)

	a.doc.ed.SetSelection(10, 10)
	tt.Frame()
	tt.Advance(24 * time.Millisecond)
	pixMid := bytes.Clone(tt.Image().Pix)

	tt.Advance(260 * time.Millisecond)
	tt.Frame()
	pixEnd := bytes.Clone(tt.Image().Pix)

	if bytes.Equal(pixStart, pixEnd) {
		t.Fatalf("%s: caret movement produced no visible change", stage)
	}
	if bytes.Equal(pixMid, pixEnd) {
		t.Fatalf("%s: caret snapped immediately instead of gliding smoothly", stage)
	}
	if bytes.Equal(pixMid, pixStart) {
		t.Fatalf("%s: caret had not started gliding after 24ms", stage)
	}
}

func TestCaretGlideAfterWindowResizeVirtualizedDoc(t *testing.T) {
	var b strings.Builder
	b.WriteString("Hello world testing smooth caret glide\n\n")
	for i := 1; i < 900; i++ {
		fmt.Fprintf(&b, "Paragraph %d with enough text to wrap across multiple lines on narrower viewports.\n\n", i)
	}
	a, tt := newTestApp(t)
	a.doc.ed = editor.New(b.String())
	a.modelChanged()
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	assertAppCaretGlides(t, "initial", a, tt)

	for _, sz := range [][2]float32{{700, 900}, {1920, 1080}} {
		tt.Resize(sz[0], sz[1])
		tt.Advance(600 * time.Millisecond)
		assertAppCaretGlides(t, fmt.Sprintf("after_%.0fx%.0f", sz[0], sz[1]), a, tt)
	}
}

func TestCaretGlideAfterQAPanelSlideWithConcurrentResize(t *testing.T) {
	a, tt := newTestApp(t)
	a.doc.ed = editor.New("Hello world testing smooth caret glide\n\nSecond paragraph.")
	a.modelChanged()
	tt.Frame()
	tt.Advance(400 * time.Millisecond)

	a.toggleQA()
	tt.Advance(50 * time.Millisecond)
	// A concurrent model update while QA is sliding pushes Resizing=true into
	// editor options; settling QA must notify the editor to clear it.
	tt.Resize(1400, 860)
	tt.Advance(600 * time.Millisecond)
	if a.qa.resizing {
		t.Fatal("expected QA panel resizing flag to clear after slide animation")
	}
	assertAppCaretGlides(t, "after_qa_slide_and_resize", a, tt)
}

func TestCaretGlideAfterSidebarDragRelease(t *testing.T) {
	a, tt := newTestApp(t)
	a.setTopTabsOnFold(false)
	a.doc.ed = editor.New("Hello world testing smooth caret glide\n\nSecond paragraph.")
	a.setSidebarWidth(260)
	tt.Frame()
	tt.Advance(400 * time.Millisecond)

	handle, ok := tt.Find("调整侧边栏宽度")
	if !ok {
		t.Fatal("sidebar resize handle not found")
	}
	start := ui.Point{X: handle.X + handle.W/2, Y: handle.Y + 200}
	tt.Press(start, 0)
	tt.MoveTo(ui.Point{X: start.X + 40, Y: start.Y})
	tt.Release(ui.Point{X: start.X + 40, Y: start.Y})
	tt.Advance(200 * time.Millisecond)
	if a.sidebarResize.dragging {
		t.Fatal("expected sidebar drag flag to clear on release")
	}
	assertAppCaretGlides(t, "after_sidebar_drag_resize", a, tt)

	// Releasing at the same normalized width as the stored preference must also
	// clear editor resizing even when savePrefs is skipped.
	handle, ok = tt.Find("调整侧边栏宽度")
	if !ok {
		t.Fatal("sidebar resize handle not found after resize")
	}
	start = ui.Point{X: handle.X + handle.W/2, Y: handle.Y + 200}
	tt.Press(start, 0)
	tt.MoveTo(ui.Point{X: start.X + 20, Y: start.Y})
	tt.MoveTo(ui.Point{X: start.X + 0.4, Y: start.Y})
	tt.Release(ui.Point{X: start.X + 0.4, Y: start.Y})
	tt.Advance(200 * time.Millisecond)
	if a.sidebarResize.dragging {
		t.Fatal("expected sidebar drag flag to clear on same-width release")
	}
	assertAppCaretGlides(t, "after_sidebar_same_width_release", a, tt)
}

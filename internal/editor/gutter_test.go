package editor

import (
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/egoist/mygo/ui"
)

func TestGutterLogicalLinesGoToLineAndClickSelect(t *testing.T) {
	e := New("alpha\n\nbeta\n\ngamma")
	tt := ui.NewTester(func() {
		c := ui.Current()
		View(e, Options{Width: c.Size().Get().Width, Theme: c.Theme(), LineNumbers: true})
	}, 900, 650)
	tt.Frame()

	var lines []gutterLine
	e.forEachGutterLine(func(gl gutterLine) bool {
		lines = append(lines, gl)
		return true
	})
	if len(lines) != 3 {
		t.Fatalf("logical gutter lines = %d, want 3: %+v", len(lines), lines)
	}
	for i, gl := range lines {
		if gl.num != i+1 {
			t.Fatalf("line %d number = %d, want %d", i, gl.num, i+1)
		}
	}
	if !e.GoToLine(3) {
		t.Fatal("GoToLine(3) failed")
	}
	leaf := e.Engine.LeafAt(e.Caret)
	if leaf.Block == nil {
		t.Fatal("caret has no block")
	}
	txt := leaf.Block.Text()
	off := document.ByteOffset(txt, e.Caret-leaf.Start)
	if off < 0 || off > len(txt) || !strings.HasPrefix(txt[off:], "gamma") {
		t.Fatalf("GoToLine(3) caret at %q, want start of gamma", txt[min(max(off, 0), len(txt)):])
	}

	x := e.padding - e.gutterInset() - 5
	y := lines[1].docY - e.Scroll.Y() + 2
	if !e.clickGutterLine(x, y, 0) {
		t.Fatalf("clickGutterLine(%v, %v) missed", x, y)
	}
	sel := e.Selection().Range
	if sel.Start != lines[1].start || sel.End != lines[1].end {
		t.Fatalf("gutter click selection = [%d,%d], want [%d,%d]", sel.Start, sel.End, lines[1].start, lines[1].end)
	}
}

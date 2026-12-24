package editor

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	"github.com/egoist/mygo/ui"
)

func TestMapCanvasDragAndPointerZoom(t *testing.T) {
	ed := New("# Root\n\n- First\n- Second")
	m := &MindMap{}
	tt := ui.NewTester(func() {
		c := ui.Current()
		m.View(ed, Options{Theme: c.Theme()}, 600, nil, false, func(bool) {}, "", nil)
	}, 600, 460)
	tt.Frame()
	box, ok := tt.Find("思维导图画布")
	if !ok {
		t.Fatal("canvas unavailable")
	}
	x, y := box.X+12, box.Y+12
	oldX, oldY := m.panX, m.panY
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x + 45, Y: y + 22})
	tt.Release(ui.Point{X: x + 45, Y: y + 22})
	tt.Frame()
	if m.autoFit || m.panX <= oldX+35 || m.panY <= oldY+15 {
		t.Fatalf("canvas drag (%v,%v) → (%v,%v)", oldX, oldY, m.panX, m.panY)
	}
	z := m.zoom
	tt.Pinch(ui.Point{X: x + 35, Y: y + 25}, 1.35)
	tt.Frame()
	if m.zoom <= z {
		t.Fatal("pinch did not zoom")
	}
	child, ok := tt.Find("Second")
	if !ok {
		t.Fatal("missing node")
	}
	x, y = child.X+child.W/2, child.Y+child.H/2
	oldX = m.panX
	before := ed.Caret
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x + 22, Y: y})
	tt.Release(ui.Point{X: x + 22, Y: y})
	tt.Frame()
	if math.Abs(float64(m.panX-oldX-22)) > 3 || ed.Caret != before {
		t.Fatalf("dragging node jumped or failed to pan: dx=%v caret=%d→%d", m.panX-oldX, before, ed.Caret)
	}
	if err := tt.Click("居中并适应画布"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !m.autoFit || math.Abs(float64(m.panX-(m.viewW-m.tree.Width*m.zoom)/2)) > 1 || math.Abs(float64(m.panY-(m.viewH-m.tree.Height*m.zoom)/2)) > 1 {
		t.Fatal("center control did not fit and center the map after a gesture")
	}

}

// mapInView fails if the pane shows no more of the map than a few pixels at its
// edge. The paper is light, and the dots on it are faint.
func mapInView(t *testing.T, tt *ui.Tester, after string) {
	t.Helper()
	tt.Frame()
	tt.Frame()
	box, _ := tt.Find("思维导图画布")
	img, ink := tt.Image(), 0
	for y := int(box.Y) + 1; y < int(box.Y+box.H)-1; y++ {
		for x := int(box.X) + 1; x < int(box.X+box.W)-1; x++ {
			if img.RGBAAt(x, y).G < 200 {
				ink++
			}
		}
	}
	if ink < 200 {
		t.Fatalf("the pane is empty after %s", after)
	}
}

// However far it is scrolled or dragged, a map stays in view, and the first step
// back moves it at once.
func TestMapCannotBeMovedOutOfItsPane(t *testing.T) {
	for name, doc := range map[string]string{"large": branchedMap(), "small": "# Root\n\n- First\n- Second"} {
		for _, zoom := range []float32{1, 3} {
			for _, dir := range []ui.Point{{X: 1}, {X: -1}, {Y: 1}, {Y: -1}, {X: 1, Y: 1}, {X: -1, Y: -1}, {X: 1, Y: -1}, {X: -1, Y: 1}} {
				_, m, tt := mapTester(doc, false, 480, 400)
				box, _ := tt.Find("思维导图画布")
				mid := ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2}
				tt.Pinch(mid, zoom/m.zoom)
				for range 30 {
					tt.Scroll(mid, dir.X*150, dir.Y*150)
				}
				mapInView(t, tt, fmt.Sprintf("scrolling the %s map toward %v at %v", name, dir, zoom))
				x, y := m.panX, m.panY
				tt.Scroll(mid, -dir.X*10, -dir.Y*10)
				if dx, dy := m.panX-x, m.panY-y; math.Abs(float64(dx-dir.X*10)) > .5 || math.Abs(float64(dy-dir.Y*10)) > .5 {
					t.Fatalf("%s map at %v moved by %v,%v on the first step back from %v", name, zoom, dx, dy, dir)
				}
				for range 10 {
					tt.Drag(mid, ui.Point{X: mid.X + dir.X*180, Y: mid.Y + dir.Y*150})
				}
				mapInView(t, tt, fmt.Sprintf("dragging the %s map toward %v at %v", name, dir, zoom))
			}
		}
	}
}

// Zooming in on an empty spot, beside the map or between its nodes, must not push
// the map out of its pane. Above and below a long title is a large one.
func TestMapZoomOnEmptySpotKeepsItInView(t *testing.T) {
	doc := strings.Replace(branchedMap(), "# Root", "# A root with a title that is quite a bit longer than most", 1)
	for _, bothSides := range []bool{false, true} {
		for i := range 25 {
			_, m, tt := mapTester(doc, bothSides, 480, 400)
			box, _ := tt.Find("思维导图画布")
			at := ui.Point{X: 5 + float32(i%5)*(box.W-10)/4, Y: 5 + float32(i/5)*(box.H-10)/4}
			for m.zoom < 3 {
				tt.SendScroll(ui.Point{X: box.X + at.X, Y: box.Y + at.Y}, ui.ScrollEvent{DY: -100, Mods: ui.Ctrl})
			}
			mapInView(t, tt, fmt.Sprintf("zooming in at %v, both sides %v", at, bothSides))
		}
	}
}

// A map moved to one side of its pane stays in view when the pane gets smaller.
func TestMapStaysInViewInSmallerPane(t *testing.T) {
	_, m, tt := mapTester(branchedMap(), false, 800, 600)
	box, _ := tt.Find("思维导图画布")
	mid := ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2}
	tt.Pinch(mid, 1/m.zoom)
	for range 30 {
		tt.Scroll(mid, -150, -150)
	}
	for w := float32(760); w >= 400; w -= 40 {
		tt.Resize(w, w*3/4)
		mapInView(t, tt, fmt.Sprintf("making the pane %v wide", w))
	}
}

// Over the map the point under the pointer stays, and beside it the corner next to
// the pointer.
func TestMapZoomKeepsPointUnderPointer(t *testing.T) {
	_, m, tt := mapTester("# Root\n\n- First\n- Second", false, 480, 400)
	box, _ := tt.Find("思维导图画布")
	node := mapNode(t, tt, "Second").Center()
	px, py := node.X-box.X, node.Y-box.Y
	x, y := (px-m.panX)/m.zoom, (py-m.panY)/m.zoom
	for _, scale := range []float32{1.5, 1.5, 1.5, .4, .4, .4, 2} {
		tt.Pinch(node, scale)
		if gotX, gotY := (px-m.panX)/m.zoom, (py-m.panY)/m.zoom; math.Abs(float64(gotX-x)) > .5 || math.Abs(float64(gotY-y)) > .5 {
			t.Fatalf("at %v the point under the pointer went from %v,%v to %v,%v", m.zoom, x, y, gotX, gotY)
		}
	}
	x, y = m.panX, m.panY
	for _, scale := range []float32{1.3, .5} {
		if tt.Pinch(ui.Point{X: box.X + 5, Y: box.Y + 5}, scale); m.panX != x || m.panY != y {
			t.Fatalf("at %v the corner of the map went from %v,%v to %v,%v", m.zoom, x, y, m.panX, m.panY)
		}
	}
}

// The map is drawn once more when a zoom has settled, which must not take away
// the button that is already pressed for the next one.
func TestMapZoomButtonTakesQuickClicks(t *testing.T) {
	_, m, tt := mapTester(branchedMap(), false, 640, 480)
	want := m.zoom
	for i := range 4 {
		p := mapNode(t, tt, "放大").Center()
		tt.PressButton(p, 0, 1)
		for range 3 {
			tt.Frame()
		}
		tt.ReleaseButton(p, 0)
		tt.Frame()
		want *= 1.2
		if math.Abs(float64(m.zoom-want)) > .001 {
			t.Fatalf("click %d zoomed to %v; want %v", i+1, m.zoom, want)
		}
		if text := fmt.Sprintf("%.0f%%", want*100); !tt.HasText(text) {
			t.Fatalf("the toolbar does not show %s", text)
		}
	}
}

func BenchmarkRichMapGesture(b *testing.B) {
	scene := whiteboard.NewScene()
	for i := 0; i < 32; i++ {
		shape := whiteboard.NewElement(whiteboard.KindEllipse, float32(i%8)*30, float32(i/8)*22, 28, 18)
		shape.FillColor = "blue"
		scene.Elements = append(scene.Elements, shape)
	}
	ed := New("# Reading\n\n" + strings.Repeat("## Section\n\n- **Important** and $x^2$\n\n```python\narr = x.numpy()\nprint(arr)\n```\n\n| Item | Cost |\n| --- | --- |\n| A | 12 |\n\n![Sketch](assets/test.excalidraw.svg)\n\n", 5))
	m := &MindMap{}
	tt := ui.NewTester(func() {
		c := ui.Current()
		m.View(ed, Options{Theme: c.Theme(), LoadWhiteboard: func(string) (*whiteboard.Scene, uint64, error) { return scene, 1, nil }}, 800, nil, false, func(bool) {}, "", nil)
	}, 800, 650)
	tt.Frame()
	m.autoFit = false
	m.zoom = .76
	m.panX = 0
	m.panY = -400
	tt.Frame()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		direction := float32(1)
		if i%12 >= 6 {
			direction = -1
		}
		tt.Scroll(ui.Point{X: 390, Y: 330}, 0, direction*7)
		tt.Pinch(ui.Point{X: 390, Y: 330}, 1+direction*.015)
	}
}

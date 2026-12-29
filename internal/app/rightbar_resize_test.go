package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/egoist/mygo/ui"
)

// rightbarEdge finds the right panel's resize edge and checks it sits on the
// panel's left boundary, counted from the window's right edge.
func rightbarEdge(t *testing.T, tt *ui.Tester, winW, width float32) float32 {
	t.Helper()
	h, ok := tt.Find("调整侧栏宽度")
	if !ok {
		t.Fatalf("right panel resize handle missing: %q", tt.Texts())
	}
	if !nearWidth(h.X+h.W/2, winW-width) {
		t.Fatalf("handle center = %v, want the panel's left edge %v (%+v)", h.X+h.W/2, winW-width, h)
	}
	return h.X + h.W/2
}

// The right panel's left edge drags its width, clamps it to the panel's own
// bounds and to the room the document keeps, resets on a double click, nudges
// with the arrow keys, and remembers the width across launches.
func TestRightbarDragResizeClampResetAndPersist(t *testing.T) {
	if prefs.DefaultRightbarWidth != rightbarWidth {
		t.Fatalf("prefs default %v and rightbarWidth %v disagree", prefs.DefaultRightbarWidth, rightbarWidth)
	}
	a, tt := newTestApp(t)
	tt.Resize(1400, 760)
	a.openRightbarTab("search")
	settle(tt)
	if !nearWidth(a.rightbar.shown, rightbarWidth) {
		t.Fatalf("default width = %v, want %v", a.rightbar.shown, rightbarWidth)
	}

	// Dragging the left edge left widens the panel 1:1.
	x := rightbarEdge(t, tt, 1400, rightbarWidth)
	tt.Press(ui.Point{X: x, Y: 400}, 0)
	tt.MoveTo(ui.Point{X: x - 60, Y: 400})
	tt.Frame()
	if !a.rightbar.dragging {
		t.Fatal("expected an active right panel drag")
	}
	if !nearWidth(a.rightbar.shown, rightbarWidth+60) {
		t.Fatalf("width during drag = %v, want %v (1:1)", a.rightbar.shown, rightbarWidth+60)
	}
	tt.Release(ui.Point{X: x - 60, Y: 400})
	tt.Frame()
	if a.rightbar.dragging {
		t.Fatal("drag still active after release")
	}
	if a.prefs.RightbarWidth != rightbarWidth+60 {
		t.Fatalf("saved width = %v, want %v", a.prefs.RightbarWidth, rightbarWidth+60)
	}
	saved, err := prefs.Store{Path: a.prefStore.Path}.Load()
	if err != nil || saved.RightbarWidth != rightbarWidth+60 {
		t.Fatalf("saved right panel width = %v err=%v", saved.RightbarWidth, err)
	}
	reloaded, err := New(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.rightbarPreferredWidth(); got != rightbarWidth+60 {
		t.Fatalf("reloaded width = %v, want %v", got, rightbarWidth+60)
	}

	// Dragging right past the minimum, including a small reverse so the clamp sticks.
	x = rightbarEdge(t, tt, 1400, a.rightbar.shown)
	tt.Press(ui.Point{X: x, Y: 400}, 0)
	tt.MoveTo(ui.Point{X: x + 500, Y: 400})
	tt.MoveTo(ui.Point{X: x + 490, Y: 400})
	tt.Frame()
	if !nearWidth(a.rightbar.shown, prefs.MinRightbarWidth) {
		t.Fatalf("min clamp = %v, want %v", a.rightbar.shown, prefs.MinRightbarWidth)
	}
	tt.Release(ui.Point{X: x + 490, Y: 400})
	tt.Frame()
	if a.prefs.RightbarWidth != prefs.MinRightbarWidth {
		t.Fatalf("saved min = %v", a.prefs.RightbarWidth)
	}

	// Dragging left past the maximum clamps at 520.
	x = rightbarEdge(t, tt, 1400, a.rightbar.shown)
	tt.Press(ui.Point{X: x, Y: 400}, 0)
	tt.MoveTo(ui.Point{X: x - 500, Y: 400})
	tt.Frame()
	if !nearWidth(a.rightbar.shown, prefs.MaxRightbarWidth) {
		t.Fatalf("max clamp = %v, want %v", a.rightbar.shown, prefs.MaxRightbarWidth)
	}
	tt.Release(ui.Point{X: x - 500, Y: 400})
	tt.Frame()
	if a.prefs.RightbarWidth != prefs.MaxRightbarWidth {
		t.Fatalf("saved max = %v", a.prefs.RightbarWidth)
	}

	// A narrower window stops the panel where the document keeps its 320 DIPs.
	tt.Resize(1000, 760)
	settle(tt)
	want := float32(1000) - a.sidebarPaneWidth() - rightbarMinDoc
	if !nearWidth(a.rightbar.shown, want) {
		t.Fatalf("window clamp = %v, want %v", a.rightbar.shown, want)
	}

	// Double-click restores 438 and forgets the saved width.
	tt.Resize(1400, 760)
	settle(tt)
	x = rightbarEdge(t, tt, 1400, a.rightbar.shown)
	tt.ClickAt(ui.Point{X: x, Y: 400})
	tt.Frame()
	tt.ClickCount(ui.Point{X: x, Y: 400}, 2)
	settle(tt)
	if !nearWidth(a.rightbar.shown, rightbarWidth) || a.prefs.RightbarWidth != 0 || a.prefs.EffectiveRightbarWidth() != prefs.DefaultRightbarWidth {
		t.Fatalf("double-click reset: width=%v prefs=%v", a.rightbar.shown, a.prefs.RightbarWidth)
	}

	// Left/Right nudge the focused edge by 16 DIPs.
	a.setRightbarWidth(400)
	settle(tt)
	x = rightbarEdge(t, tt, 1400, a.rightbar.shown)
	tt.ClickAt(ui.Point{X: x, Y: 400})
	tt.Frame()
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if !nearWidth(a.rightbar.shown, 400+rightbarNudge) {
		t.Fatalf("left arrow = %v, want %v", a.rightbar.shown, 400+rightbarNudge)
	}
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if !nearWidth(a.rightbar.shown, 400) {
		t.Fatalf("right arrow = %v, want 400", a.rightbar.shown)
	}

	// The command bar restores the default width too.
	a.openPalette()
	tt.Frame()
	tt.Type("右侧栏")
	tt.Frame()
	if err := tt.Click("右侧栏：恢复默认宽度"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.prefs.RightbarWidth != 0 || !nearWidth(a.rightbar.shown, rightbarWidth) {
		t.Fatalf("palette reset: width=%v prefs=%v", a.rightbar.shown, a.prefs.RightbarWidth)
	}
}

// The resize edge is only there while the panel shows, and it is a splitter
// wide enough to grab.
func TestRightbarResizeHandleFollowsPanel(t *testing.T) {
	a, tt := newTestApp(t)
	settle(tt)
	if _, ok := tt.Find("调整侧栏宽度"); ok {
		t.Fatal("resize handle visible while the right panel is closed")
	}
	a.openRightbarTab("outline")
	settle(tt)
	h, ok := tt.Find("调整侧栏宽度")
	if !ok {
		t.Fatalf("resize handle missing with the panel open: %q", tt.Texts())
	}
	if h.W < 6 || h.W > 10 || h.H < 100 {
		t.Fatalf("resize edge is not a grabbable splitter: %+v", h)
	}
}

// The right panel's width is kept in prefs within 320–520 DIPs, 438 by
// default, and a non-positive value falls back to that default.
func TestRightbarWidthNormalization(t *testing.T) {
	if prefs.DefaultRightbarWidth != 438 || prefs.MinRightbarWidth != 320 || prefs.MaxRightbarWidth != 520 {
		t.Fatalf("right panel bounds = %v–%v default %v", prefs.MinRightbarWidth, prefs.MaxRightbarWidth, prefs.DefaultRightbarWidth)
	}
	for _, tc := range []struct{ in, want float32 }{
		{0, prefs.DefaultRightbarWidth},
		{-5, prefs.DefaultRightbarWidth},
		{400.4, 400},
		{80, prefs.MinRightbarWidth},
		{900, prefs.MaxRightbarWidth},
	} {
		if got := prefs.NormalizeRightbarWidth(tc.in); got != tc.want {
			t.Errorf("NormalizeRightbarWidth(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
	var none *prefs.Prefs
	if got := none.EffectiveRightbarWidth(); got != prefs.DefaultRightbarWidth {
		t.Fatalf("nil prefs width = %v, want %v", got, prefs.DefaultRightbarWidth)
	}

	// Load rounds, clamps, and leaves the default out of prefs.json.
	s := prefs.Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	p, err := s.Load()
	if err != nil || p.RightbarWidth != 0 || p.EffectiveRightbarWidth() != prefs.DefaultRightbarWidth {
		t.Fatalf("default right panel width: %+v err=%v", p, err)
	}
	p.RightbarWidth = 400.4
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil || got.RightbarWidth != 400 || got.EffectiveRightbarWidth() != 400 {
		t.Fatalf("round-trip: %+v err=%v", got, err)
	}
	got.RightbarWidth = prefs.DefaultRightbarWidth
	if err := s.Save(got); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(s.Path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "rightbarWidth") {
		t.Fatalf("default right panel width should be omitted, got:\n%s", data)
	}
	got.RightbarWidth = 900
	if err := s.Save(got); err != nil {
		t.Fatal(err)
	}
	clamped, err := s.Load()
	if err != nil || clamped.RightbarWidth != prefs.MaxRightbarWidth || clamped.EffectiveRightbarWidth() != prefs.MaxRightbarWidth {
		t.Fatalf("max clamp on load: %+v err=%v", clamped, err)
	}
}

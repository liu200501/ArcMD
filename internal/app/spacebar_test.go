package app

import (
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/uistate"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Whichever space is chosen, its icon stands whole beside the library and the
// + button, and none is cut while all of them fit closer together.
func TestSpaceBarKeepsIconsWhole(t *testing.T) {
	for _, width := range []float32{180, 230, 320} {
		for n := 2; n <= 9; n++ {
			t.Run(fmt.Sprintf("%d spaces %v wide", n, width), func(t *testing.T) {
				a, tt := newTestApp(t)
				a.prefs.SidebarWidth = width
				for i := 2; i <= n; i++ {
					a.state.Add(fmt.Sprintf("Space %d", i), t.TempDir())
				}
				a.modelChanged()
				tt.Resize(1000, 500)
				tt.Advance(time.Second)
				library, _ := tt.Find("资料库")
				add, _ := tt.Find("新建空间")
				left, right := library.X+library.W+2, add.X-2
				slot, _ := spaceSlots(n, right-left)
				for i := range n {
					// The first is chosen already, and its key would open
					// nothing: go there last.
					i = (i + 1) % n
					tt.Key(ui.Cmd, ui.Key1+ui.Key(i))
					tt.Advance(2 * time.Second)
					if a.spaceIndex(a.state.Active) != i {
						t.Fatalf("space %d is not chosen", i+1)
					}
					at, end := a.spaceScroll.X(), a.spaceScroll.Track().MaxX()
					cut := func(x float32) bool {
						for _, s := range a.state.Spaces {
							if r, _ := tt.Find("切换到 " + s.Name); r.X < x-0.5 && r.X+r.W > x+0.5 {
								return true
							}
						}
						return false
					}
					if at >= 1 && !cut(left) || end-at >= 1 && !cut(right) {
						t.Errorf("with space %d chosen, no icon tells that there are more", i+1)
					}
					if fits := float32(n)*24 <= right-left; fits != (end < 1) {
						t.Fatalf("the row scrolls by %v in %v", end, right-left)
					}
					for j, s := range a.state.Spaces {
						r, ok := tt.Find("切换到 " + s.Name)
						// An icon cut at an end shows enough of itself to
						// tell that there are more.
						if seen := min(r.X+r.W, right) - max(r.X, left); seen > 0.5 && seen < r.W/2-0.5 {
							t.Errorf("with space %d chosen, only %v of the icon of %d shows", i+1, seen, j+1)
						}
						if j != i && end >= 1 {
							continue
						}
						if !ok || r.W < slot-0.5 || r.X < left-0.5 || r.X+r.W > right+0.5 {
							t.Errorf("with space %d chosen, the icon of %d is cut: %+v in %v to %v", i+1, j+1, r, left, right)
						}
						if at >= 1 && r.X < left+spaceRowFade-0.5 || end-at >= 1 && r.X+r.W > right-spaceRowFade+0.5 {
							t.Errorf("the icon of the chosen space %d is faded: %+v in %v to %v", i+1, r, left, right)
						}
					}
				}
			})
		}
	}
}

func TestSpaceBarShowsTheDraftAndKeepsItsPlace(t *testing.T) {
	a, tt := newTestApp(t)
	for i := 2; i <= 9; i++ {
		a.state.Add(fmt.Sprintf("Space %d", i), t.TempDir())
	}
	a.modelChanged()
	tt.Resize(1000, 700)
	tt.Advance(time.Second)
	end := a.spaceScroll.Track().MaxX()
	add, _ := tt.Find("新建空间")

	// What the reader scrolled to stays when something else changes.
	a.spaceScroll.ScrollTo(end/2, 0)
	tt.Advance(time.Second)
	a.modelChanged()
	tt.Advance(time.Second)
	if at := a.spaceScroll.X(); at != end/2 {
		t.Fatalf("the row went from %v to %v on its own", end/2, at)
	}

	a.newSpaceForm()
	tt.Advance(time.Second)
	if r, ok := tt.Find("新空间"); !ok || r.W < 24 || r.X+r.W > add.X {
		t.Fatalf("the draft is not whole in the row: %+v, %v", r, ok)
	}
	a.cancelSpaceForm()
	tt.Advance(time.Second)
	if a.spaceScroll.X() != 0 {
		t.Fatalf("the chosen space is out of sight again: %v", a.spaceScroll.X())
	}
}

// The icons are in their places in the very frame that changes the row, as
// the window opens, a draft comes and goes, and the sidebar is dragged: never
// one frame where they were.
func TestSpaceBarNeverLagsAFrame(t *testing.T) {
	open := func(t *testing.T, n int) (*App, *ui.Tester) {
		a, tt := newTestApp(t)
		for i := 2; i <= n; i++ {
			a.state.Add(fmt.Sprintf("Space %d", i), t.TempDir())
		}
		if err := a.state.SetActive(a.state.Spaces[n-1].ID); err != nil {
			t.Fatal(err)
		}
		tt.Close()
		a.spaceScroll = uistate.ScrollPosition{}
		return a, ui.NewTester(a.View, 1000, 500)
	}
	bar := func(tt *ui.Tester) (px []uint8) {
		img := tt.Image()
		add, _ := tt.Find("新建空间")
		for y := int(add.Y); y < int(add.Y+add.H); y++ {
			px = append(px, img.Pix[img.PixOffset(0, y):img.PixOffset(int(add.X), y)]...)
		}
		return px
	}
	// still fails when the row looks other than it does a frame later.
	still := func(t *testing.T, a *App, tt *ui.Tester, what string, drag bool) {
		t.Helper()
		places := func() (at []ui.Rect) {
			for _, s := range a.state.Spaces {
				r, _ := tt.Find("切换到 " + s.Name)
				at = append(at, r)
			}
			r, _ := tt.Find("新空间")
			return append(at, r)
		}
		first, looks := places(), bar(tt)
		tt.Frame()
		if faded := bar(tt); drag && !slices.Equal(looks, faded) {
			t.Errorf("%s: the ends of the row fade a frame late", what)
		}
		tt.Frame()
		if then := places(); !slices.Equal(first, then) {
			t.Errorf("%s: the icons went from\n%v to\n%v", what, first, then)
		}
	}
	for _, n := range []int{3, 6, 9, 12} {
		t.Run(fmt.Sprintf("%d spaces", n), func(t *testing.T) {
			a, tt := open(t, n)
			still(t, a, tt, "opening the window", false)
			tt.Advance(time.Second)
			a.newSpaceForm()
			tt.Frame()
			still(t, a, tt, "opening a draft", false)
			tt.Advance(time.Second)
			a.cancelSpaceForm()
			tt.Frame()
			still(t, a, tt, "leaving the draft", false)
			tt.Advance(time.Second)

			y := float32(250)
			x := a.sidebarPaneWidth()
			tt.Press(ui.Point{X: x, Y: y}, 0)
			for _, to := range []float32{400, 379, 350, 300, 260, 230, 200, 185, 300} {
				tt.MoveTo(ui.Point{X: to, Y: y})
				if a.sidebarPaneWidth() != to {
					t.Fatalf("the sidebar is %v wide, not %v", a.sidebarPaneWidth(), to)
				}
				still(t, a, tt, fmt.Sprintf("dragging the sidebar to %v", to), true)
			}
			tt.Release(ui.Point{X: 300, Y: y})
		})
	}
}

// The floating sidebar has a border, which leaves the row less room.
func TestSpaceBarFitsTheFloatingSidebar(t *testing.T) {
	a, tt := newTestApp(t)
	for i := 2; i <= 6; i++ {
		a.state.Add(fmt.Sprintf("Space %d", i), t.TempDir())
	}
	a.setTopTabsOnFold(false)
	a.toggleSidebar()
	tt.Advance(time.Second)
	tt.MoveTo(ui.Point{X: 2, Y: 300})
	tt.Advance(time.Second)
	library, ok := tt.Find("资料库")
	add, _ := tt.Find("新建空间")
	if !a.peek || !ok {
		t.Fatalf("the sidebar does not float: %v, %v", a.peek, ok)
	}
	if end := a.spaceScroll.Track().MaxX(); end > 0.01 {
		t.Errorf("the row scrolls by %v", end)
	}
	at := library.X + library.W + 2
	for _, s := range a.state.Spaces {
		r, _ := tt.Find("切换到 " + s.Name)
		if math.Abs(float64(r.X-at)) > 0.01 {
			t.Errorf("the icon of %s is at %v, not %v", s.Name, r.X, at)
		}
		at = r.X + r.W
	}
	if math.Abs(float64(add.X-2-at)) > 0.01 {
		t.Errorf("the icons end at %v, not %v", at, add.X-2)
	}
}

func TestFadeSides(t *testing.T) {
	at := ui.NewScrollState()
	tt := ui.NewTester(func() {
		ui.Box().Style(style.Width(200), style.Height(40), style.Background(style.RGB(255, 255, 255))).Children(func() {
			list := ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Width(200), style.Height(40)).TrackScroll(at).Scrollbars(false)
			fadeSides(list, 16, func() (w, maxX float32) { return 200, at.MaxX() }, at.X)
			list.Children(func() {
				ui.Box().Style(style.Width(300), style.Height(40), style.NoShrink(true), style.Background(style.RGB(0, 0, 0)))
			})
		})
	}, 200, 40)
	for _, c := range []struct {
		x           float32
		left, right bool // faded
	}{{0, false, true}, {50, true, true}, {100, true, false}} {
		at.ScrollTo(c.x, 0)
		tt.Advance(time.Second)
		img := tt.Image()
		gray := func(x int) uint8 { return img.RGBAAt(x, 20).R }
		if l, r := gray(1) > 200, gray(198) > 200; l != c.left || r != c.right || gray(100) > 5 {
			t.Errorf("scrolled by %v: %d at the start, %d in the middle, %d at the end", c.x, gray(1), gray(100), gray(198))
		}
	}
}

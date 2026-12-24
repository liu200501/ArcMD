package uiscroll

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func countNonWhiteInStrip(img *image.RGBA, x0, x1, y0, y1 int) (pixels int, minX, maxX int) {
	minX = x1
	maxX = -1
	b := img.Bounds()
	x0 = max(x0, b.Min.X)
	x1 = min(x1, b.Max.X)
	y0 = max(y0, b.Min.Y)
	y1 = min(y1, b.Max.Y)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := img.RGBAAt(x, y)
			if c.R < 250 || c.G < 250 || c.B < 250 {
				pixels++
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
			}
		}
	}
	return pixels, minX, maxX
}

func maxDeltaFromWhite(img *image.RGBA, x0, x1, y0, y1 int) int {
	b := img.Bounds()
	x0 = max(x0, b.Min.X)
	x1 = min(x1, b.Max.X)
	y0 = max(y0, b.Min.Y)
	y1 = min(y1, b.Max.Y)
	best := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := img.RGBAAt(x, y)
			d := (255 - int(c.R)) + (255 - int(c.G)) + (255 - int(c.B))
			if d > best {
				best = d
			}
		}
	}
	return best
}

func TestScrollbarHiddenAtRestRevealsOnScrollFadesAndThickensOnHover(t *testing.T) {
	state := ui.NewScrollState()
	th := *ui.LightTheme()
	th.Background = style.RGB(255, 255, 255)
	th.Accent = style.Hex("#2563EB")
	th.ScrollbarStyle = StyleFor(th.Accent, th.Text, false, true)

	tt := ui.NewTester(func() {
		ui.Themed(&th).Style(style.Width(200), style.Height(200), style.Background(style.RGB(255, 255, 255))).Children(func() {
			Wrap("list", Options{Vertical: true, Track: state},
				[]style.Attr{style.Width(200), style.Height(200)},
				nil,
				func() {
					ui.Box().Style(style.Width(style.Fill), style.Height(800), style.Background(style.RGB(255, 255, 255)))
				},
			)
		})
	}, 200, 200)
	tt.Frame()

	// 1. At rest (initial mount): scrollbar must be completely hidden.
	img := tt.Image()
	if px, _, _ := countNonWhiteInStrip(img, 190, 200, 0, 200); px != 0 {
		t.Fatalf("expected scrollbar hidden at rest, found %d tinted pixels in gutter", px)
	}

	// 2. Scroll the view: scrollbar appears as a ~3px thin pill.
	tt.Scroll(ui.Point{X: 100, Y: 100}, 0, 120)
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	img = tt.Image()
	pxThin, minXThin, maxXThin := countNonWhiteInStrip(img, 190, 200, 0, 200)
	if pxThin == 0 {
		t.Fatal("expected thin scrollbar visible after scrolling")
	}
	thinW := maxXThin - minXThin + 1
	if thinW < 2 || thinW > 4 {
		t.Fatalf("expected thin scrollbar width around 3px, got %d (x=%d..%d)", thinW, minXThin, maxXThin)
	}
	thinDarkness := maxDeltaFromWhite(img, 190, 200, 0, 200)

	// 3. Hover the right 10px gutter: scrollbar thickens to ~6px and darkens.
	tt.MoveTo(ui.Point{X: 196, Y: 60})
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	img = tt.Image()
	_, minXThick, maxXThick := countNonWhiteInStrip(img, 190, 200, 0, 200)
	thickW := maxXThick - minXThick + 1
	if thickW < 5 || thickW > 7 {
		t.Fatalf("expected hovered scrollbar width around 6px, got %d (x=%d..%d)", thickW, minXThick, maxXThick)
	}
	thickDarkness := maxDeltaFromWhite(img, 190, 200, 0, 200)
	if thickDarkness <= thinDarkness {
		t.Fatalf("expected hovered scrollbar to darken: thin=%d thick=%d", thinDarkness, thickDarkness)
	}

	// 4. Dragging the scrollbar thumb moves scroll offset.
	beforeDrag := state.Y()
	tt.Press(ui.Point{X: 196, Y: 40}, 0)
	tt.MoveTo(ui.Point{X: 196, Y: 140})
	tt.Release(ui.Point{X: 196, Y: 140})
	tt.Frame()
	if state.Y() <= beforeDrag+100 {
		t.Fatalf("expected dragging scrollbar to advance scrollY significantly: before=%v after=%v", beforeDrag, state.Y())
	}

	// 5. Move away and wait past 1.5s + fade duration: scrollbar fades out completely.
	tt.MoveTo(ui.Point{X: 50, Y: 50})
	tt.Advance(1400 * time.Millisecond)
	tt.Frame()
	if px, _, _ := countNonWhiteInStrip(tt.Image(), 190, 200, 0, 200); px == 0 {
		t.Fatal("expected scrollbar to remain visible before 1.5s fade delay")
	}
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if px, _, _ := countNonWhiteInStrip(tt.Image(), 190, 200, 0, 200); px != 0 {
		t.Fatalf("expected scrollbar faded out after 1.5s + fade duration, found %d pixels", px)
	}

	// 6. Without scrolling, hovering the right 10px gutter directly summons the scrollbar.
	tt.MoveTo(ui.Point{X: 196, Y: 100})
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if px, _, _ := countNonWhiteInStrip(tt.Image(), 190, 200, 0, 200); px == 0 {
		t.Fatal("expected hovering right 10px gutter to summon scrollbar even without scrolling")
	}
}

func TestAttachHostScrollsAndDragsVirtualList(t *testing.T) {
	state := ui.NewScrollState()
	th := *ui.LightTheme()
	th.Background = style.RGB(255, 255, 255)
	th.Accent = style.Hex("#2563EB")
	th.ScrollbarStyle = StyleFor(th.Accent, th.Text, false, true)

	items := make([]int, 40)
	for i := range items {
		items[i] = i
	}

	tt := ui.NewTester(func() {
		ui.Themed(&th).Style(style.Width(200), style.Height(200), style.Background(style.RGB(255, 255, 255))).Children(func() {
			wrap := ui.Column().Key("vlist:wrap").Style(style.Width(200), style.Height(200))
			wrap.Children(func() {
				l := ui.List(items, func(v int) int { return v }, func(v int, _ ui.ListRow) {
					ui.Box().Style(style.Height(36), style.Background(style.RGB(255, 255, 255)))
				}).RowHeight(40)
				l.Key("vlist").Style(style.Grow(1), style.MinHeight(0), style.PaddingEnd(Gutter))
				AttachHost(l.Element, wrap, Options{Vertical: true, Track: state})
			})
		})
	}, 200, 200)
	tt.Frame()

	if state.MaxY() <= 100 {
		t.Fatalf("expected virtual list to overflow: maxY=%v", state.MaxY())
	}
	if px, _, _ := countNonWhiteInStrip(tt.Image(), 190, 200, 0, 200); px != 0 {
		t.Fatalf("expected virtual list scrollbar hidden at rest, found %d pixels", px)
	}

	// Wheel scrolling over the virtual list scrolls AND reveals the overlay pill.
	tt.Scroll(ui.Point{X: 100, Y: 100}, 0, 120)
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	if state.Y() <= 0 {
		t.Fatalf("expected wheel scroll to move virtual list, got y=%v", state.Y())
	}
	if px, _, _ := countNonWhiteInStrip(tt.Image(), 190, 200, 0, 200); px == 0 {
		t.Fatal("expected virtual list scrollbar visible after wheel scroll")
	}

	// Dragging the overlay thumb advances the virtual list scroll offset.
	beforeDrag := state.Y()
	tt.Press(ui.Point{X: 196, Y: 20}, 0)
	tt.MoveTo(ui.Point{X: 196, Y: 140})
	tt.Release(ui.Point{X: 196, Y: 140})
	tt.Frame()
	if state.Y() <= beforeDrag+150 {
		t.Fatalf("expected dragging virtual list scrollbar thumb to scroll significantly: before=%v after=%v", beforeDrag, state.Y())
	}
}

func TestHandleNotifyScrollShiftWheelAndBarScroll(t *testing.T) {
	state := ui.NewScrollState()
	th := *ui.LightTheme()
	th.Background = style.RGB(255, 255, 255)
	th.Accent = style.Hex("#2563EB")
	th.ScrollbarStyle = StyleFor(th.Accent, th.Text, false, true)

	var handle Handle
	tt := ui.NewTester(func() {
		ui.Themed(&th).Style(style.Width(200), style.Height(200), style.Background(style.RGB(255, 255, 255))).Children(func() {
			wrap := ui.Column().Key("dual:wrap").Style(style.Width(200), style.Height(200))
			wrap.Children(func() {
				sv := ui.ScrollView().Key("dual").Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Overflow(style.ScrollBoth))
				sv.Children(func() {
					ui.Box().Style(style.Width(800), style.Height(800), style.Background(style.RGB(255, 255, 255)))
				})
				handle = Attach(sv, Options{Vertical: true, Horizontal: true, Track: state})
			})
		})
	}, 200, 200)
	tt.Frame()

	vPixels := func() int {
		px, _, _ := countNonWhiteInStrip(tt.Image(), 190, 200, 0, 190)
		return px
	}
	hPixels := func() int {
		px, _, _ := countNonWhiteInStrip(tt.Image(), 0, 190, 190, 200)
		return px
	}
	fadeOut := func() {
		tt.MoveTo(ui.Point{X: 50, Y: 50})
		tt.Advance(FadeDelay + FadeDuration + 100*time.Millisecond)
		tt.Frame()
		if vPixels() != 0 || hPixels() != 0 {
			t.Fatalf("expected both scrollbars faded out, got v=%d h=%d", vPixels(), hPixels())
		}
	}

	// 1. Shift + vertical wheel on a dual-axis container reveals the horizontal bar, not vertical.
	tt.Wheel(ui.Point{X: 100, Y: 100}, 0, 120, false, ui.Shift)
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	if hPixels() == 0 {
		t.Fatal("expected Shift+wheel to reveal horizontal scrollbar")
	}
	if vPixels() != 0 {
		t.Fatalf("expected Shift+wheel not to flash vertical scrollbar, got %d pixels", vPixels())
	}
	fadeOut()

	// 2. Handle.NotifyScroll explicitly summons the scrollbar even without wheelHost.OnScroll.
	handle.NotifyScroll(0, 120)
	tt.Frame()
	if vPixels() == 0 {
		t.Fatal("expected Handle.NotifyScroll(0, 120) to reveal vertical scrollbar")
	}
	fadeOut()

	// 3. Wheeling directly over the gutter bar scrolls and reveals the scrollbar without prior hover.
	tt.Wheel(ui.Point{X: 196, Y: 100}, 0, 120, false, 0)
	tt.Frame()
	if state.Y() <= 0 {
		t.Fatalf("expected wheel on vertical bar to scroll, got y=%v", state.Y())
	}
	if vPixels() == 0 {
		t.Fatal("expected wheel directly on vertical bar to reveal scrollbar")
	}
}

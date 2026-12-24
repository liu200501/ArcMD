package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/vault"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func openLongSource(t testing.TB) (*App, *ui.Tester, ui.Rect) {
	t.Helper()
	var raw strings.Builder
	for i := range 1500 {
		fmt.Fprintf(&raw, "第 %d 段，编辑 **Markdown** 源码时仍然可以看到 `code` 和 [链接](example.md)。\n\n", i)
	}
	a, tt := newTestApp(t)
	if err := vault.Write(root(a), "Long.md", raw.String()); err != nil {
		t.Fatal(err)
	}
	a.open("Long.md")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	for range 3 {
		tt.Frame()
	}
	r, ok := tt.Find("Markdown 源码视口")
	if !ok || a.doc.sourceLines.Count() != 3001 {
		t.Fatal("long note did not open in source mode")
	}
	return a, tt, r
}

func TestLongSourceScrollEditAndLocate(t *testing.T) {
	a, tt, viewport := openLongSource(t)
	d := a.doc
	p := ui.Point{X: viewport.X + viewport.W/2, Y: viewport.Y + viewport.H/2}
	checkViewport := func() {
		t.Helper()
		field, ok := tt.Find("Markdown 源码编辑器")
		if !ok || abs32Doc(field.H-viewport.H) > 1 || abs32Doc(field.Y-viewport.Y) > 1 {
			t.Fatalf("source field %+v, want it pinned inside %+v", field, viewport)
		}
		if diff := abs32Doc(d.previewScroll.Y() - d.sourceLines.ScrollY); diff > 1 {
			t.Fatalf("gutter and text scrolled apart by %.1f", diff)
		}
	}

	// Consecutive wheel events can arrive before the outer scrollbar has
	// published the preceding frame. The field must stay viewport-sized.
	tt.Scroll(p, 0, d.previewScroll.MaxY()*.8)
	for range 40 {
		tt.Scroll(p, 0, 39)
	}
	tt.Frame()
	checkViewport()
	before := d.preview
	wantLine := d.sourceLines.At(p.Y - viewport.Y + d.sourceLines.ScrollY - sourcePadTop)
	if wantLine < 2000 {
		t.Fatalf("scroll stayed at line %d", wantLine)
	}
	tt.ClickAt(p)
	tt.Compose("ceshi", 5)
	tt.Frame()
	if d.preview != before || !d.sourceComposing {
		t.Fatal("composition was committed before the input method finished")
	}
	tt.Type("测试")
	idx := strings.Index(d.preview, "测试")
	if idx < 0 || strings.Count(d.preview[:idx], "\n") != wantLine {
		t.Fatalf("edit missed visible line %d", wantLine+1)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.preview != before {
		t.Fatal("undo did not restore the source")
	}

	// A scrollbar jump is independent of the caret. Clicking its new
	// location must preserve the eye-line and resume viewport-sized editing.
	tt.MoveTo(ui.Point{X: viewport.X + viewport.W - 3, Y: p.Y})
	tt.Frame()
	y := d.previewScroll.Y()
	bar, _ := d.sourceScrollbar(viewport, nil)
	top, length := bar.Thumb()
	thumb := ui.Point{X: viewport.X + viewport.W - 3, Y: top + length/2}
	tt.Drag(thumb, ui.Point{X: thumb.X, Y: viewport.Y + viewport.H*.3})
	for range 3 {
		tt.Frame()
	}
	afterDrag := d.previewScroll.Y()
	if afterDrag >= y*.7 || afterDrag < 100 {
		t.Fatalf("scrollbar drag went from %.1f to %.1f", y, afterDrag)
	}
	checkViewport()
	wantLine = d.sourceLines.At(p.Y - viewport.Y + afterDrag - sourcePadTop)
	tt.ClickAt(p)
	for range 3 {
		tt.Frame()
	}
	checkViewport()
	if abs32Doc(d.previewScroll.Y()-afterDrag) > 2 {
		t.Fatalf("click moved the viewport from %.1f to %.1f", afterDrag, d.previewScroll.Y())
	}
	tt.Type("拖动")
	idx = strings.Index(d.preview, "拖动")
	if idx < 0 || strings.Count(d.preview[:idx], "\n") != wantLine {
		t.Fatalf("edit missed dragged-to line %d", wantLine+1)
	}

	tt.Key(ui.Ctrl, ui.KeyEnd)
	tt.Type("文末")
	if !strings.HasSuffix(d.preview, "文末") || d.sourceCaret != utf8.RuneCountInString(d.preview) {
		t.Fatal("keyboard navigation missed the end of the document")
	}
	tt.Frame()
	checkViewport()

	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("链接")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Frame()
	f := &d.sourceFind
	if len(f.matches) != 1500 || f.current != len(f.matches)-1 {
		t.Fatalf("search wrapped to match %d of %d", f.current+1, len(f.matches))
	}
	if sel := [2]int{d.sourceSelStart, d.sourceSelEnd}; sel != f.matches[f.current] || d.previewScroll.Y() < d.previewScroll.MaxY()*.95 {
		t.Fatalf("find did not select and reveal the final match: %v at %.1f", sel, d.previewScroll.Y())
	}
}

func TestLongSourceWheelGlide(t *testing.T) {
	a, tt, r := openLongSource(t)
	d := a.doc
	p := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	d.previewScroll.SetY(26000)
	tt.Advance(time.Second)
	start := d.sourceLines.ScrollY
	prev := start
	// Scroll() simulates a precise touchpad. Send discrete Windows wheel
	// notches instead, three frames apart, while the previous one is moving.
	const notch = 99
	for i := range 12 {
		if i%3 == 0 {
			tt.Wheel(p, 0, notch, false, 0)
		} else {
			tt.Frame()
		}
		y := d.sourceLines.ScrollY
		if y <= prev || y-prev >= notch || abs32Doc(y-d.previewScroll.Y()) > 1 {
			t.Fatalf("frame %d: text %.2f -> %.2f, gutter %.2f", i, prev, y, d.previewScroll.Y())
		}
		prev = y
	}
	tt.Advance(time.Second)
	check := func(want float32) {
		t.Helper()
		if abs32Doc(d.sourceLines.ScrollY-want) > 1 || abs32Doc(d.previewScroll.Y()-want) > 1 {
			t.Fatalf("text %.2f, gutter %.2f, want %.2f", d.sourceLines.ScrollY, d.previewScroll.Y(), want)
		}
	}
	check(start + 4*notch)

	tt.Wheel(p, 0, 3*notch, false, 0)
	turn := d.sourceLines.ScrollY
	tt.Wheel(p, 0, -notch, false, 0)
	if d.sourceLines.ScrollY >= turn {
		t.Fatal("reversing the wheel did not change direction immediately")
	}
	tt.Advance(time.Second)
	check(turn - notch)

	tt.Wheel(p, 0, notch, false, 0)
	stop := d.sourceLines.ScrollY
	tt.ClickAt(p)
	tt.Advance(time.Second)
	check(stop)

	tt.Wheel(p, 0, notch, false, 0)
	want := d.sourceLines.ScrollY - 17
	tt.Scroll(p, 0, -17)
	check(want)
	tt.Advance(time.Second)
	check(want)

	gutter := ui.Point{X: r.X - 12, Y: p.Y}
	tt.Wheel(gutter, 0, notch, false, 0)
	if y := d.sourceLines.ScrollY; y <= want || y >= want+notch {
		t.Fatalf("gutter wheel did not glide: %.2f -> %.2f", want, y)
	}
	d.previewScroll.SetY(start)
	tt.Advance(time.Second)
	check(start)

	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Wheel(p, 0, notch, false, 0)
	check(start + notch)
}

func TestSourceWheelSettlesAtDeepOffset(t *testing.T) {
	// Model a tall note with scroll metrics instead of shaping hundreds of
	// thousands of lines. Here float32 offsets are a whole DIP apart.
	const start = 1 << 23
	d := &document{}
	tt := ui.NewTester(func() {
		v := &sourceTextViewport{
			gutter:  ui.Box().Style(s.Height(20)),
			field:   ui.TextAreaBase(ui.NewSignal("")),
			metrics: ui.NewSignal(sourceScrollMetrics{maxY: start + 1000}),
		}
		v.field.Style(s.Height(100))
		v.bindWheel(d)
		d.previewScroll.view = v
	}, 600, 400)
	d.previewScroll.SetY(start)
	tt.Frame()
	tt.Wheel(ui.Point{X: 100, Y: 50}, 0, 99, false, 0)
	tt.Advance(time.Second)
	running := d.previewScroll.view.wheel.Running()
	if got := d.previewScroll.Y(); got != start+99 || running {
		t.Fatalf("wheel stopped at %.1f, want %d, running=%v", got, start+99, running)
	}
}

func TestLongSourceDeepCaretAndSplit(t *testing.T) {
	a, tt, viewport := openLongSource(t)
	d := a.doc
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	target := d.ed.Doc.Blocks[1300]
	leaf, ok := d.ed.Engine.LeafByID(target.ID)
	if !ok {
		t.Fatal("missing paragraph in rich text")
	}
	d.ed.SetSelection(leaf.Start, leaf.Start)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	for range 4 {
		tt.Frame()
	}
	field, ok := tt.Find("Markdown 源码编辑器")
	row := d.sourceLines.Top(2600) - d.previewScroll.Y()
	if !ok || abs32Doc(field.H-viewport.H) > 1 || row < 0 || row > viewport.H*.6 {
		t.Fatalf("opening at a deep caret: field height %.1f, row at %.1f of %.1f", field.H, row, viewport.H)
	}
	tt.Type("起点")
	if !strings.Contains(d.preview, "起点第 1300 段") {
		t.Fatal("source input missed the rich text caret")
	}

	a.toggleSourceSplit(d)
	for range 4 {
		tt.Frame()
	}
	if d.sourcePreviewEd == nil || d.sourcePreviewEd.Scroll.Y() <= 0 {
		t.Fatal("rendered preview did not locate the deep caret")
	}
	src, ok := tt.Find("Markdown 源码视口")
	if !ok {
		t.Fatal("missing split source viewport")
	}
	p := ui.Point{X: src.X + src.W/2, Y: src.Y + src.H/2}
	tt.ClickAt(p)
	for range 3 {
		tt.Frame()
	}
	prev := d.sourcePreviewEd.Scroll.Y()
	for range 20 {
		tt.Scroll(p, 0, 40)
	}
	tt.Frame()
	field, _ = tt.Find("Markdown 源码编辑器")
	if abs32Doc(field.H-src.H) > 1 || d.sourcePreviewEd.Scroll.Y() <= prev {
		t.Fatalf("source-led split scroll: field height %.1f of %.1f, preview %.1f -> %.1f", field.H, src.H, prev, d.sourcePreviewEd.Scroll.Y())
	}
	// Scroll over the rendered pane, away from the source selection.
	// Its pixel seek must keep the source field viewport-sized without
	// disturbing that selection.
	beforeY, beforeCaret := d.previewScroll.Y(), d.sourceCaret
	previewPoint := ui.Point{X: src.X - 100, Y: p.Y}
	beforeStats := tt.Stats()
	for range 8 {
		tt.Scroll(previewPoint, 0, -110)
	}
	for range 3 {
		tt.Frame()
	}
	field, _ = tt.Find("Markdown 源码编辑器")
	if abs32Doc(field.H-src.H) > 1 {
		t.Fatalf("preview-led scroll expanded source field: height %.1f of %.1f", field.H, src.H)
	}
	if shaped := tt.Stats().Shaped - beforeStats.Shaped; shaped > 300 {
		t.Fatalf("preview-led scroll shaped %d paragraphs, want only visible lines", shaped)
	}
	if d.previewScroll.Y() >= beforeY || d.sourceCaret != beforeCaret {
		t.Fatalf("preview-led scroll: source %.1f -> %.1f, caret %d -> %d", beforeY, d.previewScroll.Y(), beforeCaret, d.sourceCaret)
	}
	a.toggleSourceSplit(d)
	for range 3 {
		tt.Frame()
	}
	y := d.previewScroll.Y()
	if y < viewport.H || d.sourceCaret == 0 {
		t.Fatal("closing split preview lost the reading position or caret")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if strings.Contains(d.preview, "起点") {
		t.Fatal("split transition lost the native undo history")
	}
}

func TestLongSourceSplitSwitchesFromPreviewWheelToSourceScrollbar(t *testing.T) {
	a, tt, _ := openLongSource(t)
	d := a.doc
	a.toggleSourceSplit(d)
	tt.Advance(400 * time.Millisecond)
	src, ok := tt.Find("Markdown 源码视口")
	if !ok {
		t.Fatal("missing source viewport")
	}
	preview := ui.Point{X: src.X - 100, Y: src.Center().Y}
	tt.Wheel(preview, 0, 400, false, 0)
	tt.Advance(400 * time.Millisecond)
	before := d.sourcePreviewEd.Scroll.Y()
	if before <= 0 || d.sourceLines.ScrollY <= 0 {
		t.Fatal("preview wheel did not move both panes")
	}
	bar, _ := d.sourceScrollbar(src, nil)
	top, length := bar.Thumb()
	thumb := ui.Point{X: src.X + src.W - 4, Y: top + length/2}
	tt.Drag(thumb, ui.Point{X: thumb.X, Y: src.Center().Y})
	tt.Advance(400 * time.Millisecond)
	if d.sourceLines.ScrollY < d.previewScroll.MaxY()*.3 || d.sourcePreviewEd.Scroll.Y() <= before {
		t.Fatalf("source drag did not move both panes: source %.1f, preview %.1f -> %.1f", d.sourceLines.ScrollY, before, d.sourcePreviewEd.Scroll.Y())
	}
	if fraction := d.sourcePreviewEd.Scroll.Y() / d.sourcePreviewEd.Scroll.MaxY(); abs32Doc(fraction-.5) > .01 {
		t.Fatalf("dragging the source thumb to the middle left preview at %.2f%%", 100*fraction)
	}
	line := d.sourceLines.At(d.sourceLines.ScrollY)
	tt.Wheel(preview, 0, -400, false, 0)
	tt.Advance(400 * time.Millisecond)
	if got := d.sourceLines.At(d.sourceLines.ScrollY); got >= line {
		t.Fatalf("preview did not regain scroll control: line %d -> %d", line, got)
	}
}

func TestSourceScrollbarReachesViewportBottom(t *testing.T) {
	a, tt, _ := openLongSource(t)
	d := a.doc
	for _, split := range []bool{false, true} {
		if split {
			a.toggleSourceSplit(d)
			tt.Advance(400 * time.Millisecond)
		}
		src, ok := tt.Find("Markdown 源码视口")
		if !ok {
			t.Fatal("missing source viewport")
		}
		tt.Scroll(src.Center(), 0, d.previewScroll.MaxY())
		tt.Advance(400 * time.Millisecond)
		track := d.previewScroll.view.track.LayoutBounds()
		bar, shared := d.sourceScrollbar(track, nil)
		top, length := bar.Thumb()
		if gap := src.Y + src.H - top - length; gap < 0 || gap > 3 || shared != split {
			t.Fatalf("split=%v: bottom gap %.1f, shared=%v", split, gap, shared)
		}
		if gap := d.previewScroll.MaxY() - d.sourceLines.ScrollY; abs32Doc(gap) > 1 {
			t.Fatalf("split=%v: source stopped %.1f DIP short", split, gap)
		}
		if split && abs32Doc(d.sourcePreviewEd.Scroll.MaxY()-d.sourcePreviewEd.Scroll.Y()) > 1 {
			t.Fatal("preview did not reach the bottom")
		}
		// The part that used to lie below the track must accept drags.
		x := src.X + src.W - 4
		tt.Drag(ui.Point{X: x, Y: top + length/2}, ui.Point{X: x, Y: src.Y})
		tt.Advance(400 * time.Millisecond)
		if d.sourceLines.ScrollY > 1 || split && d.sourcePreviewEd.Scroll.Y() > 1 {
			t.Fatalf("split=%v: dragging from the bottom did not return to the top", split)
		}
	}
}

func TestLongSourceProgrammaticScrollStaysViewportSized(t *testing.T) {
	var raw strings.Builder
	for i := range 1500 {
		fmt.Fprintf(&raw, "第 %d 段，编辑 **Markdown** 源码时仍然可以看到 `code` 和 [链接](example.md)。\n\n", i)
	}
	a, tt := newTestApp(t)
	if err := vault.Write(root(a), "LongRestored.md", raw.String()); err != nil {
		t.Fatal(err)
	}
	a.open("LongRestored.md")
	tt.Frame()

	// Opening source mode at a restored deep reading position must keep the
	// TextArea viewport-sized and lay out only visible lines instead of the
	// entire 3,001-line document.
	const wantRestoreY = float32(26000)
	beforeOpen := tt.Stats()
	a.toggleSource()
	a.doc.previewScroll.SetY(wantRestoreY)
	a.doc.previewScrollCenterPending = false
	for range 4 {
		tt.Frame()
	}
	d := a.doc
	vp, ok := tt.Find("Markdown 源码视口")
	if !ok || d.sourceLines.Count() != 3001 {
		t.Fatal("long note did not open in source mode")
	}
	field, ok := tt.Find("Markdown 源码编辑器")
	if !ok || abs32Doc(field.H-vp.H) > 1 || abs32Doc(field.Y-vp.Y) > 1 {
		t.Fatalf("restored source field %+v, want it pinned inside %+v", field, vp)
	}
	if shaped := tt.Stats().Shaped - beforeOpen.Shaped; shaped > 300 {
		t.Fatalf("restored source open shaped %d paragraphs, want only visible lines", shaped)
	}
	if abs32Doc(d.previewScroll.Y()-wantRestoreY) > 10 || abs32Doc(d.previewScroll.Y()-d.sourceLines.ScrollY) > 1.5 {
		t.Fatalf("restored scroll mismatch: previewScroll=%.1f linesScroll=%.1f want=%.1f", d.previewScroll.Y(), d.sourceLines.ScrollY, wantRestoreY)
	}

	// Precise scrolling from the restored position stays fast and viewport-sized.
	p := ui.Point{X: vp.X + vp.W/2, Y: vp.Y + vp.H/2}
	beforeWheel := tt.Stats()
	for i := range 12 {
		dy := float32(99)
		if i%2 == 1 {
			dy = -99
		}
		tt.Scroll(p, 0, dy)
		tt.Frame()
	}
	field, _ = tt.Find("Markdown 源码编辑器")
	if abs32Doc(field.H-vp.H) > 1 || abs32Doc(d.previewScroll.Y()-d.sourceLines.ScrollY) > 1.5 {
		t.Fatalf("wheel after restore broke viewport: field=%+v vp=%+v scroll=%.1f/%.1f", field, vp, d.previewScroll.Y(), d.sourceLines.ScrollY)
	}
	if shaped := tt.Stats().Shaped - beforeWheel.Shaped; shaped > 200 {
		t.Fatalf("wheel after restore shaped %d paragraphs", shaped)
	}

	// Programmatic seeks preserve active IME composition and caret; committing
	// the composition reveals the caret and inserts at the original line.
	tt.ClickAt(p)
	tt.Frame()
	wantLine := d.sourceLines.At(p.Y - vp.Y + d.sourceLines.ScrollY - sourcePadTop)
	beforeText := d.preview
	tt.Compose("ceshi", 5)
	tt.Frame()
	if !d.sourceComposing {
		t.Fatal("expected active IME composition")
	}
	d.previewScroll.SetY(4000)
	for range 3 {
		tt.Frame()
	}
	if !d.sourceComposing || d.preview != beforeText {
		t.Fatal("programmatic scroll broke active IME composition")
	}
	if abs32Doc(d.previewScroll.Y()-4000) > 10 || abs32Doc(d.sourceLines.ScrollY-4000) > 10 {
		t.Fatalf("programmatic scroll during composition landed at %.1f/%.1f", d.previewScroll.Y(), d.sourceLines.ScrollY)
	}
	tt.Type("保留")
	tt.Frame()
	idx := strings.Index(d.preview, "保留")
	if idx < 0 || strings.Count(d.preview[:idx], "\n") != wantLine {
		t.Fatalf("committed composition missed original line %d", wantLine+1)
	}
	if d.previewScroll.Y() < 20000 || abs32Doc(d.previewScroll.Y()-d.sourceLines.ScrollY) > 1.5 {
		t.Fatalf("committing composition did not reveal caret: scroll=%.1f/%.1f", d.previewScroll.Y(), d.sourceLines.ScrollY)
	}
}

func TestLongSourceSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render the long source viewport")
	a, tt, r := openLongSource(t)
	p := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.Scroll(p, 0, a.doc.previewScroll.MaxY()*.85)
	tt.ClickAt(p)
	tt.Frame()
	writePNG(t, filepath.Join(dir, "source-long-document.png"), tt.Image())
}

func BenchmarkLongMarkdownSource(b *testing.B) {
	for _, location := range []string{"Start", "Deep", "Restored", "SplitDeep"} {
		for _, op := range []string{"Scroll", "Type"} {
			b.Run(location+"/"+op, func(b *testing.B) {
				a, tt, r := openLongSource(b)
				if location == "SplitDeep" {
					a.toggleSourceSplit(a.doc)
					for range 4 {
						tt.Frame()
					}
					r, _ = tt.Find("Markdown 源码视口")
				}
				p := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
				switch location {
				case "Restored":
					a.doc.previewScroll.SetY(a.doc.previewScroll.MaxY() * .85)
					for range 3 {
						tt.Frame()
					}
					if a.doc.previewScroll.Y() < a.doc.previewScroll.MaxY()*.8 {
						b.Fatal("failed to reach restored scroll position")
					}
				case "Deep", "SplitDeep":
					tt.Scroll(p, 0, a.doc.previewScroll.MaxY()*.85)
					tt.Frame()
					if a.doc.previewScroll.Y() < a.doc.previewScroll.MaxY()*.8 {
						b.Fatal("failed to reach deep scroll position")
					}
				}
				if op == "Type" || location != "Restored" {
					tt.ClickAt(p)
				}
				origLen := len(a.doc.preview)
				startY := a.doc.previewScroll.Y()
				var moved bool
				b.ReportAllocs()
				for i := 0; b.Loop(); i++ {
					if op == "Type" {
						tt.Type("字")
					} else {
						dy := float32(40)
						if i%80 >= 40 {
							dy = -dy
						}
						tt.Scroll(p, 0, dy)
						moved = moved || a.doc.previewScroll.Y() != startY
					}
				}
				if op == "Scroll" && !moved || op == "Type" && len(a.doc.preview) != origLen+b.N*len("字") {
					b.Fatal("input did not reach the source editor")
				}
			})
		}
	}
	b.Run("SplitDeep/PreviewScroll", func(b *testing.B) {
		a, tt, _ := openLongSource(b)
		a.toggleSourceSplit(a.doc)
		for range 4 {
			tt.Frame()
		}
		r, _ := tt.Find("Markdown 源码视口")
		srcPt := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
		tt.Scroll(srcPt, 0, a.doc.previewScroll.MaxY()*.5)
		for range 3 {
			tt.Frame()
		}
		prevPt := ui.Point{X: r.X - 100, Y: r.Y + r.H/2}
		startY := a.doc.previewScroll.Y()
		var moved bool
		b.ReportAllocs()
		for i := 0; b.Loop(); i++ {
			dy := float32(40)
			if i%80 >= 40 {
				dy = -dy
			}
			tt.Scroll(prevPt, 0, dy)
			moved = moved || a.doc.previewScroll.Y() != startY
		}
		if !moved {
			b.Fatal("preview scroll did not drive the source editor")
		}
	})
}

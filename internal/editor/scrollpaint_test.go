package editor

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/uiscroll"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestMouseWheelReversesInShortDocument(t *testing.T) {
	e, tt := newTester(strings.Repeat("A line of text.\n\n", 60))
	at := ui.Point{X: 350, Y: 290}
	tt.MoveTo(at)
	tt.Scroll(at, 0, 500)
	tt.Advance(time.Second)
	rev, layout := e.mount.revision.Peek(), e.rowsLaid
	// Reverse while the preceding notches are still moving the page.
	// Each turn starts at the visible row, discarding the old destination.
	const notch = 99
	var from float32
	for _, dy := range []float32{notch, notch, notch, -notch, -notch, notch} {
		from = e.Scroll.Y()
		tt.Wheel(at, 0, dy, false, 0)
		if step := e.Scroll.Y() - from; step*dy <= 0 || abs32(step) >= notch {
			t.Fatalf("wheel %v at %v moved %v on its first frame", dy, from, step)
		}
	}
	tt.Advance(time.Second)
	if y := e.Scroll.Y(); abs32(y-(from+notch)) > 1 {
		t.Fatalf("last reversal from %v settled at %v, want %v", from, y, from+notch)
	}
	if e.mount.revision.Peek() != rev || e.rowsLaid != layout {
		t.Fatal("scrolling plain paragraphs invalidated the editor or repeated layout")
	}
}

func TestMouseWheelSlowsIntoDocumentEdges(t *testing.T) {
	e, tt := newTester(strings.Repeat("A line of text.\n\n", 60))
	at := ui.Point{X: 350, Y: 290}
	tt.MoveTo(at)
	// A default Windows notch is three lines of 33 DIP. With only half
	// a notch left, the glide should ease over the remaining distance.
	const notch = 99
	for _, dy := range []float32{notch, -notch} {
		edge := e.Scroll.MaxY()
		if dy < 0 {
			edge = 0
		}
		start := edge - dy/2
		tt.Scroll(at, 0, start-e.Scroll.Y())
		tt.Advance(time.Second)
		tt.Wheel(at, 0, dy, false, 0)
		first := e.Scroll.Y()
		tt.Frame()
		second := e.Scroll.Y()
		if (first-start)*dy <= 0 || (second-first)*dy <= 0 || (edge-second)*dy <= 0 {
			t.Errorf("wheel from %v to %v stopped abruptly: first frames %v, %v", start, edge, first, second)
		}
		tt.Advance(time.Second)
		if y := e.Scroll.Y(); y != edge {
			t.Errorf("wheel settled at %v, want %v", y, edge)
		}
	}
}

func TestMouseWheelLeavesDocumentEdges(t *testing.T) {
	for _, pages := range []struct {
		name       string
		paragraphs int
	}{
		{"ordinary", 60},
		{"virtualized", virtualizeLeafThreshold + 40},
	} {
		t.Run(pages.name, func(t *testing.T) {
			e, tt := newTester(strings.Repeat("A line of text.\n\n", pages.paragraphs))
			at := ui.Point{X: 350, Y: 290}
			tt.MoveTo(at)
			for _, inward := range []float32{99, -99} {
				edge := float32(0)
				if inward < 0 {
					edge = e.Scroll.MaxY()
				}
				tt.Scroll(at, 0, edge-e.Scroll.Y())
				for range 3 {
					tt.Wheel(at, 0, -inward, false, 0)
				}
				if y := e.Scroll.Y(); y != edge {
					t.Fatalf("outward notches moved the document from %v to %v", edge, y)
				}
				tt.Wheel(at, 0, inward, false, 0)
				if y := e.Scroll.Y(); (y-edge)*inward <= 0 {
					t.Fatalf("first inward notch from %v reached %v on the next frame", edge, y)
				}
				tt.Advance(time.Second)
				if y := e.Scroll.Y(); abs32(y-(edge+inward)) > 1 {
					t.Fatalf("inward notch from %v settled at %v, want %v", edge, y, edge+inward)
				}
			}
		})
	}
}

func TestWheelPaintsDestinationOnFirstFrame(t *testing.T) {
	for _, count := range []int{140, virtualizeLeafThreshold + 100} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			doc := document.New()
			doc.Blocks = nil
			for i := range count {
				// Start on a blank viewport. Even a display list without
				// clipped glyphs must be redrawn when the page moves.
				line := ""
				if i >= 50 {
					line = fmt.Sprintf("Row %d. Scroll to read this paragraph.", i)
				}
				doc.Blocks = append(doc.Blocks, document.NewBlock("paragraph", line))
			}
			e := FromOwnedDocument(doc)
			const inset = 120
			tt := ui.NewTester(func() {
				ui.Column().Style(style.Grow(1)).Children(func() {
					ui.Box().Style(style.Height(inset))
					pane := ui.Column().Style(style.Grow(1), style.MinHeight(0))
					if count > virtualizeLeafThreshold {
						// Draw the inset pane in its own coordinate system, as a
						// faded window panel does during a transition.
						pane.Cache()
					}
					pane.Children(func() {
						View(e, Options{Width: 800, Theme: ui.Current().Theme()})
					})
				})
			}, 800, inset+640)
			point := ui.Point{X: 350, Y: 300}
			tt.MoveTo(point)
			tt.Frame()

			tail := len(e.rows) - 30
			if count > virtualizeLeafThreshold && e.indexedRow(tail).layout != nil {
				t.Fatal("expected the destination paragraph to be unshaped")
			}
			for _, index := range []int{tail, 55} {
				y := e.indexedRow(index).rect.Y
				tt.Scroll(point, 0, y-e.Scroll.Y())
				first := tt.Image()
				if abs32(e.Scroll.Y()-y) > 1 {
					t.Fatalf("wheel reached %v, want %v", e.Scroll.Y(), y)
				}
				e.mount.surface.Repaint()
				tt.Frame()
				settled := tt.Image()
				var topHasText, bottomHasText bool
				for y := inset + 10; y < inset+630; y++ {
					paper := settled.RGBAAt(740, y)
					for x := 100; x < 640; x++ {
						want := settled.RGBAAt(x, y)
						if want != paper {
							topHasText = topHasText || y < inset+60
							bottomHasText = bottomHasText || y > inset+580
						}
						if first.RGBAAt(x, y) != want {
							t.Fatalf("row %d first wheel frame differs from settled text at (%d,%d)", index, x, y)
						}
					}
				}
				if !topHasText || !bottomHasText {
					t.Fatalf("row %d missing text near a viewport edge: top=%v bottom=%v", index, topHasText, bottomHasText)
				}
			}
		})
	}
}

func TestWheelKeepsDistanceThroughVirtualReflow(t *testing.T) {
	// The formulas make the first exact layout shorter than its estimate.
	const paragraph = "Consider $\\sum_{i=1}^{n} \\frac{\\alpha_i}{\\sqrt{\\beta_i^2 + \\gamma_i^2}}$ and $\\begin{pmatrix} a_{11} & a_{12} \\\\ a_{21} & a_{22} \\end{pmatrix}$ in the next step.\n\n"
	for _, dy := range []float32{90, -90} {
		land := func(precise, wait bool) (int, float32) {
			e, tt := newTester(strings.Repeat(paragraph, 920))
			at := ui.Point{X: 320, Y: 280}
			tt.MoveTo(at)
			target := e.indexedRow(700).rect.Y + 2
			tt.Scroll(at, 0, target-e.Scroll.Y())
			for range 12 {
				if wait {
					tt.Advance(time.Second)
				}
				if precise {
					tt.Scroll(at, 0, dy)
				} else {
					// Tester.Scroll always reports a precise device.
					e.services.Post(func() {
						if !e.scrollVirtualPage(canvasinput.Event{Kind: canvasinput.Scroll, DY: dy}) {
							t.Fatal("virtual page did not handle the mouse wheel")
						}
					})
					tt.Frame()
				}
			}
			tt.Advance(time.Second)
			anchor := e.resizeAnchor()
			return e.rowIDs[anchor.id], anchor.offset
		}
		// Physical offsets can differ while offscreen rows are estimates.
		// Compare the actual paragraph and offset being read.
		for _, precise := range []bool{true, false} {
			wantRow, wantOffset := land(precise, true)
			row, off := land(precise, false)
			if row != wantRow || abs32(off-wantOffset) > 1 {
				t.Fatalf("12 × %v DIP (precise=%v) reached row %d +%.1f, want %d +%.1f", dy, precise, row, off, wantRow, wantOffset)
			}
		}
	}
}

func TestWheelWarmupOnlyCachesUpcomingParagraphs(t *testing.T) {
	e, tt := newTester(strings.Repeat("下一段有公式 $x^2$，以及一些正文。\n\n", virtualizeLeafThreshold+500))
	defer tt.Close()
	for _, direction := range []float32{1, -1} {
		e.services.Post(func() {
			// Move to a cold region without running the next layout pass.
			e.Scroll.SetY(e.indexedRow(len(e.rows) / 2).rect.Y)
			y := e.Scroll.Y()
			e.scrollGlide.to = y + direction*600
			top := y + e.viewport
			if direction < 0 {
				top = y - 400
			}
			targets := e.collectUnshapedRows(top, top+400, false)
			if len(targets) < 4 {
				t.Fatalf("need a cold scroll region, got %d targets", len(targets))
			}
			i := targets[0]
			if direction < 0 {
				i = targets[len(targets)-1]
			}
			r := e.indexedRow(i)
			id := r.leaf.Block.ID
			before, height, rect := len(e.cache), e.height, r.rect
			e.resizePending = true
			e.warmWheelParagraphs()
			e.resizePending = false
			if len(e.cache) != before {
				t.Fatal("warmed stale widths during resize")
			}
			e.warmWheelParagraphs()
			cached := e.cache[id]
			if n := len(e.cache) - before; n < 1 || n > 3 || cached.layout == nil {
				t.Fatalf("direction %v: cached %d rows, nearest cached=%v", direction, n, cached.layout != nil)
			}
			if r.layout != nil || r.rect != rect || e.height != height || e.Scroll.Y() != y {
				t.Fatal("speculative shaping changed the visible layout")
			}
			e.materializeRows([]int{i}, &e.cacheTheme)
			if e.indexedRow(i).layout != cached.layout {
				t.Fatal("visible pass did not reuse warmed layout")
			}
		})
		tt.Frame()
	}
}

func TestWheelWarmupRunsBetweenFramesAndStopsForOutline(t *testing.T) {
	e, tt := newTester(strings.Repeat("滚动到下一段 $x^2$。\n\n", virtualizeLeafThreshold+500))
	defer tt.Close()
	e.services.Post(func() {
		if !e.scrollVirtualPage(canvasinput.Event{Kind: canvasinput.Scroll, DY: 4000}) {
			t.Fatal("mouse wheel did not start a virtual glide")
		}
	})
	tt.Frame()
	if e.mount.cancelWarm == nil {
		t.Fatal("wheel frame did not schedule warmup")
	}
	top := e.Scroll.Y() + e.viewport
	targets := e.collectUnshapedRows(top, top+400, false)
	if len(targets) == 0 {
		t.Fatal("expected cold paragraphs ahead of the viewport")
	}
	i := targets[0]
	id := e.indexedRow(i).leaf.Block.ID
	if _, ok := e.cache[id]; ok {
		t.Fatal("expected an uncached paragraph before the timer")
	}
	// Check after warmup but before paint can fill the cache.
	checked := false
	e.services.Post(func() {
		ui.Current().After(0, func() {
			checked = true
			if e.cache[id].layout == nil || e.indexedRow(i).layout != nil {
				t.Fatal("wheel timer did not warm the upcoming paragraph independently of layout")
			}
			e.jumpTo(e.Doc.Blocks[0].ID, 0)
		})
	})
	tt.Frame()
	if !checked || !e.outlineState.jump.active() || e.scrollGlide.active || e.scrollGlide.wheel {
		t.Fatal("outline jump did not take over from the wheel glide")
	}
	for range 3 {
		if e.mount.cancelWarm != nil {
			t.Fatal("outline jump scheduled a wheel warmup")
		}
		tt.Frame()
	}
}

func TestWheelWarmupCancelledBeforeTimer(t *testing.T) {
	e, tt := newTester(strings.Repeat("滚动测试。\n\n", virtualizeLeafThreshold+500))
	defer tt.Close()
	e.services.Post(func() {
		e.scrollVirtualPage(canvasinput.Event{Kind: canvasinput.Scroll, DY: 4000})
	})
	tt.Frame()
	m := e.mount
	if m.cancelWarm == nil {
		t.Fatal("expected pending wheel warmup")
	}
	cancelled := false
	cancel := m.cancelWarm
	m.cancelWarm = func() {
		cancelled = true
		cancel()
	}
	e.services.Post(func() {
		e.jumpTo(e.Doc.Blocks[0].ID, 0)
		if !cancelled || m.cancelWarm != nil || e.scrollGlide != (scrollGlideState{}) {
			t.Fatal("outline jump did not immediately cancel wheel warmup and reset the glide")
		}
	})
	tt.Frame()
}

func TestVirtualWheelGlideStaysOnPureScroll(t *testing.T) {
	doc := document.New()
	doc.Blocks = nil
	for i := range virtualizeLeafThreshold + 80 {
		doc.Blocks = append(doc.Blocks, document.NewBlock("paragraph", fmt.Sprintf("Virtual paragraph %d for pure scroll glide.", i)))
	}
	e := FromOwnedDocument(doc)
	tt := ui.NewTester(func() {
		View(e, Options{Width: 800, Theme: ui.Current().Theme()})
	}, 800, 640)
	tt.Frame()

	revBefore := e.mount.revision.Peek()
	e.services.Post(func() {
		if !e.scrollVirtualPage(canvasinput.Event{Kind: canvasinput.Scroll, DY: 120}) {
			t.Fatal("virtual page did not handle mouse wheel")
		}
	})
	for range 8 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		if got := e.mount.revision.Peek(); got != revBefore {
			t.Fatalf("virtual wheel glide bumped revision from %d to %d during glide", revBefore, got)
		}
	}
	tt.Advance(time.Second)
	tt.Frame()
	if e.scrollGlide.active || e.scrollGlide.wheel || e.mount.cancelWarm != nil {
		t.Fatal("completed wheel glide left warmup active")
	}
	if e.Scroll.Y() <= 0 {
		t.Fatalf("expected scroll offset > 0 after wheel glide, got %v", e.Scroll.Y())
	}
	if got := e.mount.revision.Peek(); got != revBefore {
		t.Fatalf("virtual wheel glide bumped revision from %d to %d", revBefore, got)
	}
}

func TestPointerMoveInBodyDoesNotBumpRevision(t *testing.T) {
	doc := document.New()
	doc.Blocks = nil
	for i := range 20 {
		doc.Blocks = append(doc.Blocks, document.NewBlock("paragraph", fmt.Sprintf("Body paragraph %d for pointer movement check.", i)))
	}
	e := FromOwnedDocument(doc)
	tt := ui.NewTester(func() {
		View(e, Options{Width: 800, Theme: ui.Current().Theme()})
	}, 800, 640)
	tt.MoveTo(ui.Point{X: 320, Y: 220})
	tt.Frame()

	revBefore := e.mount.revision.Peek()
	for _, pt := range []ui.Point{
		{X: 340, Y: 250},
		{X: 380, Y: 290},
		{X: 420, Y: 330},
		{X: 360, Y: 360},
	} {
		tt.MoveTo(pt)
		tt.Frame()
		if got := e.mount.revision.Peek(); got != revBefore {
			t.Fatalf("pointer move to %v bumped revision from %d to %d", pt, revBefore, got)
		}
	}
}

func TestSelectionScrollStaysOnPureScroll(t *testing.T) {
	doc := document.New()
	doc.Blocks = nil
	for i := range 80 {
		doc.Blocks = append(doc.Blocks, document.NewBlock("paragraph", fmt.Sprintf("Paragraph %d for plain text selection scroll.", i)))
	}
	e := FromOwnedDocument(doc)
	tt := ui.NewTester(func() {
		View(e, Options{Width: 800, Theme: ui.Current().Theme()})
	}, 800, 640)
	point := ui.Point{X: 350, Y: 300}
	tt.MoveTo(point)
	tt.Frame()

	e.services.Post(func() {
		e.Focus()
		e.Anchor = 2
		e.Caret = 14
		e.invalidate()
	})
	tt.Frame()
	tt.Frame()

	revBefore := e.mount.revision.Peek()
	tt.Scroll(point, 0, 260)
	tt.Frame()
	if e.Scroll.Y() <= 100 {
		t.Fatalf("expected scroll offset > 100, got %v", e.Scroll.Y())
	}
	if got := e.mount.revision.Peek(); got != revBefore {
		t.Fatalf("scrolling with selection bumped revision from %d to %d", revBefore, got)
	}
}

func TestCodeLineNumberCacheReusedAcrossScroll(t *testing.T) {
	doc := document.New()
	var lines []string
	for i := 1; i <= 40; i++ {
		lines = append(lines, fmt.Sprintf("line%d := %d", i, i))
	}
	codeBlk := document.NewBlock("code", strings.Join(lines, "\n"))
	codeBlk.Language = "go"
	doc.Blocks = []*document.Block{codeBlk}
	for i := range 60 {
		doc.Blocks = append(doc.Blocks, document.NewBlock("paragraph", fmt.Sprintf("Trailing paragraph %d to allow scroll.", i)))
	}
	e := FromOwnedDocument(doc)
	tt := ui.NewTester(func() {
		View(e, Options{Width: 800, Theme: ui.Current().Theme()})
	}, 800, 640)
	tt.Frame()

	if len(e.uiTextCache) == 0 {
		t.Fatal("expected uiTextCache to be populated after painting code block line numbers")
	}
	savedEntry, ok := e.codeLineStarts[codeBlk.ID]
	if !ok || len(savedEntry.starts) != 40 {
		t.Fatalf("expected 40 cached code line starts, got ok=%v len=%d", ok, len(savedEntry.starts))
	}
	var savedKey uiTextCacheKey
	var foundKey bool
	for k := range e.uiTextCache {
		if k.text == "1" {
			savedKey = k
			foundKey = true
			break
		}
	}
	if !foundKey {
		t.Fatal("expected cached TextLayout entry for line number \"1\"")
	}
	savedTL := e.uiTextCache[savedKey]

	tt.Scroll(ui.Point{X: 350, Y: 300}, 0, 120)
	tt.Frame()
	tt.Scroll(ui.Point{X: 350, Y: 300}, 0, -120)
	tt.Frame()

	if gotTL := e.uiTextCache[savedKey]; gotTL != savedTL {
		t.Fatalf("expected cached TextLayout pointer %p to be reused across scroll, got %p", savedTL, gotTL)
	}
	afterEntry, ok := e.codeLineStarts[codeBlk.ID]
	if !ok || afterEntry.stamp != savedEntry.stamp || &afterEntry.starts[0] != &savedEntry.starts[0] {
		t.Fatal("expected codeLineStarts cache entry to be reused across scroll")
	}
}

func diffPixelsInStrip(base, cur *image.RGBA, x0, x1, y0, y1 int) int {
	b := cur.Bounds()
	x0 = max(x0, b.Min.X)
	x1 = min(x1, b.Max.X)
	y0 = max(y0, b.Min.Y)
	y1 = min(y1, b.Max.Y)
	changed := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if cur.RGBAAt(x, y) != base.RGBAAt(x, y) {
				changed++
			}
		}
	}
	return changed
}

func TestScrollbarVisibleOnMouseWheelAfterClickAndFade(t *testing.T) {
	for _, tc := range []struct {
		name       string
		paragraphs int
	}{
		{"ordinary", 60},
		{"virtualized", virtualizeLeafThreshold + 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := document.New()
			doc.Blocks = nil
			for i := range tc.paragraphs {
				doc.Blocks = append(doc.Blocks, document.NewBlock("paragraph", fmt.Sprintf("Paragraph %d for scrollbar visibility regression check.", i)))
			}
			e := FromOwnedDocument(doc)
			th := *ui.LightTheme()
			th.Background = style.RGB(255, 255, 255)
			th.Accent = style.Hex("#2563EB")
			th.ScrollbarStyle = uiscroll.StyleFor(th.Accent, th.Text, false, true)

			const w, h = 800, 640
			tt := ui.NewTester(func() {
				ui.Themed(&th).Style(style.Width(w), style.Height(h), style.Background(style.RGB(255, 255, 255))).Children(func() {
					View(e, Options{Width: w, Theme: &th})
				})
			}, w, h)
			tt.Frame()

			if e.Scroll.MaxY() <= 200 {
				t.Fatalf("expected scrollable document, got maxY=%v", e.Scroll.MaxY())
			}

			baseline := tt.Image()
			gutterPixels := func() int {
				return diffPixelsInStrip(baseline, tt.Image(), w-int(uiscroll.Gutter), w, 0, h-int(uiscroll.Gutter))
			}
			at := ui.Point{X: 350, Y: 280}

			// 1. First mouse wheel notch must summon the vertical scrollbar.
			tt.MoveTo(at)
			tt.Wheel(at, 0, 120, false, 0)
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
			if e.Scroll.Y() <= 0 {
				t.Fatalf("expected mouse wheel to scroll down, got y=%v", e.Scroll.Y())
			}
			if px := gutterPixels(); px == 0 {
				t.Fatal("expected vertical scrollbar visible on first mouse wheel scroll")
			}

			// 2. Clicking content and waiting past FadeDelay + FadeDuration hides the scrollbar.
			tt.ClickAt(at)
			tt.Advance(uiscroll.FadeDelay + uiscroll.FadeDuration + 200*time.Millisecond)
			tt.Frame()
			if px := gutterPixels(); px != 0 {
				t.Fatalf("expected scrollbar faded out after clicking content and waiting, got %d pixels", px)
			}

			// 3. Scrolling down again with mouse wheel must re-reveal the scrollbar.
			yBefore := e.Scroll.Y()
			tt.Wheel(at, 0, 120, false, 0)
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
			if e.Scroll.Y() <= yBefore {
				t.Fatalf("expected second wheel down to move scrollY from %v, got %v", yBefore, e.Scroll.Y())
			}
			if px := gutterPixels(); px == 0 {
				t.Fatal("expected scrollbar to reappear on mouse wheel down after fade-out")
			}

			// 4. Wait for fade-out again, then scroll up with mouse wheel.
			tt.Advance(uiscroll.FadeDelay + uiscroll.FadeDuration + 200*time.Millisecond)
			tt.Frame()
			if px := gutterPixels(); px != 0 {
				t.Fatalf("expected scrollbar faded out before wheel up, got %d pixels", px)
			}
			yBefore = e.Scroll.Y()
			tt.Wheel(at, 0, -120, false, 0)
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
			if e.Scroll.Y() >= yBefore {
				t.Fatalf("expected wheel up to move scrollY from %v, got %v", yBefore, e.Scroll.Y())
			}
			if px := gutterPixels(); px == 0 {
				t.Fatal("expected scrollbar to reappear on mouse wheel up after fade-out")
			}

			// 5. PageDown after fade-out also reveals the scrollbar.
			tt.Advance(uiscroll.FadeDelay + uiscroll.FadeDuration + 200*time.Millisecond)
			tt.Frame()
			if px := gutterPixels(); px != 0 {
				t.Fatalf("expected scrollbar faded out before PageDown, got %d pixels", px)
			}
			tt.ClickAt(at)
			tt.Key(0, ui.KeyPageDown)
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
			if px := gutterPixels(); px == 0 {
				t.Fatal("expected PageDown to reveal vertical scrollbar")
			}

			// 6. Read-only Space page scroll after fade-out also reveals the scrollbar.
			tt.Advance(uiscroll.FadeDelay + uiscroll.FadeDuration + 200*time.Millisecond)
			tt.Frame()
			if px := gutterPixels(); px != 0 {
				t.Fatalf("expected scrollbar faded out before read-only Space, got %d pixels", px)
			}
			e.SetReadOnly(true)
			e.Focus()
			tt.Frame()
			tt.Key(0, ui.KeySpace)
			tt.Frame()
			if px := gutterPixels(); px == 0 {
				t.Fatal("expected read-only Space scroll to reveal vertical scrollbar")
			}
		})
	}
}

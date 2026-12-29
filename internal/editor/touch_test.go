package editor

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/egoist/mygo/ui"
)

type touchTestOpts struct {
	width, height float32
	phone         bool
	readOnly      bool
	outline       bool
	codeMaxH      float32
	imageMaxH     float32
	loadImage     func(string) ImageResource
	openLink      func(string)
}

func newTouchTester(md string, cfg touchTestOpts) (*Editor, *ui.Tester) {
	if cfg.width == 0 {
		cfg.width = 390
	}
	if cfg.height == 0 {
		cfg.height = 844
	}
	e := New(md)
	e.ReadOnly = cfg.readOnly
	return newTouchTesterForEditor(e, cfg)
}

func newTouchTesterForEditor(e *Editor, cfg touchTestOpts) (*Editor, *ui.Tester) {
	if cfg.width == 0 {
		cfg.width = 390
	}
	if cfg.height == 0 {
		cfg.height = 844
	}
	outline := cfg.outline
	tt := ui.NewTester(func() {
		c := ui.Current()
		w := c.Size().Get().Width
		opts := Options{
			Width:          w,
			Theme:          c.Theme(),
			Phone:          cfg.phone,
			CodeMaxHeight:  cfg.codeMaxH,
			ImageMaxHeight: cfg.imageMaxH,
			LoadImage:      cfg.loadImage,
			OpenLink:       cfg.openLink,
		}
		if cfg.outline {
			opts.Outline = outline
			opts.SetOutline = func(v bool) { outline = v }
		}
		View(e, opts)
	}, cfg.width, cfg.height)
	tt.Frame()
	return e, tt
}

func fingerDrag(tt *ui.Tester, from, to ui.Point, steps int, stepDelay time.Duration) {
	tt.FingerDown(from)
	for i := 1; i <= steps; i++ {
		if stepDelay > 0 {
			tt.Advance(stepDelay)
		}
		f := float32(i) / float32(steps)
		tt.FingerMove(ui.Point{
			X: from.X + (to.X-from.X)*f,
			Y: from.Y + (to.Y-from.Y)*f,
		})
	}
	tt.FingerUp(to)
	tt.Frame()
}

func pointerTouchDrag(tt *ui.Tester, from, to ui.Point, steps int, stepDelay time.Duration) {
	tt.UsePointer(ui.PointerTouch, 0)
	tt.Press(from, 0)
	for i := 1; i <= steps; i++ {
		if stepDelay > 0 {
			tt.Advance(stepDelay)
		}
		f := float32(i) / float32(steps)
		tt.MoveTo(ui.Point{
			X: from.X + (to.X-from.X)*f,
			Y: from.Y + (to.Y-from.Y)*f,
		})
	}
	tt.Release(to)
	tt.Frame()
	tt.UsePointer(ui.PointerMouse, 0)
}

func longScrollMarkdown() string {
	return strings.Repeat("Scrolling touch paragraph with English words and 中文内容 for verification.\n\n", 80)
}

func docPointFor(t *testing.T, e *Editor, tt *ui.Tester, at int) ui.Point {
	t.Helper()
	b, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing writing surface")
	}
	r, _, ok := e.BoundsForRange(ui.TextInputRange{Start: at, End: at})
	if !ok {
		t.Fatalf("missing bounds for offset %d", at)
	}
	return ui.Point{X: b.X + r.X + 2, Y: b.Y + r.Y + r.H/2}
}

func assertNoIME(t *testing.T, tt *ui.Tester, msg string) {
	t.Helper()
	if active, _ := tt.TextInputActive(); active {
		t.Fatalf("%s: expected TextInputActive() == false", msg)
	}
}

func assertIMEActive(t *testing.T, tt *ui.Tester, msg string) {
	t.Helper()
	if active, noIME := tt.TextInputActive(); !active || noIME {
		t.Fatalf("%s: expected TextInputActive() == (true, false), got (%v, %v)", msg, active, noIME)
	}
}

func assertNoNativeEditMenu(t *testing.T, tt *ui.Tester, msg string) {
	t.Helper()
	if items, _ := tt.EditMenu(); len(items) != 0 {
		t.Fatalf("%s: expected no mygo native EditMenu/ActionMode, got %v", msg, items)
	}
}

func TestTouchDragScrollsWithoutSelectionOrIME(t *testing.T) {
	cases := []struct {
		name     string
		phone    bool
		readOnly bool
		useFing  bool
		width    float32
		height   float32
	}{
		{name: "phone-editable", phone: true, readOnly: false, useFing: true, width: 390, height: 844},
		{name: "phone-readonly", phone: true, readOnly: true, useFing: true, width: 390, height: 844},
		{name: "desktop-touch-editable", phone: false, readOnly: false, useFing: false, width: 900, height: 650},
		{name: "desktop-touch-readonly", phone: false, readOnly: true, useFing: false, width: 900, height: 650},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, tt := newTouchTester(longScrollMarkdown(), touchTestOpts{
				width:    tc.width,
				height:   tc.height,
				phone:    tc.phone,
				readOnly: tc.readOnly,
			})
			if tc.phone {
				assertNoIME(t, tt, "initial browse state")
			}
			start := ui.Point{X: tc.width / 2, Y: tc.height * 0.72}
			end := ui.Point{X: tc.width / 2, Y: tc.height * 0.25}
			if tc.useFing {
				fingerDrag(tt, start, end, 10, 20*time.Millisecond)
			} else {
				pointerTouchDrag(tt, start, end, 10, 20*time.Millisecond)
			}
			if e.Scroll.Y() <= 100 {
				t.Fatalf("expected touch drag to scroll down, got Scroll.Y()=%v", e.Scroll.Y())
			}
			if e.Anchor != e.Caret {
				t.Fatalf("touch drag created selection: Anchor=%d Caret=%d", e.Anchor, e.Caret)
			}
			if tc.phone {
				assertNoIME(t, tt, "after touch drag")
				assertNoNativeEditMenu(t, tt, "after touch drag")
			} else {
				// On desktop (!Phone), editorTextInput.ReadOnly() must never lock out physical keyboard typing.
				assertIMEActive(t, tt, "after desktop touch drag")
			}
		})
	}
}

func TestTouchFlingInertiaAndTapToStop(t *testing.T) {
	t.Run("coasts-and-clamps-edges", func(t *testing.T) {
		e, tt := newTouchTester(longScrollMarkdown(), touchTestOpts{phone: true})
		from := ui.Point{X: 195, Y: 700}
		tt.FingerDown(from)
		for i := 1; i <= 5; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.FingerMove(ui.Point{X: 195, Y: 700 - float32(i)*60})
		}
		liftY := e.Scroll.Y()
		tt.FingerUp(ui.Point{X: 195, Y: 400})
		if liftY <= 0 {
			t.Fatalf("expected drag to scroll before lift, got %v", liftY)
		}
		prev := liftY
		for range 12 {
			tt.Advance(16 * time.Millisecond)
			cur := e.Scroll.Y()
			if cur < prev {
				t.Fatalf("fling moved backward from %v to %v", prev, cur)
			}
			prev = cur
		}
		if prev <= liftY+40 {
			t.Fatalf("expected fling inertia after lift: lift=%v after=%v", liftY, prev)
		}
		assertNoIME(t, tt, "during fling")
		if e.Anchor != e.Caret {
			t.Fatalf("fling selected text: %d:%d", e.Anchor, e.Caret)
		}
		// Let fling settle completely.
		tt.Advance(2 * time.Second)
		if e.scrollGlide.active {
			t.Fatal("expected fling to settle after 2s")
		}
		// Clamp at bottom edge with huge downward fling.
		e.Scroll.SetY(max(0, e.Scroll.MaxY()-80))
		tt.Frame()
		tt.FingerDown(ui.Point{X: 195, Y: 700})
		for i := 1; i <= 5; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.FingerMove(ui.Point{X: 195, Y: 700 - float32(i)*80})
		}
		tt.FingerUp(ui.Point{X: 195, Y: 300})
		tt.Advance(time.Second)
		if e.Scroll.Y() != e.Scroll.MaxY() {
			t.Fatalf("expected fling clamped at MaxY=%v, got %v", e.Scroll.MaxY(), e.Scroll.Y())
		}
		// Clamp at top edge with huge upward fling.
		e.Scroll.SetY(80)
		tt.Frame()
		tt.FingerDown(ui.Point{X: 195, Y: 200})
		for i := 1; i <= 5; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.FingerMove(ui.Point{X: 195, Y: 200 + float32(i)*80})
		}
		tt.FingerUp(ui.Point{X: 195, Y: 600})
		tt.Advance(time.Second)
		if e.Scroll.Y() != 0 {
			t.Fatalf("expected fling clamped at 0, got %v", e.Scroll.Y())
		}
	})

	t.Run("respects-reduce-motion", func(t *testing.T) {
		e, tt := newTouchTester(longScrollMarkdown(), touchTestOpts{phone: true})
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.Frame()
		tt.FingerDown(ui.Point{X: 195, Y: 700})
		for i := 1; i <= 5; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.FingerMove(ui.Point{X: 195, Y: 700 - float32(i)*60})
		}
		tt.FingerUp(ui.Point{X: 195, Y: 400})
		liftY := e.Scroll.Y()
		tt.Advance(400 * time.Millisecond)
		if e.Scroll.Y() != liftY {
			t.Fatalf("expected ReduceMotion to disable fling: lift=%v after=%v", liftY, e.Scroll.Y())
		}
	})

	t.Run("tap-stops-fling-without-caret-link-or-ime", func(t *testing.T) {
		var opened string
		md := "[Open Link](https://example.org)\n\n" + longScrollMarkdown()
		e, tt := newTouchTester(md, touchTestOpts{
			phone:    true,
			openLink: func(u string) { opened = u },
		})
		e.SetSelection(0, 0)
		tt.Frame()
		// Start a fast downward fling.
		tt.FingerDown(ui.Point{X: 195, Y: 700})
		for i := 1; i <= 5; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.FingerMove(ui.Point{X: 195, Y: 700 - float32(i)*60})
		}
		tt.FingerUp(ui.Point{X: 195, Y: 400})
		tt.Advance(32 * time.Millisecond)
		if !e.scrollGlide.active || !e.scrollGlide.fling {
			t.Fatal("expected active fling before tap-to-stop")
		}
		caretBefore := e.Caret
		// Tap mid-fling to stop it.
		tapPt := ui.Point{X: 120, Y: 300}
		tt.FingerDown(tapPt)
		stoppedY := e.Scroll.Y()
		tt.FingerUp(tapPt)
		tt.Advance(400 * time.Millisecond)
		if e.scrollGlide.active {
			t.Fatal("expected tap to stop active fling")
		}
		if e.Scroll.Y() != stoppedY {
			t.Fatalf("scroll moved after tap-to-stop: stopped=%v after=%v", stoppedY, e.Scroll.Y())
		}
		if e.Caret != caretBefore || e.Anchor != e.Caret {
			t.Fatalf("tap-to-stop moved caret: before=%d after=%d:%d", caretBefore, e.Anchor, e.Caret)
		}
		if opened != "" {
			t.Fatalf("tap-to-stop opened link %q", opened)
		}
		assertNoIME(t, tt, "after tap-to-stop")
	})

	t.Run("drag-during-fling-resumes-scroll", func(t *testing.T) {
		e, tt := newTouchTester(longScrollMarkdown(), touchTestOpts{phone: true})
		tt.FingerDown(ui.Point{X: 195, Y: 700})
		for i := 1; i <= 5; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.FingerMove(ui.Point{X: 195, Y: 700 - float32(i)*60})
		}
		tt.FingerUp(ui.Point{X: 195, Y: 400})
		tt.Advance(32 * time.Millisecond)
		if !e.scrollGlide.active || !e.scrollGlide.fling {
			t.Fatal("expected active fling before resuming drag")
		}
		// Grab during fling and drag past slop.
		tt.FingerDown(ui.Point{X: 195, Y: 600})
		grabY := e.Scroll.Y()
		tt.FingerMove(ui.Point{X: 195, Y: 550})
		tt.FingerMove(ui.Point{X: 195, Y: 470})
		if e.Scroll.Y() <= grabY+40 {
			t.Fatalf("expected drag during fling to keep scrolling: grab=%v cur=%v", grabY, e.Scroll.Y())
		}
		tt.FingerUp(ui.Point{X: 195, Y: 470})
		assertNoIME(t, tt, "after drag during fling")
	})

	t.Run("single-step-fast-flick", func(t *testing.T) {
		e, tt := newTouchTester(longScrollMarkdown(), touchTestOpts{phone: true})
		from := ui.Point{X: 195, Y: 700}
		to := ui.Point{X: 195, Y: 580} // 120dp move (112dp past 8dp slop)
		tt.FingerDown(from)
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(to)
		liftY := e.Scroll.Y()
		if liftY < 100 {
			t.Fatalf("expected single-step fast flick to apply excess scroll past slop immediately, got %v", liftY)
		}
		tt.FingerUp(to)
		tt.Advance(200 * time.Millisecond)
		if e.Scroll.Y() <= liftY+40 {
			t.Fatalf("expected single-step fast flick to coast with fling inertia: lift=%v after=%v", liftY, e.Scroll.Y())
		}
		if e.Anchor != e.Caret {
			t.Fatalf("single-step fast flick created selection: %d:%d", e.Anchor, e.Caret)
		}
		assertNoIME(t, tt, "after single-step fast flick")
	})
}

func TestTouchTapActivatesIMEOnlyOnEditableText(t *testing.T) {
	t.Run("plain-text-places-caret-and-activates-ime", func(t *testing.T) {
		e, tt := newTouchTester("Hello touch editing world", touchTestOpts{phone: true})
		pt := docPointFor(t, e, tt, 6)
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()
		if e.Caret != 6 || e.Anchor != 6 {
			t.Fatalf("expected caret at 6, got %d:%d", e.Anchor, e.Caret)
		}
		assertIMEActive(t, tt, "after clean tap on editable text")
	})

	t.Run("checkbox-toggles-without-ime", func(t *testing.T) {
		e, tt := newTouchTester("- [ ] Buy milk\n\nPlain line", touchTestOpts{phone: true})
		b, _ := tt.Find("文档")
		r := e.rows[0]
		pt := ui.Point{X: b.X + r.x - 14, Y: b.Y + r.y + r.rect.H/2}
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()
		if !e.Doc.Blocks[0].Checked {
			t.Fatal("expected tap on checkbox to toggle checked state")
		}
		assertNoIME(t, tt, "after tapping checkbox")
	})

	t.Run("fold-chevron-toggles-without-ime", func(t *testing.T) {
		md := "```go\npackage main\n\nfunc f() {}\n```\n\nAfter code"
		e, tt := newTouchTester(md, touchTestOpts{phone: true})
		b, _ := tt.Find("文档")
		d := findCodeDecoration(t, e, e.Doc.Blocks[0].ID)
		fb := codeFoldButton(d)
		pt := ui.Point{X: b.X + fb.X + fb.W/2, Y: b.Y + fb.Y + fb.H/2}
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()
		if !e.IsCodeFolded(e.Doc.Blocks[0].ID) {
			t.Fatal("expected tap on code fold chevron to fold code block")
		}
		assertNoIME(t, tt, "after tapping code fold chevron")
	})

	t.Run("code-copy-button-copies-without-ime", func(t *testing.T) {
		const code = "fmt.Println(\"touch\")"
		e, tt := newTouchTester("```go\n"+code+"\n```", touchTestOpts{phone: true})
		b, _ := tt.Find("文档")
		d := findCodeDecoration(t, e, e.Doc.Blocks[0].ID)
		cb := copyButton(d)
		pt := ui.Point{X: b.X + cb.X + cb.W/2, Y: b.Y + cb.Y + cb.H/2}
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()
		if got := tt.Clipboard(); got != code {
			t.Fatalf("expected clipboard %q, got %q", code, got)
		}
		assertNoIME(t, tt, "after tapping code copy button")
	})

	t.Run("web-link-card-opens-without-ime", func(t *testing.T) {
		const url = "https://example.org/touch-card"
		var opened string
		doc := New("").Doc
		doc.Blocks = []*document.Block{{
			ID:   "card-1",
			Kind: "paragraph",
			Runs: []document.Run{{
				Text: "Example Touch Card",
				Style: document.Style{
					Link: url,
					Web:  (document.LinkDisplay{Card: true, Summary: "Card summary"}).WebLink(),
				},
			}},
		}}
		e := FromDocument(doc)
		e, tt := newTouchTesterForEditor(e, touchTestOpts{
			phone:    true,
			openLink: func(u string) { opened = u },
		})
		if !isWebCard(e.Doc.Blocks[0]) {
			t.Fatal("test fixture is not a web card")
		}
		b, _ := tt.Find("文档")
		r := e.rows[0]
		pt := ui.Point{X: b.X + r.rect.X + r.rect.W/2, Y: b.Y + r.rect.Y + r.rect.H/2}
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()
		if opened != url {
			t.Fatalf("expected web card tap to open %q, got %q", url, opened)
		}
		assertNoIME(t, tt, "after tapping web link card")
	})

	t.Run("inline-link-opens-without-ime", func(t *testing.T) {
		const url = "https://example.org/inline"
		var opened string
		e, tt := newTouchTester("See [ArcMD]("+url+") now", touchTestOpts{
			phone:    true,
			openLink: func(u string) { opened = u },
		})
		pt := docPointFor(t, e, tt, 6) // inside "ArcMD"
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()
		if opened != url {
			t.Fatalf("expected inline link tap to open %q, got %q", url, opened)
		}
		assertNoIME(t, tt, "after tapping inline link")
	})

	t.Run("readonly-tap-collapses-selection-and-keeps-ime-off", func(t *testing.T) {
		e, tt := newTouchTester("Read only touch text", touchTestOpts{phone: true, readOnly: true})
		e.SetSelection(0, 9)
		tt.Frame()
		pt := docPointFor(t, e, tt, 12)
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()
		if e.Anchor != e.Caret {
			t.Fatalf("expected ReadOnly tap to collapse selection, got %d:%d", e.Anchor, e.Caret)
		}
		assertNoIME(t, tt, "after ReadOnly tap")
	})

	t.Run("side-margin-tap-blurs-and-hides-ime", func(t *testing.T) {
		e, tt := newTouchTester("Margin blur paragraph", touchTestOpts{
			phone:  true,
			width:  900,
			height: 650,
		})
		e.Focus()
		tt.Frame()
		assertIMEActive(t, tt, "after focus")
		b, _ := tt.Find("文档")
		rightMarginX := b.X + e.padding + e.BodyWidth() + 40
		lineY := b.Y + e.handles[0].top + 10
		tt.FingerDown(ui.Point{X: rightMarginX, Y: lineY})
		tt.FingerUp(ui.Point{X: rightMarginX, Y: lineY})
		tt.Frame()
		if e.Focused() {
			t.Fatal("expected side margin tap to blur editor")
		}
		assertNoIME(t, tt, "after side margin tap")
	})
}

func TestTouchTapEndsPreeditOnlyOnRelease(t *testing.T) {
	e, tt := newTouchTester("Hello", touchTestOpts{phone: true})
	e.Focus()
	e.SetSelection(5, 5)
	tt.Frame()
	calls := 0
	t.Cleanup(StubIMEDismissal(func() { calls++ }))
	tt.Compose("ni", 2)
	tt.Frame()
	pt := docPointFor(t, e, tt, 1)
	tt.FingerDown(pt)
	if !e.Composing() || calls != 0 {
		t.Fatal("a pending touch ended composition before it could become a scroll")
	}
	tt.FingerUp(pt)
	tt.Frame()
	if e.Composing() || calls != 1 || e.Text() != "Helloni" || e.Anchor != 1 || e.Caret != 1 {
		t.Fatalf("after tap: composing=%v dismissals=%d text=%q selection=%v", e.Composing(), calls, e.Text(), e.Selection())
	}
}

func TestTouchScrollPreservesActiveIMECompositionAndSelection(t *testing.T) {
	e, tt := newTouchTester(longScrollMarkdown(), touchTestOpts{phone: true})
	e.Focus()
	e.SetSelection(5, 14)
	tt.Frame()
	assertIMEActive(t, tt, "after e.Focus()")

	// 1. Non-collapsed selection survives vertical finger drag.
	selBefore := e.Selection().Range
	fingerDrag(tt, ui.Point{X: 195, Y: 700}, ui.Point{X: 195, Y: 320}, 8, 20*time.Millisecond)
	if e.Scroll.Y() <= 100 {
		t.Fatalf("expected scroll while editing with selection, got %v", e.Scroll.Y())
	}
	if e.Selection().Range != selBefore {
		t.Fatalf("touch scroll changed selection from %+v to %+v", selBefore, e.Selection().Range)
	}
	assertIMEActive(t, tt, "after touch scroll with active selection")

	// 2. Active IME composition survives vertical finger drag.
	e.SetSelection(2, 2)
	tt.Frame()
	tt.Compose("pinyin", 6)
	tt.Frame()
	markedBefore, composingBefore := e.MarkedRange()
	if !composingBefore || !e.Composing() {
		t.Fatal("expected active IME composition before touch scroll")
	}
	scrollBefore := e.Scroll.Y()
	fingerDrag(tt, ui.Point{X: 195, Y: 700}, ui.Point{X: 195, Y: 350}, 8, 20*time.Millisecond)
	if e.Scroll.Y() <= scrollBefore+80 {
		t.Fatalf("expected scroll while composing: before=%v after=%v", scrollBefore, e.Scroll.Y())
	}
	markedAfter, composingAfter := e.MarkedRange()
	if !composingAfter || !e.Composing() || markedAfter != markedBefore {
		t.Fatalf("touch scroll broke composition: before=%+v/%v after=%+v/%v", markedBefore, composingBefore, markedAfter, composingAfter)
	}
	assertIMEActive(t, tt, "after touch scroll with active composition")
}

func TestTouchCancelAbortsPendingAndDragCleanly(t *testing.T) {
	t.Run("phone-cancel-pending", func(t *testing.T) {
		var opened string
		e, tt := newTouchTester("[Link](https://example.org) and plain text", touchTestOpts{
			phone:    true,
			openLink: func(u string) { opened = u },
		})
		e.SetSelection(10, 10)
		tt.Frame()
		pt := docPointFor(t, e, tt, 2)
		tt.FingerDown(pt)
		tt.FingerMove(ui.Point{X: pt.X + 2, Y: pt.Y + 2}) // inside touchSlopDIP
		tt.FingerCancel()
		tt.Frame()
		if e.touch.active() {
			t.Fatal("expected touch state reset after pending FingerCancel")
		}
		if e.Caret != 10 || e.Anchor != 10 {
			t.Fatalf("pending cancel moved caret to %d:%d", e.Anchor, e.Caret)
		}
		if opened != "" {
			t.Fatalf("pending cancel opened link %q", opened)
		}
		assertNoIME(t, tt, "after pending FingerCancel")
	})

	t.Run("phone-cancel-active-scroll", func(t *testing.T) {
		e, tt := newTouchTester(longScrollMarkdown(), touchTestOpts{phone: true})
		tt.FingerDown(ui.Point{X: 195, Y: 700})
		for i := 1; i <= 5; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.FingerMove(ui.Point{X: 195, Y: 700 - float32(i)*50})
		}
		yAtCancel := e.Scroll.Y()
		if yAtCancel <= 0 {
			t.Fatalf("expected scroll before cancel, got %v", yAtCancel)
		}
		tt.FingerCancel()
		tt.Advance(400 * time.Millisecond)
		if e.touch.active() {
			t.Fatal("expected touch state reset after active scroll FingerCancel")
		}
		if e.scrollGlide.active {
			t.Fatal("expected no fling after FingerCancel")
		}
		if e.Scroll.Y() != yAtCancel {
			t.Fatalf("scroll moved after FingerCancel: cancel=%v after=%v", yAtCancel, e.Scroll.Y())
		}
		if e.Anchor != e.Caret {
			t.Fatalf("cancel created selection: %d:%d", e.Anchor, e.Caret)
		}
		assertNoIME(t, tt, "after active scroll FingerCancel")
	})

	t.Run("desktop-touch-cancel-press", func(t *testing.T) {
		e, tt := newTouchTester(longScrollMarkdown(), touchTestOpts{phone: false, width: 900, height: 650})
		tt.UsePointer(ui.PointerTouch, 0)
		defer tt.UsePointer(ui.PointerMouse, 0)
		// Pending cancel.
		pt := docPointFor(t, e, tt, 4)
		e.SetSelection(0, 0)
		tt.Press(pt, 0)
		tt.CancelPress()
		tt.Frame()
		if e.touch.active() || e.Caret != 0 || e.Anchor != 0 {
			t.Fatalf("pending CancelPress leaked state: active=%v sel=%d:%d", e.touch.active(), e.Anchor, e.Caret)
		}
		assertIMEActive(t, tt, "desktop CancelPress keeps keyboard active")
		// Active drag cancel.
		tt.Press(ui.Point{X: 450, Y: 550}, 0)
		for i := 1; i <= 5; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.MoveTo(ui.Point{X: 450, Y: 550 - float32(i)*50})
		}
		yAtCancel := e.Scroll.Y()
		tt.CancelPress()
		tt.Advance(400 * time.Millisecond)
		if e.touch.active() || e.scrollGlide.active || e.Scroll.Y() != yAtCancel || e.Anchor != e.Caret {
			t.Fatalf("active CancelPress leaked state: active=%v glide=%v y=%v/%v sel=%d:%d",
				e.touch.active(), e.scrollGlide.active, e.Scroll.Y(), yAtCancel, e.Anchor, e.Caret)
		}
		assertIMEActive(t, tt, "desktop active CancelPress keeps keyboard active")
	})

	t.Run("android-cancel-sentinel-all-modes", func(t *testing.T) {
		sentinel := ui.Point{X: -1e6, Y: -1e6}
		sendSentinelCancel := func(e *Editor, pt ui.Point, evTime float64) {
			move := canvasinput.Event{
				Kind:      canvasinput.PointerMove,
				Button:    0,
				X:         sentinel.X,
				Y:         sentinel.Y,
				Window:    sentinel,
				HasWindow: true,
				Pointer:   ui.PointerTouch,
				EventTime: evTime,
			}
			cancel := canvasinput.Event{
				Kind:      canvasinput.PointerUp,
				Button:    0,
				X:         sentinel.X,
				Y:         sentinel.Y,
				Window:    sentinel,
				HasWindow: true,
				Canceled:  true,
				Pointer:   ui.PointerTouch,
				EventTime: evTime,
			}
			_ = pt
			e.handleTouchInput(move, nil, nil, nil)
			e.handleTouchInput(cancel, nil, nil, nil)
		}

		// 1. Document vertical scroll.
		e, tt := newTouchTester(longScrollMarkdown(), touchTestOpts{phone: true})
		tt.FingerDown(ui.Point{X: 195, Y: 600})
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(ui.Point{X: 195, Y: 500})
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(ui.Point{X: 195, Y: 440})
		yBefore := e.Scroll.Y()
		if yBefore <= 50 {
			t.Fatalf("expected doc scroll before sentinel cancel, got %v", yBefore)
		}
		sendSentinelCancel(e, ui.Point{X: 195, Y: 440}, 0)
		tt.Advance(300 * time.Millisecond)
		if e.Scroll.Y() != yBefore || e.scrollGlide.active || e.touch.active() {
			t.Fatalf("doc scroll sentinel cancel corrupted state: y=%v (want %v) glide=%v active=%v",
				e.Scroll.Y(), yBefore, e.scrollGlide.active, e.touch.active())
		}

		// 2. Wide code horizontal scroll.
		longLine := "const message = \"" + strings.Repeat("sentinel-code-scroll-", 12) + "\""
		e, tt = newTouchTester("```js\n"+longLine+"\n```\n\n"+longScrollMarkdown(), touchTestOpts{phone: true})
		codeID := e.Doc.Blocks[0].ID
		e.ToggleCodeWrap(codeID)
		tt.Frame()
		b, _ := tt.Find("文档")
		r := *e.indexedRow(e.rowIDs[codeID])
		_, clip, _, _, _, _ := e.codeScrollFor(r)
		cy := b.Y + clip.Y + clip.H/2
		tt.FingerDown(ui.Point{X: b.X + clip.X + clip.W - 24, Y: cy})
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(ui.Point{X: b.X + clip.X + 40, Y: cy})
		codeXBefore := e.codeScrollX[codeID]
		if codeXBefore <= 20 {
			t.Fatalf("expected codeScrollX before sentinel cancel, got %v", codeXBefore)
		}
		sendSentinelCancel(e, ui.Point{X: b.X + clip.X + 40, Y: cy}, 0)
		tt.Frame()
		if e.codeScrollX[codeID] != codeXBefore || e.Scroll.Y() != 0 {
			t.Fatalf("code X sentinel cancel corrupted state: codeX=%v (want %v) docY=%v",
				e.codeScrollX[codeID], codeXBefore, e.Scroll.Y())
		}

		// 3. Compact code vertical scroll.
		var lines []string
		for i := 1; i <= 24; i++ {
			lines = append(lines, fmt.Sprintf("fmt.Println(\"compact %02d\")", i))
		}
		e, tt = newTouchTester("```go\n"+strings.Join(lines, "\n")+"\n```\n\n"+longScrollMarkdown(), touchTestOpts{phone: true, codeMaxH: 140})
		codeID = e.Doc.Blocks[0].ID
		b, _ = tt.Find("文档")
		r = *e.indexedRow(e.rowIDs[codeID])
		cx := b.X + r.rect.X + r.rect.W/2
		cyStart := b.Y + r.y + r.codeViewH - 16
		tt.FingerDown(ui.Point{X: cx, Y: cyStart})
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(ui.Point{X: cx, Y: cyStart - 60})
		codeYBefore := e.codeScrollY[codeID]
		docYBefore := e.Scroll.Y()
		if codeYBefore <= 10 {
			t.Fatalf("expected compact codeScrollY before sentinel cancel, got %v", codeYBefore)
		}
		sendSentinelCancel(e, ui.Point{X: cx, Y: cyStart - 60}, 0)
		tt.Frame()
		if e.codeScrollY[codeID] != codeYBefore || e.Scroll.Y() != docYBefore {
			t.Fatalf("compact code sentinel cancel corrupted state: codeY=%v (want %v) docY=%v (want %v)",
				e.codeScrollY[codeID], codeYBefore, e.Scroll.Y(), docYBefore)
		}

		// 4. Image touch scroll (both (-1e6, -1e6) sentinel and (0, 0) cancel).
		bmp := makeTallGradientBitmap(400, 300)
		e, tt = newTouchTester("![sample](sample.png)\n\n"+longScrollMarkdown(), touchTestOpts{
			phone: true,
			loadImage: func(string) ImageResource {
				return ImageResource{Bitmap: bmp, Width: 400, Height: 300, Local: true}
			},
		})
		imgID := e.Doc.Blocks[0].ID
		pic, ok := tt.Find("查看图片：sample.png")
		if !ok {
			t.Fatal("missing image overlay")
		}
		icx := pic.X + pic.W/2
		e.handleImageTouchPointer(imgID, ui.PointerEvent{Kind: ui.PointerPress, Button: 0, Clicks: 1, Pointer: ui.PointerTouch, Window: ui.Point{X: icx, Y: pic.Y + 140}, Time: 10})
		e.handleImageTouchPointer(imgID, ui.PointerEvent{Kind: ui.PointerMove, Button: 0, Pointer: ui.PointerTouch, Window: ui.Point{X: icx, Y: pic.Y + 60}, Time: 26})
		imgDocY := e.Scroll.Y()
		if imgDocY <= 20 {
			t.Fatalf("expected image scroll before sentinel cancel, got %v", imgDocY)
		}
		e.handleImageTouchPointer(imgID, ui.PointerEvent{Kind: ui.PointerMove, Button: 0, Pointer: ui.PointerTouch, Window: sentinel, Time: 30})
		e.handleImageTouchPointer(imgID, ui.PointerEvent{Kind: ui.PointerCancel, Button: 0, Pointer: ui.PointerTouch, Window: sentinel, Time: 30})
		if e.Scroll.Y() != imgDocY || e.touch.active() {
			t.Fatalf("image sentinel cancel corrupted state: y=%v (want %v) active=%v", e.Scroll.Y(), imgDocY, e.touch.active())
		}

		// 5. Teardrop handle drag.
		md := "First alpha beta gamma delta paragraph with enough words to wrap across multiple lines.\n\n" + longScrollMarkdown()
		e, tt = newTouchTester(md, touchTestOpts{phone: true})
		pt := docPointFor(t, e, tt, 8)
		tt.FingerDown(pt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(pt)
		tt.Frame()
		b, _ = tt.Find("文档")
		_, endR, ok := e.touchHandleRects()
		if !ok {
			t.Fatal("expected handle rects")
		}
		handlePt := ui.Point{X: b.X + endR.X + touchHandleRadius, Y: b.Y + endR.Y + endR.H + touchHandleRadius}
		tt.FingerDown(handlePt)
		tt.FingerMove(ui.Point{X: handlePt.X + 20, Y: handlePt.Y + 40})
		selBefore := e.Selection().Range
		ySelBefore := e.Scroll.Y()
		sendSentinelCancel(e, ui.Point{X: handlePt.X + 20, Y: handlePt.Y + 40}, 0)
		tt.Frame()
		if e.Selection().Range != selBefore || e.Scroll.Y() != ySelBefore || e.touch.active() {
			t.Fatalf("handle drag sentinel cancel corrupted state: sel=%+v (want %+v) y=%v (want %v)",
				e.Selection().Range, selBefore, e.Scroll.Y(), ySelBefore)
		}
	})
}

func TestTouchExplicitSelectionLongPressDoubleTapAndHandles(t *testing.T) {
	md := "First alpha beta gamma delta paragraph with enough words to wrap across multiple lines on a narrow phone screen.\n\n" +
		"Second line paragraph with more selectable words for handle dragging.\n\n" +
		longScrollMarkdown()

	t.Run("long-press-word-pill-handles-and-select-all-scroll", func(t *testing.T) {
		e, tt := newTouchTester(md, touchTestOpts{phone: true})
		pt := docPointFor(t, e, tt, 8) // inside "alpha"
		tt.FingerDown(pt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(pt)
		tt.Frame()
		if e.Anchor == e.Caret {
			t.Fatal("expected 500ms long-press to select a word")
		}
		assertNoIME(t, tt, "after long-press")
		copyBounds, ok := tt.Find("复制")
		if !ok {
			t.Fatal("expected phoneSelectionBar 复制 action after long-press")
		}
		allBounds, ok := tt.Find("全选")
		if !ok {
			t.Fatal("expected phoneSelectionBar 全选 action after long-press")
		}
		for label, r := range map[string]ui.Rect{"复制": copyBounds, "全选": allBounds} {
			if r.X < 0 || r.Y < 0 || r.X+r.W > 390 || r.Y+r.H > 844 {
				t.Fatalf("phoneSelectionBar %s out of viewport bounds: %+v", label, r)
			}
		}

		// Drag end teardrop handle down across lines to extend selection.
		b, _ := tt.Find("文档")
		selBefore := e.Selection().Range
		_, endR, ok := e.touchHandleRects()
		if !ok {
			t.Fatal("expected touch handle rects for active selection")
		}
		handlePt := ui.Point{
			X: b.X + endR.X + touchHandleRadius,
			Y: b.Y + endR.Y + endR.H + touchHandleRadius,
		}
		targetPt := ui.Point{X: handlePt.X + 40, Y: handlePt.Y + 90}
		fingerDrag(tt, handlePt, targetPt, 6, 16*time.Millisecond)
		selAfter := e.Selection().Range
		if selAfter.End <= selBefore.End+10 {
			t.Fatalf("expected teardrop handle drag to extend selection across lines: before=%+v after=%+v", selBefore, selAfter)
		}
		assertNoIME(t, tt, "after teardrop handle drag")

		// Select All via pill button, then swipe in the middle of the selection: must still scroll!
		if err := tt.Click("全选"); err != nil {
			t.Fatalf("click 全选: %v", err)
		}
		tt.Frame()
		if e.Anchor != 0 || e.Caret != e.Len() {
			t.Fatalf("expected Select All to select [0, %d], got %d:%d", e.Len(), e.Anchor, e.Caret)
		}
		scrollBefore := e.Scroll.Y()
		fingerDrag(tt, ui.Point{X: 195, Y: 600}, ui.Point{X: 195, Y: 260}, 10, 20*time.Millisecond)
		if e.Scroll.Y() <= scrollBefore+100 {
			t.Fatalf("expected vertical swipe inside Select All to still scroll: before=%v after=%v", scrollBefore, e.Scroll.Y())
		}
		assertNoIME(t, tt, "after scrolling inside Select All")
	})

	t.Run("readonly-pill-shows-copy-and-select-all-only", func(t *testing.T) {
		e, tt := newTouchTester(md, touchTestOpts{phone: true, readOnly: true})
		pt := docPointFor(t, e, tt, 8)
		tt.FingerDown(pt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(pt)
		tt.Frame()
		if e.Anchor == e.Caret {
			t.Fatal("expected long-press word selection in ReadOnly")
		}
		if _, ok := tt.Find("复制"); !ok {
			t.Fatal("expected 复制 in ReadOnly phoneSelectionBar")
		}
		if _, ok := tt.Find("全选"); !ok {
			t.Fatal("expected 全选 in ReadOnly phoneSelectionBar")
		}
		if _, ok := tt.Find("剪切"); ok {
			t.Fatal("did not expect 剪切 in ReadOnly phoneSelectionBar")
		}
		if _, ok := tt.Find("粘贴"); ok {
			t.Fatal("did not expect 粘贴 in ReadOnly phoneSelectionBar")
		}
		assertNoIME(t, tt, "after ReadOnly long-press")
	})

	t.Run("double-tap-word-and-handle-drag", func(t *testing.T) {
		e, tt := newTouchTester(md, touchTestOpts{phone: true})
		tt.UsePointer(ui.PointerTouch, 0)
		defer tt.UsePointer(ui.PointerMouse, 0)
		pt := docPointFor(t, e, tt, 8)
		tt.PressButton(pt, 0, 2)
		tt.Release(pt)
		tt.Frame()
		doubleSel := e.Selection().Range
		if doubleSel.Start == doubleSel.End {
			t.Fatal("expected clean double-tap to select word")
		}
		assertNoIME(t, tt, "after double-tap")
		assertNoNativeEditMenu(t, tt, "after double-tap")
		if _, ok := tt.Find("复制"); !ok {
			t.Fatal("expected phoneSelectionBar after double-tap")
		}

		// Extend selection via teardrop handle drag (Bug 1 routes Clicks>=2 presses through touchPending).
		b, _ := tt.Find("文档")
		_, endR, ok := e.touchHandleRects()
		if !ok {
			t.Fatal("expected touch handles after clean double-tap")
		}
		handlePt := ui.Point{
			X: b.X + endR.X + touchHandleRadius,
			Y: b.Y + endR.Y + endR.H + touchHandleRadius,
		}
		dragTo := ui.Point{X: handlePt.X + 40, Y: handlePt.Y + 80}
		fingerDrag(tt, handlePt, dragTo, 6, 16*time.Millisecond)
		dragSel := e.Selection().Range
		if dragSel.End <= doubleSel.End+5 {
			t.Fatalf("expected handle drag after double-tap to extend selection: double=%+v drag=%+v", doubleSel, dragSel)
		}
		assertNoIME(t, tt, "after handle drag")
		assertNoNativeEditMenu(t, tt, "after handle drag")
	})

	t.Run("rapid-consecutive-swipes-clicks-2-and-3-scroll", func(t *testing.T) {
		e, tt := newTouchTester(md, touchTestOpts{phone: true})
		tt.UsePointer(ui.PointerTouch, 0)
		defer tt.UsePointer(ui.PointerMouse, 0)
		for _, clicks := range []int{2, 3} {
			yBefore := e.Scroll.Y()
			from := ui.Point{X: 195, Y: 620}
			to := ui.Point{X: 195, Y: 380}
			tt.PressButton(from, 0, clicks)
			for i := 1; i <= 6; i++ {
				tt.Advance(16 * time.Millisecond)
				tt.MoveTo(ui.Point{X: 195, Y: 620 - float32(i)*40})
			}
			tt.Release(to)
			tt.Frame()
			if e.Scroll.Y() <= yBefore+100 {
				t.Fatalf("rapid swipe with Clicks=%d did not scroll: before=%v after=%v", clicks, yBefore, e.Scroll.Y())
			}
			if e.Anchor != e.Caret {
				t.Fatalf("rapid swipe with Clicks=%d selected text: %d:%d", clicks, e.Anchor, e.Caret)
			}
			assertNoIME(t, tt, fmt.Sprintf("after rapid swipe Clicks=%d", clicks))
			assertNoNativeEditMenu(t, tt, fmt.Sprintf("after rapid swipe Clicks=%d", clicks))
		}
	})

	t.Run("edit-mode-long-press-and-double-tap-handles-single-menu", func(t *testing.T) {
		e, tt := newTouchTester(md, touchTestOpts{phone: true})
		pt := docPointFor(t, e, tt, 8)
		// Enter edit mode via clean single tap.
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()
		assertIMEActive(t, tt, "after single tap edit mode")
		assertNoNativeEditMenu(t, tt, "after single tap")

		// Second tap at same caret must NOT trigger native ActionMode.
		tt.Advance(time.Second)
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()
		assertNoNativeEditMenu(t, tt, "after second tap at same caret")

		// 600ms long-press directly on the active caret opens caretMenu (Paste/SelectAll) without selecting a word or summoning IME.
		tt.SetClipboard("clip")
		tt.Advance(time.Second)
		tt.FingerDown(pt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(pt)
		tt.Frame()
		if e.Anchor != e.Caret || !e.touch.caretMenu {
			t.Fatalf("expected long-press on active caret to open collapsed caretMenu, got sel=%d:%d caretMenu=%v", e.Anchor, e.Caret, e.touch.caretMenu)
		}
		assertIMEActive(t, tt, "after long-press on active caret in edit mode")
		assertNoNativeEditMenu(t, tt, "after long-press on active caret")
		if _, ok := tt.Find("粘贴"); !ok {
			t.Fatal("expected 粘贴 in caretMenu on active caret long-press")
		}

		// Re-enter edit mode via tap, then 600ms long-press a different word >20 DIP away from the active caret.
		tt.Advance(time.Second)
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()
		assertIMEActive(t, tt, "re-enter edit mode before word long-press")
		wordPt := docPointFor(t, e, tt, 22) // inside "delta" (>20 DIP away from pt at offset 8)
		tt.Advance(time.Second)
		tt.FingerDown(wordPt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(wordPt)
		tt.Frame()
		if e.Anchor == e.Caret {
			t.Fatal("expected edit-mode long-press on a word away from caret to select a word")
		}
		assertNoIME(t, tt, "after edit-mode long-press")
		assertNoNativeEditMenu(t, tt, "after edit-mode long-press")
		if _, ok := tt.Find("复制"); !ok {
			t.Fatal("expected phoneSelectionBar 复制 after edit-mode long-press")
		}

		// Calling e.Focus() while Anchor != Caret (e.g. formatting bar click) keeps handles & IME off.
		e.Focus()
		tt.Frame()
		assertNoIME(t, tt, "after e.Focus() with active range selection")
		assertNoNativeEditMenu(t, tt, "after e.Focus() with active range selection")

		// Drag end teardrop handle: extends selection across lines without scrolling document.
		b, _ := tt.Find("文档")
		scrollBefore := e.Scroll.Y()
		selBefore := e.Selection().Range
		_, endR, ok := e.touchHandleRects()
		if !ok {
			t.Fatal("expected ArcMD teardrop handles after edit-mode long-press")
		}
		handlePt := ui.Point{
			X: b.X + endR.X + touchHandleRadius,
			Y: b.Y + endR.Y + endR.H + touchHandleRadius,
		}
		fingerDrag(tt, handlePt, ui.Point{X: handlePt.X + 30, Y: handlePt.Y + 80}, 6, 16*time.Millisecond)
		if e.Selection().Range.End <= selBefore.End+10 {
			t.Fatalf("expected edit-mode handle drag to extend selection: before=%+v after=%+v", selBefore, e.Selection().Range)
		}
		if e.Scroll.Y() != scrollBefore {
			t.Fatalf("edit-mode handle drag scrolled page: before=%v after=%v", scrollBefore, e.Scroll.Y())
		}
		assertNoIME(t, tt, "after edit-mode handle drag")
		assertNoNativeEditMenu(t, tt, "after edit-mode handle drag")

		// Re-enter edit mode via tap, then clean double-tap: same single-menu + handles contract.
		tt.Advance(time.Second)
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()
		assertIMEActive(t, tt, "re-enter edit mode")
		tt.UsePointer(ui.PointerTouch, 0)
		defer tt.UsePointer(ui.PointerMouse, 0)
		tt.Advance(time.Second)
		tt.PressButton(pt, 0, 2)
		tt.Release(pt)
		tt.Frame()
		if e.Anchor == e.Caret {
			t.Fatal("expected edit-mode clean double-tap to select word")
		}
		assertNoIME(t, tt, "after edit-mode double-tap")
		assertNoNativeEditMenu(t, tt, "after edit-mode double-tap")
		if _, _, ok := e.touchHandleRects(); !ok {
			t.Fatal("expected ArcMD teardrop handles after edit-mode double-tap")
		}
	})
}

func TestTouchWideCodeHorizontalAndCompactVerticalChaining(t *testing.T) {
	t.Run("wide-nowrap-code-horizontal-scroll", func(t *testing.T) {
		longLine := "const message = \"" + strings.Repeat("horizontal-touch-scroll-", 12) + "\""
		e, tt := newTouchTester("```js\n"+longLine+"\n```\n\n"+longScrollMarkdown(), touchTestOpts{phone: true})
		codeID := e.Doc.Blocks[0].ID
		e.ToggleCodeWrap(codeID)
		tt.Frame()
		idx, ok := e.rowIDs[codeID]
		if !ok {
			t.Fatal("missing code row")
		}
		r := *e.indexedRow(idx)
		_, clip, availW, contentW, _, noWrap := e.codeScrollFor(r)
		if !noWrap || contentW <= availW+10 {
			t.Fatalf("expected wide no-wrap code block: noWrap=%v availW=%v contentW=%v", noWrap, availW, contentW)
		}
		b, _ := tt.Find("文档")
		cy := b.Y + clip.Y + clip.H/2
		from := ui.Point{X: b.X + clip.X + clip.W - 24, Y: cy}
		to := ui.Point{X: b.X + clip.X + 24, Y: cy}
		fingerDrag(tt, from, to, 8, 16*time.Millisecond)
		if e.codeScrollX[codeID] <= 40 {
			t.Fatalf("expected horizontal swipe to scroll codeScrollX, got %v", e.codeScrollX[codeID])
		}
		if e.Scroll.Y() != 0 {
			t.Fatalf("expected horizontal code swipe not to scroll document vertically, got %v", e.Scroll.Y())
		}
		if e.Anchor != e.Caret {
			t.Fatalf("horizontal code swipe created selection: %d:%d", e.Anchor, e.Caret)
		}
		assertNoIME(t, tt, "after horizontal code swipe")
	})

	t.Run("compact-code-vertical-scroll-chains-to-document", func(t *testing.T) {
		var lines []string
		for i := 1; i <= 24; i++ {
			lines = append(lines, fmt.Sprintf("fmt.Println(\"compact line %02d\")", i))
		}
		md := "```go\n" + strings.Join(lines, "\n") + "\n```\n\n" + longScrollMarkdown()
		e, tt := newTouchTester(md, touchTestOpts{phone: true, codeMaxH: 140})
		codeID := e.Doc.Blocks[0].ID
		if !e.IsCodeCompact(codeID) {
			t.Fatal("expected code block to be compact")
		}
		idx := e.rowIDs[codeID]
		r := *e.indexedRow(idx)
		maxInner := r.codeContentH - r.codeViewH
		if maxInner <= 40 {
			t.Fatalf("expected scrollable compact code height, maxInner=%v", maxInner)
		}
		b, _ := tt.Find("文档")
		cx := b.X + r.rect.X + r.rect.W/2
		cyStart := b.Y + r.y + r.codeViewH - 16
		// Short drag consumes inside compact code block without scrolling document.
		fingerDrag(tt, ui.Point{X: cx, Y: cyStart}, ui.Point{X: cx, Y: cyStart - 60}, 6, 20*time.Millisecond)
		if e.codeScrollY[codeID] <= 20 {
			t.Fatalf("expected compact codeScrollY > 20, got %v", e.codeScrollY[codeID])
		}
		if e.Scroll.Y() != 0 {
			t.Fatalf("expected outer Scroll.Y to remain 0 while compact code has room, got %v", e.Scroll.Y())
		}
		// Large drag reaches bottom of compact code block and chains remaining delta into e.Scroll.
		largeStep := maxInner + 200
		tt.FingerDown(ui.Point{X: cx, Y: cyStart})
		for i := 1; i <= 10; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.FingerMove(ui.Point{X: cx, Y: cyStart - largeStep*float32(i)/10})
		}
		tt.FingerUp(ui.Point{X: cx, Y: cyStart - largeStep})
		tt.Frame()
		if math.Abs(float64(e.codeScrollY[codeID]-maxInner)) > 1 {
			t.Fatalf("expected codeScrollY clamped to maxInner=%v, got %v", maxInner, e.codeScrollY[codeID])
		}
		if e.Scroll.Y() <= 50 {
			t.Fatalf("expected overflow scroll to chain into document e.Scroll, got %v", e.Scroll.Y())
		}
		assertNoIME(t, tt, "after compact code vertical chaining")
	})
}

func TestTouchVerticalSwipeOverImageScrollsDocument(t *testing.T) {
	bmp := makeTallGradientBitmap(400, 300)
	md := "![sample](sample.png)\n\n" + longScrollMarkdown()
	e, tt := newTouchTester(md, touchTestOpts{
		phone: true,
		loadImage: func(string) ImageResource {
			return ImageResource{Bitmap: bmp, Width: 400, Height: 300, Local: true}
		},
	})
	pic, ok := tt.Find("查看图片：sample.png")
	if !ok {
		t.Fatal("missing image picture overlay")
	}
	cx := pic.X + pic.W/2
	from := ui.Point{X: cx, Y: pic.Y + pic.H*0.8}
	to := ui.Point{X: cx, Y: pic.Y - 120}
	fingerDrag(tt, from, to, 10, 20*time.Millisecond)
	if e.Scroll.Y() <= 80 {
		t.Fatalf("expected vertical swipe over image to scroll document, got %v", e.Scroll.Y())
	}
	if e.imgDrag.active || e.imgDrag.holding {
		t.Fatal("vertical touch swipe over image triggered image drag-reorder")
	}
	if e.ImageViewerOpen() {
		t.Fatal("vertical touch swipe over image opened lightbox")
	}
	assertNoIME(t, tt, "after vertical swipe over image")

	// Rapid Clicks==2 vertical swipe starting on the image still scrolls and does not open lightbox.
	e.Scroll.SetY(0)
	tt.Frame()
	pic, ok = tt.Find("查看图片：sample.png")
	if !ok {
		t.Fatal("missing image picture overlay after scrolling back")
	}
	tt.UsePointer(ui.PointerTouch, 0)
	icx := pic.X + pic.W/2
	tt.PressButton(ui.Point{X: icx, Y: pic.Y + pic.H*0.8}, 0, 2)
	for i := 1; i <= 6; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.MoveTo(ui.Point{X: icx, Y: pic.Y + pic.H*0.8 - float32(i)*40})
	}
	tt.Release(ui.Point{X: icx, Y: pic.Y + pic.H*0.8 - 240})
	tt.Frame()
	tt.UsePointer(ui.PointerMouse, 0)
	if e.Scroll.Y() <= 80 {
		t.Fatalf("expected rapid Clicks==2 swipe over image to scroll, got %v", e.Scroll.Y())
	}
	if e.ImageViewerOpen() {
		t.Fatal("rapid Clicks==2 swipe over image opened lightbox")
	}

	// Dragging off the image and lifting outside must NOT swallow subsequent keyboard Enter/Space activation.
	e.Scroll.SetY(0)
	tt.Frame()
	pic, ok = tt.Find("查看图片：sample.png")
	if !ok {
		t.Fatal("missing image picture overlay for drag-out test")
	}
	tt.FingerDown(ui.Point{X: pic.X + pic.W/2, Y: pic.Y + pic.H*0.5})
	tt.Advance(16 * time.Millisecond)
	tt.FingerMove(ui.Point{X: pic.X + pic.W/2, Y: pic.Y - 80})
	tt.FingerUp(ui.Point{X: pic.X + pic.W/2, Y: pic.Y - 120})
	tt.Frame()
	e.Scroll.SetY(0)
	tt.Frame()
	tt.Focus("查看图片：sample.png")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !e.ImageViewerOpen() {
		t.Fatal("drag-out lift swallowed subsequent keyboard Enter activation on image")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// Scroll back to top and verify clean double-tap on the image still opens the lightbox.
	e.Scroll.SetY(0)
	tt.Frame()
	pic, ok = tt.Find("查看图片：sample.png")
	if !ok {
		t.Fatal("missing image picture overlay after scrolling back")
	}
	tt.ClickCount(ui.Point{X: pic.X + pic.W/2, Y: pic.Y + pic.H/2}, 2)
	tt.Frame()
	if !e.ImageViewerOpen() {
		t.Fatal("expected double-tap on image to open lightbox")
	}
}

func TestDesktopMouseRegressionWithTouchSupport(t *testing.T) {
	t.Run("drag-selection-double-and-triple-click", func(t *testing.T) {
		e, tt := newTouchTester("Alpha beta gamma delta\n\nSecond line here", touchTestOpts{
			phone:  false,
			width:  900,
			height: 650,
		})
		tt.UsePointer(ui.PointerMouse, 0)
		p1 := docPointFor(t, e, tt, 0)
		p2 := docPointFor(t, e, tt, 10)
		tt.Press(p1, 0)
		tt.MoveTo(p2)
		tt.Release(p2)
		tt.Frame()
		if e.Anchor != 0 || e.Caret != 10 {
			t.Fatalf("mouse drag selection got %d:%d, want 0:10", e.Anchor, e.Caret)
		}
		if e.Scroll.Y() != 0 {
			t.Fatalf("mouse drag scrolled viewport to %v", e.Scroll.Y())
		}

		// Double-click selects word.
		wpt := docPointFor(t, e, tt, 8) // inside "beta"
		tt.Advance(time.Second)
		tt.ClickCount(wpt, 2)
		tt.Frame()
		if got := e.Text()[e.Anchor:e.Caret]; got != "beta" {
			t.Fatalf("double-click selected %q, want %q", got, "beta")
		}

		// Triple-click selects whole line.
		tt.Advance(time.Second)
		tt.ClickCount(wpt, 3)
		tt.Frame()
		lo, hi := min(e.Anchor, e.Caret), max(e.Anchor, e.Caret)
		if got := e.Text()[lo:hi]; got != "Alpha beta gamma delta" {
			t.Fatalf("triple-click selected %q, want first line", got)
		}
	})

	t.Run("table-cross-cell-drag", func(t *testing.T) {
		md := "| Left | Right |\n|---|---|\n| alpha | beta |"
		e, tt := newTouchTester(md, touchTestOpts{
			phone:  false,
			width:  900,
			height: 650,
		})
		tt.UsePointer(ui.PointerMouse, 0)
		tbl := e.Doc.Blocks[0]
		cellA := tbl.Children[1].Children[0].ID
		cellB := tbl.Children[1].Children[1].ID
		leafA, _ := e.Engine.LeafByID(cellA)
		leafB, _ := e.Engine.LeafByID(cellB)
		pA := docPointFor(t, e, tt, leafA.Start+1)
		pB := docPointFor(t, e, tt, leafB.Start+1)
		tt.Press(pA, 0)
		tt.MoveTo(pB)
		tt.Release(pB)
		tt.Frame()
		if e.Anchor == e.Caret || e.Engine.LeafAt(min(e.Anchor, e.Caret)).Block.ID != cellA || e.Engine.LeafAt(max(e.Anchor, e.Caret)).Block.ID != cellB {
			t.Fatalf("expected cross-cell mouse drag to span %s..%s, got %d:%d", cellA, cellB, e.Anchor, e.Caret)
		}
		// Crossing out and back into the starting cell selects that cell (desktop behavior).
		tt.Press(pA, 0)
		tt.MoveTo(pB)
		tt.MoveTo(pA)
		tt.Release(pA)
		tt.Frame()
		if !e.tableCellSel.ok || e.tableCellSel.cellID != cellA {
			t.Fatalf("expected out-and-back mouse drag to select cell %s, got %+v", cellA, e.tableCellSel)
		}
	})

	t.Run("left-margin-marquee-drag", func(t *testing.T) {
		md := "# Title\n\n## Section\n\nAlpha block\n\nBeta block\n\nGamma block"
		e, tt := newTouchTester(md, touchTestOpts{
			phone:   false,
			outline: true,
			width:   1500,
			height:  650,
		})
		tt.UsePointer(ui.PointerMouse, 0)
		if e.padding <= 80 {
			t.Fatalf("expected wide left margin with outline beside page, padding=%v", e.padding)
		}
		b, _ := tt.Find("文档")
		farLeftX := b.X + e.padding - 80
		alphaY := b.Y + e.handles[2].top + 10
		betaY := b.Y + e.handles[3].top + 10
		tt.Press(ui.Point{X: farLeftX, Y: alphaY}, 0)
		tt.MoveTo(ui.Point{X: farLeftX, Y: betaY})
		tt.Release(ui.Point{X: farLeftX, Y: betaY})
		tt.Frame()
		got := e.BlockSelection()
		if len(got) != 2 || got[0] != e.Doc.Blocks[2].ID || got[1] != e.Doc.Blocks[3].ID {
			t.Fatalf("left-margin marquee selected %v, want Alpha+Beta", got)
		}
	})

	t.Run("readonly-typing-shows-refused-toast", func(t *testing.T) {
		e, tt := newTouchTester("Locked", touchTestOpts{
			phone:  false,
			width:  900,
			height: 650,
		})
		tt.UsePointer(ui.PointerMouse, 0)
		focus(e, tt)
		e.SetReadOnly(true)
		e.Focus()
		tt.Frame()
		tt.Type("x")
		tt.Frame()
		if e.Text() != "Locked" || e.refusedAt.IsZero() {
			t.Fatalf("expected ReadOnly typing toast (refusedAt set) with unchanged text, got text=%q refusedAt=%v", e.Text(), e.refusedAt)
		}
	})

	t.Run("touch-scroll-does-not-lock-out-keyboard", func(t *testing.T) {
		// No prior mouse click: direct PointerTouch scroll on desktop must never lock out physical keyboard.
		e, tt := newTouchTester(longScrollMarkdown(), touchTestOpts{
			phone:  false,
			width:  900,
			height: 650,
		})
		pointerTouchDrag(tt, ui.Point{X: 450, Y: 520}, ui.Point{X: 450, Y: 220}, 8, 20*time.Millisecond)
		if e.Scroll.Y() <= 100 {
			t.Fatalf("expected desktop PointerTouch drag to scroll, got %v", e.Scroll.Y())
		}
		assertIMEActive(t, tt, "desktop after direct PointerTouch scroll")
		// Physical keyboard typing must work immediately without re-clicking with mouse.
		tt.Type("hello")
		tt.Frame()
		if !strings.Contains(e.Text(), "hello") {
			t.Fatalf("desktop keyboard locked out after direct PointerTouch scroll: text starts with %q", e.Text()[:min(40, len(e.Text()))])
		}
		// Locking to ReadOnly after PointerTouch scroll must still show the desktop refused toast.
		before := e.Text()
		e.SetReadOnly(true)
		tt.Frame()
		tt.Type("x")
		tt.Frame()
		if e.Text() != before || e.refusedAt.IsZero() {
			t.Fatalf("expected ReadOnly typing toast after PointerTouch scroll: changed=%v refusedAt=%v", e.Text() != before, e.refusedAt)
		}
	})

	t.Run("phone-hardware-key-wakes-ime-only-when-editable", func(t *testing.T) {
		e, tt := newTouchTester(longScrollMarkdown(), touchTestOpts{phone: true})
		fingerDrag(tt, ui.Point{X: 195, Y: 620}, ui.Point{X: 195, Y: 320}, 8, 20*time.Millisecond)
		assertNoIME(t, tt, "after phone touch scroll")

		// KeyEscape / KeyBack and Ctrl/Cmd/Alt shortcuts must NOT wake IME or drop handles.
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		assertNoIME(t, tt, "after KeyEscape on phone")
		e.key(canvasinput.Event{Kind: canvasinput.KeyDown, Key: ui.KeyBack}, nil, nil)
		tt.Frame()
		assertNoIME(t, tt, "after KeyBack on phone")
		tt.Key(ui.Ctrl, ui.KeyC)
		tt.Frame()
		assertNoIME(t, tt, "after Ctrl+C on phone")
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Frame()
		assertNoIME(t, tt, "after Cmd+A on phone")
		tt.Key(ui.Ctrl, ui.KeyS)
		tt.Frame()
		assertNoIME(t, tt, "after Ctrl+S on phone")

		// Printable / editing keys wake IME on editable phone docs.
		for _, k := range []ui.Key{ui.KeyA, ui.KeyEnter, ui.KeyBackspace} {
			e.touch.imeAllowed = false
			e.invalidate()
			tt.Frame()
			assertNoIME(t, tt, "reset before hardware key")
			tt.Key(0, k)
			tt.Frame()
			assertIMEActive(t, tt, fmt.Sprintf("after hardware key %v", k))
		}

		// ReadOnly phone docs must NEVER wake IME on hardware keys.
		e.SetReadOnly(true)
		tt.Frame()
		tt.Key(0, ui.KeyA)
		tt.Frame()
		assertNoIME(t, tt, "after hardware key on ReadOnly phone doc")
	})
}

func TestTouchLongPressCaretPasteMenu(t *testing.T) {
	t.Run("empty-editable-doc-with-clipboard", func(t *testing.T) {
		e, tt := newTouchTester("", touchTestOpts{phone: true})
		tt.SetClipboard("pasted text")
		b, ok := tt.Find("文档")
		if !ok {
			t.Fatal("missing writing surface")
		}
		pt := ui.Point{X: b.X + e.padding + 20, Y: b.Y + e.header.titleTop + 10}
		tt.FingerDown(pt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(pt)
		tt.Frame()

		assertNoIME(t, tt, "empty doc long-press caret menu")
		assertNoNativeEditMenu(t, tt, "empty doc long-press caret menu")
		if !e.touch.caretMenu {
			t.Fatal("expected caretMenu == true after long-press on empty editable doc with clipboard")
		}
		if _, ok := tt.Find("粘贴"); !ok {
			t.Fatal("expected 粘贴 in phoneSelectionBar on empty editable doc")
		}
		if _, ok := tt.Find("全选"); ok {
			t.Fatal("did not expect 全选 on empty doc")
		}

		if err := tt.Click("粘贴"); err != nil {
			t.Fatalf("click 粘贴: %v", err)
		}
		tt.Frame()
		if e.Text() != "pasted text" {
			t.Fatalf("expected pasted text, got %q", e.Text())
		}
		if e.touch.caretMenu {
			t.Fatal("expected caretMenu cleared after clicking 粘贴")
		}
		if _, ok := tt.Find("粘贴"); ok {
			t.Fatal("expected phoneSelectionBar dismissed after clicking 粘贴")
		}
	})

	t.Run("blank-line-collapsed-caret-shows-paste-and-select-all", func(t *testing.T) {
		e, tt := newTouchTester("First line\n\n\n\nSecond line", touchTestOpts{phone: true})
		tt.SetClipboard("clip")
		// Locate an empty leaf or trailing blank space; find an empty block if present, else append blank line.
		var blankStart int
		found := false
		for _, leaf := range e.Doc.Leaves() {
			if leaf.Block != nil && strings.TrimSpace(leaf.Block.Text()) == "" {
				blankStart = leaf.Start
				found = true
				break
			}
		}
		if !found {
			// Insert an empty paragraph between the two lines cleanly via editor API.
			e.SetSelection(len("First line"), len("First line"))
			e.ReplaceText(nil, "\n\n")
			tt.Frame()
			for _, leaf := range e.Doc.Leaves() {
				if leaf.Block != nil && strings.TrimSpace(leaf.Block.Text()) == "" {
					blankStart = leaf.Start
					found = true
					break
				}
			}
		}
		if !found {
			t.Fatal("expected empty paragraph leaf for blank-line test")
		}
		pt := docPointFor(t, e, tt, blankStart)
		tt.FingerDown(pt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(pt)
		tt.Frame()

		assertNoIME(t, tt, "blank-line long-press")
		assertNoNativeEditMenu(t, tt, "blank-line long-press")
		if e.Anchor != e.Caret || !e.touch.caretMenu {
			t.Fatalf("expected collapsed caretMenu on blank line, got sel=%d:%d caretMenu=%v", e.Anchor, e.Caret, e.touch.caretMenu)
		}
		if _, ok := tt.Find("粘贴"); !ok {
			t.Fatal("expected 粘贴 on blank-line long-press")
		}
		if _, ok := tt.Find("全选"); !ok {
			t.Fatal("expected 全选 on blank-line long-press")
		}
		if err := tt.Click("全选"); err != nil {
			t.Fatalf("click 全选: %v", err)
		}
		tt.Frame()
		if e.Anchor != 0 || e.Caret != e.Len() || e.touch.caretMenu {
			t.Fatalf("expected 全选 to select [0,%d] and clear caretMenu, got %d:%d caretMenu=%v", e.Len(), e.Anchor, e.Caret, e.touch.caretMenu)
		}
	})

	t.Run("empty-clipboard-and-readonly-suppress-paste-menu", func(t *testing.T) {
		// Empty editable doc + empty clipboard -> no bar.
		e, tt := newTouchTester("", touchTestOpts{phone: true})
		tt.SetClipboard("")
		b, _ := tt.Find("文档")
		pt := ui.Point{X: b.X + e.padding + 20, Y: b.Y + e.header.titleTop + 10}
		tt.FingerDown(pt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(pt)
		tt.Frame()
		if e.touch.caretMenu {
			t.Fatal("did not expect caretMenu on empty doc with empty clipboard")
		}
		if _, ok := tt.Find("粘贴"); ok {
			t.Fatal("did not expect 粘贴 with empty clipboard")
		}

		// ReadOnly empty doc + clipboard text -> no paste bar.
		e, tt = newTouchTester("", touchTestOpts{phone: true, readOnly: true})
		tt.SetClipboard("secret")
		b, _ = tt.Find("文档")
		pt = ui.Point{X: b.X + e.padding + 20, Y: b.Y + e.header.titleTop + 10}
		tt.FingerDown(pt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(pt)
		tt.Frame()
		if e.touch.caretMenu {
			t.Fatal("did not expect caretMenu in ReadOnly mode")
		}
		if _, ok := tt.Find("粘贴"); ok {
			t.Fatal("did not expect 粘贴 in ReadOnly mode")
		}
	})

	t.Run("dismiss-triggers-clear-caret-menu", func(t *testing.T) {
		openMenu := func(t *testing.T) (*Editor, *ui.Tester, ui.Point) {
			t.Helper()
			e, tt := newTouchTester(longScrollMarkdown(), touchTestOpts{phone: true})
			e.SetSelection(0, 0)
			e.ReplaceText(nil, "\n")
			e.SetSelection(0, 0)
			tt.Frame()
			tt.SetClipboard("clip")
			pt := docPointFor(t, e, tt, 0)
			tt.FingerDown(pt)
			tt.Advance(600 * time.Millisecond)
			tt.FingerUp(pt)
			tt.Frame()
			if !e.touch.caretMenu {
				t.Fatal("expected caretMenu open before dismiss trigger")
			}
			return e, tt, pt
		}

		// 1. Tap dismisses.
		e, tt, pt := openMenu(t)
		tt.Advance(time.Second)
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()
		if e.touch.caretMenu {
			t.Fatal("tap did not clear caretMenu")
		}

		// 2. Vertical scroll dismisses.
		e, tt, _ = openMenu(t)
		fingerDrag(tt, ui.Point{X: 195, Y: 600}, ui.Point{X: 195, Y: 380}, 6, 16*time.Millisecond)
		if e.touch.caretMenu {
			t.Fatal("vertical scroll did not clear caretMenu")
		}

		// 3. Typing dismisses.
		e, tt, _ = openMenu(t)
		tt.Key(0, ui.KeyA)
		tt.Frame()
		if e.touch.caretMenu {
			t.Fatal("typing did not clear caretMenu")
		}

		// 4. blur() dismisses.
		e, tt, _ = openMenu(t)
		e.blur()
		tt.Frame()
		if e.touch.caretMenu {
			t.Fatal("blur did not clear caretMenu")
		}

		// 5. SetReadOnly(true) dismisses.
		e, tt, _ = openMenu(t)
		e.SetReadOnly(true)
		tt.Frame()
		if e.touch.caretMenu {
			t.Fatal("SetReadOnly(true) did not clear caretMenu")
		}
	})
}

func TestTouchHoldHandle600msThenDragDoesNotJumpWord(t *testing.T) {
	md := "你好世界 中文段落第一行包含足够多的文字用于换行测试\n\n" +
		"Second English line with plenty of words for handle dragging checks.\n\n" +
		longScrollMarkdown()
	e, tt := newTouchTester(md, touchTestOpts{phone: true})

	// No handles visible initially.
	if e.HitsTouchSelectionHandle(ui.Point{X: 100, Y: 100}) {
		t.Fatal("expected HitsTouchSelectionHandle == false with no selection")
	}

	// Long-press a word on line 1.
	pt := docPointFor(t, e, tt, 2)
	tt.FingerDown(pt)
	tt.Advance(600 * time.Millisecond)
	tt.FingerUp(pt)
	tt.Frame()
	if e.Anchor == e.Caret {
		t.Fatal("expected long-press on line 1 to select a word")
	}
	assertNoIME(t, tt, "after long-press on line 1")
	assertNoNativeEditMenu(t, tt, "after long-press on line 1")

	b, _ := tt.Find("文档")
	_, _, startC, endC, ok := e.touchHandleHitRects()
	if !ok {
		t.Fatal("expected visible touchHandleHitRects after word selection")
	}
	startKnob := ui.Point{X: b.X + startC.X, Y: b.Y + startC.Y}
	endKnob := ui.Point{X: b.X + endC.X, Y: b.Y + endC.Y}
	if !e.HitsTouchSelectionHandle(startKnob) || !e.HitsTouchSelectionHandle(endKnob) {
		t.Fatalf("expected HitsTouchSelectionHandle == true on knob centers: start=%+v end=%+v", startKnob, endKnob)
	}
	if e.HitsTouchSelectionHandle(ui.Point{X: 350, Y: 700}) {
		t.Fatal("expected HitsTouchSelectionHandle == false far from handles")
	}

	// Hold the right teardrop handle knob for 650ms: selection must NOT jump to next line!
	selBefore := e.Selection().Range
	scrollBefore := e.Scroll.Y()
	tt.FingerDown(endKnob)
	tt.Advance(650 * time.Millisecond)
	if e.Selection().Range != selBefore {
		t.Fatalf("holding right handle 650ms jumped selection: before=%+v after=%+v", selBefore, e.Selection().Range)
	}
	if e.touch.phase != touchHandleDrag {
		t.Fatalf("expected handle drag phase kept alive after 650ms hold, got phase=%d", e.touch.phase)
	}

	// Still holding without lifting: drag down/right to extend selection cleanly.
	dragTo := ui.Point{X: endKnob.X + 60, Y: endKnob.Y + 90}
	for i := 1; i <= 5; i++ {
		tt.Advance(16 * time.Millisecond)
		f := float32(i) / 5
		tt.FingerMove(ui.Point{
			X: endKnob.X + (dragTo.X-endKnob.X)*f,
			Y: endKnob.Y + (dragTo.Y-endKnob.Y)*f,
		})
	}
	tt.FingerUp(dragTo)
	tt.Frame()

	selAfter := e.Selection().Range
	if selAfter.Start != selBefore.Start || selAfter.End <= selBefore.End+5 {
		t.Fatalf("expected hold-then-drag to extend selection from %+v, got %+v", selBefore, selAfter)
	}
	if e.Scroll.Y() != scrollBefore {
		t.Fatalf("handle drag accidentally scrolled document: before=%v after=%v", scrollBefore, e.Scroll.Y())
	}
	assertNoIME(t, tt, "after 650ms handle hold-then-drag")
	assertNoNativeEditMenu(t, tt, "after 650ms handle hold-then-drag")
	if _, ok := tt.Find("复制"); !ok {
		t.Fatal("expected phoneSelectionBar to reappear on lift after handle drag")
	}

	// Scrolled far out of view -> HitsTouchSelectionHandle returns false.
	e.Scroll.SetY(min(e.Scroll.MaxY(), 600))
	tt.Frame()
	if e.HitsTouchSelectionHandle(endKnob) {
		t.Fatal("expected HitsTouchSelectionHandle == false when handle is scrolled out of view")
	}
}

func TestTouchStopFlingThenQuickTapPlacesCaret(t *testing.T) {
	e, tt := newTouchTester(longScrollMarkdown(), touchTestOpts{phone: true})
	// Fast vertical swipe to launch fling inertia.
	tt.FingerDown(ui.Point{X: 195, Y: 700})
	for i := 1; i <= 5; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(ui.Point{X: 195, Y: 700 - float32(i)*60})
	}
	tt.FingerUp(ui.Point{X: 195, Y: 400})
	tt.Advance(32 * time.Millisecond)
	if !e.scrollGlide.active || !e.scrollGlide.fling {
		t.Fatal("expected active fling before tap-to-stop")
	}

	// Switch to PointerTouch so we can supply exact raw Clicks values (1 -> 2 -> 3 within 320ms).
	tt.UsePointer(ui.PointerTouch, 0)
	defer tt.UsePointer(ui.PointerMouse, 0)

	tapPt := ui.Point{X: 140, Y: 300}
	tt.PressButton(tapPt, 0, 1)
	tt.ReleaseButton(tapPt, 0)
	tt.Frame()
	if e.scrollGlide.active {
		t.Fatal("expected tap-to-stop to halt fling")
	}
	assertNoIME(t, tt, "after tap-to-stop")

	// 80ms later, tap same spot with raw Clicks=2 -> normalizes to 1 (places caret + IME, NOT word selection).
	tt.Advance(80 * time.Millisecond)
	tt.PressButton(tapPt, 0, 2)
	tt.ReleaseButton(tapPt, 0)
	tt.Frame()
	if e.Anchor != e.Caret {
		t.Fatalf("quick tap after stop-fling selected text (%d:%d); want collapsed caret", e.Anchor, e.Caret)
	}
	assertIMEActive(t, tt, "quick tap after stop-fling should place caret and open IME")
	assertNoNativeEditMenu(t, tt, "quick tap after stop-fling")

	// Another 80ms later, raw Clicks=3 -> normalizes to 2 (double-tap selects word without IME).
	tt.Advance(80 * time.Millisecond)
	tt.PressButton(tapPt, 0, 3)
	tt.ReleaseButton(tapPt, 0)
	tt.Frame()
	if e.Anchor == e.Caret {
		t.Fatalf("subsequent Clicks=3 (effective=2) tap did not select word: %d:%d", e.Anchor, e.Caret)
	}
	assertNoIME(t, tt, "after normalized double-tap word selection")

	// Normal stationary double-tap after >400ms resets clickOffset and still selects word.
	tt.Advance(500 * time.Millisecond)
	tt.PressButton(tapPt, 0, 1)
	tt.ReleaseButton(tapPt, 0)
	tt.Frame()
	tt.Advance(80 * time.Millisecond)
	tt.PressButton(tapPt, 0, 2)
	tt.ReleaseButton(tapPt, 0)
	tt.Frame()
	if e.Anchor == e.Caret {
		t.Fatalf("normal stationary double-tap did not select word: %d:%d", e.Anchor, e.Caret)
	}
	assertNoIME(t, tt, "after normal stationary double-tap")
}

func TestTouchPhase7BlankSpaceMarginFoldedAndTableLongPress(t *testing.T) {
	t.Run("line-end-and-below-doc-open-caret-menu", func(t *testing.T) {
		e, tt := newTouchTester("Short\n\nEndWord", touchTestOpts{phone: true})
		tt.SetClipboard("paste-me")
		b, _ := tt.Find("文档")

		// Right blank space on a short line -> collapsed caret + caretMenu, NOT selecting "Short".
		r0 := e.indexedRow(0)
		lineEndPt := ui.Point{X: b.X + e.padding + e.bodyWidth() - 12, Y: b.Y + r0.y + 10}
		tt.FingerDown(lineEndPt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(lineEndPt)
		tt.Frame()
		if e.Anchor != e.Caret || !e.touch.caretMenu {
			t.Fatalf("line-end long-press should open collapsed caretMenu, got sel=%d:%d caretMenu=%v", e.Anchor, e.Caret, e.touch.caretMenu)
		}
		assertNoIME(t, tt, "after line-end long-press")
		if _, ok := tt.Find("粘贴"); !ok {
			t.Fatal("expected 粘贴 on line-end long-press")
		}

		// Below-document blank space -> collapsed caret at doc end + caretMenu, NOT selecting "EndWord".
		tt.Advance(time.Second)
		belowPt := ui.Point{X: b.X + e.padding + 20, Y: b.Y + 600}
		tt.FingerDown(belowPt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(belowPt)
		tt.Frame()
		if e.Anchor != e.Caret || !e.touch.caretMenu {
			t.Fatalf("below-doc long-press should open collapsed caretMenu, got sel=%d:%d caretMenu=%v", e.Anchor, e.Caret, e.touch.caretMenu)
		}
		assertNoIME(t, tt, "after below-doc long-press")
	})

	t.Run("tablet-side-margin-long-press", func(t *testing.T) {
		e, tt := newTouchTester("Centered paragraph", touchTestOpts{phone: true, width: 900, height: 700})
		tt.SetClipboard("clip")
		b, _ := tt.Find("文档")
		marginPt := ui.Point{X: b.X + e.padding + e.bodyWidth() + 40, Y: b.Y + e.handles[0].top + 10}
		tt.FingerDown(marginPt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(marginPt)
		tt.Frame()
		if e.Anchor != e.Caret || !e.touch.caretMenu {
			t.Fatalf("editable side-margin long-press should open caretMenu, got sel=%d:%d caretMenu=%v", e.Anchor, e.Caret, e.touch.caretMenu)
		}
		assertNoIME(t, tt, "after editable side-margin long-press")

		// ReadOnly side-margin long-press does nothing.
		e.SetReadOnly(true)
		tt.Frame()
		tt.Advance(time.Second)
		tt.FingerDown(marginPt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(marginPt)
		tt.Frame()
		if e.touch.caretMenu || e.Anchor != e.Caret {
			t.Fatalf("ReadOnly side-margin long-press should do nothing, got sel=%d:%d caretMenu=%v", e.Anchor, e.Caret, e.touch.caretMenu)
		}
	})

	t.Run("folded-code-skips-select-word", func(t *testing.T) {
		e, tt := newTouchTester("```go\npackage main\n\nfunc hiddenSecret() {}\n```\n\nAfter", touchTestOpts{phone: true})
		codeID := e.Doc.Blocks[0].ID
		e.ToggleCodeFold(codeID)
		tt.Frame()
		b, _ := tt.Find("文档")
		d := findCodeDecoration(t, e, codeID)
		pt := ui.Point{X: b.X + d.rect.X + d.rect.W/2, Y: b.Y + d.rect.Y + 46}
		tt.FingerDown(pt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(pt)
		tt.Frame()
		if e.Anchor != e.Caret {
			t.Fatalf("long-press on folded code block selected hidden text: %d:%d", e.Anchor, e.Caret)
		}
	})

	t.Run("table-cell-text-still-selects-word", func(t *testing.T) {
		e, tt := newTouchTester("| HeaderA | HeaderB |\n|---|---|\n| alpha | beta |", touchTestOpts{phone: true})
		cellID := e.Doc.Blocks[0].Children[1].Children[0].ID
		leaf, _ := e.Engine.LeafByID(cellID)
		pt := docPointFor(t, e, tt, leaf.Start+2) // inside "alpha"
		tt.FingerDown(pt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(pt)
		tt.Frame()
		if e.Anchor == e.Caret {
			t.Fatalf("expected long-press on table cell text to select word, got %d:%d", e.Anchor, e.Caret)
		}
		lo, hi := min(e.Anchor, e.Caret), max(e.Anchor, e.Caret)
		if got := e.slice(lo, hi); got != "alpha" {
			t.Fatalf("expected selected word %q in table cell, got %q", "alpha", got)
		}
		assertNoIME(t, tt, "after table cell word long-press")
	})
}

func TestTouchPhase7UnfocusedCaretMenuAndCachedPaste(t *testing.T) {
	e, tt := newTouchTester("", touchTestOpts{phone: true})
	e.blur()
	tt.Frame()
	if e.Focused() {
		t.Fatal("expected editor unfocused before long-press")
	}
	tt.SetClipboard("hello")
	b, _ := tt.Find("文档")
	pt := ui.Point{X: b.X + e.padding + 20, Y: b.Y + e.header.titleTop + 10}
	tt.FingerDown(pt)
	tt.Advance(600 * time.Millisecond)
	tt.FingerUp(pt)
	tt.Frame()
	if !e.Focused() || !e.touch.caretMenu || !e.touch.caretCanPaste {
		t.Fatalf("unfocused empty-doc long-press failed: focused=%v caretMenu=%v canPaste=%v",
			e.Focused(), e.touch.caretMenu, e.touch.caretCanPaste)
	}
	assertNoIME(t, tt, "unfocused empty-doc caretMenu must not summon IME")
	if _, ok := tt.Find("粘贴"); !ok {
		t.Fatal("expected 粘贴 visible in unfocused empty-doc caretMenu")
	}

	// Clear clipboard AFTER menu opened: cached caretCanPaste keeps 粘贴 visible across frames without re-querying.
	tt.SetClipboard("")
	for range 3 {
		tt.Advance(40 * time.Millisecond)
		tt.Frame()
	}
	if !e.touch.caretCanPaste {
		t.Fatal("expected cached caretCanPaste to remain true while caretMenu stays open")
	}
	if _, ok := tt.Find("粘贴"); !ok {
		t.Fatal("expected 粘贴 to remain visible from cache until caretMenu closes")
	}
}

func TestTouchPhase7HandleStopFlingAndBlurHidesHandles(t *testing.T) {
	md := "First alpha beta gamma delta paragraph with enough words to wrap across multiple lines.\n\n" + longScrollMarkdown()
	e, tt := newTouchTester(md, touchTestOpts{phone: true})

	// Select a word to mount handles, then verify blur() hides handles (Edge Cleanup #1).
	pt := docPointFor(t, e, tt, 8)
	tt.FingerDown(pt)
	tt.Advance(600 * time.Millisecond)
	tt.FingerUp(pt)
	tt.Frame()
	if !e.touchHandlesVisible() {
		t.Fatal("expected handles visible with active selection")
	}
	e.blur()
	tt.Frame()
	if e.touchHandlesVisible() {
		t.Fatal("expected blur() to hide selection handles")
	}

	// Re-select word, launch active fling, then tap the visible handle knob during fling.
	tt.Advance(time.Second)
	tt.FingerDown(pt)
	tt.Advance(600 * time.Millisecond)
	tt.FingerUp(pt)
	tt.Frame()
	selBefore := e.Selection().Range

	// Launch a real fling (staying near top so the end handle remains visible, then swipe up briefly).
	tt.FingerDown(ui.Point{X: 195, Y: 700})
	for i := 1; i <= 3; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.FingerMove(ui.Point{X: 195, Y: 700 - float32(i)*15})
	}
	tt.FingerUp(ui.Point{X: 195, Y: 655})
	tt.Advance(16 * time.Millisecond)
	if !e.scrollGlide.active || !e.scrollGlide.fling {
		t.Fatal("expected active fling before handle tap")
	}
	b, _ := tt.Find("文档")
	_, _, _, endC, ok := e.touchHandleHitRects()
	if !ok {
		t.Fatal("expected handle hit rects during fling")
	}
	knobPt := ui.Point{X: b.X + endC.X, Y: b.Y + endC.Y}
	tt.UsePointer(ui.PointerTouch, 0)
	defer tt.UsePointer(ui.PointerMouse, 0)
	tt.PressButton(knobPt, 0, 1)
	tt.MoveTo(ui.Point{X: knobPt.X + 40, Y: knobPt.Y + 60})
	tt.ReleaseButton(ui.Point{X: knobPt.X + 40, Y: knobPt.Y + 60}, 0)
	tt.Frame()
	if e.scrollGlide.active {
		t.Fatal("expected handle tap during fling to stop fling")
	}
	if e.Selection().Range != selBefore {
		t.Fatalf("handle tap during fling entered drag and altered selection: before=%+v after=%+v", selBefore, e.Selection().Range)
	}

	// Quick +80ms tap at same spot with raw Clicks=2 normalizes to 1 (places caret + IME).
	stopPt := ui.Point{X: knobPt.X + 40, Y: knobPt.Y + 60}
	tt.Advance(80 * time.Millisecond)
	tt.PressButton(stopPt, 0, 2)
	tt.ReleaseButton(stopPt, 0)
	tt.Frame()
	if e.Anchor != e.Caret {
		t.Fatalf("quick tap after handle stop-fling selected text: %d:%d", e.Anchor, e.Caret)
	}
	assertIMEActive(t, tt, "quick tap after handle stop-fling")
}

func TestTouchPhase7ChainedHoldTapAndReadOnlyStopFling(t *testing.T) {
	t.Run("stop-fling-then-held-caret-tap-then-double-tap-not-triple", func(t *testing.T) {
		e, tt := newTouchTester(longScrollMarkdown(), touchTestOpts{phone: true})
		// Launch fling.
		tt.FingerDown(ui.Point{X: 195, Y: 700})
		for i := 1; i <= 5; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.FingerMove(ui.Point{X: 195, Y: 700 - float32(i)*60})
		}
		tt.FingerUp(ui.Point{X: 195, Y: 400})
		tt.Advance(32 * time.Millisecond)
		if !e.scrollGlide.active {
			t.Fatal("expected active fling")
		}

		tt.UsePointer(ui.PointerTouch, 0)
		defer tt.UsePointer(ui.PointerMouse, 0)
		tapPt := ui.Point{X: 140, Y: 300}
		// Tap 1: stop fling (Clicks=1).
		tt.PressButton(tapPt, 0, 1)
		tt.ReleaseButton(tapPt, 0)
		tt.Frame()
		// Tap 2: +80ms, held 250ms before lift (Clicks=2 -> effective 1, places caret + IME).
		tt.Advance(80 * time.Millisecond)
		tt.PressButton(tapPt, 0, 2)
		tt.Advance(250 * time.Millisecond)
		tt.ReleaseButton(tapPt, 0)
		tt.Frame()
		if e.Anchor != e.Caret {
			t.Fatalf("tap #2 after stop-fling should collapse caret, got %d:%d", e.Anchor, e.Caret)
		}
		assertIMEActive(t, tt, "tap #2 after stop-fling")
		// Tap 3: +80ms after tap #2 LIFT (Clicks=3 -> effective 2, selects WORD, NOT entire line/paragraph).
		tt.Advance(80 * time.Millisecond)
		tt.PressButton(tapPt, 0, 3)
		tt.ReleaseButton(tapPt, 0)
		tt.Frame()
		lo, hi := min(e.Anchor, e.Caret), max(e.Anchor, e.Caret)
		selected := e.slice(lo, hi)
		if selected == "" || strings.Contains(selected, " ") || strings.Contains(selected, "\n") {
			t.Fatalf("expected effective=2 word selection (no spaces/newlines), got %q (%d:%d)", selected, lo, hi)
		}
		assertNoIME(t, tt, "after effective=2 word selection")
	})

	t.Run("readonly-stop-fling-stays-no-selection-no-ime", func(t *testing.T) {
		e, tt := newTouchTester(longScrollMarkdown(), touchTestOpts{phone: true, readOnly: true})
		tt.FingerDown(ui.Point{X: 195, Y: 700})
		for i := 1; i <= 5; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.FingerMove(ui.Point{X: 195, Y: 700 - float32(i)*60})
		}
		tt.FingerUp(ui.Point{X: 195, Y: 400})
		tt.Advance(32 * time.Millisecond)
		if !e.scrollGlide.active {
			t.Fatal("expected active ReadOnly fling")
		}
		tt.UsePointer(ui.PointerTouch, 0)
		defer tt.UsePointer(ui.PointerMouse, 0)
		tapPt := ui.Point{X: 140, Y: 300}
		tt.PressButton(tapPt, 0, 1)
		tt.ReleaseButton(tapPt, 0)
		tt.Frame()
		if e.scrollGlide.active || e.Anchor != e.Caret {
			t.Fatalf("ReadOnly stop-fling failed: glide=%v sel=%d:%d", e.scrollGlide.active, e.Anchor, e.Caret)
		}
		assertNoIME(t, tt, "after ReadOnly stop-fling")
		tt.Advance(80 * time.Millisecond)
		tt.PressButton(tapPt, 0, 2)
		tt.ReleaseButton(tapPt, 0)
		tt.Frame()
		if e.Anchor != e.Caret {
			t.Fatalf("quick follow-up tap in ReadOnly selected text: %d:%d", e.Anchor, e.Caret)
		}
		assertNoIME(t, tt, "after ReadOnly quick follow-up tap")
	})
}

func TestTouchPhase7CaretMenuDismissAndBottomClamp(t *testing.T) {
	openEmptyCaretMenu := func(t *testing.T) (*Editor, *ui.Tester) {
		t.Helper()
		e, tt := newTouchTester(longScrollMarkdown(), touchTestOpts{phone: true})
		e.SetSelection(0, 0)
		e.ReplaceText(nil, "\n")
		e.SetSelection(0, 0)
		tt.Frame()
		tt.SetClipboard("clip")
		pt := docPointFor(t, e, tt, 0)
		tt.FingerDown(pt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(pt)
		tt.Frame()
		if !e.touch.caretMenu || !e.touch.caretCanPaste {
			t.Fatal("expected caretMenu and caretCanPaste true before dismiss")
		}
		return e, tt
	}

	// Focus() clears caretMenu & caretCanPaste.
	e, tt := openEmptyCaretMenu(t)
	e.Focus()
	tt.Frame()
	if e.touch.caretMenu || e.touch.caretCanPaste {
		t.Fatal("Focus() did not clear caretMenu/caretCanPaste")
	}

	// Undo() clears caretMenu & caretCanPaste.
	e, tt = openEmptyCaretMenu(t)
	e.Undo()
	tt.Frame()
	if e.touch.caretMenu || e.touch.caretCanPaste {
		t.Fatal("Undo() did not clear caretMenu/caretCanPaste")
	}

	// Redo() clears caretMenu & caretCanPaste.
	e, tt = openEmptyCaretMenu(t)
	e.Undo()
	e.Redo()
	tt.Frame()
	if e.touch.caretMenu || e.touch.caretCanPaste {
		t.Fatal("Redo() did not clear caretMenu/caretCanPaste")
	}

	// Wheel scroll clears caretMenu & caretCanPaste.
	e, tt = openEmptyCaretMenu(t)
	tt.Wheel(ui.Point{X: 195, Y: 400}, 0, 120, false, 0)
	tt.Frame()
	if e.touch.caretMenu || e.touch.caretCanPaste {
		t.Fatal("mouse wheel scroll did not clear caretMenu/caretCanPaste")
	}

	// Bottom-edge clamp: selection near the bottom of viewport stays inside [0, 844-6].
	e, tt = newTouchTester(longScrollMarkdown(), touchTestOpts{phone: true, width: 390, height: 844})
	e.Scroll.SetY(e.Scroll.MaxY())
	tt.Frame()
	endPt := docPointFor(t, e, tt, max(0, e.Len()-4))
	tt.FingerDown(endPt)
	tt.Advance(600 * time.Millisecond)
	tt.FingerUp(endPt)
	tt.Frame()
	copyR, ok := tt.Find("复制")
	if !ok {
		t.Fatal("expected 复制 in bottom-edge phoneSelectionBar")
	}
	if copyR.Y+copyR.H > 844-6 {
		t.Fatalf("phoneSelectionBar clipped past bottom edge: %+v", copyR)
	}
}

func TestTouchPhase8EditModeCaretPasteAndIME(t *testing.T) {
	t.Run("command-bridge-opens-caret-menu-and-keeps-ime", func(t *testing.T) {
		e, tt := newTouchTester("Hello touch world\n\nSecond line here", touchTestOpts{phone: true})
		tt.SetClipboard("INSERTED")
		pt := docPointFor(t, e, tt, 6)
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()
		assertIMEActive(t, tt, "after tap into edit mode")

		// Real second caret tap keeps native EditMenu empty and preserves IME.
		tt.Advance(time.Second)
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()
		assertNoNativeEditMenu(t, tt, "after 2nd caret tap")
		assertIMEActive(t, tt, "after 2nd caret tap")
		e.clearCaretMenu()
		tt.Frame()

		// Simulate mygo handleCaret/showEditMenu query directly via editorTextInput.Command("paste", false).
		if (editorTextInput{e}).Command("paste", false) {
			t.Fatal("editorTextInput.Command(paste, false) must return false on phone to suppress ActionMode")
		}
		tt.Frame()
		if !e.touch.caretMenu || !e.touch.caretCanPaste {
			t.Fatalf("expected Command bridge to open caretMenu with cached paste, got caretMenu=%v canPaste=%v", e.touch.caretMenu, e.touch.caretCanPaste)
		}
		assertIMEActive(t, tt, "Command bridge must keep soft keyboard open")
		assertNoNativeEditMenu(t, tt, "Command bridge must keep EditMenu empty")
		if _, ok := tt.Find("粘贴"); !ok {
			t.Fatal("expected 粘贴 in phoneSelectionBar via Command bridge")
		}
		if err := tt.Click("粘贴"); err != nil {
			t.Fatalf("click 粘贴: %v", err)
		}
		tt.Frame()
		if !strings.Contains(e.Text(), "INSERTED") {
			t.Fatalf("expected pasted clipboard text, got %q", e.Text())
		}
	})

	t.Run("tap-dismiss-suppresses-reopen-and-new-line-clears-suppress", func(t *testing.T) {
		e, tt := newTouchTester("First line text\n\nSecond line text", touchTestOpts{phone: true})
		tt.SetClipboard("clip")
		p1 := docPointFor(t, e, tt, 6)
		p2 := docPointFor(t, e, tt, len("First line text\n\n")+3)
		tt.FingerDown(p1)
		tt.FingerUp(p1)
		tt.Frame()
		(editorTextInput{e}).Command("paste", false)
		tt.Frame()
		if !e.touch.caretMenu {
			t.Fatal("expected caretMenu open")
		}
		// Tap same caret to dismiss -> mygo's scheduled textTapped/showEditMenu consumes suppressNextCaretMenu without bouncing caretMenu back open.
		tt.Advance(time.Second)
		tt.FingerDown(p1)
		tt.FingerUp(p1)
		tt.Frame()
		if e.touch.caretMenu {
			t.Fatal("tap-to-dismiss bounced caretMenu back open via textTapped/showEditMenu")
		}
		// Direct Command("paste", false) guard check when suppressNextCaretMenu is armed.
		e.touch.suppressNextCaretMenu = true
		if (editorTextInput{e}).Command("paste", false) || e.touch.caretMenu || e.touch.suppressNextCaretMenu {
			t.Fatalf("expected suppressNextCaretMenu to block and clear: menu=%v suppress=%v", e.touch.caretMenu, e.touch.suppressNextCaretMenu)
		}
		// Tapping a different line clears suppressNextCaretMenu so Command bridge works again.
		e.touch.suppressNextCaretMenu = true
		tt.Advance(time.Second)
		tt.FingerDown(p2)
		tt.FingerUp(p2)
		tt.Frame()
		if e.touch.suppressNextCaretMenu {
			t.Fatal("tapping a different line should clear suppressNextCaretMenu")
		}
		(editorTextInput{e}).Command("paste", false)
		tt.Frame()
		if !e.touch.caretMenu {
			t.Fatal("tapping a different line should allow Command bridge to open caretMenu")
		}
	})

	t.Run("bridge-guards-readonly-selection-scroll-composing", func(t *testing.T) {
		e, tt := newTouchTester("Alpha beta gamma\n\n"+longScrollMarkdown(), touchTestOpts{phone: true})
		tt.SetClipboard("clip")
		pt := docPointFor(t, e, tt, 6)
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()

		// 1. Active range selection.
		e.SetSelection(0, 5)
		(editorTextInput{e}).Command("paste", false)
		if e.touch.caretMenu {
			t.Fatal("Command bridge must not open caretMenu with active range selection")
		}
		e.SetSelection(6, 6)

		// 2. Active composition commits/unmarks preedit and opens caretMenu (unified with handleTouchLongPress).
		tt.Compose("pin", 3)
		if !e.Composing() {
			t.Fatal("expected active composition before Command bridge")
		}
		if (editorTextInput{e}).Command("paste", false) {
			t.Fatal("editorTextInput.Command(paste, false) must return false on phone")
		}
		tt.Frame()
		if e.Composing() || !e.touch.caretMenu {
			t.Fatalf("Command bridge during active composition must commit preedit and open caretMenu: composing=%v caretMenu=%v", e.Composing(), e.touch.caretMenu)
		}
		if !strings.Contains(e.Text(), "pin") {
			t.Fatalf("expected committed preedit in text, got %q", e.Text())
		}
		e.clearCaretMenu()
		tt.Frame()

		// 3. Active scroll.
		e.touch.phase = touchScrollDocY
		(editorTextInput{e}).Command("paste", false)
		e.touch.resetGesture()
		if e.touch.caretMenu {
			t.Fatal("Command bridge must not open caretMenu while scrolling")
		}

		// 4. ReadOnly.
		e.SetReadOnly(true)
		(editorTextInput{e}).Command("paste", false)
		if e.touch.caretMenu {
			t.Fatal("Command bridge must not open caretMenu in ReadOnly mode")
		}
	})

	t.Run("empty-ime-callbacks-preserve-caret-menu-real-edits-clear", func(t *testing.T) {
		e, tt := newTouchTester("Hello world", touchTestOpts{phone: true})
		tt.SetClipboard("clip")
		pt := docPointFor(t, e, tt, 5)
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()
		(editorTextInput{e}).Command("paste", false)
		tt.Frame()
		if !e.touch.caretMenu {
			t.Fatal("expected caretMenu open")
		}
		// Empty no-op callbacks must NOT dismiss caretMenu.
		collapsed := ui.TextInputRange{Start: e.Caret, End: e.Caret}
		e.ReplaceText(&collapsed, "")
		e.SetMarkedText(&collapsed, "", ui.TextInputRange{})
		tt.Frame()
		if !e.touch.caretMenu {
			t.Fatal("empty ReplaceText / SetMarkedText callback wrongly dismissed caretMenu")
		}
		// Non-empty SetMarkedText clears caretMenu.
		e.SetMarkedText(&collapsed, "a", ui.TextInputRange{Start: 0, End: 1})
		tt.Frame()
		if e.touch.caretMenu {
			t.Fatal("non-empty SetMarkedText should dismiss caretMenu")
		}
		// Re-open, then non-empty ReplaceText clears caretMenu.
		e.UnmarkText()
		(editorTextInput{e}).Command("paste", false)
		tt.Frame()
		if !e.touch.caretMenu {
			t.Fatal("expected caretMenu re-opened")
		}
		e.ReplaceText(nil, "!")
		tt.Frame()
		if e.touch.caretMenu {
			t.Fatal("non-empty ReplaceText should dismiss caretMenu")
		}
	})

	t.Run("stale-preedit-commits-on-long-press-and-hw-typing-works", func(t *testing.T) {
		e, tt := newTouchTester("Alpha beta gamma", touchTestOpts{phone: true})
		tt.SetClipboard("clip")
		pt := docPointFor(t, e, tt, 5)
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()

		// Hardware typing, then long-press inline caret keeps IME active and opens caretMenu.
		tt.Key(0, ui.KeyX)
		tt.Type("X")
		tt.Frame()
		caretPt := docPointFor(t, e, tt, e.Caret)
		tt.Compose("ni", 2)
		tt.Frame()
		tt.Advance(time.Second)
		tt.FingerDown(caretPt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(caretPt)
		tt.Frame()
		if !e.touch.caretMenu || e.Composing() {
			t.Fatalf("expected stale preedit cleared and caretMenu open, got caretMenu=%v composing=%v", e.touch.caretMenu, e.Composing())
		}
		assertIMEActive(t, tt, "after hardware typing + inline caret long-press")
		assertNoNativeEditMenu(t, tt, "after hardware typing + inline caret long-press")
		if _, ok := tt.Find("粘贴"); !ok {
			t.Fatal("expected 粘贴 visible after stale preedit + inline caret long-press")
		}
	})
}

func TestTouchPhase8AdjacentLineLongPressSelectsWord(t *testing.T) {
	md := "First paragraph with enough text to wrap onto a second line on narrow phone viewports easily."
	e, tt := newTouchTester(md, touchTestOpts{phone: true})
	tt.SetClipboard("clip")
	// Tap line 1 to place a visible caret (imeAllowed == true).
	p1 := docPointFor(t, e, tt, 10)
	tt.FingerDown(p1)
	tt.FingerUp(p1)
	tt.Frame()
	assertIMEActive(t, tt, "tap line 1")

	r1, _, ok := e.BoundsForRange(ui.TextInputRange{Start: e.Caret, End: e.Caret})
	if !ok {
		t.Fatal("missing caret bounds on line 1")
	}
	b, _ := tt.Find("文档")
	// Long-press line 2 directly beneath line 1's caret (same X, Y on next line).
	line2Pt := ui.Point{X: b.X + r1.X, Y: b.Y + r1.Y + r1.H + 8}
	tt.Advance(time.Second)
	tt.FingerDown(line2Pt)
	tt.Advance(600 * time.Millisecond)
	tt.FingerUp(line2Pt)
	tt.Frame()
	if e.Anchor == e.Caret || e.touch.caretMenu {
		t.Fatalf("expected long-press on line 2 directly beneath line 1 caret to select line 2 word, got sel=%d:%d caretMenu=%v", e.Anchor, e.Caret, e.touch.caretMenu)
	}
	assertNoIME(t, tt, "after selecting word on line 2")
}

func TestTouchPhase8ReLongPressOpenCaretMenuKeepsCaretMenu(t *testing.T) {
	for _, editMode := range []bool{false, true} {
		name := "browse-mode"
		if editMode {
			name = "edit-mode"
		}
		t.Run(name, func(t *testing.T) {
			e, tt := newTouchTester("Alpha beta gamma delta", touchTestOpts{phone: true})
			tt.SetClipboard("clip")
			var pt ui.Point
			if editMode {
				pt = docPointFor(t, e, tt, 7)
				tt.FingerDown(pt)
				tt.FingerUp(pt)
				tt.Frame()
				assertIMEActive(t, tt, "enter edit mode")
			} else {
				b, _ := tt.Find("文档")
				pt = ui.Point{X: b.X + e.padding + e.bodyWidth() - 12, Y: b.Y + e.indexedRow(0).y + 10}
			}

			// First long-press opens caretMenu.
			tt.Advance(time.Second)
			tt.FingerDown(pt)
			tt.Advance(600 * time.Millisecond)
			tt.FingerUp(pt)
			tt.Frame()
			if !e.touch.caretMenu || e.Anchor != e.Caret {
				t.Fatalf("first long-press did not open collapsed caretMenu: sel=%d:%d caretMenu=%v", e.Anchor, e.Caret, e.touch.caretMenu)
			}

			// Second long-press on the exact same caret must KEEP caretMenu (not switch to selectWord).
			tt.Advance(time.Second)
			tt.FingerDown(pt)
			tt.Advance(650 * time.Millisecond)
			tt.FingerUp(pt)
			tt.Frame()
			if !e.touch.caretMenu || e.Anchor != e.Caret {
				t.Fatalf("re-long-press on open caretMenu switched to selection: sel=%d:%d caretMenu=%v", e.Anchor, e.Caret, e.touch.caretMenu)
			}
			if _, ok := tt.Find("粘贴"); !ok {
				t.Fatal("expected 粘贴 still visible after re-long-press")
			}
		})
	}
}

func TestTouchPhase8ExternalMouseHandleAndCaretMenu(t *testing.T) {
	t.Run("pointer-pen-always-non-touch", func(t *testing.T) {
		e, _ := newTouchTester("Alpha beta", touchTestOpts{phone: true})
		if e.isTouchPointer(ui.PointerPen) {
			t.Fatal("expected ui.PointerPen to be treated as non-touch even when phone && !touchStrictPointerSource")
		}
		if !e.isTouchPointer(ui.PointerTouch) {
			t.Fatal("expected ui.PointerTouch to be treated as touch")
		}
	})

	t.Run("strict-android-external-mouse-handle-drag-and-caret-dismiss", func(t *testing.T) {
		e, tt := newTouchTester("Alpha beta gamma delta\n\nSecond paragraph here", touchTestOpts{phone: true})
		tt.SetClipboard("clip")

		// Select "beta" via touch long-press so 44x44 handle hit boxes are visible.
		wordPt := docPointFor(t, e, tt, 8)
		tt.FingerDown(wordPt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(wordPt)
		tt.Frame()
		if !e.touchHandlesVisible() || e.Anchor == e.Caret {
			t.Fatalf("expected touch handles visible with word selection, got visible=%v sel=%d:%d", e.touchHandlesVisible(), e.Anchor, e.Caret)
		}

		// Enable strict Android pointer-source mode (ui.PointerMouse is now treated as external mouse).
		prev := touchStrictPointerSource
		touchStrictPointerSource = true
		t.Cleanup(func() { touchStrictPointerSource = prev })

		// External mouse clicks and drags starting inside the end handle box (must forward to canvas, not strand dragging/mouseForward).
		b, _ := tt.Find("文档")
		_, _, _, endC, ok := e.touchHandleHitRects()
		if !ok {
			t.Fatal("expected handle hit rects")
		}
		handlePt := ui.Point{X: b.X + endC.X, Y: b.Y + endC.Y}
		dragTo := ui.Point{X: handlePt.X + 80, Y: handlePt.Y}
		tt.UsePointer(ui.PointerMouse, 0)
		tt.PressButton(handlePt, 0, 1)
		tt.Frame()
		if !e.touch.mouseForward {
			t.Fatal("expected external mouse press inside handle box to engage mouseForward")
		}
		tt.MoveTo(dragTo)
		tt.Frame()
		tt.ReleaseButton(dragTo, 0)
		tt.Frame()
		if e.touch.mouseForward || e.dragging {
			t.Fatalf("expected mouseForward and dragging cleared after release, got mouseForward=%v dragging=%v", e.touch.mouseForward, e.dragging)
		}
		assertIMEActive(t, tt, "external mouse click/drag enables editable IME")

		// Open caretMenu via touch long-press state, then external mouse click on body dismisses caretMenu immediately.
		e.SetSelection(e.Caret, e.Caret)
		e.openCaretMenu()
		tt.Frame()
		if !e.touch.caretMenu || !e.touch.caretCanPaste {
			t.Fatalf("expected caretMenu open before external mouse click, got menu=%v canPaste=%v", e.touch.caretMenu, e.touch.caretCanPaste)
		}

		tt.UsePointer(ui.PointerMouse, 0)
		bodyPt := docPointFor(t, e, tt, 2)
		tt.Advance(time.Second)
		tt.PressButton(bodyPt, 0, 1)
		tt.ReleaseButton(bodyPt, 0)
		tt.Frame()
		if e.touch.caretMenu || e.touch.caretCanPaste {
			t.Fatalf("external mouse click on body did not close caretMenu: menu=%v canPaste=%v", e.touch.caretMenu, e.touch.caretCanPaste)
		}
	})
}

func TestTouchPhase8BrowseDismissDoesNotLeakSuppressToCaretTeardrop(t *testing.T) {
	t.Run("browse-line-end-long-press-tap-dismiss-then-caret-teardrop", func(t *testing.T) {
		e, tt := newTouchTester("Short\n\nSecond line", touchTestOpts{phone: true})
		tt.SetClipboard("CLIP")
		if e.touch.imeAllowed {
			t.Fatal("expected initial browse mode with imeAllowed == false")
		}
		assertNoIME(t, tt, "initial browse mode")

		b, ok := tt.Find("文档")
		if !ok {
			t.Fatal("missing writing surface")
		}
		r0 := e.indexedRow(0)
		blankPt := ui.Point{X: b.X + e.padding + e.bodyWidth() - 12, Y: b.Y + r0.y + 10}

		// Long-press line-end blank space in browse mode opens caretMenu at end of "Short".
		tt.FingerDown(blankPt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(blankPt)
		tt.Frame()
		if e.Anchor != e.Caret || e.Caret <= 0 || !e.touch.caretMenu {
			t.Fatalf("expected collapsed caretMenu at line end (>0), got sel=%d:%d caretMenu=%v", e.Anchor, e.Caret, e.touch.caretMenu)
		}
		if _, ok := tt.Find("粘贴"); !ok {
			t.Fatal("expected 粘贴 visible after browse-mode line-end long-press")
		}

		// Tap the exact same blank space to dismiss caretMenu and summon IME.
		tt.Advance(time.Second)
		tt.FingerDown(blankPt)
		tt.FingerUp(blankPt)
		tt.Frame()
		if e.touch.caretMenu {
			t.Fatal("tapping same blank space should dismiss caretMenu")
		}
		assertIMEActive(t, tt, "tapping same blank space after browse-mode caretMenu")
		if e.touch.suppressNextCaretMenu {
			t.Fatal("suppressNextCaretMenu leaked after browse-mode line-end tap-dismiss")
		}

		// Immediately simulate Android native caret teardrop press/release via Command("paste", false).
		if (editorTextInput{e}).Command("paste", false) {
			t.Fatal("editorTextInput.Command(paste, false) must return false on phone")
		}
		tt.Frame()
		if !e.touch.caretMenu {
			t.Fatal("expected native caret teardrop to open caretMenu on the very first call")
		}
		if _, ok := tt.Find("粘贴"); !ok {
			t.Fatal("expected 粘贴 visible on the very first caret teardrop call")
		}
		assertIMEActive(t, tt, "caret teardrop keeps IME active")
		assertNoNativeEditMenu(t, tt, "caret teardrop suppresses native EditMenu")
	})

	t.Run("browse-offset-zero-long-press-tap-dismiss-no-bounce-then-caret-teardrop", func(t *testing.T) {
		e, tt := newTouchTester("", touchTestOpts{phone: true})
		tt.SetClipboard("CLIP")
		if e.touch.imeAllowed {
			t.Fatal("expected initial browse mode with imeAllowed == false")
		}
		assertNoIME(t, tt, "initial browse mode at offset 0")

		pt := docPointFor(t, e, tt, 0)
		tt.FingerDown(pt)
		tt.Advance(600 * time.Millisecond)
		tt.FingerUp(pt)
		tt.Frame()
		if e.Anchor != 0 || e.Caret != 0 || !e.touch.caretMenu {
			t.Fatalf("expected collapsed caretMenu at offset 0, got sel=%d:%d caretMenu=%v", e.Anchor, e.Caret, e.touch.caretMenu)
		}
		if _, ok := tt.Find("粘贴"); !ok {
			t.Fatal("expected 粘贴 visible after browse-mode offset-0 long-press")
		}

		// Tap offset 0 to dismiss: must NOT bounce back open via mygo's scheduled textTapped, and must auto-clear suppressNextCaretMenu.
		tt.Advance(time.Second)
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()
		if e.touch.caretMenu {
			t.Fatal("tap-dismiss at offset 0 bounced caretMenu back open")
		}
		assertIMEActive(t, tt, "tap-dismiss at offset 0 activates IME")
		if e.touch.suppressNextCaretMenu {
			t.Fatal("suppressNextCaretMenu leaked after browse-mode offset-0 tap-dismiss")
		}

		// Subsequent native caret teardrop opens caretMenu on the very first call.
		if (editorTextInput{e}).Command("paste", false) {
			t.Fatal("editorTextInput.Command(paste, false) must return false on phone")
		}
		tt.Frame()
		if !e.touch.caretMenu {
			t.Fatal("expected caret teardrop after offset-0 dismiss to open caretMenu on first call")
		}
		if _, ok := tt.Find("粘贴"); !ok {
			t.Fatal("expected 粘贴 visible on first caret teardrop call after offset-0 dismiss")
		}
	})
}

func TestTouchPhase8CaretTeardropDuringActiveComposition(t *testing.T) {
	e, tt := newTouchTester("Hello world", touchTestOpts{phone: true})
	tt.SetClipboard("CLIP")
	pt := docPointFor(t, e, tt, 5)
	tt.FingerDown(pt)
	tt.FingerUp(pt)
	tt.Frame()
	assertIMEActive(t, tt, "enter edit mode")
	e.SetSelection(5, 5)
	tt.Frame()

	tt.Compose("ni", 2)
	tt.Frame()
	if !e.Composing() {
		t.Fatal("expected e.Composing() == true during pinyin composition")
	}

	// Simulate Android native caret teardrop while composing.
	if (editorTextInput{e}).Command("paste", false) {
		t.Fatal("editorTextInput.Command(paste, false) must return false on phone")
	}
	tt.Frame()
	if e.Composing() {
		t.Fatal("expected active composition to be committed/unmarked on caret teardrop")
	}
	if got := e.Text(); got != "Helloni world" {
		t.Fatalf("expected committed preedit %q, got %q", "Helloni world", got)
	}
	if !e.touch.caretMenu || e.Anchor != e.Caret {
		t.Fatalf("expected collapsed caretMenu open after committing composition, got caretMenu=%v sel=%d:%d", e.touch.caretMenu, e.Anchor, e.Caret)
	}
	assertIMEActive(t, tt, "caret teardrop during composition keeps IME active")
	assertNoNativeEditMenu(t, tt, "caret teardrop during composition keeps native EditMenu empty")
	if _, ok := tt.Find("粘贴"); !ok {
		t.Fatal("expected 粘贴 visible after caret teardrop during active composition")
	}

	if err := tt.Click("粘贴"); err != nil {
		t.Fatalf("click 粘贴: %v", err)
	}
	tt.Frame()
	if got := e.Text(); got != "HelloniCLIP world" {
		t.Fatalf("expected clipboard inserted cleanly after committed preedit, got %q", got)
	}
	if e.touch.caretMenu || e.Composing() {
		t.Fatalf("expected caretMenu and composition cleared after paste, got caretMenu=%v composing=%v", e.touch.caretMenu, e.Composing())
	}
}

func TestTouchPhase8SetComposingRegionPreservesCaretMenuAndPaste(t *testing.T) {
	cases := []struct {
		name  string
		caret int
		want  string
	}{
		{name: "end-of-word", caret: 5, want: "HelloCLIP world"},
		{name: "mid-word", caret: 3, want: "HelCLIPlo world"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, tt := newTouchTester("Hello world", touchTestOpts{phone: true})
			tt.SetClipboard("CLIP")
			pt := docPointFor(t, e, tt, tc.caret)
			tt.FingerDown(pt)
			tt.FingerUp(pt)
			tt.Frame()
			assertIMEActive(t, tt, "enter edit mode")
			e.SetSelection(tc.caret, tc.caret)
			tt.Frame()

			if (editorTextInput{e}).Command("paste", false) {
				t.Fatal("editorTextInput.Command(paste, false) must return false on phone")
			}
			tt.Frame()
			if !e.touch.caretMenu || !e.phoneSelectionBarVisible() {
				t.Fatalf("expected caretMenu open before setComposingRegion, got caretMenu=%v barVisible=%v", e.touch.caretMenu, e.phoneSelectionBarVisible())
			}

			// Simulate Android IME setComposingRegion(0, 5) re-marking existing "Hello" without mutating text or moving caret.
			e.SetMarkedText(&ui.TextInputRange{Start: 0, End: 5}, "Hello", ui.TextInputRange{Start: tc.caret, End: tc.caret})
			tt.Frame()
			if !e.Composing() {
				t.Fatal("expected Composing() == true after setComposingRegion")
			}
			if e.Anchor != tc.caret || e.Caret != tc.caret {
				t.Fatalf("setComposingRegion shifted caret: want %d, got %d:%d", tc.caret, e.Anchor, e.Caret)
			}
			if !e.touch.caretMenu || !e.phoneSelectionBarVisible() {
				t.Fatalf("setComposingRegion must preserve caretMenu and phoneSelectionBar: caretMenu=%v barVisible=%v", e.touch.caretMenu, e.phoneSelectionBarVisible())
			}
			if _, ok := tt.Find("粘贴"); !ok {
				t.Fatal("expected 粘贴 still visible after setComposingRegion")
			}

			// Clicking 粘贴 must insert clipboard at caret without overwriting/deleting "Hello".
			if err := tt.Click("粘贴"); err != nil {
				t.Fatalf("click 粘贴: %v", err)
			}
			tt.Frame()
			if got := e.Text(); got != tc.want {
				t.Fatalf("paste with active setComposingRegion: want %q, got %q", tc.want, got)
			}
			wantCaret := tc.caret + len("CLIP")
			if e.Anchor != wantCaret || e.Caret != wantCaret {
				t.Fatalf("unexpected caret after paste: want %d, got %d:%d", wantCaret, e.Anchor, e.Caret)
			}
			if e.Composing() || e.touch.caretMenu {
				t.Fatalf("expected composition and caretMenu cleared after paste, got composing=%v caretMenu=%v", e.Composing(), e.touch.caretMenu)
			}
		})
	}

	t.Run("select-all-with-set-composing-region", func(t *testing.T) {
		e, tt := newTouchTester("Hello world", touchTestOpts{phone: true})
		tt.SetClipboard("CLIP")
		pt := docPointFor(t, e, tt, 3)
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()
		e.SetSelection(3, 3)
		tt.Frame()
		(editorTextInput{e}).Command("paste", false)
		tt.Frame()

		e.SetMarkedText(&ui.TextInputRange{Start: 0, End: 5}, "Hello", ui.TextInputRange{Start: 3, End: 3})
		tt.Frame()
		if _, ok := tt.Find("全选"); !ok {
			t.Fatal("expected 全选 visible after setComposingRegion")
		}
		if err := tt.Click("全选"); err != nil {
			t.Fatalf("click 全选: %v", err)
		}
		tt.Frame()
		if e.Composing() || e.touch.caretMenu {
			t.Fatalf("expected composition and caretMenu cleared after selectAll, got composing=%v caretMenu=%v", e.Composing(), e.touch.caretMenu)
		}
		if got := e.Text(); got != "Hello world" {
			t.Fatalf("selectAll modified text: got %q", got)
		}
		if sel := e.Selection().Range; sel.Start != 0 || sel.End != len("Hello world") {
			t.Fatalf("expected full selection 0:%d, got %+v", len("Hello world"), sel)
		}
		if !e.phoneSelectionBarVisible() {
			t.Fatal("expected phoneSelectionBarVisible() == true after selectAll")
		}
		if _, ok := tt.Find("复制"); !ok {
			t.Fatal("expected 复制 visible in phoneSelectionBar after selectAll")
		}
	})

	t.Run("cancel-untouched-mark-preserves-moved-selection", func(t *testing.T) {
		for _, mode := range []string{"cancel-ime", "set-readonly"} {
			t.Run(mode, func(t *testing.T) {
				e, tt := newTouchTester("Hello world", touchTestOpts{phone: true})
				tt.SetClipboard("CLIP")
				pt := docPointFor(t, e, tt, 3)
				tt.FingerDown(pt)
				tt.FingerUp(pt)
				tt.Frame()
				e.SetSelection(3, 3)
				tt.Frame()
				(editorTextInput{e}).Command("paste", false)
				tt.Frame()

				e.SetMarkedText(&ui.TextInputRange{Start: 0, End: 5}, "Hello", ui.TextInputRange{Start: 3, End: 3})
				tt.Frame()
				if !e.Composing() || !e.markUntouched {
					t.Fatalf("expected untouched composing mark, got composing=%v untouched=%v", e.Composing(), e.markUntouched)
				}

				// Move selection elsewhere before canceling composition.
				e.SetTextSelection(ui.TextInputRange{Start: 8, End: 8})
				if e.Anchor != 8 || e.Caret != 8 {
					t.Fatalf("expected selection moved to 8:8, got %d:%d", e.Anchor, e.Caret)
				}

				if mode == "cancel-ime" {
					e.SetMarkedText(nil, "", ui.TextInputRange{})
				} else {
					e.SetReadOnly(true)
				}
				tt.Frame()
				if e.Composing() || e.markUntouched {
					t.Fatalf("expected composition cleared, got composing=%v untouched=%v", e.Composing(), e.markUntouched)
				}
				if e.Anchor != 8 || e.Caret != 8 {
					t.Fatalf("canceling untouched mark yanked caret: want 8:8, got %d:%d", e.Anchor, e.Caret)
				}
				if got := e.Text(); got != "Hello world" {
					t.Fatalf("canceling untouched mark altered text: got %q", got)
				}
			})
		}
	})

	t.Run("cross-leaf-transition-from-untouched-mark-restores-cleanly", func(t *testing.T) {
		startCrossLeafPreedit := func(t *testing.T) (*Editor, *ui.Tester) {
			t.Helper()
			e, tt := newTouchTester("Hello\n\nWorld", touchTestOpts{phone: true})
			tt.SetClipboard("CLIP")
			if got := e.slice(6, 11); got != "World" {
				t.Fatalf("expected leaf 1 at [6:11] to be %q, got %q", "World", got)
			}
			pt := docPointFor(t, e, tt, 5)
			tt.FingerDown(pt)
			tt.FingerUp(pt)
			tt.Frame()
			e.SetSelection(5, 5)
			tt.Frame()
			(editorTextInput{e}).Command("paste", false)
			tt.Frame()

			// Re-mark leaf 0 ("Hello"), then transition directly to a real preedit on leaf 1 ("World" -> "Wxrld").
			e.SetMarkedText(&ui.TextInputRange{Start: 0, End: 5}, "Hello", ui.TextInputRange{Start: 5, End: 5})
			tt.Frame()
			if !e.Composing() || !e.markUntouched {
				t.Fatalf("expected untouched composing mark on leaf 0, got composing=%v untouched=%v", e.Composing(), e.markUntouched)
			}
			e.SetMarkedText(&ui.TextInputRange{Start: 6, End: 11}, "Wxrld", ui.TextInputRange{Start: 5, End: 5})
			tt.Frame()
			if !e.Composing() || e.markUntouched || e.touch.caretMenu {
				t.Fatalf("expected real preedit on leaf 1 dismissing caretMenu, got composing=%v untouched=%v caretMenu=%v", e.Composing(), e.markUntouched, e.touch.caretMenu)
			}
			if got := e.slice(6, 11); got != "Wxrld" {
				t.Fatalf("expected live preedit on leaf 1 to be %q, got %q", "Wxrld", got)
			}
			committed := e.Committed()
			if len(committed.Blocks) < 2 || committed.Blocks[0].Text() != "Hello" || committed.Blocks[1].Text() != "World" {
				t.Fatalf("Committed() must stay %q / %q during leaf-1 preedit, got blocks=%d", "Hello", "World", len(committed.Blocks))
			}
			return e, tt
		}

		// 1. Cancel IME composition restores leaf 1 cleanly to "World".
		e, tt := startCrossLeafPreedit(t)
		e.SetMarkedText(nil, "", ui.TextInputRange{})
		tt.Frame()
		if e.Composing() {
			t.Fatal("expected composition canceled")
		}
		if e.slice(0, 5) != "Hello" || e.slice(6, 11) != "World" {
			t.Fatalf("cancelComposition corrupted leaves: leaf0=%q leaf1=%q", e.slice(0, 5), e.slice(6, 11))
		}

		// 2. Undo during cross-leaf preedit cancels and restores leaf 1 cleanly to "World".
		e, tt = startCrossLeafPreedit(t)
		e.Undo()
		tt.Frame()
		if e.Composing() {
			t.Fatal("expected Undo during preedit to cancel composition")
		}
		if e.slice(0, 5) != "Hello" || e.slice(6, 11) != "World" {
			t.Fatalf("Undo during preedit corrupted leaves: leaf0=%q leaf1=%q", e.slice(0, 5), e.slice(6, 11))
		}

		// 3. Commit cross-leaf preedit then Undo restores leaf 1 cleanly to "World".
		e, tt = startCrossLeafPreedit(t)
		e.UnmarkText()
		tt.Frame()
		if e.Composing() || e.slice(6, 11) != "Wxrld" {
			t.Fatalf("expected committed leaf 1 %q, got composing=%v leaf1=%q", "Wxrld", e.Composing(), e.slice(6, 11))
		}
		e.Undo()
		tt.Frame()
		if e.slice(0, 5) != "Hello" || e.slice(6, 11) != "World" {
			t.Fatalf("Undo after cross-leaf commit corrupted leaves: leaf0=%q leaf1=%q", e.slice(0, 5), e.slice(6, 11))
		}
	})

	t.Run("undo-with-untouched-set-composing-region", func(t *testing.T) {
		// 1. Unedited doc + untouched setComposingRegion must NOT falsely report Undo enabled.
		e, tt := newTouchTester("Hello world", touchTestOpts{phone: true})
		pt := docPointFor(t, e, tt, 5)
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Frame()
		e.SetSelection(5, 5)
		tt.Frame()
		e.SetMarkedText(&ui.TextInputRange{Start: 0, End: 5}, "Hello", ui.TextInputRange{Start: 5, End: 5})
		tt.Frame()
		if !e.Composing() || !e.markUntouched {
			t.Fatalf("expected untouched composing mark, got composing=%v untouched=%v", e.Composing(), e.markUntouched)
		}
		if e.Command("undo", false) {
			t.Fatal("Command(\"undo\", false) must return false on unedited doc with untouched setComposingRegion")
		}

		// 2. Edited doc + untouched setComposingRegion reports Undo enabled and actually undoes the prior edit via Undo(), Command("undo", true), and Cmd+Z.
		for _, trigger := range []string{"editor-undo", "command-undo", "cmd-z"} {
			t.Run(trigger, func(t *testing.T) {
				e, tt := newTouchTester("Hello world", touchTestOpts{phone: true})
				tt.SetClipboard("CLIP")
				pt := docPointFor(t, e, tt, 5)
				tt.FingerDown(pt)
				tt.FingerUp(pt)
				tt.Frame()
				e.SetSelection(5, 5)
				e.ReplaceText(nil, "!")
				tt.Frame()
				if got := e.Text(); got != "Hello! world" {
					t.Fatalf("expected edited text %q, got %q", "Hello! world", got)
				}
				(editorTextInput{e}).Command("paste", false)
				tt.Frame()
				e.SetMarkedText(&ui.TextInputRange{Start: 0, End: 6}, "Hello!", ui.TextInputRange{Start: 6, End: 6})
				tt.Frame()
				if !e.Composing() || !e.markUntouched || !e.touch.caretMenu {
					t.Fatalf("expected untouched composing mark + caretMenu, got composing=%v untouched=%v caretMenu=%v", e.Composing(), e.markUntouched, e.touch.caretMenu)
				}
				if !e.Command("undo", false) {
					t.Fatal("Command(\"undo\", false) must return true on edited doc with untouched setComposingRegion")
				}

				switch trigger {
				case "editor-undo":
					e.Undo()
				case "command-undo":
					if !e.Command("undo", true) {
						t.Fatal("Command(\"undo\", true) returned false")
					}
				case "cmd-z":
					tt.Key(ui.Cmd, ui.KeyZ)
				}
				tt.Frame()
				if e.Composing() || e.markUntouched || e.touch.caretMenu {
					t.Fatalf("expected undo to clear untouched mark and caretMenu, got composing=%v untouched=%v caretMenu=%v", e.Composing(), e.markUntouched, e.touch.caretMenu)
				}
				if got := e.Text(); got != "Hello world" {
					t.Fatalf("%s swallowed Undo on untouched mark: want %q, got %q", trigger, "Hello world", got)
				}
			})
		}
	})

	t.Run("real-set-marked-text-edits-dismiss-caret-menu", func(t *testing.T) {
		openCaretAt := func(t *testing.T, caret int) (*Editor, *ui.Tester) {
			t.Helper()
			e, tt := newTouchTester("Hello world", touchTestOpts{phone: true})
			tt.SetClipboard("CLIP")
			pt := docPointFor(t, e, tt, caret)
			tt.FingerDown(pt)
			tt.FingerUp(pt)
			tt.Frame()
			e.SetSelection(caret, caret)
			tt.Frame()
			(editorTextInput{e}).Command("paste", false)
			tt.Frame()
			if !e.touch.caretMenu {
				t.Fatal("expected caretMenu open")
			}
			return e, tt
		}

		// 1. Replacing range [0, 5) with different text "Helx" dismisses caretMenu.
		e, tt := openCaretAt(t, 5)
		e.SetMarkedText(&ui.TextInputRange{Start: 0, End: 5}, "Helx", ui.TextInputRange{Start: 4, End: 4})
		tt.Frame()
		if e.touch.caretMenu || e.phoneSelectionBarVisible() {
			t.Fatalf("mutating SetMarkedText(0:5, \"Helx\") must dismiss caretMenu: menu=%v bar=%v", e.touch.caretMenu, e.phoneSelectionBarVisible())
		}

		// 2. Re-marking [0, 5) first (preserved), then mutating [0, 5) to "Helx" dismisses caretMenu.
		e, tt = openCaretAt(t, 5)
		e.SetMarkedText(&ui.TextInputRange{Start: 0, End: 5}, "Hello", ui.TextInputRange{Start: 5, End: 5})
		tt.Frame()
		if !e.touch.caretMenu {
			t.Fatal("expected setComposingRegion to keep caretMenu open before mutation")
		}
		e.SetMarkedText(&ui.TextInputRange{Start: 0, End: 5}, "Helx", ui.TextInputRange{Start: 4, End: 4})
		tt.Frame()
		if e.touch.caretMenu || e.phoneSelectionBarVisible() {
			t.Fatalf("real edit after setComposingRegion must dismiss caretMenu: menu=%v bar=%v", e.touch.caretMenu, e.phoneSelectionBarVisible())
		}

		// 3. Collapsed range insertion ("a") dismisses caretMenu.
		e, tt = openCaretAt(t, 5)
		collapsed := ui.TextInputRange{Start: 5, End: 5}
		e.SetMarkedText(&collapsed, "a", ui.TextInputRange{Start: 1, End: 1})
		tt.Frame()
		if e.touch.caretMenu || e.phoneSelectionBarVisible() {
			t.Fatalf("collapsed SetMarkedText(\"a\") must dismiss caretMenu: menu=%v bar=%v", e.touch.caretMenu, e.phoneSelectionBarVisible())
		}

		// 4. Nil range preedit ("ni") dismisses caretMenu.
		e, tt = openCaretAt(t, 5)
		e.SetMarkedText(nil, "ni", ui.TextInputRange{Start: 2, End: 2})
		tt.Frame()
		if e.touch.caretMenu || e.phoneSelectionBarVisible() {
			t.Fatalf("nil-range SetMarkedText(\"ni\") must dismiss caretMenu: menu=%v bar=%v", e.touch.caretMenu, e.phoneSelectionBarVisible())
		}
	})
}

func TestTouchHandleKeepsWholeGraphemeWhenCrossingAnchor(t *testing.T) {
	for _, tc := range []struct {
		word, want string
		dragStart  bool
	}{
		{"😀abc", "😀", false},
		{"e\u0301abc", "e\u0301", false},
		{"abc👍🏽", "👍🏽", true},
		{"abce\u0301", "e\u0301", true},
		{"中文词", "中", false},
	} {
		t.Run(tc.word, func(t *testing.T) {
			e, tt := newTouchTester("test "+tc.word+" next", touchTestOpts{phone: true})
			pt := docPointFor(t, e, tt, 7)
			tt.FingerDown(pt)
			tt.Advance(600 * time.Millisecond)
			tt.FingerUp(pt)
			tt.Advance(400 * time.Millisecond)

			before := e.Selection().Range
			if got := e.slice(before.Start, before.End); got != tc.word {
				t.Fatalf("long press selected %q, want %q", got, tc.word)
			}
			b, found := tt.Find("文档")
			_, _, start, end, ok := e.touchHandleHitRects()
			if !found || !ok {
				t.Fatal("missing selection handles")
			}
			from, to, offset := end, start, before.End
			if tc.dragStart {
				from, to, offset = start, end, before.Start
			}
			back, _, ok := e.BoundsForRange(ui.TextInputRange{Start: offset, End: offset})
			if !ok {
				t.Fatal("missing original caret bounds")
			}
			tt.FingerDown(ui.Point{X: b.X + from.X, Y: b.Y + from.Y})
			tt.FingerMove(ui.Point{X: b.X + to.X, Y: b.Y + to.Y})
			tt.Advance(16 * time.Millisecond)
			minimum := e.Selection().Range
			if got := e.slice(minimum.Start, minimum.End); got != tc.want {
				t.Errorf("smallest selection is %q, want %q", got, tc.want)
			}

			// The same finger must still own the handle after crossing the anchor.
			release := ui.Point{X: b.X + back.X, Y: b.Y + from.Y}
			tt.FingerMove(release)
			tt.FingerUp(release)
			tt.Frame()
			if got := e.Selection().Range; got != before {
				t.Errorf("dragging back selected %v, want %v", got, before)
			}
			if _, ok := tt.Find("复制"); !ok {
				t.Error("missing Copy action after releasing the handle")
			}
		})
	}
}

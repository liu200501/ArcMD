package app

import (
	"math"

	"github.com/Ciao1019/ArcMD/internal/editor"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A source line can have several wrapped rows, or no rich counterpart
// (blank lines and Markdown delimiters). Keep its exact place for a return
// trip while the rich view has not navigated or changed the document.
type sourceReturnPosition struct {
	line, caret int
	offset      float32
	richOffset  float32
	anchor      editor.SourceAnchor
	version     uint64
}

func (d *document) sourcePositionAt(y float32) *sourceReturnPosition {
	l := d.sourceLines
	if l.Count() == 0 || d.previewScrollCenterPending {
		return nil
	}
	i := l.At(y)
	return &sourceReturnPosition{line: i, offset: y - l.Top(i), caret: d.sourceCaret}
}

func (pos *sourceReturnPosition) sameViewport(other *sourceReturnPosition) bool {
	return other != nil && pos.line == other.line && abs32Doc(pos.offset-other.offset) < 1
}

func (pos *sourceReturnPosition) matchesRich(d *document, anchor editor.SourceAnchor) bool {
	if pos.version != d.ed.Version() || pos.anchor != anchor {
		return false
	}
	// The virtual rich layout may shift both content and scroll by the
	// same amount as it measures blocks above the visible one.
	y, ok := d.ed.AnchorContentY(anchor)
	return ok && abs32Doc(y-d.ed.Scroll.Y()-pos.richOffset) < 1
}

// The preview editor is recreated on every split. Its imported block IDs
// and estimated heights change, but block order in unchanged Markdown does not.
type sourcePreviewPosition struct {
	block   int
	offset  float32
	version uint64
}

func (d *document) capturePreviewPosition() *sourcePreviewPosition {
	ed := d.sourcePreviewEd
	if d.sourcePreviewText != d.preview || ed.Scroll.Y() <= 0 {
		return nil
	}
	id := ed.SourceAnchor().BlockID
	top, _, ok := ed.BlockBand(id)
	if !ok {
		return nil
	}
	for i, b := range ed.Doc.Blocks {
		if b.ID == id {
			return &sourcePreviewPosition{block: i, offset: ed.Scroll.Y() - top, version: d.sourceVersion}
		}
	}
	return nil
}

// keepPreviewPosition leaves the page beside the source at pos, which it had with
// the blocks was, before another program changed the text.
func (d *document) keepPreviewPosition(pos *sourcePreviewPosition, was []string) {
	if pos == nil {
		return
	}
	i := followLines(was, pageTexts(d.sourcePreviewEd), []int{pos.block})[0]
	if i < 0 {
		i = ^i
	}
	d.splitReturn = &sourcePreviewPosition{block: i, offset: pos.offset, version: d.sourceVersion}
	if blocks := d.sourcePreviewEd.Doc.Blocks; i < len(blocks) {
		d.sourcePreviewEd.KeepBlockAt(blocks[i].ID, pos.offset)
	}
}

func pageTexts(ed *editor.Editor) []string {
	out := make([]string, len(ed.Doc.Blocks))
	for i, b := range ed.Doc.Blocks {
		out[i] = b.Text()
	}
	return out
}

func (d *document) restorePreviewPosition() bool {
	pos, ed := d.splitReturn, d.sourcePreviewEd
	if pos == nil || ed == nil || pos.version != d.sourceVersion || pos.block >= len(ed.Doc.Blocks) {
		return false
	}
	top, _, ok := ed.BlockBand(ed.Doc.Blocks[pos.block].ID)
	if ok {
		ed.SetScrollYImmediate(top + pos.offset)
	}
	return ok
}

// TextArea estimates every unmeasured line from the average of the measured
// ones. Measure just the destination viewport before converting the anchor
// to pixels, or wrapping a single new row can shift a deep target by pages.
func (d *document) sourceLineScrollY(line int, offset float32) float32 {
	l := d.sourceLines
	var buf [8]int
	measure := func(i int) float32 {
		l.AppendRows(buf[:0], i)
		return l.Top(i+1) - l.Top(i)
	}
	for i, left := line-1, sourcePadTop-offset; i >= 0 && left > 0; i-- {
		left -= measure(i)
	}
	for i, left := line, d.sourceViewportH+offset; i < l.Count() && left >= 0; i++ {
		left -= measure(i)
	}
	return max(0, l.Top(line)+offset)
}

// sourceRowScrollY returns the scroll that shows the row of a caret, at a line
// and a column as lineColAtRune counts them, y below the top of the view.
func (a *App) sourceRowScrollY(d *document, line, column int, y float32) float32 {
	l := d.sourceLines
	i := max(0, min(line-1, l.Count()-1))
	row, _ := sourceCaretRow(l, line, column)
	at := d.sourceLineScrollY(i, row-l.Top(i)+sourcePadTop-y)
	if limit := a.sourceMaxScrollY(d); at > limit {
		return d.sourceLineScrollY(l.Count(), limit-l.Height())
	}
	return at
}

// Anchor a seek before wrapping changes the estimated height. At the end,
// measure backwards from the final line so a single jump reaches the bottom.
func (d *document) measuredSourceY(y float32) float32 {
	l := d.sourceLines
	if y <= 0 || l.Count() == 0 {
		return y
	}
	if limit := d.previewScroll.MaxY(); limit > 0 && y >= limit {
		return d.sourceLineScrollY(l.Count(), limit-l.Height())
	}
	line := l.At(y)
	return d.sourceLineScrollY(line, y-l.Top(line))
}

// The TextArea owns scrolling. Keep the last requested or painted position
// while the field is unmounted, without retaining its input session.
type sourceScrollPosition struct {
	y    float32
	view *sourceTextViewport
}

func (p *sourceScrollPosition) Y() float32 { return p.y }

func (p *sourceScrollPosition) MaxY() float32 {
	if p.view == nil {
		return 0
	}
	return p.view.metrics.Peek().maxY
}

func (p *sourceScrollPosition) SetY(y float32) {
	if p.view != nil {
		p.view.wheel.Stop()
	}
	p.scrollTo(y)
}

func (p *sourceScrollPosition) scrollTo(y float32) {
	p.y = max(0, y)
	if v := p.view; v != nil {
		v.field.ScrollTo(0, p.y)
		v.gutter.Repaint()
		if v.goesTo != nil {
			v.goesTo(p.y)
		}
	}
}

// Split synchronization follows the actual position after layout, including
// scrollbar drags, caret reveals and adjustments for wrapped lines.
type sourceScrollMetrics struct {
	y, maxY float32
}

type sourceTextViewport struct {
	field   *ui.TextAreaElement
	gutter  ui.Element
	track   ui.Element
	wheel   *ui.FrameLoop
	metrics *ui.Signal[sourceScrollMetrics]
	// goesTo is told where the next frame scrolls, before it draws.
	goesTo func(y float32)
}

// TextArea applies discrete mouse notches in a single frame. Glide them
// like the rich editor, leaving precise input and reduced motion immediate.
func (v *sourceTextViewport) bindWheel(d *document) {
	var target, remaining float32
	seek := func(y float32) {
		// Measuring newly visible wrapped lines can shift the estimated
		// height above the viewport by pages. Move the wheel target by the
		// same amount so the next frame continues from the visible line.
		measured := d.measuredSourceY(y)
		target += measured - y
		d.previewScroll.scrollTo(measured)
	}
	loop := ui.OnFrame(func(f ui.Frame) bool {
		if d.sourceScrollLeader != sourceScrollCode {
			return false
		}
		if limit := d.previewScroll.MaxY(); target > limit {
			target = limit
			remaining = target - d.previewScroll.Y()
		}
		// Decay the distance with the rich editor's 45 ms time constant.
		// At deep float32 offsets, adding a small step to Y can round back
		// to Y forever. The remaining distance still shrinks on every tick.
		remaining *= float32(math.Exp(-f.Delta.Seconds() / .045))
		if abs32Doc(remaining) < .5 || ui.Current().Preferences().ReduceMotion {
			seek(target)
			return false
		}
		seek(target - remaining)
		return true
	})
	loop.Stop()
	onScroll := func(ev ui.ScrollEvent) bool {
		if ev.DY == 0 {
			return false
		}
		y := d.previewScroll.Y()
		base := y
		immediate := ev.Precise || ui.Current().Preferences().ReduceMotion
		// Accumulate notches in the same direction, reverse from the visible row.
		if !immediate && loop.Running() && (target-y)*ev.DY > 0 {
			base = target
		}
		target = min(max(0, base+ev.DY), d.previewScroll.MaxY())
		if target == y {
			loop.Stop()
			return false
		}
		d.sourceScrollLeader = sourceScrollCode
		d.splitReturn = nil
		if immediate {
			loop.Stop()
			seek(target)
		} else {
			remaining = target - y
			loop.Start()
		}
		return true
	}
	v.field.OnScroll(onScroll)
	v.gutter.OnScroll(onScroll)
	v.track.OnScroll(onScroll)
	v.wheel = loop
}

// Use the preview's scale in split mode. Matching blocks can be at different
// fractions of the two documents because their lines wrap differently.
func (d *document) sourceScrollbar(box ui.Rect, theme *ui.Theme) (ui.Scrollbar, bool) {
	y, limit := d.previewScroll.Y(), d.previewScroll.MaxY()
	shared := d.sourceSplit && d.sourcePreviewEd != nil && limit > 0 && d.sourcePreviewEd.Scroll.MaxY() > 0
	if shared {
		y, limit = d.sourcePreviewEd.Scroll.Y(), d.sourcePreviewEd.Scroll.MaxY()
	}
	return ui.Scrollbar{Box: box, View: box.H, Content: box.H + limit, Offset: y, Style: ui.ScrollbarStyle{}.Resolve(theme)}, shared
}

func (a *App) bindSourceScrollbar(d *document, v *sourceTextViewport) {
	track := v.track
	ui.Effect(func() {
		a.watchModel()
		v.metrics.Get()
		if d.sourceSplit && d.sourcePreviewEd != nil {
			d.sourcePreviewEd.Scroll.Track().Y()
		}
		track.Repaint()
	})
	var grab float32
	var dragging bool
	track.Draw(func(p *ui.Painter, box ui.Rect) {
		bar, _ := d.sourceScrollbar(box, p.Theme())
		p.Scrollbar(bar, ui.ScrollbarState{Hovered: p.Hovered(), Dragging: dragging})
	})
	track.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerRelease || ev.Kind == ui.PointerCancel {
			dragging = false
			track.Repaint()
			return
		}
		if ev.Button != 0 || (ev.Kind != ui.PointerPress && !dragging) {
			return
		}
		bar, shared := d.sourceScrollbar(ui.Rect{H: track.LayoutBounds().H}, ui.Current().Theme())
		if !bar.Scrolls() {
			return
		}
		if ev.Kind == ui.PointerPress {
			v.wheel.Stop()
			d.splitReturn = nil
			dragging = true
			track.Repaint()
			start, length := bar.Thumb()
			grab = ev.Y - start
			if grab >= 0 && grab <= length {
				return
			}
			grab = length / 2
		}
		y := bar.OffsetAt(ev.Y - grab)
		if shared {
			d.beginPreviewScroll()
			d.sourcePreviewEd.SetScrollYImmediate(y)
		} else {
			d.sourceScrollLeader = sourceScrollCode
			d.previewScroll.SetY(d.measuredSourceY(y))
		}
	})
}

func (a *App) bindSourceTextViewport(d *document, field *ui.TextAreaElement, gutter ui.Element, size ui.Reader[ui.Size], metrics *ui.Signal[sourceScrollMetrics]) *ui.FrameLoop {
	windowSize, last := ui.Current().Size(), d.sourceViewportH
	height := func() float32 {
		if h := size.Get().Height; h > 0 {
			return h
		}
		if last > 0 {
			return last
		}
		return windowSize.Get().Height
	}
	field.Style(
		s.NoShrink(true), s.MinWidth(0),
		// With Height alone it would not know its width until it paints, and
		// could not measure its lines before.
		s.MinHeight(height), s.MaxHeight(height),
		s.Padding(sourcePadTop, sourcePadRight, sourcePadBottom, sourcePadLeft),
		s.PaddingBottom(func() float32 { a.watchModel(); return a.sourcePadBottomFor(d) }),
		// TextArea draws its own thumb inside the text padding, leaving
		// the page bottom margin below the thumb even at the end.
		s.ClipInset(s.Inset{Right: 10}),
	)
	p := &d.previewScroll
	view := &sourceTextViewport{field: field, gutter: gutter, metrics: metrics}
	view.track = ui.Box().Key("source-scrollbar").KeepFocus().Style(
		s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Right(0), s.Width(sourceScrollbarHitW))
	a.bindSourceScrollbar(d, view)
	view.bindWheel(d)
	p.view = view
	ui.OnCleanup(func() {
		if p.view == view {
			p.view = nil
		}
	})
	return view.wheel
}

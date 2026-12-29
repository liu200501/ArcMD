package editor

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"weak"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/tex"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/Ciao1019/ArcMD/internal/uiscroll"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The outline lists the page title and the headings beside the page (left by
// default, or right when Options.OutlineRight is set), as Feishu's documents
// do. Collapsed, a button at the page's top corner opens it; open, it takes
// room beside the page, which slides over to make it, and its chevron button
// collapses it again. The reader's choice is the host's to keep
// (Options.Outline / SetOutline / SetOutlineWidth). A pane too narrow to give
// up the room opens the outline over the page instead, until a press elsewhere.

const (
	// outlineWidth is the default room the open outline takes; drag resize
	// clamps within [outlineMinWidth, outlineMaxWidth].
	outlineWidth    = 248
	outlineMinWidth = 160
	outlineMaxWidth = 400
	// outlineMinPage is the narrowest page the outline makes room beside;
	// narrower panes float it over the page. Once floated, widening waits
	// until outlineMinPage+width+2 so the outline coming back never makes the
	// page narrower than before it folded.
	outlineMinPage = 600
	// outlineRow is the standard height of an entry.
	outlineRow = 28
	// outlineAll is how many headings the outline builds every row for;
	// a longer one builds those in view and outlineSpare on either side.
	outlineAll   = 36
	outlineSpare = 12
	// outlineIndent is the standard step-in per heading level.
	outlineIndent = 12
	// outlineToggle is the width of a heading row's fold toggle; rows
	// without subheadings leave the same room empty so their text lines up.
	outlineToggle = 20
	// outlineFoldSlide is how long rows below a folded heading glide to
	// close (or open) the gap, and newly shown rows drop in over.
	outlineFoldSlide = 220 * time.Millisecond
	// outlineSlide is how long the page takes to slide over.
	outlineSlide = 220 * time.Millisecond
	// jumpDuration is how long a click on an entry scrolls for.
	jumpDuration = 320 * time.Millisecond
)

type outlineMetrics struct {
	row      float32
	fontSize float32
	indent   float32
	radius   float32
	barInset float32
}

func outlineMetricsFor(density string) outlineMetrics {
	switch density {
	case "compact":
		return outlineMetrics{row: 24, fontSize: 13, indent: 8, radius: 5, barInset: 4.5}
	case "comfortable":
		return outlineMetrics{row: 34, fontSize: 14.5, indent: 14, radius: 7, barInset: 7}
	default:
		return outlineMetrics{row: outlineRow, fontSize: 14, indent: outlineIndent, radius: 6, barInset: 6}
	}
}

func (e *Editor) outlineMetrics() outlineMetrics {
	if e.outlineState.metrics.row <= 0 {
		return outlineMetricsFor("")
	}
	return e.outlineState.metrics
}

func clampOutlineWidth(w float32) float32 {
	if math.IsNaN(float64(w)) || math.IsInf(float64(w), 0) || w <= 0 {
		return outlineWidth
	}
	d := float32(math.Round(float64(w)))
	return min(outlineMaxWidth, max(outlineMinWidth, d))
}

type outlineMode int

const (
	outlineOff      outlineMode = iota // no outline: no headings, or no host
	outlineBeside                      // the outline takes room beside the page
	outlineFloating                    // too narrow: it floats over the page
)

type outlineState struct {
	open       bool // the host's choice, for outlineBeside
	set        func(bool)
	setWidth   func(float32)
	right      bool
	width      float32
	room       float32
	metrics    outlineMetrics
	resizing   bool
	dragWidth  float32
	dragOrigin float32
	dragDist   float32
	mode       outlineMode
	floating   bool    // the floating outline is showing
	target     float32 // the room the outline is to take
	slide      outlineSlideState
	toggled    bool // the reader opened or collapsed it since the last frame
	// buttonTop is where both the collapse and the ≡ buttons sit, so collapsing
	// and opening keep the pointer on the button.
	buttonTop float32
	scrollMax float32
	jump      outlineJump
	// list is where the entries are scrolled; dragging is the heading
	// being dragged, whose row is built while it is out of view so that
	// the drag goes on (outlineRows).
	list scrollPosition

	dragging string

	// collapsed hides a heading's subheadings, by heading ID. It is view
	// state only and is never written into the document.
	collapsed map[string]bool
	// chevrons is a toggled heading's chevron angle, kept here as a
	// persistent animated value so the turn runs on the rows' curve from
	// the toggle frame instead of snapping with the remounted icon.
	chevrons map[string]*ui.Animated

	// foldEnter holds the subheading rows a fold opening just revealed, so
	// they drop in as they mount; the rows build for foldEnterGen consumes it.
	foldEnter map[string]bool
	// foldEnterGen is the fold generation foldEnter belongs to.
	foldEnterGen uint64
	// foldGen bumps on every toggle so the row range rebuilds in place.
	foldGen *ui.Signal[uint64]
	// foldAt is when the last toggle landed; while it is fresher than
	// outlineFoldSlide the highlight rides the rows' glide instead of
	// flying on its own curve.
	foldAt         time.Time
	visibleCache   []int  // outlineVisible memo; stamped by the two fields below
	visibleGen     uint64 // fold generation visibleCache was built for
	visibleVersion uint64 // content version visibleCache was built for

	headingsDoc   *document.Document
	headingsRev   uint64
	headingsKnown bool
	headingsHas   bool
	version       uint64
	digest        uint64
	hasDigest     bool
	mathCache     map[outlineMathKey]*outlineMathLayout
}

type outlineMathKey struct {
	text     string
	weight   int
	mask     uint64
	row      float32
	fontSize float32
}

type outlineMathObj struct {
	index int
	box   tex.Box
	rect  ui.Rect
	scale float32
}

type outlineMathLayout struct {
	layout  *textlayout.TextLayout
	objects []outlineMathObj
}

// outlineSlideState moves the outline's room from one width to another.
type outlineSlideState struct {
	from, to float32
	start    time.Time
}

// outlineJump scrolls the page to a heading picked in the outline, or to a place.
type outlineJump struct {
	id             string
	place          Place
	from, to, last float32
	start          time.Time
}

func (j outlineJump) active() bool { return j.id != "" || !j.place.empty() }

// hasHeadings reports whether the outline has more than the page title to
// list.
func (e *Editor) hasHeadings() bool {
	s := &e.outlineState
	rev := e.Revision()
	if s.headingsKnown && s.headingsDoc == e.Doc {
		if s.headingsRev == rev {
			return s.headingsHas
		}
		if change, ok := e.TextChangeSince(s.headingsRev); ok {
			if leaf, exists := e.Engine.LeafByID(change.ID); exists && leaf.Block.Kind != "heading" {
				s.headingsRev = rev
				return s.headingsHas
			}
		}
	}
	has := false
	for _, b := range e.Doc.Blocks {
		if b.Kind == "heading" && b.VisibleText() != "" && !(b.Level <= 1 && e.isFirstBlock(b)) {
			has = true
			break
		}
	}
	s.headingsDoc, s.headingsRev, s.headingsKnown, s.headingsHas = e.Doc, rev, true, has
	return has
}

// hasBookmarks reports whether the outline has bookmarks to list.
func (e *Editor) hasBookmarks() bool {
	if len(e.bookmarks.marks) == 0 || e.bookmarks.toggle == nil {
		return false
	}
	for b := range BookmarkBlocks(e.Doc.Blocks) {
		if _, ok := e.bookmarks.marks[b.ID]; ok {
			return true
		}
	}
	return false
}

// outlineReserve settles the outline's mode for the pane width and returns
// the room it takes beside the page now, moving to it.
func (e *Editor) outlineReserve(o Options) float32 {
	s := &e.outlineState
	s.open, s.set, s.setWidth = o.Outline, o.SetOutline, o.SetOutlineWidth
	s.right = o.OutlineRight
	s.metrics = outlineMetricsFor(o.OutlineDensity)
	w := clampOutlineWidth(o.OutlineWidth)
	if s.resizing && s.set != nil && s.setWidth != nil && o.Outline {
		w = s.dragWidth
	}
	was := s.mode
	s.mode = outlineOff
	if s.set != nil && (e.hasHeadings() || e.hasBookmarks() || e.hasRelatedCards()) {
		s.mode = outlineFloating
		minPage := float32(outlineMinPage)
		unfolding := was == outlineFloating && s.open
		if unfolding {
			minPage = outlineMinPage + w + 2
		}
		if (!unfolding || !o.Resizing) && o.Width-w >= minPage {
			s.mode = outlineBeside
		}
	}
	if s.mode != outlineBeside || !s.open || s.setWidth == nil {
		s.resizing = false
	}
	s.width = w
	if s.mode != outlineFloating {
		s.floating = false
	}
	if e.ready && was == outlineOff && s.mode == outlineBeside && s.open {
		// The first bookmark of a page without headings brings the outline
		// in under the reader's pointer: it slides, as when opened by hand.
		s.toggled = true
	}
	// Beside the title, unless the page's margin without the outline is
	// too narrow for the button and the title's handle: then above it.
	s.buttonTop = pageTop + 12
	if o.FullWidth || (o.Width-columnWidth(o.Column))/2 < 96 {
		s.buttonTop = 12
	}
	s.target = 0
	if s.mode == outlineBeside && s.open {
		s.target = w
	}
	s.room = e.outlineRoom()
	return s.room
}

func (e *Editor) findBoxRight() float32 {
	s := &e.outlineState
	right := float32(16) + e.minimap.room
	if s.right && s.mode != outlineOff {
		right = max(right+s.room, 52)
	}
	return right
}

// outlineRoom is the room the outline takes now. Only the reader opening
// or collapsing it slides the page; a pane growing or shrinking past where
// the outline fits beside the page, or another document, settles at once,
// rather than squeezing the page while it moves.
func (e *Editor) outlineRoom() float32 {
	c := ui.Current()
	s := &e.outlineState
	now := c.Now()
	at := func() float32 {
		t := float32(now.Sub(s.slide.start)) / float32(outlineSlide)
		if t >= 1 {
			return s.slide.to
		}
		t = 1 - (1-t)*(1-t)*(1-t)
		return s.slide.from + (s.slide.to-s.slide.from)*t
	}
	if s.target != s.slide.to {
		if s.toggled && !c.Preferences().ReduceMotion {
			s.slide = outlineSlideState{from: at(), to: s.target, start: now}
		} else {
			s.slide = outlineSlideState{from: s.target, to: s.target}
		}
	}
	s.toggled = false
	room := at()
	if room != s.slide.to {
		e.updateAfter(0)
	}
	return room
}

// OutlineOpen reports whether the outline shows.
func (e *Editor) OutlineOpen() bool {
	s := &e.outlineState
	return s.mode == outlineBeside && s.open || s.mode == outlineFloating && s.floating
}

// ToggleOutline opens or collapses the outline: beside the page it is the
// reader's lasting choice, over a narrow page it shows until dismissed.
func (e *Editor) ToggleOutline() {
	s := &e.outlineState
	switch s.mode {
	case outlineBeside:
		if s.set != nil {
			s.set(!s.open)
			s.open = !s.open
			s.toggled = true
		}
	case outlineFloating:
		s.floating = !s.floating
	}
	e.invalidate()
}

// jumpTo scrolls the page to y, easing out.
func (e *Editor) jumpTo(id string, y float32) {
	c := ui.Current()
	e.stopScrollGlide()
	to := min(max(0, y-24), e.outlineState.scrollMax)
	if c.Preferences().ReduceMotion {
		e.Scroll.SetY(to)
		return
	}
	e.outlineState.jump = outlineJump{id: id, from: e.Scroll.Y(), to: to, last: e.Scroll.Y(), start: c.Now()}
	e.startScrollLoop()
}

// stepJump moves a jump on; scrolling by hand stops it.
func (e *Editor) stepJump() {
	c := ui.Current()
	j := &e.outlineState.jump
	if !j.active() {
		return
	}
	if d := e.Scroll.Y() - j.last; d > 1 || d < -1 {
		*j = outlineJump{}
		return
	}
	if !j.place.empty() {
		if to, ok := e.PlaceScroll(j.place); ok {
			j.to = to
		}
	} else if hi, ok := e.handleIDs[j.id]; ok {
		h := *e.indexedHandle(hi)
		j.to = min(max(0, h.top-24), e.outlineState.scrollMax)
	}
	t := float32(c.Now().Sub(j.start)) / float32(jumpDuration)
	if t >= 1 {
		e.Scroll.SetY(j.to)
		*j = outlineJump{}
		return
	}
	t = 1 - (1-t)*(1-t)*(1-t)
	j.last = j.from + (j.to-j.from)*t
	e.Scroll.SetY(j.last)
}

// outlineView draws the collapsed outline's button or the outline; reserve
// is the room it has beside the page now.
func (e *Editor) outlineView(reserve, paneWidth float32, entries func()) {
	s := &e.outlineState
	if s.mode == outlineOff {
		s.resizing = false
		return
	}

	panelW := s.width
	if panelW <= 0 {
		panelW = outlineWidth
	}
	if s.mode == outlineFloating && paneWidth > 0 {
		panelW = min(panelW, max(float32(outlineMinWidth), paneWidth-32))
	}
	// shown is how far the outline has come in, 0 to 1.
	shown := reserve / panelW
	if s.mode == outlineFloating {
		target := float32(0)
		if s.floating {
			target = 1
		}
		shown = target
	}
	if shown < 1 {
		open := ui.ButtonBase().Key("outline-open").Style(style.Position(style.Absolute), style.Top(s.buttonTop), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.Opacity(1-shown)).Style(style.Width(28), style.Height(28)).
			FocusRingOffset(-1.5).Label(i18n.T("展开目录")).Tooltip(i18n.T("展开目录")).KeepFocus()
		if s.right {
			open.Style(style.Right(16))
		} else {
			open.Style(style.Left(16))
		}
		hover := hoverSignal(open)
		color := func() style.Color {
			if hover.Get() {
				return style.Palette.Text.Alpha(.85)
			}
			return style.Palette.Text.Alpha(.55)
		}
		open.Style(style.Hover(style.Background(style.Palette.Text.Alpha(.06))))
		open.Children(func() {
			ui.Icon(iconOutline).Style(style.FontSize(18), style.TextColor(color))
		})
		open.OnClick(func() {
			e.ToggleOutline()
		})
	}
	if shown <= 0 {
		s.resizing = false
		return
	}
	slideX := (shown - 1) * 24
	padRight, padLeft := float32(12), float32(16)
	closeAlign := style.Start
	closeIcon := iconChevronsLeft
	shadowX := float32(4)
	if s.right {
		slideX = (1 - shown) * 24
		padRight, padLeft = 16, 12
		closeAlign = style.End
		closeIcon = iconChevronsRight
		shadowX = -4
	}
	panel := ui.Column().Key("outline").Style(style.Position(style.Absolute), style.Top(0), style.Width(panelW), style.Height(e.viewport), style.Padding(s.buttonTop, padRight, 16, padLeft), style.Gap(8), style.Opacity(shown)).Style(style.X(slideX), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}, Pose: true, Opacity: true}), style.Enter(style.Opacity(0)))
	if s.right {
		panel.Style(style.Right(0))
	} else {
		panel.Style(style.Left(0))
	}
	if s.mode == outlineFloating {
		panel.Style(style.Background(e.page.Popover)).Style(style.Shadow(style.BoxShadow{X: shadowX, Y: 0, Blur: 24, Spread: 0, Color: style.Palette.Text.Alpha(.12)})).KeepFocus()
	}
	panel.Children(func() {
		close := ui.ButtonBase().Key("outline-close").Style(style.Width(28), style.Height(28)).Style(style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.AlignSelf(closeAlign), style.Cursor(style.CursorPointer)).FocusRingOffset(-1.5).Label(i18n.T("收起目录")).Tooltip(i18n.T("收起目录")).KeepFocus()
		hover := hoverSignal(close)
		color := func() style.Color {
			if hover.Get() {
				return style.Palette.Accent
			}
			return style.Palette.Text.Alpha(.55)
		}
		close.Style(style.Hover(style.Background(style.Palette.Text.Alpha(.06))))
		close.Children(func() {
			ui.Icon(closeIcon).Style(style.FontSize(18), style.TextColor(color))
		})
		close.OnClick(func() {
			e.ToggleOutline()
		})
		var scroll ui.Element
		ui.Column().Key("outline-scroll-wrap").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			scroll = ui.ScrollView().Key("outline-scroll").Style(style.Grow(1), style.MinHeight(0), style.Padding(2, uiscroll.Gutter, 2, 0))
			uiscroll.Attach(scroll, uiscroll.Options{Vertical: true, Track: s.list.Track()})
		})
		scroll.Children(entries)
	})
	panel.OnPressOutside(func() {
		if s.mode == outlineFloating && s.floating {
			s.floating = false
			e.invalidate()
		}
	})
}

func (e *Editor) outlineResizeHandle(paneWidth, reserve func() float32) {
	s := &e.outlineState

	div := ui.Box().Key("outline-resize").Style(style.Position(style.Absolute), style.Top(0), style.Width(7), style.Height(e.viewport), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorResizeEW)).Focusable().Role(ui.RoleSplitter).
		Label(i18n.T("调整目录宽度")).Tooltip(i18n.T("拖动调整宽度；双击恢复默认"))

	offset := func() float32 { return max(0, reserve()-7) }
	if s.right {
		div.Style(style.Right(offset))
	} else {
		div.Style(style.Left(offset))
	}
	limit := func() float32 {
		w := paneWidth()
		if w <= 0 {
			return outlineMaxWidth
		}
		return min(outlineMaxWidth, max(float32(outlineMinWidth), float32(math.Floor(float64(w-outlineMinPage)))))
	}
	clamp := func(w float32) float32 {
		return min(limit(), max(float32(outlineMinWidth), float32(math.Round(float64(w)))))
	}
	var at float32
	div.OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 && ev.Kind != ui.PointerCancel {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Clicks == 2 {
				s.resizing = false
				s.width = min(limit(), float32(outlineWidth))
				s.setWidth(outlineWidth)
				e.invalidate()
				return
			}
			s.resizing = true
			s.dragOrigin = s.width
			s.dragWidth = s.width
			at = ev.Window.X
		case ui.PointerMove:
			if s.resizing {
				delta := ev.Window.X - at
				if s.right {
					delta = -delta
				}
				s.dragWidth = clamp(s.dragOrigin + delta)
				e.updateAfter(0)
			}
		case ui.PointerRelease, ui.PointerCancel:
			if s.resizing {
				s.resizing = false
				if ev.Kind == ui.PointerRelease {
					s.width = s.dragWidth
					s.setWidth(s.width)
				}
				e.invalidate()
			}
		}
	})
	step := func(delta float32) {
		if s.right {
			delta = -delta
		}
		next := clamp(s.width + delta)
		if next != s.width {
			s.width = next
			s.setWidth(next)
			e.updateAfter(0)
		}
	}
	div.OnShortcut(0, ui.KeyLeft, func() {
		step(-12)
	})
	div.OnShortcut(0, ui.KeyRight, func() {
		step(12)
	})
	div.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if !(p.Hovered() || p.Pressed() || s.resizing || div.Focused()) {
			return
		}
		p.Fill(ui.Rect{X: r.X + (r.W-1)/2, Y: r.Y, W: 1, H: r.H}, style.Palette.Accent.Alpha(.45), 0)
		p.Fill(ui.Rect{X: r.X + (r.W-3)/2, Y: r.Y + (r.H-28)/2, W: 3, H: 28}, style.Palette.Accent.Alpha(.72), 1.5)
	})
}

// MyGo may retain a transition or drag source after its row unmounts.
// Its identity must stay stable without keeping a closed editor alive.
type outlinePillMatch struct{ ed weak.Pointer[Editor] }
type outlineBarMatch struct{ ed weak.Pointer[Editor] }

// outlineRange keys the rows build: the span into the shown headings plus
// the fold generation, so a toggle rebuilds rows in place.
type outlineRange struct {
	from, to int
	gen      uint64
}

// outlineRowMatch carries a heading row across the rebuild a fold causes:
// the rows build recreates elements, so the match is what lets a row glide
// from where it showed instead of snapping. Density is part of the identity
// so a density change settles at once instead of flying.
type outlineRowMatch struct {
	ed      weak.Pointer[Editor]
	id      string
	density float32
}

// outlineFoldAnim moves fold rows over the list curve the sidebar folds with.
var outlineFoldAnim = ui.Animation{Duration: outlineFoldSlide, Ease: ui.CubicBezier(0.2, 0.9, 0.25, 1)}

func (e *Editor) activeOutlineHeading() int {
	// A fold changes which visible row a heading sits at without the
	// scroll moving, so the memo behind the highlight must hear the
	// toggle too, or it keeps pointing at the pre-fold row.
	_ = e.outlineState.foldSignal().Get()
	active := max(0, sort.Search(len(e.outline), func(i int) bool { return e.indexedOutline(i).y > e.Scroll.Y()+96 })-1)
	if e.outlineState.jump.id != "" {
		// A jump marks where it goes at once, not each heading it passes.
		for i, item := range e.outline {
			if item.id == e.outlineState.jump.id {
				active = i
			}
		}
	}
	return e.outlineVisiblePos(active)
}

// outlineWalk visits every heading with whether the outline shows it: a
// collapsed heading hides the deeper headings after it, up to the next
// heading of its own level or shallower, and stays shown itself. Returning
// false stops the walk early.
func (e *Editor) outlineWalk(fn func(i int, shown bool) bool) {
	skip, skipping := 0, false
	for i, item := range e.outline {
		shown := true
		if skipping && item.level > skip {
			shown = false
		} else {
			skipping = false
			if e.outlineState.collapsed[item.id] && e.outlineHasChildren(i) {
				skipping, skip = true, item.level
			}
		}
		if !fn(i, shown) {
			return
		}
	}
}

// outlineVisiblePos is where heading full sits among the shown headings.
// A heading hidden under a collapsed ancestor maps to that ancestor, the
// last shown heading before it, so the highlight stays on the chapter the
// reader is inside.
func (e *Editor) outlineVisiblePos(full int) int {
	pos, at := 0, 0
	e.outlineWalk(func(i int, shown bool) bool {
		if i == full {
			at = pos
			if !shown && pos > 0 {
				at = pos - 1
			}
			return false
		}
		if shown {
			pos++
		}
		return true
	})
	return at
}

// outlineHasChildren reports whether heading i is followed by a deeper
// heading before the next heading of its own level or shallower; those
// deeper headings are its subheadings.
func (e *Editor) outlineHasChildren(i int) bool {
	return i+1 < len(e.outline) && e.outline[i+1].level > e.outline[i].level
}

// outlineVisible returns the indexes of the headings the outline shows. A
// collapsed heading hides the deeper headings after it, up to the next
// heading of its own level or shallower, and stays listed itself.
func (e *Editor) outlineVisible() []int {
	visible := make([]int, 0, len(e.outline))
	e.outlineWalk(func(i int, shown bool) bool {
		if shown {
			visible = append(visible, i)
		}
		return true
	})
	return visible
}

// toggleOutlineFold collapses or reopens a heading's subheadings; the
// heading itself stays listed and clickable either way.
func (e *Editor) toggleOutlineFold(id string) {
	s := &e.outlineState
	if s.collapsed == nil {
		s.collapsed = map[string]bool{}
	}
	// The chevron turns with the rows: its angle is a persistent animated
	// value (created at the angle it shows now), driven below once the
	// fold state flips, on the rows' own curve from this frame.
	anim, ok := s.chevrons[id]
	if !ok {
		angle := float32(90)
		if s.collapsed[id] {
			angle = 0
		}
		anim = ui.NewAnimated(angle, outlineFoldAnim)
		if s.chevrons == nil {
			s.chevrons = map[string]*ui.Animated{}
		}
		s.chevrons[id] = anim
	}
	if s.collapsed[id] {
		delete(s.collapsed, id)
		s.foldEnter = map[string]bool{}
		for i, item := range e.outline {
			if item.id != id {
				continue
			}
			for j := i + 1; j < len(e.outline) && e.outline[j].level > item.level; j++ {
				s.foldEnter[e.outline[j].id] = true
			}
			break
		}
	} else {
		s.collapsed[id] = true
		s.foldEnter = nil
	}
	if s.collapsed[id] {
		anim.Set(0)
	} else {
		anim.Set(90)
	}
	// Bump the fold generation instead of the content version: the rows
	// rebuild through their range key, so they glide rather than
	// remounting, and the chevron turns on this same curve.
	s.foldAt = ui.Current().Now()
	gen := s.foldSignal()
	next := gen.Peek() + 1
	gen.Set(next)
	if s.foldEnter != nil {
		s.foldEnterGen = next
	}
	e.invalidate()
}

// outlineFolding reports whether a fold toggle's glide is still running:
// inside that window the highlight rides its row instead of flying on
// its own matched curve beside it.
func (e *Editor) outlineFolding() bool {
	s := &e.outlineState
	return !s.foldAt.IsZero() && ui.Current().Now().Sub(s.foldAt) < outlineFoldSlide
}

func (s *outlineState) foldSignal() *ui.Signal[uint64] {
	if s.foldGen == nil {
		s.foldGen = ui.NewSignal(uint64(0))
	}
	return s.foldGen
}

// outlineVisibleCached is outlineVisible memoized by fold generation and
// content version, for the row range key tracked on every list scroll.
func (e *Editor) outlineVisibleCached() []int {
	s := &e.outlineState
	// Peek: rowRange above does the tracked Get that subscribes the range
	// key; here only the current generation stamps the cache.
	gen := s.foldSignal().Peek()
	if s.visibleCache != nil && s.visibleGen == gen && s.visibleVersion == s.version {
		return s.visibleCache
	}
	visible := e.outlineVisible()
	s.visibleCache, s.visibleGen, s.visibleVersion = visible, gen, s.version
	return visible
}

// outlineRows builds the visible heading rows followed by the bookmarks.
func (e *Editor) outlineRows() {
	c := ui.Current()
	t := ui.Untrack(func() *ui.Theme { return c.Theme() })
	m := e.outlineMetrics()
	title := ""
	if e.Doc.HasPageTitle() {
		title = e.Doc.Blocks[0].ID
	}
	owner := weak.Make(e)
	highlight := func() {
		// While a fold glide runs, the pill and bar carry no match of
		// their own: as children of the active row they ride its glide
		// instead of flying beside it on a curve that never lines up.
		// Outside the window they keep their matched slide between rows.
		var pillMatch, barMatch any = outlinePillMatch{owner}, outlineBarMatch{owner}
		if e.outlineFolding() {
			pillMatch, barMatch = nil, nil
		}
		slidingPill(pillMatch, style.Palette.Accent.Alpha(0.08), m.radius, ui.Animation{Duration: 95 * time.Millisecond, Ease: ui.EaseOut})
		ui.Box().Key("active-bar").Style(style.Position(style.Absolute), style.Left(1), style.Top(m.barInset), style.Bottom(m.barInset), style.Width(2.5), style.Radius(1.5), style.Background(style.Palette.Accent), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Match: barMatch})).PassThrough(true)
	}
	active := ui.NewMemo(e.activeOutlineHeading)
	top := 6
	for _, item := range e.outline {
		top = min(top, item.level)
	}
	// Only the rows near what the list shows are built: a long page has
	// thousands of headings, and building each one every frame was most of
	// a frame. Spacers keep the rows out of view taking their room.
	s := &e.outlineState
	// The range is ranged and keyed over the shown headings, so a collapsed
	// heading's subheadings take no room in the list. Keying by fold
	// generation rebuilds rows in place on a toggle: same elements, so
	// they glide, drop in, and fade out instead of remounting.
	rowRange := func() outlineRange {
		gen := s.foldSignal().Get()
		visible := e.outlineVisibleCached()
		from, to := 0, len(visible)
		if len(visible) > outlineAll {
			// Y may be set past the end (the container clamps it as it lays
			// out); MaxY is how far the last frame let it go.
			y := max(0, min(s.list.Y(), s.list.MaxY()))
			from = min(len(visible), max(0, int(y/m.row)-outlineSpare))
			to = min(len(visible), from+int(e.viewport/m.row)+2*outlineSpare)
		}
		return outlineRange{from: from, to: to, gen: gen}
	}

	// A negative TooltipWarm under Themed: a heading's tip waits the
	// whole delay on its own instead of chaining off the previous
	// heading's tip as the pointer travels down the outline. A function
	// that reads c.Theme() here would get the window's theme once that
	// changes, not the page's; the rows are built anew with another one.
	th := *t
	th.TooltipWarm = -1
	ui.Themed(&th).Style(style.Background(style.Transparent)).Children(func() {
		ui.DynamicOn(rowRange, func(span outlineRange) {
			from, to := span.from, span.to
			visible := e.outlineVisibleCached()
			var foldEntering map[string]bool
			if span.gen == s.foldEnterGen && s.foldEnter != nil {
				foldEntering = s.foldEnter
				s.foldEnter = nil
			}
			dragAt := -1
			if s.dragging != "" {
				for pos, idx := range visible {
					if e.outline[idx].id == s.dragging {
						dragAt = pos
						break
					}
				}
			}
			// Only a fold opening's rows drop in. Rows mounting on scroll, or
			// remounting on a heading edit, appear at once; matched rows glide.
			// Keep the offscreen drag source at its original keyed position, with
			// spacers for everything between it and the visible rows.
			cursor := 0
			rows := func(a, z int) {
				if a >= z {
					return
				}
				if a > cursor {
					ui.Box().Key("outline-gap:" + strconv.Itoa(cursor)).Style(style.Height(float32(a-cursor) * m.row))
				}
				for pos := a; pos < z; pos++ {
					index := visible[pos]
					item := *e.indexedOutline(index)
					label := e.outlineHeadingLabel(item)
					row := ui.ButtonBase().Key("outline:"+item.id).Style(style.Height(m.row), style.Radius(m.radius), style.Padding(0, 8, 0, 8+float32(min(item.level-top, 4))*m.indent), style.Cursor(style.CursorPointer), ui.Animate(&ui.Transition{Animation: outlineFoldAnim, Match: outlineRowMatch{owner, item.id, m.row}, Position: true, Pose: true, Opacity: true})).FocusRingOffset(-1.5).Label(i18n.T("跳到 ") + label).Tooltip(label).KeepFocus()
					if foldEntering[item.id] {
						// Drop in only: the chevron and title show at once
						// instead of fading in behind the glide.
						row.Style(style.Enter(style.Y(-6)))
					}
					if item.id != title && !e.ReadOnly {
						id := item.id
						row.Drag(outlineDrag{id}).OnDragging(func(in bool) {
							ed := owner.Value()
							if ed == nil {
								return
							}
							if in {
								ed.outlineState.dragging = id
								row.Style(style.Opacity(.4))
							} else {
								ed.outlineState.dragging = ""
								row.Style(style.Opacity(1))
							}
						})
					}
					row.Style(style.Hover(style.Background(style.Palette.Text.Alpha(.05))))
					// A section dragged onto a heading goes before it.
					over := false
					row.OnDragOver(func(d outlineDrag, in bool) { over = in && d.id != item.id && item.id != title; row.Repaint() })
					row.OnDrop(func(d outlineDrag, _ ui.Point) {
						if d.id != item.id && item.id != title {
							e.Engine.MoveSection(d.id, item.id)
							e.sync()
							e.invalidate()
						}
					})
					row.Draw(func(p *ui.Painter, r ui.Rect) {
						if over {
							p.Fill(ui.Rect{X: r.X, Y: r.Y - 1, W: r.W, H: 2}, style.Palette.Accent, 1)
						}
					})
					// The fold toggle sits before the heading text; a heading
					// without subheadings leaves its room empty so every text
					// lines up by level. Clicking it folds instead of jumping.
					hasChildren := e.outlineHasChildren(index)
					folded := s.collapsed[item.id]
					toggle := func() {
						if !hasChildren {
							ui.Box().Key("outline-toggle-space:"+item.id).Style(style.Width(outlineToggle), style.Height(m.row), style.NoShrink(true))
							return
						}
						foldLabel := i18n.T("折叠子标题：") + label
						angle := float32(90)
						if folded {
							foldLabel = i18n.T("展开子标题：") + label
							angle = 0
						}
						btn := ui.ButtonBase().Key("outline-toggle:"+item.id).Style(style.Width(outlineToggle), style.Height(m.row), style.NoShrink(true)).Style(style.Radius(5), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).FocusRingOffset(-1.5).Label(foldLabel).Tooltip(foldLabel).KeepFocus()
						hover := hoverSignal(btn)
						btn.Style(style.Hover(style.Background(style.Palette.Text.Alpha(.06))))
						btn.Children(func() {
							icon := ui.Icon(iconChevronRight).Key("outline-chevron:" + item.id).Style(style.FontSize(13))
							if anim := s.chevrons[item.id]; anim != nil {
								// A toggled heading's chevron follows its
								// persistent value, turning with the rows.
								icon.Style(ui.LivePose(ui.AnimatedPose{Rotate: anim}))
							} else {
								icon.Style(style.Rotate(angle))
							}
							icon.Style(style.TextColor(func() style.Color {
								if hover.Get() {
									return style.Palette.Text.Alpha(.85)
								}
								return style.Palette.Text.Alpha(.45)
							}))
						})
						btn.OnClick(func() { e.toggleOutlineFold(item.id) })
					}
					row.Children(func() {
						if !strings.ContainsRune(item.text, '$') {
							ui.Show(func() bool { return active.Get() == pos }, highlight)
							toggle()
							ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Justify(style.Start), style.Align(style.Center)).Children(func() {
								ui.Text(label).Style(
									style.FontSize(m.fontSize),
									style.FontWeight(func() style.Weight {
										if active.Get() == pos {
											return style.Weight(e.page.HeadingFontWeight())
										}
										return 400
									}),
									style.TextColor(func() style.Color {
										if active.Get() == pos {
											return style.Palette.Accent
										}
										return style.Palette.Text.Alpha(.72)
									}),
									style.SingleLine(true),
									style.MinWidth(0),
									style.Shrink(1),
								)
							})
							return
						}
						toggle()
						ui.DynamicOn(func() bool { return active.Get() == pos }, func(on bool) {
							color, weight := style.Palette.Text.Alpha(.72), 400
							if on {
								color, weight = style.Palette.Accent, e.page.HeadingFontWeight()
							}

							if on {
								highlight()
							}
							ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Justify(style.Start), style.Align(style.Center)).Children(func() {
								if om := e.outlineMathRow(item, weight); om != nil {
									ui.Box().Key("outline-math:"+item.id).Style(style.Height(m.row), style.MinWidth(0), style.Shrink(1), style.Grow(1)).
										Draw(func(p *ui.Painter, r ui.Rect) { e.paintOutlineMath(p, r, om, color, weight, t) })
								} else {
									ui.Text(label).Style(style.FontSize(m.fontSize), style.FontWeight(style.Weight(weight)), style.TextColor(color), style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
								}
							})
						})
					})
					row.OnClick(func() {
						y := item.y
						if index < len(e.outline) && e.outline[index].id == item.id {
							y = e.indexedOutline(index).y
						}
						e.jumpTo(item.id, y)
					})
				}
				cursor = z
			}
			if dragAt >= 0 && dragAt < from {
				rows(dragAt, dragAt+1)
			}
			rows(from, to)
			if dragAt >= to {
				rows(dragAt, dragAt+1)
			}
			if cursor < len(visible) {
				ui.Box().Key("outline-gap:" + strconv.Itoa(cursor)).Style(style.Height(float32(len(visible)-cursor) * m.row))
			}
			// Below the last heading: the end of the document.
			end := ui.Box().Key("outline-end").Style(style.Height(16))
			over := false
			end.OnDragOver(func(_ outlineDrag, in bool) { over = in; end.Repaint() })
			end.OnDrop(func(d outlineDrag, _ ui.Point) { e.Engine.MoveSection(d.id, ""); e.sync(); e.invalidate() })
			end.Draw(func(p *ui.Painter, r ui.Rect) {
				if over {
					p.Fill(ui.Rect{X: r.X, Y: r.Y + 1, W: r.W, H: 2}, style.Palette.Accent, 1)
				}
			})
			e.bookmarkSection()
			e.relatedCardsSection()
		})
	})
}

// outlineBlock is heading b as the outline has it: without the words that were
// taken out, on a page with both versions.
func (e *Editor) outlineBlock(b *document.Block) *document.Block {
	var runs []document.Run
	at := 0
	spans := e.changeSpansForBlock(b.ID)
	for i, sp := range spans {
		if sp.Kind != ChangeRemoved {
			continue
		}
		runs = append(runs, document.SliceRuns(b.Runs, at, sp.Start)...)
		at = sp.End
		if i+1 < len(spans) && spans[i+1].Kind == ChangeAdded && spans[i+1].Start == at+1 {
			at++ // mergeRuns keeps two formulas apart by a space
		}
	}
	if at == 0 {
		return b
	}
	out := *b
	out.Runs = append(runs, document.SliceRuns(b.Runs, at, document.Len(b.Text()))...)
	return &out
}

func (e *Editor) outlineMathRow(item outlineItem, weight int) *outlineMathLayout {
	if !strings.ContainsRune(item.text, '$') {
		return nil
	}
	m := e.outlineMetrics()
	leaf, hasLeaf := e.Engine.LeafByID(item.id)
	rawText := item.text
	if hasLeaf {
		leaf.Block = e.outlineBlock(leaf.Block)
		rawText = leaf.Block.Text()
	}
	var all []inlineToken
	if hasLeaf {
		all = inlineTokensInBlock(leaf.Block, rawText)
	} else {
		all = inlineTokens(rawText)
	}
	if len(all) == 0 {
		return nil
	}
	var tokens []inlineToken
	var mask uint64
	cand := 0
	for _, tok := range all {
		if tok.note != "" {
			continue
		}
		allowed := true
		if hasLeaf {
			allowed = tokenAllowed(leaf.Block, document.Len(rawText[:tok.start]), document.Len(rawText[:tok.end]))
		}
		if allowed {
			tokens = append(tokens, tok)
			if cand < 64 {
				mask |= 1 << cand
			}
		}
		cand++
	}
	if len(tokens) == 0 {
		return nil
	}
	useCache := cand <= 64
	key := outlineMathKey{text: e.outlineHeadingLabel(item), weight: weight, mask: mask, row: m.row, fontSize: m.fontSize}
	if useCache {
		if cached, ok := e.outlineState.mathCache[key]; ok {
			return cached
		}
	}

	segmentText := func(a, z int) string {
		if hasLeaf && strings.Contains(rawText[a:z], document.InlineImagePlaceholder) {
			return document.RunsVisibleText(document.SliceRuns(leaf.Block.Runs, document.Len(rawText[:a]), document.Len(rawText[:z])))
		}
		return rawText[a:z]
	}

	font := textlayout.Font{Family: "system-ui", Size: m.fontSize, Weight: weight}
	mathFontSize := m.fontSize * 1.05
	maxMathH := m.row - 4

	var spans []ui.Span
	var objs []outlineMathObj
	pos, visIdx := 0, 0
	if number := e.layoutInputs.headingNumbers[item.id]; number != "" {
		prefix := number + " "
		spans = append(spans, ui.Span{Text: prefix})
		visIdx = len(prefix)
	}
	for _, tok := range tokens {
		box, err := tex.LayoutInline(tok.source, mathFontSize, e.mathMeasurer())
		if err != nil {
			continue
		}
		if tok.start > pos {
			seg := segmentText(pos, tok.start)
			spans = append(spans, ui.Span{Text: seg})
			visIdx += document.Len(seg)
		}
		scale := float32(1)
		if h := box.Ascent + box.Descent; h > maxMathH && h > 0 {
			scale = maxMathH / h
		}
		spans = append(spans, ui.Span{
			Text:          "\ufffc",
			ObjectWidth:   box.W*scale + 3,
			ObjectHeight:  box.Ascent * scale,
			ObjectDescent: box.Descent * scale,
		})
		objs = append(objs, outlineMathObj{index: visIdx, box: box, scale: scale})
		visIdx++
		pos = tok.end
	}
	var out *outlineMathLayout
	if len(objs) > 0 {
		if pos < len(rawText) {
			spans = append(spans, ui.Span{Text: segmentText(pos, len(rawText))})
		}

		tl := textlayout.ShapeRichText(spans, font.Style(), 0)
		for _, ro := range tl.Objects() {
			for i := range objs {
				if ro.Index == objs[i].index {
					objs[i].rect = ro.Rect
					break
				}
			}
		}
		out = &outlineMathLayout{layout: tl, objects: objs}
	}
	if useCache {
		if e.outlineState.mathCache == nil {
			e.outlineState.mathCache = map[outlineMathKey]*outlineMathLayout{}
		} else if len(e.outlineState.mathCache) >= 256 {
			clear(e.outlineState.mathCache)
		}
		e.outlineState.mathCache[key] = out
	}
	return out
}

func (e *Editor) paintOutlineMath(p *ui.Painter, r ui.Rect, om *outlineMathLayout, color style.Color, weight int, theme *ui.Theme) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	m := e.outlineMetrics()
	tw, th := om.layout.Size()
	y := r.Y + (r.H-th)/2
	clip := r

	var ellipsis *textlayout.TextLayout
	if tw > r.W {
		ellipsis = textlayout.ShapeText("…", style.Of(style.Font("system-ui"), style.FontSize(m.fontSize), style.FontWeight(weight)), 0)
		ew, _ := ellipsis.Size()
		clip.W = max(0, r.W-ew-2)
	}
	p.Clip(clip, 0, func() {
		om.layout.Draw(p, r.X, y, color)
		ft := *theme
		ft.Text = color
		for _, o := range om.objects {
			e.paintFormulaScaled(p, o.box, r.X+o.rect.X+1.5, y+o.rect.Y+o.box.Ascent*o.scale, o.scale, &ft)
		}
	})
	if ellipsis != nil {
		ew, eh := ellipsis.Size()
		p.Clip(r, 0, func() {
			ellipsis.Draw(p, r.X+r.W-ew, r.Y+(r.H-eh)/2, color)
		})
	}
}

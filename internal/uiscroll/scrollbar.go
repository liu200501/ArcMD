// Package uiscroll provides ArcMD's unified overlay scrollbar and scroll
// container helpers: hidden at rest, revealed as a thin pill while scrolling
// (fading out after 1.5s of inactivity), widened and darkened on hover/drag,
// and tinted to the active Space theme inside a dedicated 10 DIP transparent
// gutter so it never overlaps content highlights or badges.
package uiscroll

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// Gutter is the transparent margin reserved along the scrolling edge so the
	// floating scrollbar never overlaps row highlights, borders, or badges.
	Gutter float32 = 10
	// ThinWidth is the scrollbar pill width while scrolling at rest.
	ThinWidth float32 = 3
	// ThickWidth is the scrollbar pill width while hovered or dragged.
	ThickWidth float32 = 6
	// MinThumbLength is the shortest rendered thumb length in DIPs.
	MinThumbLength float32 = 24
	// FadeDelay is how long the scrollbar stays visible after scrolling stops.
	FadeDelay = 1500 * time.Millisecond
	// FadeDuration is the fade-out transition duration after FadeDelay.
	FadeDuration = 240 * time.Millisecond
	// FadeInDuration is the quick fade-in duration when summoned.
	FadeInDuration = 110 * time.Millisecond
	// GrowDuration is the width/color transition duration on hover/drag.
	GrowDuration = 140 * time.Millisecond

	edgeInset float32 = 2
	endInset  float32 = 2
)

// Options configures the unified overlay scrollbar(s) attached to a ScrollView.
type Options struct {
	// Vertical enables the right-edge vertical scrollbar.
	// If both Vertical and Horizontal are false, Vertical defaults to true.
	Vertical bool
	// Horizontal enables the bottom-edge horizontal scrollbar.
	Horizontal bool
	// Track reuses an existing ScrollState; when nil, a new one is created.
	Track *ui.ScrollState
	// Insets keeps the scrollbar track clear of floating chrome along the edges.
	Insets style.Edges
	// InsetsFn optionally overrides Insets dynamically per frame.
	InsetsFn func() style.Edges
	// EnabledFn optionally toggles scrollbar visibility dynamically.
	EnabledFn func() bool
	// VerticalEnabledFn optionally toggles only the vertical bar dynamically
	// (e.g., when the document minimap replaces the vertical scrollbar while
	// keeping horizontal scrolling available).
	VerticalEnabledFn func() bool
	// NoGutter disables the automatic 10 DIP transparent padding reserved by
	// Wrap (use when the caller already reserves the gutter explicitly).
	NoGutter bool
}

func (o Options) axes() (vertical, horizontal bool) {
	if !o.Vertical && !o.Horizontal {
		return true, false
	}
	return o.Vertical, o.Horizontal
}

// StyleFor derives the Space-harmonized 3-state scrollbar colors for a theme
// surface. Calling code (such as internal/app/theme.go) can assign this to
// Theme.ScrollbarStyle so both uiscroll and custom canvas bars share one palette.
func StyleFor(accent, text style.Color, dark bool, onPaper bool) ui.ScrollbarStyle {
	base := accent
	if !base.IsSet() || base.A == 0 {
		base = text
	}
	base.A = 255
	var tone style.Color
	var thumbA, hoverA, activeA float32
	if dark {
		// Lift the Space hue toward light neutral so dark chrome & paper bars
		// stay visibly tinted without glowing.
		tone = base.Mix(style.RGB(240, 242, 248), 0.36)
		thumbA, hoverA, activeA = 0.36, 0.64, 0.80
		if onPaper {
			thumbA, hoverA, activeA = 0.30, 0.56, 0.74
		}
	} else {
		// Anchor the Space hue with deep ink so bright hues (yellow, lime, pink)
		// remain legible on light chrome and white paper.
		ink := text
		if !ink.IsSet() || ink.A == 0 {
			ink = style.RGB(31, 35, 41)
		}
		ink.A = 255
		tone = base.Mix(ink, 0.28)
		thumbA, hoverA, activeA = 0.34, 0.62, 0.78
		if onPaper {
			thumbA, hoverA, activeA = 0.28, 0.54, 0.72
		}
	}
	return ui.ScrollbarStyle{
		TrackWidth: Gutter,
		ThumbWidth: ThinWidth,
		MinLength:  MinThumbLength,
		Thumb:      tone.Alpha(thumbA),
		Hover:      tone.Alpha(hoverA),
		Active:     tone.Alpha(activeA),
	}
}

func resolveColors(t *ui.Theme) (thumb, hover, active style.Color) {
	if t == nil {
		t = ui.LightTheme()
	}
	st := t.ScrollbarStyle
	if st.Thumb.IsSet() && st.Hover.IsSet() {
		thumb = t.Resolve(st.Thumb)
		hover = t.Resolve(st.Hover)
		active = hover
		if st.Active.IsSet() {
			active = t.Resolve(st.Active)
		}
		return thumb, hover, active
	}
	derived := StyleFor(t.Accent, t.Text, t.Dark, false)
	return derived.Thumb, derived.Hover, derived.Active
}

// Wrap builds a container holding a ScrollView (native scrollbars disabled,
// transparent 10 DIP scrollbar gutter reserved) plus the unified floating
// scrollbar overlay(s). wrapStyle styles the outer box (e.g., Grow, MaxHeight);
// scrollStyle styles the inner ScrollView (e.g., Padding, Gap).
// The returned Element is the inner ScrollView so callers can chain Label,
// OnKey, FocusGroup, etc.
func Wrap(key string, opts Options, wrapStyle []style.Attr, scrollStyle []style.Attr, children func()) ui.Element {
	v, h := opts.axes()
	state := opts.Track
	if state == nil {
		state = ui.NewScrollState()
	}
	opts.Track = state

	var scrollEl ui.Element
	wrap := ui.Column().Key(key + ":wrap").Style(wrapStyle...)
	wrap.Children(func() {
		sv := ui.ScrollView().Key(key).Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0))
		if v && !h {
			sv.Style(style.Overflow(style.Scroll))
		} else if h && !v {
			sv.Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX))
		} else if v && h {
			sv.Style(style.Overflow(style.ScrollBoth))
		}
		if len(scrollStyle) > 0 {
			sv.Style(scrollStyle...)
		}
		if !opts.NoGutter {
			if v {
				sv.Style(style.PaddingEnd(Gutter))
			}
			if h {
				sv.Style(style.PaddingBottom(Gutter))
			}
		}
		sv.Scrollbars(false).TrackScroll(state)
		sv.Children(children)
		scrollEl = sv
		Attach(sv, opts)
	})
	return scrollEl
}

// Handle lets callers explicitly notify an attached overlay scrollbar when
// user-initiated scrolling bypasses wheelHost.OnScroll (for example, virtual
// mouse-wheel gliding or keyboard page navigation). A zero Handle is a no-op.
type Handle struct {
	notifyV func(dx, dy float32)
	notifyH func(dx, dy float32)
}

// NotifyScroll reveals the vertical and/or horizontal scrollbar for a
// user-initiated scroll delta without modifying the scroll offset.
func (h Handle) NotifyScroll(dx, dy float32) {
	if h.notifyV != nil && dy != 0 {
		h.notifyV(dx, dy)
	}
	if h.notifyH != nil && (dx != 0 || (h.notifyV == nil && dy != 0)) {
		h.notifyH(dx, dy)
	}
}

// Attach disables native scrollbars on scrollEl, tracks its ScrollState, and
// mounts the unified floating overlay scrollbar(s) inside the current parent
// element (which must be the wrapper box matching scrollEl's bounds).
func Attach(scrollEl ui.Element, opts Options) Handle {
	return AttachHost(scrollEl, scrollEl, opts)
}

// AttachHost works like Attach, but listens for wheel events on wheelHost
// instead of scrollEl. Use this for virtual containers like ui.List whose own
// internal x.onScroll callback would be overwritten by scrollEl.OnScroll.
func AttachHost(scrollEl, wheelHost ui.Element, opts Options) Handle {
	v, h := opts.axes()
	state := opts.Track
	if state == nil {
		state = ui.NewScrollState()
	}
	scrollEl.Scrollbars(false).TrackScroll(state)

	var notifyV, notifyH func(dx, dy float32)
	if v {
		notifyV = mountAxis(state, false, h, opts)
	}
	if h {
		notifyH = mountAxis(state, true, v, opts)
	}
	handle := Handle{notifyV: notifyV, notifyH: notifyH}
	// Listen for real user wheel / trackpad gestures without consuming them:
	// MyGo runs non-virtual OnScroll handlers before native ScrollView or
	// virtual List scrolling, so returning false preserves smooth scrolling
	// and outer swipe handlers while ensuring programmatic layout/anchor
	// adjustments never flash the bar.
	wheelHost.OnScroll(func(ev ui.ScrollEvent) bool {
		dx, dy := ev.DX, ev.DY
		if ev.Mods&ui.Shift != 0 && dx == 0 && dy != 0 {
			dx, dy = dy, 0
		}
		handle.NotifyScroll(dx, dy)
		return false
	})
	return handle
}

type axisState struct {
	initialized bool
	lastOffset  float32

	lastScrollAt time.Time
	wasVisible   bool

	hovered  bool
	dragging bool

	empStart  time.Time
	empFrom   float32
	empTarget float32

	dragOriginWindow float32
	dragStartOffset  float32
	dragTravel       float32
	dragReach        float32
}

func (st *axisState) setHot(hot bool, now time.Time) {
	target := float32(0)
	if hot {
		target = 1
	}
	if target == st.empTarget && !st.empStart.IsZero() {
		return
	}
	cur := st.emphasisAt(now, false)
	st.empFrom = cur
	st.empTarget = target
	st.empStart = now
}

func (st *axisState) emphasisAt(now time.Time, reduceMotion bool) float32 {
	if reduceMotion || st.empStart.IsZero() {
		return st.empTarget
	}
	elapsed := now.Sub(st.empStart)
	if elapsed <= 0 {
		return st.empFrom
	}
	if elapsed >= GrowDuration {
		return st.empTarget
	}
	t := float32(elapsed) / float32(GrowDuration)
	t = 1 - (1-t)*(1-t)*(1-t)
	return st.empFrom + (st.empTarget-st.empFrom)*t
}

func (st *axisState) opacityAt(now time.Time, reduceMotion bool) (alpha float32, nextRepaint time.Duration, animate bool) {
	if st.hovered || st.dragging {
		return 1, 0, false
	}
	if st.lastScrollAt.IsZero() {
		return 0, 0, false
	}
	idle := now.Sub(st.lastScrollAt)
	if idle < 0 {
		idle = 0
	}
	if idle < FadeDelay {
		return 1, FadeDelay - idle, false
	}
	if reduceMotion {
		return 0, 0, false
	}
	fadeElapsed := idle - FadeDelay
	if fadeElapsed >= FadeDuration {
		return 0, 0, false
	}
	t := float32(fadeElapsed) / float32(FadeDuration)
	t = 1 - (1-t)*(1-t)
	return max(0, 1-t), 0, true
}

func mountAxis(state *ui.ScrollState, horizontal, hasOtherAxis bool, opts Options) func(dx, dy float32) {
	c := ui.Current()
	st := &axisState{}

	keySuffix := ":vbar"
	if horizontal {
		keySuffix = ":hbar"
	}

	readOffset := func() (off, maxOff float32) {
		if horizontal {
			return state.X(), state.MaxX()
		}
		return state.Y(), state.MaxY()
	}

	enabled := func() bool {
		if opts.EnabledFn != nil && !opts.EnabledFn() {
			return false
		}
		if !horizontal && opts.VerticalEnabledFn != nil && !opts.VerticalEnabledFn() {
			return false
		}
		_, maxOff := readOffset()
		return maxOff > 0.5
	}

	insetsOf := func() style.Edges {
		if opts.InsetsFn != nil {
			return opts.InsetsFn()
		}
		return opts.Insets
	}

	bar := ui.Box().Key("uiscroll"+keySuffix).Style(style.Position(style.Absolute), style.Cursor(style.CursorDefault))
	if horizontal {
		bar.Style(
			style.Height(Gutter),
			style.Left(func() float32 { return insetsOf().Left }),
			style.Right(func() float32 {
				r := insetsOf().Right
				if hasOtherAxis && state.MaxY() > 0.5 {
					r += Gutter
				}
				return r
			}),
			style.Bottom(func() float32 { return insetsOf().Bottom }),
		)
	} else {
		bar.Style(
			style.Width(Gutter),
			style.Top(func() float32 { return insetsOf().Top }),
			style.Bottom(func() float32 {
				b := insetsOf().Bottom
				if hasOtherAxis && state.MaxX() > 0.5 {
					b += Gutter
				}
				return b
			}),
			style.Right(func() float32 { return insetsOf().Right }),
		)
	}
	bar.PassThrough(func() bool { return !enabled() })

	// Repaint the thumb smoothly when offset changes while the bar is visible
	// (e.g., during wheel inertia or dragging), without summoning the bar on
	// programmatic layout reflows or initial reading-position restores.
	ui.Effect(func() {
		off, maxOff := readOffset()
		if opts.EnabledFn != nil {
			opts.EnabledFn()
		}
		if !horizontal && opts.VerticalEnabledFn != nil {
			opts.VerticalEnabledFn()
		}
		if !st.initialized {
			st.initialized = true
			st.lastOffset = off
			return
		}
		if maxOff <= 0.5 {
			st.lastOffset = off
			return
		}
		if abs32(off-st.lastOffset) > 0.25 {
			st.lastOffset = off
			if st.wasVisible || st.hovered || st.dragging {
				st.lastScrollAt = c.Now()
				bar.Repaint()
			}
		}
	})

	notifyScroll := func(_, _ float32) {
		if !enabled() {
			return
		}
		st.lastScrollAt = c.Now()
		bar.Repaint()
	}

	bar.OnHover(func(in bool) {
		if !enabled() && !st.dragging {
			if st.hovered {
				st.hovered = false
				st.setHot(false, c.Now())
				bar.Repaint()
			}
			return
		}
		now := c.Now()
		st.hovered = in
		if !in && !st.dragging {
			// Give the user the standard hold window after leaving the scrollbar.
			st.lastScrollAt = now
		}
		st.setHot(st.hovered || st.dragging, now)
		bar.Repaint()
	})

	bar.OnScroll(func(ev ui.ScrollEvent) bool {
		if !enabled() {
			return false
		}
		if horizontal {
			dx := ev.DX
			if dx == 0 {
				dx = ev.DY
			}
			if dx == 0 {
				return false
			}
			cur := state.X()
			next := clamp32(cur+dx, 0, state.MaxX())
			if abs32(next-cur) < 0.1 {
				return false
			}
			state.ScrollTo(next, state.Y())
			notifyScroll(dx, 0)
			return true
		}
		if ev.DY == 0 {
			return false
		}
		cur := state.Y()
		next := clamp32(cur+ev.DY, 0, state.MaxY())
		if abs32(next-cur) < 0.1 {
			return false
		}
		state.ScrollTo(state.X(), next)
		notifyScroll(0, ev.DY)
		return true
	})

	computeThumb := func(bounds ui.Rect) (thumbStart, thumbLen, travel, reach float32, ok bool) {
		off, maxOff := readOffset()
		if maxOff <= 0.5 {
			return 0, 0, 0, 0, false
		}
		trackLen := bounds.H
		if horizontal {
			trackLen = bounds.W
		}
		inner := trackLen - 2*endInset
		if inner <= 0 {
			return 0, 0, 0, 0, false
		}
		viewLen := trackLen
		contentLen := viewLen + maxOff
		thumbLen = min(max(inner*viewLen/max(contentLen, 1), MinThumbLength), inner)
		travel = inner - thumbLen
		frac := float32(0)
		if maxOff > 0 {
			frac = clamp32(off/maxOff, 0, 1)
		}
		thumbStart = endInset + travel*frac
		return thumbStart, thumbLen, travel, maxOff, true
	}

	bar.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button != 0 {
			return
		}
		bounds := bar.LayoutBounds()
		switch ev.Kind {
		case ui.PointerPress:
			if !enabled() {
				return
			}
			thumbStart, thumbLen, travel, reach, ok := computeThumb(bounds)
			if !ok || travel <= 0 {
				return
			}
			now := c.Now()
			st.dragging = true
			st.setHot(true, now)
			st.dragTravel = travel
			st.dragReach = reach
			pos := ev.Y
			winPos := ev.Window.Y
			if horizontal {
				pos = ev.X
				winPos = ev.Window.X
			}
			curOff, _ := readOffset()
			if pos >= thumbStart-2 && pos <= thumbStart+thumbLen+2 {
				st.dragOriginWindow = winPos
				st.dragStartOffset = curOff
			} else if travel > 0 {
				// Click on track jumps thumb center to the pointer and starts dragging.
				targetStart := clamp32(pos-thumbLen/2-endInset, 0, travel)
				targetOff := targetStart / travel * reach
				st.dragOriginWindow = winPos
				st.dragStartOffset = targetOff
				if horizontal {
					state.ScrollTo(targetOff, state.Y())
				} else {
					state.ScrollTo(state.X(), targetOff)
				}
			}
			bar.Repaint()
		case ui.PointerMove:
			if !st.dragging || st.dragTravel <= 0 {
				return
			}
			winPos := ev.Window.Y
			if horizontal {
				winPos = ev.Window.X
			}
			delta := winPos - st.dragOriginWindow
			targetOff := clamp32(st.dragStartOffset+delta/st.dragTravel*st.dragReach, 0, st.dragReach)
			if horizontal {
				state.ScrollTo(targetOff, state.Y())
			} else {
				state.ScrollTo(state.X(), targetOff)
			}
			bar.Repaint()
		case ui.PointerRelease, ui.PointerCancel:
			if !st.dragging {
				return
			}
			now := c.Now()
			st.dragging = false
			st.lastScrollAt = now
			st.setHot(st.hovered, now)
			bar.Repaint()
		}
	})

	bar.Draw(func(p *ui.Painter, r ui.Rect) {
		if !enabled() {
			return
		}
		now := p.Now()
		reduce := c.Preferences().ReduceMotion
		alpha, nextRepaint, animAlpha := st.opacityAt(now, reduce)
		if alpha <= 0.005 {
			st.wasVisible = false
			return
		}
		st.wasVisible = true

		thumbStart, thumbLen, _, _, ok := computeThumb(r)
		if !ok {
			return
		}

		emp := st.emphasisAt(now, reduce)
		animEmp := !reduce && !st.empStart.IsZero() && now.Sub(st.empStart) < GrowDuration
		width := ThinWidth + (ThickWidth-ThinWidth)*emp

		thumbC, hoverC, activeC := resolveColors(p.Theme())
		targetC := hoverC
		if st.dragging {
			targetC = activeC
		}
		col := mixColor(thumbC, targetC, emp)
		col = scaleAlpha(col, alpha)

		var pill ui.Rect
		if horizontal {
			pill = ui.Rect{
				X: r.X + thumbStart,
				Y: r.Y + r.H - edgeInset - width,
				W: thumbLen,
				H: width,
			}
		} else {
			pill = ui.Rect{
				X: r.X + r.W - edgeInset - width,
				Y: r.Y + thumbStart,
				W: width,
				H: thumbLen,
			}
		}
		p.Fill(pill, col, width/2)

		if animAlpha || animEmp {
			p.RepaintNext()
		} else if nextRepaint > 0 {
			p.RepaintAfter(nextRepaint)
		}
	})
	return notifyScroll
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func clamp32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func mixColor(a, b style.Color, t float32) style.Color {
	t = clamp32(t, 0, 1)
	lerp := func(x, y uint8) uint8 {
		return uint8(math.Round(float64(x) + (float64(y)-float64(x))*float64(t)))
	}
	return style.Color{
		R: lerp(a.R, b.R),
		G: lerp(a.G, b.G),
		B: lerp(a.B, b.B),
		A: lerp(a.A, b.A),
	}
}

func scaleAlpha(c style.Color, factor float32) style.Color {
	factor = clamp32(factor, 0, 1)
	c.A = uint8(math.Round(float64(c.A) * float64(factor)))
	return c
}

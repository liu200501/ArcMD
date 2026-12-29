package editor

import (
	"math"
	"time"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	"github.com/egoist/mygo/ui"
)

// scrollGlideState drives damped, interruptible viewport scrolling for
// typewriter mode, caret edge reveals, find-match jumps, footnote hops,
// and touch fling inertia.
type scrollGlideState struct {
	active  bool
	wheel   bool
	fling   bool
	to      float32
	vel     float32
	lastY   float32
	pending float32
	tau     float64
	at      time.Time
}

const (
	touchFlingDecel   = 0.998
	touchFlingStopVel = float32(20)
)

func (e *Editor) stopScrollGlide() {
	e.scrollGlide = scrollGlideState{}
	e.mount.cancelWheelWarmup()
}

// Native wheel glides stop whenever shaping reanchors a virtual page. Use
// the editor's reflow-aware glide for vertical mouse notches on these pages.
// A precise trackpad already supplies its own motion and momentum.
func (e *Editor) scrollVirtualPage(ev canvasinput.Event) bool {
	s := &e.scrollGlide
	if ev.Precise {
		if s.wheel {
			e.stopScrollGlide()
		}
		return false
	}
	if ev.DY == 0 || ev.DX != 0 || ev.Mods&(ui.Cmd|ui.Ctrl|ui.Shift) != 0 || !e.shouldVirtualize() || e.dragging {
		return false
	}
	y := e.Scroll.Y()
	base := y
	refY := y
	if s.active && s.wheel {
		refY = s.pending
	}
	if s.active && s.wheel && (s.to-refY)*ev.DY > 0 {
		base = s.to
	}
	target := min(max(0, base+ev.DY), e.Scroll.MaxY())
	if target == y {
		if s.wheel {
			e.stopScrollGlide()
		}
		return false
	}
	e.setScrollGlide(target, .045, true)
	return true
}

// glideScrollTo smoothly moves e.Scroll.Y() toward wantY with exponential time
// constant tau (in seconds). Any manual wheel/trackpad scroll or drag-edge
// selection scroll cancels the glide immediately on the next frame.
func (e *Editor) glideScrollTo(wantY float32, tau float64) {
	e.setScrollGlide(wantY, tau, false)
}

func (e *Editor) setScrollGlide(wantY float32, tau float64, wheel bool) {
	c := ui.Current()
	wantY = max(0, wantY)
	e.outlineState.jump = outlineJump{}
	s := &e.scrollGlide
	if c.Preferences().ReduceMotion || math.Abs(float64(wantY-e.Scroll.Y())) < 0.75 {
		e.Scroll.SetY(wantY)
		e.stopScrollGlide()
		return
	}
	if !wheel {
		e.mount.cancelWheelWarmup()
	}
	s.wheel = wheel
	s.fling = false
	s.vel = 0
	if !s.active {
		// Take an immediate responsive step on the trigger frame so keyboard
		// navigation feels zero-latency while easing the remaining distance.
		next := e.Scroll.Y() + (wantY-e.Scroll.Y())*0.28
		e.Scroll.SetY(next)
		s.pending = next
		s.lastY = e.Scroll.Y()
		s.at = c.Now()
	}
	s.to = wantY
	s.tau = tau
	s.active = true
	e.startScrollLoop()
}

// startTouchFling coasts e.Scroll.Y() from an initial touch release velocity
// (in DIP/s, positive scrolls downward) using exponential velocity decay.
func (e *Editor) startTouchFling(velY float32) {
	c := ui.Current()
	e.outlineState.jump = outlineJump{}
	e.stopScrollGlide()
	maxY := e.Scroll.MaxY()
	if maxY <= 0 && e.outlineState.scrollMax > 0 {
		maxY = e.outlineState.scrollMax
	}
	if c.Preferences().ReduceMotion || abs32(velY) < 80 || maxY <= 0 {
		return
	}
	curY := e.Scroll.Y()
	if (velY < 0 && curY <= 0) || (velY > 0 && curY >= maxY) {
		return
	}
	e.scrollGlide = scrollGlideState{
		active:  true,
		fling:   true,
		to:      curY,
		vel:     velY,
		lastY:   curY,
		pending: curY,
		at:      c.Now(),
	}
	e.startScrollLoop()
}

// stopTouchFling stops an active touch inertia fling in place and reports
// whether a fling was running.
func (e *Editor) stopTouchFling() bool {
	s := &e.scrollGlide
	if !s.active || !s.fling {
		return false
	}
	e.stopScrollGlide()
	return true
}

func (e *Editor) stepScrollGlide() {
	c := ui.Current()
	s := &e.scrollGlide
	if !s.active {
		return
	}
	if c.Preferences().ReduceMotion {
		wasFling := s.fling
		if !wasFling {
			e.Scroll.SetY(max(0, s.to))
		}
		e.stopScrollGlide()
		if wasFling && e.phone && e.Anchor != e.Caret {
			e.invalidate()
		}
		return
	}
	curY := e.Scroll.Y()
	if e.dragging || (math.Abs(float64(curY-s.lastY)) > 0.75 && math.Abs(float64(curY-s.pending)) > 0.75) {
		wasFling := s.fling
		e.stopScrollGlide()
		if wasFling && e.phone && e.Anchor != e.Caret {
			e.invalidate()
		}
		return
	}
	now := c.Now()
	dt := now.Sub(s.at).Seconds()
	if dt <= 0 {
		return
	}
	if s.fling {
		if dt > 0.05 {
			dt = 0.05
		}
		s.at = now
		baseY := curY
		if math.Abs(float64(curY-s.lastY)) <= 0.75 && math.Abs(float64(s.pending-curY)) > 0.75 {
			baseY = s.pending
		}
		factor := float32(math.Pow(touchFlingDecel, dt*1000))
		k := float32(-math.Log(touchFlingDecel) * 1000)
		dy := s.vel * (1 - factor) / k
		nextVel := s.vel * factor
		maxY := e.Scroll.MaxY()
		if maxY <= 0 && e.outlineState.scrollMax > 0 {
			maxY = e.outlineState.scrollMax
		}
		next := min(max(0, baseY+dy), maxY)
		e.Scroll.SetY(next)
		s.to = next
		s.pending = next
		s.lastY = curY
		s.vel = nextVel
		if next != baseY {
			e.notifyScrollbars(0, next-baseY)
		}
		hitEdge := (dy < 0 && next <= 0) || (dy > 0 && next >= maxY)
		if abs32(nextVel) < touchFlingStopVel || hitEdge {
			e.stopScrollGlide()
			if e.phone && e.Anchor != e.Caret {
				e.invalidate()
			}
		}
		return
	}
	if dt > 0.25 {
		dt = 0.25
	}
	s.at = now
	tau := s.tau
	if tau <= 0 {
		tau = 0.045
	}
	alpha := 1 - float32(math.Exp(-dt/tau))
	baseY := curY
	if math.Abs(float64(curY-s.lastY)) <= 0.75 && math.Abs(float64(s.pending-curY)) > 0.75 {
		baseY = s.pending
	}
	next := baseY + (s.to-baseY)*alpha
	e.Scroll.SetY(next)
	s.pending = next
	if math.Abs(float64(s.to-next)) < 0.5 {
		e.Scroll.SetY(s.to)
		e.stopScrollGlide()
		return
	}
	s.lastY = curY
}

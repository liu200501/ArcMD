package editor

import (
	"math"
	"time"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	"github.com/egoist/mygo/ui"
)

// scrollGlideState drives damped, interruptible viewport scrolling for
// typewriter mode, caret edge reveals, find-match jumps, and footnote hops.
type scrollGlideState struct {
	active  bool
	wheel   bool
	to      float32
	lastY   float32
	pending float32
	tau     float64
	at      time.Time
}

// Native wheel glides stop whenever shaping reanchors a virtual page. Use
// the editor's reflow-aware glide for vertical mouse notches on these pages.
// A precise trackpad already supplies its own motion and momentum.
func (e *Editor) scrollVirtualPage(ev canvasinput.Event) bool {
	s := &e.scrollGlide
	if ev.Precise {
		if s.wheel {
			s.active, s.wheel = false, false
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
			s.active, s.wheel = false, false
		}
		return false
	}
	e.glideScrollTo(target, .045)
	s.wheel = s.active
	return true
}

// glideScrollTo smoothly moves e.Scroll.Y() toward wantY with exponential time
// constant tau (in seconds). Any manual wheel/trackpad scroll or drag-edge
// selection scroll cancels the glide immediately on the next frame.
func (e *Editor) glideScrollTo(wantY float32, tau float64) {
	c := ui.Current()
	wantY = max(0, wantY)
	e.outlineState.jump = outlineJump{}
	s := &e.scrollGlide
	s.wheel = false
	if c.Preferences().ReduceMotion || math.Abs(float64(wantY-e.Scroll.Y())) < 0.75 {
		e.Scroll.SetY(wantY)
		s.active = false
		return
	}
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

func (e *Editor) stepScrollGlide() {
	c := ui.Current()
	s := &e.scrollGlide
	if !s.active {
		return
	}
	if c.Preferences().ReduceMotion {
		e.Scroll.SetY(max(0, s.to))
		s.active = false
		return
	}
	curY := e.Scroll.Y()
	if e.dragging || (math.Abs(float64(curY-s.lastY)) > 0.75 && math.Abs(float64(curY-s.pending)) > 0.75) {
		s.active = false
		return
	}
	now := c.Now()
	dt := now.Sub(s.at).Seconds()
	if dt <= 0 {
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
		s.pending = s.to
		s.lastY = curY
		s.active = false
		return
	}
	s.lastY = curY
}

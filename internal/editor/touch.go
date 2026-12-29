package editor

import (
	"fmt"
	"math"
	"runtime"
	"time"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// editorTextInput adapts Editor to ui.TextInputClient and ui.TextInputOptions so
// phone browsing, explicit range selection, and read-only views can suppress the
// Android soft keyboard and native ActionMode without affecting desktop behavior.
type editorTextInput struct{ *Editor }

var (
	_ ui.TextInputClient          = editorTextInput{}
	_ ui.TextInputSelectionSetter = editorTextInput{}
	_ ui.TextInputOptions         = editorTextInput{}
)

func (t editorTextInput) NoInputMethod() bool { return false }

func (t editorTextInput) ReadOnly() bool { return t.Editor.suppressSoftKeyboard() }

// Command hides edit-menu queries on phone so mygo never displays a second
// native ActionMode alongside ArcMD's phoneSelectionBar, and bridges Android's
// native caret-handle/second-tap menu query into openCaretMenu.
func (t editorTextInput) Command(name string, run bool) bool {
	if t.phone && !run {
		if name == "paste" {
			if t.touch.suppressNextCaretMenu {
				t.clearCaretMenuSuppress()
				return false
			}
			now := t.touchNow()
			if !t.touch.lastNonTapAt.IsZero() && !now.IsZero() {
				if dt := now.Sub(t.touch.lastNonTapAt); dt >= 0 && dt < touchPostScrollMenuSuppress {
					return false
				}
				t.touch.lastNonTapAt = time.Time{}
			}
			if !t.Editor.ReadOnly && t.focused && t.Anchor == t.Caret && t.touch.imeAllowed &&
				!t.touch.scrolling() && t.touch.phase != touchHandleDrag && !t.touch.caretMenu {
				t.openCaretMenu()
				t.invalidate()
			}
		}
		return false
	}
	return t.Editor.Command(name, run)
}

func (e *Editor) suppressSoftKeyboard() bool {
	return e.phone && (e.ReadOnly || !e.touch.imeAllowed)
}

type touchPhase uint8

const (
	touchIdle touchPhase = iota
	touchPending
	touchScrollDocY
	touchScrollCodeX
	touchHandleDrag
)

const (
	// touchSlopDIP matches mygo's touch slop so the framework cancels its
	// long-press timer before the editor transitions into a scroll gesture.
	touchSlopDIP                float32 = 8
	touchHandleRadius           float32 = 9
	touchHandleReach            float32 = 22
	touchClickChainWindow               = 320 * time.Millisecond
	touchClickChainDist         float32 = 24
	touchPostScrollMenuSuppress         = 60 * time.Millisecond
)

type touchVelSample struct {
	tSec float64
	y    float32
}

// touchMoveUndo snapshots state before each touch move so synthetic (0, 0) or
// off-screen sentinel moves emitted by mygo immediately before PointerCancel
// (internal/mobile/surface.go:500, ui/touch.go:732-743) can be rolled back.
type touchMoveUndo struct {
	valid   bool
	win     ui.Point
	docY    float32
	codeID  string
	codeX   float32
	codeY   float32
	imageID string
	imageY  float32
	anchor  int
	caret   int
	hasSel  bool
}

type touchState struct {
	phase                   touchPhase
	replaying               bool
	imeAllowed              bool
	tapWantsIME             bool
	caretMenu               bool
	caretCanPaste           bool
	clickOffset             int
	clickOffsetWin          ui.Point
	clickOffsetAtMs         float64
	clickOffsetTime         time.Time
	clickOffsetMono         bool
	stoppedFling            bool
	suppressImageClick      bool
	fromImage               bool
	fromHandle              bool
	lastInnerOnly           bool
	hadSelPill              bool
	hadCaretMenu            bool
	suppressNextCaretMenu   bool
	suppressCaretMenuSeq    uint64
	suppressCaretMenuCancel func()
	lastNonTapAt            time.Time
	mouseForward            bool
	imageID                 string
	codeID                  string
	codeStartX              float32
	downEv                  canvasinput.Event
	downClicks              int
	downEventTime           float64
	downTime                time.Time
	downWin                 ui.Point
	lastWin                 ui.Point
	lockWin                 ui.Point
	lastDownDoc             ui.Point
	handleEnd               bool

	velRing  [12]touchVelSample
	velHead  int
	velCount int
	velMono  bool
	undo     touchMoveUndo
}

func (st *touchState) active() bool { return st.phase != touchIdle }

func (st *touchState) scrolling() bool {
	return st.phase == touchScrollDocY || st.phase == touchScrollCodeX
}

func (st *touchState) resetGesture() {
	st.phase = touchIdle
	st.stoppedFling = false
	st.fromImage = false
	st.fromHandle = false
	st.lastInnerOnly = false
	st.hadSelPill = false
	st.hadCaretMenu = false
	st.imageID = ""
	st.codeID = ""
	st.codeStartX = 0
	st.downEv = canvasinput.Event{}
	st.downClicks = 0
	st.downEventTime = 0
	st.downTime = time.Time{}
	st.downWin = ui.Point{}
	st.lastWin = ui.Point{}
	st.lockWin = ui.Point{}
	st.handleEnd = false
	st.velHead = 0
	st.velCount = 0
	st.velMono = false
	st.undo = touchMoveUndo{}
}

func (st *touchState) clickOffsetMatches(win ui.Point, evTimeMs float64, fallback time.Time) bool {
	if st.clickOffset <= 0 {
		return false
	}
	dx, dy := win.X-st.clickOffsetWin.X, win.Y-st.clickOffsetWin.Y
	if dx*dx+dy*dy > touchClickChainDist*touchClickChainDist {
		return false
	}
	if st.clickOffsetMono && evTimeMs > 0 {
		dtMs := evTimeMs - st.clickOffsetAtMs
		return dtMs >= 0 && dtMs <= float64(touchClickChainWindow/time.Millisecond)
	}
	if !st.clickOffsetTime.IsZero() && !fallback.IsZero() {
		dt := fallback.Sub(st.clickOffsetTime)
		return dt >= 0 && dt <= touchClickChainWindow
	}
	return true
}

func (st *touchState) normalizeClicks(raw int, downWin ui.Point, downEventTime float64, downTime time.Time, upWin ui.Point, upEventTime float64, upTime time.Time) int {
	if raw <= st.clickOffset || !st.clickOffsetMatches(downWin, downEventTime, downTime) {
		st.clickOffset = 0
		return max(1, raw)
	}
	if !isCancelSentinel(upWin) {
		st.clickOffsetWin = upWin
	}
	st.clickOffsetMono = upEventTime > 0
	st.clickOffsetAtMs = upEventTime
	st.clickOffsetTime = upTime
	return max(1, raw-st.clickOffset)
}

func (st *touchState) recordNonTapClicks(raw int, win ui.Point, evTimeMs float64, fallback time.Time) {
	if raw <= 0 {
		return
	}
	st.clickOffset = raw
	if !isCancelSentinel(win) {
		st.clickOffsetWin = win
	}
	st.clickOffsetMono = evTimeMs > 0
	st.clickOffsetAtMs = evTimeMs
	st.clickOffsetTime = fallback
}

func isCancelSentinel(p ui.Point) bool {
	return abs32(p.X) >= 1e5 || abs32(p.Y) >= 1e5 ||
		math.IsNaN(float64(p.X)) || math.IsNaN(float64(p.Y))
}

func slopAnchor(down, delta float32) float32 {
	if abs32(delta) <= touchSlopDIP {
		return down + delta
	}
	if delta > 0 {
		return down + touchSlopDIP
	}
	return down - touchSlopDIP
}

func (st *touchState) recordVel(y float32, evTimeMs float64, fallback time.Time) {
	if st.velCount == 0 {
		st.velMono = evTimeMs > 0
	}
	var tSec float64
	if st.velMono {
		if evTimeMs <= 0 {
			return
		}
		tSec = evTimeMs / 1000.0
	} else {
		if fallback.IsZero() {
			return
		}
		tSec = float64(fallback.UnixNano()) / 1e9
	}
	if st.velCount > 0 {
		prevIdx := (st.velHead - 1 + len(st.velRing)) % len(st.velRing)
		if tSec <= st.velRing[prevIdx].tSec {
			st.velRing[prevIdx].y = y
			return
		}
	}
	st.velRing[st.velHead] = touchVelSample{tSec: tSec, y: y}
	st.velHead = (st.velHead + 1) % len(st.velRing)
	if st.velCount < len(st.velRing) {
		st.velCount++
	}
}

func (st *touchState) velocityY(nowMs float64, fallback time.Time) float32 {
	if st.velCount < 2 {
		return 0
	}
	newestIdx := (st.velHead - 1 + len(st.velRing)) % len(st.velRing)
	newest := st.velRing[newestIdx]
	nowSec := newest.tSec
	cutoff := 0.04
	if st.velMono {
		if nowMs > 0 {
			nowSec = nowMs / 1000.0
		}
	} else {
		cutoff = 0.10
		if !fallback.IsZero() {
			nowSec = float64(fallback.UnixNano()) / 1e9
		}
	}
	if nowSec-newest.tSec > cutoff {
		return 0
	}
	const horizon = 0.10
	prev := newest
	oldest := newest
	for i := 1; i < st.velCount; i++ {
		idx := (newestIdx - i + len(st.velRing)) % len(st.velRing)
		sample := st.velRing[idx]
		if newest.tSec-sample.tSec > horizon || prev.tSec-sample.tSec > cutoff {
			break
		}
		oldest = sample
		prev = sample
	}
	dt := newest.tSec - oldest.tSec
	if dt < 0.001 {
		return 0
	}
	vel := max(float32(-6000), min(float32(6000), -(newest.y-oldest.y)/float32(dt)))
	if abs32(vel) < 80 {
		return 0
	}
	return vel
}

var touchStrictPointerSource = runtime.GOOS == "android"

func (e *Editor) isTouchPointer(ptr ui.PointerType) bool {
	return ptr == ui.PointerTouch || (e.phone && !touchStrictPointerSource && ptr == ui.PointerMouse)
}

func (e *Editor) isTouchInput(ev canvasinput.Event) bool {
	return e.isTouchPointer(ev.Pointer)
}

func (e *Editor) touchWindowPoint(ev canvasinput.Event) ui.Point {
	if ev.HasWindow || ev.Window != (ui.Point{}) {
		return ev.Window
	}
	if e.mount != nil && e.mount.surface.Valid() {
		b := e.surfaceBounds(e.mount.surface)
		return ui.Point{X: b.X + ev.X, Y: b.Y + ev.Y}
	}
	return ui.Point{X: ev.X, Y: ev.Y}
}

func (e *Editor) captureTouchMoveUndo(win ui.Point, captureSel bool) {
	u := touchMoveUndo{
		valid:   true,
		win:     win,
		docY:    e.Scroll.Y(),
		codeID:  e.touch.codeID,
		imageID: e.touch.imageID,
		anchor:  e.Anchor,
		caret:   e.Caret,
		hasSel:  captureSel,
	}
	if u.codeID != "" {
		u.codeX = e.codeScrollX[u.codeID]
		u.codeY = e.codeScrollY[u.codeID]
	}
	if u.imageID != "" {
		u.imageY = e.imageScrollY[u.imageID]
	}
	e.touch.undo = u
}

func (e *Editor) rollbackSyntheticCancelMove(win ui.Point) {
	u := e.touch.undo
	if !u.valid || u.win != (ui.Point{}) || win != (ui.Point{}) {
		return
	}
	if e.Scroll.Y() != u.docY {
		e.Scroll.SetY(u.docY)
	}
	if u.codeID != "" {
		if e.codeScrollX != nil {
			e.codeScrollX[u.codeID] = u.codeX
		}
		if e.codeScrollY != nil {
			e.codeScrollY[u.codeID] = u.codeY
		}
	}
	if u.imageID != "" && e.imageScrollY != nil {
		e.imageScrollY[u.imageID] = u.imageY
	}
	if u.hasSel && (e.Anchor != u.anchor || e.Caret != u.caret) {
		e.SetSelection(u.anchor, u.caret)
	}
}

func (e *Editor) clearCaretMenu() bool {
	was := e.touch.caretMenu
	e.touch.caretMenu = false
	e.touch.caretCanPaste = false
	return was
}

func (e *Editor) clearCaretMenuSuppress() {
	e.touch.suppressNextCaretMenu = false
	e.touch.suppressCaretMenuSeq++
	if cancel := e.touch.suppressCaretMenuCancel; cancel != nil {
		e.touch.suppressCaretMenuCancel = nil
		cancel()
	}
}

func (e *Editor) armCaretMenuSuppress() {
	e.clearCaretMenuSuppress()
	if e.services == nil {
		return
	}
	e.touch.suppressNextCaretMenu = true
	seq := e.touch.suppressCaretMenuSeq
	e.touch.suppressCaretMenuCancel = e.services.After(0, func() {
		if e.touch.suppressCaretMenuSeq != seq {
			return
		}
		e.touch.suppressNextCaretMenu = false
		e.touch.suppressCaretMenuCancel = nil
	})
}

func (e *Editor) touchNow() time.Time {
	if e.services != nil {
		return e.services.Now()
	}
	return time.Time{}
}

func (e *Editor) beginTouchPending(win ui.Point, evTimeMs float64, fallback time.Time, clicks int, codeID, imageID string, stopped bool) {
	hadSelPill := e.phoneSelectionBarVisible()
	hadCaretMenu := e.touch.caretMenu
	e.clearCaretMenu()
	e.clearCaretMenuSuppress()
	e.touch.resetGesture()
	e.touch.phase = touchPending
	e.touch.stoppedFling = stopped
	e.touch.fromImage = imageID != ""
	e.touch.imageID = imageID
	e.touch.codeID = codeID
	e.touch.downClicks = clicks
	e.touch.downEventTime = evTimeMs
	e.touch.downTime = fallback
	e.touch.downWin = win
	e.touch.lastWin = win
	e.touch.lockWin = win
	e.touch.hadSelPill = hadSelPill
	e.touch.hadCaretMenu = hadCaretMenu
	e.touch.recordVel(win.Y, evTimeMs, fallback)
}

func (e *Editor) crossTouchSlop(win ui.Point, evTimeMs float64, fallback time.Time, allowCodeX bool) bool {
	dx, dy := win.X-e.touch.downWin.X, win.Y-e.touch.downWin.Y
	if dx*dx+dy*dy < touchSlopDIP*touchSlopDIP {
		e.touch.lastWin = win
		e.touch.recordVel(win.Y, evTimeMs, fallback)
		return false
	}
	e.clearCaretMenu()
	e.clearCaretMenuSuppress()
	e.touch.recordVel(win.Y, evTimeMs, fallback)
	if allowCodeX && abs32(dx) > abs32(dy)*1.2 && e.touch.codeID != "" {
		if idx, ok := e.rowIDs[e.touch.codeID]; ok {
			_, _, availW, contentW, scrollX, noWrap := e.codeScrollFor(*e.indexedRow(idx))
			if noWrap && contentW > availW+1 {
				lockX := slopAnchor(e.touch.downWin.X, dx)
				e.touch.lockWin = ui.Point{X: lockX, Y: win.Y}
				e.touch.lastWin = win
				e.touch.phase = touchScrollCodeX
				e.touch.codeStartX = scrollX
				e.setCodeScrollX(e.touch.codeID, scrollX-(win.X-lockX), contentW-availW)
				if e.touch.hadSelPill {
					e.invalidate()
				}
				return true
			}
		}
	}
	anchorY := slopAnchor(e.touch.downWin.Y, dy)
	e.touch.lockWin = ui.Point{X: win.X, Y: anchorY}
	e.touch.lastWin = win
	e.touch.phase = touchScrollDocY
	if e.touch.fromImage {
		e.touch.suppressImageClick = true
	}
	if stepY := -(win.Y - anchorY); stepY != 0 {
		e.applyTouchVerticalScroll(stepY)
	}
	if e.touch.hadSelPill {
		e.invalidate()
	}
	return true
}

func (e *Editor) finishTouchDocScroll(win ui.Point, evTimeMs float64, fallback time.Time, hadSelPill bool) {
	if !isCancelSentinel(win) {
		if stepY := -(win.Y - e.touch.lastWin.Y); stepY != 0 {
			e.applyTouchVerticalScroll(stepY)
			e.touch.recordVel(win.Y, evTimeMs, fallback)
		}
	}
	innerOnly := e.touch.lastInnerOnly
	velY := e.touch.velocityY(evTimeMs, fallback)
	e.touch.resetGesture()
	if !innerOnly && velY != 0 {
		e.startTouchFling(velY)
	}
	if hadSelPill && !e.scrollGlide.active {
		e.invalidate()
	}
}

func (e *Editor) enterTouchSelectionMode() {
	if e.phone && e.Anchor != e.Caret {
		e.UnmarkText()
		e.touch.imeAllowed = false
	}
}

func (e *Editor) beginTouchHandleDrag(endHandle bool, clicks int, win ui.Point) {
	hadSelPill := e.phoneSelectionBarVisible()
	e.clearCaretMenu()
	e.clearCaretMenuSuppress()
	e.touch.resetGesture()
	e.touch.phase = touchHandleDrag
	e.touch.handleEnd = endHandle
	e.touch.downClicks = clicks
	if !isCancelSentinel(win) {
		e.touch.lastWin = win
	}
	e.touch.hadSelPill = hadSelPill
	lo, hi := min(e.Anchor, e.Caret), max(e.Anchor, e.Caret)
	if endHandle {
		e.SetSelection(lo, hi)
	} else {
		e.SetSelection(hi, lo)
	}
	e.dragging = false
	e.reveal = false
}

func (e *Editor) handleTouchInput(ev canvasinput.Event, read func() string, write func(string), open func(string)) bool {
	if e.touch.replaying {
		return false
	}
	switch ev.Kind {
	case canvasinput.PointerDown:
		if ev.Button != 0 || !e.isTouchInput(ev) {
			return false
		}
		e.touch.lastDownDoc = ui.Point{X: ev.X, Y: ev.Y}
		e.outlineState.jump = outlineJump{}
		stopped := e.stopTouchFling()
		downWin := e.touchWindowPoint(ev)
		if !stopped && e.phone && e.Anchor != e.Caret && (ev.Clicks <= 1 || (e.touch.clickOffsetMatches(downWin, ev.EventTime, ev.Time) && ev.Clicks == e.touch.clickOffset+1)) && e.suppressSoftKeyboard() {
			if endHandle, ok := e.touchHandleAt(ev.X, ev.Y); ok {
				e.beginTouchHandleDrag(endHandle, ev.Clicks, downWin)
				return true
			}
		}
		// Route all primary touch presses (including Clicks >= 2) through touchPending
		// so rapid consecutive swipes always scroll instead of selecting text.
		e.beginTouchPending(e.touchWindowPoint(ev), ev.EventTime, ev.Time, ev.Clicks, e.codeCardAt(ev.X, ev.Y), "", stopped)
		e.touch.downEv = ev
		return true

	case canvasinput.PointerMove:
		if !e.touch.active() {
			return false
		}
		if ev.Button < 0 {
			return true
		}
		win := e.touchWindowPoint(ev)
		if isCancelSentinel(win) {
			return true
		}
		e.captureTouchMoveUndo(win, e.touch.phase == touchHandleDrag)
		switch e.touch.phase {
		case touchHandleDrag:
			e.touch.lastWin = win
			e.updateTouchHandleDrag(ev.X, ev.Y)
		case touchPending:
			e.crossTouchSlop(win, ev.EventTime, ev.Time, true)
		case touchScrollCodeX:
			e.touch.lastWin = win
			if idx, ok := e.rowIDs[e.touch.codeID]; ok {
				_, _, availW, contentW, _, noWrap := e.codeScrollFor(*e.indexedRow(idx))
				if noWrap && contentW > availW+1 {
					e.setCodeScrollX(e.touch.codeID, e.touch.codeStartX-(win.X-e.touch.lockWin.X), contentW-availW)
				}
			}
		case touchScrollDocY:
			stepY := -(win.Y - e.touch.lastWin.Y)
			e.touch.lastWin = win
			e.touch.recordVel(win.Y, ev.EventTime, ev.Time)
			e.applyTouchVerticalScroll(stepY)
		}
		return true

	case canvasinput.PointerUp:
		if !e.touch.active() {
			return false
		}
		phase := e.touch.phase
		stoppedFling := e.touch.stoppedFling
		downEv := e.touch.downEv
		downClicks := e.touch.downClicks
		downEventTime := e.touch.downEventTime
		downTime := e.touch.downTime
		downWin := e.touch.downWin
		lastWin := e.touch.lastWin
		hadSelPill := e.touch.hadSelPill
		hadCaretMenu := e.touch.hadCaretMenu
		fromImage := e.touch.fromImage
		upWin := e.touchWindowPoint(ev)
		if isCancelSentinel(upWin) {
			upWin = lastWin
		}
		if ev.Canceled {
			e.rollbackSyntheticCancelMove(e.touchWindowPoint(ev))
			e.clearCaretMenuSuppress()
			e.touch.resetGesture()
			if hadSelPill || phase == touchHandleDrag {
				e.invalidate()
			}
			return true
		}
		switch phase {
		case touchHandleDrag:
			e.clearCaretMenuSuppress()
			e.touch.lastNonTapAt = ev.Time
			e.touch.recordNonTapClicks(downClicks, upWin, ev.EventTime, ev.Time)
			e.touch.resetGesture()
			e.invalidate()
		case touchScrollCodeX:
			e.clearCaretMenuSuppress()
			e.touch.lastNonTapAt = ev.Time
			e.touch.recordNonTapClicks(downClicks, upWin, ev.EventTime, ev.Time)
			e.touch.resetGesture()
			if hadSelPill {
				e.invalidate()
			}
		case touchScrollDocY:
			e.clearCaretMenuSuppress()
			e.touch.lastNonTapAt = ev.Time
			e.touch.recordNonTapClicks(downClicks, upWin, ev.EventTime, ev.Time)
			e.finishTouchDocScroll(e.touchWindowPoint(ev), ev.EventTime, ev.Time, hadSelPill)
		case touchPending:
			e.touch.resetGesture()
			if stoppedFling {
				e.clearCaretMenuSuppress()
				e.touch.lastNonTapAt = ev.Time
				e.touch.recordNonTapClicks(downClicks, upWin, ev.EventTime, ev.Time)
				if fromImage {
					e.touch.suppressImageClick = true
				}
				if hadSelPill {
					e.invalidate()
				}
				return true
			}
			if fromImage {
				e.clearCaretMenuSuppress()
				return true
			}
			e.touch.lastNonTapAt = time.Time{}
			effClicks := e.touch.normalizeClicks(downClicks, downWin, downEventTime, downTime, upWin, ev.EventTime, ev.Time)
			e.touch.replaying = true
			e.touch.tapWantsIME = false
			defer func() {
				e.touch.replaying = false
				e.touch.tapWantsIME = false
			}()
			e.pointer = ui.Point{X: downEv.X, Y: downEv.Y}
			upEv := ev
			upEv.Kind = canvasinput.PointerUp
			upEv.X, upEv.Y = downEv.X, downEv.Y
			upEv.Canceled = false
			upEv.Clicks = effClicks
			downEv.Time = ev.Time
			downEv.Clicks = effClicks
			e.input(downEv, read, write, open)
			e.input(upEv, read, write, open)
			if effClicks >= 2 {
				e.enterTouchSelectionMode()
			} else if e.touch.tapWantsIME && !e.ReadOnly {
				e.touch.imeAllowed = true
			}
			if hadCaretMenu && !e.touch.caretMenu && e.Anchor == e.Caret {
				e.armCaretMenuSuppress()
			}
		}
		return true
	}
	return false
}

// handleImageTouchPointer routes touch gestures originating on an image overlay
// into the shared vertical scroll/fling state machine. It reports true when a
// clean multi-tap release should open the image lightbox.
func (e *Editor) handleImageTouchPointer(id string, ev ui.PointerEvent) (openLightbox bool) {
	now := e.touchNow()
	switch ev.Kind {
	case ui.PointerPress:
		if ev.Button != 0 {
			return false
		}
		e.outlineState.jump = outlineJump{}
		stopped := e.stopTouchFling()
		e.beginTouchPending(ev.Window, ev.Time, now, ev.Clicks, "", id, stopped)
		e.touch.suppressImageClick = stopped
	case ui.PointerMove:
		if !e.touch.active() || !e.touch.fromImage || isCancelSentinel(ev.Window) {
			return false
		}
		e.captureTouchMoveUndo(ev.Window, false)
		switch e.touch.phase {
		case touchPending:
			e.crossTouchSlop(ev.Window, ev.Time, now, false)
		case touchScrollDocY:
			stepY := -(ev.Window.Y - e.touch.lastWin.Y)
			e.touch.lastWin = ev.Window
			e.touch.recordVel(ev.Window.Y, ev.Time, now)
			e.applyTouchVerticalScroll(stepY)
		}
	case ui.PointerRelease, ui.PointerCancel:
		if !e.touch.active() || !e.touch.fromImage {
			return false
		}
		phase := e.touch.phase
		hadSelPill := e.touch.hadSelPill
		stoppedFling := e.touch.stoppedFling
		downClicks := e.touch.downClicks
		downEventTime := e.touch.downEventTime
		downTime := e.touch.downTime
		downWin := e.touch.downWin
		upWin := ev.Window
		if isCancelSentinel(upWin) {
			upWin = e.touch.lastWin
		}
		if ev.Kind == ui.PointerCancel {
			e.rollbackSyntheticCancelMove(ev.Window)
			e.touch.suppressImageClick = false
			e.clearCaretMenuSuppress()
			e.touch.resetGesture()
			if hadSelPill {
				e.invalidate()
			}
			return false
		}
		e.clearCaretMenuSuppress()
		if phase == touchScrollDocY {
			e.touch.lastNonTapAt = now
			e.touch.recordNonTapClicks(downClicks, upWin, ev.Time, now)
			e.finishTouchDocScroll(ev.Window, ev.Time, now, hadSelPill)
			return false
		}
		e.touch.resetGesture()
		if hadSelPill {
			e.invalidate()
		}
		if stoppedFling {
			e.touch.lastNonTapAt = now
			e.touch.recordNonTapClicks(downClicks, upWin, ev.Time, now)
			return false
		}
		if e.touch.normalizeClicks(downClicks, downWin, downEventTime, downTime, upWin, ev.Time, now) >= 2 {
			e.touch.suppressImageClick = true
			return true
		}
	}
	return false
}

func (e *Editor) applyTouchVerticalScroll(stepY float32) {
	if stepY == 0 {
		return
	}
	rem := stepY
	innerScrolled := false
	if e.touch.codeID != "" {
		if idx, ok := e.rowIDs[e.touch.codeID]; ok {
			_, _, viewH, contentH, scrollY, compact := e.codeVScrollFor(*e.indexedRow(idx))
			if compact {
				maxInner := max(0, contentH-viewH)
				nextInner := min(max(0, scrollY+rem), maxInner)
				if consumed := nextInner - scrollY; consumed != 0 {
					setScrollY(&e.codeScrollY, e.touch.codeID, nextInner, maxInner)
					rem -= consumed
					innerScrolled = true
				}
			}
		}
	} else if e.touch.imageID != "" {
		if idx, ok := e.rowIDs[e.touch.imageID]; ok {
			_, viewH, contentH, scrollY, compact := e.imageVScrollFor(*e.indexedRow(idx))
			if compact {
				maxInner := max(0, contentH-viewH)
				nextInner := min(max(0, scrollY+rem), maxInner)
				if consumed := nextInner - scrollY; consumed != 0 {
					setScrollY(&e.imageScrollY, e.touch.imageID, nextInner, maxInner)
					rem -= consumed
					innerScrolled = true
				}
			}
		}
	}
	e.touch.lastInnerOnly = innerScrolled && abs32(rem) < 0.01
	if innerScrolled && e.touch.lastInnerOnly {
		e.repaintSurfaces()
		return
	}
	if rem == 0 {
		return
	}
	curY := e.Scroll.Y()
	maxY := e.Scroll.MaxY()
	if maxY <= 0 && e.outlineState.scrollMax > 0 {
		maxY = e.outlineState.scrollMax
	}
	nextY := min(max(0, curY+rem), maxY)
	if nextY != curY {
		e.Scroll.SetY(nextY)
		e.notifyScrollbars(0, nextY-curY)
	}
	if innerScrolled {
		e.repaintSurfaces()
	}
}

func (e *Editor) canPaste() bool {
	if e.ReadOnly || e.services == nil {
		return false
	}
	cb := e.services.Clipboard()
	offered := cb.Formats()
	if len(offered) == 0 {
		return cb.Text() != ""
	}
	for _, f := range offered {
		switch f {
		case fragmentFormat, transfer.Text, transfer.Markdown, transfer.HTML:
			return true
		case transfer.PNG:
			if e.pasteImage != nil {
				return true
			}
		case transfer.FileList:
			if e.dropFiles != nil {
				return true
			}
		}
	}
	return false
}

func (e *Editor) openCaretMenu() {
	if e.ReadOnly {
		return
	}
	e.UnmarkText()
	canPaste := e.canPaste()
	if !canPaste && e.Len() == 0 {
		return
	}
	e.touch.caretCanPaste = canPaste
	e.touch.caretMenu = true
	if !e.focused {
		e.blurStage = blurIdle
		e.RequestFocus = true
	}
}

func (e *Editor) touchLongPressOnCaret(pt ui.Point, caretShown bool) bool {
	if !e.focused || !caretShown || e.ReadOnly || e.Anchor != e.Caret {
		return false
	}
	r, _, ok := e.BoundsForRange(ui.TextInputRange{Start: e.Caret, End: e.Caret})
	if !ok {
		return false
	}
	if cr := e.rowAt(e.Caret); cr != nil {
		cdx, cdy := e.visualOffset(*cr)
		r.X += cdx
		r.Y += cdy
	}
	const (
		padX float32 = 20
		padY float32 = 2
	)
	return pt.X >= r.X-padX && pt.X <= r.X+r.W+padX && pt.Y >= r.Y-padY && pt.Y <= r.Y+r.H+padY
}

func (e *Editor) touchRowHitsGlyphs(r *row, pt ui.Point) bool {
	if r == nil || r.layout == nil || r.leaf.Block == nil {
		return false
	}
	if (r.picture != nil && !e.captionVisible(r.leaf.Block)) ||
		r.mermaidHidden || r.mathHidden || isWhiteboardBlock(r.leaf.Block) ||
		r.boardEmbed || r.dbEmbed || r.pdfEmbed || r.bookEmbed ||
		r.codeFolded || r.webCard != nil {
		return false
	}
	if r.leaf.Start == r.leaf.End {
		return false
	}
	adjY := e.headerPoint(pt.X, pt.Y)
	dx, dy := e.visualOffset(*r)
	px := pt.X - (r.x + dx)
	py := adjY - (r.y + dy)
	if _, clip, _, _, scrollX, noWrap := e.codeScrollFor(*r); noWrap {
		if pt.X < clip.X || pt.X > clip.X+clip.W {
			return false
		}
		px += scrollX
	}
	if _, clip, _, _, scrollY, compact := e.codeVScrollFor(*r); compact {
		if adjY < clip.Y || adjY > clip.Y+clip.H {
			return false
		}
		py += scrollY
	}
	lines := r.layout.Lines()
	if len(lines) == 0 {
		return false
	}
	const hitPadX float32 = 4
	for _, ln := range lines {
		if py < ln.Rect.Y || py > ln.Rect.Y+ln.Rect.H {
			continue
		}
		if ln.Start == ln.End || ln.Rect.W <= 0 {
			return false
		}
		return px >= ln.Rect.X-hitPadX && px <= ln.Rect.X+ln.Rect.W+hitPadX
	}
	return false
}

func (e *Editor) handleTouchLongPress() {
	if e.touch.scrolling() || e.touch.phase == touchHandleDrag {
		return
	}
	pt := e.touch.lastDownDoc
	caretShown := e.touch.imeAllowed || e.touch.caretMenu || e.touch.hadCaretMenu
	e.clearCaretMenuSuppress()
	e.touch.resetGesture()
	e.clearCaretMenu()
	e.sync()
	if e.touchLongPressOnCaret(pt, caretShown) {
		e.UnmarkText()
		e.clearBlocks()
		e.tableSel = tableSelection{}
		e.clearTableCellSel()
		e.dragging = false
		e.reveal = false
		e.openCaretMenu()
		e.invalidate()
		return
	}
	if e.inSideMargin(pt.X, pt.Y) {
		if e.ReadOnly {
			return
		}
		e.UnmarkText()
		e.clearBlocks()
		e.tableSel = tableSelection{}
		e.clearTableCellSel()
		e.dragging = false
		e.reveal = false
		if at, ok := e.IndexForPoint(pt); ok {
			e.SetSelection(at, at)
		}
		e.openCaretMenu()
		e.invalidate()
		return
	}
	at, ok := e.IndexForPoint(pt)
	if !ok {
		if !e.ReadOnly {
			e.UnmarkText()
			e.clearBlocks()
			e.tableSel = tableSelection{}
			e.clearTableCellSel()
			e.dragging = false
			e.reveal = false
			e.openCaretMenu()
			e.invalidate()
		}
		return
	}
	var nearest *row
	if len(e.rows) > 0 {
		adjPt := ui.Point{X: pt.X, Y: e.headerPoint(pt.X, pt.Y)}
		nearest = e.ensureRow(e.rowSpace.nearest(adjPt))
	}
	hitsGlyphs := e.touchRowHitsGlyphs(nearest, pt)
	if !hitsGlyphs && e.ReadOnly {
		return
	}
	e.UnmarkText()
	e.clearBlocks()
	e.tableSel = tableSelection{}
	e.clearTableCellSel()
	e.dragging = false
	e.reveal = false
	if !hitsGlyphs {
		e.SetSelection(at, at)
		e.openCaretMenu()
		e.invalidate()
		return
	}
	e.selectWord(at)
	if e.Anchor != e.Caret {
		e.enterTouchSelectionMode()
	} else {
		e.openCaretMenu()
	}
	e.invalidate()
}

func (e *Editor) touchHandlesVisible() bool {
	return e.phone && !e.printing && e.focused && e.Anchor != e.Caret && e.suppressSoftKeyboard() &&
		len(e.blocks.ids) == 0 && !e.tableSel.ok
}

func (e *Editor) touchHandleRects() (startRect, endRect ui.Rect, ok bool) {
	if len(e.blocks.ids) > 0 || e.tableSel.ok {
		return ui.Rect{}, ui.Rect{}, false
	}
	sel := e.Selection().Range
	if sel.Start == sel.End {
		return ui.Rect{}, ui.Rect{}, false
	}
	var okA, okB bool
	startRect, _, okA = e.BoundsForRange(ui.TextInputRange{Start: sel.Start, End: sel.Start})
	endRect, _, okB = e.BoundsForRange(ui.TextInputRange{Start: sel.End, End: sel.End})
	if !okA || !okB {
		return ui.Rect{}, ui.Rect{}, false
	}
	return startRect, endRect, true
}

// touchHandleHitRects returns the 44x44 document-space hit boxes and knob
// centers shared by the sibling handle hit targets, HitsTouchSelectionHandle,
// and touchHandleAt.
func (e *Editor) touchHandleHitRects() (startBox, endBox ui.Rect, startCenter, endCenter ui.Point, ok bool) {
	if !e.touchHandlesVisible() {
		return ui.Rect{}, ui.Rect{}, ui.Point{}, ui.Point{}, false
	}
	startR, endR, valid := e.touchHandleRects()
	if !valid {
		return ui.Rect{}, ui.Rect{}, ui.Point{}, ui.Point{}, false
	}
	const size = 2 * touchHandleReach
	startBaseY := startR.Y + startR.H
	endBaseY := endR.Y + endR.H
	startCenter = ui.Point{X: startR.X - touchHandleRadius, Y: startBaseY + touchHandleRadius + 2}
	endCenter = ui.Point{X: endR.X + touchHandleRadius, Y: endBaseY + touchHandleRadius + 2}
	startBox = ui.Rect{X: startCenter.X - touchHandleReach, Y: startBaseY - 2, W: size, H: size}
	endBox = ui.Rect{X: endCenter.X - touchHandleReach, Y: endBaseY - 2, W: size, H: size}
	return startBox, endBox, startCenter, endCenter, true
}

// HitsTouchSelectionHandle reports whether windowPt (in root/window DIPs)
// falls on a visible touch selection handle hit box so outer edge gestures
// such as phone-edge-back yield to the handle.
func (e *Editor) HitsTouchSelectionHandle(windowPt ui.Point) bool {
	if e == nil || e.mount == nil || !e.mount.surface.Valid() {
		return false
	}
	startBox, endBox, _, _, ok := e.touchHandleHitRects()
	if !ok {
		return false
	}
	if e.scrollBounds.H > 0 && (windowPt.Y < e.scrollBounds.Y || windowPt.Y > e.scrollBounds.Y+e.scrollBounds.H) {
		return false
	}
	sb := e.surfaceBounds(e.mount.surface)
	if windowPt.X < sb.X {
		return false
	}
	docPt := ui.Point{X: windowPt.X - sb.X, Y: windowPt.Y - sb.Y}
	if e.viewport > 0 {
		visTop := e.Scroll.Y() - 24
		visBot := e.Scroll.Y() + e.viewport + 24
		if startBox.Y+startBox.H < visTop || startBox.Y > visBot {
			startBox = ui.Rect{}
		}
		if endBox.Y+endBox.H < visTop || endBox.Y > visBot {
			endBox = ui.Rect{}
		}
	}
	return startBox.Contains(docPt) || endBox.Contains(docPt)
}

func (e *Editor) touchHandleAt(x, y float32) (endHandle bool, ok bool) {
	startBox, endBox, startC, endC, valid := e.touchHandleHitRects()
	if !valid {
		return false, false
	}
	pt := ui.Point{X: x, Y: y}
	inStart := startBox.Contains(pt)
	inEnd := endBox.Contains(pt)
	if !inStart && !inEnd {
		return false, false
	}
	if inStart && !inEnd {
		return false, true
	}
	if inEnd && !inStart {
		return true, true
	}
	distSq := func(a, b ui.Point) float32 {
		dx, dy := a.X-b.X, a.Y-b.Y
		return dx*dx + dy*dy
	}
	return distSq(pt, endC) <= distSq(pt, startC), true
}

func (e *Editor) handleTouchHandlePointer(endHandle bool, ev ui.PointerEvent, surface ui.Element, handleCanvasInput canvasinput.Handler) {
	if !e.isTouchPointer(ev.Pointer) {
		if ev.Kind == ui.PointerPress {
			e.touch.mouseForward = true
		}
		if !e.touch.mouseForward {
			return
		}
		kind := canvasinput.PointerMove
		ended := false
		switch ev.Kind {
		case ui.PointerPress:
			kind = canvasinput.PointerDown
		case ui.PointerRelease, ui.PointerCancel:
			kind = canvasinput.PointerUp
			e.touch.mouseForward = false
			ended = true
		}
		sb := e.surfaceBounds(surface)
		cev := canvasinput.Event{
			Kind:      kind,
			X:         ev.Window.X - sb.X,
			Y:         ev.Window.Y - sb.Y,
			Window:    ev.Window,
			HasWindow: true,
			Button:    ev.Button,
			Clicks:    ev.Clicks,
			Mods:      ev.Mods,
			Canceled:  ev.Kind == ui.PointerCancel,
			Pointer:   ev.Pointer,
			Pressure:  ev.Pressure,
			EventTime: ev.Time,
			Time:      ui.Current().Now(),
		}
		if handleCanvasInput != nil && handleCanvasInput(cev) {
			surface.Repaint()
		}
		if ended {
			e.invalidate()
		}
		return
	}
	switch ev.Kind {
	case ui.PointerPress:
		if ev.Button != 0 {
			return
		}
		e.outlineState.jump = outlineJump{}
		if e.stopTouchFling() {
			e.beginTouchPending(ev.Window, ev.Time, e.touchNow(), ev.Clicks, "", "", true)
			e.touch.fromHandle = true
			e.invalidate()
			return
		}
		e.beginTouchHandleDrag(endHandle, ev.Clicks, ev.Window)
		sb := e.surfaceBounds(surface)
		e.pointer = ui.Point{X: ev.Window.X - sb.X, Y: ev.Window.Y - sb.Y}
		e.pointerWindow = ev.Window
		e.invalidate()
	case ui.PointerMove:
		if e.touch.fromHandle && e.touch.phase == touchPending {
			return
		}
		if e.touch.phase != touchHandleDrag || isCancelSentinel(ev.Window) {
			return
		}
		e.touch.lastWin = ev.Window
		e.captureTouchMoveUndo(ev.Window, true)
		sb := e.surfaceBounds(surface)
		docX, docY := ev.Window.X-sb.X, ev.Window.Y-sb.Y
		e.pointer = ui.Point{X: docX, Y: docY}
		e.pointerWindow = ev.Window
		e.updateTouchHandleDrag(docX, docY)
		e.invalidate()
	case ui.PointerRelease:
		if e.touch.fromHandle && e.touch.phase == touchPending {
			upWin := ev.Window
			if isCancelSentinel(upWin) {
				upWin = e.touch.lastWin
			}
			now := e.touchNow()
			e.touch.lastNonTapAt = now
			e.touch.recordNonTapClicks(e.touch.downClicks, upWin, ev.Time, now)
			e.touch.resetGesture()
			e.invalidate()
			return
		}
		if e.touch.phase != touchHandleDrag {
			return
		}
		upWin := ev.Window
		if isCancelSentinel(upWin) {
			upWin = e.touch.lastWin
		}
		now := e.touchNow()
		e.touch.lastNonTapAt = now
		e.touch.recordNonTapClicks(e.touch.downClicks, upWin, ev.Time, now)
		e.touch.resetGesture()
		e.invalidate()
	case ui.PointerCancel:
		if e.touch.fromHandle && e.touch.phase == touchPending {
			e.touch.resetGesture()
			e.invalidate()
			return
		}
		if e.touch.phase != touchHandleDrag {
			return
		}
		e.rollbackSyntheticCancelMove(ev.Window)
		e.touch.resetGesture()
		e.invalidate()
	}
}

func (e *Editor) touchHandleTarget(key string, endHandle bool, surface ui.Element, layoutUpdate *ui.Signal[uint64], handleCanvasInput canvasinput.Handler) {
	const size = 2 * touchHandleReach
	box := ui.Box().Key(key).KeepFocus().Style(
		s.Position(s.Absolute),
		s.Width(size),
		s.Height(size),
		s.Left(func() float32 {
			layoutUpdate.Get()
			startBox, endBox, _, _, ok := e.touchHandleHitRects()
			if !ok {
				return -size * 2
			}
			if endHandle {
				return endBox.X
			}
			return startBox.X
		}),
		s.Top(func() float32 {
			layoutUpdate.Get()
			startBox, endBox, _, _, ok := e.touchHandleHitRects()
			if !ok {
				return -size * 2
			}
			if endHandle {
				return endBox.Y
			}
			return startBox.Y
		}),
	)
	box.HitTest(func(x, y float32, r ui.Rect) bool {
		startBox, endBox, startC, endC, ok := e.touchHandleHitRects()
		if !ok {
			return false
		}
		own, other := startBox, endBox
		if endHandle {
			own, other = endBox, startBox
		}
		docPt := ui.Point{X: own.X + (x - r.X), Y: own.Y + (y - r.Y)}
		if !other.Contains(docPt) {
			return true
		}
		distSq := func(a, b ui.Point) float32 {
			dx, dy := a.X-b.X, a.Y-b.Y
			return dx*dx + dy*dy
		}
		if endHandle {
			return distSq(docPt, endC) <= distSq(docPt, startC)
		}
		return distSq(docPt, startC) < distSq(docPt, endC)
	})
	box.OnPointer(func(ev ui.PointerEvent) {
		e.handleTouchHandlePointer(endHandle, ev, surface, handleCanvasInput)
	})
}

func (e *Editor) mountTouchHandleTargets(surface ui.Element, layoutUpdate *ui.Signal[uint64], handleCanvasInput canvasinput.Handler) {
	ui.DynamicOn(func() bool {
		layoutUpdate.Get()
		return e.touchHandlesVisible() || e.touch.mouseForward
	}, func(shown bool) {
		if !shown {
			return
		}
		e.touchHandleTarget("touch-handle-start", false, surface, layoutUpdate, handleCanvasInput)
		e.touchHandleTarget("touch-handle-end", true, surface, layoutUpdate, handleCanvasInput)
	})
}

func (e *Editor) updateTouchHandleDrag(x, y float32) {
	clampedY := min(max(y-12, e.Scroll.Y()), e.Scroll.Y()+e.viewport)
	at, ok := e.IndexForPoint(ui.Point{X: x, Y: clampedY})
	if !ok {
		return
	}
	// Keep at least one whole grapheme selected. A single UTF-16 unit
	// can fall inside a surrogate pair and collapse the selection,
	// removing the handle while the finger is still dragging it.
	sel := e.Selection().Range
	if e.touch.handleEnd {
		if at <= sel.Start {
			at = e.boundary(sel.Start, 1)
		}
		e.SetSelection(sel.Start, min(e.Len(), at))
		return
	}
	if at >= sel.End {
		at = e.boundary(sel.End, -1)
	}
	e.SetSelection(sel.End, max(0, at))
}

func (e *Editor) paintTouchSelectionHandles(p *ui.Painter, bounds ui.Rect, t *ui.Theme) {
	if !e.touchHandlesVisible() {
		return
	}
	startR, endR, ok := e.touchHandleRects()
	if !ok {
		return
	}
	color := e.page.Marker
	if color.A == 0 {
		color = t.Accent
	}
	visTop := e.Scroll.Y() - 24
	visBot := e.Scroll.Y() + e.viewport + 24
	if startR.Y+startR.H >= visTop && startR.Y <= visBot {
		paintTouchTeardrop(p, bounds.X+startR.X, bounds.Y+startR.Y+startR.H, color, -1)
	}
	if endR.Y+endR.H >= visTop && endR.Y <= visBot {
		paintTouchTeardrop(p, bounds.X+endR.X, bounds.Y+endR.Y+endR.H, color, 1)
	}
}

// paintTouchTeardrop draws an Android-style selection teardrop handle with its
// tip at (x, y), leaning left (lean = -1) or right (lean = 1).
func paintTouchTeardrop(p *ui.Painter, x, y float32, c s.Color, lean float32) {
	const r = touchHandleRadius
	cx, cy := x+lean*r, y+r
	p.Fill(ui.Rect{X: cx - r, Y: cy - r + 2, W: 2 * r, H: 2 * r}, c, r)
	var path ui.Path
	path.MoveTo(x, y).LineTo(x+lean*r*1.6, y+2).LineTo(x, y+r*1.4).Close()
	p.FillPath(&path, c)
}

func (e *Editor) phoneSelectionBarVisible() bool {
	if !e.phone || e.printing || !e.focused || len(e.blocks.ids) > 0 || e.tableSel.ok || e.dragging || e.touch.scrolling() || e.touch.phase == touchHandleDrag || (e.scrollGlide.active && e.scrollGlide.fling) {
		return false
	}
	if e.Anchor == e.Caret && !(e.touch.caretMenu && !e.ReadOnly && (e.Len() > 0 || e.touch.caretCanPaste)) {
		return false
	}
	if e.slashOpen || e.menuOpen || e.linkOpen || e.ctxMenuOpen || e.inlineEditing != "" {
		return false
	}
	if e.mark != nil && !(e.Anchor == e.Caret && e.touch.caretMenu && e.markUntouched) {
		return false
	}
	return true
}

func (e *Editor) phoneSelectionBar(surface ui.Element) {
	c := ui.Current()
	if !e.phoneSelectionBarVisible() {
		return
	}
	sel := e.Selection().Range
	first, _, ok := e.BoundsForRange(ui.TextInputRange{Start: sel.Start, End: sel.Start})
	if !ok {
		if !e.touch.caretMenu {
			return
		}
		if len(e.rows) > 0 {
			r0 := e.indexedRow(0)
			first = ui.Rect{X: r0.x, Y: r0.y, H: max(20, r0.rect.H)}
		} else {
			first = ui.Rect{X: e.padding, Y: e.header.titleTop, H: 20 * e.zoomFactor()}
		}
	}
	last := first
	if sel.End != sel.Start {
		if l, _, okL := e.BoundsForRange(ui.TextInputRange{Start: sel.End, End: sel.End}); okL {
			last = l
		}
	}
	type action struct {
		key   string
		label string
		cmd   string
	}
	actions := make([]action, 0, 4)
	if e.Anchor == e.Caret {
		if e.touch.caretCanPaste {
			actions = append(actions, action{"phone-sel:paste", i18n.T("粘贴"), "paste"})
		}
		if e.Len() > 0 {
			actions = append(actions, action{"phone-sel:all", i18n.T("全选"), "selectAll"})
		}
		if len(actions) == 0 {
			return
		}
	} else {
		if !e.ReadOnly {
			actions = append(actions, action{"phone-sel:cut", i18n.T("剪切"), "cut"})
		}
		actions = append(actions, action{"phone-sel:copy", i18n.T("复制"), "copy"})
		if !e.ReadOnly {
			actions = append(actions, action{"phone-sel:paste", i18n.T("粘贴"), "paste"})
		}
		actions = append(actions, action{"phone-sel:all", i18n.T("全选"), "selectAll"})
	}

	const pillH float32 = 38
	estW := float32(14)
	for i, act := range actions {
		if i > 0 {
			estW += 5
		}
		if act.cmd == "selectAll" {
			estW += 88
		} else {
			estW += 56
		}
	}
	windowW := c.Size().Peek().Width
	if windowW <= 0 {
		windowW = max(estW+16, e.width)
	}
	estW = min(estW, max(120, windowW-16))
	sb := e.surfaceBounds(surface)
	centerX := sb.X + first.X
	if first.Y == last.Y {
		centerX = sb.X + (first.X+last.X)/2
	}
	x := max(8, min(centerX-estW/2, windowW-estW-8))
	barTop := func() float32 {
		cur := e.surfaceBounds(surface)
		sy := min(max(0, e.Scroll.Y()), e.outlineState.scrollMax)
		top, bottom := cur.Y+sy, cur.Y+sy+e.viewport
		y := cur.Y + first.Y - pillH - 8
		if y < top+6 {
			y = cur.Y + last.Y + last.H + 24
			if y+pillH > bottom-6 {
				y = top + 8
			}
		} else if y+pillH > bottom-6 {
			y = max(top+8, bottom-pillH-6)
		}
		return y
	}
	themedOverlay(func() {
		bar := ui.Row().Key("phone-selection-bar").KeepFocus().Style(
			s.Position(s.Absolute),
			s.Left(x),
			s.Top(barTop),
			s.Height(pillH),
			s.MaxWidth(max(120, windowW-16)),
			s.Padding(0, 6),
			s.Gap(2),
			s.Align(s.Center),
		)
		panel, pal := e.glassPopover(bar)
		panel.Children(func() {
			for i, act := range actions {
				if i > 0 {
					ui.Box().Key(fmt.Sprintf("phone-sel-sep:%d", i)).Style(s.Width(1), s.Height(16), s.Background(pal.sep), s.NoShrink(true))
				}
				cmd := act.cmd
				btn := ui.ButtonBase().Key(act.key).Label(act.label).KeepFocus().Style(
					s.Height(30),
					s.Padding(0, 10),
					s.Radius(contextRowRadius),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Hover(s.Background(pal.hoverBg)),
				)
				btn.OnClick(func() {
					hadCaretMenu := e.clearCaretMenu()
					e.clearCaretMenuSuppress()
					if e.mark != nil {
						e.UnmarkText()
					}
					e.Command(cmd, true)
					if hadCaretMenu {
						e.invalidate()
					}
				})
				btn.Children(func() {
					ui.Text(act.label).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(pal.text), s.SingleLine(true))
				})
			}
		})
	})
}

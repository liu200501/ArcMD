// Package canvasinput dispatches native input to ArcMD's document, board and
// embedded canvases in the local coordinates used by their hit testing.
package canvasinput

import (
	"time"

	"github.com/egoist/mygo/ui"
)

type Kind uint8

const (
	KeyDown Kind = iota + 1
	KeyUp
	PointerDown
	PointerMove
	PointerUp
	Scroll
	Zoom
	Command
)

type Event struct {
	Kind                        Kind
	Key                         ui.Key
	PhysicalKey                 ui.Key
	Code                        ui.KeyCode
	Mods                        ui.Modifiers
	Repeat                      bool
	X, Y, DX, DY, Scale         float32
	Window                      ui.Point
	HasWindow                   bool
	Button, Clicks              int
	Canceled, Precise, Momentum bool
	Pressure                    float32
	Pointer                     ui.PointerType
	Text                        string
	EventTime                   float64
	Time                        time.Time
}

type Handler func(Event) bool

// dispatch uses the window clock so input, gestures and animations share the
// same time in native windows and the headless tester.
func (h Handler) dispatch(el ui.Element, ev Event) bool {
	ev.Time = ui.Current().Now()
	handled := h(ev)
	if handled {
		el.Repaint()
	}
	return handled
}

func (h Handler) Keys(el ui.Element) {
	key := func(kind Kind, k ui.KeyEvent) bool {
		return h.dispatch(el, Event{Kind: kind, Key: k.Key, Code: k.Code, PhysicalKey: k.Physical, Mods: k.Mods, Repeat: k.Repeat})
	}
	el.OnKey(func(k ui.KeyEvent) bool { return key(KeyDown, k) })
	el.OnKeyUp(func(k ui.KeyEvent) bool { return key(KeyUp, k) })
}

func (h Handler) PointerEvents(el ui.Element) {
	el.OnPointer(func(p ui.PointerEvent) {
		kind := PointerMove
		switch p.Kind {
		case ui.PointerPress:
			kind = PointerDown
		case ui.PointerRelease, ui.PointerCancel:
			kind = PointerUp
		}
		h.dispatch(el, Event{Kind: kind, X: p.X, Y: p.Y, Window: p.Window, HasWindow: true, Button: p.Button, Clicks: p.Clicks, Mods: p.Mods,
			Canceled: p.Kind == ui.PointerCancel, Pointer: p.Pointer, Pressure: p.Pressure, EventTime: p.Time})
	})
	el.OnPointerMove(func(x, y float32) {
		h.dispatch(el, Event{Kind: PointerMove, Button: -1, X: x, Y: y, Mods: ui.Current().Modifiers()})
	})
}

func (h Handler) Gestures(el ui.Element) {
	el.OnScroll(func(s ui.ScrollEvent) bool {
		return h.dispatch(el, Event{Kind: Scroll, X: s.X, Y: s.Y, DX: s.DX, DY: s.DY, Precise: s.Precise, Momentum: s.Momentum, Mods: s.Mods})
	})
	el.OnPinch(func(p ui.Pinch) {
		h.dispatch(el, Event{Kind: Zoom, X: p.X, Y: p.Y, Scale: p.Scale, Mods: ui.Current().Modifiers()})
	})
}

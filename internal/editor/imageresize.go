package editor

import (
	"fmt"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type imageResize struct {
	id    string
	width float32
}

func (e *Editor) imageHandles(id string, hovered *ui.Signal[string]) {
	current := func() *row {
		e.mount.revision.Get()
		if i, ok := e.rowIDs[id]; ok {
			return e.indexedRow(i)
		}
		return nil
	}
	for _, side := range []int{-1, 1} {
		h := ui.Box().Key(fmt.Sprintf("resize-image:%s:%d", id, side)).
			Style(s.Position(s.Absolute), s.Cursor(s.CursorResizeEW), s.Radius(5), s.Background(e.page.Popover), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Width(10), s.Height(36), s.FocusVisible(s.BorderWidth(2))).
			Focusable().Role(ui.RoleSlider).Label(i18n.T("调整图片宽度"))
		handleHover := hoverSignal(h)
		ui.Effect(func() {
			r := current()
			if r == nil || r.picture == nil || r.picture.inImageRow || e.imgDrag.active {
				h.Hidden(true)
				return
			}
			rect := r.picture.bounds
			x := rect.X - 5
			if side > 0 {
				x += rect.W
			}
			h.Style(s.Left(x), s.Top(rect.Y+rect.H/2-18))
			h.Value(fmt.Sprintf("%.0f", rect.W))
			h.Hidden(!handleHover.Get() && !h.Focused() && hovered.Get() != id && e.imageResize.id != id && !e.hovered(rect, 12) && e.LeafAt(e.Caret).Block.ID != id)
		})
		dragBy(h, func(dx, _ float32) {
			r := current()
			if r == nil || r.picture == nil {
				return
			}
			if e.imageResize.id != id {
				e.imageResize = imageResize{id, r.picture.bounds.W}
			}
			mult := float32(1)
			if r.leaf.Block.Align == "center" {
				mult = 2
			}
			e.imageResize.width = max(48, min(r.rect.W, e.imageResize.width+float32(side)*mult*dx))
			e.ready = false
			e.invalidate()
		}, func(canceled bool) {
			if e.imageResize.id != id {
				return
			}
			if !canceled {
				e.SetImageWidth(id, e.imageResize.width/e.zoomFactor())
			}
			e.imageResize = imageResize{}
			e.ready = false
			e.Focus()
			e.invalidate()
		})
		h.OnKey(func(ev ui.KeyEvent) bool {
			r := current()
			if r == nil || r.picture == nil {
				return false
			}
			if ev.Key == ui.KeyZ && (ev.Mods == ui.Cmd || ev.Mods == ui.Cmd|ui.Shift) {
				if e.ReadOnly {
					e.refused = true
					e.invalidate()
					return true
				}
				if ev.Mods == ui.Cmd|ui.Shift {
					e.Redo()
				} else {
					e.Undo()
				}
				e.invalidate()
				return true
			}
			z := e.zoomFactor()
			switch ev.Key {
			case ui.KeyLeft, ui.KeyDown:
				e.SetImageWidth(id, max(48, r.picture.bounds.W-10)/z)
			case ui.KeyRight, ui.KeyUp:
				e.SetImageWidth(id, min(r.rect.W, r.picture.bounds.W+10)/z)
			case ui.KeyHome:
				e.SetImageWidth(id, 0)
			case ui.KeyEscape:
				e.imageResize = imageResize{}
				e.ready = false
			default:
				return false
			}
			e.invalidate()
			return true
		})
	}
}

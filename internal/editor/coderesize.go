package editor

import (
	"math"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// codeResizeEdgeRect is the bottom edge strip of a code card that resizes the
// card's height. It stays out of the side margins and is checked after the
// expand pill, which owns the bottom centre.
func codeResizeEdgeRect(d decoration) ui.Rect {
	if d.kind != "code" || d.codeFolded || d.id == "" {
		return ui.Rect{}
	}
	z := codeDecZoom(d)
	if d.rect.H <= codeHeaderHeightDec(d) {
		return ui.Rect{}
	}
	if d.codeDeepSeek {
		// Official resize zone: 9px tall strip along the bottom edge, inset 8px
		// from both sides.
		return ui.Rect{
			X: d.rect.X + 8*z,
			Y: d.rect.Y + d.rect.H - 9*z,
			W: max(0, d.rect.W-16*z),
			H: 9 * z,
		}
	}
	return ui.Rect{
		X: d.rect.X + 8*z,
		Y: d.rect.Y + d.rect.H - 5*z,
		W: max(0, d.rect.W-16*z),
		H: 9 * z,
	}
}

func (e *Editor) startCodeResize(d decoration, y float32) {
	if e.ReadOnly || d.id == "" {
		return
	}
	idx, ok := e.rowIDs[d.id]
	if !ok {
		return
	}
	r := *e.indexedRow(idx)
	startH := r.codeViewH
	if startH <= 0 {
		startH = r.codeContentH
	}
	e.codeResizeID = d.id
	e.codeResizeStartY = y
	e.codeResizeStartH = startH
	e.codeResizeH = startH
	e.codeResizeContentH = r.codeContentH
	e.codeResizeMoved = false
	if e.codeExpanded != nil {
		delete(e.codeExpanded, d.id)
	}
	e.closeLangPicker()
	e.colorOpen = false
	e.pressedCodeID = d.id
	e.invalidate()
}

func (e *Editor) updateCodeResize(y float32) {
	z := e.zoomFactor()
	if z <= 0 {
		z = 1
	}
	minH := 40 * z
	maxH := e.codeResizeContentH
	h := e.codeResizeStartH + (y - e.codeResizeStartY)
	if h < minH {
		h = minH
	}
	if h > maxH {
		h = maxH
	}
	if abs32(h-e.codeResizeH) > 0.01 {
		e.codeResizeH = h
		e.codeResizeMoved = true
		e.ready = false
		e.invalidate()
	}
}

func (e *Editor) finishCodeResize(canceled bool) {
	id := e.codeResizeID
	moved := e.codeResizeMoved
	h := e.codeResizeH
	contentH := e.codeResizeContentH
	z := e.zoomFactor()
	if z <= 0 {
		z = 1
	}
	e.codeResizeID = ""
	e.codeResizeH = 0
	e.codeResizeMoved = false
	e.codeResizeContentH = 0
	e.pressedCodeID = ""
	if moved && !canceled && id != "" {
		logical := h / z
		if contentH > 0 && h >= contentH-1 {
			// Dragged down to the end of the code: back to automatic height.
			logical = 0
		} else {
			logical = float32(math.Round(float64(logical)))
			if logical < 40 {
				logical = 40
			}
		}
		if b := e.blockByID(id); b != nil && b.CodeHeight != logical {
			e.Engine.SetCodeHeight(id, logical)
			e.sync()
		}
	}
	e.ready = false
	e.invalidate()
}

// handleCodeResizeInput owns the pointer while a code card's bottom edge is
// dragged: moving changes the visible height live, releasing writes the
// height into the document as one undo step.
func (e *Editor) handleCodeResizeInput(ev canvasinput.Event) bool {
	if e.codeResizeID == "" {
		return false
	}
	switch ev.Kind {
	case canvasinput.PointerMove:
		if ev.Button == 0 || ev.Button == -1 {
			e.updateCodeResize(ev.Y)
		}
		return true
	case canvasinput.PointerUp:
		e.finishCodeResize(ev.Canceled)
		return true
	}
	return false
}

// codeNameSeparatorRect is the short vertical rule that separates a code
// block's language pill from its name box: 「语言 | 名称」.
func codeNameSeparatorRect(d decoration) ui.Rect {
	if d.kind != "code" || d.id == "" {
		return ui.Rect{}
	}
	if d.codeDeepSeek {
		return deepSeekSeparatorRect(d)
	}
	z := codeDecZoom(d)
	lb := languageButton(d)
	h := 14 * z
	return ui.Rect{X: lb.X + lb.W + 6*z, Y: d.rect.Y + (codeHeaderHeight(z)-h)/2, W: max(1, z), H: h}
}

// codeNameStartX is where the name box begins: just right of the language
// pill and the rule that follows it.
func codeNameStartX(d decoration) float32 {
	z := codeDecZoom(d)
	sep := codeNameSeparatorRect(d)
	return sep.X + sep.W + 6*z
}

// codeNameMaxWidth is the widest the name box can be in document pixels,
// leaving room for the right-side header actions. It returns zero when the
// header is too narrow for even the minimum name box.
func codeNameMaxWidth(d decoration) float32 {
	if d.kind != "code" || d.id == "" {
		return 0
	}
	if d.codeDeepSeek {
		return deepSeekNameAvail(d)
	}
	z := codeDecZoom(d)
	x := codeNameStartX(d)
	right := copyButton(d).X
	if exp := codeHeaderExpandButton(d); exp.W > 0 && exp.X < right {
		right = exp.X
	}
	if d.codeFolded {
		if badge := codeFoldedBadgeRect(d); badge.W > 0 && badge.X < right {
			right = badge.X
		}
	}
	if wb := wrapButton(d); wb.W > 0 && wb.X < right {
		right = wb.X
	}
	return right - 10*z - x
}

// codeNameBoxRect is where a code block shows and edits its name, between the
// language pill and the right-side header actions. A custom width travels in
// the document; a narrow window only clamps what is shown. It is empty when
// the header is too narrow.
func codeNameBoxRect(d decoration) ui.Rect {
	if d.kind != "code" || d.id == "" {
		return ui.Rect{}
	}
	if d.codeDeepSeek {
		return deepSeekNameBoxRect(d)
	}
	z := codeDecZoom(d)
	x := codeNameStartX(d)
	avail := codeNameMaxWidth(d)
	if avail < 56*z {
		return ui.Rect{}
	}
	w := 180 * z
	if d.codeNameWidth > 0 {
		w = d.codeNameWidth * z
	}
	if w > avail {
		w = avail
	}
	if w < 56*z {
		w = 56 * z
	}
	h := 24 * z
	return ui.Rect{X: x, Y: d.rect.Y + (codeHeaderHeight(z)-h)/2, W: w, H: h}
}

// codeNameResizeHandleRect is the narrow grab strip on the name box's right
// edge. It sits inside the box so the rest of the box still opens the name
// editor.
func codeNameResizeHandleRect(d decoration) ui.Rect {
	box := codeNameBoxRect(d)
	if box.W <= 0 {
		return ui.Rect{}
	}
	z := codeDecZoom(d)
	w := 10 * z
	return ui.Rect{X: box.X + box.W - w, Y: box.Y, W: w, H: box.H}
}

func (e *Editor) startCodeNameResize(d decoration, x float32) {
	if e.ReadOnly || d.id == "" {
		return
	}
	z := codeDecZoom(d)
	if z <= 0 {
		z = 1
	}
	startW := float32(180)
	if d.codeNameWidth > 0 {
		startW = d.codeNameWidth
	}
	maxW := codeNameMaxWidth(d) / z
	if maxW > 0 && startW > maxW {
		startW = maxW
	}
	e.codeNameID = ""
	e.codeNameDraft = ""
	e.codeNameResizeID = d.id
	e.codeNameResizeStartX = x
	e.codeNameResizeStartW = startW
	e.codeNameResizeW = startW
	e.codeNameResizeMaxW = maxW
	e.codeNameResizeMoved = false
	e.closeLangPicker()
	e.colorOpen = false
	e.pressedCodeID = d.id
	e.invalidate()
}

func (e *Editor) updateCodeNameResize(x float32) {
	z := e.zoomFactor()
	if z <= 0 {
		z = 1
	}
	w := e.codeNameResizeStartW + (x-e.codeNameResizeStartX)/z
	if w < 56 {
		w = 56
	}
	maxW := float32(640)
	if e.codeNameResizeMaxW > 0 && e.codeNameResizeMaxW < maxW {
		maxW = e.codeNameResizeMaxW
	}
	if w > maxW {
		w = maxW
	}
	if abs32(w-e.codeNameResizeW) > 0.01 {
		e.codeNameResizeW = w
		e.codeNameResizeMoved = true
		// Mutating the current decoration lets the header redraw live without
		// re-laying the document on every pointer move.
		for i := range e.decorations {
			if e.decorations[i].kind == "code" && e.decorations[i].id == e.codeNameResizeID {
				e.decorations[i].codeNameWidth = w
				break
			}
		}
		// Only the header is repainted: a full relayout would repopulate the
		// decoration from the document and snap the box back mid-drag.
		e.invalidate()
	}
}

func (e *Editor) finishCodeNameResize(canceled bool) {
	id := e.codeNameResizeID
	moved := e.codeNameResizeMoved
	w := e.codeNameResizeW
	e.codeNameResizeID = ""
	e.codeNameResizeMoved = false
	e.codeNameResizeStartX = 0
	e.codeNameResizeStartW = 0
	e.codeNameResizeW = 0
	e.codeNameResizeMaxW = 0
	e.pressedCodeID = ""
	if moved && !canceled && id != "" {
		logical := float32(math.Round(float64(w)))
		if logical < 56 {
			logical = 56
		}
		if logical > 640 {
			logical = 640
		}
		if b := e.blockByID(id); b != nil && b.CodeNameWidth != logical {
			e.Engine.SetCodeNameWidth(id, logical)
			e.sync()
		}
	}
	e.ready = false
	e.invalidate()
}

func (e *Editor) handleCodeNameResizeInput(ev canvasinput.Event) bool {
	if e.codeNameResizeID == "" {
		return false
	}
	switch ev.Kind {
	case canvasinput.PointerMove:
		if ev.Button == 0 || ev.Button == -1 {
			e.updateCodeNameResize(ev.X)
		}
		return true
	case canvasinput.PointerUp:
		e.finishCodeNameResize(ev.Canceled)
		return true
	}
	return false
}

func (e *Editor) openCodeNameEditor(d decoration) {
	if e.ReadOnly || d.id == "" {
		return
	}
	b := e.blockByID(d.id)
	rect := codeNameBoxRect(d)
	if b == nil || rect.W <= 0 {
		return
	}
	e.closeLangPicker()
	e.colorOpen = false
	e.codeNameID = d.id
	e.codeNameDraft = b.CodeName
	e.codeNameAt = rect
	e.invalidate()
}

// commitCodeNameEdit saves the name typed for the code block and closes the
// field. The document gets one undo step only when the name changed.
func (e *Editor) commitCodeNameEdit() {
	id := e.codeNameID
	if id == "" {
		return
	}
	name := strings.TrimSpace(e.codeNameDraft)
	e.codeNameID = ""
	e.codeNameDraft = ""
	if b := e.blockByID(id); b != nil && b.CodeName != name {
		e.Engine.SetCodeName(id, name)
		e.sync()
	}
	e.codeNameAt = ui.Rect{}
	e.ready = false
	e.Focus()
	e.invalidate()
}

// cancelCodeNameEdit closes the name field without changing the block.
func (e *Editor) cancelCodeNameEdit() {
	if e.codeNameID == "" {
		return
	}
	e.codeNameID = ""
	e.codeNameDraft = ""
	e.codeNameAt = ui.Rect{}
	e.Focus()
	e.invalidate()
}

// codeNameEditor floats the name field over the card's header at the place
// the name box is painted, so it looks like typing directly into the box.
func (e *Editor) codeNameEditor(surface ui.Element) {
	c := ui.Current()
	id := e.codeNameID
	if id == "" || e.ReadOnly {
		return
	}
	bounds := e.surfaceBounds(surface)
	z := e.zoomFactor()
	if z <= 0 {
		z = 1
	}
	anchor := ui.Rect{
		X: bounds.X + e.codeNameAt.X,
		Y: bounds.Y + e.codeNameAt.Y + e.ownerVisualDY(id),
		W: e.codeNameAt.W,
		H: e.codeNameAt.H,
	}
	isDS := false
	if blk := e.blockByID(id); blk != nil && blk.DeepSeek {
		isDS = true
	}
	ds := e.deepSeekStyle()
	w := max(anchor.W, 160*z)
	h := max(anchor.H, 26*z)
	if isDS {
		// The DeepSeek name field is exactly the 24px name box, borderless,
		// filled with the interactive hover tint.
		w = anchor.W
		h = anchor.H
	}
	x := anchor.X
	if win := c.Size().Peek().Width; win > 0 && x+w > win-8 {
		x = max(8, win-8-w)
	}
	y := anchor.Y - (h-anchor.H)/2
	var inp *ui.TextInputElement
	themedOverlay(func() {
		rowStyle := s.Of(
			s.Position(s.Absolute),
			s.Left(x),
			s.Top(y),
			s.Width(w),
			s.Height(h),
			s.Background(e.page.Popover),
			s.BorderWidth(1),
			s.BorderColor(ui.Current().Theme().Accent),
			s.Radius(6*z),
			s.Padding(0, 8*z),
			s.Align(s.Center),
		)
		inputStyle := s.Of(
			s.Grow(1),
			s.MinWidth(0),
			s.MinHeight(0),
			s.Height(max(18*z, h-2*z)),
			s.FontSize(12*z),
			s.TextColor(e.page.CodeCard.HeaderInk),
			s.Background(s.Transparent),
			s.BorderWidth(0),
			s.Padding(0),
		)
		if isDS {
			rowStyle = s.Of(
				s.Position(s.Absolute),
				s.Left(x),
				s.Top(y),
				s.Width(w),
				s.Height(h),
				s.Background(ds.Hover),
				s.BorderWidth(0),
				s.Radius(dsNameRadius*z),
				s.Padding(0, dsNamePadX*z),
				s.Align(s.Center),
			)
			inputStyle = s.Of(
				s.Grow(1),
				s.MinWidth(0),
				s.MinHeight(0),
				s.Height(h),
				s.Font(deepSeekCodeFont),
				s.FontSize(12*z),
				s.TextColor(ds.Ink),
				s.PlaceholderColor(ds.Muted),
				s.CaretColor(ds.Ink),
				s.Background(s.Transparent),
				s.BorderWidth(0),
				s.Padding(0),
			)
		}
		// A row gives the field its horizontal direction, so Grow(1) widens
		// the input to the box instead of collapsing it to zero width.
		ui.Row().Style(rowStyle).Children(func() {
			inp = uimenu.TextInput(&e.codeNameDraft).Placeholder(i18n.T("命名"))
			inp.Label(i18n.T("代码块名称"))
			inp.Style(inputStyle).AutoFocus()
		})
		if inp == nil {
			return
		}
		inp.OnSubmit(func() {
			e.commitCodeNameEdit()
		})
		inp.OnTextKey(func(k ui.TextKey) bool {
			switch {
			case k.Key == ui.KeyEscape && k.Mods == 0:
				e.cancelCodeNameEdit()
				return true
			case k.Key == ui.KeyTab && k.Mods == 0:
				e.commitCodeNameEdit()
				return true
			}
			return false
		})
		inp.OnFocus(func(focused bool) {
			if !focused && e.codeNameID == id {
				e.commitCodeNameEdit()
			}
		})
	})
}

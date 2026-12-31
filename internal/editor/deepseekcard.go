package editor

import (
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The DeepSeek-style code block ("d```" / "```deepseek") is rendered after
// deepseek-ai/chat-demo's CodeBlock: a 40px banner (13px/20px system font)
// with a 6px padded row, a 12px/18px monospace language label, and a 36px
// radius-12 card body whose code is 13px/22px monospace with 16px padding.
// Nothing from the old window-card chrome (dots, chevrons, pills, badges,
// gutter, border, shadow) belongs here. The only interactions are the ones
// ArcMD adds on top of the official copy button: the language | name header,
// click-to-rename plus drag-to-widen on the name box, double-click folding and
// dragging the bottom edge to change height.
const (
	dsHeaderH      = float32(40)
	dsBannerPad    = float32(6)
	dsLangLeft     = float32(14) // container padding 6 + name margin-left 8
	dsSepGap       = float32(6)
	dsSepH         = float32(14)
	dsNameDefaultW = float32(180)
	dsNameMinW     = float32(56)
	dsNameMaxW     = float32(640)
	dsNameH        = float32(24)
	dsNamePadX     = float32(8)
	dsCopyH        = float32(28)
	dsCopyPadX     = float32(10)
	dsCopyIcon     = float32(14)
	dsCopyGap      = float32(3)
	dsCopyGapRight = float32(6) // banner padding on the right
	dsRadius       = float32(12)
	dsCopyRadius   = float32(8)
	dsNameRadius   = float32(6)
)

// deepSeekCodeFont is the official --ds-font-family-code stack.
const deepSeekCodeFont = `"Menlo", "Monaco", "Consolas", "Cascadia Mono", "Ubuntu Mono", "DejaVu Sans Mono", "Liberation Mono", "JetBrains Mono", "Fira Code", Courier, "Roboto Mono", "Courier New", sans-serif, system-ui`

func deepSeekLangName(label string) string {
	name := languageLabel(label)
	if name == i18n.T("纯文本") || name == "" {
		name = "Plain Text"
	}
	return name
}

// dsTextWidth measures one run of text with the given font. Geometry helpers
// are pure functions of the decoration, so they use a direct shape.
func dsTextWidth(text, family string, size float32, weight int) float32 {
	if text == "" {
		return 0
	}
	w, _ := textlayout.ShapeText(text, textlayout.Font{Family: family, Size: size, Weight: weight}.Style(), 0).Size()
	return w
}

func deepSeekCopyLabel(copied bool) string {
	if copied {
		return i18n.T("已复制")
	}
	return i18n.T("复制")
}

func deepSeekCopyWidthAt(z float32, copied bool) float32 {
	tw := dsTextWidth(deepSeekCopyLabel(copied), "system-ui", 13*z, 400)
	return (dsCopyPadX*2+dsCopyIcon+dsCopyGap)*z + tw
}

// deepSeekCopyRectState is the copy button rectangle for a decoration in the
// given copied state. It sits in the banner's 6px padding, right aligned.
func deepSeekCopyRectState(d decoration, copied bool) ui.Rect {
	z := codeDecZoom(d)
	w := deepSeekCopyWidthAt(z, copied)
	return ui.Rect{
		X: d.rect.X + d.rect.W - dsCopyGapRight*z - w,
		Y: d.rect.Y + dsBannerPad*z,
		W: w,
		H: dsCopyH * z,
	}
}

func (e *Editor) deepSeekIsCopied(d decoration) bool {
	if d.id != e.copiedID || e.copiedAt.IsZero() {
		return false
	}
	now := e.touchNow()
	return !now.IsZero() && now.Sub(e.copiedAt) >= 0 && now.Sub(e.copiedAt) < 1500*time.Millisecond
}

func (e *Editor) deepSeekCopyRect(d decoration) ui.Rect {
	return deepSeekCopyRectState(d, e.deepSeekIsCopied(d))
}

// deepSeekSeparatorRect is the 1x14 rule between the language name and the
// name box: 6px on both sides.
func deepSeekSeparatorRect(d decoration) ui.Rect {
	z := codeDecZoom(d)
	lw := dsTextWidth(deepSeekLangName(d.label), deepSeekCodeFont, 12*z, 0)
	x := d.rect.X + dsLangLeft*z + lw + dsSepGap*z
	return ui.Rect{
		X: x,
		Y: d.rect.Y + (dsHeaderH*z-dsSepH*z)/2,
		W: max(1, z),
		H: dsSepH * z,
	}
}

func deepSeekNameStartX(d decoration) float32 {
	sep := deepSeekSeparatorRect(d)
	return sep.X + sep.W + dsSepGap*codeDecZoom(d)
}

// deepSeekNameAvail is the room left for the name box before the copy button.
func deepSeekNameAvail(d decoration) float32 {
	z := codeDecZoom(d)
	x := deepSeekNameStartX(d)
	right := deepSeekCopyRectState(d, false).X
	return right - 10*z - x
}

// deepSeekNameBoxRect is the name box: 24px tall, radius 6, 8px side padding,
// 180px by default, 56..640 wide, shrinking to the space left of the copy
// button in a narrow card.
func deepSeekNameBoxRect(d decoration) ui.Rect {
	if d.kind != "code" || d.id == "" {
		return ui.Rect{}
	}
	z := codeDecZoom(d)
	x := deepSeekNameStartX(d)
	avail := deepSeekNameAvail(d)
	if avail < dsNameMinW*z {
		return ui.Rect{}
	}
	w := dsNameDefaultW * z
	if d.codeNameWidth > 0 {
		w = d.codeNameWidth * z
	}
	if w > dsNameMaxW*z {
		w = dsNameMaxW * z
	}
	if w > avail {
		w = avail
	}
	if w < dsNameMinW*z {
		w = dsNameMinW * z
	}
	return ui.Rect{
		X: x,
		Y: d.rect.Y + (dsHeaderH*z-dsNameH*z)/2,
		W: w,
		H: dsNameH * z,
	}
}

// deepSeekEllipsizeName shortens a name to fit the box, with a trailing
// ellipsis as text-overflow: ellipsis does.
func deepSeekEllipsizeName(text string, size, width float32) string {
	if width <= 0 {
		return ""
	}
	if dsTextWidth(text, deepSeekCodeFont, size, 0) <= width {
		return text
	}
	rs := []rune(text)
	for len(rs) > 0 {
		rs = rs[:len(rs)-1]
		if dsTextWidth(string(rs)+"…", deepSeekCodeFont, size, 0) <= width {
			return string(rs) + "…"
		}
	}
	return "…"
}

// paintDeepSeekDecoration draws the card: body fill, banner, the optional
// line-change marks and the bottom resize grip. The code text itself is drawn
// afterwards by the row pass; its layout starts below the banner.
func (e *Editor) paintDeepSeekDecoration(p *ui.Painter, bounds ui.Rect, d decoration, ddx, ddy float32) {
	ds := e.deepSeekStyle()
	z := codeDecZoom(d)
	rad := dsRadius * z
	headerH := dsHeaderH * z
	cardH, openT, _ := e.codeVisualMetrics(d)
	card := ui.Rect{
		X: bounds.X + d.rect.X + ddx,
		Y: bounds.Y + d.rect.Y + ddy,
		W: d.rect.W,
		H: cardH,
	}
	p.Fill(card, ds.Fill, rad)
	p.Clip(card, rad, func() {
		p.Fill(ui.Rect{X: card.X, Y: card.Y, W: card.W, H: min(headerH, card.H)}, ds.HeaderFill, 0)
		if openT > 0.01 && card.H > headerH+2 {
			bodyClip := ui.Rect{X: card.X, Y: card.Y + headerH, W: card.W, H: max(0, card.H-headerH)}
			p.Clip(bodyClip, 0, func() {
				e.paintCodeLineChanges(p, ui.Rect{X: bounds.X + ddx, Y: bounds.Y + ddy, W: d.rect.W, H: d.rect.H}, d, openT)
			})
		}
		// A folded DeepSeek card keeps the first code line under its banner,
		// matching the native card's one-line preview.
		if d.codeFolded && card.H > headerH+2 {
			prevDoc := codeFoldedPreviewRect(d)
			prevRect := ui.Rect{X: card.X, Y: card.Y + headerH, W: card.W, H: max(0, card.H-headerH)}
			if prevDoc.W > 0 && e.hovered(prevDoc, 0) {
				p.Fill(prevRect, ds.Hover, 0)
			}
			if b := e.blockByID(d.id); b != nil && prevRect.H >= 10*z {
				maxRunes := max(16, int((card.W-32*z)/max(1, 7.6*z)))
				line, empty := codeFirstPreviewLine(b.Text(), maxRunes)
				var tl *textlayout.TextLayout
				ink := ds.Muted
				if empty {
					tl = e.cachedTextLayout(i18n.T("空代码块"), textlayout.Font{Family: "system-ui", Size: 12.5 * z})
					ink = ds.Muted.Alpha(0.65)
				} else {
					tl = e.cachedTextLayout(line, textlayout.Font{Family: deepSeekCodeFont, Size: 12.5 * z})
				}
				_, th := tl.Size()
				py := card.Y + headerH + (codeFoldedPreviewH(z)-th)/2
				availW := max(16, card.W-32*z)
				p.Clip(ui.Rect{X: card.X + 16*z, Y: card.Y + headerH, W: availW, H: prevRect.H}, 0, func() {
					tl.Draw(p, card.X+16*z, py, ink)
				})
			}
		}
		// Keep the header banner visible when the card is folded: it stays
		// the card's top bar (language, name and copy) even at header height.
		if card.H >= headerH-0.5 {
			e.paintDeepSeekHeader(p, card, d, z, ds)
		}
	})
	if !e.printing && !e.ReadOnly && !d.codeFolded && (e.codeResizeID == d.id || e.hovered(codeResizeEdgeRect(d), 0)) {
		// Centred 36x3 grip on the bottom edge, 4px above it.
		gw, gh := 36*z, 3*z
		grip := ui.Rect{X: card.X + (card.W-gw)/2, Y: card.Y + card.H - 4*z - gh, W: gw, H: gh}
		alpha := float32(0.55)
		if e.codeResizeID == d.id {
			alpha = 1
		}
		p.Fill(grip, ds.Muted.Alpha(0.8*alpha), gh/2)
	}
}

// paintDeepSeekHeader draws the banner content inside the card's rounded clip:
// the language name, the separator, the name box (hover fill and grip while
// active) and the official copy button.
func (e *Editor) paintDeepSeekHeader(p *ui.Painter, card ui.Rect, d decoration, z float32, ds DeepSeekCodeStyle) {
	ox, oy := card.X-d.rect.X, card.Y-d.rect.Y
	headerH := dsHeaderH * z
	langFont := textlayout.Font{Family: deepSeekCodeFont, Size: 12 * z}
	// Language: 12px monospace label-primary, 14px from the card edge.
	ltl := e.cachedTextLayout(deepSeekLangName(d.label), langFont)
	_, lh := ltl.Size()
	ltl.Draw(p, card.X+dsLangLeft*z, card.Y+(headerH-lh)/2, ds.Ink)
	// 1x14 separator, rgba(label-secondary, 0.4).
	sep := deepSeekSeparatorRect(d)
	sep.X += ox
	sep.Y += oy
	p.Fill(sep, ds.Muted.Alpha(0.4), 0)
	// Name box.
	docBox := deepSeekNameBoxRect(d)
	if docBox.W > 0 {
		box := docBox
		box.X += ox
		box.Y += oy
		dragging := e.codeNameResizeID == d.id
		editing := e.codeNameID == d.id
		hover := e.hovered(docBox, 0)
		if hover || dragging || editing {
			p.Fill(box, ds.Hover, dsNameRadius*z)
		}
		if !editing {
			name := ""
			if b := e.blockByID(d.id); b != nil {
				name = strings.TrimSpace(b.CodeName)
			}
			innerX := box.X + dsNamePadX*z
			innerW := max(0, box.W-2*dsNamePadX*z)
			if name == "" {
				tl := e.cachedTextLayout(i18n.T("命名"), langFont)
				_, th := tl.Size()
				tl.Draw(p, innerX, box.Y+(box.H-th)/2, ds.Muted)
			} else {
				shown := deepSeekEllipsizeName(name, 12*z, innerW)
				tl := e.cachedTextLayout(shown, langFont)
				_, th := tl.Size()
				inner := ui.Rect{X: innerX, Y: box.Y, W: innerW, H: box.H}
				p.Clip(inner, 0, func() {
					tl.Draw(p, innerX, box.Y+(box.H-th)/2, ds.Ink)
				})
			}
			if hover || dragging {
				// Double-line grip on the right: 1.5x12 lines, gap 3, radius 1.
				gripInk := ds.Muted.Alpha(0.8)
				if dragging {
					gripInk = ds.Ink
				}
				gx := box.X + box.W - 9*z
				gy := box.Y + (box.H-12*z)/2
				p.Fill(ui.Rect{X: gx, Y: gy, W: 1.5 * z, H: 12 * z}, gripInk, 1*z)
				p.Fill(ui.Rect{X: gx + 4.5*z, Y: gy, W: 1.5 * z, H: 12 * z}, gripInk, 1*z)
			}
		}
	}
	// Copy button: 28px tall, radius 8, 10px side padding, 14px official
	// icon, 3px gap, 13px/20px label-secondary text.
	docCB := e.deepSeekCopyRect(d)
	cr := docCB
	cr.X += ox
	cr.Y += oy
	copied := e.deepSeekIsCopied(d)
	if copied {
		p.RepaintAfter(1500*time.Millisecond - p.Now().Sub(e.copiedAt))
	}
	if e.hovered(docCB, 0) && e.pointerInside {
		p.Fill(cr, ds.Hover, dsCopyRadius*z)
	}
	icon, label := iconDeepSeekCopy, deepSeekCopyLabel(false)
	if copied {
		icon, label = iconDeepSeekCheck, deepSeekCopyLabel(true)
	}
	iconS := dsCopyIcon * z
	p.Icon(icon, ui.Rect{X: cr.X + dsCopyPadX*z, Y: cr.Y + (cr.H-iconS)/2, W: iconS, H: iconS}, ds.Muted)
	tl := e.cachedTextLayout(label, textlayout.Font{Family: "system-ui", Size: 13 * z})
	_, th := tl.Size()
	tl.Draw(p, cr.X+dsCopyPadX*z+iconS+dsCopyGap*z, cr.Y+(cr.H-th)/2, ds.Muted)
}

// paintDeepSeekOverlay draws the vertical scrollbar of a height-limited
// DeepSeek card. The official block has no footer: a shorter height simply
// scrolls, and the bar follows ArcMD's hover/scroll visibility rules.
func (e *Editor) paintDeepSeekOverlay(p *ui.Painter, bounds ui.Rect, d decoration, t *ui.Theme) {
	if e.printing || d.id == "" || d.codeFolded {
		return
	}
	idx, ok := e.rowIDs[d.id]
	if !ok {
		return
	}
	barBox, _, viewH, contentH, scrollY, compact := e.codeVScrollFor(*e.indexedRow(idx))
	if !compact {
		return
	}
	z := codeDecZoom(d)
	ddx, ddy := e.decorationOffset(d)
	cardH, openT, _ := e.codeVisualMetrics(d)
	if openT <= 0.05 {
		return
	}
	card := ui.Rect{X: bounds.X + d.rect.X + ddx, Y: bounds.Y + d.rect.Y + ddy, W: d.rect.W, H: cardH}
	barBox.X += bounds.X + ddx
	barBox.Y += bounds.Y + ddy
	inner := ui.Rect{X: card.X, Y: card.Y + dsHeaderH*z, W: card.W, H: max(0, card.H-dsHeaderH*z)}
	p.Clip(inner, 0, func() {
		if e.hovered(d.rect, 0) || e.codeVBarDrag == d.id || scrollY > 0 {
			p.Scrollbar(ui.Scrollbar{Box: barBox, Horizontal: false, View: viewH, Content: contentH, Offset: scrollY}, ui.ScrollbarState{Dragging: e.codeVBarDrag == d.id})
		}
	})
}

// handleDeepSeekCodePointer owns pointer presses on a DeepSeek card: copy,
// name drag, name edit, bottom-edge height drag, header double-click fold.
// Nothing else (language picker, wrap pill, expand pill, fold badge) exists.
func (e *Editor) handleDeepSeekCodePointer(d decoration, x, y float32, clicks int, in func(ui.Rect) bool) bool {
	if in(e.deepSeekCopyRect(d)) {
		e.copyBlock(d.id)
		return true
	}
	if !e.ReadOnly && in(codeNameResizeHandleRect(d)) {
		e.startCodeNameResize(d, x)
		return true
	}
	if !e.ReadOnly && in(codeNameBoxRect(d)) {
		e.openCodeNameEditor(d)
		return true
	}
	if !e.ReadOnly && !d.codeFolded && in(codeResizeEdgeRect(d)) {
		e.startCodeResize(d, y)
		return true
	}
	if in(codeHeaderRect(d)) {
		e.colorOpen = false
		e.closeLangPicker()
		e.ToggleCodeFold(d.id)
		return true
	}
	if d.codeFolded && in(codeFoldedPreviewRect(d)) {
		e.ToggleCodeFold(d.id)
		return true
	}
	return false
}

func (e *Editor) deepSeekCodeCursor(d decoration, x, y float32) (s.CursorShape, bool) {
	in := func(r ui.Rect) bool {
		return r.W > 0 && r.H > 0 && x >= r.X && x <= r.X+r.W && y >= r.Y && y <= r.Y+r.H
	}
	if in(e.deepSeekCopyRect(d)) {
		return s.CursorPointer, true
	}
	if !e.ReadOnly && in(codeNameResizeHandleRect(d)) {
		return s.CursorResizeEW, true
	}
	if !e.ReadOnly && in(codeNameBoxRect(d)) {
		return s.CursorText, true
	}
	if !e.ReadOnly && !d.codeFolded && in(codeResizeEdgeRect(d)) {
		return s.CursorResizeNS, true
	}
	if in(codeHeaderRect(d)) || d.codeFolded && in(codeFoldedPreviewRect(d)) {
		return s.CursorPointer, true
	}
	if !d.codeFolded {
		if idx, ok := e.rowIDs[d.id]; ok {
			barBox, _, _, _, _, compact := e.codeVScrollFor(*e.indexedRow(idx))
			if compact && in(barBox) {
				return s.CursorDefault, true
			}
		}
	}
	return s.CursorDefault, false
}

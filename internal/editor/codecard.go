package editor

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func codeCardRadius(z float32) float32       { return 12 * z }
func codeHeaderHeight(z float32) float32     { return 36 * z }
func codeFoldedPreviewH(z float32) float32   { return 32 * z }
func codeFoldedCardHeight(z float32) float32 { return codeHeaderHeight(z) + codeFoldedPreviewH(z) }

func codeDecZoom(d decoration) float32 {
	if d.codeZoom > 0 {
		return d.codeZoom
	}
	return 1
}

func isNormalCodeBlock(b *document.Block) bool {
	return b != nil && b.Kind == "code" && !isMermaidBlock(b) && !isWhiteboardBlock(b)
}

func (e *Editor) isCodeFolded(b *document.Block) bool {
	return !e.printing && isNormalCodeBlock(b) && b.Folded
}

// IsCodeFolded reports whether the code block with id is currently folded.
func (e *Editor) IsCodeFolded(id string) bool {
	return e.isCodeFolded(e.blockByID(id))
}

// ToggleCodeFold folds or unfolds a normal code block without affecting sibling
// blocks or recording an undo step. If the caret currently sits inside the code
// block, revealKey is synchronized so the next frame does not immediately
// re-open it.
func (e *Editor) ToggleCodeFold(id string) {
	b := e.blockByID(id)
	if !isNormalCodeBlock(b) {
		return
	}
	if b.Folded {
		e.unfoldPending = true
	}
	if e.langOpen && e.langID == id {
		e.closeLangPicker()
	}
	e.Engine.ToggleFold(id)
	e.sync()
	e.revealKey = [2]uint64{e.Revision(), uint64(e.Caret)}
	e.reveal = false
	e.ready = false
}

func (e *Editor) populateCodeDecoration(d *decoration, b *document.Block, r row) {
	d.label = b.Language
	d.id = b.ID
	d.codeZoom = e.zoomFactor()
	d.codeFolded = r.codeFolded
	d.codeCompact = r.codeCompact
	d.codeExpandable = r.codeExpandable
	d.codeLineCount = codeLineCount(b.Text())
	d.codeNoWrap = e.isCodeNoWrap(b)
	d.codeNameWidth = b.CodeNameWidth
	d.codeDeepSeek = b.DeepSeek
}

type codeLabelKey struct {
	text string
	size float32
}

var codeLabelWidths = struct {
	sync.Mutex
	values map[codeLabelKey]float32
}{values: make(map[codeLabelKey]float32)}

// Header controls reuse unwrapped system-font metrics. The translated label
// and its exact scaled size key the cache; custom fence names cannot grow it
// without limit.
func codeLabelWidth(text string, size float32) float32 {
	if text == "" {
		return 0
	}
	font := textlayout.Font{Family: "system-ui", Size: size, Weight: 500}
	if len(text) > 128 {

		w, _ := textlayout.ShapeText(text, font.Style(), 0).Size()
		return w
	}
	key := codeLabelKey{text, size}
	codeLabelWidths.Lock()
	defer codeLabelWidths.Unlock()
	if w, ok := codeLabelWidths.values[key]; ok {
		return w
	}
	w, _ := textlayout.ShapeText(text, font.Style(), 0).Size()
	if len(codeLabelWidths.values) >= 256 {
		clear(codeLabelWidths.values)
	}
	key.text = strings.Clone(key.text)
	codeLabelWidths.values[key] = w
	return w
}

func codeHeaderRect(d decoration) ui.Rect {
	return ui.Rect{X: d.rect.X, Y: d.rect.Y, W: d.rect.W, H: codeHeaderHeightDec(d)}
}

// codeHeaderHeightDec is the banner height of a decoration: 40px for the
// DeepSeek (chat-demo) card, 36px for every other code card.
func codeHeaderHeightDec(d decoration) float32 {
	z := codeDecZoom(d)
	if d.codeDeepSeek {
		return dsHeaderH * z
	}
	return codeHeaderHeight(z)
}

// codeHeaderHeightForBlock is codeHeaderHeightDec for callers that only have
// the block (folded row handles, caret placement).
func codeHeaderHeightForBlock(b *document.Block, z float32) float32 {
	if b != nil && b.DeepSeek {
		return dsHeaderH * z
	}
	return codeHeaderHeight(z)
}

// codeFoldedCardHeightFor is the visible height of a folded code card: the
// DeepSeek banner plus one preview line, and other cards their own header plus
// the same one-line preview strip.
func codeFoldedCardHeightFor(b *document.Block, z float32) float32 {
	if b != nil && b.DeepSeek {
		return dsHeaderH*z + codeFoldedPreviewH(z)
	}
	return codeFoldedCardHeight(z)
}

func codeHasWindowDots(d decoration) bool {
	if d.codeDeepSeek {
		return false
	}
	z := codeDecZoom(d)
	return d.rect.W >= 240*z
}

// defaultDeepSeekStyle is the DeepSeek card's dark palette for a page that
// leaves it empty, as the zero Page of tests and other hosts does. It is
// deepseek-ai/chat-demo's dark panel: body #1B1B1C, banner #2C2C2E.
var defaultDeepSeekStyle = DeepSeekCodeStyle{
	Fill:       s.Hex("#1B1B1C"),
	HeaderFill: s.Hex("#2C2C2E"),
	Ink:        s.Hex("#F9FAFB"),
	Muted:      s.Hex("#CFD3D6"),
	Hover:      s.Hex("#FFFFFF14"),
	Active:     s.Hex("#FFFFFF24"),
	Text:       s.Hex("#F9FAFB"),
	Tokens: CodeTokens{
		Comment:   s.Hex("#8DA1B9"),
		Keyword:   s.Hex("#E9AE7E"),
		String:    s.Hex("#91D076"),
		Number:    s.Hex("#E6D37A"),
		Type:      s.Hex("#6CB8E6"),
		Function:  s.Hex("#C699E3"),
		Constant:  s.Hex("#E6D37A"),
		Decorator: s.Hex("#F4ADF4"),
		Operator:  s.Hex("#E9AE7E"),
	},
}

// deepSeekStyle is the card's palette: the page's, or the built-in dark set
// when the host left it empty.
func (e *Editor) deepSeekStyle() DeepSeekCodeStyle {
	if ds := e.page.DeepSeek; ds.Text != (s.Color{}) {
		return ds
	}
	return defaultDeepSeekStyle
}

// deepSeekPage is the page a DeepSeek-style block's text is shaped and
// highlighted with, so its fallback ink and syntax colors sit on the card's
// dark body whatever the page's paper is.
func (e *Editor) deepSeekPage() Page {
	ds := e.deepSeekStyle()
	pg := e.page
	pg.CodeText = ds.Text
	pg.Tokens = ds.Tokens
	pg.Placeholder = ds.Muted
	return pg
}

// deepSeekCardStyle maps the DeepSeek palette onto the window-card tokens so
// that any shared chrome that still reads them stays in the card's own colors.
func deepSeekCardStyle(ds DeepSeekCodeStyle) CodeCardStyle {
	return CodeCardStyle{
		BorderHover:    ds.Hover,
		HeaderFill:     ds.HeaderFill,
		HeaderDivider:  ds.HeaderFill,
		HeaderInk:      ds.Ink,
		HeaderMuted:    ds.Muted,
		PillFill:       ds.Hover,
		PillHover:      ds.Active,
		ActivePillFill: ds.Active,
		ActivePillInk:  ds.Ink,
		BadgeFill:      ds.Hover,
		CopiedFill:     ds.Hover,
		CopiedInk:      ds.Ink,
		LineNumber:     ds.Muted,
		PreviewHover:   ds.Hover,
	}
}

// codePalette picks the page and window-card tokens a code card draws with: the
// page's own, or the DeepSeek card's constant dark set for a "d```" block, so
// its body, outline and header stay dark on light and dark paper alike.
func (e *Editor) codePalette(d decoration) (Page, CodeCardStyle) {
	if !d.codeDeepSeek {
		return e.page, e.page.CodeCard
	}
	ds := e.deepSeekStyle()
	pg := e.deepSeekPage()
	pg.CodeFill = ds.Fill
	pg.CodeBorder = ds.HeaderFill
	return pg, deepSeekCardStyle(ds)
}

func codeWindowDotRect(d decoration, idx int) ui.Rect {
	if !codeHasWindowDots(d) || idx < 0 || idx > 2 {
		return ui.Rect{}
	}
	z := codeDecZoom(d)
	diam := 10 * z
	return ui.Rect{
		X: d.rect.X + (14+float32(idx)*16)*z,
		Y: d.rect.Y + (codeHeaderHeight(z)-diam)/2,
		W: diam,
		H: diam,
	}
}

func codeFoldButton(d decoration) ui.Rect {
	if d.kind != "code" {
		return ui.Rect{}
	}
	z := codeDecZoom(d)
	x := d.rect.X + 10*z
	if codeHasWindowDots(d) {
		x = d.rect.X + 64*z
	}
	h := 24 * z
	return ui.Rect{X: x, Y: d.rect.Y + (codeHeaderHeight(z)-h)/2, W: h, H: h}
}

func codeLanguagePillRect(d decoration, readOnly bool) ui.Rect {
	z := codeDecZoom(d)
	fb := codeFoldButton(d)
	x := fb.X + fb.W + 4*z
	h := 24 * z
	y := d.rect.Y + (codeHeaderHeight(z)-h)/2
	tw := codeLabelWidth(CodeLanguageLabel(d.label), 12*z)
	extra := 28 * z
	if readOnly {
		extra = 18 * z
	}
	w := max(56*z, tw+extra)
	cb := copyButton(d)
	maxW := max(44*z, cb.X-8*z-x)
	w = min(w, maxW)
	return ui.Rect{X: x, Y: y, W: w, H: h}
}

func codeCopyPillWidth(z float32) float32 {
	wCopy := codeLabelWidth(i18n.T("复制"), 11.5*z)
	wCopied := codeLabelWidth(i18n.T("已复制"), 11.5*z)
	return max(58*z, max(wCopy, wCopied)+12*z+4*z+16*z)
}

func codeFoldedBadgeRect(d decoration) ui.Rect {
	if d.kind != "code" || !d.codeFolded {
		return ui.Rect{}
	}
	z := codeDecZoom(d)
	cb := copyButton(d)
	lb := languageButton(d)
	label := fmt.Sprintf(i18n.T("%d 行"), max(1, d.codeLineCount))
	tw := codeLabelWidth(label, 11*z)
	w := tw + 16*z
	h := 22 * z
	x := cb.X - 6*z - w
	if x <= lb.X+lb.W+8*z {
		return ui.Rect{}
	}
	return ui.Rect{X: x, Y: d.rect.Y + (codeHeaderHeight(z)-h)/2, W: w, H: h}
}

func codeHeaderExpandButton(d decoration) ui.Rect {
	if d.kind != "code" || d.codeFolded || !d.codeExpandable {
		return ui.Rect{}
	}
	z := codeDecZoom(d)
	cb := copyButton(d)
	lb := languageButton(d)
	label := i18n.T("收起高度")
	if d.codeCompact {
		label = i18n.T("展开全部")
	}
	tw := codeLabelWidth(label, 11.5*z)
	w := tw + 12*z + 4*z + 16*z
	h := 24 * z
	x := cb.X - 6*z - w
	if x <= lb.X+lb.W+8*z {
		return ui.Rect{}
	}
	return ui.Rect{X: x, Y: d.rect.Y + (codeHeaderHeight(z)-h)/2, W: w, H: h}
}

func codeFoldedPreviewRect(d decoration) ui.Rect {
	if d.kind != "code" || !d.codeFolded {
		return ui.Rect{}
	}
	hh := codeHeaderHeightDec(d)
	return ui.Rect{X: d.rect.X, Y: d.rect.Y + hh, W: d.rect.W, H: max(0, d.rect.H-hh)}
}

func codeFirstPreviewLine(text string, maxRunes int) (line string, empty bool) {
	for _, raw := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		trimmed = strings.Join(strings.Fields(trimmed), " ")
		if maxRunes > 0 && utf8.RuneCountInString(trimmed) > maxRunes {
			rs := []rune(trimmed)
			trimmed = string(rs[:maxRunes]) + "…"
		}
		return trimmed, false
	}
	return "", true
}

func (e *Editor) handleCodeCardPointer(d decoration, x, y float32, clicks int) bool {
	if d.kind != "code" || d.id == "" {
		return false
	}
	in := func(r ui.Rect) bool {
		return r.W > 0 && r.H > 0 && x >= r.X && x <= r.X+r.W && y >= r.Y && y <= r.Y+r.H
	}
	if d.codeDeepSeek {
		return e.handleDeepSeekCodePointer(d, x, y, clicks, in)
	}
	if in(codeFoldButton(d)) {
		e.ToggleCodeFold(d.id)
		return true
	}
	if !e.ReadOnly && in(codeLanguagePillRect(d, false)) {
		e.toggleLangPicker(d.id, codeLanguagePillRect(d, false))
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
	if in(copyButton(d)) {
		e.copyBlock(d.id)
		return true
	}
	if d.codeFolded && in(codeFoldedBadgeRect(d)) {
		e.ToggleCodeFold(d.id)
		return true
	}
	if !d.codeFolded && in(codeHeaderExpandButton(d)) && (e.hovered(d.rect, 0) || !d.codeCompact) {
		e.ToggleCodeExpand(d.id)
		return true
	}
	if (d.codeNoWrap || e.hovered(d.rect, 0)) && in(wrapButton(d)) {
		e.ToggleCodeWrap(d.id)
		return true
	}
	if codeHasWindowDots(d) {
		if in(codeWindowDotRect(d, 1)) {
			e.ToggleCodeFold(d.id)
			return true
		}
		if in(codeWindowDotRect(d, 2)) {
			if d.codeFolded {
				e.ToggleCodeFold(d.id)
			} else if d.codeExpandable {
				e.ToggleCodeExpand(d.id)
			}
			return true
		}
	}
	if !d.codeFolded && e.hasCodeExpandButton(d) && in(e.codeExpandRect(d)) {
		e.ToggleCodeExpand(d.id)
		return true
	}
	if d.codeFolded && in(codeFoldedPreviewRect(d)) {
		e.ToggleCodeFold(d.id)
		return true
	}
	if !e.ReadOnly && in(codeResizeEdgeRect(d)) {
		e.startCodeResize(d, y)
		return true
	}
	if in(codeHeaderRect(d)) {
		e.colorOpen = false
		e.closeLangPicker()
		e.ToggleCodeFold(d.id)
		return true
	}
	return false
}

func (e *Editor) codeCardCursor(x, y float32) (s.CursorShape, bool) {
	in := func(r ui.Rect) bool {
		return r.W > 0 && r.H > 0 && x >= r.X && x <= r.X+r.W && y >= r.Y && y <= r.Y+r.H
	}
	for i := range e.decorationSpace.between(y-28, y+28) {
		d := *e.indexedDecoration(i)
		if d.kind != "code" || d.id == "" {
			continue
		}
		if d.codeDeepSeek {
			if shape, ok := e.deepSeekCodeCursor(d, x, y); ok {
				return shape, true
			}
			continue
		}
		if in(codeFoldButton(d)) {
			return s.CursorPointer, true
		}
		if !e.ReadOnly && in(codeLanguagePillRect(d, false)) {
			return s.CursorPointer, true
		}
		if !e.ReadOnly && in(codeNameResizeHandleRect(d)) {
			return s.CursorResizeEW, true
		}
		if !e.ReadOnly && in(codeNameBoxRect(d)) {
			return s.CursorText, true
		}
		if in(copyButton(d)) {
			return s.CursorPointer, true
		}
		if d.codeFolded && in(codeFoldedBadgeRect(d)) {
			return s.CursorPointer, true
		}
		if !d.codeFolded && in(codeHeaderExpandButton(d)) && (e.hovered(d.rect, 0) || !d.codeCompact) {
			return s.CursorPointer, true
		}
		if (d.codeNoWrap || e.hovered(d.rect, 0)) && in(wrapButton(d)) {
			return s.CursorPointer, true
		}
		if codeHasWindowDots(d) {
			if in(codeWindowDotRect(d, 1)) {
				return s.CursorPointer, true
			}
			if in(codeWindowDotRect(d, 2)) && (d.codeFolded || d.codeExpandable) {
				return s.CursorPointer, true
			}
		}
		if !d.codeFolded && e.hasCodeExpandButton(d) && in(e.codeExpandRect(d)) {
			return s.CursorPointer, true
		}
		if d.codeFolded && in(codeFoldedPreviewRect(d)) {
			return s.CursorPointer, true
		}
		if !e.ReadOnly && in(codeResizeEdgeRect(d)) {
			return s.CursorResizeNS, true
		}
		if in(codeHeaderRect(d)) {
			return s.CursorPointer, true
		}
		if !d.codeFolded {
			if idx, ok := e.rowIDs[d.id]; ok {
				r := *e.indexedRow(idx)
				if barBox, _, availW, contentW, _, noWrap := e.codeScrollFor(r); noWrap && contentW > availW+1 {
					track := ui.Rect{X: barBox.X, Y: barBox.Y + barBox.H - 14, W: barBox.W, H: 14}
					if in(track) {
						return s.CursorDefault, true
					}
				}
				if barBox, _, _, _, _, compact := e.codeVScrollFor(r); compact && in(barBox) {
					return s.CursorDefault, true
				}
			}
		}
	}
	return s.CursorDefault, false
}

func scaleColorAlpha(c s.Color, factor float32) s.Color {
	if factor >= 1 {
		return c
	}
	if factor <= 0 {
		return c.Alpha(0)
	}
	return c.Alpha(float32(c.A) / 255 * factor)
}

func (e *Editor) codeCardAt(x, y float32) string {
	for i := range e.decorationSpace.between(y, y) {
		d := e.indexedDecoration(i)
		if d.kind == "code" && d.rect.Contains(ui.Point{X: x, Y: y}) {
			return d.id
		}
	}
	return ""
}

// codeCardInteraction keeps the initiating card lit while a press, block drag,
// or menu owns the pointer. The caret and selection never affect this highlight.
func (e *Editor) codeCardInteraction() (id string, held bool) {
	switch {
	case e.ctxMenuOpen:
		return e.contextCodeID, true
	case e.menuOpen:
		return e.menuID, true
	case e.langOpen:
		return e.langID, true
	case e.dragID != "":
		return e.dragID, true
	case e.codeNameID != "":
		return e.codeNameID, true
	case e.codeResizeID != "":
		return e.codeResizeID, true
	case e.pressedCodeID != "":
		return e.pressedCodeID, true
	default:
		return "", false
	}
}

func (e *Editor) codeCardHoverTarget(d decoration) float32 {
	if id, held := e.codeCardInteraction(); held {
		if id != "" && d.id == id {
			return 1
		}
	} else if e.hovered(d.rect, 0) {
		return 1
	}
	return 0
}

func (e *Editor) codeVisualMetrics(d decoration) (cardH, openT, hoverT float32) {
	cardH = d.rect.H
	if d.codeFolded {
		openT = 0
	} else {
		openT = 1
	}
	if !e.printing {
		hoverT = e.codeCardHoverTarget(d)
	}
	if e.printing || e.reduceMotion || e.motion.codeCards == nil {
		return cardH, openT, hoverT
	}
	if cm, ok := e.motion.codeCards[d.id]; ok {
		cardH = max(codeHeaderHeightDec(d), d.rect.H+cm.dh)
		openT = min(1, max(0, cm.open))
		hoverT = min(1, max(0, cm.hover))
	}
	return cardH, openT, hoverT
}

// paintCodeCardDecoration paints the Ray.so card elevation, body, window header
// bar, traffic-light dots, fold chevron, language selector pill, folded single-line
// preview, and gutter line numbers before selection and syntax text are drawn.
func (e *Editor) paintCodeCardDecoration(p *ui.Painter, bounds ui.Rect, d decoration, ddx, ddy float32) {
	if d.codeDeepSeek {
		e.paintDeepSeekDecoration(p, bounds, d, ddx, ddy)
		return
	}
	pg, cc := e.codePalette(d)
	z := codeDecZoom(d)
	rad := pg.CornerRadius(codeCardRadius(z))
	headerH := codeHeaderHeight(z)
	cardH, openT, hoverT := e.codeVisualMetrics(d)

	card := ui.Rect{
		X: bounds.X + d.rect.X + ddx,
		Y: bounds.Y + d.rect.Y + ddy,
		W: d.rect.W,
		H: cardH,
	}

	if !e.printing && cc.Shadow.A > 0 {
		p.Fill(ui.Rect{X: card.X, Y: card.Y + 1.5*z, W: card.W, H: card.H}, cc.Shadow, rad)
	}
	p.Fill(card, pg.CodeFill, rad)

	p.Clip(card, rad, func() {
		p.Fill(ui.Rect{X: card.X, Y: card.Y, W: card.W, H: headerH}, cc.HeaderFill, 0)
		p.Fill(ui.Rect{X: card.X, Y: card.Y + headerH - 1, W: card.W, H: 1}, cc.HeaderDivider, 0)

		if !e.printing && openT < 0.99 {
			previewAlpha := 1 - openT
			prevDoc := codeFoldedPreviewRect(d)
			prevRect := ui.Rect{
				X: card.X,
				Y: card.Y + headerH,
				W: card.W,
				H: max(0, card.H-headerH),
			}
			if d.codeFolded && prevDoc.W > 0 && e.hovered(prevDoc, 0) {
				p.Fill(prevRect, scaleColorAlpha(cc.PreviewHover, previewAlpha), 0)
			}
			if b := e.blockByID(d.id); b != nil && prevRect.H >= 10*z {
				maxRunes := max(16, int((card.W-36*z)/max(1, 7.6*z)))
				line, empty := codeFirstPreviewLine(b.Text(), maxRunes)
				var tl *textlayout.TextLayout
				var ink s.Color
				if empty {
					tl = e.cachedTextLayout(i18n.T("空代码块"), textlayout.Font{Family: "system-ui", Size: 12.5 * z})
					ink = scaleColorAlpha(pg.Placeholder, previewAlpha)
				} else {
					tl = e.cachedTextLayout(line, textlayout.Font{Family: e.codeFamily(), Size: 12.5 * z})
					ink = scaleColorAlpha(cc.HeaderMuted, previewAlpha)
				}
				_, th := tl.Size()
				py := card.Y + headerH + (codeFoldedPreviewH(z)-th)/2
				availW := max(16, card.W-32*z)
				p.Clip(ui.Rect{X: card.X + 16*z, Y: card.Y + headerH, W: availW, H: prevRect.H}, 0, func() {
					tl.Draw(p, card.X+16*z, py, ink)
				})
			}
		}

		if openT > 0.01 && card.H > headerH+2 {
			bodyClip := ui.Rect{
				X: card.X,
				Y: card.Y + headerH,
				W: card.W,
				H: max(0, card.H-headerH-1),
			}
			p.Clip(bodyClip, 0, func() {
				e.paintCodeLineChanges(p, ui.Rect{X: bounds.X + ddx, Y: bounds.Y + ddy, W: bounds.W, H: bounds.H}, d, openT)
				if !d.codeDeepSeek {
					// The DeepSeek card has no gutter, so no line numbers either.
					e.paintCodeLineNumbers(p, ui.Rect{X: bounds.X + ddx, Y: bounds.Y + ddy, W: bounds.W, H: bounds.H}, d, openT)
				}
			})
		}
	})

	if card.W > 4 && card.H > 4 && cc.InnerRim.A > 0 {
		p.Border(ui.Rect{X: card.X + 1, Y: card.Y + 1, W: card.W - 2, H: card.H - 2}, cc.InnerRim, 1, max(0, rad-1))
	}
	// An in-progress operation highlights exactly its own card, even while
	// the ordinary hover animation is still catching up.
	highlightT := hoverT
	if _, held := e.codeCardInteraction(); !e.printing && held {
		highlightT = e.codeCardHoverTarget(d)
	}
	p.Border(card, pg.CodeBorder.Mix(cc.BorderHover, highlightT), 1, rad)

	if !e.printing && !e.ReadOnly && !d.codeFolded && (e.codeResizeID == d.id || e.hovered(codeResizeEdgeRect(d), 0)) {
		// A small grip on the bottom edge shows the card's height can be dragged.
		gw, gh := 36*z, 3*z
		grip := ui.Rect{X: card.X + (card.W-gw)/2, Y: card.Y + card.H - gh - 4*z, W: gw, H: gh}
		p.Fill(grip, cc.HeaderMuted.Alpha(0.55), gh/2)
	}

	e.paintCodeHeaderLeft(p, bounds, d, ddx, ddy, openT, highlightT)
}

func (e *Editor) paintCodeHeaderLeft(p *ui.Painter, bounds ui.Rect, d decoration, ddx, ddy, openT, highlightT float32) {
	_, cc := e.codePalette(d)
	z := codeDecZoom(d)

	if codeHasWindowDots(d) {
		dotTargets := [3]s.Color{cc.DotClose, cc.DotMinimize, cc.DotExpand}
		for i := range 3 {
			dr := codeWindowDotRect(d, i)
			dr.X += bounds.X + ddx
			dr.Y += bounds.Y + ddy
			r := dr.W / 2
			col := cc.DotRest.Mix(dotTargets[i], highlightT)
			p.Fill(dr, col, r)
			if cc.DotRim.A > 0 {
				p.Border(dr, cc.DotRim, 1, r)
			}
		}
	}

	if !e.printing {
		fbDoc := codeFoldButton(d)
		fb := ui.Rect{X: fbDoc.X + bounds.X + ddx, Y: fbDoc.Y + bounds.Y + ddy, W: fbDoc.W, H: fbDoc.H}
		foldInk := cc.HeaderMuted
		if e.hovered(fbDoc, 0) {
			p.Fill(fb, cc.PillHover, e.page.CornerRadius(6*z))
			foldInk = cc.HeaderInk
		}
		iconS := 14 * z
		ir := ui.Rect{X: fb.X + (fb.W-iconS)/2, Y: fb.Y + (fb.H-iconS)/2, W: iconS, H: iconS}
		angle := -90 * (1 - openT)
		if math.Abs(float64(angle)) < 0.5 {
			p.Icon(iconChevron, ir, foldInk)
		} else if math.Abs(float64(angle+90)) < 0.5 {
			p.Icon(iconChevronRight, ir, foldInk)
		} else {
			p.Transform(ui.Rotation(angle).Around(fb.X+fb.W/2, fb.Y+fb.H/2), func() {
				p.Icon(iconChevron, ir, foldInk)
			})
		}
	}

	lbDoc := codeLanguagePillRect(d, e.ReadOnly || e.printing)
	lb := ui.Rect{X: lbDoc.X + bounds.X + ddx, Y: lbDoc.Y + bounds.Y + ddy, W: lbDoc.W, H: lbDoc.H}
	langHot := !e.printing && !e.ReadOnly && ((e.langOpen && e.langID == d.id) || e.hovered(lbDoc, 0))
	if !e.printing && !e.ReadOnly {
		if langHot {
			p.Fill(lb, cc.PillHover, e.page.CornerRadius(6*z))
		} else if cc.PillFill.A > 0 {
			p.Fill(lb, cc.PillFill, e.page.CornerRadius(6*z))
		}
	}
	label := CodeLanguageLabel(d.label)
	tl := e.cachedTextLayout(label, textlayout.Font{Family: "system-ui", Size: 12 * z, Weight: 500})
	tw, th := tl.Size()
	showChev := !e.printing && !e.ReadOnly
	chevS := 12 * z
	gap := 4 * z
	contentW := tw
	if showChev {
		contentW += gap + chevS
	}
	startX := lb.X + max(6*z, (lb.W-contentW)/2)
	clipW := max(1, lb.W-12*z)
	p.Clip(ui.Rect{X: startX, Y: lb.Y, W: clipW, H: lb.H}, 0, func() {
		tl.Draw(p, startX, lb.Y+(lb.H-th)/2, cc.HeaderInk)
	})
	if showChev {
		chevInk := cc.HeaderMuted
		if langHot {
			chevInk = cc.HeaderInk
		}
		p.Icon(iconChevron, ui.Rect{X: startX + tw + gap, Y: lb.Y + (lb.H-chevS)/2, W: chevS, H: chevS}, chevInk)
	}

	// 「语言 | 名称」: a short rule between the language pill and the name box.
	if sepDoc := codeNameSeparatorRect(d); sepDoc.W > 0 && codeNameBoxRect(d).W > 0 {
		p.Fill(ui.Rect{X: sepDoc.X + bounds.X + ddx, Y: sepDoc.Y + bounds.Y + ddy, W: sepDoc.W, H: sepDoc.H}, cc.HeaderMuted.Alpha(0.45), 0)
	}
	if boxDoc := codeNameBoxRect(d); boxDoc.W > 0 && d.id != "" {
		box := ui.Rect{X: boxDoc.X + bounds.X + ddx, Y: boxDoc.Y + bounds.Y + ddy, W: boxDoc.W, H: boxDoc.H}
		if !(e.codeNameID == d.id && !e.printing) {
			name := ""
			if b := e.blockByID(d.id); b != nil {
				name = b.CodeName
			}
			hot := !e.printing && !e.ReadOnly && e.hovered(boxDoc, 0)
			dragging := e.codeNameResizeID == d.id
			fill := cc.PillFill
			if hot || dragging {
				fill = cc.PillHover
			}
			if fill.A > 0 {
				p.Fill(box, fill, 6*z)
			}
			if !e.printing && !e.ReadOnly && (hot || dragging) {
				// A quiet two-bar grip on the right edge tells the user it can
				// be dragged wider; it only appears on hover or while dragging.
				gripInk := cc.HeaderMuted.Alpha(0.8)
				if dragging {
					gripInk = cc.HeaderInk
				}
				gx := box.X + box.W - 7*z
				p.Fill(ui.Rect{X: gx, Y: box.Y + 6*z, W: max(1, 1.5*z), H: box.H - 12*z}, gripInk, z)
				p.Fill(ui.Rect{X: gx + 3*z, Y: box.Y + 6*z, W: max(1, 1.5*z), H: box.H - 12*z}, gripInk, z)
			}
			ink := cc.HeaderInk
			if name == "" {
				name = i18n.T("命名")
				ink = cc.HeaderMuted.Alpha(0.8)
			}
			tl := e.cachedTextLayout(name, textlayout.Font{Family: "system-ui", Size: 12 * z, Weight: 500})
			_, th := tl.Size()
			p.Clip(ui.Rect{X: box.X + 8*z, Y: box.Y, W: max(1, box.W-16*z), H: box.H}, 0, func() {
				tl.Draw(p, box.X+8*z, box.Y+(box.H-th)/2, ink)
			})
		}
	}
}

// paintCodeCardOverlay draws the right-side header action pills, scrollbars,
// and tall-block bottom fade + expand footer pill above code text.
func (e *Editor) paintCodeCardOverlay(p *ui.Painter, bounds ui.Rect, d decoration, t *ui.Theme) {
	if e.printing || d.id == "" {
		return
	}
	if d.codeDeepSeek {
		e.paintDeepSeekOverlay(p, bounds, d, t)
		return
	}
	_, cc := e.codePalette(d)
	z := codeDecZoom(d)
	rad := e.page.CornerRadius(codeCardRadius(z))
	headerH := codeHeaderHeight(z)
	ddx, ddy := e.decorationOffset(d)
	cardH, openT, hoverT := e.codeVisualMetrics(d)
	card := ui.Rect{
		X: bounds.X + d.rect.X + ddx,
		Y: bounds.Y + d.rect.Y + ddy,
		W: d.rect.W,
		H: cardH,
	}

	if openT > 0.05 && card.H > headerH+4 {
		innerCard := ui.Rect{X: card.X + 1, Y: card.Y + headerH, W: max(0, card.W-2), H: max(0, card.H-headerH-1)}
		p.Clip(innerCard, max(0, rad-1), func() {
			if idx, ok := e.rowIDs[d.id]; ok && !d.codeFolded {
				barBox, _, availW, contentW, scrollX, noWrap := e.codeScrollFor(*e.indexedRow(idx))
				if noWrap && contentW > availW+1 && (e.hovered(d.rect, 0) || e.codeBarDrag == d.id || scrollX > 0) {
					barBox.X += bounds.X + ddx
					barBox.Y += bounds.Y + ddy
					p.Scrollbar(ui.Scrollbar{Box: barBox, Horizontal: true, View: availW, Content: contentW, Offset: scrollX}, ui.ScrollbarState{Dragging: e.codeBarDrag == d.id})
				}
			}
			if !d.codeFolded {
				e.paintCodeCompactChrome(p, bounds, d, t)
			}
		})
	}

	// Folded "N 行" pill badge.
	if badgeDoc := codeFoldedBadgeRect(d); badgeDoc.W > 0 && openT < 0.95 {
		badgeAlpha := 1 - openT
		br := ui.Rect{X: badgeDoc.X + bounds.X + ddx, Y: badgeDoc.Y + bounds.Y + ddy, W: badgeDoc.W, H: badgeDoc.H}
		fill := cc.BadgeFill
		ink := cc.HeaderMuted
		if e.hovered(badgeDoc, 0) {
			fill = cc.PillHover
			ink = cc.HeaderInk
		}
		p.Fill(br, scaleColorAlpha(fill, badgeAlpha), br.H/2)
		label := fmt.Sprintf(i18n.T("%d 行"), max(1, d.codeLineCount))
		tl := e.cachedTextLayout(label, textlayout.Font{Family: "system-ui", Features: "tnum", Size: 11 * z, Weight: 500})
		tw, th := tl.Size()
		tl.Draw(p, br.X+(br.W-tw)/2, br.Y+(br.H-th)/2, scaleColorAlpha(ink, badgeAlpha))
	}

	// Unfolded header height-toggle pill (when code exceeds codeMaxHeight).
	if expDoc := codeHeaderExpandButton(d); expDoc.W > 0 && openT > 0.05 && (hoverT > 0.02 || !d.codeCompact) {
		visAlpha := openT
		if d.codeCompact {
			visAlpha *= hoverT
		}
		if visAlpha > 0.02 {
			er := ui.Rect{X: expDoc.X + bounds.X + ddx, Y: expDoc.Y + bounds.Y + ddy, W: expDoc.W, H: expDoc.H}
			fill := cc.PillFill
			ink := cc.HeaderMuted
			icon := iconMapExpand
			label := i18n.T("展开全部")
			if !d.codeCompact {
				icon = iconMapCollapse
				label = i18n.T("收起高度")
				fill = cc.ActivePillFill
				ink = cc.ActivePillInk
			}
			if e.hovered(expDoc, 0) {
				fill = cc.PillHover
				if d.codeCompact {
					ink = cc.HeaderInk
				}
			}
			p.Fill(er, scaleColorAlpha(fill, visAlpha), e.page.CornerRadius(6*z))
			e.paintCodeHeaderActionContent(p, er, icon, label, scaleColorAlpha(ink, visAlpha), z)
		}
	}

	// Unfolded wrap-toggle pill.
	wrapAlpha := openT
	if !d.codeNoWrap {
		wrapAlpha *= hoverT
	}
	if openT > 0.05 && wrapAlpha > 0.02 {
		if wbDoc := wrapButton(d); wbDoc.W > 0 {
			wr := ui.Rect{X: wbDoc.X + bounds.X + ddx, Y: wbDoc.Y + bounds.Y + ddy, W: wbDoc.W, H: wbDoc.H}
			fill := cc.PillFill
			ink := cc.HeaderMuted
			label := i18n.T("自动换行")
			if d.codeNoWrap {
				fill = cc.ActivePillFill
				ink = cc.ActivePillInk
				label = i18n.T("不换行")
			}
			if e.hovered(wbDoc, 0) {
				fill = cc.PillHover
				if !d.codeNoWrap {
					ink = cc.HeaderInk
				}
			}
			p.Fill(wr, scaleColorAlpha(fill, wrapAlpha), e.page.CornerRadius(6*z))
			e.paintCodeHeaderActionContent(p, wr, iconWrapText, label, scaleColorAlpha(ink, wrapAlpha), z)
		}
	}

	// Always-accessible Copy pill on the far right of the header bar.
	cbDoc := copyButton(d)
	cr := ui.Rect{X: cbDoc.X + bounds.X + ddx, Y: cbDoc.Y + bounds.Y + ddy, W: cbDoc.W, H: cbDoc.H}
	copied := d.id == e.copiedID && !e.copiedAt.IsZero() && p.Now().Sub(e.copiedAt) >= 0 && p.Now().Sub(e.copiedAt) < 1500*time.Millisecond
	if copied {
		p.RepaintAfter(1500*time.Millisecond - p.Now().Sub(e.copiedAt))
	}
	scale := float32(1)
	fill := cc.PillFill
	ink := scaleColorAlpha(cc.HeaderInk, 0.86+0.14*hoverT)
	icon := iconCopy
	label := i18n.T("复制")
	if copied {
		fill = cc.CopiedFill
		ink = cc.CopiedInk
		icon = iconCheck
		label = i18n.T("已复制")
		if elapsed := p.Now().Sub(e.copiedAt); elapsed >= 0 && elapsed < 180*time.Millisecond && !e.reduceMotion {
			u := float64(elapsed) / float64(180*time.Millisecond)
			scale = 1 + 0.08*float32(math.Sin(math.Pi*u))
			p.AnimationFrame()
		}
	} else if e.hovered(cbDoc, 0) {
		fill = cc.PillHover
		ink = cc.HeaderInk
	}
	drawCopy := func() {
		if fill.A > 0 {
			p.Fill(cr, fill, e.page.CornerRadius(6*z))
		}
		e.paintCodeHeaderActionContent(p, cr, icon, label, ink, z)
	}
	if scale != 1 {
		p.Transform(ui.Scaling(scale, scale).Around(cr.X+cr.W/2, cr.Y+cr.H/2), drawCopy)
	} else {
		drawCopy()
	}
}

func (e *Editor) paintCodeHeaderActionContent(p *ui.Painter, r ui.Rect, icon *ui.SVG, label string, ink s.Color, z float32) {
	iconS := 12.5 * z
	gap := 4 * z
	tl := e.cachedTextLayout(label, textlayout.Font{Family: "system-ui", Size: 11.5 * z, Weight: 500})
	tw, th := tl.Size()
	totalW := iconS + gap + tw
	sx := r.X + (r.W-totalW)/2
	p.Icon(icon, ui.Rect{X: sx, Y: r.Y + (r.H-iconS)/2, W: iconS, H: iconS}, ink)
	tl.Draw(p, sx+iconS+gap, r.Y+(r.H-th)/2, ink)
}

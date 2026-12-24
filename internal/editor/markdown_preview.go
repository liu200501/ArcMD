package editor

import (
	"unicode/utf16"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type previewCut struct {
	end              float32
	truncated        bool
	lastLine         ui.Rect
	lastLineBaseline float32
	lastLineCJKPunct bool
	lastLineClipped  bool
}

// MarkdownPreview draws a non-interactive document in its parent's scroll view.
// A positive height limit clips the laid-out content, not the Markdown source.
func MarkdownPreview(doc *document.Document, options Options, maxHeight float32) ui.Element {
	ed := newReadOnlySection(doc)
	ui.OnCleanup(ed.ClearImages)
	return renderPreviewElement(ed, options, maxHeight, false)
}

func renderPreviewElement(ed *Editor, options Options, maxHeight float32, showEllipsis bool) ui.Element {
	var (
		hasCached bool
		cachedW   float32
		cachedCut previewCut
	)
	layout := func(width float32) previewCut {
		if hasCached && cachedW == width {
			return cachedCut
		}
		options.Width = width + 2*sectionInsetX
		options.FullWidth = true
		ed.layout(options)
		var cut previewCut
		if showEllipsis {
			ellW := digestEllipsisWidth(options.FontFamily, options.FontSize)
			cut = ed.previewBottomInfoForEllipsis(maxHeight, sectionInsetX+width, ellW)
		} else {
			cut = ed.previewBottomInfo(maxHeight)
		}
		cut.end -= sectionInsetY
		hasCached, cachedW, cachedCut = true, width, cut
		return cut
	}
	el := ui.Box().Style(s.AlignSelf(s.Stretch), s.MinWidth(0), s.Overflow(s.Clip))
	el.Measure(func(width, _ float32) (float32, float32) {
		cut := layout(width)
		height := cut.end
		if maxHeight > 0 {
			height = min(height, maxHeight)
		}
		return width, height
	})
	el.Draw(func(p *ui.Painter, rect ui.Rect) {
		cut := layout(rect.W)
		height := cut.end
		if height <= 0 || rect.Empty() {
			return
		}
		origin := rect
		rect.X -= sectionInsetX
		rect.W += 2 * sectionInsetX
		draw := func() {
			last := cut.lastLine
			if !last.Empty() {
				last.X += rect.X
				last.Y += origin.Y - sectionInsetY
			}
			paintBody := func() {
				ed.PaintPage(p, rect, sectionInsetY, sectionInsetY+height, options.Theme)
			}
			if showEllipsis && cut.truncated && cut.lastLineClipped && !last.Empty() {
				paintClippedDigest(p, origin, last, paintBody)
			} else {
				paintBody()
			}
			if showEllipsis && cut.truncated && !last.Empty() {
				var ink s.Color
				if options.Theme != nil {
					ink = options.Theme.Text
				}
				paintDigestEllipsis(p, last, cut.lastLineBaseline, cut.lastLineCJKPunct, origin.X+origin.W, options.FontFamily, options.FontSize, ink)
			}
		}
		if height > origin.H {
			// Fit a first line or formula taller than the entire excerpt.
			scale := origin.H / height
			p.Transform(ui.Scaling(scale, scale).Around(origin.X+origin.W/2, origin.Y), draw)
		} else {
			draw()
		}
	})
	return el
}

// A tile can end between lines, including lines that contain inline formulas.
// Keep the first line whole even if it needs scaling; the detail has no limit.
func (e *Editor) previewBottom(height float32) float32 {
	return e.previewBottomInfo(height).end
}

func (e *Editor) previewBottomInfo(height float32) previewCut {
	return e.previewBottomInfoForEllipsis(height, 0, 0)
}

func (e *Editor) previewBottomInfoForEllipsis(height, maxRight, ellWidth float32) previewCut {
	if height <= 0 {
		return previewCut{end: e.contentEnd}
	}
	end := e.contentEnd
	if e.contentEnd > sectionInsetY+height {
		bottom := sectionInsetY + height
		end = bottom
		cut := func(top, lineHeight float32, first bool) float32 {
			if top < bottom && top+lineHeight > bottom {
				if first {
					return top + lineHeight
				}
				return top
			}
			return bottom
		}
		for i := range e.rowSpace.between(bottom, bottom) {
			r := e.indexedRow(i)
			if r.math != nil && r.mathHidden {
				end = cut(r.rect.Y+r.mathTop, (r.math.Ascent+r.math.Descent)*r.mathScale, i == 0)
				break
			}
			if r.layout != nil {
				hit := false
				for j, ln := range r.layout.Lines() {
					if c := cut(r.y+ln.Rect.Y, ln.Rect.H, i == 0 && j == 0); c != bottom {
						end = c
						hit = true
						break
					}
				}
				if hit {
					break
				}
			}
		}
	}
	// Detect real clipped content (ignoring trailing bottom margin slack) and
	// capture the lowest visible line geometry for baseline-aligned ellipsis.
	var lastLine ui.Rect
	var lastBaseline float32
	var lastCJKPunct bool
	var lastRow *row
	var lastLn textlayout.TextLine
	var lastIsMath bool
	truncated := false
	for i := range e.rows {
		r := e.indexedRow(i)
		if r.math != nil && r.mathHidden {
			top := r.rect.Y + r.mathTop
			h := (r.math.Ascent + r.math.Descent) * r.mathScale
			if top+h <= end+0.5 {
				lastLine = ui.Rect{X: r.x, Y: top, W: r.math.W * r.mathScale, H: h}
				lastBaseline = r.math.Ascent * r.mathScale
				lastCJKPunct = false
				lastRow = r
				lastIsMath = true
			} else {
				truncated = true
			}
			continue
		}
		if r.layout != nil {
			for _, ln := range r.layout.Lines() {
				lr := ui.Rect{X: r.x + ln.Rect.X, Y: r.y + ln.Rect.Y, W: ln.Rect.W, H: ln.Rect.H}
				if lr.Y+lr.H <= end+0.5 {
					lr.W, lastCJKPunct = trimmedTextLineEnd(r, ln)
					lastLine = lr
					// ln.Baseline is relative to the TextLayout origin (includes ln.Rect.Y),
					// whereas lastLine.Y already includes ln.Rect.Y.
					lastBaseline = ln.Baseline - ln.Rect.Y
					lastRow = r
					lastLn = ln
					lastIsMath = false
				} else {
					truncated = true
				}
			}
		}
	}
	lastClipped := false
	if truncated && maxRight > 0 && ellWidth > 0 && !lastLine.Empty() {
		lineRight := lastLine.X + lastLine.W
		if lastCJKPunct && lastRow != nil && lastRow.size > 0 {
			lineRight = max(lastLine.X, lineRight-lastRow.size*0.38)
		}
		if lineRight+ellWidth > maxRight {
			availW := max(0, maxRight-ellWidth-lastLine.X)
			if !lastIsMath && lastRow != nil {
				lastLine.W, lastCJKPunct = fittedTextLineEnd(lastRow, lastLn, availW)
			} else {
				lastLine.W = availW
				lastCJKPunct = false
			}
			lastClipped = true
		}
	}
	return previewCut{
		end:              end,
		truncated:        truncated,
		lastLine:         lastLine,
		lastLineBaseline: lastBaseline,
		lastLineCJKPunct: lastCJKPunct,
		lastLineClipped:  lastClipped,
	}
}

func isTrailingFullWidthPunct(r rune) bool {
	switch r {
	case '：', '，', '。', '；', '！', '？', '、', '）', '”', '’', '】', '」', '』', '》':
		return true
	}
	return false
}

func trimmedTextLineEnd(r *row, ln textlayout.TextLine) (width float32, cjkPunct bool) {
	if r.layout == nil || r.leaf.Block == nil || ln.End <= ln.Start {
		return ln.Rect.W, false
	}
	runes := []rune(r.leaf.Block.Text())
	u16 := utf16.Encode(runes)
	end := min(ln.End, len(u16))
	start := min(ln.Start, end)
	for end > start {
		c := u16[end-1]
		if c == ' ' || c == '\t' || c == '\u3000' || c == '\r' || c == '\n' {
			end--
			continue
		}
		break
	}
	if end > start {
		if decoded := utf16.Decode(u16[end-1 : end]); len(decoded) > 0 {
			cjkPunct = isTrailingFullWidthPunct(decoded[0])
		}
	}
	if end == ln.End || end <= start {
		return ln.Rect.W, cjkPunct
	}
	rects := r.layout.HighlightRects(ui.TextInputRange{Start: start, End: end})
	if len(rects) == 0 {
		return ln.Rect.W, cjkPunct
	}
	right := float32(0)
	for _, rc := range rects {
		if rc.X+rc.W > right {
			right = rc.X + rc.W
		}
	}
	if right > ln.Rect.X {
		return right - ln.Rect.X, cjkPunct
	}
	return ln.Rect.W, cjkPunct
}

// fittedTextLineEnd finds the widest whole-rune prefix on ln whose rendered
// right edge fits within maxW, trimming trailing whitespace and reporting
// whether the final kept rune is full-width CJK punctuation.
func fittedTextLineEnd(r *row, ln textlayout.TextLine, maxW float32) (width float32, cjkPunct bool) {
	if maxW <= 0 || r.layout == nil || r.leaf.Block == nil || ln.End <= ln.Start {
		return 0, false
	}
	runes := []rune(r.leaf.Block.Text())
	u16 := utf16.Encode(runes)
	end := min(ln.End, len(u16))
	start := min(ln.Start, end)
	if end <= start {
		return 0, false
	}
	// Collect valid rune boundaries in UTF-16 offsets (skipping trailing surrogate halves).
	cuts := make([]int, 0, end-start+1)
	cuts = append(cuts, start)
	for pos := start + 1; pos <= end; pos++ {
		if pos < end && u16[pos] >= 0xDC00 && u16[pos] <= 0xDFFF {
			continue
		}
		cuts = append(cuts, pos)
	}
	widthOf := func(pos int) float32 {
		if pos <= start {
			return 0
		}
		rects := r.layout.HighlightRects(ui.TextInputRange{Start: start, End: pos})
		right := ln.Rect.X
		for _, rc := range rects {
			if rc.X+rc.W > right {
				right = rc.X + rc.W
			}
		}
		return max(0, right-ln.Rect.X)
	}
	lo, hi := 0, len(cuts)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if widthOf(cuts[mid]) <= maxW {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	fitEnd := cuts[lo]
	for fitEnd > start {
		c := u16[fitEnd-1]
		if c == ' ' || c == '\t' || c == '\u3000' || c == '\r' || c == '\n' {
			fitEnd--
			continue
		}
		break
	}
	if fitEnd <= start {
		return 0, false
	}
	if decoded := utf16.Decode(u16[fitEnd-1 : fitEnd]); len(decoded) > 0 {
		cjkPunct = isTrailingFullWidthPunct(decoded[0])
	}
	return widthOf(fitEnd), cjkPunct
}

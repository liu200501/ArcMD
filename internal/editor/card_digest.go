package editor

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// DigestCardDocument converts a card's parsed Markdown into a lightweight
// summary document suitable for compact card tiles and inline card embeds:
//   - Headings (H1-H6) flatten to bold body-sized paragraphs.
//   - Block and inline images, rules, raw HTML/embeds, and whiteboard JSON are omitted.
//   - Quotes, callouts, toggles, and footnotes flatten to clean paragraphs without
//     large colored boxes, borders, or left accent stripes.
//   - Code blocks and tables collapse to a single short plain-text line.
//   - Lightweight inline formatting (bold, italic, inline code, links, highlights,
//     strikethrough, inline math), display math blocks, and list markers remain.
func DigestCardDocument(doc *document.Document) *document.Document {
	out := &document.Document{}
	if doc == nil || len(doc.Blocks) == 0 {
		return out
	}
	seq := 0
	nextID := func() string {
		id := fmt.Sprintf("dg-%d", seq)
		seq++
		return id
	}
	var appendBlocks func([]*document.Block)
	appendText := func(text string) {
		text = collapseDigestSpaces(text)
		if text == "" {
			return
		}
		b := document.NewBlock("paragraph", text)
		b.ID = nextID()
		out.Blocks = append(out.Blocks, b)
	}
	appendRuns := func(kind string, runs []document.Run, forceBold bool, indent, start int, checked bool) {
		cleaned := stripDigestImageRuns(runs, forceBold)
		if !digestRunsHaveText(cleaned) {
			return
		}
		b := &document.Block{
			ID:      nextID(),
			Kind:    kind,
			Runs:    cleaned,
			Indent:  indent,
			Start:   start,
			Checked: checked,
		}
		out.Blocks = append(out.Blocks, b)
	}
	appendBlocks = func(blocks []*document.Block) {
		for _, b := range blocks {
			if b == nil {
				continue
			}
			switch b.Kind {
			case "image", "file", "rule", "raw":
				continue
			case "heading":
				appendRuns("paragraph", b.Runs, true, 0, 0, false)
			case "paragraph":
				appendRuns("paragraph", b.Runs, false, 0, 0, false)
			case "bullet", "numbered", "task":
				appendRuns(b.Kind, b.Runs, false, min(max(0, b.Indent), 1), b.Start, b.Checked)
			case "quote", "blockquote", "callout", "toggle", "footnote":
				appendRuns("paragraph", b.Runs, false, 0, 0, false)
				if len(b.Children) > 0 {
					appendBlocks(b.Children)
				}
			case "code":
				if isWhiteboardBlock(b) {
					continue
				}
				appendText(digestCodeLine(b.Text(), 80))
			case "table":
				appendText(digestTableLine(b, 100))
			case "columns":
				for _, col := range b.Children {
					if col != nil && len(col.Children) > 0 {
						appendBlocks(col.Children)
					}
				}
			case "row":
				appendText(digestRowLine(b, 100))
			case "cell":
				appendText(truncateDigestRunes(b.Text(), 100))
			case "math":
				cp := b.Clone()
				cp.ID = nextID()
				cp.Background = ""
				cp.Align = ""
				out.Blocks = append(out.Blocks, cp)
			default:
				if len(b.Runs) > 0 {
					appendRuns("paragraph", b.Runs, false, 0, 0, false)
				}
				if len(b.Children) > 0 {
					appendBlocks(b.Children)
				}
			}
		}
	}
	appendBlocks(doc.Blocks)
	return out
}

// CardDigestPreview draws a compact lightweight Markdown summary document inside
// a card tile or preview surface, with tightened block gaps, proportional list
// markers, and a bottom-aligned half-ellipsis ("…") when content is truncated.
func CardDigestPreview(doc *document.Document, options Options, maxHeight float32) ui.Element {
	ed := newReadOnlySection(doc)
	ed.cardDigest = true
	ui.OnCleanup(ed.ClearImages)
	return renderPreviewElement(ed, options, maxHeight, true)
}

func digestEllipsisLayout(fontFamily string, fontSize float32) (ell *textlayout.TextLayout, w, h, baseline float32) {
	if fontSize <= 0 {
		fontSize = 12.5
	}
	ell = textlayout.ShapeText("…", s.Of(s.Font(bodyFamily(fontFamily)), s.FontSize(fontSize), s.FontWeight(s.Regular)), 0)
	w, h = ell.Size()
	_, baseline = ell.FirstLinePosition()
	return ell, w, h, baseline
}

func digestEllipsisWidth(fontFamily string, fontSize float32) float32 {
	_, w, _, _ := digestEllipsisLayout(fontFamily, fontSize)
	return w
}

// paintClippedDigest paints a truncated digest body while horizontally clipping
// ONLY the final visible line at lastLine.X+lastLine.W so "…" can sit directly
// after the last complete glyph with zero opaque background-fade patch over
// translucent or gradient card surfaces.
func paintClippedDigest(p *ui.Painter, clipRect, lastLine ui.Rect, paintFn func()) {
	if clipRect.Empty() {
		return
	}
	if lastLine.Empty() {
		p.Clip(clipRect, 0, paintFn)
		return
	}
	topH := max(0, min(clipRect.Y+clipRect.H, lastLine.Y)-clipRect.Y)
	if topH > 0 {
		p.Clip(ui.Rect{X: clipRect.X, Y: clipRect.Y, W: clipRect.W, H: topH}, 0, paintFn)
	}
	botY := max(clipRect.Y, lastLine.Y)
	botH := max(0, clipRect.Y+clipRect.H-botY)
	botRight := min(clipRect.X+clipRect.W, lastLine.X+lastLine.W)
	botW := max(0, botRight-clipRect.X)
	if botH > 0 && botW > 0 {
		p.Clip(ui.Rect{X: clipRect.X, Y: botY, W: botW, H: botH}, 0, paintFn)
	}
}

// paintDigestEllipsis draws "…" on the final visible line of a truncated card
// summary in the exact same font family, ink, and baseline style as the card's
// single-line title ellipsis. Trailing full-width CJK punctuation has its built-in
// empty right half tucked so "：" / "。" sit naturally beside "…".
func paintDigestEllipsis(p *ui.Painter, lastLine ui.Rect, lineBaseline float32, cjkPunct bool, maxRight float32, fontFamily string, fontSize float32, ink s.Color) {
	if lastLine.Empty() {
		return
	}
	if fontSize <= 0 {
		fontSize = 12.5
	}
	if !ink.IsSet() {
		ink = s.RGB(40, 44, 52)
	}
	ell, ew, eh, ellBaseline := digestEllipsisLayout(fontFamily, fontSize)
	lineRight := lastLine.X + lastLine.W
	if cjkPunct {
		lineRight = max(lastLine.X, lineRight-fontSize*0.38)
	}
	ellX := lineRight
	if maxRight > 0 && ellX+ew > maxRight {
		ellX = max(lastLine.X, maxRight-ew)
	}
	ellY := lastLine.Y + lastLine.H - eh
	if lineBaseline > 0 && ellBaseline > 0 {
		ellY = lastLine.Y + lineBaseline - ellBaseline
	}
	ell.Draw(p, ellX, ellY, ink)
}

func stripDigestImageRuns(runs []document.Run, forceBold bool) []document.Run {
	if len(runs) == 0 {
		return nil
	}
	out := make([]document.Run, 0, len(runs))
	for _, r := range runs {
		if r.IsImage() || r.Text == "" {
			continue
		}
		if forceBold {
			r.Style.Bold = true
		}
		out = append(out, r)
	}
	// Trim leading/trailing whitespace left behind after stripping inline images.
	for len(out) > 0 {
		trimmed := strings.TrimLeft(out[0].Text, " \t\r\n")
		if trimmed == "" {
			out = out[1:]
			continue
		}
		out[0].Text = trimmed
		break
	}
	for len(out) > 0 {
		last := len(out) - 1
		trimmed := strings.TrimRight(out[last].Text, " \t\r\n")
		if trimmed == "" {
			out = out[:last]
			continue
		}
		out[last].Text = trimmed
		break
	}
	return out
}

func digestRunsHaveText(runs []document.Run) bool {
	for _, r := range runs {
		if strings.TrimSpace(r.Text) != "" {
			return true
		}
	}
	return false
}

func collapseDigestSpaces(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func truncateDigestRunes(text string, limit int) string {
	text = collapseDigestSpaces(text)
	if limit <= 0 || utf8.RuneCountInString(text) <= limit {
		return text
	}
	runes := []rune(text)
	return strings.TrimRight(string(runes[:limit]), " ") + "…"
}

func digestCodeLine(src string, limit int) string {
	for _, ln := range strings.Split(src, "\n") {
		if s := collapseDigestSpaces(ln); s != "" {
			return truncateDigestRunes(s, limit)
		}
	}
	return ""
}

func digestRowLine(row *document.Block, limit int) string {
	if row == nil {
		return ""
	}
	var cells []string
	for _, cell := range row.Children {
		if cell == nil {
			continue
		}
		if txt := collapseDigestSpaces(cell.Text()); txt != "" {
			cells = append(cells, txt)
		}
	}
	if len(cells) == 0 {
		return ""
	}
	return truncateDigestRunes(strings.Join(cells, " · "), limit)
}

func digestTableLine(table *document.Block, limit int) string {
	if table == nil {
		return ""
	}
	var parts []string
	total := 0
	for _, row := range table.Children {
		line := digestRowLine(row, limit)
		if line == "" {
			continue
		}
		parts = append(parts, line)
		total += utf8.RuneCountInString(line)
		// Keep table summaries to a single short line (include second row only if first is brief).
		if total >= 40 || len(parts) >= 2 {
			break
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return truncateDigestRunes(strings.Join(parts, " | "), limit)
}

func countDistinctDocImages(blocks []*document.Block, excludeURL string) int {
	seen := map[string]bool{}
	var walk func([]*document.Block)
	walk = func(list []*document.Block) {
		for _, b := range list {
			if b == nil {
				continue
			}
			if b.Kind == "image" && b.URL != "" {
				if excludeURL == "" || b.URL != excludeURL {
					seen[b.URL] = true
				}
			}
			for _, r := range b.Runs {
				if r.IsImage() {
					if excludeURL == "" || r.Image.URL != excludeURL {
						seen[r.Image.URL] = true
					}
				}
			}
			if len(b.Children) > 0 {
				walk(b.Children)
			}
		}
	}
	walk(blocks)
	return len(seen)
}

func cardEmbedMaxLines(size string, coverShown bool) int {
	if size == CardSizeLarge {
		return 0 // Large size expands the full card content with no line limit.
	}
	if size == CardSizeCompact {
		if coverShown {
			return 2
		}
		return 3
	}
	if coverShown {
		return 3
	}
	return 4
}

// expandedCardHeadingMetrics are a heading's size, leading multiplier and the
// space above and below it in an expanded card. The card has its own scale, but
// it follows the reader's heading sizes, so a card tracks the page.
func (p *Page) expandedCardHeadingMetrics(level int) (size, lineH, top, bottom float32) {
	level = min(HeadingLevels, max(1, level))
	i := level - 1
	scale := p.HeadingSize(level) / DefaultHeadingSizes[i]
	sizes := [HeadingLevels]float32{20, 18, 16.5, 15, 14.5, 14.5}
	lines := [HeadingLevels]float32{27.6, 25.2, 23.4, 21.8, 21.5, 21.5}
	tops := [HeadingLevels]float32{14, 12, 11, 10, 9, 9}
	bottoms := [HeadingLevels]float32{6, 5, 4, 4, 3, 3}
	size = sizes[i] * scale
	return size, lines[i] * scale / size, tops[i] * scale, bottoms[i] * scale
}

// compactCardHeadingMetrics is expandedCardHeadingMetrics for a compact card.
func (p *Page) compactCardHeadingMetrics(level int) (size, lineH, top, bottom float32) {
	level = min(HeadingLevels, max(1, level))
	i := level - 1
	scale := p.HeadingSize(level) / DefaultHeadingSizes[i]
	sizes := [HeadingLevels]float32{17, 15.5, 14.5, 14, 13.5, 13.5}
	lines := [HeadingLevels]float32{23.5, 21.7, 20.6, 20.3, 20.25, 20.25}
	tops := [HeadingLevels]float32{12, 11, 10, 9, 8, 8}
	bottoms := [HeadingLevels]float32{5, 4, 4, 3, 3, 3}
	size = sizes[i] * scale
	return size, lines[i] * scale / size, tops[i] * scale, bottoms[i] * scale
}

// paintCoverExtraBadge draws a compact dark translucent "+N 图" pill in the
// top-right corner of a card cover when additional images were omitted from
// the digest text below.
func paintCoverExtraBadge(p *ui.Painter, coverRect ui.Rect, extra int) {
	if extra <= 0 || coverRect.W < 64 || coverRect.H < 36 {
		return
	}
	label := fmt.Sprintf(i18n.T("+%d 图"), extra)
	l := textlayout.ShapeText(label, s.Of(s.Font("system-ui"), s.FontSize(10.5), s.FontWeight(s.Medium)), 0)
	tw, th := l.Size()
	pillW, pillH := tw+12, float32(20)
	pr := ui.Rect{X: coverRect.X + coverRect.W - pillW - 8, Y: coverRect.Y + 8, W: pillW, H: pillH}
	p.Fill(pr, s.RGBA(0, 0, 0, 0.58), pillH/2)
	l.Draw(p, pr.X+6, pr.Y+(pillH-th)/2, s.RGB(255, 255, 255))
}

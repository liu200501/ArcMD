package editor

import (
	"fmt"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/Ciao1019/ArcMD/internal/wiki"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// CardKindLabel returns the localized kind shared by embeds and library tiles.
func CardKindLabel(kind string) string {
	switch kind {
	case "quote":
		return i18n.T("摘录")
	case "image":
		return i18n.T("图片")
	case "mixed":
		return i18n.T("图文")
	case "link":
		return i18n.T("链接")
	default:
		return i18n.T("文字")
	}
}

// CardSelectionMarkdown returns the selected Markdown (or the block at the caret)
// and the block that the card's source link should reveal.
func (e *Editor) CardSelectionMarkdown() (string, string) {
	e.sync()
	leaf := e.Engine.LeafAt(min(e.Anchor, e.Caret))
	if leaf.Block == nil {
		return "", ""
	}
	blocks := []*document.Block{leaf.Block}
	sourceID := leaf.Block.ID
	switch {
	case len(e.blocks.ids) > 0:
		blocks = e.Engine.BlocksFragment(e.BlockSelection()).Blocks
		sourceID = e.blocks.ids[0]
	case e.Anchor != e.Caret:
		blocks = e.Engine.Fragment().Blocks
		if id, _, ok := e.cellRange(); ok {
			sourceID = id
		}
	}
	// Export the fragment's blocks only. Selecting the whole page must not
	// copy its frontmatter, cover or other page metadata into the card.
	return renderMarkdownBlockList(blocks), sourceID
}

// Knowledge card embed display sizes stored in the embed's pipe label
// (e.g. ![[卡片/笔记|size=large]]).
const (
	CardSizeCompact = "compact"
	CardSizeMedium  = "medium"
	CardSizeLarge   = "large"
)

type cardEmbedLayoutSpec struct {
	headerH       float32
	footerH       float32
	bodyPadBottom float32
	radius        float32
	titleFontSize float32
}

const (
	cardPairGap      = float32(12)
	cardPairMinWidth = float32(480)
)

func cardEmbedLayoutOf(size string) cardEmbedLayoutSpec {
	switch size {
	case CardSizeLarge:
		return cardEmbedLayoutSpec{headerH: 44, footerH: 34, bodyPadBottom: 14, radius: 13, titleFontSize: 14.5}
	case CardSizeMedium:
		return cardEmbedLayoutSpec{headerH: 42, footerH: 32, bodyPadBottom: 10, radius: 12, titleFontSize: 13.5}
	default:
		return cardEmbedLayoutSpec{headerH: 36, footerH: 28, bodyPadBottom: 8, radius: 11, titleFontSize: 12.5}
	}
}

func (e *Editor) compactCardEmbedAt(b *document.Block) bool {
	// Whole-card references are unambiguous. Resolving the source here
	// would hit the filesystem during hit testing and every drag frame.
	return e.loadNoteSection != nil && b != nil && b.Kind == "image" &&
		wiki.IsCardEmbedRef(b.URL) && parseCardSizeLabel(b.Text()) == CardSizeCompact
}

func hasCardPairLabel(label string) bool {
	for _, part := range strings.Split(label, "|") {
		tok := strings.TrimSpace(part)
		if strings.EqualFold(tok, "pair") || strings.EqualFold(tok, "pair=1") || strings.EqualFold(tok, "pair=true") {
			return true
		}
	}
	return false
}

func setCardPairLabel(label string, paired bool) string {
	var kept []string
	for _, part := range strings.Split(label, "|") {
		tok := strings.TrimSpace(part)
		if tok == "" {
			continue
		}
		if k, _, ok := strings.Cut(tok, "="); ok && strings.EqualFold(strings.TrimSpace(k), "pair") {
			continue
		}
		if strings.EqualFold(tok, "pair") {
			continue
		}
		kept = append(kept, tok)
	}
	if paired {
		kept = append(kept, "pair=1")
	}
	return strings.Join(kept, "|")
}

func setBlockLabel(b *document.Block, label string) {
	if b == nil {
		return
	}
	if label == "" {
		b.Runs = nil
	} else {
		b.Runs = []document.Run{{Text: label}}
	}
}

type cardDropTarget struct {
	active   bool
	targetID string
	right    bool
	slot     ui.Rect
}

func normalizeCardAlign(align string) string {
	switch strings.ToLower(strings.TrimSpace(align)) {
	case "center":
		return "center"
	case "right":
		return "right"
	default:
		return ""
	}
}

func (e *Editor) compactCardX(b *document.Block, width float32) float32 {
	if b == nil || width < cardPairMinWidth {
		return e.padding
	}
	colW := (width - cardPairGap) / 2
	switch normalizeCardAlign(b.Align) {
	case "center":
		return e.padding + (width-colW)/2
	case "right":
		return e.padding + width - colW
	default:
		return e.padding
	}
}

// compactRect uses the actual column, including alignment and the right
// half of a pair. A narrow pane already has a full-width fallback row.
func (e *Editor) compactRect(id string) (ui.Rect, bool) {
	if i, ok := e.rowIDs[id]; ok {
		r := e.indexedRow(i)
		if r.noteSection != nil && r.noteSection.cardSize == CardSizeCompact && r.rect.W < e.bodyWidth() {
			return r.rect, true
		}
	}
	return ui.Rect{}, false
}

func (e *Editor) dragSlotRect(bounds ui.Rect, plan dragPlan) (ui.Rect, float32) {
	if plan.isTree {
		return ui.Rect{X: bounds.X + plan.slotX, Y: bounds.Y + plan.slotY, W: max(48, plan.slotW), H: max(24, plan.slotH-8)}, 8
	}
	slot := ui.Rect{X: bounds.X + e.padding, Y: bounds.Y + plan.slotY, W: max(48, e.bodyWidth()), H: max(24, plan.slotH-8)}
	if plan.first == plan.last && plan.first >= 0 && plan.first < len(e.handles) {
		h := e.handles[plan.first]
		if r, ok := e.compactRect(h.id); ok {
			slot.X, slot.W = bounds.X+r.X, r.W
			return slot, cardEmbedLayoutOf(CardSizeCompact).radius
		}
	}
	return slot, 8
}

// Reflow once at lift and again on release. Pointer moves reuse the
// shortened row for painting, hit testing and the scroll range.
func (e *Editor) collapseDraggedCard() {
	i, ok := e.rowIDs[e.dragID]
	if !ok || e.dragCard == nil || len(e.blocks.ids) > 1 && e.blockSelected(e.dragID) {
		return
	}
	r := e.indexedRow(i)
	c := r.noteSection
	if c == nil || c.card == nil || c.cardSize != CardSizeLarge {
		return
	}
	if height := c.mediumDragHeight(r.rect.W); height < r.rect.H-8 {
		e.dragCardHeight = height
		e.ready = false
		e.invalidate()
	}
}

// Use the medium card's height budget for the temporary drag layout.
func (c *noteSectionCache) mediumDragHeight(width float32) float32 {
	spec := cardEmbedLayoutOf(CardSizeMedium)
	h := spec.headerH
	if c.coverShown {
		h += cardEmbedCoverHeight(CardSizeMedium, width, c.coverRes, c.card.CoverFit == "contain")
	}
	if c.hasBody {
		h += cardPreviewBodyLimit(c.options, cardEmbedMaxLines(CardSizeMedium, c.coverShown)) + spec.bodyPadBottom
	}
	if c.card.HasSource {
		h += spec.footerH
	}
	return h
}

func (e *Editor) dragFloatRect(bounds ui.Rect, plan dragPlan) ui.Rect {
	if plan.isTree {
		return ui.Rect{
			X: bounds.X + plan.dragX - 8,
			Y: bounds.Y + plan.dragTop - 4 + plan.floatDY,
			W: max(64, plan.dragW+16),
			H: max(28, plan.slotH-4),
		}
	}
	h := e.indexedHandle(plan.first)
	if plan.first == plan.last {
		if r, ok := e.compactRect(h.id); ok {
			dx, dy := e.visualOffset(*e.indexedRow(e.rowIDs[h.id]))
			r.X += bounds.X + dx
			r.Y += bounds.Y + dy
			r.H -= 8
			return r
		}
	}
	if e.dragCardHeight > 0 {
		box, _ := e.dragSlotRect(bounds, plan)
		box.Y = bounds.Y + h.top + plan.floatDY
		return box
	}
	return ui.Rect{X: bounds.X + e.padding - 8, Y: bounds.Y + h.top - 4 + plan.floatDY,
		W: max(64, e.bodyWidth()+16), H: max(28, plan.slotH-4)}
}

func (e *Editor) resolveCardDropTarget(sourceID string, px, py float32) cardDropTarget {
	if e.noteSectionChild {
		return cardDropTarget{}
	}
	bodyW := e.bodyWidth()
	if bodyW < cardPairMinWidth {
		return cardDropTarget{}
	}
	// The grip gutter is reserved for vertical reordering. Pair only once
	// the pointer enters the body, keeping a straight drag predictable.
	minX := e.padding
	maxX := e.padding + bodyW
	if px < minX || px > maxX {
		return cardDropTarget{}
	}
	colW := (bodyW - cardPairGap) / 2
	for ri := range e.rowSpace.between(py, py) {
		r := e.indexedRow(ri)
		if r.leaf.Block == nil || r.leaf.Block.ID == sourceID {
			continue
		}
		if r.noteSection == nil || r.noteSection.cardSize != CardSizeCompact {
			continue
		}
		cardTop := r.rect.Y
		cardH := max(0, r.rect.H-8)
		padY := cardH * 0.1
		if py < cardTop+padY || py > cardTop+cardH-padY {
			continue
		}
		targetID := r.leaf.Block.ID
		hi := e.handleIndex(targetID)
		if hi < 0 {
			continue
		}
		side := e.handles[hi].pairSide
		if side != 0 && hi-side != e.handleIndex(sourceID) {
			continue
		}
		targetMid := r.rect.X + r.rect.W/2
		right := px >= targetMid
		if e.handleCardDrop.targetID == targetID && abs32(px-targetMid) < 12 {
			right = e.handleCardDrop.right
		}
		if side != 0 && right == (side < 0) {
			continue
		}
		slotX := e.padding
		if right {
			slotX = e.padding + colW + cardPairGap
		}
		return cardDropTarget{
			active:   true,
			targetID: targetID,
			right:    right,
			slot:     ui.Rect{X: slotX, Y: cardTop, W: colW, H: cardH},
		}
	}
	return cardDropTarget{}
}

func (e *Editor) compactPartnerAt(i int) *document.Block {
	blocks := e.Doc.Blocks
	if !e.compactCardEmbedAt(blocks[i]) {
		return nil
	}
	if i > 0 && hasCardPairLabel(blocks[i].Text()) && e.compactCardEmbedAt(blocks[i-1]) {
		return blocks[i-1]
	}
	if i+1 < len(blocks) && e.compactCardEmbedAt(blocks[i+1]) && hasCardPairLabel(blocks[i+1].Text()) {
		return blocks[i+1]
	}
	return nil
}

func (e *Editor) isCompactCardInPair(id string) bool {
	for i, b := range e.Doc.Blocks {
		if b != nil && b.ID == id {
			return e.compactPartnerAt(i) != nil
		}
	}
	return false
}

// SetCardEmbedAlign updates the horizontal alignment ("left"/""/"center"/"right")
// of a knowledge card embed block as a single undoable step. If a compact card is
// currently paired side by side, it is unpaired so the alignment takes effect.
func (e *Editor) SetCardEmbedAlign(blockID, align string) bool {
	if e.ReadOnly || blockID == "" {
		return false
	}
	norm := normalizeCardAlign(align)
	if raw := strings.ToLower(strings.TrimSpace(align)); raw != "" && raw != "left" && norm == "" {
		return false
	}
	var target *document.Block
	for _, b := range e.Doc.Blocks {
		if b != nil && b.ID == blockID && isNoteSectionEmbed(b) {
			target = b
			break
		}
	}
	if target == nil {
		return false
	}
	paired := e.isCompactCardInPair(blockID)
	if !paired && normalizeCardAlign(target.Align) == norm {
		return false
	}
	e.Engine.Edit(func() {
		if paired {
			e.unpairCompactCardLocked(blockID)
		}
		target.Align = norm
	})
	e.sync()
	e.ready = false
	e.invalidate()
	return true
}

// PairCompactCards places two compact knowledge card embeds side by side in
// one row as a single undoable editing step. The dragged card becomes the left
// or right member according to right.
func (e *Editor) PairCompactCards(sourceID, targetID string, right bool) bool {
	if e.ReadOnly || sourceID == "" || targetID == "" || sourceID == targetID {
		return false
	}
	srcIdx, tgtIdx := -1, -1
	for i, b := range e.Doc.Blocks {
		if b == nil {
			continue
		}
		if b.ID == sourceID {
			srcIdx = i
		}
		if b.ID == targetID {
			tgtIdx = i
		}
	}
	if srcIdx < 0 || tgtIdx < 0 {
		return false
	}
	src, tgt := e.Doc.Blocks[srcIdx], e.Doc.Blocks[tgtIdx]
	if !e.compactCardEmbedAt(src) || !e.compactCardEmbedAt(tgt) {
		return false
	}
	if partner := e.compactPartnerAt(tgtIdx); partner != nil && partner != src {
		return false
	}
	e.Engine.Edit(func() {
		e.unpairCompactCardLocked(sourceID)
		e.Doc.Blocks = append(e.Doc.Blocks[:srcIdx], e.Doc.Blocks[srcIdx+1:]...)
		insertAt := tgtIdx
		if srcIdx < tgtIdx {
			insertAt--
		}
		if right {
			insertAt++
		}
		e.Doc.Blocks = append(e.Doc.Blocks, nil)
		copy(e.Doc.Blocks[insertAt+1:], e.Doc.Blocks[insertAt:])
		e.Doc.Blocks[insertAt] = src

		var leftBlk, rightBlk *document.Block
		if right {
			leftBlk, rightBlk = tgt, src
		} else {
			leftBlk, rightBlk = src, tgt
		}
		setBlockLabel(leftBlk, setCardPairLabel(replaceCardSizeLabel(leftBlk.Text(), CardSizeCompact), false))
		setBlockLabel(rightBlk, setCardPairLabel(replaceCardSizeLabel(rightBlk.Text(), CardSizeCompact), true))
		leftBlk.Align = ""
		rightBlk.Align = ""
	})
	e.sync()
	e.ready = false
	e.invalidate()
	return true
}

func (e *Editor) unpairCompactCardLocked(id string) {
	for i, b := range e.Doc.Blocks {
		if b == nil || b.ID != id {
			continue
		}
		if hasCardPairLabel(b.Text()) {
			setBlockLabel(b, setCardPairLabel(b.Text(), false))
		}
		if i+1 < len(e.Doc.Blocks) && e.compactCardEmbedAt(e.Doc.Blocks[i+1]) && hasCardPairLabel(e.Doc.Blocks[i+1].Text()) {
			setBlockLabel(e.Doc.Blocks[i+1], setCardPairLabel(e.Doc.Blocks[i+1].Text(), false))
		}
		return
	}
}

// Paint from the captured metadata, even after scrolling the source row
// out of the paint window. Never lay out a nested editor or sample a bitmap.
func (e *Editor) paintDraggedCard(p *ui.Painter, box ui.Rect, t *ui.Theme) {
	card := e.dragCard
	kindBadge := e.page.CardColors.Badge(card.Kind, t)
	x, y := box.X+16, box.Y+12
	badge := e.cachedTextLayout(CardKindLabel(card.Kind), textlayout.Font{Family: "system-ui", Size: 11, Weight: int(s.Semibold)})
	bw, bh := badge.Size()
	badgeRect := ui.Rect{X: x, Y: y, W: bw + 12, H: 20}
	p.Fill(badgeRect, kindBadge.Fill, 6)
	p.Border(badgeRect, kindBadge.Border, 1, 6)
	badge.Draw(p, x+6, y+(20-bh)/2, kindBadge.Text)
	title := e.dragTitle.shape(card.Title, 13, s.Semibold, max(0, box.W-bw-52))
	_, th := title.Size()
	title.Draw(p, x+bw+20, y+(20-th)/2, t.Text)
	// Fill the available height with short paragraphs, including the
	// space normally occupied by a cover. No bitmap or text layout needed.
	widths := [...]float32{.96, .87, .93, .63, .90, .97, .78, .54}
	lines := max(0, int((box.H-48)/14))
	for i := range lines {
		f := widths[i%len(widths)]
		if i == lines-1 {
			f = .52
		}
		top := y + 32 + float32(i)*14
		p.Fill(ui.Rect{X: x, Y: top, W: (box.W - 32) * f, H: 7}, t.TextMuted.Alpha(.20), 4)
	}
}

func (e *Editor) paintCardDragOverlay(p *ui.Painter, bounds ui.Rect, t *ui.Theme) {
	if e.printing || !e.handleCardDrop.active {
		return
	}
	slot := e.handleCardDrop.slot
	sr := ui.Rect{X: bounds.X + slot.X, Y: bounds.Y + slot.Y, W: slot.W, H: slot.H}
	if e.dragCard != nil {
		p.Fill(sr, e.page.Popover, 11)
		e.paintDraggedCard(p, sr, t)
	}
	p.Fill(sr, t.Accent.Alpha(0.08), 11)
	p.StrokeDashed(sr, t.Accent.Alpha(0.82), 11, 1.75)
	if sr.W >= 84 && sr.H >= 40 {
		label := i18n.T("并排显示")
		txt := textlayout.ShapeText(label, s.Of(s.Font("system-ui"), s.FontSize(12), s.FontWeight(600)), 0)
		tw, th := txt.Size()
		pw, ph := tw+18, max(24, th+8)
		if pw <= sr.W-12 {
			pill := ui.Rect{X: sr.X + (sr.W-pw)/2, Y: sr.Y + (sr.H-ph)/2, W: pw, H: ph}
			p.Fill(pill, e.page.Popover.Alpha(0.92), ph/2)
			p.Border(pill, t.Accent.Alpha(0.45), 1, ph/2)
			txt.Draw(p, pill.X+9, pill.Y+(ph-th)/2, t.Accent)
		}
	}
}

func normalizeCardSize(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case CardSizeCompact, "small", "sm":
		return CardSizeCompact
	case CardSizeMedium, "standard", "md":
		return CardSizeMedium
	case CardSizeLarge, "wide", "lg", "full":
		return CardSizeLarge
	default:
		return ""
	}
}

func parseCardSizeLabel(label string) string {
	for _, part := range strings.Split(label, "|") {
		tok := strings.TrimSpace(part)
		if tok == "" {
			continue
		}
		if k, v, ok := strings.Cut(tok, "="); ok && strings.EqualFold(strings.TrimSpace(k), "size") {
			if sz := normalizeCardSize(v); sz != "" {
				return sz
			}
		}
		if sz := normalizeCardSize(tok); sz != "" {
			return sz
		}
	}
	return ""
}

func replaceCardSizeLabel(label, nextSize string) string {
	nextSize = normalizeCardSize(nextSize)
	var kept []string
	for _, part := range strings.Split(label, "|") {
		tok := strings.TrimSpace(part)
		if tok == "" {
			continue
		}
		if k, _, ok := strings.Cut(tok, "="); ok && strings.EqualFold(strings.TrimSpace(k), "size") {
			continue
		}
		if nextSize != CardSizeCompact && (strings.EqualFold(tok, "pair") || strings.HasPrefix(strings.ToLower(tok), "pair=")) {
			continue
		}
		if normalizeCardSize(tok) != "" {
			continue
		}
		kept = append(kept, tok)
	}
	if nextSize != "" {
		kept = append(kept, "size="+nextSize)
	}
	return strings.Join(kept, "|")
}

func defaultCardEmbedSize(card *CardEmbedMeta) string {
	return CardSizeMedium
}

func cardEmbedSizeFromBlock(b *document.Block, card *CardEmbedMeta) (explicit, effective string) {
	if b != nil {
		explicit = parseCardSizeLabel(b.Text())
	}
	if explicit != "" {
		return explicit, explicit
	}
	return "", defaultCardEmbedSize(card)
}

func cardEmbedSizeShortLabel(size string) string {
	switch size {
	case CardSizeLarge:
		return i18n.T("大")
	case CardSizeMedium:
		return i18n.T("中")
	default:
		return i18n.T("小")
	}
}

func cardEmbedSizeName(size string) string {
	switch size {
	case CardSizeLarge:
		return i18n.T("大图尺寸")
	case CardSizeMedium:
		return i18n.T("标准尺寸")
	default:
		return i18n.T("极简尺寸")
	}
}

func nextCardEmbedSize(size string) string {
	switch size {
	case CardSizeCompact:
		return CardSizeMedium
	case CardSizeMedium:
		return CardSizeLarge
	default:
		return CardSizeCompact
	}
}

func cardDocIsEmpty(doc *document.Document) bool {
	if doc == nil || len(doc.Blocks) == 0 {
		return true
	}
	for _, blk := range doc.Blocks {
		if blk == nil {
			continue
		}
		if blk.Kind != "paragraph" || strings.TrimSpace(blk.Text()) != "" {
			return false
		}
	}
	return true
}

func cardEmbedCoverHeight(size string, boxW float32, res ImageResource, contain bool) float32 {
	if boxW <= 0 {
		boxW = 320
	}
	iw, ih := res.IntrinsicSize()
	switch size {
	case CardSizeLarge:
		if iw > 0 && ih > 0 {
			nat := boxW * ih / iw
			return min(max(nat, 220), 460)
		}
		return 300
	case CardSizeMedium:
		maxH := min(max(boxW*0.42, 168), 240)
		if iw > 0 && ih > 0 {
			nat := boxW * ih / iw
			if contain {
				return min(max(nat, 96), maxH)
			}
			if nat < maxH {
				return max(nat, 150)
			}
		}
		return maxH
	default:
		maxH := min(max(boxW*0.46, 112), 156)
		if iw > 0 && ih > 0 {
			nat := boxW * ih / iw
			if contain {
				return min(max(nat, 72), maxH)
			}
			if nat < maxH {
				return max(nat, 104)
			}
		}
		return maxH
	}
}

// The width and font are stable across drag frames. Keep the ellipsis
// search and its intermediate text layouts out of the animation loop.
type cardLine struct {
	text   string
	width  float32
	layout *textlayout.TextLayout
}

func (line *cardLine) shape(text string, size float32, weight s.Weight, width float32) *textlayout.TextLayout {
	if line.layout == nil || line.text != text || line.width != width {
		line.text, line.width = text, width
		line.layout = shapeSingleLineEllipsis(text, s.Of(s.Font("system-ui"), s.FontSize(size), s.FontWeight(weight)), width)
	}
	return line.layout
}

func shapeSingleLineEllipsis(text string, st s.Attr, maxW float32) *textlayout.TextLayout {
	text = strings.Join(strings.Fields(strings.ReplaceAll(text, "\n", " ")), " ")
	if maxW <= 0 {
		return textlayout.ShapeText("", st, 0)
	}
	full := textlayout.ShapeText(text, st, 0)
	if w, _ := full.Size(); w <= maxW {
		return full
	}
	runes := []rune(text)
	lo, hi := 0, len(runes)
	best := textlayout.ShapeText("…", st, 0)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		cand := string(runes[:mid]) + "…"
		l := textlayout.ShapeText(cand, st, 0)
		if w, _ := l.Size(); w <= maxW {
			lo = mid
			best = l
		} else {
			hi = mid - 1
		}
	}
	return best
}

type cardEmbedActionPlan struct {
	showSizeSeg   bool // 3-pill segmented control (小/中/大)
	showSizeCycle bool // compact single cycle pill
	showEdit      bool
	showConvert   bool
	showReveal    bool
	reservedWidth float32
}

func (e *Editor) planCardEmbedActions(boxW float32) cardEmbedActionPlan {
	var plan cardEmbedActionPlan
	const (
		rightPad = float32(12)
		gap      = float32(4)
		segW     = float32(74) // 3 x 24 + 2 padding
		cycleW   = float32(28)
		editW    = float32(42)
		convertW = float32(50)
		revealW  = float32(50)
	)
	minTitleCol := float32(130)
	if boxW < 420 {
		minTitleCol = 152
	}
	used := rightPad
	canFit := func(w float32) bool {
		extra := w
		if used > rightPad {
			extra += gap
		}
		return boxW-(used+extra) >= minTitleCol
	}
	take := func(w float32) {
		if used > rightPad {
			used += gap
		}
		used += w
	}

	if e.editCardEmbed != nil && canFit(editW) {
		plan.showEdit = true
		take(editW)
	}
	if !e.ReadOnly {
		if canFit(segW) {
			plan.showSizeSeg = true
			take(segW)
		} else if canFit(cycleW) {
			plan.showSizeCycle = true
			take(cycleW)
		}
	}
	if e.revealCardEmbed != nil && canFit(revealW) {
		plan.showReveal = true
		take(revealW)
	}
	if !e.ReadOnly && e.convertCardEmbed != nil && canFit(convertW) {
		plan.showConvert = true
		take(convertW)
	}
	plan.reservedWidth = used + 10
	return plan
}

// SetCardEmbedSize changes the persisted display size (compact / medium / large)
// of the knowledge card embed block as a single undoable editing step.
func (e *Editor) SetCardEmbedSize(blockID, size string) {
	if e.ReadOnly || blockID == "" {
		return
	}
	size = normalizeCardSize(size)
	if size == "" {
		return
	}
	var target *document.Block
	for _, b := range e.Doc.Blocks {
		if b != nil && b.ID == blockID && isNoteSectionEmbed(b) {
			target = b
			break
		}
	}
	if target == nil {
		return
	}
	nextLabel := replaceCardSizeLabel(target.Text(), size)
	if nextLabel == target.Text() {
		return
	}
	e.Engine.Edit(func() {
		setBlockLabel(target, nextLabel)
		if size != CardSizeCompact {
			e.unpairCompactCardLocked(blockID)
		}
	})
	e.sync()
	e.ready = false
	e.invalidate()
}

func (e *Editor) paintCardEmbed(painter *ui.Painter, box ui.Rect, r row, card *CardEmbedMeta, deltaY float32, theme *ui.Theme) bool {
	cardSize := CardSizeCompact
	if r.noteSection != nil && r.noteSection.cardSize != "" {
		cardSize = r.noteSection.cardSize
	} else {
		_, cardSize = cardEmbedSizeFromBlock(r.leaf.Block, card)
	}
	spec := cardEmbedLayoutOf(cardSize)
	const padX = float32(sectionInsetX) // 16px, aligned identically across header, body, and footer

	kindBadge := e.page.CardColors.Badge(card.Kind, theme)
	cardBg := theme.Background
	if e.page.CodeCard.HeaderFill.A > 0 {
		cardBg = theme.Background.Mix(e.page.CodeCard.HeaderFill, 0.25)
	}
	painter.Fill(box, cardBg, spec.radius)
	painter.Clip(box, spec.radius, func() {
		// Subtle tinted header wash.
		painter.Fill(ui.Rect{X: box.X, Y: box.Y, W: box.W, H: spec.headerH}, kindBadge.Wash, 0)
		painter.Line(box.X, box.Y+spec.headerH-0.5, box.X+box.W, box.Y+spec.headerH-0.5, 1, e.page.CodeBorder)

		// Kind badge pill in header (aligned strictly to padX = 16).
		badgeText := CardKindLabel(card.Kind)
		badgeLayout := e.cachedTextLayout(badgeText, textlayout.Font{Family: "system-ui", Size: 11, Weight: int(s.Semibold)})
		bw, bh := badgeLayout.Size()
		badgeH := float32(20)
		badgeRect := ui.Rect{X: box.X + padX, Y: box.Y + (spec.headerH-badgeH)/2, W: bw + 12, H: badgeH}
		painter.Fill(badgeRect, kindBadge.Fill, 6)
		painter.Border(badgeRect, kindBadge.Border, 1, 6)
		badgeLayout.Draw(painter, badgeRect.X+6, badgeRect.Y+(badgeH-bh)/2, kindBadge.Text)

		// Card title: single line with clean ellipsis, strictly vertically centered.
		plan := e.planCardEmbedActions(box.W)
		titleX := badgeRect.X + badgeRect.W + 8
		titleMaxW := max(24, box.W-(titleX-box.X)-plan.reservedWidth)
		titleStr := strings.TrimSpace(card.Title)
		if titleStr == "" {
			titleStr = r.leaf.Block.URL
		}
		titleLayout := r.noteSection.titleLine.shape(titleStr, spec.titleFontSize, s.Semibold, titleMaxW)
		_, th := titleLayout.Size()
		titleLayout.Draw(painter, titleX, box.Y+(spec.headerH-th)/2, theme.Text)

		// Dedicated cover visual stage when the card has a cover image.
		cursorY := box.Y + spec.headerH
		if r.noteSection != nil && r.noteSection.coverShown && r.noteSection.coverH > 0 {
			coverRect := ui.Rect{X: box.X, Y: cursorY, W: box.W, H: r.noteSection.coverH}
			painter.Fill(coverRect, theme.Text.Alpha(0.03), 0)
			PaintCardCover(painter, r.noteSection.coverRes.Bitmap, coverRect, 0, card.CoverFit == "contain", card.CoverX, card.CoverY)
			if cardSize != CardSizeLarge && r.noteSection.extraImages > 0 {
				paintCoverExtraBadge(painter, coverRect, r.noteSection.extraImages)
			}
			if r.noteSection.hasBody || card.HasSource {
				painter.Line(box.X, coverRect.Y+coverRect.H-0.5, box.X+box.W, coverRect.Y+coverRect.H-0.5, 1, e.page.CodeBorder.Alpha(0.75))
			}
			cursorY += r.noteSection.coverH
		}

		// Body content via live child editor, aligned strictly to box.X (child's own padding = sectionInsetX = 16).
		if r.noteSection.err != "" {
			msg := textlayout.ShapeText(r.noteSection.err, s.Of(s.Font("system-ui"), s.FontSize(13)), max(20, box.W-2*padX))
			msg.Draw(painter, box.X+padX, cursorY+10, theme.TextMuted)
		} else if child := r.noteSection.editor; child != nil && r.noteSection.hasBody {
			bodyH := r.noteSection.bodyH
			if bodyH <= 0 {
				bodyH = child.contentEnd
			}
			contentTop := r.rect.Y + deltaY + (cursorY - box.Y)
			child.Scroll.SetY(min(bodyH, max(0, e.Scroll.Y()-contentTop)))
			child.viewport = max(0, min(bodyH, e.Scroll.Y()+e.viewport-contentTop)-child.Scroll.Y())
			bodyRect := ui.Rect{X: box.X, Y: cursorY, W: max(40, box.W), H: bodyH}
			last := r.noteSection.lastLine
			if !last.Empty() {
				last.X += bodyRect.X
				last.Y += bodyRect.Y
			}
			paintChild := func() {
				child.paint(painter, bodyRect, theme, false)
			}
			if r.noteSection.truncated && r.noteSection.lastLineClipped && !last.Empty() {
				paintClippedDigest(painter, bodyRect, last, paintChild)
			} else {
				painter.Clip(bodyRect, 0, paintChild)
			}
			if r.noteSection.truncated && !last.Empty() {
				ellSize := r.noteSection.options.FontSize
				if ellSize <= 0 {
					ellSize = 14
				}
				ellClip := bodyRect
				ellClip.H += 4
				painter.Clip(ellClip, 0, func() {
					paintDigestEllipsis(painter, last, r.noteSection.lastLineBaseline, r.noteSection.lastLineCJKPunct, bodyRect.X+bodyRect.W-padX, bodyFamily(r.noteSection.options.FontFamily), ellSize, theme.Text)
				})
			}
		}

		// Optional source attribution footer, aligned strictly to padX = 16.
		if card.HasSource {
			fy := box.Y + box.H - spec.footerH
			painter.Fill(ui.Rect{X: box.X, Y: fy, W: box.W, H: spec.footerH}, theme.Text.Alpha(0.025), 0)
			painter.Line(box.X, fy+0.5, box.X+box.W, fy+0.5, 1, e.page.CodeBorder)
			srcStr := i18n.T("来源：") + card.SourceLabel
			srcLayout := r.noteSection.sourceLine.shape(srcStr, 11.5, s.Regular, max(40, box.W-2*padX))
			_, sh := srcLayout.Size()
			srcLayout.Draw(painter, box.X+padX, fy+(spec.footerH-sh)/2, theme.Accent)
		}
	})
	painter.Border(box, e.page.CodeBorder, 1, spec.radius)
	return true
}

func (e *Editor) cardEmbedControls(id, ref string, box ui.Rect, card *CardEmbedMeta, cardSize string) {
	if cardSize == "" {
		cardSize = defaultCardEmbedSize(card)
	}
	spec := cardEmbedLayoutOf(cardSize)
	cardBoxH := box.H - 8
	plan := e.planCardEmbedActions(box.W)
	rightX := box.X + box.W - 12
	btnH := float32(24)
	btnTop := box.Y + (spec.headerH-btnH)/2

	addBtn := func(key, label, tip string, w float32, onClick func()) {
		if onClick == nil {
			return
		}
		rightX -= w
		btn := ui.ButtonBase().Key(key).
			Style(s.Position(s.Absolute), s.Left(rightX), s.Top(btnTop), s.Width(w), s.Height(btnH), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).
			Label(label).Tooltip(tip)
		btn.Style(s.Hover(s.Background(e.page.Hover)))
		btn.Children(func() {
			ui.Text(label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		btn.OnClick(onClick)
		rightX -= 4
	}

	if plan.showReveal && e.revealCardEmbed != nil {
		addBtn("card-lib:"+id, i18n.T("卡片库"), i18n.T("在卡片库中查看"), 50, func() {
			e.revealCardEmbed(ref)
		})
	}
	if plan.showConvert && !e.ReadOnly && e.convertCardEmbed != nil {
		addBtn("card-plain:"+id, i18n.T("转正文"), i18n.T("转为普通内容，与卡片解除联动"), 50, func() {
			e.convertCardEmbed(id, ref)
		})
	}
	if plan.showEdit && e.editCardEmbed != nil {
		addBtn("card-edit:"+id, i18n.T("编辑"), i18n.T("编辑知识卡片"), 42, func() {
			e.editCardEmbed(ref)
		})
	}
	if plan.showSizeSeg && !e.ReadOnly {
		segW := float32(74)
		rightX -= segW
		seg := ui.Row().Key("card-size-seg:"+id).
			Style(s.Position(s.Absolute), s.Left(rightX), s.Top(btnTop), s.Width(segW), s.Height(btnH), s.Radius(6), s.Padding(2), s.Gap(1), s.Align(s.Center), s.Background(s.Palette.Text.Alpha(0.05)))
		seg.Children(func() {
			for _, sz := range []string{CardSizeCompact, CardSizeMedium, CardSizeLarge} {
				sz := sz
				active := cardSize == sz
				lbl := cardEmbedSizeShortLabel(sz)
				b := ui.ButtonBase().Key("card-size:"+id+":"+sz).
					Style(s.Grow(1), s.Height(btnH-4), s.Radius(4), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).
					Label(cardEmbedSizeName(sz)).Tooltip(cardEmbedSizeName(sz))
				if active {
					b.Style(s.Background(s.Palette.Background), s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 2, Color: s.RGBA(0, 0, 0, 0.1)}))
				} else {
					b.Style(s.Hover(s.Background(e.page.Hover)))
				}
				b.Children(func() {
					col := s.Palette.TextMuted
					w := s.Regular
					if active {
						col = s.Palette.Text
						w = s.Semibold
					}
					ui.Text(lbl).Style(s.FontSize(10.5), s.FontWeight(w), s.TextColor(col), s.SingleLine(true))
				})
				b.OnClick(func() {
					e.SetCardEmbedSize(id, sz)
				})
			}
		})
		rightX -= 4
	} else if plan.showSizeCycle && !e.ReadOnly {
		next := nextCardEmbedSize(cardSize)
		addBtn("card-size-cycle:"+id, cardEmbedSizeShortLabel(cardSize), i18n.T("切换卡片尺寸：")+cardEmbedSizeName(next), 28, func() {
			e.SetCardEmbedSize(id, next)
		})
	}

	if card.HasSource && e.openCardSource != nil {
		srcBtn := ui.ButtonBase().Key("card-src:"+id).
			Style(s.Position(s.Absolute), s.Left(box.X), s.Top(box.Y+cardBoxH-spec.footerH), s.Width(box.W), s.Height(spec.footerH), s.Cursor(s.CursorPointer)).
			Label(i18n.T("打开卡片出处") + " " + card.SourceLabel).Tooltip(i18n.T("打开出处并定位"))
		srcBtn.OnClick(func() {
			e.openCardSource(ref)
		})
	}
}

// InsertCardEmbed inserts a live knowledge card embed block at the caret as
// one undoable editing step.
func (e *Editor) InsertCardEmbed(ref string) {
	if e.ReadOnly || strings.TrimSpace(ref) == "" {
		return
	}
	ref = strings.TrimSpace(ref)
	e.Engine.Edit(func() {
		leaf := e.Engine.LeafAt(e.Caret)
		if leaf.Block != nil && leaf.Block.Kind == "paragraph" && strings.TrimSpace(leaf.Block.Text()) == "" {
			leaf.Block.Kind = "image"
			leaf.Block.URL = ref
			leaf.Block.Runs = nil
			p := document.NewBlock("paragraph", "")
			e.Engine.Insert(p)
		} else {
			img := document.NewBlock("image", "")
			img.URL = ref
			e.Engine.Insert(img)
			p := document.NewBlock("paragraph", "")
			e.Engine.Insert(p)
		}
	})
	e.sync()
	e.ready = false
	e.reveal = true
	e.RequestFocus = true
}

// InsertMarkdownBlocks parses md and inserts its top-level blocks at the caret
// as a single undoable editing step.
func (e *Editor) InsertMarkdownBlocks(md string) {
	if e.ReadOnly {
		return
	}
	parsed := ImportMarkdown(md)
	if parsed == nil || len(parsed.Blocks) == 0 {
		return
	}
	e.Engine.Edit(func() {
		idx := -1
		cur := e.Engine.LeafAt(e.Caret)
		for i, b := range e.Doc.Blocks {
			if b != nil && b.ID == cur.Owner {
				idx = i
				break
			}
		}
		if idx < 0 {
			idx = len(e.Doc.Blocks) - 1
		}
		replaceEmpty := idx >= 0 && idx < len(e.Doc.Blocks) &&
			e.Doc.Blocks[idx].Kind == "paragraph" && strings.TrimSpace(e.Doc.Blocks[idx].Text()) == ""
		inserted := make([]*document.Block, 0, len(parsed.Blocks))
		for _, b := range parsed.Blocks {
			inserted = append(inserted, b.Clone())
		}
		next := make([]*document.Block, 0, len(e.Doc.Blocks)+len(inserted))
		if replaceEmpty {
			next = append(next, e.Doc.Blocks[:idx]...)
			next = append(next, inserted...)
			next = append(next, e.Doc.Blocks[idx+1:]...)
		} else {
			next = append(next, e.Doc.Blocks[:idx+1]...)
			next = append(next, inserted...)
			next = append(next, e.Doc.Blocks[idx+1:]...)
		}
		e.Doc.Blocks = next
		if len(inserted) > 0 {
			e.FocusBlock(inserted[len(inserted)-1].ID)
		}
	})
	e.sync()
	e.ready = false
	e.reveal = true
	e.RequestFocus = true
}

// ReplaceBlockWithMarkdown replaces the top-level block with blockID by the
// parsed Markdown blocks in md as a single undoable step (used when converting
// a live card embed into plain editable content).
func (e *Editor) ReplaceBlockWithMarkdown(blockID, md string) bool {
	if e.ReadOnly || blockID == "" {
		return false
	}
	parsed := ImportMarkdown(md)
	if parsed == nil || len(parsed.Blocks) == 0 {
		return false
	}
	idx := -1
	for i, b := range e.Doc.Blocks {
		if b != nil && b.ID == blockID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	e.Engine.Edit(func() {
		if e.compactPartnerAt(idx) != nil {
			e.unpairCompactCardLocked(blockID)
		}
		inserted := make([]*document.Block, 0, len(parsed.Blocks))
		for _, b := range parsed.Blocks {
			inserted = append(inserted, b.Clone())
		}
		next := make([]*document.Block, 0, len(e.Doc.Blocks)-1+len(inserted))
		next = append(next, e.Doc.Blocks[:idx]...)
		next = append(next, inserted...)
		next = append(next, e.Doc.Blocks[idx+1:]...)
		e.Doc.Blocks = next
		if len(inserted) > 0 {
			e.FocusBlock(inserted[0].ID)
		}
	})
	e.sync()
	e.ready = false
	e.reveal = true
	e.RequestFocus = true
	return true
}

func (e *Editor) hasRelatedCards() bool {
	return e.relatedCards != nil && len(e.relatedCards()) > 0
}

// relatedCardsSection renders the "卡片 · N" section at the bottom of a
// document's TOC outline when knowledge cards reference this document as their
// source.
func (e *Editor) relatedCardsSection() {
	if e.relatedCards == nil {
		return
	}
	items := e.relatedCards()
	if len(items) == 0 {
		return
	}
	ui.Column().Key("outline-related-cards").Style(s.MarginTop(12), s.Gap(4)).Children(func() {
		ui.Box().Style(s.Height(1), s.Background(s.Palette.Border.Alpha(0.6)), s.MarginBottom(6))
		ui.Row().Style(s.Align(s.Center), s.Gap(5), s.Padding(0, 8, 2, 8)).Children(func() {
			ui.Icon(iconLayers).Style(s.FontSize(12), s.TextColor(s.Palette.Accent))
			ui.Text(fmt.Sprintf("%s · %d", i18n.T("卡片"), len(items))).Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
		})
		for _, item := range items {
			item := item
			row := ui.Column().Key("outline-card:"+item.key()).
				Style(s.Padding(6, 8), s.Radius(6), s.Gap(2), s.Cursor(s.CursorPointer)).
				Style(s.Hover(s.Background(s.Palette.Text.Alpha(0.05)))).
				FocusRingOffset(-1.5).Label(item.Title).Tooltip(item.Title).KeepFocus()
			row.Children(func() {
				ui.Text(item.Title).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text.Alpha(0.84)), s.SingleLine(true))
				if item.Excerpt != "" {
					ui.Text(item.Excerpt).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
				}
			})
			row.OnClick(func() {
				if e.openRelatedCard != nil {
					e.openRelatedCard(item)
				}
			})
		}
	})
}

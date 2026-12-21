package editor

import (
	"math"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	"github.com/Ciao1019/ArcMD/internal/document"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestDigestCardDocumentFlattensBlocksAndPreservesInline(t *testing.T) {
	md := strings.Join([]string{
		"# TASK OVERVIEW",
		"",
		"Create **original** *art* with `canvas` and [ref](https://example.com) and $x^2$.",
		"",
		"![cover](assets/cover.png)",
		"",
		"![second](assets/second.png)",
		"",
		"---",
		"",
		"> A quoted line with **emphasis**.",
		"",
		"```js",
		"const ctx = canvas.getContext('2d');",
		"console.log(ctx);",
		"```",
		"",
		"| Name | Status |",
		"| --- | --- |",
		"| Art | Done |",
		"",
		"- First bullet",
		"1. First numbered",
		"",
		"$$",
		"\\frac{1}{2}",
		"$$",
	}, "\n")

	parsed := ImportMarkdown(md)
	if got := countDistinctDocImages(parsed.Blocks, "assets/cover.png"); got != 1 {
		t.Fatalf("extra distinct image count = %d, want 1", got)
	}

	digest := DigestCardDocument(parsed)
	var kinds []string
	for _, b := range digest.Blocks {
		kinds = append(kinds, b.Kind)
		if b.Kind == "heading" || b.Kind == "image" || b.Kind == "rule" || b.Kind == "code" || b.Kind == "table" || b.Kind == "quote" || b.Kind == "callout" || b.Kind == "raw" {
			t.Fatalf("digest unexpectedly kept block kind %q (%q)", b.Kind, b.Text())
		}
		if b.Background != "" || b.Align != "" {
			t.Fatalf("digest block kept Background=%q Align=%q", b.Background, b.Align)
		}
	}
	if len(digest.Blocks) == 0 {
		t.Fatal("digest should not be empty")
	}

	// Heading flattens to bold paragraph at body size.
	h := digest.Blocks[0]
	if h.Kind != "paragraph" || h.Text() != "TASK OVERVIEW" || len(h.Runs) == 0 || !h.Runs[0].Style.Bold {
		t.Fatalf("flattened heading = kind=%q text=%q runs=%+v", h.Kind, h.Text(), h.Runs)
	}

	// Inline formatting remains intact in body paragraph.
	p := digest.Blocks[1]
	var sawBold, sawItalic, sawCode, sawLink bool
	for _, r := range p.Runs {
		sawBold = sawBold || r.Style.Bold
		sawItalic = sawItalic || r.Style.Italic
		sawCode = sawCode || r.Style.Code
		sawLink = sawLink || r.Style.Link != ""
	}
	if !sawBold || !sawItalic || !sawCode || !sawLink {
		t.Fatalf("inline formatting lost in digest: bold=%v italic=%v code=%v link=%v runs=%+v", sawBold, sawItalic, sawCode, sawLink, p.Runs)
	}

	// Code, table, quote flattened to single-line plain text; lists and display math kept.
	joined := strings.Join(kinds, ",")
	for _, want := range []string{"bullet", "numbered", "math"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("digest kinds %q missing %q", joined, want)
		}
	}
	var sawQuote, sawCodeBlock, sawTable bool
	for _, b := range digest.Blocks {
		txt := b.Text()
		if strings.Contains(txt, "A quoted line") {
			sawQuote = true
		}
		if strings.Contains(txt, "const ctx = canvas.getContext('2d');") && !strings.Contains(txt, "console.log") {
			sawCodeBlock = true
		}
		if strings.Contains(txt, "Name · Status") {
			sawTable = true
		}
	}
	if !sawQuote || !sawCodeBlock || !sawTable {
		t.Fatalf("missing flattened blocks: quote=%v code=%v table=%v", sawQuote, sawCodeBlock, sawTable)
	}

	// Inline image runs are stripped cleanly, and empty image-only paragraphs disappear.
	inlineImgDoc := &document.Document{
		Blocks: []*document.Block{
			{
				ID:   "p1",
				Kind: "paragraph",
				Runs: []document.Run{
					document.InlineImageRun(document.InlineImage{URL: "assets/only.png"}, document.Style{}),
				},
			},
			{
				ID:   "p2",
				Kind: "paragraph",
				Runs: []document.Run{
					document.InlineImageRun(document.InlineImage{URL: "assets/inline.png"}, document.Style{}),
					{Text: "  keep this text"},
				},
			},
		},
	}
	if got := countDistinctDocImages(inlineImgDoc.Blocks, "assets/only.png"); got != 1 {
		t.Fatalf("inline extra image count = %d, want 1", got)
	}
	inlined := DigestCardDocument(inlineImgDoc)
	if len(inlined.Blocks) != 1 || inlined.Blocks[0].Text() != "keep this text" {
		t.Fatalf("inline image digest = %+v", inlined.Blocks)
	}

	// Laying out the digest keeps flattened headings at body font size (never H1 26px / 34px).
	ed := newReadOnlySection(digest)
	ed.cardDigest = true
	ed.layout(Options{Width: 240, Theme: ui.LightTheme(), FullWidth: true, FontSize: 12.5, LineHeight: 1.48})
	if ed.rows[0].size != 12.5 {
		t.Fatalf("digest flattened heading font size = %v, want 12.5", ed.rows[0].size)
	}
}

func TestCompactCardModeHeadingScale(t *testing.T) {
	md := "# TASK OVERVIEW\n\nBody text\n\n## 1. REFERENCE ANALYSIS\n\n### Subheading\n\n#### Detail\n\n##### Minor\n\n###### Tiny"
	ed := FromOwnedDocument(ImportMarkdown(md))
	ed.layout(Options{
		Width:          306,
		Theme:          ui.LightTheme(),
		FontSize:       13.5,
		LineHeight:     1.58,
		FullWidth:      true,
		CompactMargins: true,
		HideHeader:     true,
	})

	if ed.isPageTitle(ed.Doc.Blocks[0]) {
		t.Fatal("compact card mode must not treat first H1 as 34px page title")
	}

	want := map[int]float32{
		1: 17,
		2: 15.5,
		3: 14.5,
		4: 14,
		5: 13.5,
		6: 13.5,
	}
	seen := 0
	for _, r := range ed.rows {
		if r.leaf.Block != nil && r.leaf.Block.Kind == "heading" {
			lv := r.leaf.Block.Level
			if r.size != want[lv] {
				t.Errorf("compact card H%d size = %v, want %v", lv, r.size, want[lv])
			}
			seen++
		}
	}
	if seen != 6 {
		t.Fatalf("expected 6 heading rows, saw %d", seen)
	}
}

func TestCardEmbedDigestClipsAndCountsExtraImages(t *testing.T) {
	body := "# BIG HEADING\n\n![cover](assets/a.png)\n\n![extra](assets/b.png)\n\nLine 1\n\nLine 2\n\nLine 3\n\nLine 4\n\nLine 5\n\nLine 6"
	childDoc := ImportMarkdown(body)
	host := New("![[卡片/示例]]")
	host.loadNoteSection = func(ref string) (NoteSection, error) {
		return NoteSection{
			Document: childDoc,
			Revision: 1,
			Key:      ref,
			Card: &CardEmbedMeta{
				Title:      "示例",
				Kind:       "mixed",
				CoverImage: "assets/a.png",
			},
		}, nil
	}
	host.layout(Options{Width: 680, Theme: ui.LightTheme(), FontSize: 16, LineHeight: 1.5})
	if len(host.noteSections) != 1 {
		t.Fatalf("expected 1 cached note section, got %d", len(host.noteSections))
	}
	for _, ns := range host.noteSections {
		if ns.extraImages != 1 {
			t.Fatalf("extraImages = %d, want 1", ns.extraImages)
		}
		if ns.editor == nil || !ns.editor.cardDigest {
			t.Fatal("card embed child editor must enable cardDigest mode")
		}
		if ns.editor.rows[0].size != 16 {
			t.Fatalf("embedded card flattened heading size = %v, want 16", ns.editor.rows[0].size)
		}
		for _, b := range ns.editor.Doc.Blocks {
			if b.Kind == "image" || b.Kind == "heading" {
				t.Fatalf("embedded card digest unexpectedly kept %q", b.Kind)
			}
		}
		if ns.bodyH >= ns.editor.contentEnd {
			t.Fatalf("expected long embedded card digest to clip: bodyH=%v contentEnd=%v", ns.bodyH, ns.editor.contentEnd)
		}
		if !ns.truncated || ns.lastLine.Empty() {
			t.Fatalf("expected truncated=true with non-empty lastLine, got truncated=%v lastLine=%+v", ns.truncated, ns.lastLine)
		}
	}
}

func TestCardEmbedCompactPairingAndLargeFullExpand(t *testing.T) {
	richMD := "# BIG HEADING\n\nFirst paragraph line.\n\n## Sub Heading\n\n```go\nfmt.Println(\"hi\")\n```\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\n![cover](assets/a.png)\n\n![second](assets/b.png)"
	shortMD := "Short companion card body."
	cardDocs := map[string]*document.Document{
		"![[卡片/A|size=compact]]": ImportMarkdown(richMD),
		"![[卡片/B|size=compact]]": ImportMarkdown(shortMD),
		"![[卡片/C|size=medium]]":  ImportMarkdown(richMD),
		"![[卡片/D|size=large]]":   ImportMarkdown(richMD),
	}
	loader := func(ref string) (NoteSection, error) {
		key := ref
		doc := cardDocs[key]
		if doc == nil {
			// Match by URL (without pipe label).
			switch ref {
			case "卡片/A":
				doc = ImportMarkdown(richMD)
			case "卡片/B":
				doc = ImportMarkdown(shortMD)
			case "卡片/C":
				doc = ImportMarkdown(richMD)
			case "卡片/D":
				doc = ImportMarkdown(richMD)
			}
		}
		cover := ""
		if ref != "卡片/B" {
			cover = "assets/a.png"
		}
		return NoteSection{
			Document: doc,
			Revision: 1,
			Key:      ref,
			Card: &CardEmbedMeta{
				Title:      ref,
				Kind:       "mixed",
				CoverImage: cover,
			},
		}, nil
	}

	// Unpaired consecutive compact cards MUST stay on separate rows at half-width
	// (never auto-paired just by changing size to compact).
	unpaired := New("![[卡片/A|size=compact]]\n\n![[卡片/B|size=compact]]")
	unpaired.loadNoteSection = loader
	unpaired.layout(Options{Width: 840, Theme: ui.LightTheme(), FontSize: 16, LineHeight: 1.5})
	bodyW := unpaired.bodyWidth()
	wantHalf := (bodyW - cardPairGap) / 2
	if len(unpaired.rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(unpaired.rows))
	}
	if unpaired.rows[0].rect.Y == unpaired.rows[1].rect.Y {
		t.Fatalf("unpaired compact cards must not auto-pair on same row: A.Y=%v B.Y=%v", unpaired.rows[0].rect.Y, unpaired.rows[1].rect.Y)
	}
	if abs32(unpaired.rows[0].rect.W-wantHalf) > 0.5 || abs32(unpaired.rows[1].rect.W-wantHalf) > 0.5 {
		t.Fatalf("unpaired compact card widths = (%v, %v), want %v each", unpaired.rows[0].rect.W, unpaired.rows[1].rect.W, wantHalf)
	}

	// Manually pairing two compact cards via PairCompactCards places them side by side
	// with equalized height and places the right handle to the right of the bookmark icon.
	host := New("![[卡片/A|size=compact]]\n\n![[卡片/B|size=compact]]\n\n![[卡片/C|size=medium]]\n\n![[卡片/D|size=large]]")
	host.loadNoteSection = loader
	host.layout(Options{Width: 840, Theme: ui.LightTheme(), FontSize: 16, LineHeight: 1.5})
	if !host.PairCompactCards(host.Doc.Blocks[1].ID, host.Doc.Blocks[0].ID, true) {
		t.Fatal("PairCompactCards failed")
	}
	host.layout(Options{Width: 840, Theme: ui.LightTheme(), FontSize: 16, LineHeight: 1.5})

	if len(host.rows) != 4 {
		t.Fatalf("expected 4 rows, got %d", len(host.rows))
	}
	rA, rB, rC, rD := host.rows[0], host.rows[1], host.rows[2], host.rows[3]
	if abs32(rA.rect.W-wantHalf) > 0.5 || abs32(rB.rect.W-wantHalf) > 0.5 {
		t.Fatalf("compact pair widths = (%v, %v), want %v each", rA.rect.W, rB.rect.W, wantHalf)
	}
	if rA.rect.Y != rB.rect.Y {
		t.Fatalf("compact pair Y mismatch: A=%v B=%v", rA.rect.Y, rB.rect.Y)
	}
	if rA.rect.H != rB.rect.H {
		t.Fatalf("compact pair heights not equalized: A=%v B=%v", rA.rect.H, rB.rect.H)
	}
	if abs32(rB.rect.X-(rA.rect.X+wantHalf+cardPairGap)) > 0.5 {
		t.Fatalf("compact card B X=%v, want %v", rB.rect.X, rA.rect.X+wantHalf+cardPairGap)
	}
	bookmarkRight := host.width - host.rightPadding + 12 + bookmarkMark
	if host.handles[1].rect.X < bookmarkRight+4 {
		t.Fatalf("right compact card handle %+v overlaps bookmark icon ending at %v", host.handles[1].rect, bookmarkRight)
	}
	if !hasCardPairLabel(host.Doc.Blocks[1].Text()) {
		t.Fatalf("expected pair=1 on right paired card, got %q", host.Doc.Blocks[1].Text())
	}

	// Medium card occupies full single row and uses digest truncation.
	if abs32(rC.rect.W-bodyW) > 0.5 {
		t.Fatalf("medium card width = %v, want full %v", rC.rect.W, bodyW)
	}
	if !rC.noteSection.editor.cardDigest || !rC.noteSection.truncated {
		t.Fatalf("medium card should digest and truncate: digest=%v truncated=%v", rC.noteSection.editor.cardDigest, rC.noteSection.truncated)
	}

	// Large card occupies full width and completely expands full Markdown with zero truncation.
	if abs32(rD.rect.W-bodyW) > 0.5 {
		t.Fatalf("large card width = %v, want full %v", rD.rect.W, bodyW)
	}
	if rD.noteSection.editor.cardDigest || !rD.noteSection.editor.cardExpanded || rD.noteSection.truncated {
		t.Fatalf("large card must expand fully: digest=%v expanded=%v truncated=%v", rD.noteSection.editor.cardDigest, rD.noteSection.editor.cardExpanded, rD.noteSection.truncated)
	}
	if rD.noteSection.bodyH != rD.noteSection.editor.contentEnd {
		t.Fatalf("large card bodyH=%v != contentEnd=%v", rD.noteSection.bodyH, rD.noteSection.editor.contentEnd)
	}
	var sawHeading, sawCode, sawTable, sawSecondImg bool
	for _, b := range rD.noteSection.editor.Doc.Blocks {
		switch b.Kind {
		case "heading":
			sawHeading = true
		case "code":
			sawCode = true
		case "table":
			sawTable = true
		case "image":
			if b.URL == "assets/b.png" {
				sawSecondImg = true
			}
			if b.URL == "assets/a.png" {
				t.Fatal("large card should still strip the cover image from body")
			}
		}
	}
	if !sawHeading || !sawCode || !sawTable || !sawSecondImg {
		t.Fatalf("large card lost content: heading=%v code=%v table=%v secondImg=%v", sawHeading, sawCode, sawTable, sawSecondImg)
	}

	// Switching the left paired card to medium cleanly unpairs its former partner.
	host.SetCardEmbedSize(host.Doc.Blocks[0].ID, CardSizeMedium)
	if hasCardPairLabel(host.Doc.Blocks[1].Text()) {
		t.Fatalf("former right partner should be unpaired, got %q", host.Doc.Blocks[1].Text())
	}

	// A lone compact card still sits at half-width on the left.
	lone := New("![[卡片/B|size=compact]]")
	lone.loadNoteSection = loader
	lone.layout(Options{Width: 840, Theme: ui.LightTheme(), FontSize: 16, LineHeight: 1.5})
	if abs32(lone.rows[0].rect.W-wantHalf) > 0.5 {
		t.Fatalf("lone compact card width = %v, want half %v", lone.rows[0].rect.W, wantHalf)
	}
}

func TestPreviewBottomInfoNoFalseTruncationOnMargin(t *testing.T) {
	ed := newReadOnlySection(DigestCardDocument(ImportMarkdown("Line one\n\nLine two")))
	ed.cardDigest = true
	ed.layout(Options{Width: 240, Theme: ui.LightTheme(), FullWidth: true, FontSize: 12.5, LineHeight: 1.48})
	cut := ed.previewBottomInfo(float32(3) * 12.5 * 1.48)
	if cut.truncated {
		t.Fatalf("two short lines should not report truncated=true: %+v (contentEnd=%v)", cut, ed.contentEnd)
	}
}

func testCompactCardLoader(ref string) (NoteSection, error) {
	return NoteSection{
		Document: ImportMarkdown("卡片摘要内容，用于验证并排拖拽、对齐与半宽虚线槽位。"),
		Revision: 1,
		Key:      ref,
		Card: &CardEmbedMeta{
			Title: ref,
			Kind:  "text",
		},
	}, nil
}

func TestCompactCardHandleDragPairsSwapsAndShowsHalfWidthSlot(t *testing.T) {
	e := New("![[卡片/A|size=compact]]\n\n![[卡片/B|size=compact]]\n\n![[卡片/C|size=compact]]\n\n正文段落")
	e.loadNoteSection = testCompactCardLoader
	opts := Options{Width: 840, Theme: ui.LightTheme(), FontSize: 16, LineHeight: 1.5}
	e.layout(opts)

	// Guard: compact card embeds must not be misclassified as plain pictures.
	if isPictureBlock(e.Doc.Blocks[0]) {
		t.Fatal("compact card embed must not satisfy isPictureBlock")
	}

	idA, idB, idC := e.Doc.Blocks[0].ID, e.Doc.Blocks[1].ID, e.Doc.Blocks[2].ID
	rA := e.rows[e.rowIDs[idA]].rect
	hB := e.handles[e.handleIndex(idB)].rect
	bodyW := e.bodyWidth()
	colW := (bodyW - cardPairGap) / 2

	// Drag B's handle onto the right half of A's row.
	if !e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerDown, X: hB.X + 6, Y: hB.Y + 6}) {
		t.Fatal("expected PointerDown on card B handle to start drag")
	}
	dropX := rA.X + rA.W + 40
	dropY := rA.Y + (rA.H-8)/2
	if !e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerMove, X: dropX, Y: dropY}) {
		t.Fatal("expected PointerMove during card B drag to be handled")
	}
	if !e.handleCardDrop.active || e.handleCardDrop.targetID != idA || !e.handleCardDrop.right {
		t.Fatalf("expected right side-by-side drop target onto A, got %+v", e.handleCardDrop)
	}
	if got := e.handleCardDrop.slot; abs32(got.W-colW) > 0.5 || abs32(got.X-(e.padding+colW+cardPairGap)) > 0.5 {
		t.Fatalf("unexpected pairing slot rect = %+v, want X=%v W=%v", got, e.padding+colW+cardPairGap, colW)
	}
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerUp, X: dropX, Y: dropY})
	e.layout(opts)

	rA, rB := e.rows[e.rowIDs[idA]].rect, e.rows[e.rowIDs[idB]].rect
	if rA.Y != rB.Y || abs32(rB.X-(rA.X+colW+cardPairGap)) > 0.5 {
		t.Fatalf("expected A and B paired side by side after drag, got A=%+v B=%+v", rA, rB)
	}
	if !hasCardPairLabel(e.blockByID(idB).Text()) {
		t.Fatalf("expected pair=1 on card B, got %q", e.blockByID(idB).Text())
	}

	// Dragging C onto already-paired row [A, B] must be blocked (rows stay 2-up).
	hC := e.handles[e.handleIndex(idC)].rect
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerDown, X: hC.X + 6, Y: hC.Y + 6})
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerMove, X: rA.X + rA.W + 20, Y: rA.Y + (rA.H-8)/2})
	if e.handleCardDrop.active {
		t.Fatalf("third card must not pair onto an existing pair: %+v", e.handleCardDrop)
	}
	// Dropping C vertically below the paragraph should show a half-width dashed slot.
	pRow := e.rows[e.rowIDs[e.Doc.Blocks[3].ID]].rect
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerMove, X: e.padding - 28, Y: pRow.Y + pRow.H/2})
	plan := e.currentDragPlan()
	if !plan.active {
		t.Fatal("expected vertical dragPlan for card C")
	}
	slot, slotR := e.dragSlotRect(ui.Rect{}, plan)
	if abs32(slot.W-colW) > 0.5 || abs32(slot.X-e.padding) > 0.5 || slotR != cardEmbedLayoutOf(CardSizeCompact).radius {
		t.Fatalf("compact vertical drag slot = (%+v, r=%v), want X=%v W=%v r=%v", slot, slotR, e.padding, colW, cardEmbedLayoutOf(CardSizeCompact).radius)
	}
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerUp, X: e.padding - 28, Y: pRow.Y + pRow.H/2})
	e.layout(opts)

	// Dragging paired right card B onto the left half of A swaps them to [B, A|pair=1].
	hB = e.handles[e.handleIndex(idB)].rect
	rA = e.rows[e.rowIDs[idA]].rect
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerDown, X: hB.X + 6, Y: hB.Y + 6})
	swapX, swapY := rA.X+16, rA.Y+(rA.H-8)/2
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerMove, X: swapX, Y: swapY})
	if !e.handleCardDrop.active || e.handleCardDrop.targetID != idA || e.handleCardDrop.right {
		t.Fatalf("expected swap target onto left half of A, got %+v", e.handleCardDrop)
	}
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerUp, X: swapX, Y: swapY})
	e.layout(opts)
	if e.Doc.Blocks[0].ID != idB || e.Doc.Blocks[1].ID != idA || !hasCardPairLabel(e.Doc.Blocks[1].Text()) || hasCardPairLabel(e.Doc.Blocks[0].Text()) {
		t.Fatalf("expected swapped pair [B, A|pair=1], got [%s:%q, %s:%q]", e.Doc.Blocks[0].ID, e.Doc.Blocks[0].Text(), e.Doc.Blocks[1].ID, e.Doc.Blocks[1].Text())
	}

	// Normal paragraph vertical drag must keep full bodyWidth dashed slot.
	pID := e.Doc.Blocks[2].ID
	hP := e.handles[e.handleIndex(pID)].rect
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerDown, X: hP.X + 6, Y: hP.Y + 6})
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerMove, X: e.padding - 28, Y: e.rows[0].rect.Y + 4})
	pPlan := e.currentDragPlan()
	if !pPlan.active {
		t.Fatal("expected vertical dragPlan for paragraph")
	}
	pSlot, _ := e.dragSlotRect(ui.Rect{}, pPlan)
	if abs32(pSlot.W-bodyW) > 0.5 {
		t.Fatalf("paragraph drag slot W=%v, want full %v", pSlot.W, bodyW)
	}
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerUp, X: e.padding - 28, Y: e.rows[0].rect.Y + 4})
}

func TestCompactCardAlignmentLayoutRoundTripAndUnpair(t *testing.T) {
	e := New("![[卡片/A|size=compact]]\n\n![[卡片/B|size=compact]]\n\n![[卡片/C|size=compact]]")
	e.loadNoteSection = testCompactCardLoader
	opts := Options{Width: 840, Theme: ui.LightTheme(), FontSize: 16, LineHeight: 1.5}
	e.layout(opts)

	bodyW := e.bodyWidth()
	colW := (bodyW - cardPairGap) / 2
	idA, idB, idC := e.Doc.Blocks[0].ID, e.Doc.Blocks[1].ID, e.Doc.Blocks[2].ID

	if !e.SetCardEmbedAlign(idB, "center") || !e.SetCardEmbedAlign(idC, "right") {
		t.Fatal("SetCardEmbedAlign failed")
	}
	e.layout(opts)

	rA := e.rows[e.rowIDs[idA]].rect
	rB := e.rows[e.rowIDs[idB]].rect
	rC := e.rows[e.rowIDs[idC]].rect
	wantCenterX := e.padding + (bodyW-colW)/2
	wantRightX := e.padding + bodyW - colW

	if abs32(rA.X-e.padding) > 0.5 {
		t.Fatalf("left compact card X=%v, want %v", rA.X, e.padding)
	}
	if abs32(rB.X-wantCenterX) > 0.5 {
		t.Fatalf("center compact card X=%v, want %v", rB.X, wantCenterX)
	}
	if abs32(rC.X-wantRightX) > 0.5 {
		t.Fatalf("right compact card X=%v, want %v", rC.X, wantRightX)
	}
	// Handles track lone aligned cards snugly on the left, well clear of the right bookmark margin.
	if hC := e.handles[e.handleIndex(idC)].rect; abs32(hC.X-(wantRightX-28)) > 0.5 {
		t.Fatalf("right-aligned compact card handle X=%v, want %v", hC.X, wantRightX-28)
	}

	// Vertical drag slot follows the aligned compact card's X and half-width.
	hB := e.handles[e.handleIndex(idB)].rect
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerDown, X: hB.X + 6, Y: hB.Y + 6})
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerMove, X: hB.X + 6, Y: rC.Y + rC.H + 20})
	if plan := e.currentDragPlan(); plan.active {
		slot, _ := e.dragSlotRect(ui.Rect{}, plan)
		if abs32(slot.X-wantCenterX) > 0.5 || abs32(slot.W-colW) > 0.5 {
			t.Fatalf("center compact drag slot = %+v, want X=%v W=%v", slot, wantCenterX, colW)
		}
	} else {
		t.Fatal("expected active vertical dragPlan for centered compact card")
	}
	// Drag back to B's own row before releasing so [A, B, C] order is preserved for round-trip checks.
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerMove, X: hB.X + 6, Y: hB.Y + 6})
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerUp, X: hB.X + 6, Y: hB.Y + 6})

	// Markdown export/import round-trips clean wikilink align= without HTML wrappers.
	md := ExportMarkdown(e.Doc)
	if strings.Contains(md, "<p ") {
		t.Fatalf("compact card alignment must not wrap wikilink in HTML <p>: %q", md)
	}
	for _, want := range []string{
		"![[卡片/A|size=compact]]",
		"![[卡片/B|size=compact|align=center]]",
		"![[卡片/C|size=compact|align=right]]",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("ExportMarkdown missing %q:\n%s", want, md)
		}
	}
	re := ImportMarkdown(md)
	if len(re.Blocks) != 3 {
		t.Fatalf("reimported %d blocks, want 3:\n%s", len(re.Blocks), md)
	}
	if re.Blocks[0].Align != "" || re.Blocks[1].Align != "center" || re.Blocks[2].Align != "right" {
		t.Fatalf("reimported aligns = (%q, %q, %q), want (\"\", \"center\", \"right\")", re.Blocks[0].Align, re.Blocks[1].Align, re.Blocks[2].Align)
	}
	if re.Blocks[1].Text() != "size=compact" || re.Blocks[2].Text() != "size=compact" {
		t.Fatalf("reimported pipe labels leaked align=: (%q, %q)", re.Blocks[1].Text(), re.Blocks[2].Text())
	}

	// Aligning a paired compact card unpairs it and restores the partner to unpaired state.
	if !e.PairCompactCards(idB, idA, true) {
		t.Fatal("PairCompactCards failed")
	}
	e.layout(opts)
	if e.blockByID(idB).Align != "" {
		t.Fatalf("pairing should clear align on B, got %q", e.blockByID(idB).Align)
	}
	if !e.SetCardEmbedAlign(idB, "right") {
		t.Fatal("SetCardEmbedAlign on paired card failed")
	}
	e.layout(opts)
	if e.isCompactCardInPair(idB) || hasCardPairLabel(e.blockByID(idB).Text()) {
		t.Fatalf("aligning paired card should unpair it, label=%q", e.blockByID(idB).Text())
	}
	if abs32(e.rows[e.rowIDs[idB]].rect.X-wantRightX) > 0.5 {
		t.Fatalf("unpaired right-aligned card X=%v, want %v", e.rows[e.rowIDs[idB]].rect.X, wantRightX)
	}
	// Undo restores the pair.
	e.Undo()
	e.layout(opts)
	if !e.isCompactCardInPair(idB) || !hasCardPairLabel(e.blockByID(idB).Text()) {
		t.Fatalf("undo should restore pair, label=%q", e.blockByID(idB).Text())
	}
}

func TestCompactCardPairConversionAndUndo(t *testing.T) {
	e := New("![[卡片/A|size=compact]]\n\n![[卡片/B|size=compact]]\n\n![[卡片/C|size=compact]]")
	e.loadNoteSection = testCompactCardLoader
	a, b, c := e.Doc.Blocks[0].ID, e.Doc.Blocks[1].ID, e.Doc.Blocks[2].ID
	if !e.PairCompactCards(b, a, true) || e.PairCompactCards(c, a, true) || e.PairCompactCards(c, b, false) {
		t.Fatal("only two cards should fit in a row")
	}
	if !e.ReplaceBlockWithMarkdown(a, "plain text") || hasCardPairLabel(e.blockByID(b).Text()) {
		t.Fatal("converting the left card should remove the right card's pair marker")
	}
	e.Undo()
	if !e.isCompactCardInPair(a) || !e.isCompactCardInPair(b) {
		t.Fatal("undo should restore both cards and their pairing")
	}
}

func cardTestRelLum(c s.Color) float64 {
	ch := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

func cardTestContrast(fg, bg s.Color) float64 {
	l1, l2 := cardTestRelLum(fg), cardTestRelLum(bg)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func TestCardKindBadgeContrastLightAndDark(t *testing.T) {
	colors := DefaultCardKindColors()
	kinds := []string{"text", "quote", "image", "mixed", "link"}
	surfaces := []struct {
		name  string
		theme *ui.Theme
		bg    s.Color
	}{
		{"light-paper", ui.LightTheme(), s.RGB(255, 255, 255)},
		{"light-tinted-card", ui.LightTheme(), s.RGB(228, 224, 236)},
		{"dark-paper", ui.DarkTheme(), s.RGB(31, 32, 35)},
		{"dark-tinted-card", ui.DarkTheme(), s.RGB(44, 41, 52)},
	}
	for _, surf := range surfaces {
		seen := map[s.Color]string{}
		for _, k := range kinds {
			b := colors.Badge(k, surf.theme)
			if b.Text.A == 0 || b.Fill.A == 0 || b.Border.A == 0 {
				t.Fatalf("%s/%s badge missing channels: %+v", surf.name, k, b)
			}
			pillBg := b.Fill.Over(surf.bg)
			cr := cardTestContrast(b.Text, pillBg)
			if cr < 4.5 {
				t.Errorf("%s/%s badge contrast = %.2f < 4.5 (text=%+v pillBg=%+v)", surf.name, k, cr, b.Text, pillBg)
			}
			if prev, dup := seen[b.Text]; dup {
				t.Errorf("%s: kinds %q and %q share identical badge text color %+v", surf.name, prev, k, b.Text)
			}
			seen[b.Text] = k
		}
	}
}

func TestDigestEllipsisClipsAtGlyphBoundaryWithoutFadeLeak(t *testing.T) {
	md := strings.Repeat("这是一段用于测试知识卡片摘要截断省略号不会露出背景遮罩色块的连续中文正文内容，确保裁剪发生在完整字符边界。", 4)
	digest := DigestCardDocument(ImportMarkdown(md))

	// Render over a vivid cyan canvas with a deliberately clashing white theme.Background:
	// if paintDigestEllipsis painted any opaque fadeBG rectangle over the last line,
	// bright white pixels would leak onto the cyan backdrop.
	th := *ui.LightTheme()
	th.Background = s.RGB(255, 255, 255)
	th.Text = s.RGB(20, 20, 20)
	backdrop := s.RGB(0, 220, 240)

	tt := ui.NewTester(func() {
		ui.Themed(&th).Style(s.Width(220), s.Height(100), s.Background(backdrop), s.Padding(8)).Children(func() {
			CardDigestPreview(digest, Options{Theme: &th, FontSize: 12.5, LineHeight: 1.48}, 3*12.5*1.48)
		})
	}, 220, 100)
	tt.Frame()

	img := tt.Image()
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			px := img.RGBAAt(x, y)
			// Blending dark ink (20,20,20) over cyan (0,220,240) can never produce
			// high red channel (> 60); a leaked white fadeBG patch would have R > 180.
			if px.R > 60 {
				t.Fatalf("detected leaked opaque fade background pixel at (%d,%d): rgba=%+v", x, y, px)
			}
		}
	}
}

func TestEditorViewHeaderSlotScrollsWithBody(t *testing.T) {
	var paras []string
	for i := range 18 {
		paras = append(paras, strings.Repeat("正文内容段落用于验证顶部标题封面与正文一起滚动。", 2))
		_ = i
	}
	ed := FromOwnedDocument(ImportMarkdown(strings.Join(paras, "\n\n")))
	ed.SetReadOnly(true)
	th := *ui.LightTheme()

	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(320), s.Height(360)).Children(func() {
			View(ed, Options{
				Width:              320,
				Theme:              &th,
				FontSize:           13.5,
				LineHeight:         1.55,
				FullWidth:          true,
				CompactMargins:     true,
				HideHeader:         true,
				HideFrontmatter:    true,
				HideReadOnlyNotice: true,
				DisableFind:        true,
				Header: func() {
					ui.Box().Style(s.Height(140)).Label("测试头部槽位")
				},
				Footer: func() {
					ui.Box().Style(s.Height(40)).Label("测试底部槽位")
				},
			})
		})
	}, 320, 360)
	tt.Frame()
	tt.Frame()

	if len(ed.rows) == 0 {
		t.Fatal("expected laid-out rows")
	}
	if ed.rows[0].y < 145 {
		t.Fatalf("first body row y = %.1f, expected >= 145 below 140px Header slot", ed.rows[0].y)
	}
	hdrBefore, ok := tt.Find("测试头部槽位")
	if !ok {
		t.Fatal("missing header slot")
	}
	tt.Scroll(ui.Point{X: 160, Y: 70}, 0, 180)
	tt.Frame()
	if ed.Scroll.Y() <= 80 {
		t.Fatalf("expected wheel over Header slot to scroll editor view, got scrollY=%v", ed.Scroll.Y())
	}
	hdrAfter, ok := tt.Find("测试头部槽位")
	if !ok || hdrAfter.Y >= hdrBefore.Y-50 {
		t.Fatalf("expected Header slot to scroll upward with body: before=%+v after=%+v", hdrBefore, hdrAfter)
	}
}

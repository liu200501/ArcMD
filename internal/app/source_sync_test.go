package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

func TestExternalMarkdownModeRoundTrips(t *testing.T) {
	var raw strings.Builder
	for i := range 600 {
		// Character fractions and estimated pixel fractions diverge on
		// documents with uneven wrapping and many short formula lines.
		fmt.Fprintf(&raw, "## Section %d\n\n", i)
		if i%5 == 0 {
			raw.WriteString(strings.Repeat("一段很长的 **说明** 和公式 $x^2+y^2$。", 12))
			raw.WriteString("\n\n")
		}
		fmt.Fprintf(&raw, "Answer %d\n\n$$\nx = %d\n$$\n\n", i, i)
	}
	for _, split := range []bool{false, true} {
		t.Run(fmt.Sprintf("split=%v", split), func(t *testing.T) {
			a, tt := newExternalTestApp(t)
			a.prefs.SourceSplit = split
			if !a.openSystemFile(externalFile(t, "Answers.md", raw.String())) {
				t.Fatal("open external Markdown")
			}
			d := a.doc
			settle := func() { tt.Advance(400 * time.Millisecond); tt.Frame() }
			toggle := func() { tt.Key(ui.Cmd|ui.Shift, ui.KeyM); settle() }
			settle()
			d.ed.SetScrollYImmediate(d.ed.Scroll.MaxY() * .67)
			settle()
			richY, richBlock := d.ed.Scroll.Y(), d.ed.SourceAnchor().BlockID
			if richY < 10000 {
				t.Fatal("expected a deep reading position")
			}
			for pass := range 3 {
				toggle()
				line, _ := lineColAtRune(d.preview, d.sourceCaret)
				if y := d.sourceLines.Top(line-1) - d.sourceLines.ScrollY; y < -1 || y > d.sourceViewportH {
					t.Fatalf("mapped line %d is outside the source viewport at %.1f", line, y)
				}
				if pass == 1 {
					// Returning to the same line and offset should be equivalent
					// to an untouched view, even after real scroll events.
					r, ok := tt.Find("Markdown 源码视口")
					if !ok {
						t.Fatal("missing source viewport")
					}
					tt.Scroll(r.Center(), 0, 8)
					tt.Scroll(r.Center(), 0, -8)
					settle()
				}
				toggle()
				if d.ed.SourceAnchor().BlockID != richBlock || abs32Doc(d.ed.Scroll.Y()-richY) > 1 {
					t.Fatalf("untouched rich view drifted from %.1f to %.1f", richY, d.ed.Scroll.Y())
				}
			}
			toggle()
			r, ok := tt.Find("Markdown 源码视口")
			if !ok {
				t.Fatal("missing source viewport")
			}
			tt.Scroll(r.Center(), 0, -6500)
			settle()
			// Compare actual content on screen, not the pixel total MyGo
			// estimates for all the unmeasured paragraphs above it.
			line := d.sourceLines.At(d.sourceLines.ScrollY)
			top := d.sourceLines.Top(line) - d.sourceLines.ScrollY
			checkSource := func() {
				t.Helper()
				if got := d.sourceLines.Top(line) - d.sourceLines.ScrollY; abs32Doc(got-top) > 1 {
					t.Fatalf("source line %d moved from %.1f to %.1f", line, top, got)
				}
			}
			var previewRune int
			var previewTop float32
			if split {
				ed := d.sourcePreviewEd
				anchor := ed.SourceAnchor()
				previewRune = d.sourcePreviewMap.SourceOffset(ed.Doc, anchor)
				y, _, _ := ed.BlockBand(anchor.BlockID)
				previewTop = y - ed.Scroll.Y()
			}
			checkPreview := func() {
				t.Helper()
				if split {
					ed := d.sourcePreviewEd
					anchor, _, _ := d.sourcePreviewMap.AnchorAtRuneOffset(ed.Doc, previewRune)
					y, _, ok := ed.BlockBand(anchor.BlockID)
					if !ok || abs32Doc(y-ed.Scroll.Y()-previewTop) > 1 {
						t.Fatalf("preview block moved from %.1f to %.1f", previewTop, y-ed.Scroll.Y())
					}
				}
			}
			toggle()
			if abs32Doc(d.ed.Scroll.Y()-richY) < 1000 {
				t.Fatal("deliberate source scroll did not navigate the rich view")
			}
			toggle()
			checkSource()
			checkPreview()
			for range 2 {
				for range 2 {
					if err := tt.Click("分栏预览"); err != nil {
						t.Fatal(err)
					}
					settle()
				}
				checkSource()
				checkPreview()
			}
			if split {
				// Virtual pages consume mouse notches before they bubble to
				// the split pane. Scroll() alone only covers precise input.
				src, ok := tt.Find("Markdown 源码视口")
				if !ok {
					t.Fatal("missing source viewport")
				}
				prev, ok := tt.Find("文档")
				if !ok {
					t.Fatal("missing preview")
				}
				previewPoint := ui.Point{X: prev.Center().X, Y: src.Center().Y}
				for _, point := range []ui.Point{previewPoint, src.Center(), previewPoint} {
					from := d.sourceLines.At(d.sourceLines.ScrollY)
					offset := d.sourceLines.ScrollY - d.sourceLines.Top(from)
					y := d.sourcePreviewEd.Scroll.Y()
					for range 4 {
						tt.Wheel(point, 0, 99, false, 0)
						tt.Advance(40 * time.Millisecond)
					}
					settle()
					to := d.sourceLines.At(d.sourceLines.ScrollY)
					if to <= from || d.sourcePreviewEd.Scroll.Y() <= y {
						t.Fatalf("wheel at %v: source line %d -> %d, preview %.1f -> %.1f", point, from, to, y, d.sourcePreviewEd.Scroll.Y())
					}
					if point == src.Center() {
						distance := d.sourceLines.ScrollY - d.sourceLines.Top(from) - offset
						if abs32Doc(distance-4*99) > 1 {
							t.Fatalf("source wheel moved %.1f DIP after reflow, want 396", distance)
						}
					}
				}
			}
			// The old source position must not override new rich navigation.
			toggle()
			d.ed.SetScrollYImmediate(0)
			settle()
			toggle()
			if d.sourceLines.ScrollY > 1 {
				t.Fatalf("returning after rich navigation restored stale source Y %.1f", d.sourceLines.ScrollY)
			}
		})
	}
}

func TestSourceScrollAnchorsMonotonicAndInvertible(t *testing.T) {
	cases := []struct {
		name                           string
		pairs                          []contentAnchorPair
		srcVP, srcMax, prevVP, prevMax float32
	}{
		{
			name: "uniform_blocks",
			pairs: []contentAnchorPair{
				{14, 48}, {120, 160}, {320, 410}, {640, 820}, {1080, 1340}, {1600, 1920}, {2100, 2450},
			},
			srcVP: 800, srcMax: 1440, prevVP: 800, prevMax: 1790,
		},
		{
			name: "huge_image_in_preview",
			// Single source line (23px) maps to an 800px rendered image in preview.
			pairs: []contentAnchorPair{
				{14, 48}, {300, 340}, {400, 440}, {423, 1240}, {460, 1280}, {900, 1750}, {1500, 2350}, {2000, 2850},
			},
			srcVP: 800, srcMax: 1340, prevVP: 800, prevMax: 2190,
		},
		{
			name: "long_wrapped_raw_source_block",
			// 500px of raw source maps to a single 26px rendered line.
			pairs: []contentAnchorPair{
				{14, 48}, {300, 320}, {800, 346}, {1100, 680}, {1600, 1220}, {2100, 1740},
			},
			srcVP: 800, srcMax: 1440, prevVP: 800, prevMax: 1080,
		},
		{
			name: "narrow_stacked_different_viewports",
			pairs: []contentAnchorPair{
				{14, 48}, {250, 300}, {600, 740}, {1100, 1320}, {1700, 2000},
			},
			srcVP: 360, srcMax: 1480, prevVP: 320, prevMax: 1820,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			anchors := buildSourceScrollAnchors(tc.pairs, tc.srcVP, tc.srcMax, tc.prevVP, tc.prevMax)
			if len(anchors) < 2 {
				t.Fatalf("expected >= 2 anchors, got %+v", anchors)
			}
			if anchors[0].srcY != 0 || anchors[0].prevY != 0 {
				t.Fatalf("first anchor = %+v, want (0, 0)", anchors[0])
			}
			last := anchors[len(anchors)-1]
			if last.srcY != tc.srcMax || last.prevY != tc.prevMax {
				t.Fatalf("last anchor = %+v, want (%v, %v)", last, tc.srcMax, tc.prevMax)
			}
			for i := 1; i < len(anchors); i++ {
				if anchors[i].srcY <= anchors[i-1].srcY || anchors[i].prevY <= anchors[i-1].prevY {
					t.Fatalf("non-monotonic anchor %d: prev=%+v cur=%+v", i, anchors[i-1], anchors[i])
				}
			}

			prevMapped := float32(-1)
			for step := 0; step <= 100; step++ {
				s := tc.srcMax * float32(step) / 100
				p := interpSourceToPreview(anchors, s)
				if p < prevMapped-1e-4 {
					t.Fatalf("forward mapping moved backwards at s=%v: %v -> %v", s, prevMapped, p)
				}
				prevMapped = p
				back := interpPreviewToSource(anchors, p)
				if abs32Doc(back-s) > 0.05 {
					t.Fatalf("inverse mismatch at s=%v -> p=%v -> back=%v", s, p, back)
				}
			}
		})
	}

	// Unscrollable pane returns nil cleanly.
	if got := buildSourceScrollAnchors([]contentAnchorPair{{14, 48}}, 800, 0, 800, 500); got != nil {
		t.Fatalf("expected nil anchors when source cannot scroll, got %+v", got)
	}
}

func TestSourceSplitClicksAlignWrappedRows(t *testing.T) {
	before := strings.Repeat("Before.\n\n", 24)
	paragraph := strings.TrimSpace(strings.Repeat("words that wrap ", 28))
	raw := before + paragraph + "\n\n" + strings.Repeat("After.\n\n", 24)
	a, tt := newTestApp(t)
	tt.Resize(1160, 800)
	if err := vault.Write(root(a), "Wrapped.md", raw); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Wrapped.md")
	tt.Frame()
	a.toggleSource()
	d := a.doc
	a.toggleSourceSplit(d)
	settle(tt)

	src, ok := tt.Find("Markdown 源码视口")
	if !ok {
		t.Fatal("missing source viewport")
	}
	preview, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing rendered preview")
	}
	ed := d.sourcePreviewEd
	line := strings.Count(before, "\n")
	rows := d.sourceLines.Rows(line)
	if len(rows) < 7 {
		t.Fatalf("expected a paragraph with at least seven visual rows, got %d", len(rows))
	}
	blockID, _ := d.sourcePreviewMap.BlockAtRuneOffset(ed.Doc, len(before))
	leaf, ok := ed.Engine.LeafByID(blockID)
	if !ok || leaf.Block.Text() != paragraph {
		t.Fatal("could not find the wrapped paragraph in the preview")
	}
	rowY := func(row int) float32 {
		top := d.sourceLines.Top(line)
		height := (d.sourceLines.Top(line+1) - top) / float32(len(rows))
		return sourcePadTop + top + float32(row)*height
	}
	caretRect := func(column int) ui.Rect {
		at := leaf.Start + column
		r, _, ok := ed.BoundsForRange(ui.TextInputRange{Start: at, End: at})
		if !ok {
			t.Fatalf("missing preview caret at column %d", column)
		}
		return r
	}
	d.previewScroll.SetY(rowY(3) - 200)
	tt.Frame()
	tt.ClickAt(ui.Point{X: src.X + sourcePadLeft + 10, Y: src.Y + rowY(3) - d.previewScroll.Y() + 6})
	settle(tt)
	column := d.sourceCaret - len(before) // The fixture is ASCII.
	if column < rows[3] || column >= rows[4] {
		t.Fatalf("source click missed the fourth visual row: column %d, row starts %v", column, rows)
	}
	if delta := (caretRect(column).Y - ed.Scroll.Y()) - (rowY(3) - d.previewScroll.Y()); abs32Doc(delta) > 8 {
		t.Errorf("preview missed the clicked source row by %.1f DIP", delta)
	}

	r := caretRect(rows[5] + 2)
	ed.SetScrollYImmediate(r.Y - 300)
	tt.Frame()
	tt.ClickAt(ui.Point{X: preview.X + r.X + 1, Y: src.Y + r.Y - ed.Scroll.Y() + 6})
	settle(tt)
	column = d.sourceCaret - len(before)
	if column < rows[5] || column >= rows[6] {
		t.Fatalf("preview click mapped to column %d, want the sixth source row", column)
	}
	if delta := (rowY(5) - d.previewScroll.Y()) - (r.Y - ed.Scroll.Y()); abs32Doc(delta) > 8 {
		t.Errorf("source missed the clicked preview row by %.1f DIP", delta)
	}
}

func TestSourceSplitMathClickAlignsWithoutColumnDrift(t *testing.T) {
	// Force virtual layout so locating the formula changes the preview's
	// estimated height without moving the clicked source line.
	raw := strings.Repeat("Before.\n\n", 900) +
		"$$\n\\frac{a^2+b^2}{x^2+y^2} = 1\n$$\n\n" +
		"$$ x^2 + y^2 = z^2 $$\n\n" +
		strings.Repeat("After.\n\n", 24)
	a, tt := newTestApp(t)
	tt.Resize(1360, 820)
	if err := vault.Write(root(a), "Math.md", raw); err != nil {
		t.Fatal(err)
	}
	a.open("Math.md")
	a.toggleSource()
	d := a.doc
	a.toggleSourceSplit(d)
	settle(tt)
	src, ok := tt.Find("Markdown 源码视口")
	if !ok {
		t.Fatal("missing source viewport")
	}
	ed := d.sourcePreviewEd
	for _, needle := range []string{"\\frac", "$$ x^2"} {
		line := strings.Count(raw[:strings.Index(raw, needle)], "\n")
		id, _ := d.sourcePreviewMap.BlockAtRuneOffset(ed.Doc, runeOffsetAtLine(raw, line))
		if b := ed.Engine.BlockByID(id); b == nil || b.Kind != "math" {
			t.Fatalf("missing display math at line %d", line+1)
		}
		d.previewScroll.SetY(d.sourceLineScrollY(line, -200))
		ed.SetScrollYImmediate(0)
		settle(tt)
		rowY := sourcePadTop + d.sourceLines.Top(line) - d.sourceLines.ScrollY
		var aligned float32
		caret := -1
		for i, x := range []float32{6, 110, 50} {
			tt.ClickAt(ui.Point{X: src.X + sourcePadLeft + x, Y: src.Y + rowY + 6})
			for range 4 {
				tt.Frame()
			}
			if got, _ := lineColAtRune(raw, d.sourceCaret); got != line+1 || d.sourceCaret == caret || ed.FlashingBlock() != id {
				t.Fatalf("click %d did not move the caret on line %d and highlight its formula", i, line+1)
			}
			caret = d.sourceCaret
			if y := sourcePadTop + d.sourceLines.Top(line) - d.sourceLines.ScrollY; abs32Doc(y-rowY) > 1 {
				t.Fatalf("click moved source line %d from %.1f to %.1f", line+1, rowY, y)
			}
			if i == 0 {
				aligned = ed.Scroll.Y()
				y, ok := ed.LeafTopY(id)
				if !ok || abs32Doc(y-aligned-rowY) > 2 {
					t.Errorf("formula at %.1f, want source row at %.1f", y-aligned, rowY)
				}
			} else if abs32Doc(ed.Scroll.Y()-aligned) > 1 {
				t.Errorf("changing columns on line %d moved preview from %.1f to %.1f", line+1, aligned, ed.Scroll.Y())
			}
		}
	}
}

func issue172SampleMarkdown() string {
	var sb strings.Builder
	sb.WriteString("# 标题1\n\n")
	for i := 1; i <= 18; i++ {
		fmt.Fprintf(&sb, "第 %02d 段正文说明内容，用于模拟真实长文档的前半部分。\n\n", i)
	}
	sb.WriteString("## 标题2\n\n")
	for i := 1; i <= 10; i++ {
		fmt.Fprintf(&sb, "- 列表项 %02d\n", i)
	}
	// 23 consecutive blank lines matching issue #172 lines 50..72.
	sb.WriteString(strings.Repeat("\n", 24))
	sb.WriteString("[百度](https://www.baidu.com)\n\n\n\n\n")
	sb.WriteString("[按钮点击](# 标题1)\n\n\n\n\n")
	sb.WriteString("[跳转标题2](#标题2)\n\n\n\n")
	sb.WriteString("[跳转标题1](#标题1)\n")
	return sb.String()
}

// Issue #172: long document with 23 consecutive blank lines and link paragraphs
// at the bottom must stay aligned both when wheel-scrolling to the bottom and
// when clicking a line in either pane.
func TestSourceSplitIssue172BlankLinesAndBottomAlignment(t *testing.T) {
	raw := issue172SampleMarkdown()
	a, tt := newTestApp(t)
	tt.Resize(1400, 860)
	if err := vault.Write(root(a), "Issue172.md", raw); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Issue172.md")
	tt.Frame()

	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	if err := tt.Click("分栏预览"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}

	srcRect, ok := tt.Find("Markdown 源码视口")
	if !ok {
		t.Fatal("missing source viewport")
	}
	prevRect, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing rendered preview")
	}
	ed := a.doc.sourcePreviewEd

	// Locate target lines and rendered blocks for the 4 trailing links.
	findLine := func(needle string) int {
		idx := strings.Index(raw, needle)
		if idx < 0 {
			t.Fatalf("missing %q in sample", needle)
		}
		return strings.Count(raw[:idx], "\n")
	}
	findBlock := func(needle string) *model.Block {
		for _, b := range ed.Doc.Blocks {
			if strings.Contains(b.Text(), needle) {
				return b
			}
		}
		t.Fatalf("missing rendered block %q", needle)
		return nil
	}

	btnLine := findLine("[按钮点击](# 标题1)")
	jump1Line := findLine("[跳转标题1](#标题1)")
	h2Line := findLine("## 标题2")
	btnBlk := findBlock("[按钮点击](# 标题1)")
	jump1Blk := findBlock("跳转标题1")
	h2Blk := findBlock("标题2")

	// 1. Wheel-scroll the Source pane all the way to the bottom -> Preview must
	// follow smoothly to its bottom with aligned trailing blocks. Track the best
	// alignment of "## 标题2" as it passes through the viewport eye-line.
	srcPt := ui.Point{X: srcRect.X + srcRect.W/2, Y: srcRect.Y + srcRect.H/2}
	prevYBefore := ed.Scroll.Y()
	bestH2Diff := float32(9999)
	h2Top, ok := ed.BlockAnchorY(h2Blk.ID)
	if !ok {
		t.Fatal("missing block anchor Y for 标题2")
	}
	for range 30 {
		tt.Scroll(srcPt, 0, 120)
		tt.Frame()
		if ed.Scroll.Y() < prevYBefore-1 {
			t.Fatalf("preview scrolled backwards while wheeling source down: %v -> %v", prevYBefore, ed.Scroll.Y())
		}
		prevYBefore = ed.Scroll.Y()
		srcH2Screen := sourcePadTop + a.doc.sourceLines.Top(h2Line) - a.doc.previewScroll.Y()
		prevH2Screen := h2Top - ed.Scroll.Y()
		if srcH2Screen >= 80 && srcH2Screen <= srcRect.H-80 {
			if d := abs32Doc(prevH2Screen - srcH2Screen); d < bestH2Diff {
				bestH2Diff = d
			}
		}
	}
	for range 3 {
		tt.Frame()
	}
	if bestH2Diff > 16 {
		t.Fatalf("heading 标题2 never aligned near eye-line during mid-scroll: best diff=%v DIP", bestH2Diff)
	}

	_, prevMax, _, _, _ := ed.ScrollMetrics()
	if prevMax <= 0 {
		t.Fatalf("expected scrollable preview, got prevMax=%v", prevMax)
	}
	if abs32Doc(ed.Scroll.Y()-prevMax) > 4 {
		t.Fatalf("wheeling source to bottom left preview short of bottom: scrollY=%v prevMax=%v", ed.Scroll.Y(), prevMax)
	}

	// Compare horizontal screen Y of the trailing block [跳转标题1] on both sides.
	jump1Top, _, ok := ed.BlockBand(jump1Blk.ID)
	if !ok {
		t.Fatal("missing block band for 跳转标题1")
	}
	srcJump1ScreenY := sourcePadTop + a.doc.sourceLines.Top(jump1Line) - a.doc.previewScroll.Y()
	prevJump1ScreenY := jump1Top - ed.Scroll.Y()
	if diff := abs32Doc(prevJump1ScreenY - srcJump1ScreenY); diff > 32 {
		t.Fatalf("bottom trailing block misaligned by %v DIP (source screenY=%v, preview screenY=%v)", diff, srcJump1ScreenY, prevJump1ScreenY)
	}

	// 2. Click on [按钮点击](# 标题1) in Source -> rendered block aligns to the exact
	// same horizontal screen Y and flashes.
	clickSrcY := srcRect.Y + sourcePadTop + a.doc.sourceLines.Top(btnLine) - a.doc.previewScroll.Y() + 6
	tt.ClickAt(ui.Point{X: srcRect.X + 60, Y: clickSrcY})
	for range 4 {
		tt.Frame()
	}
	btnTop, _, ok := ed.BlockBand(btnBlk.ID)
	if !ok {
		t.Fatal("missing block band for [按钮点击]")
	}
	srcBtnScreenY := sourcePadTop + a.doc.sourceLines.Top(btnLine) - a.doc.previewScroll.Y()
	prevBtnScreenY := btnTop - ed.Scroll.Y()
	if diff := abs32Doc(prevBtnScreenY - srcBtnScreenY); diff > 8 {
		t.Fatalf("clicking [按钮点击] misaligned preview by %v DIP (source=%v preview=%v)", diff, srcBtnScreenY, prevBtnScreenY)
	}
	if ed.FlashingBlock() != btnBlk.ID {
		t.Fatalf("expected [按钮点击] block to flash, got %q", ed.FlashingBlock())
	}

	// 3. Wheel-scroll the Preview pane back up to the top -> Source follows
	// smoothly back to 0 without bouncing. Note that "文档" is the inner surface
	// (full document height), so pick a point inside the visible viewport band.
	prevPt := ui.Point{X: prevRect.X + prevRect.W/2, Y: srcRect.Y + srcRect.H/2}
	srcYBefore := a.doc.previewScroll.Y()
	for range 35 {
		tt.Scroll(prevPt, 0, -120)
		tt.Frame()
		if a.doc.previewScroll.Y() > srcYBefore+1 {
			t.Fatalf("source scrolled backwards while wheeling preview up: %v -> %v", srcYBefore, a.doc.previewScroll.Y())
		}
		srcYBefore = a.doc.previewScroll.Y()
	}
	for range 3 {
		tt.Frame()
	}
	if a.doc.previewScroll.Y() > 2 || ed.Scroll.Y() > 2 {
		t.Fatalf("wheeling preview back to top did not return both panes to 0: src=%v prev=%v", a.doc.previewScroll.Y(), ed.Scroll.Y())
	}
}

func TestSourceSplitBidirectionalWheelSyncSwapAndStacked(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("---\ntitle: Sync Test\n---\n\n# Heading 1\n\n")
	for i := 1; i <= 10; i++ {
		fmt.Fprintf(&sb, "## Section %02d\n\nParagraph text for section %02d with enough words to lay out cleanly.\n\n", i, i)
		if i == 3 {
			sb.WriteString("| Col A | Col B |\n| --- | --- |\n| r1a | r1b |\n| r2a | r2b |\n| r3a | r3b |\n\n")
		}
		if i == 6 {
			sb.WriteString("```go\nfunc alpha() {\n    for i := 0; i < 10; i++ {\n        println(i)\n    }\n}\n```\n\n")
		}
	}
	raw := sb.String()

	a, tt := newTestApp(t)
	tt.Resize(1320, 800)
	if err := vault.Write(root(a), "SyncMix.md", raw); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("SyncMix.md")
	tt.Frame()

	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	if err := tt.Click("分栏预览"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("对调左右"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}

	ed := a.doc.sourcePreviewEd
	srcRect, ok := tt.Find("Markdown 源码视口")
	if !ok {
		t.Fatal("missing source viewport")
	}
	prevRect, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing preview")
	}

	// Wheel down in swapped Source (left) -> Preview (right) scrolls in lockstep.
	srcPt := ui.Point{X: srcRect.X + srcRect.W/2, Y: srcRect.Y + srcRect.H/2}
	for range 6 {
		tt.Scroll(srcPt, 0, 100)
		tt.Frame()
	}
	tt.Frame()
	if a.doc.previewScroll.Y() <= 100 || ed.Scroll.Y() <= 100 {
		t.Fatalf("swapped source wheel did not scroll both panes: src=%v prev=%v", a.doc.previewScroll.Y(), ed.Scroll.Y())
	}

	// Now wheel down in Preview (right) -> Source (left) advances further cleanly.
	srcMid := a.doc.previewScroll.Y()
	prevPt := ui.Point{X: prevRect.X + prevRect.W/2, Y: srcRect.Y + srcRect.H/2}
	for range 5 {
		tt.Scroll(prevPt, 0, 100)
		tt.Frame()
	}
	tt.Frame()
	if a.doc.previewScroll.Y() <= srcMid+50 {
		t.Fatalf("wheeling preview did not advance source past %v: got %v", srcMid, a.doc.previewScroll.Y())
	}

	// Narrow stacked layout also stays bidirectionally synced.
	tt.Resize(520, 740)
	for range 3 {
		tt.Frame()
	}
	srcNarrow, ok := tt.Find("Markdown 源码视口")
	if !ok {
		t.Fatal("missing stacked source viewport")
	}
	prevNarrowPt := ui.Point{X: srcNarrow.X + srcNarrow.W/2, Y: srcNarrow.Y + srcNarrow.H + 80}
	for range 12 {
		tt.Scroll(prevNarrowPt, 0, -120)
		tt.Frame()
	}
	tt.Frame()
	if a.doc.previewScroll.Y() >= srcMid {
		t.Fatalf("wheeling stacked preview up did not scroll source up: before=%v now=%v", srcMid, a.doc.previewScroll.Y())
	}
}

func TestSourceSplitInitialOpenAlignsToScrolledSourceAndTyping(t *testing.T) {
	raw := issue172SampleMarkdown()
	a, tt := newTestApp(t)
	tt.Resize(1360, 840)
	if err := vault.Write(root(a), "OpenScrolled.md", raw); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("OpenScrolled.md")
	tt.Frame()

	// Enter pure source mode, keep caret at line 1, wheel-scroll down partway.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	for range 3 {
		tt.Frame()
	}
	srcRect, ok := tt.Find("Markdown 源码视口")
	if !ok {
		t.Fatal("missing source viewport")
	}
	srcPt := ui.Point{X: srcRect.X + srcRect.W/2, Y: srcRect.Y + srcRect.H/2}
	for range 10 {
		tt.Scroll(srcPt, 0, 100)
		tt.Frame()
	}
	if a.doc.previewScroll.Y() < 400 {
		t.Fatalf("expected source scrolled >= 400, got %v", a.doc.previewScroll.Y())
	}

	// Opening split preview while scrolled away from caret must align preview
	// to the visible source viewport instead of resetting preview to top (0).
	if err := tt.Click("分栏预览"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}
	if a.doc.sourcePreviewEd == nil || a.doc.sourcePreviewEd.Scroll.Y() < 200 {
		t.Fatalf("opening split preview while scrolled did not align preview: scrollY=%v", a.doc.sourcePreviewEd.Scroll.Y())
	}

	// Click a visible line in source, insert several blank lines + a new marker
	// paragraph, and verify preview aligns the new paragraph horizontally.
	srcRect, _ = tt.Find("Markdown 源码视口")
	tt.ClickAt(ui.Point{X: srcRect.X + 80, Y: srcRect.Y + 260})
	tt.Frame()
	tt.Type("\n\n\n\nSplitTypedAnchor")
	tt.Frame()
	tt.Advance(sourcePreviewDebounce + 40*time.Millisecond)
	for range 3 {
		tt.Frame()
	}
	ed := a.doc.sourcePreviewEd
	var typedBlk *model.Block
	for _, b := range ed.Doc.Blocks {
		if strings.Contains(b.Text(), "SplitTypedAnchor") {
			typedBlk = b
			break
		}
	}
	if typedBlk == nil {
		t.Fatal("typed marker paragraph did not sync into preview")
	}
	typedTop, _, ok := ed.BlockBand(typedBlk.ID)
	if !ok {
		t.Fatal("missing block band for typed paragraph")
	}
	curLine, _ := lineColAtRune(a.doc.preview, a.doc.sourceCaret)
	srcScreenY := sourcePadTop + a.doc.sourceLines.Top(max(0, curLine-1)) - a.doc.previewScroll.Y()
	prevScreenY := typedTop - ed.Scroll.Y()
	if diff := abs32Doc(prevScreenY - srcScreenY); diff > 16 {
		t.Fatalf("typed paragraph misaligned by %v DIP (source=%v preview=%v)", diff, srcScreenY, prevScreenY)
	}
}

func TestSourceSplitIssue172Snapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render issue #172 alignment snapshots")
	raw := issue172SampleMarkdown()
	a, tt := newTestApp(t)
	tt.Resize(1400, 860)
	tt.SetDark(true)
	if err := vault.Write(root(a), "Issue172.md", raw); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Issue172.md")
	tt.Frame()

	a.toggleSource()
	a.toggleSourceSplit(a.doc)
	for range 4 {
		tt.Frame()
	}
	srcRect, ok := tt.Find("Markdown 源码视口")
	if !ok {
		t.Fatal("missing source viewport")
	}
	srcPt := ui.Point{X: srcRect.X + srcRect.W/2, Y: srcRect.Y + srcRect.H/2}
	for range 30 {
		tt.Scroll(srcPt, 0, 120)
		tt.Frame()
	}
	btnLine := strings.Count(raw[:strings.Index(raw, "[按钮点击](# 标题1)")], "\n")
	clickSrcY := srcRect.Y + sourcePadTop + a.doc.sourceLines.Top(btnLine) - a.doc.previewScroll.Y() + 6
	tt.ClickAt(ui.Point{X: srcRect.X + 60, Y: clickSrcY})
	for range 3 {
		tt.Frame()
	}
	writePNG(t, filepath.Join(dir, "issue172-aligned-dark.png"), tt.Image())
}

// Regression test for real-machine TC2: clicking a specific table cell (Row 2),
// a heading, or an inner code line in either pane must align that exact row or
// line horizontally across both panes instead of aligning to the outer block top.
func TestSourceSplitTableAndCodeClickExactAlignment(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("# Mixed Alignment Test\n\n")
	for i := 1; i <= 6; i++ {
		fmt.Fprintf(&sb, "## Section %02d\n\nBody paragraph %02d with enough text to occupy vertical room.\n\n", i, i)
		if i == 3 {
			sb.WriteString("> [!NOTE]\n> Callout detail line one.\n> Callout detail line two.\n\n")
			sb.WriteString("| Col A | Col B | Col C |\n| --- | --- | --- |\n| Row 1 | Val 1 | Info 1 |\n| Row 2 | Val 2 | Info 2 |\n| Row 3 | Val 3 | Info 3 |\n| Row 4 | Val 4 | Info 4 |\n\n")
		}
		if i == 4 {
			sb.WriteString("```go\nfunc compute(n int) int {\n    sum := 0\n    for i := 0; i < n; i++ {\n        sum += i\n    }\n    return sum\n}\n```\n\n")
		}
	}
	for i := 7; i <= 14; i++ {
		fmt.Fprintf(&sb, "## Section %02d\n\nTrailing body paragraph %02d providing ample scroll room below.\n\n", i, i)
	}
	raw := sb.String()

	a, tt := newTestApp(t)
	tt.Resize(1360, 820)
	if err := vault.Write(root(a), "TableCodeSync.md", raw); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("TableCodeSync.md")
	tt.Frame()

	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	if err := tt.Click("分栏预览"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("对调左右"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}

	ed := a.doc.sourcePreviewEd
	srcRect, ok := tt.Find("Markdown 源码视口")
	if !ok {
		t.Fatal("missing source viewport")
	}
	prevRect, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing preview")
	}

	var sec3Blk, tblBlk, codeBlk *model.Block
	for _, b := range ed.Doc.Blocks {
		switch {
		case b.Kind == "heading" && strings.Contains(b.Text(), "Section 03"):
			sec3Blk = b
		case b.Kind == "table":
			tblBlk = b
		case b.Kind == "code":
			codeBlk = b
		}
	}
	if sec3Blk == nil || tblBlk == nil || codeBlk == nil {
		t.Fatalf("missing target blocks: sec3=%v tbl=%v code=%v", sec3Blk, tblBlk, codeBlk)
	}

	findLine := func(needle string) int {
		idx := strings.Index(raw, needle)
		if idx < 0 {
			t.Fatalf("missing %q in raw", needle)
		}
		return strings.Count(raw[:idx], "\n")
	}

	// Scroll down gradually until the table's Row 2 cell sits comfortably inside
	// the middle of the rendered viewport.
	row2Cell := tblBlk.Children[2].Children[0]
	row2Leaf, ok := ed.Engine.LeafByID(row2Cell.ID)
	if !ok {
		t.Fatal("missing Row 2 cell leaf")
	}
	row2Rect, _, ok := ed.BoundsForRange(ui.TextInputRange{Start: row2Leaf.Start, End: row2Leaf.Start})
	if !ok {
		t.Fatal("BoundsForRange failed for Row 2 cell")
	}
	srcPt := ui.Point{X: srcRect.X + srcRect.W/2, Y: srcRect.Y + srcRect.H/2}
	for range 20 {
		if screenY := row2Rect.Y - ed.Scroll.Y(); screenY >= 140 && screenY <= srcRect.H-180 {
			break
		}
		tt.Scroll(srcPt, 0, 80)
		tt.Frame()
	}
	tt.Frame()
	if screenY := row2Rect.Y - ed.Scroll.Y(); screenY < 100 || screenY > srcRect.H-100 {
		t.Fatalf("precondition failed: Row 2 not in visible band (row2Y=%v scrollY=%v vpH=%v)", row2Rect.Y, ed.Scroll.Y(), srcRect.H)
	}

	// 1. Preview -> Source: click "Row 2" cell inside the rendered table.
	prevClickY := srcRect.Y + (row2Rect.Y - ed.Scroll.Y()) + 8
	tt.ClickAt(ui.Point{X: prevRect.X + row2Rect.X + 12, Y: prevClickY})
	for range 4 {
		tt.Frame()
	}

	row2Line := findLine("| Row 2 |")
	gotLine, _ := lineColAtRune(a.doc.preview, a.doc.sourceCaret)
	if gotLine != row2Line+1 {
		t.Fatalf("clicking Row 2 cell landed source caret on line %d, want %d", gotLine, row2Line+1)
	}
	srcRow2ScreenY := sourcePadTop + a.doc.sourceLines.Top(row2Line) - a.doc.previewScroll.Y()
	prevRow2ScreenY := row2Rect.Y - ed.Scroll.Y()
	if diff := abs32Doc(prevRow2ScreenY - srcRow2ScreenY); diff > 8 {
		t.Fatalf("clicking table Row 2 misaligned source by %v DIP (source=%v preview=%v)", diff, srcRow2ScreenY, prevRow2ScreenY)
	}

	// 2. Source -> Preview: click "| Row 3 |" in Source and verify Preview aligns Row 3 cell.
	row3Line := findLine("| Row 3 |")
	row3Cell := tblBlk.Children[3].Children[0]
	row3Leaf, _ := ed.Engine.LeafByID(row3Cell.ID)
	row3Rect, _, _ := ed.BoundsForRange(ui.TextInputRange{Start: row3Leaf.Start, End: row3Leaf.Start})
	clickSrcRow3Y := srcRect.Y + sourcePadTop + a.doc.sourceLines.Top(row3Line) - a.doc.previewScroll.Y() + 6
	tt.ClickAt(ui.Point{X: srcRect.X + 50, Y: clickSrcRow3Y})
	for range 4 {
		tt.Frame()
	}
	srcRow3ScreenY := sourcePadTop + a.doc.sourceLines.Top(row3Line) - a.doc.previewScroll.Y()
	prevRow3ScreenY := row3Rect.Y - ed.Scroll.Y()
	if diff := abs32Doc(prevRow3ScreenY - srcRow3ScreenY); diff > 8 {
		t.Fatalf("clicking source | Row 3 | misaligned preview by %v DIP (source=%v preview=%v)", diff, srcRow3ScreenY, prevRow3ScreenY)
	}

	// 3. Preview -> Source: click "## Section 03" heading and verify heading text top aligns within <= 8 DIP.
	sec3Leaf, _ := ed.Engine.LeafByID(sec3Blk.ID)
	sec3Rect, _, _ := ed.BoundsForRange(ui.TextInputRange{Start: sec3Leaf.Start, End: sec3Leaf.Start})
	tt.ClickAt(ui.Point{X: prevRect.X + sec3Rect.X + 24, Y: srcRect.Y + (sec3Rect.Y - ed.Scroll.Y()) + 8})
	for range 4 {
		tt.Frame()
	}
	sec3Line := findLine("## Section 03")
	srcSec3ScreenY := sourcePadTop + a.doc.sourceLines.Top(sec3Line) - a.doc.previewScroll.Y()
	prevSec3ScreenY := sec3Rect.Y - ed.Scroll.Y()
	if diff := abs32Doc(prevSec3ScreenY - srcSec3ScreenY); diff > 8 {
		t.Fatalf("clicking Section 03 heading misaligned source by %v DIP (source=%v preview=%v)", diff, srcSec3ScreenY, prevSec3ScreenY)
	}

	// 4. Scroll down until the code block's "sum += i" line is in view, then test
	// both Preview -> Source and Source -> Preview click alignment on that inner line.
	codeLeaf, _ := ed.Engine.LeafByID(codeBlk.ID)
	sumRelOff := model.Len(codeBlk.Text()[:strings.Index(codeBlk.Text(), "sum += i")])
	sumRect, _, ok := ed.BoundsForRange(ui.TextInputRange{Start: codeLeaf.Start + sumRelOff, End: codeLeaf.Start + sumRelOff})
	if !ok {
		t.Fatal("BoundsForRange failed for code line")
	}
	for range 20 {
		if screenY := sumRect.Y - ed.Scroll.Y(); screenY >= 140 && screenY <= srcRect.H-180 {
			break
		}
		tt.Scroll(srcPt, 0, 80)
		tt.Frame()
	}
	tt.Frame()
	tt.ClickAt(ui.Point{X: prevRect.X + sumRect.X + 12, Y: srcRect.Y + (sumRect.Y - ed.Scroll.Y()) + 6})
	for range 4 {
		tt.Frame()
	}
	sumLine := findLine("sum += i")
	srcSumScreenY := sourcePadTop + a.doc.sourceLines.Top(sumLine) - a.doc.previewScroll.Y()
	prevSumScreenY := sumRect.Y - ed.Scroll.Y()
	if diff := abs32Doc(prevSumScreenY - srcSumScreenY); diff > 8 {
		t.Fatalf("clicking rendered code line 'sum += i' misaligned source by %v DIP (source=%v preview=%v)", diff, srcSumScreenY, prevSumScreenY)
	}
	// Now click "return sum" in Source -> Preview aligns that inner code line.
	retLine := findLine("return sum")
	retRelOff := model.Len(codeBlk.Text()[:strings.Index(codeBlk.Text(), "return sum")])
	retRect, _, _ := ed.BoundsForRange(ui.TextInputRange{Start: codeLeaf.Start + retRelOff, End: codeLeaf.Start + retRelOff})
	tt.ClickAt(ui.Point{X: srcRect.X + 50, Y: srcRect.Y + sourcePadTop + a.doc.sourceLines.Top(retLine) - a.doc.previewScroll.Y() + 6})
	for range 4 {
		tt.Frame()
	}
	srcRetScreenY := sourcePadTop + a.doc.sourceLines.Top(retLine) - a.doc.previewScroll.Y()
	prevRetScreenY := retRect.Y - ed.Scroll.Y()
	if diff := abs32Doc(prevRetScreenY - srcRetScreenY); diff > 8 {
		t.Fatalf("clicking source code line 'return sum' misaligned preview by %v DIP (source=%v preview=%v)", diff, srcRetScreenY, prevRetScreenY)
	}
	if _, ok := ed.AnchorContentY(editor.SourceAnchor{BlockID: codeBlk.ID, LeafID: codeBlk.ID, UTF16Off: sumRelOff, FromCaret: true}); !ok {
		t.Fatal("AnchorContentY unexpectedly returned false for code leaf")
	}
}

// Regression test for detaching a scrolled split-preview document into a new
// window ("在新窗口中打开当前文档") and narrowing that window into stacked mode:
// source scroll must stay aligned with preview from the first frames and survive
// window resize without snapping back to line 1.
func TestSourceSplitDetachedWindowPreservesScrollAndAlignment(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("# Detached Window Sync\n\n")
	for i := 1; i <= 18; i++ {
		fmt.Fprintf(&sb, "## Section %02d\n\nDetailed paragraph text for section %02d in detached window test.\n\n", i, i)
	}
	raw := sb.String()

	a, tt := newTestApp(t)
	tt.Resize(1360, 840)
	if err := vault.Write(root(a), "DetachedSplit.md", raw); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("DetachedSplit.md")
	tt.Frame()

	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	if err := tt.Click("分栏预览"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}

	// Scroll down in the main window using the wheel (leaving sourceScrollLeader armed).
	srcRect, ok := tt.Find("Markdown 源码视口")
	if !ok {
		t.Fatal("missing source viewport")
	}
	srcPt := ui.Point{X: srcRect.X + srcRect.W/2, Y: srcRect.Y + srcRect.H/2}
	for range 8 {
		tt.Scroll(srcPt, 0, 120)
		tt.Frame()
	}
	tt.Frame()

	moved := a.doc
	if moved.previewScroll.Y() < 300 || moved.sourcePreviewEd.Scroll.Y() < 300 {
		t.Fatalf("precondition failed: expected both panes scrolled >= 300, got src=%v prev=%v", moved.previewScroll.Y(), moved.sourcePreviewEd.Scroll.Y())
	}

	var made []*fakeWindow
	a.newWindow = func(title string, view func(), close func() bool) windowHandle {
		w := &fakeWindow{title: title, view: view, close: close}
		made = append(made, w)
		return w
	}
	a.openInWindow(a.state.ActiveSpace(), "DetachedSplit.md")
	tt.Frame()
	if len(made) != 1 {
		t.Fatalf("expected 1 detached window, got %d", len(made))
	}

	// Mount detached window at a narrower/shorter size (900x760) without scrolling.
	// Also put source caret mid-document before detaching and trigger a model
	// update after mount to verify the fresh TextAreaBase keeps both caret and scroll.
	midCaretByte := strings.Index(raw, "## Section 12")
	if midCaretByte > 0 {
		moved.sourceActiveSide = sourceSideCode
		moved.sourceCaret = len([]rune(raw[:midCaretByte]))
		moved.sourceSelStart = moved.sourceCaret
		moved.sourceSelEnd = moved.sourceCaret
		moved.sourcePreviewLine = 1 + strings.Count(raw[:midCaretByte], "\n")
	}
	wantCaret := moved.sourceCaret
	wt := ui.NewTester(made[0].view, 900, 760)
	for range 4 {
		wt.Frame()
	}
	a.modelChanged()
	wt.Frame()
	wt.Frame()
	if moved.sourceCaret != wantCaret {
		t.Fatalf("detached window reset source caret from %d to %d", wantCaret, moved.sourceCaret)
	}
	if moved.previewScroll.Y() < 200 {
		t.Fatalf("detached window reset source scroll to %v (preview=%v)", moved.previewScroll.Y(), moved.sourcePreviewEd.Scroll.Y())
	}
	if moved.sourcePreviewEd.Scroll.Y() < 200 {
		t.Fatalf("detached window reset preview scroll to %v", moved.sourcePreviewEd.Scroll.Y())
	}

	// Verify the section visible near the middle of the detached preview is also
	// aligned in the detached source pane before any user scroll.
	ed := moved.sourcePreviewEd
	prevScrollY, _, prevVP, _, _ := ed.ScrollMetrics()
	midY := prevScrollY + prevVP*0.45
	var midBlk *model.Block
	var midTop float32
	bestDist := float32(9999)
	for _, b := range ed.Doc.Blocks {
		if b.Kind != "heading" {
			continue
		}
		if top, ok := ed.BlockAnchorY(b.ID); ok {
			if dist := abs32Doc(top - midY); dist < bestDist {
				bestDist = dist
				midBlk = b
				midTop = top
			}
		}
	}
	if midBlk == nil {
		t.Fatal("failed to locate mid-screen heading in detached window")
	}
	midIdx := strings.Index(raw, "## "+midBlk.Text())
	if midIdx < 0 {
		t.Fatalf("missing heading %q in raw", midBlk.Text())
	}
	midLine := strings.Count(raw[:midIdx], "\n")
	srcMidScreen := sourcePadTop + moved.sourceLines.Top(midLine) - moved.previewScroll.Y()
	prevMidScreen := midTop - ed.Scroll.Y()
	mappedSrc, mappedOK := a.mapPreviewScrollToSource(moved, ed.Scroll.Y())
	if diff := abs32Doc(prevMidScreen - srcMidScreen); diff > 36 {
		t.Fatalf("detached window opened misaligned on %q by %v DIP (source=%v preview=%v, srcScroll=%v mappedSrc=%v(%v) prevScroll=%v linesH=%v srcVP=%v)",
			midBlk.Text(), diff, srcMidScreen, prevMidScreen, moved.previewScroll.Y(), mappedSrc, mappedOK, ed.Scroll.Y(), moved.sourceLines.Height(), moved.sourceViewportH)
	}

	// Narrow detached window to 480x740 (triggers stacked layout): resize must NOT
	// remount or wipe source scroll, and bidirectional wheel sync must work.
	wt.Resize(480, 740)
	for range 4 {
		wt.Frame()
	}
	if moved.previewScroll.Y() < 100 {
		t.Fatalf("narrowing detached window to stacked layout reset source scroll to %v", moved.previewScroll.Y())
	}
	srcNarrow, ok := wt.Find("Markdown 源码视口")
	if !ok {
		t.Fatal("missing stacked source viewport in detached window")
	}
	if srcNarrow.W < 360 {
		t.Fatalf("expected stacked full-width source viewport at 480 DIP, got rect=%+v", srcNarrow)
	}
	beforeWheel := ed.Scroll.Y()
	wt.Scroll(ui.Point{X: srcNarrow.X + srcNarrow.W/2, Y: srcNarrow.Y + srcNarrow.H/2}, 0, -120)
	wt.Frame()
	wt.Scroll(ui.Point{X: srcNarrow.X + srcNarrow.W/2, Y: srcNarrow.Y + srcNarrow.H/2}, 0, -120)
	for range 3 {
		wt.Frame()
	}
	if ed.Scroll.Y() >= beforeWheel-10 {
		t.Fatalf("wheeling source up in stacked detached window did not scroll preview up: %v -> %v", beforeWheel, ed.Scroll.Y())
	}
}

// Regression test for real-machine T2: dragging the split divider after wheel
// scrolling (when sourceScrollLeader is still armed) must immediately re-align
// both panes as wrapping changes, and the next wheel notch must not jump backwards.
func TestSourceSplitDividerDragAfterWheelKeepsAlignment(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("# Divider Drag Sync\n\n")
	for i := 1; i <= 16; i++ {
		fmt.Fprintf(&sb, "## Section %02d\n\nThis paragraph for section %02d is intentionally long enough to wrap onto extra source lines when the source pane is narrowed by dragging the split divider.\n\n", i, i)
	}
	raw := sb.String()

	a, tt := newTestApp(t)
	tt.Resize(1240, 800)
	if err := vault.Write(root(a), "DividerDrag.md", raw); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("DividerDrag.md")
	tt.Frame()

	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	if err := tt.Click("分栏预览"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("对调左右"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}

	ed := a.doc.sourcePreviewEd
	srcRect, ok := tt.Find("Markdown 源码视口")
	if !ok {
		t.Fatal("missing source viewport")
	}
	srcPt := ui.Point{X: srcRect.X + srcRect.W/2, Y: srcRect.Y + srcRect.H/2}
	for range 7 {
		tt.Scroll(srcPt, 0, 120)
		tt.Frame()
	}
	tt.Frame()
	if a.doc.sourceScrollLeader != sourceScrollCode {
		t.Fatalf("expected sourceScrollLeader=sourceScrollCode after wheel, got %v", a.doc.sourceScrollLeader)
	}
	linesHBefore := a.doc.sourceLines.Height()

	// Drag the split divider leftward to narrow the left (source) pane so lines wrap more.
	divRect, ok := tt.Find("调整分栏大小")
	if !ok {
		t.Fatal("missing split divider")
	}
	from := ui.Point{X: divRect.X + divRect.W/2, Y: divRect.Y + divRect.H/2}
	to := ui.Point{X: from.X - 180, Y: from.Y}
	tt.Drag(from, to)
	for range 5 {
		tt.Frame()
	}
	if a.doc.sourceLines.Height() <= linesHBefore+40 {
		t.Fatalf("expected narrowing source pane to increase wrapped height: before=%v after=%v", linesHBefore, a.doc.sourceLines.Height())
	}

	// Without any scroll after dragging the divider, source scroll must have
	// converged onto the exact post-reflow anchor curve and kept the heading near
	// the reference eye-line aligned across both panes.
	prevScrollY, prevMax, prevVP, _, _ := ed.ScrollMetrics()
	mappedSrc, ok := a.mapPreviewScrollToSource(a.doc, prevScrollY)
	if !ok {
		t.Fatal("mapPreviewScrollToSource failed after divider drag")
	}
	if diff := abs32Doc(a.doc.previewScroll.Y() - mappedSrc); diff > 4 {
		t.Fatalf("divider drag left source scroll off post-reflow anchor curve by %v DIP (got=%v want=%v prevScroll=%v)",
			diff, a.doc.previewScroll.Y(), mappedSrc, prevScrollY)
	}
	eyeFrac := min(max(prevScrollY/max(1, prevMax), 0), 1)
	eyeY := prevScrollY + prevVP*eyeFrac
	var eyeBlk *model.Block
	var eyeTop float32
	bestDist := float32(9999)
	for _, b := range ed.Doc.Blocks {
		if b.Kind != "heading" {
			continue
		}
		if top, ok := ed.BlockAnchorY(b.ID); ok {
			if dist := abs32Doc(top - eyeY); dist < bestDist {
				bestDist = dist
				eyeBlk = b
				eyeTop = top
			}
		}
	}
	if eyeBlk == nil {
		t.Fatal("missing eye-line heading after divider drag")
	}
	eyeIdx := strings.Index(raw, "## "+eyeBlk.Text())
	eyeLine := strings.Count(raw[:eyeIdx], "\n")
	srcEyeScreen := sourcePadTop + a.doc.sourceLines.Top(eyeLine) - a.doc.previewScroll.Y()
	prevEyeScreen := eyeTop - ed.Scroll.Y()
	if diff := abs32Doc(prevEyeScreen - srcEyeScreen); diff > 24 {
		t.Fatalf("divider drag misaligned eye-line heading %q by %v DIP (source=%v preview=%v, srcScroll=%v prevScroll=%v)",
			eyeBlk.Text(), diff, srcEyeScreen, prevEyeScreen, a.doc.previewScroll.Y(), ed.Scroll.Y())
	}

	// Next downward wheel notch in Source must advance Preview monotonically without jumping back.
	prevBeforeWheel := ed.Scroll.Y()
	srcRectAfter, _ := tt.Find("Markdown 源码视口")
	tt.Scroll(ui.Point{X: srcRectAfter.X + srcRectAfter.W/2, Y: srcRectAfter.Y + srcRectAfter.H/2}, 0, 80)
	for range 3 {
		tt.Frame()
	}
	if ed.Scroll.Y() < prevBeforeWheel-1 {
		t.Fatalf("first wheel notch after divider drag jumped preview backwards: %v -> %v", prevBeforeWheel, ed.Scroll.Y())
	}
}

package editor

import (
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/egoist/mygo/ui"
)

func lineColAtRuneOffset(s string, runeOff int) (line, col int) {
	line, col = 1, 1
	i := 0
	for _, r := range s {
		if i >= runeOff {
			break
		}
		if r == '\n' {
			line++
			col = 1
		} else {
			col++
		}
		i++
	}
	return line, col
}

func lineNumberContaining(t *testing.T, md, needle string) int {
	t.Helper()
	idx := strings.Index(md, needle)
	if idx < 0 {
		t.Fatalf("needle %q not found in markdown", needle)
	}
	return 1 + strings.Count(md[:idx], "\n")
}

func TestSourceClickMapsToVisibleProseOffset(t *testing.T) {
	for _, md := range []string{
		"## 前🌿缀 **加粗** [链接](https://example.org/a/long/destination) target here",
		"> [!NOTE]\n> 中文🌿 first line\n> 前缀 target here",
	} {
		doc := ImportMarkdown(md)
		block := doc.Blocks[0]
		plain := block.Text()
		target := strings.Index(plain, "target")
		if target < 0 {
			t.Fatal("missing target text in rendered block")
		}
		sourceOff := utf8.RuneCountInString(md[:strings.Index(md, "target")])
		m := BuildMarkdownSourceMap(md)
		anchor, _, _ := m.AnchorAtRuneOffset(doc, sourceOff)
		if !anchor.FromCaret || anchor.LeafID != block.ID || anchor.UTF16Off != document.Len(plain[:target]) {
			t.Errorf("%s: source click mapped to %+v, want UTF-16 offset %d", block.Kind, anchor, document.Len(plain[:target]))
		}
	}
}

func TestScrollAnchorsSkipFoldedBlocks(t *testing.T) {
	e, tt := newTester("# Outer\n\nHidden paragraph.\n\n# Next")
	heading, hidden, next := e.Doc.Blocks[0], e.Doc.Blocks[1], e.Doc.Blocks[2]
	e.toggleFold(heading.ID)
	tt.Frame()
	if _, ok := e.BlockAnchorY(hidden.ID); ok {
		t.Error("folded paragraph contributed a scroll anchor")
	}
	if _, ok := e.BlockAnchorY(next.ID); !ok {
		t.Error("heading after the folded section lost its scroll anchor")
	}
	top, _, ok := e.BlockBand(hidden.ID)
	headingTop, _, _ := e.BlockBand(heading.ID)
	if !ok || top != headingTop {
		t.Error("explicit navigation to a folded paragraph should resolve to its heading")
	}
}

func TestMarkdownSourceOffsetNonCanonicalAndBrokenMarkdown(t *testing.T) {
	md := strings.Join([]string{
		"---",                  // L1
		"title: Non-canonical", // L2
		"---",                  // L3
		"",                     // L4
		"# First Heading ##",   // L5
		"",                     // L6
		"* star bullet",        // L7
		"+ plus bullet",        // L8
		"  * nested bullet",    // L9
		"",                     // L10
		"1. numbered one",      // L11
		"1. numbered two",      // L12
		"",                     // L13
		"- [X] upper task",     // L14
		"",                     // L15
		"***",                  // L16
		"",                     // L17
		"|Name|Val|",           // L18
		"|---|---|",            // L19
		"|Alpha|100|",          // L20
		"|Beta|200|",           // L21
		"",                     // L22
		"Paragraph with _italic_ and __bold__ and [ArcMD](https://arcmd.app) tail.", // L23
		"",                       // L24
		">no-space quote line 1", // L25
		">no-space quote line 2", // L26
		"",                       // L27
		"> [!WARNING]",           // L28
		"> Callout first line",   // L29
		"> Callout second line",  // L30
		"",                       // L31
		"~~~go",                  // L32
		"func demo() {",          // L33
		"    return 42",          // L34
		"}",                      // L35
		"~~~",                    // L36
		"",                       // L37
		"<details open><summary>Toggle Title</summary>", // L38
		"",                        // L39
		"Toggle child one",        // L40
		"",                        // L41
		"Toggle child target",     // L42
		"",                        // L43
		"</details>",              // L44
		"",                        // L45
		"```python",               // L46 (intentionally unclosed fence!)
		"x = 1",                   // L47
		"y = 2 # unclosed target", // L48
	}, "\n") + "\n"

	doc := ImportMarkdown(md)
	sm := BuildMarkdownSourceMap(md)

	findLeaf := func(sub string) document.Leaf {
		t.Helper()
		for _, leaf := range doc.Leaves() {
			if strings.Contains(leaf.Block.Text(), sub) {
				return leaf
			}
		}
		t.Fatalf("block containing %q not found", sub)
		return document.Leaf{}
	}
	findBlock := func(sub string) *document.Block {
		t.Helper()
		return findLeaf(sub).Block
	}

	// Block 0 after YAML frontmatter must land on L5, not L1.
	h0 := doc.Blocks[0]
	got := sm.SourceOffset(doc, SourceAnchor{BlockID: h0.ID, LeafID: h0.ID, UTF16Off: 0, FromCaret: true})
	if line, _ := lineColAtRuneOffset(md, got); line != 5 {
		t.Fatalf("first heading after frontmatter landed on line %d (off=%d), want 5", line, got)
	}

	// Non-canonical list items, tasks, rule, quote, toggle child.
	cases := []struct {
		needle   string
		wantLine int
	}{
		{"star bullet", 7},
		{"plus bullet", 8},
		{"nested bullet", 9},
		{"numbered two", 12},
		{"upper task", 14},
		{"Toggle Title", 38},
		{"Toggle child one", 40},
		{"Toggle child target", 42},
	}
	for _, tc := range cases {
		leaf := findLeaf(tc.needle)
		off := sm.SourceOffset(doc, SourceAnchor{BlockID: leaf.Owner, LeafID: leaf.Block.ID, FromCaret: true})
		line, _ := lineColAtRuneOffset(md, off)
		if line != tc.wantLine {
			t.Errorf("%q -> line %d (off=%d), want %d", tc.needle, line, off, tc.wantLine)
		}
		// Reverse mapping must return the exact same owning block and leaf.
		backAnchor, beforeFirst, _ := sm.AnchorAtRuneOffset(doc, off)
		if beforeFirst || backAnchor.BlockID != leaf.Owner || (backAnchor.LeafID != "" && backAnchor.LeafID != leaf.Block.ID) {
			t.Errorf("AnchorAtRuneOffset(%q off=%d) = (%+v, %v), want owner=%q leaf=%q", tc.needle, off, backAnchor, beforeFirst, leaf.Owner, leaf.Block.ID)
		}
	}

	// Horizontal rule (***).
	var ruleBlk *document.Block
	for _, b := range doc.Blocks {
		if b.Kind == "rule" {
			ruleBlk = b
			break
		}
	}
	if ruleBlk == nil {
		t.Fatal("missing rule block")
	}
	if line, _ := lineColAtRuneOffset(md, sm.SourceOffset(doc, SourceAnchor{BlockID: ruleBlk.ID})); line != 16 {
		t.Fatalf("rule *** -> line %d, want 16", line)
	}

	// Compact pipe table: caret inside row 2, cell 1 ("200") must land on L21 right in "200".
	var tbl *document.Block
	for _, b := range doc.Blocks {
		if b.Kind == "table" {
			tbl = b
			break
		}
	}
	if tbl == nil || len(tbl.Children) < 3 || len(tbl.Children[2].Children) < 2 {
		t.Fatalf("unexpected table structure: %+v", tbl)
	}
	cell200 := tbl.Children[2].Children[1]
	tblOff := sm.SourceOffset(doc, SourceAnchor{BlockID: tbl.ID, LeafID: cell200.ID, UTF16Off: 2, FromCaret: true})
	tblLine, _ := lineColAtRuneOffset(md, tblOff)
	if tblLine != 21 {
		t.Fatalf("table cell 200 -> line %d (off=%d), want 21", tblLine, tblOff)
	}
	if gotPrefix := string([]rune(md)[:tblOff]); !strings.HasSuffix(gotPrefix, "20") {
		t.Fatalf("table cell 200 caret prefix = %q, want suffix %q", gotPrefix[max(0, len(gotPrefix)-12):], "20")
	}

	// Inline markup paragraph: caret before "tail" must skip _italic_, __bold__, and ](https://arcmd.app).
	para := findBlock("ArcMD")
	tailIdx := strings.Index(para.Text(), "tail")
	paraOff := sm.SourceOffset(doc, SourceAnchor{
		BlockID:   para.ID,
		LeafID:    para.ID,
		UTF16Off:  document.Len(para.Text()[:tailIdx]),
		FromCaret: true,
	})
	paraLine, _ := lineColAtRuneOffset(md, paraOff)
	if paraLine != 23 {
		t.Fatalf("inline markup paragraph -> line %d, want 23", paraLine)
	}
	if tailRest := string([]rune(md)[paraOff:]); !strings.HasPrefix(tailRest, "tail.") {
		t.Fatalf("inline markup caret rest = %q, want prefix %q", tailRest[:min(20, len(tailRest))], "tail.")
	}

	// Multi-line quote without space after '>': caret on line 2 lands on L26.
	qBlk := findBlock("no-space quote line 2")
	q2Idx := strings.Index(qBlk.Text(), "no-space quote line 2")
	qOff := sm.SourceOffset(doc, SourceAnchor{
		BlockID:   qBlk.ID,
		LeafID:    qBlk.ID,
		UTF16Off:  document.Len(qBlk.Text()[:q2Idx]),
		FromCaret: true,
	})
	if line, _ := lineColAtRuneOffset(md, qOff); line != 26 {
		t.Fatalf("quote line 2 -> line %d, want 26", line)
	}

	// Callout (> [!WARNING]): caret at line 0 lands on L29, caret on line 2 lands on L30.
	cBlk := findBlock("Callout second line")
	c0Off := sm.SourceOffset(doc, SourceAnchor{BlockID: cBlk.ID, LeafID: cBlk.ID, UTF16Off: 0, FromCaret: true})
	if line, _ := lineColAtRuneOffset(md, c0Off); line != 29 {
		t.Fatalf("callout line 1 -> line %d, want 29", line)
	}
	c2Idx := strings.Index(cBlk.Text(), "Callout second line")
	c2Off := sm.SourceOffset(doc, SourceAnchor{
		BlockID:   cBlk.ID,
		LeafID:    cBlk.ID,
		UTF16Off:  document.Len(cBlk.Text()[:c2Idx+8]),
		FromCaret: true,
	})
	if line, _ := lineColAtRuneOffset(md, c2Off); line != 30 {
		t.Fatalf("callout line 2 -> line %d, want 30", line)
	}

	// Tilde code block: caret on "return 42" lands on L34 at exact column.
	codeBlk := findBlock("return 42")
	retIdx := strings.Index(codeBlk.Text(), "return 42")
	codeOff := sm.SourceOffset(doc, SourceAnchor{
		BlockID:   codeBlk.ID,
		LeafID:    codeBlk.ID,
		UTF16Off:  document.Len(codeBlk.Text()[:retIdx]),
		FromCaret: true,
	})
	if line, col := lineColAtRuneOffset(md, codeOff); line != 34 || col != 5 {
		t.Fatalf("tilde code block -> line %d col %d, want line 34 col 5", line, col)
	}

	// Unclosed fenced code block (broken Markdown): caret on line 2 lands on L48!
	brokenCode := findBlock("unclosed target")
	unclosedIdx := strings.Index(brokenCode.Text(), "y = 2")
	unclosedOff := sm.SourceOffset(doc, SourceAnchor{
		BlockID:   brokenCode.ID,
		LeafID:    brokenCode.ID,
		UTF16Off:  document.Len(brokenCode.Text()[:unclosedIdx]),
		FromCaret: true,
	})
	if line, col := lineColAtRuneOffset(md, unclosedOff); line != 48 || col != 1 {
		t.Fatalf("unclosed code fence -> line %d col %d, want line 48 col 1", line, col)
	}
}

func TestMarkdownSourceOffsetCRLFDuplicatesColumnsMathAndDirtyExport(t *testing.T) {
	// 1. CRLF file with duplicate blocks, math block, and columns.
	md := strings.Join([]string{
		"# Title",
		"",
		"* duplicate item",
		"* duplicate item",
		"* duplicate item",
		"",
		"$$",
		"a = 1",
		"b = 2",
		"$$",
		"",
		`<div class="arcmd-columns">`,
		`<div>`,
		"",
		"Left col para",
		"",
		`</div>`,
		`<div>`,
		"",
		"Right col first",
		"",
		"Right col target",
		"",
		`</div>`,
		`</div>`,
	}, "\r\n") + "\r\n"

	doc := ImportMarkdown(md)
	sm := BuildMarkdownSourceMap(md)

	// The 3rd duplicate item must land on line 5, not line 3.
	dup3 := doc.Blocks[3]
	off3 := sm.SourceOffset(doc, SourceAnchor{BlockID: dup3.ID, LeafID: dup3.ID, FromCaret: true})
	if line, _ := lineColAtRuneOffset(md, off3); line != 5 {
		t.Fatalf("3rd duplicate CRLF bullet -> line %d, want 5", line)
	}

	// Math block line 2 ("b = 2") must land on line 9.
	var mathBlk *document.Block
	for _, b := range doc.Blocks {
		if b.Kind == "math" {
			mathBlk = b
			break
		}
	}
	if mathBlk == nil {
		t.Fatal("missing math block")
	}
	bIdx := strings.Index(mathBlk.Text(), "b = 2")
	mathOff := sm.SourceOffset(doc, SourceAnchor{
		BlockID:   mathBlk.ID,
		LeafID:    mathBlk.ID,
		UTF16Off:  document.Len(mathBlk.Text()[:bIdx]),
		FromCaret: true,
	})
	if line, _ := lineColAtRuneOffset(md, mathOff); line != 9 {
		t.Fatalf("CRLF math line 2 -> line %d, want 9", line)
	}

	// Columns: caret in column 2, child 2 ("Right col target") lands on its exact line.
	var colsBlk *document.Block
	for _, b := range doc.Blocks {
		if b.Kind == "columns" {
			colsBlk = b
			break
		}
	}
	if colsBlk == nil || len(colsBlk.Children) < 2 || len(colsBlk.Children[1].Children) < 2 {
		t.Fatalf("unexpected columns structure: %+v", colsBlk)
	}
	rightTarget := colsBlk.Children[1].Children[1]
	colOff := sm.SourceOffset(doc, SourceAnchor{
		BlockID:   colsBlk.ID,
		LeafID:    rightTarget.ID,
		UTF16Off:  0,
		FromCaret: true,
	})
	wantColLine := lineNumberContaining(t, md, "Right col target")
	if line, _ := lineColAtRuneOffset(md, colOff); line != wantColLine {
		t.Fatalf("columns right target -> line %d, want %d", line, wantColLine)
	}

	// 2. Dirty document edited in rich text -> ExportMarkdown mixes reused raw chunks and edited blocks.
	ed := FromOwnedDocument(doc)
	leaf0, _ := ed.Engine.LeafByID(doc.Blocks[0].ID)
	ed.SetSelection(leaf0.End, leaf0.End)
	ed.ReplaceText(nil, " Edited")
	exported := ExportMarkdown(ed.Committed())
	offDirty := MarkdownSourceOffset(ed.Committed(), exported, SourceAnchor{
		BlockID:   dup3.ID,
		LeafID:    dup3.ID,
		FromCaret: true,
	})
	if line, _ := lineColAtRuneOffset(exported, offDirty); line != 5 {
		t.Fatalf("dirty exported 3rd duplicate -> line %d, want 5; exported=%q", line, exported)
	}
	// Caret on newly edited block 0 end lands at end of "# Title Edited".
	editedTitle := ed.Committed().Blocks[0]
	offTitleEnd := MarkdownSourceOffset(ed.Committed(), exported, SourceAnchor{
		BlockID:   editedTitle.ID,
		LeafID:    editedTitle.ID,
		UTF16Off:  document.Len(editedTitle.Text()),
		FromCaret: true,
	})
	if line, _ := lineColAtRuneOffset(exported, offTitleEnd); line != 1 {
		t.Fatalf("edited title -> line %d, want 1", line)
	}
	if got := string([]rune(exported)[:offTitleEnd]); got != "# Title Edited" {
		t.Fatalf("edited title prefix = %q, want %q", got, "# Title Edited")
	}

	// Ensure returned rune offset never exceeds total rune count.
	if offTitleEnd > utf8.RuneCountInString(exported) {
		t.Fatalf("offset %d exceeds rune count %d", offTitleEnd, utf8.RuneCountInString(exported))
	}
}

func TestSourceAnchorBlockSelectionAndHTMLTable(t *testing.T) {
	md := strings.Join([]string{
		"# Header",
		"",
		"---",
		"",
		"<table>",
		"<tr><th>H1</th><th>H2</th></tr>",
		"<tr><td>C1</td><td>TargetCell</td></tr>",
		"</table>",
		"",
		"Line A<br>",
		"Line B target",
	}, "\n") + "\n"

	doc := ImportMarkdown(md)
	ed := FromOwnedDocument(doc)

	// Block selection takes precedence over caret at offset 0.
	ruleID := doc.Blocks[1].ID
	ed.SetSelection(0, 0)
	ed.blocks.ids = []string{ruleID}
	anchor := ed.SourceAnchor()
	if anchor.BlockID != ruleID || anchor.FromCaret {
		t.Fatalf("block selection SourceAnchor = %+v, want BlockID=%q FromCaret=false", anchor, ruleID)
	}
	if line, _ := lineColAtRuneOffset(md, MarkdownSourceOffset(doc, md, anchor)); line != 3 {
		t.Fatalf("selected rule landed on line %d, want 3", line)
	}

	// HTML table cell locates to the exact <tr>/<td> line.
	ed.blocks.ids = nil
	var htmlTbl *document.Block
	for _, b := range doc.Blocks {
		if b.Kind == "table" {
			htmlTbl = b
			break
		}
	}
	if htmlTbl == nil || len(htmlTbl.Children) < 2 || len(htmlTbl.Children[1].Children) < 2 {
		t.Fatalf("missing HTML table: %+v", htmlTbl)
	}
	targetCell := htmlTbl.Children[1].Children[1]
	cellLeaf, ok := ed.Engine.LeafByID(targetCell.ID)
	if !ok {
		t.Fatal("missing HTML table cell leaf")
	}
	ed.SetSelection(cellLeaf.Start+6, cellLeaf.Start+6)
	cellAnchor := ed.SourceAnchor()
	if cellAnchor.BlockID != htmlTbl.ID || cellAnchor.LeafID != targetCell.ID || !cellAnchor.FromCaret {
		t.Fatalf("HTML table SourceAnchor = %+v", cellAnchor)
	}
	if line, _ := lineColAtRuneOffset(md, MarkdownSourceOffset(doc, md, cellAnchor)); line != 7 {
		t.Fatalf("HTML table cell landed on line %d, want 7", line)
	}

	// Inline <br>\n followed by next line locates to line 11.
	brPara := doc.Blocks[len(doc.Blocks)-1]
	brLeaf, ok := ed.Engine.LeafByID(brPara.ID)
	if !ok {
		t.Fatal("missing br paragraph leaf")
	}
	targetIdx := strings.Index(brPara.Text(), "Line B")
	ed.SetSelection(brLeaf.Start+document.Len(brPara.Text()[:targetIdx]), brLeaf.Start+document.Len(brPara.Text()[:targetIdx]))
	brAnchor := ed.SourceAnchor()
	if line, _ := lineColAtRuneOffset(md, MarkdownSourceOffset(doc, md, brAnchor)); line != 11 {
		t.Fatalf("<br> next line landed on line %d, want 11", line)
	}
}

func TestSourceLineSpanAndBlockFraction(t *testing.T) {
	md := strings.Join([]string{
		"---",
		"title: Flash Span",
		"---",
		"",
		"# Heading",
		"",
		"- Bullet A",
		"  - Sub Bullet B",
		"",
		"**Hermes 侧要求**: 第一行内容，",
		"第二行收尾。",
		"",
		"---",
		"",
		"| K | V |",
		"| --- | --- |",
		"| R1 | 10 |",
		"| R2 | 20 |",
	}, "\n") + "\n"

	doc := ImportMarkdown(md)
	sm := BuildMarkdownSourceMap(md)

	// Frontmatter span (0-based lines 0..2, excluding blank line 3).
	if s, e, ok := sm.SourceLineSpan(doc, SourceAnchor{}); !ok || s != 0 || e != 2 {
		t.Fatalf("frontmatter span = (%d, %d, %v), want (0, 2, true)", s, e, ok)
	}

	// Two-line paragraph span excludes trailing blank separator line (lines 9..10).
	var paraBlk, ruleBlk, tblBlk *document.Block
	for _, b := range doc.Blocks {
		switch {
		case b.Kind == "paragraph" && strings.Contains(b.Text(), "Hermes"):
			paraBlk = b
		case b.Kind == "rule":
			ruleBlk = b
		case b.Kind == "table":
			tblBlk = b
		}
	}
	if paraBlk == nil || ruleBlk == nil || tblBlk == nil {
		t.Fatalf("missing expected blocks: para=%v rule=%v tbl=%v", paraBlk, ruleBlk, tblBlk)
	}
	if s, e, ok := sm.SourceLineSpan(doc, SourceAnchor{BlockID: paraBlk.ID}); !ok || s != 9 || e != 10 {
		t.Fatalf("two-line paragraph span = (%d, %d, %v), want (9, 10, true)", s, e, ok)
	}
	if s, e, ok := sm.SourceLineSpan(doc, SourceAnchor{BlockID: ruleBlk.ID}); !ok || s != 12 || e != 12 {
		t.Fatalf("rule span = (%d, %d, %v), want (12, 12, true)", s, e, ok)
	}

	// Table cell narrows to its specific row line (R2 is 0-based line 17).
	r2c2 := tblBlk.Children[2].Children[1]
	if s, e, ok := sm.SourceLineSpan(doc, SourceAnchor{BlockID: tblBlk.ID, LeafID: r2c2.ID, FromCaret: true}); !ok || s != 17 || e != 17 {
		t.Fatalf("table row 2 span = (%d, %d, %v), want (17, 17, true)", s, e, ok)
	}

	// Fraction increases from top to bottom of the table span.
	r1Off := utf8.RuneCountInString(md[:strings.Index(md, "| K | V |")])
	r2Off := utf8.RuneCountInString(md[:strings.Index(md, "| R2 | 20 |")])
	id1, _, f1 := sm.BlockAndFractionAtRuneOffset(doc, r1Off)
	id2, _, f2 := sm.BlockAndFractionAtRuneOffset(doc, r2Off)
	if id1 != tblBlk.ID || id2 != tblBlk.ID || !(f2 > f1 && f1 == 0 && f2 <= 1) {
		t.Fatalf("table fractions = (%q,%v) -> (%q,%v)", id1, f1, id2, f2)
	}

	spans := sm.BlockLineSpans(doc)
	if len(spans) != len(doc.Blocks) {
		t.Fatalf("BlockLineSpans len = %d, want %d", len(spans), len(doc.Blocks))
	}
	for i := 1; i < len(spans); i++ {
		if spans[i].StartLine < spans[i-1].StartLine {
			t.Fatalf("BlockLineSpans out of order at %d: %+v < %+v", i, spans[i], spans[i-1])
		}
	}
	if fmEnd := sm.FrontmatterEndLine(); fmEnd != 2 {
		t.Fatalf("FrontmatterEndLine = %d, want 2", fmEnd)
	}
}

func TestAnchorAtRuneOffsetAndTableRowSpans(t *testing.T) {
	md := strings.Join([]string{
		"# Top Heading",
		"",
		"> [!NOTE]",
		"> Callout line 1",
		"> Callout line 2",
		"",
		"| K | V |",
		"| --- | --- |",
		"| R1 | 10 |",
		"| R2 | 20 |",
		"| R3 | 30 |",
		"",
		"```go",
		"func demo() {",
		"    x := 1",
		"    println(x)",
		"}",
		"```",
	}, "\n") + "\n"

	doc := ImportMarkdown(md)
	sm := BuildMarkdownSourceMap(md)

	var headingBlk, calloutBlk, tblBlk, codeBlk *document.Block
	for _, b := range doc.Blocks {
		switch b.Kind {
		case "heading":
			headingBlk = b
		case "callout":
			calloutBlk = b
		case "table":
			tblBlk = b
		case "code":
			codeBlk = b
		}
	}
	if headingBlk == nil || calloutBlk == nil || tblBlk == nil || codeBlk == nil {
		t.Fatalf("missing blocks: h=%v c=%v t=%v code=%v", headingBlk, calloutBlk, tblBlk, codeBlk)
	}

	runeAt := func(needle string) int {
		i := strings.Index(md, needle)
		if i < 0 {
			t.Fatalf("missing %q", needle)
		}
		return utf8.RuneCountInString(md[:i])
	}

	// Heading maps to its own leaf.
	hAnchor, _, _ := sm.AnchorAtRuneOffset(doc, runeAt("# Top Heading"))
	if hAnchor.BlockID != headingBlk.ID || hAnchor.LeafID != headingBlk.ID || !hAnchor.FromCaret {
		t.Fatalf("heading anchor = %+v, want LeafID=%q FromCaret=true", hAnchor, headingBlk.ID)
	}

	// Callout marker line stays at block top; callout body line resolves to leaf.
	cmAnchor, _, _ := sm.AnchorAtRuneOffset(doc, runeAt("> [!NOTE]"))
	if cmAnchor.BlockID != calloutBlk.ID || cmAnchor.FromCaret {
		t.Fatalf("callout marker anchor = %+v, want FromCaret=false", cmAnchor)
	}
	cbAnchor, _, _ := sm.AnchorAtRuneOffset(doc, runeAt("> Callout line 2"))
	if cbAnchor.BlockID != calloutBlk.ID || cbAnchor.LeafID != calloutBlk.ID || !cbAnchor.FromCaret || cbAnchor.UTF16Off <= 0 {
		t.Fatalf("callout line 2 anchor = %+v, want LeafID=%q UTF16Off>0", cbAnchor, calloutBlk.ID)
	}

	// Table rows map to exact row/cell leaves.
	r2Anchor, _, _ := sm.AnchorAtRuneOffset(doc, runeAt("20 |"))
	wantR2Cell := tblBlk.Children[2].Children[1].ID
	if r2Anchor.BlockID != tblBlk.ID || r2Anchor.LeafID != wantR2Cell || !r2Anchor.FromCaret {
		t.Fatalf("table R2 col2 anchor = %+v, want BlockID=%q LeafID=%q", r2Anchor, tblBlk.ID, wantR2Cell)
	}
	r3Anchor, _, _ := sm.AnchorAtRuneOffset(doc, runeAt("| R3 |"))
	wantR3Cell := tblBlk.Children[3].Children[0].ID
	if r3Anchor.BlockID != tblBlk.ID || r3Anchor.LeafID != wantR3Cell || !r3Anchor.FromCaret {
		t.Fatalf("table R3 col1 anchor = %+v, want BlockID=%q LeafID=%q", r3Anchor, tblBlk.ID, wantR3Cell)
	}

	// Fenced code opening fence stays at card top; inner code line maps to exact UTF-16 line start.
	fenceAnchor, _, _ := sm.AnchorAtRuneOffset(doc, runeAt("```go"))
	if fenceAnchor.BlockID != codeBlk.ID || fenceAnchor.FromCaret {
		t.Fatalf("opening fence anchor = %+v, want FromCaret=false", fenceAnchor)
	}
	printAnchor, _, _ := sm.AnchorAtRuneOffset(doc, runeAt("println(x)"))
	wantPrintOff := document.Len("func demo() {\n    x := 1\n")
	if printAnchor.BlockID != codeBlk.ID || printAnchor.LeafID != codeBlk.ID || !printAnchor.FromCaret || printAnchor.UTF16Off != wantPrintOff {
		t.Fatalf("code println anchor = %+v, want UTF16Off=%d", printAnchor, wantPrintOff)
	}

	// BlockLineSpans includes per-row anchors for the table (R1=line 8, R2=line 9, R3=line 10).
	spans := sm.BlockLineSpans(doc)
	var tblSpan SourceBlockLineSpan
	for _, sp := range spans {
		if sp.BlockID == tblBlk.ID {
			tblSpan = sp
			break
		}
	}
	if len(tblSpan.Rows) != 3 {
		t.Fatalf("table row spans = %+v, want 3 body rows", tblSpan.Rows)
	}
	if tblSpan.Rows[0].Line != 8 || tblSpan.Rows[1].Line != 9 || tblSpan.Rows[2].Line != 10 {
		t.Fatalf("table row lines = %+v, want 8, 9, 10", tblSpan.Rows)
	}
	if tblSpan.Rows[1].LeafID != tblBlk.Children[2].Children[0].ID {
		t.Fatalf("table row 2 leaf = %q, want %q", tblSpan.Rows[1].LeafID, tblBlk.Children[2].Children[0].ID)
	}
}

// A caret taken to the Markdown and back is where it was, in every kind of block.
func TestCaretGoesToTheSourceAndBack(t *testing.T) {
	const md = "---\ntitle: Notes\n---\n\n# A **bold** title 🌿\n\n" +
		"Plain, *slanted*, `code` and a [link](https://example.org/a_b) to follow.\n\n" +
		"- 第一项\n- [x] done\n  1. nested **one**\n\n" +
		"> quoted\n> twice\n\n> - in a quote\n> - and more\n\n> [!TIP]\n> 提示 with *words*\n\n" +
		"| 事情 | 时间 |\n| --- | :-: |\n| 开 **会** | ten |\n| 午饭 | noon |\n\n" +
		"```go\nfunc main() {\n\tprintln(\"🌿\")\n}\n```\n\n    indented\n      code\n\n" +
		"$$\na = b\nc = d\n$$\n\n" +
		"<details><summary>More</summary>\n\nhidden *text*\n\n</details>\n\n" +
		"<div class=\"arcmd-columns\">\n<div>\n\nleft\n\n</div>\n<div>\n\nright\n\n</div>\n</div>\n\nThe end.\n"
	e := New(md)
	m := BuildMarkdownSourceMap(md)
	kinds := map[string]bool{}
	for _, leaf := range e.Doc.Leaves() {
		kinds[leaf.Block.Kind] = true
		text := leaf.Block.Text()
		for i := range text + " " {
			caret := leaf.Start + document.Len(text[:i])
			e.SetSelection(caret, caret)
			at := m.SourceOffset(e.Doc, e.CaretSourceAnchor())
			e.SetSelection(0, 0)
			if owner := e.SetCaretAtSource(md, at); owner != leaf.Owner || e.Caret != caret || e.Anchor != caret {
				t.Errorf("%s: %q becomes %q by way of %q", leaf.Block.Kind, text[:i]+"|"+text[i:],
					caretShown(e), string([]rune(md)[:at][max(0, at-12):])+"|"+string([]rune(md)[at:min(at+12, utf8.RuneCountInString(md))]))
			}
		}
	}
	for _, kind := range []string{"heading", "paragraph", "bullet", "task", "numbered", "callout", "cell", "code", "math", "toggle"} {
		if !kinds[kind] {
			t.Errorf("no %s", kind)
		}
	}
	// In what is not shown on the page, it is beside the nearest that is.
	for at, want := range map[string]string{
		"title: Notes": "|A bold title 🌿",
		"```go":        "|func main() {\n\tprintln(\"🌿\")\n}",
		"```\n\n   ":   "func main() {\n\tprintln(\"🌿\")\n}|",
		"[!TIP]":       "|提示 with words",
		"\n- 第一项":      "Plain, slanted, code and a link to follow.|",
	} {
		e.SetCaretAtSource(md, utf8.RuneCountInString(md[:strings.Index(md, at)]))
		if got := caretShown(e); got != want {
			t.Errorf("at %q the caret is %q, not %q", at, got, want)
		}
	}
}

// caretShown is the text of the block with the caret, where | is the caret.
func caretShown(e *Editor) string {
	leaf := e.Engine.LeafAt(e.Caret)
	text := leaf.Block.Text()
	i := document.ByteOffset(text, e.Caret-leaf.Start)
	return text[:i] + "|" + text[i:]
}

// What is read stays where it is, in the frame that shows another text already, on
// short pages and on long ones, which measure only the blocks that show.
func TestKeepBlockAt(t *testing.T) {
	for _, n := range []int{30, virtualizeLeafThreshold + 100} {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			var b strings.Builder
			b.WriteString("# Title\n\n")
			for i := range n {
				b.WriteString("Number " + strconv.Itoa(i) + strings.Repeat(" of a few words", 1+i%19) + "\n\n")
			}
			e := New(b.String())
			tt := ui.NewTester(func() { View(e, Options{Width: 800, Theme: ui.Current().Theme()}) }, 800, 600)
			tt.Frame()
			e.SetScrollYImmediate(e.Scroll.MaxY() / 2)
			tt.Advance(time.Second)
			shown := func() (block int, by float32) { // at the top of the view
				for i, b := range e.Doc.Blocks {
					if top, bottom, ok := e.BlockBand(b.ID); ok && bottom > e.Scroll.Y() {
						return i, e.Scroll.Y() - top
					}
				}
				return -1, 0
			}
			block, by := shown()
			if block < 2 {
				t.Fatalf("shows block %d", block)
			}
			text := e.Doc.Blocks[block].Text()
			more := strings.Repeat("Another one.\n\n", 5)
			e.Engine.ReplaceDocument(ImportMarkdown(strings.Replace(b.String(), "Number 0", more+"Number 0", 1)))
			e.KeepBlockAt(e.Doc.Blocks[block+5].ID, by)
			for range 4 {
				tt.Frame()
				i, at := shown()
				if got := e.Doc.Blocks[i].Text(); got != text || abs32(at-by) > 1 {
					t.Errorf("%v of %q are above the view, not %v of %q", at, got, by, text)
				}
			}
		})
	}
}

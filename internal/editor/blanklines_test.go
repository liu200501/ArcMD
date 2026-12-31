package editor

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/pdf"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func blockKindsAndTexts(blocks []*document.Block) []string {
	out := make([]string, len(blocks))
	for i, b := range blocks {
		out[i] = b.Kind + ":" + b.Text()
	}
	return out
}

func TestBlankLinesImportExportRoundTrip(t *testing.T) {
	cases := []struct {
		name       string
		input      string
		wantBlocks []string
		wantExport string
	}{
		{
			name:       "tight single newline",
			input:      "# 标题\n正文\n",
			wantBlocks: []string{"heading:标题", "paragraph:正文"},
			wantExport: "# 标题\n\n正文\n",
		},
		{
			name:       "standard single blank line",
			input:      "第一段\n\n第二段\n",
			wantBlocks: []string{"paragraph:第一段", "paragraph:第二段"},
			wantExport: "第一段\n\n第二段\n",
		},
		{
			name:       "one extra blank line (3 newlines)",
			input:      "第一段\n\n\n第二段\n",
			wantBlocks: []string{"paragraph:第一段", "paragraph:", "paragraph:第二段"},
			wantExport: "第一段\n\n\n第二段\n",
		},
		{
			name:       "two extra blank lines (4 newlines)",
			input:      "第一段\n\n\n\n第二段\n",
			wantBlocks: []string{"paragraph:第一段", "paragraph:", "paragraph:", "paragraph:第二段"},
			wantExport: "第一段\n\n\n\n第二段\n",
		},
		{
			name:       "three extra blank lines (5 newlines)",
			input:      "第一段\n\n\n\n\n第二段\n",
			wantBlocks: []string{"paragraph:第一段", "paragraph:", "paragraph:", "paragraph:", "paragraph:第二段"},
			wantExport: "第一段\n\n\n\n\n第二段\n",
		},
		{
			name:       "windows CRLF extra blank line",
			input:      "第一段\r\n\r\n\r\n第二段\r\n",
			wantBlocks: []string{"paragraph:第一段", "paragraph:", "paragraph:第二段"},
			wantExport: "第一段\n\n\n第二段\n",
		},
		{
			name:       "whitespace-only blank lines",
			input:      "第一段\n   \n\t\n第二段\n",
			wantBlocks: []string{"paragraph:第一段", "paragraph:", "paragraph:第二段"},
			wantExport: "第一段\n\n\n第二段\n",
		},
		{
			name:       "leading blank line without frontmatter",
			input:      "\n第一段\n",
			wantBlocks: []string{"paragraph:", "paragraph:第一段"},
			wantExport: "\n第一段\n",
		},
		{
			name:       "two leading blank lines without frontmatter",
			input:      "\n\n第一段\n",
			wantBlocks: []string{"paragraph:", "paragraph:", "paragraph:第一段"},
			wantExport: "\n\n第一段\n",
		},
		{
			name:       "frontmatter standard single blank line",
			input:      "---\ntitle: Demo\n---\n\n第一段\n",
			wantBlocks: []string{"paragraph:第一段"},
			wantExport: "---\ntitle: Demo\n---\n\n第一段\n",
		},
		{
			name:       "frontmatter with one extra leading blank line",
			input:      "---\ntitle: Demo\n---\n\n\n第一段\n",
			wantBlocks: []string{"paragraph:", "paragraph:第一段"},
			wantExport: "---\ntitle: Demo\n---\n\n\n第一段\n",
		},
		{
			name:       "trailing double newline does not create ghost block",
			input:      "第一段\n\n",
			wantBlocks: []string{"paragraph:第一段"},
			wantExport: "第一段\n",
		},
		{
			name:       "trailing 3 newlines preserves one blank paragraph",
			input:      "第一段\n\n\n",
			wantBlocks: []string{"paragraph:第一段", "paragraph:"},
			wantExport: "第一段\n\n\n",
		},
		{
			name:       "trailing 4 newlines preserves two blank paragraphs",
			input:      "第一段\n\n\n\n",
			wantBlocks: []string{"paragraph:第一段", "paragraph:", "paragraph:"},
			wantExport: "第一段\n\n\n\n",
		},
		{
			name:       "all-whitespace 3 newlines preserves two blank paragraphs",
			input:      "\n\n\n",
			wantBlocks: []string{"paragraph:", "paragraph:"},
			wantExport: "\n\n\n",
		},
		{
			name:       "empty file stays single empty paragraph",
			input:      "",
			wantBlocks: []string{"paragraph:"},
			wantExport: "\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := ImportMarkdown(tc.input)
			if err := doc.Validate(); err != nil {
				t.Fatalf("Validate failed: %v", err)
			}
			got := blockKindsAndTexts(doc.Blocks)
			if strings.Join(got, "|") != strings.Join(tc.wantBlocks, "|") {
				t.Fatalf("blocks = %v; want %v", got, tc.wantBlocks)
			}
			// Fresh export (without ImportSource) must match exact wantExport.
			fresh := doc.Clone()
			fresh.ImportSource = ""
			if md := ExportMarkdown(fresh); md != tc.wantExport {
				t.Fatalf("fresh ExportMarkdown = %q; want %q", md, tc.wantExport)
			}
			// Re-importing exported Markdown must yield identical block sequence.
			reimported := ImportMarkdown(tc.wantExport)
			gotRe := blockKindsAndTexts(reimported.Blocks)
			if strings.Join(gotRe, "|") != strings.Join(tc.wantBlocks, "|") {
				t.Fatalf("reimport(%q) blocks = %v; want %v", tc.wantExport, gotRe, tc.wantBlocks)
			}
		})
	}

	// Tight single newline stays tight when unedited (with ImportSource).
	tightDoc := ImportMarkdown("# 标题\n正文\n")
	if got := ExportMarkdown(tightDoc); got != "# 标题\n正文\n" {
		t.Fatalf("unedited tight single newline = %q; want %q", got, "# 标题\n正文\n")
	}

	// Frontmatter + 2 all-empty paragraphs round-trips cleanly.
	fmEmpty := ImportMarkdown("---\ntitle: Empty\n---\n\n\n\n\n")
	if got := blockKindsAndTexts(fmEmpty.Blocks); strings.Join(got, "|") != "paragraph:|paragraph:" {
		t.Fatalf("frontmatter all-empty blocks = %v", got)
	}
	fmEmptyFresh := fmEmpty.Clone()
	fmEmptyFresh.ImportSource = ""
	if got := ExportMarkdown(fmEmptyFresh); got != "---\ntitle: Empty\n---\n\n\n\n\n" {
		t.Fatalf("frontmatter all-empty export = %q", got)
	}

	// New-document heading + single empty body paragraph keeps existing "# 标题\n\n" output.
	newDoc := document.New()
	h1 := document.NewBlock("heading", "标题")
	h1.Level = 1
	newDoc.Blocks = []*document.Block{h1, document.NewBlock("paragraph", "")}
	if got := ExportMarkdown(newDoc); got != "# 标题\n\n" {
		t.Fatalf("new doc heading+blank = %q; want %q", got, "# 标题\n\n")
	}
}

func TestBlankLinesPartialEditDeleteInsertAndStandaloneBr(t *testing.T) {
	// 1. Deleting an imported blank line removes the extra newline while preserving
	// untouched author Markdown syntax (*italic* and Setext heading).
	orig := "Setext Title\n============\n\n\nParagraph with _underscore_.\n"
	doc := ImportMarkdown(orig)
	if len(doc.Blocks) != 3 || doc.Blocks[1].Text() != "" {
		t.Fatalf("unexpected imported blocks: %v", blockKindsAndTexts(doc.Blocks))
	}
	deleted := doc.Clone()
	deleted.Blocks = []*document.Block{deleted.Blocks[0], deleted.Blocks[2]}
	wantDel := "Setext Title\n============\n\nParagraph with _underscore_.\n"
	if got := ExportMarkdown(deleted); got != wantDel {
		t.Fatalf("after deleting blank line:\n got: %q\nwant: %q", got, wantDel)
	}

	// 2. Inserting a blank line between untouched blocks preserves their raw Markdown.
	added := doc.Clone()
	added.Blocks = []*document.Block{added.Blocks[0], added.Blocks[1], document.NewBlock("paragraph", ""), added.Blocks[2]}
	wantAdd := "Setext Title\n============\n\n\n\nParagraph with _underscore_.\n"
	if got := ExportMarkdown(added); got != wantAdd {
		t.Fatalf("after inserting blank line:\n got: %q\nwant: %q", got, wantAdd)
	}

	// 3. Standalone <br> blocks coexist with blank-line paragraphs without stealing chunks.
	mixed := "Alpha\n\n\nBeta\n\n<br>\n\nGamma\n"
	mixedDoc := ImportMarkdown(mixed)
	if got := blockKindsAndTexts(mixedDoc.Blocks); strings.Join(got, "|") != "paragraph:Alpha|paragraph:|paragraph:Beta|paragraph:|paragraph:Gamma" {
		t.Fatalf("mixed blocks = %v", got)
	}
	// Deleting the blank line between Alpha and Beta must keep the <br> between Beta and Gamma verbatim.
	delBlank := mixedDoc.Clone()
	delBlank.Blocks = []*document.Block{delBlank.Blocks[0], delBlank.Blocks[2], delBlank.Blocks[3], delBlank.Blocks[4]}
	wantDelBlank := "Alpha\n\nBeta\n\n<br>\n\nGamma\n"
	if got := ExportMarkdown(delBlank); got != wantDelBlank {
		t.Fatalf("deleting blank before <br>:\n got: %q\nwant: %q", got, wantDelBlank)
	}
	// Inserting a new blank line before Beta when original only had <br> after Beta must NOT steal <br>.
	onlyBr := ImportMarkdown("Alpha\n\nBeta\n\n<br>\n\nGamma\n")
	insBeforeBr := onlyBr.Clone()
	insBeforeBr.Blocks = []*document.Block{insBeforeBr.Blocks[0], document.NewBlock("paragraph", ""), insBeforeBr.Blocks[1], insBeforeBr.Blocks[2], insBeforeBr.Blocks[3]}
	wantInsBeforeBr := "Alpha\n\n\nBeta\n\n<br>\n\nGamma\n"
	if got := ExportMarkdown(insBeforeBr); got != wantInsBeforeBr {
		t.Fatalf("inserting blank before <br>:\n got: %q\nwant: %q", got, wantInsBeforeBr)
	}

	// 4. Inserting a new blank paragraph immediately before, after, or on both sides of
	// a standalone <br> preserves the exact relative order between blank lines and <br>.
	brDocSrc := "Setext Heading\n==============\n\n保留 _斜体_\n\n<br>\n\n尾段\n"
	brDoc := ImportMarkdown(brDocSrc)
	// Insert immediately BEFORE <br> (e.g. pressing Enter at end of "保留 _斜体_").
	beforeBr := brDoc.Clone()
	beforeBr.Blocks = []*document.Block{beforeBr.Blocks[0], beforeBr.Blocks[1], document.NewBlock("paragraph", ""), beforeBr.Blocks[2], beforeBr.Blocks[3]}
	wantBeforeBr := "Setext Heading\n==============\n\n保留 _斜体_\n\n\n<br>\n\n尾段\n"
	if got := ExportMarkdown(beforeBr); got != wantBeforeBr {
		t.Fatalf("inserting blank immediately before <br>:\n got: %q\nwant: %q", got, wantBeforeBr)
	}
	// Insert immediately AFTER <br> (e.g. pressing Enter on the <br> spacer line).
	afterBr := brDoc.Clone()
	afterBr.Blocks = []*document.Block{afterBr.Blocks[0], afterBr.Blocks[1], afterBr.Blocks[2], document.NewBlock("paragraph", ""), afterBr.Blocks[3]}
	wantAfterBr := "Setext Heading\n==============\n\n保留 _斜体_\n\n<br>\n\n\n尾段\n"
	if got := ExportMarkdown(afterBr); got != wantAfterBr {
		t.Fatalf("inserting blank immediately after <br>:\n got: %q\nwant: %q", got, wantAfterBr)
	}
	// Insert on BOTH sides of <br> interactively via Engine.Enter.
	brEd, brTT := newTester(brDocSrc)
	focus(brEd, brTT)
	paraLeaf := brEd.Doc.Leaves()[1]
	brEd.SetSelection(paraLeaf.End, paraLeaf.End)
	brTT.Key(0, ui.KeyEnter) // inserts blank line BEFORE <br>
	brTT.Frame()
	if got := ExportMarkdown(brEd.Doc); got != wantBeforeBr {
		t.Fatalf("interactive Enter before <br>:\n got: %q\nwant: %q", got, wantBeforeBr)
	}
	brLeaf := brEd.Doc.Leaves()[3] // the original <br> block, now at index 3
	brEd.SetSelection(brLeaf.Start, brLeaf.Start)
	brTT.Key(0, ui.KeyEnter) // inserts blank line AFTER <br>
	brTT.Frame()
	wantBothBr := "Setext Heading\n==============\n\n保留 _斜体_\n\n\n<br>\n\n\n尾段\n"
	if got := ExportMarkdown(brEd.Doc); got != wantBothBr {
		t.Fatalf("interactive Enter before and after <br>:\n got: %q\nwant: %q", got, wantBothBr)
	}
	// Deleting <br> and undoing must restore <br> provenance verbatim.
	brEd2, brTT2 := newTester(brDocSrc)
	focus(brEd2, brTT2)
	origBrLeaf := brEd2.Doc.Leaves()[2]
	brEd2.SetSelection(origBrLeaf.Start, origBrLeaf.Start)
	brTT2.Key(0, ui.KeyBackspace)
	brTT2.Frame()
	if got := ExportMarkdown(brEd2.Doc); got != "Setext Heading\n==============\n\n保留 _斜体_\n\n尾段\n" {
		t.Fatalf("after deleting <br>:\n got: %q", got)
	}
	brEd2.Engine.Undo()
	brEd2.sync()
	if got := ExportMarkdown(brEd2.Doc); got != brDocSrc {
		t.Fatalf("after undoing <br> delete:\n got: %q\nwant: %q", got, brDocSrc)
	}
}

func TestBlankLinesSafetyBoundariesAndContainers(t *testing.T) {
	// 1. Blank lines inside code blocks, math blocks, and frontmatter stay untouched.
	src := "---\ntitle: Safe\n\nauthor: ArcMD\n---\n\n```go\nfunc a() {}\n\n\nfunc b() {}\n```\n\n$$\nx = 1\n\n\ny = 2\n$$\n"
	doc := ImportMarkdown(src)
	if got := blockKindsAndTexts(doc.Blocks); strings.Join(got, "|") != "code:func a() {}\n\n\nfunc b() {}|math:x = 1\n\n\ny = 2" {
		t.Fatalf("code/math/fm internal blank lines corrupted: %v", got)
	}

	// 2. Styled empty paragraphs (with background/align/indent) stay semantic HTML, never plain blank lines.
	styled := document.New()
	tintedEmpty := document.NewBlock("paragraph", "")
	tintedEmpty.Background = "blue"
	styled.Blocks = []*document.Block{
		document.NewBlock("paragraph", "上文"),
		tintedEmpty,
		document.NewBlock("paragraph", "下文"),
	}
	styledMD := ExportMarkdown(styled)
	if !strings.Contains(styledMD, `data-bg="blue"`) {
		t.Fatalf("styled empty paragraph lost background markup:\n%s", styledMD)
	}
	styledRT := ImportMarkdown(styledMD)
	if len(styledRT.Blocks) != 3 || styledRT.Blocks[1].Background != "blue" {
		t.Fatalf("styled empty paragraph round-trip failed: %+v", styledRT.Blocks)
	}

	// 3. Lists: loose list (\n\n) stays intact; 3+ newlines splits with empty paragraph & preserves ordered number.
	loose := ImportMarkdown("- one\n\n- two\n")
	if got := blockKindsAndTexts(loose.Blocks); strings.Join(got, "|") != "bullet:one|bullet:two" {
		t.Fatalf("loose list should have 0 extra blank paragraphs, got %v", got)
	}
	splitBullet := ImportMarkdown("- one\n\n\n- two\n")
	if got := blockKindsAndTexts(splitBullet.Blocks); strings.Join(got, "|") != "bullet:one|paragraph:|bullet:two" {
		t.Fatalf("split bullet list blocks = %v", got)
	}
	freshBullet := splitBullet.Clone()
	freshBullet.ImportSource = ""
	if md := ExportMarkdown(freshBullet); md != "- one\n\n\n- two\n" {
		t.Fatalf("split bullet export = %q", md)
	}

	splitNum := ImportMarkdown("1. first\n\n\n2. second\n")
	if got := blockKindsAndTexts(splitNum.Blocks); strings.Join(got, "|") != "numbered:first|paragraph:|numbered:second" {
		t.Fatalf("split numbered list blocks = %v", got)
	}
	if splitNum.Blocks[2].Start != 2 {
		t.Fatalf("split numbered second Start = %d; want 2", splitNum.Blocks[2].Start)
	}
	freshNum := splitNum.Clone()
	freshNum.ImportSource = ""
	if md := ExportMarkdown(freshNum); md != "1. first\n\n\n2. second\n" {
		t.Fatalf("split numbered export = %q", md)
	}

	// 4. Toggle (<details>) preserves blank lines inside its folded body.
	toggleMD := "<details open>\n<summary>展开详情</summary>\n\n第一行\n\n\n第二行\n\n</details>\n"
	toggleDoc := ImportMarkdown(toggleMD)
	if len(toggleDoc.Blocks) != 1 || toggleDoc.Blocks[0].Kind != "toggle" || toggleDoc.Blocks[0].Text() != "展开详情" {
		t.Fatalf("toggle blocks = %v", blockKindsAndTexts(toggleDoc.Blocks))
	}
	if got := blockKindsAndTexts(toggleDoc.Blocks[0].Children); strings.Join(got, "|") != "paragraph:第一行|paragraph:|paragraph:第二行" {
		t.Fatalf("toggle children = %v", got)
	}
	if toggleDoc.Blocks[0].Children[1].Indent != 0 {
		t.Fatalf("blank paragraph inside toggle Indent = %d; want 0", toggleDoc.Blocks[0].Children[1].Indent)
	}
	freshToggle := toggleDoc.Clone()
	freshToggle.ImportSource = ""
	if out := ExportMarkdown(freshToggle); out != toggleMD {
		t.Fatalf("toggle round-trip:\n got: %q\nwant: %q", out, toggleMD)
	}

	// 5. Multi-column layout preserves blank lines inside each column.
	colMD := "<div class=\"arcmd-columns\" style=\"display:flex;gap:24px\">\n\n<div class=\"arcmd-column\" style=\"flex:1;min-width:0\">\n\n左一\n\n\n左二\n\n</div>\n\n<div class=\"arcmd-column\" style=\"flex:1;min-width:0\">\n\n右一\n\n</div>\n\n</div>\n"
	colDoc := ImportMarkdown(colMD)
	if len(colDoc.Blocks) != 1 || colDoc.Blocks[0].Kind != "columns" {
		t.Fatalf("expected columns block, got %v", blockKindsAndTexts(colDoc.Blocks))
	}
	leftTexts := blockKindsAndTexts(colDoc.Blocks[0].Children[0].Children)
	if strings.Join(leftTexts, "|") != "paragraph:左一|paragraph:|paragraph:左二" {
		t.Fatalf("left column blocks = %v", leftTexts)
	}
	freshCol := colDoc.Clone()
	freshCol.ImportSource = ""
	if out := ExportMarkdown(freshCol); out != colMD {
		t.Fatalf("columns round-trip:\n got: %q\nwant: %q", out, colMD)
	}

	// 6. Search text extraction skips blank-line injection without errors.
	plain, _ := ExtractMarkdownText("第一段\n\n\n\n第二段\n")
	if !strings.Contains(plain, "第一段") || !strings.Contains(plain, "第二段") {
		t.Fatalf("ExtractMarkdownText = %q", plain)
	}
}

func TestEmptyListItemMarkdownRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		source, edited string
	}{
		{"- first\n- \n", "- first\n- next\n"},
		{"- first\n-\n- last\n", "- first\n- next\n- last\n"},
		{"- parent\n  - first\n  - \n", "- parent\n  - first\n  - next\n"},
		{"1. first\n2. \n", "1. first\n2. next\n"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			e, tt := newTester(tc.source)
			focus(e, tt)
			pos := -1
			for _, leaf := range e.Doc.Leaves() {
				if isList(leaf.Block.Kind) && leaf.Block.Text() == "" {
					pos = leaf.Start
					break
				}
			}
			if pos < 0 {
				t.Fatalf("missing empty list item: %v", blockKindsAndTexts(e.Doc.Blocks))
			}
			e.SetSelection(pos, pos)
			tt.Type("next")
			if got := ExportMarkdown(e.Doc); got != tc.edited {
				t.Fatalf("edited list: %q, want %q", got, tc.edited)
			}
			tt.Key(ui.Cmd, ui.KeyZ)
			if got := ExportMarkdown(e.Doc); got != tc.source {
				t.Fatalf("undo: %q, want %q", got, tc.source)
			}
		})
	}
}

func TestBlankLinesEditorLayoutEnterBackspaceAndNoUnfocusedPlaceholder(t *testing.T) {
	normalEd, normalTT := newTester("第一段\n\n第二段\n")
	normalTT.Frame()
	spacedEd, spacedTT := newTester("第一段\n\n\n\n第二段\n")
	spacedTT.Frame()

	normalGap := normalEd.rows[1].y - normalEd.rows[0].y
	spacedGap := spacedEd.rows[3].y - spacedEd.rows[0].y
	if spacedGap <= normalGap+40 {
		t.Fatalf("expected 2 extra blank lines to increase vertical gap significantly: normal=%.1f spaced=%.1f", normalGap, spacedGap)
	}

	// Unfocused empty paragraphs must NOT show the slash placeholder hint; focusing one shows it.
	focus(spacedEd, spacedTT)
	spacedEd.SetSelection(0, 0)
	spacedTT.Frame()
	if spacedTT.HasText("输入「/」插入内容") {
		t.Fatalf("unfocused empty paragraphs should not show placeholder hint: %v", spacedTT.Texts())
	}
	emptyLeaf := spacedEd.Doc.Leaves()[1]
	spacedEd.SetSelection(emptyLeaf.Start, emptyLeaf.Start)
	spacedTT.Frame()
	// Backspace on the empty paragraph removes 1 blank line and persists cleanly.
	spacedTT.Key(0, ui.KeyBackspace)
	spacedTT.Frame()
	if got := ExportMarkdown(spacedEd.Doc); got != "第一段\n\n\n第二段\n" {
		t.Fatalf("after Backspace on one blank line, ExportMarkdown = %q; want %q", got, "第一段\n\n\n第二段\n")
	}

	// Interactive Enter twice at end of paragraph creates 1 blank line that round-trips losslessly.
	ed, tt := newTester("第一段")
	focus(ed, tt)
	end := ui.UTF16Len("第一段")
	ed.SetSelection(end, end)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEnter)
	tt.Type("第二段")
	tt.Frame()
	saved := ExportMarkdown(ed.Doc)
	if saved != "第一段\n\n\n第二段\n" {
		t.Fatalf("Enter x2 saved Markdown = %q; want %q", saved, "第一段\n\n\n第二段\n")
	}
	reopened, rtt := newTester(saved)
	rtt.Frame()
	if len(reopened.Doc.Blocks) != 3 || reopened.Doc.Blocks[1].Text() != "" || reopened.Doc.Blocks[2].Text() != "第二段" {
		t.Fatalf("reopened blocks = %v", blockKindsAndTexts(reopened.Doc.Blocks))
	}
	if abs32((reopened.rows[2].y-reopened.rows[0].y)-(ed.rows[2].y-ed.rows[0].y)) > 0.5 {
		t.Fatalf("reopened vertical spacing drifted: reopened=%.1f orig=%.1f", reopened.rows[2].y-reopened.rows[0].y, ed.rows[2].y-ed.rows[0].y)
	}
}

func TestBlankLinesHTMLExportImportPlainCopyAndVectorPDF(t *testing.T) {
	doc := ImportMarkdown("第一段\n\n\n\n第二段\n")

	// 1. HTML export emits <p><br></p> so browsers render real blank-line height.
	htmlOut := ExportHTML(doc)
	if strings.Contains(htmlOut, "<p></p>") {
		t.Fatalf("ExportHTML should not emit zero-height <p></p>: %s", htmlOut)
	}
	if count := strings.Count(htmlOut, "<p><br></p>"); count != 2 {
		t.Fatalf("ExportHTML <p><br></p> count = %d; want 2\n%s", count, htmlOut)
	}
	pageOut := ExportHTMLPage(doc, HTMLTheme{})
	if count := strings.Count(pageOut, "<p><br></p>"); count != 2 {
		t.Fatalf("ExportHTMLPage <p><br></p> count = %d; want 2", count)
	}

	// 2. HTML import restores <p><br></p> as empty paragraphs while ignoring bare <p></p>.
	imported := ImportHTML("<p>第一段</p><p><br></p><p><br></p><p>第二段</p>")
	if got := blockKindsAndTexts(imported.Blocks); strings.Join(got, "|") != "paragraph:第一段|paragraph:|paragraph:|paragraph:第二段" {
		t.Fatalf("ImportHTML(<p><br></p>) blocks = %v", got)
	}
	inlineBr := ImportHTML("<p>甲<br>乙</p><p></p>")
	if got := blockKindsAndTexts(inlineBr.Blocks); strings.Join(got, "|") != "paragraph:甲|paragraph:乙" {
		t.Fatalf("ImportHTML inline <br> + bare <p></p> blocks = %v", got)
	}

	// 3. Copy as Plain Text matches exact blank-line spacing (1 blank para -> 3 newlines).
	oneBlank := ImportMarkdown("第一段\n\n\n第二段\n")
	if got := exportFragmentPlainText(oneBlank); got != "第一段\n\n\n第二段" {
		t.Fatalf("exportFragmentPlainText(1 blank) = %q; want %q", got, "第一段\n\n\n第二段")
	}
	if got := exportFragmentPlainText(doc); got != "第一段\n\n\n\n第二段" {
		t.Fatalf("exportFragmentPlainText(2 blanks) = %q; want %q", got, "第一段\n\n\n\n第二段")
	}

	// 4. Native Vector PDF export carries the same blank-line vertical spacing.
	renderPDFHeight := func(md string) float32 {
		e, tt := newTester(md)
		tt.Frame()
		var pdfBuf bytes.Buffer
		pw := pdf.NewWriter(&pdfBuf, "blanklines")
		vp := pw.NewVectorPage(595.28, 841.89)
		o := Options{Width: 680, Theme: ui.LightTheme()}
		e.ExportVectorPage(vp, o, 0, e.contentEnd+80, 0, 1, []float32{0}, 680, 960, 40)
		if err := pw.FinishVectorPage(vp); err != nil {
			t.Fatalf("FinishVectorPage: %v", err)
		}
		if err := pw.Close(); err != nil {
			t.Fatalf("pdf Close: %v", err)
		}
		if pdfBuf.Len() == 0 {
			t.Fatal("expected non-empty PDF output")
		}
		return e.rows[len(e.rows)-1].y - e.rows[0].y
	}
	pdfNormal := renderPDFHeight("第一段\n\n第二段\n")
	pdfSpaced := renderPDFHeight("第一段\n\n\n\n第二段\n")
	if pdfSpaced <= pdfNormal+40 {
		t.Fatalf("Vector PDF did not preserve blank line spacing: normal=%.1f spaced=%.1f", pdfNormal, pdfSpaced)
	}
}

func TestBlankLinesSnapshot(t *testing.T) {
	dir := os.Getenv("ARCMD_SNAPSHOT")
	if dir == "" {
		t.Skip("set ARCMD_SNAPSHOT to render blank-lines visual snapshot")
	}
	md := strings.Join([]string{
		"# 段落留白排版演示",
		"",
		"第一段与第二段之间是标准单空行（\\n\\n），保持紧凑常规段距。",
		"",
		"第二段与第三段之间连敲 2 次回车（\\n\\n\\n），渲染 1 行干净空白间距：",
		"",
		"",
		"第三段与第四段之间连敲 3 次回车（\\n\\n\\n\\n），渲染 2 行呼吸感留白：",
		"",
		"",
		"",
		"第四段：无需使用 --- 分割线凑间距，保存为纯标准 .md 无损往返。",
	}, "\n") + "\n"
	ed := New(md)
	img := ui.Render(func() {
		c := ui.Current()
		ui.Box().Style(s.Grow(1), s.Background(s.Palette.Background)).Children(func() {
			View(ed, Options{Width: 820, Theme: c.Theme()})
		})
	}, 820, 620, 2)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, "blank-lines-editor.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestBlankLinesBoundsCapAndSublinearChunkExport(t *testing.T) {
	// 1. Oversized contiguous blank-line runs in Markdown and HTML are capped at
	// maxExplicitBlankLines while unedited ImportSource still round-trips verbatim.
	hugeGap := "Alpha" + strings.Repeat("\n", 2500) + "Beta\n"
	doc := ImportMarkdown(hugeGap)
	if got, want := len(doc.Blocks), maxExplicitBlankLines+2; got != want {
		t.Fatalf("huge gap block count = %d; want %d", got, want)
	}
	if got := ExportMarkdown(doc); got != hugeGap {
		t.Fatal("unedited huge-gap document did not preserve ImportSource verbatim")
	}

	allBlank := ImportMarkdown(strings.Repeat("\n", 2500))
	if got := len(allBlank.Blocks); got != maxExplicitBlankLines {
		t.Fatalf("all-whitespace capped block count = %d; want %d", got, maxExplicitBlankLines)
	}

	hugeHTML := "<p>Start</p>" + strings.Repeat("<p><br></p>", 2000) + "<p>End</p>"
	htmlDoc := ImportHTML(hugeHTML)
	if got, want := len(htmlDoc.Blocks), maxExplicitBlankLines+2; got != want {
		t.Fatalf("huge HTML <p><br></p> block count = %d; want %d", got, want)
	}

	// 2. Deleting an early blank line in a document with thousands of blank-line
	// chunks stays fast via binary search instead of degrading to O(M^2).
	var sb strings.Builder
	sb.WriteString("\n")
	for i := range 600 {
		sb.WriteString("Section\n\n\n\n")
		_ = i
	}
	manyDoc := ImportMarkdown(sb.String())
	// Remove the leading blank paragraph so bucket[0] stays unused while all
	// subsequent blank paragraphs must skip past lastMatchedChunk.
	manyDoc.Blocks = manyDoc.Blocks[1:]
	start := time.Now()
	exported := ExportMarkdown(manyDoc)
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("exportWithSourceChunks took %v on 1,200 blank chunks; expected sublinear binary search", elapsed)
	}
	if strings.HasPrefix(exported, "\n") {
		t.Fatalf("expected deleted leading blank line to be removed, got prefix %q", exported[:16])
	}
}

func TestBlankLinesPlainCopyAndPastePlainSelectionParity(t *testing.T) {
	// 1. Normal Cmd+C on plain paragraphs with explicit blank lines (!rich) must
	// write k+2 newlines ("第一段\n\n\n第二段"), never 2+2k ("第一段\n\n\n\n第二段").
	srcEd, srcTT := newTester("第一段\n\n\n第二段\n")
	focus(srcEd, srcTT)
	srcEd.SetSelection(0, srcEd.Len())
	srcTT.Frame()
	srcTT.Key(ui.Cmd, ui.KeyC)
	if got, want := srcTT.Clipboard(), "第一段\n\n\n第二段"; got != want {
		t.Fatalf("normal Cmd+C plain clipboard = %q; want %q", got, want)
	}

	// 2. Copying [heading, paragraph] (0 blank lines) + Paste as Plain Text into a
	// paragraph creates 2 plain paragraphs with 0 phantom blank lines.
	richEd, richTT := newTester("# 标题\n\n**正文**")
	focus(richEd, richTT)
	richEd.SetSelection(0, richEd.Len())
	richTT.Frame()
	richEd.command("copy", richTT.Clipboard, richTT.SetClipboard)

	dstEd, dstTT := newTester("")
	dstEd.services = richEd.services
	focus(dstEd, dstTT)
	dstTT.SetClipboardData(richTT.ClipboardData())
	dstEd.command("pasteAndMatchStyle", dstTT.Clipboard, dstTT.SetClipboard)
	if got := strings.Join(blockKindsAndTexts(dstEd.Doc.Blocks), "|"); got != "paragraph:标题|paragraph:正文" {
		t.Fatalf("paste plain [heading, paragraph] blocks = %q; want paragraph:标题|paragraph:正文", got)
	}

	// 3. Copying 1 explicit blank line + Paste as Plain Text preserves exact 1 blank
	// paragraph in prose AND exact "A\n\n\nB" inside a code block.
	spacedRich, spacedTT := newTester("**第一段**\n\n\n*第二段*\n")
	focus(spacedRich, spacedTT)
	spacedRich.SetSelection(0, spacedRich.Len())
	spacedTT.Frame()
	spacedRich.command("copy", spacedTT.Clipboard, spacedTT.SetClipboard)

	dstProse, dstProseTT := newTester("")
	focus(dstProse, dstProseTT)
	dstProseTT.SetClipboardData(spacedTT.ClipboardData())
	dstProse.command("pasteAndMatchStyle", dstProseTT.Clipboard, dstProseTT.SetClipboard)
	if got := strings.Join(blockKindsAndTexts(dstProse.Doc.Blocks), "|"); got != "paragraph:第一段|paragraph:|paragraph:第二段" {
		t.Fatalf("paste plain with 1 blank line blocks = %q; want 1 blank paragraph", got)
	}

	dstCode, dstCodeTT := newTester("```txt\n\n```")
	focus(dstCode, dstCodeTT)
	dstCodeTT.SetClipboardData(spacedTT.ClipboardData())
	codeLeaf := dstCode.Doc.Leaves()[0]
	dstCode.SetSelection(codeLeaf.Start, codeLeaf.Start)
	dstCode.command("pasteAndMatchStyle", dstCodeTT.Clipboard, dstCodeTT.SetClipboard)
	if got, want := dstCode.Doc.Blocks[0].Text(), "第一段\n\n\n第二段"; got != want {
		t.Fatalf("paste plain with 1 blank line into code block = %q; want %q", got, want)
	}
}

func TestBlankLinesRawSpacerFastPathUndoTrailingNeighborsAndFragments(t *testing.T) {
	// 1. Fast-path single-leaf typing into an imported <br> clears RawSpacer so
	// Home + Enter inserts a plain blank line instead of <br>, and Undo x2 restores <br>.
	src := "上文\n\n<br>\n\n下文\n"
	ed, tt := newTester(src)
	focus(ed, tt)
	brLeaf := ed.Doc.Leaves()[1]
	if !brLeaf.Block.RawSpacer {
		t.Fatal("expected imported <br> block to have RawSpacer=true")
	}
	ed.SetSelection(brLeaf.Start, brLeaf.Start)
	tt.Frame()
	tt.Type("新内容")
	tt.Frame()
	if ed.Doc.Blocks[1].RawSpacer {
		t.Fatal("fast-path typing into <br> must clear RawSpacer")
	}
	typedLeaf := ed.Doc.Leaves()[1]
	ed.SetSelection(typedLeaf.Start, typedLeaf.Start)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	wantSplit := "上文\n\n\n新内容\n\n下文\n"
	if got := ExportMarkdown(ed.Doc); got != wantSplit {
		t.Fatalf("Home+Enter after typing into <br>:\n got: %q\nwant: %q", got, wantSplit)
	}
	ed.Engine.Undo() // undo Enter split
	ed.Engine.Undo() // undo typing "新内容" (may undo per grapheme/transaction)
	for ed.Engine.CanUndo() {
		ed.Engine.Undo()
	}
	ed.sync()
	if !ed.Doc.Blocks[1].RawSpacer {
		t.Fatal("full Undo did not restore RawSpacer=true on <br> block")
	}
	if got := ExportMarkdown(ed.Doc); got != src {
		t.Fatalf("after full Undo:\n got: %q\nwant: %q", got, src)
	}

	// 2. Trailing <br> after prose or heading survives edits to earlier blocks.
	trailingBr := ImportMarkdown("Alpha\n\nBeta\n\n<br>\n")
	trailingBr.Blocks[0].Runs = []document.Run{{Text: "Alpha edited"}}
	if got, want := ExportMarkdown(trailingBr), "Alpha edited\n\nBeta\n\n<br>\n"; got != want {
		t.Fatalf("trailing <br> after prose edit:\n got: %q\nwant: %q", got, want)
	}
	headingBr := ImportMarkdown("# Title\n\n<br>\n")
	headingBr.Blocks[0].Runs = []document.Run{{Text: "Updated Title"}}
	if got, want := ExportMarkdown(headingBr), "# Updated Title\n\n<br>\n"; got != want {
		t.Fatalf("trailing <br> after heading edit:\n got: %q\nwant: %q", got, want)
	}

	// 3. Editing BOTH neighbors around <br> still preserves the untouched <br>.
	bothEdited := ImportMarkdown("Alpha\n\n<br>\n\nBeta\n")
	bothEdited.Blocks[0].Runs = []document.Run{{Text: "Alpha 2"}}
	bothEdited.Blocks[2].Runs = []document.Run{{Text: "Beta 2"}}
	if got, want := ExportMarkdown(bothEdited), "Alpha 2\n\n<br>\n\nBeta 2\n"; got != want {
		t.Fatalf("editing both neighbors around <br>:\n got: %q\nwant: %q", got, want)
	}

	// 4. Full-document Fragment() and BlocksFragment() clear RawSpacer on copies.
	fragEng := document.NewEngine(ImportMarkdown("Alpha\n\n<br>\n\nBeta\n"))
	end := document.Len(fragEng.Doc.PlainText())
	fragEng.SetSelection(0, end)
	fullFrag := fragEng.Fragment()
	for _, b := range fullFrag.Blocks {
		if b.RawSpacer {
			t.Fatal("full-doc Fragment() leaked RawSpacer=true")
		}
	}
	blkFrag := fragEng.BlocksFragment([]string{fragEng.Doc.Blocks[1].ID})
	if blkFrag.Blocks[0].RawSpacer {
		t.Fatal("BlocksFragment() leaked RawSpacer=true")
	}
}

func TestBlankLinesToggleBoundariesPartsAndEnterGuards(t *testing.T) {
	// 1. Toggle (<details>) preserves leading, trailing, and sole-empty blank lines.
	for _, tc := range []struct {
		name         string
		md           string
		wantTitle    string
		wantChildren string
	}{
		{
			name:         "leading and trailing blank lines inside toggle",
			md:           "<details open>\n<summary>详情</summary>\n\n\n第一行\n\n\n</details>\n",
			wantTitle:    "详情",
			wantChildren: "paragraph:|paragraph:第一行|paragraph:",
		},
		{
			name:         "sole empty line inside open toggle",
			md:           "<details open>\n<summary>空展开</summary>\n\n\n</details>\n",
			wantTitle:    "空展开",
			wantChildren: "paragraph:",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := ImportMarkdown(tc.md)
			if len(doc.Blocks) != 1 || doc.Blocks[0].Kind != "toggle" || doc.Blocks[0].Text() != tc.wantTitle {
				t.Fatalf("imported top blocks = %v; want toggle:%s", blockKindsAndTexts(doc.Blocks), tc.wantTitle)
			}
			if got := strings.Join(blockKindsAndTexts(doc.Blocks[0].Children), "|"); got != tc.wantChildren {
				t.Fatalf("imported children = %q; want %q", got, tc.wantChildren)
			}
			fresh := doc.Clone()
			fresh.ImportSource = ""
			if out := ExportMarkdown(fresh); out != tc.md {
				t.Fatalf("fresh export:\n got: %q\nwant: %q", out, tc.md)
			}
		})
	}

	// 2. ExportMarkdownParts resets numbered list sequence across explicit blank lines.
	numDoc := ImportMarkdown("1. one\n2. two\n\n\n1. restart\n")
	parts := ExportMarkdownParts(numDoc)
	if len(parts) != 4 || parts[2].Text != "" || parts[3].Text != "1. restart" {
		t.Fatalf("ExportMarkdownParts across blank line = %+v", parts)
	}

	// 3. Engine.Enter heading shortcut guards ReadOnly, Folded, and RawSpacer (<br>).
	roEng := document.NewEngine(document.New())
	h := document.NewBlock("heading", "Title")
	h.Level = 1
	roEng.Doc.Blocks = []*document.Block{h, document.NewBlock("paragraph", "")}
	titleEnd := roEng.Doc.Leaves()[0].End
	roEng.SetSelection(titleEnd, titleEnd)
	roEng.ReadOnly = true
	roEng.Enter(false)
	if roEng.Caret != titleEnd {
		t.Fatalf("ReadOnly Enter moved caret from %d to %d", titleEnd, roEng.Caret)
	}

	roEng.ReadOnly = false
	roEng.Doc.Blocks[0].Folded = true
	roEng.SetSelection(titleEnd, titleEnd)
	roEng.Enter(false)
	if len(roEng.Doc.Blocks) != 3 {
		t.Fatalf("Enter on folded heading should split/insert instead of jumping into hidden block, got %d blocks", len(roEng.Doc.Blocks))
	}

	brHeading := document.NewEngineOwned(ImportMarkdown("# Title\n\n<br>\n"))
	hEnd := brHeading.Doc.Leaves()[0].End
	brHeading.SetSelection(hEnd, hEnd)
	brHeading.Enter(false)
	if got := ExportMarkdown(brHeading.Doc); got != "# Title\n\n\n<br>\n" {
		t.Fatalf("Enter after heading before <br>:\n got: %q\nwant: %q", got, "# Title\n\n\n<br>\n")
	}
}

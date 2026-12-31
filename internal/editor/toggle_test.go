package editor

import (
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestToggleMarkdownRoundTrip(t *testing.T) {
	doc := ImportMarkdown("# T\n\n<details>\n<summary>更多 &amp; 细节</summary>\n\n里面的话\n\n- 一项\n\n</details>\n\n后面")
	var kinds []string
	for _, b := range doc.Blocks {
		kinds = append(kinds, b.Kind)
	}
	if strings.Join(kinds, ",") != "heading,toggle,paragraph" {
		t.Fatal(kinds)
	}
	toggle := doc.Blocks[1]
	if toggle.Text() != "更多 & 细节" || !toggle.Folded || len(toggle.Children) != 2 ||
		toggle.Children[0].Kind != "paragraph" || toggle.Children[0].Indent != 0 ||
		toggle.Children[1].Kind != "bullet" || toggle.Children[1].Indent != 0 ||
		doc.Blocks[2].Indent != 0 {
		t.Fatal("toggle content", toggle.Text(), toggle.Folded, toggle.Children)
	}
	if err := doc.Validate(); err != nil {
		t.Fatal(err)
	}
	md := ExportMarkdown(doc)
	if !strings.Contains(md, "<details>\n<summary>更多 &amp; 细节</summary>\n\n里面的话\n\n- 一项\n\n</details>\n\n后面") {
		t.Fatal(md)
	}
	again := ImportMarkdown(md)
	if len(again.Blocks) != len(doc.Blocks) || again.Blocks[1].Kind != "toggle" || len(again.Blocks[1].Children) != 2 || again.Blocks[1].Children[1].Kind != "bullet" {
		t.Fatal("round trip", ExportMarkdown(again))
	}
}

func TestToggleDoesNotAbsorbFollowingIndentedBlock(t *testing.T) {
	// Exact repro from issue #582: </details> immediately followed by an independent data-indent="1" block.
	const src = "<details open>\n<summary>展开的折叠块</summary>\n\n![[assets/blue.png|折叠块内]]\n\n</details>\n\n<p style=\"margin-left:24px\" data-indent=\"1\"><img src=\"assets/blue.png\" alt=\"独立缩进图\"></p>\n"
	e, tt := newTester(src)
	tt.Frame()

	if len(e.Doc.Blocks) != 2 {
		t.Fatalf("top-level blocks = %d; want 2", len(e.Doc.Blocks))
	}
	tg := e.Doc.Blocks[0]
	ind := e.Doc.Blocks[1]
	if tg.Kind != "toggle" || len(tg.Children) != 1 || tg.Children[0].Kind != "image" || tg.Children[0].Text() != "折叠块内" || tg.Children[0].Indent != 0 {
		t.Fatalf("unexpected toggle structure: %+v children=%+v", tg, tg.Children)
	}
	if ind.Kind != "image" || ind.Text() != "独立缩进图" || ind.Indent != 1 {
		t.Fatalf("unexpected independent indented block: %+v", ind)
	}

	// Folding the toggle hides ONLY its own child, NOT the following independent indented block.
	_, expandedH, _, ok := e.PlaceView(Place{Blocks: []string{tg.ID}})
	if !ok || expandedH <= 40 {
		t.Fatalf("expected PlaceView height of expanded toggle to include its child, got h=%g ok=%v", expandedH, ok)
	}
	bounds, _ := tt.Find("文档")
	var f foldButton
	for _, b := range e.foldButtons {
		if b.id == tg.ID {
			f = b
		}
	}
	if !f.always || f.folded {
		t.Fatalf("expected expanded toggle fold button, got %+v", f)
	}
	tt.ClickAt(ui.Point{X: bounds.X + f.rect.X + f.rect.W/2, Y: bounds.Y + f.rect.Y + f.rect.H/2})
	tt.Frame()
	if _, collapsedH, _, ok := e.PlaceView(Place{Blocks: []string{tg.ID}}); !ok || collapsedH >= expandedH {
		t.Fatalf("expected collapsed toggle PlaceView height (%g) < expanded height (%g)", collapsedH, expandedH)
	}
	hidden := e.HiddenBlocks()
	if !e.IsFolded(tg) || hidden[tg.Children[0].ID] != tg.ID {
		t.Fatalf("toggle child should be hidden when collapsed: %v", hidden)
	}
	if hidden[ind.ID] != "" {
		t.Fatalf("independent indented block after </details> must not be hidden when toggle collapses: %v", hidden)
	}

	// Re-serializing (both fresh ExportMarkdown and after editing the independent block) keeps it outside </details>.
	fresh := e.Doc.Clone()
	fresh.ImportSource = ""
	exported := ExportMarkdown(fresh)
	closeIdx := strings.Index(exported, "</details>")
	indIdx := strings.Index(exported, `data-indent="1"`)
	if closeIdx < 0 || indIdx < 0 || indIdx < closeIdx {
		t.Fatalf("independent indented block moved inside </details>:\n%s", exported)
	}
	if !strings.Contains(exported, `alt="独立缩进图"`) {
		t.Fatalf("independent indented block content lost:\n%s", exported)
	}
	reopened := ImportMarkdown(exported)
	if len(reopened.Blocks) != 2 || len(reopened.Blocks[0].Children) != 1 || reopened.Blocks[1].Indent != 1 || reopened.Blocks[1].Text() != "独立缩进图" {
		t.Fatalf("round-trip lost boundary between toggle and independent indented block:\n%s", exported)
	}

	// HTML export also keeps the independent block outside </details>.
	htmlOut := ExportHTML(e.Doc)
	if idxClose, idxInd := strings.Index(htmlOut, "</details>"), strings.Index(htmlOut, "独立缩进图"); idxClose < 0 || idxInd < idxClose {
		t.Fatalf("ExportHTML placed independent block inside </details>:\n%s", htmlOut)
	}

	// Nested <details> followed by independent indented blocks at both inner and outer scopes.
	const nestedSrc = "<details open>\n<summary>外层</summary>\n\n<details open>\n<summary>内层</summary>\n\n内层内容\n\n</details>\n\n<p style=\"margin-left:24px\" data-indent=\"1\">外层内的缩进段</p>\n\n</details>\n\n<p style=\"margin-left:24px\" data-indent=\"1\">外部独立缩进段</p>\n"
	nestedDoc := ImportMarkdown(nestedSrc)
	if len(nestedDoc.Blocks) != 2 || len(nestedDoc.Blocks[0].Children) != 2 ||
		nestedDoc.Blocks[0].Children[0].Kind != "toggle" || len(nestedDoc.Blocks[0].Children[0].Children) != 1 ||
		nestedDoc.Blocks[0].Children[1].Text() != "外层内的缩进段" || nestedDoc.Blocks[0].Children[1].Indent != 1 ||
		nestedDoc.Blocks[1].Text() != "外部独立缩进段" || nestedDoc.Blocks[1].Indent != 1 {
		t.Fatalf("nested toggle + indented siblings structure mismatch: %+v", nestedDoc.Blocks)
	}
	nestedEng := document.NewEngine(nestedDoc)
	nestedEng.ToggleFold(nestedEng.Doc.Blocks[0].Children[0].ID)
	nh := nestedEng.HiddenBlocks()
	if nh[nestedEng.Doc.Blocks[0].Children[0].Children[0].ID] == "" ||
		nh[nestedEng.Doc.Blocks[0].Children[1].ID] != "" ||
		nh[nestedEng.Doc.Blocks[1].ID] != "" {
		t.Fatalf("folding inner toggle hid sibling outside inner </details>: %v", nh)
	}
	nestedFresh := nestedDoc.Clone()
	nestedFresh.ImportSource = ""
	if got := ExportMarkdown(nestedFresh); got != nestedSrc {
		t.Fatalf("nested toggle round-trip:\n got: %q\nwant: %q", got, nestedSrc)
	}
}

func TestSlashToggleAndClickFolds(t *testing.T) {
	e, tt := newTester("A")
	focus(e, tt)
	e.SetSelection(1, 1)
	tt.Key(0, ui.KeyEnter)
	tt.Type("/折叠")
	if !e.slashOpen {
		t.Fatal("slash menu")
	}
	tt.Key(0, ui.KeyEnter)
	if len(e.Doc.Blocks) != 2 || e.Doc.Blocks[1].Kind != "toggle" || len(e.Doc.Blocks[1].Children) != 1 || e.Doc.Blocks[1].Children[0].Indent != 0 {
		t.Fatal("toggle with a line of content", blockTexts(e), len(e.Doc.Blocks))
	}
	tt.Type("标题")
	tt.Key(0, ui.KeyEnter)
	tt.Type("内容")
	if e.Doc.Blocks[1].Children[0].Text() != "内容" || e.Doc.Blocks[1].Children[0].Indent != 0 {
		t.Fatal("writing inside", blockTexts(e))
	}
	tt.Frame()
	bounds, _ := tt.Find("文档")
	var f foldButton
	for _, b := range e.foldButtons {
		if b.id == e.Doc.Blocks[1].ID {
			f = b
		}
	}
	if !f.always || f.folded {
		t.Fatal("a new toggle should show its expanded triangle for editing")
	}
	tt.ClickAt(ui.Point{X: bounds.X + f.rect.X + 8, Y: bounds.Y + f.rect.Y + 8})
	if !e.IsFolded(e.Doc.Blocks[1]) || e.HiddenBlocks()[e.Doc.Blocks[1].Children[0].ID] == "" {
		t.Fatal("clicking the triangle folds it")
	}
	tt.ClickAt(ui.Point{X: bounds.X + f.rect.X + 8, Y: bounds.Y + f.rect.Y + 8})
	if e.IsFolded(e.Doc.Blocks[1]) {
		t.Fatal("clicking again opens it")
	}
	if md := ExportMarkdown(e.Doc); !strings.Contains(md, "<details>") {
		t.Fatalf("new toggle should reopen collapsed after saving:\n%s", md)
	}
}

func TestTabSeparatedPasteMakesTable(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	tt.SetClipboard("名称\t数量\n苹果\t3\n香蕉\t12\n")
	tt.Key(ui.Cmd, ui.KeyV)
	var table *document.Block
	for _, b := range e.Doc.Blocks {
		if b.Kind == "table" {
			table = b
		}
	}
	if table == nil || len(table.Children) != 3 || table.Children[2].Children[1].Text() != "12" {
		t.Fatal("tab-separated rows paste as a table", blockTexts(e))
	}
	// Prose with commas stays prose, unless asked.
	e2, tt2 := newTester("")
	focus(e2, tt2)
	tt2.SetClipboard("Hello, world\nGood, night")
	tt2.Key(ui.Cmd, ui.KeyV)
	if e2.Doc.Blocks[0].Kind == "table" {
		t.Fatal("commas alone are not a table")
	}
	tt2.SetClipboard("a,b\n1,2")
	if !e2.PasteAsTable() {
		t.Fatal("paste as table")
	}
	found := false
	for _, b := range e2.Doc.Blocks {
		found = found || b.Kind == "table"
	}
	if !found {
		t.Fatal("no table from CSV")
	}
}

func TestColumnToolbarSorts(t *testing.T) {
	e, tt := newTester("| 名称 | 数量 |\n|---|---|\n| b | 2 |\n| a | 10 |\n| c | 1 |")
	focus(e, tt)
	id := e.Doc.Blocks[0].ID
	e.SelectTableLine(id, false, 1)
	tt.Frame()
	if err := tt.Click("按此列降序排序"); err != nil {
		t.Fatal(err)
	}
	rows := e.Doc.Blocks[0].Children
	if rows[1].Children[1].Text() != "10" || rows[3].Children[1].Text() != "1" || rows[0].Children[0].Text() != "名称" {
		t.Fatal("sorted by the column, header kept")
	}
}

func TestReadOnlyToggleClickExpandsAndCollapses(t *testing.T) {
	e, tt := newTester("# 标题\n\n<details>\n<summary>下载与安装说明</summary>\n\n安装包说明内容\n\n</details>")
	e.ReadOnly = true
	tt.Frame()

	toggle := e.Doc.Blocks[1]
	child := toggle.Children[0]
	if toggle.Kind != "toggle" || !toggle.Folded || e.HiddenBlocks()[child.ID] == "" {
		t.Fatalf("expected collapsed toggle initially, kind=%q folded=%v hidden=%v", toggle.Kind, toggle.Folded, e.HiddenBlocks())
	}

	bounds, _ := tt.Find("文档")
	var f foldButton
	for _, b := range e.foldButtons {
		if b.id == toggle.ID {
			f = b
		}
	}
	if !f.always || f.rect.W == 0 {
		t.Fatalf("expected fold button for toggle block, got %+v", f)
	}

	// 1. Clicking the triangle expands and collapses in read-only mode.
	tt.ClickAt(ui.Point{X: bounds.X + f.rect.X + f.rect.W/2, Y: bounds.Y + f.rect.Y + f.rect.H/2})
	tt.Frame()
	if e.IsFolded(e.Doc.Blocks[1]) || e.HiddenBlocks()[child.ID] != "" {
		t.Fatal("clicking triangle in read-only mode should expand toggle")
	}
	tt.ClickAt(ui.Point{X: bounds.X + f.rect.X + f.rect.W/2, Y: bounds.Y + f.rect.Y + f.rect.H/2})
	tt.Frame()
	if !e.IsFolded(e.Doc.Blocks[1]) || e.HiddenBlocks()[child.ID] == "" {
		t.Fatal("clicking triangle again in read-only mode should collapse toggle")
	}

	// 2. Clicking the summary text in read-only mode also expands and collapses without editing text.
	beforeText := e.Text()
	leaf, ok := e.Engine.LeafByID(toggle.ID)
	if !ok {
		t.Fatal("missing toggle leaf")
	}
	summaryRect, _, ok := e.BoundsForRange(ui.TextInputRange{Start: leaf.Start, End: leaf.Start + 1})
	if !ok {
		t.Fatal("missing bounds for toggle summary")
	}
	tt.ClickAt(ui.Point{X: summaryRect.X + 6, Y: summaryRect.Y + summaryRect.H/2})
	tt.Frame()
	if e.IsFolded(e.Doc.Blocks[1]) || e.HiddenBlocks()[child.ID] != "" {
		t.Fatal("clicking summary text in read-only mode should expand toggle")
	}
	childLeaf, ok := e.Engine.LeafByID(child.ID)
	if !ok || e.rowAt(childLeaf.Start) == nil {
		t.Fatal("expanded toggle child row should be laid out")
	}
	tt.Advance(600 * time.Millisecond)
	tt.ClickAt(ui.Point{X: summaryRect.X + 6, Y: summaryRect.Y + summaryRect.H/2})
	tt.Frame()
	if !e.IsFolded(e.Doc.Blocks[1]) || e.HiddenBlocks()[child.ID] == "" {
		t.Fatal("clicking summary text again in read-only mode should collapse toggle")
	}
	if e.Text() != beforeText || !e.ReadOnly {
		t.Fatal("toggling in read-only mode must not alter text or ReadOnly state")
	}
}

func TestPasteIntoToggleEndToEnd(t *testing.T) {
	setupToggle := func() (*Editor, *ui.Tester) {
		e, tt := newTester("<details open>\n<summary>折叠</summary>\n\n\n</details>\n\n外部段落")
		focus(e, tt)
		return e, tt
	}

	t.Run("multiline plain text inside toggle stays inside and folds", func(t *testing.T) {
		e, tt := setupToggle()
		innerLeaf, ok := e.Engine.LeafByID(e.Doc.Blocks[0].Children[0].ID)
		if !ok {
			t.Fatal("missing inner paragraph")
		}
		e.SetSelection(innerLeaf.Start, innerLeaf.Start)
		tt.SetClipboard("第一行\n第二行\n第三行")
		tt.Key(ui.Cmd, ui.KeyV)

		tg := e.Doc.Blocks[0]
		if len(e.Doc.Blocks) != 2 || len(tg.Children) != 3 {
			t.Fatalf("top=%d children=%d; want 2, 3 (%v)", len(e.Doc.Blocks), len(tg.Children), blockTexts(e))
		}
		for i, c := range tg.Children {
			if c.Indent != 0 {
				t.Fatalf("child %d indent = %d; want 0", i, c.Indent)
			}
		}
		if e.Doc.Blocks[1].Indent != 0 || e.Doc.Blocks[1].Text() != "外部段落" {
			t.Fatalf("outside block modified: %+v", e.Doc.Blocks[1])
		}
		e.Engine.ToggleFold(tg.ID)
		hidden := e.HiddenBlocks()
		for i, c := range tg.Children {
			if hidden[c.ID] != tg.ID {
				t.Fatalf("child %d not hidden when folded", i)
			}
		}
		if hidden[e.Doc.Blocks[1].ID] != "" {
			t.Fatal("outside block should stay visible")
		}
		md := ExportMarkdown(e.Doc)
		round := ImportMarkdown(md)
		if len(round.Blocks) != 2 || round.Blocks[0].Kind != "toggle" || len(round.Blocks[0].Children) != 3 || round.Blocks[1].Indent != 0 {
			t.Fatalf("markdown round-trip failed:\n%s", md)
		}
	})

	t.Run("multiline markdown with heading list and code stays inside toggle", func(t *testing.T) {
		e, tt := setupToggle()
		innerLeaf, _ := e.Engine.LeafByID(e.Doc.Blocks[0].Children[0].ID)
		e.SetSelection(innerLeaf.Start, innerLeaf.Start)
		tt.SetClipboard("## 小节\n\n- 列表一\n- 列表二\n\n```go\nprintln(1)\n```")
		tt.Key(ui.Cmd, ui.KeyV)

		tg := e.Doc.Blocks[0]
		if len(e.Doc.Blocks) != 2 || len(tg.Children) != 4 {
			t.Fatalf("top=%d children=%d; want 2, 4 (%v)", len(e.Doc.Blocks), len(tg.Children), blockTexts(e))
		}
		for i, c := range tg.Children {
			if c.Indent != 0 {
				t.Fatalf("child %d (%s) indent = %d; want 0", i, c.Kind, c.Indent)
			}
		}
		md := ExportMarkdown(e.Doc)
		if !strings.Contains(md, "## 小节") || !strings.Contains(md, "</details>\n\n外部段落") {
			t.Fatalf("unexpected exported markdown:\n%s", md)
		}
		round := ImportMarkdown(md)
		if len(round.Blocks) != 2 || len(round.Blocks[0].Children) != 4 || round.Blocks[0].Children[0].Kind != "heading" || round.Blocks[1].Indent != 0 {
			t.Fatalf("round-trip lost toggle heading/children: len=%d md=\n%s", len(round.Blocks), md)
		}
		htmlOut := ExportHTML(e.Doc)
		if !strings.Contains(htmlOut, "<details open><summary>折叠</summary>") || !strings.Contains(htmlOut, "<h2>小节</h2>") || !strings.Contains(htmlOut, "</details><p>外部段落</p>") {
			t.Fatalf("unexpected HTML export:\n%s", htmlOut)
		}
	})

	t.Run("HTML rich paste inside toggle", func(t *testing.T) {
		e, tt := setupToggle()
		innerLeaf, _ := e.Engine.LeafByID(e.Doc.Blocks[0].Children[0].ID)
		e.SetSelection(innerLeaf.Start, innerLeaf.Start)
		tt.SetClipboardData(transfer.New(transfer.NewItem(
			transfer.Bytes(transfer.HTML, []byte("<p><strong>加粗</strong></p><p>第二段</p>")),
			transfer.Bytes(transfer.Text, []byte("加粗\n第二段")),
		)))
		tt.Key(ui.Cmd, ui.KeyV)
		if len(e.Doc.Blocks) != 2 || len(e.Doc.Blocks[0].Children) != 2 || e.Doc.Blocks[0].Children[0].Indent != 0 || e.Doc.Blocks[0].Children[1].Indent != 0 {
			t.Fatalf("HTML paste broke toggle children: %v", blockTexts(e))
		}
	})

	t.Run("ArcMD copy-paste and pasteAndMatchStyle inside toggle", func(t *testing.T) {
		src, srcTT := newTester("源一段\n\n源二段")
		focus(src, srcTT)
		src.SetSelection(0, src.Len())
		srcTT.Key(ui.Cmd, ui.KeyC)

		e, tt := setupToggle()
		innerLeaf, _ := e.Engine.LeafByID(e.Doc.Blocks[0].Children[0].ID)
		e.SetSelection(innerLeaf.Start, innerLeaf.Start)
		tt.SetClipboardData(srcTT.ClipboardData())
		tt.Key(ui.Cmd, ui.KeyV)
		if len(e.Doc.Blocks) != 2 || len(e.Doc.Blocks[0].Children) != 2 {
			t.Fatalf("ArcMD fragment paste broke toggle children: %v", blockTexts(e))
		}

		e2, tt2 := setupToggle()
		innerLeaf2, _ := e2.Engine.LeafByID(e2.Doc.Blocks[0].Children[0].ID)
		e2.SetSelection(innerLeaf2.Start, innerLeaf2.Start)
		tt2.SetClipboardData(srcTT.ClipboardData())
		e2.command("pasteAndMatchStyle", tt2.Clipboard, tt2.SetClipboard)
		if len(e2.Doc.Blocks) != 2 || len(e2.Doc.Blocks[0].Children) != 2 {
			t.Fatalf("pasteAndMatchStyle broke toggle children: %v", blockTexts(e2))
		}
	})

	t.Run("multiline paste on toggle header expands and inserts inside", func(t *testing.T) {
		e, tt := newTester("<details>\n<summary>折叠标题</summary>\n\n</details>\n\n外部段落")
		focus(e, tt)
		e.SetSelection(4, 4) // end of "折叠标题"
		tt.SetClipboard("第一行\n第二行")
		tt.Key(ui.Cmd, ui.KeyV)

		tg := e.Doc.Blocks[0]
		if tg.Kind != "toggle" || e.IsFolded(tg) || tg.Text() != "折叠标题第一行" {
			t.Fatalf("toggle header broken: %+v", tg)
		}
		if len(e.Doc.Blocks) != 2 || len(tg.Children) != 1 || tg.Children[0].Text() != "第二行" || tg.Children[0].Indent != 0 || e.Doc.Blocks[1].Indent != 0 {
			t.Fatalf("unexpected blocks after header paste: %v", blockTexts(e))
		}

		// Pasting structured Markdown on a folded toggle header preserves the title and inserts inside.
		e2, tt2 := newTester("<details>\n<summary>折叠标题</summary>\n\n</details>\n\n外部段落")
		focus(e2, tt2)
		e2.SetSelection(4, 4)
		tt2.SetClipboard("- 第一项\n- 第二项")
		tt2.Key(ui.Cmd, ui.KeyV)
		tg2 := e2.Doc.Blocks[0]
		if tg2.Kind != "toggle" || e2.IsFolded(tg2) || tg2.Text() != "折叠标题" {
			t.Fatalf("toggle header broken on rich paste: %+v", tg2)
		}
		if len(e2.Doc.Blocks) != 2 || len(tg2.Children) != 2 || tg2.Children[0].Indent != 0 || tg2.Children[1].Indent != 0 || e2.Doc.Blocks[1].Indent != 0 {
			t.Fatalf("unexpected blocks after rich header paste: %v", blockTexts(e2))
		}
		tt2.Frame()
		bounds, _ := tt2.Find("文档")
		var f foldButton
		for _, b := range e2.foldButtons {
			if b.id == tg2.ID {
				f = b
			}
		}
		if f.rect.W == 0 {
			t.Fatal("missing fold button")
		}
		tt2.ClickAt(ui.Point{X: bounds.X + f.rect.X + f.rect.W/2, Y: bounds.Y + f.rect.Y + f.rect.H/2})
		if !e2.IsFolded(tg2) || e2.HiddenBlocks()[tg2.Children[0].ID] == "" || e2.HiddenBlocks()[tg2.Children[1].ID] == "" {
			t.Fatalf("toggle triangle failed to collapse pasted children: %v", e2.HiddenBlocks())
		}
	})
}

func TestToggleSourceSplitFlashOnlyTargetedLine(t *testing.T) {
	md := strings.Join([]string{
		"<details open>",
		"<summary>外层折叠</summary>",
		"",
		"第一段子内容",
		"",
		"![折叠图](a.png)",
		"",
		"<details open>",
		"<summary>内层折叠</summary>",
		"",
		"内层正文",
		"",
		"</details>",
		"",
		"</details>",
	}, "\n")
	e, tt := newTester(md)
	tt.Frame()

	sm := BuildMarkdownSourceMap(md)
	outer := e.Doc.Blocks[0]
	childPara := outer.Children[0]
	childImg := outer.Children[1]
	inner := outer.Children[2]
	innerChild := inner.Children[0]

	fullOuterSpan, ok := e.blockSpan(outer.ID)
	if !ok || fullOuterSpan.H <= 80 {
		t.Fatalf("expected full outer toggle blockSpan > 80, got %+v ok=%v", fullOuterSpan, ok)
	}

	runeAt := func(needle string) int {
		idx := strings.Index(md, needle)
		if idx < 0 {
			t.Fatalf("needle %q not found", needle)
		}
		return len([]rune(md[:idx]))
	}
	locate := func(needle string) (string, ui.Rect) {
		anchor, _, frac := sm.AnchorAtRuneOffset(e.Doc, runeAt(needle))
		e.LocateAnchorAt(anchor, frac, 120, true)
		tt.Frame()
		id := e.FlashingBlock()
		rect, found := e.flashSpan(id)
		if !found {
			t.Fatalf("flashSpan(%q) for %q not found", id, needle)
		}
		return id, rect
	}

	// Clicking summary highlights only the summary row, not the entire toggle body.
	sumID, sumRect := locate("外层折叠")
	if sumID != outer.ID {
		t.Fatalf("summary flash ID = %q, want %q", sumID, outer.ID)
	}
	if sumRect.H >= fullOuterSpan.H*0.5 {
		t.Fatalf("summary flash height %.1f should be single row, not full toggle %.1f", sumRect.H, fullOuterSpan.H)
	}

	// Clicking a child paragraph highlights only that child paragraph.
	paraID, paraRect := locate("第一段子内容")
	if paraID != childPara.ID {
		t.Fatalf("child paragraph flash ID = %q, want %q", paraID, childPara.ID)
	}
	if paraRect.Y <= sumRect.Y || paraRect.H >= fullOuterSpan.H*0.5 {
		t.Fatalf("unexpected child paragraph flash rect %+v (summary=%+v full=%.1f)", paraRect, sumRect, fullOuterSpan.H)
	}

	// Clicking a child image highlights only that image block.
	imgID, imgRect := locate("![折叠图]")
	if imgID != childImg.ID {
		t.Fatalf("child image flash ID = %q, want %q", imgID, childImg.ID)
	}
	if imgRect.Y <= paraRect.Y {
		t.Fatalf("expected child image flash below paragraph: img=%+v para=%+v", imgRect, paraRect)
	}

	// Clicking a nested toggle's child highlights only that grandchild.
	deepID, deepRect := locate("内层正文")
	if deepID != innerChild.ID {
		t.Fatalf("nested child flash ID = %q, want %q", deepID, innerChild.ID)
	}
	if deepRect.Y <= imgRect.Y {
		t.Fatalf("expected nested child flash below image: deep=%+v img=%+v", deepRect, imgRect)
	}

	// Collapsing the inner toggle falls back to flashing the visible inner toggle summary.
	e.Engine.ToggleFold(inner.ID)
	tt.Frame()
	foldedInnerID, _ := locate("内层正文")
	if foldedInnerID != inner.ID {
		t.Fatalf("collapsed inner fallback flash ID = %q, want %q", foldedInnerID, inner.ID)
	}

	// Collapsing the outer toggle falls back to flashing the visible outer toggle summary.
	e.Engine.ToggleFold(outer.ID)
	tt.Frame()
	foldedOuterID, _ := locate("内层正文")
	if foldedOuterID != outer.ID {
		t.Fatalf("collapsed outer fallback flash ID = %q, want %q", foldedOuterID, outer.ID)
	}
}

func TestToggleChildHoverHandleAndMenu(t *testing.T) {
	md := strings.Join([]string{
		"<details open>",
		"<summary>折叠标题</summary>",
		"",
		"子行一",
		"",
		"子行二",
		"",
		"## 子标题",
		"",
		"</details>",
		"",
		"外部段落",
	}, "\n")
	e, tt := newTester(md)
	focus(e, tt)
	tt.Frame()

	bounds, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing editor surface")
	}
	tg := e.Doc.Blocks[0]
	c0, c1, cHead := tg.Children[0], tg.Children[1], tg.Children[2]
	tgHandle := e.handles[e.handleIDs[tg.ID]]
	c0Handle := e.childHandles[e.childHandleIDs[c0.ID]]
	c1Handle := e.childHandles[e.childHandleIDs[c1.ID]]
	headHandle := e.childHandles[e.childHandleIDs[cHead.ID]]

	if c0Handle.rect.Y <= tgHandle.rect.Y {
		t.Fatalf("child 0 handle Y %.1f should be below toggle header handle Y %.1f", c0Handle.rect.Y, tgHandle.rect.Y)
	}
	if c1Handle.rect.Y <= c0Handle.rect.Y {
		t.Fatalf("child 1 handle Y %.1f should be below child 0 handle Y %.1f", c1Handle.rect.Y, c0Handle.rect.Y)
	}

	// Hovering a child row targets that child's handle instead of the toggle header.
	tt.MoveTo(ui.Point{X: bounds.X + e.padding + 40, Y: bounds.Y + c0Handle.rect.Y + c0Handle.rect.H/2})
	tt.Frame()
	if e.hoverID != c0.ID {
		t.Fatalf("hovering child 0 set hoverID=%q, want %q", e.hoverID, c0.ID)
	}
	if !e.hoveredHandleButton(c0Handle.rect.X+c0Handle.rect.W/2, c0Handle.rect.Y+c0Handle.rect.H/2) {
		t.Fatal("expected child 0 grip button hit to be reported by hoveredHandleButton")
	}
	if !e.hoveredHandleButton(c0Handle.plus().X+c0Handle.plus().W/2, c0Handle.plus().Y+c0Handle.plus().H/2) {
		t.Fatal("expected child 0 plus button hit to be reported by hoveredHandleButton")
	}

	// Hovering the nested heading targets it so its H2 fold control activates.
	tt.MoveTo(ui.Point{X: bounds.X + e.padding + 40, Y: bounds.Y + headHandle.rect.Y + headHandle.rect.H/2})
	tt.Frame()
	if e.hoverID != cHead.ID {
		t.Fatalf("hovering nested heading set hoverID=%q, want %q", e.hoverID, cHead.ID)
	}

	// Clicking '+' on child 0 inserts a new empty paragraph inside toggle.Children right below child 0.
	plus := c0Handle.plus()
	tt.ClickAt(ui.Point{X: bounds.X + plus.X + plus.W/2, Y: bounds.Y + plus.Y + plus.H/2})
	tt.Frame()
	if len(e.Doc.Blocks) != 2 || len(tg.Children) != 4 || tg.Children[1].Text() != "" {
		t.Fatalf("clicking child '+' broke toggle structure: top=%d children=%d", len(e.Doc.Blocks), len(tg.Children))
	}
	e.Undo()
	tt.Frame()
	tg = e.Doc.Blocks[0]
	c0, c1 = tg.Children[0], tg.Children[1]

	// Clicking grip on child 0 opens its block menu; "下移" reorders inside toggle.Children.
	c0Handle = e.childHandles[e.childHandleIDs[c0.ID]]
	tt.ClickAt(ui.Point{X: bounds.X + c0Handle.rect.X + c0Handle.rect.W/2, Y: bounds.Y + c0Handle.rect.Y + c0Handle.rect.H/2})
	tt.Frame()
	if !e.menuOpen || e.menuID != c0.ID {
		t.Fatalf("clicking child grip did not open child block menu: open=%v menuID=%q want %q", e.menuOpen, e.menuID, c0.ID)
	}
	if err := tt.Click("下移"); err != nil {
		t.Fatalf("click 下移: %v", err)
	}
	tt.Frame()
	if tg.Children[0].ID != c1.ID || tg.Children[1].ID != c0.ID {
		t.Fatalf("after 下移 children = [%q, %q], want [%q, %q]", tg.Children[0].Text(), tg.Children[1].Text(), c1.Text(), c0.Text())
	}

	// Dragging child 0's grip back above child 1 reorders it within toggle.Children.
	c0Handle = e.childHandles[e.childHandleIDs[c0.ID]]
	c1Handle = e.childHandles[e.childHandleIDs[c1.ID]]
	tt.Drag(
		ui.Point{X: bounds.X + c0Handle.rect.X + c0Handle.rect.W/2, Y: bounds.Y + c0Handle.rect.Y + c0Handle.rect.H/2},
		ui.Point{X: bounds.X + c1Handle.rect.X + c1Handle.rect.W/2, Y: bounds.Y + c1Handle.top + 4},
	)
	tt.Frame()
	if tg.Children[0].ID != c0.ID || tg.Children[1].ID != c1.ID {
		t.Fatalf("after dragging child grip children = [%q, %q], want [%q, %q]", tg.Children[0].Text(), tg.Children[1].Text(), c0.Text(), c1.Text())
	}

	// Clicking "在下方添加" in child 0's block menu inserts a '/' paragraph inside toggle.Children.
	c0Handle = e.childHandles[e.childHandleIDs[c0.ID]]
	tt.ClickAt(ui.Point{X: bounds.X + c0Handle.rect.X + c0Handle.rect.W/2, Y: bounds.Y + c0Handle.rect.Y + c0Handle.rect.H/2})
	tt.Frame()
	if err := tt.Click("在下方添加"); err != nil {
		t.Fatalf("click 在下方添加: %v", err)
	}
	tt.Frame()
	if len(e.Doc.Blocks) != 2 || len(tg.Children) != 4 || tg.Children[1].Text() != "/" || !e.slashOpen {
		t.Fatalf("在下方添加 on toggle child failed: top=%d children=%d c1=%q slashOpen=%v", len(e.Doc.Blocks), len(tg.Children), tg.Children[1].Text(), e.slashOpen)
	}
}

func TestToggleCrossBoundaryDragAndTrailingHover(t *testing.T) {
	md := strings.Join([]string{
		"开头段落",
		"",
		"<details open>",
		"<summary>折叠标题</summary>",
		"",
		"子行一",
		"",
		"子行二",
		"",
		"</details>",
	}, "\n")
	e, tt := newTester(md)
	focus(e, tt)
	tt.Frame()

	bounds, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing editor surface")
	}

	// 1. Moving the pointer into empty space below a trailing expanded toggle
	// keeps both the hover handle and bookmark target on the last visible child.
	tg := e.Doc.Blocks[1]
	c0, c1 := tg.Children[0], tg.Children[1]
	c1Handle := e.childHandles[e.childHandleIDs[c1.ID]]
	tt.MoveTo(ui.Point{X: bounds.X + e.padding + 40, Y: bounds.Y + c1Handle.bottom + 80})
	tt.Frame()
	if e.hoverID != c1.ID {
		t.Fatalf("empty space below trailing toggle set hoverID=%q, want last child %q (toggle=%q)", e.hoverID, c1.ID, tg.ID)
	}
	if bm := e.hoveredBookmarkID(); bm != c1.ID {
		t.Fatalf("empty space below trailing toggle hoveredBookmarkID=%q, want %q", bm, c1.ID)
	}

	// 2. Dragging a toggle child above the leading top-level paragraph activates
	// tree drag (floating card + target slot) and moves the child out of the toggle.
	p0 := e.Doc.Blocks[0]
	p0Handle := e.handles[e.handleIDs[p0.ID]]
	c0Handle := e.childHandles[e.childHandleIDs[c0.ID]]
	startPt := ui.Point{X: bounds.X + c0Handle.rect.X + c0Handle.rect.W/2, Y: bounds.Y + c0Handle.rect.Y + c0Handle.rect.H/2}
	aboveP0 := ui.Point{X: bounds.X + p0Handle.rect.X + p0Handle.rect.W/2, Y: bounds.Y + p0Handle.top + 4}

	tt.Press(startPt, 0)
	tt.MoveTo(aboveP0)
	tt.Advance(50 * time.Millisecond)
	tt.Frame()
	plan := e.currentDragPlan()
	if !plan.active || !plan.isTree || plan.dragID != c0.ID || plan.destParentID != "" || plan.insertAt != 0 {
		t.Fatalf("mid-drag plan = %+v, want active tree drag to top-level index 0", plan)
	}
	if abs32(plan.slotW-e.bodyWidth()) > 1 {
		t.Fatalf("top-level target slot width = %.1f, want bodyWidth %.1f", plan.slotW, e.bodyWidth())
	}
	if e.motion.dragShifts[p0.ID] <= 0 || e.motion.dragShifts[tg.ID] <= 0 {
		t.Fatalf("expected p0 and toggle header to shift down during upward child drag, got shifts p0=%.1f tg=%.1f",
			e.motion.dragShifts[p0.ID], e.motion.dragShifts[tg.ID])
	}
	if e.motion.dragShifts[c1.ID] != 0 {
		t.Fatalf("sibling below dragged child should not shift down, got %.1f", e.motion.dragShifts[c1.ID])
	}
	tt.Release(aboveP0)
	tt.Frame()

	if len(e.Doc.Blocks) != 3 || e.Doc.Blocks[0].ID != c0.ID || e.Doc.Blocks[1].ID != p0.ID || e.Doc.Blocks[2].ID != tg.ID {
		t.Fatalf("after dragging child out above p0: top blocks = %v", blockTexts(e))
	}
	if len(e.Doc.Blocks[2].Children) != 1 || e.Doc.Blocks[2].Children[0].ID != c1.ID {
		t.Fatalf("toggle children after drag-out = %+v, want only c1", e.Doc.Blocks[2].Children)
	}

	// 3. Dragging a top-level paragraph down onto the expanded toggle header drops it inside the toggle.
	p0Handle = e.handles[e.handleIDs[p0.ID]]
	tgHandle := e.handles[e.handleIDs[tg.ID]]
	tt.Drag(
		ui.Point{X: bounds.X + p0Handle.rect.X + p0Handle.rect.W/2, Y: bounds.Y + p0Handle.rect.Y + p0Handle.rect.H/2},
		ui.Point{X: bounds.X + tgHandle.rect.X + tgHandle.rect.W/2, Y: bounds.Y + tgHandle.top + 8},
	)
	tt.Frame()
	if len(e.Doc.Blocks) != 2 || e.Doc.Blocks[1].ID != tg.ID || len(e.Doc.Blocks[1].Children) != 2 || e.Doc.Blocks[1].Children[0].ID != p0.ID {
		t.Fatalf("dragging top-level block into expanded toggle failed: top=%d children=%d", len(e.Doc.Blocks), len(e.Doc.Blocks[1].Children))
	}

	// 4. Dragging the last child down into empty space below a trailing toggle
	// keeps the placeholder slot flush with the last child's landing Y (widened
	// to full body width) and moves it out after the toggle on release.
	c1Handle = e.childHandles[e.childHandleIDs[c1.ID]]
	c1Start := ui.Point{X: bounds.X + c1Handle.rect.X + c1Handle.rect.W/2, Y: bounds.Y + c1Handle.rect.Y + c1Handle.rect.H/2}
	belowEnd := ui.Point{X: c1Start.X, Y: bounds.Y + c1Handle.bottom + 40}
	tt.Press(c1Start, 0)
	tt.MoveTo(belowEnd)
	tt.Frame()
	if endPlan := e.currentDragPlan(); !endPlan.active || !endPlan.dropEnd || abs32(endPlan.slotY-c1Handle.top) > 1 || abs32(endPlan.slotW-e.bodyWidth()) > 1 {
		t.Fatalf("dropEnd placeholder mismatch: plan=%+v want slotY=%.1f slotW=%.1f", endPlan, c1Handle.top, e.bodyWidth())
	}
	tt.Release(belowEnd)
	tt.Frame()
	if len(e.Doc.Blocks) != 3 || e.Doc.Blocks[2].ID != c1.ID || len(e.Doc.Blocks[1].Children) != 1 {
		t.Fatalf("dragging last child below trailing toggle failed: top=%d last=%q children=%d",
			len(e.Doc.Blocks), e.Doc.Blocks[len(e.Doc.Blocks)-1].Text(), len(e.Doc.Blocks[1].Children))
	}
}

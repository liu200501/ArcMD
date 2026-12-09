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
	if strings.Join(kinds, ",") != "heading,toggle,paragraph,bullet,paragraph" {
		t.Fatal(kinds)
	}
	toggle := doc.Blocks[1]
	if toggle.Text() != "更多 & 细节" || !toggle.Folded || doc.Blocks[2].Indent != 1 || doc.Blocks[3].Indent != 1 || doc.Blocks[4].Indent != 0 {
		t.Fatal("toggle content", toggle.Text(), toggle.Folded, doc.Blocks[2].Indent)
	}
	if err := doc.Validate(); err != nil {
		t.Fatal(err)
	}
	md := ExportMarkdown(doc)
	if !strings.Contains(md, "<details>\n<summary>更多 &amp; 细节</summary>\n\n里面的话\n\n- 一项\n\n</details>\n\n后面") {
		t.Fatal(md)
	}
	again := ImportMarkdown(md)
	if len(again.Blocks) != len(doc.Blocks) || again.Blocks[1].Kind != "toggle" || again.Blocks[3].Indent != 1 {
		t.Fatal("round trip", ExportMarkdown(again))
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
	if e.Doc.Blocks[1].Kind != "toggle" || len(e.Doc.Blocks) != 3 || e.Doc.Blocks[2].Indent != 1 {
		t.Fatal("toggle with a line of content", blockTexts(e), len(e.Doc.Blocks))
	}
	tt.Type("标题")
	tt.Key(0, ui.KeyEnter)
	tt.Type("内容")
	if e.Doc.Blocks[2].Text() != "内容" || e.Doc.Blocks[2].Indent != 1 {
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
	if !e.IsFolded(e.Doc.Blocks[1]) || e.HiddenBlocks()[e.Doc.Blocks[2].ID] == "" {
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
	child := e.Doc.Blocks[2]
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
		innerLeaf, ok := e.Engine.LeafByID(e.Doc.Blocks[1].ID)
		if !ok {
			t.Fatal("missing inner paragraph")
		}
		e.SetSelection(innerLeaf.Start, innerLeaf.Start)
		tt.SetClipboard("第一行\n第二行\n第三行")
		tt.Key(ui.Cmd, ui.KeyV)

		if len(e.Doc.Blocks) != 5 {
			t.Fatalf("blocks = %d; want 5 (%v)", len(e.Doc.Blocks), blockTexts(e))
		}
		for i := 1; i <= 3; i++ {
			if e.Doc.Blocks[i].Indent != 1 {
				t.Fatalf("block %d indent = %d; want 1", i, e.Doc.Blocks[i].Indent)
			}
		}
		if e.Doc.Blocks[4].Indent != 0 || e.Doc.Blocks[4].Text() != "外部段落" {
			t.Fatalf("outside block modified: %+v", e.Doc.Blocks[4])
		}
		e.Engine.ToggleFold(e.Doc.Blocks[0].ID)
		hidden := e.HiddenBlocks()
		for i := 1; i <= 3; i++ {
			if hidden[e.Doc.Blocks[i].ID] != e.Doc.Blocks[0].ID {
				t.Fatalf("block %d not hidden when folded", i)
			}
		}
		if hidden[e.Doc.Blocks[4].ID] != "" {
			t.Fatal("outside block should stay visible")
		}
		md := ExportMarkdown(e.Doc)
		round := ImportMarkdown(md)
		if len(round.Blocks) != 5 || round.Blocks[0].Kind != "toggle" || round.Blocks[4].Indent != 0 {
			t.Fatalf("markdown round-trip failed:\n%s", md)
		}
	})

	t.Run("multiline markdown with heading list and code stays inside toggle", func(t *testing.T) {
		e, tt := setupToggle()
		innerLeaf, _ := e.Engine.LeafByID(e.Doc.Blocks[1].ID)
		e.SetSelection(innerLeaf.Start, innerLeaf.Start)
		tt.SetClipboard("## 小节\n\n- 列表一\n- 列表二\n\n```go\nprintln(1)\n```")
		tt.Key(ui.Cmd, ui.KeyV)

		if len(e.Doc.Blocks) != 6 {
			t.Fatalf("blocks = %d; want 6 (%v)", len(e.Doc.Blocks), blockTexts(e))
		}
		for i := 1; i <= 4; i++ {
			if e.Doc.Blocks[i].Indent != 1 {
				t.Fatalf("block %d (%s) indent = %d; want 1", i, e.Doc.Blocks[i].Kind, e.Doc.Blocks[i].Indent)
			}
		}
		md := ExportMarkdown(e.Doc)
		if !strings.Contains(md, "## 小节") || !strings.Contains(md, "</details>\n\n外部段落") {
			t.Fatalf("unexpected exported markdown:\n%s", md)
		}
		round := ImportMarkdown(md)
		if len(round.Blocks) != 6 || round.Blocks[1].Kind != "heading" || round.Blocks[1].Indent != 1 || round.Blocks[5].Indent != 0 {
			t.Fatalf("round-trip lost toggle heading/indent: len=%d md=\n%s", len(round.Blocks), md)
		}
		htmlOut := ExportHTML(e.Doc)
		if !strings.Contains(htmlOut, "<details open><summary>折叠</summary>") || !strings.Contains(htmlOut, "<h2>小节</h2>") || !strings.Contains(htmlOut, "</details><p>外部段落</p>") {
			t.Fatalf("unexpected HTML export:\n%s", htmlOut)
		}
	})

	t.Run("HTML rich paste inside toggle", func(t *testing.T) {
		e, tt := setupToggle()
		innerLeaf, _ := e.Engine.LeafByID(e.Doc.Blocks[1].ID)
		e.SetSelection(innerLeaf.Start, innerLeaf.Start)
		tt.SetClipboardData(transfer.New(transfer.NewItem(
			transfer.Bytes(transfer.HTML, []byte("<p><strong>加粗</strong></p><p>第二段</p>")),
			transfer.Bytes(transfer.Text, []byte("加粗\n第二段")),
		)))
		tt.Key(ui.Cmd, ui.KeyV)
		if len(e.Doc.Blocks) != 4 || e.Doc.Blocks[1].Indent != 1 || e.Doc.Blocks[2].Indent != 1 {
			t.Fatalf("HTML paste broke toggle indent: %v", blockTexts(e))
		}
	})

	t.Run("ArcMD copy-paste and pasteAndMatchStyle inside toggle", func(t *testing.T) {
		src, srcTT := newTester("源一段\n\n源二段")
		focus(src, srcTT)
		src.SetSelection(0, src.Len())
		srcTT.Key(ui.Cmd, ui.KeyC)

		e, tt := setupToggle()
		innerLeaf, _ := e.Engine.LeafByID(e.Doc.Blocks[1].ID)
		e.SetSelection(innerLeaf.Start, innerLeaf.Start)
		tt.SetClipboardData(srcTT.ClipboardData())
		tt.Key(ui.Cmd, ui.KeyV)
		if len(e.Doc.Blocks) != 4 || e.Doc.Blocks[1].Indent != 1 || e.Doc.Blocks[2].Indent != 1 {
			t.Fatalf("ArcMD fragment paste broke indent: %v", blockTexts(e))
		}

		e2, tt2 := setupToggle()
		innerLeaf2, _ := e2.Engine.LeafByID(e2.Doc.Blocks[1].ID)
		e2.SetSelection(innerLeaf2.Start, innerLeaf2.Start)
		tt2.SetClipboardData(srcTT.ClipboardData())
		e2.command("pasteAndMatchStyle", tt2.Clipboard, tt2.SetClipboard)
		if len(e2.Doc.Blocks) != 4 || e2.Doc.Blocks[1].Indent != 1 || e2.Doc.Blocks[2].Indent != 1 {
			t.Fatalf("pasteAndMatchStyle broke indent: %v", blockTexts(e2))
		}
	})

	t.Run("multiline paste on toggle header expands and inserts inside", func(t *testing.T) {
		e, tt := newTester("<details>\n<summary>折叠标题</summary>\n\n</details>\n\n外部段落")
		focus(e, tt)
		e.SetSelection(4, 4) // end of "折叠标题"
		tt.SetClipboard("第一行\n第二行")
		tt.Key(ui.Cmd, ui.KeyV)

		if e.Doc.Blocks[0].Kind != "toggle" || e.IsFolded(e.Doc.Blocks[0]) || e.Doc.Blocks[0].Text() != "折叠标题第一行" {
			t.Fatalf("toggle header broken: %+v", e.Doc.Blocks[0])
		}
		if len(e.Doc.Blocks) != 3 || e.Doc.Blocks[1].Text() != "第二行" || e.Doc.Blocks[1].Indent != 1 || e.Doc.Blocks[2].Indent != 0 {
			t.Fatalf("unexpected blocks after header paste: %v", blockTexts(e))
		}

		// Pasting structured Markdown on a folded toggle header preserves the title and inserts inside.
		e2, tt2 := newTester("<details>\n<summary>折叠标题</summary>\n\n</details>\n\n外部段落")
		focus(e2, tt2)
		e2.SetSelection(4, 4)
		tt2.SetClipboard("- 第一项\n- 第二项")
		tt2.Key(ui.Cmd, ui.KeyV)
		if e2.Doc.Blocks[0].Kind != "toggle" || e2.IsFolded(e2.Doc.Blocks[0]) || e2.Doc.Blocks[0].Text() != "折叠标题" {
			t.Fatalf("toggle header broken on rich paste: %+v", e2.Doc.Blocks[0])
		}
		if len(e2.Doc.Blocks) != 4 || e2.Doc.Blocks[1].Indent != 1 || e2.Doc.Blocks[2].Indent != 1 || e2.Doc.Blocks[3].Indent != 0 {
			t.Fatalf("unexpected blocks after rich header paste: %v", blockTexts(e2))
		}
		tt2.Frame()
		bounds, _ := tt2.Find("文档")
		var f foldButton
		for _, b := range e2.foldButtons {
			if b.id == e2.Doc.Blocks[0].ID {
				f = b
			}
		}
		if f.rect.W == 0 {
			t.Fatal("missing fold button")
		}
		tt2.ClickAt(ui.Point{X: bounds.X + f.rect.X + f.rect.W/2, Y: bounds.Y + f.rect.Y + f.rect.H/2})
		if !e2.IsFolded(e2.Doc.Blocks[0]) || e2.HiddenBlocks()[e2.Doc.Blocks[1].ID] == "" || e2.HiddenBlocks()[e2.Doc.Blocks[2].ID] == "" {
			t.Fatalf("toggle triangle failed to collapse pasted children: %v", e2.HiddenBlocks())
		}
	})
}

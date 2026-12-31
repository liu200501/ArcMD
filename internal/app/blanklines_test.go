package app

import (
	"testing"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

func TestBlankLinesNewDocEnterSaveReopenAndPasteNoTrailingGhost(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()

	// 1. Cmd+N -> type title -> Enter -> write body with blank lines -> Cmd+S.
	// Pressing Enter at the end of the new doc's title must enter the waiting
	// template body paragraph instead of leaving an orphaned trailing blank line.
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	if a.doc == nil {
		t.Fatal("Cmd+N did not open a new document")
	}
	tt.Type("空白测试")
	tt.Key(0, ui.KeyEnter)
	tt.Type("段落 A")
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEnter)
	tt.Type("段落 B")
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEnter)
	tt.Type("段落 C")
	tt.Frame()

	tt.Key(ui.Cmd, ui.KeyS)
	tt.Frame()
	rel := a.doc.rel
	disk, err := vault.Read(sp.Root, rel)
	if err != nil {
		t.Fatalf("vault.Read(%q): %v", rel, err)
	}
	want := "# 空白测试\n\n段落 A\n\n\n段落 B\n\n\n\n段落 C\n"
	if disk != want {
		t.Fatalf("new doc saved markdown:\n got: %q\nwant: %q", disk, want)
	}

	// Reopening from disk preserves the exact block structure and no ghost trailing block.
	a.open(rel)
	tt.Frame()
	if got := len(a.doc.ed.Doc.Blocks); got != 7 {
		t.Fatalf("reopened block count = %d; want 7", got)
	}
	if last := a.doc.ed.Doc.Blocks[len(a.doc.ed.Doc.Blocks)-1]; last.Text() != "段落 C" {
		t.Fatalf("last block = %q; want 段落 C", last.Text())
	}

	// 2. Cmd+N -> type title -> Enter x2 -> type body -> Cmd+S preserves 1 blank line after title.
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	tt.Type("标题后留白")
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEnter)
	tt.Type("首段正文")
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyS)
	tt.Frame()
	disk2, err := vault.Read(sp.Root, a.doc.rel)
	if err != nil {
		t.Fatalf("vault.Read(%q): %v", a.doc.rel, err)
	}
	want2 := "# 标题后留白\n\n\n首段正文\n"
	if disk2 != want2 {
		t.Fatalf("title + Enter x2 saved markdown:\n got: %q\nwant: %q", disk2, want2)
	}

	// 3. Pressing Enter at the end of the title on an existing document that already
	// has content ([heading, empty, body]) still inserts an additional blank line.
	hLeaf := a.doc.ed.Doc.Leaves()[0]
	a.doc.ed.SetSelection(hLeaf.End, hLeaf.End)
	a.doc.ed.Focus()
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyS)
	tt.Frame()
	disk2More, err := vault.Read(sp.Root, a.doc.rel)
	if err != nil {
		t.Fatalf("vault.Read(%q): %v", a.doc.rel, err)
	}
	want2More := "# 标题后留白\n\n\n\n首段正文\n"
	if disk2More != want2More {
		t.Fatalf("Enter at end of heading with body:\n got: %q\nwant: %q", disk2More, want2More)
	}

	// 4. Copy paragraphs with blank line -> Cmd+N -> type title -> Enter -> Cmd+V -> Cmd+S.
	// Pasting into a new doc after Enter must not leave a trailing ghost blank line.
	a.open(rel)
	tt.Frame()
	leaves := a.doc.ed.Doc.Leaves()
	// Select from start of "段落 A" (leaf 1) through end of "段落 B" (leaf 3).
	a.doc.ed.SetSelection(leaves[1].Start, leaves[3].End)
	a.doc.ed.Focus()
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()

	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	tt.Type("粘贴目标")
	tt.Key(0, ui.KeyEnter)
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyS)
	tt.Frame()
	disk3, err := vault.Read(sp.Root, a.doc.rel)
	if err != nil {
		t.Fatalf("vault.Read(%q): %v", a.doc.rel, err)
	}
	want3 := "# 粘贴目标\n\n段落 A\n\n\n段落 B\n"
	if disk3 != want3 {
		t.Fatalf("new doc paste saved markdown:\n got: %q\nwant: %q", disk3, want3)
	}
}

func TestBlankLinesQACitationAndSourceModeSync(t *testing.T) {
	// 1. spacefs pageOfDocument preserves exact 1:1 Markdown line numbers across
	// explicit blank lines so QA citations ([Note.md#L7]) jump to the right block.
	md := "# 标题\n\n第一段\n\n\n\n第二段目标\n"
	doc := editor.ImportMarkdown(md)
	page := pageOfDocument("Note.md", doc)
	// Lines: 1="# 标题", 2="", 3="第一段", 4="", 5="", 6="", 7="第二段目标"
	if len(page.Lines) != 7 || page.Lines[6] != "第二段目标" {
		t.Fatalf("pageOfDocument lines = %q; want 7 lines ending with 第二段目标", page.Lines)
	}
	span, ok := page.Locate(7)
	if !ok || span.Block != doc.Blocks[len(doc.Blocks)-1].ID {
		t.Fatalf("Locate(7) = %+v, %v; want last block %q", span, ok, doc.Blocks[len(doc.Blocks)-1].ID)
	}

	// 2. Source-mode <-> Rich-mode offset helpers skip YAML frontmatter and
	// advance monotonically across explicit blank paragraphs.
	fmMD := "---\ntitle: 第一段\n---\n\n\n第一段\n\n\n\n第二段\n"
	fmDoc := editor.ImportMarkdown(fmMD)
	// Caret at rune 5 (inside YAML frontmatter) must report atOrBeforeFirst=true.
	if _, beforeFirst := editor.MarkdownBlockAtRuneOffset(fmDoc, fmMD, 5); !beforeFirst {
		t.Fatal("caret inside YAML frontmatter should report atOrBeforeFirst=true")
	}
	// Monotonic rune offsets across leading blank, 第一段, two blank lines, and 第二段.
	prevOff := 0
	for i := 1; i < len(fmDoc.Blocks); i++ {
		off := markdownBlockRuneOffset(fmDoc, fmMD, fmDoc.Blocks[i].ID)
		if off <= prevOff {
			t.Fatalf("block[%d] (%s:%q) rune offset = %d; want > %d", i, fmDoc.Blocks[i].Kind, fmDoc.Blocks[i].Text(), off, prevOff)
		}
		if gotID, _ := editor.MarkdownBlockAtRuneOffset(fmDoc, fmMD, off); gotID != fmDoc.Blocks[i].ID {
			t.Fatalf("MarkdownBlockAtRuneOffset(%d) = %q; want block[%d] %q", off, gotID, i, fmDoc.Blocks[i].ID)
		}
		prevOff = off
	}
}

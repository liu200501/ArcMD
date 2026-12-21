package editor

import (
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/egoist/mygo/ui"
)

func TestBookmarkKnowledgeCardRecognitionAndSummaryAlignment(t *testing.T) {
	doc := &document.Document{
		Blocks: []*document.Block{
			func() *document.Block {
				b := document.NewBlock("heading", "Dot使用指南")
				b.Level = 1
				return b
			}(),
			func() *document.Block {
				b := document.NewBlock("image", "")
				b.URL = "卡片/Dot子代理工作流"
				return b
			}(),
		},
	}
	cardID := doc.Blocks[1].ID

	// BlockExcerpt must not label a knowledge card embed as an image.
	ex := BlockExcerpt(doc.Blocks[1])
	if strings.Contains(ex, "图片") {
		t.Fatalf("knowledge card bookmark excerpt misclassified as image: %q", ex)
	}
	if !strings.Contains(ex, "Dot子代理工作流") {
		t.Fatalf("knowledge card bookmark excerpt missing card name: %q", ex)
	}

	e := FromOwnedDocument(doc)
	marks := map[string]string{cardID: ""}
	cardDoc := ImportMarkdown("工作目标：使用 blender 制作低多边形模型。\n\n工作要求：每个模型提交到 drive 并标记信息。")
	tt := ui.NewTester(func() {
		c := ui.Current()
		w := c.Size().Get().Width
		View(e, Options{
			Width:          w,
			Theme:          c.Theme(),
			Outline:        true,
			SetOutline:     func(bool) {},
			Bookmarks:      marks,
			ToggleBookmark: func(string) {},
			LabelBookmark:  func(string, string) {},
			LoadNoteSection: func(ref string) (NoteSection, error) {
				return NoteSection{
					Document: cardDoc,
					Revision: 1,
					Key:      ref,
					Card: &CardEmbedMeta{
						ID:    "c1",
						Title: "Dot子代理工作流",
						Kind:  "text",
					},
				}, nil
			},
		})
	}, 1280, 720)
	tt.Frame()

	if !tt.HasText("书签 · 1") {
		t.Fatalf("expected aligned bookmark header '书签 · 1', texts=%v", tt.Texts())
	}
	if !tt.HasText("Dot子代理工作流") {
		t.Fatalf("expected clean card title in bookmark section, texts=%v", tt.Texts())
	}
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "图片 · Dot子代理工作流") {
			t.Fatalf("bookmark section still mislabeled card as image: %q", txt)
		}
	}
	foundSummary := false
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "工作目标") && strings.Contains(txt, "工作要求") {
			foundSummary = true
			break
		}
	}
	if !foundSummary {
		t.Fatalf("expected 2-paragraph summary in bookmark row, texts=%v", tt.Texts())
	}
}

func TestBookmarkPreviewDoesNotBorrowNeighboringContent(t *testing.T) {
	e := New("# Section\n\nFirst paragraph\n\nSecond paragraph\n\n$$\nx^2\n$$\n\n$$\ny^3\n$$\n\n## Next\n\nOther section")
	marks := make(map[string]string)
	for _, i := range []int{0, 1, 3, 4} {
		marks[e.Doc.Blocks[i].ID] = ""
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		View(e, Options{Width: c.Size().Get().Width, Theme: c.Theme(), Outline: true,
			SetOutline: func(bool) {}, Bookmarks: marks, ToggleBookmark: func(string) {}, LabelBookmark: func(string, string) {}})
	}, 1280, 720)
	tt.Frame()
	if !tt.HasText("First paragraph Second paragraph") {
		t.Fatal("section preview lost its paragraphs")
	}
	for _, text := range tt.Texts() {
		if text == "y^3" || strings.Contains(text, "Second paragraph x^2") {
			t.Fatalf("bookmark preview contains another block's formula: %q", text)
		}
	}
}

func TestBookmarkHoverHasNoVerticalJitter(t *testing.T) {
	md := "# 标题\n\n## git init\n\ngit init 命令用于创建一个新的 Git 仓库或重新初始化一个已有仓库。运行该命令后会在当前目录创建配置。\n\n## git clone\n\n要将 Git 仓库从某处复制到另一处，我们使用 git clone 命令。它通常用于从远程仓库克隆。\n"
	e := New(md)
	marks := map[string]string{
		e.Doc.Blocks[1].ID: "",
		e.Doc.Blocks[3].ID: "",
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		w := c.Size().Get().Width
		View(e, Options{
			Width:          w,
			Theme:          c.Theme(),
			Outline:        true,
			SetOutline:     func(bool) {},
			Bookmarks:      marks,
			ToggleBookmark: func(string) {},
			LabelBookmark:  func(string, string) {},
		})
	}, 1280, 720)
	tt.Frame()

	row1Before, ok := tt.Find("跳到书签 git init")
	if !ok {
		t.Fatal("missing first bookmark row")
	}
	row2Before, ok := tt.Find("跳到书签 git clone")
	if !ok {
		t.Fatal("missing second bookmark row")
	}

	// Hover first bookmark row (which reveals its × remove button).
	tt.MoveTo(row1Before.Center())
	tt.Frame()
	if _, ok := tt.Find("移除书签"); !ok {
		t.Fatal("expected remove button visible when hovering bookmark row")
	}
	row1After, _ := tt.Find("跳到书签 git init")
	row2After, _ := tt.Find("跳到书签 git clone")
	if row1After.H != row1Before.H || row2After.Y != row2Before.Y {
		t.Fatalf("bookmark hover caused vertical jitter: row1 H %.2f->%.2f, row2 Y %.2f->%.2f",
			row1Before.H, row1After.H, row2Before.Y, row2After.Y)
	}
}

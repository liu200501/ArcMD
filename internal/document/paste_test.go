package document

import (
	"reflect"
	"testing"
)

func TestPasteCaretAtInsertedEnd(t *testing.T) {
	paragraphs := New()
	paragraphs.Blocks = []*Block{NewBlock("paragraph", "第一段"), NewBlock("paragraph", "最后一段😀")}
	table := Table(2, 2)
	table.Children[1].Children[0].Runs = []Run{{Text: "最后一个单元格😀"}}
	table.Children[1].Children[0].ColSpan = 2
	columns := Columns()
	columns.Children[1].Children = []*Block{table}
	for _, tc := range []struct {
		name   string
		blocks []*Block
	}{
		{"paragraphs", paragraphs.Blocks},
		{"table", []*Block{table}},
		{"columns", []*Block{columns}},
		{"empty-last-paragraph", append(paragraphs.Clone().Blocks, NewBlock("paragraph", ""))},
	} {
		for _, destination := range []string{"empty", "selection", "column"} {
			t.Run(tc.name+"/"+destination, func(t *testing.T) {
				fragment := New()
				fragment.Blocks = tc.blocks
				original := fragment.Clone()
				e := textEngine("")
				prefix, suffix := "", ""
				if destination != "empty" {
					e = textEngine("BeforeREPLACEAfter")
					if destination == "column" {
						cols := Columns()
						cols.Children[0].Children = e.Doc.Blocks
						cols.Children[1].Children[0].Runs = []Run{{Text: "Other column"}}
						e.Doc.Blocks = []*Block{cols}
						suffix = "\nOther column"
					}
					e.SetSelection(13, 6)
					prefix, suffix = "Before\n", "\nAfter"+suffix
				}
				before := e.Capture()
				e.Paste(fragment)
				want := Len(prefix + fragment.PlainText())
				if e.Anchor != want || e.Caret != want {
					t.Fatalf("paste selection = %d,%d; want %d,%d", e.Anchor, e.Caret, want, want)
				}
				if got := e.Doc.PlainText(); got != prefix+fragment.PlainText()+suffix {
					t.Fatalf("paste changed surrounding text: %q", got)
				}
				if !reflect.DeepEqual(fragment, original) {
					t.Fatal("paste mutated the clipboard fragment")
				}
				after := e.Capture()
				encoded, err := e.Doc.Encode()
				if err != nil {
					t.Fatal(err)
				}
				loaded, err := Decode(encoded)
				if err != nil || !reflect.DeepEqual(loaded, e.Doc) {
					t.Fatalf("pasted model did not round trip: %v", err)
				}
				e.Undo()
				if !reflect.DeepEqual(e.Capture(), before) {
					t.Fatal("undo did not restore the document and selection")
				}
				e.Redo()
				if !reflect.DeepEqual(e.Capture(), after) {
					t.Fatal("redo did not restore the document and pasted caret")
				}
			})
		}
	}
}

func makeToggleDoc(folded bool, body ...*Block) *Engine {
	d := New()
	t := NewBlock("toggle", "折叠标题")
	t.Folded = folded
	t.Children = append([]*Block(nil), body...)
	d.Blocks = []*Block{t, NewBlock("paragraph", "after")}
	return NewEngine(d)
}

func TestPasteInsideToggleKeepsIndentAndFolds(t *testing.T) {
	t.Run("empty inner paragraph with rich multi-blocks", func(t *testing.T) {
		inner := NewBlock("paragraph", "")
		e := makeToggleDoc(false, inner)
		e.FocusBlock(inner.ID)

		nestedList := NewBlock("bullet", "子列表")
		nestedList.Indent = 1
		nestedToggle := NewBlock("toggle", "子折叠")
		nestedToggle.Children = []*Block{NewBlock("paragraph", "子折叠内容")}
		heading := NewBlock("heading", "小标题")
		heading.Level = 2
		code := NewBlock("code", "fmt.Println(1)")
		tbl := Table(2, 2)
		tbl.Children[0].Children[0].Runs = []Run{{Text: "A"}}

		frag := New()
		frag.Blocks = []*Block{
			NewBlock("paragraph", "第一段"),
			code,
			NewBlock("bullet", "列表项"),
			nestedList,
			tbl,
			heading,
			nestedToggle,
		}
		orig := frag.Clone()
		before := e.Capture()

		e.Paste(frag)
		if !reflect.DeepEqual(frag, orig) {
			t.Fatal("Paste mutated fragment")
		}
		if err := e.Doc.Validate(); err != nil {
			t.Fatal(err)
		}
		// Doc.Blocks[0] is toggle with 7 children, Doc.Blocks[1] is "after".
		if len(e.Doc.Blocks) != 2 || len(e.Doc.Blocks[0].Children) != 7 {
			t.Fatalf("blocks=%d children=%d; want 2, 7", len(e.Doc.Blocks), len(e.Doc.Blocks[0].Children))
		}
		children := e.Doc.Blocks[0].Children
		if children[3].Indent != 1 || len(children[6].Children) != 1 || children[6].Children[0].Indent != 0 {
			t.Fatalf("nested structure mismatch: list=%d nestedToggleChildren=%d", children[3].Indent, len(children[6].Children))
		}
		if e.Doc.Blocks[1].Text() != "after" || e.Doc.Blocks[1].Indent != 0 {
			t.Fatalf("trailing block changed: %+v", e.Doc.Blocks[1])
		}

		after := e.Capture()
		e.Undo()
		if !reflect.DeepEqual(e.Capture().Doc.Blocks, before.Doc.Blocks) {
			t.Fatal("undo did not restore toggle")
		}
		e.Redo()
		if !reflect.DeepEqual(e.Capture().Doc.Blocks, after.Doc.Blocks) {
			t.Fatal("redo did not restore pasted toggle blocks")
		}

		e.ToggleFold(e.Doc.Blocks[0].ID)
		hidden := e.HiddenBlocks()
		for i, c := range e.Doc.Blocks[0].Children {
			if hidden[c.ID] != e.Doc.Blocks[0].ID {
				t.Fatalf("child %d (%s) not hidden when toggle folds: %v", i, c.Kind, hidden)
			}
		}
		if hidden[e.Doc.Blocks[0].Children[6].Children[0].ID] != e.Doc.Blocks[0].ID {
			t.Fatalf("grandchild not hidden when outer toggle folds: %v", hidden)
		}
		if hidden[e.Doc.Blocks[1].ID] != "" {
			t.Fatalf("outside block hidden: %v", hidden)
		}
	})

	t.Run("mid-paragraph selection keeps prefix and suffix inside toggle", func(t *testing.T) {
		inner := NewBlock("paragraph", "前中后")
		e := makeToggleDoc(false, inner)
		leaf := e.LeafAt(Len("折叠标题") + 1 + 1) // start of "中"
		e.SetSelection(leaf.Start+1, leaf.Start+2)

		frag := New()
		frag.Blocks = []*Block{NewBlock("paragraph", "一"), NewBlock("paragraph", "二")}
		e.Paste(frag)

		children := e.Doc.Blocks[0].Children
		if len(e.Doc.Blocks) != 2 || len(children) != 4 {
			t.Fatalf("blocks=%d children=%d; want 2, 4", len(e.Doc.Blocks), len(children))
		}
		if children[0].Text() != "前" || children[1].Text() != "一" || children[2].Text() != "二" || children[3].Text() != "后" {
			t.Fatalf("unexpected texts: %v", texts(e))
		}
	})

	t.Run("copying from toggle into another toggle does not double indent", func(t *testing.T) {
		b1 := NewBlock("paragraph", "段落")
		b2 := NewBlock("bullet", "子项")
		b2.Indent = 1
		frag := New()
		frag.Blocks = []*Block{b1, b2}

		dstInner := NewBlock("paragraph", "")
		e := makeToggleDoc(false, dstInner)
		e.FocusBlock(dstInner.ID)
		e.Paste(frag)

		children := e.Doc.Blocks[0].Children
		if len(children) != 2 || children[0].Indent != 0 || children[1].Indent != 1 {
			t.Fatalf("indents = %d, %d; want 0, 1", children[0].Indent, children[1].Indent)
		}
	})
}

func TestPasteOnToggleHeaderExpandsAndKeepsToggle(t *testing.T) {
	t.Run("paste fragment on empty toggle header", func(t *testing.T) {
		d := New()
		tg := NewBlock("toggle", "")
		tg.Folded = true
		d.Blocks = []*Block{tg, NewBlock("paragraph", "after")}
		e := NewEngine(d)
		e.SetSelection(0, 0)

		frag := New()
		frag.Blocks = []*Block{NewBlock("paragraph", "L1"), NewBlock("paragraph", "L2")}
		e.Paste(frag)

		if e.Doc.Blocks[0].Kind != "toggle" || e.IsFolded(e.Doc.Blocks[0]) || !e.Doc.Blocks[0].Folded {
			t.Fatalf("toggle header lost or still folded: %+v", e.Doc.Blocks[0])
		}
		if len(e.Doc.Blocks) != 2 || len(e.Doc.Blocks[0].Children) != 2 || e.Doc.Blocks[0].Children[0].Indent != 0 || e.Doc.Blocks[0].Children[1].Indent != 0 {
			t.Fatalf("unexpected blocks: len=%d children=%d texts=%v", len(e.Doc.Blocks), len(e.Doc.Blocks[0].Children), texts(e))
		}
	})

	t.Run("paste fragment at middle of toggle header", func(t *testing.T) {
		e := makeToggleDoc(true)
		e.SetSelection(2, 2) // "折叠|标题"

		frag := New()
		frag.Blocks = []*Block{NewBlock("paragraph", "A"), NewBlock("paragraph", "B")}
		e.Paste(frag)

		tg := e.Doc.Blocks[0]
		if tg.Kind != "toggle" || tg.Text() != "折叠" || e.IsFolded(tg) || !tg.Folded {
			t.Fatalf("toggle header unexpected: %+v", tg)
		}
		if len(tg.Children) != 3 ||
			tg.Children[0].Text() != "A" || tg.Children[0].Indent != 0 ||
			tg.Children[1].Text() != "B" || tg.Children[1].Indent != 0 ||
			tg.Children[2].Text() != "标题" || tg.Children[2].Indent != 0 ||
			e.Doc.Blocks[1].Text() != "after" || e.Doc.Blocks[1].Indent != 0 {
			t.Fatalf("unexpected layout: %v", texts(e))
		}
		e.ToggleFold(tg.ID)
		hidden := e.HiddenBlocks()
		if hidden[tg.Children[0].ID] == "" || hidden[tg.Children[1].ID] == "" || hidden[tg.Children[2].ID] == "" || hidden[e.Doc.Blocks[1].ID] != "" {
			t.Fatalf("unexpected hidden map: %v", hidden)
		}
	})

	t.Run("plain multiline replace at end of folded toggle header", func(t *testing.T) {
		e := makeToggleDoc(true)
		end := Len("折叠标题")
		e.Replace(end, end, "\n第一行\n第二行")

		tg := e.Doc.Blocks[0]
		if tg.Kind != "toggle" || tg.Text() != "折叠标题" || e.IsFolded(tg) || !tg.Folded {
			t.Fatalf("toggle header unexpected: %+v", tg)
		}
		if len(e.Doc.Blocks) != 2 || len(tg.Children) != 2 || tg.Children[0].Indent != 0 || tg.Children[1].Indent != 0 || e.Doc.Blocks[1].Indent != 0 {
			t.Fatalf("unexpected structure: top=%d children=%d %v", len(e.Doc.Blocks), len(tg.Children), texts(e))
		}
	})
}

func TestHeadingInsideToggleFoldDoesNotHideOutside(t *testing.T) {
	h := NewBlock("heading", "内部标题")
	h.Level = 2
	pIn := NewBlock("paragraph", "标题下正文")
	e := makeToggleDoc(false, h, pIn)

	e.ToggleFold(h.ID)
	hidden := e.HiddenBlocks()
	if hidden[pIn.ID] != h.ID {
		t.Fatalf("inner paragraph should be hidden by inner heading: %v", hidden)
	}
	outside := e.Doc.Blocks[len(e.Doc.Blocks)-1]
	if hidden[outside.ID] != "" {
		t.Fatalf("outside paragraph hidden by inner heading: %v", hidden)
	}

	e.ToggleFold(e.Doc.Blocks[0].ID)
	hidden = e.HiddenBlocks()
	if hidden[h.ID] != e.Doc.Blocks[0].ID || hidden[pIn.ID] != e.Doc.Blocks[0].ID || hidden[outside.ID] != "" {
		t.Fatalf("outer toggle fold mismatch: %v", hidden)
	}
}

func TestInsertInsideTogglePreservesIndentAndPosition(t *testing.T) {
	t.Run("insert in empty and non-empty inner paragraphs", func(t *testing.T) {
		innerEmpty := NewBlock("paragraph", "")
		e := makeToggleDoc(false, innerEmpty)
		e.FocusBlock(innerEmpty.ID)

		img := NewBlock("image", "pic")
		img.URL = "assets/a.png"
		e.Insert(img)
		if e.Doc.Blocks[0].Children[0] != img || img.Indent != 0 {
			t.Fatalf("replaced empty inner paragraph indent=%d", img.Indent)
		}

		tbl := Table(2, 2)
		e.Insert(tbl)
		if e.Doc.Blocks[0].Children[1] != tbl || tbl.Indent != 0 {
			t.Fatalf("inserted after image inside toggle indent=%d", tbl.Indent)
		}
	})

	t.Run("insert from expanded and folded toggle headers", func(t *testing.T) {
		inner := NewBlock("paragraph", "in")
		e := makeToggleDoc(false, inner)
		e.SetSelection(0, 0)
		code := NewBlock("code", "x := 1")
		e.Insert(code)
		if e.Doc.Blocks[0].Children[0] != code || code.Indent != 0 {
			t.Fatalf("insert on expanded toggle header: child0=%v indent=%d", e.Doc.Blocks[0].Children[0].Kind, code.Indent)
		}

		e2 := makeToggleDoc(true, inner)
		e2.SetSelection(0, 0)
		code2 := NewBlock("code", "y := 2")
		e2.Insert(code2)
		if e2.Doc.Blocks[1] != code2 || code2.Indent != 0 || len(e2.Doc.Blocks[0].Children) != 1 {
			t.Fatalf("insert on folded toggle header should go after toggle: blocks=%v indent=%d", texts(e2), code2.Indent)
		}
	})
}

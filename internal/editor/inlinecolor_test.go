package editor

import (
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/egoist/mygo/ui"
)

func TestInlineColorMixedSelectionAndUndo(t *testing.T) {
	e, tt := newTester("**甲😀**\n\n[乙](https://example.com)")
	focus(e, tt)
	e.SetSelection(0, 3)
	e.ApplyColorPreset(1)
	e.SetSelection(4, 5)
	e.ApplyColorPreset(2)
	e.SetSelection(5, 0)
	before := e.Doc.Clone()
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyT)
	tt.Frame()
	if !tt.HasText("混合") {
		t.Fatal("未显示混合字色")
	}
	tt.Key(0, ui.Key1)
	tt.Frame()
	a, b := e.Doc.Blocks[0].Runs[0].Style, e.Doc.Blocks[1].Runs[0].Style
	if a.Background != "light-yellow" || b.Background != a.Background || a.Color != "red" || b.Color != "blue" || !a.Bold || b.Link != "https://example.com" || e.Anchor != 5 || e.Caret != 0 {
		t.Fatalf("预设覆盖其他格式或改变选区：%+v %+v %d %d", a, b, e.Anchor, e.Caret)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if !document.SameDocument(before, e.Doc) {
		t.Fatal("撤销未恢复混色选区")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyT)
	tt.Frame()
	tt.Key(0, ui.Key4)
	if st := e.CurrentStyle(); st.Color != "purple" || st.Background != "light-purple" {
		t.Fatal(st)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if !document.SameDocument(before, e.Doc) {
		t.Fatal("组合色未一次撤销")
	}
}

func TestInlineColorCaretKeysAndGuards(t *testing.T) {
	e, tt := newTester("abc")
	focus(e, tt)
	e.SetSelection(3, 3)
	v := e.Version()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyT)
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if e.Version() != v || e.Text() != "abc" || e.CurrentStyle().Background != "light-gray" {
		t.Fatal("光标处设置颜色应只影响后续输入", e.CurrentStyle())
	}
	tt.Type("字")
	if got := e.Doc.Blocks[0].Runs; len(got) != 2 || got[1].Style.Background != "light-gray" {
		t.Fatal(got)
	}
	tt.Compose("候选", 2)
	e.OpenInlineColors()
	e.ApplyColorPreset(1)
	if !e.Composing() || e.colors != nil || e.CurrentStyle().Color != "" {
		t.Fatal("组合输入被中断")
	}
	tt.Type("候选")
	e.SetSelection(0, 3)
	e.OpenInlineColors()
	tt.Frame()
	e.SetSelection(1, 2)
	tt.Key(0, ui.KeyEnter)
	if e.CurrentStyle().Color != "" || e.colors != nil {
		t.Fatal("旧浮层仍然生效")
	}
	e.SetReadOnly(true)
	e.OpenInlineColors()
	e.ApplyColorPreset(3)
	if e.colors != nil || e.CurrentStyle().Color != "" {
		t.Fatal("只读编辑器接受了配色")
	}
}

func TestInlineColorTableTargets(t *testing.T) {
	e, tt := newTester("| A | B | C |\n| --- | --- | --- |\n| 1 | 2 | 3 |\n| 4 | 5 | 6 |")
	focus(e, tt)
	table := e.Doc.Blocks[0]
	a, _ := e.Engine.LeafByID(table.Children[1].Children[1].ID)
	b, _ := e.Engine.LeafByID(table.Children[2].Children[1].ID)
	e.SetSelection(a.Start, b.End)
	tt.Frame()
	if err := tt.Click("文字颜色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("字色：蓝色"); err != nil {
		t.Fatal(err)
	}
	e.SetSelection(0, 0)
	e.SelectTableLine(table.ID, true, 1)
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyT)
	tt.Frame()
	tt.Key(0, ui.Key1)
	tt.Frame()
	for r, row := range table.Children {
		for c, cell := range row.Children {
			st := cell.Runs[0].Style
			if st.Highlight != "" || (st.Color == "blue") != (r > 0 && c == 1) || (st.Background == "light-yellow") != (r == 1) {
				t.Fatalf("格子 %d,%d 改色范围不符：%+v", r, c, st)
			}
		}
	}
	r := document.CellRange{Row0: 1, Row1: 1, Col0: 1, Col1: 1}
	e.Engine.ToggleCells(table.ID, r, "highlight")
	if st := e.Engine.CellsStyle(table.ID, r); st.Highlight != "light-yellow" || st.Background != "light-yellow" {
		t.Fatal(st)
	}
	for _, doc := range []*document.Document{ImportMarkdown(ExportMarkdown(e.Doc)), ImportHTML(ExportHTML(e.Doc))} {
		cells := doc.Blocks[0].Children[1].Children
		if st := cells[0].Runs[0].Style; st.Highlight != "" || st.Background != "light-yellow" {
			t.Fatal(st)
		}
		if st := cells[1].Runs[0].Style; st.Highlight != "light-yellow" || st.Background != "light-yellow" || st.Color != "blue" {
			t.Fatal(st)
		}
	}
	e.Engine.ToggleCells(table.ID, r, "highlight")
	if st := e.Engine.CellsStyle(table.ID, r); st.Highlight != "" || st.Background != "light-yellow" {
		t.Fatal(st)
	}
}

func TestInlineColorContextAndClear(t *testing.T) {
	e, tt := newTester("**text**")
	focus(e, tt)
	e.SetSelection(0, 4)
	e.ApplyColorPreset(3)
	e.Engine.Toggle("highlight")
	tt.Frame()
	r, _, _ := e.BoundsForRange(ui.TextInputRange{Start: 1, End: 1})
	tt.RightClickAt(ui.Point{X: r.X, Y: r.Y + r.H/2})
	tt.Frame()
	if err := tt.Click("文字颜色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("清除颜色"); err != nil {
		t.Fatal(err)
	}
	if st := e.CurrentStyle(); st.Color != "" || st.Background != "" || st.Highlight != "light-yellow" || !st.Bold {
		t.Fatal(st)
	}
}

func TestInlineColorClearWithKeycap(t *testing.T) {
	e, tt := newTester("x<kbd>K</kbd>")
	focus(e, tt)
	e.SetSelection(0, 1)
	e.ApplyColorPreset(0)
	e.SetSelection(0, e.Len())
	e.ApplyColorPreset(1)
	before := e.Doc.Clone()
	e.OpenInlineColors()
	tt.Frame()
	if err := tt.Click("清除颜色"); err != nil {
		t.Fatal(err)
	}
	runs := e.Doc.Blocks[0].Runs
	if len(runs) != 2 || !runs[1].Style.Kbd || runs[0].Style.Background != "" || runs[0].Style.Color != "" || runs[1].Style.Color != "" {
		t.Fatal("clearing colors should preserve the keycap", runs)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if !document.SameDocument(before, e.Doc) {
		t.Fatal("undo did not restore both colors")
	}
}

func TestInlineColorRejectsLiteralBlocks(t *testing.T) {
	e, tt := newTester("段落\n\n~~~go\ncode\n~~~\n\n结束")
	focus(e, tt)
	e.SetSelection(0, e.Len())
	v := e.Version()
	e.ApplyColorPreset(3)
	e.OpenInlineColors()
	if e.Version() != v || e.colors != nil {
		t.Fatal("混选代码块时发生部分写入")
	}
}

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

func TestCustomInlineColorRoundTrip(t *testing.T) {
	e := New("**Text**")
	e.SetSelection(0, e.Len())
	e.Engine.SetTextColor(new("#7A0D00"), new("#5588CC78"))
	if err := e.Doc.Validate(); err != nil {
		t.Fatal(err)
	}
	encoded, err := e.Doc.Encode()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := document.Decode(encoded)
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range []*document.Document{restored, ImportMarkdown(ExportMarkdown(e.Doc)), ImportHTML(ExportHTML(e.Doc))} {
		if st := doc.Blocks[0].Runs[0].Style; !st.Bold || st.Color != "#7A0D00" || st.Background != "#5588CC78" || st.Highlight != "" {
			t.Fatal(st, ExportMarkdown(e.Doc))
		}
	}
}

func TestCustomInlineColorPicker(t *testing.T) {
	e, tt := newTester("hello")
	focus(e, tt)
	e.SetSelection(0, 5)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	e.OpenInlineColors()
	tt.Frame()
	click("自定义字色")
	if !tt.Focused("HEX") {
		t.Fatal("HEX field did not take focus")
	}
	tt.SetClipboard("#7A0D00")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if e.colors == nil || e.colors.picker == nil || e.colors.picker.hex() != "#7A0D00" {
		t.Fatal(tt.Texts(), e.Text())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if e.colors != nil || e.CurrentStyle().Color != "#7A0D00" || e.Anchor != 0 || e.Caret != 5 {
		t.Fatal(e.CurrentStyle(), e.Anchor, e.Caret)
	}
	e.OpenInlineColors()
	tt.Frame()
	click("自定义背景色")
	for _, label := range []string{"色相", "饱和度与明度", "不透明度"} {
		r, ok := tt.Find(label)
		if !ok || r.W < 100 || r.H == 0 {
			t.Fatal(label, r)
		}
		tt.Drag(r.Center(), ui.Point{X: r.X + r.W*.25, Y: r.Y + r.H*.25})
		tt.Frame()
	}
	if c := e.colors.picker.color; c.A != 64 || c.G != 191 {
		t.Fatal(c)
	}
	click("应用颜色")
	if st := e.CurrentStyle(); st.Background == "" || st.Color != "#7A0D00" {
		t.Fatal(st)
	}
}

func TestInlinePickerChannelsAndCancel(t *testing.T) {
	e, tt := newTester("hello")
	focus(e, tt)
	e.SetSelection(0, 5)
	e.OpenInlineColors()
	tt.Frame()
	if err := tt.Click("自定义字色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("#123abc00")
	tt.Frame()
	d := e.colors.picker
	if d.hex() != "#123ABC00" || d.fields[4].Peek() != "0" {
		t.Fatal(d.hex())
	}
	set := func(label, raw string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(raw)
		tt.Frame()
	}
	set("R", "256")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !d.invalid || !tt.HasText("色值无效") || e.colors == nil {
		t.Fatal("invalid color was accepted")
	}
	set("R", "122")
	set("G", "13")
	set("B", "0")
	set("不透明度 (%)", "100")
	if d.hex() != "#7A0D00" || d.fields[0].Peek() != d.hex() {
		t.Fatal(d.hex(), d.fields[0].Peek())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if e.colors == nil || e.colors.picker != nil || e.CurrentStyle().Color != "" || e.Text() != "hello" {
		t.Fatal("cancel changed the selection or text")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if e.colors != nil {
		t.Fatal("Escape did not close the color menu")
	}
}

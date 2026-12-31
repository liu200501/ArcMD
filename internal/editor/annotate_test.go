package editor

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/egoist/mygo/style"
	mystyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestAnnotationPanelAppliesMarks(t *testing.T) {
	e, tt := newTester("Hand drawn notes")
	focus(e, tt)
	e.SetSelection(5, 10)
	tt.Frame()
	if err := tt.Click("选择标注"); err != nil {
		t.Fatal(err)
	}
	if !e.annotatePanel {
		t.Fatal("panel did not open")
	}
	if err := tt.Click("标注颜色：绿色"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("圈出"); err != nil {
		t.Fatal(err)
	}
	r := e.Doc.Blocks[0].Runs[1]
	if r.Text != "drawn" || r.Style.Annotation != "circle" || r.Style.AnnotationColor != "green" {
		t.Fatal("annotation", e.Doc.Blocks[0].Runs)
	}
	// The new mark draws itself, then stays drawn.
	if e.drawIn.end != 10 {
		t.Fatal("no draw-in", e.drawIn)
	}
	tt.Advance(annotationDraw)
	tt.Frame()
	tt.Frame()
	if e.drawIn.end != 0 {
		t.Fatal("draw-in never finished", e.drawIn)
	}
	// Picking the same mark again takes it away; undo brings it back.
	if err := tt.Click("圈出"); err != nil {
		t.Fatal(err)
	}
	if e.Doc.Blocks[0].Runs[0].Style.Annotation != "" || len(e.Doc.Blocks[0].Runs) != 1 {
		t.Fatal("toggle off", e.Doc.Blocks[0].Runs)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if e.Doc.Blocks[0].Runs[1].Style.Annotation != "circle" {
		t.Fatal("undo", e.Doc.Blocks[0].Runs)
	}
	tt.Key(0, ui.KeyEscape)
	if e.annotatePanel {
		t.Fatal("escape")
	}
	// The pen applies the last mark to another selection.
	e.SetSelection(0, 4)
	tt.Frame()
	if err := tt.Click("手绘标注"); err != nil {
		t.Fatal(err)
	}
	if s := e.Doc.Blocks[0].Runs[0].Style; s.Annotation != "circle" || s.AnnotationColor != "green" {
		t.Fatal("apply last", s)
	}
	// Markdown preserves hand-drawn annotations losslessly; the panel's remover clears them.
	md := ExportMarkdown(e.Doc)
	if !strings.Contains(md, `data-mark="circle"`) {
		t.Fatalf("missing annotation markup in %q", md)
	}
	round := ImportMarkdown(md)
	if round.PlainText() != "Hand drawn notes" ||
		round.Blocks[0].Runs[0].Style.Annotation != "circle" ||
		round.Blocks[0].Runs[0].Style.AnnotationColor != "green" ||
		round.Blocks[0].Runs[2].Style.Annotation != "circle" {
		t.Fatalf("roundtrip %q -> %+v", md, round.Blocks[0].Runs)
	}
	e.SetSelection(0, 16)
	tt.Frame()
	tt.Click("选择标注")
	if err := tt.Click("移除标注"); err != nil {
		t.Fatal(err)
	}
	for _, r := range e.Doc.Blocks[0].Runs {
		if r.Style.Annotation != "" {
			t.Fatal("remove", e.Doc.Blocks[0].Runs)
		}
	}
}

func TestAnnotationRunsJoinAcrossStyles(t *testing.T) {
	e := New("a **bold** b")
	e.SetSelection(0, 8)
	e.Annotate("box", "")
	runs := annotationRuns(e.Doc.Blocks[0].Runs)
	if len(runs) != 1 || runs[0].start != 0 || runs[0].end != 8 || runs[0].variant != "box" {
		t.Fatalf("runs = %+v", runs)
	}
}

func TestFlattenSVGFollowsEveryLook(t *testing.T) {
	for _, look := range annotationLooks {
		for _, s := range look.strokes {
			subs := flattenSVG(s.d)
			if len(subs) == 0 || len(subs[0]) < 2 {
				t.Fatalf("%s: %q flattened to %v", look.name, s.d, subs)
			}
			for _, sub := range subs {
				for _, pt := range sub {
					if pt[0] < -1 || pt[1] < -1 || pt[0] > look.view[0]+1 || pt[1] > look.view[1]+1 {
						t.Fatalf("%s: point %v outside its view box", look.name, pt)
					}
				}
			}
		}
	}
	// Every variant the document allows has a look and a name.
	for _, name := range document.Annotations {
		if _, ok := lookOf(name); !ok || AnnotationNames[name] == "" {
			t.Fatal("missing", name)
		}
	}
}

// clickAt presses and lets go at a document position.
func clickAt(e *Editor, tt *ui.Tester, at int) {
	r, _, _ := e.BoundsForRange(ui.TextInputRange{Start: at, End: at})
	b, _ := tt.Find("文档")
	x, y := b.X+r.X+2, b.Y+r.Y+r.H/2
	// Apart from the last click, so it is not a double click.
	tt.Advance(time.Second)
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.Release(ui.Point{X: x, Y: y})
	tt.Frame()
}

func TestClickOnMarkedTextOpensMarkBar(t *testing.T) {
	e, tt := newTester("Hand drawn notes")
	focus(e, tt)
	e.SetSelection(5, 10)
	e.Annotate("wavy", "")
	tt.Advance(time.Second)
	tt.Frame()
	clickAt(e, tt, 7)
	if !e.markPop.open || e.markPop.start != 5 || e.markPop.end != 10 {
		t.Fatal("mark bar", e.markPop)
	}
	// The click still put the caret in the text.
	if sel := e.Selection().Range; sel.Start != 7 || sel.End != 7 {
		t.Fatal("caret", sel)
	}
	if err := tt.Click("改为方框"); err != nil {
		t.Fatal(err)
	}
	if s := e.Doc.Blocks[0].Runs[1].Style; s.Annotation != "box" || e.Caret != 7 || !e.markPop.open {
		t.Fatal("restyle", s, e.Caret, e.markPop)
	}
	if err := tt.Click("标注颜色：红色"); err != nil {
		t.Fatal(err)
	}
	if s := e.Doc.Blocks[0].Runs[1].Style; s.AnnotationColor != "red" {
		t.Fatal("recolor", s)
	}
	tt.Key(0, ui.KeyEscape)
	if e.markPop.open {
		t.Fatal("escape")
	}
	clickAt(e, tt, 6)
	if err := tt.Click("移除标注"); err != nil {
		t.Fatal(err)
	}
	if len(e.Doc.Blocks[0].Runs) != 1 || e.markPop.open {
		t.Fatal("remove", e.Doc.Blocks[0].Runs, e.markPop)
	}
	// Plain text opens nothing; typing in marked text puts the bar away.
	clickAt(e, tt, 2)
	if e.markPop.open {
		t.Fatal("bar over plain text")
	}
	e.SetSelection(0, 4)
	e.Annotate("circle", "")
	clickAt(e, tt, 2)
	if !e.markPop.open {
		t.Fatal("no bar over circle", e.markPop, e.Selection().Range, e.Doc.Blocks[0].Runs)
	}
	tt.Type("x")
	tt.Frame()
	if e.markPop.open {
		t.Fatal("bar outlived an edit")
	}
}

func TestPaddedMarksOpenSpaceAroundText(t *testing.T) {
	runs := []document.Run{{Text: "ab"}, {Text: "cd", Style: document.Style{Annotation: "box"}}, {Text: "e"}}
	spans := padAnnotations([]ui.Span{{Text: "abcde"}}, runs, 10)
	var text string
	spaced := map[string]float32{}
	for _, s := range spans {
		text += s.Text
		if mystyle.Resolve(s.Style).LetterSpacing() != 0 {
			spaced[s.Text] = mystyle.Resolve(s.Style).LetterSpacing()
		}
	}
	// The character before the stretch and its last one take the box's
	// 0.4em each; the text itself is unchanged.
	if text != "abcde" || len(spaced) != 2 || spaced["b"] != 4 || spaced["d"] != 4 {
		t.Fatalf("spans = %+v", spans)
	}
	// A wavy line needs no room.
	runs[1].Style.Annotation = "wavy"
	if spans := padAnnotations([]ui.Span{{Text: "abcde"}}, runs, 10); len(spans) != 1 {
		t.Fatalf("wavy spans = %+v", spans)
	}
}

// Several gaps can fall in one span. Each goes to the character before it, which
// keeps its own style, but never to a line break or inside a tag's pill.
func TestGapsSpaceTheCharacterBeforeThem(t *testing.T) {
	b := document.NewBlock("paragraph", "")
	b.Runs = []document.Run{{Text: "用Go写\n"}, {Text: "框😀", Style: document.Style{Annotation: "box"}}, {Text: "a中 #中文React"}, {Text: "版本"}}
	tight := mystyle.LetterSpacing(1)
	pill := mystyle.Of(mystyle.PaddingLeft(4), mystyle.PaddingRight(4))
	spans := []ui.Span{{Text: "用Go写\n"}, {Text: "框😀a", Style: tight}, {Text: "中 "}, {Text: "#中文React", Style: pill}, {Text: "版本"}}
	var got []string
	for _, s := range padBlockSpans(spans, b, textlayout.Font{Size: 16}, true) {
		got = append(got, fmt.Sprintf("%s %v", s.Text, mystyle.Resolve(s.Style).LetterSpacing()))
	}
	// Chinese next to Latin takes 0.125em, and the box 0.4em.
	want := []string{"用 2", "G 0", "o 2", "写\n 0", "框 1", "😀 7.4", "a 3", "中  0", "#中文Reac 0", "t 2", "版本 0"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

// Lines without a blank line between them are one paragraph, however many there
// are. Laying out a thousand of them once took seconds.
func TestGapsOfALongParagraphAreQuick(t *testing.T) {
	b := document.NewBlock("paragraph", strings.Repeat("第3步：已修改module3.go，测试通过3项\n", 2000))
	start := time.Now()
	spans := padBlockSpans([]ui.Span{{Text: b.Text()}}, b, textlayout.Font{Size: 16}, true)
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("it took %v", took)
	}
	spaced := 0
	for _, s := range spans {
		if mystyle.Resolve(s.Style).LetterSpacing() == 2 {
			spaced++
		}
	}
	if spaced != 5*2000 {
		t.Errorf("%d characters have a gap", spaced)
	}
}

// markWidth is how wide a mark on one line is. With Pango, a character that has
// a gap is a piece of its own.
func markWidth(e *Editor, r row, run annotationRun) (w float32) {
	for _, rect := range e.annotationLineRects(r, run, annotationLook{}, r.size) {
		w += rect.W
	}
	return w
}

// The gap after a mark is not part of it: the mark is as wide as its text,
// whatever follows.
func TestMarksEndAtTheirText(t *testing.T) {
	width := func(mark, text, next string) float32 {
		doc := New("").Doc
		doc.Blocks[0].Runs = []document.Run{{Text: "甲"}, {Text: text, Style: document.Style{Annotation: mark}}, {Text: next}}
		e := FromDocument(doc)
		e.layout(Options{Width: 800, Theme: ui.LightTheme(), NoVisualAutoSpace: mark == ""})
		return markWidth(e, e.rows[0], annotationRun{start: 1, end: 1 + document.Len(text)})
	}
	pads := map[string]float32{"circle": 4, "box": 6.4}
	for _, mark := range []string{"wavy", "highlight", "circle", "box"} {
		for _, text := range [][2]string{{"中文", "乙"}, {"中文", "React"}, {"中文", "\nReact"}, {"中文", ""}, {"中文\n", "React"}} {
			got, want := width(mark, text[0], text[1]), width("", text[0], text[1])
			if runtime.GOOS == "linux" && (text[1] == "" || text[1] == "\nReact") {
				// Pango leaves out half of the gap at the end of a line.
				want -= pads[mark] / 2
			}
			if diff := got - want; diff < -.1 || diff > .1 {
				t.Errorf("%s on %q is %v wide, want %v", mark, text, got, want)
			}
		}
	}
}

// Painting keeps the gaps with the paragraph's layout. An edit after a mark
// opens or closes one, and the mark still ends at its text.
func TestMarksEndAtTheirTextAfterAnEdit(t *testing.T) {
	doc := New("").Doc
	doc.Blocks[0].Runs = []document.Run{{Text: "甲"}, {Text: "中文", Style: document.Style{Annotation: "wavy"}}, {Text: " React"}}
	e := FromDocument(doc)
	tt := ui.NewTester(func() { c := ui.Current(); View(e, Options{Width: 800, Theme: c.Theme()}) }, 800, 600)
	focus(e, tt)
	width := func() float32 {
		tt.Frame()
		r := e.rows[0]
		return markWidth(e, r, annotationRuns(r.leaf.Block.Runs)[0])
	}
	apart := width()
	e.SetSelection(3, 4)
	tt.Key(0, ui.KeyBackspace)
	touching := width()
	e.Undo()
	again := width()
	if text := e.Text(); text != "甲中文 React" || touching < apart-.1 || touching > apart+.1 || again != apart {
		t.Fatalf("%q: the mark is %v wide, then %v, then %v", text, apart, touching, again)
	}
}

// Every keycap and mark needs the gap after it each time it is painted. That
// once went through the whole paragraph for each of them, in every frame.
func TestManyMarksInAParagraphPaintQuickly(t *testing.T) {
	for _, mark := range []document.Style{{Kbd: true}, {Annotation: "line"}} {
		doc := New("").Doc
		doc.Blocks[0].Runs = nil
		for range 1000 {
			doc.Blocks[0].Runs = append(doc.Blocks[0].Runs, document.Run{Text: "第3步：按"}, document.Run{Text: "F3", Style: mark}, document.Run{Text: "键，已修改module3.go\n"})
		}
		e := FromDocument(doc)
		tt := ui.NewTester(func() { c := ui.Current(); View(e, Options{Width: 800, Theme: c.Theme()}) }, 800, 600)
		tt.Frame()
		start := time.Now()
		for range 10 {
			e.Scroll.SetY(e.Scroll.Y() + 10)
			tt.Frame()
		}
		if took := time.Since(start); took > 2*time.Second {
			t.Errorf("%+v: ten frames took %v", mark, took)
		}
	}
}

func TestMarksDrawThemselvesWhenADocumentOpens(t *testing.T) {
	doc := New("one two").Doc
	doc.Blocks[0].Runs = []document.Run{{Text: "one", Style: document.Style{Annotation: "circle"}}, {Text: " "}, {Text: "two", Style: document.Style{Annotation: "wavy"}}}
	for _, on := range []bool{false, true} {
		e := FromDocument(doc)
		tt := ui.NewTester(func() { c := ui.Current(); View(e, Options{Width: 800, Theme: c.Theme(), DrawAnnotations: on}) }, 800, 600)
		tt.Frame()
		tt.Frame()
		if drawing := !e.openReveal.at.IsZero(); drawing != on {
			t.Fatalf("option %v: drawing %v", on, drawing)
		}
		if on && len(e.openReveal.order) != 2 || on && e.openReveal.order[4] != 1 {
			t.Fatal("order", e.openReveal.order)
		}
		tt.Advance(openStaggerMax + annotationDraw)
		tt.Frame()
		tt.Frame()
		if !e.openReveal.at.IsZero() {
			t.Fatal("never finished")
		}
	}
}

func TestReadOnlyTypingSaysWhy(t *testing.T) {
	e, tt := newTester("Locked")
	focus(e, tt)
	e.SetReadOnly(true)
	e.Focus()
	tt.Frame()
	tt.Type("x")
	tt.Frame()
	if e.Text() != "Locked" || e.refusedAt.IsZero() {
		t.Fatal("no notice", e.Text(), e.refusedAt)
	}
	tt.Advance(readOnlyHold + readOnlyFade)
	tt.Frame()
	tt.Frame()
	if !e.refusedAt.IsZero() {
		t.Fatal("notice stayed")
	}
	// Unlocked, typing works and says nothing.
	e.SetReadOnly(false)
	tt.Type("!")
	tt.Frame()
	if e.Text() != "Locked!" && e.Text() != "!Locked" || !e.refusedAt.IsZero() {
		t.Fatal("unlocked", e.Text(), e.refusedAt)
	}
}

func TestCornerCountsTheSelection(t *testing.T) {
	e := New("你好 world")
	tt := ui.NewTester(func() {
		c := ui.Current()

		w := c.Size().Get().Width
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			e.Corner(e.SetReadOnly)
			View(e, Options{Width: w, Theme: c.Theme(), ShowWordBadge: true})
		})
	}, 600, 400)
	tt.Frame()
	if !tt.HasText("3 字") {
		t.Fatal("total", tt.Texts())
	}
	e.SetSelection(0, 2)
	tt.Frame()
	if !tt.HasText("已选 2 / 3 字") {
		t.Fatal("selection count", tt.Texts())
	}
}

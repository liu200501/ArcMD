package editor

import (
	"bytes"
	"compress/zlib"
	"io"
	"regexp"
	"runtime"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// An emoji can take several code points, and shows only while they are together.
// A mark or a key cap that ends with one, or starts right after it, leaves it as
// it is elsewhere, and is one piece around it.
func TestMarksLeaveEmojiWhole(t *testing.T) {
	for _, emoji := range []string{"😀", "❤\ufe0f", "⚠\ufe0f", "1\ufe0f\u20e3", "👍🏽", "👨\u200d👩\u200d👧", "👩\u200d❤\ufe0f\u200d👨", "🇨🇳"} {
		for _, name := range []string{"circle", "box", "bracket", "wavy", "key"} {
			mark := document.Style{Annotation: name}
			if name == "key" {
				mark = document.Style{Kbd: true}
			}
			doc := New("").Doc
			doc.Blocks[0].Runs = []document.Run{{Text: "ok" + emoji + " "}, {Text: "ok" + emoji, Style: mark}, {Text: " ok" + emoji}, {Text: "word", Style: mark}}
			e := FromDocument(doc)
			e.layout(Options{Width: 800, Theme: ui.LightTheme()})
			r, n := e.rows[0], document.Len("ok"+emoji)
			shown := func(end int) (glyphs int, width float32) {
				glyphs = len(r.layout.GlyphRuns(ui.TextInputRange{Start: end - n, End: end}))
				return glyphs, r.layout.Caret(end).X - r.layout.Caret(end-n).X
			}
			pieces := func(start, end int) int {
				return len(r.layout.SelectionRects(ui.TextInputRange{Start: start, End: end}))
			}
			glyphs, width := shown(n)
			inMark, _ := shown(2*n + 1)
			before, wide := shown(3*n + 2)
			if inMark != glyphs || before != glyphs {
				t.Errorf("%s is %d glyphs, but %d in a %s and %d before one", emoji, glyphs, inMark, name, before)
			}
			// Once: Pango adds up to half of it more to some.
			if gap := e.trailingPad(r, 3*n+2, r.size); wide > width+1.5*gap+.1 {
				t.Errorf("%s is %v wide, but %v before a %s, whose gap is %v", emoji, width, wide, name, gap)
			}
			word := pieces(3*n+2, 3*n+6)
			if a, b := pieces(n+1, 2*n+1), pieces(2*n+2, 3*n+2); a > word || b > word {
				t.Errorf("%s is %d pieces in a %s and %d before one, but a word is %d", emoji, a, name, b, word)
			}
		}
	}
}

// What stands in the text as an object has the same gap after it as a letter,
// and a mark that ends with it has the same room on both sides.
func TestMarksEndAtTheirObject(t *testing.T) {
	for _, name := range []string{"circle", "box", "bracket", "wavy"} {
		mark := document.Style{Annotation: name}
		doc := New("").Doc
		doc.Blocks[0].Runs = []document.Run{
			{Text: "area $x^2$", Style: mark}, {Text: " and $y$"}, {Text: "word", Style: mark}, {Text: " and "},
			{Text: "note[^1]", Style: mark}, {Text: " and "}, document.InlineImageRun(document.InlineImage{URL: "none.png"}, mark), {Text: " end"},
		}
		note := document.NewBlock("footnote", "")
		note.NoteLabel = "1"
		doc.Blocks = append(doc.Blocks, note)
		e := FromDocument(doc)
		e.layout(Options{Width: 800, Theme: ui.LightTheme()})
		r := e.rows[0]
		if len(r.layout.objects) != 4 {
			t.Fatalf("%d objects", len(r.layout.objects))
		}
		ends := map[int]float32{}
		for _, run := range annotationRuns(r.leaf.Block.Runs) {
			rects := e.annotationLineRects(r, run, annotationLook{}, r.size)
			last := rects[len(rects)-1]
			ends[run.end] = last.X + last.W
		}
		for i, o := range r.layout.objects {
			right, gap := o.rect.X+o.rect.W, e.trailingPad(r, o.end, r.size)
			if next := r.layout.Caret(o.end).X; next < right+gap-.1 || next > right+gap+.1 {
				t.Errorf("%s: object %d ends at %v and has a gap of %v, but the text goes on at %v", name, i, right, gap, next)
			}
			if end, ok := ends[o.end]; ok && (end < right-.1 || end > right+.1) {
				t.Errorf("%s: object %d ends at %v, and its mark at %v", name, i, right, end)
			}
			if at := r.layout.IndexAt(ui.Point{X: right + gap - .5, Y: o.rect.Y + o.rect.H/2}); gap > 0 && at != o.end {
				t.Errorf("%s: a click behind object %d is at %d, want %d", name, i, at, o.end)
			}
		}
	}
}

// Some fonts draw a few emoji themselves: MS Gothic has ❤, and Segoe UI Symbol
// shows a family as its members. A mark leaves them as they are in that font.
func TestMarksLeaveEmojiAsTheFontHasThem(t *testing.T) {
	for _, font := range []string{"MS Gothic", "Segoe UI Symbol"} {
		for _, emoji := range []string{"❤\ufe0f", "👩\u200d❤\ufe0f\u200d👨", "👨\u200d👩\u200d👧", "🇨🇳"} {
			doc := New("").Doc
			doc.Blocks[0].Runs = []document.Run{{Text: emoji + " "}, {Text: emoji, Style: document.Style{Annotation: "box"}}}
			e := FromDocument(doc)
			e.layout(Options{Width: 800, Theme: ui.LightTheme(), FontFamily: font})
			r, n := e.rows[0], document.Len(emoji)
			plain := r.layout.GlyphRuns(ui.TextInputRange{Start: 0, End: n})
			marked := r.layout.GlyphRuns(ui.TextInputRange{Start: n + 1, End: 2*n + 1})
			if len(marked) != len(plain) {
				t.Errorf("%s: %s is %d glyphs, but %d in a box", font, emoji, len(plain), len(marked))
				continue
			}
			for i := range len(plain) - 1 {
				if plain[i].W > 0 && marked[i].W > plain[i].W+.1 && runtime.GOOS == "windows" {
					t.Errorf("%s: glyph %d of %s is %v wide, but %v in a box", font, i, emoji, plain[i].W, marked[i].W)
				}
			}
		}
	}
}

// 1️⃣ is one emoji in every style. Windows makes it a digit in a box where the
// font is not the regular one of the system.
func TestKeycapEmojiInEveryStyle(t *testing.T) {
	const keycap = "1\ufe0f\u20e3"
	for name, style := range map[string]document.Style{"bold": {Bold: true}, "italic": {Italic: true}, "code": {Code: true}, "key": {Kbd: true}} {
		doc := New("").Doc
		doc.Blocks[0].Runs = []document.Run{{Text: keycap + " "}, {Text: keycap, Style: style}}
		e := FromDocument(doc)
		e.layout(Options{Width: 800, Theme: ui.LightTheme()})
		glyphs := func(start int) int {
			return len(e.rows[0].layout.GlyphRuns(ui.TextInputRange{Start: start, End: start + document.Len(keycap)}))
		}
		if regular, styled := glyphs(0), glyphs(document.Len(keycap)+1); styled != regular {
			t.Errorf("%s is %d glyphs in %s text, and %d in regular text", keycap, styled, name, regular)
		}
	}
	// In Go, the digit has the color of a number.
	page := Page{CodeText: mygostyle.RGB(1, 1, 1), Tokens: CodeTokens{Number: mygostyle.RGB(2, 2, 2)}}
	for _, language := range []string{"", "go"} {
		code := document.NewBlock("code", keycap)
		code.Language = language
		doc := New("").Doc
		doc.Frontmatter = keycap
		doc.Blocks = []*document.Block{document.NewBlock("paragraph", keycap), code}
		e := FromDocument(doc)
		e.layout(Options{Width: 800, Theme: ui.LightTheme(), Page: page})
		glyphs := func(l *textlayout.TextLayout) int {
			return len(l.GlyphRuns(ui.TextInputRange{End: document.Len(keycap)}))
		}
		inMap, _, _ := mapCodeLayout(keycap, language, page, 400)
		inAnswer := textlayout.ShapeRichText(CodeSpansFor(language, keycap, page), mygostyle.Of(mygostyle.Font("monospace"), mygostyle.FontSize(12.5)), 0)
		regular := glyphs(e.rows[0].layout.TextLayout)
		for name, l := range map[string]*textlayout.TextLayout{"a code block": e.rows[1].layout.TextLayout, "the front matter": e.header.fmLayout, "code in the mind map": inMap, "code in an answer of the assistant": inAnswer} {
			if shown := glyphs(l); shown != regular {
				t.Errorf("%s is %d glyphs in %s (%q), and %d in regular text", keycap, shown, name, language, regular)
			}
		}
	}
	for _, text := range []string{keycap, keycap + " $x$"} {
		glyphs := func(bold bool) int {
			label := New("").mermaidLabelLayout(text, 13, bold, 0, 0)
			return len(label.layout.GlyphRuns(ui.TextInputRange{End: document.Len(keycap)}))
		}
		if regular, bold := glyphs(false), glyphs(true); bold != regular {
			t.Errorf("%s is %d glyphs in the bold label %q of a diagram, and %d in regular text", keycap, bold, text, regular)
		}
	}
}

// A PDF has a picture of every emoji. Windows shows a flag as two letters, and
// only the last one has the gap of a mark, so they are two pictures there.
func TestFlagsInPDFKeepTheirLettersApart(t *testing.T) {
	data := exportSinglePageVectorPDFForTest(t, `ok🇨🇳 and <span data-mark="box">ok🇨🇳</span>`, nil)
	at := map[string]bool{}
	for _, stream := range regexp.MustCompile(`(?s)stream\n(.*?)\nendstream`).FindAllSubmatch(data, -1) {
		r, err := zlib.NewReader(bytes.NewReader(stream[1]))
		if err != nil {
			continue
		}
		content, _ := io.ReadAll(r)
		for _, image := range regexp.MustCompile(`(\S+) \S+ cm /Im`).FindAllSubmatch(content, -1) {
			if at[string(image[1])] {
				t.Errorf("two pictures are at %s", image[1])
			}
			at[string(image[1])] = true
		}
	}
	if len(at) < 2 {
		t.Errorf("%d pictures", len(at))
	}
}

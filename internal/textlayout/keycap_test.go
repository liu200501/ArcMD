package textlayout

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 1️⃣ is one emoji in every style, also with a span for every code point, as in
// text that fades in.
func TestKeycapSpansInEveryStyle(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows needs the font named")
	}
	const keycap = "1\ufe0f\u20e3"
	glyphs := func(spans []ui.Span, look style.Attr) int {
		return len(ShapeRichText(spans, style.Of(style.FontSize(16), look), 0).GlyphRuns(ui.TextInputRange{End: 3}))
	}
	regular := glyphs([]ui.Span{{Text: keycap}}, style.FontWeight(400))
	for name, look := range map[string]style.Attr{"light": style.FontWeight(300), "medium": style.FontWeight(500), "bold": style.FontWeight(700), "italic": style.Italic(true), "monospace": style.Font("monospace")} {
		for _, spans := range [][]ui.Span{{{Text: keycap}}, {{Text: "1"}, {Text: "\ufe0f"}, {Text: "\u20e3"}}} {
			if n := glyphs(KeycapSpans(spans), look); n != regular {
				t.Errorf("%s in %d spans is %d glyphs in %s text, and %d in regular text", keycap, len(spans), n, name, regular)
			}
		}
	}
}

func TestKeycapSpansKeepTheTextAndItsLook(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows needs the font named")
	}
	red, blue := style.RGB(255, 0, 0), style.RGB(0, 0, 255)
	marked := style.Of(style.TextColor(red), style.Background(style.RGB(255, 255, 0)))
	var got []string
	for _, s := range KeycapSpans([]ui.Span{
		{Text: "a 1", Style: style.TextColor(red)},
		{Text: "\ufe0f\u20e3 b 2\u20e3", Style: style.TextColor(blue)},
		{Text: "3\ufe0f\u20e3 c", Style: marked},
		{Text: "d 4\ufe0f\u20e3", Style: marked},
		{Text: "e", Style: marked},
	}) {
		look := style.Resolve(s.Style)
		color := map[style.Color]string{red: "red", blue: "blue"}[look.TextColor()]
		got = append(got, strings.TrimSpace(fmt.Sprintf("%+q in %s, box %d %s", s.Text, color, s.Box, look.Font())))
	}
	want := []string{
		`"a " in red, box 0`,
		`"1\ufe0f\u20e3" in red, box 0 Segoe UI Symbol`,
		`" b " in blue, box 0`,
		`"2\u20e3" in blue, box 0 Segoe UI Symbol`,
		`"3\ufe0f\u20e3" in red, box 3 Segoe UI Symbol`,
		`" c" in red, box 3`,
		`"d " in red, box 4`,
		`"4\ufe0f\u20e3" in red, box 4 Segoe UI Symbol`,
		`"e" in red, box 0`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

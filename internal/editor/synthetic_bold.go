package editor

import (
	"runtime"
	"strings"
	"unicode"

	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// MyGo interns equivalent Core Text faces. Compare the resolved fonts, not
// advances: real bold CJK glyphs often have exactly the same width.
type boldProbe struct {
	family string
	weight style.Weight
	italic bool
	sample string
}

func (e *Editor) sameBoldFace(k boldProbe) bool {
	if same, ok := e.boldFaces[k]; ok {
		return same
	}
	shape := func(w style.Weight) *ui.TextLayout {
		return ui.ShapeText(k.sample, style.Of(style.Font(k.family), style.FontSize(18), style.Italic(k.italic), style.FontWeight(w)), 0)
	}
	a, b := shape(400), shape(k.weight)
	same := false
	if len(a.Lines) == 1 && len(b.Lines) == 1 && len(a.Lines[0].Glyphs) == 1 && len(b.Lines[0].Glyphs) == 1 {
		x, y := a.Lines[0].Glyphs[0], b.Lines[0].Glyphs[0]
		same = x.Font != nil && x.Font == y.Font && x.ID != 0 && x.ID == y.ID
	}
	if e.boldFaces == nil {
		e.boldFaces = make(map[boldProbe]bool)
	}
	e.boldFaces[k] = same
	return same
}

// appendBoldSpan keeps the original weight and advances. A faint centered
// shadow softens the pixel edges of MyGo's stroke at small text sizes.
// Split only when the two scripts need different treatment.
func (e *Editor) appendBoldSpan(out []ui.Span, sp ui.Span, font textlayout.Font, ink style.Color) []ui.Span {
	if runtime.GOOS != "darwin" || sp.Text == "" {
		return append(out, sp)
	}
	s := style.Resolve(sp.Style)
	w := s.FontWeight()
	if w < 600 || int(w) <= font.Weight {
		return append(out, sp)
	}
	needs := func(family, sample string) bool {
		if family == "" || family == "system-ui" || family == "monospace" {
			return false
		}
		return e.sameBoldFace(boldProbe{family, w, s.Italic() || font.Italic, sample})
	}
	latinFamily := e.latinFontFamily
	if latinFamily == "" {
		latinFamily = font.Family
	}
	han := strings.IndexFunc(sp.Text, func(r rune) bool { return unicode.Is(unicode.Han, r) }) >= 0 && needs(font.Family, "永")
	latin := strings.IndexFunc(sp.Text, textlayout.IsBodyLatinRune) >= 0 && needs(latinFamily, "A")
	if !han && !latin {
		return append(out, sp)
	}
	if c := s.TextColor(); c.IsSet() {
		ink = c
	}
	size := s.FontSize()
	if size <= 0 {
		size = font.Size
	}
	paint := style.Of(sp.Style, ui.TextShadow(0, 0, size*.034, ink.Alpha(.55)), ui.TextStroke(size*.024, ink.Alpha(.55)))
	if han && latin {
		sp.Style = paint
		return append(out, sp)
	}
	for _, seg := range textlayout.SplitLatinSegments(sp.Text) {
		piece := sp
		piece.Text = sp.Text[seg.Start:seg.End]
		if seg.Latin == latin {
			piece.Style = paint
		}
		out = append(out, piece)
	}
	return out
}

// Package textlayout retains shaped MyGo text in ArcMD's UTF-16 coordinate
// system. Document offsets and native input ranges use these same coordinates.
package textlayout

import (
	"slices"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Font is the comparable set of font metrics used in document layout caches.
type Font struct {
	Family, Features string
	Size, LineHeight float32
	Weight           int
	Italic           bool
}

func (f Font) Style() style.Attr {
	return style.Of(style.Font(f.Family), style.FontSize(f.Size), style.LineHeight(f.LineHeight),
		style.FontWeight(style.Weight(f.Weight)), style.Italic(f.Italic), style.FontFeatures(f.Features))
}

type TextLine struct {
	Rect                      ui.Rect
	Baseline, Ascent, Descent float32
	Start, End                int
	RTL                       bool
}

type Object struct {
	Index int
	Rect  ui.Rect
}

type caretGeometry interface {
	Caret(int) (float32, float32, float32)
	IndexAt(float32, float32) int
	PreviousBoundary(int) int
	NextBoundary(int) int
}

type TextLayout struct {
	geometry caretGeometry
	spans    []ui.Span
	units    []int // rune -> UTF-16, omitted when they coincide
	length   int   // runes
	plain    bool
}

// MyGo exports the shaping function but keeps the concrete result type in its
// internal text package. Infer that type once so the same cached layout can
// supply both drawing and hit testing.
func nativeResult[T caretGeometry](_ func([]ui.Span, style.Attr, ui.TextShape) T) func(*TextLayout) T {
	return func(l *TextLayout) T { return l.geometry.(T) }
}

var native = nativeResult(ui.ShapeRichTextWith)

func ShapeText(text string, font style.Attr, width float32) *TextLayout {
	return ShapeRichTextWith([]ui.Span{{Text: text}}, font, ui.TextShape{Width: width})
}

func ShapeRichText(spans []ui.Span, font style.Attr, width float32) *TextLayout {
	return ShapeRichTextWith(spans, font, ui.TextShape{Width: width})
}

func ShapeRichTextWith(spans []ui.Span, font style.Attr, shape ui.TextShape) *TextLayout {
	geometry := ui.ShapeRichTextWith(spans, font, shape)
	plain := true
	for _, sp := range spans {
		if sp.Style != (style.Attr{}) || sp.ObjectWidth > 0 {
			plain = false
			break
		}
	}
	l := &TextLayout{geometry: geometry, spans: slices.Clone(spans), length: len(geometry.Runes), plain: plain}
	for i, r := range geometry.Runes {
		if r <= 0xffff {
			continue
		}
		l.units = make([]int, len(geometry.Runes)+1)
		for j := range i {
			l.units[j] = j
		}
		offset := i
		for j, r := range geometry.Runes[i:] {
			l.units[i+j] = offset
			offset += utf16.RuneLen(r)
		}
		l.units[l.length] = offset
		break
	}
	return l
}

func (l *TextLayout) utf16Index(i int) int {
	if l.units == nil {
		return i
	}
	return l.units[i]
}

func (l *TextLayout) runeIndex(offset int, forward bool) int {
	i := max(0, min(offset, l.utf16Index(l.length)))
	if l.units != nil {
		j, exact := slices.BinarySearch(l.units, i)
		i = j
		if !exact && !forward {
			i--
		}
	}
	if i == 0 || i == l.length {
		return i
	}
	if forward {
		return l.geometry.NextBoundary(i - 1)
	}
	return l.geometry.PreviousBoundary(i + 1)
}

func (l *TextLayout) Size() (float32, float32) {
	n := native(l)
	return n.Width, n.Height
}

// FirstLinePosition returns the first line's left edge and baseline
// without allocating a slice for the other lines.
func (l *TextLayout) FirstLinePosition() (x, baseline float32) {
	lines := native(l).Lines
	if len(lines) == 0 {
		return 0, 0
	}
	first := lines[0]
	return first.X, first.Baseline
}

func (l *TextLayout) Lines() []TextLine {
	lines := native(l).Lines
	out := make([]TextLine, len(lines))
	for i, line := range lines {
		out[i] = TextLine{
			Rect:     ui.Rect{X: line.X, Y: line.Y, W: line.Width, H: line.Height},
			Baseline: line.Baseline, Ascent: line.Ascent, Descent: line.Descent, RTL: line.RTL,
			Start: l.utf16Index(line.Start), End: l.utf16Index(line.End),
		}
	}
	return out
}

func (l *TextLayout) Caret(offset int) ui.Rect {
	x, y, h := l.geometry.Caret(l.runeIndex(offset, false))
	return ui.Rect{X: x, Y: y, W: 1, H: h}
}

func (l *TextLayout) IndexAt(pt ui.Point) int {
	return l.utf16Index(l.geometry.IndexAt(pt.X, pt.Y))
}

func (l *TextLayout) PreviousBoundary(offset int) int {
	return l.utf16Index(l.geometry.PreviousBoundary(l.runeIndex(offset, true)))
}

func (l *TextLayout) NextBoundary(offset int) int {
	return l.utf16Index(l.geometry.NextBoundary(l.runeIndex(offset, false)))
}

func (l *TextLayout) SelectionRects(ranges ...ui.TextInputRange) []ui.Rect {
	var out []ui.Rect
	for _, r := range ranges {
		start, end := min(r.Start, r.End), max(r.Start, r.End)
		for _, box := range native(l).SelectionVisual(l.runeIndex(start, false), l.runeIndex(end, true), false) {
			out = append(out, ui.Rect{X: box.X, Y: box.Y, W: box.W, H: box.H})
		}
	}
	return out
}

func (l *TextLayout) Objects() []Object {
	type box struct{ height, descent, shift float32 }
	var objects map[int]box
	i := 0
	for _, sp := range l.spans {
		n := utf8.RuneCountInString(sp.Text)
		if sp.ObjectWidth > 0 {
			if objects == nil {
				objects = make(map[int]box)
			}
			b := box{sp.ObjectHeight, sp.ObjectDescent, style.Resolve(sp.Style).BaselineShift()}
			for j := range n {
				objects[i+j] = b
			}
		}
		i += n
	}
	if len(objects) == 0 {
		return nil
	}
	var out []Object
	for _, line := range native(l).Lines {
		for _, g := range line.Glyphs {
			if g.Object {
				b := objects[g.Cluster]
				out = append(out, Object{l.utf16Index(g.Cluster), ui.Rect{X: g.X, Y: line.Baseline - b.height - b.shift, W: g.Advance, H: b.height + b.descent}})
			}
		}
	}
	return out
}

func (l *TextLayout) Draw(p *ui.Painter, x, y float32, ink style.Color) {
	if l == nil {
		return
	}
	if l.plain {
		p.Text(native(l), x, y, ink)
		return
	}
	p.TextSpans(native(l), l.spans, x, y, ink)
}

package textlayout

import (
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// LatinSegment is a contiguous byte range of text that either prefers the
// body Latin font (Latin == true) or stays on the primary body font.
type LatinSegment struct {
	Start, End int
	Latin      bool
}

// IsBodyLatinRune reports whether r belongs to the Latin/ASCII/digit set that
// should prefer the body Latin font over the primary body font. Fullwidth East
// Asian forms (U+FF00..U+FFEF) and non-Latin scripts stay on the body font.
func IsBodyLatinRune(r rune) bool {
	if r <= 0x007F {
		return r >= 0x0021 && r <= 0x007E
	}
	if r >= 0xFF00 && r <= 0xFFEF {
		return false
	}
	return unicode.Is(unicode.Latin, r)
}

func isLatinExtender(r rune) bool {
	return r == 0x200D || r == 0xFE0E || r == 0xFE0F ||
		unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Me, r)
}

func isInlineBreak(r rune) bool {
	return r == '\n' || r == '\r' || r == '\u2028'
}

func isInlineSpace(r rune) bool {
	return r == ' ' || r == '\u00A0' || r == '\t'
}

// isKeycapBase reports whether text[i:] starts a Unicode emoji keycap sequence
// such as "1\uFE0F\u20E3" or "#\u20E3", which should stay on the body/emoji
// fallback path rather than using a Latin font.
func isKeycapBase(text string, i int, r rune, n int) bool {
	if !(r >= '0' && r <= '9' || r == '#' || r == '*') {
		return false
	}
	rest := text[i+n:]
	next, m := utf8.DecodeRuneInString(rest)
	if next == 0x20E3 {
		return true
	}
	if next == 0xFE0F {
		after, _ := utf8.DecodeRuneInString(rest[m:])
		return after == 0x20E3
	}
	return false
}

// SplitLatinSegments partitions text into contiguous runs for body Latin font
// isolation. Combining marks and joiners stay attached to their base rune.
// Inline spaces stay on the Latin font only when not adjacent to a non-Latin
// rune within the same line, keeping CJK-Latin boundaries symmetric while
// keeping pure-Latin or pure-CJK lines unsplit.
func SplitLatinSegments(text string) []LatinSegment {
	if text == "" {
		return nil
	}

	const (
		clsBody uint8 = iota
		clsLatin
		clsSpace
		clsBreak
	)

	// Fast path: scan once to avoid per-rune scratch allocation when the text
	// is purely non-Latin or purely Latin.
	hasLatin := false
	hasBody := false
	for i := 0; i < len(text); {
		r, n := utf8.DecodeRuneInString(text[i:])
		switch {
		case isInlineBreak(r), isInlineSpace(r), isLatinExtender(r):
		case !isKeycapBase(text, i, r, n) && IsBodyLatinRune(r):
			hasLatin = true
		default:
			hasBody = true
		}
		if hasLatin && hasBody {
			break
		}
		i += n
	}
	if !hasLatin {
		return []LatinSegment{{Start: 0, End: len(text), Latin: false}}
	}
	if !hasBody {
		// Pure Latin text with optional spaces/line breaks stays one segment.
		return []LatinSegment{{Start: 0, End: len(text), Latin: true}}
	}

	type runeTok struct {
		start, end int
		cls        uint8
	}
	toks := make([]runeTok, 0, len(text))
	prevStrong := clsBody
	for i := 0; i < len(text); {
		r, n := utf8.DecodeRuneInString(text[i:])
		var cls uint8
		switch {
		case isInlineBreak(r):
			cls = clsBreak
			prevStrong = clsBody
		case isInlineSpace(r):
			cls = clsSpace
		case isLatinExtender(r):
			cls = prevStrong
		case !isKeycapBase(text, i, r, n) && IsBodyLatinRune(r):
			cls = clsLatin
			prevStrong = clsLatin
		default:
			cls = clsBody
			prevStrong = clsBody
		}
		toks = append(toks, runeTok{start: i, end: i + n, cls: cls})
		i += n
	}

	// Resolve space runs symmetrically against their immediate line neighbors.
	const clsNone uint8 = 255
	for i := 0; i < len(toks); {
		if toks[i].cls != clsSpace {
			i++
			continue
		}
		j := i + 1
		for j < len(toks) && toks[j].cls == clsSpace {
			j++
		}
		left := clsNone
		if i > 0 && toks[i-1].cls != clsBreak {
			left = toks[i-1].cls
		}
		right := clsNone
		if j < len(toks) && toks[j].cls != clsBreak {
			right = toks[j].cls
		}
		resolved := clsBody
		if left != clsBody && right != clsBody && (left == clsLatin || right == clsLatin) {
			resolved = clsLatin
		}
		for k := i; k < j; k++ {
			toks[k].cls = resolved
		}
		i = j
	}

	out := make([]LatinSegment, 0, 4)
	for _, tok := range toks {
		latin := tok.cls == clsLatin
		if n := len(out); n > 0 && out[n-1].Latin == latin {
			out[n-1].End = tok.end
		} else {
			out = append(out, LatinSegment{Start: tok.start, End: tok.end, Latin: latin})
		}
	}
	return out
}

// SplitLatinSpans applies latinFamily only to Latin/ASCII/digit segments of
// spans that do not already declare a custom Font (leaving inline code, <kbd>,
// and inline objects untouched). Spans carrying horizontal Padding (such as
// #tag pills) are never split mid-pill: they use latinFamily only when their
// entire text is Latin.
func SplitLatinSpans(spans []ui.Span, latinFamily string) []ui.Span {
	if latinFamily == "" || len(spans) == 0 {
		return spans
	}
	var out []ui.Span
	for i, sp := range spans {
		if sp.Text == "" || sp.ObjectWidth > 0 {
			if out != nil {
				out = append(out, sp)
			}
			continue
		}
		var hasPadX bool
		if sp.Style != (style.Attr{}) {
			res := style.Resolve(sp.Style)
			if res.Font() != "" {
				if out != nil {
					out = append(out, sp)
				}
				continue
			}
			pad := res.Padding()
			hasPadX = pad.IsSet() && (pad.Left > 0 || pad.Right > 0)
		}
		segs := SplitLatinSegments(sp.Text)
		if len(segs) == 0 || (len(segs) == 1 && !segs[0].Latin) {
			if out != nil {
				out = append(out, sp)
			}
			continue
		}
		if hasPadX && len(segs) > 1 {
			// Keep padded badges (e.g. #中文English) as a single intact pill.
			if out != nil {
				out = append(out, sp)
			}
			continue
		}
		if out == nil {
			out = make([]ui.Span, 0, len(spans)+len(segs))
			out = append(out, spans[:i]...)
		}
		if len(segs) == 1 {
			sp.Style = style.Of(sp.Style, style.Font(latinFamily))
			out = append(out, sp)
			continue
		}
		for _, seg := range segs {
			piece := sp
			piece.Text = sp.Text[seg.Start:seg.End]
			if seg.Latin {
				piece.Style = style.Of(piece.Style, style.Font(latinFamily))
			}
			out = append(out, piece)
		}
	}
	if out == nil {
		return spans
	}
	return out
}

// SplitLatinText splits plain text into ui.Spans so only Latin/ASCII/digit
// segments override the font to latinFamily.
func SplitLatinText(text, latinFamily string) []ui.Span {
	return SplitLatinSpans([]ui.Span{{Text: text}}, latinFamily)
}

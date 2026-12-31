package textlayout

import (
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var keycapEmoji = regexp.MustCompile("[0-9#*]\ufe0f?\u20e3")

// KeycapSpans gives keycap emoji such as 1️⃣ the font that has them. Windows
// finds it on its own only for regular text in the system font. In others, as
// key caps and bold text have, it draws the digit and puts a box over it.
// An emoji becomes one span in the style of its digit, also where it was
// spread over several: highlighted code can have the digit in a color of its
// own, and text that fades in has a span for every code point. The parts of a
// span with a background are one box, or their backgrounds would overlap.
func KeycapSpans(spans []ui.Span) []ui.Span {
	if runtime.GOOS != "windows" || !slices.ContainsFunc(spans, func(s ui.Span) bool { return strings.Contains(s.Text, "\u20e3") }) {
		return spans
	}
	var all strings.Builder
	for _, s := range spans {
		all.WriteString(s.Text)
	}
	text := all.String()
	emoji := keycapEmoji.FindAllStringIndex(text, -1)
	var out []ui.Span
	done, end := 0, 0
	for i, s := range spans {
		first := len(out)
		end += len(s.Text)
		for len(emoji) > 0 && emoji[0][0] < end {
			at := emoji[0]
			emoji = emoji[1:]
			if s.Text = text[done:at[0]]; s.Text != "" {
				out = append(out, s)
			}
			keycap := s
			keycap.Text = text[at[0]:at[1]]
			keycap.Style = style.Of(s.Style, style.Font("Segoe UI Symbol"))
			out = append(out, keycap)
			done = at[1]
		}
		if done < end {
			s.Text = text[done:end]
			out = append(out, s)
			done = end
		}
		if parts := out[first:]; len(parts) > 1 && s.Box == 0 && style.Resolve(s.Style).Background().IsSet() {
			for j := range parts {
				parts[j].Box = uint32(i + 1)
			}
		}
	}
	return out
}

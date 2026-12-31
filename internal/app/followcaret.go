package app

import (
	"strings"
	"unicode/utf8"

	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/history"
	"github.com/egoist/mygo/ui"
)

// followCaret puts the caret of to, which shows from as it is by now, into the
// words it stood in. The user may be writing while another program, or a sync,
// changes another place of the file.
func followCaret(from, to *document) {
	if from.source != to.source || from.ed == nil || to.ed == nil {
		return
	}
	if from.source && from.sourceInit {
		at, top := from.followSource(from.preview, to.sourceEffectiveText(), from.sourceSelStart, from.sourceSelEnd, from.sourceCaret)
		to.sourceSelStart, to.sourceSelEnd, to.sourceCaret, to.previewCaret = at[0], at[1], at[2], at[2]
		to.sourceCaretMoved = from.sourceCaretMoved
		to.sourceTop = top
		to.followPage(from)
	}
	anchor, caret := from.ed.TextSelection()
	followSelection(to.ed, from.ed.Text(), anchor, caret)
}

// replaceDocument shows doc in the place of what ed has, as one step to undo.
func replaceDocument(ed *editor.Editor, doc *model.Document) {
	keepWriting(ed, func() { ed.Engine.ReplaceDocument(doc) })
}

// loadDocument shows doc in the place of what ed has, with nothing to undo: it is
// what the file says by now. loaded runs once it is there, before an input method
// goes on.
func loadDocument(ed *editor.Editor, doc *model.Document, loaded func()) {
	keepWriting(ed, func() {
		ed.Engine.Load(doc)
		if loaded != nil {
			loaded()
		}
	})
}

// keepWriting has show give ed another text. The caret stays in the words it
// stands in, and an input method goes on with its word there: the user may be
// writing while an agent changes the document, or go on after a merge.
func keepWriting(ed *editor.Editor, show func()) {
	defer ed.SuspendEditing()()
	was := ed.Text()
	anchor, caret := ed.TextSelection()
	show()
	followSelection(ed, was, anchor, caret)
}

// followSelection selects in ed what was selected in the text was.
func followSelection(ed *editor.Editor, was string, anchor, caret int) {
	now := ed.Text()
	at := followPlaces(was, now, model.ByteOffset(was, anchor), model.ByteOffset(was, caret))
	ed.SetSelection(ui.UTF16Len(now[:at[0]]), ui.UTF16Len(now[:at[1]]))
}

// followPage shows the page beside the source where the one of from is, with the
// caret in the words it stood in there.
func (d *document) followPage(from *document) {
	page := from.sourcePreviewEd
	if page == nil || !d.sourceSplit || !d.ensureSourcePreviewEditor() {
		return
	}
	ed := d.sourcePreviewEd
	anchor, caret := page.TextSelection()
	followSelection(ed, page.Text(), anchor, caret)
	ed.Scroll = page.Scroll
	d.sourcePreviewCaret, d.sourcePreviewBlock = ed.Caret, ed.CaretSourceAnchor().BlockID
	d.sourcePreviewLine, _ = lineColAtRune(d.preview, d.sourceCaret)
	d.sourceActiveSide = from.sourceActiveSide
	d.keepPreviewPosition(from.capturePreviewPosition(), pageTexts(page))
}

// followSource is followRunes for the source of d, which tells where the line at
// the top of its view is now, too. Only the lines that were shown are measured, so
// the same distance from the start of the text can be pages away from that line.
func (d *document) followSource(was, now string, at ...int) ([]int, *sourceReturnPosition) {
	pos := d.sourceTop
	if pos == nil {
		pos = d.sourcePositionAt(d.previewScroll.Y())
	}
	if pos == nil || pos.line == 0 && pos.offset <= 0 {
		return followRunes(was, now, at...), pos
	}
	at = followRunes(was, now, append(at, runeOffsetAtLine(was, pos.line))...)
	line, _ := lineColAtRune(now, at[len(at)-1])
	return at, &sourceReturnPosition{line: line - 1, offset: pos.offset}
}

// followRunes is followPlaces with the places counted in runes.
func followRunes(was, now string, at ...int) []int {
	for i, r := range at {
		at[i] = runeByte(was, r)
	}
	out := followPlaces(was, now, at...)
	for i, b := range out {
		out[i] = utf8.RuneCountInString(now[:b])
	}
	return out
}

// runeByte is where the rune at of text begins.
func runeByte(text string, at int) int {
	for i := range text {
		if at <= 0 {
			return i
		}
		at--
	}
	return len(text)
}

// followPlaces finds the places at of the text was, in bytes, in the text now:
// in the same line, or in what became of it.
func followPlaces(was, now string, at ...int) []int {
	out := make([]int, len(at))
	if was == now {
		copy(out, at)
		return out
	}
	old, new := strings.Split(was, "\n"), strings.Split(now, "\n")
	starts := make([]int, len(new)+1)
	for i, line := range new {
		starts[i+1] = starts[i] + len(line) + 1
	}
	in := make([]int, len(at))
	for i, b := range at {
		in[i] = strings.Count(was[:b], "\n")
	}
	lines := followLines(old, new, in)
	for i, b := range at {
		col := b - (strings.LastIndexByte(was[:b], '\n') + 1)
		if to := lines[i]; to >= 0 {
			out[i] = starts[to] + followColumn(old[in[i]], new[to], col)
		} else {
			out[i] = min(starts[^to], len(now)) // the line is gone, and this one follows
		}
	}
	return out
}

// followEdit makes in the text now what the user did to the text was, which is
// typed since. It is what they typed before now was shown to them.
func followEdit(was, typed, now string) string {
	head, tail := sharedEnds(was, typed)
	at := followPlaces(was, now, head, len(was)-tail)
	return now[:at[0]] + typed[head:len(typed)-tail] + now[max(at[0], at[1]):]
}

// followLines tells for each of the lines at of old which one of new it is, or
// which one came in its place. For one that is just gone, that is ^n with the
// line n that follows. Only those lines are compared with what came in their
// place: where a program changed every line, there are as many of them.
func followLines(old, new []string, at []int) []int {
	lines := make([]int, len(at))
	var o, n, gone, came int // the lines passed, and those of the change last passed
	settle := func() {
		for i, l := range at {
			if l < o-gone || l >= o {
				continue
			}
			best, like := ^n, 0
			if came > 0 { // where nothing is alike
				best = n - came + min(l-(o-gone), came-1)
			}
			for j := n - came; j < n; j++ {
				if k := alike(old[l], new[j]); k > like {
					best, like = j, k
				}
			}
			lines[i] = best
		}
		gone, came = 0, 0
	}
	for _, l := range history.DiffLines(old, new) {
		switch l.Op {
		case history.Removed:
			gone++
			o++
		case history.Added:
			came++
			n++
		default:
			settle()
			for i, l := range at {
				if l == o {
					lines[i] = n
				}
			}
			o++
			n++
		}
	}
	settle()
	return lines
}

// alike counts the bytes at both ends that the lines a and b share.
func alike(a, b string) int {
	head, tail := sharedEnds(a, b)
	return head + tail
}

// sharedEnds counts the bytes a and b begin and end with alike, in whole runes.
func sharedEnds(a, b string) (head, tail int) {
	for head < len(a) && head < len(b) {
		r, n := utf8.DecodeRuneInString(a[head:])
		if q, _ := utf8.DecodeRuneInString(b[head:]); q != r {
			break
		}
		head += n
	}
	for tail < len(a)-head && tail < len(b)-head {
		r, n := utf8.DecodeLastRuneInString(a[head : len(a)-tail])
		if q, _ := utf8.DecodeLastRuneInString(b[head : len(b)-tail]); q != r {
			break
		}
		tail += n
	}
	return head, tail
}

// followColumn finds the place col of the line was in now, which it became.
func followColumn(was, now string, col int) int {
	head, tail := sharedEnds(was, now)
	switch {
	case col <= head:
		return col
	case col >= len(was)-tail:
		return len(now) - (len(was) - col)
	}
	return len(now) - tail // it stood in the words that are others now
}

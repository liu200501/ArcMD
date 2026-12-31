package document

import (
	"slices"
	"strings"
	"testing"
)

// PlainText walks the tree itself; it must say what the leaves say.
func TestPlainTextMatchesLeaves(t *testing.T) {
	table := Table(2, 2)
	table.Children[0].Children[0].Runs = []Run{{Text: "a"}, {Text: "b", Style: Style{Bold: true}}}
	table.Children[0].Children[0].ColSpan = 2
	table.Children[1].Children[1].Runs = []Run{{Text: "d"}}
	cols := Columns()
	cols.Children[1].Children[0].Runs = []Run{{Text: "right"}}
	d := &Document{Blocks: []*Block{NewBlock("heading", "Title"), table, cols, NewBlock("paragraph", "")}}
	var parts []string
	for _, l := range d.Leaves() {
		parts = append(parts, l.Block.Text())
	}
	if got, want := d.PlainText(), strings.Join(parts, "\n"); got != want {
		t.Fatalf("plain text %q, leaves %q", got, want)
	}
	if (&Document{}).PlainText() != "" {
		t.Fatal("empty document has text")
	}
}

func TestMapBlockRunTextMovesMarkdownEscapes(t *testing.T) {
	b := &Block{
		Runs:            []Run{{Text: "pre "}, {Text: "Trip|Shown #Alias"}, {Text: " #code", Style: Style{Code: true}}},
		MarkdownEscapes: []int{15, 22},
	}
	MapBlockRunText(b, func(r Run) bool { return !r.Style.Code }, func(s string) string {
		return strings.Replace(s, "Trip", "Holiday", 1)
	})
	if got := b.Text(); got != "pre Holiday|Shown #Alias #code" {
		t.Fatalf("text = %q", got)
	}
	if got, want := b.MarkdownEscapes, []int{18, 25}; !slices.Equal(got, want) {
		t.Fatalf("MarkdownEscapes = %v, want %v", got, want)
	}
}

func TestMapBlockRunTextKeepsOffsetsBetweenRenames(t *testing.T) {
	const prefix, suffix = "前 #pref ", " #code"
	const before = "[[Trip|📍 #A]] 旅途 #Middle [[Long Name#Top|#B]] [[Trip|#C]] #Real"
	const after = "[[旅行🌴|📍 #A]] 旅途 #Middle [[X#Top|#B]] [[旅行🌴|#C]] #Real"
	escapes := func(text string) (positions []int) {
		for _, mark := range []string{"#pref", "#A", "#Middle", "#B", "#C", "#code"} {
			positions = append(positions, strings.Index(text, mark))
		}
		return positions
	}
	comments := func(text string) (out []InlineComment) {
		// The model keeps comments in their original order, even when unsorted.
		for _, mark := range []string{"#Real", "#B", "#A", "旅途", "#code"} {
			out = append(out, InlineComment{Offset: Len(text[:strings.Index(text, mark)]), Text: "<!--keep-->"})
		}
		return out
	}
	b := &Block{Runs: []Run{{Text: prefix}, {Text: before}, {Text: suffix, Style: Style{Code: true}}}}
	b.MarkdownEscapes, b.Comments = escapes(b.Text()), comments(b.Text())
	replace := strings.NewReplacer("Trip", "旅行🌴", "Long Name", "X")
	MapBlockRunText(b, func(r Run) bool { return !r.Style.Code }, replace.Replace)
	want := prefix + after + suffix
	if b.Text() != want || !slices.Equal(b.MarkdownEscapes, escapes(want)) || !slices.Equal(b.Comments, comments(want)) {
		t.Fatalf("mapped %q with escapes %v and comments %+v", b.Text(), b.MarkdownEscapes, b.Comments)
	}
}

func TestHasKind(t *testing.T) {
	cols := Columns()
	d := &Document{Blocks: []*Block{NewBlock("paragraph", "x"), cols}}
	if d.HasKind("footnote") || !d.HasKind("column") || !d.HasKind("paragraph") {
		t.Fatal("kinds before")
	}
	cols.Children[0].Children = append(cols.Children[0].Children, &Block{ID: NewID(), Kind: "footnote", NoteLabel: "1"})
	if !d.HasKind("footnote") {
		t.Fatal("nested footnote not found")
	}
}

func TestPlainTextAndCodeSpans(t *testing.T) {
	table := Table(1, 2)
	table.Children[0].Children[0].Runs = []Run{
		{Text: "prose "},
		{Text: "#cellcode", Style: Style{Code: true}},
	}
	table.Children[0].Children[1].Runs = []Run{
		{Text: "#celltag"},
	}

	callout := &Block{
		ID:   NewID(),
		Kind: "callout",
		Children: []*Block{
			NewBlock("code", "#in-callout-code"),
			NewBlock("paragraph", "#in-callout-prose"),
		},
	}

	p := &Block{
		ID:   NewID(),
		Kind: "paragraph",
		Runs: []Run{
			{Text: "before "},
			{Text: "#code1", Style: Style{Code: true}},
			{Text: "#kbd1", Style: Style{Kbd: true}},
			{Text: " #prose-tag"},
		},
	}

	d := &Document{Blocks: []*Block{
		NewBlock("code", "#include \"simdjson/jsonparser.h\""),
		NewBlock("raw", "<div>#rawtag</div>"),
		NewBlock("math", "#mathvar"),
		p,
		callout,
		table,
	}}

	plain, spans := d.PlainTextAndCodeSpans()
	if plain != d.PlainText() {
		t.Fatalf("PlainTextAndCodeSpans text mismatch:\ngot:  %q\nwant: %q", plain, d.PlainText())
	}
	var got []string
	for _, sp := range spans {
		got = append(got, plain[sp[0]:sp[1]])
	}
	want := []string{
		"#include \"simdjson/jsonparser.h\"",
		"<div>#rawtag</div>",
		"#mathvar",
		"#code1#kbd1",
		"#in-callout-code",
		"#cellcode",
	}
	if len(got) != len(want) {
		t.Fatalf("code spans = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("span[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestEscapeHelpersAndPlainTextSpans(t *testing.T) {
	if got := SliceEscapes([]int{0, 3, 5, 9}, 3, 9); !slices.Equal(got, []int{0, 2}) {
		t.Fatalf("SliceEscapes = %v, want [0 2]", got)
	}
	if got := MergeEscapes([]int{1, 5}, []int{0, 3, 5}, 2); !slices.Equal(got, []int{1, 2, 5, 7}) {
		t.Fatalf("MergeEscapes = %v, want [1 2 5 7]", got)
	}

	// Fragment slices MarkdownEscapes for partial selections, and Paste keeps
	// them on both single-block and multi-block splits.
	src := New()
	src.Blocks[0].Runs = []Run{{Text: "abc #def"}}
	src.Blocks[0].MarkdownEscapes = []int{4}
	eng := NewEngine(src)
	eng.SetSelection(4, 8)
	frag := eng.Fragment()
	if got := frag.Blocks[0].MarkdownEscapes; !slices.Equal(got, []int{0}) {
		t.Fatalf("partial Fragment escapes = %v, want [0]", got)
	}

	dst := New()
	dst.Blocks[0].Runs = []Run{{Text: "x#y"}}
	dst.Blocks[0].MarkdownEscapes = []int{1}
	dEng := NewEngine(dst)
	dEng.SetSelection(1, 1)
	dEng.Paste(frag)
	if dEng.Doc.Blocks[0].Text() != "x#def#y" || !slices.Equal(dEng.Doc.Blocks[0].MarkdownEscapes, []int{1, 5}) {
		t.Fatalf("single-block Paste got text=%q escapes=%v, want x#def#y [1 5]", dEng.Doc.Blocks[0].Text(), dEng.Doc.Blocks[0].MarkdownEscapes)
	}

	multi := New()
	multi.Blocks = []*Block{NewBlock("paragraph", "A"), NewBlock("paragraph", "B")}
	d2 := New()
	d2.Blocks[0].Runs = []Run{{Text: "#p #s"}}
	d2.Blocks[0].MarkdownEscapes = []int{0, 3}
	d2Eng := NewEngine(d2)
	d2Eng.SetSelection(2, 2)
	d2Eng.Paste(multi)
	if len(d2Eng.Doc.Blocks) != 4 || !slices.Equal(d2Eng.Doc.Blocks[0].MarkdownEscapes, []int{0}) || !slices.Equal(d2Eng.Doc.Blocks[3].MarkdownEscapes, []int{1}) {
		t.Fatalf("multi-block Paste escapes: first=%v last=%v", d2Eng.Doc.Blocks[0].MarkdownEscapes, d2Eng.Doc.Blocks[len(d2Eng.Doc.Blocks)-1].MarkdownEscapes)
	}

	// PlainTextAndCodeSpans excludes escaped hashes, including contiguous ## runs,
	// merged with inline code spans in sorted order.
	p := &Block{
		ID:   NewID(),
		Kind: "paragraph",
		Runs: []Run{
			{Text: "##tag "},
			{Text: "`c`", Style: Style{Code: true}},
			{Text: " #esc #ok"},
		},
		MarkdownEscapes: []int{0, 10},
	}
	doc := &Document{Blocks: []*Block{p}}
	plain, spans := doc.PlainTextAndCodeSpans()
	var excluded []string
	for _, sp := range spans {
		excluded = append(excluded, plain[sp[0]:sp[1]])
	}
	if want := []string{"##", "`c`", "#"}; !slices.Equal(excluded, want) {
		t.Fatalf("excluded spans = %q, want %q (plain=%q spans=%v)", excluded, want, plain, spans)
	}
}

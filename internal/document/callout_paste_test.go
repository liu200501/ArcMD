package document

import "testing"

func calloutTestDoc(text string) *Document {
	d := New()
	callout := NewBlock("callout", text)
	callout.Color, callout.Emoji = "yellow", "💡"
	d.Blocks = []*Block{callout}
	return d
}

func calloutPasteFragment(texts ...string) *Document {
	f := New()
	f.Blocks = nil
	for _, text := range texts {
		f.Blocks = append(f.Blocks, NewBlock("paragraph", text))
	}
	return f
}

// A one-paragraph callout wraps the pasted blocks: what came before the caret,
// the pasted blocks, then what came after it, and the callout keeps its tone.
func TestPasteInCalloutWrapsOneParagraphCallout(t *testing.T) {
	d := calloutTestDoc("开头结尾")
	e := NewEngine(d)
	// NewEngine clones the document, so the edited callout is the engine's.
	callout := e.Doc.Blocks[0]
	e.SetSelection(Len("开头"), Len("开头"))
	if !e.PasteInCallout(calloutPasteFragment("A", "B")) {
		t.Fatal("PasteInCallout refused a caret inside a callout")
	}
	if len(e.Doc.Blocks) != 1 || e.Doc.Blocks[0] != callout {
		t.Fatalf("the paste left the callout: %d top-level blocks", len(e.Doc.Blocks))
	}
	if !callout.IsQuoteContainer() {
		t.Fatal("the callout did not become a container")
	}
	if len(callout.Runs) != 0 {
		t.Fatalf("the container kept inline runs: %+v", callout.Runs)
	}
	if callout.Color != "yellow" || callout.Emoji != "💡" {
		t.Fatalf("the callout lost its tone: color=%q emoji=%q", callout.Color, callout.Emoji)
	}
	want := []string{"开头", "A", "B", "结尾"}
	if len(callout.Children) != len(want) {
		t.Fatalf("children = %d, want %d: %+v", len(callout.Children), len(want), callout.Children)
	}
	for i, text := range want {
		if got := callout.Children[i].Text(); got != text {
			t.Fatalf("child %d = %q, want %q", i, got, text)
		}
		if callout.Children[i].Kind != "paragraph" {
			t.Fatalf("child %d kind = %q, want paragraph", i, callout.Children[i].Kind)
		}
	}
	// The caret stays inside the callout, right after the pasted lines.
	leaves := e.Doc.Leaves()
	if len(leaves) != len(want) {
		t.Fatalf("leaves = %d, want %d", len(leaves), len(want))
	}
	if e.Caret != leaves[2].End {
		t.Fatalf("caret = %d, want %d (after the last pasted line)", e.Caret, leaves[2].End)
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatalf("the callout became invalid: %v", err)
	}
}

// A container keeps its other children: only the paragraph the caret stands in
// gives way to the pasted blocks.
func TestPasteInCalloutReplacesOnlyTheCaretParagraph(t *testing.T) {
	d := New()
	d.Blocks = []*Block{{ID: NewID(), Kind: "callout", Color: "green", Children: []*Block{
		NewBlock("paragraph", "一"),
		NewBlock("paragraph", "two"),
	}}}
	e := NewEngine(d)
	callout := e.Doc.Blocks[0]
	leaves := e.Doc.Leaves()
	e.SetSelection(leaves[1].Start+1, leaves[1].Start+1)
	if !e.PasteInCallout(calloutPasteFragment("A", "B")) {
		t.Fatal("PasteInCallout refused a caret inside a callout container")
	}
	want := []string{"一", "t", "A", "B", "wo"}
	if len(callout.Children) != len(want) {
		t.Fatalf("children = %d, want %d: %+v", len(callout.Children), len(want), callout.Children)
	}
	for i, text := range want {
		if got := callout.Children[i].Text(); got != text {
			t.Fatalf("child %d = %q, want %q", i, got, text)
		}
	}
	if callout.Color != "green" {
		t.Fatalf("the container lost its tone: %q", callout.Color)
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatalf("the container became invalid: %v", err)
	}
}

// One paste is one undo step, whatever it turned the callout into.
func TestPasteInCalloutUndoesAsOneStep(t *testing.T) {
	d := calloutTestDoc("x")
	e := NewEngine(d)
	e.SetSelection(1, 1)
	e.PasteInCallout(calloutPasteFragment("a", "b"))
	if err := d.Validate(); err != nil {
		t.Fatalf("the callout became invalid: %v", err)
	}
	e.Undo()
	if len(e.Doc.Blocks) != 1 {
		t.Fatalf("blocks = %d, want 1", len(e.Doc.Blocks))
	}
	if got := e.Doc.Blocks[0]; got.Kind != "callout" || len(got.Children) != 0 || got.Text() != "x" {
		t.Fatalf("undo did not restore the one-paragraph callout: %+v", got)
	}
}

// Outside a callout the paste is not this method's business, and nothing moves.
func TestPasteInCalloutLeavesOtherBlocksAlone(t *testing.T) {
	d := New()
	d.Blocks = []*Block{NewBlock("paragraph", "text")}
	e := NewEngine(d)
	e.SetSelection(2, 2)
	if e.PasteInCallout(calloutPasteFragment("a")) {
		t.Fatal("PasteInCallout accepted a caret outside a callout")
	}
	if len(e.Doc.Blocks) != 1 || e.Doc.Blocks[0].Text() != "text" {
		t.Fatalf("the document changed: %+v", e.Doc.Blocks)
	}
}

// A read-only document never takes a paste.
func TestPasteInCalloutRefusesReadOnly(t *testing.T) {
	d := calloutTestDoc("x")
	e := NewEngine(d)
	e.SetSelection(1, 1)
	e.ReadOnly = true
	if e.PasteInCallout(calloutPasteFragment("a", "b")) {
		t.Fatal("PasteInCallout accepted a paste in a read-only document")
	}
	if got := e.Doc.Blocks[0]; len(got.Children) != 0 || got.Text() != "x" {
		t.Fatalf("a read-only document changed: %+v", got)
	}
}

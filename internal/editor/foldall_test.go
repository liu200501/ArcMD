package editor

import "testing"

// ToggleAllCodeFolds folds every code block when any is open, then unfolds
// them all.
func TestToggleAllCodeFolds(t *testing.T) {
	e := New("# T\n\n```go\na\n```\n\n```go\nb\n```\n")
	var codes []int
	for i, b := range e.Doc.Blocks {
		if b.Kind == "code" {
			codes = append(codes, i)
		}
	}
	if len(codes) != 2 {
		t.Fatalf("want 2 code blocks, got %d", len(codes))
	}

	if !e.ToggleAllCodeFolds() {
		t.Fatal("first toggle changed nothing")
	}
	for _, i := range codes {
		if !e.Doc.Blocks[i].Folded {
			t.Fatalf("block %d not folded after fold-all", i)
		}
	}

	if !e.ToggleAllCodeFolds() {
		t.Fatal("second toggle changed nothing")
	}
	for _, i := range codes {
		if e.Doc.Blocks[i].Folded {
			t.Fatalf("block %d still folded after unfold-all", i)
		}
	}
}

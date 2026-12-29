package document

import "testing"

// A ``` fence typed on its own line becomes a DeepSeek style code block when
// the host set that as the default for new blocks, and an ordinary one
// otherwise. The language given on the fence is kept either way.
func TestEnterCodeFenceUsesDefaultCodeDeepSeek(t *testing.T) {
	const src = "```go"
	e := textEngine(src)
	e.SetSelection(Len(src), Len(src))
	e.DefaultCodeDeepSeek = true
	e.Enter(false)
	b := e.Doc.Blocks[0]
	if b.Kind != "code" || b.Language != "go" || !b.DeepSeek {
		t.Fatalf("typed fence = %+v, want a DeepSeek code block with language go", b)
	}

	plain := textEngine(src)
	plain.SetSelection(Len(src), Len(src))
	plain.Enter(false)
	if p := plain.Doc.Blocks[0]; p.Kind != "code" || p.Language != "go" || p.DeepSeek {
		t.Fatalf("typed fence without the default = %+v, want a plain code block", p)
	}
}

// SetDeepSeek only marks code blocks, and clearing the mark works.
func TestSetDeepSeekMarksOnlyCodeBlocks(t *testing.T) {
	d := New()
	d.Blocks = []*Block{NewBlock("paragraph", "hello"), NewBlock("code", "x")}
	e := NewEngineOwned(d)
	e.SetDeepSeek(e.Doc.Blocks[0].ID, true)
	if e.Doc.Blocks[0].DeepSeek {
		t.Fatal("a paragraph took the DeepSeek mark")
	}
	code := e.Doc.Blocks[1]
	e.SetDeepSeek(code.ID, true)
	if !code.DeepSeek {
		t.Fatal("SetDeepSeek did not mark the code block")
	}
	e.SetDeepSeek(code.ID, false)
	if code.DeepSeek {
		t.Fatal("SetDeepSeek(false) did not clear the mark")
	}
}

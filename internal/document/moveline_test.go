package document

import (
	"slices"
	"testing"
)

func blockTexts(blocks []*Block) []string {
	out := make([]string, 0, len(blocks))
	for _, b := range blocks {
		out = append(out, b.Text())
	}
	return out
}

func TestMoveLinesTopLevelBlocksAndSelection(t *testing.T) {
	e := pageOf("alpha", "beta", "gamma", "delta")
	// Caret inside "beta" at offset 2 ("be|ta").
	b1 := e.LeafAtIndex(1)
	e.SetSelection(b1.Start+2, b1.Start+2)

	if !e.MoveLines(-1) {
		t.Fatal("MoveLines(-1) returned false")
	}
	if got := texts(e); got != "beta,alpha,gamma,delta" {
		t.Fatalf("after move up = %q, want beta,alpha,gamma,delta", got)
	}
	if leaf := e.LeafAt(e.Caret); leaf.Block.Text() != "beta" || e.Caret-leaf.Start != 2 || e.Anchor != e.Caret {
		t.Fatalf("caret after move up = (%d,%d) in %q offset %d, want offset 2 in beta", e.Anchor, e.Caret, leaf.Block.Text(), e.Caret-leaf.Start)
	}

	// Boundary no-op at top does not record an undo entry or bump version.
	ver := e.Version()
	if e.MoveLines(-1) {
		t.Fatal("MoveLines(-1) at top should return false")
	}
	if e.Version() != ver {
		t.Fatalf("boundary no-op bumped version: %d -> %d", ver, e.Version())
	}

	// Move down twice, then undo back one step at a time.
	if !e.MoveLines(1) || !e.MoveLines(1) {
		t.Fatal("MoveLines(1) failed")
	}
	if got := texts(e); got != "alpha,gamma,beta,delta" {
		t.Fatalf("after two moves down = %q, want alpha,gamma,beta,delta", got)
	}
	if leaf := e.LeafAt(e.Caret); leaf.Block.Text() != "beta" || e.Caret-leaf.Start != 2 {
		t.Fatalf("caret after moves down = %q+%d, want beta+2", leaf.Block.Text(), e.Caret-leaf.Start)
	}

	e.Undo()
	if got := texts(e); got != "alpha,beta,gamma,delta" {
		t.Fatalf("after 1 undo = %q, want alpha,beta,gamma,delta", got)
	}
	e.Redo()
	if got := texts(e); got != "alpha,gamma,beta,delta" {
		t.Fatalf("after redo = %q, want alpha,gamma,beta,delta", got)
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestMoveLinesMultiBlockAndReversedSelection(t *testing.T) {
	e := pageOf("one", "two", "three", "four")
	l1, l2 := e.LeafAtIndex(1), e.LeafAtIndex(2)
	// Reversed selection from "three"+3 back to "two"+1.
	e.SetSelection(l2.Start+3, l1.Start+1)

	if !e.MoveLines(-1) {
		t.Fatal("MoveLines(-1) failed")
	}
	if got := texts(e); got != "two,three,one,four" {
		t.Fatalf("after multi-block move up = %q", got)
	}
	if e.Anchor <= e.Caret {
		t.Fatalf("expected reversed selection preserved, got anchor=%d caret=%d", e.Anchor, e.Caret)
	}
	aLeaf, cLeaf := e.LeafAt(e.Anchor), e.LeafAt(e.Caret)
	if aLeaf.Block.Text() != "three" || e.Anchor-aLeaf.Start != 3 || cLeaf.Block.Text() != "two" || e.Caret-cLeaf.Start != 1 {
		t.Fatalf("reversed endpoints mismatch: anchor=%q+%d caret=%q+%d", aLeaf.Block.Text(), e.Anchor-aLeaf.Start, cLeaf.Block.Text(), e.Caret-cLeaf.Start)
	}

	// Selection ending at column 0 of the next block ("two\n", i.e. 0..4) moves only "two".
	newL0, newL1 := e.LeafAtIndex(0), e.LeafAtIndex(1)
	e.SetSelection(newL0.Start, newL1.Start)
	if !e.MoveLines(1) {
		t.Fatal("MoveLines(1) with trailing separator failed")
	}
	if got := texts(e); got != "three,two,one,four" {
		t.Fatalf("trailing-sep move down = %q, want three,two,one,four", got)
	}
	afterTwo, afterOne := e.LeafAtIndex(1), e.LeafAtIndex(2)
	if e.Anchor != afterTwo.Start || e.Caret != afterOne.Start {
		t.Fatalf("selection after trailing-sep move = (%d,%d), want (%d,%d)", e.Anchor, e.Caret, afterTwo.Start, afterOne.Start)
	}

	// Moving "two" all the way to the bottom clamps trailing sep cleanly to end of doc.
	if !e.MoveLines(1) || !e.MoveLines(1) {
		t.Fatal("moves to bottom failed")
	}
	if got := texts(e); got != "three,one,four,two" {
		t.Fatalf("at bottom = %q", got)
	}
	lastLeaf := e.LeafAtIndex(3)
	if e.Anchor != lastLeaf.Start || e.Caret != lastLeaf.End {
		t.Fatalf("selection at bottom = (%d,%d), want (%d,%d)", e.Anchor, e.Caret, lastLeaf.Start, lastLeaf.End)
	}
	if e.MoveLines(1) {
		t.Fatal("MoveLines(1) at bottom should return false")
	}
}

func TestMoveLinesRespectsFoldedSections(t *testing.T) {
	d := New()
	h1 := &Block{ID: NewID(), Kind: "heading", Level: 2, Runs: []Run{{Text: "Section A"}}, Folded: true}
	pA := NewBlock("paragraph", "body A")
	h2 := &Block{ID: NewID(), Kind: "heading", Level: 2, Runs: []Run{{Text: "Section B"}}, Folded: true}
	pB := NewBlock("paragraph", "body B")
	tail := NewBlock("paragraph", "tail")
	d.Blocks = []*Block{h1, pA, h2, pB, tail}
	// Make tail a top-level heading? No, keep tail outside h2 by giving h2 a toggle instead, or make tail H2.
	tail.Kind, tail.Level = "heading", 2
	e := NewEngine(d)

	// Caret in folded Section A: moving down jumps over all of folded Section B without splitting either!
	l0 := e.LeafAtIndex(0)
	e.SetSelection(l0.Start+3, l0.Start+3)
	if !e.MoveLines(1) {
		t.Fatal("moving folded Section A down failed")
	}
	want := []string{"Section B", "body B", "Section A", "body A", "tail"}
	if got := blockTexts(e.Doc.Blocks); !slices.Equal(got, want) {
		t.Fatalf("folded move down = %q, want %q", got, want)
	}

	// Caret in "tail": moving up jumps over folded Section A (both heading and body A) cleanly.
	ltail, _ := e.LeafByID(tail.ID)
	e.SetSelection(ltail.Start+1, ltail.Start+1)
	if !e.MoveLines(-1) {
		t.Fatal("moving tail up past folded section failed")
	}
	want2 := []string{"Section B", "body B", "tail", "Section A", "body A"}
	if got := blockTexts(e.Doc.Blocks); !slices.Equal(got, want2) {
		t.Fatalf("move up past folded section = %q, want %q", got, want2)
	}

	// ShiftBlocks also steps cleanly over folded neighbors.
	e.ShiftBlocks([]string{tail.ID}, -1)
	want3 := []string{"tail", "Section B", "body B", "Section A", "body A"}
	if got := blockTexts(e.Doc.Blocks); !slices.Equal(got, want3) {
		t.Fatalf("ShiftBlocks up past folded section = %q, want %q", got, want3)
	}
	e.ShiftBlocks([]string{tail.ID}, 1)
	if got := blockTexts(e.Doc.Blocks); !slices.Equal(got, want2) {
		t.Fatalf("ShiftBlocks down past folded section = %q, want %q", got, want2)
	}
}

func TestMoveLinesInsideVerbatimBlocks(t *testing.T) {
	d := New()
	code := NewBlock("code", "line1\n😀中文\nline3")
	code.Language = "go"
	d.Blocks = []*Block{NewBlock("paragraph", "before"), code, NewBlock("paragraph", "after")}
	e := NewEngineOwned(d)

	// Place caret inside "😀中文" right after "😀" (UTF-16 offset 2 on line 2).
	cl := e.LeafAtIndex(1)
	line2Start := cl.Start + Len("line1\n")
	e.SetSelection(line2Start+2, line2Start+2)

	if !e.MoveLines(-1) {
		t.Fatal("move code line up failed")
	}
	if code.Text() != "😀中文\nline1\nline3" {
		t.Fatalf("code text after move up = %q", code.Text())
	}
	// Caret should now be at offset 2 of line 1 inside code block.
	if e.Anchor != cl.Start+2 || e.Caret != cl.Start+2 {
		t.Fatalf("caret after code line up = (%d,%d), want %d", e.Anchor, e.Caret, cl.Start+2)
	}
	// Boundary stop at top of multi-line code block (does NOT move code block over "before").
	if e.MoveLines(-1) {
		t.Fatal("expected boundary no-op at top of multi-line code block")
	}
	if e.Doc.Blocks[0].Text() != "before" {
		t.Fatalf("code block should not jump outside itself at top boundary: %q", texts(e))
	}

	// Select line 1 + trailing '\n' ("😀中文\n") and move down twice.
	uLine1End := cl.Start + Len("😀中文\n")
	e.SetSelection(cl.Start, uLine1End)
	if !e.MoveLines(1) {
		t.Fatal("move selected code line down failed")
	}
	if code.Text() != "line1\n😀中文\nline3" {
		t.Fatalf("code text after move down 1 = %q", code.Text())
	}
	wantStart := cl.Start + Len("line1\n")
	wantEnd := cl.Start + Len("line1\n😀中文\n")
	if e.Anchor != wantStart || e.Caret != wantEnd {
		t.Fatalf("selection after code move down 1 = (%d,%d), want (%d,%d)", e.Anchor, e.Caret, wantStart, wantEnd)
	}
	if !e.MoveLines(1) {
		t.Fatal("move selected code line down to bottom failed")
	}
	if code.Text() != "line1\nline3\n😀中文" {
		t.Fatalf("code text after move down 2 = %q", code.Text())
	}
	wantStart2 := cl.Start + Len("line1\nline3\n")
	wantEnd2 := cl.Start + Len("line1\nline3\n😀中文")
	if e.Anchor != wantStart2 || e.Caret != wantEnd2 {
		t.Fatalf("selection after code move down 2 = (%d,%d), want (%d,%d)", e.Anchor, e.Caret, wantStart2, wantEnd2)
	}

	// One Undo reverses the last move cleanly.
	e.Undo()
	code = e.Doc.Blocks[1]
	if code.Text() != "line1\n😀中文\nline3" {
		t.Fatalf("after undo = %q", code.Text())
	}

	// MoveBlocksAtSelection moves the whole code block even when multi-line.
	e.SetSelection(cl.Start, cl.Start)
	if !e.MoveBlocksAtSelection(-1) {
		t.Fatal("MoveBlocksAtSelection(-1) failed")
	}
	if e.Doc.Blocks[0].ID != code.ID || e.Doc.Blocks[1].Text() != "before" {
		t.Fatalf("whole code block did not move up: %q", texts(e))
	}

	// Folded code block moves as a whole block even via MoveLines.
	code.Folded = true
	if !e.MoveLines(1) {
		t.Fatal("folded code block should move as whole block")
	}
	if e.Doc.Blocks[0].Text() != "before" || e.Doc.Blocks[1].ID != code.ID {
		t.Fatalf("folded code block did not move down: %q", texts(e))
	}

	// Single-line math block (no '\n') moves as a whole block.
	d2 := New()
	mathBlk := NewBlock("math", "E = mc^2")
	d2.Blocks = []*Block{NewBlock("paragraph", "top"), mathBlk}
	e2 := NewEngine(d2)
	ml := e2.LeafAtIndex(1)
	e2.SetSelection(ml.Start+2, ml.Start+2)
	if !e2.MoveLines(-1) {
		t.Fatal("single-line math block move up failed")
	}
	if e2.Doc.Blocks[0].ID != mathBlk.ID {
		t.Fatalf("single-line math block did not move up: %q", texts(e2))
	}

	// Whiteboard code block moves as a whole block rather than swapping internal lines.
	d3 := New()
	wb := NewBlock("code", "lineA\nlineB")
	wb.Language = "excalidraw"
	d3.Blocks = []*Block{NewBlock("paragraph", "top"), wb}
	e3 := NewEngine(d3)
	wl := e3.LeafAtIndex(1)
	e3.SetSelection(wl.Start, wl.Start)
	if !e3.MoveLines(-1) {
		t.Fatal("whiteboard block move up failed")
	}
	if e3.Doc.Blocks[0].ID != wb.ID || wb.Text() != "lineA\nlineB" {
		t.Fatalf("whiteboard block should move intact: blocks=%q text=%q", texts(e3), wb.Text())
	}
}

func TestMoveLinesTableRowsHeaderProtectionAndMergedCells(t *testing.T) {
	d := New()
	tbl := DelimitedTable([][]string{
		{"H1", "H2"},
		{"A1", "A2"},
		{"B1", "B2"},
		{"C1", "C2"},
	})
	d.Blocks = []*Block{NewBlock("paragraph", "above"), tbl, NewBlock("paragraph", "below")}
	e := NewEngineOwned(d)

	// Caret in header row (row 0): cannot move header row up or down.
	hCell, _ := e.LeafByID(tbl.Children[0].Children[0].ID)
	e.SetSelection(hCell.Start+1, hCell.Start+1)
	if e.MoveLines(1) || e.MoveLines(-1) {
		t.Fatal("header row should not move")
	}

	// Caret in row 2 ("B2", offset 1): move up swaps row 2 with row 1.
	b2Cell, _ := e.LeafByID(tbl.Children[2].Children[1].ID)
	e.SetSelection(b2Cell.Start+1, b2Cell.Start+1)
	if !e.MoveLines(-1) {
		t.Fatal("moving body row 2 up failed")
	}
	if tbl.Children[1].Children[0].Text() != "B1" || tbl.Children[2].Children[0].Text() != "A1" {
		t.Fatalf("rows after move up: r1=%q r2=%q", tbl.Children[1].Children[0].Text(), tbl.Children[2].Children[0].Text())
	}
	// Caret stays at offset 1 inside B2.
	if leaf := e.LeafAt(e.Caret); leaf.Block.Text() != "B2" || e.Caret-leaf.Start != 1 {
		t.Fatalf("caret after row move = %q+%d, want B2+1", leaf.Block.Text(), e.Caret-leaf.Start)
	}

	// Row 1 cannot move up into header row 0.
	if e.MoveLines(-1) {
		t.Fatal("body row 1 should not displace header row 0")
	}

	// Vertically merged rows (row 1 + row 2 merged in col 0) move together as one band!
	e.MergeCells(tbl.ID, CellRange{Row0: 1, Col0: 0, Row1: 2, Col1: 0})
	// Now row 1..2 are one merged band ("B1\nA1"), row 3 is "C1".
	mCell, _ := e.LeafByID(tbl.Children[1].Children[0].ID)
	e.SetSelection(mCell.Start, mCell.Start)
	if !e.MoveLines(1) {
		t.Fatal("moving merged row band down failed")
	}
	if tbl.Children[1].Children[0].Text() != "C1" || tbl.Children[2].Children[0].RowSpan != 2 {
		t.Fatalf("merged row band did not stay intact: r1=%q r2.RowSpan=%d", tbl.Children[1].Children[0].Text(), tbl.Children[2].Children[0].RowSpan)
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatalf("table invalid after merged row move: %v", err)
	}
}

func TestMoveLinesInColumnsBlockquoteAndReadOnly(t *testing.T) {
	d := New()
	cols := Columns()
	cols.Children[0].Children = []*Block{NewBlock("paragraph", "c0a"), NewBlock("paragraph", "c0b")}
	cols.Children[1].Children = []*Block{NewBlock("paragraph", "c1a")}
	bq := &Block{ID: NewID(), Kind: "blockquote", Children: []*Block{
		NewBlock("bullet", "q1"),
		NewBlock("bullet", "q2"),
	}}
	d.Blocks = []*Block{cols, bq}
	e := NewEngineOwned(d)

	// Move c0b up within column 0.
	c0b, _ := e.LeafByID(cols.Children[0].Children[1].ID)
	e.SetSelection(c0b.Start+2, c0b.Start+2)
	if !e.MoveLines(-1) {
		t.Fatal("move inside column failed")
	}
	if got := blockTexts(cols.Children[0].Children); !slices.Equal(got, []string{"c0b", "c0a"}) {
		t.Fatalf("column 0 after move = %q", got)
	}
	// Boundary stop at top of column 0.
	if e.MoveLines(-1) {
		t.Fatal("expected boundary stop at top of column 0")
	}

	// Selection spanning column 0 into column 1 moves the whole columns block down past bq.
	c0First, _ := e.LeafByID(cols.Children[0].Children[0].ID)
	c1First, _ := e.LeafByID(cols.Children[1].Children[0].ID)
	e.SetSelection(c0First.Start, c1First.End)
	if !e.MoveLines(1) {
		t.Fatal("moving whole columns block down failed")
	}
	if e.Doc.Blocks[0].ID != bq.ID || e.Doc.Blocks[1].ID != cols.ID {
		t.Fatalf("columns block did not move down past blockquote")
	}

	// Move q2 up inside blockquote.
	q2, _ := e.LeafByID(bq.Children[1].ID)
	e.SetSelection(q2.Start+1, q2.Start+1)
	if !e.MoveLines(-1) {
		t.Fatal("move inside blockquote failed")
	}
	if got := blockTexts(bq.Children); !slices.Equal(got, []string{"q2", "q1"}) {
		t.Fatalf("blockquote after move = %q", got)
	}

	// ReadOnly refuses MoveLines cleanly.
	e.ReadOnly = true
	if e.MoveLines(1) {
		t.Fatal("ReadOnly should refuse MoveLines")
	}
	if got := blockTexts(bq.Children); !slices.Equal(got, []string{"q2", "q1"}) {
		t.Fatalf("ReadOnly mutated doc: %q", got)
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestShiftTableRowKeepsMergedRowsTogether(t *testing.T) {
	d := New()
	tbl := DelimitedTable([][]string{{"H"}, {"A"}, {"B"}, {"C"}, {"D"}})
	d.Blocks = []*Block{tbl}
	e := NewEngineOwned(d)
	e.MergeCells(tbl.ID, CellRange{Row0: 1, Row1: 2})
	selected, merged := tbl.Children[2], tbl.Children[1]
	if got := e.ShiftTableRow(tbl.ID, 2, 1); got != 3 || tbl.Children[3] != selected || tbl.Children[2] != merged {
		t.Fatalf("moving a covered row down split the merge or lost the selection: index %d", got)
	}
	if got := e.ShiftTableRow(tbl.ID, 1, 1); got != 3 || tbl.Children[1] != merged || tbl.Children[2] != selected {
		t.Fatalf("moving past the merged rows stopped at index %d", got)
	}
	if got := e.ShiftTableRow(tbl.ID, 3, -1); got != 1 || tbl.Children[2] != merged || tbl.Children[3] != selected {
		t.Fatalf("moving up past the merged rows stopped at index %d", got)
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatal(err)
	}
	e.ReadOnly = true
	before := e.Version()
	if got := e.ShiftTableRow(tbl.ID, 3, -1); got != 3 || e.Version() != before {
		t.Fatal("read-only row move changed the table or the selection")
	}
}

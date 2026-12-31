package document

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func headings(d *Document) []string {
	var out []string
	for _, b := range d.Blocks {
		out = append(out, b.Text())
	}
	return out
}

func sectionDoc() *Document {
	d := New()
	d.Blocks = nil
	add := func(kind string, level int, text string) {
		b := NewBlock(kind, text)
		b.Level = level
		d.Blocks = append(d.Blocks, b)
	}
	add("heading", 1, "Title")
	add("heading", 2, "A")
	add("paragraph", 0, "a1")
	add("heading", 3, "A.1")
	add("paragraph", 0, "a2")
	add("heading", 2, "B")
	add("paragraph", 0, "b1")
	add("heading", 2, "C")
	return d
}

// A section moves with what it heads, as one step of the history, and
// never into itself or before the page title.
func TestMoveSection(t *testing.T) {
	d := sectionDoc()
	e := NewEngine(d)
	if end := e.Doc.Section(1); end != 5 {
		t.Fatalf("section of A ends at %d", end)
	}
	b, a := e.Doc.Blocks[5].ID, e.Doc.Blocks[1].ID
	e.MoveSection(b, a)
	want := []string{"Title", "B", "b1", "A", "a1", "A.1", "a2", "C"}
	if got := headings(e.Doc); !slices.Equal(got, want) {
		t.Fatalf("moved B up: %q", got)
	}
	e.MoveSection(a, "")
	want = []string{"Title", "B", "b1", "C", "A", "a1", "A.1", "a2"}
	if got := headings(e.Doc); !slices.Equal(got, want) {
		t.Fatalf("moved A to the end: %q", got)
	}
	e.Undo()
	e.Undo()
	if got := headings(e.Doc); !slices.Equal(got, headings(d)) {
		t.Fatalf("undo: %q", got)
	}
	v := e.Version()
	e.MoveSection(a, e.Doc.Blocks[3].ID)                  // into itself
	e.MoveSection(a, e.Doc.Blocks[0].ID)                  // before the title
	e.MoveSection(e.Doc.Blocks[0].ID, e.Doc.Blocks[5].ID) // the title
	if e.Version() != v {
		t.Error("an impossible move changed the document")
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestMoveSectionAllowsFirstH2WithoutPageTitle(t *testing.T) {
	d := New()
	d.Blocks = nil
	add := func(kind string, level int, text string) {
		b := NewBlock(kind, text)
		b.Level = level
		d.Blocks = append(d.Blocks, b)
	}
	add("heading", 2, "美剧")
	add("paragraph", 0, "绝命毒师")
	add("heading", 2, "电影")
	add("paragraph", 0, "盗梦空间")

	e := NewEngine(d)
	if e.Doc.HasPageTitle() {
		t.Fatal("H2 first block should not be locked as a level-1 page title")
	}
	firstID, secondID := e.Doc.Blocks[0].ID, e.Doc.Blocks[2].ID

	// Moving second H2 section before index 0 succeeds when Blocks[0] is H2.
	e.MoveSection(secondID, firstID)
	want := []string{"电影", "盗梦空间", "美剧", "绝命毒师"}
	if got := headings(e.Doc); !slices.Equal(got, want) {
		t.Fatalf("after moving before H2 index 0: got %q, want %q", got, want)
	}
	e.Undo()
	if got := headings(e.Doc); !slices.Equal(got, headings(d)) {
		t.Fatalf("after undo: got %q, want %q", got, headings(d))
	}

	// Moving index-0 H2 section to the end also succeeds.
	e.MoveSection(firstID, "")
	if got := headings(e.Doc); !slices.Equal(got, want) {
		t.Fatalf("after moving index-0 H2 to end: got %q, want %q", got, want)
	}
}

// The page's icon and cover round-trip, as steps of the history.
func TestPageIconAndCover(t *testing.T) {
	e := NewEngine(New())
	e.SetPageIcon("🚀")
	e.SetCover("gradient:sea")
	e.SetCover("../outside.png")
	text, err := e.Doc.Encode()
	if err != nil {
		t.Fatal(err)
	}
	d, err := Decode(text)
	if err != nil || d.Icon != "🚀" || d.Cover != "gradient:sea" {
		t.Fatalf("round trip %+v %v", d, err)
	}
	e.Undo()
	if e.Doc.Cover != "" || e.Doc.Icon != "🚀" {
		t.Errorf("undo cover: %+v", e.Doc)
	}
	e.SetCover("assets/cover.png")
	if e.Doc.Cover != "assets/cover.png" {
		t.Error("picture cover")
	}
	// The part of the picture shown is kept, bounded, undone in one step,
	// and starts from the middle again for another cover.
	e.SetCoverY(-0.4)
	e.SetCoverY(3)
	if e.Doc.CoverY != 1 {
		t.Fatalf("cover y %v, want bounded to 1", e.Doc.CoverY)
	}
	text, _ = e.Doc.Encode()
	if d, err := Decode(text); err != nil || d.CoverY != 1 {
		t.Fatalf("cover y round trip %+v %v", d, err)
	}
	e.Undo()
	if e.Doc.CoverY != -0.4 {
		t.Errorf("undo cover y: %v", e.Doc.CoverY)
	}
	e.SetCover("assets/other.png")
	if e.Doc.CoverY != 0 {
		t.Errorf("a new cover kept y %v", e.Doc.CoverY)
	}
	bad := strings.Replace(text, `"coverY": 1`, `"coverY": 2`, 1)
	if _, err := Decode(bad); err == nil {
		t.Error("a cover y out of range decoded")
	}
}

// Replacing the document and mapping its text are single steps.
func TestReplaceDocumentAndMapText(t *testing.T) {
	e := NewEngine(sectionDoc())
	other := New()
	other.Blocks[0].Runs = []Run{{Text: "see [[Old]]"}}
	other.Icon = "📚"
	e.ReplaceDocument(other)
	if got := headings(e.Doc); !slices.Equal(got, []string{"see [[Old]]"}) || e.Doc.Icon != "📚" {
		t.Fatalf("replaced: %q", got)
	}
	if e.MapText(func(s string) string { return s }) {
		t.Error("unchanged text reported a change")
	}
	if !e.MapText(func(s string) string { return "see [[New]]" }) || e.Doc.Blocks[0].Text() != "see [[New]]" {
		t.Error("map text")
	}
	e.Undo()
	e.Undo()
	if e.Doc.Blocks[1].Text() != "A" {
		t.Errorf("undo: %q", headings(e.Doc))
	}
}

func TestReplaceDocumentPreservesImportSource(t *testing.T) {
	orig := New()
	orig.Blocks[0].Runs = []Run{{Text: "item"}}
	orig.ImportSource = "* item\n"
	e := NewEngine(orig)
	v0 := e.Version()

	updated := orig.Clone()
	updated.ImportSource = "- item\n"
	e.ReplaceDocument(updated)
	if e.Version() == v0 {
		t.Fatal("ReplaceDocument did not record an edit when only ImportSource changed")
	}
	if e.Doc.ImportSource != "- item\n" {
		t.Fatalf("ImportSource = %q, want %q", e.Doc.ImportSource, "- item\n")
	}
	e.Undo()
	if e.Doc.ImportSource != "* item\n" {
		t.Fatalf("after Undo ImportSource = %q, want %q", e.Doc.ImportSource, "* item\n")
	}
	e.Redo()
	if e.Doc.ImportSource != "- item\n" {
		t.Fatalf("after Redo ImportSource = %q, want %q", e.Doc.ImportSource, "- item\n")
	}
}

func TestSetFrontmatterUndoRedo(t *testing.T) {
	e := NewEngine(New())
	v0 := e.Version()
	e.SetFrontmatter("status: todo\npriority: high\r\n")
	if e.Doc.Frontmatter != "status: todo\npriority: high" {
		t.Fatalf("Frontmatter = %q", e.Doc.Frontmatter)
	}
	if e.Version() == v0 {
		t.Fatal("SetFrontmatter did not advance version")
	}
	v1 := e.Version()
	// Setting identical content should be a no-op.
	e.SetFrontmatter("status: todo\npriority: high")
	if e.Version() != v1 {
		t.Fatal("unchanged SetFrontmatter advanced version")
	}
	e.Undo()
	if e.Doc.Frontmatter != "" {
		t.Fatalf("after Undo Frontmatter = %q, want empty", e.Doc.Frontmatter)
	}
	e.Redo()
	if e.Doc.Frontmatter != "status: todo\npriority: high" {
		t.Fatalf("after Redo Frontmatter = %q", e.Doc.Frontmatter)
	}
}

// Comments and the style of the text stay with it when a link takes the place
// of a part, and a formula, code or another link has none.
func TestLinkProse(t *testing.T) {
	b := &Block{ID: "b", Kind: "paragraph", Runs: []Run{
		{Text: "见 [[甲]]，"},
		{Text: "又见[[甲]]😀[[甲]]。", Style: Style{Bold: true}},
		{Text: "[[甲]]", Style: Style{Code: true}},
		{Text: "[[甲]]", Style: Style{Link: "x.md"}},
	}}
	for _, at := range []int{1, 4, 8, 12, 19} {
		b.Comments = append(b.Comments, InlineComment{Text: strconv.Itoa(at), Offset: at})
	}
	e := NewEngine(&Document{Blocks: []*Block{b, {ID: "c", Kind: "code", Runs: []Run{{Text: "[[甲]]"}}}}})
	find := func(text string) (links []ProseLink) {
		for from := 0; ; {
			i := strings.Index(text[from:], "[[甲]]")
			if i < 0 {
				return links
			}
			links = append(links, ProseLink{from + i, from + i + len("[[甲]]"), "甲 #2", "2.md"})
			from += i + len("[[甲]]")
		}
	}
	if !e.LinkProse(find) {
		t.Fatal("nothing changed")
	}
	bold, linked := Style{Bold: true}, Style{Bold: true, Link: "2.md"}
	want := []Run{
		{Text: "见 "}, {Text: "甲 #2", Style: Style{Link: "2.md"}}, {Text: "，"},
		{Text: "又见", Style: bold}, {Text: "甲 #2", Style: linked}, {Text: "😀", Style: bold}, {Text: "甲 #2", Style: linked}, {Text: "。", Style: bold},
		{Text: "[[甲]]", Style: Style{Code: true}},
		{Text: "[[甲]]", Style: Style{Link: "x.md"}},
	}
	if got := e.Doc.Blocks[0].Runs; !reflect.DeepEqual(got, want) {
		t.Errorf("the runs are %+v", got)
	}
	if got := e.Doc.Blocks[1].Text(); got != "[[甲]]" {
		t.Errorf("the code is %q", got)
	}
	// 见 甲 #2，又见甲 #2😀甲 #2。
	for i, at := range []int{1, 2, 7, 9, 15} {
		if got := e.Doc.Blocks[0].Comments[i].Offset; got != at {
			t.Errorf("comment %d is at %d, want %d", i, got, at)
		}
	}
	if e.LinkProse(func(string) []ProseLink { return nil }) {
		t.Error("a step without a change")
	}
	e.Undo()
	if got := e.Doc.Blocks[0].Text(); got != "见 [[甲]]，又见[[甲]]😀[[甲]]。[[甲]][[甲]]" {
		t.Errorf("undone it is %q", got)
	}
}

// Another program wrote the file of a document: the engine that has it goes on
// with that text, in which there is nothing to undo.
func TestLoad(t *testing.T) {
	e := NewEngine(sectionDoc())
	e.Replace(0, 0, "Old ")
	e.Replace(0, 0, "Very ")
	e.Undo() // there is something to redo, too
	e.ReadOnly = true
	stale := func() { t.Error("the text before is still watched") }
	e.OnBeforeChange, e.OnBeforeLeafChange = stale, func(string, []Run) { stale() }
	var events []TxEvent
	e.SubscribeTx(func(ev TxEvent) { events = append(events, ev) })
	before, version, revision := e.Doc, e.Version(), e.Revision()

	next := New()
	next.Blocks = nil
	fold := NewBlock("toggle", "Notes")
	fold.Folded = true
	next.Blocks = append(next.Blocks, NewBlock("paragraph", "New text"), fold)
	e.Load(next)
	if e.Doc != next || e.Anchor != 0 || e.Caret != 0 || e.CanUndo() || e.CanRedo() {
		t.Fatalf("%q with the caret at %d:%d, undo %v, redo %v", headings(e.Doc), e.Anchor, e.Caret, e.CanUndo(), e.CanRedo())
	}
	if e.Version() == version || e.Revision() == revision {
		t.Error("nothing tells that the text is another one")
	}
	if len(events) != 1 {
		t.Fatalf("%d events", len(events))
	}
	ev := events[0]
	if ev.Kind != TxReplaceDocument || ev.BeforeDoc != before || !SameDocument(ev.AfterDoc, next) || ev.AfterDoc == next ||
		ev.BeforeVersion != version || ev.AfterVersion != e.Version() || ev.BeforeRevision != revision || ev.AfterRevision != e.Revision() {
		t.Errorf("the event is %+v", ev)
	}

	// What is written next is a step of its own, and all there is.
	e.ReadOnly = false
	e.ToggleFold(fold.ID)
	e.Replace(8, 8, "!")
	if got := headings(e.Doc); !slices.Equal(got, []string{"New text!", "Notes"}) || e.IsFolded(e.Doc.Blocks[1]) {
		t.Fatalf("after an edit it is %q", got)
	}
	e.Undo()
	if got := headings(e.Doc); !slices.Equal(got, []string{"New text", "Notes"}) || e.CanUndo() {
		t.Fatalf("after undo it is %q, with more to undo: %v", got, e.CanUndo())
	}
	again := next.Clone()
	e.Load(again)
	if !e.IsFolded(e.Doc.Blocks[1]) {
		t.Error("what was unfolded in the other text is unfolded in this one")
	}

	// There is always a paragraph to write in.
	e.Load(&Document{})
	if len(e.Doc.Blocks) != 1 || e.Doc.Blocks[0].Kind != "paragraph" {
		t.Fatalf("an empty text has %d blocks", len(e.Doc.Blocks))
	}
	e.Replace(0, 0, "a")
	if got := e.Doc.PlainText(); got != "a" {
		t.Fatalf("typing into an empty text gives %q", got)
	}
}

package editor

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/pdf"
	"github.com/Ciao1019/ArcMD/internal/pdfdoc"
	"github.com/egoist/mygo/ui"
)

func TestCenteredHeadingNumberPaintAndHitTesting(t *testing.T) {
	e := New("# Title\n\n## Chapter\n\n### Centered heading with words that wrap to the next line")
	e.SetHeadingNumbering(true)
	b := e.Doc.Blocks[2]
	b.Align = "center"
	tt := ui.NewTester(func() {
		c := ui.Current()
		View(e, Options{Width: c.Size().Get().Width, Theme: c.Theme()})
	}, 460, 440)
	tt.Frame()
	r := *e.indexedRow(e.rowIDs[b.ID])
	lines := r.layout.Lines()
	if len(lines) < 2 || lines[0].Rect.X <= 0 {
		t.Fatalf("expected centered, wrapped text: %+v", lines)
	}
	font := headingNumberFont(r.size)
	marker := e.markerLayouts[markerLayoutKey{"1.1", font}]
	if marker == nil {
		t.Fatal("painting did not retain the section number")
	}
	x, baseline := headingNumberPosition(r, "1.1")
	w, _ := marker.Size()
	first := lines[0]
	if x+w >= r.x+first.Rect.X || baseline != r.y+first.Baseline {
		t.Fatalf("marker at (%v, %v) width %v, first line %+v", x, baseline, w, first)
	}
	if at, ok := e.IndexForPoint(ui.Point{X: x + w/2, Y: baseline - 1}); !ok || at != r.leaf.Start {
		t.Fatalf("clicking the number gave offset %d, want start of heading %d", at, r.leaf.Start)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		e.markerLayout("1.1", font).FirstLinePosition()
		headingNumberPosition(r, "1.1")
	}); allocs != 0 {
		t.Fatalf("repainting unchanged marker geometry allocated %v times", allocs)
	}
}

func TestWrappedHeadingNumberInVectorPDF(t *testing.T) {
	const width, height, margin = 420, 480, 104
	title := strings.TrimSpace(strings.Repeat("Wrapped heading ", 60))
	e := New("# Title\n\n## Chapter\n\n### " + title)
	e.SetHeadingNumbering(true)
	opts := Options{Width: width, Theme: ui.LightTheme()}
	tops := e.Paginate(opts, height-2*margin)
	if len(tops) < 2 {
		t.Fatal("heading should wrap across pages")
	}
	var buf bytes.Buffer
	w := pdf.NewWriter(&buf, "Numbered sections")
	w.SetOutlines(e.ExportOutlines(tops, height, margin, height))
	for i, top := range tops {
		bottom := top + height - 2*margin
		if i+1 < len(tops) {
			bottom = tops[i+1]
		}
		page := w.NewVectorPage(width, height)
		e.ExportVectorPage(page, opts, top, bottom, i, len(tops), tops, width, height, margin)
		if err := w.FinishVectorPage(page); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	doc, err := pdfdoc.OpenBytes(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	roots := doc.Outlines()
	if len(roots) != 1 || roots[0].Title != "Title" || len(roots[0].Children) != 1 {
		t.Fatalf("unexpected bookmarks: %+v", roots)
	}
	chapter := roots[0].Children[0]
	if chapter.Title != "1 Chapter" || len(chapter.Children) != 1 || chapter.Children[0].Title != "1.1 "+title {
		t.Fatalf("unexpected chapter bookmarks: %+v", chapter)
	}
	for i := range tops {
		count := strings.Count(doc.PageText(i), "1.1")
		if (i == chapter.Children[0].Page && count != 1) || (i != chapter.Children[0].Page && count != 0) {
			t.Fatalf("first line belongs to page %d, found %d section numbers on page %d", chapter.Children[0].Page, count, i)
		}
	}
}

func TestHeadingNumbersFollowSections(t *testing.T) {
	const body = "# Title\n\n## Intro\n\n## Method\n\n### Materials\n\n### Tests\n\n##### Samples\n"
	e := New("---\narcmd-heading-numbering: true\n---\n\n" + body)
	tt := ui.NewTester(func() {
		c := ui.Current()
		View(e, Options{Width: c.Size().Get().Width, Theme: c.Theme(), Outline: true, SetOutline: func(bool) {}})
	}, 1400, 720)
	tt.Frame()

	assertHeading := func(index int, label string, numbered bool) {
		t.Helper()
		if !tt.HasText(label) {
			t.Fatalf("outline missing %q: %v", label, tt.Texts())
		}
		b := e.Doc.Blocks[index]
		r := e.indexedRow(e.rowIDs[b.ID])
		if got := r.x > r.rect.X; got != numbered {
			t.Fatalf("body heading %q: reserved number space = %v, want %v", b.VisibleText(), got, numbered)
		}
	}
	assertHeading(0, "Title", false)
	assertHeading(3, "2.1 Materials", true)
	assertHeading(4, "2.2 Tests", true)
	assertHeading(5, "2.2.1 Samples", true)
	if got := ExportMarkdown(e.Doc); got != "---\narcmd-heading-numbering: true\n---\n\n"+body {
		t.Fatalf("numbering rewrote heading source: %q", got)
	}

	e.Engine.MoveSection(e.Doc.Blocks[2].ID, e.Doc.Blocks[1].ID)
	e.sync()
	e.invalidate()
	tt.Frame()
	assertHeading(2, "1.1 Materials", true)
	assertHeading(4, "1.2.1 Samples", true)

	leaf, _ := e.Engine.LeafByID(e.Doc.Blocks[2].ID)
	e.ReplaceText(&ui.TextInputRange{Start: leaf.Start, End: leaf.End}, "")
	tt.Frame()
	empty := e.indexedRow(e.rowIDs[leaf.Block.ID])
	if empty.x != empty.rect.X {
		t.Fatal("empty heading still reserves number space")
	}
	assertHeading(3, "1.1 Tests", true)
}

package editor

import (
	"image"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func regionInkCount(img *image.RGBA, r ui.Rect) int {
	b := img.Bounds()
	x0 := max(b.Min.X, int(r.X))
	y0 := max(b.Min.Y, int(r.Y))
	x1 := min(b.Max.X, int(r.X+r.W))
	y1 := min(b.Max.Y, int(r.Y+r.H))
	n := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := img.RGBAAt(x, y)
			if c.R < 248 || c.G < 248 || c.B < 248 {
				n++
			}
		}
	}
	return n
}

func regionDiffCount(a, b *image.RGBA, r ui.Rect) int {
	ba := a.Bounds()
	x0 := max(ba.Min.X, int(r.X))
	y0 := max(ba.Min.Y, int(r.Y))
	x1 := min(ba.Max.X, int(r.X+r.W))
	y1 := min(ba.Max.Y, int(r.Y+r.H))
	n := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			ca := a.RGBAAt(x, y)
			cb := b.RGBAAt(x, y)
			if ca != cb {
				n++
			}
		}
	}
	return n
}

func TestHeadingFoldTriangleAlwaysVisible(t *testing.T) {
	md := "# 页面标题\n\n## 章节一\n\n正文段落内容。\n\n### 末尾空标题\n"
	for _, readOnly := range []bool{false, true} {
		name := "edit"
		if readOnly {
			name = "readonly"
		}
		t.Run(name, func(t *testing.T) {
			ed := FromOwnedDocument(ImportMarkdown(md))
			ed.SetReadOnly(readOnly)
			th := *ui.LightTheme()
			th.Background = style.RGB(255, 255, 255)

			tt := ui.NewTester(func() {
				ui.Themed(&th).Style(style.Width(800), style.Height(600), style.Background(style.RGB(255, 255, 255))).Children(func() {
					View(ed, Options{
						Width: 800,
						Theme: &th,
					})
				})
			}, 800, 600)
			tt.Frame()

			var h1Btn, h2Btn, h3Btn *foldButton
			for i := range ed.foldButtons {
				fb := &ed.foldButtons[i]
				switch fb.headingLevel {
				case 1:
					h1Btn = fb
				case 2:
					h2Btn = fb
				case 3:
					h3Btn = fb
				}
			}
			if h1Btn == nil || h2Btn == nil || h3Btn == nil {
				t.Fatalf("expected H1, H2, H3 heading fold slots, got %+v", ed.foldButtons)
			}
			for _, fb := range []*foldButton{h1Btn, h2Btn, h3Btn} {
				if !fb.foldable || !fb.always {
					t.Fatalf("expected H%d fold slot to be foldable and always shown: %+v", fb.headingLevel, fb)
				}
				if fb.rect.W != marginBtnSize || fb.rect.H != marginBtnSize {
					t.Fatalf("H%d fold slot = %.0fx%.0f, want %vx%v", fb.headingLevel, fb.rect.W, fb.rect.H, marginBtnSize, marginBtnSize)
				}
			}

			// At rest, before any hover, every heading's fold triangle is painted.
			idle := tt.Image()
			for _, fb := range []*foldButton{h1Btn, h2Btn, h3Btn} {
				if ink := regionInkCount(idle, fb.rect); ink == 0 {
					t.Fatalf("expected resting fold triangle for H%d in %+v", fb.headingLevel, fb.rect)
				}
			}

			// Hovering the H2 tile deepens its background and shows the pointer.
			h2Center := ui.Point{X: h2Btn.rect.X + h2Btn.rect.W/2, Y: h2Btn.rect.Y + h2Btn.rect.H/2}
			tt.MoveTo(h2Center)
			tt.Frame()
			hot := tt.Image()
			if tt.Cursor() != style.CursorPointer {
				t.Fatalf("expected CursorPointer over the fold triangle, got %v", tt.Cursor())
			}
			if diff := regionDiffCount(idle, hot, h2Btn.rect); diff == 0 {
				t.Fatalf("expected the fold tile to change under the pointer")
			}

			// Clicking the triangle folds H2's section; moving away keeps the
			// triangle visible while folded.
			tt.Press(h2Center, 0)
			tt.Release(h2Center)
			tt.Frame()
			if !ed.IsFolded(ed.Doc.Blocks[1]) {
				t.Fatalf("expected clicking the fold triangle to fold heading")
			}
			tt.MoveTo(ui.Point{X: 10, Y: 550})
			tt.Frame()
			foldedRest := tt.Image()
			if ink := regionInkCount(foldedRest, h2Btn.rect); ink == 0 {
				t.Fatalf("expected folded heading to keep its fold triangle at rest")
			}

			// Clicking again, still without hovering first, unfolds it.
			tt.Press(h2Center, 0)
			tt.Release(h2Center)
			tt.Frame()
			if ed.IsFolded(ed.Doc.Blocks[1]) {
				t.Fatalf("expected clicking the folded heading triangle to unfold it")
			}
		})
	}
}

func TestUnifiedMarginButtonsAndFoldedHeadingEllipsis(t *testing.T) {
	md := "# 页面标题\n\n## Git 配置与用户设置\n\n详细说明段落。\n"
	ed := FromOwnedDocument(ImportMarkdown(md))
	th := *ui.LightTheme()
	th.Background = style.RGB(255, 255, 255)
	marks := map[string]string{}

	tt := ui.NewTester(func() {
		ui.Themed(&th).Style(style.Width(960), style.Height(600), style.Background(style.RGB(255, 255, 255))).Children(func() {
			View(ed, Options{
				Width:          960,
				Theme:          &th,
				Bookmarks:      marks,
				ToggleBookmark: func(string) {},
				LabelBookmark:  func(string, string) {},
			})
		})
	}, 960, 600)
	tt.Frame()

	h2Block := ed.Doc.Blocks[1]
	var h2Handle blockHandle
	var h2Fold foldButton
	for _, h := range ed.handles {
		if h.id == h2Block.ID {
			h2Handle = h
		}
	}
	for _, f := range ed.foldButtons {
		if f.id == h2Block.ID {
			h2Fold = f
		}
	}

	// 1. Unified 22x22 cube dimensions and aligned Y across +, grip, H+n/fold, and right bookmark mark.
	plusRect := h2Handle.plus()
	if h2Handle.rect.W != marginBtnSize || h2Handle.rect.H != marginBtnSize ||
		plusRect.W != marginBtnSize || plusRect.H != marginBtnSize ||
		h2Fold.rect.W != marginBtnSize || h2Fold.rect.H != marginBtnSize ||
		h2Fold.rect.Y != h2Handle.rect.Y {
		t.Fatalf("margin button geometry not unified: plus=%+v grip=%+v fold=%+v", plusRect, h2Handle.rect, h2Fold.rect)
	}

	// Hover H2 text to reveal +, grip, H2 badge and right bookmark button.
	tt.MoveTo(ui.Point{X: ed.padding + 30, Y: h2Handle.rect.Y + h2Handle.rect.H/2})
	tt.Frame()
	rowHoverImg := tt.Image()
	bmRect, ok := tt.Find("添加书签")
	if !ok {
		t.Fatal("expected right bookmark hover button")
	}
	if bmRect.W != marginBtnSize || bmRect.H != marginBtnSize {
		t.Fatalf("bookmark button size = %.0fx%.0f, want %.0fx%.0f", bmRect.W, bmRect.H, marginBtnSize, marginBtnSize)
	}

	// 2. Hovering + and grip paints a hover cube background and sets CursorPointer.
	tt.MoveTo(ui.Point{X: plusRect.X + plusRect.W/2, Y: plusRect.Y + plusRect.H/2})
	tt.Frame()
	if tt.Cursor() != style.CursorPointer {
		t.Fatalf("expected CursorPointer on + button, got %v", tt.Cursor())
	}
	if diff := regionDiffCount(rowHoverImg, tt.Image(), plusRect); diff == 0 {
		t.Fatalf("expected hover cube background on + button")
	}

	tt.MoveTo(ui.Point{X: h2Handle.rect.X + h2Handle.rect.W/2, Y: h2Handle.rect.Y + h2Handle.rect.H/2})
	tt.Frame()
	if tt.Cursor() != style.CursorPointer {
		t.Fatalf("expected CursorPointer on grip button, got %v", tt.Cursor())
	}
	if diff := regionDiffCount(rowHoverImg, tt.Image(), h2Handle.rect); diff == 0 {
		t.Fatalf("expected hover cube background on grip button")
	}

	// 3. Fold H2: trailing ellipsis pill renders at end of heading line and clicking it unfolds H2.
	h2FoldCenter := ui.Point{X: h2Fold.rect.X + h2Fold.rect.W/2, Y: h2Fold.rect.Y + h2Fold.rect.H/2}
	tt.MoveTo(h2FoldCenter)
	tt.Frame()
	tt.Press(h2FoldCenter, 0)
	tt.Release(h2FoldCenter)
	tt.Frame()
	if !ed.IsFolded(h2Block) {
		t.Fatal("expected H2 folded after clicking fold icon")
	}

	ri, ok := ed.rowIDs[h2Block.ID]
	if !ok {
		t.Fatal("missing H2 row")
	}
	er, ok := ed.foldedHeadingEllipsisRect(*ed.indexedRow(ri))
	if !ok {
		t.Fatal("expected trailing ellipsis rect on folded heading")
	}
	// Move pointer away so both H2 badge and trailing ... are at rest (no background boxes).
	tt.MoveTo(ui.Point{X: 10, Y: 550})
	tt.Frame()
	restImg := tt.Image()
	if ink := regionInkCount(restImg, er); ink == 0 {
		t.Fatalf("expected folded heading trailing ellipsis painted in %+v", er)
	}
	// The fold triangle stays visible on its own tile, while the trailing dots
	// stay borderless at rest.
	if ink := regionInkCount(restImg, h2Fold.rect); ink == 0 {
		t.Fatalf("expected folded H2 fold triangle painted at rest in %+v", h2Fold.rect)
	}
	erCorner := restImg.RGBAAt(int(er.X)+1, int(er.Y)+1)
	if erCorner.R != 255 || erCorner.G != 255 || erCorner.B != 255 {
		t.Fatalf("expected folded trailing ellipsis to have no resting background box, corner=%+v", erCorner)
	}

	ellipsisCenter := ui.Point{X: er.X + er.W/2, Y: er.Y + er.H/2}
	tt.MoveTo(ellipsisCenter)
	tt.Frame()
	if tt.Cursor() != style.CursorPointer {
		t.Fatalf("expected CursorPointer when hovering folded heading ellipsis, got %v", tt.Cursor())
	}
	if diff := regionDiffCount(restImg, tt.Image(), er); diff == 0 {
		t.Fatalf("expected hover cube background on folded trailing ellipsis")
	}
	tt.Press(ellipsisCenter, 0)
	tt.Release(ellipsisCenter)
	tt.Frame()
	if ed.IsFolded(h2Block) {
		t.Fatal("expected clicking folded heading trailing ellipsis to unfold heading")
	}
}

func TestWrappedFoldedHeadingEllipsisStaysOnLastLine(t *testing.T) {
	longHeading := "## Git 暂存与清理 88888888888888888888888888888888888888888888888888888888888888888888\n\n折叠正文。\n"
	ed := FromOwnedDocument(ImportMarkdown(longHeading))
	ed.Engine.ToggleFold(ed.Doc.Blocks[0].ID)
	th := *ui.LightTheme()
	th.Background = style.RGB(255, 255, 255)

	tt := ui.NewTester(func() {
		ui.Themed(&th).Style(style.Width(760), style.Height(500), style.Background(style.RGB(255, 255, 255))).Children(func() {
			View(ed, Options{Width: 760, Theme: &th})
		})
	}, 760, 500)
	tt.Frame()

	ri, ok := ed.rowIDs[ed.Doc.Blocks[0].ID]
	if !ok {
		t.Fatal("missing wrapped heading row")
	}
	r := *ed.indexedRow(ri)
	lines := r.layout.Lines()
	if len(lines) < 2 {
		t.Fatalf("expected heading to wrap onto >=2 lines, got %d", len(lines))
	}
	er, ok := ed.foldedHeadingEllipsisRect(r)
	if !ok {
		t.Fatal("missing ellipsis rect for folded wrapped heading")
	}
	last := lines[len(lines)-1]
	lineTop := r.y + last.Rect.Y
	lineBottom := lineTop + last.Rect.H
	erCenterY := er.Y + er.H/2
	if erCenterY < lineTop || erCenterY > lineBottom {
		t.Fatalf("wrapped heading ellipsis centerY=%.1f fell outside last line [%.1f, %.1f] (rowY=%.1f last=%+v)",
			erCenterY, lineTop, lineBottom, r.y, last)
	}
}

// TestFoldedHeadingEllipsisStaysInsideCard covers headings whose last line runs
// to the card's right edge, and headings that end in bold, a link or inline
// code: the dots must always stay painted inside the card.
func TestFoldedHeadingEllipsisStaysInsideCard(t *testing.T) {
	sources := []string{
		"## " + strings.Repeat("很长的标题内容", 16),
		"## 结尾是**加粗文字**",
		"## 结尾是[一个链接](https://example.com)",
		"## 结尾是`行内代码`",
	}
	for _, src := range sources {
		ed := FromOwnedDocument(ImportMarkdown(src + "\n\n折叠正文。\n"))
		ed.Engine.ToggleFold(ed.Doc.Blocks[0].ID)
		th := *ui.LightTheme()
		th.Background = style.RGB(255, 255, 255)

		tt := ui.NewTester(func() {
			ui.Themed(&th).Style(style.Width(760), style.Height(500), style.Background(style.RGB(255, 255, 255))).Children(func() {
				View(ed, Options{Width: 760, Theme: &th})
			})
		}, 760, 500)
		tt.Frame()

		if !ed.IsFolded(ed.Doc.Blocks[0]) {
			t.Fatalf("%q: heading did not fold", src)
		}
		ri, ok := ed.rowIDs[ed.Doc.Blocks[0].ID]
		if !ok {
			t.Fatalf("%q: missing heading row", src)
		}
		r := *ed.indexedRow(ri)
		er, ok := ed.foldedHeadingEllipsisRect(r)
		if !ok {
			t.Fatalf("%q: missing folded heading ellipsis", src)
		}
		cardLeft, cardRight := r.rect.X, r.rect.X+r.rect.W
		if er.X < cardLeft || er.X+er.W > cardRight {
			t.Fatalf("%q: ellipsis %+v escaped the card [%.1f, %.1f]", src, er, cardLeft, cardRight)
		}
		// At rest, away from the dots, they still paint on their own.
		tt.MoveTo(ui.Point{X: 4, Y: 480})
		tt.Frame()
		if ink := regionInkCount(tt.Image(), er); ink == 0 {
			t.Fatalf("%q: folded heading ellipsis not painted at %+v", src, er)
		}
	}
}

// TestEmptyFoldedHeadingEllipsisTogglesSection keeps a folded heading that has
// no text at all usable: the dots sit where its text would start, and clicking
// them unfolds the section.
func TestEmptyFoldedHeadingEllipsisTogglesSection(t *testing.T) {
	doc := document.New()
	doc.Blocks = []*document.Block{document.NewBlock("heading", ""), document.NewBlock("paragraph", "折叠正文。")}
	doc.Blocks[0].Level = 2
	ed := FromDocument(doc)
	// FromDocument clones the document, so the edited heading is the editor's.
	ed.Engine.ToggleFold(ed.Doc.Blocks[0].ID)
	th := *ui.LightTheme()
	th.Background = style.RGB(255, 255, 255)

	tt := ui.NewTester(func() {
		ui.Themed(&th).Style(style.Width(640), style.Height(300), style.Background(style.RGB(255, 255, 255))).Children(func() {
			View(ed, Options{Width: 640, Theme: &th})
		})
	}, 640, 300)
	tt.Frame()

	if !ed.IsFolded(ed.Doc.Blocks[0]) {
		t.Fatal("empty heading did not fold")
	}
	ri, ok := ed.rowIDs[ed.Doc.Blocks[0].ID]
	if !ok {
		t.Fatal("missing empty heading row")
	}
	r := *ed.indexedRow(ri)
	er, ok := ed.foldedHeadingEllipsisRect(r)
	if !ok {
		t.Fatal("missing ellipsis on a folded empty heading")
	}
	if er.X < r.rect.X || er.X+er.W > r.rect.X+r.rect.W {
		t.Fatalf("empty heading ellipsis %+v escaped the card %+v", er, r.rect)
	}
	if ink := regionInkCount(tt.Image(), er); ink == 0 {
		t.Fatalf("empty heading ellipsis not painted at %+v", er)
	}
	center := ui.Point{X: er.X + er.W/2, Y: er.Y + er.H/2}
	tt.Press(center, 0)
	tt.Release(center)
	tt.Frame()
	if ed.IsFolded(ed.Doc.Blocks[0]) {
		t.Fatal("clicking the empty heading ellipsis did not unfold the section")
	}
}

package editor

import (
	"image"
	"io"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/pdf"
	"github.com/Ciao1019/ArcMD/internal/uitest"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestPageStyleTokensComparisonAndTypography(t *testing.T) {
	theme := ui.LightTheme()
	base := pageOf(Page{}, theme)
	clone := clonePage(base)
	if !samePage(base, clone) {
		t.Fatal("cloned base Page did not compare equal")
	}

	checks := []func(*Page){
		func(p *Page) { p.BoldWeight = 700 },
		func(p *Page) { p.HeadingWeight = 700 },
		func(p *Page) { p.TableAlign = "center" },
		func(p *Page) { p.TableHeaderAlign = "right" },
		func(p *Page) { p.TableHeaderWeight = 700 },
		func(p *Page) { p.HeadingText = s.RGB(20, 40, 120) },
		func(p *Page) { p.BoldText = s.RGB(180, 30, 40) },
		func(p *Page) { p.TableHeaderText = s.RGB(10, 90, 60) },
		func(p *Page) { p.TableStripe = s.RGB(240, 244, 250) },
		func(p *Page) { p.HighlightDefault = s.RGB(255, 224, 102) },
		func(p *Page) { p.InlineTexFill = s.RGB(230, 243, 255) },
		func(p *Page) { p.TexBlockFill = s.RGB(240, 248, 255) },
	}
	for i, mutate := range checks {
		p := clonePage(base)
		mutate(&p)
		if samePage(base, p) {
			t.Fatalf("mutation %d was ignored by samePage", i)
		}
		if !samePage(p, clonePage(p)) {
			t.Fatalf("mutation %d lost by clonePage", i)
		}
	}

	// Verify HeadingWeight, BoldWeight, HeadingText, BoldText, and explicit TextColor precedence.
	headingColor := s.RGB(18, 52, 86)
	boldColor := s.RGB(190, 40, 20)
	explicitRed := s.RGB(216, 57, 49)

	doc := ImportMarkdown("## 章节标题\n\n普通 **加粗** 与 <span data-color=\"red\">**红色加粗**</span>")
	ed := FromDocument(doc)
	pg := Page{
		HeadingWeight: 750,
		BoldWeight:    800,
		HeadingText:   headingColor,
		BoldText:      boldColor,
		TextColors:    map[string]s.Color{"red": explicitRed},
	}
	ed.layout(Options{Width: 900, Theme: theme, Page: pg})

	// Check heading block metrics & span colors.
	hBlock := ed.Doc.Blocks[0]
	hm := ed.blockMetrics(hBlock, 740, false)
	if hm.font.Weight != 750 {
		t.Fatalf("heading font.Weight = %d, want 750", hm.font.Weight)
	}
	hSpans := ed.blockSpans(hBlock, hm.font, false, theme)
	if len(hSpans) == 0 || s.Resolve(hSpans[0].Style).TextColor() != headingColor {
		t.Fatalf("heading span color = %+v, want %+v", hSpans, headingColor)
	}

	// Check bold run weight/color and explicit run color override.
	pBlock := ed.Doc.Blocks[1]
	pm := ed.blockMetrics(pBlock, 740, false)
	pSpans := ed.blockSpans(pBlock, pm.font, false, theme)
	var sawBoldCustom, sawExplicitRed bool
	for _, sp := range pSpans {
		switch strings.TrimSpace(sp.Text) {
		case "加粗":
			if int(s.Resolve(sp.Style).FontWeight()) != 800 || s.Resolve(sp.Style).TextColor() != boldColor {
				t.Fatalf("bold span = (weight=%d, color=%+v), want (800, %+v)", int(s.Resolve(sp.Style).FontWeight()), s.Resolve(sp.Style).TextColor(), boldColor)
			}
			sawBoldCustom = true
		case "红色加粗":
			if int(s.Resolve(sp.Style).FontWeight()) != 800 || s.Resolve(sp.Style).TextColor() != explicitRed {
				t.Fatalf("explicit colored bold span = (weight=%d, color=%+v), want (800, %+v)", int(s.Resolve(sp.Style).FontWeight()), s.Resolve(sp.Style).TextColor(), explicitRed)
			}
			sawExplicitRed = true
		}
	}
	if !sawBoldCustom || !sawExplicitRed {
		t.Fatalf("missing expected spans in %+v", pSpans)
	}
}

func TestTableAlignHeaderStyleStripeAndHighlightDefault(t *testing.T) {
	theme := ui.LightTheme()
	doc := document.New()
	tbl := document.Table(4, 2)
	tbl.Children[0].Children[0].Runs = []document.Run{{Text: "H"}}
	tbl.Children[0].Children[1].Runs = []document.Run{{Text: "ExplicitLeft"}}
	tbl.Children[0].Children[1].Align = "left"
	tbl.Children[1].Children[0].Runs = []document.Run{{Text: "R1"}}
	tbl.Children[2].Children[0].Runs = []document.Run{{Text: "R2"}}
	tbl.Children[3].Children[0].Runs = []document.Run{{Text: "R3"}}
	tbl.Children[3].Children[1].Background = "light-blue"

	markPara := ImportMarkdown("<mark>标记文本</mark>").Blocks[0]
	hlPara := document.NewBlock("paragraph", "")
	hlPara.Runs = []document.Run{
		{Text: "默认荧光", Style: document.Style{Annotation: "highlight"}},
		{Text: "绿色荧光", Style: document.Style{Annotation: "highlight", AnnotationColor: "green"}},
	}
	doc.Blocks = []*document.Block{tbl, markPara, hlPara}

	ed := FromDocument(doc)
	// First layout with default left table alignment.
	ed.layout(Options{Width: 900, Theme: theme})
	leftHdrX := ed.rows[0].layout.Caret(0).X
	leftDataX := ed.rows[2].layout.Caret(0).X

	hdrColor := s.RGB(35, 85, 165)
	stripeColor := s.RGB(210, 232, 248)
	hlDefault := s.RGB(255, 210, 80)
	greenInk := s.RGB(46, 161, 33)
	cellBlue := s.RGB(225, 234, 255)

	pg := Page{
		TableAlign:        "right",
		TableHeaderAlign:  "center",
		TableHeaderWeight: 700,
		TableHeaderText:   hdrColor,
		TableStripe:       stripeColor,
		HighlightDefault:  hlDefault,
		TextColors:        map[string]s.Color{"green": greenInk},
		CellFills:         map[string]s.Color{"light-blue": cellBlue},
	}
	ed.layout(Options{Width: 900, Theme: theme, Page: pg})

	// Row 0 col 0 ("H") is centered (Caret(0).X > leftHdrX), Row 0 col 1 keeps explicit "left", Row 1 col 0 ("R1") is right-aligned (> centered).
	centerHdrX := ed.rows[0].layout.Caret(0).X
	explicitHdrX := ed.rows[1].layout.Caret(0).X
	rightDataX := ed.rows[2].layout.Caret(0).X
	if !(centerHdrX > leftHdrX+20) {
		t.Fatalf("header cell did not center-align: left=%v center=%v", leftHdrX, centerHdrX)
	}
	if explicitHdrX > 2 {
		t.Fatalf("explicit cell Align='left' was overridden: x=%v", explicitHdrX)
	}
	if !(rightDataX > centerHdrX+20 && rightDataX > leftDataX+40) {
		t.Fatalf("data cell did not right-align: left=%v center=%v right=%v", leftDataX, centerHdrX, rightDataX)
	}

	// Verify TableHeaderWeight & TableHeaderText on row 0 header cell.
	hdrCell := tbl.Children[0].Children[0]
	hdrSpans := ed.blockSpans(hdrCell, ed.blockMetrics(hdrCell, 200, true).font, true, theme)
	if int(s.Resolve(hdrSpans[0].Style).FontWeight()) != 700 || s.Resolve(hdrSpans[0].Style).TextColor() != hdrColor {
		t.Fatalf("header cell span = (weight=%d, color=%+v), want (700, %+v)", int(s.Resolve(hdrSpans[0].Style).FontWeight()), s.Resolve(hdrSpans[0].Style).TextColor(), hdrColor)
	}

	// Verify HighlightDefault on both <mark> and Annotation:"highlight" (with empty color vs explicit green).
	markSpans := ed.blockSpans(markPara, ed.blockMetrics(markPara, 600, false).font, false, theme)
	if s.Resolve(markSpans[0].Style).Background() != hlDefault {
		t.Fatalf("<mark> fallback background = %+v, want HighlightDefault %+v", s.Resolve(markSpans[0].Style).Background(), hlDefault)
	}
	if got := ed.annotationColor("highlight", ""); got != hlDefault {
		t.Fatalf("default highlight annotation color = %+v, want %+v", got, hlDefault)
	}
	if got := ed.annotationColor("highlight", "green"); got != greenInk {
		t.Fatalf("explicit green highlight annotation color = %+v, want %+v", got, greenInk)
	}

	// Render to an offscreen RGBA image and sample table cell backgrounds for TableStripe!
	renderImg := func() *image.RGBA {
		return ui.Render(func() {
			View(ed, Options{Width: 900, Theme: theme, Page: pg})
		}, 900, 600, 1)
	}
	img := renderImg()
	sampleCell := func(rIdx int) [3]uint8 {
		rc := ed.rows[rIdx].rect
		// Sample near bottom-left of cell interior, clear of right-aligned text.
		c := img.RGBAAt(int(rc.X+6), int(rc.Y+rc.H-6))
		return [3]uint8{c.R, c.G, c.B}
	}
	// Row indices in ed.rows: 0=(0,0), 1=(0,1), 2=(1,0), 3=(1,1), 4=(2,0), 5=(2,1), 6=(3,0), 7=(3,1 explicit light-blue).
	r1Col0 := sampleCell(2)
	r2Col0 := sampleCell(4)
	r3Col0 := sampleCell(6)
	r3Col1Explicit := sampleCell(7)
	wantStripe := [3]uint8{stripeColor.R, stripeColor.G, stripeColor.B}
	wantExplicit := [3]uint8{cellBlue.R, cellBlue.G, cellBlue.B}
	if r1Col0 != wantStripe || r3Col0 != wantStripe {
		t.Fatalf("odd data rows did not paint TableStripe: row1=%v row3=%v want=%v", r1Col0, r3Col0, wantStripe)
	}
	if r2Col0 == wantStripe {
		t.Fatalf("even data row 2 painted TableStripe: %v", r2Col0)
	}
	if r3Col1Explicit != wantExplicit {
		t.Fatalf("explicit cell Background overridden by TableStripe: got %v, want %v", r3Col1Explicit, wantExplicit)
	}

	// Selecting row 1 suppresses TableStripe so CellSelected paints cleanly without stripe tint underneath.
	ed.SelectTableLine(tbl.ID, true, 1)
	imgSel := renderImg()
	rc1 := ed.rows[2].rect
	selPixel := imgSel.RGBAAt(int(rc1.X+6), int(rc1.Y+rc1.H-6))
	if [3]uint8{selPixel.R, selPixel.G, selPixel.B} == wantStripe {
		t.Fatalf("selected row still showed raw TableStripe color: %+v", selPixel)
	}
	ed.tableSel = tableSelection{}

	// ExportHTMLPage & ExportVectorPage include style tokens cleanly.
	htmlTheme := HTMLTheme{
		Light: HTMLStyle{Theme: theme, Page: pageOf(pg, theme)},
		Dark:  HTMLStyle{Theme: ui.DarkTheme(), Page: pageOf(pg, ui.DarkTheme())},
	}
	htmlPage := ExportHTMLPage(ed.Doc, htmlTheme)
	if !strings.Contains(htmlPage, "text-align:center") || !strings.Contains(htmlPage, "text-align:right") {
		t.Fatalf("ExportHTMLPage missing table alignment styles:\n%s", htmlPage)
	}
	pw := pdf.NewWriter(io.Discard, "test")
	vp := pw.NewVectorPage(595, 842)
	ed.ExportVectorPage(vp, Options{Width: 794, Theme: theme, Page: pg}, 0, 1000, 0, 1, []float32{0}, 794, 1123, 48)
}

func TestQuickActionsAndCustomizeToolbarMenu(t *testing.T) {
	// 1. ReadOnly mode: all quick actions are strict no-ops.
	ro := New("初始段落")
	ro.SetReadOnly(true)
	v0 := ro.Version()
	ro.InsertTableBlock(3, 3)
	ro.InsertCodeBlock()
	ro.OpenLinkPopover()
	ro.InsertMathBlock()
	ro.InsertRuleBlock()
	ro.InsertColumnsBlock()
	ro.InsertToggleBlock()
	ro.InsertCalloutBlock()
	ro.SetBlockKind("heading", 2)
	ro.ToggleQuickAnnotation()
	if ro.Version() != v0 || ro.linkOpen || ro.Doc.Blocks[0].Kind != "paragraph" {
		t.Fatalf("ReadOnly quick actions mutated editor: version=%d->%d blocks=%+v", v0, ro.Version(), ro.Doc.Blocks)
	}

	// 2. Single-undo-step verification for each quick action!
	assertSingleUndo := func(name string, initMD string, act func(*Editor), verify func(*Editor)) {
		t.Helper()
		ed := New(initMD)
		before := ExportMarkdown(ed.Doc)
		vBefore := ed.Version()
		act(ed)
		if !ed.RequestFocus || !ed.reveal {
			t.Fatalf("%s did not set RequestFocus=%v and reveal=%v", name, ed.RequestFocus, ed.reveal)
		}
		verify(ed)
		if ed.Version() != vBefore+1 {
			t.Fatalf("%s recorded %d undo steps, want 1", name, ed.Version()-vBefore)
		}
		ed.Undo()
		if got := ExportMarkdown(ed.Doc); got != before {
			t.Fatalf("%s single Undo() = %q, want %q", name, got, before)
		}
	}

	assertSingleUndo("InsertTableBlock", "", func(e *Editor) {
		e.InsertTableBlock(2, 4)
	}, func(e *Editor) {
		if b := e.Doc.Blocks[0]; b.Kind != "table" || len(b.Children) != 2 || len(b.Children[0].Children) != 4 {
			t.Fatalf("unexpected table: %+v", b)
		}
	})

	assertSingleUndo("InsertCodeBlock", "", func(e *Editor) {
		e.InsertCodeBlock()
	}, func(e *Editor) {
		if e.Doc.Blocks[0].Kind != "code" {
			t.Fatalf("expected code block, got %q", e.Doc.Blocks[0].Kind)
		}
	})

	assertSingleUndo("InsertMathBlock", "", func(e *Editor) {
		e.InsertMathBlock()
	}, func(e *Editor) {
		if e.Doc.Blocks[0].Kind != "math" {
			t.Fatalf("expected math block, got %q", e.Doc.Blocks[0].Kind)
		}
	})

	assertSingleUndo("InsertRuleBlock", "", func(e *Editor) {
		e.InsertRuleBlock()
	}, func(e *Editor) {
		if e.Doc.Blocks[0].Kind != "rule" {
			t.Fatalf("expected rule block, got %q", e.Doc.Blocks[0].Kind)
		}
	})

	assertSingleUndo("InsertColumnsBlock", "", func(e *Editor) {
		e.InsertColumnsBlock()
	}, func(e *Editor) {
		if e.Doc.Blocks[0].Kind != "columns" || len(e.Doc.Blocks[0].Children) != 2 {
			t.Fatalf("expected 2-column block, got %+v", e.Doc.Blocks[0])
		}
	})

	assertSingleUndo("InsertToggleBlock", "# 标题", func(e *Editor) {
		e.InsertToggleBlock()
	}, func(e *Editor) {
		if len(e.Doc.Blocks) != 2 || e.Doc.Blocks[1].Kind != "toggle" || len(e.Doc.Blocks[1].Children) != 1 || e.Doc.Blocks[1].Children[0].Indent != 0 {
			t.Fatalf("expected open toggle with child below H1, got %+v", e.Doc.Blocks)
		}
	})

	assertSingleUndo("InsertCalloutBlock", "提示内容", func(e *Editor) {
		e.InsertCalloutBlock()
	}, func(e *Editor) {
		if e.Doc.Blocks[0].Kind != "callout" || e.Doc.Blocks[0].Text() != "提示内容" {
			t.Fatalf("expected callout keeping text, got %+v", e.Doc.Blocks[0])
		}
	})

	assertSingleUndo("SetBlockKind", "待办事项", func(e *Editor) {
		e.SetBlockKind("task", 0)
	}, func(e *Editor) {
		if e.Doc.Blocks[0].Kind != "task" {
			t.Fatalf("expected task block, got %q", e.Doc.Blocks[0].Kind)
		}
	})

	// 3. OpenLinkPopover, ToggleQuickAnnotation, and OnCustomizeToolbar in ui.Tester!
	ed := New("点击这里访问")
	ed.Focus()
	customizeCalled := false
	tt := ui.NewTester(func() {
		c := ui.Current()

		w := c.Size().Get().Width
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ed.Corner(ed.SetReadOnly)
			View(ed, Options{
				Width:              w,
				Theme:              c.Theme(),
				OnCustomizeToolbar: func() { customizeCalled = true },
			})
		})
	}, 960, 600)
	tt.Frame()

	// Select "这里" and open link popover via OpenLinkPopover().
	ed.SetSelection(2, 4)
	ed.OpenLinkPopover()
	tt.Frame()
	if !ed.linkOpen || !tt.HasText("编辑链接") {
		t.Fatal("OpenLinkPopover did not open link editor")
	}
	ed.linkURL = "https://example.com"
	tt.Frame()
	if err := tt.Click("应用链接"); err != nil {
		t.Fatalf("click 应用链接: %v", err)
	}
	tt.Frame()
	if ed.Doc.Blocks[0].Runs[1].Style.Link != "https://example.com" {
		t.Fatalf("link was not applied: %+v", ed.Doc.Blocks[0].Runs)
	}

	// ToggleQuickAnnotation on selection applies wavy, second call removes it, and collapsed caret on annotation opens markBar.
	ed.SetSelection(0, 2)
	ed.ToggleQuickAnnotation()
	tt.Frame()
	if ed.Doc.Blocks[0].Runs[0].Style.Annotation != "wavy" {
		t.Fatalf("expected wavy annotation on selection, got %+v", ed.Doc.Blocks[0].Runs[0].Style)
	}
	// Collapsed caret inside annotated span opens mark popover.
	ed.SetSelection(1, 1)
	ed.ToggleQuickAnnotation()
	tt.Frame()
	if !ed.markPop.open || !tt.HasText("移除标注") {
		t.Fatalf("ToggleQuickAnnotation at annotated caret did not open mark popover: open=%v", ed.markPop.open)
	}
	// Selecting annotated text and calling ToggleQuickAnnotation removes annotation.
	ed.SetSelection(0, 2)
	ed.ToggleQuickAnnotation()
	tt.Frame()
	if ed.Doc.Blocks[0].Runs[0].Style.Annotation != "" {
		t.Fatalf("second ToggleQuickAnnotation did not clear annotation: %+v", ed.Doc.Blocks[0].Runs[0].Style)
	}

	// More menu ("格式") exposes "自定义工具栏…" and invokes OnCustomizeToolbar.
	if err := tt.Click("格式"); err != nil {
		t.Fatalf("click 格式: %v", err)
	}
	if err := uitest.ChooseMenuItem(tt, "自定义工具栏…"); err != nil {
		t.Fatalf("choose 自定义工具栏… from menu %v: %v", uitest.Menu(tt), err)
	}
	tt.Frame()
	if !customizeCalled {
		t.Fatal("OnCustomizeToolbar callback was not invoked")
	}
}

func TestStyleConfigRadiusTextAlignAndTableStyle(t *testing.T) {
	zero := float32(0)
	theme := ui.LightTheme()
	base := pageOf(Page{}, theme)

	for i, mutate := range []func(*Page){
		func(p *Page) { r := float32(0); p.Radius = &r },
		func(p *Page) { p.TextAlign = "justify" },
		func(p *Page) { p.TableStyle = document.TableStyleThreeLine },
	} {
		p := clonePage(base)
		mutate(&p)
		if samePage(base, p) {
			t.Fatalf("mutation %d ignored by samePage", i)
		}
		if !samePage(p, clonePage(p)) {
			t.Fatalf("mutation %d lost by clonePage", i)
		}
	}

	pg := Page{
		Radius:     &zero,
		TextAlign:  "justify",
		TableStyle: document.TableStyleThreeLine,
	}
	if pg.CornerRadius(12) != 0 || pg.CornerRadius(8) != 0 || pg.CornerRadius(4) != 0 {
		t.Fatalf("expected CornerRadius to return 0 when Radius=0")
	}
	four := float32(4)
	if (Page{Radius: &four}).CornerRadius(12) != 4 || (Page{Radius: &four}).CornerRadius(2) != 2 {
		t.Fatalf("expected CornerRadius to cap at min(def, override)")
	}
	if (Page{}).CornerRadius(12) != 12 {
		t.Fatalf("expected nil Radius to preserve built-in radius")
	}

	md := "# 标题保持左对齐\n\n" +
		"Keep a copy of this folder on your device so changes sync automatically across every workspace.\n\n" +
		"单行段落\n\n" +
		"显式左对齐段落\n\n" +
		"- 列表项保持两端对齐设置\n\n" +
		"```go\nfmt.Println(\"code\")\n```\n\n" +
		"| A | B |\n| --- | --- |\n| 1 | 2 |\n\n" +
		"| C | D |\n| --- | --- |\n| 3 | 4 |\n"
	ed := FromDocument(ImportMarkdown(md))
	ed.Engine.FocusBlock(ed.Doc.Blocks[3].ID)
	ed.Engine.Align("left")
	ed.layout(Options{Width: 460, Theme: theme, FontSize: 16, Page: pg})

	// Heading, code, explicit left stay non-justified; prose paragraphs/list inherit justify.
	headingBlk := ed.Doc.Blocks[0]
	paraBlk := ed.Doc.Blocks[1]
	singleBlk := ed.Doc.Blocks[2]
	leftBlk := ed.Doc.Blocks[3]
	listBlk := ed.Doc.Blocks[4]
	codeBlk := ed.Doc.Blocks[5]
	tblDefault := ed.Doc.Blocks[6]
	tblGrid := ed.Doc.Blocks[7]

	if got := ed.effectiveBlockAlign(headingBlk, false); got != "" {
		t.Fatalf("heading should ignore default TextAlign, got %q", got)
	}
	if got := ed.effectiveBlockAlign(codeBlk, false); got != "" {
		t.Fatalf("code block should ignore default TextAlign, got %q", got)
	}
	if got := ed.effectiveBlockAlign(leftBlk, false); got != "left" {
		t.Fatalf("explicit left should override default TextAlign, got %q", got)
	}
	if got := ed.effectiveBlockAlign(paraBlk, false); got != "justify" {
		t.Fatalf("paragraph should inherit justify, got %q", got)
	}
	if got := ed.effectiveBlockAlign(listBlk, false); got != "justify" {
		t.Fatalf("list item should inherit justify, got %q", got)
	}

	// Verify multi-line justify stretches non-last lines and leaves last/single lines left-aligned.
	paraRow := ed.rows[ed.rowIDs[paraBlk.ID]]
	lines := paraRow.layout.Lines()
	if len(lines) < 2 {
		t.Fatalf("expected wrapped paragraph lines, got %d", len(lines))
	}
	shapeW := ed.bodyWidth()
	if end0 := lines[0].Rect.X + lines[0].Rect.W; end0 < shapeW-1.5 {
		t.Fatalf("justified first line right edge = %v; want ~%v", end0, shapeW)
	}
	last := lines[len(lines)-1]
	if last.Rect.X != 0 || last.Rect.W >= shapeW-1.5 {
		t.Fatalf("last line should remain left-aligned, got X=%v W=%v shapeW=%v", last.Rect.X, last.Rect.W, shapeW)
	}
	singleLines := ed.rows[ed.rowIDs[singleBlk.ID]].layout.Lines()
	if len(singleLines) != 1 || singleLines[0].Rect.X != 0 || singleLines[0].Rect.W >= shapeW-1.5 {
		t.Fatalf("single line should remain left-aligned, got %+v", singleLines)
	}

	// Default table inherits three-line; menu override to "默认网格" persists explicit "grid".
	if got := ed.effectiveTableStyle(tblDefault.TableStyle); got != document.TableStyleThreeLine {
		t.Fatalf("default table style = %q; want three-line", got)
	}
	ed.setTableStyleFromMenu(tblGrid.ID, document.TableStyleDefault)
	if tblGrid.TableStyle != document.TableStyleGrid {
		t.Fatalf("menu default grid override stored %q; want grid", tblGrid.TableStyle)
	}
	if got := ed.effectiveTableStyle(tblGrid.TableStyle); got != document.TableStyleDefault {
		t.Fatalf("explicit grid table effective style = %q; want default", got)
	}

	// Markdown round-trip preserves explicit grid override without polluting default table.
	exportedMD := ExportMarkdown(ed.Doc)
	if !strings.Contains(exportedMD, `data-style="grid"`) {
		t.Fatalf("exported Markdown missing data-style=\"grid\":\n%s", exportedMD)
	}
	reloaded := ImportMarkdown(exportedMD)
	if reloaded.Blocks[7].TableStyle != document.TableStyleGrid {
		t.Fatalf("reloaded table lost explicit grid style: %+v", reloaded.Blocks[7])
	}

	// HTML export applies default justify (not heading/code/explicit left) and effective tableStyle.
	htmlTheme := HTMLTheme{
		Light: HTMLStyle{Theme: theme, Page: pageOf(pg, theme)},
		Dark:  HTMLStyle{Theme: ui.DarkTheme(), Page: pageOf(pg, ui.DarkTheme())},
	}
	htmlOut := ExportHTMLPage(ed.Doc, htmlTheme)
	for _, want := range []string{
		`<h1>标题保持左对齐</h1>`,
		`<p style="text-align:justify">Keep a copy`,
		`<li style="text-align:justify">列表项保持两端对齐设置</li>`,
		`<p>显式左对齐段落</p>`,
		`<table data-style="three-line">`,
		`<table>`,
	} {
		if !strings.Contains(htmlOut, want) {
			t.Fatalf("ExportHTMLPage missing %q:\n%s", want, htmlOut)
		}
	}
	if strings.Contains(htmlOut, `data-style="grid"`) {
		t.Fatalf("ExportHTMLPage leaked data-style=\"grid\":\n%s", htmlOut)
	}

	// Vector PDF export runs cleanly with square corners, justify, and three-line tables.
	pw := pdf.NewWriter(io.Discard, "issue677")
	vp := pw.NewVectorPage(595, 842)
	ed.ExportVectorPage(vp, Options{Width: 794, Theme: theme, Page: pg}, 0, 1000, 0, 1, []float32{0}, 794, 1123, 48)

	// Structured callout containers must not inherit justify onto nested headings.
	coChildH := document.NewBlock("heading", "提示内标题")
	coChildH.Level = 2
	coChildP := document.NewBlock("paragraph", "提示内正文")
	co := &document.Block{ID: document.NewID(), Kind: "callout", Children: []*document.Block{coChildH, coChildP}}
	coDoc := &document.Document{Format: "arcmd", Version: document.CurrentVersion, Blocks: []*document.Block{co}}
	if got := pg.EffectiveBlockAlign(co, false); got != "" {
		t.Fatalf("structured callout container inherited align %q; want empty", got)
	}
	coHTML := ExportHTMLPage(coDoc, htmlTheme)
	for _, want := range []string{
		`<blockquote><h2>提示内标题</h2><p style="text-align:justify">提示内正文</p></blockquote>`,
	} {
		if !strings.Contains(coHTML, want) {
			t.Fatalf("structured callout ExportHTMLPage missing %q:\n%s", want, coHTML)
		}
	}

	// Table header cells reflect TableHeaderAlign in effectiveLeafAlign.
	hdrPg := Page{TableHeaderAlign: "center", TableAlign: "left"}
	hdrEd := FromDocument(ImportMarkdown("| H1 | H2 |\n| --- | --- |\n| v1 | v2 |\n"))
	hdrEd.layout(Options{Width: 460, Theme: theme, Page: hdrPg})
	hdrCell := hdrEd.Doc.Blocks[0].Children[0].Children[0]
	bodyCell := hdrEd.Doc.Blocks[0].Children[1].Children[0]
	if got := hdrEd.effectiveLeafAlign(hdrCell); got != "center" {
		t.Fatalf("effectiveLeafAlign(header cell) = %q; want center", got)
	}
	if got := hdrEd.effectiveLeafAlign(bodyCell); got != "left" {
		t.Fatalf("effectiveLeafAlign(body cell) = %q; want left", got)
	}
}

package editor

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/pdf"
	"github.com/Ciao1019/ArcMD/internal/pdfdoc"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const issue446MermaidSrc = `graph TD
    X["x"] -->|"输入"| W1["weight layer"]
    W1 -->|"ReLU"| W2["weight layer"]
    W2 -->|"$$\mathcal{F}(x)$$"| ADD(("+"))

    X -.->|"x<br>identity"| ADD
    ADD -->|"ReLU输出"| OUT["$$\mathcal{F}(x)+x$$"]`

const richMathMermaidSrc = `flowchart TD
    A["输入 $x \in \mathbb{R}^n$"] -->|"线性层 $Wx+b$"| B["损失函数<br>$$\mathcal{L} = -\frac{1}{N}\sum_{i=1}^{N} y_i \log \hat{y}_i$$"]
    B -->|"$$\alpha \neq \beta$$"| C["$$
    \begin{pmatrix}
    1 & 0 \\
    0 & 1
    \end{pmatrix}
    $$"]
    C -->|"Price $5 to $10"| D["完成"]`

func TestMermaidMathLabelLayoutAndSizing(t *testing.T) {
	e := New("```mermaid\n" + issue446MermaidSrc + "\n```")
	_ = e.diagram("d1", issue446MermaidSrc)

	// Pure display formula produces a single TeX object with no literal $$ text
	// and measures significantly narrower than the raw TeX source string.
	rawText := `$$\mathcal{F}(x)+x$$`
	ml := e.mermaidLabelLayout(rawText, 13, false, 0, 0)
	if len(ml.objects) != 1 || ml.visibleText != "\ufffc" {
		t.Fatalf("expected 1 standalone math object, got objs=%d vis=%q", len(ml.objects), ml.visibleText)
	}
	if ml.objects[0].box.W <= 0 || ml.objects[0].box.Ascent+ml.objects[0].box.Descent <= 0 {
		t.Fatalf("expected positive TeX box dimensions, got %+v", ml.objects[0].box)
	}
	mathW, mathH := e.measureMermaid(rawText, 13, false)
	plainW, _ := textlayout.ShapeText(rawText, style.Of(style.Font("system-ui"), style.FontSize(13)), 0).Size()
	if mathW >= plainW*0.85 || mathH <= 0 {
		t.Fatalf("rendered math size (%v, %v) should be narrower than raw TeX string (%v)", mathW, mathH, plainW)
	}

	// Mixed CJK + inline math must stay on 1 line even when constrained to its
	// exact measured width (matching flowchart node lb.W).
	for _, mixed := range []string{`输入 $x \in \mathbb{R}^n$`, `线性层 $Wx+b$`, `输出 $$\mathcal{F}(x)$$ 完成`} {
		mw, _ := e.measureMermaid(mixed, 13, false)
		mlMixed := e.mermaidLabelLayout(mixed, 13, false, 0, mw)
		if len(mlMixed.objects) != 1 {
			t.Fatalf("%q: expected 1 math object, got %d", mixed, len(mlMixed.objects))
		}
		if gotLines := len(mlMixed.layout.Lines()); gotLines != 1 {
			t.Fatalf("%q: wrapped unexpectedly at exact measured width %.2f: lines=%d", mixed, mw, gotLines)
		}
	}

	// Multi-line label combining text + tall display math expands vertically.
	multi := "损失函数\n$$\\mathcal{L} = -\\frac{1}{N}\\sum_{i=1}^{N} y_i \\log \\hat{y}_i$$"
	multiW, multiH := e.measureMermaid(multi, 13, false)
	mlMulti := e.mermaidLabelLayout(multi, 13, false, 0, multiW)
	if len(mlMulti.objects) != 1 || len(mlMulti.layout.Lines()) != 2 {
		t.Fatalf("multi-line math label layout mismatch: objs=%d lines=%d", len(mlMulti.objects), len(mlMulti.layout.Lines()))
	}
	_, singleLineH := e.measureMermaid("损失函数", 13, false)
	if multiH <= singleLineH*2 {
		t.Fatalf("multi-line display sum height %.1f should exceed 2x plain line height %.1f", multiH, singleLineH)
	}
	if mlMulti.objects[0].padTop <= 0 {
		t.Fatalf("expected top breathing space between preceding text line and standalone display formula, got padTop=%v", mlMulti.objects[0].padTop)
	}

	// Multi-line matrix block lays out as one tall object.
	matrix := "$$\n\\begin{pmatrix}\n1 & 0 \\\\\n0 & 1\n\\end{pmatrix}\n$$"
	_, matH := e.measureMermaid(matrix, 13, false)
	mlMat := e.mermaidLabelLayout(matrix, 13, false, 0, 0)
	if len(mlMat.objects) != 1 || matH <= singleLineH*1.5 {
		t.Fatalf("matrix label expected 1 tall object: objs=%d h=%.1f singleH=%.1f", len(mlMat.objects), matH, singleLineH)
	}

	// Currency values and malformed TeX fall back safely to plain text.
	for _, plain := range []string{"Price $5 to $10", `$$\frac{1`, "$$$$"} {
		mlPlain := e.mermaidLabelLayout(plain, 13, false, 0, 0)
		if len(mlPlain.objects) != 0 || mlPlain.visibleText != plain {
			t.Fatalf("%q: expected plain text fallback, got objs=%d vis=%q", plain, len(mlPlain.objects), mlPlain.visibleText)
		}
	}
}

func TestMermaidMathRenderPixelsZoomAndDarkTheme(t *testing.T) {
	md := "```mermaid\n" + issue446MermaidSrc + "\n```\n\n```mermaid\n" + richMathMermaidSrc + "\n```"
	for _, dark := range []bool{false, true} {
		theme := ui.LightTheme()
		if dark {
			theme = ui.DarkTheme()
		}
		e := New(md)
		tt := ui.NewTester(func() {
			c := ui.Current()
			c.SetTheme(theme)
			View(e, Options{Width: 760, Theme: theme})
		}, 820, 1200)
		tt.Frame()

		for i, r := range e.rows {
			if r.mermaid == nil || r.mermaidErr != "" {
				t.Fatalf("dark=%v row %d failed to lay out mermaid math diagram: err=%q", dark, i, r.mermaidErr)
			}
		}

		img := tt.Image()
		bg := img.RGBAAt(2, 2)
		nonBg := 0
		b := img.Bounds()
		for y := b.Min.Y; y < b.Max.Y; y += 2 {
			for x := b.Min.X; x < b.Max.X; x += 2 {
				if img.RGBAAt(x, y) != bg {
					nonBg++
				}
			}
		}
		if nonBg < 500 {
			t.Fatalf("dark=%v rendered too few non-background pixels: %d", dark, nonBg)
		}

		// Open the zoomed lightbox preview to verify scaling transform path.
		if !e.openMermaidPreview(e.rows[0].leaf.Block.ID) {
			t.Fatalf("dark=%v failed to open mermaid preview", dark)
		}
		tt.Frame()
		if !e.mermaidViewer.open {
			t.Fatalf("dark=%v mermaid preview did not open", dark)
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
	}
}

func TestMermaidLightboxUsesPaperThemeWhenWindowThemeDiffers(t *testing.T) {
	// Reproduces macOS dark system appearance with a light space paper theme:
	// the preview modal sits on light paper so node text must remain dark ink
	// and edge pills must stay light (not black pills from c.Theme()).
	lightPaper := ui.LightTheme()
	darkWindow := ui.DarkTheme()
	e := New("```mermaid\n" + issue446MermaidSrc + "\n```")
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(darkWindow)
		ui.Themed(lightPaper).Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			View(e, Options{Width: 760, Theme: lightPaper})
		})
	}, 900, 720)
	tt.Frame()
	if !e.openMermaidPreview(e.rows[0].leaf.Block.ID) {
		t.Fatal("failed to open mermaid preview")
	}
	tt.Frame()

	img := tt.Image()
	// Sample inside the preview canvas: verify there is no dark pill box (very
	// low luminance area) and that dark ink glyphs exist on the light canvas.
	canvas, ok := tt.Find("图表预览画布：滚轮缩放，拖动平移")
	if !ok {
		t.Fatal("mermaid preview canvas not found")
	}
	var darkInk, darkPill int
	x0, y0 := int(canvas.X)+10, int(canvas.Y)+10
	x1, y1 := int(canvas.X+canvas.W)-10, int(canvas.Y+canvas.H)-10
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := img.RGBAAt(x, y)
			lum := int(c.R)*299 + int(c.G)*587 + int(c.B)*114
			if lum < 90000 {
				darkInk++
			}
			// A dark-mode pill (near #18181b) forms a solid dark horizontal band.
			if c.R < 50 && c.G < 50 && c.B < 60 && x+20 < x1 {
				allDark := true
				for dx := 1; dx <= 20; dx++ {
					n := img.RGBAAt(x+dx, y)
					if n.R >= 50 || n.G >= 50 || n.B >= 60 {
						allDark = false
						break
					}
				}
				if allDark {
					darkPill++
				}
			}
		}
	}
	if darkInk < 200 {
		t.Fatalf("expected readable dark ink in light-paper lightbox, got only %d dark pixels", darkInk)
	}
	if darkPill > 0 {
		t.Fatalf("detected dark-theme edge pill background (%d spans) inside light-paper lightbox", darkPill)
	}
}

func TestMermaidMathPDFHTMLAndPNGExports(t *testing.T) {
	// 1. HTML inline SVG export renders KaTeX math without raw $$ delimiters.
	doc := document.New()
	doc.Blocks = nil
	blk := document.NewBlock("code", richMathMermaidSrc)
	blk.Language = "mermaid"
	doc.Blocks = append(doc.Blocks, blk)

	htmlOut := ExportHTMLPage(doc, testHTMLTheme())
	if !strings.Contains(htmlOut, `<figure class="arcmd-mermaid"><span class="arcmd-diagram-light"><svg`) {
		t.Fatalf("HTML export missing mermaid figure:\n%s", htmlOut)
	}
	if !strings.Contains(htmlOut, "KaTeX_") {
		t.Fatalf("HTML mermaid SVG missing KaTeX math font rendering:\n%s", htmlOut)
	}
	if strings.Contains(htmlOut, `$$\alpha`) || strings.Contains(htmlOut, `$$\mathcal{L}`) {
		t.Fatalf("HTML mermaid SVG leaked raw $$ TeX delimiters:\n%s", htmlOut)
	}
	if !strings.Contains(htmlOut, "Price $5 to $10") {
		t.Fatalf("HTML mermaid SVG corrupted currency label:\n%s", htmlOut)
	}

	// 2. Vector PDF export draws Mermaid math formulas via vector glyphs/rules.
	e := New("```mermaid\n" + issue446MermaidSrc + "\n```\n\n```mermaid\n" + richMathMermaidSrc + "\n```")
	opts := Options{Width: 700, Theme: ui.LightTheme()}
	tops := e.Paginate(opts, 1027)
	if len(tops) == 0 {
		t.Fatal("Paginate produced no pages")
	}
	var pdfBuf bytes.Buffer
	pw := pdf.NewWriter(&pdfBuf, "Mermaid Math PDF")
	for i, top := range tops {
		bottom := top + 1027
		if i+1 < len(tops) {
			bottom = tops[i+1]
		}
		vp := pw.NewVectorPage(pdf.A4Width, pdf.A4Height)
		e.ExportVectorPage(vp, opts, top, bottom, i, len(tops), tops, 794, 1123, 48)
		if err := pw.FinishVectorPage(vp); err != nil {
			t.Fatalf("FinishVectorPage %d: %v", i, err)
		}
	}
	if err := pw.Close(); err != nil {
		t.Fatalf("pdf.Writer.Close: %v", err)
	}
	if !bytes.HasPrefix(pdfBuf.Bytes(), []byte("%PDF-")) || pdfBuf.Len() < 2000 {
		t.Fatalf("unexpected vector PDF output: len=%d", pdfBuf.Len())
	}
	pdfPath := filepath.Join(t.TempDir(), "mermaid-math.pdf")
	if err := os.WriteFile(pdfPath, pdfBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	pdoc, err := pdfdoc.Open(pdfPath)
	if err != nil {
		t.Fatalf("pdfdoc.Open: %v", err)
	}
	defer pdoc.Close()
	var extracted strings.Builder
	for i := range pdoc.PageCount() {
		extracted.WriteString(pdoc.PageText(i))
	}
	pdfText := extracted.String()
	if strings.Contains(pdfText, `$$\mathcal{F}`) || strings.Contains(pdfText, `$$\alpha`) {
		t.Fatalf("vector PDF leaked raw $$ TeX delimiters:\n%s", pdfText)
	}
	if !strings.Contains(pdfText, "ℱ") || !strings.Contains(pdfText, "Price $5 to $10") {
		t.Fatalf("vector PDF missing rendered math glyph or currency label:\n%s", pdfText)
	}

	// 3. DOCX PNG bridge renders Mermaid math diagram into a valid PNG.
	pngBytes, w, h, err := RenderMermaidPNG(issue446MermaidSrc, 640, ui.LightTheme(), Page{}, 2)
	if err != nil {
		t.Fatalf("RenderMermaidPNG failed: %v", err)
	}
	if w <= 0 || h <= 0 {
		t.Fatalf("RenderMermaidPNG invalid dims: %vx%v", w, h)
	}
	if _, err := png.Decode(bytes.NewReader(pngBytes)); err != nil {
		t.Fatalf("RenderMermaidPNG invalid PNG: %v", err)
	}
}

func TestMermaidMathSnapshot(t *testing.T) {
	dir := os.Getenv("ARCMD_SNAPSHOT")
	if dir == "" {
		t.Skip("set ARCMD_SNAPSHOT to render Mermaid math visual snapshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		src  string
		dark bool
	}{
		{"issue446-light", issue446MermaidSrc, false},
		{"issue446-dark", issue446MermaidSrc, true},
		{"rich-math-light", richMathMermaidSrc, false},
		{"rich-math-dark", richMathMermaidSrc, true},
	}
	for _, tc := range cases {
		theme := ui.LightTheme()
		if tc.dark {
			theme = ui.DarkTheme()
		}
		pngBytes, _, _, err := RenderMermaidPNG(tc.src, 720, theme, Page{}, 2)
		if err != nil {
			t.Fatalf("%s: RenderMermaidPNG: %v", tc.name, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "mermaid-math-"+tc.name+".png"), pngBytes, 0o644); err != nil {
			t.Fatalf("%s: write png: %v", tc.name, err)
		}
	}
}

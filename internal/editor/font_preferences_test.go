package editor

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/pdf"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

func TestFontChangesRebuildBodyAndCodeWithoutEditingDocument(t *testing.T) {
	e, tt := newTester("Body words\n\n```go\nfmt.Println(123)\n```\n")
	original, version := ExportMarkdown(e.Doc), e.Version()
	changeOptions(e, func(o *Options) {
		o.FontFamily = "serif"
		o.CodeFontFamily = "sans-serif"
	})
	tt.Frame()
	if ExportMarkdown(e.Doc) != original || e.Version() != version {
		t.Fatal("changing fonts edited the document")
	}
	body, code := false, false
	for _, r := range e.rows {
		if r.leaf.Block == nil {
			continue
		}
		switch r.leaf.Block.Kind {
		case "paragraph":
			body = e.cache[r.leaf.Block.ID].key.font.Family == "serif"
		case "code":
			code = e.cache[r.leaf.Block.ID].key.font.Family == "sans-serif"
		}
	}
	if !body || !code {
		t.Fatalf("font options did not reach layout: body=%v code=%v", body, code)
	}
	focus(e, tt)
	e.SetSelection(0, 0)
	tt.Type("New ")
	tt.Key(ui.Cmd, ui.KeyZ)
	if ExportMarkdown(e.Doc) != original {
		t.Fatal("font change disrupted undo")
	}
}

func TestBodyLatinFontIsolatesNonLatinSpansAndPDFStyles(t *testing.T) {
	const (
		bodyFam  = `"KaiTi", system-ui`
		latinFam = `"Maple Mono NF CN", "KaiTi", system-ui`
		codeFam  = `"Consolas", monospace`
	)
	src := "# test\n\n测试正文字体显示\n\ntest English\n\n中文 English ==高亮中文 Mark== `code123`\n\n```go\nvar x = 1\n```\n"
	e, tt := newTester(src)
	original := ExportMarkdown(e.Doc)

	changeOptions(e, func(o *Options) {
		o.FontFamily = bodyFam
		o.LatinFontFamily = latinFam
		o.CodeFontFamily = codeFam
		o.PDFBodyFont = true
		o.PDFBodyLatinFont = true
		o.PDFCodeFont = true
	})
	tt.Frame()

	theme := ui.LightTheme()
	var checkedPureCJK, checkedPureLatin, checkedMixed, checkedCode bool
	for _, r := range e.rows {
		b := r.leaf.Block
		if b == nil {
			continue
		}
		m := e.blockMetrics(b, r.rect.W, r.tableHeader)
		spans := e.blockSpans(b, m.font, r.tableHeader, theme)
		switch b.Text() {
		case "测试正文字体显示":
			checkedPureCJK = true
			if m.font.Family != bodyFam {
				t.Fatalf("CJK block base family = %q, want %q", m.font.Family, bodyFam)
			}
			for _, sp := range spans {
				if f := mygostyle.Resolve(sp.Style).Font(); f != "" {
					t.Fatalf("pure CJK span unexpectedly overrode font to %q", f)
				}
				if got := e.pdfTextStyleFor(m.font, sp).Family; got != pdf.FontBody {
					t.Fatalf("pure CJK PDF family = %v, want FontBody", got)
				}
			}
		case "test English":
			checkedPureLatin = true
			if len(spans) != 1 || mygostyle.Resolve(spans[0].Style).Font() != latinFam {
				t.Fatalf("pure Latin spans = %+v, want single latin span", spans)
			}
			if got := e.pdfTextStyleFor(m.font, spans[0]).Family; got != pdf.FontBodyLatin {
				t.Fatalf("pure Latin PDF family = %v, want FontBodyLatin", got)
			}
		case "中文 English 高亮中文 Mark code123":
			checkedMixed = true
			type wantSpan struct {
				text string
				font string
				pdf  pdf.FontFamily
			}
			want := []wantSpan{
				{"中文 ", "", pdf.FontBody},
				{"English ", latinFam, pdf.FontBodyLatin},
				{"高亮中文 ", "", pdf.FontBody},
				{"Mark", latinFam, pdf.FontBodyLatin},
				{" ", "", pdf.FontBody},
				{"code123", codeFam, pdf.FontCode},
			}
			if len(spans) != len(want) {
				t.Fatalf("mixed paragraph span count = %d, want %d: %+v", len(spans), len(want), spans)
			}
			for i, w := range want {
				gotFont := mygostyle.Resolve(spans[i].Style).Font()
				gotPDF := e.pdfTextStyleFor(m.font, spans[i]).Family
				if spans[i].Text != w.text || gotFont != w.font || gotPDF != w.pdf {
					t.Fatalf("mixed span[%d] = (%q, font=%q, pdf=%v), want (%q, font=%q, pdf=%v)",
						i, spans[i].Text, gotFont, gotPDF, w.text, w.font, w.pdf)
				}
			}
		case "var x = 1":
			checkedCode = true
			if m.font.Family != codeFam {
				t.Fatalf("code block family = %q, want %q", m.font.Family, codeFam)
			}
			if e.cache[b.ID].key.latinFontFamily != "" {
				t.Fatalf("code block shape key unexpectedly carried latin font %q", e.cache[b.ID].key.latinFontFamily)
			}
		}
	}
	if !checkedPureCJK || !checkedPureLatin || !checkedMixed || !checkedCode {
		t.Fatalf("missing blocks: cjk=%v latin=%v mixed=%v code=%v", checkedPureCJK, checkedPureLatin, checkedMixed, checkedCode)
	}

	// Changing only LatinFontFamily must invalidate cached block layouts.
	const latinFam2 = `"Courier New", "KaiTi", system-ui`
	changeOptions(e, func(o *Options) {
		o.LatinFontFamily = latinFam2
	})
	tt.Frame()
	for _, r := range e.rows {
		b := r.leaf.Block
		if b != nil && b.Text() == "test English" {
			if e.cache[b.ID].key.latinFontFamily != latinFam2 {
				t.Fatalf("cached latinFontFamily = %q, want %q", e.cache[b.ID].key.latinFontFamily, latinFam2)
			}
		}
	}

	// Editing and undo stay intact with script-split spans.
	focus(e, tt)
	e.SetSelection(0, 0)
	tt.Type("前缀 ")
	tt.Key(ui.Cmd, ui.KeyZ)
	if ExportMarkdown(e.Doc) != original {
		t.Fatalf("latin split disrupted edit/undo: got %q, want %q", ExportMarkdown(e.Doc), original)
	}
}

func TestExportHTMLPageIsolatesLatinSegments(t *testing.T) {
	doc := ImportMarkdown("测试 English 123 中文 `code` <kbd>Ctrl</kbd>\n")
	page := ExportHTMLPage(doc, HTMLTheme{LatinFont: true})
	if !strings.Contains(page, `测试 <span class="arcmd-latin">English 123</span> 中文 `) {
		t.Fatalf("expected isolated Latin span in exported HTML page, got: %s", page)
	}
	if strings.Contains(page, `<code><span class="arcmd-latin">`) || strings.Contains(page, `<kbd><span class="arcmd-latin">`) {
		t.Fatalf("code or kbd must not be wrapped with arcmd-latin: %s", page)
	}
	// Clipboard HTML and LatinFont=false must stay clean.
	if plain := ExportHTML(doc); strings.Contains(plain, "arcmd-latin") {
		t.Fatalf("clipboard HTML unexpectedly contains arcmd-latin: %s", plain)
	}
	if noLatin := ExportHTMLPage(doc, HTMLTheme{LatinFont: false}); strings.Contains(noLatin, "arcmd-latin") {
		t.Fatalf("ExportHTMLPage without LatinFont unexpectedly contains arcmd-latin: %s", noLatin)
	}
}

func TestBodyLatinFontRenderIsolatesNonLatinPixels(t *testing.T) {
	const (
		bodyName  = "ArcMDTestBodyRegular"
		latinName = "ArcMDTestLatinBold"
	)
	if err := ui.RegisterFont(goregular.TTF, bodyName); err != nil {
		t.Fatalf("register body font: %v", err)
	}
	if err := ui.RegisterFont(gobold.TTF, latinName); err != nil {
		t.Fatalf("register latin font: %v", err)
	}

	renderDoc := func(md, fontFam, latinFam string) []byte {
		ed := FromDocument(ImportMarkdown(md))
		img := ui.Render(func() {
			c := ui.Current()
			View(ed, Options{
				Width:           360,
				Theme:           c.Theme(),
				FontFamily:      fontFam,
				LatinFontFamily: latinFam,
			})
		}, 360, 140, 1)
		return img.Pix
	}

	bodyChain := `"` + bodyName + `", system-ui`
	latinChain := `"` + latinName + `", "` + bodyName + `", system-ui`

	// Both fonts contain Cyrillic 'Ж' and Latin 'Z'. Adding latinName as the
	// body Latin font must change 'Z' pixels while leaving 'Ж' pixels identical.
	nonLatinBodyOnly := renderDoc("ЖЖЖЖЖ\n", bodyChain, "")
	nonLatinWithLatin := renderDoc("ЖЖЖЖЖ\n", bodyChain, latinChain)
	if !bytes.Equal(nonLatinBodyOnly, nonLatinWithLatin) {
		t.Fatal("non-Latin body text pixels changed when a non-Latin-capable LatinFontFamily was configured")
	}

	latinBodyOnly := renderDoc("ZZZZZ\n", bodyChain, "")
	latinWithLatin := renderDoc("ZZZZZ\n", bodyChain, latinChain)
	if bytes.Equal(latinBodyOnly, latinWithLatin) {
		t.Fatal("Latin body text pixels did not change when LatinFontFamily was configured")
	}
}

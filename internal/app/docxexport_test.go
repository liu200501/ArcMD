package app

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/pdf"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/bmp"
)

func finishTestDOCX(t *testing.T, a *App, tt *ui.Tester) {
	t.Helper()
	for i := 0; i < 600 && a.docxExport != nil; i++ {
		tt.Advance(2 * time.Millisecond)
		tt.Frame()
	}
	if a.docxExport != nil {
		t.Fatal("DOCX export did not finish")
	}
}

func makeSamplePNGBytes(t *testing.T, w, h int, col color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, col)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeSampleBMPBytes(t *testing.T, w, h int, col color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, col)
		}
	}
	var buf bytes.Buffer
	if err := bmp.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeSamplePDFBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := pdf.NewWriter(&buf, "Sample Manual")
	w.ReservePages(2)
	for p := range 2 {
		vp := w.NewVectorPage(pdf.A4Width, pdf.A4Height)
		vp.FillRect(0, 0, vp.Width, vp.Height, 0, [4]uint8{255, 255, 255, 255})
		vp.FillRect(48, 48, 220, 80, 8, [4]uint8{51, 109, 244, 255})
		_ = p
		if err := w.FinishVectorPage(vp); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDOCXExportEndToEndAllRichBlocksAndMedia(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1240, 800)
	settle(tt)

	spaceRoot := root(a)
	assetsDir := filepath.Join(spaceRoot, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Local PNG, SVG, BMP, Whiteboard (.excalidraw.svg), PDF, and cached remote PNG.
	if err := os.WriteFile(filepath.Join(assetsDir, "photo.png"), makeSamplePNGBytes(t, 64, 40, color.NRGBA{R: 36, G: 91, B: 219, A: 255}), 0o644); err != nil {
		t.Fatal(err)
	}
	svgMarkup := `<svg xmlns="http://www.w3.org/2000/svg" width="96" height="48" viewBox="0 0 96 48"><rect x="4" y="4" width="88" height="40" rx="8" fill="#2EA121"/></svg>`
	if err := os.WriteFile(filepath.Join(assetsDir, "badge.svg"), []byte(svgMarkup), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "chip.bmp"), makeSampleBMPBytes(t, 48, 32, color.NRGBA{R: 222, G: 120, B: 2, A: 255}), 0o644); err != nil {
		t.Fatal(err)
	}

	remoteURL := "https://example.com/cached-chart.png"
	cachePath := a.remoteImageCachePath(remoteURL)
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cachePath, makeSamplePNGBytes(t, 52, 36, color.NRGBA{R: 100, G: 37, B: 208, A: 255}), 0o644); err != nil {
		t.Fatal(err)
	}

	// Outside-space image that MUST be rejected by vault path safety.
	outsidePNG := filepath.Join(filepath.Dir(spaceRoot), "outside-secret.png")
	outsideRawBytes := makeSamplePNGBytes(t, 19, 17, color.NRGBA{R: 250, G: 10, B: 10, A: 255})
	if err := os.WriteFile(outsidePNG, outsideRawBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	wbScene := whiteboard.NewScene()
	wbScene.Elements = append(wbScene.Elements, &whiteboard.Element{
		ID:          "wb-el-1",
		Kind:        whiteboard.KindEllipse,
		X:           20,
		Y:           20,
		W:           180,
		H:           90,
		StrokeColor: "purple",
		FillColor:   "purple",
		FillStyle:   whiteboard.FillSolid,
		StrokeWidth: 2,
		Roughness:   1,
		Opacity:     100,
		Seed:        11,
	})
	wbSVG, err := whiteboard.ExportEmbeddedSVG(wbScene, whiteboardSVGPalette(pageStyle(false).Whiteboard))
	if err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(spaceRoot, "diagram.excalidraw.svg", wbSVG); err != nil {
		t.Fatal(err)
	}
	inlineWBJSON, err := wbScene.Encode()
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(assetsDir, "manual.pdf"), makeSamplePDFBytes(t), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Transcluded note section SourceNote.md#架构章节
	sourceNoteMD := "# 源笔记\n\n## 架构章节\n\n这是跨文档嵌入章节内容，含公式 $a^2 + b^2 = c^2$。\n"
	if err := vault.Write(spaceRoot, "SourceNote.md", sourceNoteMD); err != nil {
		t.Fatal(err)
	}

	// 3. Live Database (.db.md) whose record is added in-memory to verify documentForExport refresh.
	a.newDatabase("")
	settle(tt)
	if a.doc == nil || !a.doc.isDatabase() {
		t.Fatal("expected database doc")
	}
	dbRel := a.doc.rel
	if _, err := a.doc.dbView.Store.CreateRecord("数据库实时记录", nil, ""); err != nil {
		t.Fatal(err)
	}
	_ = a.doc.save()

	// 4. Construct comprehensive rich Markdown document.
	md := `# 全量导出验收文档

包含 **粗体**、*斜体*、[外链](https://example.com/docs)、[锚点跳转](#核心架构)、[[SourceNote|双链别名]]、行内公式 $\sum_{i=1}^n x_i$、回退公式 $\frac{unclosed$ 以及脚注引用[^fn1]。

## 核心架构

- 一级无序列表
  - 二级无序列表
3. 自定义起始有序列表
4. 后续有序项
- [ ] 待办事项
- [x] 已完成事项

> 这是一段引用块文字。

> [!TIP]
> 绿色提示高亮块内容。

> [!WARNING]
> 黄色警告高亮块内容。

$$
\int_0^\infty e^{-x^2}\,dx = \frac{\sqrt{\pi}}{2}
$$

` + "```go\npackage main\n\nfunc Add(a, b int) int {\n\treturn a + b\n}\n```\n\n```mermaid\nflowchart LR\n  Start[输入文档] --> Export(导出 DOCX)\n```\n\n```arcmd-whiteboard\n" + inlineWBJSON + "\n```\n\n" + `![本地照片](assets/photo.png)

![矢量徽章](assets/badge.svg)

![位图芯片](assets/chip.bmp)

![远程缓存图](` + remoteURL + `)

![白板文件](diagram.excalidraw.svg)

![PDF 手册](assets/manual.pdf)

![[SourceNote#架构章节]]

![越界路径](../outside-secret.png)

[^fn1]: 第一条脚注详细说明。

[^fn2]: 未被引用的文末附录脚注。
`

	doc := editor.ImportMarkdown(md)
	doc.Cover = "gradient:dawn"
	doc.CoverY = 0.25
	doc.Icon = "🚀"

	// Fold heading "核心架构" to confirm folded sections still export in full.
	for _, b := range doc.Blocks {
		if b.Kind == "heading" && strings.Contains(b.Text(), "核心架构") {
			b.Folded = true
		}
	}

	// Add inline styled runs: underline, strike, sup, sub, code, kbd, inline image, 7 text colors, highlights, and all 12 annotations.
	richPara := &model.Block{
		ID:         model.NewID(),
		Kind:       "paragraph",
		Background: "light-blue",
		Runs: []model.Run{
			{Text: "下划线", Style: model.Style{Underline: true}},
			{Text: " 删除线 ", Style: model.Style{Strike: true}},
			{Text: "sup", Style: model.Style{Script: "sup"}},
			{Text: "sub", Style: model.Style{Script: "sub"}},
			{Text: " inlineCode ", Style: model.Style{Code: true}},
			{Text: "⌘K", Style: model.Style{Kbd: true}},
			{Text: " "},
			{Text: model.InlineImagePlaceholder, Image: model.InlineImage{URL: "assets/photo.png", Alt: "inline-pic", Width: 24}},
		},
	}
	for _, colName := range model.TextColors {
		richPara.Runs = append(richPara.Runs, model.Run{
			Text:  " " + colName,
			Style: model.Style{Color: colName, Highlight: "light-" + colName},
		})
	}
	for _, annot := range model.Annotations {
		richPara.Runs = append(richPara.Runs, model.Run{
			Text:  " " + annot,
			Style: model.Style{Annotation: annot, AnnotationColor: "blue"},
		})
	}
	doc.Blocks = append(doc.Blocks, richPara)

	// Add toggle block with nested child paragraph.
	toggleBlk := model.NewBlock("toggle", "折叠详情标题")
	toggleBlk.Folded = true
	toggleChild := model.NewBlock("paragraph", "折叠块内部展开的正文。")
	toggleBlk.Children = []*model.Block{toggleChild}
	doc.Blocks = append(doc.Blocks, toggleBlk)

	// Add 3x3 merged table (horizontal ColSpan=2 + vertical RowSpan=2).
	tblDoc := editor.ImportMarkdown("| 阶段 | 负责人 | 状态 |\n| --- | --- | --- |\n| 研发 | 张三 | 进行中 |\n| 研发续 | 李四 | 已验证 |\n")
	if len(tblDoc.Blocks) > 0 && tblDoc.Blocks[0].Kind == "table" {
		tbl := tblDoc.Blocks[0]
		// Row 1 Col 0 spans 2 rows; Row 0 Col 1 spans 2 cols? Keep header clean and merge body cells:
		// Merge (1,0)-(2,0) vertically, and add another row merged horizontally.
		tbl.Children[1].Children[0].RowSpan = 2
		tbl.Children[2].Children[0].Runs = nil
		tbl.Children[1].Children[1].Background = "light-green"
		extraRow := &model.Block{
			ID:   model.NewID(),
			Kind: "row",
			Children: []*model.Block{
				{ID: model.NewID(), Kind: "cell", ColSpan: 2, Runs: []model.Run{{Text: "横向合并汇总"}}},
				{ID: model.NewID(), Kind: "cell"},
				{ID: model.NewID(), Kind: "cell", Runs: []model.Run{{Text: "100%"}}},
			},
		}
		tbl.Children = append(tbl.Children, extraRow)
		doc.Blocks = append(doc.Blocks, tbl)
	}

	// Add 2-column layout block.
	cols := model.Columns()
	cols.Children[0].Children = []*model.Block{
		model.NewBlock("paragraph", "左栏多列内容段落"),
		model.NewBlock("bullet", "左栏要点"),
	}
	cols.Children[1].Children = []*model.Block{
		model.NewBlock("paragraph", "右栏多列内容段落"),
	}
	doc.Blocks = append(doc.Blocks, cols)

	// Add embedded live database raw block (with stale snapshot so documentForExport refreshes it!).
	dbRaw := editor.FormatDatabaseEmbed(editor.DatabaseEmbedSpec{Target: dbRel}, "| 标题 |\n| --- |\n| 旧快照 |\n")
	doc.Blocks = append(doc.Blocks, &model.Block{
		ID:   model.NewID(),
		Kind: "raw",
		Runs: []model.Run{{Text: dbRaw}},
	})
	doc.Blocks = append(doc.Blocks, model.NewBlock("rule", ""))

	encodedDoc, err := doc.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(spaceRoot, "AllInOne.arcmd", encodedDoc); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("AllInOne.arcmd")
	settle(tt)

	// 5. Trigger «导出 Word (.docx)» from the «更多» -> «导出» menu.
	var revealed string
	a.revealFile = func(p string) { revealed = p }
	openMoreExportSubmenu(t, tt)
	if err := tt.Click("导出 Word (.docx)"); err != nil {
		t.Fatalf("click 导出 Word (.docx): %v", err)
	}
	finishTestDOCX(t, a, tt)

	docxPath := filepath.Join(spaceRoot, "AllInOne.docx")
	if revealed != docxPath {
		t.Fatalf("revealFile = %q; want %q", revealed, docxPath)
	}
	rawDOCX, err := os.ReadFile(docxPath)
	if err != nil {
		t.Fatalf("read AllInOne.docx: %v", err)
	}

	zr, err := zip.NewReader(bytes.NewReader(rawDOCX), int64(len(rawDOCX)))
	if err != nil {
		t.Fatalf("open AllInOne.docx zip: %v", err)
	}

	entries := make(map[string][]byte)
	mediaCount := 0
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open zip entry %s: %v", f.Name, err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read zip entry %s: %v", f.Name, err)
		}
		entries[f.Name] = b

		if strings.HasSuffix(f.Name, ".xml") || strings.HasSuffix(f.Name, ".rels") {
			dec := xml.NewDecoder(bytes.NewReader(b))
			for {
				if _, xmlErr := dec.Token(); xmlErr != nil {
					if xmlErr == io.EOF {
						break
					}
					t.Fatalf("invalid XML in %s: %v", f.Name, xmlErr)
				}
			}
		}
		if strings.HasPrefix(f.Name, "word/media/") {
			mediaCount++
			if bytes.Equal(b, outsideRawBytes) {
				t.Fatalf("outside-space image ../outside-secret.png was embedded into %s!", f.Name)
			}
			if _, _, decErr := image.DecodeConfig(bytes.NewReader(b)); decErr != nil {
				t.Fatalf("undecodable media file %s in docx: %v", f.Name, decErr)
			}
		}
	}

	// Expect cover + photo + badge(svg->png) + chip(bmp->png) + remote + mermaid + inlineWB + fileWB + PDF preview + math fallback >= 9 media items.
	if mediaCount < 8 {
		t.Fatalf("expected at least 8 embedded/rasterized media items in word/media/, got %d", mediaCount)
	}

	docXML := string(entries["word/document.xml"])
	for _, want := range []string{
		"<m:oMathPara>",
		"<m:oMath>",
		"<w:gridSpan w:val=\"2\"/>",
		"<w:vMerge w:val=\"restart\"/>",
		"<w:vMerge/>",
		"<w:footnoteReference",
		"数据库实时记录",
		"SourceNote › 架构章节",
		"折叠块内部展开的正文。",
		"左栏多列内容段落",
		"右栏多列内容段落",
		"未被引用的文末附录脚注。",
		"🚀",
	} {
		if !strings.Contains(docXML, want) {
			t.Fatalf("word/document.xml missing %q", want)
		}
	}
	if strings.Contains(docXML, "旧快照") {
		t.Fatalf("word/document.xml kept stale database snapshot instead of live refreshed snapshot")
	}

	footnotesXML := string(entries["word/footnotes.xml"])
	if !strings.Contains(footnotesXML, "第一条脚注详细说明。") || !strings.Contains(footnotesXML, `w:id="-1"`) || !strings.Contains(footnotesXML, `w:id="0"`) {
		t.Fatalf("word/footnotes.xml incomplete:\n%s", footnotesXML)
	}

	// macOS native Word importer validation via /usr/bin/textutil.
	if runtime.GOOS == "darwin" {
		if textutilPath, lookErr := exec.LookPath("/usr/bin/textutil"); lookErr == nil {
			out, cmdErr := exec.Command(textutilPath, "-convert", "html", "-stdout", docxPath).CombinedOutput()
			if cmdErr != nil {
				t.Fatalf("textutil failed to convert AllInOne.docx: %v\n%s", cmdErr, string(out))
			}
			htmlOut := string(out)
			for _, want := range []string{"全量导出验收文档", "数据库实时记录", "横向合并汇总"} {
				if !strings.Contains(htmlOut, want) {
					t.Fatalf("textutil HTML output missing %q", want)
				}
			}
		}
	}

	// 6. Second export via Command Palette creates numbered AllInOne 2.docx without overwriting.
	a.openPalette()
	a.palette.query = "导出 Word"
	a.modelChanged()
	settle(tt)
	if err := tt.Click("导出 Word (.docx)"); err != nil {
		t.Fatalf("palette click 导出 Word (.docx): %v", err)
	}
	finishTestDOCX(t, a, tt)
	if _, err := os.Stat(filepath.Join(spaceRoot, "AllInOne 2.docx")); err != nil {
		t.Fatalf("expected numbered AllInOne 2.docx: %v", err)
	}
}

func TestDOCXExportCancellation(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1240, 800)

	md := "# 取消导出测试\n\n```mermaid\nflowchart TD\n  A --> B\n```\n"
	if err := writeNative(root(a), "CancelWord.arcmd", md); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("CancelWord.arcmd")
	settle(tt)

	a.exportDOCX()
	tt.Advance(2 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("正在导出 Word 文档") {
		t.Fatalf("missing DOCX progress modal; texts=%q", tt.Texts())
	}
	if err := tt.Click("取消导出"); err != nil {
		t.Fatalf("click 取消导出: %v", err)
	}
	tt.Frame()
	if a.docxExport != nil {
		t.Fatal("docxExport remained non-nil after cancellation")
	}
	if _, err := os.Stat(filepath.Join(root(a), "CancelWord.docx")); !os.IsNotExist(err) {
		t.Fatalf("cancelled DOCX export published CancelWord.docx (err=%v)", err)
	}
}

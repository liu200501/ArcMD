package editor

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestMermaidExportMenu(t *testing.T) {
	for _, locked := range []bool{false, true} {
		e, tt := newTester("Before\n\n" + flowMermaidMD + "\n\n" + seqMermaidMD)
		var requests []MermaidExport
		e.ReadOnly = locked
		changeOptions(e, func(o *Options) { o.ExportMermaid = func(r MermaidExport) { requests = append(requests, r) } })
		tt.Frame()
		rev := e.Revision()
		id := e.rows[2].leaf.Block.ID
		d := *e.indexedDecoration(e.decorationIDs[id])
		bounds, _ := tt.Find("文档")
		click := func(r ui.Rect) {
			pt := ui.Point{X: bounds.X + r.X + r.W/2, Y: bounds.Y + r.Y + r.H/2}
			tt.MoveTo(pt)
			tt.Frame()
			tt.ClickAt(pt)
			tt.Advance(250 * time.Millisecond)
		}
		open := func() {
			t.Helper()
			click(mermaidExportButton(d))
			if !tt.HasText("导出 SVG…") {
				t.Fatalf("menu missing locked=%v open=%q, %q", locked, e.mermaidMenu, tt.Texts())
			}
		}
		choose := func(item string) {
			t.Helper()
			if err := tt.Click(item); err != nil {
				t.Fatalf("choose %s: %v; %q", item, err, tt.Texts())
			}
			tt.Advance(250 * time.Millisecond)
		}
		open()
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if e.mermaidMenu != "" || len(requests) != 0 {
			t.Fatal("escape must cancel")
		}
		open()
		choose("复制为 PNG 图片")
		if len(requests) != 1 || !requests[0].Copy || requests[0].diagram.Kind != "sequence" || requests[0].scale != 2 {
			t.Fatalf("wrong clipboard request: %d", len(requests))
		}
		open()
		choose("PNG 倍率")
		choose("3×")
		open()
		choose("图片背景")
		choose("透明")
		open()
		choose("导出 PNG…")
		open()
		choose("导出 SVG…")
		if len(requests) != 3 || requests[1].scale != 3 || requests[1].background != "透明" || requests[1].Copy || !requests[2].SVG {
			t.Fatalf("wrong export requests count=%d scale=%d bg=%s", len(requests), e.mermaidScale, e.mermaidBackground)
		}
		tt.RightClickAt(ui.Point{X: bounds.X + d.rect.X + d.rect.W/2, Y: bounds.Y + d.rect.Y + 32})
		tt.Advance(250 * time.Millisecond)
		choose("导出图表")
		choose("导出 SVG…")
		if len(requests) != 4 || !requests[3].SVG || requests[3].diagram.Kind != "sequence" {
			t.Fatal("context menu targeted the wrong diagram")
		}
		click(mermaidCopyButton(d))
		if e.copiedID != id || len(requests) != 4 || e.Revision() != rev || e.mermaidEditing != "" || e.sourcePreview.selected {
			t.Fatal("export changed source or intercepted copy")
		}
	}
}

func TestMermaidExportBackground(t *testing.T) {
	e, _ := newTester(flowMermaidMD)
	r := MermaidExport{diagram: *e.rows[0].mermaid, scale: 1}
	th := ui.DarkTheme()
	img, err := r.Raster(th, Page{})
	if err != nil || img.RGBAAt(0, 0).A != 255 {
		t.Fatal("missing background", err)
	}
	r.background = "透明"
	r.scale = 3
	alpha, err := r.Raster(th, Page{})
	if err != nil {
		t.Fatal(err)
	}
	if alpha.RGBAAt(0, 0).A != 0 || alpha.Bounds().Dx() != 3*img.Bounds().Dx() || alpha.Bounds().Dy() != 3*img.Bounds().Dy() {
		t.Fatalf("bad transparent PNG %v %v corner=%v", img.Bounds(), alpha.Bounds(), alpha.RGBAAt(0, 0))
	}
	if svg := r.Vector(th, Page{}); !bytes.Contains(svg, []byte("Begin")) || bytes.Contains(svg, []byte(`<rect x="0" y="0"`)) {
		t.Fatalf("bad SVG: %s", svg)
	}
	r.diagram.H = 2100
	tall, err := r.Raster(th, Page{})
	if err != nil || tall.Bounds().Dy() != 6372 {
		t.Fatal("standalone export inherited the DOCX limit", err)
	}
	r.diagram.H = 20000
	if _, err := r.Raster(th, Page{}); err == nil {
		t.Fatal("oversized allocation allowed")
	}
}

package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func hoverMermaidExport(t *testing.T, a *App, tt *ui.Tester) ui.Point {
	t.Helper()
	const src = "# 发布流程\n\n```mermaid\nflowchart LR\n    A[提交代码] --> B{自动测试}\n    B -->|通过| C[发布版本]\n    B -. 修改 .-> A\n```\n\n发布前请确认测试结果。\n"
	if err := vault.Write(root(a), "发布流程.md", src); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("发布流程.md")
	settle(tt)
	bounds, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing surface")
	}
	ed := a.doc.ed
	r, ok := ed.BlockRect(ed.Doc.Blocks[1].ID)
	if !ok {
		t.Fatal("missing diagram")
	}
	pt := ui.Point{X: bounds.X + r.X + r.W - 18, Y: bounds.Y + r.Y + 17}
	tt.MoveTo(pt)
	settle(tt)
	return pt
}

func TestMermaidExportActions(t *testing.T) {
	a, tt := newTestApp(t)
	pt := hoverMermaidExport(t, a, tt)
	rev := a.doc.ed.Revision()
	dir := t.TempDir()
	var path string
	a.saveImageDialog = func(name string, done func(string)) { path = filepath.Join(dir, name); done(path) }
	choose := func(action string) {
		t.Helper()
		tt.MoveTo(pt)
		tt.Frame()
		tt.ClickAt(pt)
		tt.Advance(250 * time.Millisecond)
		if err := tt.Click(action); err != nil {
			t.Fatalf("%s: %v, %q", action, err, tt.Texts())
		}
		settle(tt)
	}
	choose("复制为 PNG 图片")
	clip, err := tt.ClipboardData().Read(transfer.PNG)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := png.Decode(bytes.NewReader(clip)); err != nil {
		t.Fatal(err)
	}
	choose("导出 PNG…")
	data, err := os.ReadFile(path)
	if err != nil || filepath.Ext(path) != ".png" || !bytes.Equal(data, clip) {
		t.Fatalf("unexpected PNG %s %v", path, err)
	}
	choose("导出 SVG…")
	data, err = os.ReadFile(path)
	if err != nil || filepath.Ext(path) != ".svg" || !bytes.HasPrefix(data, []byte("<svg ")) || !bytes.Contains(data, []byte("提交代码")) {
		t.Fatalf("unexpected SVG %s %v", path, err)
	}
	if a.doc.ed.Revision() != rev {
		t.Fatal("export edited document")
	}
}

func TestMermaidExportSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render the diagram menu")
	for _, name := range []string{"light", "dark", "narrow"} {
		a, tt := newTestApp(t)
		tt.Resize(1030, 610)
		if name == "dark" {
			tt.SetDark(true)
		}
		if name == "narrow" {
			tt.Resize(710, 515)
		}
		pt := hoverMermaidExport(t, a, tt)
		savePNG(t, filepath.Join(dir, "mermaid-hover-"+name+".png"), tt)
		tt.ClickAt(pt)
		settle(tt)
		if err := tt.Click("图片背景"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		savePNG(t, filepath.Join(dir, "mermaid-menu-"+name+".png"), tt)
	}
}

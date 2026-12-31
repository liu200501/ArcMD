package app

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

func TestGlassContextMenuSnapshot(t *testing.T) {
	dir := os.Getenv("ARCMD_SNAPSHOT")
	if dir == "" {
		t.Skip("set ARCMD_SNAPSHOT to a directory to render screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	source := strings.Join([]string{
		`# Welcome to ArcMD`,
		``,
		`ArcMD is a calm place for writing, in the spirit of Arc and Zen. Documents save directly as standard Markdown files, so any editor, Git or sync tool works on the same folder.`,
		``,
		`- **Spaces** keep separate worlds apart: each is a folder of local documents with its own color.`,
		`- **The command bar** finds documents and runs commands anytime.`,
		``,
		`<p style="background-color:#ECE2FE" data-bg="purple">Plugins and AI powers work when you want them, while core stays small and crisp.</p>`,
		``,
		`## Next Steps`,
		``,
		`Right-click anywhere on the page to format text, tint the active block, toggle bookmarks, or insert rich elements.`,
	}, "\n")

	for _, tc := range []struct {
		name   string
		dark   bool
		preset string
		sub    bool
	}{
		{"dark", true, "", false},
		{"dark-sub", true, "", true},
		{"light", false, "", false},
		{"warm", false, "warm", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.Resize(1120, 760)
			if tc.dark {
				tt.SetDark(true)
			}
			tt.Frame()
			if tc.preset != "" {
				a.setPaperPreset(tc.preset)
			}
			if err := vault.Write(root(a), "GlassMenu.md", source); err != nil {
				t.Fatal(err)
			}
			a.open("GlassMenu.md")
			settle(tt)
			focusDocument(a, tt)

			// Select "Plugins and AI" inside the tinted purple paragraph.
			ed := a.doc.ed
			target := ed.Doc.Blocks[4]
			leaf, ok := ed.Engine.LeafByID(target.ID)
			if !ok {
				t.Fatalf("missing leaf for block %q", target.ID)
			}
			ed.SetSelection(leaf.Start, leaf.Start+ui.UTF16Len("Plugins and AI"))
			tt.Frame()
			docBounds, ok := tt.Find("文档")
			if !ok {
				t.Fatal("missing 文档 surface")
			}
			r, _, ok := ed.BoundsForRange(ui.TextInputRange{Start: leaf.Start + 4, End: leaf.Start + 4})
			if !ok {
				t.Fatal("missing selection bounds")
			}
			clickX := docBounds.X + r.X + 40
			clickY := docBounds.Y - ed.Scroll.Y() + r.Y + r.H/2
			tt.RightClickAt(ui.Point{X: clickX, Y: clickY})
			settle(tt)
			if tc.sub {
				if err := tt.Click("插入元素"); err != nil {
					t.Fatalf("open 插入元素 submenu: %v", err)
				}
				settle(tt)
			} else {
				// Hover "复制" so the Liquid Glass accent capsule highlight is visible in snapshots.
				if rowBounds, ok := tt.Find("复制"); ok {
					tt.MoveTo(ui.Point{X: rowBounds.X + rowBounds.W/2, Y: rowBounds.Y + rowBounds.H/2})
					settle(tt)
				}
			}
			f, err := os.Create(filepath.Join(dir, "glass-contextmenu-"+tc.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		})
	}

	// App-wide Liquid Glass menu snapshots: sidebar document menu (light/dark),
	// favorites tile menu (dark), and toolbar "更多" dropdown (light).
	for _, tc := range []struct {
		name string
		dark bool
		open func(t *testing.T, a *App, tt *ui.Tester)
	}{
		{
			name: "sidebar-dark",
			dark: true,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				if err := tt.RightClick("Ideas"); err != nil {
					t.Fatalf("right-click Ideas: %v", err)
				}
				settle(tt)
				if r, ok := tt.Find("重命名…"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
			},
		},
		{
			name: "sidebar-light",
			dark: false,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				if err := tt.RightClick("Ideas"); err != nil {
					t.Fatalf("right-click Ideas: %v", err)
				}
				settle(tt)
				if r, ok := tt.Find("移到文件夹"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
			},
		},
		{
			name: "favorites-dark",
			dark: true,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				if err := tt.RightClick("Welcome"); err != nil {
					t.Fatalf("right-click Welcome favorite: %v", err)
				}
				settle(tt)
				if r, ok := tt.Find("从收藏中移除"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
			},
		},
		{
			name: "more-light",
			dark: false,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				if err := tt.Click("更多"); err != nil {
					t.Fatalf("click 更多: %v", err)
				}
				settle(tt)
				if r, ok := tt.Find("导出"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
			},
		},
		{
			name: "danger-light",
			dark: false,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				if err := tt.RightClick("Ideas"); err != nil {
					t.Fatalf("right-click Ideas: %v", err)
				}
				settle(tt)
				if r, ok := tt.Find("移到废纸篓"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
			},
		},
		{
			name: "danger-dark",
			dark: true,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				if err := tt.RightClick("Ideas"); err != nil {
					t.Fatalf("right-click Ideas: %v", err)
				}
				settle(tt)
				if r, ok := tt.Find("移到废纸篓"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
			},
		},
		{
			name: "textinput-light",
			dark: false,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				a.openPalette()
				a.palette.query = "Liquid Glass"
				a.modelChanged()
				settle(tt)
				if r, ok := tt.Find("命令栏"); ok {
					tt.RightClickAt(ui.Point{X: r.X + 28, Y: r.Y + r.H/2})
					settle(tt)
				}
				if r, ok := tt.Find("全选"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
			},
		},
		{
			name: "textinput-dark",
			dark: true,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				a.openPalette()
				a.palette.query = "Liquid Glass"
				a.modelChanged()
				settle(tt)
				if r, ok := tt.Find("命令栏"); ok {
					tt.RightClickAt(ui.Point{X: r.X + 28, Y: r.Y + r.H/2})
					settle(tt)
				}
				if r, ok := tt.Find("全选"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
			},
		},
		{
			name: "whiteboard-light",
			dark: false,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				a.newWhiteboard("")
				a.renaming = ""
				settle(tt)
				if r, ok := tt.Find("白板画布"); ok {
					tt.RightClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				} else {
					tt.RightClickAt(ui.Point{X: 620, Y: 340})
					settle(tt)
				}
				if r, ok := tt.Find("重置缩放"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
			},
		},
		{
			name: "rename-light",
			dark: false,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				if err := tt.RightClick("Ideas"); err != nil {
					t.Fatalf("right-click Ideas: %v", err)
				}
				settle(tt)
				if r, ok := tt.Find("重命名…"); ok {
					tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
				if r, ok := tt.Find("名称"); ok {
					tt.RightClickAt(ui.Point{X: r.X + 24, Y: r.Y + r.H/2})
					settle(tt)
				}
				if r, ok := tt.Find("全选"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
			},
		},
		{
			name: "wordcount-light",
			dark: false,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				for _, txt := range tt.Texts() {
					if strings.HasSuffix(txt, " 字") {
						if err := tt.Click(txt); err != nil {
							t.Fatalf("click %q: %v", txt, err)
						}
						settle(tt)
						break
					}
				}
				if r, ok := tt.Find("字数目标"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
			},
		},
		{
			name: "nested-cellcolor-light",
			dark: false,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				if err := vault.Write(root(a), "TableShot.md", "# Table\n\n| A | B |\n| --- | --- |\n| Cell 1 | Cell 2 |\n"); err != nil {
					t.Fatal(err)
				}
				a.open("TableShot.md")
				settle(tt)
				focusDocument(a, tt)
				ed := a.doc.ed
				for i := 0; i < ed.Engine.LeafCount(); i++ {
					leaf := ed.Engine.LeafAtIndex(i)
					if leaf.Block != nil && leaf.Block.Kind == "cell" && leaf.Block.Text() == "Cell 1" {
						ed.SetSelection(leaf.Start, leaf.Start)
						break
					}
				}
				settle(tt)
				if err := tt.Click("格式"); err != nil {
					t.Fatalf("click 格式: %v", err)
				}
				settle(tt)
				if r, ok := tt.Find("表格"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
				if r, ok := tt.Find("单元格背景颜色"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
			},
		},
		{
			name: "source-readonly-dark",
			dark: true,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				a.toggleSource()
				a.doc.ed.SetReadOnly(true)
				settle(tt)
				if r, ok := tt.Find("Markdown 源码编辑器"); ok {
					tt.RightClickAt(ui.Point{X: r.X + 64, Y: r.Y + 48})
					settle(tt)
				}
				if r, ok := tt.Find("全选"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
			},
		},
		{
			name: "selection-bar-turn-light",
			dark: false,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				focusDocument(a, tt)
				ed := a.doc.ed
				leaves := ed.Doc.Leaves()
				for _, lf := range leaves {
					if lf.Block != nil && lf.Block.Kind == "paragraph" && lf.End > lf.Start+3 {
						ed.SetSelection(lf.Start, lf.Start+4)
						break
					}
				}
				settle(tt)
				if err := tt.Click("转换为"); err != nil {
					t.Fatalf("click 转换为: %v", err)
				}
				settle(tt)
				if r, ok := tt.Find("二级标题"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
			},
		},
		{
			name: "slash-light",
			dark: false,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				focusDocument(a, tt)
				ed := a.doc.ed
				ed.SetSelection(ed.Len(), ed.Len())
				tt.Key(0, ui.KeyEnter)
				tt.Type("/")
				settle(tt)
				// Step down past the 2×6 quick-insert strip onto 表格 so both the top icon
				// strip and the Liquid Glass sliding accent pill on a tinted row are visible.
				tt.Key(0, ui.KeyDown)
				tt.Key(0, ui.KeyDown)
				settle(tt)
			},
		},
		{
			name: "slash-sub-light",
			dark: false,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				focusDocument(a, tt)
				ed := a.doc.ed
				ed.SetSelection(ed.Len(), ed.Len())
				tt.Key(0, ui.KeyEnter)
				tt.Type("/")
				settle(tt)
				if r, ok := tt.Find("媒体与文档"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
				if r, ok := tt.Find("PDF 文档"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
			},
		},
		{
			name: "slash-dark",
			dark: true,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				focusDocument(a, tt)
				ed := a.doc.ed
				ed.SetSelection(ed.Len(), ed.Len())
				tt.Key(0, ui.KeyEnter)
				tt.Type("/")
				settle(tt)
				// Select the 2nd quick-strip button (二级标题) so the accent capsule inside the strip is visible.
				tt.Key(0, ui.KeyRight)
				settle(tt)
			},
		},
		{
			name: "slash-sub-dark",
			dark: true,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				focusDocument(a, tt)
				ed := a.doc.ed
				ed.SetSelection(ed.Len(), ed.Len())
				tt.Key(0, ui.KeyEnter)
				tt.Type("/")
				settle(tt)
				if r, ok := tt.Find("图表与白板"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
				if r, ok := tt.Find("流程图"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
			},
		},
		{
			name: "slash-filtered-dark",
			dark: true,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				focusDocument(a, tt)
				ed := a.doc.ed
				ed.SetSelection(ed.Len(), ed.Len())
				tt.Key(0, ui.KeyEnter)
				tt.Type("/图")
				settle(tt)
			},
		},
		{
			name: "blockmenu-dark",
			dark: true,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				focusDocument(a, tt)
				ed := a.doc.ed
				if len(ed.Doc.Blocks) > 1 {
					ed.OpenBlockMenu(ed.Doc.Blocks[1].ID, "indent")
				}
				settle(tt)
				if r, ok := tt.Find("居中对齐"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
			},
		},
		{
			name: "blockmenu-danger-light",
			dark: false,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				focusDocument(a, tt)
				ed := a.doc.ed
				if len(ed.Doc.Blocks) > 1 {
					ed.OpenBlockMenu(ed.Doc.Blocks[1].ID, "")
				}
				settle(tt)
				if r, ok := tt.Find("删除"); ok {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					settle(tt)
				}
			},
		},
		{
			name: "wiki-complete-dark",
			dark: true,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				focusDocument(a, tt)
				ed := a.doc.ed
				ed.SetSelection(ed.Len(), ed.Len())
				tt.Key(0, ui.KeyEnter)
				tt.Type("[[")
				settle(tt)
			},
		},
		{
			name: "mention-complete-light",
			dark: false,
			open: func(t *testing.T, a *App, tt *ui.Tester) {
				focusDocument(a, tt)
				ed := a.doc.ed
				ed.SetSelection(ed.Len(), ed.Len())
				tt.Key(0, ui.KeyEnter)
				tt.Type("@")
				settle(tt)
				tt.Key(0, ui.KeyDown)
				settle(tt)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.Resize(1120, 760)
			if tc.dark {
				tt.SetDark(true)
			}
			settle(tt)
			tc.open(t, a, tt)
			f, err := os.Create(filepath.Join(dir, "glass-menu-"+tc.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

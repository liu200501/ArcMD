package editor

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func clickImageControl(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatalf("click %s: %v, %v", name, err, tt.Texts())
	}
	tt.Frame()
}

func hoverSourceImage(t *testing.T, tt *ui.Tester, name string) ui.Point {
	t.Helper()
	r, ok := tt.Find("查看图片：" + name)
	if !ok {
		t.Fatalf("no image %s", name)
	}
	center := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.MoveTo(center)
	tt.Frame()
	return center
}

func copyImagePathFromMenu(t *testing.T, tt *ui.Tester, center ui.Point, label, want string) {
	t.Helper()
	if _, visible := tt.Find(label); visible || tt.HasText(want) {
		t.Fatal("hover exposed an address over the image", tt.Texts())
	}
	tt.RightClickAt(center)
	if err := choosePopoverItem(tt, "复制更多", label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != want {
		t.Fatalf("copied %q, want %q", got, want)
	}
}

func TestImageSourceEditAndUndo(t *testing.T) {
	const md = "![[assets/雪🌙.png|🌳 风景|320]]\n\n![[assets/雪🌙.png|320]]\n"
	e, tt := imageTester(md, 800, testZoomImage(480, 240), nil, nil)
	defer tt.Close()
	id := e.Doc.Blocks[0].ID
	center := hoverSourceImage(t, tt, "雪🌙.png")
	copyImagePathFromMenu(t, tt, center, "复制相对路径", "assets/雪🌙.png")
	hoverSourceImage(t, tt, "雪🌙.png")
	clickImageControl(t, tt, "编辑图片源码")
	if !tt.Focused("图片源码") {
		t.Fatalf("no focus: %+v %v", e.imageSource, tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != "assets/雪🌙.png" {
		t.Fatalf("selection %q", tt.Clipboard())
	}
	tt.Type("assets/新图.png")
	clickImageControl(t, tt, "复制链接")
	if got := tt.Clipboard(); got != "assets/新图.png" {
		t.Fatalf("copied Obsidian path %q", got)
	}
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	if got := e.rows[0].picture.name; got != "新图.png" || !tt.Focused("图片源码") {
		t.Fatalf("preview %q %+v, %v", got, e.imageSource, tt.Texts())
	}
	if e.CanUndo() || ExportMarkdown(e.Committed()) != md {
		t.Fatalf("preview leaked: %q", ExportMarkdown(e.Committed()))
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	want := strings.Replace(md, "雪🌙", "新图", 1)
	if e.imageSource != nil || ExportMarkdown(e.Doc) != want || e.Doc.Blocks[0].ID != id {
		t.Fatalf("got %q, draft %+v", ExportMarkdown(e.Doc), e.imageSource)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if e.CanUndo() || ExportMarkdown(e.Doc) != md {
		t.Fatalf("undo %q", ExportMarkdown(e.Doc))
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	tt.Frame()
	if ExportMarkdown(e.Doc) != want {
		t.Fatalf("redo %q", ExportMarkdown(e.Doc))
	}
}

func TestImageSourceRepairAndCancel(t *testing.T) {
	const src = "![📌 旧图](<assets/broken file.png>)\n\n正文\n"
	e := New(src)
	good := testZoomImage(300, 200)
	tt := ui.NewTester(func() {
		View(e, Options{Width: 340, Theme: ui.Current().Theme(), LoadImage: func(src string) ImageResource {
			if src == "ok.png" {
				return good
			}
			return ImageResource{Problem: ImageMissing, Local: true}
		}})
	}, 340, 600)
	defer tt.Close()
	tt.Frame()
	clickImageControl(t, tt, "编辑图片源码")
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != "assets/broken file.png" {
		t.Fatalf("selected %q", tt.Clipboard())
	}
	tt.Type("ok.png")
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !e.rows[0].picture.resource.HasVisual() {
		t.Fatalf("no preview %+v", e.imageSource)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if e.imageSource != nil || e.CanUndo() || ExportMarkdown(e.Doc) != src || e.rows[0].picture.resource.HasVisual() {
		t.Fatal("escape did not restore original")
	}
	clickImageControl(t, tt, "编辑图片源码")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("![unfinished](")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if e.imageSource == nil || e.CanUndo() || !tt.HasText("请输入有效的图片引用") {
		t.Fatal("bad syntax accepted", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("![[ok.png|新说明|160]]")
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if abs32(e.rows[0].picture.bounds.W-160) > .001 {
		t.Fatal("preview width", e.rows[0].picture.bounds)
	}
	clickImageControl(t, tt, "确定")
	got := ExportMarkdown(e.Doc)
	if got != "![[ok.png|新说明|160]]\n\n正文\n" {
		t.Fatalf("%q", got)
	}
	b := ImportMarkdown(got).Blocks[0]
	if b.Text() != "新说明" || b.URL != "ok.png" || b.ImageWidth != 160 {
		t.Fatalf("%+v", b)
	}
}

func TestImageSourceReadonlyAndStale(t *testing.T) {
	const url = "https://example.com/a/very/long/path/to/a-picture.png?size=800"
	e, tt := imageTester("![]("+url+")", 720, testZoomImage(300, 150), nil, nil)
	defer tt.Close()
	hoverSourceImage(t, tt, "a-picture.png")
	clickImageControl(t, tt, "编辑图片源码")
	tt.Type("changed.png")
	e.SetReadOnly(true)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	center := hoverSourceImage(t, tt, "a-picture.png")
	if _, ok := tt.Find("编辑图片源码"); ok || e.imageSource != nil || e.CanUndo() {
		t.Fatal("readonly draft")
	}
	copyImagePathFromMenu(t, tt, center, "复制图片链接", url)
	e.SetReadOnly(false)
	tt.Frame()
	hoverSourceImage(t, tt, "a-picture.png")
	clickImageControl(t, tt, "编辑图片源码")
	draft := e.imageSource
	e.ReplaceImage(e.Doc.Blocks[0].ID, url, "another.png")
	e.applyImageSource(draft, "![](stale.png)")
	if e.Doc.Blocks[0].URL != "another.png" {
		t.Fatal("stale draft overwrote replacement")
	}
}

func TestImageSourceOccurrenceAndSyntax(t *testing.T) {
	for _, s := range []string{"", "![](javascript:alert(1))", "![[a.pdf]]", "![[doc#heading]]", "![](a.png) extra", "![](a.png)\n![](b.png)", "![](a.png)![](b.png)"} {
		if got := parseImageSource(s); got != nil {
			t.Errorf("accepted %q", s)
		}
	}
	for _, md := range []string{"![[a.png]]\n![[a.png]]\n正文\n", "![图](a.png \"title\")\n\n![图](a.png \"title\")\n", "![[a.png]]\r\n\r\n![[a.png]]\r\n"} {
		e := New(md)
		id := e.Doc.Blocks[1].ID
		e.editImageSource(id)
		d := e.imageSource
		e.applyImageSource(d, strings.Replace(d.initial, "a.png", "b.png", 1))
		at := strings.LastIndex(md, "a.png")
		if got := ExportMarkdown(e.Doc); got != md[:at]+"b.png"+md[at+5:] {
			t.Errorf("%q -> %q (%+v)", md, got, d)
		}
	}
}

func TestImageSourceCopyLinkAndCancel(t *testing.T) {
	const original = "https://example.org/photo.png?size=720&v=2"
	const md = "![说明](" + original + " \"标题\")\n"
	e, tt := imageTester(md, 740, testZoomImage(360, 200), nil, nil)
	defer tt.Close()
	hoverSourceImage(t, tt, "photo.png")
	clickImageControl(t, tt, "编辑图片源码")
	clickImageControl(t, tt, "复制链接")
	if got := tt.Clipboard(); got != original {
		t.Fatalf("copied %q, want URL only", got)
	}
	const edited = "https://example.org/another.png?size=480&v=3"
	tt.Type(edited)
	// Copy before the debounced preview has loaded.
	clickImageControl(t, tt, "复制链接")
	if got := tt.Clipboard(); got != edited || !tt.Focused("图片源码") {
		t.Fatalf("copy current draft: %q", got)
	}
	clickImageControl(t, tt, "取消")
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if e.imageSource != nil || e.CanUndo() || ExportMarkdown(e.Doc) != md {
		t.Fatal("cancel changed the original image")
	}
}

func TestImageSourceNoChangesAndClickOutside(t *testing.T) {
	const md = "![图](old.png)\n\nAfter\n"
	e, tt := imageTester(md, 740, testZoomImage(360, 200), nil, nil)
	defer tt.Close()
	hoverSourceImage(t, tt, "old.png")
	clickImageControl(t, tt, "编辑图片源码")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if e.CanUndo() || e.imageSource != nil {
		t.Fatal("unchanged input wrote to document")
	}
	hoverSourceImage(t, tt, "old.png")
	clickImageControl(t, tt, "编辑图片源码")
	tt.Type("new.png")
	clickImageControl(t, tt, "复制链接")
	if tt.Clipboard() != "new.png" || !tt.Focused("图片源码") {
		t.Fatal("copy stole focus or changed draft", tt.Clipboard())
	}
	tt.ClickAt(ui.Point{X: 20, Y: 30})
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if e.CanUndo() || e.imageSource != nil || ExportMarkdown(e.Doc) != md {
		t.Fatal("outside click committed draft")
	}
}

func TestImageSourcePreservesHTMLDimensions(t *testing.T) {
	for _, raw := range []string{`<img src="old.png" alt="图" width="300" height="200" align="right">`, `<p align="center"><img src="old.png" alt="图" width="300" height="200"></p>`} {
		e := New(raw)
		b := e.Doc.Blocks[0]
		e.editImageSource(b.ID)
		d := e.imageSource
		if d == nil {
			t.Fatalf("not an image: %q", raw)
		}
		before := b.Clone()
		before.URL = "new.png"
		e.applyImageSource(d, strings.Replace(d.initial, "old.png", "new.png", 1))
		if !sameBlockSemantics(before, e.Doc.Blocks[0]) || !sameBlockSemantics(before, ImportMarkdown(ExportMarkdown(e.Doc)).Blocks[0]) {
			t.Errorf("%q -> %q", raw, ExportMarkdown(e.Doc))
		}
	}
}

func TestImageSourcePreviewCoalescesRequests(t *testing.T) {
	e := New("![](old.png)")
	var loads []string
	res := testZoomImage(360, 180)
	tt := ui.NewTester(func() {
		View(e, Options{Width: 720, Theme: ui.Current().Theme(), LoadImage: func(url string) ImageResource {
			loads = append(loads, url)
			if strings.HasPrefix(url, "https://") {
				return ImageResource{Loading: true}
			}
			return res
		}})
	}, 720, 600)
	defer tt.Close()
	tt.Frame()
	hoverSourceImage(t, tt, "old.png")
	clickImageControl(t, tt, "编辑图片源码")
	tt.Type("https://example.org/a")
	tt.Advance(60 * time.Millisecond)
	tt.Type(".png")
	tt.Advance(240 * time.Millisecond)
	tt.Frame()
	if len(loads) != 2 || loads[1] != "https://example.org/a.png" || !tt.Focused("图片源码") {
		t.Fatalf("loads %q, focus %v", loads, tt.Focused("图片源码"))
	}
	tt.Key(0, ui.KeyEscape)
	e.InvalidateImage(loads[1])
	tt.Frame()
	if e.CanUndo() || e.rows[0].picture.name != "old.png" || !e.rows[0].picture.resource.HasVisual() {
		t.Fatal("stale load replaced original after cancellation")
	}
}

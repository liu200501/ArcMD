package editor

import (
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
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

func TestImageSourceContextMenuEditActions(t *testing.T) {
	const md = "![图](old.png)\n\n![另一张](other.png)\n"
	e, tt := imageTester(md, 740, testZoomImage(360, 200), nil, nil)
	defer tt.Close()
	tt.SetLocale("en")
	tt.Frame()

	hoverSourceImage(t, tt, "old.png")
	clickImageControl(t, tt, "编辑图片源码")
	if e.imageSource == nil || !tt.Focused("图片源码") {
		t.Fatalf("expected source input focused, draft=%+v", e.imageSource)
	}

	// Copy selected URL via right-click menu.
	if err := tt.RightClick("图片源码"); err != nil {
		t.Fatalf("right-click input for copy: %v", err)
	}
	if err := tt.Click("Copy"); err != nil {
		t.Fatalf("click Copy: %v, texts=%v", err, tt.Texts())
	}
	tt.Frame()
	if e.imageSource == nil || !tt.Focused("图片源码") || tt.Clipboard() != "old.png" {
		t.Fatalf("copy via context menu failed: draft=%+v focused=%v clip=%q", e.imageSource, tt.Focused("图片源码"), tt.Clipboard())
	}

	// Paste a replacement URL via right-click menu without closing the bar.
	tt.SetClipboard("pasted.png")
	if err := tt.RightClick("图片源码"); err != nil {
		t.Fatalf("right-click input for paste: %v", err)
	}
	if err := tt.Click("Paste"); err != nil {
		t.Fatalf("click Paste: %v, texts=%v", err, tt.Texts())
	}
	tt.Frame()
	if e.imageSource == nil || !tt.Focused("图片源码") {
		t.Fatalf("paste closed source bar: draft=%+v focused=%v", e.imageSource, tt.Focused("图片源码"))
	}

	// Select All then Cut via right-click menu.
	if err := tt.RightClick("图片源码"); err != nil {
		t.Fatalf("right-click input for select all: %v", err)
	}
	if err := tt.Click("Select All"); err != nil {
		t.Fatalf("click Select All: %v, texts=%v", err, tt.Texts())
	}
	tt.Frame()
	if e.imageSource == nil {
		t.Fatal("select all closed source bar")
	}
	if err := tt.RightClick("图片源码"); err != nil {
		t.Fatalf("right-click input for cut: %v", err)
	}
	if err := tt.Click("Cut"); err != nil {
		t.Fatalf("click Cut: %v, texts=%v", err, tt.Texts())
	}
	tt.Frame()
	if e.imageSource == nil || !e.imageSource.invalid || tt.Clipboard() != "![图](pasted.png)" {
		t.Fatalf("cut via context menu failed: draft=%+v clip=%q", e.imageSource, tt.Clipboard())
	}

	// Paste the cut source back and commit.
	if err := tt.RightClick("图片源码"); err != nil {
		t.Fatalf("right-click input for restore paste: %v", err)
	}
	if err := tt.Click("Paste"); err != nil {
		t.Fatalf("click Paste (restore): %v", err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if e.imageSource != nil || e.Doc.Blocks[0].URL != "pasted.png" {
		t.Fatalf("commit after context-menu paste failed: url=%q draft=%+v", e.Doc.Blocks[0].URL, e.imageSource)
	}

	// Escape from the input menu resets the guard so a subsequent outside click still closes the bar.
	hoverSourceImage(t, tt, "pasted.png")
	clickImageControl(t, tt, "编辑图片源码")
	if err := tt.RightClick("图片源码"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if e.imageSource == nil {
		t.Fatal("escape from input menu should keep source bar open")
	}
	tt.ClickAt(ui.Point{X: 12, Y: 12})
	tt.Frame()
	if e.imageSource != nil {
		t.Fatal("outside click after closing input menu should dismiss source bar")
	}

	// Right-clicking another image while the source bar is open dismisses the bar even though another popover menu opens.
	hoverSourceImage(t, tt, "pasted.png")
	clickImageControl(t, tt, "编辑图片源码")
	otherRect, ok := tt.Find("查看图片：other.png")
	if !ok {
		t.Fatal("second image not found")
	}
	tt.RightClickAt(ui.Point{X: otherRect.X + otherRect.W/2, Y: otherRect.Y + otherRect.H/2})
	tt.Frame()
	if e.imageSource != nil {
		t.Fatal("right-clicking another image should dismiss the active source bar")
	}
}

func TestBrokenImageCardControlsAndContextMenu(t *testing.T) {
	t.Run("aligned controls and context menu", func(t *testing.T) {
		for _, withActions := range []bool{true, false} {
			e := New("![缺失图](assets/missing.png)\n")
			opts := Options{
				Width:     380,
				LoadImage: func(string) ImageResource { return ImageResource{Problem: ImageMissing, Local: true} },
			}
			if withActions {
				opts.ReplaceImage = func(string, string) {}
				opts.RevealImage = func(string) {}
			}
			tt := ui.NewTester(func() {
				o := opts
				o.Theme = ui.Current().Theme()
				View(e, o)
			}, 380, 420)
			tt.Frame()

			srcRect, ok := tt.Find("编辑图片源码")
			if !ok {
				tt.Close()
				t.Fatalf("withActions=%v: missing source edit button", withActions)
			}
			pathRect, ok := tt.Find("复制相对路径")
			if !ok {
				tt.Close()
				t.Fatalf("withActions=%v: missing path copy button", withActions)
			}
			if abs32(srcRect.H-pathRect.H) > 0.5 || abs32(srcRect.Y-pathRect.Y) > 0.5 {
				tt.Close()
				t.Fatalf("withActions=%v: misaligned broken card controls: source=%+v path=%+v", withActions, srcRect, pathRect)
			}

			cardLabel := i18n.T("无法显示图片：") + "missing.png。缺失图。" + ImageMissing.text()
			cardRect, ok := tt.Find(cardLabel)
			if !ok {
				tt.Close()
				t.Fatalf("withActions=%v: missing broken card status box %q in %v", withActions, cardLabel, tt.Texts())
			}
			tt.RightClickAt(ui.Point{X: cardRect.X + 20, Y: cardRect.Y + 20})
			tt.Frame()
			if err := tt.Click("编辑图片源码"); err != nil {
				tt.Close()
				t.Fatalf("withActions=%v: broken card context menu missing 编辑图片源码: %v, texts=%v", withActions, err, tt.Texts())
			}
			tt.Frame()
			if e.imageSource == nil || !tt.Focused("图片源码") {
				tt.Close()
				t.Fatalf("withActions=%v: context menu did not open image source editor", withActions)
			}

			// Readonly mode hides 编辑图片源码 in the broken card's context menu.
			e.SetReadOnly(true)
			tt.Frame()
			tt.RightClickAt(ui.Point{X: cardRect.X + 20, Y: cardRect.Y + 20})
			tt.Frame()
			if _, visible := tt.Find("编辑图片源码"); visible {
				tt.Close()
				t.Fatalf("withActions=%v: readonly broken card context menu exposed 编辑图片源码", withActions)
			}
			tt.Close()
		}
	})

	t.Run("empty src omits path button", func(t *testing.T) {
		e := New("")
		e.Doc.Blocks = []*document.Block{{ID: document.NewID(), Kind: "image", URL: "", Runs: []document.Run{{Text: "空路径图"}}}}
		tt := ui.NewTester(func() {
			View(e, Options{
				Width:     380,
				Theme:     ui.Current().Theme(),
				LoadImage: func(string) ImageResource { return ImageResource{Problem: ImageMissing, Local: true} },
			})
		}, 380, 320)
		defer tt.Close()
		tt.Frame()
		if _, ok := tt.Find("编辑图片源码"); !ok {
			t.Fatal("expected 编辑图片源码 button for empty-src broken card")
		}
		for _, label := range []string{"复制相对路径", "复制路径", "复制图片链接"} {
			if _, ok := tt.Find(label); ok {
				t.Fatalf("unexpected path button %q rendered for empty src", label)
			}
		}
	})
}

func TestImageSourceInImageRow(t *testing.T) {
	const md = `<div class="arcmd-columns" style="display:flex;gap:24px">

<div class="arcmd-column" style="flex:1;min-width:0">

![[left.png|左图]]

</div>

<div class="arcmd-column" style="flex:1;min-width:0">

![[right.png|右图]]

</div>

</div>
`
	e, tt := imageTester(md, 760, testZoomImage(400, 260), nil, nil)
	defer tt.Close()
	if !document.IsImageRow(e.Doc.Blocks[0]) {
		t.Fatalf("expected image row, got %+v", e.Doc.Blocks[0])
	}
	rightBlk := e.Doc.Blocks[0].Children[1].Children[0]
	beforeIdx := e.rowIDs[rightBlk.ID]
	beforeBounds := e.indexedRow(beforeIdx).picture.bounds

	// Locate preserves Obsidian syntax inside an image row instead of falling back to HTML.
	e.editImageSource(rightBlk.ID)
	tt.Frame()
	if e.imageSource == nil || e.imageSource.initial != "![[right.png|右图]]" {
		t.Fatalf("image row initial = %+v, want ![[right.png|右图]]", e.imageSource)
	}

	// Entering a width/alignment in an image row must not break full-column equal-height layout in preview or after commit.
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("![[new-right.png|新右图|200]]")
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	if e.imageSource == nil || e.imageSource.preview == nil {
		t.Fatal("missing preview in image row")
	}
	if e.imageSource.preview.ImageWidth != 0 || e.imageSource.preview.ImageHeight != 0 || e.imageSource.preview.Align != "" {
		t.Fatalf("image row preview retained placement: %+v", e.imageSource.preview)
	}
	previewBounds := e.indexedRow(e.rowIDs[rightBlk.ID]).picture.bounds
	if abs32(previewBounds.W-beforeBounds.W) > 1 {
		t.Fatalf("image row preview width changed from %.1f to %.1f", beforeBounds.W, previewBounds.W)
	}

	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if rightBlk.URL != "new-right.png" || rightBlk.Text() != "新右图" || rightBlk.ImageWidth != 0 || rightBlk.ImageHeight != 0 || rightBlk.Align != "" {
		t.Fatalf("image row commit retained placement: %+v", rightBlk)
	}
	exported := ExportMarkdown(e.Doc)
	if !strings.Contains(exported, "![[left.png|左图]]") || !strings.Contains(exported, "![[new-right.png|新右图]]") {
		t.Fatalf("image row commit rewrote untouched sibling or failed to normalize width: %q", exported)
	}
	reloaded := ImportMarkdown(exported)
	reloadedRight := reloaded.Blocks[0].Children[1].Children[0]
	if reloadedRight.URL != "new-right.png" || reloadedRight.ImageWidth != 0 || reloadedRight.ImageHeight != 0 || reloadedRight.Align != "" {
		t.Fatalf("reloaded image row retained placement: %+v, md=%q", reloadedRight, exported)
	}

	// HTML width/align is also stripped inside an image row without rewriting the untouched sibling column.
	e.editImageSource(rightBlk.ID)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(`<img src="html-right.png" alt="HTML图" width="180" height="120" align="right">`)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if rightBlk.URL != "html-right.png" || rightBlk.ImageWidth != 0 || rightBlk.ImageHeight != 0 || rightBlk.Align != "" {
		t.Fatalf("HTML image row commit retained placement: %+v", rightBlk)
	}
	if got := ExportMarkdown(e.Doc); !strings.Contains(got, "![[left.png|左图]]") {
		t.Fatalf("HTML image row commit rewrote untouched left column: %q", got)
	}

	e2 := New(md)
	r2 := e2.Doc.Blocks[0].Children[1].Children[0]
	e2.editImageSource(r2.ID)
	e2.applyImageSource(e2.imageSource, "![[kept.png|保留语法]]")
	if got := ExportMarkdown(e2.Doc); !strings.Contains(got, "![[kept.png|保留语法]]") {
		t.Fatalf("clean Obsidian edit inside image row did not preserve syntax: %q", got)
	}
}

func TestImageSourceInToggleAndIndentedBlock(t *testing.T) {
	t.Run("toggle preserves Obsidian syntax and preview indent", func(t *testing.T) {
		const md = "<details open>\n<summary>详情</summary>\n\n![[a.png|示意图|320]]\n\n</details>\n"
		e, tt := imageTester(md, 760, testZoomImage(400, 220), nil, nil)
		defer tt.Close()
		img := e.Doc.Blocks[0].Children[0]
		if img.Kind != "image" || img.Indent != 0 {
			t.Fatalf("unexpected toggle image block: %+v", img)
		}
		beforeX := e.indexedRow(e.rowIDs[img.ID]).picture.bounds.X

		e.editImageSource(img.ID)
		tt.Frame()
		if e.imageSource == nil || e.imageSource.initial != "![[a.png|示意图|320]]" {
			t.Fatalf("toggle image initial = %+v, want ![[a.png|示意图|320]]", e.imageSource)
		}

		// Replace with plain markdown image: preview must keep toggle child alignment instead of jumping left and snapping back on Enter.
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type("![](new.png)")
		tt.Advance(220 * time.Millisecond)
		tt.Frame()
		if e.imageSource == nil || e.imageSource.preview == nil || e.imageSource.preview.Indent != 0 {
			t.Fatalf("toggle image preview unexpected indent: %+v", e.imageSource)
		}
		previewX := e.indexedRow(e.rowIDs[img.ID]).picture.bounds.X
		if abs32(previewX-beforeX) > 0.5 {
			t.Fatalf("toggle image preview jumped horizontally: before=%.1f preview=%.1f", beforeX, previewX)
		}

		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		afterX := e.indexedRow(e.rowIDs[img.ID]).picture.bounds.X
		if img.Indent != 0 || img.URL != "new.png" || abs32(afterX-previewX) > 0.5 {
			t.Fatalf("toggle image commit mismatch: block=%+v previewX=%.1f afterX=%.1f", img, previewX, afterX)
		}
		if got := ExportMarkdown(e.Doc); !strings.Contains(got, "<details open>") || !strings.Contains(got, "![](new.png)") {
			t.Fatalf("unexpected exported toggle markdown: %q", got)
		}

		// Replacing only the URL in Obsidian syntax preserves the original Obsidian markup inside <details>.
		e2 := New(md)
		b2 := e2.Doc.Blocks[0].Children[0]
		e2.editImageSource(b2.ID)
		e2.applyImageSource(e2.imageSource, "![[b.png|示意图|320]]")
		want := strings.Replace(md, "a.png", "b.png", 1)
		if got := ExportMarkdown(e2.Doc); got != want {
			t.Fatalf("toggle Obsidian edit got %q, want %q", got, want)
		}
	})

	t.Run("standalone indented image after details stays outside details", func(t *testing.T) {
		const md = "<details open>\n<summary>详情</summary>\n\n![[inside.png|折叠块内]]\n\n</details>\n\n" +
			`<p style="margin-left:24px" data-indent="1"><img src="a.png" alt="缩进图"></p>` + "\n"
		e, tt := imageTester(md, 760, testZoomImage(400, 220), nil, nil)
		defer tt.Close()
		img := e.Doc.Blocks[1]
		if img.Kind != "image" || img.Indent != 1 {
			t.Fatalf("expected standalone indented image after details, got %+v", img)
		}
		beforeX := e.indexedRow(e.rowIDs[img.ID]).picture.bounds.X

		e.editImageSource(img.ID)
		tt.Frame()
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type("![](new.png)")
		tt.Advance(220 * time.Millisecond)
		tt.Frame()
		previewX := e.indexedRow(e.rowIDs[img.ID]).picture.bounds.X
		if e.imageSource.preview.Indent != 1 || abs32(previewX-beforeX) > 0.5 {
			t.Fatalf("indented image preview jumped: indent=%d beforeX=%.1f previewX=%.1f", e.imageSource.preview.Indent, beforeX, previewX)
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		afterX := e.indexedRow(e.rowIDs[img.ID]).picture.bounds.X
		if img.Indent != 1 || img.URL != "new.png" || abs32(afterX-previewX) > 0.5 {
			t.Fatalf("indented image commit mismatch: indent=%d url=%q previewX=%.1f afterX=%.1f", img.Indent, img.URL, previewX, afterX)
		}
		got := ExportMarkdown(e.Doc)
		closeIdx := strings.Index(got, "</details>")
		newIdx := strings.Index(got, "new.png")
		if closeIdx < 0 || newIdx < 0 || newIdx < closeIdx || !strings.Contains(got, "![[inside.png|折叠块内]]") {
			t.Fatalf("standalone indented image was pulled into details or corrupted sibling: %q", got)
		}
	})

	t.Run("canonical HTML edits inside or after details keep details boundary intact", func(t *testing.T) {
		const md = "<details open>\n<summary>详情</summary>\n\n![[inside.png|折叠块内]]\n\n</details>\n\n" +
			`<p style="margin-left:24px" data-indent="1"><img src="a.png" alt="独立缩进图"></p>` + "\n"

		// Case 1: editing the image inside <details> to canonical HTML must not pull the following standalone indented image into <details>.
		e1 := New(md)
		inside := e1.Doc.Blocks[0].Children[0]
		e1.editImageSource(inside.ID)
		e1.applyImageSource(e1.imageSource, `<img src="orange.png" alt="更新图" width="260">`)
		got1 := ExportMarkdown(e1.Doc)
		close1 := strings.Index(got1, "</details>")
		outer1 := strings.Index(got1, `<p style="margin-left:24px" data-indent="1"><img src="a.png" alt="独立缩进图"></p>`)
		if close1 < 0 || outer1 < 0 || outer1 < close1 || !strings.Contains(got1[:close1], `<img src="orange.png" alt="更新图" width="260">`) {
			t.Fatalf("canonical HTML edit inside details corrupted outer indented image: %q", got1)
		}

		// Case 2: replacing only the URL in the standalone indented image's default canonical <p ...> keeps it outside </details>.
		e2 := New(md)
		outer := e2.Doc.Blocks[1]
		e2.editImageSource(outer.ID)
		e2.applyImageSource(e2.imageSource, strings.Replace(e2.imageSource.initial, "a.png", "green.png", 1))
		got2 := ExportMarkdown(e2.Doc)
		close2 := strings.Index(got2, "</details>")
		green2 := strings.Index(got2, `<p style="margin-left:24px" data-indent="1"><img src="green.png" alt="独立缩进图"></p>`)
		if close2 < 0 || green2 < 0 || green2 < close2 || !strings.Contains(got2[:close2], "![[inside.png|折叠块内]]") {
			t.Fatalf("URL-only edit on standalone indented image pulled it into details: %q", got2)
		}
	})
}

func TestImageSourceNarrowColumnErrorNoOverflow(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage(prev) })

	const md = `<div class="arcmd-columns" style="display:flex;gap:24px">

<div class="arcmd-column" style="flex:1;min-width:0">

![[a.png]]

</div>

<div class="arcmd-column" style="flex:1;min-width:0">

![[b.png]]

</div>

<div class="arcmd-column" style="flex:1;min-width:0">

![[c.png]]

</div>

</div>
`
	e, tt := imageTester(md, 540, testZoomImage(300, 200), nil, nil)
	defer tt.Close()
	mid := e.Doc.Blocks[0].Children[1].Children[0]
	e.editImageSource(mid.ID)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("![](")
	tt.Frame()

	errText := i18n.T("请输入有效的图片引用")
	errRect, ok := tt.Find(errText)
	if !ok {
		t.Fatalf("error hint %q not found in %v", errText, tt.Texts())
	}
	colRect := e.indexedRow(e.rowIDs[mid.ID]).rect
	if errRect.W > colRect.W+0.5 || errRect.X+errRect.W > colRect.X+colRect.W+0.5 {
		t.Fatalf("narrow column error hint overflowed column: err=%+v col=%+v", errRect, colRect)
	}
}

func TestImageSourceRightClickOtherImageOpensContextMenu(t *testing.T) {
	const md = "![图A](assets/top.png)\n\n![图B](assets/bottom.png)\n\n![缺失](assets/broken.png)\n"
	good := testZoomImage(240, 100)
	e := New(md)
	var replaced []string
	tt := ui.NewTester(func() {
		View(e, Options{
			Width:  720,
			Column: 600,
			Theme:  ui.Current().Theme(),
			LoadImage: func(u string) ImageResource {
				if u == "assets/broken.png" {
					return ImageResource{Problem: ImageMissing, Local: true}
				}
				return good
			},
			ReplaceImage: func(id, u string) { replaced = append(replaced, id+":"+u) },
		})
	}, 720, 820)
	defer tt.Close()
	tt.Frame()

	// 1. Open image A's source bar (pushes image B down by 44px), then right-click image B.
	hoverSourceImage(t, tt, "top.png")
	clickImageControl(t, tt, "编辑图片源码")
	if e.imageSource == nil || e.imageSource.id != e.Doc.Blocks[0].ID {
		t.Fatalf("expected source bar on top image, got %+v", e.imageSource)
	}
	bottomRect, ok := tt.Find("查看图片：bottom.png")
	if !ok {
		t.Fatal("missing bottom image control")
	}
	tt.RightClickAt(ui.Point{X: bottomRect.X + bottomRect.W/2, Y: bottomRect.Y + bottomRect.H/2})
	tt.Advance(20 * time.Millisecond)
	tt.Frame()
	if e.imageSource != nil {
		t.Fatalf("expected top image source bar to close, got %+v", e.imageSource)
	}
	if !tt.HasText("大小与对齐") || !tt.HasText("删除") {
		t.Fatalf("expected bottom image context menu to stay open after source bar closed; texts=%v", tt.Texts())
	}
	// Clicking an item in the opened menu should act on image B (e.g. open B's source bar).
	if err := choosePopoverItem(tt, "编辑图片源码"); err != nil {
		t.Fatalf("click 编辑图片源码 from bottom menu: %v", err)
	}
	tt.Advance(20 * time.Millisecond)
	tt.Frame()
	if e.imageSource == nil || e.imageSource.id != e.Doc.Blocks[1].ID {
		t.Fatalf("expected source bar on bottom image, got %+v", e.imageSource)
	}

	// 2. While image B's source bar is open, right-click image A above it.
	topRect, ok := tt.Find("查看图片：top.png")
	if !ok {
		t.Fatal("missing top image control")
	}
	tt.RightClickAt(ui.Point{X: topRect.X + topRect.W/2, Y: topRect.Y + topRect.H/2})
	tt.Advance(20 * time.Millisecond)
	tt.Frame()
	if e.imageSource != nil {
		t.Fatalf("expected bottom image source bar to close, got %+v", e.imageSource)
	}
	if !tt.HasText("大小与对齐") || !tt.HasText("删除") {
		t.Fatalf("expected top image context menu to stay open; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(20 * time.Millisecond)
	tt.Frame()

	// 3. While image A's source bar is open, right-click the broken image card below.
	hoverSourceImage(t, tt, "top.png")
	clickImageControl(t, tt, "编辑图片源码")
	if e.imageSource == nil || e.imageSource.id != e.Doc.Blocks[0].ID {
		t.Fatalf("expected source bar on top image, got %+v", e.imageSource)
	}
	brokenRect, ok := tt.Find("无法显示图片：broken.png。缺失。这个路径下没有文件。")
	if !ok {
		t.Fatalf("missing broken image status control; texts=%v", tt.Texts())
	}
	tt.RightClickAt(ui.Point{X: brokenRect.X + brokenRect.W/2, Y: brokenRect.Y + brokenRect.H/2})
	tt.Advance(20 * time.Millisecond)
	tt.Frame()
	if e.imageSource != nil {
		t.Fatalf("expected top image source bar to close on broken card right-click, got %+v", e.imageSource)
	}
	if !tt.HasText("重新选择图片…") || !tt.HasText("删除") {
		t.Fatalf("expected broken image context menu to stay open; texts=%v", tt.Texts())
	}
	if err := tt.Click("重新选择图片…"); err != nil {
		t.Fatalf("click 重新选择图片… from broken card menu: %v", err)
	}
	tt.Frame()
	if len(replaced) != 1 || replaced[0] != e.Doc.Blocks[2].ID+":assets/broken.png" {
		t.Fatalf("expected replace on broken image, got %v", replaced)
	}
}

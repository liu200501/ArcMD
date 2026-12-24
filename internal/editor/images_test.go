package editor

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/pdf"
	"github.com/Ciao1019/ArcMD/internal/pdfdoc"
	"github.com/egoist/mygo/ui"
)

func imageTester(markdown string, width int, resource ImageResource, choose func(string, string), reveal func(string)) (*Editor, *ui.Tester) {
	e := New(markdown)
	tt := ui.NewTester(func() {
		c := ui.Current()
		View(e, Options{Width: float32(width), Theme: c.Theme(),
			LoadImage: func(string) ImageResource { return resource }, ReplaceImage: choose, RevealImage: reveal})
	}, float32(width), 900)
	tt.Frame()
	return e, tt
}

func TestImageNaturalSizeAndAlignment(t *testing.T) {
	for _, width := range []int{320, 900} {
		for _, size := range []image.Point{{80, 60}, {1200, 600}, {480, 1600}} {
			t.Run(fmt.Sprintf("%d-%v", width, size), func(t *testing.T) {
				bitmap := ui.NewBitmap(image.NewRGBA(image.Rectangle{Max: size}))
				e, _ := imageTester("![说明](image.png)\n\nFollowing paragraph", width, ImageResource{Bitmap: bitmap}, nil, nil)
				r := e.rows[0]
				p := r.picture.bounds
				if math.Abs(float64(p.X-r.rect.X)) > .01 {
					t.Fatal("picture is not left-aligned by default", p, r.rect)
				}
				if p.W > r.rect.W || p.W > float32(size.X) || math.Abs(float64(p.W/p.H-float32(size.X)/float32(size.Y))) > .01 {
					t.Fatal("image is stretched, cropped, or enlarged", p)
				}
				if size.Y == 1600 && p.H <= 360 {
					t.Fatal("tall picture is still height-capped", p)
				}
				if e.rows[1].rect.Y < p.Y+p.H+18 {
					t.Fatal("picture overlaps following text")
				}
			})
		}
	}

	t.Run("explicit-center-right-and-caption", func(t *testing.T) {
		bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 120, 80)))
		e, tt := imageTester("![说明](image.png)", 900, ImageResource{Bitmap: bitmap}, nil, nil)
		id := e.Doc.Blocks[0].ID
		e.imageCaptionID = id
		e.ready = false
		tt.Frame()

		// Default left alignment: picture and caption both start at left edge.
		r := e.rows[0]
		if math.Abs(float64(r.picture.bounds.X-r.rect.X)) > .01 {
			t.Fatalf("default left bounds=%+v rect=%+v", r.picture.bounds, r.rect)
		}
		leftCaptionX := r.layout.Caret(0).X
		if leftCaptionX > 1 {
			t.Fatalf("default caption should be left-aligned, caretX=%v", leftCaptionX)
		}

		// Explicit center: picture and caption both centered.
		e.SetBlockAlign(id, "center")
		tt.Frame()
		r = e.rows[0]
		if math.Abs(float64(r.picture.bounds.X+r.picture.bounds.W/2-r.rect.X-r.rect.W/2)) > .01 {
			t.Fatalf("centered bounds=%+v rect=%+v", r.picture.bounds, r.rect)
		}
		centerCaptionX := r.layout.Caret(0).X
		if centerCaptionX <= leftCaptionX+10 {
			t.Fatalf("centered caption did not shift right: left=%v center=%v", leftCaptionX, centerCaptionX)
		}

		// Explicit right: picture flush right, caption right-aligned.
		e.SetBlockAlign(id, "right")
		tt.Frame()
		r = e.rows[0]
		if math.Abs(float64(r.picture.bounds.X+r.picture.bounds.W-(r.rect.X+r.rect.W))) > .01 {
			t.Fatalf("right bounds=%+v rect=%+v", r.picture.bounds, r.rect)
		}
		rightCaptionX := r.layout.Caret(0).X
		if rightCaptionX <= centerCaptionX+10 {
			t.Fatalf("right caption did not shift further right: center=%v right=%v", centerCaptionX, rightCaptionX)
		}

		// Engine.Align("left") normalizes image alignment back to "" so Markdown stays clean.
		e.Engine.FocusBlock(id)
		e.Engine.Align("left")
		tt.Frame()
		if e.Doc.Blocks[0].Align != "" {
			t.Fatalf("Engine.Align(left) on image got %q, want empty", e.Doc.Blocks[0].Align)
		}
		if got := strings.TrimSpace(ExportMarkdown(e.Doc)); got != "![说明](image.png)" {
			t.Fatalf("left-aligned image markdown = %q, want ![说明](image.png)", got)
		}
	})

	t.Run("broken-card-alignment", func(t *testing.T) {
		e, tt := imageTester("![说明](missing.png)", 900, ImageResource{Problem: ImageMissing, Local: true}, nil, nil)
		id := e.Doc.Blocks[0].ID
		r := e.rows[0]
		if math.Abs(float64(r.picture.bounds.X-r.rect.X)) > .01 {
			t.Fatalf("broken card should default left: bounds=%+v rect=%+v", r.picture.bounds, r.rect)
		}
		e.SetBlockAlign(id, "center")
		tt.Frame()
		r = e.rows[0]
		if math.Abs(float64(r.picture.bounds.X+r.picture.bounds.W/2-r.rect.X-r.rect.W/2)) > .01 {
			t.Fatalf("centered broken card bounds=%+v rect=%+v", r.picture.bounds, r.rect)
		}
	})
}

func TestMissingImageCardWrapsAndActionsWork(t *testing.T) {
	for _, width := range []int{320, 900} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			src := "../images/" + strings.Repeat("long-file-name-", 5) + ".png"
			var chosenID, chosenURL, revealed string
			e, tt := imageTester("!["+strings.Repeat("图片说明", 20)+"]("+src+")\n\nFollowing paragraph", width,
				ImageResource{Problem: ImageUnsupported, Local: true},
				func(id, url string) { chosenID, chosenURL = id, url }, func(url string) { revealed = url })
			f := e.rows[0].picture
			if f == nil || len(f.actions) != 2 {
				t.Fatal("missing card actions")
			}
			for _, action := range f.actions {
				r := action.bounds
				if r.X < f.bounds.X || r.X+r.W > f.bounds.X+f.bounds.W || r.Y+r.H > f.bounds.Y+f.bounds.H {
					t.Fatal("action overflow", r, f.bounds)
				}
			}
			if width == 320 && f.actions[0].bounds.Y == f.actions[1].bounds.Y {
				t.Fatal("narrow actions did not wrap")
			}
			if e.rows[1].rect.Y < f.bounds.Y+f.bounds.H+18 {
				t.Fatal("card overlaps following text")
			}
			if err := tt.Click("重新选择图片…"); err != nil {
				t.Fatal(err)
			}
			if chosenID != e.Doc.Blocks[0].ID || chosenURL != src {
				t.Fatal("choose targeted another image")
			}
			tt.Key(0, ui.KeyTab)
			if !tt.Focused("在文件夹中显示") {
				t.Fatal("image action is not keyboard reachable")
			}
			tt.Key(0, ui.KeyEnter)
			if revealed != src {
				t.Fatal("reveal did not run")
			}
		})
	}
}

func TestImagePreviewKeyboardAndEscape(t *testing.T) {
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1200, 1600)))
	e, tt := imageTester("![description](photo.png)", 900, ImageResource{Bitmap: bitmap, BitmapDark: bitmap, Local: true}, nil, nil)
	if err := tt.Click("查看图片：photo.png"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	if !e.imageViewer.open {
		t.Fatal("preview did not open")
	}
	if _, ok := tt.Find("放大图片"); !ok {
		t.Fatal("missing bottom bar zoom-in control")
	}
	if _, ok := tt.Find("旋转与翻转"); !ok {
		t.Fatal("missing bottom bar rotate/flip control")
	}
	if err := tt.Click("旋转与翻转"); err != nil {
		t.Fatalf("open rotate/flip bar failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("顺时针旋转 90°"); err != nil || e.imageViewer.rotation != 90 {
		t.Fatalf("rotate failed: err=%v rotation=%d", err, e.imageViewer.rotation)
	}
	if err := tt.Click("旋转与翻转"); err != nil {
		t.Fatalf("close rotate/flip bar failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("重置"); err != nil || e.imageViewer.rotation != 0 || e.imageViewer.zoom != 0 {
		t.Fatalf("reset failed: err=%v rotation=%d zoom=%v", err, e.imageViewer.rotation, e.imageViewer.zoom)
	}
	tt.Key(0, ui.KeyEscape)
	if e.imageViewer.open {
		t.Fatal("Escape did not close preview")
	}
	if e.imageViewer.bitmapDark != nil || e.imageViewer.gallery != nil || e.imageViewer.lightboxOpts.LoadImage != nil {
		t.Fatal("closed preview retained gallery resources")
	}
}

func TestGallerySkipsMissingAndRemoteDeferredPictures(t *testing.T) {
	e := New("![one](one.png)\n\n" + strings.Repeat("line\n\n", 110) +
		"![remote](https://example.com/remote.png)\n\n![missing](gone.png)\n\n![two](two.png)")
	bmp := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 100, 80)))
	loaded := false
	tt := ui.NewTester(func() {
		View(e, Options{
			Width: 900, Theme: ui.Current().Theme(),
			ProbeImage: func(src string) ImageResource {
				return ImageResource{Deferred: true, Local: !isRemoteHTTPImageURL(src), Width: 100, Height: 80}
			},
			LoadImage: func(src string) ImageResource {
				switch src {
				case "one.png":
				case "two.png":
					loaded = true
				case "gone.png":
					return ImageResource{Problem: ImageMissing, Local: true}
				default:
					t.Fatalf("unexpected network request for %s", src)
				}
				return ImageResource{Bitmap: bmp, Local: true, Width: 100, Height: 80}
			},
		})
	}, 900, 760)
	tt.Frame()
	if err := tt.Click("查看图片：one.png"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	if !e.imageViewer.open || loaded {
		t.Fatal("opening the gallery should leave offscreen pictures unloaded")
	}
	if err := tt.Click("下一张"); err != nil {
		t.Fatal(err)
	}
	if !loaded || e.imageViewer.name != "two.png" {
		t.Fatal("gallery did not skip the unavailable picture")
	}
}

func TestGalleryRapidStepWhileAsyncLoading(t *testing.T) {
	e := New("![one](one.png)\n\n" + strings.Repeat("line\n\n", 110) +
		"![two](two.png)\n\n![three](three.png)")
	bmp := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 100, 80)))
	ready := map[string]bool{"one.png": true}
	tt := ui.NewTester(func() {
		View(e, Options{
			Width: 900, Theme: ui.Current().Theme(),
			ProbeImage: func(src string) ImageResource {
				return ImageResource{Deferred: true, Local: true, Width: 100, Height: 80}
			},
			LoadImage: func(src string) ImageResource {
				if !ready[src] {
					return ImageResource{Loading: true, Local: true, Width: 100, Height: 80}
				}
				return ImageResource{Bitmap: bmp, Local: true, Width: 100, Height: 80}
			},
		})
	}, 900, 760)
	tt.Frame()
	if err := tt.Click("查看图片：one.png"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	if err := tt.Click("下一张"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("2 / 3…") {
		t.Fatal("expected pending indicator for second image")
	}
	// Stepping again while the second image is still decoding advances to the third.
	if err := tt.Click("下一张"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("3 / 3…") {
		t.Fatal("expected rapid second step to advance pending target to third image")
	}
	// Stepping back to the second, then to the first cancels the pending load.
	if err := tt.Click("上一张"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("2 / 3…") {
		t.Fatal("expected stepping back to target second image")
	}
	if err := tt.Click("上一张"); err != nil {
		t.Fatal(err)
	}
	if e.imageViewer.pending != nil || !tt.HasText("1 / 3") {
		t.Fatal("expected stepping back to current image to cancel pending load")
	}
	// Advance twice and complete the third image decode.
	if err := tt.Click("下一张"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("下一张"); err != nil {
		t.Fatal(err)
	}
	ready["three.png"] = true
	e.InvalidateImage("three.png")
	tt.Frame()
	if e.imageViewer.pending != nil || e.imageViewer.name != "three.png" || !tt.HasText("3 / 3") {
		t.Fatalf("expected third image after decode, got %q pending=%v", e.imageViewer.name, e.imageViewer.pending)
	}
}

func TestGalleryAsyncStepFailureClearsPendingHeader(t *testing.T) {
	e := New("![one](one.png)\n\n" + strings.Repeat("line\n\n", 110) + "![two](two.png)")
	bmp := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 100, 80)))
	failed := false
	tt := ui.NewTester(func() {
		View(e, Options{
			Width: 900, Theme: ui.Current().Theme(),
			ProbeImage: func(src string) ImageResource {
				return ImageResource{Deferred: true, Local: true, Width: 100, Height: 80}
			},
			LoadImage: func(src string) ImageResource {
				if src == "one.png" {
					return ImageResource{Bitmap: bmp, Local: true, Width: 100, Height: 80}
				}
				if failed {
					return ImageResource{Problem: ImageMissing, Local: true}
				}
				return ImageResource{Loading: true, Local: true, Width: 100, Height: 80}
			},
		})
	}, 900, 760)
	tt.Frame()
	if err := tt.Click("查看图片：one.png"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	if err := tt.Click("下一张"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("2 / 2…") {
		t.Fatal("expected pending indicator while candidate image decodes")
	}
	failed = true
	e.InvalidateImage("two.png")
	tt.Frame()
	if e.imageViewer.pending != nil || !tt.HasText("1 / 2") || tt.HasText("2 / 2…") {
		t.Fatalf("expected header to fall back to 1 / 2 after decode failure, pending=%v", e.imageViewer.pending)
	}
}

func TestImageGeometryFollowsIncrementalEdits(t *testing.T) {
	e, tt := imageTester("Before\n\n![description](photo.png)\n\nAfter", 600, ImageResource{Problem: ImageMissing, Local: true}, func(string, string) {}, func(string) {})
	before := e.rows[1].picture.bounds.Y
	focus(e, tt)
	e.SetSelection(0, 0)
	tt.Type(strings.Repeat("words ", 40))
	shifted := e.rows[1].picture.bounds
	button := e.rows[1].picture.actions[0].bounds
	if shifted.Y <= before {
		t.Fatal("picture did not move with the paragraph")
	}
	e.ready = false
	tt.Frame()
	if e.rows[1].picture.bounds != shifted || e.rows[1].picture.actions[0].bounds != button {
		t.Fatal("incremental image geometry differs from a full layout")
	}
}

func TestImagePreviewDoesNotStealTyping(t *testing.T) {
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 80, 60)))
	e, tt := imageTester("Before\n\n![description](photo.png)", 600, ImageResource{Bitmap: bitmap}, nil, nil)
	focus(e, tt)
	e.SetSelection(6, 6)
	tt.Key(0, ui.KeyEnter)
	tt.Type("After")
	if e.imageViewer.open || len(e.Doc.Blocks) != 3 || e.Doc.Blocks[1].Text() != "After" {
		t.Fatal("picture controls intercepted typing")
	}
}

func TestImageSelectionDeleteAndUndo(t *testing.T) {
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 80, 60)))
	e, tt := imageTester("Before\n\n![description](photo.png)\n\nAfter", 600, ImageResource{Bitmap: bitmap}, nil, nil)
	if err := tt.Click("查看图片：photo.png"); err != nil {
		t.Fatal(err)
	}
	if e.Engine.LeafAt(e.Caret).Block.Kind != "image" {
		t.Fatal("picture click left the caret on another block")
	}
	tt.Key(0, ui.KeyDelete)
	if len(e.Doc.Blocks) != 2 {
		t.Fatal("selected picture did not delete")
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyZ)
	if len(e.Doc.Blocks) != 3 || e.Doc.Blocks[1].URL != "photo.png" {
		t.Fatal("picture delete could not be undone")
	}
}

func TestAnimatedFrameAt(t *testing.T) {
	a, b := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1))), ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
	r := ImageResource{Bitmap: a, Frames: []*ui.Bitmap{a, b}, Delays: []time.Duration{100 * time.Millisecond, 300 * time.Millisecond}}
	base := time.Unix(0, 0)
	if f, next := r.frameAt(base.Add(50 * time.Millisecond)); f != a || next != 50*time.Millisecond {
		t.Fatal("first frame", next)
	}
	if f, next := r.frameAt(base.Add(150 * time.Millisecond)); f != b || next != 250*time.Millisecond {
		t.Fatal("second frame", next)
	}
	if f, next := (ImageResource{Bitmap: a}).frameAt(base); f != a || next != 0 {
		t.Fatal("still")
	}
}

func TestImageRemoteErrorMessage(t *testing.T) {
	prev := i18n.Language()
	t.Cleanup(func() { i18n.SetLanguage(prev) })

	i18n.SetLanguage("zh-Hans")
	if got := ImageRemote.text(); got != "无法加载网络图片，请检查网络、访问权限或替换为本地图片。" {
		t.Fatalf("zh ImageRemote.text() = %q", got)
	}
	i18n.SetLanguage("en")
	if got := ImageRemote.text(); got != "Couldn't load the web image; check the network, access permissions, or choose a local image." {
		t.Fatalf("en ImageRemote.text() = %q", got)
	}
}

func TestRasterizeSVGResourceAndSnapSVGRect(t *testing.T) {
	adaptiveSVG, err := ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="2560" height="1640" viewBox="0 0 2560 1640"><style>@media (prefers-color-scheme: dark) { rect { fill: #ffffff; } }</style><rect width="2560" height="1640" fill="#111111"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	res := RasterizeSVGResource(adaptiveSVG, false, true)
	if res.Bitmap == nil || res.BitmapDark == nil || !res.HasValidSVG() {
		t.Fatalf("expected pre-rasterized light+dark bitmaps and retained SVG, got %+v", res)
	}
	if res.BitmapFor(false) != res.Bitmap || res.BitmapFor(true) != res.BitmapDark {
		t.Fatal("BitmapFor returned wrong theme variant")
	}
	bw, bh := res.Bitmap.Size()
	if bw != 1600 || bh != 1025 {
		t.Fatalf("capped raster size = %dx%d, want 1600x1025", bw, bh)
	}
	iw, ih := res.IntrinsicSize()
	if iw != 2560 || ih != 1640 {
		t.Fatalf("IntrinsicSize = %.0fx%.0f, want 2560x1640", iw, ih)
	}

	plainSVG, err := ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="40" viewBox="0 0 100 40"><rect width="100" height="40" fill="#2563eb"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	plain := RasterizeSVGResource(plainSVG, true, false)
	if plain.Bitmap == nil || plain.BitmapDark != nil {
		t.Fatalf("expected single shared bitmap for non-adaptive SVG, got dark=%v", plain.BitmapDark)
	}
	if plain.BitmapFor(true) != plain.Bitmap {
		t.Fatal("BitmapFor(true) should fall back to Bitmap when BitmapDark is nil")
	}
	if pw, ph := plain.Bitmap.Size(); pw != 200 || ph != 80 {
		t.Fatalf("2x raster size = %dx%d, want 200x80", pw, ph)
	}

	got := snapSVGRect(ui.Rect{X: 12.3, Y: 45.7, W: 820.4, H: 525.3125})
	want := ui.Rect{X: 12, Y: 46, W: 820, H: 525}
	if got != want {
		t.Fatalf("snapSVGRect = %+v, want %+v", got, want)
	}
	tiny := snapSVGRect(ui.Rect{X: 0.2, Y: 0.2, W: 0.1, H: 0.1})
	if tiny.W != 1 || tiny.H != 1 {
		t.Fatalf("tiny snapSVGRect = %+v, want W/H clamped to 1", tiny)
	}
}

func TestImageBlockHandlePositionAndCaptionRelayout(t *testing.T) {
	normal := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 320, 240)))
	short := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 120, 12)))
	e := New("![normal](normal.png)\n\n![short](short.png)\n\n![missing](missing.png)\n\nAfter")
	tt := ui.NewTester(func() {
		c := ui.Current()

		w := c.Size().Get().Width
		View(e, Options{
			Width: w,
			Theme: c.Theme(),
			LoadImage: func(src string) ImageResource {
				switch src {
				case "normal.png":
					return ImageResource{Bitmap: normal}
				case "short.png":
					return ImageResource{Bitmap: short}
				default:
					return ImageResource{Problem: ImageMissing}
				}
			},
		})
	}, 900, 900)
	tt.Frame()

	for i, want := range []struct {
		id     string
		center bool
	}{
		{e.Doc.Blocks[0].ID, false},
		{e.Doc.Blocks[1].ID, true},
		{e.Doc.Blocks[2].ID, false},
	} {
		h := e.handles[i]
		nextTop := e.handles[i+1].top
		pic := e.rows[i].picture
		if h.id != want.id || pic == nil {
			t.Fatalf("handle %d mismatch: got %q, pic=%v", i, h.id, pic != nil)
		}
		wantY := pic.bounds.Y
		if want.center {
			wantY = pic.bounds.Y + pic.bounds.H/2 - marginBtnSize/2
		}
		if math.Abs(float64(h.rect.Y-wantY)) > 0.5 {
			t.Fatalf("handle %d Y = %.2f, want %.2f (bounds=%+v)", i, h.rect.Y, wantY, pic.bounds)
		}
		if h.rect.Y < h.top || h.rect.Y+h.rect.H > nextTop {
			t.Fatalf("handle %d [%.2f, %.2f] spills outside block [%.2f, %.2f)", i, h.rect.Y, h.rect.Y+h.rect.H, h.top, nextTop)
		}
	}

	bounds, _ := tt.Find("文档")
	h0 := e.handles[0]
	pic0 := e.rows[0].picture.bounds
	tt.MoveTo(ui.Point{X: bounds.X + pic0.X + pic0.W/2, Y: bounds.Y + pic0.Y + pic0.H/2})
	if e.hoverID != h0.id {
		t.Fatalf("hovering image set hoverID=%q, want %q", e.hoverID, h0.id)
	}
	tt.MoveTo(ui.Point{X: bounds.X + h0.rect.X + h0.rect.W/2, Y: bounds.Y + h0.rect.Y + h0.rect.H/2})
	if e.hoverID != h0.id {
		t.Fatalf("hovering image handle set hoverID=%q, want %q", e.hoverID, h0.id)
	}

	// Editing the caption triggers incremental relayoutText; handle Y must stay
	// aligned with the top of the picture and match a subsequent full layout.
	e.FocusBlock(h0.id)
	e.imageCaptionID = h0.id
	e.ready = false
	tt.Frame()
	e.SetSelection(e.rows[0].leaf.End, e.rows[0].leaf.End)
	tt.Type(" updated caption")
	incY := e.handles[0].rect.Y
	wantY := e.rows[0].picture.bounds.Y
	if math.Abs(float64(incY-wantY)) > 0.5 {
		t.Fatalf("incremental relayout handle Y = %.2f, want %.2f", incY, wantY)
	}
	e.ready = false
	tt.Frame()
	if math.Abs(float64(e.handles[0].rect.Y-incY)) > 0.5 {
		t.Fatalf("full relayout handle Y = %.2f differs from incremental %.2f", e.handles[0].rect.Y, incY)
	}
}

func TestImageBlockHandleDragPlusAndMenu(t *testing.T) {
	bmp := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 240, 180)))
	e, tt := imageTester("First\n\n```go\nfmt.Println(1)\n```\n\n![pic](photo.png)\n\nLast", 900, ImageResource{Bitmap: bmp}, nil, nil)
	imgID := e.Doc.Blocks[2].ID
	bounds, _ := tt.Find("文档")

	// Hover the picture so the zoom button would appear at rest, then start
	// dragging the image handle above the first block.
	imgHandle := e.handles[2]
	firstHandle := e.handles[0]
	tt.MoveTo(ui.Point{X: bounds.X + imgHandle.rect.X + 10, Y: bounds.Y + imgHandle.rect.Y + 10})
	tt.Press(ui.Point{X: bounds.X + imgHandle.rect.X + 10, Y: bounds.Y + imgHandle.rect.Y + 10}, 0)
	tt.MoveTo(ui.Point{X: bounds.X + firstHandle.rect.X + 10, Y: bounds.Y + firstHandle.top + 4})
	if !e.dragActive {
		t.Fatal("expected dragActive after dragging image handle upward")
	}
	if _, hasZoom := tt.Find("放大查看"); hasZoom {
		t.Fatal("static zoom button remained visible during active drag")
	}
	tt.Release(ui.Point{X: bounds.X + firstHandle.rect.X + 10, Y: bounds.Y + firstHandle.top + 4})
	if e.Doc.Blocks[0].ID != imgID {
		t.Fatalf("drag up placed image at wrong position: top block=%s, want %s", e.Doc.Blocks[0].Kind, imgID)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if e.Doc.Blocks[2].ID != imgID {
		t.Fatalf("undo drag up failed: block[2]=%s, want %s", e.Doc.Blocks[2].ID, imgID)
	}
	tt.Frame()

	// Drag image handle down past the last block.
	bounds, _ = tt.Find("文档")
	imgHandle = e.handles[2]
	lastHandle := e.handles[3]
	tt.Press(ui.Point{X: bounds.X + imgHandle.rect.X + 10, Y: bounds.Y + imgHandle.rect.Y + 10}, 0)
	tt.MoveTo(ui.Point{X: bounds.X + lastHandle.rect.X + 10, Y: bounds.Y + lastHandle.top + 16})
	tt.Release(ui.Point{X: bounds.X + lastHandle.rect.X + 10, Y: bounds.Y + lastHandle.top + 16})
	if e.Doc.Blocks[3].ID != imgID {
		t.Fatalf("drag down placed image at wrong position: block[3]=%s, want %s", e.Doc.Blocks[3].ID, imgID)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if e.Doc.Blocks[2].ID != imgID {
		t.Fatalf("undo drag down failed: block[2]=%s, want %s", e.Doc.Blocks[2].ID, imgID)
	}
	tt.Frame()

	// Click + beside the image handle to insert an empty paragraph after it.
	bounds, _ = tt.Find("文档")
	plus := e.handles[2].plus()
	tt.MoveTo(ui.Point{X: bounds.X + plus.X + 10, Y: bounds.Y + plus.Y + 10})
	tt.ClickAt(ui.Point{X: bounds.X + plus.X + 10, Y: bounds.Y + plus.Y + 10})
	tt.Frame()
	if len(e.Doc.Blocks) != 5 || e.Doc.Blocks[3].Kind != "paragraph" || e.Doc.Blocks[3].Text() != "" {
		t.Fatalf("plus beside image handle did not insert empty paragraph: len=%d", len(e.Doc.Blocks))
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()

	// Click :: on the image handle to open the block menu.
	bounds, _ = tt.Find("文档")
	imgHandle = e.handles[2]
	tt.ClickAt(ui.Point{X: bounds.X + imgHandle.rect.X + 10, Y: bounds.Y + imgHandle.rect.Y + 10})
	tt.Frame()
	if !e.menuOpen || e.menuID != imgID {
		t.Fatalf("clicking image handle did not open block menu: open=%v id=%q want=%q", e.menuOpen, e.menuID, imgID)
	}
}

func TestImageResizeUndoCaptionPersistenceAndPDFExport(t *testing.T) {
	bmp := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 360, 120)))

	// 1. Pasting text into an image caption keeps it visible after switching images,
	//    and reopening preserves real captions while hiding filename-like alts.
	e, tt := imageTester("![](a.png)\n\n![](b.png)\n\n![photo.png](photo.png)\n\n![缺失图](missing.png)\n", 900, ImageResource{Bitmap: bmp}, nil, nil)
	id0, id1 := e.Doc.Blocks[0].ID, e.Doc.Blocks[1].ID
	e.FocusInsertedImage(id0)
	tt.Frame()
	tt.SetClipboard("粘贴的图片说明")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	e.FocusInsertedImage(id1)
	tt.Frame()
	if !e.captionVisible(e.Doc.Blocks[0]) {
		t.Fatal("pasted image caption disappeared after switching to another image")
	}
	if e.captionVisible(e.Doc.Blocks[2]) {
		t.Fatal("filename-like alt should remain hidden by default")
	}

	// Reopen from exported Markdown: real caption stays visible, filename alt stays hidden,
	// and broken image card does not duplicate its caption outside the card.
	saved := ExportMarkdown(e.Doc)
	reopened := New(saved)
	reTT := ui.NewTester(func() {
		c := ui.Current()
		View(reopened, Options{
			Width: c.Size().Get().Width,
			Theme: c.Theme(),
			LoadImage: func(src string) ImageResource {
				if src == "missing.png" {
					return ImageResource{Problem: ImageMissing, Local: true}
				}
				return ImageResource{Bitmap: bmp, Width: 360, Height: 120, Local: true}
			},
		})
	}, 900, 900)
	reTT.Frame()
	if !reopened.captionVisible(reopened.Doc.Blocks[0]) {
		t.Fatal("real image caption should remain visible after reopening document")
	}
	if reopened.captionVisible(reopened.Doc.Blocks[2]) {
		t.Fatal("filename alt should stay hidden after reopening document")
	}
	if reopened.captionVisible(reopened.Doc.Blocks[3]) {
		t.Fatal("broken image card should not show a duplicate caption outside the card")
	}

	// 2. Dragging a resize handle and pressing Cmd+Z immediately undoes without re-clicking body;
	//    selecting the picture and pressing Cmd+Shift+Z redoes.
	r0 := reopened.rows[0]
	bounds, _ := reTT.Find("文档")
	hx := bounds.X + r0.picture.bounds.X + r0.picture.bounds.W
	hy := bounds.Y + r0.picture.bounds.Y + r0.picture.bounds.H/2
	reTT.MoveTo(ui.Point{X: hx, Y: hy})
	reTT.Frame()
	reTT.Press(ui.Point{X: hx, Y: hy}, 0)
	reTT.MoveTo(ui.Point{X: hx + 60, Y: hy})
	reTT.Release(ui.Point{X: hx + 60, Y: hy})
	reTT.Frame()
	if got := reopened.Doc.Blocks[0].ImageWidth; got < 410 || got > 430 {
		t.Fatalf("resized width = %.1f, want ~420", got)
	}
	reTT.Key(ui.Cmd, ui.KeyZ)
	reTT.Frame()
	if got := reopened.Doc.Blocks[0].ImageWidth; got != 0 {
		t.Fatalf("Cmd+Z immediately after handle drag release left width %.1f, want 0", got)
	}
	if err := reTT.Click("查看图片：a.png"); err != nil {
		t.Fatalf("click picture: %v", err)
	}
	reTT.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	reTT.Frame()
	if got := reopened.Doc.Blocks[0].ImageWidth; got < 410 || got > 430 {
		t.Fatalf("Cmd+Shift+Z on focused picture did not redo width: got %.1f", got)
	}
	reTT.Key(ui.Cmd, ui.KeyZ)
	reTT.Frame()
	if got := reopened.Doc.Blocks[0].ImageWidth; got != 0 {
		t.Fatalf("Cmd+Z on focused picture did not undo width: got %.1f", got)
	}

	// 3. Vector PDF export includes real captions (captionVisible stays true while printing).
	pdfEd := New("![PDF 图注示例](a.png)\n")
	pdfOpts := Options{
		Theme: ui.LightTheme(),
		Width: 800,
		LoadImage: func(string) ImageResource {
			return ImageResource{Bitmap: bmp, Width: 360, Height: 120, Local: true}
		},
	}
	var tops []float32
	ui.Render(func() {
		tops = pdfEd.Paginate(pdfOpts, 1020)
	}, 1, 1, 1)
	if len(tops) == 0 {
		t.Fatal("Paginate returned no pages")
	}
	var pdfBuf bytes.Buffer
	pw := pdf.NewWriter(&pdfBuf, "Image Caption PDF")
	pw.ReservePages(len(tops))
	vp := pw.NewVectorPage(pdf.A4Width, pdf.A4Height)
	pdfEd.ExportVectorPage(vp, pdfOpts, tops[0], tops[0]+1020, 0, len(tops), tops, 800, 1100, 40)
	if err := pw.FinishVectorPage(vp); err != nil {
		t.Fatalf("FinishVectorPage: %v", err)
	}
	if err := pw.Close(); err != nil {
		t.Fatalf("pdf Close: %v", err)
	}
	if !bytes.Contains(pdfBuf.Bytes(), []byte("/Subtype /Image")) {
		t.Fatal("vector PDF missing embedded image")
	}
	parsedPDF, err := pdfdoc.OpenBytes(pdfBuf.Bytes())
	if err != nil {
		t.Fatalf("OpenBytes exported PDF: %v", err)
	}
	defer parsedPDF.Close()
	if text := parsedPDF.PageText(0); !strings.Contains(text, "PDF 图注示例") {
		t.Fatalf("exported PDF page text missing image caption, got %q", text)
	}
}

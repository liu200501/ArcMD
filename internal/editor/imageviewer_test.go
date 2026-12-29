package editor

import (
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func solidTestRGBA(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func countDifferentPixels(a, b *image.RGBA) int {
	if a == nil || b == nil || a.Bounds() != b.Bounds() {
		return -1
	}
	diff := 0
	for i := 0; i < len(a.Pix); i += 4 {
		if a.Pix[i] != b.Pix[i] || a.Pix[i+1] != b.Pix[i+1] || a.Pix[i+2] != b.Pix[i+2] {
			diff++
		}
	}
	return diff
}

func TestImageHUDLookAdaptsToLightAndDarkThemes(t *testing.T) {
	light := ImageHUDLookOf(ui.LightTheme(), Page{})
	dark := ImageHUDLookOf(ui.DarkTheme(), Page{})
	nilTheme := ImageHUDLookOf(nil, Page{})

	if light.Fill != nilTheme.Fill || light.Ink != nilTheme.Ink || light.Border != nilTheme.Border || light.Shadow != nilTheme.Shadow {
		t.Fatalf("nil theme should fall back to light look: nil=%+v light=%+v", nilTheme, light)
	}
	if light.Fill == dark.Fill || light.HoverFill == dark.HoverFill || light.ActiveFill == dark.ActiveFill {
		t.Fatalf("light and dark fills must differ: light=%+v dark=%+v", light, dark)
	}
	if light.Ink == dark.Ink || light.MutedInk == dark.MutedInk || light.Border == dark.Border {
		t.Fatalf("light and dark ink/border must differ: light=%+v dark=%+v", light, dark)
	}
	if light.Shadow == dark.Shadow {
		t.Fatalf("light and dark shadows must differ: light=%+v dark=%+v", light.Shadow, dark.Shadow)
	}
	if light.Fill.A >= 255 || dark.Fill.A >= 255 {
		t.Fatalf("frosted HUD fills should stay translucent: light.A=%v dark.A=%v", light.Fill.A, dark.Fill.A)
	}
	lightMenu := glassMenuColors(ui.LightTheme(), Page{})
	darkMenu := glassMenuColors(ui.DarkTheme(), Page{})
	if light.GlassTint != lightMenu.glassTint || dark.GlassTint != darkMenu.glassTint {
		t.Fatalf("ImageHUD glass tint should match right-click glass menu: light=%+v/%+v dark=%+v/%+v", light.GlassTint, lightMenu.glassTint, dark.GlassTint, darkMenu.glassTint)
	}
	if light.OpaqueBg != lightMenu.opaqueBg || dark.OpaqueBg != darkMenu.opaqueBg || light.Clarity != lightMenu.clarity || dark.Clarity != darkMenu.clarity {
		t.Fatalf("ImageHUD material parameters should match right-click glass menu")
	}
	if light.Ink != lightMenu.text || dark.Ink != darkMenu.text {
		t.Fatalf("unexpected ink tokens: light=%+v dark=%+v", light.Ink, dark.Ink)
	}

	customAccent := style.RGB(220, 80, 40)
	overridden := ImageHUDLookOf(ui.LightTheme(), Page{MenuAccent: customAccent})
	if overridden.Accent != customAccent {
		t.Fatalf("expected MenuAccent override %+v, got %+v", customAccent, overridden.Accent)
	}
	fallback := ImageHUDLookOf(&ui.Theme{}, Page{})
	if fallback.Accent != style.RGB(59, 130, 246) {
		t.Fatalf("expected default fallback accent RGB(59,130,246), got %+v", fallback.Accent)
	}
	if fallback.AccentHover != fallback.Accent.Mix(style.RGB(255, 255, 255), 0.12) {
		t.Fatalf("unexpected AccentHover %+v", fallback.AccentHover)
	}
}

func TestDocumentCoverRepositionBar(t *testing.T) {
	coverBmp := ui.NewBitmap(solidTestRGBA(800, 1200, color.RGBA{40, 100, 180, 255}))
	e := New("# Cover")
	e.Doc.Cover = "cover.png"
	tt := ui.NewTester(func() {
		View(e, Options{
			Width: 900,
			Theme: ui.Current().Theme(),
			LoadImage: func(string) ImageResource {
				return ImageResource{Bitmap: coverBmp, Local: true, Width: 800, Height: 1200}
			},
		})
	}, 900, 760)
	tt.Frame()

	tt.MoveTo(ui.Point{X: 300, Y: 80})
	tt.Frame()
	if err := tt.Click("调整位置"); err != nil {
		t.Fatalf("click 调整位置 failed: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"拖动图片以调整位置", "居中", "取消", "保存位置"} {
		if !tt.HasText(want) {
			t.Fatalf("missing cover reposition control %q in %v", want, tt.Texts())
		}
	}
	pad, ok := tt.Find("封面位置")
	if !ok {
		t.Fatal("missing cover mover pad")
	}
	x, y := pad.X+40, pad.Y+40
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x, Y: y + 120})
	tt.Frame()
	tt.Release(ui.Point{X: x, Y: y + 120})
	tt.Frame()
	if e.header.movingY >= 0 {
		t.Fatalf("expected drag down to yield negative movingY, got %v", e.header.movingY)
	}
	if err := tt.Click("居中"); err != nil {
		t.Fatalf("click 居中 failed: %v", err)
	}
	tt.Frame()
	if !e.header.moving || e.header.movingY != 0 {
		t.Fatalf("expected 居中 to reset movingY to 0 while staying in moving mode: moving=%v movingY=%v", e.header.moving, e.header.movingY)
	}
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x, Y: y + 80})
	tt.Frame()
	tt.Release(ui.Point{X: x, Y: y + 80})
	tt.Frame()
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("click 取消 failed: %v", err)
	}
	tt.Frame()
	if e.header.moving || e.Doc.CoverY != 0 {
		t.Fatalf("expected 取消 to exit without saving: moving=%v CoverY=%v", e.header.moving, e.Doc.CoverY)
	}
}

func TestBodyImageZoomPillMatchesAlignPillAndOpensLightbox(t *testing.T) {
	bmp := ui.NewBitmap(solidTestRGBA(360, 220, color.RGBA{40, 120, 200, 255}))
	e, tt := imageTester("![photo](photo.png)", 900, ImageResource{Bitmap: bmp, Local: true}, nil, nil)

	imgBox, ok := tt.Find("查看图片：photo.png")
	if !ok {
		t.Fatal("missing image box")
	}
	tt.MoveTo(ui.Point{X: imgBox.X + imgBox.W/2, Y: imgBox.Y + imgBox.H/2})
	tt.Frame()

	alignLeft, ok := tt.Find("左对齐")
	if !ok {
		t.Fatal("missing align pill button")
	}
	zoomBtn, ok := tt.Find("放大查看")
	if !ok {
		t.Fatal("missing zoom pill button")
	}
	// Unified compact icon-pill styling: same height and vertical alignment as align pill.
	if alignLeft.H != zoomBtn.H || alignLeft.W != zoomBtn.W {
		t.Fatalf("zoom button size %+v should match align button size %+v", zoomBtn, alignLeft)
	}
	if abs32(alignLeft.Y-zoomBtn.Y) > 1 {
		t.Fatalf("zoom button Y=%.1f should match align button Y=%.1f", zoomBtn.Y, alignLeft.Y)
	}
	if err := tt.Click("放大查看"); err != nil {
		t.Fatalf("click zoom pill failed: %v", err)
	}
	tt.Frame()
	if !e.imageViewer.open || e.imageViewer.src != "photo.png" {
		t.Fatalf("zoom pill did not open lightbox: open=%v src=%q", e.imageViewer.open, e.imageViewer.src)
	}
}

func TestDocumentCoverZoomInEditableAndReadOnlyModes(t *testing.T) {
	coverRGBA := solidTestRGBA(1200, 500, color.RGBA{30, 90, 160, 255})
	bodyRGBA := solidTestRGBA(300, 200, color.RGBA{180, 70, 50, 255})
	coverBmp := ui.NewBitmap(coverRGBA)
	bodyBmp := ui.NewBitmap(bodyRGBA)

	for _, readOnly := range []bool{false, true} {
		name := "editable"
		if readOnly {
			name = "readonly"
		}
		t.Run(name, func(t *testing.T) {
			e := New("# Title\n\n![body](body.png)")
			e.Doc.Cover = "cover.png"
			e.ReadOnly = readOnly
			var revealed string
			tt := ui.NewTester(func() {
				View(e, Options{
					Width: 900,
					Theme: ui.Current().Theme(),
					LoadImage: func(u string) ImageResource {
						if u == "cover.png" {
							return ImageResource{Bitmap: coverBmp, Local: true, Width: 1200, Height: 500}
						}
						return ImageResource{Bitmap: bodyBmp, Local: true, Width: 300, Height: 200}
					},
					RevealImage: func(u string) { revealed = u },
				})
			}, 900, 760)
			tt.Frame()

			// Hover over the document cover band.
			tt.MoveTo(ui.Point{X: 300, Y: 60})
			tt.Frame()

			if _, ok := tt.Find("放大查看"); !ok {
				t.Fatalf("cover zoom button missing in %s mode", name)
			}
			if readOnly {
				if _, ok := tt.Find("更换封面"); ok {
					t.Fatal("edit cover button should stay hidden in read-only mode")
				}
			} else {
				if _, ok := tt.Find("更换封面"); !ok {
					t.Fatal("expected 更换封面 alongside 放大查看 in editable mode")
				}
			}

			if err := tt.Click("放大查看"); err != nil {
				t.Fatalf("click cover zoom failed: %v", err)
			}
			tt.Frame()
			if !e.imageViewer.open || e.imageViewer.src != "cover.png" {
				t.Fatalf("cover lightbox state unexpected: open=%v src=%q", e.imageViewer.open, e.imageViewer.src)
			}
			if len(e.imageViewer.gallery) != 2 || !e.imageViewer.gallery[0].IsCover {
				t.Fatalf("expected cover + body gallery, got %+v", e.imageViewer.gallery)
			}
			if err := tt.Click("打开源文件"); err != nil {
				t.Fatalf("reveal cover source failed: %v", err)
			}
			if revealed != "cover.png" {
				t.Fatalf("revealed = %q, want cover.png", revealed)
			}
			if err := tt.Click("下一张"); err != nil {
				t.Fatalf("next from cover to body failed: %v", err)
			}
			tt.Frame()
			if e.imageViewer.src != "body.png" {
				t.Fatalf("expected body.png after next, got %q", e.imageViewer.src)
			}
		})
	}

	t.Run("gradient cover has no zoom button", func(t *testing.T) {
		e := New("# Title")
		e.Doc.Cover = "gradient:dawn"
		tt := ui.NewTester(func() {
			View(e, Options{Width: 900, Theme: ui.Current().Theme()})
		}, 900, 760)
		tt.Frame()
		tt.MoveTo(ui.Point{X: 300, Y: 60})
		tt.Frame()
		if _, ok := tt.Find("放大查看"); ok {
			t.Fatal("gradient cover should not show 放大查看 button")
		}
	})
}

func TestImageViewerControlsRevealNoDownloadAndBackdropClose(t *testing.T) {
	rawLocal := solidTestRGBA(400, 300, color.RGBA{50, 140, 90, 255})
	rawRemote := solidTestRGBA(400, 300, color.RGBA{140, 80, 200, 255})
	bmpLocal := ui.NewBitmap(rawLocal)
	bmpRemote := ui.NewBitmap(rawRemote)

	e := New("![local](local.png)\n\n![remote](https://example.com/pic.png)")
	var revealed []string
	tt := ui.NewTester(func() {
		View(e, Options{
			Width: 900,
			Theme: ui.Current().Theme(),
			LoadImage: func(u string) ImageResource {
				if u == "local.png" {
					return ImageResource{Bitmap: bmpLocal, Local: true, Width: 400, Height: 300}
				}
				return ImageResource{Bitmap: bmpRemote, Local: false, Width: 400, Height: 300}
			},
			RevealImage: func(u string) { revealed = append(revealed, u) },
		})
	}, 900, 760)
	tt.Frame()

	if err := tt.Click("查看图片：local.png"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !e.imageViewer.open {
		t.Fatal("viewer did not open")
	}
	// Download button must be removed.
	if _, hasDownload := tt.Find("下载"); hasDownload {
		t.Fatal("download button should not exist in refactored viewer")
	}
	// Reveal source file works for local image.
	if err := tt.Click("打开源文件"); err != nil {
		t.Fatalf("click 打开源文件 failed: %v", err)
	}
	if len(revealed) != 1 || revealed[0] != "local.png" {
		t.Fatalf("revealed = %v, want [local.png]", revealed)
	}

	// Switch to remote image: reveal button should dynamically disable.
	if err := tt.Click("下一张"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if e.imageViewer.src != "https://example.com/pic.png" {
		t.Fatalf("expected remote image, got %q", e.imageViewer.src)
	}
	_ = tt.Click("打开源文件")
	if len(revealed) != 1 {
		t.Fatalf("remote image should not trigger reveal, got %v", revealed)
	}

	// Click empty backdrop outside the image closes the viewer.
	tt.Advance(220 * time.Millisecond)
	tt.ClickAt(ui.Point{X: 20, Y: 20})
	tt.Frame()
	if e.imageViewer.open {
		t.Fatal("clicking outside image on backdrop should close viewer")
	}
}

func TestImageViewerAnnotationWorkflowAndSaving(t *testing.T) {
	baseColor := color.RGBA{38, 132, 92, 255}
	baseRGBA := solidTestRGBA(480, 320, baseColor)
	baseBmp := ui.NewBitmap(baseRGBA)
	e := New("![shot](shot.png)")

	type saveCall struct {
		src     string
		replace bool
		img     *image.RGBA
	}
	var saves []saveCall
	rawLoads := 0

	tt := ui.NewTester(func() {
		View(e, Options{
			Width: 960,
			Theme: ui.Current().Theme(),
			LoadImage: func(string) ImageResource {
				return ImageResource{Bitmap: baseBmp, Local: true, Width: 480, Height: 320}
			},
			LoadRawImage: func(string) image.Image {
				rawLoads++
				return baseRGBA
			},
			EditImage: func(req ImageEdit) (ImageEditResult, error) {
				saves = append(saves, saveCall{src: req.Src, replace: req.Mode != ImageOverwriteCopy, img: rotateImageCW(req.Annotated, 0)})
				return ImageEditResult{Src: req.Src}, nil
			},
		})
	}, 960, 760)
	tt.Frame()

	if err := tt.Click("查看图片：shot.png"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if rawLoads != 0 {
		t.Fatalf("opening lightbox must not decode full-res raw image synchronously, got %d LoadRawImage calls", rawLoads)
	}

	// Enter annotation mode: bottom bar automatically switches to annotation controls
	// without stalling on a synchronous raw image decode.
	if err := tt.Click("批注"); err != nil {
		t.Fatalf("enter annotate mode failed: %v", err)
	}
	tt.Frame()
	if rawLoads != 0 {
		t.Fatalf("entering annotation mode on unrotated image must not call LoadRawImage, got %d calls", rawLoads)
	}
	if !e.imageViewer.ann.active {
		t.Fatal("annotation mode did not activate")
	}
	for _, want := range []string{"画笔", "箭头", "矩形", "椭圆", "直线", "文字", "撤销", "重做", "清空", "保存副本", "覆盖原图", "退出批注"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("missing annotation bar control %q", want)
		}
	}
	if _, hasRotate := tt.Find("旋转与翻转"); hasRotate {
		t.Fatal("view bar controls should be replaced by annotation bar in annotation mode")
	}

	// Verify inline text input defaults to Red (first swatch) and updates live on color pick.
	if err := tt.Click("文字"); err != nil {
		t.Fatal(err)
	}
	tt.ClickAt(ui.Point{X: 380, Y: 260})
	tt.Frame()
	if !e.imageViewer.ann.textEditing {
		t.Fatal("clicking canvas with text tool did not open inline text editor")
	}
	if e.imageViewer.ann.textColor != annotateSwatches[0].color {
		t.Fatalf("default inline text color = %+v, want red %+v", e.imageViewer.ann.textColor, annotateSwatches[0].color)
	}
	if err := tt.Click("蓝色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if e.imageViewer.ann.textColor != annotateSwatches[3].color {
		t.Fatalf("picking swatch while editing text should update textColor live: got %+v, want %+v", e.imageViewer.ann.textColor, annotateSwatches[3].color)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if e.imageViewer.ann.textEditing {
		t.Fatal("Escape should cancel inline text editing")
	}
	if err := tt.Click("红色"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("画笔"); err != nil {
		t.Fatal(err)
	}

	// Draw freehand pen stroke on the image center.
	drag := func(x0, y0, x1, y1 float32) {
		tt.Press(ui.Point{X: x0, Y: y0}, 0)
		tt.MoveTo(ui.Point{X: (x0 + x1) / 2, Y: (y0 + y1) / 2})
		tt.MoveTo(ui.Point{X: x1, Y: y1})
		tt.Release(ui.Point{X: x1, Y: y1})
		tt.Frame()
	}
	drag(340, 280, 420, 320) // pen

	if err := tt.Click("箭头"); err != nil {
		t.Fatal(err)
	}
	drag(430, 300, 560, 360) // arrow

	if err := tt.Click("蓝色"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("矩形"); err != nil {
		t.Fatal(err)
	}
	drag(320, 340, 420, 420) // rect

	if err := tt.Click("橙色"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("椭圆"); err != nil {
		t.Fatal(err)
	}
	drag(460, 380, 580, 460) // ellipse

	if err := tt.Click("直线"); err != nil {
		t.Fatal(err)
	}
	drag(320, 450, 580, 450) // line

	// Text annotation via inline input.
	if err := tt.Click("红色"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("文字"); err != nil {
		t.Fatal(err)
	}
	tt.ClickAt(ui.Point{X: 380, Y: 260})
	tt.Frame()
	if !e.imageViewer.ann.textEditing {
		t.Fatal("clicking canvas with text tool did not open inline text editor")
	}
	tt.Type("重点标注")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if e.imageViewer.ann.textEditing {
		t.Fatal("Enter did not commit inline text annotation")
	}
	if len(e.imageViewer.ann.items) != 6 {
		t.Fatalf("expected 6 annotation items (pen+arrow+rect+ellipse+line+text), got %d", len(e.imageViewer.ann.items))
	}

	// Undo & Redo.
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(e.imageViewer.ann.items) != 5 {
		t.Fatalf("expected 5 items after undo, got %d", len(e.imageViewer.ann.items))
	}
	if err := tt.Click("重做"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(e.imageViewer.ann.items) != 6 {
		t.Fatalf("expected 6 items after redo, got %d", len(e.imageViewer.ann.items))
	}

	assertCompositedOverBase := func(label string, got *image.RGBA, minDiff int) {
		t.Helper()
		if got == nil || got.Bounds() != baseRGBA.Bounds() {
			t.Fatalf("%s: unexpected bounds %v, want %v", label, got.Bounds(), baseRGBA.Bounds())
		}
		// Un-annotated corners MUST preserve the exact original base image pixels
		// (regression guard against white-background overwrite).
		for _, pt := range [][2]int{{4, 4}, {475, 4}, {4, 315}, {475, 315}} {
			c := got.RGBAAt(pt[0], pt[1])
			if c != baseColor {
				t.Fatalf("%s: corner pixel (%d,%d) = %+v, want original base color %+v", label, pt[0], pt[1], c, baseColor)
			}
		}
		total := got.Bounds().Dx() * got.Bounds().Dy()
		diff := countDifferentPixels(baseRGBA, got)
		if diff < minDiff {
			t.Fatalf("%s: expected >= %d annotated pixels, got diff=%d", label, minDiff, diff)
		}
		if diff > total/2 {
			t.Fatalf("%s: too many pixels changed (%d / %d) — original base image may have been overwritten", label, diff, total)
		}
	}

	// Save copy.
	if err := tt.Click("保存副本"); err != nil {
		t.Fatalf("click 保存副本 failed: %v", err)
	}
	tt.Frame()
	if rawLoads != 1 {
		t.Fatalf("expected exactly 1 lazy LoadRawImage call on save copy, got %d", rawLoads)
	}
	if len(saves) != 1 || saves[0].replace || saves[0].src != "shot.png" {
		t.Fatalf("unexpected save copy call: %+v", saves)
	}
	assertCompositedOverBase("save copy", saves[0].img, 500)
	if e.imageViewer.ann.active {
		t.Fatal("saving copy should exit annotation mode cleanly")
	}

	// Re-enter annotation mode, draw an arrow, save with overwrite original.
	if err := tt.Click("批注"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("箭头"); err != nil {
		t.Fatal(err)
	}
	drag(360, 320, 520, 400)
	if err := tt.Click("覆盖原图"); err != nil {
		t.Fatalf("click 覆盖原图 failed: %v", err)
	}
	tt.Frame()
	if len(saves) != 2 || !saves[1].replace {
		t.Fatalf("unexpected replace call: %+v", saves)
	}
	assertCompositedOverBase("replace source", saves[1].img, 100)
	if !e.imageViewer.open || e.imageViewer.ann.active {
		t.Fatalf("after replace viewer should stay open in view mode: open=%v ann=%v", e.imageViewer.open, e.imageViewer.ann.active)
	}

	// Re-enter annotate, verify Escape returns to view mode rather than closing viewer.
	if err := tt.Click("批注"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !e.imageViewer.open || e.imageViewer.ann.active {
		t.Fatalf("first Escape in annotate mode should return to view mode: open=%v ann=%v", e.imageViewer.open, e.imageViewer.ann.active)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if e.imageViewer.open {
		t.Fatal("second Escape in view mode should close viewer")
	}
}

func TestAnnotationCompositePreservesTransparentPNGAlpha(t *testing.T) {
	// Transparent 200x120 PNG with an opaque blue badge in the top-left quadrant.
	base := image.NewRGBA(image.Rect(0, 0, 200, 120))
	badgeColor := color.RGBA{25, 110, 220, 255}
	for y := 10; y < 40; y++ {
		for x := 10; x < 60; x++ {
			base.SetRGBA(x, y, badgeColor)
		}
	}
	ann := imageAnnotator{
		active:  true,
		canvasW: 200,
		canvasH: 120,
		items: []annotationItem{
			{
				tool:  annotateToolLine,
				color: annotateSwatches[0].color, // Red
				width: 6,
				x0:    80, y0: 60, x1: 170, y1: 60,
			},
		},
	}
	out := ann.renderCompositeWithBase(base)
	if out == nil {
		t.Fatal("renderCompositeWithBase returned nil")
	}
	if got := out.RGBAAt(190, 110); got.A != 0 {
		t.Fatalf("transparent corner pixel should stay alpha=0, got %+v", got)
	}
	if got := out.RGBAAt(30, 25); got != badgeColor {
		t.Fatalf("opaque base badge pixel = %+v, want %+v", got, badgeColor)
	}
	if got := out.RGBAAt(125, 60); got.A < 200 || got.R < 180 {
		t.Fatalf("annotated red stroke pixel = %+v, want strong opaque red", got)
	}
}

func TestImageViewerIntegratedCropTransformAndCaption(t *testing.T) {
	baseRGBA := solidTestRGBA(300, 200, color.RGBA{40, 120, 190, 255})
	baseBmp := ui.NewBitmap(baseRGBA)
	e := New("![旧说明](photo.png)")

	var transforms []ImageTransform
	var gotCrop image.Rectangle
	var gotCropOver bool

	tt := ui.NewTester(func() {
		View(e, Options{
			Width: 1000,
			Theme: ui.Current().Theme(),
			LoadImage: func(string) ImageResource {
				return ImageResource{Bitmap: baseBmp, Local: true, Width: 300, Height: 200}
			},
			EditImage: func(req ImageEdit) (ImageEditResult, error) {
				if req.Transform != 0 {
					transforms = append(transforms, req.Transform)
				} else {
					gotCrop, gotCropOver = req.Crop, req.Mode == ImageOverwriteAll
				}
				return ImageEditResult{Src: req.Src}, nil
			},
		})
	}, 1000, 760)
	tt.Frame()

	if err := tt.Click("查看图片：photo.png"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	// 1. Rotate & Flip sub-bar invokes native TransformImage.
	if err := tt.Click("旋转与翻转"); err != nil {
		t.Fatalf("open transform sub-bar failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("顺时针旋转 90°"); err != nil {
		t.Fatalf("click CW rotate failed: %v", err)
	}
	if err := tt.Click("水平翻转"); err != nil {
		t.Fatalf("click flip H failed: %v", err)
	}
	if len(transforms) != 2 || transforms[0] != ImageRotateCW || transforms[1] != ImageFlipH {
		t.Fatalf("transforms = %v, want [RotateCW FlipH]", transforms)
	}

	// 2. Integrated Crop mode with 1:1 ratio preset invokes native CropImage and returns to view mode.
	if err := tt.Click("裁剪图片"); err != nil {
		t.Fatalf("enter crop mode failed: %v", err)
	}
	tt.Frame()
	if e.imageViewer.mode != viewerModeCrop {
		t.Fatalf("expected viewerModeCrop, got %v", e.imageViewer.mode)
	}
	if err := tt.Click("1:1"); err != nil {
		t.Fatalf("select 1:1 preset failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("裁剪"); err != nil {
		t.Fatalf("apply crop failed: %v", err)
	}
	tt.Frame()
	if gotCrop != image.Rect(50, 0, 250, 200) || !gotCropOver {
		t.Fatalf("crop = %v overwrite=%v, want (50,0)-(250,200) overwrite=true", gotCrop, gotCropOver)
	}
	if !e.imageViewer.open || e.imageViewer.mode != viewerModeView {
		t.Fatalf("after crop from view mode should stay open in view mode: open=%v mode=%v", e.imageViewer.open, e.imageViewer.mode)
	}

	// 3. Edit Caption sub-bar updates the document block caption.
	if err := tt.Click("编辑图片说明"); err != nil {
		t.Fatalf("open caption bar failed: %v", err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("全新图片说明")
	if err := tt.Click("保存"); err != nil {
		t.Fatalf("save caption failed: %v", err)
	}
	tt.Frame()
	if got := e.Doc.Blocks[0].Text(); got != "全新图片说明" {
		t.Fatalf("block caption = %q, want %q", got, "全新图片说明")
	}
}

func TestImageViewerMultiRefConfirmAndReadOnlyPermissions(t *testing.T) {
	baseRGBA := solidTestRGBA(300, 200, color.RGBA{40, 120, 190, 255})
	baseBmp := ui.NewBitmap(baseRGBA)

	// 1. Multi-ref confirmation modal across Annotate, Crop, and Rotate/Flip.
	e := New("![pic](shared.png)")
	var gotAnnMode, gotCropMode, gotTransMode ImageOverwriteMode
	annCalls, cropCalls, transCalls := 0, 0, 0
	refCount := 3
	tt := ui.NewTester(func() {
		View(e, Options{
			Width: 1000,
			Theme: ui.Current().Theme(),
			LoadImage: func(string) ImageResource {
				return ImageResource{Bitmap: baseBmp, Local: true, Width: 300, Height: 200}
			},
			LoadRawImage: func(string) image.Image { return baseRGBA },
			ImageRefStatus: func(string) ImageRefInfo {
				return ImageRefInfo{
					Local:               true,
					InSpace:             true,
					CanOverwriteAll:     true,
					CanOverwriteCurrent: true,
					RefCount:            refCount,
					Refs: []ImageRefSource{
						{Title: "架构笔记", Subtext: "文档 · 第 3 行 · 左", IsCurrent: true, Count: 1},
						{Title: "架构笔记", Subtext: "文档 · 第 3 行 · 右", Count: 1},
						{Title: "界面参考卡", Subtext: "卡片", IsCard: true, Count: 1},
					},
				}
			},
			EditImage: func(req ImageEdit) (ImageEditResult, error) {
				switch {
				case req.Annotated != nil:
					annCalls++
					gotAnnMode = req.Mode
					if req.Mode == ImageOverwriteCurrent {
						refCount = 1
						return ImageEditResult{Src: "shared-批注.png"}, nil
					}
				case req.Transform != 0:
					transCalls++
					gotTransMode = req.Mode
				default:
					cropCalls++
					gotCropMode = req.Mode
				}
				return ImageEditResult{Src: "shared.png"}, nil
			},
		})
	}, 1000, 760)
	tt.Frame()

	if err := tt.Click("查看图片：shared.png"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	// Rotate on multi-ref opens confirm modal; Escape cancels without executing.
	if err := tt.Click("旋转与翻转"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("顺时针旋转 90°"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("该图片在当前空间中有 3 处引用") || !tt.HasText("仅覆盖当前引用") || !tt.HasText("覆盖全部引用") {
		t.Fatalf("expected multi-ref confirm dialog on rotate, got %v", tt.Texts())
	}
	if !tt.HasText("架构笔记") || !tt.HasText("界面参考卡") || !tt.HasText("文档 · 第 3 行 · 左") || !tt.HasText("文档 · 第 3 行 · 右") || !tt.HasText("当前") {
		t.Fatalf("expected referencing document/card rows with line, side & Current badge in confirm dialog, got %v", tt.Texts())
	}
	if tt.HasText("「仅覆盖当前引用」将保留原图") {
		t.Fatal("old explanatory paragraph should be replaced by reference list")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if transCalls != 0 || e.imageViewer.pendingConfirm != nil || !e.imageViewer.open {
		t.Fatalf("Escape should cancel confirm dialog only: calls=%d pending=%v open=%v", transCalls, e.imageViewer.pendingConfirm, e.imageViewer.open)
	}
	if err := tt.Click("顺时针旋转 90°"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("覆盖全部引用"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if transCalls != 1 || gotTransMode != ImageOverwriteAll {
		t.Fatalf("expected ImageOverwriteAll on transform, got calls=%d mode=%v", transCalls, gotTransMode)
	}

	// Crop on multi-ref opens confirm modal -> pick 覆盖全部引用.
	if err := tt.Click("裁剪图片"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("1:1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("裁剪"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("仅覆盖当前引用") {
		t.Fatalf("expected multi-ref confirm on crop, got %v", tt.Texts())
	}
	if err := tt.Click("覆盖全部引用"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if cropCalls != 1 || gotCropMode != ImageOverwriteAll {
		t.Fatalf("expected ImageOverwriteAll on crop, got calls=%d mode=%v", cropCalls, gotCropMode)
	}

	// Annotate on multi-ref -> pick 仅覆盖当前引用 -> viewer updates src to new file!
	if err := tt.Click("批注"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("覆盖原图"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("仅覆盖当前引用"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if annCalls != 1 || gotAnnMode != ImageOverwriteCurrent {
		t.Fatalf("expected ImageOverwriteCurrent on annotate, got calls=%d mode=%v", annCalls, gotAnnMode)
	}
	if e.imageViewer.src != "shared-批注.png" || e.imageViewer.name != "shared-批注.png" {
		t.Fatalf("viewer src/name did not update after ImageOverwriteCurrent: src=%q name=%q", e.imageViewer.src, e.imageViewer.name)
	}

	// 2. Locked read-only document forbids overwrite/crop; Card preview with AllowImageEditInReadOnly permits them.
	for _, allowEdit := range []bool{false, true} {
		ed := New("![p](p.png)")
		ed.ReadOnly = true
		annOverCalls := 0
		ttRO := ui.NewTester(func() {
			View(ed, Options{
				Width:                    900,
				Theme:                    ui.Current().Theme(),
				AllowImageEditInReadOnly: allowEdit,
				LoadImage: func(string) ImageResource {
					return ImageResource{Bitmap: baseBmp, Local: true, Width: 300, Height: 200}
				},
				LoadRawImage: func(string) image.Image { return baseRGBA },
				ImageRefStatus: func(string) ImageRefInfo {
					return ImageRefInfo{Local: true, InSpace: true, CanOverwriteAll: true, CanOverwriteCurrent: true, RefCount: 1}
				},
				EditImage: func(req ImageEdit) (ImageEditResult, error) {
					if req.Annotated != nil {
						annOverCalls++
					}
					return ImageEditResult{Src: "p.png"}, nil
				},
			})
		}, 900, 720)
		ttRO.Frame()
		_ = ttRO.Click("查看图片：p.png")
		ttRO.Key(0, ui.KeyEnter)
		ttRO.Advance(250 * time.Millisecond)
		ttRO.Frame()
		_, hasCrop := ttRO.Find("裁剪图片")
		if hasCrop != allowEdit {
			t.Fatalf("allowEdit=%v: hasCrop=%v, want %v", allowEdit, hasCrop, allowEdit)
		}
		_ = ttRO.Click("批注")
		ttRO.Frame()
		_ = ttRO.Click("覆盖原图")
		ttRO.Frame()
		if (annOverCalls > 0) != allowEdit {
			t.Fatalf("allowEdit=%v: overwrite calls=%d", allowEdit, annOverCalls)
		}
	}
}

func TestImageViewerVisualSnapshots(t *testing.T) {
	dir := os.Getenv("ARCMD_VIEWER_SNAP")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	savePNG := func(name string, img image.Image) {
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
	}

	// Build a realistic gradient photo so blur + annotations read clearly.
	photo := image.NewRGBA(image.Rect(0, 0, 640, 420))
	for y := 0; y < 420; y++ {
		for x := 0; x < 640; x++ {
			r := uint8(45 + x*140/640)
			g := uint8(95 + y*110/420)
			b := uint8(185 - x*60/640)
			photo.SetRGBA(x, y, color.RGBA{r, g, b, 255})
		}
	}
	bmp := ui.NewBitmap(photo)

	for _, dark := range []bool{false, true} {
		suffix := "light"
		if dark {
			suffix = "dark"
		}
		source := New("# 图片引用\n\n![[assets/雪山与湖泊.png|清晨的湖面|520]]\n\n照片拍摄于清晨。")
		shot := ui.NewTesterWith(func() {
			View(source, Options{Width: 800, Theme: ui.Current().Theme(), LoadImage: func(string) ImageResource { return ImageResource{Bitmap: bmp, Local: true} }})
		}, 800, 660, ui.TesterOptions{Dark: dark})
		shot.Frame()
		hoverSourceImage(t, shot, "雪山与湖泊.png")
		savePNG("image-source-hover-"+suffix, shot.Image())
		clickImageControl(t, shot, "编辑图片源码")
		savePNG("image-source-"+suffix, shot.Image())
		shot.Close()
		broken := New("![缺失的照片](<assets/summer holiday.png>)\n\n下一段")
		narrow := ui.NewTesterWith(func() {
			View(broken, Options{Width: 340, Theme: ui.Current().Theme(), HideHeader: true,
				LoadImage:    func(string) ImageResource { return ImageResource{Problem: ImageMissing, Local: true} },
				ReplaceImage: func(string, string) {}, RevealImage: func(string) {}})
		}, 340, 420, ui.TesterOptions{Dark: dark})
		narrow.Frame()
		savePNG("image-missing-"+suffix, narrow.Image())
		clickImageControl(t, narrow, "编辑图片源码")
		narrow.Key(ui.Cmd, ui.KeyA)
		narrow.Type("![](")
		narrow.Frame()
		savePNG("image-source-invalid-"+suffix, narrow.Image())
		if broken.CanUndo() {
			t.Fatal("invalid draft saved")
		}
		narrow.Close()

		e := New("# 视觉检验文档\n\n这是一段用于展示高斯模糊背景效果的正文文字，包含排版与对比层次。\n\n![sample](sample.png)")
		e.Doc.Cover = "cover.png"
		refs := ImageRefInfo{Local: true, InSpace: true, CanOverwriteAll: true, CanOverwriteCurrent: true, RefCount: 1}
		tt := ui.NewTester(func() {
			th := ui.LightTheme()
			if dark {
				th = ui.DarkTheme()
			}
			ui.Themed(th).Style().Children(func() {
				View(e, Options{
					Width: 1000,
					Theme: th,
					LoadImage: func(u string) ImageResource {
						return ImageResource{Bitmap: bmp, Local: true, Width: 640, Height: 420}
					},
					LoadRawImage: func(string) image.Image { return photo },
					RevealImage:  func(string) {},

					ImageRefStatus: func(string) ImageRefInfo {
						return refs
					},
					EditImage: func(req ImageEdit) (ImageEditResult, error) { return ImageEditResult{Src: req.Src}, nil },
				})
			})
		}, 1000, 740)
		tt.Frame()

		// 1. Cover hover controls.
		tt.MoveTo(ui.Point{X: 300, Y: 80})
		tt.Frame()
		savePNG("cover-hover-"+suffix, tt.Image())

		// 1b. Cover repositioning controls.
		if err := tt.Click("调整位置"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if pad, ok := tt.Find("封面位置"); ok {
			x, y := pad.X+80, pad.Y+60
			tt.Press(ui.Point{X: x, Y: y}, 0)
			tt.MoveTo(ui.Point{X: x, Y: y + 40})
			tt.Frame()
			tt.Release(ui.Point{X: x, Y: y + 40})
			tt.Frame()
		}
		savePNG("cover-moving-"+suffix, tt.Image())
		if err := tt.Click("取消"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()

		// 2. Body image hover controls (align pill + zoom pill).
		if box, ok := tt.Find("查看图片：sample.png"); ok {
			tt.MoveTo(ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2})
			tt.Frame()
			savePNG("body-hover-"+suffix, tt.Image())
		}

		// 3. View mode lightbox with Gaussian blur backdrop + bottom floating pill.
		if err := tt.Click("放大查看"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(250 * time.Millisecond)
		tt.Frame()
		savePNG("viewer-mode-"+suffix, tt.Image())

		// 3b. Switch to body image, show Transform sub-bar, Caption sub-bar, and Crop mode.
		_ = tt.Click("下一张")
		tt.Frame()
		_ = tt.Click("旋转与翻转")
		tt.Frame()
		savePNG("viewer-transform-"+suffix, tt.Image())
		_ = tt.Click("编辑图片说明")
		tt.Frame()
		savePNG("viewer-caption-"+suffix, tt.Image())
		_ = tt.Click("裁剪图片")
		tt.Frame()
		_ = tt.Click("16:9")
		tt.Frame()
		savePNG("viewer-crop-"+suffix, tt.Image())
		_ = tt.Click("取消")
		tt.Frame()

		// 4. Annotation mode with shapes, arrow, freehand stroke, and text.
		if err := tt.Click("批注"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		drag := func(x0, y0, x1, y1 float32) {
			tt.Press(ui.Point{X: x0, Y: y0}, 0)
			tt.MoveTo(ui.Point{X: (x0 + x1) / 2, Y: (y0 + y1) / 2})
			tt.MoveTo(ui.Point{X: x1, Y: y1})
			tt.Release(ui.Point{X: x1, Y: y1})
			tt.Frame()
		}
		drag(280, 220, 380, 260) // red freehand
		_ = tt.Click("箭头")
		drag(420, 240, 560, 320) // red arrow
		_ = tt.Click("蓝色")
		_ = tt.Click("矩形")
		drag(260, 300, 410, 410) // blue rect
		_ = tt.Click("橙色")
		_ = tt.Click("椭圆")
		drag(470, 340, 620, 440) // orange ellipse
		_ = tt.Click("红色")
		_ = tt.Click("文字")
		tt.ClickAt(ui.Point{X: 310, Y: 200})
		tt.Frame()
		savePNG("annotate-text-placeholder-"+suffix, tt.Image())
		tt.Type("批注示例")
		tt.Frame()
		savePNG("annotate-text-typing-"+suffix, tt.Image())
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		savePNG("annotate-mode-"+suffix, tt.Image())

		// 5. Multi-reference overwrite confirmation dialog snapshot.
		refs = ImageRefInfo{
			Local:               true,
			InSpace:             true,
			CanOverwriteAll:     true,
			CanOverwriteCurrent: true,
			RefCount:            4,
			Refs: []ImageRefSource{
				{Title: "视觉检验文档", Subtext: "文档 · 第 3 行 · 左", IsCurrent: true, Count: 1},
				{Title: "视觉检验文档", Subtext: "文档 · 第 3 行 · 右", Count: 1},
				{Title: "视觉检验文档", Subtext: "文档 · 第 9 行", Count: 1},
				{Title: "视觉设计灵感卡", Subtext: "卡片", IsCard: true, Count: 1},
			},
		}
		if err := tt.Click("覆盖原图"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("该图片在当前空间中有 4 处引用") || !tt.HasText("文档 · 第 3 行 · 左") || !tt.HasText("文档 · 第 3 行 · 右") || !tt.HasText("当前") || !tt.HasText("视觉设计灵感卡") {
			t.Fatalf("multi-ref confirm dialog did not appear with reference list: %v", tt.Texts())
		}
		savePNG("viewer-multiref-confirm-"+suffix, tt.Image())
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
	}
}

func TestAnnotationHistoryBranchesAndClear(t *testing.T) {
	var a imageAnnotator
	add := func(x float32) { a.pushUndo(); a.items = append(a.items, annotationItem{x0: x}) }
	for i := range 90 {
		add(float32(i))
	}
	for range 64 {
		if !a.undo() {
			t.Fatal("lost undo")
		}
	}
	if a.undo() || len(a.items) != 26 {
		t.Fatal("history limit")
	}
	if !a.redo() || a.items[26].x0 != 26 {
		t.Fatal("redo")
	}
	add(101)
	if a.redo() || !a.clear() || !a.undo() || a.items[27].x0 != 101 {
		t.Fatal("branch and clear")
	}
	if !a.undo() || a.items[26].x0 != 26 || !a.redo() || a.items[27].x0 != 101 {
		t.Fatal("branch corrupted")
	}
}

func TestViewerPendingLoadCannotDiscardEdit(t *testing.T) {
	bmp := ui.NewBitmap(solidTestRGBA(16, 16, color.RGBA{A: 255}))
	for _, crop := range []bool{true, false} {
		var v ImageViewer
		v.Open("a", "a", ImageResource{Bitmap: bmp, Local: true}, ui.Rect{}, []ImageGalleryItem{{Src: "a", Local: true, InlineAt: -1}, {Src: "b", Local: true, InlineAt: -1}}, 0, Options{LoadImage: func(string) ImageResource { return ImageResource{Loading: true} }}, nil)
		v.switchImage(1, nil, nil)
		if v.pending == nil {
			t.Fatal("expected pending gallery load")
		}
		if crop {
			v.enterCrop(false)
		} else {
			v.enterAnnotate(false)
		}
		v.InvalidateImage("b", map[string]ImageResource{"b": {Bitmap: bmp, Local: true}})
		if v.pending != nil || v.src != "a" || v.mode == viewerModeView {
			t.Fatal("async navigation discarded edit")
		}
	}
}

// BenchmarkAnnotationHistory measures a session with many short strokes.
// Pixel rendering and pointer input are intentionally outside the measurement.
func BenchmarkAnnotationHistory(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		var a imageAnnotator
		for i := range 512 {
			a.pushUndo()
			a.items = append(a.items, annotationItem{x0: float32(i)})
		}
		for range 64 {
			a.undo()
		}
		for range 64 {
			a.redo()
		}
	}
}

func TestAnnotationOverwriteRequiresNativePixels(t *testing.T) {
	var v ImageViewer
	var saved image.Rectangle
	failed := false
	opts := Options{LoadRawImage: func(string) image.Image { return nil }, ImageDecodeFailed: func() { failed = true }, EditImage: func(req ImageEdit) (ImageEditResult, error) {
		saved = req.Annotated.Bounds()
		return ImageEditResult{Src: req.Src}, nil
	}}
	v.Open("pic", "pic.png", ImageResource{Local: true, Bitmap: ui.NewBitmap(solidTestRGBA(500, 50, color.RGBA{A: 255})), Width: 10000, Height: 1000}, ui.Rect{}, nil, 0, opts, nil)
	v.enterAnnotate(false)
	v.ann.items = []annotationItem{{tool: annotateToolLine, x1: 5, y1: 5, width: 2}}
	if v.execSaveAnnotated(false, ImageOverwriteAll) || !saved.Empty() || !failed || len(v.ann.items) != 1 || v.mode != viewerModeAnnotate {
		t.Fatalf("overwrite used preview or lost work: %v", saved)
	}
	if !v.execSaveAnnotated(false, ImageOverwriteCopy) || saved.Empty() {
		t.Fatal("explicit preview copy unavailable")
	}
}

func TestCropFailureKeepsSelectionForRetry(t *testing.T) {
	e := New("x")
	fail := true
	tt := ui.NewTester(func() {
		View(e, Options{Width: 900, Theme: ui.Current().Theme(), EditImage: func(req ImageEdit) (ImageEditResult, error) {
			if fail {
				return ImageEditResult{}, errors.New("write failed")
			}
			return ImageEditResult{Src: req.Src}, nil
		}})
	}, 900, 720)
	tt.Frame()
	e.openCropper("id", "photo.png", ui.NewBitmap(solidTestRGBA(300, 200, color.RGBA{A: 255})))
	tt.Frame()
	if err := tt.Click("1:1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	want := e.imageViewer.crop.nativeCropRect()
	if err := tt.Click("裁剪"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if e.imageViewer.mode != viewerModeCrop || e.imageViewer.crop.nativeCropRect() != want || !e.ImageViewerOpen() {
		t.Fatal("crop lost after failure")
	}
	fail = false
	if err := tt.Click("裁剪"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if e.ImageViewerOpen() {
		t.Fatal("successful retry did not close cropper")
	}
}

func TestImageReferenceCheckBelongsToOneSession(t *testing.T) {
	var v ImageViewer
	var complete func(ImageRefInfo, error)
	opts := Options{CheckImageRefs: func(_ ImageTarget, done func(ImageRefInfo, error)) { complete = done }}
	open := func() { v.Open("x", "x.png", ImageResource{Local: true}, ui.Rect{}, nil, 0, opts, nil) }
	var committed []ImageOverwriteMode
	request := func() {
		v.requestImageEdit(true, func() {}, func(m ImageOverwriteMode) { committed = append(committed, m) })
	}
	open()
	request()
	stale := complete
	v.Close()
	open()
	request()
	stale(ImageRefInfo{CanOverwriteAll: true, RefCount: 1}, nil)
	if len(committed) != 0 || v.checking == nil {
		t.Fatal("stale check crossed viewer sessions")
	}
	info := ImageRefInfo{CanOverwriteAll: true, RefCount: 2, Refs: []ImageRefSource{{Title: "A"}, {Title: "B"}}}
	complete(info, nil)
	if v.pendingConfirm == nil {
		t.Fatal("no shared image prompt")
	}
	v.pendingConfirm.onChoice(ImageOverwriteAll)
	info.Refs = []ImageRefSource{{Title: "A"}, {Title: "C"}}
	complete(info, nil)
	if len(committed) != 0 || v.pendingConfirm == nil || v.pendingConfirm.refs[1].Title != "C" {
		t.Fatal("changed sources were silently accepted")
	}
	v.pendingConfirm.onChoice(ImageOverwriteAll)
	complete(info, nil)
	if len(committed) != 1 || committed[0] != ImageOverwriteAll {
		t.Fatalf("commits: %v", committed)
	}
}

func TestImageViewerDraftAppliesOnlyToCurrentReference(t *testing.T) {
	e := New("![pic](draft.png)")
	raw := solidTestRGBA(300, 200, color.RGBA{A: 255})
	bmp := ui.NewBitmap(raw)
	var edits []ImageEdit
	tt := ui.NewTester(func() {
		View(e, Options{
			Width: 900, Theme: ui.Current().Theme(),
			LoadImage:    func(string) ImageResource { return ImageResource{Bitmap: bmp, Local: true, Width: 300, Height: 200} },
			LoadRawImage: func(string) image.Image { return raw },
			ImageRefStatus: func(string) ImageRefInfo {
				return ImageRefInfo{Local: true, InSpace: true, CanOverwriteCurrent: true, Draft: true}
			},
			EditImage: func(req ImageEdit) (ImageEditResult, error) {
				edits = append(edits, req)
				return ImageEditResult{Src: "staged.png"}, nil
			},
		})
	}, 900, 720)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	tt.Frame()
	click("查看图片：draft.png")
	tt.Key(0, ui.KeyEnter)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	click("批注")
	tt.Press(ui.Point{X: 375, Y: 300}, 0)
	tt.MoveTo(ui.Point{X: 420, Y: 355})
	tt.Release(ui.Point{X: 420, Y: 355})
	tt.Frame()
	if tt.HasText("覆盖原图") || !tt.HasText("应用到草稿") {
		t.Fatalf("misleading draft controls: %v", tt.Texts())
	}
	click("应用到草稿")
	if len(edits) != 1 || edits[0].Mode != ImageOverwriteCurrent || edits[0].Annotated == nil {
		t.Fatalf("draft edits: %+v", edits)
	}
}

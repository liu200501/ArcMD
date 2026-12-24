package editor

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCropperFrameStaysOnThePicture(t *testing.T) {
	k := imageCropper{bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 100, 50))), x1: 100, y1: 50}
	k.resize(0, 30, 10)
	if k.cropRect() != image.Rect(30, 10, 100, 50) {
		t.Fatal(k.cropRect())
	}
	k.move(-100, 100)
	if k.cropRect() != image.Rect(0, 10, 70, 50) {
		t.Fatal("moving stays on the picture", k.cropRect())
	}
	k.resize(2, -200, -200)
	if r := k.cropRect(); r.Dx() != cropMin || r.Dy() != cropMin {
		t.Fatal("no smaller than the least", r)
	}
}

func TestCropDialogHandsTheFrameToTheHost(t *testing.T) {
	e := New("x")
	var got image.Rectangle
	var gotOverwrite bool
	canOverwrite := true
	tt := ui.NewTester(func() {
		c := ui.Current()

		w := c.Size().Get().Width
		View(e, Options{
			Width: w,
			Theme: c.Theme(),
			ImageRefStatus: func(string) ImageRefInfo {
				return ImageRefInfo{CanOverwriteAll: canOverwrite, CanOverwriteCurrent: true}
			},
			EditImage: func(req ImageEdit) (ImageEditResult, error) {
				got, gotOverwrite = req.Crop, req.Mode == ImageOverwriteAll
				return ImageEditResult{Src: req.Src}, nil
			},
		})
	}, 1000, 760)
	tt.Frame()
	e.openCropper("id", "a.png", ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 200, 100))))
	tt.Frame()
	if !tt.HasText("200 × 100") || !tt.HasText("覆盖原图") {
		t.Fatal(tt.Texts())
	}
	r, ok := tt.Find("调整裁剪框")
	if !ok {
		t.Fatal("no corner")
	}
	tt.Press(ui.Point{X: r.X + 7, Y: r.Y + 7}, 0)
	tt.MoveTo(ui.Point{X: r.X + 27, Y: r.Y + 17})
	tt.Release(ui.Point{X: r.X + 27, Y: r.Y + 17})
	if err := tt.Click("裁剪"); err != nil {
		t.Fatal(err)
	}
	if got.Min != image.Pt(20, 10) || got.Max != image.Pt(200, 100) || !gotOverwrite || e.imageViewer.open {
		t.Fatal("the frame", got, gotOverwrite)
	}

	// Aspect ratio preset (1:1) fits centered square and locks aspect ratio during corner resize.
	e.openCropper("id", "a.png", ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 200, 100))))
	tt.Frame()
	if err := tt.Click("1:1"); err != nil {
		t.Fatalf("click 1:1 ratio preset failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("100 × 100") {
		t.Fatalf("expected 100 × 100 after 1:1 preset, got %v", tt.Texts())
	}
	r, _ = tt.Find("调整裁剪框")
	tt.Press(ui.Point{X: r.X + 7, Y: r.Y + 7}, 0)
	tt.MoveTo(ui.Point{X: r.X + 27, Y: r.Y + 7})
	tt.Release(ui.Point{X: r.X + 27, Y: r.Y + 7})
	tt.Frame()
	if err := tt.Click("裁剪"); err != nil {
		t.Fatal(err)
	}
	if got.Dx() != got.Dy() || got.Dx() != 80 {
		t.Fatalf("expected 80x80 locked square crop, got %v", got)
	}

	// Unchecking overwrite passes overwrite=false.
	e.openCropper("id", "a.png", ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 200, 100))))
	tt.Frame()
	if err := tt.Click("覆盖原图"); err != nil {
		t.Fatal(err)
	}
	r, _ = tt.Find("调整裁剪框")
	tt.Press(ui.Point{X: r.X + 7, Y: r.Y + 7}, 0)
	tt.MoveTo(ui.Point{X: r.X + 17, Y: r.Y + 17})
	tt.Release(ui.Point{X: r.X + 17, Y: r.Y + 17})
	if err := tt.Click("裁剪"); err != nil {
		t.Fatal(err)
	}
	if gotOverwrite {
		t.Fatal("expected overwrite=false after unchecking")
	}

	// When overwrite is unavailable, checkbox is replaced by notice and overwrite=false.
	canOverwrite = false
	e.openCropper("id", "a.png", ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 200, 100))))
	tt.Frame()
	if !tt.HasText("多处引用或外部图片，将另存为副本") {
		t.Fatal("expected multi-ref notice, got", tt.Texts())
	}
	r, _ = tt.Find("调整裁剪框")
	tt.Press(ui.Point{X: r.X + 7, Y: r.Y + 7}, 0)
	tt.MoveTo(ui.Point{X: r.X + 17, Y: r.Y + 17})
	tt.Release(ui.Point{X: r.X + 17, Y: r.Y + 17})
	if err := tt.Click("裁剪"); err != nil {
		t.Fatal(err)
	}
	if gotOverwrite {
		t.Fatal("expected overwrite=false when disallowed")
	}
}

//go:build windows

package pdfdoc

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWinPagePixelsNormalizesDisplayScale(t *testing.T) {
	// Exercise 150% output even on a CI desktop set to 100%. Both edges
	// must survive scaling, including after a clockwise quarter turn.
	const width, height = 400, 566
	red := color.RGBA{R: 255, A: 255}
	blue := color.RGBA{B: 255, A: 255}
	for _, size := range []image.Point{{400, 566}, {600, 849}, {300, 424}} {
		src := image.NewRGBA(image.Rectangle{Max: size})
		draw.Draw(src, image.Rect(0, 0, size.X, 12), image.NewUniform(red), image.Point{}, draw.Src)
		draw.Draw(src, image.Rect(0, size.Y-12, size.X, size.Y), image.NewUniform(blue), image.Point{}, draw.Src)
		got := rotateRGBA(winPagePixels(src, width, height), 90)
		if got.Bounds() != image.Rect(0, 0, height, width) {
			t.Fatalf("source %v: rotated bounds %v", size, got.Bounds())
		}
		if got.RGBAAt(2, width/2) != blue || got.RGBAAt(height-3, width/2) != red {
			t.Fatalf("source %v: lost page edges after scaling and rotation", size)
		}
	}
}

func TestOpenPreservesCallerThreadForOLE(t *testing.T) {
	pdfPath := filepath.Join(t.TempDir(), "sample.pdf")
	if err := os.WriteFile(pdfPath, buildSamplePDF(t), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	errCh := make(chan error, 1)
	go func() {
		// Lock this goroutine to a fresh OS thread and intentionally keep it
		// locked so Go tears down the thread when the goroutine exits.
		runtime.LockOSThread()

		doc, err := Open(pdfPath)
		if err != nil {
			errCh <- fmt.Errorf("Open: %w", err)
			return
		}
		doc.Close()

		ole32 := windows.NewLazySystemDLL("ole32.dll")
		procOleInitialize := ole32.NewProc("OleInitialize")
		procOleUninitialize := ole32.NewProc("OleUninitialize")
		hr, _, _ := procOleInitialize.Call(0)
		if int32(hr) < 0 {
			errCh <- fmt.Errorf("OleInitialize failed after pdfdoc.Open (HRESULT %#08x)", uint32(hr))
			return
		}
		_, _, _ = procOleUninitialize.Call()
		errCh <- nil
	}()

	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
}

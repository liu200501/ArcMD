package app

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

func webpFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../imagecodec/testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestWebPDocumentPreview(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1000, 820)
	dir := root(a)
	for dst, src := range map[string]string{"assets/截图.webp": "still.webp", "assets/录屏.webp": "mixed-animation.webp"} {
		if err := vault.Write(dir, dst, string(webpFixture(t, src))); err != nil {
			t.Fatal(err)
		}
	}
	md := "# WebP 预览\n\n![静态截图](assets/截图.webp)\n\n![动态录屏](assets/录屏.webp)\n"
	if err := vault.Write(dir, "图片.md", md); err != nil {
		t.Fatal(err)
	}
	if !a.openSystemFile(filepath.Join(dir, "图片.md")) {
		t.Fatal("open Markdown document")
	}
	tt.Frame()
	still := a.imageResourceFor(a.doc, "assets/截图.webp")
	if still.Bitmap == nil || len(still.Frames) != 0 || still.Width != 160 || still.Height != 90 {
		t.Fatalf("still WebP: %dx%d, %d frames, problem %v", still.Width, still.Height, len(still.Frames), still.Problem)
	}
	const url = "assets/录屏.webp"
	animation := a.imageResourceFor(a.doc, url)
	if animation.Bitmap == nil || len(animation.Frames) != 3 || animation.Width != 172 || animation.Height != 96 {
		t.Fatalf("animated WebP: %dx%d, %d frames, problem %v", animation.Width, animation.Height, len(animation.Frames), animation.Problem)
	}
	if thumb := a.doc.thumbImageResource(url); thumb.Bitmap == nil || len(thumb.Frames) != 0 {
		t.Fatal("expected a single-frame sidebar thumbnail")
	}

	// Sample the image as painted, then repeat in the lightbox opened from
	// the same Markdown block. The second frame blends a blue overlay.
	checkPlayback := func(label string) {
		t.Helper()
		rect, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing control %q", label)
		}
		cx, cy := int(rect.X+rect.W/2), int(rect.Y+rect.H/2)
		const cycle = 440 * time.Millisecond
		phase := time.Duration(a.services.Now().UnixNano()) % cycle
		tt.Advance((cycle + 60*time.Millisecond - phase) % cycle)
		if c := tt.Image().RGBAAt(cx, cy); c.R <= c.B {
			t.Fatalf("%s first frame: %v", label, c)
		}
		tt.Advance(120 * time.Millisecond)
		if c := tt.Image().RGBAAt(cx, cy); c.B <= c.R {
			t.Fatalf("%s second frame: %v", label, c)
		}
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.Frame()
		if c := tt.Image().RGBAAt(cx, cy); c.R <= c.B {
			t.Fatalf("%s with reduced motion: %v", label, c)
		}
		tt.SetPreferences(ui.Preferences{})
	}
	const block = "查看图片：录屏.webp"
	checkPlayback(block)
	if os.Getenv("ARCMD_SNAPSHOT") != "" {
		savePNG(t, filepath.Join(snapshotDir(t, ""), "webp-document.png"), tt)
	}
	if err := tt.Click(block); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Advance(250 * time.Millisecond)
	checkPlayback("图片预览画布：滚轮缩放，拖动平移")
	if os.Getenv("ARCMD_SNAPSHOT") != "" {
		savePNG(t, filepath.Join(snapshotDir(t, ""), "webp-lightbox.png"), tt)
	}
}

func TestRemoteAnimatedWebP(t *testing.T) {
	data := webpFixture(t, "mixed-animation.webp")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/webp")
		_, _ = w.Write(data)
	}))
	defer server.Close()
	a, _ := newTestApp(t)
	url := server.URL + "/recording"
	if err := a.fetchAndCacheRemoteImage(server.Client(), url); err != nil {
		t.Fatal(err)
	}
	cached, err := os.ReadFile(a.remoteImageCachePath(url))
	if err != nil || !bytes.Equal(data, cached) {
		t.Fatal("original WebP not cached", err)
	}
	res := a.imageResourceFor(a.doc, url)
	want := []time.Duration{120 * time.Millisecond, 240 * time.Millisecond, 80 * time.Millisecond}
	if res.Local || res.Bitmap == nil || !slices.Equal(res.Delays, want) {
		t.Fatalf("remote animation: local=%v delays=%v problem=%v", res.Local, res.Delays, res.Problem)
	}
}

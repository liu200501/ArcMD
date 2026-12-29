package app

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/egoist/mygo/ui"
)

// writeTinyPNG writes a 4×3 PNG and returns its path.
func writeTinyPNG(t *testing.T, dir, name string) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 3))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// hoverLink arms the preview the way the editor does and lets the delay pass.
func hoverLink(a *App, url string) {
	a.now = time.Now()
	a.onLinkHover(editor.LinkHover{URL: url, Pointer: ui.Point{X: 200, Y: 160}})
	a.now = a.now.Add(linkPreviewDelay + time.Millisecond)
	a.updateLinkPreview()
}

// A local picture under the pointer shows as a card, and moving off closes it
// at once.
func TestLinkPreviewShowsLocalImage(t *testing.T) {
	a, _ := newTestApp(t)
	p := writeTinyPNG(t, t.TempDir(), "pic.png")
	hoverLink(a, p)
	lp := a.linkPreview
	if !lp.shown || lp.data == nil {
		t.Fatalf("no preview card: %+v", lp)
	}
	if lp.data.kind != "image" || lp.data.bitmap == nil {
		t.Fatalf("kind=%q bitmap=%v, want an image", lp.data.kind, lp.data.bitmap)
	}
	if w, h := lp.data.bitmap.Size(); w != 4 || h != 3 {
		t.Fatalf("bitmap = %dx%d, want 4x3", w, h)
	}
	a.onLinkHover(editor.LinkHover{})
	if a.linkPreview.shown || a.linkPreview.url != "" {
		t.Fatalf("the card stayed after the pointer left: %+v", a.linkPreview)
	}
}

// A local text file shows its first lines.
func TestLinkPreviewShowsLocalText(t *testing.T) {
	a, _ := newTestApp(t)
	p := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(p, []byte("# 标题\n\n- 一\n- 二\n- 三\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hoverLink(a, p)
	lp := a.linkPreview
	if lp.data == nil || lp.data.kind != "text" {
		t.Fatalf("preview = %+v, want text", lp.data)
	}
	if len(lp.data.lines) < 3 {
		t.Fatalf("lines = %v, want the file's lines", lp.data.lines)
	}
	if lp.data.lines[0] != "# 标题" {
		t.Fatalf("first line = %q, want %q", lp.data.lines[0], "# 标题")
	}
}

// A network link is not fetched unless its host is on the whitelist.
func TestLinkPreviewRefusesUnlistedDomain(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefs.LinkPreviewDomains = []string{"github.com"}
	hoverLink(a, "https://example.com/pic.png")
	lp := a.linkPreview
	if lp.data == nil || lp.data.kind != "denied" {
		t.Fatalf("preview = %+v, want a refusal without any request", lp.data)
	}
}

// Turning the preview off keeps the pointer over a link from showing a card.
func TestLinkPreviewDisabled(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefs.NoLinkPreview = true
	p := writeTinyPNG(t, t.TempDir(), "pic.png")
	hoverLink(a, p)
	if a.linkPreview.shown {
		t.Fatalf("a disabled preview still showed: %+v", a.linkPreview)
	}
}

// The headings tab carries the preview controls beside the heading sizes.
func TestSettingsShowLinkPreviewControls(t *testing.T) {
	a, tt := newTestApp(t)
	a.openSettings(tabHeadings)
	scrollSettingsTo(t, tt, "链接悬停预览")
	tt.Frame()
	for _, text := range []string{"链接悬停预览", "启用悬停预览"} {
		if !tt.HasText(text) {
			t.Fatalf("settings is missing %q: %q", text, tt.Texts())
		}
	}
}

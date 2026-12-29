package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/egoist/mygo/ui"
)

// A hover reported by the editor draws the preview card. The card's region
// is registered before there is anything to show, so it has to wake with the
// model revision rather than with the first build.
func TestLinkPreviewCardAppearsAfterHover(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	p := filepath.Join(t.TempDir(), "preview-note.md")
	if err := os.WriteFile(p, []byte("# 预览标题\n\n正文一\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.now = time.Now()
	a.onLinkHover(editor.LinkHover{URL: p, Pointer: ui.Point{X: 300, Y: 220}})
	a.now = a.now.Add(linkPreviewDelay + time.Millisecond)
	a.updateLinkPreview()
	if !a.linkPreview.shown {
		t.Fatalf("preview did not load: %+v", a.linkPreview)
	}
	tt.Frame()
	if !tt.HasText("preview-note.md") {
		t.Fatalf("preview card was not drawn; texts=%q", tt.Texts())
	}
	a.onLinkHover(editor.LinkHover{})
	tt.Frame()
	if tt.HasText("preview-note.md") {
		t.Fatalf("preview card stayed after the pointer left")
	}
}

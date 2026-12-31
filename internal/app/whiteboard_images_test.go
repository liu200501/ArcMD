package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/whiteboard"
)

// Exercise both file writers. An unrelated shape must not turn an imported
// image into a rectangle or disconnect it from its file on disk.
func TestWhiteboardSaveRetainsImportedImage(t *testing.T) {
	const rel = "Photo.excalidraw"
	const input = `{"type":"excalidraw","version":2,
        "elements":[{"id":"pic","type":"image","width":300,"height":200,"fileId":"f00d","scale":[1,1]}],
        "files":{"f00d":{"mimeType":"image/png","dataURL":"data:image/png;base64,iVBORw0KGgo="}}}`
	check := func(t *testing.T, full string) {
		t.Helper()
		data, err := os.ReadFile(full)
		if err != nil {
			t.Fatal(err)
		}
		var saved struct {
			Elements []struct{ Type, FileID string }
			Files    map[string]struct{ DataURL string }
		}
		if err := json.Unmarshal(data, &saved); err != nil {
			t.Fatal(err)
		}
		if len(saved.Elements) != 2 || saved.Elements[1].Type != "rectangle" ||
			saved.Elements[0].Type != "image" || saved.Elements[0].FileID != "f00d" ||
			saved.Files["f00d"].DataURL != "data:image/png;base64,iVBORw0KGgo=" {
			t.Fatalf("saved scene: %s", data)
		}
	}
	addShape := func(s *whiteboard.Scene) *whiteboard.Scene {
		s = s.Clone()
		s.Elements = append(s.Elements, whiteboard.NewElement(whiteboard.KindRectangle, 420, 20, 80, 30))
		return s
	}
	t.Run("standalone", func(t *testing.T) {
		a, tt := newTestApp(t)
		if err := writeNative(root(a), rel, input); err != nil {
			t.Fatal(err)
		}
		a.refreshTree()
		a.open(rel)
		settle(tt)
		if !a.doc.isWhiteboard() {
			t.Fatal("failed to open board")
		}
		full := filepath.Join(root(a), rel)
		if err := a.doc.writeWhiteboard(false); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(full); err != nil || string(data) != input {
			t.Fatalf("opening rewrote the board: %s, %v", data, err)
		}
		board := a.doc.board
		board.ReplaceScene(addShape(board.Scene), true)
		if err := a.doc.writeWhiteboard(false); err != nil {
			t.Fatal(err)
		}
		check(t, full)
	})
	t.Run("embedded", func(t *testing.T) {
		b := embedBoard(t, rel, rel, input)
		scene, base, err := b.a.loadWhiteboardFor(b.a.doc, rel)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := b.a.writeEmbeddedBoard(b.a.doc, rel, b.sp, rel, addShape(scene), base); err != nil {
			t.Fatal(err)
		}
		check(t, b.full)
	})
}

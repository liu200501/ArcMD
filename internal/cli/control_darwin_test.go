//go:build darwin && !ios

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/pdf"
	"github.com/ebitengine/purego/objc"
)

func TestOfflineDocSearchDoesNotLoadPDFKit(t *testing.T) {
	cfg := newTestCLIConfig(t)
	root := t.TempDir()
	if _, stderr, code := runTestCLI(t, cfg, "", "space", "create", "我的知识库", "-root", root); code != 0 {
		t.Fatal(stderr)
	}
	var buf bytes.Buffer
	w := pdf.NewWriter(&buf, "Handbook")
	for _, text := range []string{"Introduction", "站会 vivid"} {
		page := w.NewVectorPage(pdf.A4Width, pdf.A4Height)
		page.DrawText(text, 60, 90, 120, 18, pdf.TextStyle{}, [4]uint8{0, 0, 0, 255})
		if err := w.FinishVectorPage(page); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"handbook.pdf": buf.Bytes(),
		"broken.pdf":   []byte("%PDF-1.4\n"),
		"notes.md":     []byte("# Notes\n\n今天站会\n"),
	} {
		if err := os.WriteFile(filepath.Join(root, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// PDFKit can abort in initWithData: before Go can return an error.
	// Check the framework load even on macOS versions that accept this PDF.
	before := objc.GetClass("PDFDocument")
	out, stderr, code := runTestCLI(t, cfg, "", "doc", "search", "-space", "我的知识库", "站会")
	if code != 0 {
		t.Fatalf("doc search failed (%d): %s", code, stderr)
	}
	if before == 0 && objc.GetClass("PDFDocument") != 0 {
		t.Fatal("offline search loaded PDFKit")
	}
	for _, want := range []string{"notes.md", "handbook.pdf", "## Page 2", "vivid", "not searched: broken.pdf"} {
		if !strings.Contains(out, want) {
			t.Errorf("doc search missing %q in %q", want, out)
		}
	}
}

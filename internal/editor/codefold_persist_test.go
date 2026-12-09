package editor

import (
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
)

// A folded code block keeps its fold in the file: the state belongs to the
// document, so it survives a restart and moving the app to another folder.
func TestFoldedCodeBlockPersistsInMarkdown(t *testing.T) {
	code := document.NewBlock("code", "fmt.Println(1)")
	code.Language = "go"
	code.Folded = true
	doc := &document.Document{Format: "arcmd", Version: document.CurrentVersion, Blocks: []*document.Block{code}}

	md := ExportMarkdown(doc)
	if !strings.Contains(md, "```go "+foldedCodeInfo) {
		t.Fatalf("exported %q; want the fold marker in the info string", md)
	}
	again := ImportMarkdown(md)
	b := again.Blocks[0]
	if b.Kind != "code" || !b.Folded {
		t.Fatalf("round trip lost the fold: kind=%s folded=%v", b.Kind, b.Folded)
	}
	if b.Language != "go" {
		t.Fatalf("round trip changed the language to %q", b.Language)
	}
	if b.Text() != "fmt.Println(1)" {
		t.Fatalf("round trip changed the code to %q", b.Text())
	}

	// Unfolded blocks stay plain, so other tools see ordinary Markdown.
	code.Folded = false
	if md := ExportMarkdown(doc); strings.Contains(md, foldedCodeInfo) {
		t.Fatalf("an unfolded block kept the marker: %q", md)
	}
}

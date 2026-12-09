package editor

import (
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
)

// An empty task must survive a Markdown round trip: the file keeps the task
// marker, and reading it back finds a task block with empty text.
func TestEmptyTaskRoundTrips(t *testing.T) {
	for _, checked := range []bool{false, true} {
		b := document.NewBlock("task", "")
		b.Checked = checked
		doc := &document.Document{Format: "arcmd", Version: document.CurrentVersion, Blocks: []*document.Block{b}}

		md := ExportMarkdown(doc)
		if !strings.HasPrefix(md, "- [") {
			t.Fatalf("checked=%v exported %q; want a task item", checked, md)
		}
		again := ImportMarkdown(md)
		got := again.Blocks[0]
		if got.Kind != "task" || got.Checked != checked || got.Text() != "" {
			t.Fatalf("checked=%v round trip via %q -> kind=%s checked=%v text=%q",
				checked, md, got.Kind, got.Checked, got.Text())
		}
	}
}

package editor

import "testing"

// The "/" insertion menu used to open only in paragraphs and headings, so a
// line parsed into a task ("- [ ]") or another list item could no longer insert
// formatted blocks. It now opens in list items too.
func TestSlashMenuOpensInListItems(t *testing.T) {
	for _, md := range []string{"- [ ] 待办", "- 项目", "1. 有序"} {
		e, tt := newTester(md)
		focus(e, tt)
		tt.Frame()
		if len(e.Doc.Blocks) == 0 || e.Doc.Blocks[0].Kind == "paragraph" {
			t.Fatalf("%q: test setup did not parse a list item: %+v", md, e.Doc.Blocks)
		}
		e.SetSelection(0, e.Len())
		tt.Frame()
		tt.Type("/")
		tt.Frame()
		if !e.slashOpen {
			t.Fatalf("%q: slash menu did not open in a %s block", md, e.Doc.Blocks[0].Kind)
		}
	}
}

package editor

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Plain lines pasted inside a callout stay inside it as child paragraphs,
// wrapped by one callout block that keeps its tone.
func TestPasteMultiLineIntoCalloutStaysInside(t *testing.T) {
	e, tt := newTester("> [!NOTE]\n> 开头结尾\n")
	if len(e.Doc.Blocks) != 1 || e.Doc.Blocks[0].Kind != "callout" || len(e.Doc.Blocks[0].Children) != 0 {
		t.Fatalf("source is not a one-paragraph callout: %+v", e.Doc.Blocks)
	}
	focus(e, tt)
	e.SetSelection(ui.UTF16Len("开头"), ui.UTF16Len("开头"))
	tt.SetClipboard("A\nB")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()

	if len(e.Doc.Blocks) != 1 {
		t.Fatalf("paste spilled out of the callout: %d top-level blocks: %+v", len(e.Doc.Blocks), e.Doc.Blocks)
	}
	callout := e.Doc.Blocks[0]
	if !callout.IsQuoteContainer() {
		t.Fatal("the callout did not become a container")
	}
	want := []string{"开头", "A", "B", "结尾"}
	if len(callout.Children) != len(want) {
		t.Fatalf("children = %d, want %d: %+v", len(callout.Children), len(want), callout.Children)
	}
	for i, text := range want {
		if got := callout.Children[i].Text(); got != text {
			t.Fatalf("child %d = %q, want %q", i, got, text)
		}
		if callout.Children[i].Kind != "paragraph" {
			t.Fatalf("child %d kind = %q, want paragraph", i, callout.Children[i].Kind)
		}
	}
}

// Markdown pasted inside a callout becomes structured child blocks — a list
// stays a list, bold stays bold — under the callout's own color.
func TestPasteMarkdownIntoCalloutBecomesChildBlocks(t *testing.T) {
	e, tt := newTester("> [!WARNING]\n> 注意\n")
	if len(e.Doc.Blocks) != 1 || e.Doc.Blocks[0].Kind != "callout" {
		t.Fatalf("source is not a callout: %+v", e.Doc.Blocks)
	}
	focus(e, tt)
	e.SetSelection(ui.UTF16Len("注意"), ui.UTF16Len("注意"))
	tt.SetClipboard("- **粗**项\n- 次项")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()

	if len(e.Doc.Blocks) != 1 {
		t.Fatalf("list spilled out of the callout: %d top-level blocks: %+v", len(e.Doc.Blocks), e.Doc.Blocks)
	}
	callout := e.Doc.Blocks[0]
	if callout.Kind != "callout" || callout.Color != "yellow" {
		t.Fatalf("callout tone changed: kind=%q color=%q", callout.Kind, callout.Color)
	}
	if len(callout.Children) != 3 {
		t.Fatalf("children = %d, want 3 (lead-in + two items): %+v", len(callout.Children), callout.Children)
	}
	if got := callout.Children[0].Text(); got != "注意" {
		t.Fatalf("lead-in = %q, want 注意", got)
	}
	for i := 1; i < 3; i++ {
		if callout.Children[i].Kind != "bullet" {
			t.Fatalf("child %d kind = %q, want bullet", i, callout.Children[i].Kind)
		}
	}
	if runs := callout.Children[1].Runs; len(runs) == 0 || !runs[0].Style.Bold {
		t.Fatalf("the pasted bold did not survive: %+v", callout.Children[1].Runs)
	}
}

// Outside a callout the same paste keeps its ordinary behaviour: the lines
// become ordinary paragraphs of their own.
func TestPasteMultiLineOutsideCalloutUnchanged(t *testing.T) {
	e, tt := newTester("开头")
	focus(e, tt)
	e.SetSelection(ui.UTF16Len("开头"), ui.UTF16Len("开头"))
	tt.SetClipboard("A\nB")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()

	if len(e.Doc.Blocks) != 2 {
		t.Fatalf("top-level blocks = %d, want 2: %+v", len(e.Doc.Blocks), e.Doc.Blocks)
	}
	if got := e.Doc.Blocks[0].Text(); got != "开头A" {
		t.Fatalf("first paragraph = %q, want 开头A", got)
	}
	if got := e.Doc.Blocks[1].Text(); got != "B" {
		t.Fatalf("second paragraph = %q, want B", got)
	}
}

// A code block keeps its own rules: pasted lines stay literal inside it.
func TestPasteMultiLineInsideCodeBlockUnchanged(t *testing.T) {
	e, tt := newTester("```\n开头\n```")
	if len(e.Doc.Blocks) != 1 || e.Doc.Blocks[0].Kind != "code" {
		t.Fatalf("source is not a code block: %+v", e.Doc.Blocks)
	}
	focus(e, tt)
	e.SetSelection(ui.UTF16Len("开头"), ui.UTF16Len("开头"))
	tt.SetClipboard("A\nB")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()

	if len(e.Doc.Blocks) != 1 || e.Doc.Blocks[0].Kind != "code" {
		t.Fatalf("code block was split: %+v", e.Doc.Blocks)
	}
	if got := e.Doc.Blocks[0].Text(); got != "开头A\nB" {
		t.Fatalf("code text = %q, want 开头A\\nB", got)
	}
}

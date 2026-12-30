package editor

import (
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/egoist/mygo/ui"
)

// deepSeekCodeBlocks collects every code block of doc, nested ones included, so
// the fence tests do not assume a top-level block.
func deepSeekCodeBlocks(blocks []*document.Block) []*document.Block {
	var out []*document.Block
	var walk func([]*document.Block)
	walk = func(list []*document.Block) {
		for _, b := range list {
			if b == nil {
				continue
			}
			if b.Kind == "code" {
				out = append(out, b)
			}
			walk(b.Children)
		}
	}
	walk(blocks)
	return out
}

// TestDeepSeekFenceStrictImport checks which fence lines become a DeepSeek
// block: only "d" glued to at least three backticks opens one, so "d ```",
// "dxxx" and prose stay what they were, and a plain fence stays a plain block.
func TestDeepSeekFenceStrictImport(t *testing.T) {
	cases := []struct {
		name  string
		src   string
		codes int
		deep  bool
	}{
		{"three backticks", "d```go\npackage main\n```\n", 1, true},
		{"four backticks", "d````go\npackage main\n````\n", 1, true},
		{"space after d", "d ```go\npackage main\n", 0, false},
		{"prose after d", "dxxx\n", 0, false},
		{"plain fence", "```go\npackage main\n```\n", 1, false},
		// A fence inside a list item is reported by the parser at the item's
		// content column, so the import check matches the whole line.
		{"list item", "- d```go\n  package main\n  ```\n", -1, true},
	}
	for _, tc := range cases {
		codes := deepSeekCodeBlocks(ImportMarkdown(tc.src).Blocks)
		if tc.codes >= 0 && len(codes) != tc.codes {
			t.Fatalf("%s: %d code blocks, want %d", tc.name, len(codes), tc.codes)
		}
		if tc.codes < 0 && len(codes) == 0 {
			t.Fatalf("%s: no code block came out", tc.name)
		}
		for _, b := range codes {
			if b.DeepSeek != tc.deep {
				t.Fatalf("%s: DeepSeek = %v, want %v", tc.name, b.DeepSeek, tc.deep)
			}
		}
	}
}

// TestDeepSeekFenceMixedWithPlainFence checks that a "d```" line inside an
// ordinary fence is body text, not a new DeepSeek block.
func TestDeepSeekFenceMixedWithPlainFence(t *testing.T) {
	src := "```markdown\nd```go\nx\n```\n"
	codes := deepSeekCodeBlocks(ImportMarkdown(src).Blocks)
	if len(codes) != 1 {
		t.Fatalf("%d code blocks, want 1", len(codes))
	}
	if codes[0].DeepSeek {
		t.Fatal("a d``` line inside a plain fence became a DeepSeek block")
	}
	if !strings.Contains(codes[0].Text(), "d```go") {
		t.Fatalf("plain fence body = %q, want the d``` line kept", codes[0].Text())
	}
}

// TestDeepSeekFenceRoundTrip checks that export writes the fence back with its
// leading "d" and that reimporting keeps the block a DeepSeek one, including a
// body that forces a longer fence and info markers such as arcmd-folded.
func TestDeepSeekFenceRoundTrip(t *testing.T) {
	src := "d```go\nprintln(1)\n```\n"
	doc := ImportMarkdown(src)
	out := ExportMarkdown(doc)
	if !strings.HasPrefix(out, "d```go") {
		t.Fatalf("exported %q, want the fence to keep its leading d", out)
	}
	back := deepSeekCodeBlocks(ImportMarkdown(out).Blocks)
	if len(back) != 1 || !back[0].DeepSeek || back[0].Text() != "println(1)" {
		t.Fatalf("reimported %+v, want one DeepSeek block with the same body", back)
	}

	// A body holding a fence lengthens the fence; the "d" stays in front.
	nested := ImportMarkdown("d````go\na\n```\nb\n````\n")
	nestedOut := ExportMarkdown(nested)
	if !strings.HasPrefix(nestedOut, "d````go") {
		t.Fatalf("exported %q, want a four-backtick fence behind the d", nestedOut)
	}
	if again := deepSeekCodeBlocks(ImportMarkdown(nestedOut).Blocks); len(again) != 1 || !again[0].DeepSeek {
		t.Fatalf("nested fence reimported %+v, want one DeepSeek block", again)
	}

	// Folded state rides in the info string, after the fence and its prefix.
	doc.Blocks[0].Folded = true
	foldedOut := ExportMarkdown(doc)
	if !strings.HasPrefix(foldedOut, "d```go ") || !strings.Contains(foldedOut, "arcmd-folded") {
		t.Fatalf("exported folded block %q, want the d fence plus arcmd-folded", foldedOut)
	}
	if again := deepSeekCodeBlocks(ImportMarkdown(foldedOut).Blocks); len(again) != 1 || !again[0].DeepSeek || !again[0].Folded {
		t.Fatalf("folded block reimported %+v, want DeepSeek and folded", again)
	}
}

// TestPlainFenceRoundTripUnchanged checks that an ordinary fence exports and
// reimports byte for byte, with no "d" added and no DeepSeek mark.
func TestPlainFenceRoundTripUnchanged(t *testing.T) {
	src := "```go\nprintln(1)\n```\n"
	out := ExportMarkdown(ImportMarkdown(src))
	if strings.Contains(out, "d```") {
		t.Fatalf("exported %q, want no d fence", out)
	}
	if !strings.Contains(out, "```go\nprintln(1)\n```") {
		t.Fatalf("exported %q, want the plain fence kept", out)
	}
	codes := deepSeekCodeBlocks(ImportMarkdown(out).Blocks)
	if len(codes) != 1 || codes[0].DeepSeek {
		t.Fatalf("reimported %+v, want one plain code block", codes)
	}
}

// TestDeepSeekBlockJSONRoundTrip checks that the mark survives Encode/Decode,
// that a save keeps the document at version 23, and that SameBlock sees it.
func TestDeepSeekBlockJSONRoundTrip(t *testing.T) {
	doc := ImportMarkdown("d```go\nx\n```\n")
	if len(doc.Blocks) != 1 || !doc.Blocks[0].DeepSeek {
		t.Fatalf("imported %+v, want one DeepSeek block", doc.Blocks)
	}
	for _, encode := range []func() (string, error){doc.Encode, doc.EncodeFile} {
		encoded, err := encode()
		if err != nil {
			t.Fatalf("encode: %v", err)
		}
		back, err := document.Decode(encoded)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}
		if back.Version != document.CurrentVersion {
			t.Fatalf("decoded version = %d, want %d", back.Version, document.CurrentVersion)
		}
		if len(back.Blocks) != 1 || !back.Blocks[0].DeepSeek {
			t.Fatalf("decoded %+v, want the DeepSeek mark kept", back.Blocks)
		}
		if !document.SameBlock(doc.Blocks[0], back.Blocks[0]) {
			t.Fatal("SameBlock does not see the DeepSeek mark")
		}
	}
}

// TestDeepSeekVersionMigrationKeepsOlderDocuments checks that a version 22
// document without a DeepSeek block still opens, and that one claiming the
// mark before its version is refused rather than guessed at.
func TestDeepSeekVersionMigrationKeepsOlderDocuments(t *testing.T) {
	plain := `{"format":"arcmd","version":22,"blocks":[{"id":"p1","kind":"paragraph","runs":[{"text":"hello"}]}]}`
	doc, err := document.Decode(plain)
	if err != nil {
		t.Fatalf("a version 22 document was refused: %v", err)
	}
	if doc.Version != document.CurrentVersion {
		t.Fatalf("migrated version = %d, want %d", doc.Version, document.CurrentVersion)
	}

	damaged := `{"format":"arcmd","version":22,"blocks":[{"id":"c1","kind":"code","deepSeek":true,"runs":[{"text":"x"}]}]}`
	if _, err := document.Decode(damaged); err == nil {
		t.Fatal("a version 22 document with a DeepSeek block was accepted")
	}
}

// TestDeepSeekCardLayoutNoGutterWraps checks the card's layout after the
// official chat-demo redesign: no traffic-light dots, no line-number gutter,
// 13px/22px text with 16px padding, and ordinary soft wrapping.
func TestDeepSeekCardLayoutNoGutterWraps(t *testing.T) {
	e, tt := newTester("d```go\nfunc main() {}\n```\n\n```go\nfunc main() {}\n```\n")
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if len(e.Doc.Blocks) != 2 {
		t.Fatalf("%d blocks, want 2", len(e.Doc.Blocks))
	}
	deep, plain := e.Doc.Blocks[0], e.Doc.Blocks[1]
	if !deep.DeepSeek || plain.DeepSeek {
		t.Fatalf("DeepSeek marks = %v/%v, want true/false", deep.DeepSeek, plain.DeepSeek)
	}

	d := findCodeDecoration(t, e, deep.ID)
	if !d.codeDeepSeek {
		t.Fatal("decoration lost the DeepSeek mark")
	}
	if codeHasWindowDots(d) {
		t.Fatal("DeepSeek card drew traffic-light dots")
	}
	if d.codeNoWrap || e.isCodeNoWrap(deep) {
		t.Fatal("DeepSeek card should soft-wrap like the official pre-wrap block")
	}
	if e.isCodeNoWrap(plain) {
		t.Fatal("a plain code block inherited a no-wrap default")
	}

	deepMetrics := e.blockMetrics(deep, 740, false)
	plainMetrics := e.blockMetrics(plain, 740, false)
	if deepMetrics.left >= plainMetrics.left {
		t.Fatalf("DeepSeek left inset = %g, want it under the plain gutter %g", deepMetrics.left, plainMetrics.left)
	}
	if deepMetrics.left != 16 || deepMetrics.top != 56 {
		t.Fatalf("DeepSeek padding = left %g top %g, want 16 and 56", deepMetrics.left, deepMetrics.top)
	}
	if deepMetrics.font.Size != 13 {
		t.Fatalf("DeepSeek code size = %g, want 13", deepMetrics.font.Size)
	}
}

package editor

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestGuessCodeLanguage(t *testing.T) {
	cases := []struct {
		lang string
		src  string
	}{
		{"go", "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"hi\")\n}\n"},
		{"python", "def add(a, b):\n    return a + b\n\nprint(add(1, 2))\n"},
		{"javascript", "const x = 1;\nfunction greet(name) {\n  console.log(name);\n}\n"},
		{"typescript", "interface User {\n  name: string;\n}\nconst u: User = { name: \"a\" };\n"},
		{"json", "{\n  \"a\": [1, 2, 3]\n}\n"},
		{"rust", "fn main() {\n    let mut x = 1;\n    println!(\"{}\", x);\n}\n"},
		{"sql", "SELECT id, name FROM users WHERE id = 1 ORDER BY name;"},
		{"bash", "#!/bin/bash\necho \"hi\"\n"},
		{"html", "<!DOCTYPE html>\n<html><body><p>hi</p></body></html>\n"},
		{"cpp", "#include <iostream>\nusing namespace std;\nint main() { cout << 1; return 0; }"},
		{"c", "#include <stdio.h>\nint main() { printf(\"hi\"); return 0; }"},
		{"java", "public class Main {\n  public static void main(String[] args) {\n    System.out.println(\"hi\");\n  }\n}"},
		{"csharp", "using System;\nnamespace App {\n  class P { static void Main() { Console.WriteLine(\"hi\"); } }\n}"},
		{"yaml", "name: arc\nversion: 1\nitems:\n  - one\n  - two\n"},
		{"css", ".box {\n  color: red;\n  padding: 4px;\n}\n"},
	}
	for _, tc := range cases {
		if got := guessCodeLanguage(tc.src); got != tc.lang {
			t.Errorf("guessCodeLanguage(%.40q...) = %q, want %q", tc.src, got, tc.lang)
		}
	}
	if got := guessCodeLanguage("hello there, just some notes."); got != "" {
		t.Errorf("plain prose guessed as %q, want no language", got)
	}
	if got := guessCodeLanguage("   \n\t"); got != "" {
		t.Errorf("empty text guessed as %q", got)
	}
}

// The quick strip carries a DeepSeek icon that inserts a DeepSeek web-chat
// style code block directly.
func TestSlashQuickDeepSeekCodeBlock(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	tt.Type("/")
	tt.Advance(150 * time.Millisecond)
	if !e.slashOpen {
		t.Fatal("slash menu did not open")
	}
	var item insertion
	found := false
	for _, en := range e.slashEntries() {
		if en.grid && en.item.kind == "deepseek-code" {
			item, found = en.item, true
			break
		}
	}
	if !found {
		t.Fatal("the quick strip has no DeepSeek code block icon")
	}
	e.insertItem(item)
	tt.Frame()
	if len(e.Doc.Blocks) == 0 || e.Doc.Blocks[0].Kind != "code" || !e.Doc.Blocks[0].DeepSeek {
		t.Fatalf("DeepSeek quick icon inserted %+v, want a DeepSeek code block", e.Doc.Blocks)
	}
	if e.slashOpen {
		t.Fatal("slash menu should close after inserting")
	}
}

// The default-style preference decides what a plain code block becomes, for
// both the code command and a typed ``` fence; existing blocks are untouched.
func TestDefaultCodeStyleOption(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	changeOptions(e, func(o *Options) { o.DefaultCodeDeepSeek = true })
	tt.Frame()
	var code insertion
	for _, it := range insertions {
		if it.kind == "code" {
			code = it
		}
	}
	e.insertItem(code)
	tt.Frame()
	if len(e.Doc.Blocks) == 0 || e.Doc.Blocks[0].Kind != "code" || !e.Doc.Blocks[0].DeepSeek {
		t.Fatalf("code command with the DeepSeek default produced %+v", e.Doc.Blocks)
	}

	// With the option off, the same command makes an ordinary code block.
	e3, tt3 := newTester("")
	focus(e3, tt3)
	e3.insertItem(code)
	tt3.Frame()
	if len(e3.Doc.Blocks) == 0 || e3.Doc.Blocks[0].Kind != "code" || e3.Doc.Blocks[0].DeepSeek {
		t.Fatalf("code command without the option produced %+v", e3.Doc.Blocks)
	}
}

// Pasting a snippet into a code block that has no language guesses one from
// the text, and never replaces a language the reader chose.
func TestPasteDetectsCodeLanguage(t *testing.T) {
	e, tt := newTester("```\n\n```\n")
	focus(e, tt)
	e.SetSelection(0, 0)
	tt.SetClipboard("def add(a, b):\n    return a + b\n\nprint(add(1, 2))\n")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if got := e.Doc.Blocks[0].Language; got != "python" {
		t.Fatalf("language after pasting Python = %q, want python", got)
	}

	e2, tt2 := newTester("```go\n\n```\n")
	focus(e2, tt2)
	e2.SetSelection(0, 0)
	tt2.SetClipboard("def add(a, b):\n    return a + b\n")
	tt2.Key(ui.Cmd, ui.KeyV)
	tt2.Frame()
	if got := e2.Doc.Blocks[0].Language; got != "go" {
		t.Fatalf("a reader-chosen language was replaced: %q", got)
	}
}

// The code header reads 「语言 | 名称」: a short rule sits between the language
// pill and the name box that can be dragged wider.
func TestCodeHeaderLanguageNameSeparator(t *testing.T) {
	e, tt := newTester("```go\nprintln(1)\n```\n")
	tt.Frame()
	var d decoration
	found := false
	for _, dc := range e.decorations {
		if dc.kind == "code" && dc.id != "" {
			d, found = *dc, true
			break
		}
	}
	if !found {
		t.Fatal("missing code card decoration")
	}
	lb := languageButton(d)
	sep := codeNameSeparatorRect(d)
	box := codeNameBoxRect(d)
	if sep.W <= 0 || sep.H <= 0 {
		t.Fatalf("missing separator between language and name: %+v", sep)
	}
	if sep.X < lb.X+lb.W {
		t.Fatalf("separator %+v overlaps the language pill %+v", sep, lb)
	}
	if box.W <= 0 || box.X < sep.X+sep.W {
		t.Fatalf("name box %+v does not start after separator %+v", box, sep)
	}
	if sep.Y < d.rect.Y || sep.Y+sep.H > d.rect.Y+codeHeaderHeight(1) {
		t.Fatalf("separator %+v escapes the header", sep)
	}
}

// Double-clicking the header folds and unfolds a code card, DeepSeek style
// included, and the bottom edge stays draggable for its height.
func TestDeepSeekCodeHeaderDoubleClickAndHeightResize(t *testing.T) {
	src := "d```\n" + strings.Repeat("println(1)\n", 24) + "```\n"
	e, tt := newTester(src)
	tt.Frame()
	if len(e.Doc.Blocks) == 0 || !e.Doc.Blocks[0].DeepSeek {
		t.Fatalf("expected a DeepSeek code block, got %+v", e.Doc.Blocks)
	}
	var d decoration
	found := false
	for _, dc := range e.decorations {
		if dc.kind == "code" && dc.id == e.Doc.Blocks[0].ID {
			d, found = *dc, true
			break
		}
	}
	if !found {
		t.Fatal("missing DeepSeek card decoration")
	}
	if codeResizeEdgeRect(d).W <= 0 {
		t.Fatalf("DeepSeek card has no height-resize edge: %+v", codeResizeEdgeRect(d))
	}
	// Double click on the empty part of the header toggles the fold.
	x := d.rect.X + d.rect.W/2
	y := d.rect.Y + codeHeaderHeight(1)/2
	if !e.handleCodeCardPointer(d, x, y, 2) {
		t.Fatal("header double click was not handled")
	}
	if !e.Doc.Blocks[0].Folded {
		t.Fatal("double click on the DeepSeek header did not fold the block")
	}
	if !e.handleCodeCardPointer(d, x, y, 2) || e.Doc.Blocks[0].Folded {
		t.Fatal("second header double click did not unfold the block")
	}
	tt.Frame()
	// Drag the bottom edge upward to give the card a custom height.
	start := e.Doc.Blocks[0].CodeHeight
	e.startCodeResize(d, d.rect.Y+d.rect.H-2)
	e.updateCodeResize(d.rect.Y + d.rect.H - 2 - 120)
	e.finishCodeResize(false)
	tt.Frame()
	if got := e.Doc.Blocks[0].CodeHeight; got <= 0 || got == start {
		t.Fatalf("dragging the DeepSeek card edge did not store a height: %v (was %v)", got, start)
	}
}

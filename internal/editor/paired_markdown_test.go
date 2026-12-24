package editor

import (
	"slices"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/egoist/mygo/ui"
)

func TestFillInlineMarkdown(t *testing.T) {
	for _, tc := range []struct {
		open, close string
		style       document.Style
	}{
		{"**", "**", document.Style{Bold: true}},
		{"__", "__", document.Style{Bold: true}},
		{"*", "*", document.Style{Italic: true}},
		{"_", "_", document.Style{Italic: true}},
		{"`", "`", document.Style{Code: true}},
		{"[", "](https://example.com)", document.Style{Link: "https://example.com"}},
		{"***", "***", document.Style{Bold: true, Italic: true}},
		{"~~", "~~", document.Style{Strike: true}},
		{"~", "~", document.Style{Strike: true}},
		{"==", "==", document.Style{Highlight: "light-yellow"}},
	} {
		t.Run(tc.open, func(t *testing.T) {
			e, tt := newTester("")
			focus(e, tt)
			typeKeys(tt, tc.open+tc.close)
			if e.Text() != tc.open+tc.close {
				t.Fatalf("empty markers changed to %q", e.Text())
			}
			for range tc.close {
				tt.Key(0, ui.KeyLeft)
			}
			typeKeys(tt, "加粗😀")
			want := []document.Run{{Text: "加粗😀", Style: tc.style}}
			if got := e.Doc.Blocks[0].Runs; !slices.Equal(got, want) || e.Caret != document.Len("加粗😀") {
				t.Fatalf("filled runs %+v at %d, want %+v", got, e.Caret, want)
			}
			tt.Key(0, ui.KeyTab)
			tt.Type("。")
			want = append(want, document.Run{Text: "。"})
			if got := e.Doc.Blocks[0].Runs; !slices.Equal(got, want) {
				t.Fatalf("after Tab: %+v", got)
			}
			md := ExportMarkdown(e.Committed())
			if got := ImportMarkdown(md).Blocks[0].Runs; !slices.Equal(got, want) {
				t.Fatalf("reopening %q gave %+v", md, got)
			}
		})
	}
}

func TestFillInlineCommitAndRollback(t *testing.T) {
	for _, mode := range []string{"type", "compose", "range", "unmark"} {
		t.Run(mode, func(t *testing.T) {
			e, tt := newTester("前😀后")
			focus(e, tt)
			p := document.Len("前😀")
			e.SetSelection(p, p)
			typeKeys(tt, "****")
			e.SetSelection(p+2, p+2)
			const content = "加粗😀"
			if mode != "type" {
				tt.Compose("jia", 3)
				tt.Compose("jiacu", 5)
				if e.Text() != "前😀****后" || e.Committed().Blocks[0].Text() != "前😀****后" {
					t.Fatalf("preedit leaked into committed text %q", e.Text())
				}
			}
			switch mode {
			case "range":
				r, ok := e.MarkedRange()
				if !ok {
					t.Fatal("missing preedit")
				}
				e.ReplaceText(&r, content)
			case "unmark":
				tt.Compose(content, 3)
				e.UnmarkText()
			default:
				tt.Type(content)
			}
			want := []document.Run{{Text: "前😀"}, {Text: content, Style: document.Style{Bold: true}}, {Text: "后"}}
			if got := e.Doc.Blocks[0].Runs; e.Composing() || !slices.Equal(got, want) || e.Caret != p+document.Len(content) {
				t.Fatalf("commit left %+v at %d, composing=%v", got, e.Caret, e.Composing())
			}
			tt.Key(0, ui.KeyBackspace)
			if e.Text() != "前😀**加粗😀**后" || e.Caret != p+2+document.Len(content) || e.CurrentStyle().Bold {
				t.Fatalf("rollback left %q at %d, style %+v", e.Text(), e.Caret, e.CurrentStyle())
			}
			tt.Key(ui.Cmd, ui.KeyZ)
			tt.Key(ui.Cmd, ui.KeyZ)
			if e.Text() != "前😀****后" || e.Caret != p+2 || e.Composing() {
				t.Fatalf("undo left %q at %d", e.Text(), e.Caret)
			}
			tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
			if !slices.Equal(e.Doc.Blocks[0].Runs, want) {
				t.Fatalf("redo left %+v", e.Doc.Blocks[0].Runs)
			}
		})
	}
}

func TestFillInlinePreservesSurroundings(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	typeKeys(tt, "(****")
	e.SetSelection(3, 3)
	tt.Compose("jia", 3)
	tt.Compose("", 0)
	if e.Text() != "(****)" || e.Caret != 3 || e.Composing() {
		t.Fatalf("cancel left %q at %d", e.Text(), e.Caret)
	}
	tt.Compose("jia", 3)
	tt.Type("加")
	tt.Compose("cu", 2)
	tt.Type("粗")
	tt.Key(0, ui.KeyRight)
	if e.CurrentStyle().Bold || e.Caret != 3 {
		t.Fatalf("Right did not leave bold at the inner edge: %q at %d", e.Text(), e.Caret)
	}
	tt.Type("。")
	tt.Key(0, ui.KeyTab)
	if e.Text() != "(加粗。)" || e.Caret != e.Len() || e.Doc.Blocks[0].Runs[1].Text != "加粗" || !e.Doc.Blocks[0].Runs[1].Style.Bold {
		t.Fatalf("outer pair or formatting changed: %+v at %d", e.Doc.Blocks[0].Runs, e.Caret)
	}
}

func TestFillInlineCommentOffsets(t *testing.T) {
	e := New("")
	e.ReplaceText(nil, "前****后")
	b := e.Doc.Blocks[0]
	b.Comments = []document.InlineComment{{Offset: 1, Text: "<!--left-->"}, {Offset: 5, Text: "<!--right-->"}}
	e.SetSelection(3, 3)
	e.ReplaceText(nil, "😀")
	if len(b.Comments) != 2 || b.Comments[0].Offset != 1 || b.Comments[1].Offset != 3 {
		t.Fatalf("filled comments %+v", b.Comments)
	}
	if !e.rollbackSmartInput() || b.Text() != "前**😀**后" || len(b.Comments) != 2 || b.Comments[0].Offset != 1 || b.Comments[1].Offset != 7 {
		t.Fatalf("rollback comments %+v", b.Comments)
	}
}

func TestTypedInlineUnderscoresAndLink(t *testing.T) {
	for _, tc := range []struct {
		src   string
		style document.Style
	}{
		{"__内容__", document.Style{Bold: true}},
		{"_内容_", document.Style{Italic: true}},
		{"[内容](https://example.org)", document.Style{Link: "https://example.org"}},
		{"[内容](docs/topic.md#section)", document.Style{Link: "docs/topic.md#section"}},
	} {
		t.Run(tc.src, func(t *testing.T) {
			e, tt := newTester("")
			focus(e, tt)
			typeKeys(tt, tc.src)
			if got := e.Doc.Blocks[0].Runs; len(got) != 1 || got[0].Text != "内容" || got[0].Style != tc.style || e.CurrentStyle() != (document.Style{}) {
				t.Fatalf("typed %q gave %+v, typing %+v", tc.src, got, e.CurrentStyle())
			}
			tt.Key(0, ui.KeyBackspace)
			if e.Text() != tc.src || e.Caret != document.Len(tc.src) || e.CurrentStyle() != (document.Style{}) {
				t.Fatalf("rollback left %q at %d", e.Text(), e.Caret)
			}
		})
	}
}

func TestFillInlineLiteralContexts(t *testing.T) {
	for _, tc := range []struct {
		left, right, insert string
	}{
		{"\\**", "**", "字"}, {"**", "*", "字"}, {"**", "**", "*"}, {"*", "*", " "},
		{"foo_", "_bar", "id"}, {"___", "__", "字"}, {"``", "``", "x"},
		{"`**", "**`", "x"}, {"<!--**", "**-->", "x"}, {"$**", "**$", "x"},
		{"https://example.org/**", "**", "x"}, {"![", "](pic.jpg)", "alt"},
		{"[[", "](page)]", "title"}, {"[", "]()", "title"}, {"[", "](javascript:alert(1))", "title"},
		{"[", "](https://example.org", "title"}, {"[", "](other.md \"Title\")", "title"},
	} {
		t.Run(tc.left+"|"+tc.right, func(t *testing.T) {
			e, tt := newTester("")
			focus(e, tt)
			e.Engine.ReplaceLiteral(0, 0, tc.left+tc.right)
			at := document.Len(tc.left)
			e.SetSelection(at, at)
			tt.Type(tc.insert)
			if got := e.Text(); got != tc.left+tc.insert+tc.right {
				t.Fatalf("literal input became %q", got)
			}
		})
	}
	for _, src := range []string{"some_variable_name", "snake__case__word", "\\_literal_", "[label](javascript:x)", "\\[label](example.com)", "`_literal_`"} {
		e, tt := newTester("")
		focus(e, tt)
		typeKeys(tt, src)
		for _, run := range e.Doc.Blocks[0].Runs {
			if run.Style.Italic || run.Style.Bold || run.Style.Link != "" {
				t.Errorf("typing %q changed formatting: %+v", src, run)
			}
		}
	}
}

func TestFillInlineExitAfterCorrection(t *testing.T) {
	for _, delim := range []string{"**", "`"} {
		e, tt := newTester("")
		focus(e, tt)
		typeKeys(tt, "("+delim+delim)
		e.SetSelection(1+len(delim), 1+len(delim))
		typeKeys(tt, "ab")
		tt.Key(0, ui.KeyBackspace)
		tt.Type("c")
		tt.Key(0, ui.KeyTab)
		tt.Type("!")
		tt.Key(0, ui.KeyTab)
		want := []document.Run{
			{Text: "("},
			{Text: "ac", Style: document.Style{Bold: delim == "**", Code: delim == "`"}},
			{Text: "!)"},
		}
		if got := e.Doc.Blocks[0].Runs; !slices.Equal(got, want) || e.Caret != e.Len() {
			t.Fatalf("correction inside %s left %+v at %d", delim, got, e.Caret)
		}
	}
}

func TestFillInlineInputGuards(t *testing.T) {
	for _, mode := range []string{"disabled", "read only", "code block", "code span", "link", "selection", "replace range", "IME replacement", "paste"} {
		t.Run(mode, func(t *testing.T) {
			e, tt := newTester("")
			focus(e, tt)
			text := "****"
			if mode == "selection" || mode == "replace range" || mode == "IME replacement" {
				text = "**x**"
			}
			e.Engine.ReplaceLiteral(0, 0, text)
			e.SetSelection(2, 2)
			switch mode {
			case "disabled":
				changeOptions(e, func(o *Options) { o.NoAutoPair = true })
			case "read only":
				e.SetReadOnly(true)
			case "code block":
				e.Engine.SetKind("code", 0)
			case "code span", "link":
				e.SetSelection(0, 4)
				if mode == "link" {
					e.Engine.SetLink("https://example.org")
				} else {
					e.Engine.Toggle("code")
				}
				e.SetSelection(2, 2)
			case "selection":
				e.SetSelection(2, 3)
			case "IME replacement":
				e.SetSelection(2, 3)
				tt.Compose("wen", 3)
			}
			switch mode {
			case "paste":
				tt.SetClipboard("文")
				tt.Key(ui.Cmd, ui.KeyV)
			case "replace range":
				r := ui.TextInputRange{Start: 2, End: 3}
				e.ReplaceText(&r, "文")
			default:
				tt.Type("文")
			}
			want := "**文**"
			if mode == "read only" {
				want = text
			}
			if e.Text() != want || e.CurrentStyle().Bold || e.inFilledInline() {
				t.Fatalf("%s unexpectedly converted: %+v", mode, e.Doc.Blocks[0].Runs)
			}
		})
	}
}

func TestFillInlineLinkWithUnicodeDestination(t *testing.T) {
	e, tt := newTester("参考文献。")
	focus(e, tt)
	e.SetSelection(4, 4)
	const src = "[](文档/说明(附录).md)"
	tt.Type(src)
	e.SetSelection(5, 5)
	tt.Compose("x", 1)
	tt.Type("详情😀")
	if got := e.Doc.Blocks[0].Runs; len(got) != 3 || got[1].Text != "详情😀" || got[1].Style.Link != "文档/说明(附录).md" || e.Caret != 8 {
		t.Fatalf("link label %+v at %d", got, e.Caret)
	}
	tt.Key(0, ui.KeyBackspace)
	if e.Text() != "参考文献[详情😀](文档/说明(附录).md)。" || e.Caret != 9 || e.CurrentStyle().Link != "" {
		t.Fatalf("rollback left %q at %d", e.Text(), e.Caret)
	}
}

func TestManualLiveInlineMarkdownWithAutoPairDisabled(t *testing.T) {
	cases := []struct {
		name   string
		src    string
		wantMD string
		style  document.Style
	}{
		{"italic star", "*斜体*", "*斜体*", document.Style{Italic: true}},
		{"bold star", "**加粗**", "**加粗**", document.Style{Bold: true}},
		{"bold italic star", "***粗斜***", "***粗斜***", document.Style{Bold: true, Italic: true}},
		{"italic underscore", "_斜体_", "*斜体*", document.Style{Italic: true}},
		{"bold underscore", "__加粗__", "**加粗**", document.Style{Bold: true}},
		{"bold italic underscore", "___粗斜___", "***粗斜***", document.Style{Bold: true, Italic: true}},
		{"strike single tilde", "~删除~", "~~删除~~", document.Style{Strike: true}},
		{"strike double tilde", "~~删除~~", "~~删除~~", document.Style{Strike: true}},
		{"highlight equals", "==高亮==", "<mark>高亮</mark>", document.Style{Highlight: "light-yellow"}},
		{"inline code backtick", "`code`", "`code`", document.Style{Code: true}},
		{"inline link", "[链接](https://example.org)", "[链接](https://example.org)", document.Style{Link: "https://example.org"}},
		{"inline html underline", "<u>下划线</u>", "<u>下划线</u>", document.Style{Underline: true}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, tt := newTester("")
			focus(e, tt)
			changeOptions(e, func(o *Options) { o.NoAutoPair = true })
			typeKeys(tt, tc.src)
			got := e.Doc.Blocks[0].Runs
			if len(got) != 1 || got[0].Style != tc.style || e.CurrentStyle() != (document.Style{}) {
				t.Fatalf("NoAutoPair typing %q gave runs %+v, typing style %+v", tc.src, got, e.CurrentStyle())
			}
			// Exported Markdown must preserve the compiled syntax rather than escaping literal markers.
			if md := strings.TrimSpace(ExportMarkdown(e.Committed())); md != tc.wantMD {
				t.Fatalf("ExportMarkdown(%q) = %q, want %q", tc.src, md, tc.wantMD)
			}
			// Immediate Backspace rolls back to the literal delimiters.
			tt.Key(0, ui.KeyBackspace)
			if e.Text() != tc.src || e.CurrentStyle() != (document.Style{}) {
				t.Fatalf("rollback of %q left %q (style %+v)", tc.src, e.Text(), e.CurrentStyle())
			}
		})
	}
}

func TestAutoPairDisabledGuardsSmartTypographyAndIME(t *testing.T) {
	t.Run("brackets quotes and dollars do not auto-pair or wrap selection", func(t *testing.T) {
		e, tt := newTester("")
		focus(e, tt)
		changeOptions(e, func(o *Options) { o.NoAutoPair = true })
		for _, ch := range []string{"(", "[", "{", "\"", "'", "（", "“", "$"} {
			e.SetSelection(0, e.Len())
			tt.Key(0, ui.KeyBackspace)
			tt.Type(ch)
			if e.Text() != ch {
				t.Fatalf("NoAutoPair typing %q produced %q", ch, e.Text())
			}
		}
		e.SetSelection(0, e.Len())
		tt.Key(0, ui.KeyBackspace)
		typeKeys(tt, "hello")
		e.SetSelection(0, e.Len())
		tt.Type("(")
		if e.Text() != "(" {
			t.Fatalf("NoAutoPair wrapped selection instead of replacing: %q", e.Text())
		}
	})

	t.Run("unclosed inline code keeps stars and dashes literal", func(t *testing.T) {
		e, tt := newTester("")
		focus(e, tt)
		changeOptions(e, func(o *Options) { o.NoAutoPair = true })
		typeKeys(tt, "`*bold* -- a...b`")
		want := []document.Run{{Text: "*bold* -- a...b", Style: document.Style{Code: true}}}
		if got := e.Doc.Blocks[0].Runs; !slices.Equal(got, want) {
			t.Fatalf("unclosed inline code leaked live compile: %+v", got)
		}
	})

	t.Run("forward star completion and IME commits work with NoAutoPair", func(t *testing.T) {
		// Forward completion: existing "hello*" + typing leading "*".
		e, tt := newTester("")
		focus(e, tt)
		changeOptions(e, func(o *Options) { o.NoAutoPair = true })
		typeKeys(tt, "hello*")
		e.SetSelection(0, 0)
		tt.Type("*")
		if got := e.Doc.Blocks[0].Runs; len(got) != 1 || got[0].Text != "hello" || !got[0].Style.Italic {
			t.Fatalf("forward star completion failed: %+v", got)
		}

		// Caret range ReplaceText(&sel, "*") and IME composed commits.
		for _, mode := range []string{"at caret", "composed star", "composed word+star"} {
			t.Run(mode, func(t *testing.T) {
				e, tt := newTester("")
				focus(e, tt)
				changeOptions(e, func(o *Options) { o.NoAutoPair = true })
				typeKeys(tt, "*")
				switch mode {
				case "at caret":
					tt.Type("中文")
					r := e.Selection().Range
					e.ReplaceText(&r, "*")
				case "composed star":
					tt.Type("中文")
					tt.Compose("*", 1)
					r, ok := e.MarkedRange()
					if !ok {
						t.Fatal("missing marked range")
					}
					e.ReplaceText(&r, "*")
				case "composed word+star":
					tt.Compose("zhongwen", 8)
					r, ok := e.MarkedRange()
					if !ok {
						t.Fatal("missing marked range")
					}
					e.ReplaceText(&r, "中文*")
				}
				want := []document.Run{{Text: "中文", Style: document.Style{Italic: true}}}
				if got := e.Doc.Blocks[0].Runs; !slices.Equal(got, want) || e.Composing() || e.CurrentStyle().Italic {
					t.Fatalf("%s left runs %+v, composing=%v, typing=%+v", mode, got, e.Composing(), e.CurrentStyle())
				}
			})
		}
	})

	t.Run("smart dash rule and ellipsis work with NoAutoPair", func(t *testing.T) {
		e, tt := newTester("")
		focus(e, tt)
		changeOptions(e, func(o *Options) { o.NoAutoPair = true })
		typeKeys(tt, "a--b...")
		if e.Text() != "a—b…" {
			t.Fatalf("smart typography with NoAutoPair got %q, want %q", e.Text(), "a—b…")
		}
		e.SetSelection(0, e.Len())
		tt.Key(0, ui.KeyBackspace)
		typeKeys(tt, "---")
		if len(e.Doc.Blocks) < 1 || e.Doc.Blocks[0].Kind != "rule" {
			t.Fatalf("triple dash did not create rule with NoAutoPair: %+v", e.Doc.Blocks)
		}
	})

	t.Run("escaped star and URL remain literal with NoAutoPair", func(t *testing.T) {
		e, tt := newTester("")
		focus(e, tt)
		changeOptions(e, func(o *Options) { o.NoAutoPair = true })
		typeKeys(tt, `\*literal* https://example.com/*x*`)
		for _, run := range e.Doc.Blocks[0].Runs {
			if run.Style.Italic || run.Style.Bold {
				t.Fatalf("escaped/URL star unexpectedly formatted: %+v", e.Doc.Blocks[0].Runs)
			}
		}
	})
}

package editor

import (
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/wiki"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestLiveMarkdownEscape(t *testing.T) {
	for _, tc := range []struct{ typed, visible string }{
		{`\*示例\*`, `*示例*`},
		{`\*示例*`, `*示例*`},
		{`\*\*粗体\*\*`, `**粗体**`},
		{`\_文字\_`, `_文字_`},
		{`\==文字==`, `==文字==`},
		{`\~~文字~~`, `~~文字~~`},
		{`\# 标题`, `# 标题`},
		{`\## 标题`, `## 标题`},
		{`\* 项目`, `* 项目`},
		{`\- 项目`, `- 项目`},
		{`\+ 项目`, `+ 项目`},
		{`1\. 项目`, `1. 项目`},
		{`\> 引用`, `> 引用`},
		{`\-- \...`, `-- ...`},
		{`\$x\$`, `$x$`},
		{`😀 \*x\*`, `😀 *x*`},
		{`\\`, `\`},
		{`\\a`, `\a`},
		{`\\abc`, `\abc`},
		{`\\ abc`, `\ abc`},
		{`\\中文`, `\中文`},
		{`\\ 中文`, `\ 中文`},
		{`\\\\`, `\\`},
		{`\\\*`, `\*`},
		{`\#abc`, `#abc`},
		{`\#中文`, `#中文`},
		{`foo \#abc`, `foo #abc`},
		{"\\`", "`"},
		{`\|`, `|`},
		{`\^`, `^`},
		{"😀 \\`a\\` \\| \\^ \\*", "😀 `a` | ^ *"},
	} {
		t.Run(tc.typed, func(t *testing.T) {
			for _, noPair := range []bool{false, true} {
				e, tt := newTester("")
				focus(e, tt)
				changeOptions(e, func(o *Options) { o.NoAutoPair = noPair })
				typeKeys(tt, tc.typed)
				doc := e.Committed()
				md := ExportMarkdown(doc)
				for _, d := range []*document.Document{doc, ImportMarkdown(md)} {
					b := d.Blocks[0]
					if len(d.Blocks) != 1 || b.Kind != "paragraph" || b.Text() != tc.visible || len(inlineTokensInBlock(b, b.Text())) != 0 {
						t.Fatalf("NoAutoPair=%v: typed %q, md %q, got %s %q, want %q", noPair, tc.typed, md, b.Kind, b.Text(), tc.visible)
					}
					for _, r := range b.Runs {
						if r.Style != (document.Style{NoMath: r.Style.NoMath}) {
							t.Fatalf("escaped text acquired formatting: %+v", r)
						}
					}
				}
			}
		})
	}
}

func TestLiveEscapeRollbackAndUndo(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	typeKeys(tt, `😀\*`)
	check := func(want string) {
		t.Helper()
		if e.Text() != want || e.Caret != document.Len(want) || e.Anchor != e.Caret {
			t.Fatalf("got %q at %d, want %q at end", e.Text(), e.Caret, want)
		}
	}
	check("😀*")
	tt.Key(0, ui.KeyBackspace)
	check(`😀\*`)
	tt.Key(ui.Cmd, ui.KeyZ)
	check("😀*")
	tt.Key(ui.Cmd, ui.KeyZ)
	check(`😀\`)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	check("😀*")
	typeKeys(tt, "word*")
	check("😀*word*")

	e, tt = newTester("")
	focus(e, tt)
	typeKeys(tt, `\#`)
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	typeKeys(tt, " text")
	check("# text")
	if e.Doc.Blocks[0].Kind != "paragraph" {
		t.Fatal("redone escape became a heading")
	}
}

func TestLiveEscapeOnlyTintsPendingInput(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	typeKeys(tt, `😀\`)
	check := func(want int) {
		t.Helper()
		tt.Frame()
		if hint := e.cache[e.Doc.Blocks[0].ID].key.escapeHint; hint != want {
			t.Fatalf("hint at %d, want %d with caret at %d in %q", hint, want, e.Caret, e.Text())
		}
	}
	check(3)
	tt.Key(0, ui.KeyLeft)
	check(0)
	tt.Key(0, ui.KeyRight)
	check(3)
	tt.Type("d")
	check(0)
	checkBackslashExport(t, e.Committed(), "😀\\d\n")
}

func TestLiveEscapeProtectedContexts(t *testing.T) {
	for _, src := range []string{
		`C:\Users\Alice\.config\_notes`, `\d+\w`, `\alpha`,
		`\(a\_b\)`, `\[a\_b\]`, `$a\_b$`, `$\frac{a\_b}{c}$`,
		`https://example.com/a\*b`, `https://example.com/\|\^`,
		`C:\work\^notes\file`,
		`$a\|b\^c\\d$`, `\(x\|y\^z\)`, `\[x\|y\^z\]`,
	} {
		t.Run(src, func(t *testing.T) {
			e, tt := newTester("")
			focus(e, tt)
			changeOptions(e, func(o *Options) { o.NoAutoPair = true })
			typeKeys(tt, src)
			if got := e.Text(); got != src {
				t.Fatalf("typed %q, got %q", src, got)
			}
		})
	}
	// After rolling back \\ with Backspace, continuing a UNC path keeps
	// the literal slashes and subsequent punctuation intact.
	for _, tail := range []string{`server\share\^notes`, `?\C:\work`} {
		e, tt := newTester("")
		focus(e, tt)
		changeOptions(e, func(o *Options) { o.NoAutoPair = true })
		typeKeys(tt, `\\`)
		tt.Key(0, ui.KeyBackspace)
		typeKeys(tt, tail)
		if want := `\\` + tail; e.Text() != want {
			t.Fatalf("rolled-back UNC path: got %q, want %q", e.Text(), want)
		}
	}
	// Pasting a UNC path keeps it literal instead of consuming \\.
	eUNC, ttUNC := newTester("")
	focus(eUNC, ttUNC)
	ttUNC.SetClipboard(`\\server\share\^notes`)
	ttUNC.Key(ui.Cmd, ui.KeyV)
	if got, want := eUNC.Text(), `\\server\share\^notes`; got != want {
		t.Fatalf("pasted UNC path: got %q, want %q", got, want)
	}
	e, tt := newTester("")
	focus(e, tt)
	typeKeys(tt, "`a\\*b`")
	r := e.Doc.Blocks[0].Runs[0]
	if !r.Style.Code || r.Text != `a\*b` {
		t.Fatalf("literal inline code changed: %+v", r)
	}
}

func TestLiveEscapeNextFormatting(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	typeKeys(tt, `\*literal\* and *italic* and **bold** and $a\_b$`)
	md := strings.TrimSpace(ExportMarkdown(e.Committed()))
	if want := `\*literal\* and *italic* and **bold** and $a\_b$`; md != want {
		t.Fatalf("got %q, want %q", md, want)
	}
	if !sameDocumentSemantics(e.Committed(), ImportMarkdown(md)) {
		t.Fatalf("text or marks changed after reopening %q", md)
	}
}

func TestLiveEscapeWithIMEAndNativeRanges(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	tt.Type("\\")
	tt.Compose("xing", 4)
	if e.Text() != "\\" || !e.Composing() {
		t.Fatalf("preedit leaked into saved text %q", e.Text())
	}
	rng, _ := e.MarkedRange()
	e.ReplaceText(&rng, "*")
	if e.Text() != "*" || e.Composing() {
		t.Fatalf("escape commit got %q, composing=%v", e.Text(), e.Composing())
	}
	tt.Compose("zi", 2)
	tt.Type("字")
	tt.Type("*")
	if e.Text() != "*字*" || e.CurrentStyle().Italic {
		t.Fatalf("escaped opener compiled after IME: %+v", e.Doc.Blocks[0].Runs)
	}

	e, tt = newTester("")
	focus(e, tt)
	tt.Type("\\")
	e.ReplaceText(&ui.TextInputRange{Start: 0, End: 1}, "*")
	tt.Type("word")
	tt.Type("*")
	if e.Text() != "word" || !e.Doc.Blocks[0].Runs[0].Style.Italic {
		t.Fatalf("arbitrary replacement was treated as an escape: %+v", e.Doc.Blocks[0].Runs)
	}
}

func TestLiveEscapeInsideFormatting(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	typeKeys(tt, "*a\\*b*")
	if e.Text() != "a*b" || !e.Doc.Blocks[0].Runs[0].Style.Italic {
		t.Fatalf("escaped star blocked outer emphasis: %+v", e.Doc.Blocks[0].Runs)
	}

	e, tt = newTester("")
	focus(e, tt)
	typeKeys(tt, `\***bold**`)
	if runs := e.Doc.Blocks[0].Runs; len(runs) != 2 || runs[0].Text != "*" || runs[0].Style.Bold || runs[1].Text != "bold" || !runs[1].Style.Bold {
		t.Fatalf("escaped star blocked adjacent bold: %+v", runs)
	}
	checkBackslashExport(t, e.Committed(), "\\***bold**\n")
}

func TestLiveEscapeMathRendering(t *testing.T) {
	for _, src := range []string{`Cost $5 and $x\_1$`, `价格 $5　$x\_1$`} {
		e, tt := newTester("")
		focus(e, tt)
		changeOptions(e, func(o *Options) { o.NoAutoPair = true })
		typeKeys(tt, src)
		md := ExportMarkdown(e.Committed())
		for _, d := range []*document.Document{e.Committed(), ImportMarkdown(md)} {
			b := d.Blocks[0]
			tokens := inlineTokensInBlock(b, b.Text())
			if b.Text() != src || len(tokens) != 1 || tokens[0].source != `x\_1` {
				t.Fatalf("price changed subsequent TeX: %q, tokens %+v, md %q", b.Text(), tokens, md)
			}
		}
	}
	for _, noPair := range []bool{false, true} {
		e, tt := newTester("")
		focus(e, tt)
		changeOptions(e, func(o *Options) { o.NoAutoPair = noPair })
		typeKeys(tt, "\\$5 and $x\\_1$ and \\*")
		if e.Text() != "$5 and $x\\_1$ and *" {
			t.Fatalf("formula source changed: %q", e.Text())
		}
		if objects := e.rows[0].layout.objects; len(objects) != 1 || objects[0].box == nil {
			t.Fatalf("expected exactly one rendered formula, got %+v", objects)
		}
		checkBackslashExport(t, e.Committed(), "\\$5 and $x\\_1$ and \\*\n")

		e, tt = newTester("")
		focus(e, tt)
		changeOptions(e, func(o *Options) { o.NoAutoPair = noPair })
		typeKeys(tt, "$$x\\_1")
		if noPair {
			typeKeys(tt, "$$")
			if e.Text() != "$$x\\_1$$" {
				t.Fatalf("unpaired display fence changed: %q", e.Text())
			}
			tt.Key(0, ui.KeyEnter)
		} else {
			tt.Key(0, ui.KeyTab)
		}
		if b := e.Doc.Blocks[0]; b.Kind != "math" || b.Text() != "x\\_1" || e.rows[0].math == nil {
			t.Fatalf("invalid display formula: %s %q", b.Kind, b.Text())
		}
	}
}

func TestLiveEscapeSnapshot(t *testing.T) {
	dir := os.Getenv("ARCMD_SNAPSHOT")
	if dir == "" {
		t.Skip("set ARCMD_SNAPSHOT to save escape previews")
	}
	e, tt := newTester("# Markdown 转义\n\n正文与 *斜体*、**粗体** 和 $x^2+y^2$。\n\n输入示例  ")
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	focus(e, tt)
	e.SetSelection(e.Len(), e.Len())
	for _, tc := range []struct{ name, keys string }{
		{"pending", "  \\\\  \\`  \\|  \\^  \\"}, {"complete", `*示例\*`}, {"revisit", ""},
	} {
		typeKeys(tt, tc.keys)
		if tc.name == "revisit" {
			tt.Key(0, ui.KeyLeft)
		}
		tt.Frame()
		f, err := os.Create(filepath.Join(dir, "escape-"+tc.name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, tt.Image())
		if closeErr := f.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestLiveEscapeRetry(t *testing.T) {
	for _, ch := range []string{"#", "*", "$", "\\", "`", "|", "^"} {
		for _, sep := range []string{" ", "\n"} {
			name := "space"
			if sep == "\n" {
				name = "enter"
			}
			t.Run(ch+"/"+name, func(t *testing.T) {
				e, tt := newTester("")
				focus(e, tt)
				src := "\\" + ch
				typeKeys(tt, src)
				tt.Key(0, ui.KeyBackspace)
				if e.Text() != src {
					t.Fatalf("Backspace restored %q, want %q", e.Text(), src)
				}
				if sep == " " {
					tt.Type(" ")
				} else {
					tt.Key(0, ui.KeyEnter)
				}
				want := ch + sep
				if e.Text() != want || e.Caret != 2 || e.Anchor != e.Caret || e.Doc.Blocks[0].Kind != "paragraph" {
					t.Fatalf("retry got %q at %d, want %q in prose", e.Text(), e.Caret, want)
				}
				if ch == "$" && !e.Doc.Blocks[0].Runs[0].Style.NoMath {
					t.Fatal("retry lost literal dollar")
				}
				tt.Key(ui.Cmd, ui.KeyZ)
				if e.Text() != src || e.Caret != 2 {
					t.Fatalf("undo retry got %q at %d", e.Text(), e.Caret)
				}
				tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
				if e.Text() != want {
					t.Fatalf("redo retry got %q", e.Text())
				}
			})
		}
	}
}

func TestLiveEscapeRetryOnlyImmediatelyAfterRollback(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	tt.Type(`\*`)
	tt.Type(" ")
	typeKeys(tt, `😀\#`)
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyRight)
	tt.Type(" ")
	if e.Text() != `\* 😀\# ` {
		t.Fatalf("unrelated text reinterpreted: %q", e.Text())
	}
}

func TestLiveEscapeTableAndFence(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	typeKeys(tt, `| a\|b | c |`)
	tt.Key(0, ui.KeyEnter)
	b := e.Doc.Blocks[0]
	if b.Kind != "table" || len(b.Children[0].Children) != 2 || b.Children[0].Children[0].Text() != "a|b" {
		t.Fatalf("escaped pipe split the header: %+v", b)
	}
	e, tt = newTester("")
	focus(e, tt)
	typeKeys(tt, `| a\\| b |`)
	tt.Key(0, ui.KeyEnter)
	b = e.Doc.Blocks[0]
	if b.Kind != "table" || len(b.Children[0].Children) != 2 || b.Children[0].Children[0].Text() != `a\` {
		t.Fatalf("literal slash swallowed a column delimiter: %+v", b)
	}
	for _, src := range []string{"\\| a | b |", "\\`\\`\\`go"} {
		e, tt := newTester("")
		focus(e, tt)
		typeKeys(tt, src)
		tt.Key(0, ui.KeyEnter)
		if e.Doc.Blocks[0].Kind != "paragraph" || e.Doc.Blocks[0].Text() != strings.ReplaceAll(src, "\\", "") {
			t.Fatalf("escaped prefix became %s %q", e.Doc.Blocks[0].Kind, e.Text())
		}
	}
}

func TestLiveEscapeRetryInProse(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	typeKeys(tt, "说明😀\\`")
	tt.Key(0, ui.KeyBackspace)
	tt.Type(" ")
	typeKeys(tt, "\\| \\^ `code` \\$5 and $x$")
	if got := e.Text(); got != "说明😀` | ^ code $5 and $x$" {
		t.Fatalf("typing after retry: %q", got)
	}
	checkBackslashExport(t, e.Committed(), "说明😀\\` | ^ `code` \\$5 and $x$\n")
}

func TestLiveEscapeBackslashEndsPendingHint(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	typeKeys(tt, `\\`)
	if e.showingEscape() || e.escapeHint(e.Doc.Blocks[0]) != 0 {
		t.Fatal("consumed slash is still pending")
	}
	checkBackslashExport(t, e.Committed(), "\\\\\n")
	tt.Type("*")
	if e.Text() != `\*` {
		t.Fatalf("consumed slash escaped the next character: %q", e.Text())
	}
}

func TestLiveEscapeRetryInCell(t *testing.T) {
	e, tt := newTester("| A | B |\n| --- | --- |\n| a | b |")
	focus(e, tt)
	table := e.Doc.Blocks[0]
	first := table.Children[0].Children[0]
	e.Engine.FocusBlock(first.ID)
	e.SetSelection(e.Caret+1, e.Caret+1)
	typeKeys(tt, `\|`)
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyEnter)
	if first.Text() != "A|" || e.LeafAt(e.Caret).Block.ID != table.Children[1].Children[0].ID {
		t.Fatalf("cell retry got %q, caret %d", first.Text(), e.Caret)
	}
}

func TestIssue638BackslashConsistency(t *testing.T) {
	for _, tc := range []struct {
		name  string
		after string
		ime   bool
	}{
		{"letter", "a", false},
		{"word", "abc", false},
		{"space-letter", " abc", false},
		{"cjk-direct", "中文", false},
		{"cjk-ime", "中文", true},
		{"space-cjk", " 中文", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, tt := newTester("")
			focus(e, tt)
			typeKeys(tt, `\\`)
			if tc.ime {
				tt.Compose("zhongwen", 8)
				tt.Type(tc.after)
			} else {
				typeKeys(tt, tc.after)
			}
			b := e.Doc.Blocks[0]
			wantText := `\` + tc.after
			if b.Text() != wantText || !slices.Equal(b.MarkdownEscapes, []int{0}) {
				t.Fatalf("got text=%q escapes=%v, want text=%q escapes=[0]", b.Text(), b.MarkdownEscapes, wantText)
			}
			md := ExportMarkdown(e.Committed())
			wantMD := `\\` + tc.after + "\n"
			if md != wantMD {
				t.Fatalf("ExportMarkdown = %q, want %q", md, wantMD)
			}
			reloaded := ImportMarkdown(md)
			rb := reloaded.Blocks[0]
			if rb.Text() != wantText || !slices.Equal(rb.MarkdownEscapes, []int{0}) {
				t.Fatalf("reloaded text=%q escapes=%v, want text=%q escapes=[0]", rb.Text(), rb.MarkdownEscapes, wantText)
			}
		})
	}
}

func TestIssue638EscapedHashNotTag(t *testing.T) {
	hasTagBadge := func(e *Editor, b *document.Block, tag string) bool {
		font := e.blockMetrics(b, e.bodyWidth(), false).font
		spans := e.blockSpans(b, font, false, ui.LightTheme())
		for _, sp := range spans {
			if sp.Text == tag {
				if mygostyle.Resolve(sp.Style).Padding().Left == inlineTagPadX {
					return true
				}
			}
		}
		return false
	}
	for _, tc := range []struct {
		src     string
		visible string
		tagText string
		wantTag []string
	}{
		{`\#abc`, `#abc`, `#abc`, nil},
		{`\#中文`, `#中文`, `#中文`, nil},
		{`\##中文`, `##中文`, `#中文`, nil},
		{`foo \#bar`, `foo #bar`, `#bar`, nil},
		{`\#foo #bar`, `#foo #bar`, `#foo`, []string{"bar"}},
	} {
		t.Run(tc.src, func(t *testing.T) {
			// Check both live typing and Markdown import.
			typed, tt := newTester("")
			focus(typed, tt)
			typeKeys(tt, tc.src)
			md := ExportMarkdown(typed.Committed())
			if md != tc.src+"\n" {
				t.Fatalf("ExportMarkdown = %q, want %q", md, tc.src+"\n")
			}
			for _, e := range []*Editor{typed, newEditor(md)} {
				b := e.Doc.Blocks[0]
				if b.Text() != tc.visible {
					t.Fatalf("text = %q, want %q", b.Text(), tc.visible)
				}
				idx := strings.Index(tc.visible, tc.tagText)
				at := document.Len(tc.visible[:idx])
				if got := e.tagAt(at); got != "" {
					t.Fatalf("tagAt(%d) = %q, want empty (escapes=%v)", at, got, b.MarkdownEscapes)
				}
				if hasTagBadge(e, b, tc.tagText) {
					t.Fatalf("escaped tag %q rendered as a badge", tc.tagText)
				}
				plain, spans := e.Doc.PlainTextAndCodeSpans()
				if got := wiki.TagNamesExcluding(plain, spans); !slices.Equal(got, tc.wantTag) {
					t.Fatalf("PlainTextAndCodeSpans tags = %v, want %v (plain=%q spans=%v)", got, tc.wantTag, plain, spans)
				}
			}
			ep, epSpans := extractTagsForTest(md)
			if !slices.Equal(ep, tc.wantTag) {
				t.Fatalf("ExtractMarkdownTextAndCodeSpans tags = %v, want %v (spans=%v)", ep, tc.wantTag, epSpans)
			}
		})
	}

	// Deleting the revealed escape slash turns \#abc into a live tag immediately.
	e, tt := newTester("")
	focus(e, tt)
	typeKeys(tt, `\#abc`)
	if got := e.tagAt(0); got != "" {
		t.Fatalf("expected no tag before deleting slash, got %q", got)
	}
	e.SetSelection(0, 0)
	tt.Key(0, ui.KeyRight)
	if !e.insideEscape() {
		t.Fatal("expected caret inside escape slash")
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if got := e.tagAt(0); got != "abc" {
		t.Fatalf("expected tag abc after deleting slash, got %q (escapes=%v)", got, e.Doc.Blocks[0].MarkdownEscapes)
	}

	// Styled runs and hard breaks in the same block must keep MarkdownEscapes on reload.
	for _, src := range []string{"**bold** \\#abc", "\\#abc  \nnext"} {
		doc := ImportMarkdown(src)
		if got := ExportMarkdown(doc); got != src+"\n" {
			t.Fatalf("round trip %q -> %q", src, got)
		}
		plain, spans := doc.PlainTextAndCodeSpans()
		if tags := wiki.TagNamesExcluding(plain, spans); len(tags) != 0 {
			t.Fatalf("round trip %q leaked tags %v", src, tags)
		}
	}
}

func newEditor(md string) *Editor {
	e, tt := newTester(md)
	tt.Frame()
	return e
}

func extractTagsForTest(md string) ([]string, [][2]int) {
	plain, _, spans := ExtractMarkdownTextAndCodeSpans(md)
	return wiki.TagNamesExcluding(plain, spans), spans
}

func TestIssue638CopyAndPasteEscapes(t *testing.T) {
	// Copying \#, \#abc, \#中文, \\, \\a preserves \ in plain clipboard and round-trips inside ArcMD.
	for _, tc := range []struct {
		typed, visible, copied string
	}{
		{`\#`, `#`, `\#`},
		{`\#abc`, `#abc`, `\#abc`},
		{`\#中文`, `#中文`, `\#中文`},
		{`\\`, `\`, `\\`},
		{`\\a`, `\a`, `\\a`},
		{`\*a\*`, `*a*`, `\*a\*`},
	} {
		t.Run(tc.typed, func(t *testing.T) {
			e, tt := newTester("")
			focus(e, tt)
			typeKeys(tt, tc.typed)
			e.SetSelection(0, e.Len())
			tt.Frame()
			tt.Key(ui.Cmd, ui.KeyC)
			if got := tt.Clipboard(); got != tc.copied {
				t.Fatalf("clipboard = %q, want %q", got, tc.copied)
			}
			// Explicit copy-plain strips escape backslashes.
			tt.Key(ui.Cmd|ui.Shift, ui.KeyC)
			if got := tt.Clipboard(); got != tc.visible {
				t.Fatalf("copyPlain = %q, want %q", got, tc.visible)
			}
			// Re-copy normally and paste into a fresh editor.
			tt.Key(ui.Cmd, ui.KeyC)
			dst, dtt := newTester("")
			focus(dst, dtt)
			dtt.SetClipboardData(tt.ClipboardData())
			dtt.Key(ui.Cmd, ui.KeyV)
			if got := dst.Text(); got != tc.visible {
				t.Fatalf("pasted text = %q, want %q", got, tc.visible)
			}
			if !slices.Equal(dst.Doc.Blocks[0].MarkdownEscapes, e.Doc.Blocks[0].MarkdownEscapes) {
				t.Fatalf("pasted escapes = %v, want %v", dst.Doc.Blocks[0].MarkdownEscapes, e.Doc.Blocks[0].MarkdownEscapes)
			}
			if md := ExportMarkdown(dst.Committed()); md != tc.typed+"\n" {
				t.Fatalf("pasted ExportMarkdown = %q, want %q", md, tc.typed+"\n")
			}
			dtt.Key(ui.Cmd, ui.KeyZ)
			if dst.Text() != "" {
				t.Fatalf("undo paste left %q", dst.Text())
			}
			dtt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
			if dst.Text() != tc.visible || !slices.Equal(dst.Doc.Blocks[0].MarkdownEscapes, e.Doc.Blocks[0].MarkdownEscapes) {
				t.Fatalf("redo paste got %q escapes=%v", dst.Text(), dst.Doc.Blocks[0].MarkdownEscapes)
			}
		})
	}

	// Partial selection copy shifts MarkdownEscapes properly.
	e, tt := newTester("")
	focus(e, tt)
	typeKeys(tt, `abc \#def`)
	from := document.Len("abc ")
	e.SetSelection(from, e.Len())
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != `\#def` {
		t.Fatalf("partial clipboard = %q, want %q", got, `\#def`)
	}
	dst, dtt := newTester("")
	focus(dst, dtt)
	dtt.SetClipboardData(tt.ClipboardData())
	dtt.Key(ui.Cmd, ui.KeyV)
	if dst.Text() != "#def" || !slices.Equal(dst.Doc.Blocks[0].MarkdownEscapes, []int{0}) {
		t.Fatalf("partial pasted got text=%q escapes=%v", dst.Text(), dst.Doc.Blocks[0].MarkdownEscapes)
	}

	// External plain-text paste follows PR #537: standalone escapes and escaped
	// leading markers restore escapes, while Windows drive paths and UNC paths
	// stay literal.
	for _, tc := range []struct {
		raw, visible string
		escapes      []int
	}{
		{`\#`, `#`, []int{0}},
		{`\# Title`, `# Title`, []int{0}},
		{`\*`, `*`, []int{0}},
		{`C:\Users\Alice\.config\_notes`, `C:\Users\Alice\.config\_notes`, nil},
		{`\\server\share\^notes`, `\\server\share\^notes`, nil},
	} {
		ed, ett := newTester("")
		focus(ed, ett)
		ett.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte(tc.raw)))))
		ett.Key(ui.Cmd, ui.KeyV)
		if ed.Text() != tc.visible || !slices.Equal(ed.Doc.Blocks[0].MarkdownEscapes, tc.escapes) {
			t.Fatalf("external plain paste %q got text=%q escapes=%v, want text=%q escapes=%v",
				tc.raw, ed.Text(), ed.Doc.Blocks[0].MarkdownEscapes, tc.visible, tc.escapes)
		}
	}

	// External Markdown clipboard paste restores inline escapes even without rich formatting.
	for _, tc := range []struct {
		raw, visible string
		escapes      []int
	}{
		{`\#abc`, `#abc`, []int{0}},
		{`\\a`, `\a`, []int{0}},
		{`\*a\*`, `*a*`, []int{0, 2}},
	} {
		ed, ett := newTester("")
		focus(ed, ett)
		ett.SetClipboardData(transfer.New(transfer.NewItem(
			transfer.Bytes(transfer.Text, []byte(tc.raw)),
			transfer.Bytes(transfer.Markdown, []byte(tc.raw)),
		)))
		ett.Key(ui.Cmd, ui.KeyV)
		if ed.Text() != tc.visible || !slices.Equal(ed.Doc.Blocks[0].MarkdownEscapes, tc.escapes) {
			t.Fatalf("external markdown paste %q got text=%q escapes=%v, want text=%q escapes=%v",
				tc.raw, ed.Text(), ed.Doc.Blocks[0].MarkdownEscapes, tc.visible, tc.escapes)
		}
	}

	// Whole-block selection copy preserves escape backslashes in plain clipboard text.
	be, btt := newTester("")
	focus(be, btt)
	typeKeys(btt, `\#tag`)
	be.SelectBlocks(be.Doc.Blocks[0].ID, be.Doc.Blocks[0].ID)
	btt.Frame()
	btt.Key(ui.Cmd, ui.KeyC)
	if got := btt.Clipboard(); got != `\#tag` {
		t.Fatalf("block-select clipboard = %q, want %q", got, `\#tag`)
	}
	btt.Key(ui.Cmd|ui.Shift, ui.KeyC)
	if got := btt.Clipboard(); got != "#tag" {
		t.Fatalf("block-select copyPlain = %q, want %q", got, "#tag")
	}

	// Floating image paragraphs, overflow table cells, and footnotes keep MarkdownEscapes.
	for _, tc := range []struct {
		name, md string
		wantEsc  []int
	}{
		{"floating-image", `<img src="a.png" align="left"> \#tag`, []int{0}},
		{"cells-beyond", "| A |\n| --- |\n| a | \\#extra |", []int{0}},
		{"footnote-multiline", "[^1]: \\#note\n\n    \\#second", []int{0, 8}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := ImportMarkdown(tc.md)
			plain, spans := doc.PlainTextAndCodeSpans()
			if tags := wiki.TagNamesExcluding(plain, spans); len(tags) != 0 {
				t.Fatalf("%s leaked tags %v (plain=%q spans=%v)", tc.name, tags, plain, spans)
			}
			var gotEsc []int
			switch tc.name {
			case "floating-image":
				if len(doc.Blocks) < 2 {
					t.Fatalf("expected image + paragraph, got %+v", doc.Blocks)
				}
				gotEsc = doc.Blocks[1].MarkdownEscapes
			case "cells-beyond":
				row := doc.Blocks[0].Children[1]
				if len(row.Children) < 2 {
					t.Fatalf("expected overflow cell, got %+v", row.Children)
				}
				gotEsc = row.Children[1].MarkdownEscapes
			case "footnote-multiline":
				gotEsc = doc.Blocks[0].MarkdownEscapes
			}
			if !slices.Equal(gotEsc, tc.wantEsc) {
				t.Fatalf("%s MarkdownEscapes = %v, want %v", tc.name, gotEsc, tc.wantEsc)
			}
			exported := ExportMarkdown(doc)
			reloaded := ImportMarkdown(exported)
			rp, rspans := reloaded.PlainTextAndCodeSpans()
			if tags := wiki.TagNamesExcluding(rp, rspans); len(tags) != 0 {
				t.Fatalf("%s round-trip %q leaked tags %v", tc.name, exported, tags)
			}
		})
	}
}

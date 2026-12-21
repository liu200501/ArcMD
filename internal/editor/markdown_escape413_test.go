package editor

import (
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
)

func TestIssue413PlainBackslashExport(t *testing.T) {
	for _, tc := range []struct {
		name, text, want string
	}{
		{"path", `C:\Users\Alice\文档\2026\笔记.md`, `C:\Users\Alice\文档\2026\笔记.md`},
		{"regex", `\d+\s\w`, `\d+\s\w`},
		{"consecutive", `\\server\share\file`, `\\\\server\share\file`},
		{"trailing", `C:\Users\`, `C:\Users\\`},
		{"line break", "a\\\u2028b", "a\\\\  \nb"},
		{"punctuation", `\*abc\* \_ \# \.`, `\\\*abc\\\* \\\_ \\# \\.`},
		{"math", `\d+ $\frac{1}{2}$ \(a\) \[a\]`, `\d+ $\frac{1}{2}$ \\(a\\) \\\[a\\]`},
		{"double tilde", "~~strike~~", `\~\~strike\~\~`},
		{"single tilde", "~text~", `\~text\~`},
		{"tildes around math", "~~$x~y$~~", `\~\~$x~y$\~\~`},
		{"ranges", "20~25 和 30~35", "20~25 和 30~35"},
		{"range next to literal strike", "20~25 ~~文字~~", `20~25 \~\~文字\~\~`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := document.New()
			doc.Blocks[0].Runs = []document.Run{{Text: tc.text}}
			checkBackslashExport(t, doc, tc.want+"\n")
		})
	}
}

func TestIssue413BackslashAtStyleBoundary(t *testing.T) {
	doc := document.New()
	doc.Blocks[0].Runs = []document.Run{
		{Text: `C:\Users\`},
		{Text: `Alice\文档`, Style: document.Style{Bold: true}},
	}
	checkBackslashExport(t, doc, `C:\Users\\**Alice\文档**`+"\n")
}

func TestIssue413EditImportedPath(t *testing.T) {
	e, tt := newTester(`C:\Users\Alice`)
	focus(e, tt)
	e.SetSelection(e.Len(), e.Len())
	typeKeys(tt, `\notes.md`)
	checkBackslashExport(t, e.Committed(), `C:\Users\Alice\notes.md`+"\n")
}

func TestIssue413LiteralTildesAndMarks(t *testing.T) {
	doc := document.New()
	doc.Blocks[0].Runs = []document.Run{
		{Text: "~~"},
		{Text: "bold", Style: document.Style{Bold: true}},
		{Text: "~~ and "},
		{Text: "strike", Style: document.Style{Strike: true}},
		{Text: " and "},
		{Text: "~~code~~", Style: document.Style{Code: true}},
	}
	checkBackslashExport(t, doc, `\~\~**bold**\~\~ and ~~strike~~ and `+"`~~code~~`\n")
}

func checkBackslashExport(t *testing.T, doc *document.Document, want string) {
	t.Helper()
	md := ExportMarkdown(doc)
	if md != want {
		t.Fatalf("ExportMarkdown = %q, want %q", md, want)
	}
	reloaded := ImportMarkdown(md)
	if !sameDocumentSemantics(doc, reloaded) {
		t.Fatalf("round trip changed text or marks in %q: got %+v, want %+v", md, reloaded.Blocks[0].Runs, doc.Blocks[0].Runs)
	}
	// Force a fresh serialization instead of replaying the imported source.
	reloaded.ImportSource = ""
	if again := ExportMarkdown(reloaded); again != md {
		t.Fatalf("second export = %q, want %q", again, md)
	}
}

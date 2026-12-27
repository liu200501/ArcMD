package editor

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/transfer"
	"github.com/egoist/mygo/ui"
)

func TestFoldedCodeNameVisibleAndEditable(t *testing.T) {
	e, tt := newTester("# T\n\n```go\nvar x = 1\nvar y = 2\nvar z = 3\n```\n")
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	id := e.Doc.Blocks[1].ID
	e.ToggleCodeFold(id)
	tt.Frame()
	if !e.IsCodeFolded(id) {
		t.Fatal("code block did not fold")
	}
	d := findCodeDecoration(t, e, id)
	box := codeNameBoxRect(d)
	if box.W < 56 || box.H <= 0 {
		t.Fatalf("folded code name box = %+v, want visible width", box)
	}
	if badge := codeFoldedBadgeRect(d); badge.W > 0 && box.X+box.W > badge.X+0.5 {
		t.Fatalf("folded code name box %+v overlaps line badge %+v", box, badge)
	}
	bounds, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing editor bounds")
	}
	tt.ClickAt(ui.Point{X: bounds.X + box.X + box.W/2, Y: bounds.Y + box.Y + box.H/2})
	tt.Frame()
	if e.codeNameID != id {
		t.Fatalf("clicking folded code name box did not open the name editor: %q", e.codeNameID)
	}
	label := i18n.T("代码块名称")
	if err := tt.Focus(label); err != nil {
		t.Fatal(err)
	}
	field, ok := tt.Find(label)
	if !ok || field.W < 40 || field.H < 16 {
		t.Fatalf("code name input bounds = %+v, ok=%v; want a visible field", field, ok)
	}
	tt.Type("主流程")
	tt.Frame()
	if e.codeNameDraft != "主流程" {
		t.Fatalf("typed code name draft = %q, want 主流程", e.codeNameDraft)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := e.Doc.Blocks[1].CodeName; got != "主流程" {
		t.Fatalf("folded code name = %q, want 主流程", got)
	}
	if !e.IsCodeFolded(id) {
		t.Fatal("renaming a folded code block should keep it folded")
	}
}

func TestMetadataEditorMentionAfterChinese(t *testing.T) {
	e, tt := newTester("---\nname: alpha\n---\n\n# Title\n\nBody")
	if err := tt.Click("编辑元数据"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Focus("元数据编辑器"); err != nil {
		t.Fatal(err)
	}
	tt.Type("中文@")
	tt.Frame()
	if !tt.HasText("今天") {
		t.Fatalf("metadata @ mention did not open after Chinese; draft=%q", e.header.fmDraft)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	want := regexp.MustCompile(`中文\d{4}-\d{2}-\d{2} \d{2}-\d{2}-\d{2}`)
	if !want.MatchString(e.header.fmDraft) {
		t.Fatalf("metadata @ pick = %q, want Chinese prefix plus yyyy-mm-dd hh-mm-ss", e.header.fmDraft)
	}
}

func TestPastedWindowsPathBecomesLocalLinkBeforeRichHTML(t *testing.T) {
	path := `C:\Users\Monne\.config\magpie\library\instructions\dsh.md`
	for _, input := range []string{path, `"` + path + `"`, `'` + path + `'`, "  \"" + path + "\"  "} {
		label, link, ok := pastedLocalPathLink(input)
		if !ok || label != path {
			t.Fatalf("pastedLocalPathLink(%q) = (%q, %q, %v)", input, label, link, ok)
		}
		if got, ok := LocalFilePathLink(link); !ok || got != path {
			t.Fatalf("local link %q resolved to (%q, %v)", link, got, ok)
		}
	}

	e, tt := newTester("")
	focus(e, tt)
	quoted := `"` + path + `"`
	tt.SetClipboardData(transfer.New(transfer.NewItem(
		transfer.Bytes(transfer.Text, []byte(quoted)),
		transfer.Bytes(transfer.HTML, []byte("<p><strong>"+quoted+"</strong></p>")),
	)))
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if got := e.Text(); got != path {
		t.Fatalf("pasted text = %q, want %q without quotes", got, path)
	}
	var styles []document.Style
	for _, b := range e.Doc.Blocks {
		for _, r := range b.Runs {
			if strings.Contains(r.Text, "dsh.md") {
				styles = append(styles, r.Style)
			}
		}
	}
	found := false
	for _, st := range styles {
		if got, ok := LocalFilePathLink(st.Link); ok && got == path {
			found = true
		}
	}
	if !found {
		t.Fatalf("pasted path is not a local file link: blocks=%+v text=%q", e.Doc.Blocks, e.Text())
	}
}

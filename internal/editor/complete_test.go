package editor

import (
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/uitest"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func emojiTester(markdown string, auto bool) (*Editor, *ui.Tester) {
	e := New(markdown)
	emoji := func(typed string) []EmojiItem {
		var out []EmojiItem
		for _, it := range []EmojiItem{{"😄", "smile"}, {"😊", "smiling_face"}, {"🎉", "tada"}} {
			if strings.HasPrefix(it.Name, strings.ToLower(typed)) {
				out = append(out, it)
			}
		}
		return out
	}
	docs := func(typed string) []WikiItem { return []WikiItem{{Name: "周报", Hint: "工作"}} }
	tt := ui.NewTester(func() {
		c := ui.Current()

		w := c.Size().Get().Width
		View(e, Options{Width: w, Theme: c.Theme(), EmojiSuggest: emoji, WikiSuggest: docs, AutoSpace: auto})
	}, 900, 650)
	tt.Frame()
	return e, tt
}

func TestEmojiShortcodes(t *testing.T) {
	e, tt := emojiTester("", false)
	focus(e, tt)
	tt.Type("好 :smi")
	tt.Frame()
	if !e.complete.open || len(e.complete.items) != 2 || !tt.HasText(":smile:") {
		t.Fatal("the list opens", e.complete.items)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if e.Text() != "好 😊" {
		t.Fatal("pick", e.Text())
	}
	tt.Type(" :tada:")
	tt.Frame()
	if e.Text() != "好 😊 🎉" {
		t.Fatal("the closing colon puts the emoji in", e.Text())
	}
	tt.Type(" 12:30")
	tt.Frame()
	if e.complete.open || !strings.HasSuffix(e.Text(), "12:30") {
		t.Fatal("a time is not a shortcode")
	}
}

func TestMentions(t *testing.T) {
	e, tt := emojiTester("", false)
	focus(e, tt)
	tt.Type("截止 @mt")
	tt.Frame()
	if !e.complete.open || e.complete.items[0].label != "明天" {
		t.Fatal("dates", e.complete.items)
	}
	tt.Key(0, ui.KeyEnter)
	want := e.services.Now().AddDate(0, 0, 1).Format("2006-01-02")
	if e.Text() != "截止 "+want {
		t.Fatal("date", e.Text())
	}
	tt.Type(" @周")
	tt.Frame()
	if !tt.HasText("周报") {
		t.Fatal("documents")
	}
	tt.Key(0, ui.KeyEnter)
	if !strings.HasSuffix(e.Text(), "[[周报]]") {
		t.Fatal("mention links the document", e.Text())
	}
	tt.Type(" a@b")
	tt.Frame()
	if e.complete.open {
		t.Fatal("an address is not a mention")
	}
}

func TestAutoSpaceBetweenChineseAndLatin(t *testing.T) {
	e, tt := emojiTester("", true)
	focus(e, tt)
	tt.Type("用")
	tt.Type("Go")
	tt.Type("写")
	tt.Type("。OK")
	if e.Text() != "用 Go 写。OK" {
		t.Fatal(e.Text())
	}
	tt.Compose("中文", 2)
	tt.Type("中文")
	if e.Text() != "用 Go 写。OK 中文" {
		t.Fatal("input method", e.Text())
	}
	off, tt2 := emojiTester("", false)
	focus(off, tt2)
	tt2.Type("用")
	tt2.Type("Go")
	if off.Text() != "用Go" {
		t.Fatal("off by default")
	}
}

func TestWordGoalFromTheCount(t *testing.T) {
	e := New("# 标题\n\n写作可以很简单")
	tt := ui.NewTester(func() {
		c := ui.Current()

		w := c.Size().Get().Width
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			e.Corner(e.SetReadOnly)
			View(e, Options{Width: w, Theme: c.Theme(), ShowWordBadge: true})
		})
	}, 900, 650)
	tt.Frame()
	if err := tt.Click("9 字"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if err := uitest.ChooseMenuItem(tt, "字数目标", "1000 字"); err != nil {
		t.Fatal(err, uitest.Menu(tt))
	}
	tt.Frame()
	if e.Doc.Goal != 1000 || !tt.HasText("9 / 1000 字") {
		t.Fatal("goal", e.Doc.Goal, tt.Texts())
	}
	if err := tt.Click("9 / 1000 字"); err != nil {
		t.Fatal(err)
	}
	menu := strings.Join(uitest.Menu(tt), "|")
	if !strings.Contains(menu, "约 1 分钟读完") || !strings.Contains(menu, "距离目标还差 991 字") {
		t.Fatal(menu)
	}
	if err := uitest.ChooseMenuItem(tt, "字数目标", "自定义…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	e.goalText = "5"
	tt.Frame()
	if err := tt.Click("设定"); err != nil {
		t.Fatal(err)
	}
	if e.Doc.Goal != 5 || !tt.HasText("9 / 5 字") {
		t.Fatal("custom goal", e.Doc.Goal)
	}
}

func TestReadingMinutes(t *testing.T) {
	if readingMinutes("") != 1 || readingMinutes(strings.Repeat("字", 800)) != 2 || readingMinutes(strings.Repeat("word ", 400)+strings.Repeat("字", 400)) != 3 {
		t.Fatal(readingMinutes(strings.Repeat("字", 800)))
	}
}

func TestSlashMenuInEnglish(t *testing.T) {
	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
	e, tt := newTester("")
	focus(e, tt)
	tt.Type("/")
	tt.Frame()
	if !tt.HasText("Table") || !tt.HasText("Toggle") || !tt.HasText("Columns") || !tt.HasText("Formula") || !tt.HasText("Diagrams & Board") {
		t.Fatal(tt.Texts())
	}
	// Opening the Diagrams & Board submenu exposes Flowchart & Whiteboard in English.
	if err := tt.Click("Diagrams & Board"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Flowchart") || !tt.HasText("Whiteboard") {
		t.Fatal(tt.Texts())
	}
	tt.Type("tab")
	tt.Frame()
	if len(e.slashEntries()) == 0 || e.slashEntries()[0].item.kind != "table" {
		t.Fatal("English names are searched")
	}
}

func TestCodeFenceCompletion(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	for range 3 {
		tt.Type("`")
	}
	if e.complete.open {
		t.Fatal("bare fence opened a menu")
	}
	tt.Type("j")
	if !tt.HasText("JSON") {
		t.Fatal("no suggestions for first letter")
	}
	tt.Type("a")
	if !tt.HasText("JavaScript") || !tt.HasText("Java") || tt.HasText("JSON") || e.Text() != "```ja" {
		t.Fatal("expected just Java and JavaScript", tt.Texts())
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	b := e.Doc.Blocks[0]
	if b.Kind != "code" || b.Language != "java" || e.Text() != "" || e.Caret != 0 || e.complete.open {
		t.Fatalf("after confirmation: %+v, caret=%d", b, e.Caret)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if e.Doc.Blocks[0].Kind != "paragraph" || e.Text() != "```ja" || e.Caret != 5 {
		t.Fatal("one undo should restore the typed prefix", e.Text())
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	tt.Type("class Main {}")
	if b := e.Doc.Blocks[0]; b.Kind != "code" || b.Language != "java" || b.Text() != "class Main {}" {
		t.Fatalf("typing after redo: %+v", b)
	}
}

func TestCodeFenceTabClickAndCancel(t *testing.T) {
	t.Run("Tab completes only the name", func(t *testing.T) {
		e, tt := newTester("中文😀")
		focus(e, tt)
		e.SetSelection(e.Len(), e.Len())
		tt.Key(0, ui.KeyEnter)
		tt.Type("```py")
		tt.Key(0, ui.KeyTab)
		if e.complete.open || e.Text() != "中文😀\n```python" || e.Doc.Blocks[1].Kind != "paragraph" {
			t.Fatal("Tab", e.Text())
		}
		tt.Key(0, ui.KeyEnter)
		if b := e.Doc.Blocks[1]; b.Kind != "code" || b.Language != "python" {
			t.Fatal("Enter after Tab", b)
		}
	})
	t.Run("click keeps focus", func(t *testing.T) {
		e, tt := newTester("")
		focus(e, tt)
		tt.Type("```ma")
		if err := tt.Click("Markdown"); err != nil {
			t.Fatal(err)
		}
		tt.Type("# Hello")
		if b := e.Doc.Blocks[0]; b.Kind != "code" || b.Language != "markdown" || b.Text() != "# Hello" {
			t.Fatal("click", b)
		}
	})
	t.Run("Escape preserves custom name", func(t *testing.T) {
		e, tt := newTester("")
		focus(e, tt)
		tt.Type("```ja")
		rev := e.Revision()
		tt.Key(0, ui.KeyEscape)
		if e.complete.open || e.Revision() != rev || e.Text() != "```ja" {
			t.Fatal("Escape changed the document or left the menu open")
		}
		tt.Key(0, ui.KeyEnter)
		if b := e.Doc.Blocks[0]; b.Kind != "code" || b.Language != "ja" {
			t.Fatal("custom language", b)
		}
	})
}

func TestCodeFenceLanguageNames(t *testing.T) {
	for _, tc := range []struct{ query, lang string }{
		{"JS", "javascript"}, {"c#", "csharp"}, {"mer", "mermaid"}, {"plain", ""}, {"go", "go"},
	} {
		e, tt := newTester("")
		focus(e, tt)
		typeKeys(tt, "```"+tc.query)
		if !e.complete.open {
			t.Errorf("no suggestions for %q", tc.query)
		}
		tt.Key(0, ui.KeyEnter)
		if b := e.Doc.Blocks[0]; b.Kind != "code" || b.Language != tc.lang {
			t.Errorf("%q produced %s %q", tc.query, b.Kind, b.Language)
		}
	}
}

func TestCodeFenceCompletionBoundaries(t *testing.T) {
	for _, s := range []string{"例子 ```ja", "    ```ja", "\\`\\`\\`ja", "````ja", "```script"} {
		e, tt := newTester("")
		focus(e, tt)
		typeKeys(tt, s)
		if e.complete.open {
			t.Errorf("unexpected menu for %q", s)
		}
	}
	e, tt := newTester("")
	focus(e, tt)
	tt.Type("```")
	tt.Compose("ja", 2)
	if e.complete.open {
		t.Fatal("interfered with composition")
	}
	tt.Type("ja")
	if !e.complete.open {
		t.Fatal("missing suggestions after composition")
	}
	tt.Key(0, ui.KeyLeft)
	if e.complete.open {
		t.Fatal("menu still open inside the name")
	}
	tt.Key(0, ui.KeyRight)
	tt.Type("de")
	if e.complete.open {
		t.Fatal("unknown language should not offer a replacement")
	}
	tt.Key(0, ui.KeyEnter)
	if b := e.Doc.Blocks[0]; b.Kind != "code" || b.Language != "jade" {
		t.Fatal("lost custom language", b)
	}
	tt.Type("```go")
	if e.complete.open {
		t.Fatal("menu opened inside a code block")
	}
}

func TestCodeFenceCompletionShortWindow(t *testing.T) {
	e, tt := newTester("")
	tt.Resize(320, 200)
	focus(e, tt)
	tt.Type("```s")
	tt.Frame()
	if len(e.complete.items) < 6 {
		t.Fatal("expected several names and aliases", e.complete.items)
	}
	caret, _, _ := e.BoundsForRange(e.Selection().Range)
	surface, _ := tt.Find("文档")
	if r, ok := tt.Find(e.complete.items[0].label); !ok || r.Y < surface.Y+caret.Y+caret.H {
		t.Fatalf("first suggestion overlaps the prefix: %+v, caret %+v", r, caret)
	}
	for range len(e.complete.items) - 1 {
		tt.Key(0, ui.KeyDown)
	}
	tt.Frame()
	last := e.complete.items[len(e.complete.items)-1]
	if r, ok := tt.Find(last.label); !ok || r.Y < 0 || r.Y+r.H > 200 || r.X+r.W > 320 {
		t.Fatalf("last language %q is out of view: %+v", last.label, r)
	}
	tt.Key(0, ui.KeyEnter)
	if b := e.Doc.Blocks[0]; b.Language != last.insert || b.Kind != "code" {
		t.Fatal("selected the wrong language", b)
	}
}

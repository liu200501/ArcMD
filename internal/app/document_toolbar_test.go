package app

import (
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
)

func TestDocumentToolbarCatalog(t *testing.T) {
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
	i18n.SetLanguage("en")
	checkLabel := func(label string) {
		if label == "" || i18n.T(label) == label {
			t.Errorf("missing English translation for %q", label)
		}
	}
	want := []string{
		"文档 文档工具 format read-only comments qa",
		"文档 版本管理 git history",
		"视图 外观与页面 page-display page-width page-zoom",
		"视图 显示方式 focus outline source mind-map add-split",
		"插入 常用内容 table code-block link image",
		"插入 内容布局 callout rule columns",
		"插入 公式与绘图 math inline-math mermaid whiteboard",
		"排版 文字格式 bold italic underline strike highlight inline-color inline-code annotate",
		"排版 段落与编号 task bullet numbered quote toggle heading-numbering list-numbering",
	}
	if len(documentToolbarSections) != len(want) {
		t.Fatalf("got %d sections", len(documentToolbarSections))
	}
	seen := map[string]bool{}
	for i, section := range documentToolbarSections {
		checkLabel(section.category)
		checkLabel(section.heading)
		row := []string{section.category, section.heading}
		for _, action := range section.actions {
			id := action.id
			if seen[id] || id == prefs.ToolbarSeparator || !prefs.IsDocumentToolbarItem(id) {
				t.Errorf("invalid or duplicate action %q", id)
			}
			if _, ok := toolbarItemByID[id]; ok != prefs.IsValidToolbarItem(id) {
				t.Errorf("legacy catalog mismatch for %q", id)
			}
			if def := toolbarPreviewDef(id); def.icon == nil || def.label != action.label || def.tip == "" {
				t.Errorf("incomplete toolbar action %q", id)
			}
			seen[id] = true
			checkLabel(action.label)
			row = append(row, id)
		}
		if got := strings.Join(row, " "); got != want[i] {
			t.Errorf("section %d = %q, want %q", i, got, want[i])
		}
	}
	if len(seen) != 40 {
		t.Errorf("got %d actions", len(seen))
	}
	for _, id := range prefs.ValidToolbarItems {
		if id != prefs.ToolbarSeparator && !seen[id] {
			t.Errorf("lost original action %q", id)
		}
	}
}

func TestDocumentToolbarUnknownPickerIsolation(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	layout := []string{"table", "format", "page-display", "unknown", "link"}
	a.prefs.ToolbarVersion = 1
	a.prefs.ToolbarItems = layout
	a.openCustomToolbar()
	tt.Frame()
	if got := strings.Join(a.activeToolbarItems(), " "); got != "table format page-display link" {
		t.Fatalf("legacy preview = %q", got)
	}
	picker := toolbarPicker{app: a}
	if picker.dropTool(toolbarDrag{id: "table", from: 0}, 2) || len(picker.entries) != 0 {
		t.Fatal("legacy drag changed a partial preview")
	}
	a.setToolbarItems(nil)
	if strings.Join(a.prefs.ToolbarItems, " ") != "table format page-display unknown link" {
		t.Fatal("legacy picker discarded hidden actions")
	}
}

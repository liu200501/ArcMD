package app

import "github.com/Ciao1019/ArcMD/internal/prefs"

type documentToolbarAction struct {
	id, label string
}

type toolbarSection struct {
	category, heading string
	actions           []documentToolbarAction
}

// Reuse the original labels without adding unimplemented actions to the
// desktop picker or phone editor. Translate labels only when drawing.
func writingAction(id string) documentToolbarAction {
	def := toolbarItemByID[id]
	return documentToolbarAction{def.id, def.label}
}

// The catalog order is independent of the user's saved arrangement.
var documentToolbarSections = []toolbarSection{
	{"文档", "文档工具", []documentToolbarAction{
		{prefs.ToolbarFormat, "格式"},
		{prefs.ToolbarReadOnly, "只读模式"},
		{prefs.ToolbarComments, "批注"},
		{prefs.ToolbarQA, "AI 问答"},
	}},
	{"文档", "版本管理", []documentToolbarAction{
		{prefs.ToolbarGit, "版本控制"},
		{prefs.ToolbarHistory, "版本历史"},
	}},
	{"视图", "外观与页面", []documentToolbarAction{
		{prefs.ToolbarPageDisplay, "页面显示"},
		{prefs.ToolbarPageWidth, "页面宽度"},
		{prefs.ToolbarPageZoom, "页面缩放"},
	}},
	{"视图", "显示方式", []documentToolbarAction{
		{prefs.ToolbarFocus, "专注模式"},
		{prefs.ToolbarOutline, "目录"},
		writingAction("source"),
		{prefs.ToolbarMindMap, "思维导图"},
		{prefs.ToolbarAddSplit, "添加分屏"},
	}},
	{"插入", "常用内容", []documentToolbarAction{
		writingAction("table"),
		writingAction("code-block"),
		writingAction("link"),
		writingAction("image"),
	}},
	{"插入", "内容布局", []documentToolbarAction{
		writingAction("callout"),
		writingAction("rule"),
		writingAction("columns"),
	}},
	{"插入", "公式与绘图", []documentToolbarAction{
		writingAction("math"),
		writingAction("inline-math"),
		writingAction("mermaid"),
		writingAction("whiteboard"),
	}},
	{"排版", "文字格式", []documentToolbarAction{
		writingAction("bold"),
		writingAction("italic"),
		writingAction("underline"),
		writingAction("strike"),
		writingAction("highlight"),
		writingAction("inline-color"),
		writingAction("inline-code"),
		writingAction("annotate"),
	}},
	{"排版", "段落与编号", []documentToolbarAction{
		writingAction("task"),
		writingAction("bullet"),
		writingAction("numbered"),
		writingAction("quote"),
		writingAction("toggle"),
		{prefs.ToolbarHeadingNumbering, "标题编号"},
		{prefs.ToolbarListNumbering, "多级列表编号"},
	}},
}

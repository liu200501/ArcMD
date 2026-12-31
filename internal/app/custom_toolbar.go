package app

import (
	"slices"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	toolbarButtonWidth    = 30
	toolbarSeparatorWidth = 14
	toolbarGap            = 2
)

// customToolbarModal holds the UI state for the customizable document toolbar modal.
type customToolbarModal struct {
	open          bool
	draft         []string
	category      int
	highlight     string
	stopHighlight func()
}

type toolbarItemDef struct {
	id       string
	label    string
	tip      string
	shortcut string
	icon     *ui.SVG
}

var toolbarCategories = []string{"文档", "视图", "插入", "排版"}

var toolbarItemDefs = []toolbarItemDef{
	{id: prefs.ToolbarSeparator, label: "工具栏分隔符", tip: "可重复添加，用竖线给工具分组"},
	// 插入
	{id: "table", label: "表格", tip: "插入表格", icon: iconTable},
	{id: "code-block", label: "代码块", tip: "插入代码块", icon: iconCodeBlock},
	{id: "link", label: "链接", tip: "插入链接…", icon: iconLink},
	{id: "image", label: "图片", tip: "插入图片…", icon: iconImage},
	{id: "math", label: "公式块", tip: "插入公式", icon: iconSigma},
	{id: "inline-math", label: "行内公式", tip: "插入行内公式", icon: iconSquareSigma},
	{id: "callout", label: "高亮块", tip: "插入高亮块", icon: iconLightbulb},
	{id: "rule", label: "分隔线", tip: "插入分隔线", icon: iconMinus},
	{id: "columns", label: "分栏", tip: "插入双栏", icon: iconColumns2},
	{id: "mermaid", label: "流程图", tip: "插入流程图", icon: iconWorkflow},
	{id: "whiteboard", label: "手绘白板", tip: "插入手绘白板", icon: iconWhiteboard},
	// 列表与结构
	{id: "task", label: "任务列表", tip: "任务列表", icon: iconListTodo},
	{id: "bullet", label: "无序列表", tip: "无序列表", icon: iconListBullet},
	{id: "numbered", label: "有序列表", tip: "有序列表", icon: iconListOrdered},
	{id: "quote", label: "引用", tip: "引用", icon: iconTextQuote},
	{id: "toggle", label: "折叠块", tip: "插入折叠块", icon: iconSquareChevron},
	// 文字与视图
	{id: "bold", label: "粗体", tip: "加粗", shortcut: "bold", icon: iconBold},
	{id: "italic", label: "斜体", tip: "斜体", shortcut: "italic", icon: iconItalic},
	{id: "underline", label: "下划线", tip: "下划线", shortcut: "underline", icon: iconUnderline},
	{id: "strike", label: "删除线", tip: "删除线", shortcut: "strike", icon: iconStrikethrough},
	{id: "highlight", label: "高亮", tip: "文字高亮", shortcut: "highlight", icon: iconHighlighter},
	{id: "inline-color", label: "文字颜色", tip: "文字颜色", shortcut: "inline-color", icon: iconPalette},
	{id: "inline-code", label: "行内代码", tip: "行内代码", shortcut: "code", icon: iconCode},
	{id: "annotate", label: "手绘标注", tip: "手绘标注", icon: iconPencil},
	{id: "source", label: "源码模式", tip: "Markdown 源码模式", shortcut: "source", icon: iconFileCode},
}

var toolbarItemByID = func() map[string]toolbarItemDef {
	m := make(map[string]toolbarItemDef, len(toolbarItemDefs))
	for _, d := range toolbarItemDefs {
		m[d.id] = d
	}
	return m
}()

func (a *App) openCustomToolbar() {
	a.palette.open = false
	a.settingsOpen = false
	if !a.toolbarModal.open {
		a.toolbarModal.draft = slices.Clone(a.activeToolbarItems())
		a.toolbarModal.open = true
	}
	a.modelChanged()
}

func (a *App) activeToolbarItems() []string {
	if a.prefs == nil {
		return nil
	}
	if a.toolbarModal.open {
		return a.toolbarModal.draft
	}
	items := a.prefs.ToolbarItems
	if !a.canEditToolbarItems() {
		items = slices.DeleteFunc(slices.Clone(items), func(id string) bool { return !prefs.IsValidToolbarItem(id) && toolbarPreviewIcons[id] == nil })
	}
	return items
}

// Desktop controls extend the writing tools shared with the phone editor.
var toolbarPreviewIcons = map[string]*ui.SVG{
	prefs.ToolbarHistory: iconHistory, prefs.ToolbarPageDisplay: iconProportions,
	prefs.ToolbarFocus: iconMaximize2, prefs.ToolbarOutline: iconAlignJustify, prefs.ToolbarMindMap: iconMindMap,
	prefs.ToolbarAddSplit: iconColumns2, prefs.ToolbarHeadingNumbering: iconHash, prefs.ToolbarListNumbering: iconListTree,
	prefs.ToolbarFormat: editor.FormatIcon(), prefs.ToolbarReadOnly: iconLock,
	prefs.ToolbarGit: iconGitBranch, prefs.ToolbarComments: iconMessageSquareText,
	prefs.ToolbarQA: iconAsk, prefs.ToolbarPageWidth: iconUnfoldHorizontal, prefs.ToolbarPageZoom: iconZoomIn,
}

func toolbarPreviewDef(id string) toolbarItemDef {
	if def, ok := toolbarItemByID[id]; ok {
		return def
	}
	for _, section := range documentToolbarSections {
		for _, action := range section.actions {
			if action.id == id {
				def := toolbarItemDef{id: id, label: action.label, tip: action.label, icon: toolbarPreviewIcons[id]}
				switch id {
				case prefs.ToolbarHistory:
					def.shortcut = "history"
				case prefs.ToolbarFocus:
					def.shortcut = "focus"
				case prefs.ToolbarOutline:
					def.shortcut = "outline"
				case prefs.ToolbarMindMap:
					def.shortcut = "mindmap"
				case prefs.ToolbarAddSplit:
					def.shortcut = "split-add"
				}
				return def
			}
		}
	}
	return toolbarItemDef{}
}

func (a *App) canEditToolbarItems() bool {
	if a.prefs == nil {
		return false
	}
	for _, id := range a.prefs.ToolbarItems {
		if !prefs.IsValidToolbarItem(id) && toolbarPreviewIcons[id] == nil {
			return false
		}
	}
	return true
}

func (a *App) setToolbarItems(items []string) {
	if !a.canEditToolbarItems() {
		return
	}
	if a.toolbarModal.open {
		// Keep the preview out of unrelated preference saves.
		if !slices.Equal(a.toolbarModal.draft, items) {
			a.toolbarModal.draft = slices.Clone(items)
			a.optionsRevision++
			a.modelChanged()
		}
		return
	}
	// A failed context-menu removal must leave the button available to retry.
	if !slices.Equal(a.prefs.ToolbarItems, items) && a.commitToolbarItems(items) {
		a.optionsRevision++
		a.modelChanged()
	}
}

func (a *App) toolbarChanged() bool {
	return a.toolbarModal.open && a.canEditToolbarItems() && !slices.Equal(a.toolbarModal.draft, a.prefs.ToolbarItems)
}

func (a *App) commitToolbarItems(items []string) bool {
	next := *a.prefs
	if next.SetDocumentToolbar(items) {
		if !a.writePrefs(&next) {
			return false
		}
		*a.prefs = next
	}
	return true
}

func (a *App) closeToolbarPicker(save bool) {
	state := &a.toolbarModal
	if a.toolbarChanged() {
		if save && !a.commitToolbarItems(state.draft) {
			return
		}
		a.optionsRevision++
	}
	state.open = false
	state.draft = nil
	a.modelChanged()
}

func (a *App) toolbarItemTooltip(def toolbarItemDef) string {
	tip := i18n.T(def.tip)
	if def.shortcut != "" {
		return a.withKey(tip, def.shortcut)
	}
	return tip
}

func (a *App) toolbarItemActive(d *document, id string) bool {
	if d == nil {
		return false
	}
	switch id {
	case prefs.ToolbarOutline:
		return d.ed != nil && d.ed.OutlineOpen()
	case prefs.ToolbarMindMap:
		return d.mindMap != nil
	case prefs.ToolbarFocus:
		return a.focus
	case prefs.ToolbarHeadingNumbering:
		return d.ed != nil && d.ed.Doc.HeadingNumbering
	case prefs.ToolbarListNumbering:
		return d.ed != nil && d.ed.Doc.ListNumbering
	case "source":
		return d.source
	}
	ed := a.toolbarRichEditor(d)
	if ed == nil || ed.ReadOnly {
		return false
	}
	style := ed.Engine.CurrentStyle()
	switch id {
	case "bold":
		return style.Bold
	case "italic":
		return style.Italic
	case "underline":
		return style.Underline
	case "strike":
		return style.Strike
	case "highlight":
		return style.Highlight != ""
	case "inline-code":
		return style.Code
	case "annotate":
		return style.Annotation != ""
	}
	leaf := ed.Engine.LeafAt(ed.Caret)
	if leaf.Block == nil {
		return false
	}
	switch id {
	case "task":
		return leaf.Block.Kind == "task"
	case "bullet":
		return leaf.Block.Kind == "bullet"
	case "numbered":
		return leaf.Block.Kind == "numbered"
	case "quote":
		return leaf.Block.Kind == "quote" || ed.Engine.BlockByID(leaf.Owner).Kind == "blockquote"
	case "callout":
		return ed.Engine.CaretCallout() != nil
	case "toggle":
		return leaf.Block.Kind == "toggle"
	case "math":
		return leaf.Block.Kind == "math"
	case "code-block":
		return leaf.Block.Kind == "code" && !strings.EqualFold(strings.TrimSpace(leaf.Block.Language), "mermaid")
	case "mermaid":
		return leaf.Block.Kind == "code" && strings.EqualFold(strings.TrimSpace(leaf.Block.Language), "mermaid")
	}
	return false
}

func (a *App) runToolbarItem(d *document, id string) {
	if id == prefs.ToolbarSeparator || d == nil || d.loadErr != nil || d.isPDF() || d.isBook() || d.isMDZ() || d.isDatabase() || d.isWhiteboard() {
		return
	}
	run := func(fn func()) {
		switch {
		case a.activateDocument(d):
			fn()
		case a.dbPeek.open && a.dbPeek.doc == d:
			a.withDocument(d, fn)
		case a.inWindow(d):
			a.withDocument(d, fn)
		}
	}
	switch id {
	case "source":
		run(a.toggleSource)
		return
	case prefs.ToolbarOutline:
		if !d.source && d.ed != nil {
			run(d.ed.ToggleOutline)
		}
		return
	case prefs.ToolbarMindMap:
		if !d.source {
			run(func() { a.toggleDocumentMap(d) })
		}
		return
	case prefs.ToolbarFocus, prefs.ToolbarHistory, prefs.ToolbarAddSplit:
		if a.inWindow(d) || !a.activateDocument(d) {
			return
		}
		switch id {
		case prefs.ToolbarFocus:
			a.toggleFocus()
		case prefs.ToolbarHistory:
			a.openVersions()
		case prefs.ToolbarAddSplit:
			a.addSplitPane()
		}
		return
	}
	ed := a.toolbarRichEditor(d)
	if ed == nil || ed.ReadOnly {
		return
	}
	run(func() {
		switch id {
		case prefs.ToolbarHeadingNumbering:
			ed.SetHeadingNumbering(!ed.Doc.HeadingNumbering)
			ed.Focus()
		case prefs.ToolbarListNumbering:
			ed.SetListNumbering(!ed.Doc.ListNumbering)
			ed.Focus()
		case "table":
			ed.InsertTableBlock(3, 3)
		case "code-block":
			ed.InsertCodeBlock()
		case "link":
			ed.OpenLinkPopover()
		case "image":
			a.pickImages()
		case "math":
			ed.InsertMathBlock()
		case "inline-math":
			ed.InsertInlineMath()
			ed.Focus()
		case "callout":
			ed.InsertCalloutBlock()
		case "task":
			ed.SetBlockKind("task", 0)
		case "bullet":
			ed.SetBlockKind("bullet", 0)
		case "numbered":
			ed.SetBlockKind("numbered", 0)
		case "quote":
			ed.SetBlockKind("quote", 0)
		case "toggle":
			ed.InsertToggleBlock()
		case "rule":
			ed.InsertRuleBlock()
		case "columns":
			ed.InsertColumnsBlock()
		case "mermaid":
			ed.InsertMermaidFlowchart()
			ed.Focus()
		case "whiteboard":
			ed.InsertWhiteboard()
			ed.Focus()
		case "bold":
			ed.Wrap("**")
			ed.Focus()
		case "italic":
			ed.Wrap("*")
			ed.Focus()
		case "underline":
			ed.Wrap("_")
			ed.Focus()
		case "strike":
			ed.Wrap("~~")
			ed.Focus()
		case "inline-color":
			ed.OpenInlineColors()
		case "highlight":
			ed.Wrap("==")
			ed.Focus()
		case "inline-code":
			ed.Wrap("`")
			ed.Focus()
		case "annotate":
			ed.ToggleQuickAnnotation()
		}
	})
}

func (a *App) customToolbarContextMenu(m *editor.PopupMenu) {
	menuItem(m, iconSliders, i18n.T("自定义工具栏…")).OnClick(func() {
		a.openCustomToolbar()
	})
}

// toolbarControl draws both the live toolbar and its editable preview. Only
// the caller wires interactions, so arranging tools never edits the document.
func toolbarControl(t *ui.Theme, def toolbarItemDef, key, tip string, disabled bool) ui.Element {
	label := i18n.T(def.label)
	if def.id != prefs.ToolbarSeparator {
		return iconButtonWithTheme(t, key, def.icon, label, tip, disabled).Style(s.NoShrink(true))
	}
	b := ui.Box().Key(key).Role(ui.RoleSeparator).Label(label).
		Style(s.Width(toolbarSeparatorWidth), s.Height(toolbarButtonWidth), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
	b.Children(func() { toolbarDividerLine(t) })
	return b
}

func toolbarDividerLine(t *ui.Theme) {
	ui.Box().Style(s.Width(1), s.Height(14), s.Background(t.Text.Alpha(0.32)))
}

func toolbarItemWidth(id string) float32 {
	if id == prefs.ToolbarSeparator {
		return toolbarSeparatorWidth
	}
	return toolbarButtonWidth
}

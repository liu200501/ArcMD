package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Document windows and split panes own their editors, but not the main
// window's side panels. A review keeps the original disabled writing tools.
func (a *App) documentToolbar(d *document, available func() float32, review bool) {
	items := a.activeToolbarItems()
	if review {
		items = prefs.NormalizeToolbarItems(items)
	}
	type controls struct {
		documentToolbarState
		rich *editor.Editor
	}
	// The owner of this mounted strip does not change when a window closes.
	window, split := a.inWindow(d), a.splitViewActive()
	ui.DynamicOn(func() controls {
		a.watchModel()
		state := documentToolbarState{window: window, split: split, source: d.source, locked: d.locked(), zoomed: a.showPageZoomButton(d), noComments: !d.supportsComments()}
		if review {
			state = documentToolbarState{split: true}
		} else if !state.window && !state.split {
			state.gitConflict = a.gitPanel.snap.PendingMerge != nil
			state.cloudConflict = len(a.cloudConflicts()) > 0
			state.cloud = state.cloudConflict || a.cloudInToolbar()
		}
		if menu := d.displayMenu; menu != nil {
			state.zoomed = menu.zoomed
		}
		return controls{state, a.toolbarRichEditor(d)}
	}, func(k controls) {
		// Resize only rebuilds the strip when a button moves across the boundary.
		type placement struct {
			inline  string
			compact bool
		}
		var layout toolbarLayout
		ui.DynamicOn(func() placement {
			layout = layoutDocumentToolbar(items, k.documentToolbarState, available())
			return placement{strings.Join(layout.inline, " "), layout.compactLock}
		}, func(placement) {
			if len(layout.inline)+len(layout.overflow) == 0 {
				return
			}
			t := ui.Current().Theme()
			row := ui.Row().Key("custom-toolbar-strip").Style(s.Gap(toolbarGap), s.Align(s.Center), s.NoShrink(true))
			a.contextMenu(row, a.customToolbarContextMenu)
			row.Children(func() {
				for i, id := range layout.inline {
					draw := func() {
						switch id {
						case prefs.ToolbarSeparator:
							toolbarControl(t, toolbarItemByID[id], fmt.Sprintf("quick-divider-%d", i), "", false)
						case prefs.ToolbarFormat:
							d.ed.FormatButton()
						case prefs.ToolbarReadOnly:
							if k.locked && !layout.compactLock && !slices.Contains(items, id) {
								a.temporaryReadOnlyButton(d)
							} else {
								d.ed.ReadOnlyButton(func(on bool) { a.setDocumentReadOnly(d, on) })
							}
						case prefs.ToolbarPageDisplay:
							label := i18n.T("页面显示")
							a.iconMenuButton("page-display", iconProportions, label, label, !a.canAdjustPageWidth(d) && !a.canZoomPage(d), a.pageDisplayMenu(d))
						case prefs.ToolbarPageWidth:
							a.pageWidthButton(d)
						case prefs.ToolbarPageZoom:
							if k.zoomed {
								a.pageZoomButton(d).Style(s.Width(toolbarZoomWidth))
							} else {
								a.iconMenuButton("page-zoom", iconZoomIn, i18n.T("页面缩放"), i18n.T("页面缩放"), !a.canZoomPage(d), func(m *editor.PopupMenu) { a.pageZoomMenuFor(d, m) })
							}
						case prefs.ToolbarGit:
							a.gitPanelToolbarButton(t)
						case toolbarCloud:
							a.cloudToolbarButton(t)
						case prefs.ToolbarComments:
							a.commentsToolbarButton(t, d)
						case prefs.ToolbarQA:
							a.askToolbarButton(t)
						default:
							a.writingToolButton(t, d, toolbarPreviewDef(id))
						}
					}
					if id == prefs.ToolbarSeparator || !slices.Contains(items, id) || review {
						draw()
						continue
					}
					cell := ui.Row().Key("toolbar-item-"+id).Style(s.NoShrink(true), s.Align(s.Center))
					a.toolbarFeedback(cell, id)
					a.contextMenu(cell, func(m *editor.PopupMenu) {
						menuItem(m, iconPinOff, i18n.T("从工具栏移除")).OnClick(func() {
							a.removeToolbarItem(id)
						})
						a.customToolbarContextMenu(m)
					})
					cell.Children(draw)
				}
				if len(layout.overflow) > 0 {
					a.toolbarOverflow(d, layout, k.documentToolbarState)
				}
			})
		})
	})
}

func (a *App) temporaryReadOnlyButton(d *document) {
	tip := i18n.T("只读，点击恢复编辑")
	ui.ButtonBase().Key("reading-lock").KeepFocus().Label(tip).Tooltip(tip).Style(
		s.Width(toolbarLockWidth), s.Height(30), s.Radius(a.uiRadius(7)), s.Direction(s.Horizontal), s.Gap(4), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Background(s.Palette.Accent.Alpha(.12)), s.Hover(s.Background(hoverTone)),
	).OnClick(func() { a.setDocumentReadOnly(d, false) }).Children(func() {
		ui.Icon(iconLock).Style(s.FontSize(16), s.TextColor(s.Palette.Accent))
		ui.Text(i18n.T("只读")).Style(s.FontSize(11), s.SingleLine(true), s.TextColor(s.Palette.Accent))
	})
}

func (a *App) writingToolDisabled(d *document, id string) bool {
	switch id {
	case prefs.ToolbarAddSplit:
		return a.inWindow(d) || a.split != nil && len(a.split.panes) >= splitLimit
	case prefs.ToolbarFocus, prefs.ToolbarHistory:
		return a.inWindow(d)
	case prefs.ToolbarOutline, prefs.ToolbarMindMap:
		return d.source
	}
	ed := a.toolbarRichEditor(d)
	return a.coverFor(d) != nil || id != "source" && (ed == nil || ed.ReadOnly)
}

func (a *App) writingToolButton(t *ui.Theme, d *document, def toolbarItemDef) {
	id := def.id
	disabled := a.writingToolDisabled(d, id)
	tip := a.toolbarItemTooltip(def)
	if id == "source" && d.source {
		tip = a.withKey(i18n.T("返回富文本编辑"), "source")
	} else if disabled && d.locked() {
		tip = i18n.T("只读时不能修改格式")
	}
	btn := toolbarControl(t, def, "quick-"+id, tip, disabled)

	active := glass(t)
	if a.inWindow(d) || a.split != nil {
		active = s.Palette.Accent.Alpha(.14)
	}
	btn.Style(s.When(func() bool { a.watchModel(); return a.toolbarItemActive(d, id) }, s.Background(active)))
	btn.OnClick(func() { a.runToolbarItem(d, id) })
}

func (a *App) toolbarOverflow(d *document, layout toolbarLayout, state documentToolbarState) {
	label := i18n.T("更多快捷工具")
	box := ui.Box().Key("toolbar-overflow").Style(s.Width(30), s.Height(30), s.NoShrink(true))
	a.toolbarFeedback(box, layout.overflow...)
	box.Children(func() {
		// With the assistant on the right, leave room for the next panel.
		// Detached windows keep the trigger at the far right instead.
		var placement ui.Placement
		if !state.window {
			placement.Align = s.End
		}
		more := a.iconMenuButton("quick-overflow", iconChevronsRight, label, label, false, func(m *editor.PopupMenu) {
			m.KeepSubmenusInWindow()
			m.Controls(func(_ *ui.MenuParts, panel ui.Element, _ *editor.GlassMenuPanel) {
				panel.Style(s.MinWidth(min(278, ui.Current().Size().Get().Width-8)))
			})
			for _, id := range layout.overflow {
				a.toolbarMenuItem(m, d, id)
			}
			m.Separator()
			menuItem(m, iconSliders, i18n.T("自定义工具栏…")).OnClick(a.openCustomToolbar)
		}, ui.PopoverMenuButtonOptions{Placement: placement})
		a.contextMenu(more, a.customToolbarContextMenu)
		if !layout.dot {
			return
		}
		describe := func() string {
			a.watchModel()
			lines := []string{label}
			for _, id := range layout.overflow {
				if state.conflict(id) {
					name := i18n.T("版本控制")
					if id == toolbarCloud {
						name = i18n.T("变更")
					}
					status, _ := a.toolbarPanelStatus(id)
					// A failed or busy operation can coexist with a pending merge.
					// The dot still needs to explain why it remains visible.
					if id == prefs.ToolbarGit && a.gitPanelConflictCount() == 0 && (a.gitPanel.failed != nil || a.gitBadge().kind == gitBadgeBusy) {
						status += "\n" + i18n.T("合并待完成")
					}
					lines = append(lines, fmt.Sprintf(i18n.T("%s：%s"), name, status))
				}
			}
			return strings.Join(lines, "\n")
		}
		more.Tooltip(describe).Description(describe)
		ui.Box().Key("toolbar-conflict-dot").PassThrough(true).Style(s.Position(s.Absolute), s.Top(1), s.Right(1), s.Width(7), s.Height(7), s.Radius(3.5), s.Background(s.Palette.Danger))
	})
}

// Conflicts in the Changes panel can come from disk or cloud sync.
// Keep them visible even if another sync is in progress.
func (a *App) toolbarPanelStatus(id string) (string, bool) {
	if id == toolbarCloud {
		if n := len(a.cloudConflicts()); n > 0 {
			return gitPlural("%d 项冲突", n), true
		}
		switch a.cloudBadge().kind {
		case gitBadgeBusy:
			return i18n.T("正在同步"), false
		case gitBadgeFailed:
			return i18n.T("同步失败"), true
		}
		return "", false
	}
	switch b := a.gitBadge(); b.kind {
	case gitBadgeConflicts:
		return gitPlural("%d 项冲突", b.count), true
	case gitBadgeBusy:
		if a.gitPanel.busy == gitPushing {
			return i18n.T("正在推送…"), false
		}
		return i18n.T("正在拉取…"), false
	case gitBadgeFailed:
		if f := a.gitPanel.failed; f != nil {
			switch f.kind {
			case gitPulling:
				return i18n.T("拉取失败"), true
			case gitPushing:
				return i18n.T("推送失败"), true
			default:
				return i18n.T("合并还没有提交"), true
			}
		}
		return i18n.T("合并待完成"), true
	case gitBadgeChanges:
		return gitPlural("%d 项改动", b.count), false
	}
	return "", false
}

func (a *App) toolbarMenuItem(m *editor.PopupMenu, d *document, id string) {
	switch id {
	case prefs.ToolbarSeparator:
		m.Separator()
	case prefs.ToolbarFormat:
		submenuItem(m, editor.FormatIcon(), i18n.T("格式"), d.ed.FormatMenu()).Disabled(d.locked())
	case prefs.ToolbarReadOnly:
		label := i18n.T("设为只读")
		if d.locked() {
			label = i18n.T("恢复编辑")
		}
		menuItem(m, iconLock, label).OnClick(func() { a.setDocumentReadOnly(d, !d.locked()) })
	case prefs.ToolbarPageDisplay:
		submenuItem(m, iconProportions, i18n.T("页面显示"), a.pageDisplayMenu(d)).Disabled(!a.canAdjustPageWidth(d) && !a.canZoomPage(d))
	case prefs.ToolbarPageWidth:
		editor.GlassLazySubmenuItem(m, iconUnfoldHorizontal, i18n.T("页面宽度"), a.pageWidthMenu)
	case prefs.ToolbarPageZoom:
		editor.GlassLazySubmenuItem(m, iconZoomIn, i18n.T("页面缩放"), func(sub *editor.PopupMenu) { a.pageZoomMenuFor(d, sub) }).Disabled(!a.canZoomPage(d)).Status(func() (string, bool) {
			a.watchModel()
			return fmt.Sprintf("%d%%", pageZoomPercent(a.pageZoomFor(d))), false
		})
	case prefs.ToolbarGit, toolbarCloud:
		var item *editor.PopupItem
		if id == toolbarCloud {
			item = menuItem(m, iconCloud, i18n.T("变更")).PanelOpen(a.cloud.open).OnClick(a.toggleCloudPanel)
		} else {
			sp := a.state.ActiveSpace()
			item = menuItem(m, iconGitBranch, i18n.T("版本控制")).PanelOpen(a.gitPanel.open)
			a.menuKey(item, "git").Disabled(sp == nil || sp.IsExternal()).OnClick(a.toggleGitPanel)
		}
		item.Status(func() (string, bool) { a.watchModel(); return a.toolbarPanelStatus(id) })
	case prefs.ToolbarQA:
		a.menuKey(menuItem(m, iconAsk, i18n.T("问答")).PanelOpen(a.qa.open), "ask").OnClick(a.toggleQA)
	case prefs.ToolbarComments:
		item := menuItem(m, iconMessageSquareText, i18n.T("批注")).PanelOpen(d.commentsOpen)
		a.menuKey(item, "comments").Status(func() (string, bool) {
			a.watchModel()
			n, _ := a.commentCounts(d)
			if n > 99 {
				return "99+", false
			}
			if n > 0 {
				return fmt.Sprint(n), false
			}
			return "", false
		}).OnClick(a.toggleCommentsPanel)
	default:
		def := toolbarPreviewDef(id)
		disabled := a.writingToolDisabled(d, id)
		label := i18n.T(def.label)
		if id == "source" && d.source {
			label = i18n.T("返回富文本编辑")
		}
		active := a.toolbarItemActive(d, id)
		var item *editor.PopupItem
		if id == prefs.ToolbarOutline {
			item = menuItem(m, def.icon, label).PanelOpen(active)
		} else {
			item = menuCheckItem(m, def.icon, label, active)
		}
		item.Disabled(disabled)
		if def.shortcut != "" {
			item = a.menuKey(item, def.shortcut)
		}
		item.OnClick(func() { a.runToolbarItem(d, id) })
	}
}

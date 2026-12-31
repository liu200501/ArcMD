package app

import (
	"fmt"
	"slices"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/uiscroll"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Leave room for the default keyboard ring outside the scroll content.
const toolbarRingSpace = 4
const toolbarWindowInset = 80

const toolbarPickerHint = "点击工具添加或移除，拖动调整位置。回到文档后，可右键点击工具栏上的按钮将其移除。"

// A catalog item has no source index. A preview item records its position so
// that two identical separators can be moved and removed independently.
type toolbarDrag struct {
	id   string
	from int
}

// toolbarPicker lives only while the dialog is open. The two scroll containers
// stay mounted as their items change so adding tools keeps the catalog in place.
type toolbarPicker struct {
	app           *App
	fx            toolbarPickerFX
	tools         []ui.Element
	entries       []toolbarEntry
	dividerSerial int
	focusNext     int
	separatorTile ui.Element
	body, strip   ui.Element
	scroll        *ui.ScrollState
	hover         *ui.Signal[toolbarHover]
	landing       *ui.Memo[toolbarLanding]
}

func (a *App) customToolbarView() {
	size := ui.Current().Size()
	width := func() float32 { return min(536, max(0, size.Get().Width-toolbarWindowInset)) }
	height := func() float32 { return min(488, max(0, size.Get().Height-toolbarWindowInset)) }
	cancel := func() { a.closeToolbarPicker(false) }
	a.spaceModalWithDismiss("custom-toolbar", &a.toolbarModal.open, func() {
		if !a.toolbarChanged() {
			cancel()
		}
	}, func(t *ui.Theme) {
		p := &toolbarPicker{app: a, focusNext: -1, hover: ui.NewSignal(toolbarHover{}), scroll: ui.NewScrollState()}
		p.initFX()
		p.landing = ui.NewMemo(func() toolbarLanding {
			h := p.hover.Get()
			if h.zone != toolbarPreviewZone {
				return toolbarLanding{}
			}
			return toolbarLanding{tool: h.tool, gap: p.gapAt(h.at)}
		})
		p.body = ui.Column().Key("custom-toolbar-body").Style(s.Width(width), s.Height(height), s.Gap(12))
		// A keyboard tooltip can sit above the modal and mask its overlay shortcut.
		p.body.OnKey(func(e ui.KeyEvent) bool {
			if e.Mods != 0 || e.Key != ui.KeyEscape {
				return false
			}
			cancel()
			return true
		})
		p.body.OverlayShortcut(0, ui.KeyEscape, cancel)
		p.track(p.body, toolbarDialogZone, func(toolbarDrag, ui.Point) {})
		p.body.DrawOver(func(paint *ui.Painter, r ui.Rect) { p.drawLiftedTool(paint, r, t) })
		p.body.Children(func() {
			ui.Column().Style(s.Gap(4), s.NoShrink(true)).Children(func() {
				ui.Text(i18n.T("自定义工具栏")).Style(s.FontSize(16), s.FontWeight(600))
				ui.Text(i18n.T(toolbarPickerHint)).Style(s.FontSize(12), s.TextColor(t.TextMuted))
			})
			p.preview(t)
			ui.Box().Style(s.Height(1), s.Background(t.Text.Alpha(.10)), s.NoShrink(true))
			p.catalog(t, width)
			ui.Box().Style(s.Height(1), s.Background(t.Text.Alpha(.10)), s.NoShrink(true))
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
				reset := a.button("toolbar-default", i18n.T("恢复默认"), sbtnSecondary, false).Style(s.Padding(0, 12))
				p.defaultHover(reset)
				reset.OnClick(func() {
					p.cancelHoverPreview()
					a.setToolbarItems(prefs.DefaultDocumentToolbar())
				})
				ui.Spacer()
				a.button("toolbar-cancel", i18n.T("取消"), sbtnSecondary, false).Style(s.Padding(0, 12)).OnClick(cancel)
				a.button("toolbar-done", i18n.T("完成"), sbtnPrimary, false).OnClick(func() { a.closeToolbarPicker(true) })
			})
		})
	})
}

func (p *toolbarPicker) preview(t *ui.Theme) {
	a := p.app
	panel := ui.Column().Key("toolbar-active-strip").Style(s.Gap(6), s.NoShrink(true))
	p.bindDropArea(panel, t)
	panel.Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(i18n.T("当前工具栏")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(t.TextMuted), s.Grow(1))
			p.separator(t)
			modelView(a, func() bool { return len(a.activeToolbarItems()) == 0 }, func() {
				a.button("toolbar-clear", i18n.T("清空"), sbtnGhost, len(a.activeToolbarItems()) == 0).
					Style(s.Height(24), s.Padding(0, 6)).OnClick(func() {
					p.cancelHoverPreview()
					a.setToolbarItems(nil)
				})
			})
		})
		p.strip = ui.ScrollView().TrackScroll(p.scroll).Key("toolbar-preview").Role(ui.RoleToolbar).Label(i18n.T("当前工具栏")).
			Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Align(s.Center), s.Height(40), s.MinWidth(0), s.Margin(0, -toolbarRingSpace), s.Padding(0, toolbarRingSpace), s.Gap(toolbarGap))

		// The header contains a drag source (Separator), but only the highlighted row accepts drops.
		p.track(p.strip, toolbarPreviewZone, func(d toolbarDrag, at ui.Point) {
			gap := p.gapAt(at)
			if d.from < 0 {
				p.dropTool(d, gap)
				return
			}
			p.movePreviewTool(d, gap)
		})
		p.strip.Children(func() {
			p.previewContent(t, func() {
				modelView(a, func() uint64 { return a.optionsRevision }, func() {
					items := a.activeToolbarItems()
					p.syncEntries(items)
					p.tools = make([]ui.Element, 0, len(items))
					if len(items) == 0 {
						ui.Text(i18n.T("暂未添加工具")).Style(s.FontSize(12), s.TextColor(t.TextMuted)).
							Hidden(func() bool { return p.landing.Get().tool.id != "" || p.fx.pending.Get() != "" })
					}
					dividers := 0
					for i, id := range items {
						def := toolbarPreviewDef(id)
						key, label := p.entries[i].key, i18n.T(def.label)
						if id == prefs.ToolbarSeparator {
							dividers++
							label = fmt.Sprintf(i18n.T("工具栏分隔符 %d"), dividers)
						}
						tip := i18n.T("拖动排序，或按左右方向键移动、Delete 移除")
						btn := toolbarControl(t, def, "preview:"+key, label, false).
							Role(ui.RoleButton).Focusable().Label(fmt.Sprintf(i18n.T("%s（工具栏预览）"), label)).Description(tip).Tooltip(label+"\n"+tip).
							Style(s.Radius(p.app.uiRadius(8)), s.Cursor(s.CursorGrab), s.Hover(s.Background(hoverFill(t))))
						d := toolbarDrag{id: id, from: i}
						btn.Children(func() { p.dragHandle(d) })
						p.previewFeedback(btn, key, t)
						p.arrangeTool(btn, d, key)
						btn.OnKey(func(e ui.KeyEvent) bool {
							if e.Mods != 0 {
								return false
							}
							switch e.Key {
							case ui.KeyLeft:
								if i > 0 {
									p.movePreviewTool(d, i-1)
								}
							case ui.KeyRight:
								if i+1 < len(items) {
									p.movePreviewTool(d, i+2)
								}
							case ui.KeyDelete, ui.KeyBackspace:
								p.keyboardDrop(d, -1, min(i, len(items)-2))
							default:
								return false
							}
							return true
						})
						p.tools = append(p.tools, btn)
						if p.focusNext == i {
							btn.AutoFocus()
							p.focusNext = -1
						}
					}
					// A tool from the catalog takes a full flex slot before release.
					// Its neighbors keep their controls and animate to their new places.
					ui.DynamicOn(func() string {
						d := p.landing.Get().tool
						if d.from == -1 {
							return d.id
						}
						return ""
					}, func(id string) {
						if id == "" {
							return
						}
						def := toolbarPreviewDef(id)
						cell := ui.Box().Key("incoming-tool").IgnoreInput(true).Role(ui.RoleImage).
							Label(fmt.Sprintf(i18n.T("%s（工具栏预览）"), i18n.T(def.label))).
							Style(s.Width(toolbarItemWidth(id)), s.Height(toolbarButtonWidth), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
						p.arrangeTool(cell, toolbarDrag{id: id, from: -1}, p.nextEntry(id).key)
						cell.Children(func() {
							if id == prefs.ToolbarSeparator {
								toolbarDividerLine(t)
							} else {
								ui.Icon(def.icon).Style(s.FontSize(16), s.TextColor(t.Text.Alpha(0.72)))
							}
						})
					})
					p.pendingTool(t)
				})
			})
		})
	})
}

func (p *toolbarPicker) keyboardDrop(d toolbarDrag, gap, focus int) {
	if p.dropTool(d, gap) {
		if focus >= 0 {
			p.focusNext = focus
		} else {
			p.separatorTile.Focus()
		}
	} else if focus >= 0 && focus < len(p.tools) {
		p.tools[focus].Focus()
	}
}

func (p *toolbarPicker) catalog(t *ui.Theme, width func() float32) {
	a := p.app
	category := ui.NewSignal(a.toolbarModal.category)
	parts := ui.SegmentedBase(category)
	track := parts.Group.Key("toolbar-categories").Label(i18n.T("可用工具")).Style(s.Height(34), s.Padding(3), s.Gap(2), s.Radius(p.app.uiRadius(9)), s.Background(t.Text.Alpha(.055)), s.BorderWidth(1), s.BorderColor(t.Text.Alpha(.09)), s.Align(s.Stretch), s.NoShrink(true))
	track.OnChange(func() { a.toolbarModal.category = category.Peek() })
	track.Children(func() {
		for i, name := range toolbarCategories {
			label := i18n.T(name)
			seg := parts.Segment().Label(label).Style(s.Basis(0), s.Grow(1), s.MinWidth(0), s.Radius(p.app.uiRadius(6)), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(hoverFill(t))), s.Checked(s.Background(t.Surface), s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: t.Text.Alpha(.12)})))
			seg.Children(func() {
				ui.Text(label).Style(s.FontSize(12), s.SingleLine(true), s.FontWeight(func() s.Weight {
					if category.Get() == i {
						return 600
					}
					return 500
				}))
			})
		}
	})
	ui.DynamicOn(category.Get, func(index int) { p.category(t, width, toolbarCategories[index]) })
}

func (p *toolbarPicker) category(t *ui.Theme, width func() float32, category string) {
	var catalog ui.Element
	// Keep the focus ring and scrollbar in the dialog margins so the
	// outermost tiles line up with the segmented control and footer.
	ui.Column().Key("toolbar-catalog-wrap").Style(s.Grow(1), s.MinHeight(0), s.Margin(-2, -uiscroll.Gutter-toolbarRingSpace, -2, -toolbarRingSpace)).Children(func() {
		catalog = ui.ScrollView().Key("toolbar-catalog").Label(i18n.T("可用工具")).
			Style(s.Grow(1), s.MinHeight(0), s.Gap(12), s.Padding(toolbarRingSpace, uiscroll.Gutter+toolbarRingSpace, toolbarRingSpace, toolbarRingSpace))
		uiscroll.Attach(catalog, uiscroll.Options{Vertical: true})
	})
	p.track(catalog, toolbarCatalogZone, func(d toolbarDrag, _ ui.Point) {
		if d.from >= 0 {
			p.dropTool(d, -1)
		}
	})
	rad := p.app.uiRadius(8)
	catalog.DrawOver(func(paint *ui.Painter, r ui.Rect) {
		h := p.hover.Peek()
		if h.zone == toolbarCatalogZone && h.tool.from >= 0 {
			paint.Border(r, t.Accent, 1.5, rad)
		}
	})
	catalog.Children(func() {
		ui.DynamicOn(func() int {
			// Leave at least 168 DIP per English formatting tile in a
			// three-column row so "List Numbering" fits on the second line.
			if width() < 460 || i18n.English() && category == "排版" && width() < 520 {
				return 2
			}
			// Below a 616 DIP window (full 536 DIP modal width), keep formatting
			// in three columns so the six-character numbering label never wraps
			// under wider CJK fonts on Windows and Linux.
			if i18n.English() || category == "排版" && (i18n.Traditional() || width() < 616-toolbarWindowInset) {
				return 3
			}
			return 4
		}, func(cols int) {
			for _, section := range documentToolbarSections {
				if section.category != category {
					continue
				}
				ui.Column().Key("group:"+section.heading).Style(s.Gap(6), s.NoShrink(true)).Children(func() {
					ui.Text(i18n.T(section.heading)).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(t.TextMuted))
					// Allow two lines for the longer English numbering label across
					// platform fonts without resizing neighboring list tiles.
					height := float32(34)
					if i18n.English() && section.heading == "段落与编号" {
						height = 46
					}
					for start := 0; start < len(section.actions); start += cols {
						row := section.actions[start:min(start+cols, len(section.actions))]
						ui.Row().Key(row[0].id).Style(s.Gap(8), s.Align(s.Stretch)).Children(func() {
							// A zero flex basis is clamped to each tile's padding and
							// border. Give empty slots the same starting width instead.
							for col := range cols {
								var cell ui.Element
								if col < len(row) {
									cell = p.tile(t, toolbarPreviewDef(row[col].id))
								} else {
									cell = ui.Box()
								}
								cell.Style(s.Basis(34), s.Grow(1), s.MinHeight(height))
							}
						})
					}
				})
			}
		})
	})
}

func (p *toolbarPicker) separator(t *ui.Theme) {
	label := i18n.T("分隔符")
	tile := ui.Row().Key("toolbar-add-divider").Role(ui.RoleButton).Focusable().Label(label).Tooltip(i18n.T("可重复添加，用竖线给工具分组")).Style(s.Height(24), s.Padding(0, 6), s.Gap(4), s.Radius(p.app.uiRadius(5)), s.Align(s.Center), s.Hover(s.Background(hoverFill(t))))
	tile.Children(func() {
		ui.Icon(iconPlus).Style(s.FontSize(13))
		ui.Text(label).Style(s.FontSize(12.5), s.FontWeight(500))
	})
	p.separatorTile = tile
	p.tileHover(tile, prefs.ToolbarSeparator, func() bool { return false })
	p.catalogAction(tile, prefs.ToolbarSeparator)
}

func (p *toolbarPicker) catalogAction(tile ui.Element, id string) {
	a := p.app
	d := toolbarDrag{id: id, from: -1}
	added := func() bool { return id != prefs.ToolbarSeparator && slices.Contains(a.activeToolbarItems(), id) }
	tile.Children(func() { ui.Show(func() bool { a.watchModel(); return !added() }, func() { p.dragHandle(d) }) })
	toggle := func(keys bool) {
		p.cancelHoverPreview()
		items := a.activeToolbarItems()
		if added() {
			p.dropTool(toolbarDrag{id: id, from: slices.Index(items, id)}, -1)
			return
		}
		if keys {
			p.keyboardDrop(d, len(items), len(items))
		} else if p.dropTool(d, len(items)) {
			p.scroll.ScrollTo(float32(len(items)+1)*(toolbarButtonWidth+toolbarGap), 0)
		}
	}
	tile.OnClick(func() { toggle(false) }).OnKey(func(e ui.KeyEvent) bool {
		if e.Mods != 0 || e.Key != ui.KeyEnter && e.Key != ui.KeySpace {
			return false
		}
		toggle(true)
		return true
	})
}

func (p *toolbarPicker) tile(t *ui.Theme, def toolbarItemDef) ui.Element {
	a := p.app
	added := func() bool { a.watchModel(); return slices.Contains(a.activeToolbarItems(), def.id) }
	label := i18n.T(def.label)
	hint := i18n.T(toolbarPickerHint)
	ink := t.Accent.Mix(t.Text, .48)
	if t.Dark {
		ink = t.Accent.Mix(t.Text, .60)
	}
	tile := ui.Row().Key("catalog:"+def.id).Role(ui.RoleCheckBox).Checked(added).Focusable().Label(label).Description(hint).
		Style(s.MinWidth(0), s.Padding(4, 5), s.Gap(4), s.Radius(p.app.uiRadius(8)), s.Align(s.Center)).
		Style(s.BorderWidth(1), s.Background(t.Text.Alpha(.035)), s.BorderColor(t.Text.Alpha(.08)), s.Cursor(s.CursorPointer)).
		Style(s.Hover(s.Background(hoverFill(t))), s.When(added, s.Background(t.Accent.Alpha(.10)), s.BorderColor(t.Accent.Alpha(.32))))
	handle := p.tileHover(tile, def.id, added)
	tile.Style(s.Opacity(func() float32 {
		if p.hover.Get().tool == (toolbarDrag{id: def.id, from: -1}) {
			return .5
		}
		return 1
	}))
	tile.Children(func() {
		// The square and hash fill more of their view boxes than the list
		// glyphs. Keep their centers and the text column fixed.
		size := float32(15)
		switch def.id {
		case "toggle":
			size = 13
		case prefs.ToolbarHeadingNumbering:
			size = 14
		case prefs.ToolbarListNumbering:
			size = 16
		}
		ui.Box().Style(s.Width(16), s.Height(16), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			fade := ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 80 * time.Millisecond, Ease: ui.EaseOut}, Opacity: true})
			ui.Icon(def.icon).Style(s.FontSize(size), s.NoShrink(true), s.TextColor(t.Text.Alpha(.72)), s.When(added, s.TextColor(ink)), fade, s.When(handle, s.Opacity(0)))
			ui.Icon(toolbarGripIcon).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.FontSize(16), s.TextColor(t.TextMuted), fade, s.Opacity(0), s.When(handle, s.Opacity(1)))
		})
		// Add to the 4 DIP row gap only on the icon side of the label.
		ui.Text(label).Style(s.MarginStart(3), s.FontSize(12.5), s.FontWeight(500), s.Grow(1), s.MinWidth(0), s.When(added, s.TextColor(ink)))
		ui.DynamicOn(added, func(on bool) {
			if on {
				ui.Icon(iconCheck).Style(s.FontSize(12), s.NoShrink(true), s.TextColor(ink))
			} else {
				ui.Icon(iconPlus).Style(s.FontSize(12), s.NoShrink(true), s.TextColor(t.Text.Alpha(.80)))
			}
		})
	})
	p.catalogAction(tile, def.id)
	return tile
}

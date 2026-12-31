package editor

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// PopupMenu holds an ArcMD menu's commands independently of their trigger.
// MenuBase owns pointer tracking, focus, dismissal and keyboard navigation.
type PopupMenu struct {
	fitSubmenus bool
	items       []*PopupItem
	controls    func(*ui.MenuParts, ui.Element, *GlassMenuPanel)
}

// KeepSubmenusInWindow lets a submenu overlap its parent when neither
// side can fit the entire panel, as in a narrow document window.
func (m *PopupMenu) KeepSubmenusInWindow() { m.fitSubmenus = true }

func fitSubmenu(panel ui.Element) {
	window, size := ui.Current().Size(), panel.Size()
	panel.Style(s.Dynamic(func() s.Attr {
		width := size.Get().Width
		if width == 0 {
			return s.Attr{}
		}
		// Clamp the untransformed box so repeated updates never add offsets.
		const edge = 4
		x := panel.LayoutBounds().X
		rightmost := window.Get().Width - edge - width
		return s.Translate(max(edge, min(x, rightmost))-x, 0)
	}))
}

// Controls mounts interactive rows before the commands of a glass popup.
// The menu owns keyboard navigation and dismissal for these rows too.
func (m *PopupMenu) Controls(build func(*ui.MenuParts, ui.Element, *GlassMenuPanel)) {
	m.controls = build
}

// PopupItem configures a command or the trigger of a submenu.
type PopupItem struct {
	label, subtitle, trailing            string
	checked, disabled, danger, separator bool
	checkable, hideCheck                 bool
	mods                                 ui.Modifiers
	key                                  ui.Key
	click                                func()
	content                              func(ui.MenuItemContent)
	custom                               func(closeMenu func())
	sub                                  func() *PopupMenu
	status                               func() (string, bool)
}

func (m *PopupMenu) Item(label string) *PopupItem {
	it := &PopupItem{label: label}
	m.items = append(m.items, it)
	return it
}
func (m *PopupMenu) Custom(fn func(closeMenu func())) {
	m.items = append(m.items, &PopupItem{custom: fn})
}
func (m *PopupMenu) Separator() { m.Item("").separator = true }
func (m *PopupMenu) Submenu(label string, build func(*PopupMenu)) *PopupItem {
	it := m.Item(label)
	sub := &PopupMenu{}
	build(sub)
	it.sub = func() *PopupMenu { return sub }
	return it
}
func (it *PopupItem) OnClick(fn func()) *PopupItem { it.click = fn; return it }
func (it *PopupItem) Disabled(v bool) *PopupItem   { it.disabled = v; return it }
func (it *PopupItem) Checked(v bool) *PopupItem    { it.checkable, it.checked = true, v; return it }
func (it *PopupItem) Danger() *PopupItem           { it.danger = true; return it }
func (it *PopupItem) Subtitle(v string) *PopupItem { it.subtitle = v; return it }
func (it *PopupItem) Trailing(v string) *PopupItem { it.trailing = v; return it }

// PanelOpen exposes the panel state to assistive technology without
// placing a checkmark next to counts or sync status in a glass menu.
func (it *PopupItem) PanelOpen(open bool) *PopupItem {
	it.hideCheck = true
	return it.Checked(open)
}

// Status shows live detail in place of the shortcut hint in a glass menu.
// The second result marks an exceptional state, not a destructive command.
func (it *PopupItem) Status(detail func() (string, bool)) *PopupItem {
	it.status = detail
	return it
}

func (it *PopupItem) Shortcut(mods ui.Modifiers, key ui.Key) *PopupItem {
	it.mods, it.key = mods, key
	return it
}
func (it *PopupItem) Content(fn func(ui.MenuItemContent)) *PopupItem { it.content = fn; return it }

// NativeMenu renders commands through MyGo's standard menu-button presenter.
func NativeMenu(build func(*PopupMenu), onAction ...func()) func(*ui.Menu) {
	return func(native *ui.Menu) {
		m := &PopupMenu{}
		build(m)
		var notify func()
		if len(onAction) > 0 {
			notify = onAction[0]
		}
		m.native(native, notify)
	}
}
func (m *PopupMenu) native(dst *ui.Menu, onAction func()) {
	for _, it := range m.items {
		if it.custom != nil {
			continue
		}
		if it.separator {
			dst.Separator()
			continue
		}
		var row *ui.MenuItem
		if it.sub != nil {
			row = dst.Submenu(it.label, func(sub *ui.Menu) { it.sub().native(sub, onAction) })
		} else {
			row = dst.Item(it.label)
		}
		click := it.click
		if click != nil && onAction != nil {
			orig := click
			click = func() {
				orig()
				onAction()
			}
		}
		row.Disabled(it.disabled).Subtitle(it.subtitle).Trailing(it.trailing).OnClick(click)
		if it.key != 0 {
			row.Shortcut(it.mods, it.key)
		}
		if it.danger {
			row.Danger()
		}
		switch {
		case it.content != nil:
			row.Content(it.content)
		case it.checkable:
			row.Content(glassMenuItemContent(nil, s.Color{}, it.label, false, it.danger, it.checked))
		}
	}
}

// GlassPopup installs ArcMD's glass panel in a native menu or submenu.
func GlassPopup(parts *ui.MenuParts, opts ui.PopoverMenuButtonOptions, accent func() s.Color, build func(*PopupMenu)) {
	GlassPopupPage(parts, opts, nil, accent, nil, build)
}

// GlassPopupPage installs ArcMD's glass panel in a menu using dynamic page and accent lookups.
func GlassPopupPage(parts *ui.MenuParts, opts ui.PopoverMenuButtonOptions, page func() Page, accent func() s.Color, onAction func(), build func(*PopupMenu)) {
	parts.Popup(func(panel ui.Element) {
		m := &PopupMenu{}
		build(m)
		var acc s.Color
		if accent != nil {
			acc = accent()
		}
		m.drawPanel(parts, panel, opts, page, acc, onAction, false)
	}, opts.Placement)
}

// GlassContextMenu opens a glass menu at the pointer or the focused target.
func GlassContextMenu(target ui.Element, panelStyle s.Attr, accent func() s.Color, build func(*PopupMenu)) ui.Element {
	return GlassContextMenuPage(target, panelStyle, nil, accent, nil, build)
}

// GlassContextMenuPage opens a glass menu with dynamic theme/page evaluation at open time.
func GlassContextMenuPage(target ui.Element, panelStyle s.Attr, page func() Page, accent func() s.Color, onAction func(), build func(*PopupMenu)) ui.Element {
	menu := ui.ContextMenuBase(target, ui.NewSignal(false))
	GlassPopupPage(menu, ui.PopoverMenuButtonOptions{Panel: panelStyle}, page, accent, onAction, build)
	return target
}

func (m *PopupMenu) drawPanel(parts *ui.MenuParts, panel ui.Element, opts ui.PopoverMenuButtonOptions, page func() Page, accent s.Color, onAction func(), nested bool) {
	t := ui.Untrack(func() *ui.Theme { return ui.Current().Theme() })
	var pg Page
	if page != nil {
		pg = page()
	}
	if accent.IsSet() {
		pg.MenuAccent = accent
	}
	pal := glassMenuColors(t, pg)
	panel.Style(s.MinWidth(196), s.Overflow(s.Scroll))
	panelRad := pg.CornerRadius(GlassMenuRadius)
	rowRad := pg.CornerRadius(GlassMenuRowRadius)
	pill := NewGlassMenuPanel(panel, panelRad)
	StyleGlassMenuPanel(panel, t, pg, func(p *ui.Painter, r ui.Rect) { pill.Paint(p, r, pal.highlight) })
	if m.controls != nil {
		m.controls(parts, panel, pill)
	}
	direction := ui.Untrack(func() ui.Direction { return ui.Current().Direction() })
	for _, it := range m.items {
		if it.custom != nil {
			it.custom(func() {
				parts.Close()
				if onAction != nil {
					onAction()
				}
			})
			continue
		}
		if it.separator {
			parts.Separator().Style(s.Height(1), s.Margin(3, 6), s.Background(pal.sep), s.NoShrink(true))
			continue
		}
		var row ui.Element
		if it.sub != nil {
			sub := parts.Submenu()
			row = sub.Trigger
			if nested {
				ui.Effect(func() {
					if panel.AttachedPlacement().Side == ui.SideLeft {
						row.Direction(ui.RightToLeft)
					} else {
						row.Direction(direction)
					}
				})
			}
			sub.Popup(func(subPanel ui.Element) {
				ui.OnCleanup(pill.OpenSubmenu(row))
				child := it.sub()
				if m.fitSubmenus {
					child.KeepSubmenusInWindow()
					fitSubmenu(subPanel)
				}
				child.drawPanel(sub, subPanel, opts, page, accent, onAction, true)
			}, ui.Placement{Side: ui.SideRight, Offset: contextSubMenuOffset, EdgeMargin: 15})
		} else {
			if it.checkable {
				row = parts.CheckItem(ui.NewSignal(it.checked))
			} else {
				row = parts.Item()
			}
			if it.click != nil || onAction != nil {
				click := it.click
				row.OnClick(func() {
					if click != nil {
						click()
					}
					if onAction != nil {
						onAction()
					}
				})
			}
		}
		row.Label(it.label)
		row.Disabled(it.disabled).FocusRing(false).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.MinHeight(GlassMenuRowHeight), s.NoShrink(true), s.Padding(0, 10), s.Radius(rowRad), opts.Item)
		if it.subtitle != "" || it.trailing != "" {
			row.Description(strings.Trim(it.subtitle+"\n"+it.trailing, "\n"))
		}
		if it.key != 0 {
			row.KeyShortcuts(it.mods, it.key)
		}
		ink := pal.text
		mut := pal.muted
		active := pal.highlight
		hiInk, hiMut := pal.onHighlight, pal.onHighlightMuted
		if it.danger {
			ink = pal.dangerInk
			active = pal.dangerFill
			hiInk, hiMut = pal.onDanger, pal.onDanger.Alpha(0.84)
		}
		if it.disabled {
			ink = pal.disabled
			mut = pal.disabled
		} else {
			pill.Bind(row, active, rowRad)
		}
		highlighted := ui.NewMemo(func() bool { return pill.RowActive(row, it.disabled) })
		row.Style(s.TextColor(ink), s.When(highlighted.Get, s.TextColor(hiInk)))
		row.Children(func() {
			ui.Row().Direction(direction).Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Column().Direction(direction).Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					if it.content != nil {
						it.content(ui.MenuItemContent{Highlighted: highlighted, Disabled: it.disabled})
					} else {
						ui.Text(it.label).Style(s.FontSize(13), s.SingleLine(true))
					}
					if it.subtitle != "" {
						ui.Text(it.subtitle).Style(s.FontSize(11), s.TextColor(mut), s.When(highlighted.Get, s.TextColor(hiMut)))
					}
				})
				if it.trailing != "" {
					ui.Text(it.trailing).Style(s.FontSize(11), s.TextColor(mut), s.When(highlighted.Get, s.TextColor(hiMut)))
				}
				if it.checked && !it.hideCheck {
					ui.Icon(iconCheck).Style(s.FontSize(13.5), s.NoShrink(true))
				}
				shortcut := func() {
					if it.key != 0 {
						ui.Text(ui.ShortcutText(it.mods, it.key)).Style(s.FontSize(11), s.TextColor(mut), s.When(highlighted.Get, s.TextColor(hiMut)))
					}
				}
				if it.status == nil {
					shortcut()
				} else {
					it.drawStatus(row, mut, pal.dangerInk, shortcut)
				}
				if it.sub != nil {
					ui.Icon(iconChevronRight).Style(s.FontSize(13), s.TextColor(mut), s.When(highlighted.Get, s.TextColor(hiMut)))
				}
			})
		})
	}
}

// Keep the command label and accessibility shortcut stable when the
// visible hint gives way to a count, progress message or failure.
func (it *PopupItem) drawStatus(row ui.Element, muted, danger s.Color, shortcut func()) {
	type detail struct {
		text  string
		alert bool
	}
	status := ui.NewMemo(func() detail {
		text, alert := it.status()
		return detail{text, alert}
	})
	row.Description(func() string { return status.Get().text })
	ui.DynamicOn(status.Get, func(v detail) {
		if v.text == "" {
			shortcut()
			return
		}
		ui.Text(v.text).Style(s.FontSize(12), s.SingleLine(true), s.NoShrink(true), s.TextColor(muted),
			s.When(v.alert && !it.disabled, s.FontWeight(550), s.TextColor(danger)))
	})
}

package app

import (
	"path"
	"sort"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// tabEntry is one tab in the top tab strip: a document, whether it is the one
// shown, and whether it is pinned.
type tabEntry struct {
	sp     *space.Space
	rel    string
	shown  bool
	pinned bool
}

// tabEntries gathers the documents the strip shows: the shown one, the split
// view's panes, and the pinned documents kept open, each once, pinned first.
func (a *App) tabEntries() []tabEntry {
	seen := map[string]bool{}
	var out []tabEntry
	add := func(sp *space.Space, rel string, shown bool) {
		if sp == nil || rel == "" {
			return
		}
		key := sp.ID + "\x00" + rel
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, tabEntry{sp: sp, rel: rel, shown: shown, pinned: a.tabPinned(sp.ID, rel)})
	}
	if a.doc != nil && a.doc.space != nil {
		add(a.doc.space, a.doc.rel, true)
	}
	if a.split != nil {
		for _, p := range a.split.panes {
			if p.doc != nil && p.doc.space != nil {
				add(p.doc.space, p.doc.rel, p.doc == a.doc)
			}
		}
	}
	for p, d := range a.openDocs {
		if d != nil {
			add(a.state.Get(p.space), p.rel, d == a.doc)
		}
	}
	// A tab pinned and then closed stays in the strip, without reopening it.
	var closed []place
	for p := range a.tabPins {
		if !seen[p.space+"\x00"+p.rel] {
			closed = append(closed, p)
		}
	}
	sort.Slice(closed, func(i, j int) bool {
		if closed[i].space != closed[j].space {
			return closed[i].space < closed[j].space
		}
		return closed[i].rel < closed[j].rel
	})
	for _, p := range closed {
		add(a.state.Get(p.space), p.rel, false)
	}
	// Pinned tabs first, then the rest in insertion order.
	pinned := out[:0:0]
	rest := out[:0:0]
	for _, e := range out {
		if e.pinned {
			pinned = append(pinned, e)
		} else {
			rest = append(rest, e)
		}
	}
	return append(pinned, rest...)
}

// tabLabel is a tab's visible name: the file name (or the whole path when the
// setting asks), truncated after the tenth character when that setting is on.
func (a *App) tabLabel(rel string) string {
	name := path.Base(rel)
	if !a.prefs.TabsFileNameOnly {
		if dir := path.Dir(rel); dir != "." && dir != "" {
			name = dir + "/" + path.Base(rel)
		}
	}
	if a.prefs.TabsTruncateName {
		r := []rune(name)
		if len(r) > 10 {
			name = string(r[:10]) + "…"
		}
	}
	return name
}

// tabPinned reports whether the document is pinned in the tab strip. It is
// independent of Space.Pins, which moves the row in the sidebar.
func (a *App) tabPinned(spaceID, rel string) bool {
	return a.tabPins[place{spaceID, rel}]
}

func (a *App) toggleTabPin(sp *space.Space, rel string) {
	if sp == nil {
		return
	}
	p := place{sp.ID, rel}
	if a.tabPins[p] {
		delete(a.tabPins, p)
	} else {
		a.tabPins[p] = true
	}
	a.modelChanged()
}

// tabStrip draws the Obsidian-style tab strip in the toolbar: one tab per open
// document, the shown one highlighted, pinned tabs first and sized to their
// names, a close button on hover, and a "+" to open the command bar.
func (a *App) tabStrip(usable float32) {
	t := spaceTheme(a.baseTheme(ui.Current()), a.look)
	entries := a.tabEntries()
	row := ui.Row().Key("tab-strip").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(style.Fill), style.Gap(2), style.Align(style.Center), style.Overflow(style.Clip))
	row.Children(func() {
		if len(entries) == 0 {
			ui.Text(i18n.T("没有打开的文档")).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.Padding(0, 8))
		}
		for _, e := range entries {
			a.tabItem(t, e)
		}
		add := ui.ButtonBase().Key("tab-new").Style(style.Width(26), style.Height(26), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).Label(i18n.T("打开文档")).Tooltip(i18n.T("打开文档"))
		add.Style(style.Hover(style.Background(hoverFill(t))))
		add.Children(func() { ui.Icon(iconPlus).Style(style.FontSize(15), style.TextColor(style.Palette.TextMuted)) })
		add.OnClick(func() { a.openPalette() })
	})
	// A document dragged from the sidebar opens as a tab when dropped here.
	dropOver := ui.NewSignal(false)
	row.Style(style.Background(func() style.Color {
		if dropOver.Get() {
			return hoverFill(t)
		}
		return style.Color{}
	}))
	row.OnDragOver[dragged](func(d dragged, in bool) {
		sp := a.state.Get(d.space)
		dropOver.Set(in && sp != nil && vault.IsDocument(d.rel))
	})
	row.OnDrop[dragged](func(d dragged, _ ui.Point) {
		dropOver.Set(false)
		sp := a.state.Get(d.space)
		if sp == nil || !vault.IsDocument(d.rel) {
			return
		}
		a.openAnywhere(sp.ID, d.rel)
	})
}

// tabItem draws one tab.
func (a *App) tabItem(t *ui.Theme, e tabEntry) {
	label := a.tabLabel(e.rel)
	title := a.iconTitle(e.sp.ID, e.rel)
	key := "tab:" + e.sp.ID + "\x00" + e.rel

	tab := ui.Row().Key(key).Style(style.Height(30), style.Radius(7), style.Padding(0, 8), style.Gap(6), style.Align(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true))
	// Width: pinned tabs and (when not equal-width) ordinary tabs size to their
	// names; equal-width tabs share the strip evenly.
	if e.pinned || !a.prefs.TabsEqualWidth {
		tab.Style(style.MaxWidth(style.Percent(60)))
	} else {
		tab.Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
	}
	if e.shown {
		tab.Style(style.Background(glass(t)))
	} else {
		tab.Style(style.Hover(style.Background(hoverFill(t))))
	}
	tab.Children(func() {
		fileIcon(e.rel, title, 15)
		nameStyle := style.Of(style.FontSize(12.5), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		if e.shown {
			nameStyle = style.Of(style.FontSize(12.5), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.FontWeight(600))
		}
		ui.Text(label).Style(nameStyle).Tooltip(e.rel)
		if a.prefs.TabsPinnable && e.pinned {
			ui.Icon(iconPin).Style(style.FontSize(11), style.TextColor(t.Accent), style.NoShrink(true))
		}
		// Close button on every tab.
		close := ui.ButtonBase().Key(key+":close").Style(style.Width(16), style.Height(16), style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).Label(i18n.T("关闭"))
		close.Style(style.Hover(style.Background(hoverFill(t))))
		close.Children(func() { ui.Icon(iconX).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted)) })
		close.OnClick(func() {
			a.closeTab(e)
		})
	})
	tab.OnClick(func() {
		if e.shown {
			return
		}
		a.openAnywhere(e.sp.ID, e.rel)
	})
	// Right-click offers pin/unpin when the setting allows it.
	if a.prefs.TabsPinnable {
		a.contextMenu(tab, func(m *editor.PopupMenu) {
			if e.pinned {
				menuItem(m, iconPinOff, i18n.T("取消固定标签")).OnClick(func() { a.toggleTabPin(e.sp, e.rel) })
			} else {
				menuItem(m, iconPin, i18n.T("固定标签")).OnClick(func() { a.toggleTabPin(e.sp, e.rel) })
			}
		})
	}
}

// closeTab closes a tab: the shown one shows the document before it, a pinned
// one is closed but kept pinned, and an ordinary one leaves the strip.
func (a *App) closeTab(e tabEntry) {
	if e.pinned {
		a.closeOpen(e.sp, e.rel)
		return
	}
	if e.shown {
		a.closeOpen(e.sp, e.rel)
		return
	}
	// An ordinary document that is open in a split pane closes that pane.
	if a.split != nil {
		for i, p := range a.split.panes {
			if p.doc != nil && p.doc.space == e.sp && p.doc.rel == e.rel {
				a.closePane(i)
				return
			}
		}
	}
	if d := a.openDocs[place{e.sp.ID, e.rel}]; d != nil {
		a.closeOpen(e.sp, e.rel)
	}
}

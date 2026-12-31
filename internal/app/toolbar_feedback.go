package app

import (
	"slices"
	"time"

	"github.com/Ciao1019/ArcMD/internal/prefs"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) removeToolbarItem(id string) {
	items := slices.Clone(a.activeToolbarItems())
	if i := slices.Index(items, id); i >= 0 {
		// A detached window can remove a button while the main window
		// previews an arrangement. Commit only that removal so Cancel
		// discards the preview without undoing the other window's edit.
		if a.toolbarModal.open && a.canEditToolbarItems() {
			saved := slices.Clone(a.prefs.ToolbarItems)
			if j := slices.Index(saved, id); j >= 0 && !a.commitToolbarItems(slices.Delete(saved, j, j+1)) {
				return
			}
		}
		a.setToolbarItems(slices.Delete(items, i, i+1))
	}
}

// Highlight only explicit additions. Moving tools and transient states
// don't announce a new toolbar preference.
func (a *App) highlightToolbarAddition(id string) {
	c := a.mainCtx
	if id == prefs.ToolbarSeparator || c == nil || c.Preferences().ReduceMotion {
		return
	}
	state := &a.toolbarModal
	if state.stopHighlight != nil {
		state.stopHighlight()
	}
	state.highlight = id
	state.stopHighlight = c.After(300*time.Millisecond, func() {
		state.highlight = ""
		state.stopHighlight = nil
		a.modelChanged()
	})
	a.modelChanged()
}

func (a *App) toolbarFeedback(el ui.Element, ids ...string) {
	c := ui.Current()
	el.Style(s.When(func() bool {
		a.watchModel()
		id := a.toolbarModal.highlight
		return id != "" && !c.Preferences().ReduceMotion && slices.Contains(ids, id) && slices.Contains(a.activeToolbarItems(), id)
	}, s.Background(s.Palette.Accent.Alpha(.22)), s.Radius(a.uiRadius(7))))
}

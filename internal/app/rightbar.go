package app

import (
	"fmt"
	"math"
	"os"
	"path"
	"slices"
	"strings"
	"unicode"

	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/search"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// rightbarState is the single unified right sidebar. It aggregates full-text
// search, outline, backlinks, comments, the assistant, version control and the
// changes page as tabs over the same panel.
type rightbarState struct {
	open  bool
	tab   string // "search", "outline", "backlinks", "comments", "ask", "git", "cloud"
	shown float32
	width float32
	// dragging is a live press on the panel's left edge; dragOriginX and
	// dragOriginW are where the pointer was and the width then.
	dragging    bool
	dragOriginX float32
	dragOriginW float32

	query     string
	allSpaces bool
	focus     bool
	// folder, when set, limits the search to that folder's subtree of the
	// active space (a path relative to the space root).
	folder string
	// sort orders results: "name", "name-desc", "mtime" or "matches".
	sort string
	// caseSensitive and wholeWord tune the search, as Obsidian's options do.
	caseSensitive bool
	wholeWord     bool
	// treeCollapsed hides the parsed-query explanation under the search box.
	treeCollapsed bool
	// collapsed holds the space\x00path keys of file groups folded shut.
	collapsed map[string]bool
	// expandedMore holds file groups that show every matching line rather
	// than the first five.
	expandedMore map[string]bool
	// activeKey and activeLine mark the match line clicked last.
	activeKey  string
	activeLine int
	// gen bumps when a group, its matching lines or the query tree is folded
	// or unfolded, so the result view rebuilds.
	gen uint64

	// groups caches the rich per-file results, results a compatible []Hit
	// mirror, and resultsKey what the cache was computed for.
	groups     []rightbarFileResult
	results    []search.Hit
	resultsKey string
}

const (
	rightbarWidth    = prefs.DefaultRightbarWidth
	rightbarMinWidth = prefs.MinRightbarWidth
	rightbarMaxWidth = prefs.MaxRightbarWidth
	// rightbarMinDoc is the least width the document column keeps beside it.
	rightbarMinDoc = float32(320)
	// rightbarNudge is how far Left/Right move the focused resize edge.
	rightbarNudge float32 = 16
)

func rightbarTabValid(tab string) bool {
	switch tab {
	case "search", "outline", "backlinks", "comments", "ask", "git", "cloud":
		return true
	default:
		return false
	}
}

// deactivateRightbarTab clears the state owned by a tab when the sidebar hands
// its slot to another page or closes.
func (a *App) deactivateRightbarTab(tab string) {
	switch tab {
	case "ask":
		a.qa.open = false
	case "comments":
		if a.doc != nil {
			a.doc.commentsOpen = false
			a.doc.commentsPopoverOpen = false
			a.doc.commentsPopoverThreadID = ""
			a.doc.commentsPopoverBlockID = ""
		}
	case "git":
		if a.gitPanel.open {
			a.closeGitPanel()
		}
	case "cloud":
		if a.cloud.open {
			a.closeCloudPanel()
		}
	}
}

func (a *App) closeRightbar() {
	tab := a.rightbar.tab
	a.rightbar.open = false
	a.deactivateRightbarTab(tab)
	a.modelChanged()
}

// toggleRightbarTab opens a unified tab, or closes the sidebar when that tab is
// already showing. Every toolbar sidebar button routes through this so they all
// land on the same aggregated page.
func (a *App) toggleRightbarTab(tab string) {
	if !rightbarTabValid(tab) {
		tab = "search"
	}
	if a.rightbar.open && a.rightbar.tab == tab {
		a.closeRightbar()
		return
	}
	a.openRightbarTab(tab)
}

func (a *App) toggleRightbar() {
	if a.rightbar.open {
		a.closeRightbar()
		return
	}
	tab := a.rightbar.tab
	if !rightbarTabValid(tab) {
		tab = "search"
	}
	a.openRightbarTab(tab)
}

// openRightbarTab opens the single right sidebar on a page. All sidebar
// features live here as tabs now, so opening one closes the old page's state
// without closing or replacing the shared sidebar itself.
func (a *App) openRightbarTab(tab string) {
	if !rightbarTabValid(tab) {
		tab = "search"
	}
	if a.rightbar.open && a.rightbar.tab == tab {
		a.rightbar.focus = tab == "search"
		a.modelChanged()
		return
	}
	prev := a.rightbar.tab
	if !rightbarTabValid(prev) {
		prev = ""
	}
	if prev != "" && prev != tab && a.rightbar.open {
		a.deactivateRightbarTab(prev)
	}
	a.leaveToSidePanel()
	a.rightbar.open = true
	a.rightbar.tab = tab
	switch tab {
	case "ask":
		if a.gitPanel.open {
			a.closeGitPanel()
		}
		if a.cloud.open {
			a.closeCloudPanel()
		}
		if a.doc != nil {
			a.doc.commentsOpen = false
			a.doc.commentsPopoverOpen = false
		}
		a.qa.open = true
		a.qa.focusInput = true
	case "comments":
		if a.gitPanel.open {
			a.closeGitPanel()
		}
		if a.cloud.open {
			a.closeCloudPanel()
		}
		a.qa.open = false
		if d := a.doc; d != nil && d.supportsComments() {
			d.commentsOpen = true
			d.commentsPopoverOpen = false
			d.commentsPopoverThreadID = ""
			d.commentsPopoverBlockID = ""
			if d.commentsFilter == "" {
				d.commentsFilter = "open"
			}
		}
	case "git":
		a.qa.open = false
		if a.doc != nil {
			a.doc.commentsOpen = false
		}
		if a.cloud.open {
			a.closeCloudPanel()
		}
		if a.gitRoot() != "" || a.state.ActiveSpace() != nil {
			a.openGitPanel()
		}
	case "cloud":
		a.qa.open = false
		if a.doc != nil {
			a.doc.commentsOpen = false
		}
		if a.gitPanel.open {
			a.closeGitPanel()
		}
		if a.state.ActiveSpace() != nil && !a.cfg.Phone {
			a.openCloudPanel()
		}
	default:
		a.qa.open = false
		if a.doc != nil {
			a.doc.commentsOpen = false
		}
		if a.gitPanel.open {
			a.closeGitPanel()
		}
		if a.cloud.open {
			a.closeCloudPanel()
		}
	}
	a.rightbar.focus = tab == "search"
	a.modelChanged()
}

// searchInFolder opens the right panel's search limited to a folder's
// subtree of the active space.
func (a *App) searchInFolder(sp *space.Space, rel string) {
	if sp == nil {
		return
	}
	a.rightbar.allSpaces = false
	a.rightbar.folder = rel
	a.rightbar.query = ""
	a.rightbar.resultsKey = ""
	a.openRightbarTab("search")
	a.rightbar.focus = true
	a.modelChanged()
}

func (a *App) rightbarPreferredWidth() float32 {
	if a.rightbar.dragging && a.rightbar.width > 0 {
		return a.rightbar.width
	}
	if a.prefs != nil {
		return a.prefs.EffectiveRightbarWidth()
	}
	return rightbarWidth
}

// setRightbarWidth remembers width, storing nothing when it is the default.
func (a *App) setRightbarWidth(width float32) {
	w := prefs.NormalizeRightbarWidth(width)
	if a.prefs == nil {
		return
	}
	stored := w
	if stored == prefs.DefaultRightbarWidth {
		stored = 0
	}
	if a.prefs.RightbarWidth != stored {
		a.prefs.RightbarWidth = stored
		a.savePrefs()
	}
}

// resetRightbarWidth restores the default width of 438.
func (a *App) resetRightbarWidth() {
	a.setRightbarWidth(rightbarWidth)
	a.modelChanged()
}

func (a *App) rightbarTargetWidth(winW, docked, qa float32) float32 {
	// A window that cannot keep the document's room beside the panel does not
	// show it; everywhere else rightbarWidthFor is the only clamp.
	if max(0, winW-docked-qa)-rightbarMinDoc < rightbarMinWidth {
		return 0
	}
	return a.rightbarWidthFor(winW, docked, qa)
}

// rightbarWidthBounds is the drag range for a window of winW: the panel stops
// before it takes the room rightbarMinDoc keeps for the document. A window too
// small for both keeps the panel at its minimum.
func (a *App) rightbarWidthBounds(winW, docked, qa float32) (minW, maxW float32) {
	minW, maxW = rightbarMinWidth, rightbarMaxWidth
	if winW <= 0 {
		return minW, maxW
	}
	if limit := winW - docked - qa - rightbarMinDoc; limit < maxW {
		maxW = limit
	}
	if maxW < minW {
		maxW = minW
	}
	return minW, maxW
}

// rightbarWidthFor clamps the preferred width to the window's bounds.
func (a *App) rightbarWidthFor(winW, docked, qa float32) float32 {
	minW, maxW := a.rightbarWidthBounds(winW, docked, qa)
	return min(maxW, max(minW, a.rightbarPreferredWidth()))
}

// rightbarResizeHandle is the edge between the document and the right panel.
// Dragging changes the width, a double-click restores 438, and Left/Right nudge
// it while the edge is focused. own is the panel's width, qa the assistant's
// and dock the file sidebar's; the edge sits at the panel's left, counted from
// the window's right edge.
func (a *App) rightbarResizeHandle(dock, qa, own func() float32) {
	c := ui.Current()
	ui.OnCleanup(func() { a.rightbar.dragging = false })
	handle := ui.Box().Key("rightbar-resize").Style(
		style.Position(style.Absolute),
		style.Right(func() float32 { return max(0, own()+qa()-4) }),
		style.Top(max(c.TitleBar().Get().Height, 46)),
		style.Bottom(8),
		style.Width(8),
		style.Cursor(style.CursorResizeEW),
	).Hidden(func() bool { a.watchModel(); return own() < .5 }).Focusable().Role(ui.RoleSplitter).
		Label(i18n.T("调整侧栏宽度")).
		Tooltip(i18n.T("拖动调整宽度；双击恢复默认")).
		TooltipPlacement(ui.Placement{Side: ui.SideLeft, Align: style.Center, Offset: 6}).
		TooltipFollowsPointer(style.Vertical)

	winW := func() float32 { return c.Size().Get().Width }
	current := func() float32 { return a.rightbarWidthFor(winW(), dock(), qa()) }
	clamp := func(w float32) float32 {
		minW, maxW := a.rightbarWidthBounds(winW(), dock(), qa())
		w = float32(math.Round(float64(w)))
		if w < minW {
			return minW
		}
		if w > maxW {
			return maxW
		}
		return w
	}
	apply := func(w float32) {
		a.rightbar.width = w
		a.modelChanged()
	}
	handle.OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 && ev.Kind != ui.PointerCancel {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Clicks == 2 {
				a.rightbar.dragging = false
				a.resetRightbarWidth()
				return
			}
			cur := current()
			a.rightbar.dragging = true
			a.rightbar.dragOriginX = ev.Window.X
			a.rightbar.dragOriginW = cur
			apply(cur)
		case ui.PointerMove:
			if a.rightbar.dragging {
				// The panel ends at the window's right edge, so dragging its left
				// edge left widens it.
				apply(clamp(a.rightbar.dragOriginW - (ev.Window.X - a.rightbar.dragOriginX)))
			}
		case ui.PointerRelease, ui.PointerCancel:
			if !a.rightbar.dragging {
				return
			}
			live := a.rightbar.width
			a.rightbar.dragging = false
			if ev.Kind == ui.PointerCancel || live == a.rightbar.dragOriginW {
				a.modelChanged()
				return
			}
			a.setRightbarWidth(live)
			a.modelChanged()
		}
	})
	nudge := func(delta float32) {
		if a.rightbar.dragging {
			return
		}
		cur := current()
		if w := clamp(cur + delta); w != cur {
			a.setRightbarWidth(w)
			a.modelChanged()
		}
	}
	handle.OnShortcut(0, ui.KeyLeft, func() { nudge(rightbarNudge) })
	handle.OnShortcut(0, ui.KeyRight, func() { nudge(-rightbarNudge) })
	handle.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if !(a.rightbar.dragging || p.Hovered() || p.Pressed() || handle.FocusVisible()) {
			return
		}
		acc := accentFill(a.look)
		lineAlpha, pillAlpha := float32(0.18), float32(0.55)
		if a.rightbar.dragging {
			lineAlpha, pillAlpha = 0.30, 0.85
		}
		cx := r.X + r.W/2
		p.Fill(ui.Rect{X: cx - 0.5, Y: r.Y + 8, W: 1, H: max(0, r.H-16)}, acc.Alpha(lineAlpha), 0.5)
		if pillH := min(float32(36), max(0, r.H-24)); pillH > 0 {
			p.Fill(ui.Rect{X: cx - 1.5, Y: r.Y + (r.H-pillH)/2, W: 3, H: pillH}, acc.Alpha(pillAlpha), 1.5)
		}
	})
}

// rightbarQueryToken is one parsed part of an Obsidian-style query:
// space-separated terms are ANDed, "..." is an exact phrase and -term
// excludes; path:"dir/" limits matches to a directory.
type rightbarQueryToken struct {
	kind   string // "text" or "path"
	field  string
	value  string
	neg    bool
	quoted bool
}

// parseRightbarQuery mirrors Obsidian's simple search syntax: space-separated
// terms, quoted phrases, path:"folder/" and a leading - to exclude.
func parseRightbarQuery(raw string) []rightbarQueryToken {
	r := []rune(raw)
	var out []rightbarQueryToken
	i := 0
	skipSpace := func() {
		for i < len(r) && unicode.IsSpace(r[i]) {
			i++
		}
	}
	for {
		skipSpace()
		if i >= len(r) {
			break
		}
		neg := false
		if r[i] == '-' && i+1 < len(r) && !unicode.IsSpace(r[i+1]) {
			neg = true
			i++
		}
		field := ""
		if i < len(r) && (unicode.IsLetter(r[i]) && r[i] < 128 || r[i] == '_') {
			j := i
			for j < len(r) && r[j] < 128 && (unicode.IsLetter(r[j]) || unicode.IsDigit(r[j]) || r[j] == '_') {
				j++
			}
			if j < len(r) && r[j] == ':' {
				field = strings.ToLower(string(r[i:j]))
				i = j + 1
			}
		}
		quoted := false
		var value string
		if i < len(r) && r[i] == '"' {
			quoted = true
			i++
			start := i
			for i < len(r) && r[i] != '"' {
				i++
			}
			value = string(r[start:i])
			if i < len(r) && r[i] == '"' {
				i++
			}
		} else {
			start := i
			for i < len(r) && !unicode.IsSpace(r[i]) {
				i++
			}
			value = string(r[start:i])
		}
		if value == "" {
			continue
		}
		kind := "text"
		if field == "path" {
			kind = "path"
		}
		out = append(out, rightbarQueryToken{kind: kind, field: field, value: value, neg: neg, quoted: quoted})
	}
	return out
}

// rightbarMatchLine is one matching line inside a file group. Ranges are byte
// offsets into Text for keyword highlighting.
type rightbarMatchLine struct {
	Text   string
	Number int
	Ranges [][2]int
	Term   string
}

// rightbarFileResult is one file group in the search results: the full path
// to show, the highlight ranges in it, and its matching lines.
type rightbarFileResult struct {
	Space      string
	Path       string
	Display    string
	PathRanges [][2]int
	Lines      []rightbarMatchLine
	Count      int
}

func rightbarResultKey(spaceID, rel string) string {
	return spaceID + "\x00" + rel
}

func rightbarMergeRanges(ranges [][2]int) [][2]int {
	if len(ranges) < 2 {
		return ranges
	}
	slices.SortFunc(ranges, func(a, b [2]int) int {
		if a[0] != b[0] {
			return a[0] - b[0]
		}
		return b[1] - a[1]
	})
	out := ranges[:1]
	for _, r := range ranges[1:] {
		last := &out[len(out)-1]
		if r[0] <= last[1] {
			if r[1] > last[1] {
				last[1] = r[1]
			}
			continue
		}
		out = append(out, r)
	}
	return out
}

func rightbarLineRanges(line string, tokens []rightbarQueryToken, opts search.Opts) (ranges [][2]int, term string) {
	for _, t := range tokens {
		if t.kind != "text" || t.neg {
			continue
		}
		rs := search.MatchRanges(line, t.value, opts)
		if len(rs) == 0 {
			continue
		}
		if term == "" {
			term = t.value
		}
		ranges = append(ranges, rs...)
	}
	return rightbarMergeRanges(ranges), term
}

func rightbarMatchPath(rel, token string) bool {
	needle := strings.ToLower(strings.ReplaceAll(token, "\\", "/"))
	return needle != "" && strings.Contains(strings.ToLower(strings.ReplaceAll(rel, "\\", "/")), needle)
}

// rightbarCompute scans the live index by the parsed query and fills the
// rich per-file groups. It returns the cached groups until the query, scope,
// sort, options or index changes.
func (a *App) rightbarCompute() []rightbarFileResult {
	ix := a.liveIndex()
	q := strings.TrimSpace(a.rightbar.query)
	activeID := ""
	if sp := a.state.ActiveSpace(); sp != nil {
		activeID = sp.ID
	}
	key := fmt.Sprintf("%s\x00%t\x00%s\x00%s\x00%s\x00%t\x00%t\x00%d\x00%d",
		q, a.rightbar.allSpaces, activeID, a.rightbar.folder, a.rightbar.sort,
		a.rightbar.caseSensitive, a.rightbar.wholeWord, a.search.indexedSeq, a.search.liveRevision)
	if key == a.rightbar.resultsKey {
		return a.rightbar.groups
	}
	tokens := parseRightbarQuery(q)
	hasPositive := false
	for _, t := range tokens {
		if !t.neg {
			hasPositive = true
			break
		}
	}
	groups := []rightbarFileResult{}
	var hits []search.Hit
	if q != "" && hasPositive {
		opts := search.Opts{CaseSensitive: a.rightbar.caseSensitive, WholeWord: a.rightbar.wholeWord}
		var textTokens []rightbarQueryToken
		var pathTokens []rightbarQueryToken
		var positiveText []rightbarQueryToken
		for _, t := range tokens {
			if t.kind == "path" {
				pathTokens = append(pathTokens, t)
			} else {
				textTokens = append(textTokens, t)
				if !t.neg {
					positiveText = append(positiveText, t)
				}
			}
		}
		ix.Paths(func(spaceID, rel string) bool {
			if !a.rightbar.allSpaces && activeID != "" && spaceID != activeID {
				return true
			}
			if dir := a.rightbar.folder; dir != "" && !inFolder(rel, dir) {
				return true
			}
			pathOK := true
			for _, t := range pathTokens {
				hit := rightbarMatchPath(rel, t.value)
				if t.neg {
					if hit {
						pathOK = false
						break
					}
				} else if !hit {
					pathOK = false
					break
				}
			}
			if !pathOK {
				return true
			}
			text, ok := ix.TextOf(spaceID, rel)
			if !ok {
				return true
			}
			for _, t := range textTokens {
				if !t.neg {
					continue
				}
				if len(search.MatchRanges(text, t.value, opts)) > 0 {
					return true
				}
			}
			var lines []rightbarMatchLine
			if len(positiveText) > 0 {
				seen := make([]bool, len(positiveText))
				for idx, raw := range strings.Split(text, "\n") {
					line := strings.TrimSuffix(raw, "\r")
					if line == "" {
						continue
					}
					ranges, term := rightbarLineRanges(line, positiveText, opts)
					if len(ranges) == 0 {
						continue
					}
					for ti, t := range positiveText {
						if !seen[ti] && len(search.MatchRanges(line, t.value, opts)) > 0 {
							seen[ti] = true
						}
					}
					lines = append(lines, rightbarMatchLine{Text: line, Number: idx + 1, Ranges: ranges, Term: term})
				}
				for _, okTerm := range seen {
					if !okTerm {
						return true
					}
				}
				if len(lines) == 0 {
					return true
				}
			} else {
				// A path-only query previews the first few content lines.
				for idx, raw := range strings.Split(text, "\n") {
					line := strings.TrimSuffix(raw, "\r")
					if strings.TrimSpace(line) == "" {
						continue
					}
					lines = append(lines, rightbarMatchLine{Text: line, Number: idx + 1})
					if len(lines) >= 3 {
						break
					}
				}
				if len(lines) == 0 {
					return true
				}
			}
			display := rel
			if sp := a.state.Get(spaceID); sp != nil && sp.Name != "" {
				display = sp.Name + " / " + rel
			}
			var pathRanges [][2]int
			for _, t := range pathTokens {
				if t.neg {
					continue
				}
				pathRanges = append(pathRanges, search.MatchRanges(display, strings.ReplaceAll(t.value, "\\", "/"), search.Opts{})...)
			}
			groups = append(groups, rightbarFileResult{
				Space:      spaceID,
				Path:       rel,
				Display:    display,
				PathRanges: rightbarMergeRanges(pathRanges),
				Lines:      lines,
				Count:      len(lines),
			})
			return true
		})
		switch a.rightbar.sort {
		case "matches":
			slices.SortStableFunc(groups, func(x, y rightbarFileResult) int {
				if x.Count != y.Count {
					return y.Count - x.Count
				}
				return strings.Compare(strings.ToLower(x.Path), strings.ToLower(y.Path))
			})
		case "mtime":
			slices.SortStableFunc(groups, func(x, y rightbarFileResult) int {
				tx, ty := ix.ModTime(x.Space, x.Path), ix.ModTime(y.Space, y.Path)
				return ty.Compare(tx)
			})
		case "name-desc":
			slices.SortStableFunc(groups, func(x, y rightbarFileResult) int {
				return strings.Compare(strings.ToLower(y.Path), strings.ToLower(x.Path))
			})
		default: // "name"
			slices.SortStableFunc(groups, func(x, y rightbarFileResult) int {
				return strings.Compare(strings.ToLower(x.Path), strings.ToLower(y.Path))
			})
		}
		hits = make([]search.Hit, 0, len(groups))
		for _, g := range groups {
			h := search.Hit{Space: g.Space, Path: g.Path, Count: g.Count}
			if len(g.Lines) > 0 {
				h.Snippet = g.Lines[0].Text
				h.Term = g.Lines[0].Term
			}
			hits = append(hits, h)
		}
	}
	a.rightbar.groups, a.rightbar.results, a.rightbar.resultsKey = groups, hits, key
	return groups
}

// rightbarResults returns the flat []search.Hit mirror of the current query,
// kept for callers and tests that only need file-level hits.
func (a *App) rightbarResults() []search.Hit {
	a.rightbarCompute()
	return a.rightbar.results
}

// inFolder reports whether rel sits inside the folder dir (or is dir itself),
// both relative to the space root.
func inFolder(rel, dir string) bool {
	dir = strings.Trim(dir, "/")
	if dir == "" {
		return true
	}
	return rel == dir || strings.HasPrefix(rel, dir+"/")
}

// rightbarView draws the panel right of the document, sliding open as the
// sidebar does.
func (a *App) rightbarView(targetW, shown func() float32) {
	c := ui.Current()
	t := c.Theme()
	look := rightbarColors(t)
	col := ui.Column().Key("rightbar-dock").Style(style.NoShrink(true), style.Overflow(style.Clip), style.Radius(8), style.Background(look.panel))
	col.Style(style.Width(shown)).Hidden(func() bool { return shown() < .5 }).Children(func() {
		bar := c.TitleBar().Get()
		width := targetW()
		if width <= 0 {
			width = rightbarWidth
		}
		ui.Column().Key("rightbar").Style(style.Width(func() float32 {
			a.watchModel()
			if a.captionWidth() > 0 {
				return shown()
			}
			return max(width, targetW())
		}), style.Grow(1), style.MinHeight(0), style.Padding(0, 6, 8, 6)).Children(func() {
			header := ui.Row().Key("rightbar-head").Style(style.Height(max(bar.Height, 46)), style.PaddingStart(8), style.PaddingEnd(func() float32 {
				a.watchModel()
				// The custom caption buttons are drawn over the window's top-right
				// corner; reserve their width too, or the close button hides under
				// them. The question panel owns that corner when it is shown.
				caption := float32(0)
				if a.qa.shown <= 0.5 {
					caption = a.captionWidth()
				}
				return c.TitleBar().Get().Right + caption
			}), style.Gap(4), style.Align(style.Center)).DragWindow()
			header.Style(style.Overflow(style.Clip))
			header.Children(func() {
				ui.DynamicOn(func() string { a.watchModel(); return a.rightbar.tab }, func(string) {
					a.rightbarTabs(t)
				})
				closeBtn := ui.Box().Role(ui.RoleButton).Key("rightbar-close").Focusable().Label(i18n.T("关闭侧栏")).Tooltip(i18n.T("关闭侧栏"))
				closeBtn.Style(style.Width(26), style.Height(26), style.NoShrink(true), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.Hover(style.Background(look.hover)))
				closeBtn.Children(func() {
					ui.Icon(iconX).Style(style.FontSize(15), style.TextColor(look.muted))
				})
				closeBtn.OnClick(func() { a.toggleRightbar() })
			})
			ui.Box().Style(style.Height(1), style.Margin(0, 4), style.Background(look.line))
			ui.DynamicOn(func() string { a.watchModel(); return a.rightbar.tab }, func(tab string) {
				switch tab {
				case "outline":
					a.rightbarOutline()
				case "backlinks":
					a.rightbarBacklinks()
				case "comments":
					a.rightbarCommentsPage()
				case "ask":
					a.rightbarAskPage()
				case "git":
					a.rightbarSidePage(sideGit, targetW, shown)
				case "cloud":
					a.rightbarSidePage(sideCloud, targetW, shown)
				default:
					a.rightbarSearch()
				}
			})
		})
	})
}

func (a *App) rightbarEmptyPage(msg string) {
	ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Center), style.Justify(style.Center), style.Padding(24)).Children(func() {
		ui.Text(msg).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.TextAlign(style.Center))
	})
}

func (a *App) rightbarCommentsPage() {
	d := a.doc
	if d == nil || !d.supportsComments() {
		a.rightbarEmptyPage(i18n.T("当前文档没有批注"))
		return
	}
	a.commentsPageColumn(d, nil, nil, a.closeRightbar, true)
}

func (a *App) rightbarAskPage() {
	sp := a.state.ActiveSpace()
	if sp == nil {
		a.rightbarEmptyPage(i18n.T("没有打开的空间"))
		return
	}
	a.qaPageColumn(sp.ID, sp.Name, nil, nil, a.closeRightbar, true)
}

func (a *App) rightbarSidePage(kind sideKind, targetW, shown func() float32) {
	if kind == sideGit && a.gitRoot() == "" && a.state.ActiveSpace() == nil {
		a.rightbarEmptyPage(i18n.T("当前没有可用的 Git 仓库"))
		return
	}
	if kind == sideCloud && (a.state.ActiveSpace() == nil || a.cfg.Phone) {
		a.rightbarEmptyPage(i18n.T("当前没有可同步的空间"))
		return
	}
	key := "git"
	if kind == sideCloud {
		key = "cloud"
	}
	w := float32(rightbarWidth)
	if targetW != nil {
		if tw := targetW(); tw > 0 {
			w = tw
		}
	}
	w = max(120, w-14)
	h := max(120, ui.Current().Size().Get().Height-140)
	modelView(a, a.currentShade, func() {
		f := a.newEmbeddedSideFrame(kind, w, h)
		l := &sideLayout{f: f, embedded: true}
		layer := ui.Box().Key("rightbar-side-"+key).Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Overflow(style.Clip))
		l.layer = layer
		layer.Children(func() {
			pal := gitColors(a.paperDark)
			if kind == sideCloud {
				a.cloudView(l, pal)
			} else {
				a.gitView(l, pal)
			}
			l.ask = ui.Box().Key("rightbar-side-ask-" + key).PassThrough(true)
			a.gitQuestionPopup(l)
		})
		layer.Placer(embeddedSidePlacer{l: l})
		l.loop = ui.OnFrame(func(ui.Frame) bool {
			layer.Relayout()
			return l.moving()
		})
	})
}

func (a *App) rightbarTabs(t *ui.Theme) {
	look := rightbarColors(t)
	tabs := []struct{ id, label string }{
		{"search", i18n.T("搜索")},
		{"outline", i18n.T("大纲")},
		{"backlinks", i18n.T("反向链接")},
		{"comments", i18n.T("批注")},
		{"ask", i18n.T("问答")},
		{"git", i18n.T("版本控制")},
		{"cloud", i18n.T("变更")},
	}
	row := ui.Row().Key("rightbar-tabs").Style(
		style.Gap(2), style.Align(style.Center),
		style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(26),
		style.Overflow(style.Clip),
	)
	row.Children(func() {
		for _, tab := range tabs {
			id := tab.id
			active := a.rightbar.tab == id
			b := ui.ButtonBase().Key("rightbar-tab:"+id).Style(style.Height(26), style.Padding(0, 8), style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.Shrink(1), style.MinWidth(0), style.Overflow(style.Clip)).Label(tab.label).Tooltip(tab.label)
			if active {
				b.Style(style.Background(look.active))
			} else {
				b.Style(style.Hover(style.Background(look.hover)))
			}
			b.Children(func() {
				ink := look.muted
				if active {
					ink = look.textStrong
				}
				ui.Text(tab.label).Style(style.FontSize(12.5), style.FontWeight(func() int {
					if active {
						return 600
					}
					return 500
				}()), style.TextColor(ink), style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
			})
			b.OnClick(func() {
				a.openRightbarTab(id)
			})
		}
	})
}

// rightbarHighlighted builds a rich text line with all ranges highlighted by
// the given mark colors; base styles apply to the whole line. A zero markFg
// keeps the surrounding text color, as the file path's mark does.
func rightbarHighlighted(text string, ranges [][2]int, markBg, markFg style.Color, attrs ...style.Attr) ui.Element {
	return ui.RichText(func() {
		pos := 0
		for _, r := range ranges {
			if r[0] < pos || r[0] >= r[1] || r[1] > len(text) {
				continue
			}
			if r[0] > pos {
				ui.Text(text[pos:r[0]])
			}
			markStyle := []style.Attr{style.Background(markBg), style.Radius(2)}
			if markFg != (style.Color{}) {
				markStyle = append(markStyle, style.TextColor(markFg), style.FontWeight(600))
			}
			ui.Text(text[r[0]:r[1]]).Style(markStyle...)
			pos = r[1]
		}
		if pos < len(text) {
			ui.Text(text[pos:])
		}
	}).Style(attrs...)
}

func (a *App) rightbarSearch() {
	t := ui.Current().Theme()
	look := rightbarColors(t)
	ui.Column().Style(style.Gap(0), style.Grow(1), style.MinHeight(0)).Children(func() {
		// Search box: the input sits in a filled rounded field with the case,
		// whole-word, clear and scope buttons embedded on its right, as in
		// Obsidian's search panel.
		ui.Column().Style(style.Gap(5), style.Padding(8, 8, 0, 8), style.NoShrink(true)).Children(func() {
			ui.Row().Key("rightbar-search-row").Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				box := ui.Row().Key("rightbar-search-box").Style(style.Grow(1), style.MinWidth(0), style.Height(38), style.Padding(0, 7, 0, 11), style.Gap(7), style.Align(style.Center), style.Background(look.field), style.BorderWidth(1), style.BorderColor(look.fieldBorder), style.Radius(9))
				box.Children(func() {
					ui.Icon(iconSearch).Style(style.FontSize(15), style.TextColor(look.muted), style.NoShrink(true))
					inp := a.textInput(&a.rightbar.query).Placeholder(i18n.T("搜索当前空间… 试试 path:\"文件夹/\" 关键词"))
					inp.Label(i18n.T("全文搜索")).Style(style.Grow(1), style.MinWidth(0), style.Height(24), style.FontSize(13.5), style.Background(style.Transparent), style.BorderWidth(0), style.Padding(0, 0))
					inp.OnChange(func() {
						// Search as the reader types; the results below rebuild
						// on the query's change.
						a.rightbar.resultsKey = ""
						a.modelChanged()
					})
					ui.DynamicOn(func() string { a.watchModel(); return a.rightbar.query }, func(string) {
						if a.rightbar.focus {
							inp.AutoFocus()
							a.rightbar.focus = false
						}
					})
					toggle := func(key, label string, active bool, content func(ink style.Color), on func()) {
						b := ui.ButtonBase().Key(key).Style(style.Width(24), style.Height(24), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true), style.Hover(style.Background(look.hover))).Label(label).Tooltip(label)
						if active {
							b.Style(style.Background(look.accentSoft))
						}
						b.Children(func() {
							ink := look.muted
							if active {
								ink = look.accent
							}
							content(ink)
						})
						b.OnClick(on)
					}
					toggle("rightbar-case", i18n.T("区分大小写"), a.rightbar.caseSensitive, func(ink style.Color) {
						ui.Icon(iconCaseSensitive).Style(style.FontSize(13.5), style.TextColor(ink))
					}, func() {
						a.rightbar.caseSensitive = !a.rightbar.caseSensitive
						a.rightbar.resultsKey = ""
						a.modelChanged()
					})
					toggle("rightbar-word", i18n.T("全词匹配"), a.rightbar.wholeWord, func(ink style.Color) {
						ui.Text(`""`).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(ink), style.NoWrap(true))
					}, func() {
						a.rightbar.wholeWord = !a.rightbar.wholeWord
						a.rightbar.resultsKey = ""
						a.modelChanged()
					})
					ui.Show(func() bool { a.watchModel(); return a.rightbar.query != "" }, func() {
						toggle("rightbar-clear", i18n.T("清除搜索"), false, func(ink style.Color) {
							ui.Icon(iconX).Style(style.FontSize(15), style.TextColor(ink))
						}, func() {
							a.rightbar.query = ""
							a.rightbar.resultsKey = ""
							a.rightbar.focus = true
							a.modelChanged()
						})
					})
				})
				filterBtn := a.menuButton(func(m *editor.PopupMenu) {
					a.rightbarScopeMenu(m)
				}, ui.PopoverMenuButtonOptions{Placement: ui.Placement{Side: ui.SideBottom, Align: style.End, Offset: 4}})
				filterBtn.Key("rightbar-filter").Label(i18n.T("搜索范围与筛选")).Tooltip(i18n.T("搜索范围与筛选")).Focusable()
				filterBtn.Style(style.Width(34), style.Height(38), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true), style.Hover(style.Background(look.active)))
				filterInk := look.muted
				if a.rightbar.allSpaces || a.rightbar.folder != "" {
					filterBtn.Style(style.Background(look.accentSoft))
					filterInk = look.accent
				}
				filterBtn.Children(func() {
					ui.Icon(iconRightbarFilter).Style(style.FontSize(17), style.TextColor(filterInk))
				})
			})
			ui.DynamicOn(func() string { a.watchModel(); return a.rightbar.folder }, func(folder string) {
				if folder == "" {
					return
				}
				ui.Row().Key("rightbar-folder-scope").Style(style.Gap(6), style.Align(style.Center), style.Padding(4, 8), style.Radius(7), style.Background(look.active)).Children(func() {
					ui.Icon(iconFolder).Style(style.FontSize(13), style.TextColor(look.muted), style.NoShrink(true))
					ui.Text(fmt.Sprintf(i18n.T("正在搜索「%s」"), folder)).Style(style.FontSize(12), style.TextColor(look.text), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
					clear := ui.ButtonBase().Key("rightbar-folder-clear").Style(style.Width(18), style.Height(18), style.Radius(5), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.Hover(style.Background(look.hover))).Label(i18n.T("清除文件夹范围"))
					clear.Children(func() { ui.Icon(iconX).Style(style.FontSize(11), style.TextColor(look.muted)) })
					clear.OnClick(func() {
						a.rightbar.folder = ""
						a.rightbar.resultsKey = ""
						a.modelChanged()
					})
				})
			})
		})
		type searchView struct {
			query    string
			all      bool
			folder   string
			sort     string
			caseSens bool
			whole    bool
			gen      uint64
			seq      uint64
			liveRev  uint64
			spaceID  string
		}
		ui.DynamicOn(func() searchView {
			a.watchModel()
			sid := ""
			if sp := a.state.ActiveSpace(); sp != nil {
				sid = sp.ID
			}
			return searchView{a.rightbar.query, a.rightbar.allSpaces, a.rightbar.folder, a.rightbar.sort, a.rightbar.caseSensitive, a.rightbar.wholeWord, a.rightbar.gen, a.search.indexedSeq, a.search.liveRevision, sid}
		}, func(searchView) {
			t := ui.Current().Theme()
			look := rightbarColors(t)
			q := strings.TrimSpace(a.rightbar.query)
			if q != "" {
				a.rightbarQueryTree(t, q)
			}
			groups := a.rightbarCompute()
			if q == "" {
				a.rightbarEmptyState(t, true)
				return
			}
			total := 0
			for _, g := range groups {
				total += len(g.Lines)
			}
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Padding(8, 8, 7, 8)).Children(func() {
				ui.Text(fmt.Sprintf(i18n.T("%d 项结果"), total)).Style(style.FontSize(12), style.TextColor(look.muted), style.Grow(1), style.MinWidth(0))
				if len(groups) > 0 {
					a.rightbarCollapseAllBtn(groups, t)
				}
				a.rightbarSortMenu(t)
			})
			if len(groups) == 0 {
				a.rightbarEmptyState(t, false)
				return
			}
			ui.ScrollView().Key("rightbar-results").Style(style.Grow(1), style.MinHeight(0), style.Padding(0, 8, 16, 8)).Children(func() {
				ui.Column().Style(style.Gap(13)).Children(func() {
					for _, g := range groups {
						a.renderRightbarGroup(g, t)
					}
				})
			})
		})
		a.rightbarFoot(t)
	})
}

func (a *App) rightbarScopeLabel() string {
	if a.rightbar.allSpaces {
		return i18n.T("所有空间")
	}
	if a.rightbar.folder != "" {
		return fmt.Sprintf(i18n.T("当前文件夹 · %s"), a.rightbar.folder)
	}
	label := i18n.T("当前空间")
	if sp := a.state.ActiveSpace(); sp != nil && sp.Name != "" {
		label = fmt.Sprintf("%s · %s", label, sp.Name)
	}
	return label
}

// rightbarFoot is the fixed 38 DIP bar under the search results: the scope
// menu on the left and the syntax help / matching options menus on the right.
func (a *App) rightbarFoot(t *ui.Theme) {
	look := rightbarColors(t)
	footMenu := func(key string, icon *ui.SVG, label string, build func(*editor.PopupMenu)) ui.Element {
		b := a.menuButton(build, ui.PopoverMenuButtonOptions{Placement: ui.Placement{Side: ui.SideTop, Align: style.End, Offset: 6}})
		b.Key(key).Label(label).Tooltip(label).Focusable()
		b.Style(style.Width(26), style.Height(26), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true), style.Hover(style.Background(look.hover)))
		b.Children(func() {
			ui.Icon(icon).Style(style.FontSize(14), style.TextColor(look.muted))
		})
		return b
	}
	ui.Row().Key("rightbar-foot").Style(style.Height(38), style.Padding(0, 4, 0, 8), style.Gap(6), style.Align(style.Center), style.NoShrink(true), style.BorderWidth(1, 0, 0, 0), style.BorderColor(look.line)).Children(func() {
		scopeBtn := a.menuButton(func(m *editor.PopupMenu) {
			a.rightbarScopeMenu(m)
		}, ui.PopoverMenuButtonOptions{Placement: ui.Placement{Side: ui.SideTop, Align: style.Start, Offset: 6}})
		scopeBtn.Key("rightbar-foot-scope").Label(i18n.T("搜索范围")).Tooltip(i18n.T("切换搜索范围")).Focusable()
		scopeBtn.Style(style.Height(26), style.Padding(0, 7), style.Radius(6), style.Align(style.Center), style.Cursor(style.CursorPointer), style.Hover(style.Background(look.hover)))
		scopeBtn.Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Icon(iconFolder).Style(style.FontSize(13), style.TextColor(look.muted), style.NoShrink(true))
				ui.Text(i18n.T("范围：")+a.rightbarScopeLabel()).Style(style.FontSize(11.5), style.TextColor(look.muted), style.NoWrap(true))
			})
		})
		ui.Spacer()
		footMenu("rightbar-foot-help", iconCircleHelp, i18n.T("搜索语法帮助"), func(m *editor.PopupMenu) {
			m.Item(`path:"文件夹/" · ` + i18n.T("只在指定文件夹里搜")).Disabled(true)
			m.Item(`"精确短语" · ` + i18n.T("精确匹配一整句话")).Disabled(true)
			m.Item(i18n.T("空格 多词 · 需同时出现")).Disabled(true)
			m.Item(`-排除词 · ` + i18n.T("排除包含该词的文件")).Disabled(true)
		})
		footMenu("rightbar-foot-options", iconSettings, i18n.T("匹配选项"), func(m *editor.PopupMenu) {
			menuChoiceItem(m, i18n.T("区分大小写"), a.rightbar.caseSensitive).OnClick(func() {
				a.rightbar.caseSensitive = !a.rightbar.caseSensitive
				a.rightbar.resultsKey = ""
				a.modelChanged()
			})
			menuChoiceItem(m, i18n.T("全词匹配"), a.rightbar.wholeWord).OnClick(func() {
				a.rightbar.wholeWord = !a.rightbar.wholeWord
				a.rightbar.resultsKey = ""
				a.modelChanged()
			})
		})
	})
}

func (a *App) rightbarScopeMenu(m *editor.PopupMenu) {
	active := i18n.T("当前空间")
	if sp := a.state.ActiveSpace(); sp != nil && sp.Name != "" {
		active = fmt.Sprintf("%s · %s", i18n.T("当前空间"), sp.Name)
	}
	menuChoiceItem(m, active, !a.rightbar.allSpaces && a.rightbar.folder == "").OnClick(func() {
		a.rightbar.allSpaces = false
		a.rightbar.folder = ""
		a.rightbar.resultsKey = ""
		a.modelChanged()
	})
	if a.rightbar.folder != "" {
		menuChoiceItem(m, fmt.Sprintf(i18n.T("当前文件夹 · %s"), a.rightbar.folder), !a.rightbar.allSpaces).OnClick(func() {
			a.rightbar.allSpaces = false
			a.rightbar.resultsKey = ""
			a.modelChanged()
		})
	}
	menuChoiceItem(m, i18n.T("所有空间"), a.rightbar.allSpaces && a.rightbar.folder == "").OnClick(func() {
		a.rightbar.allSpaces = true
		a.rightbar.folder = ""
		a.rightbar.resultsKey = ""
		a.modelChanged()
	})
}

// rightbarQueryTree explains what the query means, like Obsidian's
// "匹配所有:" tree under the search box.
func (a *App) rightbarQueryTree(t *ui.Theme, raw string) {
	tokens := parseRightbarQuery(raw)
	if len(tokens) == 0 {
		return
	}
	look := rightbarColors(t)
	ui.Column().Key("rightbar-query-tree").Style(style.Gap(0), style.Padding(10, 8, 2, 8), style.NoShrink(true)).Children(func() {
		root := ui.Row().Key("rightbar-query-root").Style(style.Gap(3), style.Align(style.Center), style.Cursor(style.CursorPointer), style.Padding(1, 0, 1, 0)).Label(i18n.T("查询解释"))
		root.Style(style.Hover(style.Background(look.hover)))
		root.Children(func() {
			ui.Icon(func() *ui.SVG {
				if a.rightbar.treeCollapsed {
					return iconChevronRight
				}
				return iconChevronDown
			}()).Style(style.FontSize(11.5), style.TextColor(look.muted))
			ui.Text(i18n.T("匹配所有:")).Style(style.FontSize(11.5), style.TextColor(look.text))
		})
		root.OnClick(func() {
			a.rightbar.treeCollapsed = !a.rightbar.treeCollapsed
			a.rightbar.gen++
			a.modelChanged()
		})
		if a.rightbar.treeCollapsed {
			return
		}
		muted := look.muted
		body := ui.Column().Key("rightbar-query-body").Style(style.Gap(0), style.PaddingStart(8))
		body.Children(func() {
			for i, tok := range tokens {
				tok := tok
				labelColor := look.text
				if tok.neg {
					labelColor = look.neg
				}
				row := ui.Column().Key(fmt.Sprintf("rightbar-query-token:%d", i)).Style(style.Gap(0), style.Padding(0, 0, 1, 12), style.BorderWidth(0, 0, 0, 1), style.BorderColor(look.lineStrong))
				row.Children(func() {
					if tok.kind == "path" {
						group := i18n.T("匹配文件路径:")
						if tok.neg {
							group = i18n.T("排除文件路径:")
						}
						ui.Text(group).Style(style.FontSize(11.5), style.LineHeight(1.65), style.TextColor(look.text))
						branch := i18n.T("包含文本") + ": "
						shown := tok.value
						if tok.quoted {
							branch = i18n.T("精确匹配文本") + ": "
							shown = `"` + tok.value + `"`
						}
						ui.Column().Key(fmt.Sprintf("rightbar-query-branch:%d", i)).Style(style.PaddingStart(13), style.BorderWidth(0, 0, 0, 1), style.BorderColor(look.line)).Children(func() {
							ui.RichText(func() {
								ui.Text(branch).Style(style.TextColor(muted))
								ui.Text(shown).Style(style.TextColor(labelColor), style.FontWeight(600))
							}).Style(style.FontSize(11.5), style.LineHeight(1.65), style.Wrap(true))
						})
						return
					}
					label := i18n.T("匹配文本")
					if tok.quoted {
						label = i18n.T("精确匹配文本")
					}
					if tok.neg {
						if tok.quoted {
							label = i18n.T("排除精确文本")
						} else {
							label = i18n.T("排除文本")
						}
					}
					ui.RichText(func() {
						ui.Text(label + ": ").Style(style.TextColor(muted))
						ui.Text(`"`+tok.value+`"`).Style(style.TextColor(labelColor), style.FontWeight(600))
					}).Style(style.FontSize(11.5), style.LineHeight(1.65), style.Wrap(true))
				})
			}
		})
	})
}

func (a *App) rightbarEmptyState(t *ui.Theme, emptyQuery bool) {
	look := rightbarColors(t)
	ui.Column().Key("rightbar-empty").Style(style.Grow(1), style.Gap(6), style.Align(style.Center), style.Justify(style.Center), style.Padding(24, 16)).Children(func() {
		ui.Box().Style(style.Width(44), style.Height(44), style.Radius(12), style.Margin(0, 0, 8, 0), style.Align(style.Center), style.Justify(style.Center), style.Background(look.panelDeep), style.BorderWidth(1), style.BorderColor(look.line)).Children(func() {
			ui.Icon(iconSearch).Style(style.FontSize(20), style.TextColor(look.muted))
		})
		if emptyQuery {
			ui.Text(i18n.T("输入关键词开始搜索")).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(look.text))
			ui.Text(i18n.T("支持 path:\"文件夹/\" 指定目录、\"精确短语\"、空格多关键词，以及 -排除词。")).Style(style.FontSize(11.5), style.LineHeight(1.65), style.TextColor(look.muted), style.TextAlign(style.Center), style.Wrap(true), style.MaxWidth(265))
		} else {
			ui.Text(i18n.T("没有找到匹配内容")).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(look.text))
			ui.Text(i18n.T("试试减少关键词、切换搜索范围，或关闭“全词匹配”。")).Style(style.FontSize(11.5), style.LineHeight(1.65), style.TextColor(look.muted), style.TextAlign(style.Center), style.Wrap(true), style.MaxWidth(265))
			btn := ui.ButtonBase().Key("rightbar-reset-query").Style(style.Height(28), style.Margin(8, 0, 0, 0), style.Padding(0, 11), style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.Background(look.panelDeep), style.BorderWidth(1), style.BorderColor(look.lineStrong), style.Hover(style.Background(look.accentSoft), style.BorderColor(look.accent))).Label(i18n.T("回到默认查询"))
			btn.Children(func() {
				ui.Text(i18n.T("回到默认查询")).Style(style.FontSize(11.5), style.TextColor(look.text))
			})
			btn.OnClick(func() {
				a.rightbar.query = ""
				a.rightbar.folder = ""
				a.rightbar.allSpaces = false
				a.rightbar.resultsKey = ""
				a.rightbar.focus = true
				a.modelChanged()
			})
		}
	})
}

func (a *App) rightbarCollapseAllBtn(groups []rightbarFileResult, t *ui.Theme) {
	look := rightbarColors(t)
	allCollapsed := len(groups) > 0
	for _, g := range groups {
		if !a.rightbar.collapsed[rightbarResultKey(g.Space, g.Path)] {
			allCollapsed = false
			break
		}
	}
	label := i18n.T("折叠全部")
	icon := iconChevronsDownUp
	if allCollapsed {
		label = i18n.T("展开全部")
		icon = iconChevronsUpDown
	}
	b := ui.ButtonBase().Key("rightbar-collapse-all").Style(style.Width(23), style.Height(23), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true), style.Hover(style.Background(look.hover))).Label(label).Tooltip(label)
	b.Children(func() {
		ui.Icon(icon).Style(style.FontSize(13), style.TextColor(look.muted))
	})
	b.OnClick(func() {
		if a.rightbar.collapsed == nil {
			a.rightbar.collapsed = map[string]bool{}
		}
		if allCollapsed {
			a.rightbar.collapsed = map[string]bool{}
		} else {
			for _, g := range groups {
				a.rightbar.collapsed[rightbarResultKey(g.Space, g.Path)] = true
			}
		}
		a.rightbar.gen++
		a.modelChanged()
	})
}

// rightbarSortMenu is the sort control beside the result count: file name,
// reverse file name, newest first, or most matching lines first.
func (a *App) rightbarSortMenu(t *ui.Theme) {
	look := rightbarColors(t)
	label := i18n.T("文件名 (A-Z)")
	switch a.rightbar.sort {
	case "name-desc":
		label = i18n.T("文件名 (Z-A)")
	case "mtime":
		label = i18n.T("修改时间 (新到旧)")
	case "matches":
		label = i18n.T("匹配数 (多到少)")
	}
	btn := a.menuButton(func(m *editor.PopupMenu) {
		for _, opt := range []struct{ id, label string }{
			{"name", i18n.T("文件名 (A-Z)")},
			{"name-desc", i18n.T("文件名 (Z-A)")},
			{"mtime", i18n.T("修改时间 (新到旧)")},
			{"matches", i18n.T("匹配数 (多到少)")},
		} {
			id := opt.id
			menuChoiceItem(m, opt.label, a.rightbar.sort == id).OnClick(func() {
				a.rightbar.sort = id
				a.rightbar.resultsKey = ""
				a.modelChanged()
			})
		}
	}, ui.PopoverMenuButtonOptions{Placement: ui.Placement{Side: ui.SideBottom, Align: style.End, Offset: 4}})
	btn.Style(style.Height(26), style.Padding(0, 7), style.Radius(6), style.Gap(4), style.Align(style.Center), style.Cursor(style.CursorPointer), style.Hover(style.Background(look.hover))).Label(i18n.T("排序"))
	btn.Children(func() {
		ui.Text(label).Style(style.FontSize(12), style.TextColor(look.muted), style.NoWrap(true))
		ui.Icon(iconChevronsUpDown).Style(style.FontSize(11), style.TextColor(look.muted), style.NoShrink(true))
	})
}

func (a *App) renderRightbarGroup(g rightbarFileResult, t *ui.Theme) {
	look := rightbarColors(t)
	key := rightbarResultKey(g.Space, g.Path)
	collapsed := a.rightbar.collapsed[key]
	ui.Column().Key("rb-group:" + key).Style(style.Gap(0)).Children(func() {
		head := ui.Row().Key("rb-file:"+key).Style(style.Padding(3, 0, 3, 0), style.Radius(6), style.Gap(5), style.Align(style.Start), style.Cursor(style.CursorPointer))
		head.Children(func() {
			chevron := ui.Box().Key("rb-file-chevron:"+key).Style(style.Width(15), style.Height(18), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
				ui.Icon(func() *ui.SVG {
					if collapsed {
						return iconChevronRight
					}
					return iconChevronDown
				}()).Style(style.FontSize(11), style.TextColor(look.muted), style.NoShrink(true))
			})
			_ = chevron
			rightbarHighlighted(g.Display, g.PathRanges, look.pathMark, style.Color{},
				style.FontSize(13.5), style.FontWeight(500), style.TextColor(look.textStrong),
				style.LineHeight(1.55), style.Wrap(true), style.Grow(1), style.MinWidth(0),
			)
			ui.Text(fmt.Sprintf("%d", len(g.Lines))).Style(style.FontSize(11.5), style.LineHeight(1.8), style.TextColor(look.muted), style.NoShrink(true), style.MinWidth(18), style.TextAlign(style.End))
		})
		head.OnClick(func() {
			if a.rightbar.collapsed == nil {
				a.rightbar.collapsed = map[string]bool{}
			}
			a.rightbar.collapsed[key] = !collapsed
			a.rightbar.gen++
			a.modelChanged()
		})
		if collapsed {
			return
		}
		lines := g.Lines
		expandedMore := a.rightbar.expandedMore[key]
		if !expandedMore && len(lines) > 5 {
			lines = lines[:5]
		}
		remain := len(g.Lines) - len(lines)
		snippetCol := ui.Column().Key("rb-lines:"+key).Style(style.Gap(7), style.Padding(4, 0, 0, 22))
		snippetCol.Children(func() {
			for _, ln := range lines {
				ln := ln
				lineKey := fmt.Sprintf("%s:%d", key, ln.Number)
				active := a.rightbar.activeKey == key && a.rightbar.activeLine == ln.Number
				border := look.cardBorder
				bg := style.Transparent
				if active {
					border = look.cardActiveBorder
					bg = look.cardActiveBg
				}
				card := ui.Column().Key("rb-line:"+lineKey).Style(style.Padding(9, 11, 9, 11), style.Radius(7), style.BorderWidth(1), style.BorderColor(border), style.Background(bg), style.Cursor(style.CursorPointer))
				card.Style(style.Hover(style.Background(look.cardHoverBg), style.BorderColor(look.cardHoverBorder)))
				card.Children(func() {
					ui.Row().Style(style.Align(style.Start)).Children(func() {
						rightbarHighlighted(ln.Text, ln.Ranges, look.markBg, look.markFg,
							style.FontSize(12.5), style.LineHeight(1.68), style.TextColor(look.text),
							style.Wrap(true), style.Grow(1), style.MinWidth(0),
						)
					})
				})
				card.OnClick(func() {
					a.rightbar.activeKey = key
					a.rightbar.activeLine = ln.Number
					a.openAtTextTerm(g.Space, g.Path, "", ln.Term)
					a.modelChanged()
				})
			}
			if remain > 0 {
				label := fmt.Sprintf(i18n.T("还有 %d 处匹配，展开查看"), remain)
				more := ui.ButtonBase().Key("rb-more:"+key).Style(style.Padding(8, 11, 8, 11), style.Radius(7), style.BorderWidth(1), style.BorderStyle(style.Dashed), style.BorderColor(look.lineStrong), style.Align(style.Center), style.Cursor(style.CursorPointer), style.Hover(style.Background(look.accentSoft), style.BorderColor(look.accent))).Label(label)
				more.Children(func() {
					ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
						ui.Icon(iconChevronDown).Style(style.FontSize(11), style.TextColor(look.muted), style.NoShrink(true))
						ui.Text(label).Style(style.FontSize(11.5), style.TextColor(look.muted))
					})
				})
				more.OnClick(func() {
					if a.rightbar.expandedMore == nil {
						a.rightbar.expandedMore = map[string]bool{}
					}
					a.rightbar.expandedMore[key] = true
					a.rightbar.gen++
					a.modelChanged()
				})
			} else if expandedMore && len(g.Lines) > 5 {
				label := i18n.T("收起多余匹配")
				less := ui.ButtonBase().Key("rb-less:"+key).Style(style.Padding(8, 11, 8, 11), style.Radius(7), style.BorderWidth(1), style.BorderStyle(style.Dashed), style.BorderColor(look.lineStrong), style.Align(style.Center), style.Cursor(style.CursorPointer), style.Hover(style.Background(look.accentSoft), style.BorderColor(look.accent))).Label(label)
				less.Children(func() {
					ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
						ui.Icon(iconChevronUp).Style(style.FontSize(11), style.TextColor(look.muted), style.NoShrink(true))
						ui.Text(label).Style(style.FontSize(11.5), style.TextColor(look.muted))
					})
				})
				less.OnClick(func() {
					delete(a.rightbar.expandedMore, key)
					a.rightbar.gen++
					a.modelChanged()
				})
			}
		})
	})
}

// contextLine is one line of a result's surrounding text, with the matched
// byte range inside it highlighted.
type contextLine struct {
	text  string
	match [2]int
}

// resultContext returns the lines around the first match in the document, up
// to three lines of context. It remains the simple context helper used by
// tests and the plain search query path.
func (a *App) resultContext(space, rel, query string) []contextLine {
	text := a.documentTextForSearch(space, rel)
	if text == "" {
		return nil
	}
	low := strings.ToLower(text)
	idx := strings.Index(low, strings.ToLower(strings.TrimSpace(query)))
	if idx < 0 {
		return nil
	}
	// Expand to whole lines.
	start := strings.LastIndexByte(text[:idx], '\n') + 1
	end := len(text)
	if n := strings.IndexByte(text[idx:], '\n'); n >= 0 {
		end = idx + n
	}
	// One line before and after.
	prevStart := 0
	if start > 0 {
		prevStart = strings.LastIndexByte(text[:start-1], '\n') + 1
	}
	nextEnd := end
	if end < len(text) {
		if n := strings.IndexByte(text[end+1:], '\n'); n >= 0 {
			nextEnd = end + 1 + n
		} else {
			nextEnd = len(text)
		}
	}
	seg := text[prevStart:nextEnd]
	var out []contextLine
	pos := prevStart
	for _, ln := range strings.Split(seg, "\n") {
		lineStart := pos
		pos += len(ln) + 1
		m := [2]int{-1, -1}
		if lo := strings.Index(strings.ToLower(ln), strings.ToLower(strings.TrimSpace(query))); lo >= 0 {
			m = [2]int{lo, lo + len(strings.TrimSpace(query))}
		}
		_ = lineStart
		out = append(out, contextLine{text: ln, match: m})
	}
	return out
}

// documentTextForSearch is the document's plain text: the open editor's when
// it is open (unsaved edits included), else the file on disk.
func (a *App) documentTextForSearch(space, rel string) string {
	for _, d := range a.residentDocuments() {
		if d.space != nil && d.space.ID == space && d.rel == rel && d.loadErr == nil {
			return d.plainText()
		}
	}
	sp := a.state.Get(space)
	if sp == nil {
		return ""
	}
	if sp.IsExternal() {
		full := sp.ExternalFiles[rel]
		if full == "" {
			return ""
		}
		if b, err := os.ReadFile(full); err == nil {
			return plainTextOfFile(rel, string(b))
		}
		return ""
	}
	text, err := vault.Read(sp.Root, rel)
	if err != nil {
		return ""
	}
	return plainTextOfFile(rel, text)
}

// plainTextOfFile turns a document's on-disk text into readable plain text: an
// old .arcmd JSON document is decoded to its plain text, while a Markdown file
// is returned as is (its light markup reads fine in a context line).
func plainTextOfFile(rel, text string) string {
	if strings.EqualFold(path.Ext(rel), ".arcmd") || strings.HasPrefix(strings.TrimSpace(text), `{"format":"arcmd"`) {
		if doc, err := model.Decode(text); err == nil {
			return doc.PlainText()
		}
	}
	return text
}

// rightbarBreadcrumb is a result's location as "空间 › 文件夹 › 文件夹", the
// space shown only when searching every space and the folder chain always.
func (a *App) rightbarBreadcrumb(id, rel string) string {
	var parts []string
	if a.rightbar.allSpaces {
		if sp := a.state.Get(id); sp != nil {
			parts = append(parts, sp.Name)
		}
	}
	if dir := path.Dir(rel); dir != "." && dir != "" {
		for _, seg := range strings.Split(dir, "/") {
			if seg != "" {
				parts = append(parts, seg)
			}
		}
	}
	return strings.Join(parts, " › ")
}

func (a *App) rightbarOutline() {
	d := a.doc
	if d == nil || d.ed == nil || d.loadErr != nil {
		ui.Text(i18n.T("没有打开文档")).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.Padding(8, 4))
		return
	}
	type heading struct {
		id    string
		text  string
		level int
	}
	var items []heading
	for _, b := range d.ed.Doc.Blocks {
		if b.Kind == "heading" && strings.TrimSpace(b.VisibleText()) != "" {
			items = append(items, heading{b.ID, b.VisibleText(), b.Level})
		}
	}
	if len(items) == 0 {
		ui.Text(i18n.T("这篇文档没有标题")).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.Padding(8, 4))
		return
	}
	ui.ScrollView().Key("rightbar-outline").Style(style.Grow(1), style.MinHeight(0), style.Padding(4, 4)).Children(func() {
		ui.Column().Style(style.Gap(1)).Children(func() {
			for _, it := range items {
				id := it.id
				row := ui.Row().Key("rightbar-outline:"+id).Style(style.Height(28), style.Padding(0, 8), style.Radius(6), style.Align(style.Center), style.Cursor(style.CursorPointer))
				row.Style(style.Hover(style.Background(hoverFill(ui.Current().Theme()))))
				row.Style(style.PaddingStart(8 + float32(max(0, it.level-1))*12))
				row.Children(func() {
					ui.Text(it.text).Style(style.FontSize(13), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				})
				row.OnClick(func() { d.ed.RevealBlock(id) })
			}
		})
	})
}

func (a *App) rightbarBacklinks() {
	d := a.doc
	if d == nil || d.loadErr != nil {
		ui.Text(i18n.T("没有打开文档")).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.Padding(8, 4))
		return
	}
	hits := a.liveIndex().Backlinks(d.title(), search.Live{Space: d.space.ID, Path: d.rel}, nil)
	if len(hits) == 0 {
		ui.Text(i18n.T("还没有文档链接到这篇")).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.Padding(8, 4))
		return
	}
	ui.ScrollView().Key("rightbar-backlinks").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Column().Style(style.Gap(1), style.Padding(4)).Children(func() {
			for _, h := range hits {
				a.rightbarLinkRow(h)
			}
		})
	})
}

func (a *App) rightbarLinkRow(h search.Hit) {
	id, rel := h.Space, h.Path
	t := ui.Current().Theme()
	row := ui.Column().Key("rightbar-link:"+id+":"+rel).Style(style.Padding(7, 8), style.Radius(7), style.Gap(2), style.Cursor(style.CursorPointer))
	row.Style(style.Hover(style.Background(hoverFill(t))))
	row.Children(func() {
		ui.Text(vault.Title(rel)).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true))
		if crumb := a.rightbarBreadcrumb(id, rel); crumb != "" {
			ui.Text(crumb).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		}
		if s := strings.TrimSpace(h.Snippet); s != "" {
			ui.Text(s).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		}
	})
	row.OnClick(func() { a.openAtTextTerm(id, rel, "", "") })
}

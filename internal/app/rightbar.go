package app

import (
	"fmt"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"

	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/search"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// rightbarState is the right-side panel: full-text search, the open
// document's outline, and its backlinks, each a tab.
type rightbarState struct {
	open  bool
	tab   string // "search", "outline", "backlinks", "comments", "qa"
	shown float32
	width float32

	query     string
	allSpaces bool
	focus     bool
	// folder, when set, limits the search to that folder's subtree of the
	// active space (a path relative to the space root).
	folder string
	// sort orders the results: "name", "mtime" or "matches".
	sort string
	// caseSensitive and wholeWord tune the search, as Obsidian's options do.
	caseSensitive bool
	wholeWord     bool
	// showMeaning toggles the "what this search means" explainer panel.
	showMeaning bool
	// collapsed holds the folder paths whose result group is folded shut.
	collapsed map[string]bool
	// expanded holds the "space\x00path" of results whose context lines show.
	expanded map[string]bool
	// gen bumps when a folder or file is folded or unfolded, so the tree
	// rebuilds.
	gen uint64

	// results caches the last search so a frame does not rescan.
	results    []search.Hit
	resultsKey string
	resultsErr string
}

// rightbarEffectiveTab resolves the visible tab. QA and comments keep their
// existing open flags so every command path lands on the matching tab of the
// shared right sidebar instead of opening a second dock.
func (a *App) rightbarEffectiveTab() string {
	if a.qa.open {
		return "qa"
	}
	if d := a.doc; d != nil && d.commentsOpen && d.supportsComments() {
		return "comments"
	}
	if a.rightbar.tab == "" || a.rightbar.tab == "qa" || a.rightbar.tab == "comments" {
		return "search"
	}
	return a.rightbar.tab
}

func (a *App) rightbarOpen() bool {
	if a.spaceForm.open && a.spaceForm.id == "" {
		return false
	}
	if a.state.ActiveSpace() == nil {
		return false
	}
	if a.qa.open {
		return true
	}
	if d := a.doc; d != nil && d.commentsOpen && d.supportsComments() {
		return true
	}
	return a.rightbar.open
}

const (
	rightbarWidth    = float32(300)
	rightbarMinWidth = float32(240)
	rightbarMaxWidth = float32(520)
	// rightbarMinDoc is the least width the document column keeps beside it.
	rightbarMinDoc = float32(320)
)

func (a *App) toggleRightbar() {
	wasOpen := a.rightbarOpen()
	if a.qa.open {
		a.qa.open = false
	}
	if d := a.doc; d != nil && d.commentsOpen {
		d.commentsOpen = false
	}
	a.rightbar.open = !wasOpen
	if a.rightbar.open {
		if a.rightbar.tab == "" || a.rightbar.tab == "qa" || a.rightbar.tab == "comments" {
			a.rightbar.tab = "search"
		}
		a.rightbar.focus = a.rightbar.tab == "search"
	}
	a.modelChanged()
}

func (a *App) closeRightbar() {
	a.qa.open = false
	if d := a.doc; d != nil {
		d.commentsOpen = false
	}
	a.rightbar.open = false
	a.modelChanged()
}

// openRightbarTab opens the panel on a tab.
func (a *App) openRightbarTab(tab string) {
	if tab != "qa" && a.qa.open {
		a.qa.open = false
	}
	if tab != "comments" {
		if d := a.doc; d != nil && d.commentsOpen {
			d.commentsOpen = false
		}
	}
	if tab == "qa" {
		a.qa.open = true
	}
	if tab == "comments" {
		if d := a.doc; d != nil && d.supportsComments() {
			d.commentsOpen = true
		}
	}
	a.rightbar.open = true
	a.rightbar.tab = tab
	a.rightbar.focus = tab == "search"
	a.modelChanged()
}

// searchInFolder opens the right panel's search limited to a folder's
// subtree of the active space.
func (a *App) searchInFolder(sp *space.Space, rel string) {
	if sp == nil {
		return
	}
	a.rightbar.open = true
	a.rightbar.tab = "search"
	a.rightbar.allSpaces = false
	a.rightbar.folder = rel
	a.rightbar.query = ""
	a.rightbar.resultsKey = ""
	a.rightbar.focus = true
	a.modelChanged()
}

func (a *App) rightbarPreferredWidth() float32 {
	if a.rightbar.width > 0 {
		return a.rightbar.width
	}
	return rightbarWidth
}

func (a *App) rightbarTargetWidth(winW, docked, qa float32) float32 {
	avail := max(0, winW-docked-qa)
	maxW := min(rightbarMaxWidth, avail-rightbarMinDoc)
	if maxW < rightbarMinWidth {
		return 0
	}
	return min(maxW, max(rightbarMinWidth, a.rightbarPreferredWidth()))
}

// rightbarResults searches the index for the query, within the active space
// unless the panel asks for all of them.
func (a *App) rightbarResults() []search.Hit {
	q := strings.TrimSpace(a.rightbar.query)
	if q == "" {
		a.rightbar.resultsErr = ""
		return nil
	}
	key := q
	if !a.rightbar.allSpaces {
		if sp := a.state.ActiveSpace(); sp != nil {
			key += "\x00" + sp.ID
		}
	}
	if a.rightbar.folder != "" {
		key += "\x00dir:" + a.rightbar.folder
	}
	key += "\x00sort:" + a.rightbar.sort
	if a.rightbar.caseSensitive {
		key += "\x00case"
	}
	if a.rightbar.wholeWord {
		key += "\x00word"
	}
	key += fmt.Sprintf("\x00rev:%d:%d", a.search.indexedSeq, a.search.liveRevision)
	if key == a.rightbar.resultsKey {
		return a.rightbar.results
	}
	hits, err := a.liveIndex().Query(q, nil, 1000, search.Opts{
		CaseSensitive: a.rightbar.caseSensitive,
		WholeWord:     a.rightbar.wholeWord,
	})
	if err != nil {
		a.rightbar.results, a.rightbar.resultsKey, a.rightbar.resultsErr = nil, key, err.Error()
		return nil
	}
	a.rightbar.resultsErr = ""
	if !a.rightbar.allSpaces {
		if sp := a.state.ActiveSpace(); sp != nil {
			kept := hits[:0]
			for _, h := range hits {
				if h.Space == sp.ID {
					kept = append(kept, h)
				}
			}
			hits = kept
		}
	}
	if dir := a.rightbar.folder; dir != "" {
		kept := hits[:0]
		for _, h := range hits {
			if inFolder(h.Path, dir) {
				kept = append(kept, h)
			}
		}
		hits = kept
	}
	a.sortRightbarHits(hits)
	a.rightbar.results, a.rightbar.resultsKey = hits, key
	return hits
}

// sortRightbarHits orders results by the panel's chosen key: file name, most
// matches first, or newest first.
func (a *App) sortRightbarHits(hits []search.Hit) {
	switch a.rightbar.sort {
	case "matches":
		slices.SortStableFunc(hits, func(x, y search.Hit) int { return y.Count - x.Count })
	case "mtime":
		ix := a.liveIndex()
		slices.SortStableFunc(hits, func(x, y search.Hit) int {
			tx, ty := ix.ModTime(x.Space, x.Path), ix.ModTime(y.Space, y.Path)
			return ty.Compare(tx)
		})
	default: // "name"
		slices.SortStableFunc(hits, func(x, y search.Hit) int {
			return strings.Compare(strings.ToLower(x.Path), strings.ToLower(y.Path))
		})
	}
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
	col := ui.Column().Key("rightbar-dock").Style(style.NoShrink(true), style.Overflow(style.Clip))
	col.Style(style.Width(shown)).Hidden(func() bool { return shown() < .5 }).Children(func() {
		bar := c.TitleBar().Get()
		ui.Column().Key("rightbar").Style(style.Width(func() float32 {
			a.watchModel()
			if a.captionWidth() > 0 {
				return shown()
			}
			return targetW()
		}), style.Grow(1), style.MinHeight(0), style.Padding(0, 8, 8, 6)).Children(func() {
			header := ui.Row().Key("rightbar-head").Style(style.Height(max(bar.Height, 46)), style.PaddingStart(8), style.PaddingEnd(func() float32 {
				a.watchModel()
				// The custom caption buttons are drawn over the window's top-right
				// corner; the shared right sidebar owns that corner now, so always
				// reserve their width or the close button hides under them.
				return c.TitleBar().Get().Right + a.captionWidth()
			}), style.Gap(4), style.Align(style.Center)).DragWindow()
			header.Style(style.Overflow(style.Clip))
			header.Children(func() {
				ui.DynamicOn(func() string { a.watchModel(); return a.rightbarEffectiveTab() }, func(string) {
					a.rightbarTabs(t)
				})
				ui.Spacer()
				ui.DynamicOn(func() string { a.watchModel(); return a.rightbarEffectiveTab() }, func(tab string) {
					label := i18n.T("关闭侧栏")
					action := a.closeRightbar
					if tab == "qa" {
						label = i18n.T("关闭助手")
						action = a.closeRightbar
					}
					closeBtn := iconButtonWithTheme(t, "rightbar-close", iconX, label, label, false)
					closeBtn.OnClick(action)
				})
			})
			ui.Box().Style(style.Height(1), style.Margin(0, 4), style.Background(style.Palette.Border.Alpha(0.5)))
			type rightbarContentKey struct {
				tab    string
				qaSess *qaSession
				doc    *document
			}
			ui.DynamicOn(func() rightbarContentKey {
				a.watchModel()
				tab := a.rightbarEffectiveTab()
				k := rightbarContentKey{tab: tab}
				switch tab {
				case "qa":
					if sp := a.state.ActiveSpace(); sp != nil {
						k.qaSess = a.qaSession(sp.ID)
					}
				case "comments":
					k.doc = a.doc
				}
				return k
			}, func(k rightbarContentKey) {
				switch k.tab {
				case "outline":
					a.rightbarOutline()
				case "backlinks":
					a.rightbarBacklinks()
				case "comments":
					a.rightbarComments()
				case "qa":
					a.rightbarQA()
				default:
					a.rightbarSearch()
				}
			})
		})
	})
}

func (a *App) rightbarTabs(t *ui.Theme) {
	tabs := []struct{ id, label string }{
		{"search", i18n.T("搜索")},
		{"outline", i18n.T("大纲")},
		{"backlinks", i18n.T("反向链接")},
		{"comments", i18n.T("批注")},
		{"qa", i18n.T("问答")},
	}
	activeTab := a.rightbarEffectiveTab()
	ui.Row().Style(style.Gap(1), style.Align(style.Center)).Children(func() {
		for _, tab := range tabs {
			id := tab.id
			active := activeTab == id
			b := ui.ButtonBase().Key("rightbar-tab:"+id).Style(style.Height(26), style.Padding(0, 5), style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Label(tab.label)
			if active {
				b.Style(style.Background(glass(t)))
			} else {
				b.Style(style.Hover(style.Background(hoverFill(t))))
			}
			b.Children(func() {
				ink := style.Palette.TextMuted
				if active {
					ink = style.Palette.Text
				}
				ui.Text(tab.label).Style(style.FontSize(11.5), style.FontWeight(func() int {
					if active {
						return 600
					}
					return 500
				}()), style.TextColor(ink), style.NoWrap(true))
			})
			b.OnClick(func() {
				if id != "qa" && a.qa.open {
					a.qa.open = false
				}
				if id != "comments" {
					if d := a.doc; d != nil && d.commentsOpen {
						d.commentsOpen = false
					}
				}
				if id == "qa" {
					a.qa.open = true
					a.qa.focusInput = true
				}
				if id == "comments" {
					if d := a.doc; d != nil && d.supportsComments() {
						d.commentsOpen = true
						if d.commentsFilter == "" {
							d.commentsFilter = "open"
						}
					}
				}
				a.rightbar.tab = id
				a.rightbar.focus = id == "search"
				a.modelChanged()
			})
		}
	})
}

func (a *App) rightbarSearch() {
	ui.Column().Style(style.Gap(8), style.Padding(8, 4), style.Grow(1), style.MinHeight(0)).Children(func() {
		inp := a.textInput(&a.rightbar.query).Placeholder(i18n.T("在当前空间搜索…"))
		inp.Label(i18n.T("全文搜索")).Style(style.FontSize(13))
		inp.OnChange(func() {
			// Search as the reader types, not only after the window regains
			// focus: the results below rebuild on the query's change.
			a.rightbar.resultsKey = ""
			a.modelChanged()
		})
		ui.DynamicOn(func() string { a.watchModel(); return a.rightbar.query }, func(string) {
			if a.rightbar.focus {
				inp.AutoFocus()
				a.rightbar.focus = false
			}
		})
		ui.DynamicOn(func() string { a.watchModel(); return a.rightbar.folder }, func(folder string) {
			if folder == "" {
				return
			}
			ui.Row().Key("rightbar-folder-scope").Style(style.Gap(6), style.Align(style.Center), style.Padding(4, 8), style.Radius(7), style.Background(style.Palette.Border.Alpha(0.18))).Children(func() {
				ui.Icon(iconFolder).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				ui.Text(fmt.Sprintf(i18n.T("正在搜索「%s」"), folder)).Style(style.FontSize(12), style.TextColor(style.Palette.Text), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				clear := ui.ButtonBase().Key("rightbar-folder-clear").Style(style.Width(18), style.Height(18), style.Radius(5), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Label(i18n.T("清除文件夹范围"))
				clear.Style(style.Hover(style.Background(hoverFill(ui.Current().Theme()))))
				clear.Children(func() { ui.Icon(iconX).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted)) })
				clear.OnClick(func() {
					a.rightbar.folder = ""
					a.rightbar.resultsKey = ""
					a.modelChanged()
				})
			})
		})
		all := a.rightbar.allSpaces
		ui.Show(func() bool { a.watchModel(); return a.rightbar.folder == "" }, func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(i18n.T("搜索所有空间")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1))
				settingsSwitch(settingsColors(ui.Current().Theme(), a.look), "rightbar-all", i18n.T("搜索所有空间"), ui.NewSignal(all)).OnChange(func() {
					a.rightbar.allSpaces = !all
					a.rightbar.resultsKey = ""
					a.modelChanged()
				})
			})
		})
		// The search options row, as Obsidian's panel: case sensitivity, whole
		// words, and the explainer of what the search means.
		a.rightbarSearchOptions()
		// The result list rebuilds whenever the query, the scope, the sort or
		// the index changes, so typing shows matches at once.
		type searchView struct {
			query   string
			all     bool
			sort    string
			seq     uint64
			liveRev uint64
			spaceID string
			gen     uint64
		}
		ui.DynamicOn(func() searchView {
			a.watchModel()
			sid := ""
			if sp := a.state.ActiveSpace(); sp != nil {
				sid = sp.ID
			}
			return searchView{a.rightbar.query, a.rightbar.allSpaces, a.rightbar.sort, a.search.indexedSeq, a.search.liveRevision, sid, a.rightbar.gen}
		}, func(searchView) {
			hits := a.rightbarResults()
			if strings.TrimSpace(a.rightbar.query) == "" {
				ui.Text(i18n.T("输入关键词，搜索文档内容。")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(4, 8))
				return
			}
			if a.rightbar.resultsErr != "" {
				ui.Text(a.rightbar.resultsErr).Style(style.FontSize(12), style.TextColor(style.Palette.Danger), style.Padding(4, 8))
				return
			}
			if len(hits) == 0 {
				ui.Text(i18n.T("没有匹配的文档")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(4, 8))
				return
			}
			// The count and sort row, underlined like Obsidian's results info.
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Padding(0, 6, 6, 6)).Children(func() {
				ui.Text(fmt.Sprintf(i18n.T("%d 个结果"), len(hits))).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Font("monospace"), style.Grow(1))
				a.rightbarExpandAllBtn(hits)
				a.rightbarSortMenu()
			})
			ui.Box().Style(style.Height(1), style.Margin(0, 6), style.Background(style.Palette.Border.Alpha(0.5)))
			ui.ScrollView().Key("rightbar-results").Style(style.Grow(1), style.MinHeight(0), style.Padding(4, 4)).Children(func() {
				ui.Column().Style(style.Gap(2)).Children(func() {
					root := a.buildResultTree(hits)
					a.renderResultTree(root, 0)
				})
			})
		})
	})
}

// resultNode is one level of the results tree: a folder holding subfolders and
// files, or a file with its hits.
type resultNode struct {
	name     string
	path     string // full folder path (folders) or space\x00rel (files)
	folder   bool
	space    string // files: the space ID
	rel      string // files: the document path
	hits     []search.Hit
	children []*resultNode
}

// buildResultTree groups hits into a folder tree, folders first then files,
// each level sorted by name.
func (a *App) buildResultTree(hits []search.Hit) *resultNode {
	root := &resultNode{folder: true}
	dirs := map[string]*resultNode{"": root}
	var dirNode func(dir, space string) *resultNode
	dirNode = func(dir, space string) *resultNode {
		if n, ok := dirs[dir]; ok {
			return n
		}
		parent := ""
		if i := strings.LastIndex(dir, "/"); i >= 0 {
			parent = dir[:i]
		}
		p := dirNode(parent, space)
		n := &resultNode{name: path.Base(dir), path: dir, folder: true}
		p.children = append(p.children, n)
		dirs[dir] = n
		return n
	}
	for _, h := range hits {
		dir := path.Dir(h.Path)
		if dir == "." {
			dir = ""
		}
		parent := dirNode(dir, h.Space)
		parent.children = append(parent.children, &resultNode{
			name: vault.Title(h.Path), path: h.Space + "\x00" + h.Path,
			space: h.Space, rel: h.Path, hits: []search.Hit{h},
		})
	}
	var sortTree func(n *resultNode)
	sortTree = func(n *resultNode) {
		slices.SortStableFunc(n.children, func(x, y *resultNode) int {
			if x.folder != y.folder {
				if x.folder {
					return -1
				}
				return 1
			}
			return strings.Compare(strings.ToLower(x.name), strings.ToLower(y.name))
		})
		for _, c := range n.children {
			sortTree(c)
		}
	}
	sortTree(root)
	return root
}

// renderResultTree draws a folder node's children, recursing into open folders.
func (a *App) renderResultTree(n *resultNode, depth int) {
	for _, c := range n.children {
		if c.folder {
			a.renderFolderRow(c, depth)
			if !a.rightbar.collapsed[c.path] {
				a.renderResultTree(c, depth+1)
			}
		} else {
			a.renderFileRow(c, depth)
		}
	}
}

func (a *App) renderFolderRow(n *resultNode, depth int) {
	t := ui.Current().Theme()
	folded := a.rightbar.collapsed[n.path]
	row := ui.Row().Key("rb-folder:"+n.path).Style(style.Height(26), style.Padding(0, 8), style.Radius(6), style.Gap(5), style.Align(style.Center), style.Cursor(style.CursorPointer))
	row.Style(style.PaddingStart(8 + float32(depth)*12))
	row.Style(style.Hover(style.Background(hoverFill(t))))
	row.Children(func() {
		ui.Icon(func() *ui.SVG {
			if folded {
				return iconChevronRight
			}
			return iconChevronDown
		}()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		ui.Icon(iconFolder).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		ui.Text(n.name).Style(style.FontSize(12.5), style.FontWeight(500), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
	})
	row.OnClick(func() {
		if a.rightbar.collapsed == nil {
			a.rightbar.collapsed = map[string]bool{}
		}
		a.rightbar.collapsed[n.path] = !folded
		a.rightbar.gen++
		a.modelChanged()
	})
}

func (a *App) renderFileRow(n *resultNode, depth int) {
	h := n.hits[0]
	expanded := a.rightbar.expanded[n.path]
	t := ui.Current().Theme()

	// The file title, then (when expanded) its matching lines, wrapped in one
	// rounded card with a hairline border, as Obsidian's search groups them.
	card := ui.Column().Key("rb-file:"+n.path).Style(style.Gap(0), style.Margin(2, 0), style.Radius(6), style.Overflow(style.Clip))
	card.Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.6)))
	card.Style(style.PaddingStart(float32(depth) * 6))

	card.Children(func() {
		head := ui.Row().Style(style.Height(28), style.Padding(0, 8), style.Gap(6), style.Align(style.Center), style.Cursor(style.CursorPointer))
		head.Style(style.Hover(style.Background(hoverFill(t))))
		head.Children(func() {
			ui.Icon(func() *ui.SVG {
				if expanded {
					return iconChevronDown
				}
				return iconChevronRight
			}()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			nameColor := style.Palette.Text
			if expanded {
				nameColor = t.Accent
			}
			ui.Text(n.name).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true), style.Grow(1), style.MinWidth(0), style.TextColor(nameColor))
			if h.Count > 1 {
				ui.Text(fmt.Sprintf(i18n.T("%d 处"), h.Count)).Style(style.FontSize(10.5), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			}
		})
		head.OnClick(func() {
			if a.rightbar.expanded == nil {
				a.rightbar.expanded = map[string]bool{}
			}
			a.rightbar.expanded[n.path] = !expanded
			a.rightbar.gen++
			a.modelChanged()
		})
	})
	if expanded {
		lines := a.resultContextForHit(n.space, n.rel, h)
		card.Children(func() {
			box := ui.Column().Style(style.Gap(0), style.Overflow(style.Clip), style.Radius(5), style.Margin(0, 4), style.Background(style.Palette.Border.Alpha(0.10)))
			box.Children(func() {
				for i, line := range lines {
					a.renderContextLine(n.space, n.rel, line, i == len(lines)-1)
				}
			})
		})
	}
	card.OnClick(func() { a.openAtTextTerm(n.space, n.rel, a.rightbar.query, h.Term) })
}

// contextLine is one line of a result's surrounding text, with the matched
// byte range inside it highlighted.
type contextLine struct {
	text  string
	match [2]int
	line  int
}

// resultContextForHit lists the matched lines of a hit with their 1-based
// line numbers and highlighted columns.
func (a *App) resultContextForHit(space, rel string, h search.Hit) []contextLine {
	text := a.documentTextForSearch(space, rel)
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	lineStarts := make([]int, len(lines))
	pos := 0
	for i, ln := range lines {
		lineStarts[i] = pos
		pos += len(ln) + 1
	}
	var out []contextLine
	seen := map[int]bool{}
	for _, m := range h.Matches {
		if len(out) >= 6 {
			break
		}
		idx := m.Line - 1
		if idx < 0 || idx >= len(lines) || seen[idx] {
			continue
		}
		seen[idx] = true
		ln := lines[idx]
		match := [2]int{-1, -1}
		if m.End > m.Start && m.Start >= lineStarts[idx] && m.End <= lineStarts[idx]+len(ln) {
			match = [2]int{m.Start - lineStarts[idx], m.End - lineStarts[idx]}
		}
		if match[0] < 0 && h.Term != "" {
			if lo := strings.Index(strings.ToLower(ln), strings.ToLower(h.Term)); lo >= 0 {
				match = [2]int{lo, lo + len(h.Term)}
			}
		}
		out = append(out, contextLine{text: ln, match: match, line: idx + 1})
	}
	if len(out) == 0 && h.Term != "" {
		low := strings.ToLower(text)
		if idx := strings.Index(low, strings.ToLower(h.Term)); idx >= 0 {
			lnIdx := strings.Count(text[:idx], "\n")
			ln := lines[lnIdx]
			col := idx - lineStarts[lnIdx]
			match := [2]int{col, col + len(h.Term)}
			if match[1] > len(ln) {
				match[1] = len(ln)
			}
			out = append(out, contextLine{text: ln, match: match, line: lnIdx + 1})
		}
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

// resultContext returns the lines around the first match in the document, up
// to three lines of context.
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

// renderContextLine draws one context line inside a file's card: the matched
// range carries a highlight background only (no bold), and lines wrap rather
// than truncate, so a wrapped paragraph reads in full.
func (a *App) renderContextLine(space, rel string, line contextLine, last bool) {
	t := ui.Current().Theme()
	row := ui.Column().Style(style.Padding(6, 10), style.Cursor(style.CursorPointer))
	if !last {
		row.Style(style.BorderWidth(0), style.BorderColor(style.Palette.Border.Alpha(0.4)))
	}
	row.Style(style.Hover(style.Background(hoverFill(t))))
	row.Children(func() {
		ink := style.Palette.TextMuted
		if line.match[0] >= 0 {
			ink = style.Palette.Text
		}
		if line.line > 0 {
			ui.Text(strconv.Itoa(line.line)).Style(style.FontSize(10.5), style.Font("monospace"), style.TextColor(style.Palette.TextMuted.Alpha(0.75)), style.Width(24), style.NoShrink(true), style.TextAlign(style.End))
		}
		if line.match[0] >= 0 && line.match[1] <= len(line.text) {
			ui.RichText(func() {
				ui.Text(line.text[:line.match[0]])
				ui.Text(line.text[line.match[0]:line.match[1]]).Style(style.Background(searchMark(t)), style.Radius(2))
				ui.Text(line.text[line.match[1]:])
			}).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(ink), style.Wrap(true))
		} else {
			ui.Text(line.text).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(ink), style.Wrap(true))
		}
	})
	row.OnClick(func() { a.openAtTextTerm(space, rel, a.rightbar.query, "") })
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

// rightbarLinkRow is a backlink row: the linking document's name and the line
// that holds the link.
// rightbarSearchOptions is the row of search toggles under the query box:
// case sensitivity, whole words, and the explainer of what the search means,
// as Obsidian's search panel offers.
func (a *App) rightbarSearchOptions() {
	t := ui.Current().Theme()
	toggle := func(key string, icon *ui.SVG, label, tip string, on *bool) {
		active := *on
		b := ui.ButtonBase().Key(key).Style(style.Height(24), style.Width(24), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).Label(label).Tooltip(tip)
		b.Style(style.Hover(style.Background(hoverFill(t))))
		if active {
			b.Style(style.Background(t.Accent.Alpha(0.16)))
		}
		b.Children(func() {
			ink := style.Palette.TextMuted
			if active {
				ink = t.Accent
			}
			ui.Icon(icon).Style(style.FontSize(14), style.TextColor(ink))
		})
		b.OnClick(func() {
			*on = !active
			a.rightbar.resultsKey = ""
			a.modelChanged()
		})
	}
	ui.Row().Style(style.Gap(2), style.Align(style.Center)).Children(func() {
		toggle("rightbar-case", iconCaseSensitive, i18n.T("区分大小写"), i18n.T("区分大小写"), &a.rightbar.caseSensitive)
		toggle("rightbar-word", iconWholeWord, i18n.T("全词匹配"), i18n.T("全词匹配"), &a.rightbar.wholeWord)
		ui.Box().Style(style.Grow(1))
		meaning := a.rightbar.showMeaning
		mb := ui.ButtonBase().Key("rightbar-meaning").Style(style.Height(24), style.Padding(0, 8), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).Label(i18n.T("说明搜索含义")).Tooltip(i18n.T("说明搜索含义"))
		mb.Style(style.Hover(style.Background(hoverFill(t))))
		if meaning {
			mb.Style(style.Background(t.Accent.Alpha(0.16)))
		}
		mb.Children(func() {
			ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
				ink := style.Palette.TextMuted
				if meaning {
					ink = t.Accent
				}
				ui.Icon(iconInfo).Style(style.FontSize(13), style.TextColor(ink))
				ui.Text(i18n.T("说明")).Style(style.FontSize(11.5), style.TextColor(ink), style.NoWrap(true))
			})
		})
		mb.OnClick(func() {
			a.rightbar.showMeaning = !meaning
			a.modelChanged()
		})
	})
	if a.rightbar.showMeaning {
		a.rightbarMeaningPanel()
	}
}

// rightbarMeaningPanel explains what the current search means: its scope, the
// matching rules, and how results are grouped.
func (a *App) rightbarMeaningPanel() {
	t := ui.Current().Theme()
	scope := i18n.T("当前空间")
	if a.rightbar.allSpaces {
		scope = i18n.T("所有空间")
	}
	if a.rightbar.folder != "" {
		scope = fmt.Sprintf(i18n.T("「%s」文件夹"), a.rightbar.folder)
	}
	match := i18n.T("不区分大小写")
	if a.rightbar.caseSensitive {
		match = i18n.T("区分大小写")
	}
	if a.rightbar.wholeWord {
		match += i18n.T("，全词匹配")
	}
	sort := i18n.T("文件名")
	switch a.rightbar.sort {
	case "matches":
		sort = i18n.T("匹配数")
	case "mtime":
		sort = i18n.T("修改时间")
	}
	lines := []string{
		fmt.Sprintf(i18n.T("搜索范围：%s"), scope),
		fmt.Sprintf(i18n.T("匹配方式：%s"), match),
		i18n.T("多个关键词用空格分隔，需同时出现（AND）。"),
		fmt.Sprintf(i18n.T("结果按「%s」排序，按文件夹分组。"), sort),
	}
	ui.Column().Key("rightbar-meaning-panel").Style(style.Gap(3), style.Padding(8, 10), style.Radius(7), style.Background(style.Palette.Border.Alpha(0.10))).Children(func() {
		for _, ln := range lines {
			ui.Row().Style(style.Gap(6), style.Align(style.Start)).Children(func() {
				ui.Box().Style(style.Width(4), style.Height(4), style.Margin(7, 0, 0, 0), style.Radius(2), style.Background(t.Accent.Alpha(0.6)), style.NoShrink(true))
				ui.Text(ln).Style(style.FontSize(11.5), style.LineHeight(1.4), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
			})
		}
	})
}

// rightbarExpandAllBtn folds or unfolds every result at once: files show or
// hide their matching lines, as Obsidian's "collapse all" / "expand all".
func (a *App) rightbarExpandAllBtn(hits []search.Hit) {
	t := ui.Current().Theme()
	anyExpanded := false
	for _, h := range hits {
		if a.rightbar.expanded[h.Space+"\x00"+h.Path] {
			anyExpanded = true
			break
		}
	}
	label := i18n.T("展开所有")
	if anyExpanded {
		label = i18n.T("折叠所有")
	}
	b := ui.ButtonBase().Key("rightbar-expand-all").Style(style.Height(22), style.Padding(0, 7), style.Radius(6), style.Align(style.Center), style.Cursor(style.CursorPointer), style.Hover(style.Background(hoverFill(t)))).Label(label).Tooltip(label)
	b.Children(func() {
		ui.Row().Style(style.Gap(3), style.Align(style.Center)).Children(func() {
			icon := iconChevronsUpDown
			if anyExpanded {
				icon = iconChevronsUpDown
			}
			ui.Icon(icon).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			ui.Text(label).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
		})
	})
	b.OnClick(func() {
		if a.rightbar.expanded == nil {
			a.rightbar.expanded = map[string]bool{}
		}
		if anyExpanded {
			a.rightbar.expanded = map[string]bool{}
		} else {
			for _, h := range hits {
				a.rightbar.expanded[h.Space+"\x00"+h.Path] = true
			}
		}
		a.rightbar.gen++
		a.modelChanged()
	})
}

// rightbarSortMenu is the sort control beside the result count: file name,
// most matches, or newest first.
func (a *App) rightbarSortMenu() {
	label := i18n.T("文件名")
	switch a.rightbar.sort {
	case "matches":
		label = i18n.T("匹配数")
	case "mtime":
		label = i18n.T("修改时间")
	}
	btn := a.menuButton(func(m *editor.PopupMenu) {
		for _, opt := range []struct{ id, label string }{
			{"name", i18n.T("文件名 (A-Z)")},
			{"matches", i18n.T("匹配数 (多到少)")},
			{"mtime", i18n.T("修改时间 (新到旧)")},
		} {
			id := opt.id
			menuChoiceItem(m, opt.label, a.rightbar.sort == id).OnClick(func() {
				a.rightbar.sort = id
				a.rightbar.resultsKey = ""
				a.modelChanged()
			})
		}
	})
	btn.Style(style.Height(22), style.Padding(0, 7), style.Radius(6), style.Align(style.Center), style.Cursor(style.CursorPointer), style.Hover(style.Background(hoverFill(ui.Current().Theme())))).Label(i18n.T("排序"))
	btn.Children(func() {
		ui.Row().Style(style.Gap(3), style.Align(style.Center)).Children(func() {
			ui.Icon(iconArrowUpDown).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			ui.Text(label).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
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

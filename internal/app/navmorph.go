package app

import (
	"math"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type navMorphPhase uint8

const (
	navMorphIdle navMorphPhase = iota
	navMorphToSidebar
	navMorphToTopbar
)

// The 60 Hz reference moves the dock and each tab over 30 frames. The
// first tab leaves 16 frames into the slide, the others 8 frames apart.
// Keep the same overall cascade for longer strips.
const (
	navFlightDur   = 500 * time.Millisecond
	navFirstLaunch = 16 * time.Second / 60
	navStagger     = 8 * time.Second / 60
)

// Fitted to the horizontal travel of both the divider and the last tab.
// They cover only 5% in the first 100 ms, then ease into a long stop.
var navEase = ui.CubicBezier(0.62, 0, 0.055, 1)

func navProgress(d time.Duration) float32 {
	return navEase(min(1, max(0, float32(d)/float32(navFlightDur))))
}

func navSlotRelease(elapsed time.Duration) float32 {
	return smooth(seg(float32(elapsed)/float32(time.Millisecond), 155, 585))
}

func (m *navMorphState) releasedSlots(t time.Duration) float32 {
	if m.keepSlots {
		return 0
	}
	var released float32
	for _, it := range m.items {
		released += navSlotRelease(t - it.at)
	}
	return released
}

// Only mounted controls can be endpoints. Saved rectangles outlive their
// scroll position, window size and sometimes even their space.
type navAnchors struct {
	viewport ui.Element
	items    map[place]ui.Element
}

func (v *navAnchors) register(key place, el ui.Element) {
	if v.items == nil {
		v.items = make(map[place]ui.Element)
	}
	v.items[key] = el
	ui.OnCleanup(func() {
		if v.items[key] == el {
			delete(v.items, key)
		}
	})
}

func (v *navAnchors) visible(key place) (ui.Rect, bool) {
	r, clip := v.items[key].Bounds(), v.viewport.Bounds()
	return r, r.W > 0 && r.H > 0 && r.X+r.W > clip.X && r.X < clip.X+clip.W &&
		r.Y+r.H > clip.Y && r.Y < clip.Y+clip.H
}

type navMorphItem struct {
	node     *vault.Node
	index    int // includes scrolled-out tabs before this one
	at       time.Duration
	tabEmoji string
}

type navTabSlot struct {
	ui.Rect
	clip       ui.Rect
	visibility float32
}

// Reconstruct the slot at its launch time, in either direction. Measuring
// the shrinking gap instead would drag a flying tab along with its neighbors
// or abruptly change its visibility as it crosses the edge of a narrow strip.
func (a *App) navTabAtLaunch(it *navMorphItem) navTabSlot {
	m := &a.navMorph
	r := a.topTabs.items[place{m.spaceID, it.node.Path}].Bounds()
	clip := a.topTabs.viewport.Bounds()
	if r.H <= 0 || clip.H <= 0 || a.dockWidth == nil {
		return navTabSlot{}
	}
	bar := a.mainCtx.TitleBar().Get()
	delta := a.topTabStart(navProgress(it.at)*a.sidebarPaneWidth(), bar, it.at) - a.topTabStart(a.dockWidth.Peek(), bar, m.head.Peek())
	clip.X += delta
	clip.W -= delta
	released := m.releasedSlots(it.at)
	r.W = topTabWidth(clip.W, float32(m.tabCount)-released)
	r.X = clip.X + (float32(it.index)-released)*(r.W+topTabGap) - a.topTabScroll.X()
	width := min(clip.X+clip.W, r.X+r.W) - max(clip.X, r.X)
	// A tab beyond either end emerges from that edge, regardless of how
	// far the strip was scrolled. Don't fly in from across the window.
	if width <= 10 {
		r.X = max(clip.X, min(r.X, clip.X+clip.W-r.W))
	}
	return navTabSlot{r, clip, smooth(seg(width, 10, r.W/2))}
}

type navMorphState struct {
	phase      navMorphPhase
	spaceID    string
	tabCount   int
	keepSlots  bool
	pending    []*vault.Node
	itemsReady *ui.Signal[bool]
	items      []navMorphItem
	itemIndex  map[string]int
	favorites  []space.Favorite
	duration   time.Duration
	// Zero is the resting strip, duration the resting tree. Both endpoints
	// and the flight layer observe the same frame, without a model refresh.
	head     *ui.Signal[time.Duration]
	lastPose navMorphPose
}

type navMorphPose struct {
	frame uint64
	slots []navMorphFlightPose
	// A partially scrolled strip can show a slice of one extra tile.
	favorites [topFavoriteMax + 1]navMorphFlightPose
}

type navMorphFlightPose struct {
	ui.Rect
	visible             bool
	progress, opacity   float32
	clipLeft, clipRight float32
	clipTop, clipBottom float32
}

func (m *navMorphState) active() bool      { return m.phase != navMorphIdle }
func (m *navMorphState) reset()            { *m = navMorphState{} }
func (m *navMorphState) showsTopBar() bool { return m.active() }

// Observe the last tick as well as the model revision. The strip must
// unmount or accept input on the very frame the last tile lands.
func (a *App) watchNavMorph() bool {
	a.watchModel()
	if head := a.navMorph.head; head != nil {
		head.Get()
	}
	return a.navMorph.active()
}

func (m *navMorphState) toolbarMix() float32 {
	if !m.active() {
		return 0
	}
	// Once the final tab clears the strip, exchange the two sets of tools.
	sinceLast := m.head.Get() - (m.duration - navFlightDur)
	return seg(float32(sinceLast)/float32(time.Millisecond), 105, 405)
}

func (m *navMorphState) tabHidden(spaceID, rel string) bool {
	if !m.active() || m.spaceID != spaceID {
		return false
	}
	// Offscreen tabs only need to check once when the plan is ready.
	if !m.itemsReady.Get() {
		return false
	}
	i, ok := m.itemIndex[rel]
	return ok && m.head.Get() > m.items[i].at
}

func (m *navMorphState) rowOpacity(spaceID, rel string, depth int) float32 {
	if !m.active() || m.spaceID != spaceID {
		return 1
	}
	// A nested pin is a top-level row in its own right.
	for {
		if i, ok := m.itemIndex[rel]; ok {
			elapsed := m.head.Get() - m.items[i].at
			if depth == 0 {
				return b2f(elapsed >= navFlightDur)
			}
			return smooth(seg(float32(elapsed)/float32(time.Millisecond), 325, 500))
		}
		k := strings.LastIndexByte(rel, '/')
		if k < 0 {
			break
		}
		rel = rel[:k]
	}
	// Rows revealed by scrolling after takeoff have no flight to wait for.
	return smooth(seg(float32(m.head.Get())/float32(time.Millisecond), 300, 500))
}

// cardOpacity matches a colored expanded folder card's fade-in/fade-out with
// its rows during navMorph without subscribing during Painter callbacks.
func (m *navMorphState) cardOpacity(spaceID, rel string) float32 {
	if !m.active() || m.spaceID != spaceID || m.head == nil {
		return 1
	}
	head := m.head.Peek()
	cur := rel
	for {
		if i, ok := m.itemIndex[cur]; ok {
			elapsed := head - m.items[i].at
			return smooth(seg(float32(elapsed)/float32(time.Millisecond), 325, 500))
		}
		k := strings.LastIndexByte(cur, '/')
		if k < 0 {
			break
		}
		cur = cur[:k]
	}
	return smooth(seg(float32(head)/float32(time.Millisecond), 300, 500))
}

func (a *App) topTabNodes(sp *space.Space) []*vault.Node {
	if sp == nil {
		return nil
	}
	nodes, err := a.treeOf(sp)
	if err != nil {
		return nil
	}
	pins := pinnedNodes(sp, nodes)
	out := make([]*vault.Node, 0, len(pins)+len(nodes))
	for _, n := range pins {
		if sp.PinsCollapsed && !a.holdsOpen(sp, n.Path) {
			continue
		}
		out = append(out, n)
	}
	for _, n := range nodes {
		// Favorites live in the favorites strip; locally they also keep
		// their rows in the sidebar tree, but the top tab strip shows them
		// only as favorite tiles.
		if a.hidden(sp, n) || !n.Dir && a.state.IsFavorite(sp.ID, n.Path) {
			continue
		}
		out = append(out, n)
	}
	return out
}

func (a *App) startNavMorph(toTopbar bool) {
	sp := a.state.ActiveSpace()
	m := &a.navMorph
	if sp == nil || a.reduceMotion || a.mainCtx == nil {
		m.reset()
		clear(a.topExpandedFolder)
		return
	}
	phase := navMorphToSidebar
	if toTopbar {
		phase = navMorphToTopbar
	}
	if m.active() && m.spaceID == sp.ID {
		// Reversing changes only the direction. In particular, don't read a
		// new origin from a hidden tab, or restart an already moving dock.
		m.phase = phase
		return
	}
	m.reset()
	delete(a.topExpandedFolder, sp.ID)
	if !toTopbar {
		// Freeze a wheel glide before measuring which slots will fly.
		a.topTabs.viewport.ScrollTo(a.topTabScroll.X(), 0)
		a.topFavorites.viewport.ScrollTo(a.topFavScroll.X(), 0)
	}
	a.startFavoriteFlights(toTopbar)
	nodes := a.topTabNodes(sp)
	if len(nodes) == 0 && len(m.favorites) == 0 {
		return
	}
	m.phase, m.spaceID, m.tabCount = phase, sp.ID, len(nodes)
	m.itemsReady = ui.NewSignal(false)
	if !toTopbar && (a.topTabScroll.Track().MaxX() > 0 || a.topTabs.viewport.Bounds().W <= 0) {
		// The folded dock has no layout yet. Reserve the full cascade,
		// then measure both ends before the first tab leaves.
		m.pending = nodes
		m.duration = navDuration(len(nodes))
		m.keepSlots = true
	} else {
		a.planNavItems(nodes)
		// Closing a scrolled-out gap would pull new tabs into view.
		m.keepSlots = len(m.items) < len(nodes) || a.topTabScroll.X() > 0
	}
	var start time.Duration
	if toTopbar {
		start = m.duration
	}
	m.head = ui.NewSignal(start)
}

func navDuration(count int) time.Duration {
	return navFirstLaunch + time.Duration(min(4, max(0, count-1)))*navStagger + navFlightDur
}

// Use both viewports, in document order. Only rows visible at one end
// need a paint surface or any work on subsequent frames.
func (a *App) planNavItems(nodes []*vault.Node) {
	m := &a.navMorph
	for i, n := range nodes {
		key := place{m.spaceID, n.Path}
		if _, top := a.topTabs.visible(key); !top {
			if _, side := a.sideRows.visible(key); !side {
				continue
			}
		}
		m.items = append(m.items, navMorphItem{node: n, index: i})
	}
	m.duration = navDuration(len(m.items))
	span := m.duration - navFlightDur - navFirstLaunch
	m.itemIndex = make(map[string]int, len(m.items))
	for i := range m.items {
		it := &m.items[i]
		m.itemIndex[it.node.Path] = i
		it.at = navFirstLaunch + time.Duration(i)*span/time.Duration(max(1, len(m.items)-1))
		if !it.node.Dir {
			it.tabEmoji = leadingEmoji(a.iconTitle(m.spaceID, it.node.Path))
		}
	}
	m.lastPose.slots = make([]navMorphFlightPose, len(m.items))
	m.itemsReady.Set(len(m.items) > 0)
}

// stepNavMorph publishes all poses before advancing the signal that hides
// the originals. modelChanged schedules another frame, so using it for this
// hand-off would show two copies on takeoff and none on landing.
func (a *App) stepNavMorph(f ui.Frame) bool {
	m := &a.navMorph
	sp := a.state.ActiveSpace()
	if !m.active() {
		return false
	}
	if a.reduceMotion || a.focus || a.library.open || a.splitViewActive() || !a.topTabsOnFoldEnabled() ||
		sp == nil || a.folded() != (m.phase == navMorphToTopbar) {
		m.reset()
		a.modelChanged()
		return false
	}
	if sp.ID != m.spaceID {
		// The dock and global favorites keep moving. Only the departing
		// space's rows lose their endpoints, even if the new paths match.
		m.spaceID = sp.ID
		m.pending, m.items, m.itemIndex = nil, nil, nil
		m.itemsReady.Set(false)
	}

	t := m.head.Peek()
	if m.phase == navMorphToTopbar {
		t = max(0, t-f.Delta)
	} else {
		t = min(m.duration, t+f.Delta)
	}
	if m.pending != nil && t >= navFirstLaunch/2 && (a.sideRows.viewport.Bounds().H > 0 || t >= navFirstLaunch) {
		a.planNavItems(m.pending)
		m.pending = nil
		t = min(t, m.duration)
	}
	// The plan is fixed once flights begin. Reuse its paint slots until
	// the next toggle, including when the playhead runs backwards.
	pose := navMorphPose{frame: m.lastPose.frame + 1, slots: m.lastPose.slots[:len(m.items)]}
	clear(pose.slots)
	for i, f := range m.favorites {
		d := t - m.favoriteLaunch(i)
		if d <= 0 || d >= navFlightDur {
			continue
		}
		key := place{f.Space, f.Path}
		top, topOK := a.topFavorites.visible(key)
		side, sideOK := a.sideFavorites.visible(key)
		sideOK = sideOK && side.Y < a.mainCtx.Size().Get().Height
		if sideOK {
			side.X = a.sideFavorites.items[key].LayoutBounds().X
		}
		u := navProgress(d)
		slot := navTabSlot{}
		if topOK {
			slot = navTabSlot{top, a.topFavorites.viewport.Bounds(), 1}
		}
		p := navFlight(slot, side, sideOK, u)
		if topOK && sideOK {
			// Clear the fixed window controls first. Lower rows approach
			// horizontally, under the tiles that have already landed.
			travel := u * u
			if side.Y-a.sideFavorites.viewport.Bounds().Y >= favoriteTileH {
				travel *= u
			}
			p.X = lerp(top.X, side.X, travel)
			p.W = lerp(top.W, side.W, travel)
			p.Y = lerp(top.Y, side.Y, 1-(1-u)*(1-u)*(1-u))
		}
		pose.favorites[i] = p
	}
	for i := range m.items {
		it := &m.items[i]
		d := t - it.at
		if d <= 0 || d >= navFlightDur {
			continue
		}
		key := place{m.spaceID, it.node.Path}
		top := a.navTabAtLaunch(it)
		side, sideOK := a.sideRows.visible(key)
		if sideOK {
			// The dock is still translating when the first tab leaves.
			// Aim at the row's final X, preserving vertical scrolling.
			side.X = a.sideRows.items[key].LayoutBounds().X
		}
		u := navProgress(d)
		p := navFlight(top, side, sideOK, u)
		if top.H > 0 && sideOK && m.keepSlots {
			// A packed strip can have several tabs starting at the same
			// edge. Fan them out vertically before they enter the dock.
			elapsed := float32(d) / float32(navFlightDur)
			p.Y = lerp(top.Y, side.Y, smooth(seg(elapsed, 0, .42)))
			p.opacity = lerp(top.visibility, 1, smooth(seg(elapsed, .12, .62)))
		} else if top.H > 0 && sideOK {
			// The editor's sidebar can be taller and narrower than the
			// reference. Approach the last few pixels along the row so
			// the title doesn't run through the line above it.
			dy := side.Y - top.Y
			dx := max(0, top.X-side.X)
			p.Y += max(0, dy-.22*dx) * u * u * (1 - u)
			// With several rows of favorites above the pins there is
			// much further to descend. Finish descending as the icon
			// crosses the sidebar edge, clear of the previous row.
			approach := min(dx, side.W+side.W/3)
			if approach > 0 {
				p.Y = lerp(p.Y, side.Y, smooth(seg(p.X-side.X, approach, 0)))
			}
		}
		if sideOK {
			// Match partially scrolled rows as they meet the header or footer.
			clip := a.sideRows.viewport.Bounds()
			mask := smooth(seg(u, .6, 1))
			p.clipTop = max(0, clip.Y-side.Y) * mask
			p.clipBottom = max(0, side.Y+side.H-clip.Y-clip.H) * mask
		}
		pose.slots[i] = p
	}
	m.lastPose = pose
	m.head.Set(t)
	if t == 0 || t == m.duration {
		m.reset()
		a.modelChanged()
		return false
	}
	return true
}

func navFlight(top navTabSlot, side ui.Rect, sideOK bool, u float32) navMorphFlightPose {
	p := navMorphFlightPose{visible: true, progress: u}
	switch {
	case top.H > 0 && sideOK:
		p.Rect, p.opacity = lerpRect(top.Rect, side, u), lerp(top.visibility, 1, u)
	case top.visibility > 0:
		p.Rect, p.opacity = top.Rect, top.visibility*(1-u)
	case sideOK:
		p.Rect, p.opacity = side, u
	default:
		p.visible = false
	}
	if top.visibility > 0 {
		// Keep clipped titles out of the window controls until they leave
		// the strip. A tab without a visible row fades behind its mask.
		mask := float32(1)
		if sideOK {
			mask -= smooth(seg(u, 0, .4))
		}
		p.clipLeft = max(0, top.clip.X-top.X) * mask
		p.clipRight = max(0, top.X+top.W-top.clip.X-top.clip.W) * mask
	}
	return p
}

func (a *App) navMorphOverlayView() {
	c := ui.Current()
	ui.DynamicOn(func() *ui.Signal[time.Duration] {
		a.watchModel()
		return a.navMorph.head
	}, func(head *ui.Signal[time.Duration]) {
		if head == nil {
			return
		}
		ui.OnFrame(func(f ui.Frame) bool {
			return a.navMorph.head == head && a.stepNavMorph(f)
		})
		ui.Overlay(func() {
			flight := func(key string, current func() navMorphFlightPose, draw func(*ui.Painter, ui.Rect, navMorphFlightPose)) {
				// Move a fixed paint surface. Neither text measurement nor
				// the changing capsule width has to lay out the window.
				slot := func() navMorphFlightPose {
					head.Get()
					return current()
				}
				box := ui.Box().Key(key).Style(
					s.Position(s.Absolute), s.Left(0), s.Top(0),
					s.Width(max(topTabMaxWidth, a.sidebarPaneWidth())), s.Height(max(a.sidebarRowHeight(), favoriteTileH)),
					ui.LivePose(func() s.Transform {
						p := slot()
						// Keep the final glyphs as sharp as the static row on
						// both regular and high-density displays.
						scale := c.Scale().Get() * c.Zoom()
						snap := func(v float32) float32 { return float32(math.Round(float64(v*scale))) / scale }
						return s.Transform{X: snap(p.X), Y: snap(p.Y)}
					}),
					ui.LiveOpacity(func() float32 { return slot().opacity }),
				).IgnoreInput(true).AccessHidden(true)
				ui.Watch(slot, func(_, _ navMorphFlightPose) { box.Repaint() })
				box.Draw(func(p *ui.Painter, r ui.Rect) {
					f := slot()
					if !f.visible {
						return
					}
					r.W, r.H = f.W, f.H
					if f.clipLeft+f.clipRight+f.clipTop+f.clipBottom > 0 {
						clip := ui.Rect{X: r.X + f.clipLeft, Y: r.Y + f.clipTop,
							W: r.W - f.clipLeft - f.clipRight, H: r.H - f.clipTop - f.clipBottom}
						p.Clip(clip, 0, func() { draw(p, r, f) })
					} else {
						draw(p, r, f)
					}
				})
			}
			ui.Show(a.navMorph.itemsReady, func() {
				for i, item := range a.navMorph.items {
					flight("nav-fly-"+item.node.Path, func() navMorphFlightPose {
						if i < len(a.navMorph.lastPose.slots) {
							return a.navMorph.lastPose.slots[i]
						}
						return navMorphFlightPose{}
					}, func(p *ui.Painter, r ui.Rect, f navMorphFlightPose) {
						a.drawNavItem(c, p, r, item, f)
					})
				}
			})
			for i, fav := range a.navMorph.favorites {
				flight("nav-favorite:"+fav.Space+"/"+fav.Path, func() navMorphFlightPose {
					return a.navMorph.lastPose.favorites[i]
				}, func(p *ui.Painter, r ui.Rect, f navMorphFlightPose) {
					a.navPaperBacking(c, p, r, f, lerp(topTabRadius, favoriteCorner, f.progress))
					drawNavFavorite(c, p, r, a.chromeTheme, fav, a.favoriteOpen(fav), false, f.progress)
				})
			}
		})
	})
}

// Keep flying glyphs legible over page headings. Clip the backing to the
// paper so it disappears against the sidebar and the window controls.
func (a *App) navPaperBacking(c *ui.Context, p *ui.Painter, fill ui.Rect, pose navMorphFlightPose, radius float32) {
	if a.doc == nil || a.dockWidth == nil || a.isSpaceDeskActive() {
		return
	}
	left := max(0, a.dockWidth.Peek()-pose.X)
	top := max(0, max(46, c.TitleBar().Get().Height)-pose.Y-(pose.H-fill.H)/2)
	if left < fill.W && top < fill.H {
		p.Clip(ui.Rect{X: fill.X + left, Y: fill.Y + top, W: fill.W - left, H: fill.H - top}, 0, func() {
			p.Fill(fill, scaleAlpha(a.documentTheme(a.paperDark).Background, .9), radius)
		})
	}
}

// drawNavItem interpolates the actual metrics of topDocTab, topFolderTab
// and nodeRowWith, including the tree's density and the selected row inset.
func (a *App) drawNavItem(c *ui.Context, p *ui.Painter, r ui.Rect, item navMorphItem, pose navMorphFlightPose) {
	sp := a.state.ActiveSpace()
	if sp == nil {
		return
	}
	t := a.columnTheme(c, sp)
	n := item.node
	u := pose.progress
	active := !a.updates.whatsNewOpen && a.doc != nil && a.doc.space == sp && a.doc.rel == n.Path
	holds := n.Dir && a.holdsOpen(sp, n.Path)
	dim := !n.Dir && (inPins(sp, n.Path) && !a.isOpen(sp, n.Path) || sp.IsExternal() && n.Missing)
	dirty := active && a.doc.hasUnsavedChanges()
	mid := r.Y + r.H/2
	inset := a.sidebarRowInsetY() * u
	fill := ui.Rect{X: r.X, Y: r.Y + inset, W: r.W, H: r.H - 2*inset}
	radius := lerp(topTabRadius, a.sidebarRowRadius(), u)
	a.navPaperBacking(c, p, fill, pose, radius)
	var folderColor string
	if n.Dir {
		folderColor = sp.FolderStyleOf(n.Path).Color
	}
	if folderColor != "" {
		cardFill, cardBorder, _ := folderCardColors(a.columnLook(sp), folderColor)
		if !holds {
			cardFill = cardFill.Alpha(0.75)
			cardBorder = cardBorder.Alpha(0.85)
		}
		fade := 1 - u
		if fade > 0.001 {
			p.Fill(fill, cardFill.Alpha(fade), radius)
			p.Border(fill, cardBorder.Alpha(fade), 1, radius)
		}
	} else if active || holds {
		bg := mixColor(topTabActiveFill(t), glass(t), u)
		if holds {
			bg = scaleAlpha(glass(t), 1-u)
		} else if !t.Dark {
			p.Shadow(fill, radius, 0, 1, 3, 0, black.Alpha(0.06))
		}
		p.Fill(fill, bg, radius)
		p.Border(fill, scaleAlpha(topTabActiveRim(t), 1-u), 1, radius)
	}

	x := r.X + 10 + b2f(active || holds)*(1-u)
	right := r.X + r.W - lerp(10, 8, u)
	ink := t.Text
	weight := s.Weight(400)
	title := docName(n.Title())
	if n.Dir {
		fs := sp.FolderStyleOf(n.Path)
		open := sp.IsExpanded(n.Path)
		switch {
		case fs.Symbol != "" && lucideIcons[fs.Symbol] != nil:
			_, _, iconInk := folderCardColors(a.columnLook(sp), fs.Color)
			p.Icon(lucideIcons[fs.Symbol], ui.Rect{X: x, Y: mid - 7.5, W: 15, H: 15}, iconInk)
		case fs.Icon != "":
			l := c.ShapeText(fs.Icon, s.FontSize(14.5), 0)
			p.Text(l, x+(folderSide-l.Width)/2, mid-l.Height/2, ink)
		default:
			outline, front, back := folderColors(a.columnLook(sp), fs.Color)
			paintFolder(p, x, mid-folderSide/2, float64(b2f(open)*u), outline, front, back, holds && (!open || u < 0.5))
		}
		x += folderSide + lerp(6, 10, u)
		weight = 500
		p.Icon(iconChevronRight, ui.Rect{X: right - 11, Y: mid - 5.5, W: 11, H: 11}, scaleAlpha(t.TextMuted, 1-u))
		right -= 17 * (1 - u)
	} else {
		size := lerp(14, a.sidebarRowIconSize(), u)
		iconInk := docIconInk(t)
		if !active {
			ink = scaleAlpha(ink, lerp(.78, 1, u))
		} else if u < .5 {
			weight = 500
		}
		if dim {
			iconInk = scaleAlpha(iconInk, lerp(.62, closedIconAlpha, u))
			ink = mixColor(scaleAlpha(t.Text, .78*.62), closedInk(t), u)
		}
		// Only the strip shows a page icon from the document. An emoji
		// in the filename, on the other hand, belongs to both endpoints.
		var emojiAlpha float32
		if item.tabEmoji != "" {
			emojiAlpha = 1
			if leadingEmoji(n.Title()) == "" {
				emojiAlpha = 1 - smooth(seg(u, .04, .84))
			}
			l := c.ShapeText(item.tabEmoji, s.FontSize(size*.86), 0)
			p.Text(l, x+(size-l.Width)/2, mid-l.Height/2, scaleAlpha(ink, emojiAlpha))
		}
		if emojiAlpha < 1 {
			side := size * .94
			p.Icon(fileIconGlyph(n.Path), ui.Rect{X: x + (size-side)/2, Y: mid - side/2, W: side, H: side}, scaleAlpha(iconInk, 1-emojiAlpha))
		}
		x += size + lerp(6, 9, u)
		if dirty {
			p.Fill(ui.Rect{X: right - 6, Y: mid - 3, W: 6, H: 6}, accentFill(a.look), 3)
			right -= 6 + lerp(6, 9, u)
		}
	}
	if right > x {
		l := c.ShapeText(title, s.Of(s.FontSize(lerp(13, a.sidebarRowFontSize(), u)), s.FontWeight(weight), s.SingleLine(true)), right-x)
		p.Text(l, x, mid-l.Height/2, ink)
	}
}

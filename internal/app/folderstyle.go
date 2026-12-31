package app

import (
	"slices"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// folderIconPickerState tracks the anchored emoji/symbol picker popover for a
// sidebar folder row.
type folderIconPickerState struct {
	open    bool
	spaceID string
	rel     string
	picker  iconPickerState
}

// folderCardSpan describes one expanded folder's visual card background within
// a sidebar section (pinned or today), spanning the folder row and all of its
// visible descendant rows.
type folderCardSpan struct {
	path        string
	depth       int
	keys        []string
	nestedClose int // max nested expanded-folder card depth closing at the bottom
	clipTop     bool
	clipBot     bool
}

// rowCardMeta carries per-row layout spacing and inner highlight inset derived
// from the enclosing expanded folder cards.
type rowCardMeta struct {
	marginTop    float32
	marginBottom float32
	inCardDepth  int
	cardDepth    int // 0 if row itself is not directly inside an expanded folder card
}

func (a *App) setFolderColor(sp *space.Space, rel, color string) {
	if sp == nil || rel == "" {
		return
	}
	sp.SetFolderColor(rel, color)
	a.saveState()
}

func (a *App) setFolderIcon(sp *space.Space, rel, emoji, symbol string) {
	if sp == nil || rel == "" {
		return
	}
	sp.SetFolderIcon(rel, emoji, symbol)
	a.saveState()
}

func (a *App) openFolderIconPicker(sp *space.Space, rel string) {
	if sp == nil || rel == "" {
		return
	}
	st := sp.FolderStyleOf(rel)
	p := iconPickerState{
		symbols: st.Symbol != "",
		scroll:  -1,
	}
	if i := emojiIndex(st.Icon); i >= 0 {
		p.scroll = i
	}
	a.folderIconPicker = folderIconPickerState{
		open:    true,
		spaceID: sp.ID,
		rel:     rel,
		picker:  p,
	}
	a.modelChanged()
}

func (a *App) closeFolderIconPicker() {
	fp := &a.folderIconPicker
	if !fp.open {
		return
	}
	fp.open = false
	if fp.picker.open != nil {
		fp.picker.open.Set(false)
	}
	a.modelChanged()
}

// folderIconPickerPopover mounts the shared emoji/symbol picker anchored to
// the right edge of the target folder row (or custom place, e.g. below a top bar tab).
func (a *App) folderIconPickerPopover(sp *space.Space, rel string, anchor ui.Element, place ...ui.Placement) {
	fp := &a.folderIconPicker
	a.holdSidebarMenu()
	dark := ui.Current().Theme().Dark
	open := ui.NewSignal(fp.open && fp.spaceID == sp.ID && fp.rel == rel)
	fp.picker.open = open
	ui.OnCleanup(func() {
		if fp.picker.open == open {
			fp.picker.open = nil
		}
	})
	ui.Watch(open.Get, func(on, wasOpen bool) {
		if wasOpen && !on && fp.open && fp.spaceID == sp.ID && fp.rel == rel {
			fp.open = false
			a.modelChanged()
		}
	})
	choose := func(icon, symbol string) {
		a.setFolderIcon(sp, rel, icon, symbol)
		fp.open = false
		open.Set(false)
	}
	st := sp.FolderStyleOf(rel)
	th := space.ThemeOf(sp)
	pl := ui.Placement{Side: ui.SideRight, Align: s.Start, Offset: 8, EdgeMargin: 12}
	if len(place) > 0 {
		pl = place[0]
	}
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		panel.Key("folder-icons").OverlayShortcut(0, ui.KeyEscape, func() { open.Set(false) })
		a.observeModel(panel)
		panel.Style(s.Width(pickerW), s.Height(310), s.Padding(10, 10, 8, 10), s.Radius(18),
			s.Dynamic(func() s.Attr {
				a.watchModel()
				if a.chromeTheme != nil {
					dark = a.chromeTheme.Dark
				}
				fill, _, rim := spaceEditorSurface(th, dark)
				return s.Of(ui.GradientFill(fill), s.BorderColor(rim))
			}),
			s.BorderWidth(0.5),
			s.Shadow(s.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: 0, Color: black.Alpha(0.20)}),
		).Role(ui.RoleDialog).Label(i18n.T("选择文件夹图标"))
		tab := ui.NewSignal(fp.picker.symbols)
		panel.Children(func() {
			a.iconPickerHeader(&fp.picker, st.Icon, st.Symbol, tab, choose)
			ui.DynamicOn(tab.Get, func(symbols bool) {
				if symbols {
					iconSymbolGrid(st.Symbol, choose, false)
				} else {
					iconEmojiGrid(&fp.picker, st.Icon, st.Symbol, choose, func() { open.Set(false) }, false)
				}
			})
		})
	}, pl)
}

// folderColorPaletteBar renders the Dia-style row of 8 circular color swatches
// at the top of a folder's context menu.
func (a *App) folderColorPaletteBar(sp *space.Space, rel string, closeMenu func()) {
	dark := ui.Untrack(func() bool { return ui.Current().Theme().Dark })
	cur := sp.FolderStyleOf(rel).Color
	ui.Row().Key("folder-color-palette").Style(
		s.Padding(6, 8, 6, 8),
		s.Gap(2),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.NoShrink(true),
	).Label(i18n.T("文件夹颜色")).Children(func() {
		for _, preset := range folderColorPresets {
			p := preset
			active := cur == p.name
			id := p.name
			if id == "" {
				id = "default"
			}
			label := i18n.T(p.label)
			dot := ui.Box().Key("folder-color-"+id).Style(
				s.Width(22), s.Height(22), s.Radius(11),
				s.Align(s.Center), s.Justify(s.Center),
				s.Cursor(s.CursorPointer),
				s.NoShrink(true),
			).Focusable().FocusRingOffset(1).Role(ui.RoleButton).Label(label).Tooltip(label).Checked(active)
			dot.Draw(func(pt *ui.Painter, r ui.Rect) {
				fill, border := folderSwatchColor(p.name, dark)
				cx, cy := r.X+r.W/2, r.Y+r.H/2
				const innerR = float32(7.5)
				inner := ui.Rect{X: cx - innerR, Y: cy - innerR, W: innerR * 2, H: innerR * 2}
				if active {
					ring := fill
					if p.name == "" {
						ring = border
					}
					const outerR = float32(10)
					pt.Border(ui.Rect{X: cx - outerR, Y: cy - outerR, W: outerR * 2, H: outerR * 2}, ring, 1.5, outerR)
				} else if pt.Hovered() {
					glow := white.Alpha(0.18)
					if !dark {
						glow = black.Alpha(0.10)
					}
					const outerR = float32(10)
					pt.Fill(ui.Rect{X: cx - outerR, Y: cy - outerR, W: outerR * 2, H: outerR * 2}, glow, outerR)
				}
				pt.Fill(inner, fill, innerR)
				if p.name == "" {
					pt.Border(inner, border, 1, innerR)
				} else {
					pt.Border(inner, border, 0.75, innerR)
				}
			})
			dot.OnClick(func() {
				a.setFolderColor(sp, rel, p.name)
				closeMenu()
			})
		}
	})
}

// folderRowIcon draws a folder's icon reactively: its chosen Lucide symbol
// tinted with its folder color, its emoji, or the animated 3D folder glyph
// tinted with its folder color (or the space accent when unset).
func (a *App) folderRowIcon(sp *space.Space, rel string, open, peeked bool, liveOpen ...func() bool) ui.Element {
	wrap := ui.Box().Style(styleWidth(folderSide), s.Height(20), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
	wrap.Children(func() {
		type iconState struct {
			symbol string
			icon   string
		}
		ui.DynamicOn(func() iconState {
			a.watchModel()
			st := sp.FolderStyleOf(rel)
			if st.Symbol != "" && lucideIcons[st.Symbol] != nil {
				return iconState{symbol: st.Symbol}
			}
			if st.Icon != "" {
				return iconState{icon: st.Icon}
			}
			return iconState{}
		}, func(is iconState) {
			switch {
			case is.symbol != "":
				ink := func() s.Color {
					a.watchModel()
					_, _, c := folderCardColors(a.columnLook(sp), sp.FolderStyleOf(rel).Color)
					return c
				}
				ui.Icon(lucideIcons[is.symbol]).Style(s.FontSize(15), s.TextColor(ink))
			case is.icon != "":
				ui.Text(is.icon).Style(s.FontSize(14.5), s.NoWrap(true))
			default:
				colorName := func() string {
					a.watchModel()
					return sp.FolderStyleOf(rel).Color
				}
				folderGlyphColored(func() spaceLook { return a.columnLook(sp) }, colorName, open, peeked, liveOpen...)
			}
		})
	})
	return wrap
}

func styleWidth(w float32) s.Attr { return s.Width(w) }

// folderCardAnim tracks one colored expanded folder card's animated height
// and opacity across expand, collapse, recolor, and inner height changes.
type folderCardAnim struct {
	path        string
	colorName   string
	depth       int
	x, w, rad   float32
	top         float32
	headerH     float32
	fromH       float32
	curH        float32
	targetH     float32
	fromAlpha   float32
	curAlpha    float32
	targetAlpha float32
	startAt     time.Time
	dur         time.Duration
	closing     bool
}

func (a *folderCardAnim) sample(now time.Time) (animating bool) {
	if a.dur <= 0 {
		a.curH = a.targetH
		a.curAlpha = a.targetAlpha
		return false
	}
	elapsed := now.Sub(a.startAt)
	if elapsed <= 0 {
		a.curH = a.fromH
		a.curAlpha = a.fromAlpha
		return true
	}
	if elapsed >= a.dur {
		a.curH = a.targetH
		a.curAlpha = a.targetAlpha
		a.dur = 0
		return false
	}
	t := listEase(float32(elapsed) / float32(a.dur))
	a.curH = a.fromH + (a.targetH-a.fromH)*t
	a.curAlpha = a.fromAlpha + (a.targetAlpha-a.fromAlpha)*t
	return true
}

// folderCardAnimator retains per-section folder card animation states so
// expanding/collapsing colored folders smoothly interpolates height and alpha
// alongside the sidebar rows' listAnim transition.
type folderCardAnimator struct {
	primed      bool
	entries     map[string]*folderCardAnim
	wasExpanded map[string]bool
}

func newFolderCardAnimator() *folderCardAnimator {
	return &folderCardAnimator{
		entries:     map[string]*folderCardAnim{},
		wasExpanded: map[string]bool{},
	}
}

func (an *folderCardAnimator) syncExpanded(sp *space.Space) {
	clear(an.wasExpanded)
	if sp == nil {
		return
	}
	for _, p := range sp.Expanded {
		an.wasExpanded[p] = true
	}
}

func measureFolderCardSpan(r ui.Rect, sb ui.Rect, span folderCardSpan, rowEls map[string]ui.Element) (x, w, rad, minTop, targetH, headerH float32, found, rowsMoving bool) {
	maxBot := float32(0)
	for _, k := range span.keys {
		el, ok := rowEls[k]
		if !ok || !el.Valid() {
			continue
		}
		b := el.Bounds()
		if b.H <= 0 {
			continue
		}
		lb := el.LayoutBounds()
		if lb.H > 0 && (abs32(b.Y-lb.Y) > 0.25 || abs32(b.H-lb.H) > 0.25) {
			rowsMoving = true
		}
		top := r.Y + (b.Y - sb.Y)
		bot := top + b.H
		if !found {
			minTop, maxBot, found = top, bot, true
		} else {
			if top < minTop {
				minTop = top
			}
			if bot > maxBot {
				maxBot = bot
			}
		}
	}
	if !found {
		return 0, 0, 0, 0, 0, 0, false, rowsMoving
	}
	if span.clipTop {
		minTop = min(minTop, r.Y)
	}
	if span.clipBot {
		maxBot = max(maxBot, r.Y+r.H)
	}
	if span.depth == 0 {
		x, w, rad = r.X, r.W, 12
	} else {
		insetX := max(float32(6), float32(span.depth*rowIndent)-8)
		rightPad := float32(min(span.depth, 3) * 6)
		x = r.X + insetX
		w = max(0, r.W-insetX-rightPad)
		rad = 10
	}
	headerH = 32
	if hel, ok := rowEls["node:"+span.path]; ok && hel.Valid() {
		if hb := hel.Bounds(); hb.H > 0 {
			headerH = hb.H
		}
	}
	cardBot := maxBot + float32(span.nestedClose*4)
	targetH = max(headerH, cardBot-minTop)
	return x, w, rad, minTop, targetH, headerH, true, rowsMoving
}

// paintFolderCards draws the rounded tinted background card for every expanded
// colored folder in spans (ordered outer-to-inner so nested cards layer cleanly).
// When anim is non-nil and reduceMotion is false, cards smoothly expand,
// collapse, fade on recolor, and resize with their rows. opacityFn optionally
// scales card alpha during navMorph transitions so the card fades in/out with
// its rows instead of appearing ahead of them.
func paintFolderCards(p *ui.Painter, r ui.Rect, sectionEl ui.Element, sp *space.Space, spans []folderCardSpan, rowEls map[string]ui.Element, lk spaceLook, anim *folderCardAnimator, reduceMotion bool, opacityFn func(path string) float32) {
	if !sectionEl.Valid() {
		return
	}
	sb := sectionEl.Bounds()
	if anim == nil {
		if len(spans) == 0 {
			return
		}
		animating := false
		for _, span := range spans {
			colorName := sp.FolderStyleOf(span.path).Color
			if colorName == "" {
				continue
			}
			alpha := float32(1)
			if opacityFn != nil {
				alpha = opacityFn(span.path)
			}
			if alpha <= 0.001 {
				continue
			}
			x, w, rad, minTop, targetH, _, found, rowsMoving := measureFolderCardSpan(r, sb, span, rowEls)
			if rowsMoving {
				animating = true
			}
			if !found {
				continue
			}
			rect := ui.Rect{X: x, Y: minTop, W: w, H: targetH}
			fill, border, _ := folderCardColors(lk, colorName)
			if alpha < 1 {
				fill = fill.Alpha(alpha)
				border = border.Alpha(alpha)
			}
			p.Fill(rect, fill, rad)
			p.Border(rect, border, 1, rad)
		}
		if animating {
			p.RepaintNext()
		}
		return
	}

	now := p.Now()
	firstFrame := !anim.primed || reduceMotion
	animating := false
	seen := make(map[string]bool, len(spans))
	for _, span := range spans {
		colorName := sp.FolderStyleOf(span.path).Color
		if colorName == "" {
			continue
		}
		x, w, rad, minTop, targetH, headerH, found, rowsMoving := measureFolderCardSpan(r, sb, span, rowEls)
		if rowsMoving {
			animating = true
		}
		if !found {
			continue
		}
		seen[span.path] = true
		entry := anim.entries[span.path]
		if firstFrame {
			anim.entries[span.path] = &folderCardAnim{
				path:        span.path,
				colorName:   colorName,
				depth:       span.depth,
				x:           x,
				w:           w,
				rad:         rad,
				top:         minTop,
				headerH:     headerH,
				fromH:       targetH,
				curH:        targetH,
				targetH:     targetH,
				fromAlpha:   1,
				curAlpha:    1,
				targetAlpha: 1,
			}
			continue
		}
		switch {
		case entry == nil:
			if anim.wasExpanded[span.path] {
				// Already expanded and just assigned a color: fade in at full height.
				entry = &folderCardAnim{
					path:        span.path,
					colorName:   colorName,
					depth:       span.depth,
					x:           x,
					w:           w,
					rad:         rad,
					top:         minTop,
					headerH:     headerH,
					fromH:       targetH,
					curH:        targetH,
					targetH:     targetH,
					fromAlpha:   0,
					curAlpha:    0,
					targetAlpha: 1,
					startAt:     now,
					dur:         180 * time.Millisecond,
				}
			} else {
				// Newly expanded from collapsed state: grow from header height and fade in.
				entry = &folderCardAnim{
					path:        span.path,
					colorName:   colorName,
					depth:       span.depth,
					x:           x,
					w:           w,
					rad:         rad,
					top:         minTop,
					headerH:     headerH,
					fromH:       headerH,
					curH:        headerH,
					targetH:     targetH,
					fromAlpha:   0,
					curAlpha:    0,
					targetAlpha: 1,
					startAt:     now,
					dur:         listAnim.Duration,
				}
			}
			anim.entries[span.path] = entry
		case entry.closing:
			// Reverse mid-close back toward expanded target seamlessly.
			entry.sample(now)
			entry.closing = false
			entry.colorName = colorName
			entry.depth = span.depth
			entry.x, entry.w, entry.rad, entry.top, entry.headerH = x, w, rad, minTop, headerH
			entry.fromH, entry.targetH = entry.curH, targetH
			entry.fromAlpha, entry.targetAlpha = entry.curAlpha, 1
			entry.startAt = now
			entry.dur = listAnim.Duration
		default:
			entry.sample(now)
			entry.colorName = colorName
			entry.depth = span.depth
			entry.x, entry.w, entry.rad, entry.top, entry.headerH = x, w, rad, minTop, headerH
			if abs32(targetH-entry.targetH) > 0.5 {
				entry.fromH, entry.targetH = entry.curH, targetH
				entry.fromAlpha, entry.targetAlpha = entry.curAlpha, 1
				entry.startAt = now
				entry.dur = listAnim.Duration
			}
		}
	}

	if firstFrame {
		for path := range anim.entries {
			if !seen[path] {
				delete(anim.entries, path)
			}
		}
		anim.primed = true
	} else {
		for path, entry := range anim.entries {
			if seen[path] {
				continue
			}
			if !entry.closing {
				entry.sample(now)
				entry.closing = true
				entry.fromH = entry.curH
				entry.fromAlpha = entry.curAlpha
				entry.targetAlpha = 0
				entry.startAt = now
				if sp.IsExpanded(path) {
					// Still expanded but color reset to default: fade out in place.
					entry.targetH = entry.curH
					entry.dur = 160 * time.Millisecond
				} else {
					// Folder collapsed: shrink smoothly back to header height and fade out.
					entry.targetH = entry.headerH
					entry.dur = 200 * time.Millisecond
				}
			}
			if hel, ok := rowEls["node:"+path]; ok && hel.Valid() {
				if hb := hel.Bounds(); hb.H > 0 {
					entry.top = r.Y + (hb.Y - sb.Y)
				}
			}
		}
	}

	anim.syncExpanded(sp)
	if len(anim.entries) == 0 {
		if animating {
			p.RepaintNext()
		}
		return
	}

	drawList := make([]*folderCardAnim, 0, len(anim.entries))
	for path, entry := range anim.entries {
		still := entry.sample(now)
		if still {
			animating = true
		}
		if entry.closing && !still {
			delete(anim.entries, path)
			continue
		}
		drawList = append(drawList, entry)
	}
	slices.SortStableFunc(drawList, func(a, b *folderCardAnim) int {
		if a.depth != b.depth {
			return a.depth - b.depth
		}
		return 0
	})
	for _, entry := range drawList {
		alpha := entry.curAlpha
		if opacityFn != nil {
			alpha *= opacityFn(entry.path)
		}
		if alpha <= 0.001 {
			continue
		}
		rect := ui.Rect{X: entry.x, Y: entry.top, W: entry.w, H: max(0, entry.curH)}
		fill, border, _ := folderCardColors(lk, entry.colorName)
		if alpha < 1 {
			fill = fill.Alpha(alpha)
			border = border.Alpha(alpha)
		}
		p.Fill(rect, fill, entry.rad)
		p.Border(rect, border, 1, entry.rad)
	}
	if animating {
		p.RepaintNext()
	}
}

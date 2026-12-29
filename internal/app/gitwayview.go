package app

import (
	"fmt"
	"slices"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// This file shows whose repositories the spaces have: in the title row and the
// menu of the panel, before Git is first used, in the settings, and in the
// question before that changes. gitway.go does what it says.

// ---- in the panel

// owner tells next to the branch whose repository the panel shows.
func (v *gitView) owner() {
	a := v.a
	type whose struct {
		name, icon, symbol string
		all, short         bool
	}
	ui.DynamicOn(func() whose {
		a.watchModel()
		w := whose{name: a.gitNameOf(a.gitRoot()), all: a.gitShares(a.gitRoot()), short: v.fits.Get().shortOwner}
		if v.fits.Get().noOwner {
			return whose{}
		}
		if sp := a.state.ActiveSpace(); !w.all && sp != nil {
			w.icon, w.symbol = sp.Icon, sp.Symbol
		}
		return w
	}, func(w whose) {
		if w.name == "" {
			return
		}
		tip := i18n.T("这个仓库里只有这个空间")
		if w.all {
			tip = i18n.T("这个仓库里是主目录里的所有空间")
		}
		shown := w.name
		if w.short {
			shown = i18n.T("全部")
		}
		ui.Row().Key("git-owner").Role(ui.RoleImage).Label(w.name+" · "+tip).Tooltip(tip).Style(
			s.Height(24), s.Padding(0, 4, 0, 5), s.Gap(5), s.Align(s.Center), s.MinWidth(min(gitOwnerMin, gitOwnerWidth(shown))), s.Shrink(200), s.MaxWidth(gitOwnerMax),
			s.FontSize(12.5), s.TextColor(s.Palette.TextMuted)).Children(func() {
			ink := ui.Untrack(v.c.Theme).TextMuted
			glyph := func() ui.Element { return spaceGlyph(w.icon, w.symbol, w.name, 13, ink) }
			if w.all {
				glyph = func() ui.Element { return ui.Icon(iconLayers).Style(s.FontSize(13)) }
			}
			glyph().Style(s.NoShrink(true))
			ui.Text(shown).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		})
	})
}

const (
	gitOwnerMin = float32(54)
	gitOwnerMax = float32(190)
)

// gitOwnerWidth is the room that owner takes to name whose the repository is.
func gitOwnerWidth(name string) float32 { return min(gitOwnerMax, 27+textWidth(name, 12.5, 400)) }

// wayMenu changes whose repositories the spaces have.
func (v *gitView) wayMenu(m *editor.PopupMenu) {
	a := v.a
	submenuItem(m, iconLayers, i18n.T("Git 仓库"), func(m *editor.PopupMenu) {
		for _, way := range []gitOwner{gitEach, gitShared} {
			menuChoiceItem(m, i18n.T(gitWayShort[way]), a.gitPanel.way == way).OnClick(func() { a.askGitWay(way, nil) })
		}
	})
}

var (
	gitWayShort = [...]string{gitEach: "每个空间一个", gitShared: "所有空间共用一个"}
	gitWayNames = [...]string{gitEach: "每个空间一个仓库", gitShared: "所有空间共用一个仓库"}
	gitWayNotes = [...]string{
		gitEach:   "各有自己的历史和远端，可以单独推送。",
		gitShared: "一起提交，一起推送。换电脑时，空间的名称和图标也一起过去。",
	}
)

// outsideNote is the card of a space that the shared repository cannot have.
func (v *gitView) outsideNote() {
	a, p, pal := v.a, v.p, v.pal
	ui.DynamicOn(func() string {
		a.watchModel()
		if sp := a.state.ActiveSpace(); a.gitOutside(sp) && p.snap.IsRepo {
			return sp.Name
		}
		return ""
	}, func(name string) {
		if name == "" {
			return
		}
		ui.Row().Key("git-outside").Style(s.Align(s.Center), s.Wrap(true), s.Justify(s.End), s.Gap(10), s.Padding(9, 10, 9, 15), s.Radius(12), s.Background(pal.card), s.TextColor(pal.ink),
			s.FontSize(12.5), s.FixedLineHeight(18), s.Shadow(s.BoxShadow{Spread: 1, Color: pal.rim}, s.BoxShadow{Y: 1, Blur: 3, Color: pal.shadow})).Children(func() {
			ui.Icon(iconFolderInput).Style(s.FontSize(16), s.TextColor(pal.dim), s.NoShrink(true))
			ui.Text(fmt.Sprintf(i18n.T("「%s」不在主目录里，用自己的仓库。"), name)).Style(s.Grow(1), s.Basis(150), s.MinWidth(0), s.Pretty(true))
			ui.DynamicOn(func() bool { a.watchModel(); return p.moving != "" }, func(moving bool) {
				label := i18n.T("移进主目录…")
				if moving {
					label = i18n.T("正在移动…")
				}
				b := a.button("git-move-in", label, sbtnSecondary, moving)
				b.OnClick(func() { a.gitAskMoveIn(b) })
			})
		})
	})
}

// ---- before Git is on

// startCard offers to turn Git on, the first time with the choice whose
// repositories the spaces will have.
func (v *gitView) startCard() {
	a, p, pal := v.a, v.p, v.pal
	type kind struct {
		first, low, narrow, outside bool
		way                         gitOwner
		name                        string
	}
	ui.DynamicOn(func() kind {
		a.watchModel()
		sp := a.state.ActiveSpace()
		k := kind{first: !p.chosen, low: v.below(), outside: a.gitOutside(sp)}
		k.narrow = k.low && v.f.width() < 600
		if k.first {
			// The choice changes whether that matters, but must not make all of
			// this anew: the focus is in it.
			k.outside = sp != nil && a.gitFolderOf(sp) == ""
		} else {
			k.way = p.way
		}
		if root := a.gitRoot(); !k.first && !a.gitShares(root) {
			k.name = a.gitNameOf(root)
		}
		return k
	}, func(k kind) {
		side := k.low && !k.narrow && k.first // the choice is beside the rest
		say := func() {
			ui.Icon(iconGitBranch).Style(s.FontSize(26))
			title := i18n.T("还没有开启 Git")
			if k.name != "" {
				title = fmt.Sprintf(i18n.T("「%s」还没有开启 Git"), k.name)
			}
			ui.Text(title).Style(s.FontSize(13.5), s.FontWeight(600), s.TextColor(pal.ink), s.MarginTop(8), s.TextAlign(s.Center), s.Pretty(true))
			ui.Text(i18n.T("开启后，每次提交都会留下一个版本，\n随时可以回去，也可以推送到远端。")).Style(s.TextAlign(s.Center), s.Pretty(true), s.MaxWidth(320), s.MarginTop(v.either(6, 4)))
		}
		start := func(top float32) {
			ui.DynamicOn(func() bool { a.watchModel(); return p.busy == gitStarting }, func(starting bool) {
				label := i18n.T("开启 Git")
				if starting {
					label = i18n.T("正在开启…")
				}
				a.inSpaceColor(func() {
					b := a.button("git-init", label, sbtnPrimary, starting).OnClick(a.gitInitRepo).Style(s.MarginTop(top))
					if starting {
						v.fx.shimmers(b)
					}
				})
			})
			ui.DynamicOn(func() string { a.watchModel(); return p.planned }, func(url string) {
				label := i18n.T("先设置远端…")
				if url != "" {
					label = i18n.T("修改远端…")
					ui.Text(fmt.Sprintf(i18n.T("远端已设好：%s"), gitOrigin("", url))).Style(s.FontSize(12), s.MarginTop(12), s.MaxWidth(s.Fill), s.MaxLines(2), s.TextAlign(s.Center))
				}
				a.button("git-init-remote", label, sbtnGhost, false).OnClick(a.openGitRemoteModal).Style(s.MarginTop(6))
			})
		}
		later := func() {
			small := s.Of(s.FontSize(12), s.TextAlign(s.Center), s.Pretty(true))
			top := s.MarginTop(v.either(26, 8))
			outside := func(name string) {
				ui.Text(fmt.Sprintf(i18n.T("「%s」不在主目录里，开启后用自己的仓库"), name)).Style(small)
				ui.DynamicOn(func() bool { a.watchModel(); return p.moving != "" }, func(moving bool) {
					if moving {
						ui.Text(i18n.T("正在移动…")).Style(small, s.MarginTop(2))
						return
					}
					link := ui.Link(i18n.T("移进主目录…"), "").Key("git-move-in").Style(small, s.TextColor(pal.link), s.MarginTop(2))
					link.OnClick(func() { a.gitAskMoveIn(link) })
				})
			}
			switch {
			case k.first:
				box := ui.Column().Style(s.Align(s.Center), top)
				if k.outside {
					box.Style(s.MinHeight(40)) // the cards stay where they are
				}
				box.Children(func() {
					ui.DynamicOn(func() string {
						a.watchModel()
						if sp := a.state.ActiveSpace(); a.gitOutside(sp) {
							return sp.Name
						}
						return ""
					}, func(name string) {
						if name != "" {
							outside(name)
							return
						}
						ui.Text(i18n.T("以后可以在「⋯」菜单和设置里更改")).Style(small)
					})
				})
			case k.outside:
				ui.Column().Style(s.Align(s.Center), top).Children(func() { outside(k.name) })
			default:
				ui.Row().Style(s.Gap(8), s.FontSize(12), top).Children(func() {
					ui.Text(i18n.T(gitWayNames[k.way]))
					ui.Link(i18n.T("更改…"), "").Key("git-way-change").Style(s.TextColor(pal.link)).OnClick(func() {
						to := gitShared
						if k.way == gitShared {
							to = gitEach
						}
						a.askGitWay(to, nil)
					})
				})
			}
		}
		// With little height it scrolls.
		scroll := ui.ScrollView().Key("git-start").Style(s.Grow(1), s.MinHeight(0), v.f.settles())
		size, at := scroll.Size(), ui.NewScrollState()
		scroll.TrackScroll(at)
		fadesEdge(scroll, 0, func() float32 { return at.MaxY() - at.Y() })
		scroll.Children(func() {
			box := ui.Column().Style(s.MinHeight(func() float32 { return size.Get().Height }), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
				s.FontSize(12.5), s.FixedLineHeight(19), s.TextColor(pal.dim))
			if side {
				box.Style(s.Direction(s.Horizontal), s.Gap(func() float32 { return 24 + 20*b2f(!v.slim()) }), s.Padding(10, 16)).Children(func() {
					ui.Column().Style(s.Align(s.Center), s.MaxWidth(280)).Children(func() { say(); start(14) })
					ui.Column().Style(s.Width(370), s.Shrink(1), s.MinWidth(0), s.Align(s.Center)).Children(func() { v.wayPicks(); later() })
				})
				return
			}
			box.Style(s.PaddingTop(v.either(26, 14)), s.PaddingRight(v.either(28, 20)), s.PaddingBottom(v.either(26, 14)), s.PaddingLeft(v.either(28, 20))).Children(func() {
				say()
				if k.first {
					ui.Column().Style(s.Width(s.Fill), s.MaxWidth(370), s.Margin(20, 0, 0, 0)).Children(v.wayPicks)
				}
				start(18)
				later()
			})
		})
	})
}

// wayPicks are the two ways with a small picture of each.
func (v *gitView) wayPicks() {
	a, p, pal := v.a, v.p, v.pal
	a.inSpaceColor(func() {
		accent := gitWayAccent(a.paperLook, pal, v.dark)
		var picks [2]ui.Element
		pick := func(way gitOwner) {
			a.gitPickWay(way)
			picks[way].Focus(gitByKey)
		}
		ui.Column().Key("git-ways").Role(ui.RoleRadioGroup).Label(i18n.T("Git 仓库")).Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
			for _, way := range []gitOwner{gitEach, gitShared} {
				on := func() bool { a.watchModel(); return p.way == way }
				b := ui.ButtonBase().Key(fmt.Sprintf("git-way-%d", way)).Role(ui.RoleRadio).Checked(on).Label(i18n.T(gitWayNames[way]))
				b.Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(14), s.Padding(13, 14, 13, 13), s.Radius(12), s.TextAlign(s.Start), s.Cursor(s.CursorPointer),
					s.Shadow(func() s.BoxShadow {
						if on() {
							return s.BoxShadow{Spread: 1.5, Color: accent}
						}
						return s.BoxShadow{Spread: 1, Color: pal.fieldLine}
					}),
					s.Background(func() s.Color {
						if on() {
							return pal.card.Mix(accent, .07)
						}
						return pal.card
					}), s.When(func() bool { return !on() }, s.Hover(s.Background(pal.hover))))
				b.OnClick(func() { a.gitPickWay(way) })
				b.OnShortcut(0, ui.KeyDown, func() { pick(gitShared) }).OnShortcut(0, ui.KeyRight, func() { pick(gitShared) }).
					OnShortcut(0, ui.KeyUp, func() { pick(gitEach) }).OnShortcut(0, ui.KeyLeft, func() { pick(gitEach) })
				picks[way] = b
				b.Children(func() {
					ui.Box().Style(s.Width(62), s.Height(46), s.NoShrink(true)).IgnoreInput(true).Draw(func(pt *ui.Painter, r ui.Rect) {
						paintGitWay(pt, r, way, pal)
					})
					ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(1)).IgnoreInput(true).Children(func() {
						ui.Text(i18n.T(gitWayNames[way])).Style(s.FontSize(13.5), s.FontWeight(600), s.FixedLineHeight(20), s.TextColor(pal.ink))
						ui.Text(i18n.T(gitWayNotes[way])).Style(s.FontSize(12), s.FixedLineHeight(18), s.TextColor(pal.dim), s.Pretty(true))
					})
					ui.Box().Style(s.Width(16), s.Height(16), s.NoShrink(true)).IgnoreInput(true).Draw(func(pt *ui.Painter, r ui.Rect) {
						if !ui.Untrack(on) {
							pt.Border(r, pal.left, 1.5, 8)
							return
						}
						pt.Fill(r, accent, 8)
						pt.Fill(ui.Rect{X: r.X + 5, Y: r.Y + 5, W: 6, H: 6}, pal.card, 3)
					})
				})
			}
		})
	})
}

// gitWayAccent is the color of the space where it lies on a card.
func gitWayAccent(l spaceLook, pal gitPalette, dark bool) s.Color {
	c := accentFill(l)
	if dark {
		c = c.Mix(white, .38)
	}
	return c
}

// paintGitWay draws three spaces with a line of versions in each of them, or
// with one below them all.
func paintGitWay(pt *ui.Painter, r ui.Rect, way gitOwner, pal gitPalette) {
	dot := func(x, y, size float32, c s.Color) {
		pt.Fill(ui.Rect{X: r.X + x - size, Y: r.Y + y - size, W: 2 * size, H: 2 * size}, c, size)
	}
	home := func(i int, x, y, w, h, radius float32) {
		c := pal.homes[i]
		at := ui.Rect{X: r.X + x, Y: r.Y + y, W: w, H: h}
		pt.Fill(at, c.Alpha(.34), radius)
		pt.Border(at, c.Mix(black, .22), 1.2, radius)
	}
	if way == gitShared {
		pt.Border(ui.Rect{X: r.X + 1, Y: r.Y + 3, W: 60, H: 40}, pal.left, 1.2, 6.6)
		for i := range 3 {
			home(i, 6+17*float32(i), 8, 16, 16, 4.6)
		}
		pt.Line(r.X+11, r.Y+33, r.X+51, r.Y+33, 1.6, pal.rail)
		dot(11, 33, 2.6, pal.rail)
		dot(31, 33, 2.6, pal.rail)
		dot(51, 33, 2.9, pal.current)
		return
	}
	for i := range 3 {
		x := 1 + 21*float32(i)
		home(i, x, 3, 18, 40, 5.6)
		pt.Line(r.X+x+9, r.Y+13, r.X+x+9, r.Y+33, 1.6, pal.rail)
		dot(x+9, 12.5, 2.6, pal.rail)
		dot(x+9, 23-3*float32(i%2), 2.6, pal.rail)
		dot(x+9, 33.5, 2.9, pal.current)
	}
}

// ---- the question before it changes

func (a *App) gitSwitchView() {
	c := &a.gitPanel.change
	if !c.open {
		return
	}
	a.spaceModalWithDismiss("git-switch", &c.open, a.closeGitSwitch, func(t *ui.Theme) {
		pal := gitDialogColors(t, a.look)
		ui.DynamicOn(func() string { a.watchModel(); return c.stop }, func(stop string) {
			if stop != "" {
				a.gitStoppedView(pal, stop)
				return
			}
			a.gitChangeView(pal)
		})
	}, func(panel ui.Element) { panel.Style(s.Padding(18, 20, 16, 20)) })
}

// gitStoppedView says why nothing can change now.
func (a *App) gitStoppedView(pal gitPalette, why string) {
	c := &a.gitPanel.change
	ui.Column().Style(s.Width(360), s.MaxWidth(s.Fill)).Children(func() {
		ui.Text(i18n.T("现在还不能切换")).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(pal.ink))
		ui.Text(why).Style(s.FontSize(12.5), s.FixedLineHeight(20), s.TextColor(pal.dim), s.MarginTop(8), s.Pretty(true))
		ui.Row().Style(s.Gap(8), s.Justify(s.End), s.MarginTop(18)).Children(func() {
			if c.goTo == nil {
				a.button("git-switch-ok", i18n.T("好"), sbtnPrimary, false).OnClick(a.closeGitSwitch)
				return
			}
			a.button("git-switch-later", i18n.T("以后再说"), sbtnSecondary, false).OnClick(a.closeGitSwitch)
			a.button("git-switch-go", i18n.T("去处理"), sbtnPrimary, false).OnClick(func() {
				goTo := c.goTo
				a.closeGitSwitch()
				goTo()
			})
		})
	})
}

func (a *App) gitChangeView(pal gitPalette) {
	c := &a.gitPanel.change
	title, lead := i18n.T("每个空间一个仓库？"), i18n.T("以后每个空间单独提交，单独推送。文档的位置和内容都不变。")
	if c.to == gitShared {
		title, lead = i18n.T("所有空间共用一个仓库？"), i18n.T("以后所有空间一起提交，一起推送。文档的位置和内容都不变。")
	}
	group := func(label string) {
		ui.Text(label).Style(s.FontSize(12), s.FixedLineHeight(17), s.TextColor(pal.dim), s.Margin(15, 2, 6, 2))
	}
	type row struct {
		space *space.Space // nil for the shared one
		text  func() string
		off   bool
	}
	rows := func(list []row) {
		ui.Column().Style(s.Radius(10), s.Background(pal.field), s.BorderWidth(1), s.BorderColor(pal.fieldLine), s.Padding(3, 0), s.NoShrink(true)).Children(func() {
			for i, r := range list {
				if i > 0 {
					ui.Box().Style(s.Height(1), s.Background(pal.line), s.MarginLeft(41), s.NoShrink(true))
				}
				name, ink := i18n.T("共用仓库"), pal.ink
				if r.off {
					ink = ink.Alpha(.72)
				}
				ui.Row().Style(s.Align(s.Center), s.Gap(11), s.Padding(4, 13, 4, 12), s.MinHeight(44)).Children(func() {
					ui.Box().Style(s.Width(18), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						if r.space == nil {
							ui.Icon(iconLayers).Style(s.FontSize(16), s.TextColor(pal.dim))
							return
						}
						name = r.space.Name
						spaceGlyph(r.space.Icon, r.space.Symbol, name, 14, pal.dim)
					})
					ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
						ui.Text(name).Style(s.FontSize(13), s.FontWeight(500), s.FixedLineHeight(18), s.TextColor(ink), s.SingleLine(true))
						ui.Text(func() string { a.watchModel(); return r.text() }).Style(s.FontSize(12), s.FixedLineHeight(17), s.MinHeight(17), s.TextColor(pal.dim), s.SingleLine(true)).TooltipTruncated()
					})
				})
			}
		})
	}
	shared := row{text: func() string { return a.gitHeldText(&c.shared) }}
	each := func(i int) row {
		return row{space: c.spaces[i].space, text: func() string { return a.gitHeldText(&c.spaces[i]) }}
	}
	ui.Column().Style(s.Width(432), s.MaxWidth(s.Fill), s.MinHeight(0), s.Shrink(1)).Children(func() {
		ui.Row().Style(s.Height(30), s.Align(s.Center), s.MarginBottom(2), s.NoShrink(true)).Children(func() {
			ui.Text(title).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(pal.ink))
			ui.Spacer()
			iconButton("git-switch-close", iconX, i18n.T("关闭"), "", false).Style(s.MarginEnd(-6)).OnClick(a.closeGitSwitch)
		})
		ui.Text(lead).Style(s.FontSize(12.5), s.FixedLineHeight(19), s.TextColor(pal.dim), s.Pretty(true), s.NoShrink(true))
		// Someone may have many spaces.
		ui.ScrollView().Key("git-switch-list").Style(s.MinHeight(0), s.Shrink(1)).Children(func() {
			var use, rest, outside []row
			if c.to == gitShared {
				use = append(use, shared)
				for i, h := range c.spaces {
					if h.is && a.gitFolderOf(h.space) != "." { // it would be the same one
						r := each(i)
						r.off = true
						rest = append(rest, r)
					}
				}
			} else {
				for i := range c.spaces {
					use = append(use, each(i))
				}
				if c.shared.is {
					shared.off = true
					rest = append(rest, shared)
				}
			}
			for _, h := range c.outside {
				text := "不在主目录里，仍然用自己的仓库"
				if !h.is {
					text = "不在主目录里，还没有开启 Git"
				}
				outside = append(outside, row{space: h.space, text: func() string { return i18n.T(text) }})
			}
			for _, g := range []struct {
				label string
				rows  []row
			}{{"切换以后使用", use}, {"先停用，换回来时接着用", rest}, {"不受影响", outside}} {
				if len(g.rows) > 0 {
					group(i18n.T(g.label))
					rows(g.rows)
				}
			}
		})
		ui.DynamicOn(func() string { a.watchModel(); return c.tell() }, func(text string) {
			if text == "" {
				return
			}
			ui.Row().Style(s.Gap(9), s.Align(s.Start), s.Padding(0, 3), s.MarginTop(13), s.NoShrink(true)).Children(func() {
				ui.Icon(settingsIcons["info"]).Style(s.FontSize(14), s.TextColor(pal.dim), s.NoShrink(true), s.MarginTop(2.5))
				ui.Text(text).Style(s.FontSize(12.5), s.FixedLineHeight(19), s.TextColor(pal.ink), s.Shrink(1), s.MinWidth(0), s.Pretty(true))
			})
		})
		ui.DynamicOn(func() string { a.watchModel(); return c.failed }, func(why string) {
			if why != "" {
				ui.Row().Role(ui.RoleStatus).Style(s.Gap(9), s.Align(s.Start), s.Padding(0, 3), s.MarginTop(10), s.TextColor(pal.err), s.NoShrink(true)).Children(func() {
					ui.Icon(iconAlert).Style(s.FontSize(14), s.NoShrink(true), s.MarginTop(2.5))
					ui.Text(why).Style(s.FontSize(12.5), s.FixedLineHeight(19), s.Shrink(1), s.MinWidth(0), s.Pretty(true))
				})
			}
		})
		ui.Row().Style(s.Gap(8), s.Justify(s.End), s.MarginTop(18), s.NoShrink(true)).Children(func() {
			ui.DynamicOn(func() bool { a.watchModel(); return c.working }, func(working bool) {
				label := i18n.T("切换")
				if working {
					label = i18n.T("正在切换…")
				}
				a.button("git-switch-cancel", i18n.T("取消"), sbtnSecondary, working).OnClick(a.closeGitSwitch)
				a.button("git-switch-do", label, sbtnPrimary, working).OnClick(a.gitDoSwitch)
			})
		})
	})
}

// gitHeldText says what is in a repository, or what will be.
func (a *App) gitHeldText(h *gitHeld) string {
	c := &a.gitPanel.change
	switch {
	case !h.is && h.space == nil && c.join != nil:
		return fmt.Sprintf(i18n.T("连接 %s"), gitOrigin("", c.join.url))
	case !h.is && h.space == nil && c.creates():
		return gitPlural("新建，包含 %d 个空间 · 远端要另外设置", len(c.spaces))
	case !h.is:
		return i18n.T("还没有开启 Git，需要时再开启")
	case !h.read:
		return ""
	}
	text := gitPlural("%d 个版本", h.kept.Versions)
	if h.old != "" {
		text = gitPlural("找回升级前的 %d 个版本", h.kept.Versions)
	}
	remote := i18n.T("没有远端")
	if h.kept.URL != "" {
		remote = gitOrigin("", h.kept.URL)
	}
	return text + " · " + remote
}

// creates reports whether the shared repository is made with the change: when a
// space it takes in uses Git already.
func (c *gitSwitch) creates() bool {
	return c.to == gitShared && !c.shared.is && slices.ContainsFunc(c.spaces, func(h gitHeld) bool { return h.is })
}

// tell is what else there is to know about the change.
func (c *gitSwitch) tell() string {
	used := c.shared.is || slices.ContainsFunc(c.spaces, func(h gitHeld) bool { return h.is })
	switch {
	case c.to == gitEach && used:
		return i18n.T("停用期间改过的文件，会在各个空间里显示成没有提交的改动。")
	case c.to == gitEach:
		return ""
	case c.join != nil && c.shared.kept.URL == "":
		return i18n.T("这台电脑上的文档会和远端的内容合并，不一样的地方逐处问你。")
	case c.shared.is:
		return i18n.T("停用期间改过的文件，会显示成没有提交的改动。")
	case c.changes > 0:
		return gitPlural("还有 %d 个改动没有提交，它们会直接记进共用仓库的「初始提交」。", c.changes)
	}
	return ""
}

// ---- in the settings

func (a *App) settingsGitWay(pal settingsLook) {
	settingsSection(pal, i18n.T("版本控制"), "")
	ui.Row().Key("git-way-row").Style(s.Padding(14, 0), s.Gap(12), s.Align(s.Center)).Children(func() {
		way := a.gitPanel.way
		note := i18n.T("每个空间各有自己的历史和远端。")
		if way == gitShared {
			note = i18n.T("主目录里的空间一起提交，一起推送。")
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2.5)).Children(func() {
			ui.Text(i18n.T("Git 仓库")).Style(s.FontSize(13.5), s.FontWeight(500), s.TextColor(pal.text))
			ui.Text(note).Style(s.FontSize(12), s.LineHeight(1.45), s.TextColor(pal.muted), s.Pretty(true))
		})
		at := int(way)
		settingsSegmented(pal, "git-way", i18n.T("Git 仓库"), &at, i18n.T("每个空间一个"), i18n.T("所有空间共用")).OnChange(func() {
			if at != int(way) {
				a.askGitWay(gitOwner(at), nil)
			}
		})
	})
}

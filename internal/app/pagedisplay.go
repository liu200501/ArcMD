package app

import (
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Use the opening document for zoom, even when another pane has focus.
// Page width remains a shared preference. Release notes use the default zoom.
func (a *App) pageDisplayControls(m *ui.MenuParts, pill *editor.GlassMenuPanel, pal moreMenuLook, d *document, canWidth, canZoom bool) {
	// Treat segments as individual menu items so Left always exits the submenu.
	ui.Column().Key("more-page-width").Style(s.Gap(4), s.Padding(0.5, 0, 1, 0)).Children(func() {
		ui.Row().Style(s.Padding(0, 4), s.Gap(6), s.Align(s.Center)).Children(func() {
			lblCol := pal.sectionInk
			if !canWidth {
				lblCol = pal.Disabled
			}
			ui.Icon(iconUnfoldHorizontal).Style(s.FontSize(12), s.TextColor(lblCol))
			ui.Text(i18n.T("页面宽度")).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(lblCol), s.Grow(1))
			if key := a.firstKey("full-width"); key != "" && canWidth {
				ui.Text(key).Style(s.FontSize(10.5), s.TextColor(lblCol), s.NoWrap(true))
			}
		})
		row := ui.Row()
		row.Children(func() {
			row.Label(i18n.T("页面宽度")).Style(s.Height(28)).Style(s.Padding(2.5)).Style(s.Gap(2)).Style(s.Radius(a.uiRadius(8.5))).
				Style(s.Background(pal.trackBg)).Style(s.BorderWidth(1), s.BorderColor(pal.trackBorder)).Style(s.Align(s.Stretch))
			if !canWidth {
				row.Style(ui.LiveOpacity(0.45))
			}

			pageWidth := ui.NewSignal(a.prefs.Page)
			ui.Watch(func() string { a.watchModel(); return a.prefs.Page }, func(v, _ string) { pageWidth.Set(v) })
			for _, opt := range pageWidthChoices {
				val := opt.value
				lbl := i18n.T(opt.label)
				seg := m.RadioItem(pageWidth, val).KeepOpen().Disabled(!canWidth).
					Style(s.Basis(0), s.Grow(1)).Style(s.MinWidth(0)).Style(s.Radius(a.uiRadius(6.5))).Style(s.Align(s.Center), s.Justify(s.Center)).Label(lbl)
				if canWidth {
					seg.Style(s.Cursor(s.CursorPointer))
				}
				if val == "full" {
					seg.Tooltip(a.withKey(i18n.T("全宽"), "full-width"))
				}
				seg.Style(s.Dynamic(func() s.Attr {
					selected := pageWidth.Get() == val
					segActive := pill.RowActive(seg, !canWidth)
					switch {
					case !canWidth:
						if selected {
							return s.Background(pal.segActiveBg)
						}
						return s.Attr{}
					case selected:
						rim := pal.segActiveRim
						if segActive {
							rim = pal.Accent.Alpha(0.65)
						}
						return s.Of(s.Background(pal.segActiveBg), s.BorderWidth(1), s.BorderColor(rim), s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: pal.segActiveShadow}))
					case segActive:
						return s.Background(pal.segHoverBg)
					default:
						return s.Attr{}
					}
				}))
				seg.Children(func() {
					ui.Text(lbl).Style(s.FontSize(12), s.SingleLine(true), s.Dynamic(func() s.Attr {
						selected := pageWidth.Get() == val
						segActive := pill.RowActive(seg, !canWidth)
						txtCol := pal.Muted
						switch {
						case !canWidth:
							txtCol = pal.Disabled
						case selected:
							txtCol = pal.segActiveInk
						case segActive:
							txtCol = pal.Text
						}
						w := s.Weight(500)
						if selected {
							w = s.Weight(600)
						}
						return s.Of(s.TextColor(txtCol), s.FontWeight(w))
					}))
				})
				seg.OnClick(func() {
					a.setPageWidth(val)
					a.modelChanged()
				})
			}
		})
	})

	// Keep the stepper open for repeated taps.
	row := ui.Row()
	row.Children(func() {
		row.Label(i18n.T("页面缩放")).Style(s.Height(30)).Style(s.Padding(0, 2, 0, 4)).Style(s.Gap(8)).Style(s.Align(s.Center))
		lblCol, icCol := pal.Text, pal.Icon
		if !canZoom {
			lblCol, icCol = pal.Disabled, pal.Disabled
		}

		ui.Icon(iconZoomIn).Style(s.FontSize(14), s.TextColor(icCol), s.NoShrink(true))
		ui.Text(i18n.T("页面缩放")).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(lblCol), s.Grow(1), s.SingleLine(true))

		capsule := ui.Row().Key("more-zoom-capsule").Style(s.Height(28), s.Padding(2), s.Gap(1), s.Radius(a.uiRadius(7.5)), s.Background(pal.trackBg), s.BorderWidth(1), s.BorderColor(pal.trackBorder), s.Align(s.Center), s.NoShrink(true))
		if !canZoom {
			capsule.Style(ui.LiveOpacity(0.45))
		}
		capsule.Children(func() {
			stepBtn := func(icon *ui.SVG, label, tip string, disabledFn func() bool, run func()) {
				btn := m.Item().KeepOpen().Disabled(disabledFn).Style(s.Width(25), s.Height(22)).Style(s.Radius(a.uiRadius(5.5))).Style(s.Align(s.Center), s.Justify(s.Center)).
					Label(label).Tooltip(tip)
				btn.Style(s.Dynamic(func() s.Attr {
					dis := disabledFn()
					if dis {
						return s.Attr{}
					}
					if pill.RowActive(btn, dis) {
						return s.Of(s.Background(pal.stepperBtnHover), s.Cursor(s.CursorPointer))
					}
					return s.Cursor(s.CursorPointer)
				}))
				btn.Children(func() {
					ui.Icon(icon).Style(s.FontSize(12.5), s.TextColor(func() s.Color {
						dis := disabledFn()
						switch {
						case dis:
							return pal.Disabled
						case pill.RowActive(btn, dis):
							return pal.Text
						default:
							return pal.Icon
						}
					}))
				})
				btn.OnClick(func() {
					run()
					a.modelChanged()
				})
			}

			stepBtn(iconMinus, i18n.T("缩小页面"), a.withKey(i18n.T("缩小页面"), "zoom-out"),
				func() bool { a.watchModel(); return !canZoom || a.pageZoomFor(d) <= prefs.MinPageZoom },
				func() { a.stepPageZoomFor(d, -1) })

			resetDisabledFn := func() bool { a.watchModel(); return !canZoom || a.pageZoomFor(d) == prefs.DefaultPageZoom }
			reset := m.Item().KeepOpen().Disabled(resetDisabledFn).Style(s.MinWidth(50)).Style(s.Height(22)).Style(s.PaddingX(6)).Style(s.Radius(a.uiRadius(5.5))).Style(s.Align(s.Center), s.Justify(s.Center)).
				Label(i18n.T("重置为 100%")).Tooltip(a.withKey(i18n.T("重置为 100%"), "zoom-reset"))
			reset.Style(s.Dynamic(func() s.Attr {
				a.watchModel()
				modified := a.pageZoomFor(d) != prefs.DefaultPageZoom
				resetDis := !canZoom || !modified
				switch {
				case modified && pill.RowActive(reset, resetDis):
					return s.Of(s.Background(pal.Accent), s.Cursor(s.CursorPointer))
				case modified:
					return s.Of(s.Background(pal.badgeBg), s.Cursor(s.CursorPointer))
				default:
					return s.Attr{}
				}
			}))
			reset.Children(func() {
				ui.DynamicOn(func() int {
					a.watchModel()
					return pageZoomPercent(a.pageZoomFor(d))
				}, func(pct int) {
					ui.Textf("%d%%", pct).Style(s.FontSize(12), s.FontWeight(600), s.NoWrap(true), s.TextColor(func() s.Color {
						a.watchModel()
						modified := a.pageZoomFor(d) != prefs.DefaultPageZoom
						resetDis := !canZoom || !modified
						switch {
						case !canZoom:
							return pal.Disabled
						case modified && pill.RowActive(reset, resetDis):
							return pal.OnAccent
						case modified:
							return pal.badgeInk
						default:
							return pal.Text.Alpha(0.84)
						}
					}))
				})
			})
			reset.OnClick(func() {
				a.resetPageZoomFor(d)
				a.modelChanged()
			})

			stepBtn(iconPlus, i18n.T("放大页面"), a.withKey(i18n.T("放大页面"), "zoom-in"),
				func() bool { a.watchModel(); return !canZoom || a.pageZoomFor(d) >= prefs.MaxPageZoom },
				func() { a.stepPageZoomFor(d, 1) })
		})
	})
}

// Changing a preference normally rebuilds the strip. Keep the anchor in
// place until the last stepper click, then reconcile the new arrangement.
type displayMenuState struct {
	revision uint64
	zoomed   bool
}

func (a *App) toolbarRevision(d *document) uint64 {
	if d != nil && d.displayMenu != nil {
		return d.displayMenu.revision
	}
	return a.optionsRevision
}

func (a *App) pageDisplayMenu(d *document) func(*editor.PopupMenu) {
	return func(m *editor.PopupMenu) {
		// Submenus are declared with their parent. Release the anchor only
		// when the outer menu closes, including after Left or Escape.
		// Freeze only the layout. An existing percentage pill stays live.
		state := &displayMenuState{revision: a.optionsRevision, zoomed: a.showPageZoomButton(d)}
		d.displayMenu = state
		ui.OnCleanup(func() {
			if d.displayMenu == state {
				d.displayMenu = nil
				a.modelChanged()
			}
		})
		m.Controls(func(parts *ui.MenuParts, panel ui.Element, pill *editor.GlassMenuPanel) {
			t := ui.Current().Theme()
			panel.Style(s.Width(moreMenuWidth))
			a.pageDisplayControls(parts, pill, moreMenuColors(t, a.pageStyle(t.Dark)), d, a.canAdjustPageWidth(d), a.canZoomPage(d))
		})
		if !a.inWindow(d) {
			m.Separator()
			menuItem(m, iconSettings, i18n.T("更多外观设置…")).OnClick(func() { a.openSettings(tabAppearance) })
		}
	}
}

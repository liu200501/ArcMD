package app

import (
	"fmt"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/space"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	moreMenuWidth    float32 = 272
	moreSubMenuWidth float32 = 216
	morePanelRadius          = editor.GlassMenuRadius
	moreRowRadius            = editor.GlassMenuRowRadius
	moreRowHeight            = editor.GlassMenuRowHeight
	// Parent padding (6) + border (1) + visible gap (4) = 11 DIP, as the
	// editor's submenus.
	moreSubMenuOffset float32 = 11
)

func moreSubmenuOpenedLeft(at, self s.Anchor) bool {
	return at == s.AnchorTopStart || at == s.AnchorBottomStart || at == s.AnchorTopLeft || at == s.AnchorBottomLeft ||
		self == s.AnchorTopEnd || self == s.AnchorBottomEnd || self == s.AnchorTopRight || self == s.AnchorBottomRight
}

func moreSubmenuOpenedBottom(at s.Anchor) bool {
	return at == s.AnchorBottomEnd || at == s.AnchorBottomStart || at == s.AnchorBottomLeft || at == s.AnchorBottomRight
}

// styleMorePanel gives the "⋯" menu and its submenus the surface of every
// glass menu. A width > 0 fixes the panel to it; a width <= 0 leaves the
// panel to size itself to its content, which MyGo computes for an AttachTo
// overlay that has no fixed Width, and only floors it at moreSubMenuWidth.
func styleMorePanel(panel ui.Element, width float32, t *ui.Theme, pg editor.Page, drawExtra func(*ui.Painter, ui.Rect)) {
	if width > 0 {
		panel.Style(s.Width(width))
	} else {
		panel.Style(s.MinWidth(moreSubMenuWidth))
	}
	editor.StyleGlassMenuPanel(panel.Style(s.Overflow(s.Scroll)), t, pg, drawExtra)
}

type moreMenuSubKey struct{}

type moreMenuSubState struct {
	openRow int
	subHi   bool
}

// moreMenu renders the top-right "⋯" document quick-control popover:
// a 4-tile view switcher, a page display submenu (kept open for
// live preview), and compact grouped document & application actions.
func (a *App) moreMenu() {
	open := ui.NewSignal(a.moreMenuOpen)
	ui.Watch(open.Get, func(v, _ bool) { a.moreMenuOpen = v; a.modelChanged() })
	m := ui.MenuBase(open)
	m.Trigger.Key("more").KeepFocus()

	trig := m.Trigger
	trig.Style(s.Width(30), s.Height(30)).Style(s.Radius(a.uiRadius(8))).Style(s.Align(s.Center), s.Justify(s.Center)).Style(s.Cursor(s.CursorPointer)).
		Label(i18n.T("更多")).Tooltip(i18n.T("更多"))
	trig.Style(s.Dynamic(func() s.Attr {
		if open.Get() {
			return s.Background(glassTone)
		}
		return s.Hover(s.Background(hoverTone))
	}))
	trig.Children(func() {
		ui.Icon(iconEllipsis).Style(s.FontSize(16), s.TextColor(func() s.Color {
			if open.Get() {
				return s.Palette.Text
			}
			return s.Palette.Text.Alpha(0.72)
		}))
	})

	m.Popup(func(panel ui.Element) {
		t := ui.Current().Theme()
		pg := a.pageStyle(t.Dark)
		pal := moreMenuColors(t, pg)
		docSnap := func() (d *document, noDoc, wb, isPDF, isBook, isMDZ, isDB bool, sp *space.Space) {
			d = a.doc
			if a.updates.whatsNewOpen {
				d = nil
			}
			noDoc = d == nil || d.loadErr != nil
			wb = d != nil && d.isWhiteboard()
			isPDF = d != nil && d.isPDF()
			isBook = d != nil && d.isBook()
			isMDZ = d != nil && d.isMDZ()
			isDB = d != nil && d.isDatabase()
			sp = a.state.ActiveSpace()
			if !noDoc && d.space != nil {
				sp = d.space
			}
			return
		}
		d, noDoc, wb, isPDF, isBook, isMDZ, isDB, sp := docSnap()
		canWidth := a.canAdjustPageWidth(d)
		canZoom := a.canZoomPage(d)
		if a.updates.whatsNewOpen {
			canWidth = true
			canZoom = true
		}

		divider := func() {
			ui.Box().Style(s.Height(1), s.Margin(3, 6), s.Background(pal.Separator), s.NoShrink(true))
		}

		var curPill *editor.GlassMenuPanel
		panelRad := pg.CornerRadius(morePanelRadius)
		rowRad := pg.CornerRadius(moreRowRadius)

		actionRow := func(item ui.Element, icon *ui.SVG, label, shortcut string, disabled, submenu bool, detail ...func() string) ui.Element {
			item.Style(s.Height(moreRowHeight)).Style(s.Padding(0, 10)).Style(s.Radius(rowRad)).
				Style(s.Align(s.Center)).Style(s.Gap(9)).Label(label).Disabled(disabled).Style(s.NoShrink(true))
			if !disabled {
				item.Style(s.Cursor(s.CursorPointer))
			}
			fg, ic, mut := pal.Text, pal.Icon, pal.Muted
			if disabled {
				fg, ic, mut = pal.Disabled, pal.Disabled, pal.Disabled
			} else {
				curPill.Bind(item, pal.Highlight, rowRad)
			}
			pill := curPill
			active := func() bool { return pill.RowActive(item, disabled) }
			item.Children(func() {
				if icon != nil {
					ui.Icon(icon).Style(s.FontSize(14.5), s.TextColor(ic), s.When(active, s.TextColor(pal.OnHighlight)), s.NoShrink(true))
				}
				ui.Text(label).Style(s.FontSize(13), s.TextColor(fg), s.When(active, s.TextColor(pal.OnHighlight)), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				if len(detail) > 0 {
					ui.DynamicOn(detail[0], func(value string) {
						if value != "" {
							ui.Text(value).Style(s.FontSize(12), s.TextColor(mut), s.When(active, s.TextColor(pal.OnHighlightMuted)), s.NoWrap(true), s.NoShrink(true))
						}
					})
				}
				if shortcut != "" {
					ui.Text(shortcut).Style(s.FontSize(11), s.TextColor(mut), s.When(active, s.TextColor(pal.OnHighlightMuted)), s.NoWrap(true), s.NoShrink(true), s.MarginStart(10))
				}
				if submenu {
					ui.Icon(iconChevronRight).Style(s.FontSize(13), s.TextColor(mut), s.When(active, s.TextColor(pal.OnHighlightMuted)), s.NoShrink(true))
				}
			})
			return item
		}

		mainPill := editor.NewGlassMenuPanel(panel, panelRad)
		curPill = mainPill

		styleMorePanel(panel, moreMenuWidth, t, pg, func(pt *ui.Painter, r ui.Rect) {
			mainPill.Paint(pt, r, pal.Highlight)
		})

		// 1. Quick view toggle tiles (single compact 4-column row).
		m.Group(func(row ui.Element) {
			row.Label(i18n.T("视图切换")).Style(s.Gap(5)).Style(s.Padding(0.5, 0)).Style(s.Align(s.Stretch))
			quickTile := func(icon *ui.SVG, shortLabelFn func() string, label, tip string, activeFn, disabledFn func() bool, run func()) {
				checkedSig := ui.NewSignal(ui.Untrack(activeFn))
				ui.Watch(activeFn, func(v, _ bool) { checkedSig.Set(v) })
				tile := m.CheckItem(checkedSig).Style(s.Basis(0), s.Grow(1)).Style(s.MinWidth(0)).Style(s.Height(46)).Style(s.Radius(pg.CornerRadius(9.5))).
					Label(label).Tooltip(tip).Disabled(disabledFn)
				tile.Style(ui.LiveOpacity(func() float32 {
					if disabledFn() {
						return 0.42
					}
					return 1
				}))
				tile.Style(s.Dynamic(func() s.Attr {
					dis := disabledFn()
					act := activeFn()
					hov := mainPill.RowActive(tile, dis)
					switch {
					case dis:
						return s.Of(s.Background(pal.tileBg), s.BorderWidth(1), s.BorderColor(pal.tileBorder))
					case hov && act:
						return s.Of(s.Cursor(s.CursorPointer), s.Background(pal.tileActiveBg), s.BorderWidth(1), s.BorderColor(pal.Accent))
					case hov:
						return s.Of(s.Cursor(s.CursorPointer), s.Background(pal.tileHover), s.BorderWidth(1), s.BorderColor(pal.Accent.Alpha(0.36)))
					case act:
						return s.Of(s.Cursor(s.CursorPointer), s.Background(pal.tileActiveBg), s.BorderWidth(1), s.BorderColor(pal.tileActiveRim))
					default:
						return s.Of(s.Cursor(s.CursorPointer), s.Background(pal.tileBg), s.BorderWidth(1), s.BorderColor(pal.tileBorder))
					}
				}))
				tile.Children(func() {
					ui.Show(func() bool { return activeFn() && !disabledFn() }, func() {
						ui.Box().Style(s.Position(s.Absolute), s.Top(5), s.Right(5), s.Radius(2.5), s.Background(pal.tileDot)).Style(s.Width(4.5), s.Height(4.5)).PassThrough(true)
					})
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(3)).Children(func() {
						colFn := func() s.Color {
							dis := disabledFn()
							act := activeFn()
							hov := mainPill.RowActive(tile, dis)
							switch {
							case dis:
								return pal.Disabled
							case act:
								return pal.tileActiveInk
							case hov:
								return pal.Text
							default:
								return pal.Icon
							}
						}
						txtColFn := func() s.Color {
							dis := disabledFn()
							act := activeFn()
							hov := mainPill.RowActive(tile, dis)
							switch {
							case dis:
								return pal.Disabled
							case act:
								return pal.tileActiveInk
							case hov:
								return pal.Text
							default:
								return pal.Text.Alpha(0.84)
							}
						}
						ui.Icon(icon).Style(s.FontSize(15), s.TextColor(colFn))
						ui.DynamicOn(shortLabelFn, func(shortLabel string) {
							ui.Text(shortLabel).Style(s.FontSize(11), s.TextColor(txtColFn), s.SingleLine(true), s.Dynamic(func() s.Attr {
								if activeFn() && !disabledFn() {
									return s.FontWeight(s.Weight(600))
								}
								return s.FontWeight(s.Weight(500))
							}))
						})
					})
				})
				tile.OnClick(func() {
					run()
					a.modelChanged()
				})
			}

			quickTile(iconMaximize2, func() string { return i18n.T("专注") }, i18n.T("专注模式"), a.withKey(i18n.T("专注模式"), "focus"),
				func() bool { a.watchModel(); return a.focus },
				func() bool { return false },
				a.toggleFocus)
			quickTile(iconAlignJustify, func() string { return i18n.T("目录") }, i18n.T("目录"), a.withKey(i18n.T("目录"), "outline"),
				func() bool { a.watchModel(); return a.outlineOpen() },
				func() bool {
					a.watchModel()
					if a.updates.whatsNewOpen {
						return false
					}
					dd, nd, w, _, _, mz, db, _ := docSnap()
					return nd || dd.source || w || db || (mz && !dd.mdz.hasActivePage())
				},
				a.toggleOutline)

			sourceMode := i18n.T("Markdown 源码模式")
			if d != nil && d.source {
				sourceMode = i18n.T("返回富文本编辑")
			}
			quickTile(iconCode, func() string {
				a.watchModel()
				if dd, _, _, _, _, _, _, _ := docSnap(); dd != nil && dd.source {
					return i18n.T("富文本")
				}
				return i18n.T("源码")
			}, sourceMode, a.withKey(sourceMode, "source"),
				func() bool { a.watchModel(); dd, _, _, _, _, _, _, _ := docSnap(); return dd != nil && dd.source },
				func() bool {
					a.watchModel()
					_, nd, w, pdf, bk, mz, db, _ := docSnap()
					return nd || w || pdf || bk || mz || db
				},
				a.toggleSource)
			quickTile(iconMindMap, func() string { return i18n.T("导图") }, i18n.T("思维导图"), a.withKey(i18n.T("思维导图"), "mindmap"),
				func() bool { a.watchModel(); dd, nd, _, _, _, _, _, _ := docSnap(); return !nd && dd.mindMap != nil },
				func() bool {
					a.watchModel()
					dd, nd, w, pdf, bk, mz, db, _ := docSnap()
					return nd || w || pdf || bk || mz || db || dd.source
				},
				func() {
					dd, _, _, _, _, _, _, _ := docSnap()
					a.toggleDocumentMap(dd)
				})
		})

		divider()

		withSubmenuPanel := func(parentTrigger ui.Element, subPanel ui.Element, width float32, build func()) {
			savedPill := curPill
			subPill := editor.NewGlassMenuPanel(subPanel, panelRad)
			curPill = subPill
			ui.OnCleanup(savedPill.OpenSubmenu(parentTrigger))
			defer func() {
				curPill = savedPill
			}()
			styleMorePanel(subPanel, width, t, pg, func(pt *ui.Painter, r ui.Rect) {
				subPill.Paint(pt, r, pal.Highlight)
			})
			build()
		}

		display := m.Submenu()
		actionRow(display.Trigger, iconProportions, i18n.T("页面显示"), "", !canWidth && !canZoom, true, func() string {
			a.watchModel()
			if z := a.pageZoomFor(d); canZoom && z != prefs.DefaultPageZoom {
				return fmt.Sprintf("%d%%", pageZoomPercent(z))
			}
			return ""
		})
		display.Popup(func(subPanel ui.Element) {
			withSubmenuPanel(display.Trigger, subPanel, moreMenuWidth, func() {
				a.pageDisplayControls(display, curPill, pal, d, canWidth, canZoom)
				divider()
				actionRow(display.Item(), iconSettings, i18n.T("更多外观设置…"), "", false, false).OnClick(func() { a.openSettings(tabAppearance) })
			})
		}, ui.Placement{Side: ui.SideRight, Offset: moreSubMenuOffset, EdgeMargin: 12})

		{
			splitRow := actionRow(m.Item(), iconColumns2, i18n.T("添加分屏"), a.firstKey("split-add"), noDoc || a.split != nil && len(a.split.panes) >= splitLimit, false)
			splitRow.OnClick(func() {
				a.addSplitPane()
			})
		}
		divider()
		if !noDoc && !wb && !isPDF && !isBook && !isMDZ && !isDB && d.mindMap == nil && !d.ed.ReadOnly {
			actionRow(m.Item(), iconSearch, i18n.T("查找和替换"), a.keyLabel("replace"), false, false).OnClick(func() {
				a.openDocumentFind(d, true)
			})
		}
		if !noDoc && d.supportsComments() {
			cmtRow := actionRow(m.Item(), iconMessageSquareText, i18n.T("批注…"), a.firstKey("comments"), false, false)
			cmtRow.OnClick(func() {
				a.toggleCommentsPanel()
			})
		}
		{
			histRow := actionRow(m.Item(), iconHistory, i18n.T("版本历史…"), a.firstKey("history"), noDoc || isPDF || isBook || isMDZ, false)
			histRow.OnClick(func() {
				a.openVersions()
			})
		}
		divider()
		exportMenu := m.Submenu()
		actionRow(exportMenu.Trigger, iconUpload, i18n.T("导出"), "", noDoc || isPDF || isBook || isMDZ, true)
		exportMenu.Popup(func(subPanel ui.Element) {
			withSubmenuPanel(exportMenu.Trigger, subPanel, 0, func() {
				switch {
				case wb:
					{
						r := actionRow(exportMenu.Item(), iconImage, i18n.T("导出 PNG 图片"), "", noDoc, false)
						r.OnClick(func() {
							a.exportWhiteboardPNG(d)
						})
					}
					{
						r := actionRow(exportMenu.Item(), iconCopy, i18n.T("复制为 PNG 图片"), "", noDoc, false)
						r.OnClick(func() {
							a.copyWhiteboardPNG(d)
						})
					}
					divider()
					{
						r := actionRow(exportMenu.Item(), iconWhiteboard, i18n.T("导出 SVG 文件"), "", noDoc, false)
						r.OnClick(func() {
							a.exportWhiteboardSVG(d)
						})
					}
					{
						r := actionRow(exportMenu.Item(), iconFilePDF, i18n.T("导出 PDF"), a.firstKey("export-pdf"), noDoc, false)
						r.OnClick(func() {
							a.exportPDF()
						})
					}
				case isDB:
					{
						r := actionRow(exportMenu.Item(), iconDatabase, i18n.T("导出 CSV 文件"), "", noDoc, false)
						r.OnClick(func() {
							_, _ = a.exportDatabaseCSV(d)
						})
					}
				default:
					mdDisabled := noDoc || isPDF || isBook || isMDZ || isDB
					{
						r := actionRow(exportMenu.Item(), iconFilePDF, i18n.T("导出 PDF"), a.firstKey("export-pdf"), mdDisabled, false)
						r.OnClick(func() {
							a.exportPDF()
						})
					}
					{
						r := actionRow(exportMenu.Item(), iconFileType, i18n.T("导出 Word (.docx)"), "", mdDisabled, false)
						r.OnClick(func() {
							a.exportDOCX()
						})
					}
					divider()
					{
						r := actionRow(exportMenu.Item(), iconImage, i18n.T("导出长图片…"), "", mdDisabled, false)
						r.OnClick(func() {
							a.openLongImageExport()
						})
					}
					{
						r := actionRow(exportMenu.Item(), iconCopy, i18n.T("复制为长图片"), "", mdDisabled, false)
						r.OnClick(func() {
							a.copyLongImage()
						})
					}
					divider()
					{
						r := actionRow(exportMenu.Item(), iconFileCode, i18n.T("导出 HTML 网页"), "", mdDisabled, false)
						r.OnClick(func() {
							a.exportHTML()
						})
					}
					{
						r := actionRow(exportMenu.Item(), iconFile, i18n.T("导出 Markdown 文件"), "", mdDisabled, false)
						r.OnClick(func() {
							a.exportMarkdown()
						})
					}
					{
						r := actionRow(exportMenu.Item(), iconFileArchive, i18n.T("导出 MDZip (.mdz)"), "", mdDisabled, false)
						r.OnClick(func() {
							a.exportMDZ()
						})
					}
				}
			})
		}, ui.Placement{Side: ui.SideRight, Offset: moreSubMenuOffset, EdgeMargin: 12})

		importMenu := m.Submenu()
		actionRow(importMenu.Trigger, iconDownload, i18n.T("导入数据"), "", sp == nil || sp.IsExternal(), true)
		importMenu.Popup(func(subPanel ui.Element) {
			withSubmenuPanel(importMenu.Trigger, subPanel, 0, func() {
				{
					r := actionRow(importMenu.Item(), iconLink, i18n.T("从网页链接导入…"), "", false, false)
					r.OnClick(func() {
						a.openWebClipModal(a.currentDir(), "")
					})
				}
				divider()
				{
					r := actionRow(importMenu.Item(), iconFolder, i18n.T("导入文件夹…"), "", false, false)
					r.OnClick(func() {
						a.pickAndImportFolder()
					})
				}
				{
					r := actionRow(importMenu.Item(), iconFolderOpen, i18n.T("打开文件夹作为空间…"), "", false, false)
					r.OnClick(func() {
						a.openFolderAsSpace()
					})
				}
				divider()
				{
					r := actionRow(importMenu.Item(), iconDatabase, i18n.T("从 CSV 导入数据库…"), "", false, false)
					r.OnClick(func() {
						a.pickAndImportCSV(nil)
					})
				}
				if isDB {
					{
						r := actionRow(importMenu.Item(), iconDatabase, i18n.T("向当前数据库导入 CSV…"), "", false, false)
						r.OnClick(func() {
							a.pickAndImportCSV(d)
						})
					}
				}
				divider()
				{
					r := actionRow(importMenu.Item(), iconFileArchive, i18n.T("从 Notion 导出导入 (ZIP)…"), "", false, false)
					r.OnClick(func() {
						a.pickAndImportNotionZIP()
					})
				}
				{
					r := actionRow(importMenu.Item(), iconFolder, i18n.T("从 Notion 导出导入 (文件夹)…"), "", false, false)
					r.OnClick(func() {
						a.pickAndImportNotionFolder()
					})
				}
			})
		}, ui.Placement{Side: ui.SideRight, Offset: moreSubMenuOffset, EdgeMargin: 12})

		{
			printRow := actionRow(m.Item(), iconPrinter, i18n.T("打印…"), "", noDoc || isBook || isMDZ || isDB, false)
			printRow.OnClick(func() {
				a.printDoc()
			})
		}

		{
			revealRow := actionRow(m.Item(), iconFolderOpen, i18n.RevealDocumentInFileManager(), a.firstKey("reveal"), noDoc, false)
			revealRow.OnClick(func() {
				a.revealDocument(d)
			})
		}

		divider()

		// App-wide destinations.
		{
			libRow := actionRow(m.Item(), iconSpaces, i18n.T("资料库"), a.firstKey("library"), false, false)
			libRow.OnClick(func() {
				a.toggleLibrary()
			})
		}
		{
			actionRow(m.Item(), iconSliders, i18n.T("自定义工具栏…"), "", false, false).OnClick(a.openCustomToolbar)
			setRow := actionRow(m.Item(), iconSettings, i18n.T("设置…"), a.firstKey("settings"), false, false)
			setRow.OnClick(func() {
				a.openSettings(tabGeneral)
			})
		}
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 6, EdgeMargin: 12})
}

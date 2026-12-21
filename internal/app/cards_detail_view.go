package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/cards"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/uiscroll"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// libraryCardDetailShell keeps the right-side card preview container mounted
// across card switches so the 140ms slide-in runs only when opening the panel,
// never when jumping from one card to another.
func (a *App) libraryCardDetailShell(t *ui.Theme, width float32, children func()) {
	ink := libraryInk(t)
	panel := ui.Column().Key("card-detail-panel").
		Style(style.Width(width), style.NoShrink(true), style.Radius(14), style.Background(cardSurfaceFill(t, false)), style.BorderWidth(1), style.BorderColor(ink.Alpha(0.1)), style.Padding(16, 16), style.Gap(10), style.Overflow(style.Clip)).
		Style(style.Enter(style.X(16), style.Opacity(0)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond, Ease: ui.EaseOut}, Pose: true, Opacity: true}))
	panel.Children(children)
}

// libraryCardDetailContent renders the Library's right-side card preview body.
// Both read-only preview and inline quick edit share the exact same layout
// geometry, cover stage, and native rich-text editor (editor.View) so toggling
// between read-only and quick edit causes zero layout shift or height shrinkage.
func (a *App) libraryCardDetailContent(t *ui.Theme, c cards.Card, width float32) {
	ink := libraryInk(t)
	accInk := accentInk(t)
	key := cardSelectionKey(c)
	quickEditing := a.cardUI.detailEditing && a.cardUI.detailEditKey == key
	coverMoving := a.cardUI.detailCoverMoving && a.cardUI.detailCoverKey == key

	panel := ui.Column().Key("card-detail-inner").Style(style.Grow(1), style.MinHeight(0), style.Gap(10))

	panel.Children(func() {
		if quickEditing {
			ui.Shortcut(ui.Cmd, ui.KeyEnter, func() {
				a.exitCardQuickEdit(true)
			})
		}

		// Header: kind badge + top-right icon actions (copy / cancel, quick-edit/read-only toggle, close).
		ui.Row().Style(style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
			cardKindBadgePill(t, c.Kind, true)
			ui.Spacer()

			if quickEditing {
				cancelIconBtn := ui.ButtonBase().Key("card-detail-quick-cancel").
					Style(style.Width(26), style.Height(26), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
					Style(style.Hover(style.Background(ink.Alpha(0.08)))).
					Label(i18n.T("放弃修改")).Tooltip(i18n.T("放弃修改并切回只读 (Esc)"))
				cancelIconBtn.Children(func() {
					ui.Icon(iconRotateCcw).Style(style.FontSize(13), style.TextColor(ink.Alpha(0.65)))
				})
				cancelIconBtn.OnClick(func() {
					a.exitCardQuickEdit(false)
				})
			} else {
				copyIconBtn := ui.ButtonBase().Key("card-detail-quick-copy").
					Style(style.Width(26), style.Height(26), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
					Style(style.Hover(style.Background(ink.Alpha(0.08)))).
					Label(i18n.T("复制卡片内容")).Tooltip(i18n.T("复制卡片内容"))
				copyIconBtn.Children(func() {
					ui.Icon(iconCopy).Style(style.FontSize(13.5), style.TextColor(ink.Alpha(0.65)))
				})
				copyIconBtn.OnClick(func() {
					ui.Current().WriteClipboard(c.Body)
					a.notify("已复制卡片内容")
				})
			}

			// Quick-edit / read-only mode toggle icon button.
			toggleIcon := iconPencil
			toggleLabel := i18n.T("快速编辑")
			toggleTip := i18n.T("切换到快速编辑模式")
			if quickEditing {
				toggleIcon = iconEye
				toggleLabel = i18n.T("只读模式")
				toggleTip = i18n.T("保存并切换回只读模式")
			}
			modeBtn := ui.ButtonBase().Key("card-detail-quick-edit").
				Style(style.Width(26), style.Height(26), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
				Label(toggleLabel).Tooltip(toggleTip)
			if quickEditing {
				modeBtn.Style(style.Background(accInk.Alpha(0.16)), style.Hover(style.Background(accInk.Alpha(0.24))))
			} else {
				modeBtn.Style(style.Hover(style.Background(ink.Alpha(0.08))))
			}
			modeBtn.Children(func() {
				icCol := ink.Alpha(0.72)
				if quickEditing {
					icCol = accInk
				}
				ui.Icon(toggleIcon).Style(style.FontSize(13.5), style.TextColor(icCol))
			})
			modeBtn.OnClick(func() {
				if quickEditing {
					a.exitCardQuickEdit(true)
				} else {
					a.enterCardQuickEdit(c)
				}
			})

			closeBtn := ui.ButtonBase().Key("card-detail-close").Style(style.Width(26), style.Height(26), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
				Style(style.Hover(style.Background(ink.Alpha(0.08)))).Label(i18n.T("关闭详情"))
			closeBtn.Children(func() {
				ui.Icon(iconX).Style(style.FontSize(14), style.TextColor(ink.Alpha(0.6)))
			})
			closeBtn.OnClick(func() {
				if !a.canLeaveCardEdit() {
					return
				}
				a.cardUI.detailCoverMoving = false
				a.cardUI.detailOpen = false
				a.clearCardDetailEditor()
				a.modelChanged()
			})
		})

		// Title slot: identical height & typography in read-only and quick-edit modes so nothing jumps.
		ui.Box().Key("card-detail-title-slot").Style(style.MinHeight(30), style.NoShrink(true), style.Justify(style.Center)).Children(func() {
			if quickEditing {
				tInp := a.textInput(&a.cardUI.detailEditTitle).
					Placeholder(i18n.T("卡片标题")).
					Key("card-quick-title").
					Style(style.Height(30), style.Radius(7), style.Padding(0, 6), style.FontSize(16), style.FontWeight(style.Semibold), style.TextColor(ink.Alpha(0.95)), style.Background(field(t)), style.BorderWidth(1), style.BorderColor(t.Accent.Alpha(0.38)))
				a.glassInput(tInp)
			} else {
				ui.Text(c.Title).Style(style.FontSize(16), style.FontWeight(style.Semibold), style.TextColor(ink.Alpha(0.95)), style.LineHeight(1.38), style.Padding(2, 2)).Selectable()
			}
		})

		// Cover stage stays completely fixed in place across read-only and quick-edit modes.
		coverShown := false
		if c.CoverImage != "" {
			res := a.cardImageResource(c, c.CoverImage, true)
			if res.Bitmap != nil {
				coverShown = true
				contain := c.IsCoverContain() && !coverMoving
				coverH := cardCoverDisplayHeight(res.Bitmap, max(180, width-32), 180, contain)
				ui.Column().Key("card-detail-cover-wrap").Style(style.Gap(6), style.NoShrink(true)).Children(func() {
					imgBox := ui.Box().Key("card-detail-cover").
						Style(style.Height(coverH), style.AlignSelf(style.Stretch), style.Radius(10), style.Overflow(style.Clip), style.Background(ink.Alpha(0.05)))
					if quickEditing {
						imgBox.Draw(func(p *ui.Painter, r ui.Rect) {
							editor.PaintCardCover(p, res.Bitmap, r, 10, c.IsCoverContain(), c.CoverX, c.CoverY)
						})
						return
					}
					a.cardCoverStage(imgBox, res.Bitmap, c, coverMoving, false, &a.cardUI.detailCoverX, &a.cardUI.detailCoverY, func(moving bool) {
						a.cardUI.detailCoverMoving = moving
						a.cardUI.detailCoverKey = key
						a.modelChanged()
					})

					// Multi-image quick cover switcher directly in the detail column.
					if imgs := cards.AllImages(c.Body); len(imgs) >= 2 {
						ui.Row().Key("card-detail-cover-thumbs").Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							ui.Text(i18n.T("封面")).Style(style.FontSize(11), style.TextColor(ink.Alpha(0.5)), style.NoShrink(true))
							uiscroll.Wrap(
								"card-detail-cover-thumbs-scroll",
								uiscroll.Options{Horizontal: true},
								[]style.Attr{style.Height(38), style.Grow(1), style.MinWidth(0)},
								nil,
								func() {
									ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
										for i, imgURL := range imgs {
											idx := i
											u := imgURL
											active := c.CoverImage == u
											ires := a.cardImageResource(c, u, true)
											th := ui.ButtonBase().Key(fmt.Sprintf("card-detail-cover-pick:%d", idx)).
												Style(style.Width(42), style.Height(28), style.Radius(5), style.Overflow(style.Clip), style.Background(ink.Alpha(0.06)), style.BorderWidth(1.5), style.BorderColor(cardSurfaceBorder(t, active)), style.Cursor(style.CursorPointer), style.NoShrink(true)).
												FocusRingOffset(-1.5).
												Label(fmt.Sprintf(i18n.T("设为封面 %d"), idx+1))
											th.Draw(func(p *ui.Painter, r ui.Rect) {
												if ires.Bitmap != nil {
													p.Clip(r, 4, func() { p.Image(ires.Bitmap, r, ui.Cover) })
												}
											})
											th.OnClick(func() {
												if !active {
													a.saveCardCoverSettings(c, u, c.CoverFit, 0, 0)
												}
											})
										}
									})
								},
							)
						})
					}
				})
			}
		}

		// Body area: reuses the document rich-text editor (editor.View) directly
		// so read-only viewing (with full selection/copy, formulas, lists, code)
		// and inline quick editing occupy the exact same box with zero jitter.
		ed := a.ensureCardDetailEditor(c, coverShown)
		edTheme := *t
		edTheme.Background = style.Transparent
		edTheme.Text = ink.Alpha(0.9)
		edTheme.TextMuted = ink.Alpha(0.56)
		edTheme.ScrollbarStyle = uiscroll.StyleFor(t.Accent, ink, t.Dark, false)

		bodyBox := ui.Column().Key("card-detail-editor-wrap").Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Radius(8), style.Overflow(style.Clip))
		if quickEditing {
			bodyBox.Style(style.Background(field(t).Alpha(0.55)), style.BorderWidth(1), style.BorderColor(t.Accent.Alpha(0.32)))
		}
		bodyBox.Children(func() {
			edOpts := editor.Options{
				Width:              max(160, width-34),
				Theme:              &edTheme,
				Page:               pageStyle(t.Dark),
				FontSize:           13.5,
				LineHeight:         1.58,
				FontFamily:         a.prefs.BodyBaseFamily(),
				LatinFontFamily:    a.prefs.BodyLatinFamily(),
				CodeFontFamily:     a.prefs.CodeFamily(),
				FontRevision:       a.fonts.revision,
				FullWidth:          true,
				CompactMargins:     true,
				HideHeader:         true,
				HideFrontmatter:    true,
				HideReadOnlyNotice: true,
				DisableFind:        true,
				ShowWordBadge:      false,
				LoadImage: func(url string) editor.ImageResource {
					return a.cardImageResource(c, url, true)
				},
				Footer: func() {
					a.cardDetailMetadataFooter(t, c, ink, quickEditing)
				},
			}
			editor.View(ed, edOpts)
		})

		// Action footer buttons.
		ui.Column().Style(style.Gap(8), style.NoShrink(true)).Children(func() {
			insertBtn := a.button("card-detail-insert", i18n.T("插入到当前文章"), sbtnPrimary, cardTargetEditor(a.doc) == nil)
			insertBtn.Style(style.AlignSelf(style.Stretch))
			insertBtn.OnClick(func() {
				if !a.canLeaveCardEdit() {
					return
				}
				a.closeLibrary()
				a.insertCardIntoActiveDoc(c, false)
			})
			ui.Row().Style(style.Gap(6)).Children(func() {
				editBtn := a.button("card-detail-edit", i18n.T("编辑"), sbtnSecondary, false)
				editBtn.Style(style.Grow(1))
				editBtn.OnClick(func() {
					a.openCardModal(c, false)
				})

				copyBtn := a.button("card-detail-copy", i18n.T("复制"), sbtnSecondary, false)
				copyBtn.Style(style.Grow(1))
				copyBtn.OnClick(func() {
					body := c.Body
					if quickEditing {
						body = a.detailEditedBody(c)
					}
					ui.Current().WriteClipboard(body)
					a.notify("已复制卡片内容")
				})

				delBtn := a.button("card-detail-del", i18n.T("删除"), sbtnDanger, false)
				delBtn.OnClick(func() { a.requestDeleteCard(c) })
			})
		})
	})
}

func (a *App) cardDetailMetadataFooter(t *ui.Theme, c cards.Card, ink style.Color, quickEditing bool) {
	accInk := accentInk(t)
	ui.Column().Style(style.Gap(8), style.Padding(6, 2, 4, 2)).Children(func() {
		if quickEditing {
			ui.Text(i18n.T("⌘↩ 保存并切回只读 · Esc 取消")).Style(style.FontSize(11), style.TextColor(accInk))
		}
		if len(c.Tags) > 0 {
			ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
				for _, tag := range c.Tags {
					ui.Box().Style(style.Padding(2, 8), style.Radius(10), style.Background(ink.Alpha(0.07))).Children(func() {
						ui.Text("#"+tag).Style(style.FontSize(11.5), style.TextColor(ink.Alpha(0.76)))
					})
				}
			})
		}

		if !c.Source.Empty() {
			srcCard := ui.ButtonBase().Key("card-detail-src").
				Style(style.Padding(10, 12), style.Radius(10), style.Background(ink.Alpha(0.05)), style.Hover(style.Background(ink.Alpha(0.09))), style.Cursor(style.CursorPointer), style.AlignSelf(style.Stretch), style.Align(style.Start), style.Justify(style.Start)).
				Label(i18n.T("打开出处"))
			srcCard.Children(func() {
				ui.Column().Style(style.Gap(3)).Children(func() {
					ui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						ui.Icon(cardSourceIcon(c.Source.Kind)).Style(style.FontSize(13), style.TextColor(accInk))
						ui.Text(i18n.T("来源")).Style(style.FontSize(11), style.FontWeight(style.Semibold), style.TextColor(ink.Alpha(0.68)))
					})
					ui.Text(c.Source.DisplayLabel()).Style(style.FontSize(12.5), style.TextColor(accInk), style.MaxLines(2))
					if c.Source.Locator != "" {
						locDisp := cardSourceLocatorBadge(c.Source.Locator)
						if locDisp == "" {
							locDisp = c.Source.Locator
						}
						ui.Text(locDisp).Style(style.FontSize(11), style.TextColor(ink.Alpha(0.62)), style.SingleLine(true))
					}
				})
			})
			srcCard.OnClick(func() {
				a.openCardSource(c)
			})
		}

		if !c.Created.IsZero() {
			ui.Text(i18n.T("创建于 ")+c.Created.Format("2006-01-02 15:04")).Style(style.FontSize(11), style.TextColor(ink.Alpha(0.60)))
		}
		// Expose full formula Markdown source for accessibility when formulas are present.
		if !quickEditing && strings.Contains(c.Body, "$") {
			ui.Box().Style(style.Height(0), style.Overflow(style.Clip)).Role(ui.RoleText).Label(strings.TrimSpace(c.Body))
		}
	})
}

// cardPickerDetailPanel renders the interactive card detail column inside the
// Insert Knowledge Card picker. Because the modal viewport is shorter than the
// full Library pane, only the compact kind/action header stays pinned while the
// title, cover image, interactive rich-text body (supporting mouse text
// selection/copy and inline quick edit), and metadata footer scroll together
// inside a single editor.View scroll container.
func (a *App) cardPickerDetailPanel(t *ui.Theme, c cards.Card, width float32) {
	ink := libraryInk(t)
	accInk := accentInk(t)
	key := cardSelectionKey(c)
	quickEditing := a.cardPicker.detailEditing && a.cardPicker.detailEditKey == key

	panel := ui.Column().Key("card-picker-detail-panel").
		Style(
			style.Width(width), style.NoShrink(true), style.Radius(14),
			style.Background(cardSurfaceFill(t, false)),
			style.BorderWidth(1), style.BorderColor(ink.Alpha(0.1)),
			style.Padding(14, 14), style.Gap(10), style.Overflow(style.Clip),
		).
		Label(i18n.T("卡片预览"))

	panel.Children(func() {
		if quickEditing {
			ui.Shortcut(ui.Cmd, ui.KeyEnter, func() {
				a.exitPickerCardQuickEdit(true)
			})
			ui.Shortcut(0, ui.KeyEscape, func() {
				a.exitPickerCardQuickEdit(false)
			})
		}

		// Pinned top header: kind badge + optional space label + copy/cancel + quick-edit toggle.
		ui.Row().Style(style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
			cardKindBadgePill(t, c.Kind, true)
			ui.Spacer()
			if !quickEditing && c.SpaceName != "" {
				ui.Text(c.SpaceName).Style(style.FontSize(11.5), style.TextColor(ink.Alpha(0.66)), style.SingleLine(true))
			}

			if quickEditing {
				cancelIconBtn := ui.ButtonBase().Key("card-picker-quick-cancel").
					Style(style.Width(26), style.Height(26), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
					Style(style.Hover(style.Background(ink.Alpha(0.08)))).
					Label(i18n.T("放弃修改")).Tooltip(i18n.T("放弃修改并切回只读 (Esc)"))
				cancelIconBtn.Children(func() {
					ui.Icon(iconRotateCcw).Style(style.FontSize(13), style.TextColor(ink.Alpha(0.68)))
				})
				cancelIconBtn.OnClick(func() {
					a.exitPickerCardQuickEdit(false)
				})
			} else {
				copyIconBtn := ui.ButtonBase().KeepFocus().Key("card-picker-copy").
					Style(style.Width(26), style.Height(26), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
					Style(style.Hover(style.Background(ink.Alpha(0.08)))).
					Label(i18n.T("复制卡片内容")).Tooltip(i18n.T("复制卡片内容"))
				copyIconBtn.Children(func() {
					ui.Icon(iconCopy).Style(style.FontSize(13.5), style.TextColor(ink.Alpha(0.72)))
				})
				copyIconBtn.OnClick(func() {
					ui.Current().WriteClipboard(c.Body)
					a.notify("已复制卡片内容")
				})
			}

			toggleIcon := iconPencil
			toggleLabel := i18n.T("快速编辑")
			toggleTip := i18n.T("切换到快速编辑模式")
			if quickEditing {
				toggleIcon = iconEye
				toggleLabel = i18n.T("只读模式")
				toggleTip = i18n.T("保存并切换回只读模式")
			}
			modeBtn := ui.ButtonBase().Key("card-picker-quick-edit").
				Style(style.Width(26), style.Height(26), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
				Label(toggleLabel).Tooltip(toggleTip)
			if quickEditing {
				modeBtn.Style(style.Background(accInk.Alpha(0.16)), style.Hover(style.Background(accInk.Alpha(0.24))))
			} else {
				modeBtn.Style(style.Hover(style.Background(ink.Alpha(0.08))))
			}
			modeBtn.Children(func() {
				icCol := ink.Alpha(0.72)
				if quickEditing {
					icCol = accInk
				}
				ui.Icon(toggleIcon).Style(style.FontSize(13.5), style.TextColor(icCol))
			})
			modeBtn.OnClick(func() {
				if quickEditing {
					a.exitPickerCardQuickEdit(true)
				} else {
					a.enterPickerCardQuickEdit(c)
				}
			})
		})

		coverShown := false
		var coverRes editor.ImageResource
		if c.CoverImage != "" {
			coverRes = a.cardImageResource(c, c.CoverImage, true)
			coverShown = coverRes.Bitmap != nil
		}

		// Unified scrollable interactive rich-text view: Header (title + cover) +
		// selectable/editable Body + Metadata Footer scroll together seamlessly.
		ed := a.ensureCardPickerEditor(c, coverShown)
		edTheme := *t
		edTheme.Background = style.Transparent
		edTheme.Text = ink.Alpha(0.92)
		edTheme.TextMuted = ink.Alpha(0.60)
		edTheme.ScrollbarStyle = uiscroll.StyleFor(t.Accent, ink, t.Dark, false)

		bodyBox := ui.Column().Key("card-picker-editor-wrap").Label(i18n.T("卡片预览滚动区")).
			Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Radius(8), style.Overflow(style.Clip))
		if quickEditing {
			bodyBox.Style(style.Background(field(t).Alpha(0.55)), style.BorderWidth(1), style.BorderColor(t.Accent.Alpha(0.32)))
		}
		bodyBox.Children(func() {
			edOpts := editor.Options{
				Width:              max(160, width-30),
				Theme:              &edTheme,
				Page:               pageStyle(t.Dark),
				FontSize:           13.5,
				LineHeight:         1.58,
				FontFamily:         a.prefs.BodyBaseFamily(),
				LatinFontFamily:    a.prefs.BodyLatinFamily(),
				CodeFontFamily:     a.prefs.CodeFamily(),
				FontRevision:       a.fonts.revision,
				FullWidth:          true,
				CompactMargins:     true,
				HideHeader:         true,
				HideFrontmatter:    true,
				HideReadOnlyNotice: true,
				DisableFind:        true,
				ShowWordBadge:      false,
				LoadImage: func(url string) editor.ImageResource {
					return a.cardImageResource(c, url, true)
				},
				Header: func() {
					ui.Column().Style(style.Gap(10)).Children(func() {
						ui.Box().Key("card-picker-title-slot").Style(style.MinHeight(30), style.NoShrink(true), style.Justify(style.Center)).Children(func() {
							if quickEditing {
								tInp := a.textInput(&a.cardPicker.detailEditTitle).
									Placeholder(i18n.T("卡片标题")).
									Key("card-picker-quick-title").
									Style(style.Height(30), style.Radius(7), style.Padding(0, 6), style.FontSize(16), style.FontWeight(style.Semibold), style.TextColor(ink.Alpha(0.95)), style.Background(field(t)), style.BorderWidth(1), style.BorderColor(t.Accent.Alpha(0.38)))
								a.glassInput(tInp)
							} else {
								ui.Text(c.Title).Style(style.FontSize(16), style.FontWeight(style.Semibold), style.TextColor(ink.Alpha(0.95)), style.LineHeight(1.38), style.Padding(2, 0)).Selectable()
							}
						})
						if coverShown && coverRes.Bitmap != nil {
							coverH := cardCoverDisplayHeight(coverRes.Bitmap, max(180, width-32-uiscroll.Gutter), 160, c.IsCoverContain())
							ui.Box().Key("card-picker-cover:"+key).
								Style(style.Height(coverH), style.NoShrink(true), style.AlignSelf(style.Stretch), style.Radius(10), style.Overflow(style.Clip), style.Background(ink.Alpha(0.05))).
								Draw(func(p *ui.Painter, r ui.Rect) {
									editor.PaintCardCover(p, coverRes.Bitmap, r, 10, c.IsCoverContain(), c.CoverX, c.CoverY)
								})
						}
					})
				},
				Footer: func() {
					a.cardDetailMetadataFooter(t, c, ink, quickEditing)
				},
			}
			editor.View(ed, edOpts)
		})
	})
}

// Each occurrence owns its unsaved crop. Only a confirmed change updates the
// shared Markdown card, so canceling cannot affect other open documents.
func (a *App) embeddedCardCover(d *document, ref string, cover ui.Element, bitmap *ui.Bitmap) {
	c, ok := a.resolveCardByRef(d, ref)
	if !ok || c.ParseError != "" {
		return
	}
	sp := a.state.Get(c.SpaceID)
	if sp == nil || sp.IsExternal() {
		return
	}
	moving := ui.NewSignal(false)
	x, y := c.CoverX, c.CoverY
	cover.Children(func() {
		ui.DynamicOn(moving.Get, func(active bool) {
			stage := ui.Box().Key("embedded-cover-stage").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Bottom(0))
			a.cardCoverStage(stage, bitmap, c, active, true, &x, &y, moving.Set)
		})
	})
}

// The document already paints the saved cover. Its overlay only paints the
// live preview during a drag. The library uses the same gestures and actions.
func (a *App) cardCoverStage(imgBox ui.Element, bitmap *ui.Bitmap, c cards.Card, coverMoving, embedded bool, x, y *float64, setMoving func(bool)) {
	if coverMoving {
		imgBox.Style(style.Cursor(style.CursorGrab), style.Pressed(style.Cursor(style.CursorGrabbing)), style.BorderWidth(1.5), style.BorderColor(style.Palette.Accent.Alpha(0.85)))
		attachCardCoverDrag(
			imgBox,
			nil,
			func() *ui.Bitmap { return bitmap },
			func() (float64, float64) { return *x, *y },
			func(fx, fy float64) { *x, *y = fx, fy },
			nil,
		)
	}
	coverOver := hoverState(imgBox)
	if !embedded || coverMoving {
		imgBox.Draw(func(p *ui.Painter, r ui.Rect) {
			fx, fy := c.CoverX, c.CoverY
			if coverMoving {
				fx, fy = *x, *y
			}
			radius := float32(10)
			if embedded {
				radius = 0
			}
			editor.PaintCardCover(p, bitmap, r, radius, c.IsCoverContain() && !coverMoving, fx, fy)
		})
	}
	imgBox.Children(func() {
		if coverMoving {
			ui.Row().Style(style.Position(style.Absolute), style.Left(8), style.Top(8), style.Height(22), style.Padding(0, 8), style.Radius(11), style.Align(style.Center), style.Gap(4), style.Background(black.Alpha(0.6))).Children(func() {
				ui.Icon(iconMove).Style(style.FontSize(11), style.TextColor(white))
				ui.Text(i18n.T("拖动调整封面位置")).Style(style.FontSize(10.5), style.TextColor(white), style.NoWrap(true))
			})
			ui.Row().Style(style.Position(style.Absolute), style.Right(8), style.Bottom(8), style.Gap(5)).Children(func() {
				pill := func(btnKey, label string, accent bool, onClick func()) {
					bg := black.Alpha(0.62)
					if accent {
						bg = accentFill(a.look)
					}
					b := ui.ButtonBase().Key(btnKey).
						Style(style.Height(24), style.Padding(0, 8), style.Radius(6), style.Align(style.Center), style.Background(bg), style.Cursor(style.CursorPointer)).Label(label)
					b.Children(func() {
						ui.Text(label).Style(style.FontSize(11), style.FontWeight(style.Medium), style.TextColor(white), style.NoWrap(true))
					})
					b.OnClick(onClick)
				}
				pill("card-detail-cover-reset", i18n.T("居中"), false, func() {
					*x, *y = 0, 0
					imgBox.Repaint()
				})
				pill("card-detail-cover-cancel", i18n.T("取消"), false, func() {
					setMoving(false)
				})
				pill("card-detail-cover-save", i18n.T("保存位置"), true, func() {
					if a.saveCardCoverSettings(c, c.Cover, cards.CoverFitCover, *x, *y) && embedded {
						setMoving(false)
					}
				})
			})
		} else {
			ui.Show(func() bool { return coverOver.Get() }, func() {
				ui.Row().Style(style.Position(style.Absolute), style.Right(8), style.Bottom(8), style.Gap(5)).Children(func() {
					fitLbl := i18n.T("完整显示")
					fitIcon := iconMaximize2
					nextFit := cards.CoverFitContain
					if c.IsCoverContain() {
						fitLbl = i18n.T("裁切定位")
						fitIcon = iconMove
						nextFit = cards.CoverFitCover
					}
					fitBtn := ui.ButtonBase().Key("card-detail-cover-fit").
						Style(style.Height(24), style.Padding(0, 8), style.Radius(6), style.Align(style.Center), style.Gap(4), style.Background(black.Alpha(0.6)), style.Hover(style.Background(black.Alpha(0.76))), style.Cursor(style.CursorPointer)).
						Label(fitLbl).Tooltip(i18n.T("在完整显示封面与卡片裁切定位之间切换"))
					fitBtn.Children(func() {
						ui.Icon(fitIcon).Style(style.FontSize(11), style.TextColor(white))
						ui.Text(fitLbl).Style(style.FontSize(11), style.TextColor(white), style.NoWrap(true))
					})
					fitBtn.OnClick(func() {
						a.saveCardCoverSettings(c, c.Cover, nextFit, c.CoverX, c.CoverY)
					})

					if !c.IsCoverContain() {
						mvBtn := ui.ButtonBase().Key("card-detail-cover-move").
							Style(style.Height(24), style.Padding(0, 8), style.Radius(6), style.Align(style.Center), style.Gap(4), style.Background(black.Alpha(0.6)), style.Hover(style.Background(black.Alpha(0.76))), style.Cursor(style.CursorPointer)).
							Label(i18n.T("调整位置")).Tooltip(i18n.T("拖动调整封面显示位置"))
						mvBtn.Children(func() {
							ui.Icon(iconMove).Style(style.FontSize(11), style.TextColor(white))
							ui.Text(i18n.T("调整位置")).Style(style.FontSize(11), style.TextColor(white), style.NoWrap(true))
						})
						mvBtn.OnClick(func() {
							*x, *y = c.CoverX, c.CoverY
							setMoving(true)
						})
					}
				})
			})
		}
	})
}

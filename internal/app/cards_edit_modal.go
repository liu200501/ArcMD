package app

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/cards"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/uiscroll"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func cardDialogLayout() (twoCol func() bool, modalW, modalH func() float32) {
	size := ui.Current().Size()
	twoCol = func() bool { return size.Get().Width >= 780 }
	modalW = func() float32 {
		w := size.Get().Width - 64
		if twoCol() {
			return min(880, max(700, w))
		}
		return min(560, max(320, w))
	}
	// Fixed dialog height keeps the window aspect ratio steady with zero jitter
	// when switching tabs, searching sources, or typing long notes.
	modalH = func() float32 {
		h := size.Get().Height - 64
		return max(340, min(636, h))
	}

	return
}

// cardModalView renders the fixed-proportion Create / Edit Knowledge Card
// dialog: the top header switches the primary left stage between "卡片内容"
// (default) and "卡片预览", while the right column keeps type, tags, and the
// space source browser permanently visible with zero expand/collapse jitter.
func (a *App) cardModalView() {
	m := &a.cardModal
	dismiss := func() {
		if m.headingOpen {
			m.headingOpen = false
			return
		}
		*m = cardModalState{}
	}
	a.spaceModalWithDismiss("card-modal", &m.open, dismiss, func(mt *ui.Theme) {
		ui.Shortcut(ui.Cmd, ui.KeyEnter, func() {
			a.saveCardModal()
		})
		ink := libraryInk(mt)
		heading := i18n.T("新建知识卡片")
		if !m.isNew {
			heading = i18n.T("编辑知识卡片")
		}

		twoCol, modalW, modalH := cardDialogLayout()
		ui.Column().Key("card-modal-root").Style(
			style.Width(modalW),
			style.Height(modalH),
			style.MinHeight(0),
			style.Gap(12),
		).Children(func() {
			// Fixed top header bar: title + top segmented mode switch ("卡片内容" | "卡片预览") + optional space picker.
			ui.Row().Style(style.Align(style.Center), style.Gap(10), style.NoShrink(true)).Children(func() {
				ui.Row().Style(style.Align(style.Center), style.Gap(7)).Children(func() {
					ui.Icon(iconLayers).Style(style.FontSize(17), style.TextColor(accentInk(mt)))
					ui.Text(heading).Style(style.FontSize(15.5), style.FontWeight(style.Semibold), style.TextColor(ink.Alpha(0.94)))
				})

				// Top quick toggle between card content editing (default) and card preview (pure icon controls).
				modelView(a, func() bool { return m.previewMode }, func() {
					ui.Row().Key("card-modal-mode-switch").Style(style.Height(28), style.Padding(2), style.Radius(8), style.Background(ink.Alpha(0.06)), style.Gap(2), style.NoShrink(true)).Children(func() {
						opt := func(key, label string, icon *ui.SVG, preview bool) {
							active := m.previewMode == preview
							b := ui.ButtonBase().Key(key).
								Style(style.Width(28), style.Height(24), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
								Label(label).Tooltip(label)
							if active {
								b.Style(style.Background(pick(mt, white.Alpha(0.92), white.Alpha(0.16))))
							} else {
								b.Style(style.Hover(style.Background(ink.Alpha(0.06))))
							}
							b.Children(func() {
								alpha := float32(0.58)
								if active {
									alpha = 0.94
								}
								ui.Icon(icon).Style(style.FontSize(13), style.TextColor(ink.Alpha(alpha)))
							})
							b.OnClick(func() {
								if m.previewMode != preview {
									m.previewMode = preview
									a.modelChanged()
								}
							})
						}
						opt("card-modal-tab-content", i18n.T("卡片内容"), iconPencil, false)
						opt("card-modal-tab-preview", i18n.T("卡片预览"), iconEye, true)
					})
				})

				ui.Spacer()

				modelView(a, func() string { return m.spaceID }, func() {
					if m.isNew && len(a.cardSpaceRefs()) > 1 {
						spName := ""
						if sp := a.state.Get(m.spaceID); sp != nil {
							spName = sp.Name
						}
						spBtn := a.menuButton(func(pm *editor.PopupMenu) {
							for _, sp := range a.cardSpaceRefs() {
								sp := sp
								menuChoiceItem(pm, sp.Name, sp.ID == m.spaceID).OnClick(func() {
									m.spaceID = sp.ID
									if m.sourceScope != "" {
										m.sourceScope = sp.ID
									}
									a.modelChanged()
								})
							}
						})
						spBtn.Key("card-modal-space").Style(style.Height(26), style.Padding(0, 8), style.Radius(7), style.Background(ink.Alpha(0.07)), style.Align(style.Center), style.Gap(4), style.Cursor(style.CursorPointer)).Label(i18n.T("选择空间"))
						spBtn.Children(func() {
							ui.Text(spName).Style(style.FontSize(11.5), style.TextColor(ink.Alpha(0.8)))
							ui.Icon(iconChevronDown).Style(style.FontSize(11), style.TextColor(ink.Alpha(0.5)))
						})
					}
				})
			})

			// Body: fixed-proportion two-column layout (left: primary content/preview stage;
			// right: fixed-width properties & always-visible source browser/search).
			ui.DynamicOn(twoCol, func(wide bool) {
				if wide {
					ui.Row().Key("card-modal-split").Style(style.Grow(1), style.MinHeight(0), style.Gap(16), style.Align(style.Stretch)).Children(func() {
						ui.Column().Key("card-modal-left").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(func() {
							a.cardModalLeftStage(mt)
						})

						ui.Box().Style(style.Width(1), style.NoShrink(true), style.Background(ink.Alpha(0.08)))

						ui.Column().Key("card-modal-right").Style(style.Width(340), style.NoShrink(true), style.MinHeight(0)).Children(func() {
							a.cardModalRightMetaPane(mt)
						})
					})
					return
				}

				// Narrow fallback inside fixed height.
				uiscroll.Wrap(
					"card-modal-scroll",
					uiscroll.Options{Vertical: true},
					[]style.Attr{style.Grow(1), style.MinHeight(0)},
					[]style.Attr{style.Padding(2, 2, 2, 2)},
					func() {
						ui.Column().Style(style.Gap(14)).Children(func() {
							ui.Column().Style(style.Height(280)).Children(func() {
								a.cardModalLeftStage(mt)
							})
							a.cardModalRightMetaPane(mt)
						})
					},
				)
			})

			// Footer actions: align left column with content area (shortcut hint + "添加图片…")
			// and right column with Cancel / Save.
			ui.DynamicOn(twoCol, func(wide bool) {
				if wide {
					ui.Row().Style(style.Align(style.Center), style.Gap(16), style.NoShrink(true)).Children(func() {
						ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(8)).Children(func() {
							ui.Text(i18n.T("⌘↩ 保存 · Esc 取消")).Style(style.FontSize(11.5), style.TextColor(ink.Alpha(0.62)), style.NoWrap(true))
							ui.Spacer()
							imgBtn := a.button("card-modal-add-img", i18n.T("添加图片…"), sbtnSecondary, false)
							imgBtn.OnClick(func() { a.pickImageForCardModal() })
						})
						ui.Box().Style(style.Width(1), style.NoShrink(true))
						ui.Row().Style(style.Width(340), style.NoShrink(true), style.Align(style.Center), style.Justify(style.End), style.Gap(8)).Children(func() {
							cancelBtn := a.button("card-modal-cancel", i18n.T("取消"), sbtnSecondary, false)
							cancelBtn.OnClick(func() {
								dismiss()
								a.modelChanged()
							})
							modelView(a, a.cardModalCanSave, func() {
								saveBtn := a.button("card-modal-save", i18n.T("保存卡片"), sbtnPrimary, !a.cardModalCanSave())
								saveBtn.OnClick(func() {
									a.saveCardModal()
								})
							})
						})
					})
					return
				}
				ui.Row().Style(style.Align(style.Center), style.Gap(8), style.NoShrink(true)).Children(func() {
					ui.Text(i18n.T("⌘↩ 保存 · Esc 取消")).Style(style.FontSize(11.5), style.TextColor(ink.Alpha(0.62)), style.Grow(1))
					imgBtn := a.button("card-modal-add-img", i18n.T("添加图片…"), sbtnSecondary, false)
					imgBtn.OnClick(func() { a.pickImageForCardModal() })
					cancelBtn := a.button("card-modal-cancel", i18n.T("取消"), sbtnSecondary, false)
					cancelBtn.OnClick(func() {
						dismiss()
						a.modelChanged()
					})
					modelView(a, a.cardModalCanSave, func() {
						saveBtn := a.button("card-modal-save", i18n.T("保存卡片"), sbtnPrimary, !a.cardModalCanSave())
						saveBtn.OnClick(func() {
							a.saveCardModal()
						})
					})
				})
			})
		})
	})
}

func (a *App) cardModalImageResource(prev cards.Card, url string) editor.ImageResource {
	if a.cardModal.assets != nil {
		if data, staged := (*a.cardModal.assets)[url]; staged {
			return decodeImageBytes(data, true)
		}
	}
	return a.cardImageResource(prev, url, true)
}

// cardModalLeftStage keeps the title input anchored at the top across both
// "卡片内容" (default) and "卡片预览" modes, switching only the body/preview
// region below it with zero positional shift.
func (a *App) cardModalLeftStage(mt *ui.Theme) {
	m := &a.cardModal
	ink := libraryInk(mt)

	ui.Column().Key("card-modal-left-stage").Style(style.Grow(1), style.MinHeight(0), style.Gap(10)).Children(func() {
		titleInp := a.textInput(&m.title).
			Placeholder(i18n.T("卡片标题（留空自动取正文首句）")).
			Key("card-modal-title").
			Style(style.Height(36), style.NoShrink(true), style.Radius(9), style.Padding(0, 11), style.FontSize(14), style.FontWeight(style.Medium), style.Background(field(mt)), style.BorderWidth(1), style.BorderColor(ink.Alpha(0.1)))
		a.glassInput(titleInp)
		titleInp.AutoFocus()

		modelView(a, func() bool { return m.previewMode }, func() {
			if m.previewMode {
				a.cardModalPreviewStage(mt)
			} else {
				a.cardModalContentEditor(mt)
			}
		})
	})
}

func (a *App) cardModalContentEditor(mt *ui.Theme) {
	c := ui.Current()
	m := &a.cardModal
	ink := libraryInk(mt)

	ui.Column().Key("card-modal-content-pane").Style(style.Grow(1), style.MinHeight(0), style.Gap(10)).Children(func() {
		// Full-height body editor wrapped in ArcMD's unified Space-tinted
		// draggable overlay scrollbar (MyGo's raw TextArea draws a static
		// non-draggable scrollbar when scrolling internally).
		bodyFocused := ui.NewSignal(false)
		wrap := ui.Column().Key("card-modal-body-box").Style(
			style.Grow(1),
			style.MinHeight(120),
			style.Radius(10),
			style.Background(field(mt)),
			style.BorderWidth(1),
			style.BorderColor(func() style.Color {
				if bodyFocused.Get() {
					return mt.Focus
				}
				return ink.Alpha(0.12)
			}),
			style.Overflow(style.Clip),
		)
		wrap.Children(func() {
			sv := ui.ScrollView().Key("card-modal-body-scroll").Label(i18n.T("卡片正文滚动区")).Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Overflow(style.Scroll))
			viewSize := sv.Size()
			sv.Children(func() {
				bodyArea := a.textArea(&m.body).
					Placeholder(i18n.T("输入知识点、摘录、笔记或图片 Markdown…"))
				bodyArea.Key("card-modal-body")
				lines := bodyArea.TrackLines()
				bodyArea.Style(
					style.NoShrink(true),
					style.Width(style.Fill),
					style.MinHeight(120),
					style.Height(func() float32 {
						vh := viewSize.Get().Height
						lh := lines.Get().Height()
						return max(120, max(vh, lh+22))
					}),
					style.Padding(10, uiscroll.Gutter+6, 10, 12),
					style.FontSize(13.5),
					style.LineHeight(1.55),
					style.Background(style.Transparent),
					style.BorderWidth(0),
				).FocusRing(false).OnFocus(func(in bool) {
					bodyFocused.Set(in)
				})
				a.glassInput(bodyArea.Element)

				revealCaret := func() {
					l := lines.Peek()
					vh := viewSize.Peek().Height
					if vh <= 0 || l.Count() == 0 {
						return
					}
					_, end := bodyArea.TextSelection()
					para, runesSeen := 0, 0
					for _, r := range m.body {
						if runesSeen >= end {
							break
						}
						if r == '\n' {
							para++
						}
						runesSeen++
					}
					para = min(para, max(0, l.Count()-1))
					top := l.Origin.Y + l.Top(para)
					bot := l.Origin.Y + l.Top(para+1)
					tr := m.bodyScroll.Track()
					sy := tr.Y()
					if bot > sy+vh-10 {
						tr.ScrollTo(0, max(0, bot-vh+16))
					} else if top < sy+8 {
						tr.ScrollTo(0, max(0, top-10))
					}
				}
				bodyArea.ObserveInput(func(ev ui.InputEvent) {
					switch ev.Kind {
					case ui.InputText, ui.InputCompose:
						c.After(0, revealCaret)
					case ui.InputKeyDown:
						switch ev.Key {
						case ui.KeyUp, ui.KeyDown, ui.KeyLeft, ui.KeyRight, ui.KeyEnter, ui.KeyBackspace, ui.KeyDelete, ui.KeyHome, ui.KeyEnd, ui.KeyPageUp, ui.KeyPageDown:
							c.After(0, revealCaret)
						}
					}
				})
			})
			uiscroll.Attach(sv, uiscroll.Options{Vertical: true, Track: m.bodyScroll.Track(), NoGutter: true})
		})

		// Inline cover strip when images are present so multi-image cover choice
		// and jumping to cover reposition are always one click away.
		type imgStripKey struct {
			body, cover, spaceID string
			generation           uint64
		}
		modelView(a, func() imgStripKey { return imgStripKey{m.body, m.cover, m.spaceID, a.cardGen} }, func() {
			imgs := cards.AllImages(m.body)
			if len(imgs) == 0 {
				return
			}
			prev := a.cardModalPreview()
			ui.Row().Key("card-modal-inline-cover-bar").Style(style.Height(50), style.NoShrink(true), style.Padding(5, 8, 3, 8), style.Radius(9), style.Background(ink.Alpha(0.04)), style.BorderWidth(1), style.BorderColor(ink.Alpha(0.07)), style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Text(i18n.T("封面")).Style(style.FontSize(11.5), style.FontWeight(style.Medium), style.TextColor(ink.Alpha(0.65)), style.NoShrink(true))
				uiscroll.Wrap(
					"card-modal-inline-cover-thumbs",
					uiscroll.Options{Horizontal: true},
					[]style.Attr{style.Height(40), style.Grow(1), style.MinWidth(0)},
					nil,
					func() {
						ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							for i, imgURL := range imgs {
								idx := i
								u := imgURL
								active := prev.CoverImage == u
								res := a.cardModalImageResource(prev, u)
								th := ui.ButtonBase().Key(fmt.Sprintf("card-modal-cover-pick:%d", idx)).
									Style(style.Width(46), style.Height(30), style.Radius(5), style.Overflow(style.Clip), style.Background(ink.Alpha(0.08)), style.BorderWidth(1.5), style.BorderColor(cardSurfaceBorder(mt, active)), style.Cursor(style.CursorPointer), style.NoShrink(true)).
									FocusRingOffset(-1.5).
									Label(fmt.Sprintf(i18n.T("设为封面 %d"), idx+1)).Tooltip(fmt.Sprintf(i18n.T("设为封面（第 %d 张）"), idx+1))
								th.Draw(func(p *ui.Painter, r ui.Rect) {
									if res.Bitmap != nil {
										p.Clip(r, 4, func() { p.Image(res.Bitmap, r, ui.Cover) })
									}
									if active {
										p.Fill(ui.Rect{X: r.X + r.W - 13, Y: r.Y + 2, W: 11, H: 11}, mt.Accent, 5.5)
									}
								})
								if active {
									th.Children(func() {
										ui.Box().Style(style.Position(style.Absolute), style.Right(2), style.Top(2), style.Width(11), style.Height(11), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
											ui.Icon(iconCheck).Style(style.FontSize(8), style.TextColor(white))
										})
									})
								}
								th.OnClick(func() {
									m.cover = u
									m.coverX, m.coverY = 0, 0
									a.modelChanged()
								})
							}
						})
					},
				)
				adjBtn := a.button("card-modal-goto-preview", i18n.T("调整封面"), sbtnGhost, false)
				adjBtn.OnClick(func() {
					m.previewMode = true
					a.modelChanged()
				})
			})
		})
	})
}

const cardModalPreviewWidth float32 = 280

// cardModalPreviewStage renders a 1:1 live WYSIWYG preview of how the card
// will appear in Library -> Cards (exact modular height 186/285 DIP, fixed
// 126 DIP media cover stage, +N image badge, image-card scrim layout, digest
// line budget, and pinned tags/source/space footer), complete with interactive
// cover framing (drag-to-reposition, full-image toggle synced to Library) and
// multi-image cover picker.
//
// The outer scroll container, centering viewport observer, and card frame stay
// mounted across all metadata edits; each visual slot subscribes only to the
// exact fields it displays so toggling card kind, typing a title, adding tags,
// choosing a source, or dragging cover position never tears down the scroll
// viewport or causes whole-card flicker/jitter.
func (a *App) cardModalPreviewStage(mt *ui.Theme) {
	m := &a.cardModal
	ink := libraryInk(mt)
	accInk := accentInk(mt)

	previewWrap := ui.Column().Key("card-modal-preview-scroll:wrap").Style(
		style.Grow(1), style.MinHeight(0), style.Radius(11),
		style.Background(ink.Alpha(0.03)), style.BorderWidth(1), style.BorderColor(ink.Alpha(0.07)),
		style.Overflow(style.Clip),
	)
	previewWrap.Children(func() {
		sv := ui.ScrollView().Key("card-modal-preview-scroll").Label(i18n.T("预览画布")).Style(
			style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Overflow(style.Scroll),
			style.Padding(14, uiscroll.Gutter+4, 14, uiscroll.Gutter+4),
		)
		viewSize := sv.Size()
		sv.Children(func() {
			ui.Column().Key("card-modal-preview-pane").Style(
				style.MinHeight(func() float32 { return max(0, viewSize.Get().Height-28) }),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Gap(12),
			).Children(func() {
				prevCard := ui.Column().Key("card-modal-preview-card").Label(i18n.T("预览卡片")).
					Style(
						style.Width(cardModalPreviewWidth),
						style.Height(func() float32 { a.watchModel(); return cardTileHeight(a.cardModalPreview()) }),
						style.Radius(12),
						style.Background(cardSurfaceFill(mt, false)),
						style.BorderWidth(1),
						style.BorderColor(cardSurfaceBorder(mt, false)),
						style.Overflow(style.Clip),
					)
				prevCard.Children(func() {
					// Slot 1: Cover stage — matches Library's exact 126 DIP fixed
					// cover height for mixed/media cards and flexible fill inside
					// 186 DIP for pure image cards.
					type coverSlotKey struct {
						coverURL, spaceID string
						coverFull         bool
						isImageKind       bool
						imageCount        int
						generation        uint64
					}
					modelView(a, func() coverSlotKey {
						prev := a.cardModalPreview()
						return coverSlotKey{prev.CoverImage, m.spaceID, m.coverFull, prev.Kind == cards.KindImage, prev.ImageCount, a.cardGen}
					}, func() {
						prev := a.cardModalPreview()
						if prev.CoverImage == "" {
							return
						}
						res := a.cardModalImageResource(prev, prev.CoverImage)
						isImgKind := prev.Kind == cards.KindImage
						coverBox := ui.Box().Key("card-modal-cover-stage").
							Style(style.AlignSelf(style.Stretch), style.Background(ink.Alpha(0.05)), style.Overflow(style.Clip))
						if isImgKind {
							coverBox.Style(style.Grow(1), style.MinHeight(112))
						} else {
							coverBox.Style(style.Height(cardTileCoverHeight), style.NoShrink(true))
						}
						if !m.coverFull && res.Bitmap != nil {
							coverBox.Style(style.Cursor(style.CursorGrab), style.Pressed(style.Cursor(style.CursorGrabbing)))
							attachCardCoverDrag(
								coverBox,
								func() bool { return !m.coverFull },
								func() *ui.Bitmap { return res.Bitmap },
								func() (float64, float64) { return m.coverX, m.coverY },
								func(fx, fy float64) { m.coverX, m.coverY = fx, fy },
								func() { a.modelChanged() },
							)
						}
						coverOver := hoverState(coverBox)
						// Repaint in place when focal offsets change without remounting coverBox.
						ui.Effect(func() {
							a.watchModel()
							_ = m.coverX
							_ = m.coverY
							coverBox.Repaint()
						})
						coverBox.Draw(func(p *ui.Painter, r ui.Rect) {
							if res.Bitmap != nil {
								editor.PaintCardCover(p, res.Bitmap, r, 0, m.coverFull, m.coverX, m.coverY)
							}
							if isImgKind && !m.coverFull {
								p.FillGradient(ui.Rect{X: r.X, Y: r.Y + r.H - 46, W: r.W, H: 46}, ui.LinearGradient{
									Angle: 180,
									Stops: []ui.GradientStop{{Color: black.Alpha(0), At: 0}, {Color: black.Alpha(0.62), At: 1}},
								}, 0)
							}
						})
						coverBox.Children(func() {
							if !m.coverFull && res.Bitmap != nil {
								ui.Show(func() bool { return coverOver.Get() }, func() {
									ui.Row().Style(style.Position(style.Absolute), style.Left(8), style.Top(8), style.Height(22), style.Padding(0, 8), style.Radius(11), style.Align(style.Center), style.Gap(4), style.Background(black.Alpha(0.55))).Children(func() {
										ui.Icon(iconMove).Style(style.FontSize(11), style.TextColor(white))
										ui.Text(i18n.T("拖动调整封面位置")).Style(style.FontSize(10.5), style.TextColor(white), style.NoWrap(true))
									})
								})
							}

							// Compact cover fit toggle & reset overlay at top-right of cover.
							ui.Row().Style(style.Position(style.Absolute), style.Right(8), style.Top(8), style.Align(style.Center), style.Gap(5)).Children(func() {
								modeLbl := i18n.T("完整显示")
								if m.coverFull {
									modeLbl = i18n.T("裁切定位")
								}
								modeBtn := ui.ButtonBase().Key("card-modal-cover-mode").
									Style(style.Height(22), style.Padding(0, 7), style.Radius(6), style.Align(style.Center), style.Gap(4), style.Background(black.Alpha(0.58)), style.Hover(style.Background(black.Alpha(0.76))), style.Cursor(style.CursorPointer)).
									Label(modeLbl).Tooltip(i18n.T("在完整显示封面与卡片裁切定位之间切换"))
								modeBtn.Children(func() {
									ic := iconMaximize2
									if m.coverFull {
										ic = iconMove
									}
									ui.Icon(ic).Style(style.FontSize(11), style.TextColor(white))
									ui.Text(modeLbl).Style(style.FontSize(10.5), style.FontWeight(style.Medium), style.TextColor(white), style.SingleLine(true))
								})
								modeBtn.OnClick(func() {
									m.coverFull = !m.coverFull
									a.modelChanged()
								})

								ui.Show(func() bool {
									a.watchModel()
									return !m.coverFull && (math.Abs(m.coverX) >= 0.001 || math.Abs(m.coverY) >= 0.001)
								}, func() {
									rst := ui.ButtonBase().Key("card-modal-cover-reset").
										Style(style.Height(22), style.Padding(0, 6), style.Radius(6), style.Align(style.Center), style.Background(black.Alpha(0.58)), style.Hover(style.Background(black.Alpha(0.76))), style.Cursor(style.CursorPointer)).
										Label(i18n.T("居中")).Tooltip(i18n.T("重置封面位置为居中"))
									rst.Children(func() {
										ui.Icon(iconRotateCcw).Style(style.FontSize(11), style.TextColor(white))
									})
									rst.OnClick(func() {
										m.coverX, m.coverY = 0, 0
										a.modelChanged()
									})
								})
							})

							if extraImgs := prev.ImageCount - 1; extraImgs > 0 {
								ui.Box().Style(style.Position(style.Absolute), style.Right(8), style.Bottom(8), style.Padding(2, 6), style.Radius(6), style.Background(black.Alpha(0.62))).Children(func() {
									ui.Text(fmt.Sprintf(i18n.T("+%d 图"), extraImgs)).Style(style.FontSize(10.5), style.FontWeight(style.Medium), style.TextColor(white))
								})
							}

							if isImgKind && !m.coverFull {
								ui.Box().Style(style.Position(style.Absolute), style.Left(10), style.Right(10), style.Bottom(8)).Children(func() {
									ui.Text(func() string { a.watchModel(); return a.cardModalPreview().Title }).
										Style(style.FontSize(13), style.FontWeight(style.Semibold), style.TextColor(white), style.SingleLine(true))
								})
							}
						})
					})

					// Slot 2..5: Inner content column matching libraryCardTile's
					// exact padding, flexible body slot, and pinned bottom footer.
					type innerFrameKey struct {
						isImageKind  bool
						hasMetaStrip bool
					}
					modelView(a, func() innerFrameKey {
						prev := a.cardModalPreview()
						isImg := prev.Kind == cards.KindImage
						hasMeta := !isImg || m.coverFull || len(m.tags) > 0 || !a.cardModalSource().Empty() || prev.CoverImage == ""
						return innerFrameKey{isImg, hasMeta}
					}, func() {
						prev := a.cardModalPreview()
						isImg := prev.Kind == cards.KindImage
						hasMeta := !isImg || m.coverFull || len(m.tags) > 0 || !a.cardModalSource().Empty() || prev.CoverImage == ""
						if !hasMeta {
							return
						}
						var inner ui.Element
						if isImg {
							inner = ui.Column().Key("card-modal-preview-inner").Style(style.Padding(8, 12), style.Gap(5), style.NoShrink(true))
						} else {
							inner = ui.Column().Key("card-modal-preview-inner").Style(style.Grow(1), style.MinHeight(0), style.Padding(11, 12), style.Gap(6))
						}
						inner.Children(func() {
							// Header row: kind badge (reactive to kind only) + title (reactive text in-place).
							ui.Show(func() bool {
								a.watchModel()
								p := a.cardModalPreview()
								return p.Kind != cards.KindImage || m.coverFull || p.CoverImage == ""
							}, func() {
								ui.Row().Key("card-modal-preview-head").Style(style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
									modelView(a, a.cardModalKind, func() {
										cardKindBadgePill(mt, a.cardModalKind(), false)
									})
									ui.Text(func() string { a.watchModel(); return a.cardModalPreview().Title }).
										Style(style.FontSize(13.5), style.FontWeight(style.Semibold), style.TextColor(ink.Alpha(0.94)), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
								})
							})

							// Flexible body digest slot (omitted for pure image cards,
							// matching Library exactly) pushes footer metadata to the
							// bottom edge so card proportions stay 1:1 with Library.
							if !isImg {
								type bodySlotKey struct {
									body, cover    string
									coverlessMixed bool
									generation     uint64
								}
								ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Overflow(style.Clip)).Children(func() {
									modelView(a, func() bodySlotKey {
										p := a.cardModalPreview()
										return bodySlotKey{m.body, p.CoverImage, p.CoverImage == "" && p.Kind == cards.KindMixed, a.cardGen}
									}, func() {
										p := a.cardModalPreview()
										coverShown := p.CoverImage != ""
										var draft cardDraftAssets
										if m.assets != nil {
											draft = *m.assets
										}
										if strings.TrimSpace(m.body) == "" {
											if !coverShown {
												ui.Text(i18n.T("切回「卡片内容」输入文字或图片，这里将实时预览卡片效果…")).Style(style.FontSize(12), style.LineHeight(1.5), style.TextColor(ink.Alpha(0.54)))
											}
											return
										}
										lines := 4
										if coverShown {
											lines = 3
										} else if p.Kind == cards.KindMixed {
											lines = 8
										}
										a.cardBodyPreview(mt, p, 12.5, 1.48, ink.Alpha(0.76), cardPreviewOptions{lines: lines, separateCover: true, digest: true, draftAssets: draft})
									})
								})
							}

							// Pinned bottom metadata footer: single-line tags + source + space name.
							type footerSlotKey struct {
								tags    string
								src     cards.Source
								spaceID string
							}
							modelView(a, func() footerSlotKey {
								return footerSlotKey{strings.Join(m.tags, "\x00"), a.cardModalSource(), m.spaceID}
							}, func() {
								src := a.cardModalSource()
								spName := ""
								if sp := a.state.Get(m.spaceID); sp != nil {
									spName = sp.Name
								}
								if len(m.tags) == 0 && src.Empty() && spName == "" {
									return
								}
								ui.Column().Style(style.Gap(4), style.NoShrink(true)).Children(func() {
									cardTileTagsRow(m.tags, ink)
									if !src.Empty() || spName != "" {
										ui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
											if !src.Empty() {
												ui.Icon(cardSourceIcon(src.Kind)).Style(style.FontSize(11.5), style.TextColor(accInk), style.NoShrink(true))
												ui.Text(cardSourceFooterLabel(src)).Style(style.FontSize(11), style.TextColor(ink.Alpha(0.68)), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
											} else {
												ui.Spacer()
											}
											if spName != "" {
												ui.Text(spName).Style(style.FontSize(10.5), style.TextColor(ink.Alpha(0.60)), style.NoShrink(true))
											}
										})
									}
								})
							})
						})
					})
				})

				// Multi-image cover picker / drag hint below card: only rebuilds when body images,
				// selected cover, or coverFull changes.
				type coverPickerKey struct {
					imgs, cover, spaceID string
					coverFull            bool
					generation           uint64
				}
				modelView(a, func() coverPickerKey {
					prev := a.cardModalPreview()
					return coverPickerKey{strings.Join(cards.AllImages(m.body), "\x00"), prev.CoverImage, m.spaceID, m.coverFull, a.cardGen}
				}, func() {
					prev := a.cardModalPreview()
					imgs := cards.AllImages(m.body)
					hasCover := prev.CoverImage != ""
					if len(imgs) >= 2 {
						ui.Column().Key("card-modal-cover-picker").Style(style.Width(cardModalPreviewWidth), style.Gap(6), style.Padding(8, 10, 4, 10), style.Radius(10), style.Background(ink.Alpha(0.04))).Children(func() {
							ui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
								ui.Icon(iconImage).Style(style.FontSize(12), style.TextColor(ink.Alpha(0.6)))
								ui.Text(fmt.Sprintf(i18n.T("选择封面（共 %d 张图）"), len(imgs))).Style(style.FontSize(11.5), style.FontWeight(style.Medium), style.TextColor(ink.Alpha(0.72)))
							})
							uiscroll.Wrap(
								"card-modal-cover-thumbs",
								uiscroll.Options{Horizontal: true},
								[]style.Attr{style.Height(46)},
								nil,
								func() {
									ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
										for i, imgURL := range imgs {
											idx := i
											u := imgURL
											active := prev.CoverImage == u
											res := a.cardModalImageResource(prev, u)
											thumb := ui.ButtonBase().Key(fmt.Sprintf("card-modal-cover-pick:%d", idx)).
												Style(style.Width(50), style.Height(34), style.Radius(6), style.Overflow(style.Clip), style.Background(ink.Alpha(0.08)), style.BorderWidth(1.5), style.BorderColor(cardSurfaceBorder(mt, active)), style.Cursor(style.CursorPointer), style.NoShrink(true)).
												FocusRingOffset(-1.5).
												Label(fmt.Sprintf(i18n.T("设为封面 %d"), idx+1)).Tooltip(fmt.Sprintf(i18n.T("设为封面（第 %d 张）"), idx+1))
											thumb.Draw(func(p *ui.Painter, r ui.Rect) {
												if res.Bitmap != nil {
													p.Clip(r, 5, func() {
														p.Image(res.Bitmap, r, ui.Cover)
													})
												}
												if active {
													p.Fill(ui.Rect{X: r.X + r.W - 15, Y: r.Y + 3, W: 12, H: 12}, mt.Accent, 6)
												}
											})
											if active {
												thumb.Children(func() {
													ui.Box().Style(style.Position(style.Absolute), style.Right(3), style.Top(3), style.Width(12), style.Height(12), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
														ui.Icon(iconCheck).Style(style.FontSize(8.5), style.TextColor(white))
													})
												})
											}
											thumb.OnClick(func() {
												m.cover = u
												m.coverX, m.coverY = 0, 0
												a.modelChanged()
											})
										}
									})
								},
							)
						})
					} else if hasCover && !m.coverFull {
						ui.Text(i18n.T("提示：在上方封面区拖动可调整资料库卡片的显示位置")).Style(style.FontSize(11), style.TextColor(ink.Alpha(0.60)), style.LineHeight(1.4))
					}
				})
			})
		})
		uiscroll.Attach(sv, uiscroll.Options{Vertical: true, Track: m.previewScroll.Track(), NoGutter: true})
	})
}

// cardModalRightMetaPane displays card kind, tags, and the always-visible
// source selector inside a fixed-width column so no section expands or jumps.
func (a *App) cardModalRightMetaPane(mt *ui.Theme) {
	m := &a.cardModal
	ink := libraryInk(mt)
	accInk := accentInk(mt)

	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(10)).Children(func() {
		// Kind selector.
		modelView(a, a.cardModalKind, func() {
			ui.Column().Style(style.Gap(5), style.NoShrink(true)).Children(func() {
				ui.Text(i18n.T("类型")).Style(style.FontSize(11.5), style.FontWeight(style.Medium), style.TextColor(ink.Alpha(0.76)))
				ui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
					for _, k := range cards.AllKinds {
						k := k
						active := a.cardModalKind() == k
						b := ui.ButtonBase().Key("card-modal-kind:"+k).
							Style(style.Height(26), style.Padding(0, 8), style.Radius(7), style.Align(style.Center), style.Gap(4), style.Cursor(style.CursorPointer)).Label(cardKindName(k))
						if active {
							b.Style(style.Background(accentFill(a.look)))
						} else {
							b.Style(style.Background(ink.Alpha(0.06)), style.Hover(style.Background(ink.Alpha(0.11))))
						}
						b.Children(func() {
							fg := ink.Alpha(0.84)
							if active {
								fg = white
							}
							ui.Icon(cardKindIcon(k)).Style(style.FontSize(11.5), style.TextColor(fg))
							ui.Text(cardKindName(k)).Style(style.FontSize(11.5), style.TextColor(fg))
						})
						b.OnClick(func() {
							m.kind = k
							m.kindManual = true
							a.modelChanged()
						})
					}
				})
			})
		})

		// Tags input & suggestions.
		ui.Column().Style(style.Gap(5), style.NoShrink(true)).Children(func() {
			ui.Text(i18n.T("标签")).Style(style.FontSize(11.5), style.FontWeight(style.Medium), style.TextColor(ink.Alpha(0.76)))
			ui.Row().Style(style.Gap(5), style.Wrap(true), style.Align(style.Center)).Children(func() {
				modelView(a, func() string { return strings.Join(m.tags, "\x00") }, func() {
					for i, tag := range m.tags {
						idx := i
						tag := tag
						chip := ui.Row().Key("card-mtag:"+tag).Style(style.Height(23), style.Padding(0, 7), style.Radius(11), style.Background(accInk.Alpha(0.15)), style.Align(style.Center), style.Gap(4))
						chip.Children(func() {
							ui.Text("#"+tag).Style(style.FontSize(11), style.TextColor(accInk))
							rm := ui.ButtonBase().Key("card-mtag-rm:"+tag).Style(style.Width(13), style.Height(13), style.Radius(6.5), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Label(i18n.T("移除标签"))
							rm.Children(func() {
								ui.Icon(iconX).Style(style.FontSize(9.5), style.TextColor(accInk))
							})
							rm.OnClick(func() {
								m.tags = slices.Delete(m.tags, idx, idx+1)
								a.modelChanged()
							})
						})
					}
				})
				tagInp := a.textInput(&m.tagInput).
					Placeholder(i18n.T("添加标签，回车确认…")).
					Key("card-modal-tag-input").
					Style(style.Grow(1), style.MinWidth(110), style.Height(26), style.Radius(7), style.Padding(0, 8), style.FontSize(11.5), style.Background(field(mt)), style.BorderWidth(1), style.BorderColor(ink.Alpha(0.1)))
				a.glassInput(tagInp)
				tagInp.ObserveInput(func(ev ui.InputEvent) {
					if ev.Kind == ui.InputKeyDown {
						if ev.Key == ui.KeyEnter && strings.TrimSpace(m.tagInput) != "" {
							a.addCardModalTag(m.tagInput)
							m.tagInput = ""
							a.modelChanged()
						} else if ev.Key == ui.KeyBackspace && m.tagInput == "" && len(m.tags) > 0 {
							m.tags = m.tags[:len(m.tags)-1]
							a.modelChanged()
						}
					}
				})
			})
			type suggestionState struct{ space, tags, input string }
			modelView(a, func() suggestionState { return suggestionState{m.spaceID, strings.Join(m.tags, "\x00"), m.tagInput} }, func() {
				if suggestions := a.cardModalTagSuggestions(); len(suggestions) > 0 {
					uiscroll.Wrap(
						"card-modal-tag-sugs",
						uiscroll.Options{Horizontal: true},
						[]style.Attr{style.Height(30), style.NoShrink(true)},
						nil,
						func() {
							ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
								for _, sug := range suggestions {
									sug := sug
									b := ui.ButtonBase().Key("card-tag-sug:"+sug).
										Style(style.Height(20), style.Padding(0, 7), style.Radius(10), style.Background(ink.Alpha(0.06)), style.Hover(style.Background(ink.Alpha(0.12))), style.Align(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).
										FocusRingOffset(-1.5).Label("#" + sug)
									b.Children(func() {
										ui.Text("#"+sug).Style(style.FontSize(10.5), style.TextColor(ink.Alpha(0.68)), style.NoWrap(true))
									})
									b.OnClick(func() {
										a.addCardModalTag(sug)
										m.tagInput = ""
										a.modelChanged()
									})
								}
							})
						},
					)
				}
			})
		})

		// Always-visible source browser & search panel filling the remaining right-column height.
		a.cardModalSourcePanel(mt)
	})
}

func (a *App) cardModalSourcePanel(mt *ui.Theme) {
	m := &a.cardModal
	ink := libraryInk(mt)
	accInk := accentInk(mt)

	ui.Column().Key("card-src-panel").Style(style.Grow(1), style.MinHeight(190), style.Padding(9, 10), style.Radius(10), style.Background(ink.Alpha(0.04)), style.BorderWidth(1), style.BorderColor(ink.Alpha(0.08)), style.Gap(7)).Children(func() {
		// Top row: label + mode tabs ("从空间选择" | "网址 / 手动") + clear button.
		modelView(a, func() int { return m.sourceTab }, func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(5), style.NoShrink(true)).Children(func() {
				ui.Text(i18n.T("来源")).Style(style.FontSize(11.5), style.FontWeight(style.Semibold), style.TextColor(ink.Alpha(0.8)), style.NoShrink(true))
				tabBtn := func(key, label string, idx int) {
					on := m.sourceTab == idx
					b := ui.ButtonBase().Key(key).Style(style.Height(22), style.Padding(0, 7), style.Radius(6), style.Align(style.Center), style.Cursor(style.CursorPointer)).Label(label)
					if on {
						b.Style(style.Background(accentFill(a.look)))
					} else {
						b.Style(style.Background(ink.Alpha(0.06)), style.Hover(style.Background(ink.Alpha(0.11))))
					}
					b.Children(func() {
						fg := ink.Alpha(0.82)
						if on {
							fg = white
						}
						ui.Text(label).Style(style.FontSize(11), style.FontWeight(style.Medium), style.TextColor(fg), style.NoWrap(true))
					})
					b.OnClick(func() {
						m.sourceTab = idx
						if idx == 0 {
							a.prepareCardSourceSearch()
						}
						a.modelChanged()
					})
				}
				tabBtn("card-src-tab-space", i18n.T("从空间选择"), 0)
				tabBtn("card-src-tab-manual", i18n.T("网址 / 手动"), 1)
				ui.Spacer()
				clr := a.button("card-src-clear", i18n.T("清除"), sbtnGhost, false)
				clr.OnClick(func() {
					m.sourceSpace, m.sourceKind, m.sourcePath, m.sourceURL, m.sourceLoc, m.sourceLabel = "", "", "", "", "", ""
					m.headingOpen, m.headingMode, m.headingIdx, m.headingPicked = false, "", 0, ""
					m.locCacheKey, m.locCacheItems = "", nil
					a.modelChanged()
				})
			})
		})

		// Watch locator text so typing "#", "b"/"block=", "p"/"page=", or "c"/"chapter="
		// immediately opens the matching smart locator picker for the selected document.
		ui.Watch(func() string { a.watchModel(); return m.sourceLoc }, func(now, prev string) {
			if now == prev {
				return
			}
			if now == m.headingPicked {
				return
			}
			m.headingPicked = ""
			srcKind := a.cardModalEffectiveSourceKind()
			if !a.cardModalHasLocatorSource() {
				if m.headingOpen {
					m.headingOpen = false
					m.headingMode = ""
					a.modelChanged()
				}
				return
			}
			if mode, _, ok := parseCardLocatorInput(now, srcKind); ok {
				if !m.headingOpen || m.headingMode != mode || m.headingIdx != 0 {
					m.headingOpen = true
					m.headingMode = mode
					m.headingIdx = 0
					a.modelChanged()
				}
			} else if m.headingOpen {
				m.headingOpen = false
				m.headingMode = ""
				a.modelChanged()
			}
		})

		resolveLocatorTarget := func() (spaceID, relPath, docTitle, mode, query string, active, fromSearch bool) {
			srcKind := a.cardModalEffectiveSourceKind()
			docLabel := func() string {
				if lbl := strings.TrimSpace(m.sourceLabel); lbl != "" {
					return lbl
				}
				return vault.Title(m.sourcePath)
			}
			// 1. Source search field supports "#", "文档名#标题", or explicit "block="/"page="/"chapter=".
			if m.sourceTab == 0 {
				sq := strings.TrimSpace(m.sourceQuery)
				sqLower := strings.ToLower(sq)
				if strings.Contains(m.sourceQuery, "#") {
					docPart, headingPart, _ := strings.Cut(m.sourceQuery, "#")
					docPart = strings.TrimSpace(docPart)
					if docPart == "" && a.cardModalHasMarkdownSource() {
						return m.sourceSpace, m.sourcePath, docLabel(), locModeHeading, headingPart, true, true
					}
					for _, cand := range a.cardSourceCandidates(m.sourceScope, docPart) {
						if cand.Kind == cards.SourceDoc && isNoteSectionDocument(cand.RelPath) {
							return cand.SpaceID, cand.RelPath, cand.Title, locModeHeading, headingPart, true, true
						}
					}
					return "", "", "", locModeHeading, headingPart, true, true
				}
				if a.cardModalHasMarkdownSource() && strings.HasPrefix(sqLower, "block=") {
					return m.sourceSpace, m.sourcePath, docLabel(), locModeBlock, strings.TrimSpace(sq[6:]), true, true
				}
				if srcKind == cards.SourcePDF && strings.HasPrefix(sqLower, "page=") {
					return m.sourceSpace, m.sourcePath, docLabel(), locModePage, strings.TrimSpace(sq[5:]), true, true
				}
				if (srcKind == cards.SourceEPUB || srcKind == cards.SourceHTML) && (strings.HasPrefix(sqLower, "chapter=") || strings.HasPrefix(sqLower, "ch=")) {
					q := ""
					if strings.HasPrefix(sqLower, "chapter=") {
						q = strings.TrimSpace(sq[8:])
					} else {
						q = strings.TrimSpace(sq[3:])
					}
					return m.sourceSpace, m.sourcePath, docLabel(), locModeChapter, q, true, true
				}
			}
			// 2. Locator box trigger (# / b / p / c) or quick locator button.
			if m.headingOpen && a.cardModalHasLocatorSource() {
				mode = m.headingMode
				q := ""
				if parsedMode, parsedQ, ok := parseCardLocatorInput(m.sourceLoc, srcKind); ok {
					if mode == "" {
						mode = parsedMode
					}
					if parsedMode == mode {
						q = parsedQ
					}
				}
				if mode == "" {
					mode = cardDefaultLocatorMode(srcKind)
				}
				return m.sourceSpace, m.sourcePath, docLabel(), mode, q, true, false
			}
			return "", "", "", "", "", false, false
		}

		applyLocatorItem := func(targetSp, targetRel, targetTitle string, item cardLocatorItem, fromSearch bool) {
			if fromSearch && targetRel != "" && (m.sourceSpace != targetSp || !strings.EqualFold(m.sourcePath, targetRel)) {
				m.sourceSpace = targetSp
				m.sourcePath = targetRel
				m.sourceURL = ""
				m.sourceKind = cardSourceKindForPath(targetRel)
				m.sourceLabel = targetTitle
			}
			m.sourceLoc = item.Value
			m.headingPicked = m.sourceLoc
			m.headingOpen = false
			m.headingMode = ""
			m.headingIdx = 0
			if fromSearch {
				m.sourceQuery = ""
			}
			if !m.kindManual {
				m.kind = cards.InferKind(m.body, a.cardModalSource())
			}
			a.modelChanged()
		}

		handleLocatorKey := func(k ui.TextKey) bool {
			spID, rel, title, mode, q, active, fromSearch := resolveLocatorTarget()
			if !active {
				return false
			}
			items := a.cardSourceLocatorItems(spID, rel, mode, q)
			switch {
			case k.Key == ui.KeyDown && k.Mods == 0 && len(items) > 0:
				m.headingIdx = (m.headingIdx + 1) % len(items)
				a.modelChanged()
				return true
			case k.Key == ui.KeyUp && k.Mods == 0 && len(items) > 0:
				m.headingIdx = (m.headingIdx - 1 + len(items)) % len(items)
				a.modelChanged()
				return true
			case k.Key == ui.KeyEnter && k.Mods == 0 && len(items) > 0:
				idx := max(0, min(m.headingIdx, len(items)-1))
				applyLocatorItem(spID, rel, title, items[idx], fromSearch)
				return true
			case k.Key == ui.KeyEscape && k.Mods == 0:
				if fromSearch {
					if before, _, ok := strings.Cut(m.sourceQuery, "#"); ok {
						m.sourceQuery = before
					} else {
						m.sourceQuery = ""
					}
				}
				m.headingOpen = false
				m.headingMode = ""
				m.headingIdx = 0
				a.modelChanged()
				return true
			}
			return false
		}

		renderLocatorPicker := func(spID, rel, docTitle, mode, query string, fromSearch bool) {
			items := a.cardSourceLocatorItems(spID, rel, mode, query)
			ui.Column().Key("card-src-heading-picker").Style(style.Grow(1), style.MinHeight(64), style.Gap(4)).Children(func() {
				ui.Row().Style(style.Align(style.Center), style.Gap(5), style.Padding(0, 2), style.NoShrink(true)).
					Tooltip(i18n.T("快捷键：↑↓ 选择 · ↩ 确认 · Esc 返回")).Children(func() {
					hdrIcon := iconHash
					hdrPrefix := i18n.T("标题层级")
					switch mode {
					case locModeBlock:
						hdrIcon = iconLayers
						hdrPrefix = i18n.T("可折叠块")
					case locModePage:
						hdrIcon = iconFile
						hdrPrefix = i18n.T("PDF 页码")
					case locModeChapter:
						hdrIcon = iconBookOpen
						hdrPrefix = i18n.T("章节目录")
					}
					ui.Icon(hdrIcon).Style(style.FontSize(11.5), style.TextColor(accInk), style.NoShrink(true))
					hdrTitle := hdrPrefix
					if docTitle != "" {
						hdrTitle = fmt.Sprintf("%s · %s", hdrPrefix, docTitle)
					}
					ui.Text(hdrTitle).Style(style.FontSize(11), style.FontWeight(style.Semibold), style.TextColor(ink.Alpha(0.84)), style.Grow(1), style.MinWidth(0), style.SingleLine(true))

					// Markdown sources allow 1-click switching between # headings and b foldable blocks.
					if rel != "" && isNoteSectionDocument(rel) {
						modePill := func(key, label, targetMode, tip string) {
							on := mode == targetMode
							p := ui.ButtonBase().Key(key).
								Style(style.Height(19), style.Padding(0, 6), style.Radius(5), style.Align(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).
								Label(label).Tooltip(tip)
							if on {
								p.Style(style.Background(accInk.Alpha(0.16)), style.BorderWidth(1), style.BorderColor(accInk.Alpha(0.42)))
							} else {
								p.Style(style.Background(ink.Alpha(0.05)), style.Hover(style.Background(ink.Alpha(0.1))))
							}
							p.Children(func() {
								fg := ink.Alpha(0.70)
								if on {
									fg = accInk
								}
								ui.Text(label).Style(style.FontSize(10), style.FontWeight(style.Medium), style.TextColor(fg), style.SingleLine(true))
							})
							p.OnClick(func() {
								m.headingMode = targetMode
								m.headingOpen = true
								m.headingIdx = 0
								if !fromSearch {
									if targetMode == locModeHeading {
										m.sourceLoc = "#"
									} else {
										m.sourceLoc = "block="
									}
								} else {
									if targetMode == locModeHeading {
										m.sourceQuery = "#"
									} else {
										m.sourceQuery = "block="
									}
								}
								a.modelChanged()
							})
						}
						modePill("card-src-mode-heading", i18n.T("# 标题"), locModeHeading, i18n.T("输入 # 链接文档 H1–H6 标题层级"))
						modePill("card-src-mode-block", i18n.T("b 折叠块"), locModeBlock, i18n.T("输入 b 链接折叠块、嵌套列表或长代码块"))
					}

					backBtn := ui.ButtonBase().Key("card-src-heading-back").
						Style(style.Height(20), style.Padding(0, 6), style.Radius(5), style.Align(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).
						Style(style.Hover(style.Background(ink.Alpha(0.08)))).
						Label(i18n.T("返回文档列表"))
					backBtn.Children(func() {
						ui.Text(i18n.T("返回")).Style(style.FontSize(10.5), style.TextColor(ink.Alpha(0.68)))
					})
					backBtn.OnClick(func() {
						if fromSearch {
							if before, _, ok := strings.Cut(m.sourceQuery, "#"); ok {
								m.sourceQuery = before
							} else {
								m.sourceQuery = ""
							}
						}
						m.headingOpen = false
						m.headingMode = ""
						m.headingIdx = 0
						a.modelChanged()
					})
				})

				if rel == "" {
					ui.Box().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Text(i18n.T("请先选择一个空间文档")).Style(style.FontSize(11.5), style.TextColor(ink.Alpha(0.62)))
					})
					return
				}
				if len(items) == 0 {
					ui.Box().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(0, 8)).Children(func() {
						msg := i18n.T("未找到匹配的定位目标")
						if strings.TrimSpace(query) == "" {
							switch mode {
							case locModeHeading:
								msg = i18n.T("该文档暂无标题层级")
							case locModeBlock:
								msg = i18n.T("该文档暂无可折叠块（折叠块、嵌套列表或长代码块）")
							case locModePage:
								msg = i18n.T("未能读取该 PDF 的页码信息")
							case locModeChapter:
								msg = i18n.T("未能读取该文档的章节目录")
							}
						}
						ui.Text(msg).Style(style.FontSize(11.5), style.TextColor(ink.Alpha(0.62)), style.TextAlign(style.Center))
					})
					return
				}

				activeIdx := max(0, min(m.headingIdx, len(items)-1))
				uiscroll.Wrap(
					"card-src-headings",
					uiscroll.Options{Vertical: true, Track: m.headingScroll.Track()},
					[]style.Attr{style.Grow(1), style.MinHeight(48)},
					[]style.Attr{style.Padding(2, 2, 2, 2)},
					func() {
						ui.Column().Style(style.Gap(2)).Children(func() {
							for i, it := range items {
								idx := i
								it := it
								indent := min(float32(30), float32(max(0, it.Depth))*10)
								linked := strings.EqualFold(strings.TrimSpace(m.sourceLoc), it.Value)
								focused := idx == activeIdx
								row := ui.Row().Key(fmt.Sprintf("card-src-loc-item:%d:%s:%s", idx, it.Mode, it.Value)).
									Style(style.Padding(4, 7, 4, 7+indent), style.Radius(6), style.Gap(6), style.Align(style.Center), style.Cursor(style.CursorPointer)).
									FocusRingOffset(-1.5).
									Label(it.Badge + " " + it.Title)
								switch {
								case linked:
									row.Style(style.Background(accInk.Alpha(0.15)))
								case focused:
									row.Style(style.Background(ink.Alpha(0.09)))
								default:
									row.Style(style.Hover(style.Background(ink.Alpha(0.07))))
								}
								row.Children(func() {
									badgeBg := ink.Alpha(0.08)
									badgeFg := ink.Alpha(0.68)
									if it.Accent || linked {
										badgeBg = accInk.Alpha(0.14)
										badgeFg = accInk
									}
									ui.Box().Style(style.Padding(1, 5), style.Radius(4), style.Background(badgeBg), style.NoShrink(true)).Children(func() {
										ui.Text(it.Badge).Style(style.FontSize(9.5), style.FontWeight(style.Semibold), style.TextColor(badgeFg))
									})
									ui.Text(it.Title).Style(style.FontSize(11.5), style.FontWeight(style.Medium), style.TextColor(ink.Alpha(0.92)), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
									if it.Hint != "" && it.Hint != it.Title {
										ui.Text(it.Hint).Style(style.FontSize(10), style.TextColor(ink.Alpha(0.58)), style.SingleLine(true), style.NoShrink(true))
									}
									if linked {
										ui.Icon(iconCheck).Style(style.FontSize(12), style.TextColor(accInk), style.NoShrink(true))
									}
								})
								row.OnClick(func() {
									applyLocatorItem(spID, rel, docTitle, it, fromSearch)
								})
							}
						})
					},
				)
			})
		}

		// Fixed-height selected source indicator so layout never shifts when a source is set or cleared.
		modelView(a, func() cards.Source { return a.cardModalSource() }, func() {
			src := a.cardModalSource()
			ui.Row().Key("card-src-current").Style(style.Height(26), style.NoShrink(true), style.Padding(0, 8), style.Radius(7), style.Background(ink.Alpha(0.05)), style.Align(style.Center), style.Gap(6)).Children(func() {
				if !src.Empty() {
					ui.Icon(cardSourceIcon(src.Kind)).Style(style.FontSize(12), style.TextColor(accInk), style.NoShrink(true))
					lbl := src.DisplayLabel()
					if src.SpaceID != "" {
						if sp := a.state.Get(src.SpaceID); sp != nil {
							lbl = sp.Name + " · " + lbl
						}
					}
					ui.Text(lbl).Style(style.FontSize(11.5), style.TextColor(ink.Alpha(0.9)), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					if badge := cardSourceLocatorBadge(src.Locator); badge != "" && !strings.Contains(lbl, badge) {
						ui.Box().Style(style.Padding(1, 6), style.Radius(5), style.Background(accInk.Alpha(0.14)), style.NoShrink(true)).Children(func() {
							ui.Text(badge).Style(style.FontSize(10.5), style.FontWeight(style.Medium), style.TextColor(accInk), style.SingleLine(true), style.MaxWidth(120))
						})
					}
				} else {
					ui.Text(i18n.T("未设置来源")).Style(style.FontSize(11.5), style.TextColor(ink.Alpha(0.6)), style.Grow(1), style.SingleLine(true))
				}
			})
		})

		// Mode body filling the remaining height steadily.
		type srcModeKey struct {
			tab         int
			kind        string
			headingOpen bool
			headingMode string
		}
		modelView(a, func() srcModeKey { return srcModeKey{m.sourceTab, m.sourceKind, m.headingOpen, m.headingMode} }, func() {
			if m.headingOpen && a.cardModalHasLocatorSource() && !(m.sourceTab == 0 && strings.Contains(m.sourceQuery, "#")) {
				type locPickerKey struct {
					sp, path, label, loc, mode string
					idx                        int
				}
				modelView(a, func() locPickerKey {
					return locPickerKey{m.sourceSpace, m.sourcePath, m.sourceLabel, m.sourceLoc, m.headingMode, m.headingIdx}
				}, func() {
					spID, rel, docTitle, mode, query, _, fromSearch := resolveLocatorTarget()
					renderLocatorPicker(spID, rel, docTitle, mode, query, fromSearch)
				})
				return
			}
			if m.sourceTab == 0 {
				ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(6)).Children(func() {
					// Space filter pills.
					modelView(a, func() string { return m.sourceScope }, func() {
						uiscroll.Wrap(
							"card-src-scopes",
							uiscroll.Options{Horizontal: true, Track: m.scopeScroll.Track()},
							[]style.Attr{style.Height(31), style.NoShrink(true)},
							[]style.Attr{style.Padding(1, 2, 0, 2)},
							func() {
								ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
									pill := func(id, label string) {
										on := m.sourceScope == id
										p := ui.ButtonBase().Key("card-src-scope:"+id).
											Style(style.Height(21), style.Padding(0, 7), style.Radius(10), style.Align(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).
											FocusRingOffset(-1.5).Label(label)
										if on {
											p.Style(style.Background(accInk.Alpha(0.16)), style.BorderWidth(1), style.BorderColor(accInk.Alpha(0.48)))
										} else {
											p.Style(style.Background(ink.Alpha(0.05)), style.Hover(style.Background(ink.Alpha(0.1))))
										}
										p.Children(func() {
											fg := ink.Alpha(0.78)
											if on {
												fg = accInk
											}
											ui.Text(label).Style(style.FontSize(10.5), style.TextColor(fg), style.SingleLine(true))
										})
										p.OnClick(func() {
											m.sourceScope = id
											a.modelChanged()
										})
									}
									pill("", i18n.T("全部空间"))
									for _, sp := range a.state.Spaces {
										if sp == nil {
											continue
										}
										pill(sp.ID, sp.Name)
									}
								})
							},
						)
					})

					// Search field reusing ArcMD's space trees + fuzzy + full-text search index.
					// Typing "#" (or "文档名#标题") switches the list into heading hierarchy selection.
					searchRow := ui.Row().Style(style.Height(28), style.NoShrink(true), style.Radius(7), style.Padding(0, 8), style.Gap(6), style.Align(style.Center), style.Background(field(mt)), style.BorderWidth(1), style.BorderColor(ink.Alpha(0.1)))
					searchRow.Children(func() {
						ui.Icon(iconSearch).Style(style.FontSize(12.5), style.TextColor(ink.Alpha(0.5)))
						sInp := a.textInput(&m.sourceQuery).Placeholder(i18n.T("搜索文档，或输入 # 选择标题定位…"))
						sInp.OnTextKey(handleLocatorKey)
						sInp.Key("card-src-search").
							Style(style.Grow(1), style.MinWidth(0), style.FontSize(11.5), style.Background(style.Transparent), style.BorderWidth(0), style.Padding(0, 0)).
							Tooltip(i18n.T("搜索空间文档；选定文档后可在下方定位框输入 # 标题、b 折叠块、p 页码、c 章节"))
						a.glassInput(sInp.Element)
					})

					// Fixed-flex scrollable candidate list (or smart locator picker when triggered from search).
					type candKey struct {
						scope, query, selSp, selPath, selLoc string
						headingIdx                           int
						searchSeq                            uint64
						treesGen                             uint64
					}
					modelView(a, func() candKey {
						return candKey{m.sourceScope, m.sourceQuery, m.sourceSpace, m.sourcePath, m.sourceLoc, m.headingIdx, a.search.indexedSeq, a.pageTreesGen}
					}, func() {
						if spID, rel, docTitle, mode, query, active, fromSearch := resolveLocatorTarget(); active && fromSearch {
							renderLocatorPicker(spID, rel, docTitle, mode, query, true)
							return
						}
						cands := a.cardSourceCandidates(m.sourceScope, m.sourceQuery)
						if len(cands) == 0 {
							ui.Box().Style(style.Grow(1), style.MinHeight(64), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
								ui.Text(i18n.T("未找到匹配的空间文档")).Style(style.FontSize(11.5), style.TextColor(ink.Alpha(0.62)))
							})
							return
						}
						uiscroll.Wrap(
							"card-src-list",
							uiscroll.Options{Vertical: true, Track: m.sourceScroll.Track()},
							[]style.Attr{style.Grow(1), style.MinHeight(64)},
							[]style.Attr{style.Padding(2, 2, 2, 2)},
							func() {
								ui.Column().Style(style.Gap(2)).Children(func() {
									for i, cand := range cands {
										idx := i
										cand := cand
										chosen := m.sourceSpace == cand.SpaceID && strings.EqualFold(m.sourcePath, cand.RelPath)
										row := ui.Row().Key(fmt.Sprintf("card-src-cand:%d:%s:%s", idx, cand.SpaceID, cand.RelPath)).
											Style(style.Padding(4, 7), style.Radius(6), style.Gap(7), style.Align(style.Center), style.Cursor(style.CursorPointer)).
											FocusRingOffset(-1.5).
											Label(cand.Title + " " + cand.SpaceName)
										if chosen {
											row.Style(style.Background(accInk.Alpha(0.14)))
										} else {
											row.Style(style.Hover(style.Background(ink.Alpha(0.07))))
										}
										row.Children(func() {
											ui.Icon(cardSourceIcon(cand.Kind)).Style(style.FontSize(12.5), style.TextColor(accInk), style.NoShrink(true))
											ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
												ui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
													ui.Text(cand.Title).Style(style.FontSize(11.5), style.FontWeight(style.Medium), style.TextColor(ink.Alpha(0.92)), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
													sub := cand.SpaceName
													if cand.Hint != "" && cand.Hint != cand.SpaceName {
														sub = cand.Hint
													}
													ui.Text(sub).Style(style.FontSize(10), style.TextColor(ink.Alpha(0.62)), style.SingleLine(true), style.NoShrink(true))
												})
												if cand.Snippet != "" {
													ui.Text(cand.Snippet).Style(style.FontSize(10), style.TextColor(ink.Alpha(0.7)), style.SingleLine(true))
												}
											})
											if chosen {
												ui.Icon(iconCheck).Style(style.FontSize(12), style.TextColor(accInk), style.NoShrink(true))
											}
										})
										row.OnClick(func() {
											a.applyCardModalSourceCandidate(cand)
										})
									}
								})
							},
						)
					})
				})
			} else {
				// Manual / URL source editor inside the same fixed-height container.
				ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(8)).Children(func() {
					ui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
						for _, sk := range []struct{ id, name string }{
							{cards.SourceURL, i18n.T("网址")},
							{cards.SourceDoc, i18n.T("文档")},
							{cards.SourceEPUB, "EPUB"},
							{cards.SourceHTML, "HTML"},
							{cards.SourcePDF, "PDF"},
						} {
							sk := sk
							on := m.sourceKind == sk.id || (m.sourceKind == "" && sk.id == cards.SourceURL)
							b := ui.ButtonBase().Key("card-src-kind:"+sk.id).Style(style.Height(23), style.Padding(0, 7), style.Radius(6), style.Align(style.Center), style.Cursor(style.CursorPointer)).Label(sk.name)
							if on {
								b.Style(style.Background(accentFill(a.look)))
							} else {
								b.Style(style.Background(ink.Alpha(0.06)))
							}
							b.Children(func() {
								fg := ink.Alpha(0.75)
								if on {
									fg = white
								}
								ui.Text(sk.name).Style(style.FontSize(11), style.TextColor(fg))
							})
							b.OnClick(func() {
								m.sourceKind = sk.id
								a.modelChanged()
							})
						}
					})
					if m.sourceKind == cards.SourceURL || m.sourceKind == "" {
						uInp := a.textInput(&m.sourceURL).Placeholder("https://…").Key("card-src-url").Style(style.Height(30), style.Radius(7), style.Padding(0, 8), style.FontSize(12), style.Background(field(mt)))
						a.glassInput(uInp)
					} else {
						pInp := a.textInput(&m.sourcePath).Placeholder(i18n.T("空间内路径（如 书库/认知觉醒.epub）")).Key("card-src-path").Style(style.Height(30), style.Radius(7), style.Padding(0, 8), style.FontSize(12), style.Background(field(mt)))
						a.glassInput(pInp)
					}
					ui.Spacer()
				})
			}
		})

		// Shared citation display name + smart locator row pinned to bottom of source panel.
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			lblInp := a.textInput(&m.sourceLabel).Placeholder(i18n.T("出处显示名")).Key("card-src-label").Style(style.Grow(1), style.MinWidth(0), style.Height(26), style.Radius(7), style.Padding(0, 7), style.FontSize(11), style.Background(field(mt)))
			a.glassInput(lblInp)

			locPlaceholder := func() string {
				switch a.cardModalEffectiveSourceKind() {
				case cards.SourceDoc:
					return i18n.T("# 标题 / b 折叠块")
				case cards.SourcePDF:
					return i18n.T("p 页码 (page=12)")
				case cards.SourceEPUB, cards.SourceHTML:
					return i18n.T("c 章节 (chapter=1)")
				default:
					return i18n.T("定位 (# / b / p / c)")
				}
			}
			locTooltip := func() string {
				switch a.cardModalEffectiveSourceKind() {
				case cards.SourceDoc:
					return i18n.T("输入 # 选择文档标题层级，输入 b 选择可折叠块（折叠块/嵌套列表/长代码块）")
				case cards.SourcePDF:
					return i18n.T("输入 p 选择 PDF 页码或目录定位（如 p12 或 page=12）")
				case cards.SourceEPUB, cards.SourceHTML:
					return i18n.T("输入 c 选择电子书章节定位（如 c3 或 chapter=3）")
				default:
					return i18n.T("选定来源文档后支持快捷定位：# 标题 · b 折叠块 · p PDF页码 · c 章节")
				}
			}

			modelView(a, a.cardModalEffectiveSourceKind, func() {
				locInp := a.textInput(&m.sourceLoc).Placeholder(locPlaceholder())
				locInp.OnTextKey(handleLocatorKey)
				locInp.Key("card-src-loc").
					Style(style.Width(122), style.Height(26), style.Radius(7), style.Padding(0, 7), style.FontSize(11), style.Background(field(mt))).
					Tooltip(locTooltip())
				a.glassInput(locInp.Element)
			})

			type btnKey struct {
				hasSrc bool
				kind   string
				open   bool
			}
			modelView(a, func() btnKey {
				return btnKey{a.cardModalHasLocatorSource(), a.cardModalEffectiveSourceKind(), m.headingOpen}
			}, func() {
				if !a.cardModalHasLocatorSource() {
					return
				}
				srcKind := a.cardModalEffectiveSourceKind()
				on := m.headingOpen
				ic := iconHash
				lbl := i18n.T("选择标题定位")
				switch srcKind {
				case cards.SourcePDF:
					ic = iconFile
					lbl = i18n.T("选择页码定位")
				case cards.SourceEPUB, cards.SourceHTML:
					ic = iconBookOpen
					lbl = i18n.T("选择章节定位")
				}
				btn := ui.ButtonBase().Key("card-src-heading-btn").
					Style(style.Width(26), style.Height(26), style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).
					Label(lbl).Tooltip(locTooltip())
				if on {
					btn.Style(style.Background(accInk.Alpha(0.18)), style.BorderWidth(1), style.BorderColor(accInk.Alpha(0.45)))
				} else {
					btn.Style(style.Background(ink.Alpha(0.06)), style.Hover(style.Background(ink.Alpha(0.12))))
				}
				btn.Children(func() {
					fg := ink.Alpha(0.76)
					if on {
						fg = accInk
					}
					ui.Icon(ic).Style(style.FontSize(12.5), style.TextColor(fg))
				})
				btn.OnClick(func() {
					m.headingOpen = !m.headingOpen
					m.headingIdx = 0
					if m.headingOpen {
						m.headingMode = cardDefaultLocatorMode(srcKind)
						if strings.TrimSpace(m.sourceLoc) == "" {
							switch m.headingMode {
							case locModeHeading:
								m.sourceLoc = "#"
							case locModePage:
								m.sourceLoc = "page="
							case locModeChapter:
								m.sourceLoc = "chapter="
							}
						}
					} else {
						m.headingMode = ""
					}
					a.modelChanged()
				})
			})
		})
	})
}

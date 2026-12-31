package editor

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/bookdoc"
	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/pdf"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	bookDefaultInlineH = float32(480)
	bookMinInlineH     = float32(260)
	bookMaxInlineH     = float32(780)
	bookRestH          = float32(244)
	htmlRestH          = float32(340)
	bookMargin         = float32(14)
)

type embedBookCache struct {
	rev uint64
	doc *bookdoc.Document
	err error
}

// IsHTMLURL reports whether raw points to an .html or .htm resource.
func IsHTMLURL(raw string) bool {
	clean := stripURLRef(raw)
	low := strings.ToLower(path.Base(clean))
	return (len(low) > len(".html") && strings.HasSuffix(low, ".html")) ||
		(len(low) > len(".htm") && strings.HasSuffix(low, ".htm"))
}

// IsEPUBURL reports whether raw points to an .epub resource.
func IsEPUBURL(raw string) bool {
	clean := stripURLRef(raw)
	low := strings.ToLower(path.Base(clean))
	return len(low) > len(".epub") && strings.HasSuffix(low, ".epub")
}

// IsBookURL reports whether raw points to an .html, .htm, or .epub resource.
func IsBookURL(raw string) bool {
	return IsHTMLURL(raw) || IsEPUBURL(raw)
}

func stripURLRef(raw string) string {
	clean, _, _ := strings.Cut(strings.TrimSpace(raw), "#")
	clean, _, _ = strings.Cut(clean, "?")
	if decoded, err := url.PathUnescape(clean); err == nil {
		clean = decoded
	}
	return strings.ReplaceAll(clean, `\`, "/")
}

// ParseBookURLRef splits a book/HTML URL into its file path, optional 1-based
// chapter number (#chapter=N, #ch=N, or #N for EPUB), and optional #anchor.
func ParseBookURLRef(raw string) (cleanURL string, chapter1Based int, anchor string) {
	base, frag, hasFrag := strings.Cut(strings.TrimSpace(raw), "#")
	cleanURL = strings.TrimSpace(base)
	if !hasFrag {
		return cleanURL, 0, ""
	}
	frag = strings.TrimSpace(frag)
	if frag == "" {
		return cleanURL, 0, ""
	}
	if left, right, hasSub := strings.Cut(frag, "#"); hasSub {
		_, ch, anc1 := ParseBookURLRef(cleanURL + "#" + left)
		if ch > 0 {
			return cleanURL, ch, unescapeBookFrag(right)
		}
		if anc1 != "" {
			return cleanURL, 0, anc1
		}
		return cleanURL, 0, unescapeBookFrag(right)
	}
	isEPUB := IsEPUBURL(cleanURL)
	for part := range strings.SplitSeq(frag, "&") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		low := strings.ToLower(part)
		if strings.HasPrefix(low, "chapter=") {
			if n, err := strconv.Atoi(strings.TrimSpace(part[8:])); err == nil && n >= 1 {
				chapter1Based = n
			}
			continue
		}
		if strings.HasPrefix(low, "ch=") {
			if n, err := strconv.Atoi(strings.TrimSpace(part[3:])); err == nil && n >= 1 {
				chapter1Based = n
			}
			continue
		}
		if strings.HasPrefix(low, "id=") {
			anchor = unescapeBookFrag(part[3:])
			continue
		}
		if strings.HasPrefix(low, "anchor=") {
			anchor = unescapeBookFrag(part[7:])
			continue
		}
		if isEPUB && chapter1Based == 0 {
			if n, err := strconv.Atoi(part); err == nil && n >= 1 {
				chapter1Based = n
				continue
			}
		}
		if anchor == "" {
			anchor = unescapeBookFrag(part)
		}
	}
	return cleanURL, chapter1Based, anchor
}

func unescapeBookFrag(s string) string {
	s = strings.TrimSpace(s)
	if dec, err := url.PathUnescape(s); err == nil {
		return dec
	}
	return s
}

// WithBookURLChapter returns raw with "#chapter=N" set (or stripped when <= 1).
func WithBookURLChapter(raw string, chapter1Based int) string {
	clean, _, _ := ParseBookURLRef(raw)
	if chapter1Based <= 1 {
		return clean
	}
	return fmt.Sprintf("%s#chapter=%d", clean, chapter1Based)
}

func isBookEmbed(b *document.Block) bool {
	return b != nil && b.Kind == "image" && IsBookURL(b.URL)
}

func (e *Editor) startBookBrowsing(id string) {
	e.bookBrowsing = id
	e.bookFocusPending = id != ""
	e.ready = false
	e.updateAfter(0)
}

func (e *Editor) openBookModal(id string) {
	if id == "" {
		return
	}
	e.bookModalID = id
	e.bookModalFocusPending = true
	e.ready = false
	e.updateAfter(0)
}

// BrowseBookBlock activates inline interactive scrolling for embedded book block id.
func (e *Editor) BrowseBookBlock(id string) {
	e.startBookBrowsing(id)
}

// OpenBookModal opens the full-window modal reader for embedded book block id.
func (e *Editor) OpenBookModal(id string) {
	e.openBookModal(id)
}

func (e *Editor) closeBookModal(id string) {
	e.bookModalID = ""
	e.ready = false
	if e.bookBrowsing == id {
		e.bookFocusPending = true
	} else {
		e.Focus()
	}
	e.updateAfter(0)
}

func (e *Editor) bookCurrentChapterForBlock(b *document.Block, doc *bookdoc.Document) int {
	if b == nil || doc == nil || doc.ChapterCount() == 0 {
		return 0
	}
	_, pinned, _ := ParseBookURLRef(b.URL)
	ch := 0
	if pinned >= 1 {
		ch = pinned - 1
	}
	if e.bookRestChapters != nil {
		if cur, ok := e.bookRestChapters[b.ID]; ok {
			ch = cur
		}
	}
	return min(max(ch, 0), doc.ChapterCount()-1)
}

func (e *Editor) bookViewerForBlock(b *document.Block) *BookViewer {
	if b == nil {
		return nil
	}
	cleanURL, pinned, anchor := ParseBookURLRef(b.URL)
	var doc *bookdoc.Document
	var rev uint64
	var err error
	if e.loadBook != nil {
		doc, rev, err = e.loadBook(cleanURL)
	}
	if e.books == nil {
		e.books = map[string]*BookViewer{}
	}
	if e.bookEmbedRev == nil {
		e.bookEmbedRev = map[string]uint64{}
	}
	v, ok := e.books[b.ID]
	if !ok || e.bookEmbedRev[b.ID] != rev || v.Doc != doc {
		if ok && v != nil {
			v.ClearBitmaps()
		}
		v = NewBookViewer(doc, err)
		if doc != nil && doc.ChapterCount() > 0 {
			startCh := 0
			if pinned >= 1 {
				startCh = min(pinned-1, doc.ChapterCount()-1)
			}
			if e.bookRestChapters != nil {
				if rp, has := e.bookRestChapters[b.ID]; has {
					startCh = min(max(rp, 0), doc.ChapterCount()-1)
				}
			}
			if anchor != "" {
				v.GoToChapterAnchor(startCh, anchor, true)
			} else {
				v.GoToChapter(startCh, true)
			}
		}
		e.books[b.ID] = v
		e.bookEmbedRev[b.ID] = rev
	}
	return v
}

func (e *Editor) pinBookBlockChapter(id string, ch1Based int) {
	if e.ReadOnly {
		return
	}
	b := e.blockByID(id)
	if b == nil || !isBookEmbed(b) {
		return
	}
	nextURL := WithBookURLChapter(b.URL, ch1Based)
	if nextURL != b.URL {
		e.ReplaceImage(id, b.URL, nextURL)
	}
	if e.bookRestChapters == nil {
		e.bookRestChapters = map[string]int{}
	}
	e.bookRestChapters[id] = max(0, ch1Based-1)
	e.ready = false
}

func (e *Editor) layoutBookEmbed(r *row, o Options, gap float32) float32 {
	b := r.leaf.Block
	r.bookEmbed = true
	e.hasMediaEmbeds = true
	browsing := !e.printing && e.bookBrowsing == b.ID && e.bookModalID != b.ID
	r.bookBrowsing = browsing
	r.bookErr = ""
	r.bookError = nil
	r.bookDoc = nil

	availW := r.rect.W
	if b.ImageWidth > 140 {
		availW = min(availW, b.ImageWidth)
	}
	x := r.rect.X + (r.rect.W-availW)/2

	if browsing {
		h := bookDefaultInlineH
		if custom, ok := e.bookHeights[b.ID]; ok {
			h = max(bookMinInlineH, min(bookMaxInlineH, custom))
		}
		r.bookRect = ui.Rect{X: x, Y: r.rect.Y + bookMargin, W: availW, H: h}
		_ = e.bookViewerForBlock(b)
		r.rect.H = 2*bookMargin + h + gap
		return r.rect.H
	}

	cleanURL, _, _ := ParseBookURLRef(b.URL)
	if e.loadBook == nil {
		r.bookErr = i18n.T("无法打开文档")
		r.bookError = textlayout.ShapeText(r.bookErr, style.Of(style.Font("system-ui"), style.FontSize(13)), max(40, availW-32))
		r.bookRect = ui.Rect{X: x, Y: r.rect.Y + bookMargin, W: availW, H: 84}
		r.rect.H = 2*bookMargin + 84 + gap
		return r.rect.H
	}

	doc, rev, err := e.loadBook(cleanURL)
	if e.embedBooks == nil {
		e.embedBooks = map[string]embedBookCache{}
	}
	e.embedBooks[cleanURL] = embedBookCache{rev: rev, doc: doc, err: err}

	if err != nil || doc == nil || doc.ChapterCount() == 0 {
		msg := i18n.T("无法打开文档")
		if err != nil {
			if errors.Is(err, bookdoc.ErrEncrypted) {
				msg = i18n.T("此 EPUB 受 DRM 保护，暂不支持直接预览")
			} else {
				msg += "：" + err.Error()
			}
		}
		r.bookErr = msg
		r.bookError = textlayout.ShapeText(msg, style.Of(style.Font("system-ui"), style.FontSize(13)), max(40, availW-32))
		_, eh := r.bookError.Size()
		h := max(96, eh+54)
		r.bookRect = ui.Rect{X: x, Y: r.rect.Y + bookMargin, W: availW, H: h}
		r.rect.H = 2*bookMargin + h + gap
		return r.rect.H
	}

	r.bookDoc = doc
	h := bookRestH
	if e.printing {
		h = 216
	} else if !IsEPUBURL(cleanURL) && e.htmlWebView != nil {
		h = htmlRestH
	}
	r.bookRect = ui.Rect{X: x, Y: r.rect.Y + bookMargin, W: availW, H: h}
	r.rect.H = 2*bookMargin + h + gap
	_ = o
	return r.rect.H
}

func (e *Editor) paintBookRow(p *ui.Painter, bounds ui.Rect, r row, t *ui.Theme) bool {
	if !r.bookEmbed {
		return false
	}
	if r.bookBrowsing {
		return true // painted by interactive BookView in bookControls
	}
	dx, dy := e.visualOffset(r)
	box := r.bookRect
	box.X += bounds.X + dx
	box.Y += bounds.Y + dy

	cleanURL, pinned, _ := ParseBookURLRef(r.leaf.Block.URL)
	fileName := imageName(cleanURL)
	isEPUB := IsEPUBURL(cleanURL)
	caretSelected := !e.printing && e.focused && len(e.blocks.ids) == 0 && e.Anchor == e.Caret && e.Engine.LeafAt(e.Caret).Block.ID == r.leaf.Block.ID

	cardRad := e.page.CornerRadius(10)
	sheetRad := e.page.CornerRadius(7)
	covRad := e.page.CornerRadius(4)
	tagRad := e.page.CornerRadius(5)
	if r.bookError != nil {
		p.Fill(box, t.Background.Mix(t.Text, 0.025), cardRad)
		p.StrokeDashed(box, e.page.Caption, cardRad, 1)
		ic := iconFileCode
		if isEPUB {
			ic = iconBookOpen
		}
		p.Icon(ic, ui.Rect{X: box.X + (box.W-20)/2, Y: box.Y + 14, W: 20, H: 20}, e.page.Caption)
		ew, _ := r.bookError.Size()
		r.bookError.Draw(p, box.X+(box.W-ew)/2, box.Y+42, t.TextMuted)
		if caretSelected {
			p.Border(box, t.Accent, 2, cardRad)
		}
		return true
	}

	if r.bookDoc == nil {
		return true
	}

	desk := t.Background.Mix(t.Text, 0.035)
	p.Fill(box, desk, cardRad)
	border := e.page.CodeBorder
	strokeW := float32(1)
	switch {
	case caretSelected:
		border = t.Accent
		strokeW = 2
	case !e.printing && e.hovered(r.bookRect, 0):
		border = t.Accent.Alpha(0.45)
	}
	p.Border(box, border, strokeW, cardRad)

	// Inner reading sheet.
	pad := float32(12)
	sheet := ui.Rect{
		X: box.X + pad,
		Y: box.Y + pad,
		W: max(40, box.W-2*pad),
		H: max(40, box.H-2*pad),
	}
	p.Shadow(sheet, 7, 0, 3, 12, 0, style.RGBA(0, 0, 0, 0.08))
	p.Fill(sheet, t.Background, sheetRad)
	p.Border(sheet, e.page.TableLine, 1, sheetRad)

	v := e.bookViewerForBlock(r.leaf.Block)
	curCh := e.bookCurrentChapterForBlock(r.leaf.Block, r.bookDoc)

	p.Clip(sheet, sheetRad, func() {
		innerX := sheet.X + 16
		innerY := sheet.Y + 14
		innerW := max(40, sheet.W-32)

		var covBmp *ui.Bitmap
		if isEPUB && v != nil && sheet.W >= 320 {
			covBmp = v.CoverBitmap()
		}
		if covBmp != nil {
			const covW, covH = float32(84), float32(118)
			covRect := ui.Rect{X: innerX, Y: innerY + 2, W: covW, H: covH}
			p.Shadow(covRect, 4, 0, 2, 8, 0, style.RGBA(0, 0, 0, 0.14))
			p.Fill(covRect, style.RGB(255, 255, 255), covRad)
			p.Clip(covRect, covRad, func() {
				p.Image(covBmp, covRect, ui.Cover)
			})
			p.Border(covRect, style.RGBA(0, 0, 0, 0.10), 1, covRad)
			innerX += covW + 16
			innerW = max(40, innerW-covW-16)
		}

		// Format pill + title + author header.
		tag := "HTML"
		if isEPUB {
			tag = "EPUB"
		}
		tagLayout := textlayout.ShapeText(tag, style.Of(style.Font("system-ui"), style.FontSize(10), style.FontWeight(650)), 0)
		tw, th := tagLayout.Size()
		tagBox := ui.Rect{X: innerX, Y: innerY + 1, W: tw + 12, H: th + 4}
		p.Fill(tagBox, t.Accent.Alpha(0.12), tagRad)
		tagLayout.Draw(p, tagBox.X+6, tagBox.Y+2, t.Accent)

		docTitle := strings.TrimSpace(r.bookDoc.Title())
		if docTitle == "" {
			docTitle = fileName
		}
		titleFont := textlayout.Font{Family: "system-ui", Size: 14, Weight: 650}

		titleLayout := textlayout.ShapeText(docTitle, titleFont.Style(), max(40, innerW-tagBox.W-8))
		titleW, titleH := titleLayout.Size()
		p.Clip(ui.Rect{X: tagBox.X + tagBox.W + 8, Y: innerY - 2, W: max(20, innerW-tagBox.W-8), H: titleH + 4}, 0, func() {
			titleLayout.Draw(p, tagBox.X+tagBox.W+8, innerY-1, t.Text)
		})
		_ = titleW

		y := innerY + max(tagBox.H, titleH) + 4
		if author := strings.TrimSpace(r.bookDoc.Author()); author != "" {
			sub := author
			if isEPUB && r.bookDoc.ChapterCount() > 1 {
				sub = fmt.Sprintf("%s · %s", author, fmt.Sprintf(i18n.T("共 %d 章"), r.bookDoc.ChapterCount()))
			}
			subLayout := textlayout.ShapeText(sub, style.Of(style.Font("system-ui"), style.FontSize(11.5)), innerW)
			_, sh := subLayout.Size()
			subLayout.Draw(p, innerX, y, t.TextMuted)
			y += sh + 6
		} else if isEPUB && r.bookDoc.ChapterCount() > 1 {
			subLayout := textlayout.ShapeText(fmt.Sprintf(i18n.T("共 %d 章"), r.bookDoc.ChapterCount()), style.Of(style.Font("system-ui"), style.FontSize(11.5)), innerW)
			_, sh := subLayout.Size()
			subLayout.Draw(p, innerX, y, t.TextMuted)
			y += sh + 6
		} else {
			y += 2
		}

		p.Line(innerX, y, innerX+innerW, y, 1, e.page.TableLine)
		y += 8

		heading, paras := r.bookDoc.ChapterPreview(curCh, 4)
		if isEPUB && heading != "" && heading != docTitle {
			hLayout := textlayout.ShapeText(heading, style.Of(style.Font("system-ui"), style.FontSize(12.5), style.FontWeight(600)), innerW)
			_, hh := hLayout.Size()
			hLayout.Draw(p, innerX, y, t.Text)
			y += hh + 5
		}

		if len(paras) > 0 {
			excerpt := strings.Join(paras, "\n")
			bodyLayout := textlayout.ShapeText(excerpt, style.Of(style.Font("system-ui"), style.FontSize(12.5), style.LineHeight(1.5)), innerW)
			p.Clip(ui.Rect{X: innerX, Y: y, W: innerW, H: max(0, sheet.Y+sheet.H-y-34)}, 0, func() {
				bodyLayout.Draw(p, innerX, y, t.TextMuted)
			})
		}
	})

	if !e.printing {
		wb := e.page.Whiteboard
		bg := wb.IslandFill
		bd := wb.IslandBorder
		if bg.A == 0 {
			bg = e.page.Popover
			bd = e.page.TableLine
		}
		label := fileName
		if isEPUB && pinned > 1 {
			label = fmt.Sprintf("%s · #%d", fileName, pinned)
		}
		badge := textlayout.ShapeText(label, style.Of(style.Font("system-ui"), style.FontSize(11.5), style.FontWeight(500)), max(60, box.W*0.52))
		bw, bh := badge.Size()
		pill := ui.Rect{X: box.X + 18, Y: box.Y + box.H - bh - 20, W: min(box.W*0.56, bw+28), H: bh + 8}
		p.Fill(pill, bg, sheetRad)
		p.Border(pill, bd, 1, sheetRad)
		ic := iconFileCode
		if isEPUB {
			ic = iconBookOpen
		}
		p.Icon(ic, ui.Rect{X: pill.X + 7, Y: pill.Y + (pill.H-13)/2, W: 13, H: 13}, t.Accent)
		p.Clip(ui.Rect{X: pill.X + 23, Y: pill.Y, W: max(0, pill.W-28), H: pill.H}, 0, func() {
			badge.Draw(p, pill.X+23, pill.Y+4, t.Text)
		})
	}
	return true
}

func (e *Editor) paintBookHover(p *ui.Painter, bounds ui.Rect, d decoration, t *ui.Theme) {
	_, _, _, _ = p, bounds, d, t
}

func (e *Editor) bookURLAtCurrentChapter(id, rawURL string) string {
	b := e.blockByID(id)
	if b == nil {
		return rawURL
	}
	clean, _, anc := ParseBookURLRef(rawURL)
	if e.loadBook != nil {
		if doc, _, err := e.loadBook(clean); err == nil && doc != nil && doc.Kind() == bookdoc.KindEPUB {
			cur := e.bookCurrentChapterForBlock(b, doc)
			return WithBookURLChapter(clean, cur+1)
		}
	}
	if anc != "" {
		return clean + "#" + anc
	}
	return rawURL
}

func (e *Editor) bookControls(o Options, r row, bounds func() ui.Rect) {
	c := ui.Current()
	t := o.Theme
	box := ui.Untrack(bounds)
	b := r.leaf.Block
	id := b.ID

	clean, pinned, _ := ParseBookURLRef(b.URL)
	isEPUB := IsEPUBURL(clean)

	if id == e.bookBrowsing && e.bookModalID != id {
		v := e.bookViewerForBlock(b)
		if v == nil {
			return
		}

		if e.bookFocusPending {
			v.Focus()
			e.bookFocusPending = false
		}
		var pinFn func(int)
		if !e.ReadOnly && isEPUB {
			pinFn = func(ch1 int) { e.pinBookBlockChapter(id, ch1) }
		}
		var splitFn func(int, string)
		if e.openBook != nil {
			splitFn = func(ch1 int, anc string) {
				target := clean
				if isEPUB {
					target = WithBookURLChapter(clean, ch1)
				} else if anc != "" {
					target = clean + "#" + anc
				}
				e.openBook(target, true)
			}
		}
		var revealFn func()
		if o.RevealImage != nil {
			revealFn = func() { o.RevealImage(clean) }
		}
		var browserFn func()
		if !isEPUB && e.openBookInBrowser != nil {
			browserFn = func() { e.openBookInBrowser(clean) }
		}
		var extImgFn func(string) ImageResource
		if e.loadBookExternalImg != nil {
			extImgFn = func(src string) ImageResource {
				return e.loadBookExternalImg(clean, src)
			}
		}

		var wvFn func() HTMLWebView
		if !isEPUB && e.htmlWebView != nil {
			url := b.URL
			slot := "browse:" + id
			wvFn = func() HTMLWebView { return e.htmlWebView(url, slot, false) }
		}

		card := ui.Column().Key("inline-book:"+id).Style(style.Position(style.Absolute), style.Left(box.X), style.Top(box.Y), style.Radius(10), style.Background(t.Background), style.BorderWidth(1.25), style.BorderColor(t.Accent.Alpha(0.45)), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 18, Spread: 0, Color: e.page.MathShadow}), style.Overflow(style.Clip)).Style(style.Width(box.W), style.Height(box.H))

		ui.Watch(bounds, func(box, _ ui.Rect) {
			card.Style(style.Left(box.X), style.Top(box.Y), style.Width(box.W), style.Height(box.H))
		})
		card.Children(func() {
			BookView(v, BookOptions{
				Theme:             t,
				Page:              e.page,
				Title:             imageName(clean),
				Compact:           true,
				Async:             e.asyncPDF,
				FontSize:          e.readingSize,
				LineHeight:        e.readingLine,
				FontFamily:        e.fontFamily,
				LatinFontFamily:   e.latinFontFamily,
				PinnedChapter:     pinned,
				PinChapter:        pinFn,
				ExpandModal:       func() { e.openBookModal(id) },
				OpenSplit:         splitFn,
				RevealFile:        revealFn,
				OpenInBrowser:     browserFn,
				OpenExternalURL:   e.openLink,
				LoadExternalImage: extImgFn,
				WebView:           wvFn,
				Done: func() {
					if e.bookRestChapters == nil {
						e.bookRestChapters = map[string]int{}
					}
					e.bookRestChapters[id] = v.CurrentChapter
					e.bookBrowsing = ""
					e.ready = false
					e.Focus()
				},
			})
		})

		return
	}

	// Error recovery buttons on failed book card.
	if r.bookError != nil {
		btnRow := ui.Row().Key("book-err-btns:"+id).Style(style.Position(style.Absolute), style.Left(box.X), style.Top(box.Y+box.H-38), style.Width(box.W), style.Height(30), style.Gap(8), style.Justify(style.Center), style.Align(style.Center))
		btnRow.Children(func() {
			if !e.ReadOnly && o.ReplaceImage != nil {
				rep := ui.ButtonBase().Key("rep").Style(style.Height(26), style.Padding(0, 10, 0, 10), style.Radius(7), style.Background(e.page.Popover), style.BorderWidth(1), style.BorderColor(e.page.TableLine), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer))
				rep.Style(style.Hover(style.Background(e.page.Hover)))
				rep.Children(func() {
					ui.Text(i18n.T("重新选择文件…")).Style(style.FontSize(12), style.TextColor(t.Text))
				})
				rep.OnClick(func() {
					o.ReplaceImage(id, b.URL)
				})
			}
			if o.RevealImage != nil {
				rev := ui.ButtonBase().Key("rev").Style(style.Height(26), style.Padding(0, 10, 0, 10), style.Radius(7), style.Background(e.page.Popover), style.BorderWidth(1), style.BorderColor(e.page.TableLine), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer))
				rev.Style(style.Hover(style.Background(e.page.Hover)))
				rev.Children(func() {
					ui.Text(i18n.T("在文件夹中显示")).Style(style.FontSize(12), style.TextColor(t.Text))
				})
				rev.OnClick(func() {
					o.RevealImage(clean)
				})
			}
		})
		return
	}

	if r.bookDoc == nil {
		return
	}

	kindPrefix := "HTML: "
	openLabel := i18n.T("打开 HTML")
	if isEPUB {
		kindPrefix = "EPUB: "
		openLabel = i18n.T("打开 EPUB")
	}
	var liveRestWV HTMLWebView
	if !isEPUB && e.htmlWebView != nil && e.bookModalID != id {
		liveRestWV = e.htmlWebView(b.URL, "rest:"+id, true)
	}
	useLiveRest := liveRestWV != nil && liveRestWV.Native() != nil
	if useLiveRest {
		sheet := ui.Rect{
			X: box.X + 12,
			Y: box.Y + 12,
			W: max(40, box.W-24),
			H: max(40, box.H-24),
		}
		ui.WebView(liveRestWV.Native()).Key("book-html-rest-wv:"+id).
			Style(style.Position(style.Absolute), style.Left(sheet.X), style.Top(sheet.Y), style.Radius(7)).Style(style.Width(sheet.W), style.Height(sheet.H))
	}
	hit := ui.Box().Key("book-rest:"+id).Style(style.Position(style.Absolute), style.Left(box.X), style.Top(box.Y), style.Cursor(style.CursorPointer)).Style(style.Width(box.W), style.Height(max(24, box.H))).Focusable().Role(ui.RoleButton).
		Label(kindPrefix + imageName(b.URL))
	hitHover := hoverSignal(hit)
	ui.Effect(func() {
		if hitHover.Get() {
			e.hoverID = e.hoverIDForLeaf(r.leaf)
		}
	})
	hit.OnClick(func() {
		e.FocusBlock(id)
	})
	hit.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 {
			e.openBookModal(id)
			e.invalidate()
		}
	})
	hit.OnShortcut(0, ui.KeyEnter, func() { e.openBookModal(id); e.invalidate() })
	hit.Style(style.Focused(style.BorderWidth(2), style.BorderColor(t.Accent), style.Radius(10)))

	hit.OnKey(func(ev ui.KeyEvent) bool {
		switch ev.Key {
		case ui.KeyBackspace, ui.KeyDelete:
			if e.ReadOnly {
				e.refused = true
				e.invalidate()
				return true
			}
			e.deleteAtomicBlock(id, ev.Key == ui.KeyBackspace)
			e.Focus()
			return true
		case ui.KeyLeft:
			if isEPUB {
				e.stepRestBookChapter(b, r.bookDoc, -1)
				return true
			}
		case ui.KeyRight:
			if isEPUB {
				e.stepRestBookChapter(b, r.bookDoc, 1)
				return true
			}
		case ui.KeyUp:
			e.SetSelection(max(0, r.leaf.Start-1), max(0, r.leaf.Start-1))
			e.Focus()
			return true
		case ui.KeyDown:
			e.SetSelection(min(e.Len(), r.leaf.End+1), min(e.Len(), r.leaf.End+1))
			e.Focus()
			return true
		}
		return false
	})
	glassContextMenu(hit, c.Theme(), e.page, func(m *PopupMenu) {
		curCh := e.bookCurrentChapterForBlock(b, r.bookDoc)
		GlassMenuItem(m, iconMaximize, i18n.T("全屏阅读")).OnClick(func() {
			e.openBookModal(id)
		})
		GlassMenuItem(m, iconBookOpen, i18n.T("内联浏览")).OnClick(func() {
			e.startBookBrowsing(id)
		})
		if e.openBook != nil {
			GlassMenuItem(m, iconExternalSplit, i18n.T("在分屏中阅读")).OnClick(func() {
				e.openBook(e.bookURLAtCurrentChapter(id, b.URL), true)
			})
			GlassMenuItem(m, iconFileDoc, openLabel).OnClick(func() {
				e.openBook(e.bookURLAtCurrentChapter(id, b.URL), false)
			})
		}
		if !e.ReadOnly && isEPUB {
			m.Separator()
			GlassMenuItem(m, iconBookmark, fmt.Sprintf(i18n.T("在文档中固定第 %d 章"), curCh+1)).OnClick(func() {
				e.pinBookBlockChapter(id, curCh+1)
			})
		}
		if !isEPUB && e.openBookInBrowser != nil {
			m.Separator()
			GlassMenuItem(m, iconGlobe, i18n.T("在默认浏览器中打开")).OnClick(func() {
				e.openBookInBrowser(clean)
			})
		}
		if o.RevealImage != nil {
			m.Separator()
			GlassMenuItem(m, iconExternalLink, i18n.T("在文件夹中显示")).OnClick(func() {
				o.RevealImage(clean)
			})
		}
		if !e.ReadOnly {
			m.Separator()
			GlassDangerMenuItem(m, iconTrash, i18n.T("删除")).OnClick(func() {
				e.deleteAtomicBlock(id, true)
				e.Focus()
			})
		}
	})

	wb := e.page.Whiteboard
	bg := wb.IslandFill
	bd := wb.IslandBorder
	if bg.A == 0 {
		bg = e.page.Popover
		bd = e.page.TableLine
	}

	if useLiveRest {
		badgeRow := ui.Row().Key("book-html-badge:"+id).Style(style.Position(style.Absolute), style.Left(box.X+18), style.Top(box.Y+box.H-40), style.Height(26), style.Padding(0, 8, 0, 8), style.Gap(5), style.Radius(7), style.Align(style.Center), style.Background(bg), style.BorderWidth(1), style.BorderColor(bd)).PassThrough(true)
		badgeRow.Children(func() {
			ui.Icon(iconFileCode).Style(style.FontSize(13), style.TextColor(t.Accent))
			ui.Text(imageName(clean)).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(t.Text), style.MaxWidth(max(60, box.W*0.52)), style.MaxLines(1))
		})
	}

	stepperHover := ui.NewSignal(false)
	if isEPUB && r.bookDoc.ChapterCount() > 1 {
		cnt := r.bookDoc.ChapterCount()
		stepper := ui.Row().Key("book-step:"+id).Style(style.Position(style.Absolute), style.Right(e.width-box.X-box.W+18), style.Top(box.Y+box.H-40), style.Height(26), style.Padding(0, 4, 0, 4), style.Gap(2), style.Radius(7), style.Align(style.Center), style.Background(bg), style.BorderWidth(1), style.BorderColor(bd))
		stepper.Children(func() {
			ui.DynamicOn(func() int { e.mount.revision.Get(); return e.bookCurrentChapterForBlock(b, r.bookDoc) }, func(curCh int) {

				prev := ui.ButtonBase().Key("prev").Style(style.Width(20), style.Height(20)).Style(style.Radius(5), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Disabled(curCh <= 0).Tooltip(i18n.T("上一章"))
				if curCh > 0 {
					prev.Style(style.Hover(style.Background(e.page.Hover)))
				}
				prevFg := t.Text
				if curCh <= 0 {
					prevFg = t.TextMuted.Alpha(0.35)
				}
				prev.Children(func() {
					ui.Icon(iconChevronLeft).Style(style.FontSize(12), style.TextColor(prevFg))
				})
				prev.OnClick(func() {
					e.stepRestBookChapter(b, r.bookDoc, -1)
				})

				ui.Textf(i18n.T("第 %d / %d 章"), curCh+1, cnt).
					Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(t.TextMuted), style.Padding(0, 5, 0, 5), style.NoWrap(true))

				next := ui.ButtonBase().Key("next").Style(style.Width(20), style.Height(20)).Style(style.Radius(5), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Disabled(curCh >= cnt-1).Tooltip(i18n.T("下一章"))
				if curCh < cnt-1 {
					next.Style(style.Hover(style.Background(e.page.Hover)))
				}
				nextFg := t.Text
				if curCh >= cnt-1 {
					nextFg = t.TextMuted.Alpha(0.35)
				}
				next.Children(func() {
					ui.Icon(iconChevronRight).Style(style.FontSize(12), style.TextColor(nextFg))
				})
				next.OnClick(func() {
					e.stepRestBookChapter(b, r.bookDoc, 1)
				})
			})
		})
		stepper.OnHover(stepperHover.Set)
	}

	if e.bookModalID == "" {
		pillsRow := ui.Row().Key("book-pills:"+id).Style(style.Position(style.Absolute), style.Right(e.width-box.X-box.W+16), style.Top(box.Y+14), style.Height(28), style.Gap(6), style.Align(style.Center))
		pillsHover := hoverSignal(pillsRow)
		showPills := func() bool { return hitHover.Get() || stepperHover.Get() || pillsHover.Get() || hit.Focused() }
		pillsRow.Hidden(func() bool { return !showPills() })
		pillsRow.Children(func() {
			addPill := func(key string, icon *ui.SVG, label string, onClick func()) {
				btn := ui.ButtonBase().Key(key).Style(style.Height(26), style.Padding(0, 9, 0, 9), style.Gap(5), style.Radius(7), style.Align(style.Center), style.Background(bg), style.BorderWidth(1), style.BorderColor(bd), style.Cursor(style.CursorPointer))
				hover := hoverSignal(btn)
				fg := func() style.Color {
					if hover.Get() {
						return t.Accent
					}
					return e.page.Caption
				}
				btn.Style(style.Hover(style.Background(t.Background), style.BorderColor(t.Accent.Alpha(0.45))))
				btn.Children(func() {
					ui.Icon(icon).Style(style.FontSize(12.5), style.TextColor(fg))
					ui.Text(label).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(fg), style.NoWrap(true))
				})
				btn.OnClick(func() {
					if showPills() {
						onClick()
					}
				})
			}
			addPill("browse", iconOutline, i18n.T("内联浏览"), func() { e.startBookBrowsing(id) })
			addPill("expand", iconMaximize, i18n.T("全屏阅读"), func() { e.openBookModal(id) })
			if e.openBook != nil {
				ic := iconFileCode
				if isEPUB {
					ic = iconBookOpen
				}
				addPill("open", ic, openLabel, func() {
					e.openBook(e.bookURLAtCurrentChapter(id, b.URL), false)
				})
				addPill("split", iconExternalSplit, i18n.T("在分屏中阅读"), func() {
					e.openBook(e.bookURLAtCurrentChapter(id, b.URL), true)
				})
			}
		})
	}
}

func (e *Editor) stepRestBookChapter(b *document.Block, doc *bookdoc.Document, delta int) {
	if b == nil || doc == nil || doc.ChapterCount() <= 1 {
		return
	}
	cur := e.bookCurrentChapterForBlock(b, doc)
	next := min(max(cur+delta, 0), doc.ChapterCount()-1)
	if next == cur {
		return
	}
	if e.bookRestChapters == nil {
		e.bookRestChapters = map[string]int{}
	}
	e.bookRestChapters[b.ID] = next
	if v, ok := e.books[b.ID]; ok && v != nil {
		v.GoToChapter(next, true)
	}
	e.ready = false
	e.invalidate()
}

// bookModalView renders a full-window HTML/EPUB reader modal over the editor when e.bookModalID != "".
func (e *Editor) bookModalView(o Options) {
	c := ui.Current()
	if e.bookModalID == "" || e.printing {
		return
	}
	b := e.blockByID(e.bookModalID)
	if b == nil || !isBookEmbed(b) {
		e.bookModalID = ""
		return
	}
	v := e.bookViewerForBlock(b)
	if v == nil {
		e.bookModalID = ""
		return
	}
	if e.bookModalFocusPending {
		v.Focus()
		e.bookModalFocusPending = false
	}
	t := o.Theme

	winW, winH := c.Size().Get().Width, c.Size().Get().Height
	w := min(float32(1260), max(360, winW-44))
	h := min(float32(860), max(300, winH-44))
	clean, pinned, _ := ParseBookURLRef(b.URL)
	isEPUB := IsEPUBURL(clean)

	themedOverlay(func() {
		backdrop := ui.Box().Key("book-modal-bg").Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(e.page.Scrim), style.Align(style.Center), style.Justify(style.Center)).Modal()
		backdrop.OnClick(func() {
		})
		backdrop.OverlayShortcut(0, ui.KeyEscape, func() {
			if !v.FindOpen {
				if e.bookRestChapters == nil {
					e.bookRestChapters = map[string]int{}
				}
				e.bookRestChapters[b.ID] = v.CurrentChapter
				e.closeBookModal(b.ID)
				return
			}
		})
		backdrop.Children(func() {
			wb := e.page.Whiteboard
			hdrBg := wb.IslandFill
			hdrBd := wb.IslandBorder
			if hdrBg.A == 0 {
				hdrBg = e.page.Popover
				hdrBd = e.page.TableLine
			}
			panel := ui.Column().Key("book-modal-panel").Style(style.Width(w), style.Height(h)).Style(style.Radius(14), style.Background(t.Background), style.BorderWidth(1), style.BorderColor(hdrBd), style.Shadow(style.BoxShadow{X: 0, Y: 16, Blur: 48, Spread: 0, Color: e.page.MathShadow}), style.Overflow(style.Clip))
			panel.Children(func() {
				hdr := ui.Row().Key("book-modal-hdr").Style(style.Height(42), style.Padding(0, 14, 0, 14), style.Gap(8), style.Align(style.Center), style.Background(hdrBg), style.BorderColor(hdrBd), style.BorderWidth(0, 0, 1, 0))
				hdr.Children(func() {
					ic := iconFileCode
					if isEPUB {
						ic = iconBookOpen
					}
					ui.Icon(ic).Style(style.FontSize(16), style.TextColor(t.Accent))
					ui.Text(imageName(clean)).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(t.Text), style.Grow(1), style.MinWidth(0), style.MaxLines(1))
					if !isEPUB && e.openBookInBrowser != nil {
						brBtn := ui.ButtonBase().Key("book-modal-browser").Style(style.Height(28), style.Padding(0, 10, 0, 10), style.Radius(7), style.BorderWidth(1), style.BorderColor(hdrBd), style.Align(style.Center), style.Gap(5), style.Cursor(style.CursorPointer))
						brBtn.Style(style.Hover(style.Background(e.page.Hover)))
						brBtn.Children(func() {
							ui.Icon(iconExternalLink).Style(style.FontSize(13), style.TextColor(t.Text))
							ui.Text(i18n.T("在默认浏览器中打开")).Style(style.FontSize(12), style.TextColor(t.Text))
						})
						brBtn.OnClick(func() {
							e.openBookInBrowser(clean)
						})
					}
					if e.openBook != nil {
						spBtn := ui.ButtonBase().Key("book-modal-split").Style(style.Height(28), style.Padding(0, 10, 0, 10), style.Radius(7), style.BorderWidth(1), style.BorderColor(hdrBd), style.Align(style.Center), style.Gap(5), style.Cursor(style.CursorPointer))
						spBtn.Style(style.Hover(style.Background(e.page.Hover)))
						spBtn.Children(func() {
							ui.Icon(iconExternalSplit).Style(style.FontSize(13), style.TextColor(t.Text))
							ui.Text(i18n.T("在分屏中阅读")).Style(style.FontSize(12), style.TextColor(t.Text))
						})
						spBtn.OnClick(func() {
							target := clean
							if isEPUB {
								target = WithBookURLChapter(clean, v.CurrentChapter+1)
							}
							id := b.ID
							e.closeBookModal(id)
							e.openBook(target, true)
						})
					}
					done := ui.ButtonBase().Key("book-modal-done").Style(style.Height(28), style.Padding(0, 12, 0, 12), style.Radius(7), style.Background(t.Accent), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer))
					done.Children(func() {
						ui.Text(i18n.T("完成")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(t.AccentText))
					})
					done.OnClick(func() {
						if e.bookRestChapters == nil {
							e.bookRestChapters = map[string]int{}
						}
						e.bookRestChapters[b.ID] = v.CurrentChapter
						e.closeBookModal(b.ID)
					})
				})

				var pinFn func(int)
				if !e.ReadOnly && isEPUB {
					pinFn = func(ch1 int) { e.pinBookBlockChapter(b.ID, ch1) }
				}
				var revealFn func()
				if o.RevealImage != nil {
					revealFn = func() { o.RevealImage(clean) }
				}
				var browserFn func()
				if !isEPUB && e.openBookInBrowser != nil {
					browserFn = func() { e.openBookInBrowser(clean) }
				}
				var extImgFn func(string) ImageResource
				if e.loadBookExternalImg != nil {
					extImgFn = func(src string) ImageResource {
						return e.loadBookExternalImg(clean, src)
					}
				}
				var modalWVFn func() HTMLWebView
				if !isEPUB && e.htmlWebView != nil {
					url := b.URL
					slot := "modal:" + b.ID
					modalWVFn = func() HTMLWebView { return e.htmlWebView(url, slot, false) }
				}

				ui.Column().Key("book-modal-body").Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0)).Children(func() {
					BookView(v, BookOptions{
						Theme:             t,
						Page:              e.page,
						Title:             imageName(clean),
						Async:             e.asyncPDF,
						FontSize:          e.readingSize,
						LineHeight:        e.readingLine,
						FontFamily:        e.fontFamily,
						LatinFontFamily:   e.latinFontFamily,
						Column:            e.column,
						PinnedChapter:     pinned,
						PinChapter:        pinFn,
						RevealFile:        revealFn,
						OpenInBrowser:     browserFn,
						OpenExternalURL:   e.openLink,
						LoadExternalImage: extImgFn,
						WebView:           modalWVFn,
					})
				})
			})
		})
	})
}

// ExportBookEmbedToVectorPage renders an embedded HTML/EPUB card into an
// exported vector PDF page.
func ExportBookEmbedToVectorPage(vp *pdf.VectorPage, doc *bookdoc.Document, chIdx int, pg Page, t *ui.Theme, dstX, dstY, dstW, dstH, sc float64) {
	if vp == nil || doc == nil || doc.ChapterCount() == 0 || dstW <= 0 || dstH <= 0 {
		return
	}
	chIdx = min(max(chIdx, 0), doc.ChapterCount()-1)
	vp.FillRect(dstX, dstY, dstW, dstH, 6*sc, pdfRGBA(t.Background))
	vp.StrokeRect(dstX, dstY, dstW, dstH, 6*sc, max(0.5, 0.75*sc), pdfRGBA(pg.TableLine), false)

	pad := 14.0 * sc
	ox := dstX + pad
	oy := dstY + pad + 12*sc
	availW := max(24, dstW-2*pad)

	title := strings.TrimSpace(doc.Title())
	if title == "" {
		title = "Document"
	}
	tag := "HTML"
	if doc.Kind() == bookdoc.KindEPUB {
		tag = "EPUB"
	}
	vp.DrawText(tag+" · "+title, ox, oy, availW, 11*sc, pdf.TextStyle{Family: pdf.FontSans, Bold: true}, pdfRGBA(t.Text))
	oy += 18 * sc
	heading, paras := doc.ChapterPreview(chIdx, 3)
	if heading != "" && heading != title {
		vp.DrawText(heading, ox, oy, availW, 10*sc, pdf.TextStyle{Family: pdf.FontSans, Bold: true}, pdfRGBA(t.TextMuted))
		oy += 15 * sc
	}
	for _, p := range paras {
		if oy > dstY+dstH-pad {
			break
		}
		vp.DrawText(p, ox, oy, availW, 9.5*sc, pdf.TextStyle{Family: pdf.FontSans}, pdfRGBA(t.TextMuted))
		oy += 14 * sc
	}
}

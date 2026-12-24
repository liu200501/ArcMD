package app

import (
	"bytes"
	"errors"
	"image"
	"path"
	"path/filepath"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/cards"
	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/egoist/mygo/ui"
)

func cardCoverBlockIndex(doc *model.Document, src string) int {
	if src != "" {
		for i, b := range doc.Blocks {
			if b != nil && b.Kind == "image" && b.URL == src {
				return i
			}
		}
	}
	return -1
}

// Card block IDs are regenerated on Markdown import. Match the occurrence
// within the body, ignoring the cover selector, across editor and disk.
func cardImageOccurrenceIndex(doc *model.Document, hidden *model.Block, idx int, blockID string, inlineAt int, targetURL string) int {
	if doc == nil || targetURL == "" {
		return -1
	}
	// A separately rendered cover is absent from the editor, but still
	// participates in the on-disk ordering. Keep inline offsets in editor space.
	before := -1
	if hidden != nil && hidden.URL == targetURL && idx >= 0 {
		prefix := model.Document{Blocks: doc.Blocks[:min(idx, len(doc.Blocks))]}
		before = len(prefix.Leaves())
	}
	ord := 0
	for i, leaf := range doc.Leaves() {
		if i == before {
			ord++
		}
		b := leaf.Block
		if b.Kind == "image" && b.URL == targetURL {
			if inlineAt < 0 && blockID == b.ID {
				return ord
			}
			ord++
		}
		off := leaf.Start
		for _, r := range b.Runs {
			if r.Image.URL == targetURL {
				if inlineAt == off {
					return ord
				}
				ord++
			}
			off += model.Len(r.Text)
		}
	}
	return -1
}

// A cover can follow an inline occurrence with the same URL. Its selector
// must not follow a body-only edit, even if that edit has ordinal zero.
type cardImageOccurrence struct {
	ordinal       int
	separateCover bool
	isCover       bool
}

func (a *App) replaceCurrentCardImageRef(card *cards.Card, target cardImageOccurrence, expected, nextRel string) error {
	ord := target.ordinal
	c := *card
	sp := a.state.Get(c.SpaceID)
	if sp == nil || sp.IsExternal() || expected == "" || nextRel == "" || expected == nextRel || ord < 0 {
		return errConflict
	}
	updated := c
	if (target.isCover || (!target.separateCover && ord == 0)) && (c.Cover == expected || c.CoverImage == expected) {
		updated.Cover = nextRel
	}
	matched := false
	mapped, err := mapCardImages(c.Body, func(raw string) (string, error) {
		if raw == expected {
			if ord == 0 && !matched {
				matched = true
				return nextRel, nil
			}
			ord--
		}
		return raw, nil
	})
	if err != nil {
		return err
	}
	if !matched && updated.Cover == c.Cover {
		return errConflict
	}
	if err := a.checkCardFile(sp, c); err != nil {
		return err
	}
	updated.Body = mapped
	saved, oldRel, err := cards.Save(sp.Root, updated)
	if err != nil {
		return err
	}
	*card = saved
	a.invalidateResolvedImages()
	a.syncSavedCard(sp, saved, oldRel)
	if oldRel == saved.RelPath && a.cardIndex != nil && a.cardIndex.UpdateSaved(saved) {
		a.noteRevision++
		if a.isImageViewerActive() {
			a.cardImgDirty = true
		} else {
			a.cardGen++
			a.modelChanged()
		}
	} else {
		a.refreshCards()
	}
	return nil
}

func (a *App) cardImageAbsPath(c cards.Card, src string) string {
	if src == "" || isRemoteImageURL(src) || strings.HasPrefix(strings.ToLower(strings.TrimSpace(src)), "data:") {
		return ""
	}
	sp := a.state.Get(c.SpaceID)
	if sp == nil || sp.IsExternal() {
		return ""
	}
	rel := c.RelPath
	if rel == "" {
		rel = cards.DirName + "/_preview.md"
	}
	full, err := resolveDisplayImage(sp, rel, src)
	if err != nil {
		return ""
	}
	return full
}

func (a *App) cardRawImage(c cards.Card, src string) image.Image {
	full := a.cardImageAbsPath(c, src)
	if isRemoteImageURL(src) {
		full = a.remoteImageCachePath(src)
	}
	return decodeRawImageFile(full)
}

func (a *App) writeCardMutatedCurrent(c *cards.Card, target cardImageOccurrence, src, full, suffix string, img image.Image, failTpl string) (string, error) {
	sp := a.state.Get(c.SpaceID)
	if _, ok := a.resolveSpaceImageInSpace(sp, full); !ok || target.ordinal < 0 {
		err := errors.New("invalid card image target")
		a.notify(failTpl, err)
		return "", err
	}
	dst, err := a.writeSiblingImageFile(sp, full, suffix, img, failTpl)
	if err != nil {
		return "", err
	}
	copies := assetCopies{dst}
	defer func() { copies.rollback() }()
	rel := c.RelPath
	relToRoot, rerr := filepath.Rel(canonicalPath(sp.Root), canonicalPath(dst))
	if rerr != nil || !filepath.IsLocal(relToRoot) {
		return "", errors.New("card image outside space")
	}
	nextURL := docRelativeURL(path.Dir(rel), filepath.ToSlash(relToRoot))
	if err := a.replaceCurrentCardImageRef(c, target, src, nextURL); err != nil {
		a.notify("保存知识卡片失败：%v", err)
		return "", err
	}
	copies = nil
	if holder := a.cardImgDocs[sp.ID]; holder != nil {
		holder.seedImageCache(dst, dst, img)
	}
	return nextURL, nil
}

func (a *App) saveCardImageEdit(c *cards.Card, target cardImageOccurrence, src string, img image.Image, mode editor.ImageOverwriteMode, edit imageEdit) (string, error) {
	sp := a.state.Get(c.SpaceID)
	full := a.cardImageAbsPath(*c, src)
	if img == nil || sp == nil || full == "" {
		err := errors.New("no writable destination for card image")
		a.notify(edit.failTpl, err)
		return "", err
	}
	if mode != editor.ImageOverwriteCopy {
		if err := a.checkCardFile(sp, *c); err != nil {
			a.notify("保存知识卡片失败：%v", err)
			return "", err
		}
	}
	switch mode {
	case editor.ImageOverwriteCopy:
		dst, err := a.writeSiblingImageFile(sp, full, edit.suffix, img, "保存批注副本失败。%v")
		if err != nil {
			return "", err
		}
		a.notify("已保存批注副本：%s", filepath.Base(dst))
		return src, nil
	case editor.ImageOverwriteAll:
		if rel, ok := a.resolveSpaceImageInSpace(sp, full); ok && isNativeOverwriteImageExt(full) {
			return src, a.overwriteSpaceImageInPlace(sp, full, rel, nil, src, img, edit.overwriteMsg, edit.failTpl)
		}
		return "", errConflict
	case editor.ImageOverwriteCurrent:
	default:
		return "", errors.New("unknown overwrite mode")
	}
	next, err := a.writeCardMutatedCurrent(c, target, src, full, edit.suffix, img, edit.failTpl)
	if err != nil {
		return "", err
	}
	a.notify("已仅覆盖当前引用（原图已保留）")
	return next, nil
}

func (a *App) openCardCoverLightbox(c cards.Card, src string, origin ui.Rect) {
	if src == "" {
		return
	}
	res := a.cardImageResource(c, src, true)
	if !res.HasVisual() {
		return
	}
	imgs := cards.AllImages(c.Body)
	var gallery []editor.ImageGalleryItem
	seen := map[string]bool{}
	add := func(u string, isCover bool) {
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		local := !isRemoteImageURL(u) && a.cardImageAbsPath(c, u) != ""
		// Defer decoding non-current gallery images until the user navigates to
		// them so opening the card lightbox is instantaneous.
		if u != src && !local {
			return
		}
		still := local
		if u == src {
			still = res.Bitmap != nil && len(res.Frames) == 0 && res.SVG == nil
		}
		gallery = append(gallery, editor.ImageGalleryItem{
			InlineAt: -1,
			Name:     filepath.Base(strings.ReplaceAll(u, `\`, "/")),
			Src:      u,
			Local:    local,
			IsCover:  isCover,
			Still:    still,
		})
	}
	if c.CoverImage != "" {
		add(c.CoverImage, true)
	}
	for _, u := range imgs {
		add(u, u == c.CoverImage)
	}
	add(src, src == c.CoverImage)

	idx := 0
	for i, it := range gallery {
		if it.Src == src {
			idx = i
			break
		}
	}
	opts := a.cardImageOptions(c, nil)
	a.cardLightbox.Open(filepath.Base(strings.ReplaceAll(src, `\`, "/")), src, res, origin, gallery, idx, opts, func() {
		a.flushPendingCardImages()
		a.modelChanged()
	})
	a.modelChanged()
}

func (a *App) cardLightboxView() {
	if !a.cardLightbox.IsOpen() {
		return
	}
	pg := pageStyle(ui.Current().Theme().Dark)
	pg.MenuAccent = accentFill(a.look)
	a.cardLightbox.View(pg, nil)
}

// Keep the card snapshot that supplied this viewer. Only a successful save
// can advance it. Looking up a newer index entry would hide external edits.
func (a *App) cardImageOptions(c cards.Card, ed *editor.Editor) editor.Options {
	var hidden *model.Block
	var idx int
	var draft *cardDraftAssets
	key := cardSelectionKey(c)
	switch {
	case ed == nil:
	case ed == a.cardUI.detailEd:
		st := &a.cardUI
		hidden, idx = st.detailCoverBlock, st.detailCoverIdx
		if st.detailEditing && st.detailEditKey == key {
			draft = &st.detailAssets
		}
	case ed == a.cardPicker.detailEd:
		pk := &a.cardPicker
		hidden, idx = pk.detailCoverBlock, pk.detailCoverIdx
		if pk.detailEditing && pk.detailEditKey == key {
			draft = &pk.detailAssets
		}
	}
	staged := func(u string) []byte {
		if draft == nil {
			return nil
		}
		return (*draft)[u]
	}
	full := func(u string) string {
		if staged(u) != nil {
			return ""
		}
		return a.cardImageAbsPath(c, u)
	}
	raw := func(u string) image.Image {
		if data := staged(u); data != nil {
			img, _, _ := image.Decode(bytes.NewReader(data))
			return img
		}
		return a.cardRawImage(c, u)
	}
	status := func(u string) editor.ImageRefInfo {
		if staged(u) != nil {
			return editor.ImageRefInfo{Local: true, CanOverwriteCurrent: true, InSpace: true, Draft: true}
		}
		info := a.imageCapabilities(a.state.Get(c.SpaceID), full(u), true, false)
		if draft != nil {
			info.CanOverwriteAll = false
			info.Draft = info.CanOverwriteCurrent
		}
		return info
	}
	// A read-only detail is rebuilt after the lightbox closes. Keep a private
	// mirror for chained edits in the meantime, preserving the original IDs.
	mirror := ed
	ordinal := func(t editor.ImageTarget) int {
		if ed == nil {
			if t.IsCover {
				doc := editor.ImportMarkdown(c.Body)
				if i := cardCoverBlockIndex(doc, t.Src); i >= 0 {
					return cardImageOccurrenceIndex(doc, nil, -1, doc.Blocks[i].ID, -1, t.Src)
				}
			}
			return 0
		}
		return cardImageOccurrenceIndex(mirror.Doc, hidden, idx, t.BlockID, t.InlineAt, t.Src)
	}
	return editor.Options{
		AllowImageEditInReadOnly: true,
		OnImageViewerClose:       a.flushPendingCardImages,
		ImageDecodeFailed:        a.imageDecodeFailed,
		LoadImage: func(u string) editor.ImageResource {
			if data := staged(u); data != nil {
				return decodeImageBytes(data, true)
			}
			return a.cardImageResource(c, u, true)
		},
		LoadRawImage: raw,
		RevealImage: func(u string) {
			if f := full(u); f != "" {
				a.revealFileInManager(f)
			}
		},
		ResolveImagePath: full,
		ImageRefStatus:   status,
		CheckImageRefs: func(t editor.ImageTarget, done func(editor.ImageRefInfo, error)) {
			cur := imageRefCurrentTarget{rel: c.RelPath, blockID: t.BlockID, inlineAt: t.InlineAt, isCover: t.IsCover, cardOrd: ordinal(t)}
			a.checkImageRefs(a.state.Get(c.SpaceID), full(t.Src), cur, status(t.Src), done)
		},
		EditImage: func(req editor.ImageEdit) (editor.ImageEditResult, error) {
			img, edit, err := renderImageEdit(req, func() image.Image { return raw(req.Src) })
			if err != nil {
				a.notify(edit.failTpl, err)
				return editor.ImageEditResult{}, err
			}
			if draft != nil && req.Mode != editor.ImageOverwriteCopy {
				next, err := stageCardImageEdit(ed, draft, req.ImageTarget, img, edit.suffix, c.Body)
				if err != nil {
					a.notify(edit.failTpl, err)
				}
				return editor.ImageEditResult{Src: next}, err
			}
			ord := ordinal(req.ImageTarget)
			if ord < 0 && req.Mode != editor.ImageOverwriteCopy {
				return editor.ImageEditResult{}, errConflict
			}
			target := cardImageOccurrence{ordinal: ord, separateCover: hidden != nil, isCover: req.IsCover}
			next, err := a.saveCardImageEdit(&c, target, req.Src, img, req.Mode, edit)
			if err == nil && next != req.Src && ed != nil {
				if mirror == ed {
					mirror = editor.FromOwnedDocument(ed.Doc.Clone())
				}
				replaceCardEditorImage(mirror, req.ImageTarget, next)
			}
			return editor.ImageEditResult{Src: next}, err
		},
	}
}

func replaceCardEditorImage(ed *editor.Editor, t editor.ImageTarget, next string) bool {
	if t.InlineAt >= 0 {
		return ed.Engine.ReplaceInlineImage(t.InlineAt, t.Src, next)
	}
	return ed.ReplaceImage(t.BlockID, t.Src, next)
}

func stageCardImageEdit(ed *editor.Editor, assets *cardDraftAssets, t editor.ImageTarget, img image.Image, suffix, originalBody string) (string, error) {
	if ed == nil || ed.ReadOnly {
		return "", errConflict
	}
	data, err := encodeTransformedImage(img, ".png")
	if err != nil {
		return "", err
	}
	stem := stripAllMutationSuffixes(strings.TrimSuffix(path.Base(t.Src), path.Ext(t.Src)))
	next := assets.add(stem+i18n.T(suffix)+".png", data, originalBody+"\n"+strings.Join(ed.ImageURLs(), "\n"))
	if !replaceCardEditorImage(ed, t, next) {
		delete(*assets, next)
		return "", errConflict
	}
	return next, nil
}

package app

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/cards"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/wiki"
	"github.com/egoist/mygo/ui"
)

// Draft images stay in memory until Save chooses their final space. Only
// URLs still present in the edited Markdown are published.
type cardDraftAssets map[string][]byte

// Card attachments may be copied only from the source space, or from the
// source document's directory for a registered external file. Displaying a
// picture in the editor allows more paths than copying it into another space.
type cardAssetFile struct{ root, name string }

func locateCardAsset(sp *space.Space, docRel, url string) (cardAssetFile, error) {
	root, _, err := fileLocation(sp, docRel)
	if err != nil {
		return cardAssetFile{}, err
	}
	full, err := resolveSpaceImage(sp, docRel, url)
	if err != nil {
		return cardAssetFile{}, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return cardAssetFile{}, err
	}
	full, err = filepath.EvalSymlinks(full)
	if err != nil {
		return cardAssetFile{}, err
	}
	rel, err := filepath.Rel(root, full)
	if err != nil || !filepath.IsLocal(rel) {
		return cardAssetFile{}, vault.ErrOutside
	}
	return cardAssetFile{root, rel}, nil
}

func (file cardAssetFile) read(limit int64) ([]byte, error) {
	root, err := os.OpenRoot(file.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if limit > 0 {
		if data, _, ok := readRegularImageAt(root, file.name, limit); ok {
			return data, nil
		}
	}
	return nil, fmt.Errorf(i18n.T("附件无法读取或超过 %d MiB 的大小限制：%s"), maxLocalImageBytes>>20, filepath.Base(file.name))
}

func (file cardAssetFile) readImage(limit int64) ([]byte, error) {
	data, err := file.read(limit)
	if err == nil && !(isDisplayImageExt(file.name) && (strings.HasPrefix(http.DetectContentType(data), "image/") || looksLikeSVG(data))) {
		return nil, errors.New(i18n.T("图片路径无效，请重新选择图片。"))
	}
	return data, err
}

// Selection Markdown is relative to the source document. Stage actual image
// nodes, including HTML images emitted for resized or aligned illustrations.
func (assets *cardDraftAssets) stageSelectionImages(d *document, body string) (string, error) {
	if d == nil || d.space == nil {
		return body, nil
	}
	staged := map[string]string{}
	remaining := int64(maxLocalImageBytes)
	var firstErr error
	result, _ := mapCardImages(body, func(raw string) (string, error) {
		if dest, ok := staged[raw]; ok {
			return dest, nil
		}
		rel := unescapeImagePath(raw)
		if !isSafeRelativeImageRef(rel) || !isDisplayImageExt(rel) {
			return raw, nil
		}
		file, err := locateCardAsset(d.space, d.rel, raw)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return raw, nil
		}
		data, err := file.readImage(remaining)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return raw, nil
		}
		remaining -= int64(len(data))
		staged[raw] = assets.add(filepath.Base(file.name), data, body)
		return staged[raw], nil
	})
	return result, firstErr
}

func (assets *cardDraftAssets) add(filename string, data []byte, body string) string {
	if *assets == nil {
		*assets = make(cardDraftAssets)
	}
	name := assetName(filename)
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		url := "assets/" + escapeImagePath(name)
		if _, taken := (*assets)[url]; !taken && !strings.Contains(body, url) {
			(*assets)[url] = data
			return url
		}
		name = fmt.Sprintf("%s-%d%s", stem, i+1, ext)
	}
}

// Track only newly created files. Reused attachments can already be in use
// by another card and must survive a failed save or insertion.
type assetCopies []string

func (copies *assetCopies) write(root, dir, name string, data []byte) (string, error) {
	rel, made, _, err := publishCopy(root, dir, name, data, true)
	if made != "" {
		*copies = append(*copies, made)
	}
	return rel, err
}

func (copies assetCopies) rollback() {
	for _, file := range copies {
		_ = os.Remove(file)
	}
}

func (assets cardDraftAssets) publish(sp *space.Space, body string, copies *assetCopies) (string, map[string]string, error) {
	published := map[string]string{}
	out, err := mapCardImages(body, func(raw string) (string, error) {
		data, ok := assets[raw]
		if !ok {
			return raw, nil
		}
		if prev, done := published[raw]; done {
			return prev, nil
		}
		rel, err := copies.write(sp.Root, path.Join(cards.DirName, assetsDir), path.Base(raw), data)
		if err != nil {
			return raw, err
		}
		next := docRelativeURL(cards.DirName, rel)
		published[raw] = next
		return next, nil
	})
	return out, published, err
}

// Re-export only when a real image URL changes. Literal examples, unrelated
// Markdown and unmodified blocks keep their original spelling.
func mapCardImages(body string, change func(string) (string, error)) (string, error) {
	doc := editor.ImportMarkdown(body)
	var err error
	changed := false
	doc.MapImages(func(raw string) string {
		if err != nil {
			return raw
		}
		var next string
		next, err = change(raw)
		changed = changed || next != raw
		return next
	})
	if err != nil || !changed {
		return body, err
	}
	return editor.ExportMarkdown(doc), nil
}

func (a *App) cardBodyForDocument(c *cards.Card, target *document, copies *assetCopies) (string, error) {
	src := a.state.Get(c.SpaceID)
	if src == nil {
		return "", fmt.Errorf("%s", i18n.T("来源文档所在空间不可用"))
	}
	root, targetRel, err := fileLocation(target.space, target.rel)
	if err != nil {
		return "", err
	}
	dir := parentDir(targetRel)
	cover := c.Cover
	remapped := map[string]string{}
	body, err := mapCardImages(c.Body, func(raw string) (string, error) {
		if _, _, section := wiki.ParseSectionRef(raw); section {
			if wiki.IsCardEmbedRef(raw) {
				return raw, nil
			}
			return a.rebaseNoteSection(raw, src, c.RelPath, target.space, noteSectionMove{}), nil
		}
		if prior, ok := remapped[raw]; ok {
			return prior, nil
		}
		base, suffix, hasSuffix := strings.Cut(raw, "#")
		if !isSafeRelativeImageRef(unescapeImagePath(base)) {
			return raw, nil
		}
		decoded := unescapeImagePath(base)
		if !isDisplayImageExt(decoded) && !vault.IsDocument(decoded) {
			return raw, nil
		}
		file, err := locateCardAsset(src, c.RelPath, base)
		if err != nil {
			return "", err
		}
		rel := file.name
		if src != target.space {
			data, err := file.read(maxLocalImageBytes)
			if err != nil {
				return "", err
			}
			writeDir := path.Join(dir, assetsDir)
			if !target.space.IsExternal() && !cards.IsCardPath(targetRel) {
				writeDir = resolveDocAssetDest(target.space, dir, targetRel).writeDir
			}
			rel, err = copies.write(root, writeDir, escapeImagePath(filepath.Base(file.name)), data)
			if err != nil {
				return "", err
			}
		}
		url := docRelativeURL(dir, filepath.ToSlash(rel))
		if hasSuffix {
			url += "#" + suffix
		}
		remapped[raw] = url
		return url, nil
	})
	if next, ok := remapped[cover]; ok && err == nil {
		c.Cover = next
	}
	return body, err
}

type cardImageViewport struct {
	tiles       map[ui.Element]cardGridImage
	waiting     map[string]bool
	mounted     map[string]int
	trimPending bool
}

type cardGridImage struct {
	key  string
	clip ui.Rect
}

// Retained tiles can stay visible without painting on a selection change.
// Use the tile's current bounds, not the set of draws in the last frame.
func (v *cardImageViewport) visibleKeys() map[string]bool {
	keep := make(map[string]bool, len(v.tiles))
	for el, tile := range v.tiles {
		if !el.Bounds().Intersect(tile.clip).Empty() {
			keep[tile.key] = true
		} else {
			delete(v.tiles, el)
		}
	}
	return keep
}

// A detail or modal may outlive many grid paint frames. Keep its images
// through asynchronous decodes, even when their combined size exceeds the
// cache budget. Multiple views may display the same file.
func (a *App) mountedCardImage(c cards.Card, url string) editor.ImageResource {
	var key string
	res := a.loadCardImage(c, url, true, &key)
	if key == "" {
		return res
	}
	holder := a.cardImgDocs[c.SpaceID]
	v := holder.cardViewport
	if v.mounted == nil {
		v.mounted = make(map[string]int)
	}
	v.mounted[key]++
	ctx := ui.Current()
	ui.OnCleanup(func() {
		v.mounted[key]--
		if v.mounted[key] == 0 {
			delete(v.mounted, key)
		}
		// A refresh unmounts the old view before mounting its replacement.
		// Trim once after the new view has reclaimed its images.
		if !v.trimPending {
			v.trimPending = true
			ctx.After(0, func() {
				v.trimPending = false
				holder.trimImages(v.visibleKeys())
			})
		}
	})
	return res
}

// Keep only the cache key in each tile. Painting an offscreen tile must
// neither start a decode nor keep an evicted bitmap alive in a draw closure.
func (a *App) gridCover(c cards.Card, el ui.Element) func(*ui.Painter, ui.Rect) *ui.Bitmap {
	var key string
	var viewport *cardImageViewport
	ui.OnCleanup(func() {
		if viewport != nil {
			delete(viewport.tiles, el)
		}
	})
	return func(p *ui.Painter, r ui.Rect) *ui.Bitmap {
		clip := p.Visible()
		if clip.Intersect(r).Empty() {
			if viewport != nil {
				delete(viewport.tiles, el)
			}
			return nil
		}
		holder := a.cardImgDocs[c.SpaceID]
		var res editor.ImageResource
		if holder == nil || key == "" || holder.imgCache[key].full == "" {
			res = a.loadCardImage(c, c.CoverImage, false, &key)
			holder = a.cardImgDocs[c.SpaceID]
		} else {
			res = holder.imgCache[key].resource
		}
		if holder != nil && key != "" {
			viewport = holder.cardViewport
			viewport.tiles[el] = cardGridImage{key, clip}
		}
		return res.Bitmap
	}
}

// cardCoverImage loads a card's cover image using the existing image resource
// pipeline so thumbnails render cleanly in the Card Library and Album view.
func (a *App) cardCoverImage(c cards.Card) editor.ImageResource {
	return a.cardImageResource(c, c.CoverImage, false)
}

func (a *App) cardImageResource(c cards.Card, url string, allowRemote bool) editor.ImageResource {
	return a.loadCardImage(c, url, allowRemote, nil)
}

func (a *App) loadCardImage(c cards.Card, url string, allowRemote bool, cacheKey *string) editor.ImageResource {
	if url == "" {
		return editor.ImageResource{}
	}
	sp := a.state.Get(c.SpaceID)
	if sp == nil || sp.IsExternal() {
		return editor.ImageResource{}
	}
	rel := c.RelPath
	if rel == "" {
		rel = cards.DirName + "/_preview.md"
	}
	// Share decoded files, but resolve each reference against its own card.
	// A per-document attachment directory can give the same URL different images.
	if a.cardImgDocs == nil {
		a.cardImgDocs = map[string]*document{}
	}
	holder, ok := a.cardImgDocs[sp.ID]
	if !ok || holder.space != sp {
		a.releaseNoteResource(holder)
		viewport := &cardImageViewport{tiles: make(map[ui.Element]cardGridImage), waiting: make(map[string]bool)}
		holder = &document{cardViewport: viewport, space: sp, rel: rel, onImageChange: func(key string) {
			for el, tile := range viewport.tiles {
				if tile.key == key {
					el.Repaint()
				}
			}
			// A decode requested only by grid tiles is complete after their
			// repaint. Don't remount the detail editor, filters or other tiles.
			if !viewport.waiting[key] {
				return
			}
			delete(viewport.waiting, key)
			if a.cardLightbox.IsOpen() {
				a.cardLightbox.InvalidateImage("", nil)
			}
			if a.cardUI.detailEd != nil && a.cardUI.detailEd.ImageViewerOpen() {
				a.cardUI.detailEd.InvalidateImage("")
			}
			if a.cardPicker.detailEd != nil && a.cardPicker.detailEd.ImageViewerOpen() {
				a.cardPicker.detailEd.InvalidateImage("")
			}
			// Keep the viewer mounted until its close callback flushes the detail.
			if a.isImageViewerActive() {
				a.cardImgDirty = true
				return
			}
			a.cardImageGen++
		}}
		a.cardImgDocs[sp.ID] = holder
	}
	if isRemoteImageURL(url) {
		if cacheKey != nil {
			*cacheKey = url
		}
		if allowRemote {
			res := a.remoteImageResource(holder, url)
			if res.Loading {
				holder.cardViewport.waiting[url] = true
			}
			return res
		}
		// Scrolling the library, searching or editing a draft should not send
		// a request to a third-party image host. An open detail can fetch it.
		full := a.remoteImageCachePath(url)
		if info, err := os.Stat(full); err == nil && info.Mode().IsRegular() {
			res := holder.imageResourceFrom(full, url, a.asyncPost())
			res.Local = false
			return res
		}
		return editor.ImageResource{Problem: editor.ImageRemote}
	}
	full, err := resolveDisplayImage(sp, rel, url)
	if err != nil {
		return editor.ImageResource{Problem: editor.ImageInvalid}
	}
	if cacheKey != nil {
		*cacheKey = full
	}
	res := holder.imageResourceFrom(full, full, a.asyncPost())
	if allowRemote && res.Loading {
		holder.cardViewport.waiting[full] = true
	}
	return res
}

// flushPendingCardImages applies any card image refresh that was deferred while
// an image viewer was open, ensuring card tiles always show freshly decoded or
// overwritten bitmaps as soon as the viewer closes.
func (a *App) flushPendingCardImages() {
	if !a.cardImgDirty {
		return
	}
	a.cardImgDirty = false
	a.cardGen++
	a.modelChanged()
}

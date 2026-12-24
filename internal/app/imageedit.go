package app

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/Ciao1019/ArcMD/internal/cards"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
)

func stripImageSuffix(stem string, suffixes ...string) string {
	for {
		trimmed := strings.TrimRightFunc(stem, func(r rune) bool {
			return unicode.IsDigit(r) || r == ' '
		})
		trimmed = strings.TrimRight(trimmed, "-")
		matched := false
		for _, sfx := range suffixes {
			if strings.HasSuffix(trimmed, sfx) {
				stem = strings.TrimSuffix(trimmed, sfx)
				matched = true
				break
			}
			if strings.HasSuffix(stem, sfx) {
				stem = strings.TrimSuffix(stem, sfx)
				matched = true
				break
			}
		}
		if !matched {
			break
		}
	}
	if stem == "" {
		return "image"
	}
	return stem
}

func stripAllMutationSuffixes(stem string) string {
	return stripImageSuffix(stem, "-裁剪", "-cropped", "-旋转", "-翻转", "-rotated", "-flipped", "-批注", "-annotated")
}

func encodeTransformedImage(img image.Image, ext string) ([]byte, error) {
	var out bytes.Buffer
	if ext == ".jpg" || ext == ".jpeg" {
		if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 92}); err != nil {
			return nil, err
		}
		return out.Bytes(), nil
	}
	// BestSpeed produces lossless PNG 3-4x faster on high-res photos.
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func applyImageTransform(src image.Image, op editor.ImageTransform) *image.RGBA {
	if src == nil {
		return nil
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	rgba, ok := src.(*image.RGBA)
	if !ok || b.Min != (image.Point{}) {
		rgba = image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Src)
	}
	outW, outH := w, h
	if op == editor.ImageRotateCW || op == editor.ImageRotateCCW {
		outW, outH = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, outW, outH))
	srcPix, dstPix := rgba.Pix, dst.Pix
	srcStride, dstStride := rgba.Stride, dst.Stride
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch op {
			case editor.ImageRotateCW:
				dx, dy = h-1-y, x
			case editor.ImageRotateCCW:
				dx, dy = y, w-1-x
			case editor.ImageRotate180:
				dx, dy = w-1-x, h-1-y
			case editor.ImageFlipH:
				dx, dy = w-1-x, y
			case editor.ImageFlipV:
				dx, dy = x, h-1-y
			default:
				return nil
			}
			si := y*srcStride + x*4
			di := dy*dstStride + dx*4
			copy(dstPix[di:di+4], srcPix[si:si+4])
		}
	}
	return dst
}

// Keep the extension consistent with the encoder and avoid stacking suffixes.
func mutatedSiblingName(full, suffix string) string {
	base := filepath.Base(full)
	ext := strings.ToLower(filepath.Ext(base))
	if ext != ".jpg" && ext != ".jpeg" {
		ext = ".png"
	}
	stem := stripAllMutationSuffixes(strings.TrimSuffix(base, filepath.Ext(base)))
	if stem == "" {
		stem = "image"
	}
	return stem + i18n.T(suffix) + ext
}

func (a *App) invalidateReplacedImageCaches(d *document, full, src string, updated image.Image) {
	a.markSelfWrite(full)
	a.invalidateResolvedImages()
	// The same relative URL can name unrelated files in different folders.
	// Match the resolved file, including aliases with different relative URLs.
	for _, doc := range a.residentDocuments() {
		delete(doc.imgDims, full)
		for key, entry := range doc.imgCache {
			if entry.full != full || full == "" {
				continue
			}
			delete(doc.imgCache, key)
			doc.seedImageCache(key, full, updated)
			if doc != d || key != src {
				doc.invalidateImage(key)
			}
		}
	}
	if d != nil {
		d.invalidateImage(src)
	}
	cardTouched := false
	for _, holder := range a.cardImgDocs {
		if holder == nil {
			continue
		}
		had := holder.hasCachedImage(full)
		holder.clearImageCache(full)
		if had {
			holder.seedImageCache(full, full, updated)
			cardTouched = true
		}
	}
	if a.cardUI.detailEd != nil {
		a.cardUI.detailEd.InvalidateImage(src)
	}
	if a.cardPicker.detailEd != nil {
		a.cardPicker.detailEd.InvalidateImage(src)
	}
	if cardTouched {
		if a.isImageViewerActive() {
			a.cardImgDirty = true
		} else {
			a.cardGen++
			a.modelChanged()
		}
	} else if !a.isImageViewerActive() {
		a.modelChanged()
	}
}

// overwriteSpaceImageInPlace uses ArcMD's native single-reference overwrite flow:
// backs up the original into 「最近删除」 & OS Trash, atomically writes the
// encoded image in place, and seeds/invalidates open caches without blank frames.
func (a *App) overwriteSpaceImageInPlace(sp *space.Space, full, relSlash string, fallbackDoc *document, src string, img image.Image, overwriteMsg, failTpl string) error {
	ext := strings.ToLower(filepath.Ext(full))
	if ext != ".png" && ext != ".jpg" && ext != ".jpeg" {
		return errors.New("unsupported overwrite format")
	}
	encoded, err := encodeTransformedImage(img, ext)
	if err != nil {
		a.notify(failTpl, err)
		return err
	}
	kept, keptOK := a.keepDeletedAsset(sp.ID, sp.Name, sp.Root, relSlash)
	if !keptOK {
		err := errors.New("could not back up original image")
		a.notify("备份原图失败。%v", err)
		return err
	}
	if terr := a.trashItem(full); terr != nil {
		a.bin.Forget(kept)
		a.notify("备份原图失败。%v", terr)
		return terr
	}
	if werr := fsutil.CreateFileAtomic(full, encoded, 0o644); werr != nil {
		_, _ = a.bin.Restore(kept, sp.Root)
		a.notify(failTpl, werr)
		return werr
	}
	a.invalidateReplacedImageCaches(fallbackDoc, full, src, img)
	if overwriteMsg != "" {
		a.notify("%s", i18n.T(overwriteMsg))
	}
	return nil
}

func isNativeOverwriteImageExt(full string) bool {
	ext := strings.ToLower(filepath.Ext(full))
	return ext == ".png" || ext == ".jpg" || ext == ".jpeg"
}

func (a *App) imageDecodeFailed() {
	a.notify("无法读取原图，已保留批注。可另存预览副本。")
}

// Opening the viewer only probes the target. Reference enumeration belongs to
// the save action and never relies on a watcher having delivered its events.
func (a *App) imageCapabilities(sp *space.Space, full string, editable, allowExternalBranch bool) editor.ImageRefInfo {
	if full == "" {
		return editor.ImageRefInfo{}
	}
	if st, err := os.Lstat(full); err != nil || !st.Mode().IsRegular() {
		return editor.ImageRefInfo{}
	}
	_, inside := a.resolveSpaceImageInSpace(sp, full)
	native := isNativeOverwriteImageExt(full)
	return editor.ImageRefInfo{Local: true, InSpace: inside, NonNativeFormat: !native,
		CanOverwriteCurrent: editable && sp != nil && (inside || allowExternalBranch),
		CanOverwriteAll:     editable && inside && native}
}

func (a *App) docImageCapabilities(d *document, src string) editor.ImageRefInfo {
	ed := d.activeRichEditor()
	return a.imageCapabilities(d.space, a.resolveImageAbsPath(d, src), ed != nil && !ed.ReadOnly && !d.closed.Load() && d.loadErr == nil, true)
}

func (a *App) checkDocImageRefs(d *document, t editor.ImageTarget, done func(editor.ImageRefInfo, error)) {
	cur := imageRefCurrentTarget{rel: d.rel, blockID: t.BlockID, inlineAt: t.InlineAt, isCover: t.IsCover, cardOrd: -1}
	a.checkImageRefs(d.space, a.resolveImageAbsPath(d, t.Src), cur, a.docImageCapabilities(d, t.Src), done)
}

func (a *App) resolveSpaceImageInSpace(sp *space.Space, full string) (relSlash string, ok bool) {
	if sp == nil || sp.IsExternal() || full == "" {
		return "", false
	}
	rootEval := canonicalPath(sp.Root)
	targetEval := canonicalPath(full)
	relToRoot, err := filepath.Rel(rootEval, targetEval)
	if err != nil || !filepath.IsLocal(relToRoot) || relToRoot == "." {
		return "", false
	}
	if info, stErr := os.Lstat(full); stErr != nil || !info.Mode().IsRegular() {
		return "", false
	}
	return filepath.ToSlash(relToRoot), true
}

func (a *App) writeSiblingImageFile(sp *space.Space, full, suffix string, img image.Image, failTpl string) (dst string, err error) {
	dst = filepath.Join(filepath.Dir(full), mutatedSiblingName(full, suffix))
	ext := strings.ToLower(filepath.Ext(dst))
	encoded, err := encodeTransformedImage(img, ext)
	if err != nil {
		a.notify(failTpl, err)
		return "", err
	}
	dst, _, err = createNumberedAsset(filepath.Dir(dst), filepath.Base(dst), encoded, false)
	if err != nil {
		a.notify(failTpl, err)
		return "", err
	}
	a.markSelfWrite(dst)
	if sp != nil && !sp.IsExternal() {
		rootEval := canonicalPath(sp.Root)
		dstEval := canonicalPath(dst)
		if relToRoot, relErr := filepath.Rel(rootEval, dstEval); relErr == nil && filepath.IsLocal(relToRoot) {
			if !within(filepath.ToSlash(relToRoot), cards.DirName) {
				a.refreshTree()
			}
		}
	}
	return dst, nil
}

// replaceCurrentDocImageRef repoints ONLY the specified image reference (cover,
// inline offset, or block ID) inside d to nextRel as one undoable edit.
func (a *App) replaceCurrentDocImageRef(d *document, t docImageTarget, next string, swap bool) bool {
	if d == nil || next == "" {
		return false
	}
	ok := false
	a.withDocument(d, func() {
		ed := d.activeRichEditor()
		if !t.matches(ed) {
			return
		}
		ed.UnmarkText()
		ed.Engine.Edit(func() {
			switch {
			case t.cover:
				ed.Engine.SetCover(next)
				ok = true
			case t.inlineAt >= 0:
				ok = ed.Engine.ReplaceInlineImage(t.inlineAt, t.src, next)
			default:
				ok = ed.Engine.ReplaceImage(t.id, t.src, next)
			}
			if ok && swap {
				t.swapSize(ed)
			}
		})
		if ok {
			a.invalidateResolvedImages()
			d.invalidateImage(t.src)
			d.invalidateImage(next)
		}
	})
	return ok
}

func cropPixels(raw image.Image, r image.Rectangle) *image.RGBA {
	r = r.Intersect(raw.Bounds().Sub(raw.Bounds().Min)).Add(raw.Bounds().Min)
	if r.Empty() {
		return nil
	}
	cut := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(cut, cut.Bounds(), raw, r.Min, draw.Src)
	return cut
}

type imageEdit struct {
	suffix, overwriteMsg, failTpl string
}

var cropEdit = imageEdit{"-裁剪", "已裁剪并覆盖原图（原图已备份到「最近删除」）", "裁剪图片失败。%v"}

func transformEdit(op editor.ImageTransform) imageEdit {
	if op == editor.ImageFlipH || op == editor.ImageFlipV {
		return imageEdit{"-翻转", "已翻转图片（原图已备份到「最近删除」）", "旋转图片失败。%v"}
	}
	return imageEdit{"-旋转", "已旋转图片（原图已备份到「最近删除」）", "旋转图片失败。%v"}
}

type docImageTarget struct {
	id       string
	inlineAt int
	cover    bool
	src      string
}

func (t docImageTarget) matches(ed *editor.Editor) bool {
	if ed == nil || ed.ReadOnly || t.src == "" {
		return false
	}
	if t.cover {
		return ed.Doc.Cover == t.src
	}
	if t.inlineAt >= 0 {
		img, ok := ed.Engine.InlineImageAt(t.inlineAt)
		return ok && img.URL == t.src
	}
	l, ok := ed.Engine.LeafByID(t.id)
	return ok && l.Block != nil && l.Block.Kind == "image" && l.Block.URL == t.src
}

func (t docImageTarget) swapSize(ed *editor.Editor) {
	if t.cover {
		return
	}
	if t.inlineAt >= 0 {
		if img, ok := ed.Engine.InlineImageAt(t.inlineAt); ok && img.Width > 0 && img.Height > 0 {
			ed.Engine.SetInlineImageSize(t.inlineAt, img.Height, img.Width)
		}
		return
	}
	if l, ok := ed.Engine.LeafByID(t.id); ok && l.Block.ImageWidth > 0 && l.Block.ImageHeight > 0 {
		l.Block.ImageWidth, l.Block.ImageHeight = l.Block.ImageHeight, l.Block.ImageWidth
	}
}

var annotationEdit = imageEdit{"-批注", "已批注并覆盖原图（原图已备份到「最近删除」）", "覆盖原图失败。%v"}

func renderImageEdit(req editor.ImageEdit, load func() image.Image) (image.Image, imageEdit, error) {
	if req.Annotated != nil {
		return req.Annotated, annotationEdit, nil
	}
	edit := cropEdit
	if req.Transform != 0 {
		edit = transformEdit(req.Transform)
	}
	raw := load()
	if raw == nil {
		return nil, edit, errors.New("unreadable image")
	}
	if req.Transform != 0 {
		return applyImageTransform(raw, req.Transform), edit, nil
	}
	out := cropPixels(raw, req.Crop)
	if out == nil {
		return nil, edit, errors.New("empty crop")
	}
	return out, edit, nil
}

func (a *App) applyDocImageEdit(d *document, req editor.ImageEdit) (editor.ImageEditResult, error) {
	t := docImageTarget{req.BlockID, req.InlineAt, req.IsCover, req.Src}
	ed := d.activeRichEditor()
	if d.closed.Load() || d.loadErr != nil || req.Mode != editor.ImageOverwriteCopy && !t.matches(ed) {
		a.notify("图片引用可能已变化，请重试")
		return editor.ImageEditResult{}, errConflict
	}
	full := a.resolveImageAbsPath(d, t.src)
	img, edit, err := renderImageEdit(req, func() image.Image { return decodeRawImageFile(full) })
	if req.Mode == editor.ImageOverwriteCopy {
		edit.failTpl = "保存批注副本失败。%v"
	}
	fail := func(err error) (editor.ImageEditResult, error) {
		a.notify(edit.failTpl, err)
		return editor.ImageEditResult{}, err
	}
	if err != nil {
		return fail(err)
	}
	result := editor.ImageEditResult{Src: t.src}
	swap := req.Transform == editor.ImageRotateCW || req.Transform == editor.ImageRotateCCW
	switch req.Mode {
	case editor.ImageOverwriteAll:
		rel, ok := a.resolveSpaceImageInSpace(d.space, full)
		if !ok || !isNativeOverwriteImageExt(full) {
			return fail(errConflict)
		}
		if err := a.overwriteSpaceImageInPlace(d.space, full, rel, d, t.src, img, edit.overwriteMsg, edit.failTpl); err != nil {
			return editor.ImageEditResult{}, err
		}
		if swap && !t.cover {
			ed.Engine.Edit(func() { t.swapSize(ed) })
		}
		return result, nil
	case editor.ImageOverwriteCopy:
		if full != "" {
			dst, err := a.writeSiblingImageFile(d.space, full, edit.suffix, img, edit.failTpl)
			if err != nil {
				return editor.ImageEditResult{}, err
			}
			a.notify("已保存批注副本：%s", filepath.Base(dst))
			return result, nil
		}
	case editor.ImageOverwriteCurrent:
	default:
		return fail(errors.New("unknown overwrite mode"))
	}
	if d.space == nil {
		return fail(errors.New("no writable destination"))
	}
	ext := ".png"
	if req.Annotated != nil && isNativeOverwriteImageExt(full) {
		ext = strings.ToLower(filepath.Ext(full))
	}
	data, err := encodeTransformedImage(img, ext)
	if err != nil {
		return fail(err)
	}
	base := full
	if base == "" {
		base = remoteDownloadFileName(t.src, data)
	}
	stem := stripAllMutationSuffixes(strings.TrimSuffix(filepath.Base(base), filepath.Ext(base)))
	var copies assetCopies
	next, err := a.storeAssetTracked(d, path.Dir(d.rel), stem+i18n.T(edit.suffix)+ext, data, "", &copies)
	if err != nil {
		return fail(err)
	}
	if req.Mode == editor.ImageOverwriteCopy {
		a.notify("已保存批注副本：%s", filepath.Base(next))
		return result, nil
	}
	if !a.replaceCurrentDocImageRef(d, t, next, swap) {
		copies.rollback()
		return fail(errConflict)
	}
	if newFull, err := d.displayImage(next); err == nil {
		d.seedImageCache(next, newFull, img)
	}
	a.notify("已仅覆盖当前引用（原图已保留）")
	return editor.ImageEditResult{Src: next}, nil
}

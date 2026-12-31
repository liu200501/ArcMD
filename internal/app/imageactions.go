package app

import (
	"bytes"
	"errors"
	_ "image/gif"
	"image/png"
	"math"
	neturl "net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/bookdoc"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/imagecodec"
	"github.com/Ciao1019/ArcMD/internal/pdfdoc"
	"github.com/egoist/mygo"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// pickReplacementImage retains the document and block identities across the
// native dialog. Switching panes or deleting the block cannot redirect it.
func (a *App) pickReplacementImage(d *document, id, expected string) {
	isPDF := editor.IsPDFURL(expected)
	isHTML := editor.IsHTMLURL(expected)
	isEPUB := editor.IsEPUBURL(expected)
	current := func() bool {
		ed := d.activeRichEditor()
		if d == nil || ed == nil || ed.ReadOnly || d.loadErr != nil || a.residentDocument(d.space.ID, d.rel) != d {
			return false
		}
		for _, leaf := range ed.Doc.Leaves() {
			if leaf.Block.ID == id {
				return leaf.Block.Kind == "image" && leaf.Block.URL == expected
			}
		}
		return false
	}
	if !current() {
		return
	}
	done := func(files []string) {
		if len(files) == 0 || !current() {
			return
		}
		data, err := os.ReadFile(files[0])
		if err == nil {
			switch {
			case isPDF:
				if pdoc, pErr := pdfdoc.OpenBytes(data); pErr != nil {
					err = pErr
				} else {
					pdoc.Close()
				}
			case isHTML || isEPUB:
				if bdoc, bErr := bookdoc.OpenBytes(filepath.Base(files[0]), data); bErr != nil {
					err = bErr
				} else {
					bdoc.Close()
				}
			default:
				_, _, err = imagecodec.Decode(bytes.NewReader(data))
			}
		}
		if err != nil {
			switch {
			case isPDF:
				a.notify("无法使用所选的 PDF。%v", err)
			case isHTML || isEPUB:
				a.notify("无法使用所选的文档。%v", err)
			default:
				a.notify("无法使用所选的图片。%v", err)
			}
			return
		}
		active := a.doc == d
		a.withDocument(d, func() {
			rel, err := a.writeAsset(path.Dir(d.rel), filepath.Base(files[0]), data)
			if err != nil {
				a.notify("替换图片失败。%v", err)
				return
			}
			if d.ed.ReplaceImage(id, expected, rel) && active {
				d.ed.Focus()
			}
		})
	}
	if a.pickFiles != nil {
		a.pickFiles(done)
		return
	}
	win := a.win
	if win == nil {
		return
	}
	title := i18n.T("重新选择图片")
	filters := []mygo.FileFilter{{Name: i18n.T("图片"), Extensions: imageExtensions}}
	switch {
	case isPDF:
		title = i18n.T("重新选择 PDF")
		filters = []mygo.FileFilter{{Name: "PDF", Extensions: []string{"pdf"}}}
	case isEPUB:
		title = i18n.T("重新选择 EPUB")
		filters = []mygo.FileFilter{{Name: "EPUB", Extensions: []string{"epub"}}}
	case isHTML:
		title = i18n.T("重新选择 HTML")
		filters = []mygo.FileFilter{{Name: "HTML", Extensions: []string{"html", "htm"}}}
	}
	opts := mygo.OpenDialogOptions{Parent: win, Title: title, Filters: filters}
	go func() {
		files, err := mygo.Dialog.Open(opts)
		win.Update(func() {
			if err != nil {
				a.notify("无法选择图片。%v", err)
				return
			}
			done(files)
		})
	}()
}

// pickReplacementInlineImage picks a new picture for the inline image run at
// UTF-16 offset at when it still points to expected.
func (a *App) pickReplacementInlineImage(d *document, at int, expected string) {
	current := func() bool {
		ed := d.activeRichEditor()
		if d == nil || ed == nil || ed.ReadOnly || d.loadErr != nil || a.residentDocument(d.space.ID, d.rel) != d {
			return false
		}
		leaf := ed.Doc.Leaves()
		pos := 0
		for _, l := range leaf {
			if l.Block == nil {
				continue
			}
			_ = pos
		}
		return ed.Engine != nil && ed.Len() > at
	}
	if !current() {
		return
	}
	done := func(files []string) {
		if len(files) == 0 || !current() {
			return
		}
		data, err := os.ReadFile(files[0])
		if err == nil {
			if _, _, decErr := imagecodec.Decode(bytes.NewReader(data)); decErr != nil {
				if looksLikeSVG(data) {
					_, err = ui.ParseSVG(data)
				} else {
					err = decErr
				}
			}
		}
		if err != nil {
			a.notify("无法使用所选的图片。%v", err)
			return
		}
		active := a.doc == d
		a.withDocument(d, func() {
			rel, werr := a.writeAssetFor(d, path.Dir(d.rel), filepath.Base(files[0]), data)
			if werr != nil {
				a.notify("替换图片失败。%v", werr)
				return
			}
			if ed := d.activeRichEditor(); ed != nil && !ed.ReadOnly {
				if ed.Engine.ReplaceInlineImage(at, expected, rel) {
					ed.InvalidateImage(expected)
					ed.InvalidateImage(rel)
					if active {
						ed.Focus()
					}
				}
			}
		})
	}
	if a.pickFiles != nil {
		a.pickFiles(done)
		return
	}
	win := a.win
	if win == nil {
		return
	}
	opts := mygo.OpenDialogOptions{
		Parent:  win,
		Title:   i18n.T("重新选择图片"),
		Filters: []mygo.FileFilter{{Name: i18n.T("图片"), Extensions: append(append([]string(nil), imageExtensions...), "svg")}},
	}
	go func() {
		files, err := mygo.Dialog.Open(opts)
		win.Update(func() {
			if err != nil {
				a.notify("无法选择图片。%v", err)
				return
			}
			done(files)
		})
	}()
}

func (a *App) revealFileInManager(file string) {
	if file == "" {
		return
	}
	for {
		_, err := os.Stat(file)
		if err == nil {
			if a.revealFile != nil {
				a.revealFile(file)
			} else {
				mygo.Shell.ShowItemInFolder(file)
			}
			return
		}
		if !errors.Is(err, os.ErrNotExist) || filepath.Dir(file) == file {
			a.notify("无法定位图片。%v", err)
			return
		}
		file = filepath.Dir(file)
	}
}

func (a *App) revealImage(d *document, src string) {
	file, err := d.displayImage(src)
	if err != nil {
		return
	}
	a.revealFileInManager(file)
}

func (a *App) resolveImageAbsPath(d *document, src string) string {
	if d == nil || src == "" || isRemoteImageURL(src) || strings.HasPrefix(strings.ToLower(strings.TrimSpace(src)), "data:") {
		return ""
	}
	full, err := d.displayImage(src)
	if err != nil {
		return ""
	}
	return full
}

func (a *App) readImageBytes(d *document, src string) (data []byte, defaultName, fullPath string, isLocal bool, err error) {
	if d == nil || src == "" {
		return nil, "", "", false, errors.New("empty image URL")
	}
	if isRemoteImageURL(src) {
		cachePath := a.remoteImageCachePath(src)
		if cachePath == "" {
			return nil, "", "", false, errors.New("remote image cache unavailable")
		}
		b, problem, ok := readRegularImageFile(cachePath, maxRemoteImageBytes)
		if !ok {
			if problem == editor.ImageMissing {
				return nil, "", "", false, errors.New("image not cached yet")
			}
			return nil, "", "", false, errors.New("unreadable cached image")
		}
		name := remoteDownloadFileName(src, b)
		return b, name, cachePath, false, nil
	}
	full, err := d.displayImage(src)
	if err != nil {
		return nil, "", "", false, err
	}
	b, _, ok := readRegularImageFile(full, maxLocalImageBytes)
	if !ok {
		return nil, "", "", false, errors.New("unreadable local image")
	}
	return b, filepath.Base(full), full, true, nil
}

func remoteDownloadFileName(rawURL string, data []byte) string {
	name := "image"
	if u, err := neturl.Parse(strings.TrimSpace(rawURL)); err == nil {
		base := path.Base(u.Path)
		if base != "" && base != "." && base != "/" {
			name = base
		}
	}
	ext := strings.ToLower(filepath.Ext(name))
	if ext == "" || (!isImage(name) && ext != ".svg") {
		switch {
		case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
			ext = ".png"
		case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
			ext = ".jpg"
		case bytes.HasPrefix(data, []byte("GIF8")):
			ext = ".gif"
		case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
			ext = ".webp"
		case looksLikeSVG(data):
			ext = ".svg"
		default:
			ext = ".png"
		}
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		if stem == "" {
			stem = "image"
		}
		name = stem + ext
	}
	return name
}

func (a *App) encodeImageAsPNG(data []byte, fileName string) ([]byte, error) {
	if bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		return data, nil
	}
	if isSVGPathOrName(fileName) || looksLikeSVG(data) {
		svg, err := ui.ParseSVG(data)
		if err != nil {
			return nil, err
		}
		sw, sh := svg.Size()
		if !(sw > 0 && sh > 0) || math.IsNaN(float64(sw)) || math.IsNaN(float64(sh)) {
			return nil, errors.New("invalid SVG dimensions")
		}
		const maxEdge float32 = 2048
		if sw > maxEdge || sh > maxEdge {
			s := maxEdge / max(sw, sh)
			sw *= s
			sh *= s
		}
		iw, ih := max(1, int(math.Ceil(float64(sw)))), max(1, int(math.Ceil(float64(sh))))
		img := ui.Render(func() {
			ui.Box().Style(mygostyle.Width(float32(iw)), mygostyle.Height(float32(ih))).Draw(func(p *ui.Painter, r ui.Rect) {
				p.Image(svg, r, ui.Contain)
			})
		}, iw, ih, 1)
		var out bytes.Buffer
		if err := png.Encode(&out, img); err != nil {
			return nil, err
		}
		return out.Bytes(), nil
	}
	img, _, err := imagecodec.Decode(bytes.NewReader(data))
	if err != nil {
		bmp, bErr := ui.DecodeBitmap(data)
		if bErr != nil {
			return nil, err
		}
		w, h := bmp.Size()
		if w <= 0 || h <= 0 {
			return nil, errors.New("empty bitmap")
		}
		rendered := ui.Render(func() {
			ui.Box().Style(mygostyle.Width(float32(w)), mygostyle.Height(float32(h))).Draw(func(p *ui.Painter, r ui.Rect) {
				p.Image(bmp, r, ui.Contain)
			})
		}, w, h, 1)
		img = rendered
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func (a *App) copyImageToClipboard(d *document, src string) {
	data, name, _, _, err := a.readImageBytes(d, src)
	if err != nil {
		a.notify("复制图片失败。%v", err)
		return
	}
	pngBytes, err := a.encodeImageAsPNG(data, name)
	if err != nil {
		a.notify("复制图片失败。%v", err)
		return
	}
	if err := a.writeClipboardImage(pngBytes); err != nil {
		a.notify("复制图片失败。%v", err)
		return
	}
	a.notify("已复制图片")
}

func (a *App) saveImageAs(d *document, src string) {
	data, defaultName, _, _, err := a.readImageBytes(d, src)
	if err != nil {
		a.notify("另存为失败。%v", err)
		return
	}
	a.saveImageBytes(a.hostWindowFor(d), defaultName, data)
}

func (a *App) saveImageBytes(win *mygo.Window, defaultName string, data []byte) {
	writeOut := func(dst string) {
		if dst == "" {
			return
		}
		a.inBackground(func() func() {
			err := fsutil.WriteFileAtomic(dst, data, 0o644)
			return func() {
				if err != nil {
					a.notify("另存为失败。%v", err)
					return
				}
				a.notify("已保存图片到 %s", filepath.Base(dst))
			}
		})
	}
	if a.saveImageDialog != nil {
		a.saveImageDialog(defaultName, writeOut)
		return
	}
	if win == nil {
		return
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(defaultName)), ".")
	var filters []mygo.FileFilter
	if ext != "" {
		filters = []mygo.FileFilter{{Name: i18n.T("图片"), Extensions: []string{ext}}}
	}
	opts := mygo.SaveDialogOptions{
		Parent:            win,
		Title:             i18n.T("图片另存为"),
		DefaultPath:       defaultName,
		Filters:           filters,
		CreateDirectories: true,
	}
	go func() {
		dst, derr := mygo.Dialog.Save(opts)
		win.Update(func() {
			if derr != nil {
				a.notify("另存为失败。%v", derr)
				return
			}
			writeOut(dst)
		})
	}()
}

func (a *App) openImageExternal(d *document, src string) {
	if isRemoteImageURL(src) {
		if a.openExternal != nil {
			a.openExternal(src)
		} else if err := mygo.Shell.OpenExternal(src); err != nil {
			a.notify("无法打开图片链接。%v", err)
		}
		return
	}
	full, err := d.displayImage(src)
	if err != nil {
		a.notify("无法打开图片。%v", err)
		return
	}
	if a.openExternal != nil {
		a.openExternal(full)
		return
	}
	if err := mygo.Shell.OpenPath(full); err != nil {
		a.notify("无法打开图片。%v", err)
	}
}

func (a *App) reloadImage(d *document, src string) {
	if d == nil || src == "" {
		return
	}
	if isRemoteImageURL(src) {
		a.remoteImages.mu.Lock()
		delete(a.remoteImages.failed, src)
		delete(a.remoteImages.loading, src)
		a.remoteImages.mu.Unlock()
		if cachePath := a.remoteImageCachePath(src); cachePath != "" {
			_ = os.Remove(cachePath)
		}
	} else {
		a.invalidateResolvedImages()
	}
	d.clearImageCache(src)
	d.invalidateImage(src)
}

func (a *App) downloadRemoteImageToLocal(d *document, id string, inlineAt int, src string) {
	ed := d.activeRichEditor()
	if d == nil || ed == nil || ed.ReadOnly || d.loadErr != nil || !isRemoteImageURL(src) {
		return
	}
	apply := func(data []byte, ferr error) {
		if ferr != nil || len(data) == 0 {
			a.notify("下载图片失败。%v", ferr)
			return
		}
		if d.closed.Load() || d.loadErr != nil || d.activeRichEditor() == nil || d.ed.ReadOnly || a.residentDocument(d.space.ID, d.rel) != d {
			return
		}
		name := remoteDownloadFileName(src, data)
		a.withDocument(d, func() {
			rel, werr := a.writeAssetFor(d, path.Dir(d.rel), name, data)
			if werr != nil {
				a.notify("下载图片失败。%v", werr)
				return
			}
			active := d.activeRichEditor()
			if active == nil || active.ReadOnly {
				return
			}
			ok := false
			if inlineAt >= 0 {
				ok = active.Engine.ReplaceInlineImage(inlineAt, src, rel)
			} else {
				ok = active.ReplaceImage(id, src, rel)
			}
			if ok {
				a.invalidateResolvedImages()
				d.clearImageCache(src)
				d.clearImageCache(rel)
				d.invalidateImage(src)
				d.invalidateImage(rel)
				a.notify("已下载到本地附件")
			}
		})
	}

	if cachePath := a.remoteImageCachePath(src); cachePath != "" {
		if data, _, ok := readRegularImageFile(cachePath, maxRemoteImageBytes); ok && len(data) > 0 {
			apply(data, nil)
			return
		}
	}

	post := a.asyncPost()
	if post == nil {
		data, err := a.fetchRemoteImageBytes(src)
		apply(data, err)
		return
	}
	go func() {
		data, err := a.fetchRemoteImageBytes(src)
		post(func() { apply(data, err) })
	}()
}

func (a *App) trashImageFile(d *document, src string) bool {
	if d == nil || d.space == nil || d.space.IsExternal() || src == "" || isRemoteImageURL(src) {
		return false
	}
	resolved, err := resolveSpaceImage(d.space, d.rel, src)
	if err != nil || resolved == "" {
		return false
	}
	rootEval := canonicalPath(d.space.Root)
	targetEval := canonicalPath(resolved)
	relToRoot, relErr := filepath.Rel(rootEval, targetEval)
	if relErr != nil || !filepath.IsLocal(relToRoot) || relToRoot == "." {
		return false
	}
	if info, stErr := os.Lstat(resolved); stErr != nil || !info.Mode().IsRegular() {
		return false
	}
	// The editor has already removed the image block/run before invoking TrashImageFile.
	// Refuse if any other reference still points to this file.
	if a.hasLocalImageReferences(d.space, targetEval) {
		a.notify("图片仍在其他位置被引用，已保留原文件。")
		return false
	}
	relSlash := filepath.ToSlash(relToRoot)
	kept, ok := a.keepDeletedAsset(d.space.ID, d.space.Name, d.space.Root, relSlash)
	itemTrashPath, err := a.trashItemWithCopy(resolved, kept)
	if err != nil {
		a.notify("移至废纸篓失败。%v", err)
		return false
	}
	a.recordOSTrashPaths(&kept, ok, itemTrashPath, "")
	a.invalidateResolvedImages()
	d.clearImageCache(src)
	a.refreshTree()
	a.notify("已删除图片，原文件已移至「最近删除」")
	return true
}

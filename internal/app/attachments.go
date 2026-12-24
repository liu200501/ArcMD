package app

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo"
)

const assetsDir = "assets"

var imageExtensions = []string{"png", "jpg", "jpeg", "gif", "webp", "bmp"}

// pickImages asks for pictures, copies them beside the document and
// inserts them at the caret as one step of the undo history.
func (a *App) pickImages() {
	d := a.doc
	if d == nil || d.ed.ReadOnly {
		return
	}
	done := func(paths []string) {
		if a.residentDocument(d.space.ID, d.rel) == d {
			a.withDocument(d, func() { a.insertImages(paths, -1) })
		}
	}
	if a.pickFiles != nil {
		a.pickFiles(done)
		return
	}
	win := a.win
	opts := mygo.OpenDialogOptions{Parent: win, Title: i18n.T("插入图片"), Multiple: true,
		Filters: []mygo.FileFilter{{Name: i18n.T("图片"), Extensions: imageExtensions}}}
	go func() {
		paths, err := mygo.Dialog.Open(opts)
		if err == nil && len(paths) > 0 {
			win.Update(func() { done(paths) })
		}
	}()
}

// pickCover asks for a picture for the open document's cover, copies it
// beside the document and gives its URL to done.
func (a *App) pickCover(done func(url string)) {
	d := a.doc
	if d == nil || d.ed.ReadOnly {
		return
	}
	got := func(paths []string) {
		if a.residentDocument(d.space.ID, d.rel) != d || d.ed.ReadOnly || len(paths) == 0 {
			return
		}
		if !isImage(paths[0]) {
			a.notify("封面只能是图片（%s）。", strings.Join(imageExtensions, "、"))
			return
		}
		var rel string
		var err error
		a.withDocument(d, func() { rel, _, err = a.copyAsset(path.Dir(d.rel), paths[0]) })
		if err != nil {
			a.notify("设置封面失败。%v", err)
			return
		}
		done(rel)
	}
	if a.pickFiles != nil {
		a.pickFiles(got)
		return
	}
	win := a.win
	opts := mygo.OpenDialogOptions{Parent: win, Title: i18n.T("选择封面图片"),
		Filters: []mygo.FileFilter{{Name: i18n.T("图片"), Extensions: imageExtensions}}}
	go func() {
		paths, err := mygo.Dialog.Open(opts)
		if err == nil && len(paths) > 0 {
			win.Update(func() { got(paths) })
		}
	}()
}

// isImage reports whether a file's name says it is a picture ArcMD shows.
func isImage(name string) bool {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	return slices.Contains(imageExtensions, ext)
}

// isAttachmentLink reports whether url links from rel in sp to a local regular
// file that is not an ArcMD document, which is how a file attachment is
// written. Document links, note sections and remote addresses are not.
func (a *App) isAttachmentLink(sp *space.Space, rel, url string) bool {
	if sp == nil || sp.IsExternal() {
		return false
	}
	return a.canRevealAttachment(&document{space: sp, rel: rel}, url)
}

// canRevealAttachment reports whether url links to a local regular file that
// is not an ArcMD document, so the file manager can show it.
func (a *App) canRevealAttachment(d *document, url string) bool {
	if d == nil || d.space == nil || url == "" || strings.Contains(url, "://") || strings.HasPrefix(url, "#") {
		return false
	}
	base, _, _ := strings.Cut(url, "#")
	if base == "" {
		return false
	}
	full, err := d.localImage(base)
	if err != nil {
		return false
	}
	info, err := os.Stat(full)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	return !vault.IsDocument(full)
}

// openWithDefaultApp opens a local file in the system's default application,
// which is what clicking a file attachment should do.
func (a *App) openWithDefaultApp(full string) {
	if a.openPath != nil {
		a.openPath(full)
		return
	}
	if err := mygo.Shell.OpenPath(full); err != nil {
		a.notify("无法打开 %s。%v", filepath.Base(full), err)
	}
}

// insertImages copies the files among paths beside the document and inserts
// them, in order, as one step of the undo history: pictures, PDFs, HTML and
// EPUBs as their blocks, and every other file as a link the reader opens in
// the system's default application. Folders are left out with a notice.
func (a *App) insertImages(paths []string, at int) {
	a.insertImagesFor(a.doc, paths, at, nil)
}

// Navigation after a mixed drop must run outside withDocument, even when the
// image host replies synchronously or we fall back to a local attachment.
func (a *App) insertImagesFor(d *document, paths []string, at int, done func()) {
	var pending []pendingImage
	if d == a.doc {
		pending = a.insertLocalImages(paths, at)
	} else if d != nil {
		a.withDocument(d, func() { pending = a.insertLocalImages(paths, at) })
	}
	if len(pending) != 0 {
		a.uploadImagesViaHost(d, pending, at, done)
	} else if done != nil {
		done()
	}
}

func (a *App) insertLocalImages(paths []string, at int) []pendingImage {
	if a.doc == nil || a.doc.isWhiteboard() || a.doc.isPDF() || a.doc.isBook() || a.doc.isMDZ() || a.doc.isDatabase() || a.doc.ed.ReadOnly {
		return nil
	}
	d := a.doc
	if d.loadErr != nil || d.activeRichEditor() == nil {
		return nil
	}
	autoUpload := a.imageHostAutoUploadEnabled()
	var blocks []*model.Block
	var toUpload []pendingImage
	var skipped []string
	for _, src := range paths {
		info, statErr := os.Stat(src)
		if statErr != nil || !info.Mode().IsRegular() {
			skipped = append(skipped, filepath.Base(src))
			continue
		}
		if autoUpload && isImage(src) {
			data, err := os.ReadFile(src)
			if err != nil {
				a.notify("插入 %s 失败。%v", filepath.Base(src), err)
				continue
			}
			toUpload = append(toUpload, pendingImage{
				name: filepath.Base(src),
				alt:  "",
				data: data,
			})
			continue
		}
		rel, _, err := a.copyAsset(path.Dir(d.rel), src)
		if err != nil {
			a.notify("插入 %s 失败。%v", filepath.Base(src), err)
			continue
		}
		if isImage(src) {
			blocks = append(blocks, imageBlock("", rel))
		} else if vault.IsPDF(src) || vault.IsBook(src) {
			blocks = append(blocks, imageBlock(filepath.Base(src), rel))
		} else {
			blocks = append(blocks, attachmentLinkBlock(filepath.Base(src), rel))
		}
	}
	if len(skipped) > 0 {
		a.notify("以下项目不能作为附件插入：%s。", strings.Join(skipped, "、"))
	}
	a.placeImages(blocks, at)
	return toUpload
}

// pasteImage saves a picture pasted from the clipboard beside the document
// (preserving GIF bytes as .gif and otherwise saving as .png) and inserts it
// at the caret, or uploads it to the configured image-host plugin when enabled.
func (a *App) pasteImage(data []byte) {
	if a.doc == nil || a.doc.ed.ReadOnly {
		return
	}
	d := a.doc
	if d == nil || d.loadErr != nil || d.activeRichEditor() == nil {
		return
	}
	now := time.Now()
	if a.pasteNow != nil {
		now = a.pasteNow()
	}
	stamp := now.Format("20060102-150405")
	fileName := stamp + ".png"
	contentType := "image/png"
	if bytes.HasPrefix(data, []byte("GIF8")) {
		fileName = stamp + ".gif"
		contentType = "image/gif"
	}
	if a.imageHostAutoUploadEnabled() {
		a.uploadImagesViaHost(d, []pendingImage{{
			name:        fileName,
			alt:         "",
			contentType: contentType,
			data:        data,
		}}, -1, nil)
		return
	}
	rel, err := a.writeAsset(path.Dir(d.rel), fileName, data)
	if err != nil {
		a.notify("粘贴图片失败。%v", err)
		return
	}
	a.placeImages([]*model.Block{imageBlock("", rel)}, -1)
}

func imageBlock(alt, rel string) *model.Block {
	block := model.NewBlock("image", alt)
	block.URL = rel
	return block
}

// placeImages inserts image blocks as one step of the history: before the
// top-level block at index, or at the caret for -1.
func (a *App) placeImages(blocks []*model.Block, at int) {
	if a.doc == nil || a.doc.ed.ReadOnly {
		return
	}
	if len(blocks) == 0 {
		return
	}
	ed := a.doc.activeRichEditor()
	if ed == nil || ed.ReadOnly {
		return
	}
	if at >= 0 {
		ed.Engine.InsertAt(at, blocks...)
	} else {
		ed.Engine.Edit(func() {
			for _, block := range blocks {
				ed.Engine.Insert(block)
			}
		})
	}
	last := blocks[len(blocks)-1]
	if last.Kind != "image" {
		if leaf, ok := ed.Engine.LeafByID(last.ID); ok {
			ed.SetSelection(leaf.End, leaf.End)
		}
		ed.Focus()
		return
	}
	if vault.IsPDF(last.URL) || vault.IsBook(last.URL) {
		ed.FocusBlock(last.ID)
		ed.Focus()
		return
	}
	if len(blocks) > 1 {
		ids := make([]string, 0, len(blocks))
		allPics := true
		for _, b := range blocks {
			if b.Kind != "image" || vault.IsPDF(b.URL) || vault.IsBook(b.URL) {
				allPics = false
				break
			}
			ids = append(ids, b.ID)
		}
		if allPics {
			ed.FocusInsertedImages(ids)
			return
		}
	}
	ed.FocusInsertedImage(last.ID)
}

// attachmentLinkBlock is an ordinary paragraph holding a local link to the
// copied file, as Markdown represents a file that is not a picture.
func attachmentLinkBlock(name, rel string) *model.Block {
	block := model.NewBlock("paragraph", name)
	block.Runs = []model.Run{{Text: name, Style: model.Style{Link: rel}}}
	return block
}

// copyAsset copies the file at src into the folder assets beside the
// documents of dir, reusing an existing identical file inside the destination
// folder (or src itself when already located there) instead of duplicating it,
// and returns its URL from dir and its bytes.
func (a *App) copyAsset(dir, src string) (string, []byte, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return "", nil, err
	}
	rel, err := a.storeAsset(a.doc, dir, filepath.Base(src), data, src)
	return rel, data, err
}

// createNumberedAsset never replaces an existing file. Only imports may
// reuse an identical regular file. Edits always need an independent copy.
func createNumberedAsset(dir, base string, data []byte, reuse bool) (string, bool, error) {
	if !filepath.IsLocal(base) || filepath.Base(base) != base || base == "." {
		return "", false, vault.ErrOutside
	}
	ext := vault.FileExt(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 1; ; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s-%d%s", stem, i, ext)
		}
		full := filepath.Join(dir, name)
		info, err := os.Lstat(full)
		if err == nil {
			if reuse && info.Mode().IsRegular() && info.Size() == int64(len(data)) {
				if old, err := os.ReadFile(full); err == nil && bytes.Equal(old, data) {
					return full, false, nil
				}
			}
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", false, err
		}
		err = fsutil.CreateFileAtomic(full, data, 0644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return full, err == nil, err
	}
}

// writeAsset writes data into the folder assets beside the documents of
// dir as a new file named for name, numbered when the name is taken, and
// returns its URL from them. It never replaces a file.
func (a *App) writeAsset(dir, name string, data []byte) (string, error) {
	return a.writeAssetFor(a.doc, dir, name, data)
}

func (a *App) writeAssetFor(d *document, dir, name string, data []byte) (string, error) {
	return a.storeAsset(d, dir, name, data, "")
}

func (a *App) storeAsset(d *document, dir, name string, data []byte, src string) (string, error) {
	return a.storeAssetTracked(d, dir, name, data, src, nil)
}

func (a *App) storeAssetTracked(d *document, dir, name string, data []byte, src string, createdFiles *assetCopies) (string, error) {
	root, nameOnDisk, err := fileLocation(d.space, d.rel)
	if err != nil {
		return "", err
	}
	var urls []string
	if !d.space.IsExternal() && d.space.DocSubdirAssets && attachmentFolder(d.space) != "" && d.ed != nil {
		urls = d.ed.ImageURLs()
		if d.ed.Doc != nil && d.ed.Doc.Cover != "" {
			urls = append(urls, d.ed.Doc.Cover)
		}
	}
	if d.space.IsExternal() {
		dir = path.Dir(nameOnDisk)
	}
	dest := resolveDocAssetDest(d.space, dir, d.rel, urls...)
	// A configured "." is the space root. Resolve expects a child path.
	folder := root
	if dest.writeDir != "." {
		folder, err = vault.Resolve(root, dest.writeDir)
		if err != nil {
			return "", err
		}
	}
	base := assetName(name)
	// Preserve the actual filename when the source already lives here.
	if src != "" && canonicalPath(filepath.Dir(src)) == canonicalPath(folder) {
		if info, err := os.Lstat(src); err == nil && info.Mode().IsRegular() {
			base = filepath.Base(src)
		}
	}
	full, created, err := createNumberedAsset(folder, base, data, src != "")
	if err != nil {
		return "", err
	}
	if created {
		a.markSelfWrite(full)
		if createdFiles != nil {
			*createdFiles = append(*createdFiles, full)
		}
	}
	rel := path.Join(dest.urlDir, filepath.Base(full))
	if dest.folderMode {
		return docRelativeURL(dir, rel), nil
	}
	return escapeImagePath(rel), nil
}

// assetName is a file's name as a URL can hold it without escapes:
// spaces and the characters Markdown's links mind become dashes.
func assetName(name string) string {
	r := strings.NewReplacer(" ", "-", "(", "-", ")", "-", "[", "-", "]", "-", "<", "-", ">", "-", "#", "-", "?", "-", "%", "-")
	name = r.Replace(name)
	if name == "" || name == "." || name == ".." {
		return "file"
	}
	return name
}

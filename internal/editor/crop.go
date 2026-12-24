package editor

// Cropping a picture: both the image viewer's integrated Crop mode and the
// image context menu's "裁剪图片…" share this single geometry engine and render
// inside ImageViewer's Liquid Glass full-viewport shell.

import (
	"image"

	"github.com/egoist/mygo/ui"
)

type cropAspectPreset struct {
	key   string
	label string
	ratio float32 // 0 = free, <0 = original image ratio, >0 = width/height
}

var cropAspectPresets = []cropAspectPreset{
	{key: "", label: "自由", ratio: 0},
	{key: "orig", label: "原比例", ratio: -1},
	{key: "1:1", label: "1:1", ratio: 1},
	{key: "4:3", label: "4:3", ratio: 4.0 / 3.0},
	{key: "3:2", label: "3:2", ratio: 3.0 / 2.0},
	{key: "16:9", label: "16:9", ratio: 16.0 / 9.0},
	{key: "3:4", label: "3:4", ratio: 3.0 / 4.0},
	{key: "9:16", label: "9:16", ratio: 9.0 / 16.0},
}

// imageCropper holds the crop frame in the displayed bitmap's pixel coordinates.
type imageCropper struct {
	open         bool
	direct       bool // true when opened straight from right-click "裁剪图片…"
	id, url      string
	bitmap       *ui.Bitmap
	nativeW      int
	nativeH      int
	x0, y0       float32
	x1, y1       float32
	aspectKey    string
	aspect       float32 // 0 = free, >0 = locked width/height
	canOverwrite bool
	overwrite    bool
}

// cropMin is the smallest frame, in the picture's pixels.
const cropMin = 8

// cropRect is the frame as whole pixels in bitmap coordinates.
func (k *imageCropper) cropRect() image.Rectangle {
	return image.Rect(int(k.x0+.5), int(k.y0+.5), int(k.x1+.5), int(k.y1+.5))
}

// nativeCropRect maps the bitmap-space crop frame into full native image pixels.
func (k *imageCropper) nativeCropRect() image.Rectangle {
	r := k.cropRect()
	if k.bitmap == nil {
		return r
	}
	bw, bh := k.bitmap.Size()
	if bw <= 0 || bh <= 0 || k.nativeW <= 0 || k.nativeH <= 0 || (k.nativeW == bw && k.nativeH == bh) {
		return r
	}
	sx := float32(k.nativeW) / float32(bw)
	sy := float32(k.nativeH) / float32(bh)
	nr := image.Rect(
		int(k.x0*sx+.5),
		int(k.y0*sy+.5),
		int(k.x1*sx+.5),
		int(k.y1*sy+.5),
	)
	return nr.Intersect(image.Rect(0, 0, k.nativeW, k.nativeH))
}

// isWhole reports whether the crop frame covers the entire picture.
func (k *imageCropper) isWhole() bool {
	if k.bitmap == nil {
		return true
	}
	bw, bh := k.bitmap.Size()
	return k.cropRect() == image.Rect(0, 0, bw, bh)
}

// reset restores the crop frame to the full picture with free aspect ratio.
func (k *imageCropper) reset() {
	if k.bitmap == nil {
		return
	}
	w, h := k.bitmap.Size()
	k.x0, k.y0, k.x1, k.y1 = 0, 0, float32(w), float32(h)
	k.aspectKey, k.aspect = "", 0
}

// setAspect applies an aspect ratio preset, fitting the largest centered frame
// of that ratio inside the image. Passing ratio <= 0 unlocks free cropping.
func (k *imageCropper) setAspect(key string, ratio float32) {
	if k.bitmap == nil {
		return
	}
	w, h := k.bitmap.Size()
	fw, fh := float32(w), float32(h)
	if fw <= 0 || fh <= 0 {
		return
	}
	k.aspectKey = key
	if ratio == 0 {
		k.aspect = 0
		return
	}
	if ratio < 0 {
		ratio = fw / fh
	}
	k.aspect = ratio
	// Fit the largest rectangle of aspect ratio inside [0, fw] × [0, fh], centered.
	boxW, boxH := fw, fw/ratio
	if boxH > fh {
		boxH = fh
		boxW = fh * ratio
	}
	boxW = max(min(fw, float32(cropMin)), boxW)
	boxH = max(min(fh, float32(cropMin)), boxH)
	cx, cy := fw/2, fh/2
	k.x0, k.y0 = cx-boxW/2, cy-boxH/2
	k.x1, k.y1 = cx+boxW/2, cy+boxH/2
}

// move drags the frame by dx, dy pixels, kept on the picture.
func (k *imageCropper) move(dx, dy float32) {
	w, h := k.bitmap.Size()
	dx = max(-k.x0, min(dx, float32(w)-k.x1))
	dy = max(-k.y0, min(dy, float32(h)-k.y1))
	k.x0, k.x1, k.y0, k.y1 = k.x0+dx, k.x1+dx, k.y0+dy, k.y1+dy
}

// resize drags corner (0 top left, 1 top right, 2 bottom right, 3 bottom left)
// by dx, dy pixels, kept on the picture and no smaller than cropMin. When
// k.aspect > 0, the frame preserves its locked aspect ratio around the opposite
// anchored corner.
func (k *imageCropper) resize(corner int, dx, dy float32) {
	w, h := k.bitmap.Size()
	fw, fh := float32(w), float32(h)
	if k.aspect <= 0 {
		if corner == 0 || corner == 3 {
			k.x0 = max(0, min(k.x0+dx, k.x1-cropMin))
		} else {
			k.x1 = min(fw, max(k.x1+dx, k.x0+cropMin))
		}
		if corner == 0 || corner == 1 {
			k.y0 = max(0, min(k.y0+dy, k.y1-cropMin))
		} else {
			k.y1 = min(fh, max(k.y1+dy, k.y0+cropMin))
		}
		return
	}

	// Aspect-locked corner resize with opposite corner anchored.
	ratio := k.aspect
	var ax, ay float32
	var maxW, maxH float32
	var candW, candH float32
	switch corner {
	case 0: // TL moves, BR anchored
		ax, ay = k.x1, k.y1
		maxW, maxH = ax, ay
		candW, candH = ax-(k.x0+dx), ay-(k.y0+dy)
	case 1: // TR moves, BL anchored
		ax, ay = k.x0, k.y1
		maxW, maxH = fw-ax, ay
		candW, candH = (k.x1+dx)-ax, ay-(k.y0+dy)
	case 2: // BR moves, TL anchored
		ax, ay = k.x0, k.y0
		maxW, maxH = fw-ax, fh-ay
		candW, candH = (k.x1+dx)-ax, (k.y1+dy)-ay
	default: // BL moves, TR anchored
		ax, ay = k.x1, k.y0
		maxW, maxH = ax, fh-ay
		candW, candH = ax-(k.x0+dx), (k.y1+dy)-ay
	}

	minW := float32(cropMin)
	minH := float32(cropMin)
	if minW/ratio < minH {
		minW = minH * ratio
	} else {
		minH = minW / ratio
	}
	limitW := min(maxW, maxH*ratio)
	if limitW < minW {
		return
	}

	// Follow whichever axis the pointer moved further along.
	var newW float32
	if abs32(dx) >= abs32(dy)*ratio {
		newW = candW
	} else {
		newW = candH * ratio
	}
	newW = max(minW, min(limitW, newW))
	newH := newW / ratio

	switch corner {
	case 0:
		k.x0, k.y0, k.x1, k.y1 = ax-newW, ay-newH, ax, ay
	case 1:
		k.x0, k.y0, k.x1, k.y1 = ax, ay-newH, ax+newW, ay
	case 2:
		k.x0, k.y0, k.x1, k.y1 = ax, ay, ax+newW, ay+newH
	default:
		k.x0, k.y0, k.x1, k.y1 = ax-newW, ay, ax, ay+newH
	}
}

// openCropper opens the unified ImageViewer directly in Crop mode for picture
// id at url.
func (e *Editor) openCropper(id, url string, b *ui.Bitmap) {
	if b == nil {
		return
	}
	res := ImageResource{Bitmap: b, Local: true}
	if cached, ok := e.images[url]; ok && cached.Bitmap != nil {
		res = cached
		if res.Bitmap == nil {
			res.Bitmap = b
		}
	}
	bw, bh := b.Size()
	if res.Width <= 0 || res.Height <= 0 {
		res.Width, res.Height = bw, bh
	}
	opts := e.viewerOpts
	item := ImageGalleryItem{
		BlockID:  id,
		InlineAt: -1,
		Name:     imageName(url),
		Src:      url,
		Local:    true,
		Still:    len(res.Frames) == 0 && res.SVG == nil,
	}
	if leaf, ok := e.Engine.LeafByID(id); ok && leaf.Block != nil {
		item.Caption = leaf.Block.Text()
	}
	e.imageViewer.OpenInCrop(item, res, opts, e.ReadOnly, func() {
		e.invalidate()
		if opts.OnImageViewerClose != nil {
			opts.OnImageViewerClose()
		}
	})
	e.updateAfter(0)
}

// OpenCropper opens the unified crop mode for the picture id, when it is shown
// and still.
func (e *Editor) OpenCropper(id string) bool {
	for _, r := range e.rows {
		if r.picture != nil && r.leaf.Block.ID == id && r.picture.resource.Bitmap != nil && len(r.picture.resource.Frames) == 0 {
			e.openCropper(id, r.leaf.Block.URL, r.picture.resource.Bitmap)
			return true
		}
	}
	return false
}

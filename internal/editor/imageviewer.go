package editor

import (
	"image"
	"math"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	coverGalleryID      = "__doc_cover__"
	viewerMinScale      = float32(0.25)
	viewerMaxScale      = float32(4.0)
	viewerMinPinchScale = float32(0.10)
	viewerMaxPinchScale = float32(8.0)
)

type viewerMode uint8

const (
	viewerModeView viewerMode = iota
	viewerModeAnnotate
	viewerModeCrop
)

// ImageOverwriteMode controls how an image edit writes to disk and updates references.
type ImageOverwriteMode uint8

const (
	// ImageOverwriteCopy writes a sibling copy without altering original or references.
	ImageOverwriteCopy ImageOverwriteMode = iota
	// ImageOverwriteCurrent writes a new file and updates ONLY the current reference.
	ImageOverwriteCurrent
	// ImageOverwriteAll backs up the original and overwrites the physical file in place.
	ImageOverwriteAll
)

// ImageTarget identifies a single occurrence. InlineAt is a UTF-16 offset
// or -1 for a block or cover. Src protects against stale selections.
type ImageTarget struct {
	BlockID  string
	InlineAt int
	IsCover  bool
	Src      string
}

// ImageEdit carries exactly one operation and its requested persistence scope.
type ImageEdit struct {
	ImageTarget
	Mode      ImageOverwriteMode
	Crop      image.Rectangle
	Transform ImageTransform
	Annotated image.Image
}

// ImageEditResult reports the committed URL even for in-place changes.
type ImageEditResult struct{ Src string }

func (v *ImageViewer) target() ImageTarget {
	item := v.currentItem()
	return ImageTarget{item.BlockID, item.InlineAt, item.IsCover, v.src}
}

// Menu transforms keep shared sources intact without opening the viewer.
func (o Options) transformImage(id string, at int, src string, op ImageTransform) {
	req := ImageEdit{ImageTarget: ImageTarget{id, at, false, src}, Transform: op, Mode: ImageOverwriteCurrent}
	apply := func(info ImageRefInfo, err error) {
		if err != nil {
			return
		}
		if info.CanOverwriteAll && info.RefCount == 1 {
			req.Mode = ImageOverwriteAll
		}
		_, _ = o.EditImage(req)
	}
	if o.CheckImageRefs != nil {
		o.CheckImageRefs(req.ImageTarget, apply)
	} else {
		apply(ImageRefInfo{}, nil)
	}
}

// ImageRefSource identifies one document or knowledge card occurrence referencing an image.
type ImageRefSource struct {
	Title     string
	Subtext   string
	IsCard    bool
	IsCurrent bool
	Count     int
}

// ImageRefInfo holds capabilities and, after a fresh check, reference details.
type ImageRefInfo struct {
	Draft               bool // Apply to the active card draft without publishing an asset.
	Local               bool
	InSpace             bool
	CanOverwriteAll     bool
	CanOverwriteCurrent bool
	RefCount            int
	Refs                []ImageRefSource
	NonNativeFormat     bool
}

type overwriteConfirmState struct {
	refCount int
	refs     []ImageRefSource
	onChoice func(mode ImageOverwriteMode)
}

// ImageGalleryItem describes one image navigable inside ImageViewer.
type ImageGalleryItem struct {
	BlockID  string
	InlineAt int
	Name     string
	Src      string
	Caption  string
	Local    bool
	IsCover  bool
	Still    bool
}

type galleryImageItem = ImageGalleryItem

type galleryRequest struct {
	index, step int
	updates     *ui.Signal[uint64]
}

// ImageViewer holds the state of the full-viewport frosted lightbox and its
// built-in Crop, Transform (Rotate/Flip), Caption, and Annotation modes.
// Both Editor (document images, covers, right-click Crop) and App (knowledge
// card covers & detail images) render through this single unified component.
type ImageViewer struct {
	open, actual    bool
	readOnly        bool
	mode            viewerMode
	transformOpen   bool
	captionOpen     bool
	captionDraft    string
	zoom            float32
	pan             ui.Point
	rotation        int
	shownScale      float32
	shownPan        ui.Point
	shownRotation   float32
	zoomAtTime      time.Time
	openedAt        time.Time
	origin          ui.Rect
	name            string
	src             string
	local           bool
	bitmap          *ui.Bitmap
	bitmapDark      *ui.Bitmap
	frames          []*ui.Bitmap
	delays          []time.Duration
	loopCount       uint16
	width           int
	height          int
	svg             *ui.SVG
	svgDark         *ui.SVG
	scroll          scrollPosition
	gallery         []ImageGalleryItem
	galleryIndex    int
	pending         *galleryRequest
	lightboxOpts    Options
	refInfo         ImageRefInfo
	pendingConfirm  *overwriteConfirmState
	checking        *ImageTarget
	ann             imageAnnotator
	crop            imageCropper
	setCaption      func(id, caption string) bool
	resolveBlockURL func(id string) string
	onClose         func()
}

// IsOpen reports whether the image viewer is currently displayed.
func (v *ImageViewer) IsOpen() bool { return v != nil && v.open }

// ImageViewerOpen reports whether this editor's image lightbox is currently open.
func (e *Editor) ImageViewerOpen() bool { return e != nil && e.imageViewer.IsOpen() }

// Close dismisses the image viewer and releases decoded references.
func (v *ImageViewer) Close() {
	if v == nil {
		return
	}
	onClose := v.onClose
	*v = ImageViewer{}
	if onClose != nil {
		onClose()
	}
}

// Open opens the image viewer for a standalone host (such as knowledge card
// covers in App), showing item galleryIndex from gallery.
func (v *ImageViewer) Open(name, src string, res ImageResource, origin ui.Rect, gallery []ImageGalleryItem, galleryIndex int, opts Options, onClose func()) {
	v.openGallery(name, src, res, origin, gallery, galleryIndex, opts, false, onClose)
}

func (v *ImageViewer) openGallery(name, src string, res ImageResource, origin ui.Rect, gallery []ImageGalleryItem, galleryIndex int, opts Options, readOnly bool, onClose func()) {
	if len(gallery) == 0 {
		gallery = []ImageGalleryItem{{
			InlineAt: -1,
			Name:     name,
			Src:      src,
			Local:    res.Local && !isRemoteHTTPImageURL(src),
			Still:    res.Bitmap != nil && len(res.Frames) == 0 && res.SVG == nil,
		}}
		galleryIndex = 0
	}
	if galleryIndex < 0 || galleryIndex >= len(gallery) {
		galleryIndex = 0
	}
	*v = ImageViewer{
		open:         true,
		readOnly:     readOnly,
		mode:         viewerModeView,
		origin:       origin,
		gallery:      gallery,
		galleryIndex: galleryIndex,
		lightboxOpts: opts,
		onClose:      onClose,
	}
	v.showImage(name, src, res)
}

// OpenInCrop opens the unified image viewer directly in Crop mode (used by the
// right-click "裁剪图片…" menu item and Editor.OpenCropper).
func (v *ImageViewer) OpenInCrop(item ImageGalleryItem, res ImageResource, opts Options, readOnly bool, onClose func()) {
	if res.Bitmap == nil {
		return
	}
	*v = ImageViewer{
		open:         true,
		readOnly:     readOnly,
		mode:         viewerModeView,
		gallery:      []ImageGalleryItem{item},
		galleryIndex: 0,
		lightboxOpts: opts,
		onClose:      onClose,
	}
	v.showImage(item.Name, item.Src, res)
	v.enterCrop(true)
}

// InvalidateImage resumes a pending async gallery load when src finishes decoding.
// Passing an empty src resumes whichever gallery item is currently pending.
func (v *ImageViewer) InvalidateImage(src string, cache map[string]ImageResource) {
	if v == nil || !v.open || v.pending == nil {
		return
	}
	if v.pending.index >= 0 && v.pending.index < len(v.gallery) && (src == "" || v.gallery[v.pending.index].Src == src) {
		v.loadGalleryImage(*v.pending, cache)
	}
}

func (v *ImageViewer) currentItem() ImageGalleryItem {
	if v.galleryIndex >= 0 && v.galleryIndex < len(v.gallery) {
		return v.gallery[v.galleryIndex]
	}
	return ImageGalleryItem{InlineAt: -1, Name: v.name, Src: v.src, Local: v.local, Still: v.isStillBitmap()}
}

func (v *ImageViewer) isStillBitmap() bool {
	return v.bitmap != nil && len(v.frames) == 0 && v.svg == nil
}

func (v *ImageViewer) hasVisual() bool {
	if v.mode == viewerModeCrop && v.crop.bitmap != nil {
		w, h := v.crop.bitmap.Size()
		if w > 0 && h > 0 {
			return true
		}
	}
	if v.mode == viewerModeAnnotate && v.ann.baseBitmap != nil {
		w, h := v.ann.baseBitmap.Size()
		if w > 0 && h > 0 {
			return true
		}
	}
	if v.bitmap != nil {
		w, h := v.bitmap.Size()
		if w > 0 && h > 0 {
			return true
		}
	}
	if v.svg != nil {
		_, _, ok := validSVGDimensions(v.svg.Size())
		return ok
	}
	return false
}

func (v *ImageViewer) svgFor(dark bool) *ui.SVG {
	if dark && v.svgDark != nil {
		return v.svgDark
	}
	return v.svg
}

func (v *ImageViewer) bitmapFor(dark bool) *ui.Bitmap {
	if v.mode == viewerModeAnnotate && v.ann.baseBitmap != nil {
		return v.ann.baseBitmap
	}
	if dark && v.bitmapDark != nil {
		return v.bitmapDark
	}
	return v.bitmap
}

func (v *ImageViewer) intrinsicSize() (float32, float32) {
	if v.mode == viewerModeAnnotate && v.ann.canvasW > 0 && v.ann.canvasH > 0 {
		return v.ann.canvasW, v.ann.canvasH
	}
	if v.bitmap != nil {
		if v.width > 0 && v.height > 0 {
			return float32(v.width), float32(v.height)
		}
		w, h := v.bitmap.Size()
		return float32(w), float32(h)
	}
	if v.svg != nil {
		if vw, vh, ok := validSVGDimensions(v.svg.Size()); ok {
			return vw, vh
		}
	}
	return 0, 0
}

func (v *ImageViewer) effectiveSize() (float32, float32) {
	iw, ih := v.intrinsicSize()
	if v.mode == viewerModeView && (v.rotation == 90 || v.rotation == 270) {
		return ih, iw
	}
	return iw, ih
}

func (v *ImageViewer) fitScaleFor(w, h float32) float32 {
	ew, eh := v.effectiveSize()
	fitW := max(80, w-64)
	fitH := max(80, h-160)
	return min(float32(1), fitW/max(1, ew), fitH/max(1, eh))
}

func (v *ImageViewer) scaleFor(w, h float32) float32 {
	if v.zoom > 0 {
		return v.zoom
	}
	if v.actual {
		return 1
	}
	return v.fitScaleFor(w, h)
}

func (v *ImageViewer) zoomAt(scale, x, y, w, h float32) {
	old := v.scaleFor(w, h)
	next := max(viewerMinPinchScale, min(viewerMaxPinchScale, scale))
	ratio := next / max(0.0001, old)
	v.pan.X = (v.pan.X-(x-w/2))*ratio + (x - w/2)
	v.pan.Y = (v.pan.Y-(y-h/2))*ratio + (y - h/2)
	v.zoom, v.actual = next, math.Abs(float64(next-1)) < 0.005
	v.clampPan(w, h)
}

func (v *ImageViewer) clampPan(w, h float32) {
	ew, eh := v.effectiveSize()
	scale := v.scaleFor(w, h)
	x, y := max(0, (ew*scale-w)/2+40), max(0, (eh*scale-h)/2+60)
	if ew*scale <= w {
		x = 0
	}
	if eh*scale <= h {
		y = 0
	}
	v.pan.X = max(-x, min(x, v.pan.X))
	v.pan.Y = max(-y, min(y, v.pan.Y))
}

func (v *ImageViewer) imageRectOnStage(stage ui.Rect, scale float32, pan ui.Point) ui.Rect {
	iw, ih := v.intrinsicSize()
	pw, ph := iw*scale, ih*scale
	return ui.Rect{
		X: stage.X + (stage.W-pw)/2 + pan.X,
		Y: stage.Y + (stage.H-ph)/2 + pan.Y,
		W: pw,
		H: ph,
	}
}

func (v *ImageViewer) pointInDisplayedImage(stage ui.Rect, pt ui.Point, scale float32, pan ui.Point) bool {
	ew, eh := v.effectiveSize()
	cx := stage.X + stage.W/2 + pan.X
	cy := stage.Y + stage.H/2 + pan.Y
	hw := ew*scale/2 + 2
	hh := eh*scale/2 + 2
	return pt.X >= cx-hw && pt.X <= cx+hw && pt.Y >= cy-hh && pt.Y <= cy+hh
}

func (v *ImageViewer) resetTransform() {
	v.zoom, v.actual, v.pan = 0, false, ui.Point{}
	if v.mode == viewerModeView {
		v.rotation = 0
	}
}

func (v *ImageViewer) rotatePreview(delta int) {
	if v.mode != viewerModeView {
		return
	}
	v.rotation = (v.rotation + delta + 360) % 360
	v.pan = ui.Point{}
}

func (v *ImageViewer) effectiveReadOnly() bool {
	return v.readOnly && !v.lightboxOpts.AllowImageEditInReadOnly
}

func (v *ImageViewer) refreshRefInfo() {
	if !v.local || v.src == "" {
		v.refInfo = ImageRefInfo{}
		return
	}
	info := ImageRefInfo{Local: true, InSpace: true, CanOverwriteAll: true, CanOverwriteCurrent: true, RefCount: 1}
	if status := v.lightboxOpts.ImageRefStatus; status != nil {
		info = status(v.src)
	}
	if v.effectiveReadOnly() {
		info.CanOverwriteAll = false
		info.CanOverwriteCurrent = false
	}
	v.refInfo = info
}

func (v *ImageViewer) updateCurrentSrc(nextSrc string) {
	if nextSrc == "" || nextSrc == v.src {
		return
	}
	v.src = nextSrc
	v.name = imageName(nextSrc)
	if v.galleryIndex >= 0 && v.galleryIndex < len(v.gallery) {
		v.gallery[v.galleryIndex].Src = nextSrc
		v.gallery[v.galleryIndex].Name = v.name
	}
}

// showImage displays the already-decoded GPU bitmap immediately (zero
// main-thread disk decode stall on open or gallery switching). Full native
// pixels are decoded lazily only when exporting annotations.
func (v *ImageViewer) showImage(name, src string, res ImageResource) {
	v.name, v.src, v.local = name, src, res.Local && !isRemoteHTTPImageURL(src)
	v.bitmap, v.bitmapDark = res.Bitmap, res.BitmapDark
	v.frames, v.delays, v.loopCount = res.Frames, res.Delays, res.LoopCount
	v.width, v.height = res.Width, res.Height
	v.svg, v.svgDark = res.SVGFor(false), res.SVGFor(true)
	v.ann = imageAnnotator{sizeIdx: 1}
	v.crop = imageCropper{}
	v.mode = viewerModeView
	v.transformOpen = false
	v.captionOpen = false
	v.captionDraft = ""
	v.pendingConfirm = nil
	v.checking = nil
	v.refreshRefInfo()
}

func (v *ImageViewer) canRevealSource() bool {
	if v.lightboxOpts.RevealImage == nil || !v.local || v.src == "" {
		return false
	}
	if v.lightboxOpts.ResolveImagePath != nil {
		return v.lightboxOpts.ResolveImagePath(v.src) != ""
	}
	return true
}

// canOverwriteSource reports whether the current picture supports "覆盖原图"
// (either single-ref direct overwrite, multi-ref confirm, or non-native branch).
func (v *ImageViewer) canOverwriteSource() bool {
	if v.effectiveReadOnly() || !v.local || v.src == "" {
		return false
	}
	return v.refInfo.CanOverwriteAll || (v.refInfo.CanOverwriteCurrent && (v.refInfo.InSpace || v.refInfo.NonNativeFormat))
}

// A delayed check belongs to one viewer session, mode and occurrence.
// Confirming "all" rechecks again in case the reference list changed.
func (v *ImageViewer) requestImageEdit(overwrite bool, changed func(), apply func(ImageOverwriteMode)) {
	if v.checking != nil || v.pendingConfirm != nil || v.effectiveReadOnly() {
		return
	}
	v.pending = nil
	if !overwrite {
		apply(ImageOverwriteCurrent)
		changed()
		return
	}
	var check func(*ImageRefInfo)
	check = func(confirmed *ImageRefInfo) {
		target, mode := v.target(), v.mode
		v.checking = &target
		done := func(info ImageRefInfo, err error) {
			if v.checking != &target {
				return
			}
			v.checking = nil
			if !v.open || v.mode != mode || v.target() != target || v.effectiveReadOnly() {
				return
			}
			if err != nil {
				changed()
				return
			}
			v.refInfo = info
			if info.CanOverwriteAll && info.RefCount > 1 && (confirmed == nil || info.RefCount != confirmed.RefCount || !slices.Equal(info.Refs, confirmed.Refs)) {
				v.pendingConfirm = &overwriteConfirmState{refCount: info.RefCount, refs: info.Refs, onChoice: func(choice ImageOverwriteMode) {
					v.pendingConfirm = nil
					if choice == ImageOverwriteAll {
						check(&info)
					} else {
						apply(choice)
					}
					changed()
				}}
			} else if info.CanOverwriteAll {
				apply(ImageOverwriteAll)
			} else if info.CanOverwriteCurrent {
				apply(ImageOverwriteCurrent)
			}
			changed()
		}
		if fn := v.lightboxOpts.CheckImageRefs; fn != nil {
			fn(target, done)
		} else {
			v.refreshRefInfo()
			done(v.refInfo, nil)
		}
	}
	check(nil)
}

func (v *ImageViewer) canCropCurrent() bool {
	if v.effectiveReadOnly() || !v.local || !v.isStillBitmap() || v.lightboxOpts.EditImage == nil {
		return false
	}
	cur := v.currentItem()
	if cur.IsCover && cur.BlockID == coverGalleryID {
		return false
	}
	return cur.InlineAt < 0
}

func (v *ImageViewer) canPersistTransform() bool {
	if v.effectiveReadOnly() || !v.local || !v.isStillBitmap() || v.lightboxOpts.EditImage == nil {
		return false
	}
	cur := v.currentItem()
	if cur.IsCover && cur.BlockID == coverGalleryID {
		return false
	}
	return true
}

func (v *ImageViewer) canEditCaption() bool {
	if v.readOnly || v.setCaption == nil {
		return false
	}
	cur := v.currentItem()
	return cur.BlockID != "" && !cur.IsCover
}

// reloadCurrentVisual pulls the freshly mutated visual (after crop or
// rotate/flip) back into the open viewer without closing it.
func (v *ImageViewer) reloadCurrentVisual(cache map[string]ImageResource, preferredSrc string) {
	cur := v.currentItem()
	nextSrc := v.src
	if preferredSrc != "" {
		nextSrc = preferredSrc
	} else if cur.BlockID != "" && v.resolveBlockURL != nil {
		if u := v.resolveBlockURL(cur.BlockID); u != "" {
			nextSrc = u
		}
	}
	var res ImageResource
	if v.lightboxOpts.LoadImage != nil && nextSrc != "" {
		res = v.lightboxOpts.LoadImage(nextSrc)
	}
	if !res.HasVisual() && cache != nil && nextSrc != "" {
		res = cache[nextSrc]
	}
	if !res.HasVisual() && v.lightboxOpts.LoadRawImage != nil && nextSrc != "" {
		if raw := v.lightboxOpts.LoadRawImage(nextSrc); raw != nil {
			b := raw.Bounds()
			res = ImageResource{
				Bitmap: ui.NewBitmap(raw),
				Width:  b.Dx(),
				Height: b.Dy(),
				Local:  v.local,
			}
		}
	}
	if res.HasVisual() {
		v.updateCurrentSrc(nextSrc)
		v.bitmap, v.bitmapDark = res.Bitmap, res.BitmapDark
		v.frames, v.delays, v.loopCount = res.Frames, res.Delays, res.LoopCount
		v.width, v.height = res.Width, res.Height
		if v.width <= 0 || v.height <= 0 {
			if v.bitmap != nil {
				v.width, v.height = v.bitmap.Size()
			}
		}
		v.svg, v.svgDark = res.SVGFor(false), res.SVGFor(true)
	}
	v.rotation, v.shownRotation = 0, 0
	v.zoom, v.actual, v.pan = 0, false, ui.Point{}
	v.shownScale, v.shownPan = 0, ui.Point{}
	v.refreshRefInfo()
}

func (v *ImageViewer) execTransform(op ImageTransform, mode ImageOverwriteMode, cache map[string]ImageResource) {
	result, err := v.lightboxOpts.EditImage(ImageEdit{ImageTarget: v.target(), Mode: mode, Transform: op})
	if err == nil {
		v.reloadCurrentVisual(cache, result.Src)
	}
}

func (v *ImageViewer) requestTransform(op ImageTransform, cache map[string]ImageResource, changed func()) {
	if v.canPersistTransform() {
		v.requestImageEdit(true, changed, func(mode ImageOverwriteMode) {
			v.execTransform(op, mode, cache)
		})
		return
	}
	// Fallback non-destructive preview rotation for remote or read-only pictures.
	switch op {
	case ImageRotateCW:
		v.rotatePreview(90)
	case ImageRotateCCW:
		v.rotatePreview(-90)
	case ImageRotate180:
		v.rotatePreview(180)
	}
	changed()
}

// enterCrop switches into Crop mode immediately using the displayed bitmap and
// mapping crop coordinates cleanly to full native dimensions on apply.
func (v *ImageViewer) enterCrop(direct bool) bool {
	if v.bitmap == nil || !v.isStillBitmap() {
		return false
	}
	bw, bh := v.bitmap.Size()
	if bw <= 0 || bh <= 0 {
		return false
	}
	nw, nh := v.width, v.height
	if nw <= 0 || nh <= 0 {
		nw, nh = bw, bh
	}
	cur := v.currentItem()
	canOver := v.canOverwriteSource()
	v.pending = nil
	v.checking = nil
	v.crop = imageCropper{
		open:         true,
		direct:       direct,
		id:           cur.BlockID,
		url:          v.src,
		bitmap:       v.bitmap,
		nativeW:      nw,
		nativeH:      nh,
		x1:           float32(bw),
		y1:           float32(bh),
		canOverwrite: canOver,
		overwrite:    canOver,
	}
	v.mode = viewerModeCrop
	v.transformOpen = false
	v.captionOpen = false
	v.pendingConfirm = nil
	return true
}

func (v *ImageViewer) exitCrop() {
	v.checking = nil
	v.crop = imageCropper{}
	v.mode = viewerModeView
}

func (v *ImageViewer) execCrop(mode ImageOverwriteMode, open *ui.Signal[bool], cache map[string]ImageResource) bool {
	if v.mode != viewerModeCrop || v.crop.isWhole() {
		return false
	}
	direct := v.crop.direct
	if v.lightboxOpts.EditImage == nil {
		return false
	}
	result, err := v.lightboxOpts.EditImage(ImageEdit{ImageTarget: v.target(), Mode: mode, Crop: v.crop.nativeCropRect()})
	if err != nil {
		return false
	}
	nextSrc := result.Src
	v.crop = imageCropper{}
	v.mode = viewerModeView
	if direct {
		open.Set(false)
		return true
	}
	v.reloadCurrentVisual(cache, nextSrc)
	return true
}

func (v *ImageViewer) requestCrop(open *ui.Signal[bool], cache map[string]ImageResource, changed func()) {
	if v.mode != viewerModeCrop || v.crop.isWhole() {
		return
	}
	wantOverwrite := v.crop.overwrite && v.crop.canOverwrite
	v.requestImageEdit(wantOverwrite, changed, func(mode ImageOverwriteMode) {
		v.execCrop(mode, open, cache)
	})
}

// rasterizeNativeBase decodes the full-resolution source image (applying rot
// degrees clockwise) for lossless annotation export.
func (v *ImageViewer) rasterizeNativeBase(dark bool, rot int, requireOriginal bool) *image.RGBA {
	if load := v.lightboxOpts.LoadRawImage; load != nil && v.src != "" {
		if raw := load(v.src); raw != nil {
			if requireOriginal && v.width > 0 && v.height > 0 && raw.Bounds().Size() != image.Pt(v.width, v.height) {
				return nil
			}
			return rotateImageCW(raw, rot)
		}
	}
	if requireOriginal {
		return nil
	}
	var iw, ih float32
	if v.bitmap != nil {
		if v.width > 0 && v.height > 0 {
			iw, ih = float32(v.width), float32(v.height)
		} else {
			bw, bh := v.bitmap.Size()
			iw, ih = float32(bw), float32(bh)
		}
	} else if v.svg != nil {
		if vw, vh, ok := validSVGDimensions(v.svg.Size()); ok {
			iw, ih = vw, vh
		}
	}
	w, h := max(1, int(math.Round(float64(iw)))), max(1, int(math.Round(float64(ih))))
	const maxDim = 4096
	if w > maxDim || h > maxDim {
		sc := float64(maxDim) / float64(max(w, h))
		w = max(1, int(math.Round(float64(w)*sc)))
		h = max(1, int(math.Round(float64(h)*sc)))
	}
	var bmp *ui.Bitmap
	if dark && v.bitmapDark != nil {
		bmp = v.bitmapDark
	} else {
		bmp = v.bitmap
	}
	svg := v.svgFor(dark)
	if bmp == nil && svg == nil {
		return nil
	}
	rendered := ui.Render(func() {
		ui.Box().Style(s.Width(float32(w)), s.Height(float32(h)), s.Background(s.Transparent)).Draw(func(p *ui.Painter, r ui.Rect) {
			if bmp != nil {
				p.Image(bmp, r, ui.Contain)
			} else if svg != nil {
				p.Image(svg, r, ui.Contain)
			}
		})
	}, w, h, 1)
	return rotateImageCW(rendered, rot)
}

// enterAnnotate switches instantly into annotation mode using the already-loaded
// display image (zero disk I/O or full-res decode when unrotated).
func (v *ImageViewer) enterAnnotate(dark bool) bool {
	if v.mode == viewerModeAnnotate {
		return true
	}
	iw, ih := v.intrinsicSize()
	if iw <= 0 || ih <= 0 {
		return false
	}
	v.checking = nil
	ann := imageAnnotator{
		active:        true,
		tool:          annotateToolPen,
		colorIdx:      0, // Red by default
		sizeIdx:       1,
		canvasW:       iw,
		canvasH:       ih,
		savedRotation: v.rotation,
	}
	if v.rotation != 0 {
		if v.rotation == 90 || v.rotation == 270 {
			ann.canvasW, ann.canvasH = ih, iw
		}
		if base := v.rasterizeDisplayRotated(dark, v.rotation); base != nil {
			ann.baseBitmap = ui.NewBitmap(base)
		}
	}
	v.pending = nil
	v.ann = ann
	v.mode = viewerModeAnnotate
	v.transformOpen = false
	v.captionOpen = false
	v.rotation = 0
	v.shownRotation = 0
	v.zoom, v.actual, v.pan = 0, false, ui.Point{}
	v.shownScale, v.shownPan = 0, ui.Point{}
	return true
}

func (v *ImageViewer) rasterizeDisplayRotated(dark bool, rot int) *image.RGBA {
	var bmp *ui.Bitmap
	if dark && v.bitmapDark != nil {
		bmp = v.bitmapDark
	} else {
		bmp = v.bitmap
	}
	svg := v.svgFor(dark)
	if bmp == nil && svg == nil {
		return nil
	}
	var w, h int
	if bmp != nil {
		w, h = bmp.Size()
	} else if vw, vh, ok := validSVGDimensions(svg.Size()); ok {
		w, h = max(1, int(math.Round(float64(vw)))), max(1, int(math.Round(float64(vh))))
	}
	if w <= 0 || h <= 0 {
		return nil
	}
	rendered := ui.Render(func() {
		ui.Box().Style(s.Width(float32(w)), s.Height(float32(h)), s.Background(s.Transparent)).Draw(func(p *ui.Painter, r ui.Rect) {
			if bmp != nil {
				p.Image(bmp, r, ui.Contain)
			} else if svg != nil {
				p.Image(svg, r, ui.Contain)
			}
		})
	}, w, h, 1)
	return rotateImageCW(rendered, rot)
}

func (v *ImageViewer) exitAnnotate() {
	v.checking = nil
	if v.mode != viewerModeAnnotate {
		return
	}
	prevRot := v.ann.savedRotation
	v.ann = imageAnnotator{sizeIdx: 1}
	v.mode = viewerModeView
	v.rotation = prevRot
	v.shownRotation = float32(prevRot)
	v.zoom, v.actual, v.pan = 0, false, ui.Point{}
	v.shownScale, v.shownPan = 0, ui.Point{}
}

func (v *ImageViewer) execSaveAnnotated(dark bool, mode ImageOverwriteMode) bool {
	if v.mode != viewerModeAnnotate || v.lightboxOpts.EditImage == nil {
		return false
	}
	if v.ann.textEditing {
		v.ann.commitText()
	}
	base := v.rasterizeNativeBase(dark, v.ann.savedRotation, mode != ImageOverwriteCopy && v.isStillBitmap())
	if base == nil {
		if failed := v.lightboxOpts.ImageDecodeFailed; failed != nil {
			failed()
		}
		return false
	}
	out := v.ann.renderCompositeWithBase(base)
	if out == nil {
		return false
	}
	result, err := v.lightboxOpts.EditImage(ImageEdit{ImageTarget: v.target(), Mode: mode, Annotated: out})
	nextSrc := result.Src
	if err != nil {
		return false
	}
	if mode != ImageOverwriteCopy {
		if nextSrc != "" {
			v.updateCurrentSrc(nextSrc)
		}
		v.bitmap = ui.NewBitmap(out)
		v.bitmapDark = nil
		v.frames, v.delays, v.loopCount = nil, nil, 0
		v.svg, v.svgDark = nil, nil
		v.width, v.height = out.Bounds().Dx(), out.Bounds().Dy()
		v.ann = imageAnnotator{sizeIdx: 1}
		v.mode = viewerModeView
		v.rotation = 0
		v.shownRotation = 0
		v.zoom, v.actual, v.pan = 0, false, ui.Point{}
		v.shownScale, v.shownPan = 0, ui.Point{}
		v.refreshRefInfo()
	} else {
		v.exitAnnotate()
	}
	return true
}

func (v *ImageViewer) requestSaveAnnotated(dark, overwrite bool, changed func()) {
	if v.checking != nil {
		return
	}
	if !overwrite {
		if v.execSaveAnnotated(dark, ImageOverwriteCopy) {
			changed()
		}
		return
	}
	v.requestImageEdit(true, changed, func(mode ImageOverwriteMode) {
		v.execSaveAnnotated(dark, mode)
	})
}

func (v *ImageViewer) switchImage(delta int, updates *ui.Signal[uint64], cache map[string]ImageResource) {
	if v.mode != viewerModeView || v.pendingConfirm != nil || v.captionOpen || len(v.gallery) <= 1 {
		return
	}
	base := v.galleryIndex
	if v.pending != nil {
		base = v.pending.index
	}
	next := (base + delta + len(v.gallery)) % len(v.gallery)
	if next == v.galleryIndex {
		if v.pending != nil {
			v.pending = nil
			if updates != nil {
				updates.Set(updates.Peek() + 1)
			}
		}
		return
	}
	v.loadGalleryImage(galleryRequest{next, delta, updates}, cache)
}

func (v *ImageViewer) loadGalleryImage(req galleryRequest, cache map[string]ImageResource) {
	v.pending = nil
	n := len(v.gallery)
	for ; req.index != v.galleryIndex; req.index = (req.index + req.step + n) % n {
		item := v.gallery[req.index]
		var res ImageResource
		if cache != nil {
			res = cache[item.Src]
		}
		if !res.HasVisual() && item.Local && v.lightboxOpts.LoadImage != nil {
			res = v.lightboxOpts.LoadImage(item.Src)
			if res.Loading {
				v.pending = &req
				if req.updates != nil {
					req.updates.Set(req.updates.Peek() + 1)
				}
				return
			}
		}
		if !res.HasVisual() {
			continue
		}
		v.galleryIndex = req.index
		v.showImage(item.Name, item.Src, res)
		v.zoom, v.actual, v.pan = 0, false, ui.Point{}
		v.rotation, v.shownRotation = 0, 0
		v.shownScale, v.shownPan, v.origin = 0, ui.Point{}, ui.Rect{}
		if req.updates != nil {
			req.updates.Set(req.updates.Peek() + 1)
		}
		return
	}
	if req.updates != nil {
		req.updates.Set(req.updates.Peek() + 1)
	}
}

func (e *Editor) imagePreview() {
	e.imageViewer.View(e.page, e.images)
}

func viewerZoomStepIn(cur float32) float32 {
	if cur < 0.5 {
		return min(viewerMaxScale, cur*1.25)
	}
	return min(viewerMaxScale, cur+0.25)
}

func viewerZoomStepOut(cur, minScale float32) float32 {
	if cur <= 0.5 {
		return max(minScale, cur/1.25)
	}
	return max(minScale, cur-0.25)
}

func (e *Editor) openImageLightbox(blockID, name string, res ImageResource, origin ui.Rect, src string, o Options) {
	e.openImageLightboxAt(blockID, -1, name, res, origin, src, o)
}

func (e *Editor) openInlineImageLightbox(inlineAt int, name string, res ImageResource, origin ui.Rect, src string, o Options) {
	e.openImageLightboxAt("", inlineAt, name, res, origin, src, o)
}

func (e *Editor) openImageLightboxAt(blockID string, inlineAt int, name string, res ImageResource, origin ui.Rect, src string, o Options) {
	var gallery []ImageGalleryItem
	galleryIdx := 0
	matched := false

	// Include document picture cover at index 0 when present.
	if cover := e.Doc.Cover; cover != "" && !strings.HasPrefix(cover, "gradient:") && e.header.coverRes.HasVisual() {
		coverLocal := e.header.coverRes.Local && !isRemoteHTTPImageURL(cover)
		if blockID == coverGalleryID {
			galleryIdx = len(gallery)
			matched = true
		}
		gallery = append(gallery, ImageGalleryItem{
			BlockID:  coverGalleryID,
			InlineAt: -1,
			Name:     imageName(cover),
			Src:      cover,
			Local:    coverLocal,
			IsCover:  true,
			Still:    e.header.coverRes.Bitmap != nil && len(e.header.coverRes.Frames) == 0 && e.header.coverRes.SVG == nil,
		})
	}

	for i := range e.rows {
		r := e.indexedRow(i)
		if r.picture != nil && r.leaf.Block != nil && isPictureBlock(r.leaf.Block) {
			resource := r.picture.resource
			local := resource.Local && !isRemoteHTTPImageURL(r.leaf.Block.URL)
			canLoad := local && o.LoadImage != nil && (resource.Deferred || resource.Loading)
			if !resource.HasVisual() && !canLoad {
				continue
			}
			if blockID != "" && blockID != coverGalleryID && r.leaf.Block.ID == blockID {
				galleryIdx = len(gallery)
				matched = true
			}
			gallery = append(gallery, ImageGalleryItem{
				BlockID:  r.leaf.Block.ID,
				InlineAt: -1,
				Name:     r.picture.name,
				Src:      r.leaf.Block.URL,
				Caption:  r.leaf.Block.Text(),
				Local:    local,
				Still:    (resource.Bitmap != nil || canLoad) && len(resource.Frames) == 0 && resource.SVG == nil,
			})
		}
	}
	if !matched {
		if inlineAt >= 0 {
			galleryIdx = len(gallery)
			gallery = append(gallery, ImageGalleryItem{
				InlineAt: inlineAt,
				Name:     name,
				Src:      src,
				Local:    res.Local && !isRemoteHTTPImageURL(src),
				Still:    res.Bitmap != nil && len(res.Frames) == 0 && res.SVG == nil,
			})
		} else {
			for i, item := range gallery {
				if item.Src == src && item.Name == name {
					galleryIdx = i
					break
				}
			}
		}
	}
	e.imageViewer.openGallery(name, src, res, origin, gallery, galleryIdx, o, e.ReadOnly, func() {
		e.invalidate()
		if o.OnImageViewerClose != nil {
			o.OnImageViewerClose()
		}
	})
	if !e.ReadOnly {
		e.imageViewer.setCaption = e.SetImageCaption
	}
	e.imageViewer.resolveBlockURL = func(id string) string {
		if id == coverGalleryID {
			return e.Doc.Cover
		}
		if leaf, ok := e.Engine.LeafByID(id); ok && leaf.Block != nil {
			return leaf.Block.URL
		}
		return ""
	}
}

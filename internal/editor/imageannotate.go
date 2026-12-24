package editor

import (
	"image"
	"image/draw"
	"math"
	"slices"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// annotateTool identifies an interactive drawing tool inside the image viewer.
type annotateTool uint8

const (
	annotateToolPen annotateTool = iota
	annotateToolArrow
	annotateToolRect
	annotateToolEllipse
	annotateToolLine
	annotateToolText
)

var annotateSwatches = []struct {
	name  string
	color style.Color
}{
	{"红色", style.RGB(239, 68, 68)},
	{"橙色", style.RGB(245, 158, 11)},
	{"绿色", style.RGB(34, 197, 94)},
	{"蓝色", style.RGB(59, 130, 246)},
	{"白色", style.RGB(255, 255, 255)},
	{"黑色", style.RGB(24, 24, 27)},
}

// annotateStrokeDIPs are the three stroke width presets in screen DIPs at fit scale.
var annotateStrokeDIPs = [3]float32{2.5, 4.5, 8.0}

// annotateTextDIPs are the matching text font sizes in screen DIPs at fit scale.
var annotateTextDIPs = [3]float32{16, 22, 30}

type annotationItem struct {
	tool     annotateTool
	color    style.Color
	width    float32
	points   [][2]float32
	x0, y0   float32
	x1, y1   float32
	text     string
	fontSize float32
}

type imageAnnotator struct {
	active        bool
	tool          annotateTool
	colorIdx      int
	sizeIdx       int
	canvasW       float32
	canvasH       float32
	baseImg       *image.RGBA
	baseBitmap    *ui.Bitmap
	savedRotation int
	items         []annotationItem
	undoStack     [][]annotationItem
	redoStack     [][]annotationItem
	drawing       bool
	draft         annotationItem
	textEditing   bool
	textPos       ui.Point
	textDraft     string
	textFontSize  float32
	textColor     style.Color
}

func (a *imageAnnotator) currentColor() style.Color {
	if a.colorIdx < 0 || a.colorIdx >= len(annotateSwatches) {
		return annotateSwatches[0].color
	}
	return annotateSwatches[a.colorIdx].color
}

func (a *imageAnnotator) strokeWidthPx(fitScale float32) float32 {
	idx := a.sizeIdx
	if idx < 0 || idx >= len(annotateStrokeDIPs) {
		idx = 1
	}
	return max(1.5, annotateStrokeDIPs[idx]/max(0.15, fitScale))
}

func (a *imageAnnotator) textSizePx(fitScale float32) float32 {
	idx := a.sizeIdx
	if idx < 0 || idx >= len(annotateTextDIPs) {
		idx = 1
	}
	return max(10, annotateTextDIPs[idx]/max(0.15, fitScale))
}

func (a *imageAnnotator) pushUndo() {
	// Committed strokes are immutable. History can share their prefixes until
	// an undo branches into a new edit. Release the abandoned tail then.
	if len(a.redoStack) != 0 {
		clear(a.items[len(a.items):cap(a.items)])
		a.redoStack = nil
	}
	a.undoStack = append(a.undoStack, a.items)
	if len(a.undoStack) > 64 {
		a.undoStack = slices.Delete(a.undoStack, 0, len(a.undoStack)-64)
	}
}

func (a *imageAnnotator) undo() bool {
	if len(a.undoStack) == 0 {
		return false
	}
	a.redoStack = append(a.redoStack, a.items)
	last := a.undoStack[len(a.undoStack)-1]
	a.undoStack[len(a.undoStack)-1] = nil
	a.undoStack = a.undoStack[:len(a.undoStack)-1]
	a.items = last
	a.drawing = false
	return true
}

func (a *imageAnnotator) redo() bool {
	if len(a.redoStack) == 0 {
		return false
	}
	a.undoStack = append(a.undoStack, a.items)
	last := a.redoStack[len(a.redoStack)-1]
	a.redoStack[len(a.redoStack)-1] = nil
	a.redoStack = a.redoStack[:len(a.redoStack)-1]
	a.items = last
	a.drawing = false
	return true
}

func (a *imageAnnotator) clear() bool {
	if len(a.items) == 0 && !a.textEditing {
		return false
	}
	if a.textEditing {
		a.cancelText()
	}
	if len(a.items) > 0 {
		a.pushUndo()
		a.items = nil
	}
	a.drawing = false
	return true
}

func (a *imageAnnotator) commitText() bool {
	if !a.textEditing {
		return false
	}
	text := strings.TrimSpace(a.textDraft)
	pos := a.textPos
	col := a.textColor
	if col.A == 0 {
		col = a.currentColor()
	}
	fs := a.textFontSize
	if fs <= 0 {
		fs = 22
	}
	a.textEditing = false
	a.textDraft = ""
	if text == "" {
		return false
	}
	a.pushUndo()
	a.items = append(a.items, annotationItem{
		tool:     annotateToolText,
		color:    col,
		x0:       pos.X,
		y0:       pos.Y,
		text:     text,
		fontSize: fs,
	})
	return true
}

func (a *imageAnnotator) cancelText() {
	a.textEditing = false
	a.textDraft = ""
}

func (a *imageAnnotator) beginStroke(pt ui.Point, fitScale float32) {
	a.drawing = true
	sw := a.strokeWidthPx(fitScale)
	col := a.currentColor()
	a.draft = annotationItem{
		tool:  a.tool,
		color: col,
		width: sw,
		x0:    pt.X,
		y0:    pt.Y,
		x1:    pt.X,
		y1:    pt.Y,
	}
	if a.tool == annotateToolPen {
		a.draft.points = [][2]float32{{pt.X, pt.Y}}
	}
}

func (a *imageAnnotator) updateStroke(pt ui.Point, constrain bool) {
	if !a.drawing {
		return
	}
	if a.draft.tool == annotateToolPen {
		if n := len(a.draft.points); n > 0 {
			last := a.draft.points[n-1]
			dx, dy := pt.X-last[0], pt.Y-last[1]
			if dx*dx+dy*dy < 1.5 {
				return
			}
		}
		a.draft.points = append(a.draft.points, [2]float32{pt.X, pt.Y})
		a.draft.x1, a.draft.y1 = pt.X, pt.Y
		return
	}
	x1, y1 := pt.X, pt.Y
	if constrain {
		dx, dy := x1-a.draft.x0, y1-a.draft.y0
		switch a.draft.tool {
		case annotateToolRect, annotateToolEllipse:
			side := max(abs32(dx), abs32(dy))
			if dx < 0 {
				x1 = a.draft.x0 - side
			} else {
				x1 = a.draft.x0 + side
			}
			if dy < 0 {
				y1 = a.draft.y0 - side
			} else {
				y1 = a.draft.y0 + side
			}
		case annotateToolLine, annotateToolArrow:
			ang := math.Atan2(float64(dy), float64(dx))
			snapped := math.Round(ang/(math.Pi/4)) * (math.Pi / 4)
			dist := math.Hypot(float64(dx), float64(dy))
			x1 = a.draft.x0 + float32(dist*math.Cos(snapped))
			y1 = a.draft.y0 + float32(dist*math.Sin(snapped))
		}
	}
	a.draft.x1, a.draft.y1 = x1, y1
}

func (a *imageAnnotator) finishStroke() bool {
	if !a.drawing {
		return false
	}
	a.drawing = false
	it := a.draft
	a.draft = annotationItem{}
	switch it.tool {
	case annotateToolPen:
		if len(it.points) == 0 {
			return false
		}
	default:
		dx, dy := it.x1-it.x0, it.y1-it.y0
		if dx*dx+dy*dy < 4 {
			return false
		}
	}
	a.pushUndo()
	a.items = append(a.items, it)
	return true
}

func isOpaqueRGBA(img *image.RGBA) bool {
	if img == nil {
		return true
	}
	pix := img.Pix
	for i := 3; i < len(pix); i += 4 {
		if pix[i] != 255 {
			return false
		}
	}
	return true
}

func scaleAnnotationItems(items []annotationItem, sx, sy float32) []annotationItem {
	if len(items) == 0 || (abs32(sx-1) < 0.0005 && abs32(sy-1) < 0.0005) {
		return slices.Clone(items)
	}
	sAvg := (sx + sy) / 2
	out := make([]annotationItem, len(items))
	for i, it := range items {
		cp := it
		cp.x0 *= sx
		cp.y0 *= sy
		cp.x1 *= sx
		cp.y1 *= sy
		cp.width *= sAvg
		cp.fontSize *= sAvg
		if len(it.points) > 0 {
			pts := make([][2]float32, len(it.points))
			for j, pt := range it.points {
				pts[j] = [2]float32{pt[0] * sx, pt[1] * sy}
			}
			cp.points = pts
		}
		out[i] = cp
	}
	return out
}

// renderCompositeWithBase composites all annotations onto base at full native
// resolution, preserving original base pixels (and alpha transparency for
// transparent PNGs).
func (a *imageAnnotator) renderCompositeWithBase(base *image.RGBA) *image.RGBA {
	if base == nil {
		return nil
	}
	b := base.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), base, b.Min, draw.Src)
	if len(a.items) == 0 {
		return out
	}

	sx, sy := float32(1), float32(1)
	if a.canvasW > 0 && a.canvasH > 0 {
		sx = float32(w) / a.canvasW
		sy = float32(h) / a.canvasH
	}
	items := scaleAnnotationItems(a.items, sx, sy)

	// Fast 1-pass composite for opaque images: draw base image + annotations
	// together inside ui.Render so the root canvas background never covers base.
	if isOpaqueRGBA(out) {
		baseBmp := ui.NewBitmap(out)
		return ui.Render(func() {
			ui.Box().Style(style.Width(float32(w)), style.Height(float32(h))).Draw(func(p *ui.Painter, r ui.Rect) {
				p.Image(baseBmp, r, ui.Contain)
				paintAnnotations(p, items, ui.Point{X: r.X, Y: r.Y}, 1)
			})
		}, w, h, 1)
	}

	// Exact alpha-preserving composite for transparent images: render annotations
	// once on black and once on white, recover exact RGBA alpha per pixel, and
	// alpha-blend over the original transparent base image.
	onBlack := ui.Render(func() {
		ui.Box().Style(style.Width(float32(w)), style.Height(float32(h)), style.Background(style.RGB(0, 0, 0))).Draw(func(p *ui.Painter, r ui.Rect) {
			paintAnnotations(p, items, ui.Point{X: r.X, Y: r.Y}, 1)
		})
	}, w, h, 1)
	onWhite := ui.Render(func() {
		ui.Box().Style(style.Width(float32(w)), style.Height(float32(h)), style.Background(style.RGB(255, 255, 255))).Draw(func(p *ui.Painter, r ui.Rect) {
			paintAnnotations(p, items, ui.Point{X: r.X, Y: r.Y}, 1)
		})
	}, w, h, 1)

	annLayer := image.NewRGBA(image.Rect(0, 0, w, h))
	bp, wp, ap := onBlack.Pix, onWhite.Pix, annLayer.Pix
	for i := 0; i < len(ap); i += 4 {
		ar := 255 - (int(wp[i]) - int(bp[i]))
		ag := 255 - (int(wp[i+1]) - int(bp[i+1]))
		ab := 255 - (int(wp[i+2]) - int(bp[i+2]))
		alpha := max(ar, max(ag, ab))
		if alpha <= 0 {
			continue
		}
		if alpha > 255 {
			alpha = 255
		}
		// bp holds premultiplied color (srcRGB * alpha), which matches image.RGBA.
		ap[i] = min(bp[i], uint8(alpha))
		ap[i+1] = min(bp[i+1], uint8(alpha))
		ap[i+2] = min(bp[i+2], uint8(alpha))
		ap[i+3] = uint8(alpha)
	}
	draw.Draw(out, out.Bounds(), annLayer, image.Point{}, draw.Over)
	return out
}

func (a *imageAnnotator) renderComposite() *image.RGBA {
	return a.renderCompositeWithBase(a.baseImg)
}

func paintAnnotations(p *ui.Painter, items []annotationItem, origin ui.Point, scale float32) {
	for _, it := range items {
		paintAnnotationItem(p, it, origin, scale)
	}
}

func paintAnnotationItem(p *ui.Painter, it annotationItem, origin ui.Point, scale float32) {
	sx := func(x float32) float32 { return origin.X + x*scale }
	sy := func(y float32) float32 { return origin.Y + y*scale }
	sw := max(1, it.width*scale)

	switch it.tool {
	case annotateToolPen:
		n := len(it.points)
		if n == 0 {
			return
		}
		if n == 1 {
			var dot ui.Path
			dot.Circle(sx(it.points[0][0]), sy(it.points[0][1]), sw/2)
			p.FillPath(&dot, it.color)
			return
		}
		var path ui.Path
		path.Cap(ui.RoundCap).Join(ui.RoundJoin)
		path.MoveTo(sx(it.points[0][0]), sy(it.points[0][1]))
		if n == 2 {
			path.LineTo(sx(it.points[1][0]), sy(it.points[1][1]))
		} else {
			for i := 1; i < n-1; i++ {
				cx, cy := sx(it.points[i][0]), sy(it.points[i][1])
				nx, ny := sx(it.points[i+1][0]), sy(it.points[i+1][1])
				path.QuadTo(cx, cy, (cx+nx)/2, (cy+ny)/2)
			}
			last := it.points[n-1]
			path.LineTo(sx(last[0]), sy(last[1]))
		}
		p.StrokePath(&path, sw, it.color)

	case annotateToolLine:
		var path ui.Path
		path.Cap(ui.RoundCap)
		path.MoveTo(sx(it.x0), sy(it.y0))
		path.LineTo(sx(it.x1), sy(it.y1))
		p.StrokePath(&path, sw, it.color)

	case annotateToolArrow:
		x0, y0 := sx(it.x0), sy(it.y0)
		x1, y1 := sx(it.x1), sy(it.y1)
		dx, dy := float64(x1-x0), float64(y1-y0)
		length := math.Hypot(dx, dy)
		if length < 1 {
			return
		}
		ux, uy := dx/length, dy/length
		headLen := math.Max(float64(sw)*3.4, math.Min(length*0.42, float64(sw)*4.8))
		headHalfW := headLen * 0.44
		shaftEndX := x1 - float32(ux*headLen*0.65)
		shaftEndY := y1 - float32(uy*headLen*0.65)
		var shaft ui.Path
		shaft.Cap(ui.RoundCap)
		shaft.MoveTo(x0, y0)
		shaft.LineTo(shaftEndX, shaftEndY)
		p.StrokePath(&shaft, sw, it.color)

		bx := float64(x1) - ux*headLen
		by := float64(y1) - uy*headLen
		px, py := -uy*headHalfW, ux*headHalfW
		notchX := float64(x1) - ux*headLen*0.76
		notchY := float64(y1) - uy*headLen*0.76
		var head ui.Path
		head.MoveTo(x1, y1)
		head.LineTo(float32(bx+px), float32(by+py))
		head.LineTo(float32(notchX), float32(notchY))
		head.LineTo(float32(bx-px), float32(by-py))
		head.Close()
		p.FillPath(&head, it.color)

	case annotateToolRect:
		x := min(sx(it.x0), sx(it.x1))
		y := min(sy(it.y0), sy(it.y1))
		w := abs32(sx(it.x1) - sx(it.x0))
		h := abs32(sy(it.y1) - sy(it.y0))
		if w < 1 && h < 1 {
			return
		}
		rad := min(4*scale, min(w, h)/4)
		p.Border(ui.Rect{X: x, Y: y, W: w, H: h}, it.color, sw, rad)

	case annotateToolEllipse:
		x0, y0 := sx(it.x0), sy(it.y0)
		x1, y1 := sx(it.x1), sy(it.y1)
		cx, cy := (x0+x1)/2, (y0+y1)/2
		rx, ry := abs32(x1-x0)/2, abs32(y1-y0)/2
		if rx < 0.5 || ry < 0.5 {
			return
		}
		const k = 0.55228475
		kx, ky := rx*k, ry*k
		var path ui.Path
		path.MoveTo(cx+rx, cy)
		path.CubeTo(cx+rx, cy+ky, cx+kx, cy+ry, cx, cy+ry)
		path.CubeTo(cx-kx, cy+ry, cx-rx, cy+ky, cx-rx, cy)
		path.CubeTo(cx-rx, cy-ky, cx-kx, cy-ry, cx, cy-ry)
		path.CubeTo(cx+kx, cy-ry, cx+rx, cy-ky, cx+rx, cy)
		path.Close()
		p.StrokePath(&path, sw, it.color)

	case annotateToolText:
		if strings.TrimSpace(it.text) == "" {
			return
		}
		fs := max(8, it.fontSize*scale)
		x, y := sx(it.x0), sy(it.y0)
		layout := textlayout.ShapeText(it.text, style.Of(style.Font("system-ui"), style.FontSize(fs), style.FontWeight(600)), 0)
		// Subtle contrasting shadow keeps text readable on both light and dark photos.
		shadow := style.RGBA(0, 0, 0, 0.36)
		if it.color.R < 50 && it.color.G < 50 && it.color.B < 50 {
			shadow = style.RGBA(255, 255, 255, 0.42)
		}
		off := max(1, fs*0.045)
		layout.Draw(p, x+off, y+off, shadow)
		layout.Draw(p, x, y, it.color)
	}
}

// rotateImageCW returns a normalized (0,0)-(W,H) RGBA copy of src rotated by
// deg degrees clockwise (normalized to 0, 90, 180, or 270).
func rotateImageCW(src image.Image, deg int) *image.RGBA {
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
	deg = ((deg % 360) + 360) % 360
	if deg == 0 {
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		copy(dst.Pix, rgba.Pix)
		return dst
	}
	outW, outH := w, h
	if deg == 90 || deg == 270 {
		outW, outH = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, outW, outH))
	srcPix, dstPix := rgba.Pix, dst.Pix
	srcStride, dstStride := rgba.Stride, dst.Stride
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch deg {
			case 90:
				dx, dy = h-1-y, x
			case 180:
				dx, dy = w-1-x, h-1-y
			case 270:
				dx, dy = y, w-1-x
			}
			si := y*srcStride + x*4
			di := dy*dstStride + dx*4
			copy(dstPix[di:di+4], srcPix[si:si+4])
		}
	}
	return dst
}

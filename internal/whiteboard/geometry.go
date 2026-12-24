package whiteboard

import (
	"math"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

// Box is an axis-aligned rectangle in scene coordinates.
type Box struct {
	X, Y, W, H float32
}

// Empty reports whether Box has no positive area.
func (b Box) Empty() bool { return b.W <= 0 || b.H <= 0 }

// Center returns the center point of b.
func (b Box) Center() (float32, float32) { return b.X + b.W/2, b.Y + b.H/2 }

// Contains reports whether (px, py) lies inside b.
func (b Box) Contains(px, py float32) bool {
	return px >= b.X && px <= b.X+b.W && py >= b.Y && py <= b.Y+b.H
}

// Intersects reports whether a and b overlap.
func (b Box) Intersects(other Box) bool {
	return b.X <= other.X+other.W && b.X+b.W >= other.X &&
		b.Y <= other.Y+other.H && b.Y+b.H >= other.Y
}

// HandleKind identifies a selection resize or endpoint handle.
type HandleKind uint8

const (
	HandleNone HandleKind = iota
	HandleNW
	HandleN
	HandleNE
	HandleE
	HandleSE
	HandleS
	HandleSW
	HandleW
	HandleStart
	HandleMid
	HandleEnd
)

// SnapGuide describes a dynamic alignment guide line shown while dragging.
type SnapGuide struct {
	Vertical bool
	Pos      float32
	From     float32
	To       float32
}

// EstimateTextBounds returns a conservative bounding box size for text when
// explicit measurements from a UI text shaper are not available.
func EstimateTextBounds(text string, fontSize float32) (w, h float32) {
	if fontSize <= 0 {
		fontSize = 18
	}
	lines := strings.Split(text, "\n")
	if len(lines) == 0 {
		lines = []string{""}
	}
	maxW := float32(28)
	for _, line := range lines {
		var lw float32
		for _, r := range line {
			if r > 0x7f {
				lw += fontSize * 1.02
			} else {
				lw += fontSize * 0.58
			}
		}
		if lw > maxW {
			maxW = lw
		}
	}
	lineH := fontSize * 1.32
	return maxW + 12, float32(len(lines))*lineH + 6
}

// ConnectorLabelPoint is where the label of an arrow or line is centered: the
// middle of its bounds, or of its longest leg when straight legs lead around
// that middle and would leave the label beside the line.
func ConnectorLabelPoint(el *Element) (float32, float32) {
	cx, cy := ElementBounds(el).Center()
	if len(el.Points) < 3 || el.Smooth && !el.Elbowed {
		return cx, cy
	}
	x, y, longest := cx, cy, float32(0)
	for i, b := range el.Points[1:] {
		a := el.Points[i]
		ax, ay, bx, by := el.X+a[0], el.Y+a[1], el.X+b[0], el.Y+b[1]
		if pointSegDist(cx, cy, ax, ay, bx, by) < 4 {
			return cx, cy
		}
		if d := float32(math.Hypot(float64(bx-ax), float64(by-ay))); d > longest {
			x, y, longest = (ax+bx)/2, (ay+by)/2, d
		}
	}
	return x, y
}

// ElementBounds returns the normalized axis-aligned bounding box of el.
func ElementBounds(el *Element) Box {
	if el == nil {
		return Box{}
	}
	switch el.Kind {
	case KindArrow, KindLine, KindFreedraw:
		pts := el.Points
		if len(pts) == 0 {
			x, y, w, h := normalizeRect(el.X, el.Y, el.W, el.H)
			return Box{x, y, max(w, 8), max(h, 8)}
		}
		minX, minY := pts[0][0], pts[0][1]
		maxX, maxY := pts[0][0], pts[0][1]
		for _, p := range pts[1:] {
			minX = min(minX, p[0])
			minY = min(minY, p[1])
			maxX = max(maxX, p[0])
			maxY = max(maxY, p[1])
		}
		return Box{
			X: el.X + minX,
			Y: el.Y + minY,
			W: max(1, maxX-minX),
			H: max(1, maxY-minY),
		}
	case KindText:
		w, h := el.W, el.H
		if w <= 0 || h <= 0 {
			ew, eh := EstimateTextBounds(el.Text, el.FontSize)
			if w <= 0 {
				w = ew
			}
			if h <= 0 {
				h = eh
			}
		}
		return Box{X: el.X, Y: el.Y, W: w, H: h}
	default:
		x, y, w, h := normalizeRect(el.X, el.Y, el.W, el.H)
		return Box{X: x, Y: y, W: w, H: h}
	}
}

// SceneBounds returns the tight bounding box covering all elements in scene.
func SceneBounds(scene *Scene) Box {
	if scene == nil || len(scene.Elements) == 0 {
		return Box{}
	}
	var out Box
	has := false
	for _, el := range scene.Elements {
		if el == nil {
			continue
		}
		b := ElementBounds(el)
		if el.Kind == KindFrame && el.Name != "" {
			b.Y -= 22
			b.H += 22
		}
		if !has {
			out, has = b, true
			continue
		}
		right := max(out.X+out.W, b.X+b.W)
		bottom := max(out.Y+out.H, b.Y+b.H)
		out.X = min(out.X, b.X)
		out.Y = min(out.Y, b.Y)
		out.W = right - out.X
		out.H = bottom - out.Y
	}
	return out
}

func normalizeRect(x, y, w, h float32) (float32, float32, float32, float32) {
	if w < 0 {
		x += w
		w = -w
	}
	if h < 0 {
		y += h
		h = -h
	}
	return x, y, w, h
}

// HitTest returns the topmost element under scene point (x, y) within tol.
// Frames are tested last so shapes placed inside a frame can be picked first.
func HitTest(scene *Scene, x, y, tol float32) *Element {
	if scene == nil {
		return nil
	}
	for i := len(scene.Elements) - 1; i >= 0; i-- {
		el := scene.Elements[i]
		if el == nil || el.Kind == KindFrame {
			continue
		}
		if hitElement(el, x, y, tol) {
			return el
		}
	}
	for i := len(scene.Elements) - 1; i >= 0; i-- {
		el := scene.Elements[i]
		if el != nil && el.Kind == KindFrame && hitElement(el, x, y, tol) {
			return el
		}
	}
	return nil
}

func hitElement(el *Element, px, py, tol float32) bool {
	b := ElementBounds(el)
	expanded := Box{b.X - tol, b.Y - tol, b.W + 2*tol, b.H + 2*tol}
	switch el.Kind {
	case KindFrame:
		// Frame hits on its border or its title tab at top-left.
		titleBox := Box{b.X, b.Y - 24, max(80, min(b.W, float32(utf8.RuneCountInString(el.Name)*9+20))), 24}
		if titleBox.Contains(px, py) {
			return true
		}
		if !expanded.Contains(px, py) {
			return false
		}
		inner := Box{b.X + tol + 3, b.Y + tol + 3, b.W - 2*(tol+3), b.H - 2*(tol+3)}
		return !inner.Contains(px, py)
	case KindText:
		return expanded.Contains(px, py)
	case KindArrow, KindLine, KindFreedraw:
		if !expanded.Contains(px, py) {
			return false
		}
		pts := el.Points
		if len(pts) < 2 {
			return expanded.Contains(px, py)
		}
		if el.Text != "" {
			cx, cy := b.Center()
			tw, th := EstimateTextBounds(el.Text, el.FontSize)
			if (Box{cx - tw/2 - tol, cy - th/2 - tol, tw + 2*tol, th + 2*tol}).Contains(px, py) {
				return true
			}
		}
		hitDist := max(tol, el.StrokeWidth*0.6+5)
		for i := 0; i < len(pts)-1; i++ {
			ax, ay := el.X+pts[i][0], el.Y+pts[i][1]
			bx, by := el.X+pts[i+1][0], el.Y+pts[i+1][1]
			if pointSegDist(px, py, ax, ay, bx, by) <= hitDist {
				return true
			}
		}
		return false
	case KindEllipse:
		if !expanded.Contains(px, py) {
			return false
		}
		rx, ry := max(1, b.W/2), max(1, b.H/2)
		cx, cy := b.Center()
		nx, ny := (px-cx)/rx, (py-cy)/ry
		d := nx*nx + ny*ny
		if el.FillColor != "" && el.FillStyle != FillNone || el.Text != "" {
			return d <= 1.25
		}
		// Hollow ellipse also allows easy click inside near perimeter or whole body.
		return d <= 1.25
	case KindDiamond:
		if !expanded.Contains(px, py) {
			return false
		}
		cx, cy := b.Center()
		dx := abs32(px-cx) / max(1, b.W/2)
		dy := abs32(py-cy) / max(1, b.H/2)
		return dx+dy <= 1.18
	default:
		if isExtendedShapeKind(el.Kind) {
			if !expanded.Contains(px, py) {
				return false
			}
			if el.Kind == KindActor {
				return expanded.Contains(px, py)
			}
			if poly := shapePolygon(el.Kind, b.W, b.H, el.Roundness); len(poly) >= 3 {
				lx, ly := px-b.X, py-b.Y
				if pointInPolygon(lx, ly, poly) {
					return true
				}
				hitDist := max(tol, 6)
				for i := range poly {
					a := poly[i]
					nxt := poly[(i+1)%len(poly)]
					if pointSegDist(lx, ly, a[0], a[1], nxt[0], nxt[1]) <= hitDist {
						return true
					}
				}
				return false
			}
		}
		return expanded.Contains(px, py)
	}
}

func pointInPolygon(x, y float32, poly [][2]float32) bool {
	inside := false
	j := len(poly) - 1
	for i := range poly {
		xi, yi := poly[i][0], poly[i][1]
		xj, yj := poly[j][0], poly[j][1]
		if ((yi > y) != (yj > y)) && (x < (xj-xi)*(y-yi)/(yj-yi+1e-6)+xi) {
			inside = !inside
		}
		j = i
	}
	return inside
}

// ElementsInRect returns IDs of all elements overlapping selBox.
func ElementsInRect(scene *Scene, selBox Box) []string {
	if scene == nil {
		return nil
	}
	var ids []string
	for _, el := range scene.Elements {
		if el == nil || el.Kind == KindFrame {
			continue
		}
		if ElementBounds(el).Intersects(selBox) {
			ids = append(ids, el.ID)
		}
	}
	return ids
}

// SelectionBounds returns the tight bounding box enclosing all non-nil elements in elems.
func SelectionBounds(elems []*Element) Box {
	var out Box
	has := false
	for _, el := range elems {
		if el == nil {
			continue
		}
		eb := ElementBounds(el)
		if !has {
			out, has = eb, true
			continue
		}
		right := max(out.X+out.W, eb.X+eb.W)
		bottom := max(out.Y+out.H, eb.Y+eb.H)
		out.X = min(out.X, eb.X)
		out.Y = min(out.Y, eb.Y)
		out.W = right - out.X
		out.H = bottom - out.Y
	}
	return out
}

// BoxHandlePoints returns the 8 interactive resize control points for box b.
func BoxHandlePoints(b Box) map[HandleKind][2]float32 {
	return map[HandleKind][2]float32{
		HandleNW: {b.X, b.Y},
		HandleN:  {b.X + b.W/2, b.Y},
		HandleNE: {b.X + b.W, b.Y},
		HandleE:  {b.X + b.W, b.Y + b.H/2},
		HandleSE: {b.X + b.W, b.Y + b.H},
		HandleS:  {b.X + b.W/2, b.Y + b.H},
		HandleSW: {b.X, b.Y + b.H},
		HandleW:  {b.X, b.Y + b.H/2},
	}
}

var boxHandleHitOrder = []HandleKind{
	HandleNW, HandleNE, HandleSE, HandleSW,
	HandleN, HandleE, HandleS, HandleW,
}

// HitBoxHandle returns which resize handle of box b lies under scene point (x, y).
func HitBoxHandle(b Box, x, y, zoom float32) HandleKind {
	if zoom <= 0 {
		zoom = 1
	}
	r := 8 / zoom
	pts := BoxHandlePoints(b)
	for _, k := range boxHandleHitOrder {
		pt := pts[k]
		if abs32(x-pt[0]) <= r && abs32(y-pt[1]) <= r {
			return k
		}
	}
	return HandleNone
}

// HandlePoints returns the interactive control points for a single selected element.
func HandlePoints(el *Element) map[HandleKind][2]float32 {
	if el == nil {
		return nil
	}
	if (el.Kind == KindArrow || el.Kind == KindLine) && len(el.Points) >= 2 {
		last := el.Points[len(el.Points)-1]
		pts := map[HandleKind][2]float32{
			HandleStart: {el.X + el.Points[0][0], el.Y + el.Points[0][1]},
			HandleEnd:   {el.X + last[0], el.Y + last[1]},
		}
		if !el.Elbowed && (len(el.Points) == 2 || len(el.Points) == 3) {
			mx := el.X + (el.Points[0][0]+last[0])*0.5
			my := el.Y + (el.Points[0][1]+last[1])*0.5
			if len(el.Points) == 3 {
				mx = el.X + el.Points[1][0]
				my = el.Y + el.Points[1][1]
			}
			pts[HandleMid] = [2]float32{mx, my}
		}
		return pts
	}
	return BoxHandlePoints(ElementBounds(el))
}

// HitHandle returns which handle of el is under scene point (x, y).
func HitHandle(el *Element, x, y, zoom float32) HandleKind {
	if el == nil {
		return HandleNone
	}
	if zoom <= 0 {
		zoom = 1
	}
	r := 8 / zoom
	for k, pt := range HandlePoints(el) {
		if abs32(x-pt[0]) <= r && abs32(y-pt[1]) <= r {
			return k
		}
	}
	return HandleNone
}

// MoveElements translates the listed elements (and elements contained in any
// moved Frame) by (dx, dy) and refreshes bound arrows. Explicitly moving a
// bound arrow without its target shape unbinds that end (matching Excalidraw).
func MoveElements(scene *Scene, ids []string, dx, dy float32) {
	if scene == nil || len(ids) == 0 || (dx == 0 && dy == 0) {
		return
	}
	explicit := make(map[string]bool, len(ids))
	moving := make(map[string]bool, len(ids))
	for _, id := range ids {
		explicit[id] = true
		moving[id] = true
	}
	// If a frame is moved, also move elements whose center sits inside it.
	for _, el := range scene.Elements {
		if el == nil || el.Kind != KindFrame || !moving[el.ID] {
			continue
		}
		fb := ElementBounds(el)
		for _, child := range scene.Elements {
			if child == nil || child.ID == el.ID || moving[child.ID] {
				continue
			}
			cx, cy := ElementBounds(child).Center()
			if child.FrameID == el.ID || fb.Contains(cx, cy) {
				moving[child.ID] = true
			}
		}
	}
	for _, el := range scene.Elements {
		if el == nil || !moving[el.ID] || el.Locked {
			continue
		}
		if (el.Kind == KindArrow || el.Kind == KindLine) && (el.StartBinding != nil || el.EndBinding != nil) {
			startDetached := el.StartBinding != nil && !moving[el.StartBinding.ElementID]
			endDetached := el.EndBinding != nil && !moving[el.EndBinding.ElementID]
			if explicit[el.ID] {
				if startDetached {
					el.StartBinding = nil
				}
				if endDetached {
					el.EndBinding = nil
				}
			} else if startDetached || endDetached {
				// Frame-captured arrow bridging inside and outside the frame:
				// leave its coordinates for UpdateBindings so it stretches cleanly.
				continue
			}
		}
		el.X += dx
		el.Y += dy
		el.Version++
	}
	UpdateBindings(scene)
}

func computeResizedBox(orig Box, handle HandleKind, dx, dy float32, preserveAspect bool, minDim float32) (nx0, ny0, nw, nh float32, anchorRight, anchorBottom bool, x1, y1 float32) {
	x0, y0 := orig.X, orig.Y
	x1, y1 = orig.X+orig.W, orig.Y+orig.H
	switch handle {
	case HandleNW:
		x0 += dx
		y0 += dy
	case HandleN:
		y0 += dy
	case HandleNE:
		x1 += dx
		y0 += dy
	case HandleE:
		x1 += dx
	case HandleSE:
		x1 += dx
		y1 += dy
	case HandleS:
		y1 += dy
	case HandleSW:
		x0 += dx
		y1 += dy
	case HandleW:
		x0 += dx
	}
	flippedX := x0 > x1
	if flippedX {
		x0, x1 = x1, x0
	}
	flippedY := y0 > y1
	if flippedY {
		y0, y1 = y1, y0
	}
	anchorRight = (handle == HandleNW || handle == HandleW || handle == HandleSW) != flippedX
	anchorBottom = (handle == HandleNW || handle == HandleN || handle == HandleNE) != flippedY
	nw = max(minDim, x1-x0)
	nh = max(minDim, y1-y0)
	if preserveAspect && orig.W > 0 && orig.H > 0 {
		ratio := orig.W / orig.H
		switch handle {
		case HandleE, HandleW:
			nh = max(minDim, nw/ratio)
		case HandleN, HandleS:
			nw = max(minDim, nh*ratio)
		default:
			if nw/nh > ratio {
				nh = nw / ratio
			} else {
				nw = nh * ratio
			}
		}
	}
	if (handle == HandleN || handle == HandleS) && preserveAspect {
		nx0 = orig.X + (orig.W-nw)*0.5
	} else if anchorRight {
		nx0 = x1 - nw
	} else {
		nx0 = x0
	}
	if (handle == HandleE || handle == HandleW) && preserveAspect {
		ny0 = orig.Y + (orig.H-nh)*0.5
	} else if anchorBottom {
		ny0 = y1 - nh
	} else {
		ny0 = y0
	}
	return nx0, ny0, nw, nh, anchorRight, anchorBottom, x1, y1
}

// SnapAngle15 constrains (px, py) relative to (anchorX, anchorY) to the
// nearest 15-degree increment, matching Excalidraw's Shift angle-lock behavior.
func SnapAngle15(anchorX, anchorY, px, py float32) (float32, float32) {
	dx, dy := float64(px-anchorX), float64(py-anchorY)
	dist := math.Hypot(dx, dy)
	if dist < 1e-3 {
		return px, py
	}
	const step = math.Pi / 12 // 15 degrees
	ang := math.Round(math.Atan2(dy, dx)/step) * step
	return anchorX + float32(math.Cos(ang)*dist), anchorY + float32(math.Sin(ang)*dist)
}

// ResizeElement resizes el from handle given a scene-space delta relative to
// the starting snapshot orig.
func ResizeElement(el, orig *Element, handle HandleKind, dx, dy float32, preserveAspect bool) {
	if el == nil || orig == nil || el.Locked {
		return
	}
	if handle == HandleStart && len(orig.Points) >= 2 {
		if preserveAspect {
			adjX, adjY := orig.X+orig.Points[1][0], orig.Y+orig.Points[1][1]
			snappedX, snappedY := SnapAngle15(adjX, adjY, orig.X+dx, orig.Y+dy)
			dx, dy = snappedX-orig.X, snappedY-orig.Y
		}
		el.X = orig.X + dx
		el.Y = orig.Y + dy
		el.Points = make([][2]float32, len(orig.Points))
		el.Points[0] = [2]float32{0, 0}
		for i := 1; i < len(orig.Points); i++ {
			el.Points[i] = [2]float32{orig.Points[i][0] - dx, orig.Points[i][1] - dy}
		}
		last := el.Points[len(el.Points)-1]
		el.W, el.H = last[0], last[1]
		el.Version++
		return
	}
	if handle == HandleMid && len(orig.Points) >= 2 && !orig.Elbowed {
		el.X = orig.X
		el.Y = orig.Y
		el.Smooth = true
		p0 := orig.Points[0]
		pLast := orig.Points[len(orig.Points)-1]
		origMidX := (p0[0] + pLast[0]) * 0.5
		origMidY := (p0[1] + pLast[1]) * 0.5
		if len(orig.Points) == 3 {
			origMidX = orig.Points[1][0]
			origMidY = orig.Points[1][1]
		}
		el.Points = [][2]float32{
			p0,
			{origMidX + dx, origMidY + dy},
			pLast,
		}
		el.W = pLast[0]
		el.H = pLast[1]
		el.Version++
		return
	}
	if handle == HandleEnd && len(orig.Points) >= 2 {
		el.X = orig.X
		el.Y = orig.Y
		el.Points = make([][2]float32, len(orig.Points))
		copy(el.Points, orig.Points)
		last := len(el.Points) - 1
		if preserveAspect {
			adjX, adjY := orig.X+orig.Points[last-1][0], orig.Y+orig.Points[last-1][1]
			snappedX, snappedY := SnapAngle15(adjX, adjY, orig.X+orig.Points[last][0]+dx, orig.Y+orig.Points[last][1]+dy)
			dx = snappedX - (orig.X + orig.Points[last][0])
			dy = snappedY - (orig.Y + orig.Points[last][1])
		}
		el.Points[last] = [2]float32{orig.Points[last][0] + dx, orig.Points[last][1] + dy}
		el.W = el.Points[last][0]
		el.H = el.Points[last][1]
		el.Version++
		return
	}

	b := ElementBounds(orig)
	nx0, ny0, nw, nh, anchorRight, anchorBottom, x1, y1 := computeResizedBox(b, handle, dx, dy, preserveAspect, 12)
	if el.Kind == KindText && b.H > 1 {
		origFS := orig.FontSize
		if origFS <= 0 {
			origFS = 18
		}
		el.FontSize = clamp32(origFS*(nh/b.H), 8, 128)
		if handle == HandleNW || handle == HandleNE || handle == HandleSE || handle == HandleSW {
			tw, th := EstimateTextBounds(el.Text, el.FontSize)
			nw, nh = max(12, tw), max(12, th)
			if anchorRight {
				nx0 = x1 - nw
			}
			if anchorBottom {
				ny0 = y1 - nh
			}
		}
	}
	el.X, el.Y, el.W, el.H = nx0, ny0, nw, nh
	if (el.Kind == KindFreedraw || el.Kind == KindLine || el.Kind == KindArrow) && len(orig.Points) >= 2 && b.W > 1 && b.H > 1 {
		sx, sy := nw/b.W, nh/b.H
		el.Points = make([][2]float32, len(orig.Points))
		for i, pt := range orig.Points {
			el.Points[i] = [2]float32{
				(orig.X + pt[0] - b.X) * sx,
				(orig.Y + pt[1] - b.Y) * sy,
			}
		}
	}
	el.Version++
}

// ResizeElements scales every element in origElems proportionally inside the
// resized bounding box derived from origBox, handle, and scene delta (dx, dy),
// then refreshes bound arrows across the scene.
func ResizeElements(scene *Scene, origBox Box, origElems map[string]*Element, handle HandleKind, dx, dy float32, preserveAspect bool) {
	if scene == nil || len(origElems) == 0 || (origBox.W <= 0 && origBox.H <= 0) {
		return
	}
	nx0, ny0, nw, nh, _, _, _, _ := computeResizedBox(origBox, handle, dx, dy, preserveAspect, 20)
	sx := float32(1)
	if origBox.W > 1e-3 {
		sx = nw / origBox.W
	}
	sy := float32(1)
	if origBox.H > 1e-3 {
		sy = nh / origBox.H
	}
	fontScale := min(sx, sy)

	for _, el := range scene.Elements {
		if el == nil || el.Locked {
			continue
		}
		orig, ok := origElems[el.ID]
		if !ok || orig == nil {
			continue
		}
		switch el.Kind {
		case KindArrow, KindLine, KindFreedraw:
			el.X = nx0 + (orig.X-origBox.X)*sx
			el.Y = ny0 + (orig.Y-origBox.Y)*sy
			if len(orig.Points) > 0 {
				el.Points = make([][2]float32, len(orig.Points))
				for i, pt := range orig.Points {
					el.Points[i] = [2]float32{pt[0] * sx, pt[1] * sy}
				}
				last := el.Points[len(el.Points)-1]
				el.W, el.H = last[0], last[1]
			} else {
				el.W, el.H = orig.W*sx, orig.H*sy
			}
		default:
			ob := ElementBounds(orig)
			el.X = nx0 + (ob.X-origBox.X)*sx
			el.Y = ny0 + (ob.Y-origBox.Y)*sy
			el.W = max(6, ob.W*sx)
			el.H = max(6, ob.H*sy)
		}
		if (orig.Text != "" || el.Kind == KindText || orig.FontSize > 0) && abs32(fontScale-1) > 1e-3 {
			baseFS := orig.FontSize
			if baseFS <= 0 {
				baseFS = 18
			}
			el.FontSize = clamp32(baseFS*fontScale, 8, 128)
		}
		el.Version++
	}
	UpdateBindings(scene)
}

// BaseBindingGap matches Excalidraw's BASE_BINDING_GAP (excluding target strokeWidth/2).
const BaseBindingGap float32 = 5

// DefaultBindingGap returns the perimeter gap for binding to target (5 + strokeWidth/2).
func DefaultBindingGap(target *Element) float32 {
	sw := float32(2)
	if target != nil && target.StrokeWidth > 0 {
		sw = target.StrokeWidth
	}
	return BaseBindingGap + sw*0.5
}

func bindingGap(b *Binding, target *Element) float32 {
	if b != nil && b.Gap > 0 {
		return b.Gap
	}
	return DefaultBindingGap(target)
}

// MaxBindingDistance matches Excalidraw's maxBindingDistance_simple:
// 15 scene units at normal zoom, gently rising up to 30 when zoomed far out.
func MaxBindingDistance(zoom float32) float32 {
	const base = float32(15)
	z := zoom
	if z <= 0 || z >= 1 {
		z = 1
	}
	return clamp32(base/(z*1.5), base, base*2)
}

// ShapeOutlinePolygon returns a world-space closed polygon approximating el's
// visual boundary for hit-testing, intersection, and binding highlight overlays.
func ShapeOutlinePolygon(el *Element) [][2]float32 {
	if el == nil {
		return nil
	}
	b := ElementBounds(el)
	local := shapePolygon(el.Kind, b.W, b.H, el.Roundness)
	if len(local) < 3 {
		local = [][2]float32{{0, 0}, {b.W, 0}, {b.W, b.H}, {0, b.H}}
	}
	out := make([][2]float32, len(local))
	for i, pt := range local {
		out[i] = [2]float32{b.X + pt[0], b.Y + pt[1]}
	}
	return out
}

// IsPointInsideElement reports whether scene point (x, y) lies on or inside el's actual shape.
func IsPointInsideElement(el *Element, x, y float32) bool {
	if el == nil {
		return false
	}
	_, inside := signedShapeDistance(el, x, y)
	return inside
}

// IsPointStrictlyInsideElement reports whether (x, y) lies clearly inside el's
// interior (past the border stroke), distinguishing intentional inside-binding
// from aiming directly at the perimeter or an edge midpoint dot.
func IsPointStrictlyInsideElement(el *Element, x, y float32) bool {
	if el == nil {
		return false
	}
	b := ElementBounds(el)
	margin := min(max(4, el.StrokeWidth+2), min(b.W, b.H)*0.22)
	dist, inside := signedShapeDistance(el, x, y)
	return inside && dist > margin
}

// signedShapeDistance returns the signed distance from (px, py) to el's outline:
// positive inside the shape, negative outside, 0 on the boundary.
func signedShapeDistance(el *Element, px, py float32) (float32, bool) {
	b := ElementBounds(el)
	cx, cy := b.Center()
	switch el.Kind {
	case KindRectangle, KindText, KindActor:
		hw, hh := max(0.5, b.W/2), max(0.5, b.H/2)
		r := float32(0)
		if el.Kind == KindRectangle && el.Roundness && min(b.W, b.H) >= 8 {
			r = min(min(b.W, b.H)*0.22, 16)
		}
		qx := abs32(px-cx) - (hw - r)
		qy := abs32(py-cy) - (hh - r)
		outD := float32(math.Hypot(float64(max(0, qx)), float64(max(0, qy))))
		inD := min(max(qx, qy), 0)
		sdf := outD + inD - r
		return -sdf, sdf <= 0
	case KindDiamond:
		rx, ry := max(0.5, b.W/2), max(0.5, b.H/2)
		inside := abs32(px-cx)/rx+abs32(py-cy)/ry <= 1
		verts := [4][2]float32{
			{cx, b.Y},
			{b.X + b.W, cy},
			{cx, b.Y + b.H},
			{b.X, cy},
		}
		minD := float32(math.MaxFloat32)
		for i := range 4 {
			a, nxt := verts[i], verts[(i+1)%4]
			if d := pointSegDist(px, py, a[0], a[1], nxt[0], nxt[1]); d < minD {
				minD = d
			}
		}
		if inside {
			return minD, true
		}
		return -minD, false
	case KindEllipse:
		rx, ry := max(0.5, b.W/2), max(0.5, b.H/2)
		nx, ny := (px-cx)/rx, (py-cy)/ry
		inside := nx*nx+ny*ny <= 1
		poly := ellipsePolygon(b.W, b.H, 32)
		lx, ly := px-b.X, py-b.Y
		minD := float32(math.MaxFloat32)
		for i := range poly {
			a, nxt := poly[i], poly[(i+1)%len(poly)]
			if d := pointSegDist(lx, ly, a[0], a[1], nxt[0], nxt[1]); d < minD {
				minD = d
			}
		}
		if inside {
			return minD, true
		}
		return -minD, false
	default:
		poly := shapePolygon(el.Kind, b.W, b.H, el.Roundness)
		if len(poly) < 3 {
			poly = [][2]float32{{0, 0}, {b.W, 0}, {b.W, b.H}, {0, b.H}}
		}
		lx, ly := px-b.X, py-b.Y
		inside := pointInPolygon(lx, ly, poly)
		minD := float32(math.MaxFloat32)
		for i := range poly {
			a, nxt := poly[i], poly[(i+1)%len(poly)]
			if d := pointSegDist(lx, ly, a[0], a[1], nxt[0], nxt[1]); d < minD {
				minD = d
			}
		}
		if inside {
			return minD, true
		}
		return -minD, false
	}
}

func isOpaqueForBinding(el *Element) bool {
	if el == nil {
		return false
	}
	return el.Kind == KindNote || (el.FillColor != "" && el.FillStyle != FillNone)
}

// FindBindTarget finds the best bindable shape near scene point (x, y).
func FindBindTarget(scene *Scene, excludeID string, x, y, maxDist float32) *Element {
	return FindBindTargetExcluding(scene, x, y, maxDist, excludeID)
}

// FindBindTargetExcluding finds the best bindable shape near scene point (x, y),
// matching Excalidraw's getHoveredElementForBinding: shape-accurate signed distance,
// skipping locked elements, respecting opaque occlusion from front to back, and
// preferring smaller nested shapes over enclosing containers.
func FindBindTargetExcluding(scene *Scene, x, y, maxDist float32, excludeIDs ...string) *Element {
	if scene == nil {
		return nil
	}
	type candidate struct {
		el     *Element
		dist   float32 // positive inside, negative outside
		inside bool
		box    Box
		area   float32
	}
	var candidates []candidate
	for i := len(scene.Elements) - 1; i >= 0; i-- {
		el := scene.Elements[i]
		if el == nil || !IsBindableKind(el.Kind) {
			continue
		}
		excluded := false
		for _, ex := range excludeIDs {
			if ex != "" && el.ID == ex {
				excluded = true
				break
			}
		}
		if excluded {
			continue
		}
		b := ElementBounds(el)
		if x < b.X-maxDist || x > b.X+b.W+maxDist || y < b.Y-maxDist || y > b.Y+b.H+maxDist {
			continue
		}
		dist, inside := signedShapeDistance(el, x, y)
		if dist > -maxDist {
			if !el.Locked {
				candidates = append(candidates, candidate{
					el:     el,
					dist:   dist,
					inside: inside,
					box:    b,
					area:   max(1e-4, b.W*b.H),
				})
			}
			// Opaque elements hide shapes behind them, even if locked.
			if inside && isOpaqueForBinding(el) {
				break
			}
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	if len(candidates) == 1 {
		return candidates[0].el
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return abs32(candidates[i].dist) < abs32(candidates[j].dist)
	})
	best := candidates[0]
	if best.inside {
		// Prefer a smaller overlapping shape when the cursor is inside both
		// (e.g. a node placed inside a larger container box).
		for _, c := range candidates[1:] {
			if !c.inside {
				continue
			}
			ow := max(0, min(c.box.X+c.box.W, best.box.X+best.box.W)-max(c.box.X, best.box.X))
			oh := max(0, min(c.box.Y+c.box.H, best.box.Y+best.box.H)-max(c.box.Y, best.box.Y))
			overlapPct := (ow * oh) / c.area
			relArea := c.area / best.area
			if overlapPct > 0.25 && relArea < 0.75 {
				return c.el
			}
		}
	}
	return best.el
}

// IsBindableKind reports whether arrows can attach to shapes of kind k.
func IsBindableKind(k ElementKind) bool {
	switch k {
	case KindRectangle, KindDiamond, KindEllipse, KindNote, KindText:
		return true
	}
	return isExtendedShapeKind(k)
}

// HasConnectPorts reports whether el exposes interactive quick-connect ports
// when selected on the canvas.
func HasConnectPorts(el *Element) bool {
	return el != nil && !el.Locked && el.Kind != KindText && IsBindableKind(el.Kind)
}

// ConnectPortPoints returns the 4 quick-connect port positions (Top, Right, Bottom, Left)
// placed 20 screen DIP outside el's bounding box so they stay clear of resize handles.
func ConnectPortPoints(el *Element, zoom float32) [4][2]float32 {
	if el == nil {
		return [4][2]float32{}
	}
	if zoom <= 0 {
		zoom = 1
	}
	b := ElementBounds(el)
	off := 20 / zoom
	return [4][2]float32{
		{b.X + b.W/2, b.Y - off},
		{b.X + b.W + off, b.Y + b.H/2},
		{b.X + b.W/2, b.Y + b.H + off},
		{b.X - off, b.Y + b.H/2},
	}
}

// HitConnectPort checks whether scene point (x, y) hits one of el's 4 quick-connect ports.
func HitConnectPort(el *Element, x, y, zoom float32) ([2]float32, bool) {
	pt, _, ok := HitConnectPortIndex(el, x, y, zoom)
	return pt, ok
}

// HitConnectPortIndex checks whether scene point (x, y) hits one of el's 4
// quick-connect ports and returns its position and cardinal index (0=Top, 1=Right, 2=Bottom, 3=Left).
func HitConnectPortIndex(el *Element, x, y, zoom float32) ([2]float32, int, bool) {
	if !HasConnectPorts(el) {
		return [2]float32{}, -1, false
	}
	if zoom <= 0 {
		zoom = 1
	}
	r := float64(8 / zoom)
	for i, pt := range ConnectPortPoints(el, zoom) {
		if math.Hypot(float64(x-pt[0]), float64(y-pt[1])) <= r {
			return pt, i, true
		}
	}
	return [2]float32{}, -1, false
}

// ConnectPortFixedPoint returns the normalized FixedPoint for quick-connect port idx
// (0=Top, 1=Right, 2=Bottom, 3=Left) on target.
func ConnectPortFixedPoint(target *Element, portIdx int, elbowed bool) [2]float32 {
	if target == nil || portIdx < 0 || portIdx > 3 {
		return [2]float32{0.5, 0.5}
	}
	mids := ShapeMidpoints(target)
	mp := mids[portIdx]
	if elbowed {
		return ComputeElbowFixedPoint(target, mp[0], mp[1], true)
	}
	return NormalizeFixedPoint(target, mp[0], mp[1])
}

// ShapeMidpoints returns the 4 cardinal outline anchor points (Top, Right, Bottom, Left)
// sitting directly on el's actual shape boundary in scene coordinates.
func ShapeMidpoints(el *Element) [4][2]float32 {
	if el == nil {
		return [4][2]float32{}
	}
	b := ElementBounds(el)
	cx, cy := b.Center()
	switch el.Kind {
	case KindRectangle, KindDiamond, KindEllipse, KindNote, KindText, KindStadium, KindActor:
		return [4][2]float32{
			{cx, b.Y},
			{b.X + b.W, cy},
			{cx, b.Y + b.H},
			{b.X, cy},
		}
	default:
		dirs := [4][2]float32{{0, -1}, {1, 0}, {0, 1}, {-1, 0}}
		var out [4][2]float32
		reach := max(b.W, b.H) + 16
		for i, d := range dirs {
			out[i] = shapePerimeterPoint(el, cx+d[0]*reach, cy+d[1]*reach, 0)
		}
		return out
	}
}

// MidpointSnapRadius returns the scene-space snap radius for edge midpoints on el.
func MidpointSnapRadius(el *Element, zoom float32) float32 {
	if el == nil {
		return 15
	}
	b := ElementBounds(el)
	maxDist := MaxBindingDistance(zoom) + el.StrokeWidth*0.5
	dimLimit := min(b.W, b.H) * 0.28
	return max(8, min(maxDist, dimLimit))
}

// SnapToMidpoint reports whether (px, py) magnetically snaps to one of el's 4
// cardinal edge midpoints. Simple arrows only snap from outside the shape;
// elbow arrows also snap near the cardinal axes slightly inside the border.
func SnapToMidpoint(el *Element, px, py, zoom float32, elbowed bool) ([2]float32, int, bool) {
	if el == nil {
		return [2]float32{}, -1, false
	}
	mids := ShapeMidpoints(el)
	snapR := MidpointSnapRadius(el, zoom)
	if !elbowed {
		if IsPointStrictlyInsideElement(el, px, py) {
			return [2]float32{}, -1, false
		}
		bestIdx := -1
		bestD := snapR
		for i, mp := range mids {
			if d := float32(math.Hypot(float64(px-mp[0]), float64(py-mp[1]))); d <= bestD {
				bestD = d
				bestIdx = i
			}
		}
		if bestIdx >= 0 {
			return mids[bestIdx], bestIdx, true
		}
		return [2]float32{}, -1, false
	}
	// Elbow arrow: snap to closest midpoint within snapR or axis tolerance.
	b := ElementBounds(el)
	cx, cy := b.Center()
	maxDist := MaxBindingDistance(zoom) + el.StrokeWidth*0.5
	tolX := clamp32(0.05*b.W, 5, maxDist)
	tolY := clamp32(0.05*b.H, 5, maxDist)
	bestIdx := -1
	bestD := snapR
	for i, mp := range mids {
		if d := float32(math.Hypot(float64(px-mp[0]), float64(py-mp[1]))); d <= bestD {
			bestD = d
			bestIdx = i
		}
	}
	if bestIdx >= 0 {
		return mids[bestIdx], bestIdx, true
	}
	face := cardinalFaceForPoint(b, px, py)
	if (face == 0 || face == 2) && abs32(px-cx) <= tolX {
		return mids[face], face, true
	}
	if (face == 1 || face == 3) && abs32(py-cy) <= tolY {
		return mids[face], face, true
	}
	return [2]float32{}, -1, false
}

// ClosestMidpointForHint returns the single nearest midpoint when (px, py) is
// within hint distance (2 * MidpointSnapRadius) outside el, matching Excalidraw's
// subtle midpoint hint dot for simple arrows.
func ClosestMidpointForHint(el *Element, px, py, zoom float32) ([2]float32, int, bool) {
	if el == nil || IsPointStrictlyInsideElement(el, px, py) {
		return [2]float32{}, -1, false
	}
	mids := ShapeMidpoints(el)
	hintR := MidpointSnapRadius(el, zoom) * 2
	bestIdx := -1
	bestD := hintR
	for i, mp := range mids {
		if d := float32(math.Hypot(float64(px-mp[0]), float64(py-mp[1]))); d <= bestD {
			bestD = d
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return [2]float32{}, -1, false
	}
	return mids[bestIdx], bestIdx, true
}

// NormalizeFixedPoint converts scene point (px, py) to proportional coordinates
// relative to target's bounding box, matching Excalidraw's fixedPoint format.
func NormalizeFixedPoint(target *Element, px, py float32) [2]float32 {
	if target == nil {
		return [2]float32{0.5, 0.5}
	}
	b := ElementBounds(target)
	if b.W < 1 || b.H < 1 {
		return [2]float32{0.5, 0.5}
	}
	floor := DefaultBindingGap(target)
	return [2]float32{
		(px - b.X) / max(b.W, floor),
		(py - b.Y) / max(b.H, floor),
	}
}

// ResolveFixedPoint converts binding.FixedPoint back into scene coordinates on target.
// Legacy bindings with nil FixedPoint resolve to target's center [0.5, 0.5].
func ResolveFixedPoint(target *Element, binding *Binding) [2]float32 {
	if target == nil {
		return [2]float32{}
	}
	b := ElementBounds(target)
	if binding == nil || binding.FixedPoint == nil {
		cx, cy := b.Center()
		return [2]float32{cx, cy}
	}
	fp := *binding.FixedPoint
	return [2]float32{b.X + fp[0]*b.W, b.Y + fp[1]*b.H}
}

// ComputeOrbitFixedPoint projects the arrow ray through (px, py) onto target's
// diagonals (or centerlines for non-rectangular shapes), matching Excalidraw's
// projectFixedPointOntoDiagonal so orbit arrows attach right where aimed and
// orbit smoothly when either shape moves.
func ComputeOrbitFixedPoint(scene *Scene, arrow, target *Element, isStart bool, px, py float32) [2]float32 {
	if target == nil {
		return [2]float32{0.5, 0.5}
	}
	b := ElementBounds(target)
	if arrow != nil && len(arrow.Points) >= 2 {
		// Determine the opposite anchor point of the active arrow segment.
		var anchor [2]float32
		if len(arrow.Points) > 2 {
			if isStart {
				anchor = [2]float32{arrow.X + arrow.Points[1][0], arrow.Y + arrow.Points[1][1]}
			} else {
				idx := len(arrow.Points) - 2
				anchor = [2]float32{arrow.X + arrow.Points[idx][0], arrow.Y + arrow.Points[idx][1]}
			}
		} else {
			otherBinding := arrow.EndBinding
			otherPt := arrow.Points[len(arrow.Points)-1]
			if !isStart {
				otherBinding = arrow.StartBinding
				otherPt = arrow.Points[0]
			}
			anchor = [2]float32{arrow.X + otherPt[0], arrow.Y + otherPt[1]}
			if scene != nil && otherBinding != nil {
				if otherEl := scene.ElementByID(otherBinding.ElementID); otherEl != nil {
					anchor = ResolveFixedPoint(otherEl, otherBinding)
				}
			}
		}

		dist := float32(math.Hypot(float64(px-anchor[0]), float64(py-anchor[1])))
		if dist >= 3 {
			d1a, d1b, d2a, d2b := shapeProjectionAxes(target, b)
			reach := dist*2 + max(b.W, b.H)*2
			dirX, dirY := (px-anchor[0])/dist, (py-anchor[1])/dist
			far := [2]float32{anchor[0] + dirX*reach, anchor[1] + dirY*reach}

			p1, ok1 := segSegIntersect(anchor, far, d1a, d1b)
			p2, ok2 := segSegIntersect(anchor, far, d2a, d2b)
			var proj [2]float32
			found := false
			if ok1 && ok2 {
				d1 := (p1[0]-anchor[0])*(p1[0]-anchor[0]) + (p1[1]-anchor[1])*(p1[1]-anchor[1])
				d2 := (p2[0]-anchor[0])*(p2[0]-anchor[0]) + (p2[1]-anchor[1])*(p2[1]-anchor[1])
				if d1 <= d2 {
					proj = p1
				} else {
					proj = p2
				}
				found = true
			} else if ok1 {
				proj, found = p1, true
			} else if ok2 {
				proj, found = p2, true
			}
			if found && IsPointInsideElement(target, proj[0], proj[1]) {
				return NormalizeFixedPoint(target, proj[0], proj[1])
			}
		}
	}
	// Fallback (initial click or grazing angle): anchor at closest clamped point on shape bounds.
	clx := clamp32(px, b.X, b.X+b.W)
	cly := clamp32(py, b.Y, b.Y+b.H)
	if !IsPointInsideElement(target, clx, cly) {
		clx, cly = b.Center()
		pt := shapePerimeterPoint(target, px, py, 0)
		clx, cly = pt[0], pt[1]
	}
	return NormalizeFixedPoint(target, clx, cly)
}

func shapeProjectionAxes(target *Element, b Box) (a1, b1, a2, b2 [2]float32) {
	cx, cy := b.Center()
	switch target.Kind {
	case KindEllipse, KindDiamond, KindHexagon, KindCloud, KindStar, KindTriangle:
		// Centerlines stay strictly inside non-rectangular shapes.
		return [2]float32{b.X, cy}, [2]float32{b.X + b.W, cy},
			[2]float32{cx, b.Y}, [2]float32{cx, b.Y + b.H}
	default:
		// Diagonals match Excalidraw's rectanguloid projection.
		return [2]float32{b.X, b.Y}, [2]float32{b.X + b.W, b.Y + b.H},
			[2]float32{b.X + b.W, b.Y}, [2]float32{b.X, b.Y + b.H}
	}
}

// ComputeElbowFixedPoint computes the outline+gap FixedPoint on target's nearest
// cardinal face for an elbow arrow endpoint at (px, py).
func ComputeElbowFixedPoint(target *Element, px, py float32, snappedMidpoint bool) [2]float32 {
	if target == nil {
		return [2]float32{0.5, 0.5}
	}
	b := ElementBounds(target)
	gap := DefaultBindingGap(target)
	face := cardinalFaceForPoint(b, px, py)
	tAlong := float32(0.5)
	if !snappedMidpoint {
		if face == 1 || face == 3 {
			pad := min(12, b.H*0.2)
			clY := clamp32(py, b.Y+pad, b.Y+b.H-pad)
			if b.H > 1 {
				tAlong = (clY - b.Y) / b.H
			}
		} else {
			pad := min(12, b.W*0.2)
			clX := clamp32(px, b.X+pad, b.X+b.W-pad)
			if b.W > 1 {
				tAlong = (clX - b.X) / b.W
			}
		}
	}
	pt := elbowFaceOutlinePoint(target, face, tAlong, gap)
	return NormalizeFixedPoint(target, pt[0], pt[1])
}

// cardinalFaceForPoint returns 0=North, 1=East, 2=South, 3=West for (px, py) relative to b.
func cardinalFaceForPoint(b Box, px, py float32) int {
	cx, cy := b.Center()
	nx := (px - cx) / max(1, b.W/2)
	ny := (py - cy) / max(1, b.H/2)
	if abs32(nx) >= abs32(ny) {
		if nx >= 0 {
			return 1 // East
		}
		return 3 // West
	}
	if ny >= 0 {
		return 2 // South
	}
	return 0 // North
}

func elbowFaceOutlinePoint(target *Element, face int, tAlong, gap float32) [2]float32 {
	b := ElementBounds(target)
	cx, cy := b.Center()
	t := clamp32(tAlong, 0.05, 0.95)
	reach := max(b.W, b.H) + gap + 16
	var outside, inside [2]float32
	switch face {
	case 0: // North
		x := b.X + t*b.W
		outside = [2]float32{x, b.Y - reach}
		inside = [2]float32{x, cy}
	case 1: // East
		y := b.Y + t*b.H
		outside = [2]float32{b.X + b.W + reach, y}
		inside = [2]float32{cx, y}
	case 2: // South
		x := b.X + t*b.W
		outside = [2]float32{x, b.Y + b.H + reach}
		inside = [2]float32{x, cy}
	default: // West
		y := b.Y + t*b.H
		outside = [2]float32{b.X - reach, y}
		inside = [2]float32{cx, y}
	}
	if pt, ok := segmentShapeOutlineIntersection(target, outside, inside, gap); ok {
		return pt
	}
	// Fallback to bounding box face + gap.
	switch face {
	case 0:
		return [2]float32{b.X + t*b.W, b.Y - gap}
	case 1:
		return [2]float32{b.X + b.W + gap, b.Y + t*b.H}
	case 2:
		return [2]float32{b.X + t*b.W, b.Y + b.H + gap}
	default:
		return [2]float32{b.X - gap, b.Y + t*b.H}
	}
}

// elbowBoundFaceAndPoint resolves the cardinal face (0=N, 1=E, 2=S, 3=W) and world
// anchor point for an elbow arrow bound to target.
func elbowBoundFaceAndPoint(target *Element, binding *Binding, fallbackToward [2]float32) (int, [2]float32) {
	b := ElementBounds(target)
	gap := bindingGap(binding, target)
	if binding != nil && binding.Mode == BindInside {
		pt := ResolveFixedPoint(target, binding)
		return cardinalFaceForPoint(b, pt[0], pt[1]), pt
	}
	if binding != nil && binding.FixedPoint != nil {
		fp := *binding.FixedPoint
		var face int
		switch {
		case fp[0] >= 0.99:
			face = 1
		case fp[0] <= 0.01:
			face = 3
		case fp[1] <= 0.01:
			face = 0
		case fp[1] >= 0.99:
			face = 2
		default:
			pt := ResolveFixedPoint(target, binding)
			face = cardinalFaceForPoint(b, pt[0], pt[1])
		}
		tAlong := fp[0]
		if face == 1 || face == 3 {
			tAlong = fp[1]
		}
		return face, elbowFaceOutlinePoint(target, face, tAlong, gap)
	}
	// Legacy binding without FixedPoint: pick face aiming toward the opposite endpoint.
	face := cardinalFaceForPoint(b, fallbackToward[0], fallbackToward[1])
	return face, elbowFaceOutlinePoint(target, face, 0.5, gap)
}

// UpdateBindings recomputes all bound arrow/line endpoints in scene.
func UpdateBindings(scene *Scene) {
	if scene == nil {
		return
	}
	for _, el := range scene.Elements {
		UpdateElementBinding(scene, el)
	}
}

// UpdateElementBinding recomputes start and end positions for a single bound arrow/line,
// honoring FixedPoint, BindInside vs BindOrbit, curved waypoints, and non-inverting guards.
func UpdateElementBinding(scene *Scene, el *Element) {
	if scene == nil || el == nil || (el.Kind != KindArrow && el.Kind != KindLine) {
		return
	}
	if el.StartBinding == nil && el.EndBinding == nil {
		return
	}
	if len(el.Points) < 2 {
		el.Points = [][2]float32{{0, 0}, {el.W, el.H}}
	}
	var startTarget, endTarget *Element
	if el.StartBinding != nil {
		startTarget = scene.ElementByID(el.StartBinding.ElementID)
	}
	if el.EndBinding != nil {
		endTarget = scene.ElementByID(el.EndBinding.ElementID)
	}
	if startTarget == nil && endTarget == nil {
		return
	}

	lastIdx := len(el.Points) - 1
	startWorld := [2]float32{el.X + el.Points[0][0], el.Y + el.Points[0][1]}
	endWorld := [2]float32{el.X + el.Points[lastIdx][0], el.Y + el.Points[lastIdx][1]}

	if el.Elbowed {
		startHint := endWorld
		if endTarget != nil {
			startHint = ResolveFixedPoint(endTarget, el.EndBinding)
		}
		endHint := startWorld
		if startTarget != nil {
			endHint = ResolveFixedPoint(startTarget, el.StartBinding)
		}
		if startTarget != nil {
			_, startWorld = elbowBoundFaceAndPoint(startTarget, el.StartBinding, startHint)
		}
		if endTarget != nil {
			_, endWorld = elbowBoundFaceAndPoint(endTarget, el.EndBinding, endHint)
		}
		el.X, el.Y = startWorld[0], startWorld[1]
		el.Points = [][2]float32{{0, 0}, {endWorld[0] - el.X, endWorld[1] - el.Y}}
		el.W = el.Points[1][0]
		el.H = el.Points[1][1]
		RouteElbowArrow(scene, el)
		el.Version++
		return
	}

	startFocus := startWorld
	if startTarget != nil {
		startFocus = ResolveFixedPoint(startTarget, el.StartBinding)
	}
	endFocus := endWorld
	if endTarget != nil {
		endFocus = ResolveFixedPoint(endTarget, el.EndBinding)
	}

	// For 2-point arrows, aim between focus points; for multi-point / curved arrows,
	// aim toward the adjacent waypoint so curves naturally bend bound endpoints.
	aimFromStart := endFocus
	aimFromEnd := startFocus
	if len(el.Points) > 2 {
		aimFromStart = [2]float32{el.X + el.Points[1][0], el.Y + el.Points[1][1]}
		aimFromEnd = [2]float32{el.X + el.Points[lastIdx-1][0], el.Y + el.Points[lastIdx-1][1]}
	}

	resolveEnd := func(target *Element, binding *Binding, focus, otherAnchor [2]float32, otherBound bool, gapOverride float32) [2]float32 {
		if target == nil {
			return focus
		}
		if binding != nil && binding.Mode == BindInside {
			return focus
		}
		gap := gapOverride
		if gap < 0 {
			gap = bindingGap(binding, target)
		}
		if pt, ok := segmentShapeOutlineIntersection(target, otherAnchor, focus, gap); ok {
			if otherBound || math.Hypot(float64(pt[0]-otherAnchor[0]), float64(pt[1]-otherAnchor[1])) > 2 {
				return pt
			}
		}
		return focus
	}

	if startTarget != nil {
		startWorld = resolveEnd(startTarget, el.StartBinding, startFocus, aimFromStart, endTarget != nil, -1)
	}
	if endTarget != nil {
		endWorld = resolveEnd(endTarget, el.EndBinding, endFocus, aimFromEnd, startTarget != nil, -1)
	}

	// Prevent arrow inversion when two bound shapes are closer than 2*gap or overlap.
	if len(el.Points) == 2 && startTarget != nil && endTarget != nil &&
		(el.StartBinding == nil || el.StartBinding.Mode != BindInside) &&
		(el.EndBinding == nil || el.EndBinding.Mode != BindInside) {
		fdx, fdy := endFocus[0]-startFocus[0], endFocus[1]-startFocus[1]
		wdx, wdy := endWorld[0]-startWorld[0], endWorld[1]-startWorld[1]
		if fdx*wdx+fdy*wdy <= 0 {
			sw0 := resolveEnd(startTarget, el.StartBinding, startFocus, aimFromStart, true, 0)
			ew0 := resolveEnd(endTarget, el.EndBinding, endFocus, aimFromEnd, true, 0)
			wdx0, wdy0 := ew0[0]-sw0[0], ew0[1]-sw0[1]
			if fdx*wdx0+fdy*wdy0 > 0 {
				startWorld, endWorld = sw0, ew0
			} else {
				startWorld, endWorld = startFocus, endFocus
			}
		}
	}

	// Preserve intermediate waypoints if any while anchoring endpoints.
	oldOriginX, oldOriginY := el.X, el.Y
	el.X, el.Y = startWorld[0], startWorld[1]
	el.Points[0] = [2]float32{0, 0}
	for i := 1; i < lastIdx; i++ {
		el.Points[i][0] += oldOriginX - el.X
		el.Points[i][1] += oldOriginY - el.Y
	}
	el.Points[lastIdx] = [2]float32{endWorld[0] - el.X, endWorld[1] - el.Y}
	el.W = el.Points[lastIdx][0]
	el.H = el.Points[lastIdx][1]
	el.Version++
}

// segmentShapeOutlineIntersection intersects the finite segment from -> to with
// target's gap-expanded boundary and returns the intersection closest to from.
func segmentShapeOutlineIntersection(target *Element, from, to [2]float32, gap float32) ([2]float32, bool) {
	b := ElementBounds(target)
	cx, cy := b.Center()
	dx, dy := to[0]-from[0], to[1]-from[1]
	segLen := float32(math.Hypot(float64(dx), float64(dy)))
	if segLen < 1e-4 {
		return [2]float32{}, false
	}

	switch target.Kind {
	case KindEllipse:
		rx, ry := max(1, b.W/2)+gap, max(1, b.H/2)+gap
		ox, oy := (from[0]-cx)/rx, (from[1]-cy)/ry
		vx, vy := dx/rx, dy/ry
		a := vx*vx + vy*vy
		bb := 2 * (ox*vx + oy*vy)
		c := ox*ox + oy*oy - 1
		disc := bb*bb - 4*a*c
		if a < 1e-8 || disc < 0 {
			return [2]float32{}, false
		}
		sq := float32(math.Sqrt(float64(disc)))
		t1 := (-bb - sq) / (2 * a)
		t2 := (-bb + sq) / (2 * a)
		bestT := float32(2)
		if t1 >= 0 && t1 <= 1+1e-3 && t1 < bestT {
			bestT = t1
		}
		if t2 >= 0 && t2 <= 1+1e-3 && t2 < bestT {
			bestT = t2
		}
		if bestT > 1+1e-3 {
			return [2]float32{}, false
		}
		bestT = clamp32(bestT, 0, 1)
		return [2]float32{from[0] + dx*bestT, from[1] + dy*bestT}, true

	case KindDiamond:
		rx, ry := max(1, b.W/2)+gap, max(1, b.H/2)+gap
		poly := [][2]float32{
			{cx, cy - ry},
			{cx + rx, cy},
			{cx, cy + ry},
			{cx - rx, cy},
		}
		return segmentPolygonFirstHit(from, to, poly)

	case KindRectangle, KindText, KindActor:
		eb := Box{X: b.X - gap, Y: b.Y - gap, W: b.W + 2*gap, H: b.H + 2*gap}
		if target.Kind == KindRectangle && target.Roundness && min(b.W, b.H) >= 8 {
			r := min(min(eb.W/2, eb.H/2), min(min(b.W, b.H)*0.22, 16)+gap)
			local := roundedRectPolygon(eb.W, eb.H, r, 6)
			poly := make([][2]float32, len(local))
			for i, pt := range local {
				poly[i] = [2]float32{eb.X + pt[0], eb.Y + pt[1]}
			}
			return segmentPolygonFirstHit(from, to, poly)
		}
		poly := [][2]float32{
			{eb.X, eb.Y},
			{eb.X + eb.W, eb.Y},
			{eb.X + eb.W, eb.Y + eb.H},
			{eb.X, eb.Y + eb.H},
		}
		return segmentPolygonFirstHit(from, to, poly)

	default:
		poly := ShapeOutlinePolygon(target)
		hit, ok := segmentPolygonFirstHit(from, to, poly)
		if !ok {
			return [2]float32{}, false
		}
		if gap <= 0 {
			return hit, true
		}
		// Step back from the exact polygon hit along the incoming segment by gap.
		hitDist := float32(math.Hypot(float64(hit[0]-from[0]), float64(hit[1]-from[1])))
		if hitDist <= gap {
			return [2]float32{}, false
		}
		return [2]float32{hit[0] - dx/segLen*gap, hit[1] - dy/segLen*gap}, true
	}
}

func segmentPolygonFirstHit(from, to [2]float32, poly [][2]float32) ([2]float32, bool) {
	if len(poly) < 3 {
		return [2]float32{}, false
	}
	dx, dy := to[0]-from[0], to[1]-from[1]
	bestT := float32(2)
	for i := range poly {
		a := poly[i]
		nxt := poly[(i+1)%len(poly)]
		ex, ey := nxt[0]-a[0], nxt[1]-a[1]
		denom := dx*ey - dy*ex
		if abs32(denom) < 1e-6 {
			continue
		}
		rx, ry := a[0]-from[0], a[1]-from[1]
		t := (rx*ey - ry*ex) / denom
		u := (rx*dy - ry*dx) / denom
		if t >= -1e-4 && t <= 1+1e-3 && u >= -1e-4 && u <= 1+1e-4 {
			if t < bestT {
				bestT = t
			}
		}
	}
	if bestT > 1+1e-3 {
		return [2]float32{}, false
	}
	bestT = clamp32(bestT, 0, 1)
	return [2]float32{from[0] + dx*bestT, from[1] + dy*bestT}, true
}

func segSegIntersect(a0, a1, b0, b1 [2]float32) ([2]float32, bool) {
	dx, dy := a1[0]-a0[0], a1[1]-a0[1]
	ex, ey := b1[0]-b0[0], b1[1]-b0[1]
	denom := dx*ey - dy*ex
	if abs32(denom) < 1e-6 {
		return [2]float32{}, false
	}
	rx, ry := b0[0]-a0[0], b0[1]-a0[1]
	t := (rx*ey - ry*ex) / denom
	u := (rx*dy - ry*dx) / denom
	if t >= -1e-4 && t <= 1+1e-4 && u >= -1e-4 && u <= 1+1e-4 {
		return [2]float32{a0[0] + dx*t, a0[1] + dy*t}, true
	}
	return [2]float32{}, false
}

func shapePerimeterPoint(target *Element, towardX, towardY, gap float32) [2]float32 {
	b := ElementBounds(target)
	cx, cy := b.Center()
	dx, dy := towardX-cx, towardY-cy
	if dx == 0 && dy == 0 {
		return [2]float32{cx, cy - b.H/2 - gap}
	}
	rx, ry := max(1, b.W/2)+gap, max(1, b.H/2)+gap
	switch target.Kind {
	case KindEllipse:
		ang := math.Atan2(float64(dy)/float64(ry), float64(dx)/float64(rx))
		return [2]float32{
			cx + rx*float32(math.Cos(ang)),
			cy + ry*float32(math.Sin(ang)),
		}
	case KindDiamond:
		denom := abs32(dx)/rx + abs32(dy)/ry
		if denom <= 0 {
			return [2]float32{cx, cy - ry}
		}
		t := 1 / denom
		return [2]float32{cx + dx*t, cy + dy*t}
	default:
		if isExtendedShapeKind(target.Kind) && target.Kind != KindActor {
			if poly := shapePolygon(target.Kind, b.W, b.H, target.Roundness); len(poly) >= 3 {
				if pt, ok := rayPolygonPerimeter(b, poly, dx, dy, gap); ok {
					return pt
				}
			}
		}
		tx := float32(math.MaxFloat32)
		ty := float32(math.MaxFloat32)
		if abs32(dx) > 1e-4 {
			tx = rx / abs32(dx)
		}
		if abs32(dy) > 1e-4 {
			ty = ry / abs32(dy)
		}
		t := min(tx, ty)
		return [2]float32{cx + dx*t, cy + dy*t}
	}
}

func rayPolygonPerimeter(b Box, poly [][2]float32, dx, dy, gap float32) ([2]float32, bool) {
	cx, cy := b.W/2, b.H/2
	bestT := float32(0)
	for i := range poly {
		ax, ay := poly[i][0]-cx, poly[i][1]-cy
		nxt := poly[(i+1)%len(poly)]
		bx, by := nxt[0]-cx, nxt[1]-cy
		ex, ey := bx-ax, by-ay
		denom := dx*(-ey) - dy*(-ex)
		if abs32(denom) < 1e-5 {
			continue
		}
		t := (ax*(-ey) - ay*(-ex)) / denom
		u := (dx*ay - dy*ax) / denom
		if t > 0 && u >= -1e-4 && u <= 1+1e-4 {
			if bestT == 0 || t < bestT {
				bestT = t
			}
		}
	}
	if bestT <= 0 {
		return [2]float32{}, false
	}
	rLen := float32(math.Hypot(float64(dx), float64(dy)))
	if rLen < 1e-4 {
		return [2]float32{}, false
	}
	px := b.X + cx + dx*bestT + dx/rLen*gap
	py := b.Y + cy + dy*bestT + dy/rLen*gap
	return [2]float32{px, py}, true
}

// ElementInGroup reports whether el belongs to group gid.
func ElementInGroup(el *Element, gid string) bool {
	if el == nil || gid == "" {
		return false
	}
	return slices.Contains(el.GroupIDs, gid)
}

// GroupElementsList returns all non-nil elements in scene belonging to gid.
func GroupElementsList(scene *Scene, gid string) []*Element {
	if scene == nil || gid == "" {
		return nil
	}
	var out []*Element
	for _, el := range scene.Elements {
		if ElementInGroup(el, gid) {
			out = append(out, el)
		}
	}
	return out
}

// GroupBounds returns the tight bounding box enclosing all elements in group gid.
func GroupBounds(scene *Scene, gid string) Box {
	return SelectionBounds(GroupElementsList(scene, gid))
}

// NextGroupToEnter returns the next nested group ID inside scopeGroupID that
// contains el (or the outermost group when scopeGroupID is empty).
func NextGroupToEnter(el *Element, scopeGroupID string) string {
	if el == nil || len(el.GroupIDs) == 0 {
		return ""
	}
	if scopeGroupID == "" {
		for i := len(el.GroupIDs) - 1; i >= 0; i-- {
			if el.GroupIDs[i] != "" {
				return el.GroupIDs[i]
			}
		}
		return ""
	}
	idx := slices.Index(el.GroupIDs, scopeGroupID)
	if idx <= 0 {
		return ""
	}
	for i := idx - 1; i >= 0; i-- {
		if el.GroupIDs[i] != "" {
			return el.GroupIDs[i]
		}
	}
	return ""
}

// ParentGroupOf returns the enclosing parent group shared by all members of gid,
// or "" if gid is a top-level group.
func ParentGroupOf(scene *Scene, gid string) string {
	members := GroupElementsList(scene, gid)
	if len(members) == 0 {
		return ""
	}
	first := members[0]
	idx := slices.Index(first.GroupIDs, gid)
	if idx < 0 {
		return ""
	}
	for i := idx + 1; i < len(first.GroupIDs); i++ {
		cand := first.GroupIDs[i]
		if cand == "" {
			continue
		}
		allIn := true
		for _, m := range members[1:] {
			if !ElementInGroup(m, cand) {
				allIn = false
				break
			}
		}
		if allIn {
			return cand
		}
	}
	return ""
}

// GroupChainFor returns a cloned slice of group IDs from gid outward so newly
// created elements inside group isolation stay part of gid and its ancestors.
func GroupChainFor(scene *Scene, gid string) []string {
	if scene == nil || gid == "" {
		return nil
	}
	for _, el := range scene.Elements {
		if el == nil {
			continue
		}
		if idx := slices.Index(el.GroupIDs, gid); idx >= 0 {
			return slices.Clone(el.GroupIDs[idx:])
		}
	}
	return nil
}

// ExpandGroupSelection expands sel to include all sibling elements sharing
// any groupId with the currently selected elements.
func ExpandGroupSelection(scene *Scene, sel map[string]bool) map[string]bool {
	return ExpandGroupSelectionWithin(scene, sel, "")
}

// ExpandGroupSelectionWithin expands sel to include sibling group members while
// stopping expansion at scopeGroupID so direct children inside an isolated group
// can be selected individually.
func ExpandGroupSelectionWithin(scene *Scene, sel map[string]bool, scopeGroupID string) map[string]bool {
	out := make(map[string]bool, len(sel))
	for k, v := range sel {
		if v {
			out[k] = true
		}
	}
	if scene == nil || len(out) == 0 {
		return out
	}
	activeGroups := map[string]bool{}
	for _, el := range scene.Elements {
		if el == nil || !out[el.ID] {
			continue
		}
		if scopeGroupID != "" && ElementInGroup(el, scopeGroupID) {
			if sub := NextGroupToEnter(el, scopeGroupID); sub != "" {
				activeGroups[sub] = true
			}
			continue
		}
		for _, g := range el.GroupIDs {
			if g != "" {
				activeGroups[g] = true
			}
		}
	}
	if len(activeGroups) == 0 {
		return out
	}
	for _, el := range scene.Elements {
		if el == nil {
			continue
		}
		for _, g := range el.GroupIDs {
			if activeGroups[g] {
				out[el.ID] = true
				break
			}
		}
	}
	return out
}

// SharedGroupID returns the common immediate group ID below scopeGroupID shared
// by all elements in elems (if len(elems) >= 2), or "".
func SharedGroupID(elems []*Element, scopeGroupID string) string {
	if len(elems) < 2 {
		return ""
	}
	gid := NextGroupToEnter(elems[0], scopeGroupID)
	if gid == "" {
		return ""
	}
	for _, el := range elems[1:] {
		if NextGroupToEnter(el, scopeGroupID) != gid {
			return ""
		}
	}
	return gid
}

// GroupElements assigns a new shared groupId to all listed elements and returns it.
func GroupElements(scene *Scene, ids []string) string {
	if scene == nil || len(ids) < 2 {
		return ""
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	gid := NewID()
	var count int
	for _, el := range scene.Elements {
		if el != nil && set[el.ID] {
			el.GroupIDs = append(el.GroupIDs, gid)
			el.Version++
			count++
		}
	}
	if count < 2 {
		return ""
	}
	return gid
}

// UngroupElements detaches the outermost groupId shared by listed elements.
func UngroupElements(scene *Scene, ids []string) bool {
	if scene == nil || len(ids) == 0 {
		return false
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	drop := map[string]bool{}
	for _, el := range scene.Elements {
		if el != nil && set[el.ID] && len(el.GroupIDs) > 0 {
			drop[el.GroupIDs[len(el.GroupIDs)-1]] = true
		}
	}
	if len(drop) == 0 {
		return false
	}
	changed := false
	for _, el := range scene.Elements {
		if el == nil || !set[el.ID] || len(el.GroupIDs) == 0 {
			continue
		}
		kept := el.GroupIDs[:0]
		for _, g := range el.GroupIDs {
			if !drop[g] {
				kept = append(kept, g)
			} else {
				changed = true
			}
		}
		el.GroupIDs = kept
		if len(el.GroupIDs) == 0 {
			el.GroupIDs = nil
		}
		el.Version++
	}
	return changed
}

// AlignElements aligns 2+ selected elements along left, center-h, right, top, center-v, or bottom.
func AlignElements(scene *Scene, ids []string, mode string) bool {
	if scene == nil || len(ids) < 2 {
		return false
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	var targets []*Element
	var minX, minY, maxX, maxY float32
	for _, el := range scene.Elements {
		if el == nil || !set[el.ID] || el.Locked {
			continue
		}
		eb := ElementBounds(el)
		if len(targets) == 0 {
			minX, minY, maxX, maxY = eb.X, eb.Y, eb.X+eb.W, eb.Y+eb.H
		} else {
			minX = min(minX, eb.X)
			minY = min(minY, eb.Y)
			maxX = max(maxX, eb.X+eb.W)
			maxY = max(maxY, eb.Y+eb.H)
		}
		targets = append(targets, el)
	}
	if len(targets) < 2 {
		return false
	}
	midX := (minX + maxX) * 0.5
	midY := (minY + maxY) * 0.5
	changed := false
	for _, el := range targets {
		eb := ElementBounds(el)
		var dx, dy float32
		switch mode {
		case "left":
			dx = minX - eb.X
		case "center-h":
			dx = midX - (eb.X + eb.W*0.5)
		case "right":
			dx = maxX - (eb.X + eb.W)
		case "top":
			dy = minY - eb.Y
		case "center-v":
			dy = midY - (eb.Y + eb.H*0.5)
		case "bottom":
			dy = maxY - (eb.Y + eb.H)
		}
		if abs32(dx) > 0.01 || abs32(dy) > 0.01 {
			el.X += dx
			el.Y += dy
			el.Version++
			changed = true
		}
	}
	if changed {
		UpdateBindings(scene)
	}
	return changed
}

// DistributeElements spaces 3+ selected elements evenly horizontally or vertically.
func DistributeElements(scene *Scene, ids []string, horizontal bool) bool {
	if scene == nil || len(ids) < 3 {
		return false
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	type item struct {
		el *Element
		b  Box
	}
	var items []item
	for _, el := range scene.Elements {
		if el == nil || !set[el.ID] || el.Locked {
			continue
		}
		items = append(items, item{el: el, b: ElementBounds(el)})
	}
	if len(items) < 3 {
		return false
	}
	sort.Slice(items, func(i, j int) bool {
		if horizontal {
			return items[i].b.X < items[j].b.X
		}
		return items[i].b.Y < items[j].b.Y
	})
	var totalSpan, occupied float32
	if horizontal {
		totalSpan = (items[len(items)-1].b.X + items[len(items)-1].b.W) - items[0].b.X
		for _, it := range items {
			occupied += it.b.W
		}
	} else {
		totalSpan = (items[len(items)-1].b.Y + items[len(items)-1].b.H) - items[0].b.Y
		for _, it := range items {
			occupied += it.b.H
		}
	}
	gap := (totalSpan - occupied) / float32(len(items)-1)
	cursor := items[0].b.X
	if !horizontal {
		cursor = items[0].b.Y
	}
	changed := false
	for _, it := range items {
		if horizontal {
			if d := cursor - it.b.X; abs32(d) > 0.01 {
				it.el.X += d
				it.el.Version++
				changed = true
			}
			cursor += it.b.W + gap
		} else {
			if d := cursor - it.b.Y; abs32(d) > 0.01 {
				it.el.Y += d
				it.el.Version++
				changed = true
			}
			cursor += it.b.H + gap
		}
	}
	if changed {
		UpdateBindings(scene)
	}
	return changed
}

// ComputeSnapGuides finds horizontal and vertical alignment guides against
// stationary elements when moving box.
func ComputeSnapGuides(scene *Scene, moving map[string]bool, box Box, threshold float32) (guides []SnapGuide, snapDX, snapDY float32) {
	if scene == nil || threshold <= 0 {
		return nil, 0, 0
	}
	mx := [3]float32{box.X, box.X + box.W/2, box.X + box.W}
	my := [3]float32{box.Y, box.Y + box.H/2, box.Y + box.H}
	bestDX := threshold + 1
	bestDY := threshold + 1
	var bestXRef, bestYRef float32
	var bestXOther, bestYOther Box

	for _, el := range scene.Elements {
		if el == nil || moving[el.ID] || el.Kind == KindFrame || el.Kind == KindArrow || el.Kind == KindLine || el.Kind == KindFreedraw {
			continue
		}
		ob := ElementBounds(el)
		ox := [3]float32{ob.X, ob.X + ob.W/2, ob.X + ob.W}
		oy := [3]float32{ob.Y, ob.Y + ob.H/2, ob.Y + ob.H}
		for _, a := range mx {
			for _, b := range ox {
				if d := abs32(b - a); d < abs32(bestDX) {
					bestDX = b - a
					bestXRef = b
					bestXOther = ob
				}
			}
		}
		for _, a := range my {
			for _, b := range oy {
				if d := abs32(b - a); d < abs32(bestDY) {
					bestDY = b - a
					bestYRef = b
					bestYOther = ob
				}
			}
		}
	}
	if abs32(bestDX) <= threshold {
		snapDX = bestDX
		guides = append(guides, SnapGuide{
			Vertical: true,
			Pos:      bestXRef,
			From:     min(box.Y, bestXOther.Y) - 12,
			To:       max(box.Y+box.H, bestXOther.Y+bestXOther.H) + 12,
		})
	}
	if abs32(bestDY) <= threshold {
		snapDY = bestDY
		guides = append(guides, SnapGuide{
			Vertical: false,
			Pos:      bestYRef,
			From:     min(box.X, bestYOther.X) - 12,
			To:       max(box.X+box.W, bestYOther.X+bestYOther.W) + 12,
		})
	}
	return guides, snapDX, snapDY
}

func pointSegDist(px, py, ax, ay, bx, by float32) float32 {
	dx, dy := bx-ax, by-ay
	l2 := dx*dx + dy*dy
	if l2 < 1e-4 {
		return float32(math.Hypot(float64(px-ax), float64(py-ay)))
	}
	t := clamp32(((px-ax)*dx+(py-ay)*dy)/l2, 0, 1)
	cx, cy := ax+t*dx, ay+t*dy
	return float32(math.Hypot(float64(px-cx), float64(py-cy)))
}

func clamp32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

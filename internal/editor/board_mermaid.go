package editor

import (
	"math"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/mermaid"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const defaultMermaidToBoardSample = `flowchart LR
  C[客户端 Client] --> G{API 网关}
  G -->|通过| S([Worker 服务])
  S --> D[(Vault 存储)]`

// ConvertMermaidToWhiteboard parses a Mermaid flowchart or sequence diagram
// and converts it into editable hand-drawn whiteboard elements centered at (cx, cy).
func ConvertMermaidToWhiteboard(src string, cx, cy float32) ([]*whiteboard.Element, error) {
	measure := func(text string, size float32, bold bool) (w, h float32) {
		weight := 400
		if bold {
			weight = 600
		}
		tl := textlayout.ShapeRichTextWith(
			[]ui.Span{{Text: text, Style: s.Of(s.FontSize(size), s.FontWeight(s.Weight(weight)))}},
			s.Of(s.Font("system-ui"), s.FontSize(size), s.FontWeight(weight)),
			ui.TextShape{},
		)
		return tl.Size()
	}
	diag, err := mermaid.ParseAndLayout(src, measure)
	if err != nil {
		return nil, err
	}

	// Flowcharts and ER diagrams come with edges routed around their nodes.
	routed := len(diag.Ops) > 0

	temp := whiteboard.NewScene()
	palette := []string{"blue", "green", "orange", "purple"}
	colorIdx := 0

	var nodeElems []*whiteboard.Element
	var frameElems []*whiteboard.Element
	shapeElems := make([]*whiteboard.Element, len(diag.Shapes))

	for i, sh := range diag.Shapes {
		if sh.W <= 1 || sh.H <= 1 {
			continue
		}
		var kind whiteboard.ElementKind
		switch {
		case sh.Role == mermaid.RoleSubgraph || sh.Role == mermaid.RoleFragment:
			kind = whiteboard.KindFrame
		case sh.Role == mermaid.RoleNote:
			kind = whiteboard.KindNote
		case sh.Kind == mermaid.ShapeCylinder:
			kind = whiteboard.KindCylinder
		case sh.Kind == mermaid.ShapeDiamond:
			kind = whiteboard.KindDiamond
		case sh.Kind == mermaid.ShapeHexagon || sh.Kind == mermaid.ShapePentagon:
			kind = whiteboard.KindHexagon
		case sh.Kind == mermaid.ShapeParallelogram:
			kind = whiteboard.KindParallelogram
		case sh.Kind == mermaid.ShapeStadium:
			kind = whiteboard.KindStadium
		case sh.Kind == mermaid.ShapeCircle || sh.Kind == mermaid.ShapeStartState || sh.Kind == mermaid.ShapeEndState:
			kind = whiteboard.KindEllipse
		case sh.Kind == mermaid.ShapeActor:
			kind = whiteboard.KindActor
		default:
			kind = whiteboard.KindRectangle
		}

		el := whiteboard.NewElement(kind, sh.X, sh.Y, sh.W, sh.H)
		if kind == whiteboard.KindFrame {
			el.StrokeColor = "gray"
			if sh.Dashed {
				el.StrokeStyle = whiteboard.StrokeDashed
			}
			frameElems = append(frameElems, el)
		} else if kind == whiteboard.KindNote {
			el.StrokeColor = "orange"
			el.FillColor = "orange"
			el.TextAlign = "center"
			nodeElems = append(nodeElems, el)
		} else if kind == whiteboard.KindActor {
			el.StrokeColor = "ink"
			nodeElems = append(nodeElems, el)
		} else if sh.Kind == mermaid.ShapeStartState || sh.Kind == mermaid.ShapeEndState || sh.Kind == mermaid.ShapeBar {
			el.StrokeColor = "ink"
			el.FillColor = "ink"
			el.FillStyle = whiteboard.FillSolid
			if sh.Kind == mermaid.ShapeEndState {
				el.FillColor = "gray"
			}
			el.Roughness = 0
			el.Roundness = sh.Kind == mermaid.ShapeBar
			nodeElems = append(nodeElems, el)
		} else {
			col := palette[colorIdx%len(palette)]
			colorIdx++
			if sh.Role == mermaid.RoleActivation {
				col = "gray"
				el.Roughness = 0
			}
			el.StrokeColor = col
			el.FillColor = col
			el.FillStyle = whiteboard.FillHachure
			el.Roundness = sh.Kind == mermaid.ShapeRound || sh.Kind == mermaid.ShapeStadium || sh.Radius > 0
			if sh.Dashed {
				el.StrokeStyle = whiteboard.StrokeDashed
			}
			nodeElems = append(nodeElems, el)
		}
		shapeElems[i] = el
		temp.Elements = append(temp.Elements, el)
	}

	var edgeLabels []mermaid.LabelOp
	for i, lb := range diag.Labels {
		txt := strings.TrimSpace(lb.Text)
		if txt == "" {
			continue
		}
		if lb.Role == mermaid.RoleEdgeLabel {
			edgeLabels = append(edgeLabels, lb)
			continue
		}
		if lb.Shape > 0 && shapeElems[lb.Shape-1] != nil {
			// A node's title and details are separate labels, but an element
			// has one text. Its details come last and set the smaller size.
			host := shapeElems[lb.Shape-1]
			if host.Kind == whiteboard.KindFrame {
				host.Name = txt
				continue
			}
			if host.Text != "" {
				sep := "\n"
				// The cells of a table row stay on one line.
				if prev := diag.Labels[i-1]; prev.Shape == lb.Shape && lb.Y < prev.Y+prev.H && prev.Y < lb.Y+lb.H {
					sep = "  "
				}
				host.Text += sep
			}
			host.Text += txt
			host.FontSize = max(12, lb.Size)
			continue
		}
		lx := lb.X + lb.W*0.5
		ly := lb.Y + lb.H*0.5
		// Find smallest enclosing non-frame shape first, then frame.
		var host *whiteboard.Element
		bestArea := float32(math.MaxFloat32)
		for _, el := range nodeElems {
			eb := whiteboard.ElementBounds(el)
			if eb.Contains(lx, ly) {
				area := eb.W * eb.H
				if area < bestArea {
					bestArea = area
					host = el
				}
			}
		}
		if host != nil && host.Text == "" {
			host.Text = txt
			if lb.Size > 0 {
				host.FontSize = max(12, lb.Size)
			}
			continue
		}
		for _, fr := range frameElems {
			fb := whiteboard.ElementBounds(fr)
			if fb.Contains(lx, ly) && fr.Name == "" {
				fr.Name = txt
				host = fr
				break
			}
		}
		if host != nil {
			continue
		}
		tEl := whiteboard.NewElement(whiteboard.KindText, lb.X, lb.Y, max(40, lb.W+12), max(24, lb.H+6))
		tEl.Text = txt
		if lb.Size > 0 {
			tEl.FontSize = max(12, lb.Size)
		}
		tEl.TextAlign = "center"
		temp.Elements = append(temp.Elements, tEl)
	}

	mapMarker := func(m mermaid.MarkerKind) whiteboard.Arrowhead {
		switch m {
		case mermaid.MarkerArrow:
			return whiteboard.ArrowTriangle
		case mermaid.MarkerOpenArrow, mermaid.MarkerEROneMany, mermaid.MarkerERZeroMany:
			return whiteboard.ArrowOpen
		case mermaid.MarkerCircle, mermaid.MarkerERZeroOne:
			return whiteboard.ArrowDot
		case mermaid.MarkerCross, mermaid.MarkerEROne:
			return whiteboard.ArrowBar
		default:
			return whiteboard.ArrowNone
		}
	}

	bind := func(target *whiteboard.Element, at [2]float32) *whiteboard.Binding {
		b := &whiteboard.Binding{ElementID: target.ID, Gap: 6}
		if routed {
			// Keep the end where it was routed to, instead of aiming at the center.
			b.FixedPoint = &[2]float32{(at[0] - target.X) / target.W, (at[1] - target.Y) / target.H}
		}
		return b
	}

	var edgeElems []*whiteboard.Element
	pathElems := make([]*whiteboard.Element, len(diag.Paths))
	for i, path := range diag.Paths {
		if len(path.Points) < 2 {
			continue
		}
		kind := whiteboard.KindArrow
		if path.StartMarker == mermaid.MarkerNone && path.EndMarker == mermaid.MarkerNone {
			kind = whiteboard.KindLine
		}
		p0 := path.Points[0]
		pts := make([][2]float32, len(path.Points))
		for i, pt := range path.Points {
			pts[i] = [2]float32{pt[0] - p0[0], pt[1] - p0[1]}
		}
		last := pts[len(pts)-1]
		el := whiteboard.NewElement(kind, p0[0], p0[1], last[0], last[1])
		el.Points = pts
		// A flowchart's edges run around its nodes in straight pieces, which a
		// curve through the same points would cut across.
		el.Smooth = path.Smooth && !routed
		el.StartArrowhead = mapMarker(path.StartMarker)
		el.EndArrowhead = mapMarker(path.EndMarker)
		el.StrokeColor = "ink"
		switch path.Style {
		case mermaid.EdgeDashed:
			el.StrokeStyle = whiteboard.StrokeDashed
		case mermaid.EdgeThick:
			el.StrokeWidth = 3.2
		}
		if routed || diag.Kind == "state" {
			startAbs := path.Points[0]
			endAbs := path.Points[len(path.Points)-1]
			if target := whiteboard.FindBindTarget(temp, el.ID, startAbs[0], startAbs[1], 18); target != nil {
				el.StartBinding = bind(target, startAbs)
			}
			if target := whiteboard.FindBindTarget(temp, el.ID, endAbs[0], endAbs[1], 18); target != nil {
				el.EndBinding = bind(target, endAbs)
			}
		}
		edgeElems = append(edgeElems, el)
		pathElems[i] = el
		temp.Elements = append(temp.Elements, el)
	}

	// Attach edge labels to their connector, or to the nearest one when the
	// diagram does not name it.
	for _, lb := range edgeLabels {
		txt := strings.TrimSpace(lb.Text)
		if txt == "" {
			continue
		}
		lx := lb.X + lb.W*0.5
		ly := lb.Y + lb.H*0.5
		var bestEdge *whiteboard.Element
		if lb.Path > 0 {
			bestEdge = pathElems[lb.Path-1]
		}
		bestDist := float32(72)
		for _, edge := range edgeElems {
			if lb.Path > 0 || edge.Text != "" {
				continue
			}
			eb := whiteboard.ElementBounds(edge)
			ex, ey := eb.Center()
			if d := float32(math.Hypot(float64(lx-ex), float64(ly-ey))); d < bestDist {
				bestDist = d
				bestEdge = edge
			}
		}
		if bestEdge != nil {
			bestEdge.Text = txt
		} else {
			tEl := whiteboard.NewElement(whiteboard.KindText, lb.X, lb.Y, max(40, lb.W+12), max(24, lb.H+6))
			tEl.Text = txt
			tEl.FontSize = max(12, lb.Size)
			temp.Elements = append(temp.Elements, tEl)
		}
	}

	whiteboard.UpdateBindings(temp)
	bounds := whiteboard.SceneBounds(temp)
	bx, by := bounds.Center()
	dx, dy := cx-bx, cy-by
	for _, el := range temp.Elements {
		el.X += dx
		el.Y += dy
	}
	whiteboard.UpdateBindings(temp)
	return temp.Elements, nil
}

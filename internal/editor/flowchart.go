package editor

import (
	"time"

	"github.com/Ciao1019/ArcMD/internal/mermaid"
	"github.com/Ciao1019/ArcMD/internal/pdf"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// DiagramStyle colors Mermaid flowcharts: neutral cards and edges, and one tone
// for each top-level subgraph in turn.
type DiagramStyle struct {
	Card, CardLine, CardShadow style.Color
	Edge                       style.Color
	Tones                      [mermaid.FlowTones]DiagramTone
}

// DiagramTone is a light fill, the line around cards on it, and the color of
// the title.
type DiagramTone struct{ Fill, Line, Ink style.Color }

func (d *DiagramStyle) fillDefaults(p *Page, t *ui.Theme) {
	set := func(c *style.Color, v style.Color) {
		if *c == (style.Color{}) {
			*c = v
		}
	}
	set(&d.Card, p.Popover)
	set(&d.CardLine, p.MathBorder)
	set(&d.CardShadow, p.MathShadow.Alpha(.5))
	set(&d.Edge, p.Caption.Mix(t.Background, .25))
	hues := [mermaid.FlowTones]style.Color{t.Accent, p.Callouts["purple"].Icon, t.Success, t.Warning, p.Callouts["green"].Icon, t.TextMuted}
	for i := range d.Tones {
		set(&d.Tones[i].Fill, t.Background.Mix(hues[i], .07))
		set(&d.Tones[i].Line, t.Background.Mix(hues[i], .35))
		set(&d.Tones[i].Ink, hues[i])
	}
}

func flowInk(ink mermaid.Ink, t *ui.Theme, pg *Page) style.Color {
	d := &pg.Diagram
	var tone DiagramTone
	if ink.Tone > 0 {
		tone = d.Tones[(int(ink.Tone)-1)%len(d.Tones)]
	}
	switch ink.Kind {
	case mermaid.InkPaper:
		return t.Background
	case mermaid.InkText:
		return t.Text
	case mermaid.InkMuted:
		return pg.Caption
	case mermaid.InkEdge:
		return d.Edge
	case mermaid.InkCard:
		return d.Card
	case mermaid.InkCardLine:
		return d.CardLine
	case mermaid.InkToneFill:
		return tone.Fill
	case mermaid.InkToneLine:
		return tone.Line
	case mermaid.InkToneText:
		return tone.Ink
	}
	return style.Color{}
}

// flowFocus emphasizes a node of a flowchart with its edges and neighbours. The
// rest fades by amount, from 0 to 1.
type flowFocus struct {
	node   int // 1-based shape index
	amount float32
}

// flowHover animates the focus of the flowchart under the pointer.
type flowHover struct {
	block  string // the diagram's block
	node   int
	linear float32 // progress before easing
	at     time.Time
	moving bool
}

const flowHoverFade = 140 * time.Millisecond

// step moves the focus of a block's diagram towards the node under the pointer,
// or away when node is 0. It reports whether another frame is needed.
func (h *flowHover) step(now time.Time, block string, node int, still bool) (focus flowFocus, more bool) {
	if h.block != block {
		if node == 0 {
			return flowFocus{}, false
		}
		*h = flowHover{block: block}
	}
	target := float32(0)
	if node > 0 {
		h.node, target = node, 1
	}
	delta := float32(0)
	if h.moving {
		delta = float32(now.Sub(h.at)) / float32(flowHoverFade)
	}
	if still {
		delta = 1
	}
	if h.linear < target {
		h.linear = min(target, h.linear+delta)
	} else {
		h.linear = max(target, h.linear-delta)
	}
	h.at, h.moving = now, h.linear != target
	if h.linear == 0 && !h.moving {
		h.node = 0
	}
	return flowFocus{h.node, easeOut(h.linear)}, h.moving
}

// PaintFlowchart draws a flowchart with the shared label cache, for views
// outside an editor.
func PaintFlowchart(p *ui.Painter, diag *mermaid.Diagram, ox, oy float32, t *ui.Theme, pg *Page) {
	paintFlowchartOps(p, diag, ox, oy, t, pg, flowFocus{})
	for i := range diag.Labels {
		lb := &diag.Labels[i]
		PaintMermaidLabel(p, *lb, ox, oy, flowInk(lb.Ink, t, pg), t.Danger)
	}
}

func (e *Editor) paintFlowchart(p *ui.Painter, diag *mermaid.Diagram, ox, oy float32, t *ui.Theme, focus flowFocus) {
	paintFlowchartOps(p, diag, ox, oy, t, &e.page, focus)
	near := flowNeighbours(diag, focus.node)
	for i := range diag.Labels {
		lb := &diag.Labels[i]
		ml := e.mermaidLabelLayout(lb.Text, lb.Size, lb.Bold, lb.Align, max(8, lb.W))
		paintMermaidLabelLayout(p, ml, ox+lb.X, oy+lb.Y, lb.H, flowLabelInk(diag, lb, t, &e.page, focus, near), t.Danger, e.glyphs)
	}
}

func paintFlowchartOps(p *ui.Painter, diag *mermaid.Diagram, ox, oy float32, t *ui.Theme, pg *Page, focus flowFocus) {
	paint := func(op *mermaid.DrawOp, recolor func(style.Color) style.Color) {
		fill, stroke := recolor(flowInk(op.Fill, t, pg)), recolor(flowInk(op.Stroke, t, pg))
		if op.Path > 0 && op.Fill.Kind == mermaid.InkPaper {
			// A hollow marker shows the paper, whatever color its line takes.
			fill = flowInk(op.Fill, t, pg)
		}
		width := op.Width
		if focus.node > 0 && op.Shape == focus.node && width > 0 {
			stroke = stroke.Mix(t.Accent, focus.amount)
			width += 0.5 * focus.amount
		}
		if op.Verbs == nil {
			r := ui.Rect{X: ox + op.X, Y: oy + op.Y, W: op.W, H: op.H}
			if op.Shadow && fill.A == 255 {
				p.Shadow(r, op.Radius, 0, 1, 3, 0, pg.Diagram.CardShadow)
			}
			p.Fill(r, fill, op.Radius)
			if width > 0 && stroke.A > 0 {
				p.Border(r, stroke, width, op.Radius)
			}
			return
		}
		var path ui.Path
		path.Join(ui.RoundJoin)
		for _, v := range op.Verbs {
			switch v.Op {
			case 'M':
				path.MoveTo(ox+v.P[0][0], oy+v.P[0][1])
			case 'L':
				path.LineTo(ox+v.P[0][0], oy+v.P[0][1])
			case 'C':
				path.CubeTo(ox+v.P[0][0], oy+v.P[0][1], ox+v.P[1][0], oy+v.P[1][1], ox+v.P[2][0], oy+v.P[2][1])
			case 'Z':
				path.Close()
			}
		}
		if fill.A > 0 {
			p.FillPath(&path, fill)
		}
		if width > 0 && stroke.A > 0 {
			p.StrokePath(&path, width, stroke)
		}
	}
	keep := func(c style.Color) style.Color { return c }
	if focus.node == 0 || focus.amount <= 0 {
		for i := range diag.Ops {
			if !diag.Ops[i].Repeat {
				paint(&diag.Ops[i], keep)
			}
		}
		return
	}

	// Lines fade towards the paper rather than to transparent, because edges
	// that run on together would add up. The emphasized ones go on top.
	near := flowNeighbours(diag, focus.node)
	accent := func(c style.Color) style.Color {
		if c.A == 0 {
			return c
		}
		return c.Mix(t.Accent, focus.amount)
	}
	faint := func(c style.Color) style.Color {
		if c.A == 0 {
			return c
		}
		return c.Mix(t.Background, .8*focus.amount)
	}
	fade := func(c style.Color) style.Color { return c.Alpha(1 - .62*focus.amount) }
	for i := range diag.Ops {
		if op := &diag.Ops[i]; op.Path > 0 && !op.Repeat || op.Shape > 0 && diag.Shapes[op.Shape-1].Role == mermaid.RoleSubgraph {
			if op.Path > 0 {
				paint(op, faint)
			} else {
				paint(op, keep)
			}
		}
	}
	for i := range diag.Ops {
		if op := &diag.Ops[i]; op.Path > 0 && flowTouches(diag, op.Path, focus.node) {
			paint(op, accent)
		}
	}
	for i := range diag.Ops {
		if op := &diag.Ops[i]; op.Shape > 0 && diag.Shapes[op.Shape-1].Role != mermaid.RoleSubgraph {
			if near[op.Shape] {
				paint(op, keep)
			} else {
				paint(op, fade)
			}
		}
	}
}

func flowTouches(diag *mermaid.Diagram, path, node int) bool {
	p := &diag.Paths[path-1]
	return p.From == node || p.To == node
}

func flowNeighbours(diag *mermaid.Diagram, node int) map[int]bool {
	if node == 0 {
		return nil
	}
	near := map[int]bool{node: true}
	for i := range diag.Paths {
		if flowTouches(diag, i+1, node) {
			near[diag.Paths[i].From], near[diag.Paths[i].To] = true, true
		}
	}
	return near
}

// flowLabelInk is the color of a flowchart label under focus. near holds the
// focused node and its neighbours.
func flowLabelInk(diag *mermaid.Diagram, lb *mermaid.LabelOp, t *ui.Theme, pg *Page, focus flowFocus, near map[int]bool) style.Color {
	ink := flowInk(lb.Ink, t, pg)
	switch {
	case focus.node == 0 || focus.amount <= 0 || lb.Role == mermaid.RoleSubgraph:
		return ink
	case lb.Path > 0 && flowTouches(diag, lb.Path, focus.node):
		return ink.Mix(t.Accent, focus.amount)
	case lb.Shape > 0 && near[lb.Shape]:
		return ink
	}
	return ink.Alpha(1 - .62*focus.amount)
}

// exportFlowchart writes a flowchart without its labels to a PDF page. px and py
// place diagram coordinates on it, and sc scales lengths.
func exportFlowchart(vp *pdf.VectorPage, diag *mermaid.Diagram, px, py func(float32) float64, sc float64, t *ui.Theme, pg *Page) {
	for i := range diag.Ops {
		op := &diag.Ops[i]
		if op.Repeat {
			continue
		}
		fill, stroke := pdfRGBA(flowInk(op.Fill, t, pg)), pdfRGBA(flowInk(op.Stroke, t, pg))
		width := float64(op.Width) * sc
		if op.Verbs == nil {
			x, y := px(op.X), py(op.Y)
			w, h, radius := px(op.X+op.W)-x, py(op.Y+op.H)-y, float64(op.Radius)*sc
			vp.FillRect(x, y, w, h, radius, fill)
			if width > 0 {
				vp.StrokeRect(x, y, w, h, radius, width, stroke, false)
			}
			continue
		}
		segs := make([]pdf.PathSegment, 0, len(op.Verbs))
		for _, v := range op.Verbs {
			seg := pdf.PathSegment{X0: px(v.P[0][0]), Y0: py(v.P[0][1])}
			switch v.Op {
			case 'L':
				seg.Op = 1
			case 'C':
				seg.Op = 3
				seg.X1, seg.Y1, seg.X2, seg.Y2 = px(v.P[1][0]), py(v.P[1][1]), px(v.P[2][0]), py(v.P[2][1])
			case 'Z':
				seg = pdf.PathSegment{Op: 4}
			}
			segs = append(segs, seg)
		}
		vp.DrawPath(segs, fill, stroke, width, false)
	}
}

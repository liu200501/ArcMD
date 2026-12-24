package app

import (
	"github.com/Ciao1019/ArcMD/internal/spacegit"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	gitRailLeftPad  float32 = 12
	gitRailStep     float32 = 12
	gitRailMaxLanes int     = 8
)

func gitRailWidth(maxLane int) float32 {
	lanes := maxLane + 1
	if lanes < 2 {
		lanes = 2
	}
	if lanes > gitRailMaxLanes {
		lanes = gitRailMaxLanes
	}
	return gitRailLeftPad*2 + float32(lanes-1)*gitRailStep
}

func gitLaneX(lane int) float32 {
	if lane < 0 {
		lane = 0
	}
	if lane >= gitRailMaxLanes {
		lane = gitRailMaxLanes - 1
	}
	return gitRailLeftPad + float32(lane)*gitRailStep
}

// paintGitRailPassThrough draws continuous vertical rail lines across non-node
// gap rows (such as Activity date headings or expanded Checkpoint details) so
// branch rails never break between commits.
// beforeRow is the commit row index immediately following this gap (or len(tl.Nodes)
// when positioned below HEAD).
func paintGitRailPassThrough(
	p *ui.Painter,
	r ui.Rect,
	tl spacegit.Timeline,
	beforeRow int,
	pal gitPanelPalette,
	anim gitAnimState,
	activityMode bool,
	hasPendingBelow bool,
	waveT float32,
) {
	topY := r.Y
	botY := r.Y + r.H

	rowWave := float32(0)
	if anim.phase == gitAnimMergedWave && waveT > 0 && len(tl.Nodes) > 0 {
		norm := float32(len(tl.Nodes)-beforeRow) / float32(max(1, len(tl.Nodes)-1))
		local := waveT*1.35 - norm*0.35
		if local < 0 {
			local = 0
		}
		if local > 1 {
			local = 1
		}
		rowWave = local
	}

	// Pass 1: Inactive / side branch pass-through verticals.
	for _, edge := range tl.Edges {
		if edge.Active || !(edge.FromRow < beforeRow && edge.ToRow >= beforeRow) {
			continue
		}
		col := pal.railInactive
		if activityMode && edge.ColorIdx > 0 {
			col = pal.railBranches[edge.ColorIdx%len(pal.railBranches)].Alpha(0.75)
		}
		lane := edge.FromLane
		if edge.ToLane > edge.FromLane {
			lane = edge.ToLane
		}
		x := r.X + gitLaneX(lane)
		p.Line(x, topY, x, botY, 1.5, col)
	}

	// Pass 2: Active Lane 0 pass-through vertical.
	for _, edge := range tl.Edges {
		if !edge.Active || !(edge.FromRow < beforeRow && edge.ToRow >= beforeRow) {
			continue
		}
		x := r.X + gitLaneX(0)
		p.Line(x, topY, x, botY, 2.0, pal.railActive)
		if rowWave > 0 {
			seg := (&ui.Path{}).MoveTo(x, topY).LineTo(x, botY)
			if rowWave < 1 {
				seg.Trim(0, rowWave)
			}
			p.StrokePath(seg, 2.25, pal.merged)
		}
	}

	// If this gap sits below HEAD while a pending row exists below, continue the dashed connector.
	if beforeRow == len(tl.Nodes) && hasPendingBelow && len(tl.Nodes) > 0 {
		x0 := r.X + gitLaneX(0)
		seg := (&ui.Path{}).MoveTo(x0, topY).LineTo(x0, botY)
		connCol := pal.railActive
		dashed := true
		switch anim.phase {
		case gitAnimConflict:
			connCol = pal.conflict
		case gitAnimReady:
			connCol = pal.ready
		case gitAnimMergedWave:
			connCol = pal.merged
			dashed = false
		}
		if dashed {
			seg.Dash(0, 4, 3.5)
		}
		p.StrokePath(seg, 2.0, connCol)
	}
}

// paintGitRailRow draws the exact vector branch/merge rail segment for a single
// timeline row so that curves align pixel-perfectly inside ScrollView regardless
// of scroll offset or variable row heights.
func paintGitRailRow(
	p *ui.Painter,
	r ui.Rect,
	tl spacegit.Timeline,
	row int,
	node spacegit.CommitNode,
	pal gitPanelPalette,
	anim gitAnimState,
	activityMode bool,
	hasPendingBelow bool,
	waveT float32,
	spinAngle float32,
) {
	if row < 0 || row >= len(tl.Nodes) {
		return
	}
	cy := r.Y + r.H/2
	if activityMode {
		// Align the node dot with the first headline line rather than vertical center of tall cards.
		cy = r.Y + 19
	}
	topY := r.Y
	botY := r.Y + r.H

	isWave := anim.phase == gitAnimMergedWave && waveT > 0 && node.OnActiveBranch
	rowWave := float32(0)
	if isWave && len(tl.Nodes) > 0 {
		norm := float32(len(tl.Nodes)-1-row) / float32(max(1, len(tl.Nodes)-1))
		local := waveT*1.35 - norm*0.35
		if local < 0 {
			local = 0
		}
		if local > 1 {
			local = 1
		}
		rowWave = local
	}

	// Pass 1: Inactive / side edges first so active Lane 0 always renders cleanly on top.
	for _, edge := range tl.Edges {
		if edge.Active {
			continue
		}
		col := pal.railInactive
		if activityMode && edge.ColorIdx > 0 {
			col = pal.railBranches[edge.ColorIdx%len(pal.railBranches)].Alpha(0.75)
		}
		strokeRailSegmentForRow(p, r.X, topY, cy, botY, row, edge, col, 1.5, false, 0)
	}

	// Pass 2: Active Lane 0 edges.
	for _, edge := range tl.Edges {
		if !edge.Active {
			continue
		}
		col := pal.railActive
		strokeRailSegmentForRow(p, r.X, topY, cy, botY, row, edge, col, 2.0, false, 0)
		if rowWave > 0 {
			strokeRailSegmentForRow(p, r.X, topY, cy, botY, row, edge, pal.merged, 2.25, false, rowWave)
		}
	}

	// Connector from HEAD down to an active pending row (commit/merge/conflict/ready).
	if node.IsHead && hasPendingBelow {
		x0 := r.X + gitLaneX(0)
		seg := (&ui.Path{}).MoveTo(x0, cy).LineTo(x0, botY)
		connCol := pal.railActive
		dashed := false
		switch anim.phase {
		case gitAnimConflict:
			connCol = pal.conflict
			dashed = true
		case gitAnimReady:
			connCol = pal.ready
			dashed = true
		case gitAnimCommitting, gitAnimPushing, gitAnimPulling, gitAnimResolving:
			connCol = pal.railActive
			dashed = true
		case gitAnimMergedWave:
			connCol = pal.merged
		}
		if dashed {
			seg.Dash(0, 4, 3.5)
		}
		p.StrokePath(seg, 2.0, connCol)
		if anim.phase == gitAnimMergedWave && waveT > 0 {
			trimSeg := (&ui.Path{}).MoveTo(x0, cy).LineTo(x0, botY).Trim(0, waveT)
			p.StrokePath(trimSeg, 2.4, pal.merged)
		}
	}

	// Pass 3: Node glyph.
	nx := r.X + gitLaneX(node.Lane)
	switch {
	case node.IsHead && anim.phase == gitAnimMergedWave:
		haloR := 8.5 + 3.0*(1-waveT)
		p.FillPath((&ui.Path{}).Circle(nx, cy, haloR), pal.merged.Alpha(0.28*(1-0.35*waveT)))
		p.FillPath((&ui.Path{}).Circle(nx, cy, 4.6), pal.merged)
	case node.IsHead && anim.busy() && !hasPendingBelow:
		paintSpinnerRing(p, nx, cy, 5.2, spinAngle, pal.railActive)
	case node.IsHead:
		p.FillPath((&ui.Path{}).Circle(nx, cy, 7.2), pal.railActiveHalo)
		p.FillPath((&ui.Path{}).Circle(nx, cy, 4.3), pal.railActive)
	case node.OnActiveBranch:
		dotCol := pal.railActive
		if rowWave > 0.3 {
			dotCol = pal.merged
			p.FillPath((&ui.Path{}).Circle(nx, cy, 6.2), pal.merged.Alpha(0.20*rowWave))
		}
		p.FillPath((&ui.Path{}).Circle(nx, cy, 3.4), dotCol)
	case node.IsStoppedTip:
		p.FillPath((&ui.Path{}).Circle(nx, cy, 4.0), pal.cardBg)
		p.StrokePath((&ui.Path{}).Circle(nx, cy, 3.5), 1.6, pal.railInactive)
	default:
		col := pal.railInactive
		if activityMode && node.Lane > 0 {
			col = pal.railBranches[node.Lane%len(pal.railBranches)]
		}
		p.FillPath((&ui.Path{}).Circle(nx, cy, 3.0), col)
	}
}

func strokeRailSegmentForRow(
	p *ui.Painter,
	originX, topY, cy, botY float32,
	row int,
	edge spacegit.GraphEdge,
	col s.Color,
	width float32,
	dashed bool,
	trimTo float32,
) {
	if row < edge.FromRow || row > edge.ToRow {
		return
	}
	path := &ui.Path{}
	path.Cap(ui.RoundCap)

	xFrom := originX + gitLaneX(edge.FromLane)
	xTo := originX + gitLaneX(edge.ToLane)

	switch {
	case row > edge.FromRow && row < edge.ToRow:
		x := xFrom
		if edge.ToLane > edge.FromLane {
			x = xTo
		}
		path.MoveTo(x, topY).LineTo(x, botY)
	case row == edge.FromRow && row < edge.ToRow:
		if edge.FromLane < edge.ToLane {
			midY := cy + (botY-cy)*0.55
			path.MoveTo(xFrom, cy).CubeTo(xFrom, midY, xTo, midY, xTo, botY)
		} else {
			path.MoveTo(xFrom, cy).LineTo(xFrom, botY)
		}
	case row == edge.ToRow && row > edge.FromRow:
		if edge.FromLane == edge.ToLane {
			path.MoveTo(xTo, topY).LineTo(xTo, cy)
		} else if edge.ToLane < edge.FromLane {
			midY := topY + (cy-topY)*0.55
			path.MoveTo(xFrom, topY).CubeTo(xFrom, midY, xTo, midY, xTo, cy)
		} else {
			path.MoveTo(xTo, topY).LineTo(xTo, cy)
		}
	default:
		return
	}

	if dashed {
		path.Dash(0, 4, 3.5)
	}
	if trimTo > 0 && trimTo < 1 {
		path.Trim(0, trimTo)
	}
	p.StrokePath(path, width, col)
}

// paintGitPendingRailRow draws the rail segment & semantic status glyph for the
// synthetic pending/uncommitted/conflict/ready row at the bottom of the timeline.
func paintGitPendingRailRow(
	p *ui.Painter,
	r ui.Rect,
	hasHistory bool,
	pal gitPanelPalette,
	anim gitAnimState,
	spinAngle float32,
	conflictCount int,
) {
	nx := r.X + gitLaneX(0)
	cy := r.Y + 19
	if hasHistory {
		conn := (&ui.Path{}).MoveTo(nx, r.Y).LineTo(nx, cy)
		connCol := pal.railActive
		switch anim.phase {
		case gitAnimConflict:
			connCol = pal.conflict
			conn.Dash(0, 4, 3.5)
		case gitAnimReady:
			connCol = pal.ready
			conn.Dash(0, 4, 3.5)
		case gitAnimMergedWave:
			connCol = pal.merged
		default:
			conn.Dash(0, 3.5, 3.5)
		}
		p.StrokePath(conn, 2.0, connCol)
	}

	switch {
	case anim.busy():
		paintSpinnerRing(p, nx, cy, 5.8, spinAngle, pal.railActive)
	case anim.phase == gitAnimConflict || conflictCount > 0:
		p.FillPath((&ui.Path{}).Circle(nx, cy, 8.2), pal.conflict.Alpha(0.22))
		p.FillPath((&ui.Path{}).Circle(nx, cy, 5.8), pal.conflict)
		p.Line(nx, cy-3.0, nx, cy+0.8, 1.5, s.RGB(24, 24, 27))
		p.FillPath((&ui.Path{}).Circle(nx, cy+2.7, 0.85), s.RGB(24, 24, 27))
	case anim.phase == gitAnimReady:
		p.FillPath((&ui.Path{}).Circle(nx, cy, 8.0), pal.ready.Alpha(0.20))
		p.FillPath((&ui.Path{}).Circle(nx, cy, 5.6), pal.ready)
		ck := (&ui.Path{}).Cap(ui.RoundCap).Join(ui.RoundJoin).MoveTo(nx-2.6, cy+0.1).LineTo(nx-0.7, cy+2.1).LineTo(nx+2.8, cy-1.8)
		p.StrokePath(ck, 1.6, s.RGB(24, 24, 27))
	case anim.phase == gitAnimMergedWave:
		p.FillPath((&ui.Path{}).Circle(nx, cy, 8.6), pal.merged.Alpha(0.28))
		p.FillPath((&ui.Path{}).Circle(nx, cy, 5.0), pal.merged)
	default:
		p.FillPath((&ui.Path{}).Circle(nx, cy, 5.0), pal.cardBg)
		p.StrokePath((&ui.Path{}).Circle(nx, cy, 4.2), 1.8, pal.railActive)
		p.FillPath((&ui.Path{}).Circle(nx, cy, 1.6), pal.railActive)
	}
}

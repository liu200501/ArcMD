package app

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// gitAnimPhase tracks the 4-stage commit/merge animation inspired by ref3.
type gitAnimPhase uint8

const (
	gitAnimIdle gitAnimPhase = iota
	gitAnimCommitting
	gitAnimPushing
	gitAnimPulling
	gitAnimConflict
	gitAnimResolving
	gitAnimReady
	gitAnimMergedWave
)

const (
	gitWaveDuration     = 720 * time.Millisecond
	gitScrambleDuration = 280 * time.Millisecond
	gitPendingStepDur   = 1200 * time.Millisecond
)

// gitAnimState holds the live animation clock for the Git right drawer.
type gitAnimState struct {
	phase        gitAnimPhase
	startedAt    time.Time
	label        string
	pendingTitle string
	targetHash   string
	isMerge      bool
	resolvedCnt  int
	totalCnt     int
	// waveDoneHash marks the commit that most recently settled after a wave.
	waveDoneHash string
}

func (st *gitAnimState) busy() bool {
	return st.phase == gitAnimCommitting || st.phase == gitAnimPushing || st.phase == gitAnimPulling || st.phase == gitAnimResolving
}

func (st *gitAnimState) waveProgress(now time.Time, reduceMotion bool) float32 {
	if st.phase != gitAnimMergedWave {
		return 0
	}
	if reduceMotion {
		return 1
	}
	if st.startedAt.IsZero() {
		return 0
	}
	elapsed := now.Sub(st.startedAt)
	if elapsed <= 0 {
		return 0
	}
	if elapsed >= gitWaveDuration {
		return 1
	}
	t := float32(elapsed) / float32(gitWaveDuration)
	return easeOutCubic(t)
}

func (st *gitAnimState) scrambleProgress(now time.Time, reduceMotion bool) float32 {
	if reduceMotion || st.startedAt.IsZero() {
		return 1
	}
	elapsed := now.Sub(st.startedAt)
	if elapsed <= 0 {
		return 0
	}
	if elapsed >= gitScrambleDuration {
		return 1
	}
	return float32(elapsed) / float32(gitScrambleDuration)
}

func (st *gitAnimState) pendingProgress(now time.Time) float32 {
	if !st.busy() || st.startedAt.IsZero() {
		return 0
	}
	elapsed := now.Sub(st.startedAt)
	if elapsed <= 0 {
		return 0.08
	}
	cycle := float32(elapsed%gitPendingStepDur) / float32(gitPendingStepDur)
	// Smoothly advance up to ~0.92 and hold softly before completion.
	t := float32(elapsed) / float32(gitPendingStepDur)
	if t > 0.92 {
		return 0.84 + 0.08*float32(math.Sin(float64(cycle)*2*math.Pi))
	}
	return 0.08 + 0.84*easeOutCubic(t)
}

func (st *gitAnimState) spinAngle(now time.Time) float32 {
	if st.startedAt.IsZero() {
		return 0
	}
	sec := now.Sub(st.startedAt).Seconds()
	return float32(math.Mod(sec*2*math.Pi*1.15, 2*math.Pi))
}

func easeOutCubic(t float32) float32 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	inv := 1 - t
	return 1 - inv*inv*inv
}

// scrambleText produces a deterministic scramble-to-settle decode animation for
// newly committed titles / short hashes (inspired by ref3).
const scrambleAlphabet = "0123456789abcdefxz"

func scrambleText(target string, progress float32) string {
	if progress >= 1 || target == "" {
		return target
	}
	if progress < 0 {
		progress = 0
	}
	rs := []rune(target)
	n := len(rs)
	locked := int(float32(n) * progress)
	out := make([]rune, n)
	for i, r := range rs {
		if i < locked || r == ' ' || r == '\t' || r == '-' || r == '/' || r > 127 {
			out[i] = r
			continue
		}
		idx := (i*7 + int(progress*31)) % len(scrambleAlphabet)
		out[i] = rune(scrambleAlphabet[idx])
	}
	return string(out)
}

// diffSquareCounts divides 5 indicator blocks proportionally between added and
// removed line counts, matching the ref3 diff summary capsule.
func diffSquareCounts(added, removed int) (addSq, delSq, emptySq int) {
	total := added + removed
	if total <= 0 {
		return 0, 0, 5
	}
	addSq = int(math.Round(float64(added) / float64(total) * 5))
	delSq = int(math.Round(float64(removed) / float64(total) * 5))
	if added > 0 && addSq == 0 {
		addSq = 1
	}
	if removed > 0 && delSq == 0 {
		delSq = 1
	}
	for addSq+delSq > 5 {
		if addSq >= delSq && addSq > 1 {
			addSq--
		} else if delSq > 1 {
			delSq--
		} else {
			break
		}
	}
	emptySq = 5 - addSq - delSq
	if emptySq < 0 {
		emptySq = 0
	}
	return addSq, delSq, emptySq
}

// paintDiffSquares draws the 5 compact rounded squares in the ref3 diff pill.
func paintDiffSquares(p *ui.Painter, x, cy float32, added, removed int, pal gitPanelPalette) {
	const (
		sqSize float32 = 6.5
		sqGap  float32 = 2.0
		sqRad  float32 = 1.6
	)
	addSq, delSq, _ := diffSquareCounts(added, removed)
	y := cy - sqSize/2
	for i := 0; i < 5; i++ {
		col := pal.sqEmpty
		if i < addSq {
			col = pal.sqAdd
		} else if i < addSq+delSq {
			col = pal.sqDel
		}
		p.Fill(ui.Rect{X: x + float32(i)*(sqSize+sqGap), Y: y, W: sqSize, H: sqSize}, col, sqRad)
	}
}

func diffSquaresWidth() float32 {
	return 5*6.5 + 4*2.0
}

// paintSpinnerRing draws a crisp circular progress arc.
func paintSpinnerRing(p *ui.Painter, cx, cy, radius, startAngle float32, col s.Color) {
	// Background track ring.
	p.StrokePath((&ui.Path{}).Circle(cx, cy, radius), 1.6, col.Alpha(0.24))
	// Active rotating arc (~240 degrees).
	arc := &ui.Path{}
	arc.Cap(ui.RoundCap)
	const steps = 16
	const sweep = float32(1.35 * math.Pi)
	for i := 0; i <= steps; i++ {
		a := startAngle + sweep*float32(i)/float32(steps)
		px := cx + radius*float32(math.Cos(float64(a)))
		py := cy + radius*float32(math.Sin(float64(a)))
		if i == 0 {
			arc.MoveTo(px, py)
		} else {
			arc.LineTo(px, py)
		}
	}
	p.StrokePath(arc, 1.8, col)
}

// paintRowProgressBar draws the 2 DIP progress sweep along the bottom edge of a pending row.
func paintRowProgressBar(p *ui.Painter, r ui.Rect, progress float32, col s.Color) {
	if progress <= 0 {
		return
	}
	if progress > 1 {
		progress = 1
	}
	barH := float32(2)
	y := r.Y + r.H - barH
	p.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: barH}, col.Alpha(0.16), 1)
	w := r.W * progress
	p.Fill(ui.Rect{X: r.X, Y: y, W: w, H: barH}, col, 1)
}

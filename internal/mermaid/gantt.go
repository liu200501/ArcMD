package mermaid

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// ganttNow supplies the current date for todayMarker; overridden in tests for determinism.
var ganttNow = time.Now

type ganttSection struct {
	name  string
	tone  uint8
	tasks []*ganttTask
}

type ganttTask struct {
	name       string
	id         string
	sectionIdx int
	lineNo     int
	done       bool
	active     bool
	crit       bool
	milestone  bool
	vert       bool
	hasStart   bool
	start      time.Time
	afterIDs   []string
	hasEnd     bool
	end        time.Time
	untilID    string
	hasDur     bool
	dayBased   bool // true for day/week durations (including fractional like 0.5d, 1.5d)
	durMonths  int
	durDays    int           // > 0 for whole day/week durations (exclude-aware)
	durExact   time.Duration // exact duration for h/m/s or fractional days
	durLabel   string
	prev       *ganttTask
	resolved   bool
	resolving  bool
}

type ganttExcludes struct {
	weekdays [7]bool
	dates    map[string]bool // "2006-01-02"
}

func (ex *ganttExcludes) isExcluded(t time.Time) bool {
	if ex.weekdays[t.Weekday()] {
		return true
	}
	if len(ex.dates) > 0 && ex.dates[t.Format("2006-01-02")] {
		return true
	}
	return false
}

func (ex *ganttExcludes) hasAny() bool {
	for _, w := range ex.weekdays {
		if w {
			return true
		}
	}
	return len(ex.dates) > 0
}

func (ex *ganttExcludes) nextWorkingDay(t time.Time) time.Time {
	if !ex.hasAny() || !ex.isExcluded(t) {
		return t
	}
	// Advancing past an excluded day resumes at 00:00 of the next working day.
	cur := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	for range 366 {
		if !ex.isExcluded(cur) {
			return cur
		}
		cur = cur.AddDate(0, 0, 1)
	}
	return t
}

func (ex *ganttExcludes) addWorkingDays(start time.Time, days int) time.Time {
	if days <= 0 {
		return start
	}
	if !ex.hasAny() || days > 36500 {
		return start.AddDate(0, 0, days)
	}
	return ex.addWorkingDuration(start, time.Duration(days)*24*time.Hour)
}

func (ex *ganttExcludes) addWorkingDuration(start time.Time, dur time.Duration) time.Time {
	if dur <= 0 {
		return start
	}
	if !ex.hasAny() {
		return start.Add(dur)
	}
	cur := ex.nextWorkingDay(start)
	rem := dur
	maxSteps := int(dur/(24*time.Hour))*8 + 370
	for range maxSteps {
		if ex.isExcluded(cur) {
			next := ex.nextWorkingDay(cur)
			if ex.isExcluded(next) {
				return start.Add(dur)
			}
			cur = next
		}
		nextMidnight := time.Date(cur.Year(), cur.Month(), cur.Day()+1, 0, 0, 0, 0, cur.Location())
		avail := nextMidnight.Sub(cur)
		if avail <= 0 {
			cur = cur.AddDate(0, 0, 1)
			continue
		}
		if rem <= avail {
			return cur.Add(rem)
		}
		rem -= avail
		cur = nextMidnight
	}
	return start.Add(dur)
}

const (
	ganttPadX       float32 = 24
	ganttPadY       float32 = 22
	ganttTitleSize  float32 = 15
	ganttSecSize    float32 = 11.5
	ganttTaskSize   float32 = 12
	ganttAxisSize   float32 = 11
	ganttBarLabelSz float32 = 10.5
	ganttAxisH      float32 = 28
	ganttSecH       float32 = 28
	ganttRowH       float32 = 34
	ganttBarH       float32 = 20
	ganttMaxLeftW   float32 = 220
	ganttMinChartW  float32 = 460
	ganttMaxChartW  float32 = 620
)

func layoutGantt(cleanLines []string, lineNos []int, fmTitle string, measure MeasureFunc) (Diagram, error) {
	if len(cleanLines) < 2 {
		return Diagram{}, errors.New("gantt diagram has no tasks")
	}

	title := strings.TrimSpace(fmTitle)
	dateFmt := "YYYY-MM-DD"
	axisFmt := ""
	showToday := true
	inclusiveEndDates := false
	excludes := ganttExcludes{dates: make(map[string]bool)}

	var sections []*ganttSection
	var allTasks []*ganttTask
	taskByID := make(map[string]*ganttTask)

	ensureSection := func(name string) *ganttSection {
		s := &ganttSection{name: name}
		sections = append(sections, s)
		return s
	}

	for i, raw := range cleanLines[1:] {
		lineNo := i + 2
		if i+1 < len(lineNos) {
			lineNo = lineNos[i+1]
		}
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		lower := strings.ToLower(t)
		switch {
		case strings.HasPrefix(lower, "acctitle") || strings.HasPrefix(lower, "accdescr") ||
			strings.HasPrefix(lower, "click ") || strings.HasPrefix(lower, "weekday ") ||
			strings.HasPrefix(lower, "tickinterval ") || strings.HasPrefix(lower, "includes "):
			continue
		case strings.HasPrefix(lower, "title") && (len(t) == 5 || t[5] == ' ' || t[5] == '\t'):
			if cand := unquoteMermaidText(t[5:]); cand != "" {
				title = cand
			}
			continue
		case strings.HasPrefix(lower, "dateformat") && (len(t) == 10 || t[10] == ' ' || t[10] == '\t'):
			if f := strings.TrimSpace(t[10:]); f != "" {
				dateFmt = f
			}
			continue
		case strings.HasPrefix(lower, "axisformat") && (len(t) == 10 || t[10] == ' ' || t[10] == '\t'):
			axisFmt = strings.TrimSpace(t[10:])
			continue
		case strings.HasPrefix(lower, "todaymarker") && (len(t) == 11 || t[11] == ' ' || t[11] == '\t'):
			if strings.EqualFold(strings.TrimSpace(t[11:]), "off") {
				showToday = false
			}
			continue
		case strings.HasPrefix(lower, "excludes") && (len(t) == 8 || t[8] == ' ' || t[8] == '\t'):
			parseGanttExcludes(t[8:], dateFmt, &excludes)
			continue
		case lower == "inclusiveenddates":
			inclusiveEndDates = true
			continue
		case strings.HasPrefix(lower, "section") && (len(t) == 7 || t[7] == ' ' || t[7] == '\t'):
			ensureSection(strings.TrimSpace(t[7:]))
			continue
		}

		// Task line: "Task name : meta1, meta2, ..."
		colon := strings.IndexByte(t, ':')
		if colon < 0 {
			return Diagram{}, fmt.Errorf("line %d: expected \"task : schedule\"", lineNo)
		}
		taskName := strings.TrimSpace(t[:colon])
		metaStr := strings.TrimSpace(t[colon+1:])
		if taskName == "" {
			return Diagram{}, fmt.Errorf("line %d: task name must not be empty", lineNo)
		}
		if len(sections) == 0 {
			ensureSection("")
		}
		secIdx := len(sections) - 1
		tk, err := parseGanttTaskMeta(taskName, metaStr, dateFmt, secIdx, lineNo)
		if err != nil {
			return Diagram{}, fmt.Errorf("line %d: %w", lineNo, err)
		}
		if tk.id != "" {
			taskByID[tk.id] = tk
		}
		sections[secIdx].tasks = append(sections[secIdx].tasks, tk)
		allTasks = append(allTasks, tk)
	}

	if len(allTasks) == 0 {
		return Diagram{}, errors.New("gantt diagram has no tasks")
	}

	// Remove empty trailing/leading sections that had no tasks.
	var nonEmpty []*ganttSection
	for _, s := range sections {
		if len(s.tasks) > 0 {
			nonEmpty = append(nonEmpty, s)
		}
	}
	sections = nonEmpty
	for i, s := range sections {
		s.tone = chartToneAt(i)
	}

	// Record each task's preceding task so forward `after` references resolve
	// implicit sequential chains accurately regardless of declaration order.
	for i := 1; i < len(allTasks); i++ {
		allTasks[i].prev = allTasks[i-1]
	}

	// Resolve task start and end times (supporting `after`, `until`, implicit chaining, and excludes).
	defaultEpoch := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, tk := range allTasks {
		if tk.hasStart {
			defaultEpoch = tk.start
			break
		}
	}

	var resolveTask func(tk *ganttTask) error
	resolveTask = func(tk *ganttTask) error {
		if tk.resolved {
			return nil
		}
		if tk.resolving {
			return fmt.Errorf("line %d: cyclic task dependency on %q", tk.lineNo, tk.name)
		}
		tk.resolving = true
		defer func() { tk.resolving = false }()

		// 1. Resolve start time.
		switch {
		case tk.hasStart:
			if tk.dayBased && excludes.hasAny() {
				tk.start = excludes.nextWorkingDay(tk.start)
			}
		case len(tk.afterIDs) > 0:
			var latest time.Time
			for idx, aid := range tk.afterIDs {
				dep, ok := taskByID[aid]
				if !ok {
					return fmt.Errorf("line %d: unknown dependency task id %q", tk.lineNo, aid)
				}
				if err := resolveTask(dep); err != nil {
					return err
				}
				if idx == 0 || dep.end.After(latest) {
					latest = dep.end
				}
			}
			tk.start = latest
			if !tk.milestone && tk.dayBased && excludes.hasAny() {
				tk.start = excludes.nextWorkingDay(tk.start)
			}
		case tk.prev != nil:
			if err := resolveTask(tk.prev); err != nil {
				return err
			}
			tk.start = tk.prev.end
			if !tk.milestone && tk.dayBased && excludes.hasAny() {
				tk.start = excludes.nextWorkingDay(tk.start)
			}
		default:
			tk.start = defaultEpoch
		}

		// 2. Resolve end time.
		switch {
		case tk.milestone || tk.vert:
			tk.end = tk.start
		case tk.hasEnd:
			if tk.end.Before(tk.start) {
				return fmt.Errorf("line %d: task %q end date precedes start date", tk.lineNo, tk.name)
			}
			if inclusiveEndDates && tk.end.Hour() == 0 && tk.end.Minute() == 0 && tk.end.Second() == 0 {
				tk.end = tk.end.AddDate(0, 0, 1)
			}
		case tk.untilID != "":
			dep, ok := taskByID[tk.untilID]
			if !ok {
				return fmt.Errorf("line %d: unknown until task id %q", tk.lineNo, tk.untilID)
			}
			if err := resolveTask(dep); err != nil {
				return err
			}
			tk.end = dep.start
			if tk.end.Before(tk.start) {
				tk.end = tk.start
			}
		case tk.hasDur:
			end := tk.start
			if tk.durMonths > 0 {
				end = addGanttMonths(end, tk.durMonths)
			}
			if tk.dayBased {
				if tk.durDays > 0 {
					end = excludes.addWorkingDays(end, tk.durDays)
				}
				if tk.durExact > 0 {
					end = excludes.addWorkingDuration(end, tk.durExact)
				}
			} else {
				if tk.durDays > 0 {
					end = excludes.addWorkingDays(end, tk.durDays)
				}
				if tk.durExact > 0 {
					end = end.Add(tk.durExact)
				}
			}
			tk.end = end
		default:
			tk.end = excludes.addWorkingDays(tk.start, 1)
			tk.durLabel = "1d"
		}

		tk.resolved = true
		return nil
	}

	for _, tk := range allTasks {
		if err := resolveTask(tk); err != nil {
			return Diagram{}, err
		}
	}

	// Determine timeline date bounds [minTime, maxTime].
	minTime := allTasks[0].start
	maxTime := allTasks[0].end
	for _, tk := range allTasks[1:] {
		if tk.start.Before(minTime) {
			minTime = tk.start
		}
		if tk.end.After(maxTime) {
			maxTime = tk.end
		}
	}
	span := maxTime.Sub(minTime)
	if span <= 0 {
		span = 24 * time.Hour
		maxTime = minTime.Add(span)
	}
	// Add a gentle right-side breathing margin so trailing milestone markers & labels fit inside the frame.
	padDur := max(12*time.Hour, span/20)
	if span < 4*24*time.Hour {
		padDur = 6 * time.Hour
	}
	viewStart := minTime
	viewEnd := maxTime.Add(padDur)
	viewSpan := viewEnd.Sub(viewStart)

	// Measure left task column width (table layout).
	var maxLeftTextW float32 = 100
	showSectionHeaders := len(sections) > 1 || (len(sections) == 1 && sections[0].name != "")
	for _, sec := range sections {
		if sec.name != "" {
			sw, _ := measure(sec.name, ganttSecSize, true)
			maxLeftTextW = max(maxLeftTextW, sw+24)
		}
		for _, tk := range sec.tasks {
			tk.name = truncateChartText(tk.name, ganttTaskSize, ganttMaxLeftW-26, measure)
			tw, _ := measure(tk.name, ganttTaskSize, false)
			maxLeftTextW = max(maxLeftTextW, tw+26)
		}
	}
	leftW := min(ganttMaxLeftW, max(float32(130), maxLeftTextW))
	chartW := clamp32(float32(span.Hours()/24)*28, ganttMinChartW, ganttMaxChartW)

	var titleW, titleH float32
	if title != "" {
		titleW, titleH = measure(title, ganttTitleSize, true)
	}
	frameW := max(leftW+chartW, titleW)
	chartW = frameW - leftW
	totalW := frameW + 2*ganttPadX

	topY := ganttPadY
	if title != "" {
		topY += titleH + 14
	}
	plotX := ganttPadX + leftW
	plotY := topY + ganttAxisH

	// Compute row Y positions.
	type secLayout struct {
		sec    *ganttSection
		y0, y1 float32
		rowY   []float32
	}
	curY := plotY
	secLayouts := make([]secLayout, len(sections))
	for si, sec := range sections {
		y0 := curY
		if showSectionHeaders && sec.name != "" {
			curY += ganttSecH
		}
		rowY := make([]float32, len(sec.tasks))
		for ri := range sec.tasks {
			rowY[ri] = curY
			curY += ganttRowH
		}
		secLayouts[si] = secLayout{sec: sec, y0: y0, y1: curY, rowY: rowY}
	}
	plotH := curY - plotY
	totalH := curY + ganttPadY

	xOf := func(tm time.Time) float32 {
		f := float64(tm.Sub(viewStart)) / float64(viewSpan)
		f = max(0, min(1, f))
		return plotX + float32(f)*chartW
	}

	d := Diagram{
		Kind: "gantt",
		W:    totalW,
		H:    totalH,
	}

	// Title.
	if title != "" {
		d.Labels = append(d.Labels, LabelOp{
			Text:  title,
			X:     ganttPadX,
			Y:     ganttPadY,
			W:     frameW,
			H:     titleH,
			Size:  ganttTitleSize,
			Bold:  true,
			Align: -1,
			Ink:   Ink{Kind: InkText},
		})
	}

	// 1. Axis header tint, weekend shading, vertical gridlines, and date tick labels.
	d.Ops = append(d.Ops, DrawOp{
		Verbs: roundCornersRectVerbs(ganttPadX, topY, frameW, ganttAxisH, [4]float32{8, 8, 0, 0}),
		Fill:  Ink{Kind: InkText},
		Alpha: 0.035,
	})

	// Subtle weekend columns when span is <= 60 days and weekends are excluded.
	totalDays := viewSpan.Hours() / 24
	if excludes.hasAny() && totalDays <= 62 {
		dayStart := time.Date(viewStart.Year(), viewStart.Month(), viewStart.Day(), 0, 0, 0, 0, time.UTC)
		for day := dayStart; day.Before(viewEnd); day = day.AddDate(0, 0, 1) {
			if excludes.isExcluded(day) {
				x0 := xOf(day)
				x1 := xOf(day.AddDate(0, 0, 1))
				if x1 > x0+0.5 {
					d.Ops = append(d.Ops, DrawOp{
						X:     x0,
						Y:     plotY,
						W:     x1 - x0,
						H:     plotH,
						Fill:  Ink{Kind: InkText},
						Alpha: 0.035,
					})
				}
			}
		}
	}

	// Time axis ticks.
	ticks := computeGanttTicks(viewStart, viewEnd, axisFmt)
	var lastTickRight float32 = plotX - 10
	for _, tk := range ticks {
		gx := xOf(tk.at)
		if gx > plotX+1 && gx < plotX+chartW-1 {
			d.Ops = append(d.Ops, DrawOp{
				Verbs:  lineVerbs(gx, plotY, gx, plotY+plotH),
				Stroke: Ink{Kind: InkCardLine},
				Width:  1.0,
				Alpha:  0.65,
				Dash:   true,
			})
		}
		tw, th := measure(tk.label, ganttAxisSize, false)
		lx := gx + 4
		if lx >= lastTickRight+8 && lx+tw <= plotX+chartW-2 {
			d.Labels = append(d.Labels, LabelOp{
				Text:  tk.label,
				X:     lx,
				Y:     topY + (ganttAxisH-th)/2,
				W:     tw,
				H:     th,
				Size:  ganttAxisSize,
				Align: -1,
				Ink:   Ink{Kind: InkMuted},
			})
			lastTickRight = lx + tw
		}
	}

	// 2. Section headers, row dividers, left task labels, and timeline bars.
	for si, sl := range secLayouts {
		sec := sl.sec
		if si > 0 {
			d.Ops = append(d.Ops, DrawOp{
				Verbs:  lineVerbs(ganttPadX, sl.y0, ganttPadX+frameW, sl.y0),
				Stroke: Ink{Kind: InkCardLine},
				Width:  1.0,
			})
		}
		if showSectionHeaders && sec.name != "" {
			d.Ops = append(d.Ops,
				DrawOp{
					X:     ganttPadX + 0.5,
					Y:     sl.y0 + 0.5,
					W:     frameW - 1,
					H:     ganttSecH - 1,
					Fill:  Ink{Kind: InkToneFill, Tone: sec.tone},
					Alpha: 0.58,
				},
				DrawOp{
					X:      ganttPadX + 10,
					Y:      sl.y0 + 8,
					W:      4,
					H:      12,
					Radius: 2,
					Fill:   Ink{Kind: InkToneSolid, Tone: sec.tone},
				},
			)
			sw, sh := measure(sec.name, ganttSecSize, true)
			d.Labels = append(d.Labels, LabelOp{
				Text:  sec.name,
				X:     ganttPadX + 20,
				Y:     sl.y0 + (ganttSecH-sh)/2,
				W:     min(sw, frameW-28),
				H:     sh,
				Size:  ganttSecSize,
				Bold:  true,
				Align: -1,
				Ink:   Ink{Kind: InkToneText, Tone: sec.tone},
			})
		}

		for ri, tk := range sec.tasks {
			ry := sl.rowY[ri]
			cy := ry + ganttRowH/2
			if ri > 0 || (showSectionHeaders && sec.name != "") {
				d.Ops = append(d.Ops, DrawOp{
					Verbs:  lineVerbs(ganttPadX, ry, ganttPadX+frameW, ry),
					Stroke: Ink{Kind: InkCardLine},
					Width:  0.6,
					Alpha:  0.45,
				})
			}

			// Left column task label.
			tw, th := measure(tk.name, ganttTaskSize, false)
			d.Labels = append(d.Labels, LabelOp{
				Text:  tk.name,
				X:     ganttPadX + 14,
				Y:     cy - th/2,
				W:     min(tw, leftW-22),
				H:     th,
				Size:  ganttTaskSize,
				Align: -1,
				Ink:   Ink{Kind: InkText},
			})

			bx := xOf(tk.start)
			ex := xOf(tk.end)
			barTone := sec.tone
			if tk.crit {
				barTone = toneRed
			}

			if tk.vert {
				d.Ops = append(d.Ops, DrawOp{
					Verbs:  lineVerbs(bx, plotY, bx, plotY+plotH),
					Stroke: Ink{Kind: InkToneSolid, Tone: barTone},
					Width:  1.4,
					Dash:   true,
				})
				continue
			}

			if tk.milestone {
				r := float32(7.5)
				d.Ops = append(d.Ops, DrawOp{
					Verbs: []PathVerb{
						{Op: 'M', P: [3][2]float32{{bx, cy - r}}},
						{Op: 'L', P: [3][2]float32{{bx + r, cy}}},
						{Op: 'L', P: [3][2]float32{{bx, cy + r}}},
						{Op: 'L', P: [3][2]float32{{bx - r, cy}}},
						{Op: 'Z'},
					},
					Fill:   Ink{Kind: InkToneSolid, Tone: barTone},
					Stroke: Ink{Kind: InkPaper},
					Width:  1.8,
				})
				mLabel := formatGanttMilestoneDate(tk.start, axisFmt, totalDays)
				mw, mh := measure(mLabel, ganttBarLabelSz, true)
				mx := bx + r + 6
				align := -1
				if mx+mw > plotX+chartW-4 {
					mx = bx - r - 6 - mw
					align = 1
				}
				d.Labels = append(d.Labels, LabelOp{
					Text:  mLabel,
					X:     mx,
					Y:     cy - mh/2,
					W:     mw,
					H:     mh,
					Size:  ganttBarLabelSz,
					Bold:  true,
					Align: align,
					Ink:   Ink{Kind: InkToneText, Tone: barTone},
				})
				continue
			}

			bw := max(float32(8), ex-bx)
			if bx+bw > plotX+chartW-2 {
				bw = max(float32(6), plotX+chartW-2-bx)
			}
			by := cy - ganttBarH/2
			switch {
			case tk.done:
				d.Ops = append(d.Ops, DrawOp{
					X:      bx,
					Y:      by,
					W:      bw,
					H:      ganttBarH,
					Radius: 5,
					Fill:   Ink{Kind: InkToneFill, Tone: barTone},
					Stroke: Ink{Kind: InkToneLine, Tone: barTone},
					Width:  1.2,
				})
			case tk.active:
				d.Ops = append(d.Ops,
					DrawOp{
						X:      bx,
						Y:      by,
						W:      bw,
						H:      ganttBarH,
						Radius: 5,
						Fill:   Ink{Kind: InkToneSolid, Tone: barTone},
					},
					DrawOp{
						X:      bx + 1.5,
						Y:      by + 1.5,
						W:      max(2, bw-3),
						H:      ganttBarH - 3,
						Radius: 3.8,
						Stroke: Ink{Kind: InkOnSolid},
						Width:  1.0,
						Alpha:  0.38,
					},
				)
			default:
				d.Ops = append(d.Ops, DrawOp{
					X:      bx,
					Y:      by,
					W:      bw,
					H:      ganttBarH,
					Radius: 5,
					Fill:   Ink{Kind: InkToneSolid, Tone: barTone},
					Alpha:  0.88,
				})
			}

			// Compact duration label inside bar (or cleanly beside it if bar is narrow).
			durText := tk.durLabel
			if durText == "" {
				days := int(math.Round(tk.end.Sub(tk.start).Hours() / 24))
				if days > 0 {
					durText = fmt.Sprintf("%dd", days)
				}
			}
			if durText != "" {
				dwBold, dhBold := measure(durText, ganttBarLabelSz, true)
				if bw >= dwBold+14 {
					ink := Ink{Kind: InkOnSolid}
					if tk.done {
						ink = Ink{Kind: InkToneText, Tone: barTone}
					}
					d.Labels = append(d.Labels, LabelOp{
						Text:  durText,
						X:     bx,
						Y:     cy - dhBold/2,
						W:     bw,
						H:     dhBold,
						Size:  ganttBarLabelSz,
						Bold:  true,
						Align: 0,
						Ink:   ink,
					})
				} else {
					dwReg, dhReg := measure(durText, ganttBarLabelSz, false)
					outW := dwReg + 2
					if bx+bw+6+outW <= plotX+chartW-4 {
						d.Labels = append(d.Labels, LabelOp{
							Text:  durText,
							X:     bx + bw + 6,
							Y:     cy - dhReg/2,
							W:     outW,
							H:     dhReg,
							Size:  ganttBarLabelSz,
							Align: -1,
							Ink:   Ink{Kind: InkMuted},
						})
					} else if bx-6-outW >= plotX+4 {
						d.Labels = append(d.Labels, LabelOp{
							Text:  durText,
							X:     bx - 6 - outW,
							Y:     cy - dhReg/2,
							W:     outW,
							H:     dhReg,
							Size:  ganttBarLabelSz,
							Align: 1,
							Ink:   Ink{Kind: InkMuted},
						})
					}
				}
			}
		}
	}

	// 3. Outer table border, header separator, and left column separator.
	d.Ops = append(d.Ops,
		DrawOp{
			Verbs:  lineVerbs(ganttPadX, plotY, ganttPadX+frameW, plotY),
			Stroke: Ink{Kind: InkCardLine},
			Width:  1.0,
		},
		DrawOp{
			Verbs:  lineVerbs(plotX, topY, plotX, plotY+plotH),
			Stroke: Ink{Kind: InkCardLine},
			Width:  1.0,
		},
		DrawOp{
			X:      ganttPadX,
			Y:      topY,
			W:      frameW,
			H:      plotH + ganttAxisH,
			Radius: 8,
			Stroke: Ink{Kind: InkCardLine},
			Width:  1.0,
		},
	)

	// 4. Optional todayMarker vertical dashed red line when local wall-clock today
	// falls within [viewStart, viewEnd] (task dates are timezone-naive UTC wall clock).
	if showToday {
		lt := ganttNow()
		now := time.Date(lt.Year(), lt.Month(), lt.Day(), lt.Hour(), lt.Minute(), lt.Second(), 0, time.UTC)
		if !now.Before(viewStart) && !now.After(viewEnd) {
			tx := xOf(now)
			d.Ops = append(d.Ops,
				DrawOp{
					Verbs:  lineVerbs(tx, plotY, tx, plotY+plotH),
					Stroke: Ink{Kind: InkToneSolid, Tone: toneRed},
					Width:  1.6,
					Dash:   true,
				},
				DrawOp{
					Verbs: []PathVerb{
						{Op: 'M', P: [3][2]float32{{tx - 4.5, plotY - 6}}},
						{Op: 'L', P: [3][2]float32{{tx + 4.5, plotY - 6}}},
						{Op: 'L', P: [3][2]float32{{tx, plotY}}},
						{Op: 'Z'},
					},
					Fill: Ink{Kind: InkToneSolid, Tone: toneRed},
				},
			)
		}
	}

	return d, nil
}

type ganttTick struct {
	at    time.Time
	label string
}

func computeGanttTicks(start, end time.Time, axisFmt string) []ganttTick {
	spanDays := end.Sub(start).Hours() / 24
	var out []ganttTick
	switch {
	case spanDays <= 2.5:
		// Hourly ticks (every 6h or 12h).
		stepH := 6
		if spanDays > 1.2 {
			stepH = 12
		}
		cur := start.Truncate(time.Duration(stepH) * time.Hour)
		if cur.Before(start) {
			cur = cur.Add(time.Duration(stepH) * time.Hour)
		}
		for !cur.After(end) {
			out = append(out, ganttTick{at: cur, label: formatGanttDateTick(cur, axisFmt, spanDays)})
			cur = cur.Add(time.Duration(stepH) * time.Hour)
		}
	case spanDays <= 90:
		stepDays := max(1, int(math.Ceil(spanDays/8)))
		if stepDays >= 5 && stepDays <= 9 {
			stepDays = 7
		}
		cur := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
		for !cur.After(end) {
			out = append(out, ganttTick{at: cur, label: formatGanttDateTick(cur, axisFmt, spanDays)})
			cur = cur.AddDate(0, 0, stepDays)
		}
	default:
		// Monthly ticks.
		stepMonths := max(1, int(math.Ceil((spanDays/30)/8)))
		cur := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC)
		if cur.Before(start) {
			cur = cur.AddDate(0, 1, 0)
		}
		out = append(out, ganttTick{at: start, label: formatGanttDateTick(start, axisFmt, spanDays)})
		for !cur.After(end) {
			out = append(out, ganttTick{at: cur, label: formatGanttDateTick(cur, axisFmt, spanDays)})
			cur = cur.AddDate(0, stepMonths, 0)
		}
	}
	return out
}

func formatGanttDateTick(t time.Time, axisFmt string, spanDays float64) string {
	if axisFmt != "" {
		r := strings.NewReplacer(
			"%Y", "2006",
			"%y", "06",
			"%m", "01",
			"%-m", "1",
			"%d", "02",
			"%-d", "2",
			"%e", "2",
			"%H", "15",
			"%M", "04",
			"%A", "Monday",
			"%a", "Mon",
			"%B", "January",
			"%b", "Jan",
		)
		return t.Format(r.Replace(axisFmt))
	}
	switch {
	case spanDays <= 2.5:
		return t.Format("01/02 15:04")
	case spanDays <= 120:
		return t.Format("01/02")
	default:
		return t.Format("2006-01")
	}
}

func formatGanttMilestoneDate(t time.Time, axisFmt string, spanDays float64) string {
	if axisFmt != "" {
		return formatGanttDateTick(t, axisFmt, spanDays)
	}
	switch {
	case spanDays <= 2.5:
		return t.Format("01/02 15:04")
	case spanDays <= 120:
		return t.Format("01/02")
	default:
		return t.Format("2006-01-02")
	}
}

func parseGanttTaskMeta(name, meta string, dateFmt string, secIdx, lineNo int) (*ganttTask, error) {
	tk := &ganttTask{
		name:       name,
		sectionIdx: secIdx,
		lineNo:     lineNo,
	}
	if meta == "" {
		return tk, nil
	}
	rawParts := strings.Split(meta, ",")
	var tokens []string
	for _, p := range rawParts {
		if s := strings.TrimSpace(p); s != "" {
			tokens = append(tokens, s)
		}
	}

	// 1. Peel leading status flags (done, active, crit, milestone, vert).
	var rest []string
	for _, tok := range tokens {
		switch strings.ToLower(tok) {
		case "done":
			tk.done = true
		case "active":
			tk.active = true
		case "crit":
			tk.crit = true
		case "milestone":
			tk.milestone = true
		case "vert":
			tk.vert = true
		default:
			rest = append(rest, tok)
		}
	}

	// 2. Parse remaining schedule tokens: optional id, start (date or after), end (date, until, or duration).
	for _, tok := range rest {
		lower := strings.ToLower(tok)
		if strings.HasPrefix(lower, "after ") {
			ids := strings.Fields(strings.TrimSpace(tok[6:]))
			if len(ids) == 0 {
				return nil, errors.New("after requires at least one task id")
			}
			tk.afterIDs = append(tk.afterIDs, ids...)
			continue
		}
		if strings.HasPrefix(lower, "until ") {
			uid := strings.TrimSpace(tok[6:])
			if uid == "" {
				return nil, errors.New("until requires a task id")
			}
			tk.untilID = uid
			continue
		}
		if months, days, exact, dayBased, lbl, ok := parseGanttDuration(tok); ok {
			tk.hasDur = true
			tk.dayBased = dayBased
			tk.durMonths = months
			tk.durDays = days
			tk.durExact = exact
			tk.durLabel = lbl
			continue
		}
		if tm, ok := parseGanttDate(tok, dateFmt); ok {
			if !tk.hasStart && len(tk.afterIDs) == 0 {
				tk.hasStart = true
				tk.start = tm
			} else if !tk.hasEnd {
				tk.hasEnd = true
				tk.end = tm
			}
			continue
		}
		if tk.id == "" && isValidGanttID(tok) {
			tk.id = tok
			continue
		}
		return nil, fmt.Errorf("unrecognized schedule token %q", tok)
	}
	return tk, nil
}

func isValidGanttID(s string) bool {
	if s == "" || strings.ContainsAny(s, " \t") {
		return false
	}
	// Reject bare numbers that look like typos of dates/durations.
	allDigits := true
	for _, r := range s {
		if r < '0' || r > '9' {
			allDigits = false
			break
		}
	}
	return !allDigits
}

// addGanttMonths adds calendar months while clamping month-end days (e.g.
// Jan 31 + 1M -> Feb 28/29 instead of Go's default March 3 overflow).
func addGanttMonths(t time.Time, months int) time.Time {
	y, m, d := t.Date()
	totalM := int(m) - 1 + months
	ny := y + totalM/12
	nm := time.Month(totalM%12 + 1)
	lastDay := time.Date(ny, nm+1, 0, 0, 0, 0, 0, t.Location()).Day()
	if d > lastDay {
		d = lastDay
	}
	return time.Date(ny, nm, d, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
}

func parseGanttDuration(s string) (months, days int, exact time.Duration, dayBased bool, label string, ok bool) {
	s = strings.TrimSpace(s)
	if len(s) < 2 || strings.HasSuffix(strings.ToLower(s), "ms") {
		return 0, 0, 0, false, "", false
	}
	unit := s[len(s)-1]
	numStr := s[:len(s)-1]
	val, err := strconv.ParseFloat(numStr, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) || val < 0 {
		return 0, 0, 0, false, "", false
	}
	numLbl := formatChartNum(val)
	switch unit {
	case 'M':
		whole := int(val)
		frac := val - float64(whole)
		return whole, 0, time.Duration(math.Round(frac * 30 * 24 * float64(time.Hour))), false, numLbl + "M", true
	case 'd', 'D':
		whole := int(val)
		frac := val - float64(whole)
		return 0, whole, time.Duration(math.Round(frac * 24 * float64(time.Hour))), true, numLbl + "d", true
	case 'w', 'W':
		totalDays := val * 7
		whole := int(totalDays)
		frac := totalDays - float64(whole)
		return 0, whole, time.Duration(math.Round(frac * 24 * float64(time.Hour))), true, numLbl + "w", true
	case 'h', 'H':
		return 0, 0, time.Duration(math.Round(val * float64(time.Hour))), false, numLbl + "h", true
	case 'm':
		return 0, 0, time.Duration(math.Round(val * float64(time.Minute))), false, numLbl + "m", true
	case 's', 'S':
		return 0, 0, time.Duration(math.Round(val * float64(time.Second))), false, numLbl + "s", true
	default:
		return 0, 0, 0, false, "", false
	}
}

func parseGanttDate(s, dateFmt string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	layouts := []string{
		mermaidDateFormatToGo(dateFmt),
		"2006-01-02",
		"2006/01/02",
		"2006-01-02 15:04",
		"2006-01-02T15:04",
		"2006-1-2",
	}
	for _, layout := range layouts {
		if layout == "" {
			continue
		}
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func mermaidDateFormatToGo(fmtStr string) string {
	if fmtStr == "" {
		return "2006-01-02"
	}
	// Replace longer tokens before shorter ones.
	r := strings.NewReplacer(
		"YYYY", "2006",
		"YY", "06",
		"MMM", "Jan",
		"MM", "01",
		"DD", "02",
		"HH", "15",
		"mm", "04",
		"ss", "05",
		"M", "1",
		"D", "2",
	)
	return r.Replace(fmtStr)
}

func parseGanttExcludes(rest, dateFmt string, ex *ganttExcludes) {
	for _, raw := range strings.Split(rest, ",") {
		for _, tok := range strings.Fields(raw) {
			switch strings.ToLower(tok) {
			case "weekends":
				ex.weekdays[time.Saturday] = true
				ex.weekdays[time.Sunday] = true
			case "sunday":
				ex.weekdays[time.Sunday] = true
			case "monday":
				ex.weekdays[time.Monday] = true
			case "tuesday":
				ex.weekdays[time.Tuesday] = true
			case "wednesday":
				ex.weekdays[time.Wednesday] = true
			case "thursday":
				ex.weekdays[time.Thursday] = true
			case "friday":
				ex.weekdays[time.Friday] = true
			case "saturday":
				ex.weekdays[time.Saturday] = true
			default:
				if t, ok := parseGanttDate(tok, dateFmt); ok {
					ex.dates[t.Format("2006-01-02")] = true
				}
			}
		}
	}
}

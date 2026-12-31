package mermaid

import (
	"strings"
	"testing"
	"time"
)

func TestGanttScheduleExcludesTodayMarkerAndSVG(t *testing.T) {
	origNow := ganttNow
	ganttNow = func() time.Time { return time.Date(2026, 4, 6, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { ganttNow = origNow })

	src := `gantt
    title ArcMD 第二批图表排期
    dateFormat YYYY-MM-DD
    axisFormat %m/%d
    excludes weekends

    section 方案与视觉
    语法调研与设计       :done, des1, 2026-04-01, 2d
    浅深色效果图确认     :done, des2, after des1, 1d

    section 核心开发
    gitGraph 解析与泳道  :active, dev1, after des2, 3d
    mindmap 双向树布局   :crit, dev2, after dev1, 2d
    gantt 日期与依赖引擎 :crit, dev3, after dev1, 4d

    section 测试发布
    实机测试与回归       :qa1, after dev2 dev3, 2d
    正式发布 v1.2        :milestone, m1, after qa1, 0d
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout gantt failed: %v", err)
	}
	if d.Kind != "gantt" {
		t.Fatalf("Kind = %q, want gantt", d.Kind)
	}
	if d.W < 500 || d.H < 250 {
		t.Fatalf("unexpected gantt size: %.1fx%.1f", d.W, d.H)
	}

	for _, want := range []string{"ArcMD 第二批图表排期", "方案与视觉", "核心开发", "测试发布", "语法调研与设计", "正式发布 v1.2", "04/01"} {
		found := false
		for _, lb := range d.Labels {
			if lb.Text == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing expected gantt label %q", want)
		}
	}

	// Verify todayMarker drew a dashed red vertical line + red pointer triangle.
	hasTodayLine := false
	for _, op := range d.Ops {
		if op.Dash && op.Stroke.Kind == InkToneSolid && op.Stroke.Tone == toneRed {
			hasTodayLine = true
			break
		}
	}
	if !hasTodayLine {
		t.Fatal("expected dashed red todayMarker line when ganttNow is inside schedule span")
	}

	// Verify all ops and labels stay strictly within [0, d.W] x [0, d.H].
	for i, lb := range d.Labels {
		if lb.X < -0.5 || lb.Y < -0.5 || lb.X+lb.W > d.W+0.5 || lb.Y+lb.H > d.H+0.5 {
			t.Fatalf("label %d %q (%.1f,%.1f %.1fx%.1f) overflows %.1fx%.1f", i, lb.Text, lb.X, lb.Y, lb.W, lb.H, d.W, d.H)
		}
	}

	svg := ExportSVG(d, Palette{
		Text: "#1F2329", Caption: "#646A73", Paper: "#FFFFFF", CardLine: "#DADDE2",
		Tones: []TonePalette{
			{Fill: "#F0F4FF", Line: "#BACEFD", Text: "#245BDB", Solid: "#2F63D8"},
			{Fill: "#F6F1FE", Line: "#CDB2FA", Text: "#6425D0", Solid: "#6F42C1"},
		},
	}, "gantt")
	if !strings.Contains(svg, `stroke-dasharray="4 3"`) || !strings.Contains(svg, "核心开发") {
		t.Fatalf("unexpected gantt SVG:\n%s", svg)
	}
}

func TestGanttSectionlessTodayMarkerOffAndErrors(t *testing.T) {
	origNow := ganttNow
	ganttNow = func() time.Time { return time.Date(2026, 4, 2, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { ganttNow = origNow })

	src := `gantt
    dateFormat YYYY-MM-DD
    todayMarker off
    Task A :a, 2026-04-01, 2026-04-04
    Task B :b, after a, 1w
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("sectionless gantt failed: %v", err)
	}
	for _, op := range d.Ops {
		if op.Dash && op.Stroke.Kind == InkToneSolid && op.Stroke.Tone == toneRed {
			t.Fatal("todayMarker off should suppress red vertical today line")
		}
	}

	cases := []struct {
		name    string
		src     string
		wantSub string
	}{
		{"empty", "gantt\n  title Empty\n", "no tasks"},
		{"no_colon", "gantt\n  BadTaskLine\n", "line 2:"},
		{"unknown_after", "gantt\n\n%% comment\n  T1 :after nope, 2d\n", "line 4:"},
		{"cyclic_after", "gantt\n  A :a, after b, 2d\n  B :b, after a, 2d\n", "cyclic"},
		{"end_before_start", "gantt\n  A :2026-04-10, 2026-04-05\n", "line 2:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseAndLayout(tc.src, nil)
			if err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestGanttTodayMarkerUsesLocalWallClock(t *testing.T) {
	origNow := ganttNow
	jst := time.FixedZone("JST", 9*3600)
	// 15:30 local time (06:30 UTC) must land in the 12:00-18:00 afternoon bar, not 06:00-12:00.
	ganttNow = func() time.Time { return time.Date(2026, 12, 28, 15, 30, 0, 0, jst) }
	t.Cleanup(func() { ganttNow = origNow })

	src := `gantt
    dateFormat YYYY-MM-DD HH:mm
    axisFormat %H:%M
    上午 :a1, 2026-12-28 06:00, 6h
    下午 :a2, 2026-12-28 12:00, 6h
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout failed: %v", err)
	}
	var bars []DrawOp
	var todayX float32 = -1
	for _, op := range d.Ops {
		if op.Verbs == nil && op.Radius == 5 && op.Fill.Kind == InkToneSolid {
			bars = append(bars, op)
		}
		if op.Dash && op.Stroke.Kind == InkToneSolid && op.Stroke.Tone == toneRed && len(op.Verbs) > 0 {
			todayX = op.Verbs[0].P[0][0]
		}
	}
	if len(bars) != 2 || todayX < 0 {
		t.Fatalf("expected 2 bars and todayMarker, got %d bars, todayX=%.1f", len(bars), todayX)
	}
	if todayX <= bars[1].X {
		t.Fatalf("todayMarker X=%.1f should fall inside afternoon bar [%.1f, %.1f], not UTC 06:30", todayX, bars[1].X, bars[1].X+bars[1].W)
	}
}

func TestGanttAfterForwardRefResolvesImplicitPredecessor(t *testing.T) {
	src := `gantt
    dateFormat YYYY-MM-DD
    收尾 :c1, after b2, 2d
    准备 :b1, 2026-03-10, 5d
    执行 :b2, 4d
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout failed: %v", err)
	}
	var bars []DrawOp
	for _, op := range d.Ops {
		if op.Verbs == nil && op.Radius == 5 && op.Fill.Kind == InkToneSolid {
			bars = append(bars, op)
		}
	}
	if len(bars) != 3 {
		t.Fatalf("expected 3 bars, got %d", len(bars))
	}
	// Row order: 0=收尾(c1), 1=准备(b1, 03/10..03/15), 2=执行(b2, 03/15..03/19).
	c1, b1, b2 := bars[0], bars[1], bars[2]
	if b2.X < b1.X+b1.W-1 {
		t.Fatalf("b2 (X=%.1f) should start after b1 ends (%.1f), not default epoch", b2.X, b1.X+b1.W)
	}
	if c1.X < b2.X+b2.W-1 {
		t.Fatalf("c1 (X=%.1f) should start after b2 ends (%.1f)", c1.X, b2.X+b2.W)
	}
}

func TestGanttMonthsDecimalInclusiveAxisAndMilestoneDay(t *testing.T) {
	// 1M must be 1 month, never 1 minute.
	srcMonth := `gantt
    dateFormat YYYY-MM-DD
    开发 :a1, 2026-01-01, 1M
    验证 :a2, after a1, 5d
    发布 :milestone, m1, 2026-07-15, 0d
`
	dm, err := ParseAndLayout(srcMonth, nil)
	if err != nil {
		t.Fatalf("1M gantt failed: %v", err)
	}
	var bars []DrawOp
	for _, op := range dm.Ops {
		if op.Verbs == nil && op.Radius == 5 && op.Fill.Kind == InkToneSolid {
			bars = append(bars, op)
		}
	}
	if len(bars) != 2 {
		t.Fatalf("expected 2 bars, got %d", len(bars))
	}
	if bars[0].W < bars[1].W*4 {
		t.Fatalf("1M bar width %.1f should be ~6x wider than 5d bar width %.1f", bars[0].W, bars[1].W)
	}
	has1M, hasDayMilestone := false, false
	for _, lb := range dm.Labels {
		if lb.Text == "1m" {
			t.Fatal("1M was misparsed as 1m (1 minute)")
		}
		if lb.Text == "1M" {
			has1M = true
		}
		if strings.Contains(lb.Text, "07-15") || strings.Contains(lb.Text, "07/15") {
			hasDayMilestone = true
		}
	}
	if !has1M {
		t.Fatal("missing 1M duration label")
	}
	if !hasDayMilestone {
		t.Fatalf("long-span milestone label should include exact day (07-15 or 07/15), got labels=%+v", dm.Labels)
	}

	// inclusiveEndDates + decimal duration 1.5d + %a %e axis format.
	srcInc := `gantt
    dateFormat YYYY-MM-DD
    axisFormat %a %e
    inclusiveEndDates
    A :a1, 2026-04-01, 2026-04-03
    B :a2, after a1, 1.5d
`
	di, err := ParseAndLayout(srcInc, nil)
	if err != nil {
		t.Fatalf("inclusiveEndDates / 1.5d / %%a %%e gantt failed: %v", err)
	}
	has15d, hasFormattedTick := false, false
	for _, lb := range di.Labels {
		if strings.Contains(lb.Text, "%a") || strings.Contains(lb.Text, "%e") {
			t.Fatalf("axisFormat token left unformatted in label %q", lb.Text)
		}
		if lb.Text == "1.5d" {
			has15d = true
		}
		if strings.HasPrefix(lb.Text, "Wed 1") {
			hasFormattedTick = true
		}
	}
	if !has15d || !hasFormattedTick {
		t.Fatalf("expected 1.5d (%v) and formatted 'Wed 1' tick (%v) in %+v", has15d, hasFormattedTick, di.Labels)
	}
	var incBars []DrawOp
	for _, op := range di.Ops {
		if op.Verbs == nil && op.Radius == 5 && op.Fill.Kind == InkToneSolid {
			incBars = append(incBars, op)
		}
	}
	// inclusiveEndDates makes 2026-04-01..2026-04-03 cover 3 days (2x the 1.5d bar).
	if len(incBars) != 2 || incBars[0].W < incBars[1].W*1.8 {
		t.Fatalf("inclusiveEndDates bar A should cover 3 full days (~2x 1.5d bar), got %.1f vs %.1f", incBars[0].W, incBars[1].W)
	}
}

func TestGanttNarrowBarOutsideLabelMeasuresRegularFont(t *testing.T) {
	// Mimic Windows DirectWrite where regular "1d" is wider than bold "1d".
	measure := func(text string, size float32, bold bool) (float32, float32) {
		w, h := defaultMeasure(text, size, bold)
		if text == "1d" {
			if bold {
				return 10.5, h
			}
			return 12.2, h
		}
		return w, h
	}
	src := `gantt
    dateFormat YYYY-MM-DD
    Long :a1, 2026-04-01, 40d
    One :a2, 2026-04-01, 1d
`
	d, err := ParseAndLayout(src, measure)
	if err != nil {
		t.Fatalf("ParseAndLayout failed: %v", err)
	}
	for _, lb := range d.Labels {
		if lb.Text == "1d" {
			if lb.Bold {
				t.Fatal("narrow 1d outside label should be regular weight")
			}
			if lb.W < 12.2 {
				t.Fatalf("outside 1d label width %.2f < regular measured width 12.2 (causes line wrap)", lb.W)
			}
			return
		}
	}
	t.Fatal("missing 1d label")
}

func TestGanttDecimalWeekendsAndMonthEndClamping(t *testing.T) {
	// 1. Decimal durations with excludes weekends must skip Saturday/Sunday.
	srcDec := `gantt
    dateFormat YYYY-MM-DD
    excludes weekends
    周五一天半 :a1, 2026-04-03, 1.5d
    周六半天   :a2, 2026-04-04, 0.5d
    周一基准   :a3, 2026-04-06, 1d
`
	dDec, err := ParseAndLayout(srcDec, nil)
	if err != nil {
		t.Fatalf("decimal weekends gantt failed: %v", err)
	}
	var bars []DrawOp
	for _, op := range dDec.Ops {
		if op.Verbs == nil && op.Radius == 5 && op.Fill.Kind == InkToneSolid {
			bars = append(bars, op)
		}
	}
	if len(bars) != 3 {
		t.Fatalf("expected 3 bars, got %d", len(bars))
	}
	// a2 starts Saturday 2026-04-04 -> pushed to Monday 2026-04-06 (same X as a3!).
	if diff := bars[1].X - bars[2].X; diff < -0.5 || diff > 0.5 {
		t.Fatalf("Saturday 0.5d bar X=%.1f should shift to Monday bar X=%.1f", bars[1].X, bars[2].X)
	}
	// a1 starts Friday 2026-04-03 for 1.5d -> skips weekend and ends Monday noon (past a3.X!).
	if bars[0].X+bars[0].W <= bars[2].X+1 {
		t.Fatalf("Friday 1.5d bar end %.1f should cross weekend into Monday (past %.1f)", bars[0].X+bars[0].W, bars[2].X)
	}

	// 2. 2026-01-31 + 1M must clamp to 2026-02-28 (not 2026-03-03).
	srcMonthEnd := `gantt
    dateFormat YYYY-MM-DD
    一月底加一月 :a1, 2026-01-31, 1M
    二月底节点   :milestone, m1, after a1, 0d
`
	dME, err := ParseAndLayout(srcMonthEnd, nil)
	if err != nil {
		t.Fatalf("month-end 1M gantt failed: %v", err)
	}
	foundFeb28 := false
	for _, lb := range dME.Labels {
		if lb.Text == "02/28" || lb.Text == "2026-02-28" {
			foundFeb28 = true
			break
		}
	}
	if !foundFeb28 {
		t.Fatalf("2026-01-31 + 1M should end on 02/28, got labels=%+v", dME.Labels)
	}
}

func TestGanttWorkingDaysWithTimeOfDaySkipsWeekends(t *testing.T) {
	// Direct unit verification of working-day arithmetic with non-midnight starts.
	var ex ganttExcludes
	ex.weekdays[time.Saturday] = true
	ex.weekdays[time.Sunday] = true

	utc := func(y int, m time.Month, d, h int) time.Time {
		return time.Date(y, m, d, h, 0, 0, 0, time.UTC)
	}
	cases := []struct {
		name  string
		start time.Time
		days  int
		want  time.Time
	}{
		{"Fri 00:00 + 1d stays Fri (ends Sat 00:00)", utc(2026, 4, 3, 0), 1, utc(2026, 4, 4, 0)},
		{"Fri 12:00 + 1d skips weekend to Mon 12:00", utc(2026, 4, 3, 12), 1, utc(2026, 4, 6, 12)},
		{"Thu 12:00 + 2d skips weekend to Mon 12:00", utc(2026, 4, 2, 12), 2, utc(2026, 4, 6, 12)},
		{"Fri 00:00 + 2d spans Fri+Mon to Tue 00:00", utc(2026, 4, 3, 0), 2, utc(2026, 4, 7, 0)},
		{"Sat 12:00 + 1d starts Mon 00:00 to Tue 00:00", utc(2026, 4, 4, 12), 1, utc(2026, 4, 7, 0)},
	}
	for _, tc := range cases {
		if got := ex.addWorkingDays(tc.start, tc.days); !got.Equal(tc.want) {
			t.Errorf("%s: got %s, want %s", tc.name, got.Format("2006-01-02 15:04"), tc.want.Format("2006-01-02 15:04"))
		}
	}

	// End-to-end gantt diagram verification matching real-device retest F2-2.
	src := `gantt
    dateFormat YYYY-MM-DD HH:mm
    axisFormat %a %d
    excludes weekends
    周五半天       :b1, 2026-04-03 00:00, 0.5d
    周五半天后一天 :b2, after b1, 1d
    周四中午两天   :b3, 2026-04-02 12:00, 2d
    周五晚半天     :b4, 2026-04-03 18:00, 0.5d
    周一中午基准   :milestone, m1, 2026-04-06 12:00, 0d
    周一零点基准   :milestone, m0, 2026-04-06 00:00, 0d
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout failed: %v", err)
	}
	var bars []DrawOp
	var diamondXs []float32
	for _, op := range d.Ops {
		if op.Verbs == nil && op.Radius == 5 && op.Fill.Kind == InkToneSolid {
			bars = append(bars, op)
		}
		if len(op.Verbs) == 5 && op.Verbs[0].Op == 'M' && op.Verbs[1].Op == 'L' && op.Fill.Kind == InkToneSolid {
			diamondXs = append(diamondXs, op.Verbs[0].P[0][0])
		}
	}
	if len(bars) != 4 || len(diamondXs) != 2 {
		t.Fatalf("expected 4 bars and 2 milestones, got %d bars and %d milestones", len(bars), len(diamondXs))
	}
	monNoonX, monZeroX := diamondXs[0], diamondXs[1]

	// b2 (Fri 12:00 + 1d) must end at Mon 12:00 (not Sat 12:00).
	if diff := (bars[1].X + bars[1].W) - monNoonX; diff < -0.5 || diff > 0.5 {
		t.Fatalf("Fri 12:00 + 1d bar end=%.1f, want Mon 12:00 X=%.1f", bars[1].X+bars[1].W, monNoonX)
	}
	// b3 (Thu 12:00 + 2d) must also end at Mon 12:00.
	if diff := (bars[2].X + bars[2].W) - monNoonX; diff < -0.5 || diff > 0.5 {
		t.Fatalf("Thu 12:00 + 2d bar end=%.1f, want Mon 12:00 X=%.1f", bars[2].X+bars[2].W, monNoonX)
	}
	// b4 (Fri 18:00 + 0.5d) must skip weekend and end at Mon 06:00 (midpoint between Mon 00:00 and Mon 12:00).
	monSixX := (monZeroX + monNoonX) / 2
	if diff := (bars[3].X + bars[3].W) - monSixX; diff < -0.5 || diff > 0.5 {
		t.Fatalf("Fri 18:00 + 0.5d bar end=%.1f, want Mon 06:00 X=%.1f", bars[3].X+bars[3].W, monSixX)
	}
}

package mermaid

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

type pieSlice struct {
	label  string
	value  float64
	tone   uint8
	pctStr string
	lblW   float32
	lblH   float32
	meta   string
	metaW  float32
	metaH  float32
}

const (
	piePadX       float32 = 24
	piePadY       float32 = 22
	pieRadius     float32 = 104
	pieTitleSize  float32 = 15
	piePctSize    float32 = 12
	pieLegSize    float32 = 13
	pieMetaSize   float32 = 12
	pieSwatchSize float32 = 12
	pieLegGapX    float32 = 40
	pieLegRowH    float32 = 30
	pieMinPctRad  float64 = 0.42
)

func layoutPie(cleanLines []string, lineNos []int, fmTitle string, measure MeasureFunc) (Diagram, error) {
	if len(cleanLines) == 0 {
		return Diagram{}, errors.New("empty pie diagram")
	}
	showData, title := parsePieHeader(cleanLines[0])
	if title == "" {
		title = strings.TrimSpace(fmTitle)
	}

	var slicesList []pieSlice
	var total float64
	inAccBlock := false
	for i, raw := range cleanLines[1:] {
		lineNo := i + 2
		if i+1 < len(lineNos) {
			lineNo = lineNos[i+1]
		}
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		if inAccBlock {
			if strings.Contains(t, "}") {
				inAccBlock = false
			}
			continue
		}
		lower := strings.ToLower(t)
		if strings.HasPrefix(lower, "acctitle") {
			continue
		}
		if strings.HasPrefix(lower, "accdescr") {
			if strings.Contains(t, "{") && !strings.Contains(t, "}") {
				inAccBlock = true
			}
			continue
		}
		if strings.HasPrefix(lower, "showdata") && strings.TrimSpace(t[len("showdata"):]) == "" {
			showData = true
			continue
		}
		if strings.HasPrefix(lower, "title") && (len(t) == 5 || t[5] == ' ' || t[5] == '\t') {
			if cand := unquoteMermaidText(t[5:]); cand != "" {
				title = cand
			}
			continue
		}
		colon := strings.LastIndexByte(t, ':')
		if colon < 0 {
			return Diagram{}, fmt.Errorf("line %d: expected \"label\" : value", lineNo)
		}
		lbl := unquoteMermaidText(t[:colon])
		valStr := strings.TrimSpace(t[colon+1:])
		if lbl == "" {
			return Diagram{}, fmt.Errorf("line %d: pie slice label must not be empty", lineNo)
		}
		val, err := strconv.ParseFloat(valStr, 64)
		if err != nil || math.IsNaN(val) || math.IsInf(val, 0) || val <= 0 {
			return Diagram{}, fmt.Errorf("line %d: invalid pie value %q", lineNo, valStr)
		}
		slicesList = append(slicesList, pieSlice{
			label: lbl,
			value: val,
			tone:  chartToneAt(len(slicesList)),
		})
		total += val
	}
	if len(slicesList) == 0 || total <= 0 {
		return Diagram{}, errors.New("pie diagram has no data slices")
	}
	// Prevent first and last sectors from sharing the same color when wrapping past FlowTones.
	if n := len(slicesList); n > 2 && slicesList[n-1].tone == slicesList[0].tone {
		prev := slicesList[n-2].tone
		for k := range FlowTones {
			cand := chartToneAt(k)
			if cand != slicesList[0].tone && cand != prev {
				slicesList[n-1].tone = cand
				break
			}
		}
	}

	// Format percentages cleanly: tiny non-zero slices show "<1%", and use 1 decimal
	// place whenever integer rounding drifts from 100% or blurs equal fractions.
	exactPcts := make([]float64, len(slicesList))
	intSum := 0
	maxRoundErr := 0.0
	hasTiny := false
	for i, sl := range slicesList {
		p := (sl.value / total) * 100
		exactPcts[i] = p
		if p < 1.0 {
			hasTiny = true
		}
		r := math.Round(p)
		intSum += int(r)
		maxRoundErr = max(maxRoundErr, math.Abs(p-r))
	}
	useDecimal := hasTiny || intSum != 100 || maxRoundErr > 0.3

	var maxLblW, maxMetaW float32
	for i := range slicesList {
		sl := &slicesList[i]
		p := exactPcts[i]
		switch {
		case p < 1.0:
			sl.pctStr = "<1%"
		case useDecimal:
			sl.pctStr = fmt.Sprintf("%.1f%%", p)
		default:
			sl.pctStr = fmt.Sprintf("%d%%", int(math.Round(p)))
		}
		if showData {
			sl.meta = fmt.Sprintf("%s · %s", formatChartNum(sl.value), sl.pctStr)
		} else {
			sl.meta = sl.pctStr
		}
		sl.lblW, sl.lblH = measure(sl.label, pieLegSize, false)
		sl.metaW, sl.metaH = measure(sl.meta, pieMetaSize, false)
		maxLblW = max(maxLblW, sl.lblW)
		maxMetaW = max(maxMetaW, sl.metaW)
	}

	topY := piePadY
	var titleW, titleH float32
	if title != "" {
		titleW, titleH = measure(title, pieTitleSize, true)
		topY += titleH + 20
	}

	legRowH := max(pieLegRowH, maxLblW*0+28)
	legH := float32(len(slicesList)) * legRowH
	bodyH := max(2*pieRadius, legH)

	cx := piePadX + pieRadius
	cy := topY + bodyH/2

	legX := cx + pieRadius + pieLegGapX
	legColGap := float32(20)
	legTotalW := pieSwatchSize + 10 + maxLblW + legColGap + maxMetaW
	totalW := max(legX+legTotalW+piePadX, titleW+2*piePadX)
	totalH := topY + bodyH + piePadY

	d := Diagram{
		Kind: "pie",
		W:    totalW,
		H:    totalH,
	}

	if title != "" {
		d.Labels = append(d.Labels, LabelOp{
			Text:  title,
			X:     piePadX,
			Y:     piePadY,
			W:     totalW - 2*piePadX,
			H:     titleH,
			Size:  pieTitleSize,
			Bold:  true,
			Align: 0,
			Ink:   Ink{Kind: InkText},
		})
	}

	// Pie sectors.
	angle := -math.Pi / 2
	for _, sl := range slicesList {
		frac := sl.value / total
		sweep := frac * 2 * math.Pi
		a0 := angle
		a1 := angle + sweep
		angle = a1

		if len(slicesList) == 1 {
			d.Ops = append(d.Ops, DrawOp{
				Verbs: circleVerbs(cx, cy, pieRadius),
				Fill:  Ink{Kind: InkToneSolid, Tone: sl.tone},
			})
		} else {
			sx := cx + pieRadius*float32(math.Cos(a0))
			sy := cy + pieRadius*float32(math.Sin(a0))
			v := make([]PathVerb, 0, 8)
			v = append(v,
				PathVerb{Op: 'M', P: [3][2]float32{{cx, cy}}},
				PathVerb{Op: 'L', P: [3][2]float32{{sx, sy}}},
			)
			v = appendCubicArc(v, cx, cy, pieRadius, a0, a1)
			v = append(v, PathVerb{Op: 'Z'})
			d.Ops = append(d.Ops, DrawOp{
				Verbs:  v,
				Fill:   Ink{Kind: InkToneSolid, Tone: sl.tone},
				Stroke: Ink{Kind: InkPaper},
				Width:  2.0,
			})
		}

		if sweep >= pieMinPctRad {
			mid := (a0 + a1) / 2
			pctText := sl.pctStr
			pw, ph := measure(pctText, piePctSize, true)
			lr := pieRadius * 0.63
			if len(slicesList) == 1 {
				lr = 0
			}
			lx := cx + lr*float32(math.Cos(mid)) - pw/2
			ly := cy + lr*float32(math.Sin(mid)) - ph/2
			d.Labels = append(d.Labels, LabelOp{
				Text:  pctText,
				X:     lx,
				Y:     ly,
				W:     pw,
				H:     ph,
				Size:  piePctSize,
				Bold:  true,
				Align: 0,
				Ink:   Ink{Kind: InkOnSolid},
			})
		}
	}

	// Right-hand legend.
	legStartY := cy - legH/2
	metaRightX := totalW - piePadX
	for i, sl := range slicesList {
		rowCenterY := legStartY + (float32(i)+0.5)*legRowH
		d.Ops = append(d.Ops, DrawOp{
			X:      legX,
			Y:      rowCenterY - pieSwatchSize/2,
			W:      pieSwatchSize,
			H:      pieSwatchSize,
			Radius: 3.5,
			Fill:   Ink{Kind: InkToneSolid, Tone: sl.tone},
			Stroke: Ink{Kind: InkToneText, Tone: sl.tone},
			Width:  0.7,
		})
		d.Labels = append(d.Labels,
			LabelOp{
				Text:  sl.label,
				X:     legX + pieSwatchSize + 10,
				Y:     rowCenterY - sl.lblH/2,
				W:     sl.lblW,
				H:     sl.lblH,
				Size:  pieLegSize,
				Bold:  false,
				Align: -1,
				Ink:   Ink{Kind: InkText},
			},
			LabelOp{
				Text:  sl.meta,
				X:     metaRightX - sl.metaW,
				Y:     rowCenterY - sl.metaH/2,
				W:     sl.metaW,
				H:     sl.metaH,
				Size:  pieMetaSize,
				Bold:  false,
				Align: 1,
				Ink:   Ink{Kind: InkMuted},
			},
		)
	}

	return d, nil
}

func parsePieHeader(head string) (showData bool, title string) {
	rest := strings.TrimSpace(head)
	// Strip leading "pie" keyword.
	if len(rest) >= 3 && strings.EqualFold(rest[:3], "pie") {
		rest = strings.TrimSpace(rest[3:])
	}
	if rest == "" {
		return false, ""
	}
	if len(rest) >= len("showData") && strings.EqualFold(rest[:len("showData")], "showData") {
		after := rest[len("showData"):]
		if after == "" || after[0] == ' ' || after[0] == '\t' {
			showData = true
			rest = strings.TrimSpace(after)
		}
	}
	if len(rest) >= len("title") && strings.EqualFold(rest[:len("title")], "title") {
		after := rest[len("title"):]
		if after == "" || after[0] == ' ' || after[0] == '\t' {
			title = unquoteMermaidText(after)
		}
	}
	return showData, title
}

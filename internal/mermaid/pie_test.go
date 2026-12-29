package mermaid

import (
	"strings"
	"testing"
)

func TestPieShowDataAndTitle(t *testing.T) {
	src := `pie showData
    title 季度研发工时分布
    "核心编辑器" : 42
    "多维数据库" : 24
    "原生图表与白板" : 16
    "云同步与 Git" : 11
    "性能与测试" : 7
`
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout pie failed: %v", err)
	}
	if d.Kind != "pie" {
		t.Fatalf("Kind = %q, want pie", d.Kind)
	}
	// 5 sector DrawOps + 5 legend swatches = 10 Ops.
	if len(d.Ops) != 10 {
		t.Fatalf("len(Ops) = %d, want 10", len(d.Ops))
	}
	var hasTitle, hasShowDataMeta, hasInsidePct bool
	for _, lb := range d.Labels {
		if lb.Text == "季度研发工时分布" {
			hasTitle = true
		}
		if lb.Text == "42 · 42%" {
			hasShowDataMeta = true
		}
		if lb.Text == "42%" && lb.Ink.Kind == InkOnSolid {
			hasInsidePct = true
		}
	}
	if !hasTitle || !hasShowDataMeta || !hasInsidePct {
		t.Fatalf("missing pie labels: title=%v showData=%v insidePct=%v labels=%+v", hasTitle, hasShowDataMeta, hasInsidePct, d.Labels)
	}
	svg := ExportSVG(d, Palette{
		Text: "#1F2329", Caption: "#646A73", Paper: "#FFFFFF",
		Tones: []TonePalette{{Fill: "#F0F4FF", Line: "#BACEFD", Text: "#245BDB", Solid: "#5B86E8"}},
	}, "pie")
	if !strings.Contains(svg, "#5B86E8") || !strings.Contains(svg, "核心编辑器") {
		t.Fatalf("unexpected pie SVG:\n%s", svg)
	}
}

func TestPieSingleSliceInlineHeaderAndErrors(t *testing.T) {
	d, err := ParseAndLayout("pie title Single\n  \"All\" : 100\n", nil)
	if err != nil {
		t.Fatalf("single slice pie failed: %v", err)
	}
	if len(d.Ops) != 2 {
		t.Fatalf("single slice ops = %d, want 2 (circle + swatch)", len(d.Ops))
	}
	for _, tc := range []struct {
		name string
		src  string
	}{
		{"empty", "pie\n  title Empty\n"},
		{"negative", "pie\n  \"A\" : -5\n"},
		{"zero", "pie\n  \"A\" : 0\n"},
		{"missing_colon", "pie\n  \"A\" 10\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseAndLayout(tc.src, nil); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestPieDistinctTonesAndWrapAroundGuard(t *testing.T) {
	// 7 slices should all have distinct tones (expanded from 6 to 10 tones).
	src7 := `pie
    "A" : 20
    "B" : 18
    "C" : 16
    "D" : 14
    "E" : 12
    "F" : 11
    "G" : 9
`
	d7, err := ParseAndLayout(src7, nil)
	if err != nil {
		t.Fatalf("7-slice pie failed: %v", err)
	}
	seen := make(map[uint8]bool)
	for i := range 7 {
		tone := d7.Ops[i].Fill.Tone
		if seen[tone] {
			t.Fatalf("slice %d reused tone %d within 7 slices", i, tone)
		}
		seen[tone] = true
	}

	// FlowTones+1 slices wraps past FlowTones; last slice must not share slice 0's tone.
	wrapCount := FlowTones + 1
	var sb strings.Builder
	sb.WriteString("pie\n")
	for i := range wrapCount {
		sb.WriteString(`    "S`)
		sb.WriteByte(byte('A' + i))
		sb.WriteString(`" : 10` + "\n")
	}
	dWrap, err := ParseAndLayout(sb.String(), nil)
	if err != nil {
		t.Fatalf("%d-slice pie failed: %v", wrapCount, err)
	}
	firstTone := dWrap.Ops[0].Fill.Tone
	lastTone := dWrap.Ops[wrapCount-1].Fill.Tone
	if firstTone == lastTone {
		t.Fatalf("first and last slice share tone %d across 12 o'clock boundary", firstTone)
	}
}

func TestPieSmartPercentageFormatting(t *testing.T) {
	// Tiny non-zero slice should display "<1%", never "0%".
	tinySrc := `pie showData
    "主力" : 99.6
    "极小" : 0.4
`
	dTiny, err := ParseAndLayout(tinySrc, nil)
	if err != nil {
		t.Fatalf("tiny-slice pie failed: %v", err)
	}
	hasLt1 := false
	for _, lb := range dTiny.Labels {
		if strings.Contains(lb.Text, "<1%") {
			hasLt1 = true
		}
		if lb.Text == "0%" || strings.HasSuffix(lb.Text, "· 0%") {
			t.Fatalf("unexpected 0%% label for non-zero slice: %q", lb.Text)
		}
	}
	if !hasLt1 {
		t.Fatalf("expected <1%% label for 0.4%% slice, got %+v", dTiny.Labels)
	}

	// Three equal slices should display 33.3% rather than 33% (which sums to 99%).
	thirdsSrc := "pie\n  \"A\" : 1\n  \"B\" : 1\n  \"C\" : 1\n"
	dThirds, err := ParseAndLayout(thirdsSrc, nil)
	if err != nil {
		t.Fatalf("thirds pie failed: %v", err)
	}
	thirdsCount := 0
	for _, lb := range dThirds.Labels {
		if lb.Text == "33.3%" {
			thirdsCount++
		}
	}
	if thirdsCount < 3 {
		t.Fatalf("expected 33.3%% labels for equal thirds, got %d in %+v", thirdsCount, dThirds.Labels)
	}
}

func TestPieReportsOriginalSourceLineNumber(t *testing.T) {
	src := "pie\n\n%% comment\n  title Demo\n  \"A\" : 10\n\n\n  \"B\" : -3\n"
	_, err := ParseAndLayout(src, nil)
	if err == nil {
		t.Fatal("expected error for negative pie slice on line 8")
	}
	if !strings.Contains(err.Error(), "line 8:") {
		t.Fatalf("error = %q, want original source line 8", err.Error())
	}
}

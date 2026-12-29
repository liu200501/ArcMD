package editor

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The page lays headings out at the sizes its Page carries: a first H1 stays
// 8 larger than H1, and each level left at zero keeps its default.
func TestHeadingSizesComeFromPage(t *testing.T) {
	e := New("# 页面标题\n\n## 二级\n\n### 三级")
	e.layout(Options{Width: 900, Theme: ui.LightTheme(), Page: Page{HeadingSizes: [HeadingLevels]float32{40, 44}}})
	if len(e.rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(e.rows))
	}
	if got := e.rows[0].size; got != 48 {
		t.Errorf("page title = %v, want 48 (H1's 40 plus 8)", got)
	}
	if got := e.rows[1].size; got != 44 {
		t.Errorf("H2 = %v, want 44", got)
	}
	if got := e.rows[2].size; got != 20 {
		t.Errorf("H3 = %v, want its default 20", got)
	}
}

// A heading's leading and the room above and below it grow with its size, so a
// larger heading is neither clipped nor laid over the block before it.
func TestHeadingRoomFollowsSize(t *testing.T) {
	e := New("正文\n\n## 二级")
	e.layout(Options{Width: 900, Theme: ui.LightTheme(), Page: Page{HeadingSizes: [HeadingLevels]float32{0, 44}}})
	m := e.blockMetrics(e.Doc.Blocks[1], 800, false)
	if m.font.Size != 44 {
		t.Fatalf("H2 font = %v, want 44", m.font.Size)
	}
	if want := float32(30.8 / 22); math.Abs(float64(m.font.LineHeight-want)) > 1e-5 {
		t.Errorf("H2 leading = %v, want %v", m.font.LineHeight, want)
	}
	if m.top != 44 || m.bottom != 16 {
		t.Errorf("H2 room above %v and below %v, want 44 and 16", m.top, m.bottom)
	}
}

// Without heading sizes the page is laid out exactly as it was before they were
// settings: the page title on 34 and the body's headings on 26, 22, 20, 18, 16, 16.
func TestDefaultHeadingSizesUnchanged(t *testing.T) {
	e := New("# 一\n\n## 二\n\n### 三\n\n#### 四\n\n##### 五\n\n###### 六")
	e.layout(Options{Width: 900, Theme: ui.LightTheme()})
	want := []float32{34, 22, 20, 18, 16, 16}
	if len(e.rows) != len(want) {
		t.Fatalf("rows = %d, want %d", len(e.rows), len(want))
	}
	for i, w := range want {
		if got := e.rows[i].size; got != w {
			t.Errorf("heading %d = %v, want %v", i+1, got, w)
		}
	}
}

// Cards keep their own scale but follow the reader's sizes, so an embedded card
// tracks the page it sits in.
func TestCardHeadingMetricsFollowHeadingSizes(t *testing.T) {
	p := Page{HeadingSizes: [HeadingLevels]float32{52}}
	if size, _, top, bottom := p.compactCardHeadingMetrics(1); size != 34 || top != 24 || bottom != 10 {
		t.Errorf("compact H1 = %v on %v/%v, want 34 on 24/10", size, top, bottom)
	}
	if size, _, _, _ := p.expandedCardHeadingMetrics(2); size != 18 {
		t.Errorf("expanded H2 = %v, want its default 18", size)
	}
	if got := p.PageTitleSize(); got != 60 {
		t.Errorf("page title = %v, want 60 (H1's 52 plus 8)", got)
	}
}

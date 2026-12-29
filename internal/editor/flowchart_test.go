package editor

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/mermaid"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	"github.com/egoist/mygo/ui"
)

const hoverFlowMD = "```mermaid\nflowchart LR\n  A[Build] --> B[Test]\n  B --> C[Ship]\n  D[Notes]\n```\n\nAfter"

func TestFlowchartHoverFollowsPointer(t *testing.T) {
	e, tt := newTester(hoverFlowMD)
	r := e.rows[0]
	node := func(title string) (index int, center ui.Point) {
		b, _ := tt.Find("文档")
		for _, lb := range r.mermaid.Labels {
			if lb.Text != title {
				continue
			}
			s := r.mermaid.Shapes[lb.Shape-1]
			left := b.X + r.rect.X + (r.rect.W-r.mermaid.W*r.mermaidScale)/2
			return lb.Shape, ui.Point{
				X: left + (s.X+s.W/2)*r.mermaidScale,
				Y: b.Y + r.rect.Y + r.mermaidTop + (s.Y+s.H/2)*r.mermaidScale,
			}
		}
		t.Fatalf("no node %q", title)
		return 0, ui.Point{}
	}
	settle := func() {
		for range 6 {
			tt.Advance(40 * time.Millisecond)
			tt.Frame()
		}
	}

	build, at := node("Build")
	tt.MoveTo(at)
	tt.Frame()
	tt.Advance(40 * time.Millisecond)
	tt.Frame()
	if h := e.flowHover; h.node != build || h.linear <= 0 || h.linear >= 1 {
		t.Fatalf("the emphasis should fade in over the hovered node: %+v", h)
	}
	settle()
	if h := e.flowHover; h.linear != 1 || h.moving {
		t.Fatalf("the emphasis should settle: %+v", h)
	}
	test, _ := node("Test")
	ship, _ := node("Ship")
	if near := flowNeighbours(r.mermaid, build); !near[build] || !near[test] || near[ship] {
		t.Fatalf("only direct neighbours stay in focus: %v", near)
	}

	b, _ := tt.Find("文档")
	tt.MoveTo(ui.Point{X: at.X, Y: b.Y + r.rect.Y + r.rect.H + 30})
	tt.Frame()
	settle()
	if h := e.flowHover; h.node != 0 || h.linear != 0 {
		t.Fatalf("leaving the diagram should clear the emphasis: %+v", h)
	}

	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	tt.MoveTo(at)
	tt.Frame()
	if h := e.flowHover; h.node != build || h.linear != 1 {
		t.Fatalf("reduced motion should skip the fade: %+v", h)
	}
}

func TestFlowchartHoverInZoomPreview(t *testing.T) {
	e, tt := newTester(hoverFlowMD)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if !e.openMermaidPreview(e.rows[0].leaf.Block.ID) {
		t.Fatal("the preview should open")
	}
	tt.Frame()
	tt.Frame()
	canvas, ok := tt.Find("图表预览画布：滚轮缩放，拖动平移")
	if !ok {
		t.Fatal("no preview canvas")
	}
	v := &e.mermaidViewer
	s := v.diag.Shapes[0]
	left, top := canvas.X+(canvas.W-v.diag.W*v.shownScale)/2+v.shownPan.X, canvas.Y+(canvas.H-v.diag.H*v.shownScale)/2+v.shownPan.Y
	tt.MoveTo(ui.Point{X: left + (s.X+s.W/2)*v.shownScale, Y: top + (s.Y+s.H/2)*v.shownScale})
	tt.Frame()
	if v.hover.node != 1 || v.hover.linear != 1 {
		t.Fatalf("the node under the pointer should be emphasized: %+v", v.hover)
	}
	tt.MoveTo(ui.Point{X: canvas.X + 4, Y: canvas.Y + 4})
	tt.Frame()
	if v.hover.node != 0 {
		t.Fatalf("the emphasis should end on empty paper: %+v", v.hover)
	}
}

func TestFlowchartNodeKeepsItsTextOnTheWhiteboard(t *testing.T) {
	els, err := ConvertMermaidToWhiteboard("flowchart TB\n  subgraph S[Backend]\n    A[Gateway<br/>routes requests<br/>checks tokens]\n    B[Worker]\n  end\n  A -->|jobs| B\n  B -->|results| A", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var texts, edges []string
	for _, el := range els {
		switch el.Kind {
		case whiteboard.KindText:
			t.Errorf("text %q should belong to a shape or connector", el.Text)
		case whiteboard.KindArrow:
			edges = append(edges, el.Text)
			if el.Smooth || el.StartBinding == nil || el.StartBinding.FixedPoint == nil {
				t.Errorf("connector %q should keep its straight route", el.Text)
			}
		case whiteboard.KindFrame:
			if el.Name != "Backend" {
				t.Errorf("frame name = %q", el.Name)
			}
		default:
			texts = append(texts, el.Text)
		}
	}
	if got := strings.Join(texts, "|"); got != "Gateway\nroutes requests\nchecks tokens|Worker" {
		t.Errorf("node texts = %q", got)
	}
	if got := strings.Join(edges, "|"); got != "jobs|results" {
		t.Errorf("edge labels = %q", got)
	}
}

func TestTallDiagramStaysInsideTheZoomPreview(t *testing.T) {
	src := "```mermaid\nflowchart TB\n"
	for i := range 20 {
		src += fmt.Sprintf("  N%d --> N%d\n", i, i+1)
	}
	e, tt := newTester(src + "```\n")
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if !e.openMermaidPreview(e.rows[0].leaf.Block.ID) {
		t.Fatal("the preview should open")
	}
	for range 20 { // until the panel has faded in
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
	}
	canvas, ok := tt.Find("图表预览画布：滚轮缩放，拖动平移")
	if !ok {
		t.Fatal("no preview canvas")
	}
	if h := e.mermaidViewer.diag.H * e.mermaidViewer.shownScale; h <= canvas.H {
		t.Fatalf("the diagram is %v high and should not fit in %v", h, canvas.H)
	}
	// The panel's padding under the canvas stays blank.
	img := tt.Image()
	y := int(canvas.Y+canvas.H) + 6
	paper := img.RGBAAt(int(canvas.X)+2, y)
	for x := int(canvas.X) + 2; x < int(canvas.X+canvas.W)-2; x++ {
		if c := img.RGBAAt(x, y); c != paper {
			t.Fatalf("the diagram is drawn below the canvas at %d,%d: %v", x, y, c)
		}
	}
}

// tallDiagramRow paragraphs come before the diagram, so that the page can still
// scroll when a syntax error folds the preview.
const tallDiagramRow = 8

// openTallDiagram opens the source of a diagram that is higher than the page
// and puts the caret at the end of the given line, counted from the last.
func openTallDiagram(t *testing.T, first, line string, up int) (*Editor, *ui.Tester) {
	t.Helper()
	src := strings.Repeat("Before\n\n", tallDiagramRow) + "```mermaid\n" + first + "\n"
	for i := range 16 {
		src += fmt.Sprintf(line+"\n", i, i+1)
	}
	e, tt := newTester(src + "```\n\nAfter\n\nLast\n")
	bounds, _ := tt.Find("文档")
	r := e.rows[tallDiagramRow]
	at := ui.Point{X: bounds.X + r.rect.X + r.rect.W/2, Y: bounds.Y + r.rect.Y + r.mermaidTop + 12}
	for range 2 {
		tt.ClickAt(at)
		tt.Advance(time.Second)
		settleFrames(tt, 40)
	}
	if e.rows[tallDiagramRow].mermaidHidden {
		t.Fatal("the source should be open")
	}
	// The keys for the end of a line differ between platforms.
	leaf := e.rows[tallDiagramRow].leaf
	lines := strings.Split(leaf.Block.Text(), "\n")
	end := leaf.Start + len(strings.Join(lines[:len(lines)-up], "\n"))
	e.SetSelection(end, end)
	settleFrames(tt, 40)
	return e, tt
}

func settleFrames(tt *ui.Tester, n int) {
	for range n {
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
	}
}

func TestTallDiagramStaysReadableWhileEditing(t *testing.T) {
	e, _ := openTallDiagram(t, "flowchart TB", "  N%d --> N%d", 0)
	if r := e.rows[tallDiagramRow]; r.mermaidScale != 1 || r.mermaid.H < 1000 {
		t.Fatalf("a tall diagram that fits the page's width should keep its size: scale=%v diag=%vx%v", r.mermaidScale, r.mermaid.W, r.mermaid.H)
	}
}

func TestMermaidSourceStaysPutWhileTheDiagramChanges(t *testing.T) {
	for _, tc := range []struct {
		name, first, line string
		typed             []string
	}{
		{"a new node", "flowchart TB", "  N%d --> N%d", []string{"N8 --> Q --> N9"}},
		{"a syntax error", "sequenceDiagram", "  A->>B: %d to %d", []string{"A", "->>B: hi"}},
	} {
		e, tt := openTallDiagram(t, tc.first, tc.line, 4)
		tt.Key(0, ui.KeyEnter)
		settleFrames(tt, 40)
		want, ok := tt.TextCaret()
		if !ok {
			t.Fatal("no caret")
		}
		after := func() float32 {
			return e.rows[tallDiagramRow+1].rect.Y + e.motion.blocks[e.rows[tallDiagramRow+1].leaf.Owner].dy - e.Scroll.Y()
		}
		below := after()
		for _, s := range tc.typed {
			height := e.rows[tallDiagramRow].rect.H
			tt.Type(s)
			for frame := range 20 {
				tt.Frame()
				if c, _ := tt.TextCaret(); abs32(c.Y-want.Y) > 0.5 {
					t.Fatalf("%s: typing %q moved the line from %v to %v in frame %d", tc.name, s, want.Y, c.Y, frame)
				}
				if got := after(); abs32(got-below) > 0.5 {
					t.Fatalf("%s: typing %q moved the next block from %v to %v in frame %d", tc.name, s, below, got, frame)
				}
				tt.Advance(20 * time.Millisecond)
			}
			if e.rows[tallDiagramRow].rect.H == height {
				t.Fatalf("%s: typing %q should have changed the diagram's height", tc.name, s)
			}
		}
	}
}

// TestDiagramHoverKeepsMarkersHollow checks the pixels of an emphasized table:
// the ring of a cardinality symbol still shows the paper, and the rule under
// the header stays inside the card.
func TestDiagramHoverKeepsMarkersHollow(t *testing.T) {
	e, tt := newTester("```mermaid\nerDiagram\n  USER ||--o{ ORDER : has\n  USER {\n    int id PK\n  }\n  ORDER {\n    int id PK\n  }\n```\n\nAfter")
	tt.SetScale(4)
	tt.Frame()
	r := e.rows[0]
	d := r.mermaid
	b, _ := tt.Find("文档")
	left, top := b.X+r.rect.X+(r.rect.W-d.W*r.mermaidScale)/2, b.Y+r.rect.Y+r.mermaidTop
	at := func(x, y float32) ui.Point { return ui.Point{X: left + x*r.mermaidScale, Y: top + y*r.mermaidScale} }
	pixel := func(p ui.Point) [3]uint32 {
		cr, cg, cb, _ := tt.Image().At(int(p.X*4), int(p.Y*4)).RGBA()
		return [3]uint32{cr >> 8, cg >> 8, cb >> 8}
	}

	var ring ui.Point
	for _, op := range d.Ops {
		if op.Path > 0 && op.Verbs == nil && op.Fill.Kind == mermaid.InkPaper {
			ring = at(op.X+op.W/2, op.Y+op.H/2)
		}
	}
	if ring == (ui.Point{}) {
		t.Fatal("the relation should end in a ring")
	}
	table := d.Shapes[0]
	beside := at(table.X-0.5, table.Y+table.DividerY)
	paper, outside := pixel(ring), pixel(beside)

	tt.MoveTo(at(table.X+table.W/2, table.Y+table.H/2))
	for range 8 {
		tt.Frame()
		tt.Advance(40 * time.Millisecond)
	}
	tt.Frame()
	if e.flowHover.node != 1 || e.flowHover.linear != 1 {
		t.Fatalf("the table should be emphasized: %+v", e.flowHover)
	}
	if got := pixel(ring); got != paper {
		t.Errorf("the ring turned from %v to %v", paper, got)
	}
	if got := pixel(beside); got != outside {
		t.Errorf("the header rule reaches past the card: %v became %v", outside, got)
	}
}

func TestFlowchartRealFontParallelEdgeLabelsDoNotOverlap(t *testing.T) {
	src := "```mermaid\nflowchart LR\n" +
		"  FE[前端 / 业务系统] --> CAP[nlp-cap<br/>业务能力 + 模型调度]\n" +
		"  CAP -->|写作、总结、润色、排版等| DRAFT[plss-nlp-draft<br/>prompt + /chat 接口]\n" +
		"  CAP -->|问答、以文搜文| APP[plss-nlp-application<br/>问答、联网搜索、以文搜文、查重]\n" +
		"  CAP -->|文档入库| OFFLINE[plss-algorithm 离线算法服务]\n" +
		"  CAP -->|检索词转向量、检索结果重排| ONLINE[plss-algorithm 在线算法服务]\n" +
		"  CAP -->|生成内容| LLM[百度、阿里的大模型]\n" +
		"  CAP -->|文档任务| SPECIAL[单独部署的专用模型<br/>知识提取、元数据提取、智能分件等]\n" +
		"  CAP -->|校对、审核| AUDIT[校对和审核服务<br/>黑马校对、金山内容审核]\n" +
		"  CAP -->|文件处理| TOOLS[文档工具<br/>格式转换、OCR]\n" +
		"  APP -->|生成回答| DRAFT\n" +
		"  APP -->|向量化、重排、意图识别| ONLINE\n" +
		"  DRAFT --> ADAPTER[plss-model-adapter<br/>青丘推理镜像]\n" +
		"  DRAFT --> DS[DeepSeek]\n" +
		"```\n"
	e, _ := newTester(src)
	d := e.rows[0].mermaid
	if d == nil {
		t.Fatal("expected laid out flowchart")
	}
	for i := 0; i < len(d.Labels); i++ {
		for j := i + 1; j < len(d.Labels); j++ {
			a, b := d.Labels[i], d.Labels[j]
			if a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H {
				t.Errorf("overlapping labels %q (X=%.1f..%.1f Y=%.1f..%.1f) and %q (X=%.1f..%.1f Y=%.1f..%.1f)",
					a.Text, a.X, a.X+a.W, a.Y, a.Y+a.H, b.Text, b.X, b.X+b.W, b.Y, b.Y+b.H)
			}
		}
	}
	for _, lb := range d.Labels {
		if lb.Role != mermaid.RoleEdgeLabel {
			continue
		}
		for ni, s := range d.Shapes {
			if s.Role != mermaid.RoleNode {
				continue
			}
			if lb.X-4 < s.X+s.W && s.X < lb.X+lb.W+4 && lb.Y-1 < s.Y+s.H && s.Y < lb.Y+lb.H+1 {
				t.Errorf("edge label %q (X=%.1f..%.1f Y=%.1f..%.1f) overlaps node[%d] (X=%.1f..%.1f Y=%.1f..%.1f)",
					lb.Text, lb.X, lb.X+lb.W, lb.Y, lb.Y+lb.H, ni, s.X, s.X+s.W, s.Y, s.Y+s.H)
			}
		}
	}
}

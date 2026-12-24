package mermaid

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// A layered architecture diagram, the kind that used to be scaled down until
// its text was unreadable.
const layeredFlow = `graph TB
  subgraph S0["Clients"]
    WEB["Web app / Mobile app / Partner integrations"]
  end
  subgraph S1["1. Business platform"]
    CORE["core-platform<br/>gateway(8064) / record(8060) / system(8061)<br/>search(8062) / process(8063) / open(8065)"]
  end
  subgraph S2["2. Capability layer"]
    CAP["capability-integration (8086)<br/>Data processing / model scheduling / open API"]
    RAG["retrieval-service<br/>Recall / writing assistant / proofreading"]
  end
  subgraph S3["3. Applications"]
    APP["language-application<br/>Compare documents (8805) + answers (8810)"]
    DRAFT["draft-service<br/>Stage one: writing gateway<br/>Stage two: algorithm scheduling"]
  end
  subgraph S4["4. Models"]
    ADAPTER["model-adapter<br/>embedding(5377) / reranker(5277)"]
    ALGO["algorithm-service<br/>vector (8800/8801) / splitter / online (8816)"]
  end
  subgraph S5["5. Infrastructure"]
    PLUGIN["plugins<br/>config(8848) / convert(8091) / ocr(8090)"]
    STORE["storage<br/>Search / cache / queue / objects / SQL"]
  end
  WEB --> CORE
  WEB --> CAP
  WEB --> PLUGIN
  CORE --> CAP
  CORE --> PLUGIN
  CAP --> RAG
  CAP --> APP
  APP --> CAP
  CAP --> DRAFT
  CAP --> ALGO
  RAG --> CORE
  RAG --> DRAFT
  RAG --> ADAPTER
  RAG --> ALGO
  APP --> DRAFT
  APP --> ALGO
  DRAFT --> ADAPTER
  DRAFT --> ALGO
  CORE -.->|config| PLUGIN
  CORE -.->|data| STORE
  CAP -.->|config| PLUGIN
  CAP -.->|data| STORE
  APP -.->|cache| STORE
  RAG -.->|data| STORE`

func layoutFlow(t testing.TB, src string) Diagram {
	t.Helper()
	d, err := ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, src)
	}
	return d
}

func shapesOf(d Diagram, role Role) []ShapeOp {
	var out []ShapeOp
	for _, s := range d.Shapes {
		if s.Role == role {
			out = append(out, s)
		}
	}
	return out
}

func assertFlowchartReadable(t *testing.T, d Diagram) {
	t.Helper()
	assertDiagramBounds(t, d)
	assertNoOverlap(t, shapesOf(d, RoleNode))
	assertNoLabelOverlap(t, d.Labels)
	assertNoPathCutsNonEndpointNodes(t, d)
	assertNoEdgeLabelOverlapsNode(t, d)
}

func TestFlowchartLayeredDiagramFitsThePage(t *testing.T) {
	d := layoutFlow(t, layeredFlow)
	assertFlowchartReadable(t, d)
	assertNoOverlap(t, shapesOf(d, RoleSubgraph))
	if d.W > flowTargetW {
		t.Fatalf("diagram is %.0f wide, want at most %.0f", d.W, flowTargetW)
	}
	// Edges keep clear of the titles of subgraphs they pass.
	for _, lb := range d.Labels {
		if lb.Role != RoleSubgraph {
			continue
		}
		box := ShapeOp{X: lb.X, Y: lb.Y, W: lb.W, H: lb.H}
		for _, p := range d.Paths {
			for i := 1; i < len(p.Points); i++ {
				if segmentCutsRectInterior(p.Points[i-1], p.Points[i], box, 0) {
					t.Errorf("an edge crosses the title %q", lb.Text)
				}
			}
		}
	}
}

func TestFlowchartWrapsLongNodeText(t *testing.T) {
	long := strings.Repeat("schedule the retraining job and ", 8)
	d := layoutFlow(t, "flowchart LR\n  A[Title<br/>"+long+"] --> B[Next] --> C[Last]")
	assertFlowchartReadable(t, d)
	if d.W > flowTargetW {
		t.Fatalf("diagram is %.0f wide", d.W)
	}
	var parts []string
	for _, lb := range d.Labels {
		if lb.Shape == 1 {
			parts = append(parts, lb.Text)
		}
	}
	if len(parts) < 2 || parts[0] != "Title" {
		t.Fatalf("the title and details should be separate labels: %q", parts)
	}
	got := strings.Join(strings.Fields(strings.Join(parts[1:], " ")), " ")
	if got != strings.TrimSpace(long) {
		t.Fatalf("wrapping changed the text: %q", got)
	}
}

func TestFlowchartMergesPlainEdgesAndPairs(t *testing.T) {
	d := layoutFlow(t, "flowchart TB\n  A --> Z\n  B --> Z\n  C --> Z\n  C -->|named| Z")
	ends := map[[2]float32]int{}
	for _, p := range d.Paths[:3] {
		ends[p.Points[len(p.Points)-1]]++
	}
	if len(ends) == 3 {
		t.Errorf("edges to one target should share an end: %v", ends)
	}
	named := d.Paths[3].Points
	if ends[named[len(named)-1]] > 0 {
		t.Errorf("a labelled edge needs its own end")
	}

	d = layoutFlow(t, "flowchart LR\n  A --> B\n  B --> A")
	if len(d.Paths) != 1 || d.Paths[0].StartMarker != MarkerArrow || d.Paths[0].EndMarker != MarkerArrow {
		t.Errorf("a pair of opposite edges should become one: %+v", d.Paths)
	}
}

func TestFlowchartTones(t *testing.T) {
	d := layoutFlow(t, "flowchart LR\n  Q{Ok?} --> A\n  subgraph One\n    subgraph Inner\n      A\n    end\n  end\n  subgraph Two\n    B\n  end\n  A --> B")
	tone := map[string]uint8{}
	for _, lb := range d.Labels {
		if lb.Role == RoleSubgraph {
			tone[lb.Text] = lb.Ink.Tone
		}
	}
	if tone["One"] != 1 || tone["Inner"] != 1 || tone["Two"] != 2 {
		t.Errorf("top-level subgraphs take tones in order, and share them with nested ones: %v", tone)
	}
	for _, op := range d.Ops {
		if op.Shape == 0 || d.Shapes[op.Shape-1].Kind != ShapeDiamond {
			continue
		}
		if op.Fill != (Ink{InkToneFill, toneOrange}) {
			t.Errorf("a loose decision should be tinted: %+v", op.Fill)
		}
	}
}

// Lines that cross must not read as a junction: the horizontal one is open
// there, and every line is open under its label.
func TestFlowchartEdgeGaps(t *testing.T) {
	d := Diagram{
		Paths: []PathOp{
			{Points: [][2]float32{{0, 50}, {100, 50}}},
			{Points: [][2]float32{{40, 0}, {40, 100}}},
		},
		Labels: []LabelOp{{Role: RoleEdgeLabel, X: 70, Y: 44, W: 10, H: 12, Path: 1}},
	}
	gaps := flowEdgeGaps(&d, []int32{0, 1})
	if len(gaps[0]) != 2 || len(gaps[1]) != 0 {
		t.Fatalf("gaps = %v", gaps)
	}
	covers := func(at float32) bool {
		return slices.ContainsFunc(gaps[0], func(g [2]float32) bool { return g[0] <= at && at <= g[1] })
	}
	if !covers(40) || !covers(75) || covers(55) {
		t.Fatalf("gaps = %v", gaps[0])
	}
	if gaps := flowEdgeGaps(&d, []int32{0, 0}); len(gaps[0]) != 1 {
		t.Fatalf("merging lines should stay joined: %v", gaps)
	}
}

func randomFlow(seed uint64, dir string, nodes int) string {
	r := rand.New(rand.NewPCG(seed, 7))
	var b strings.Builder
	fmt.Fprintf(&b, "flowchart %s\n", dir)
	shapes := []string{"[%s]", "(%s)", "([%s])", "{%s}", "[(%s)]", "{{%s}}", "[/%s/]", "((%s))", "[[%s]]"}
	groups := r.IntN(4)
	for g := range groups {
		fmt.Fprintf(&b, "  subgraph G%d[Group number %d]\n", g, g)
		for i := g; i < nodes; i += groups + 1 {
			fmt.Fprintf(&b, "    N%d\n", i)
		}
		b.WriteString("  end\n")
	}
	for i := range nodes {
		label := fmt.Sprintf("Step %d", i)
		if r.IntN(3) == 0 {
			label += "<br/>with some more detail"
		}
		fmt.Fprintf(&b, "  N%d"+shapes[r.IntN(len(shapes))]+"\n", i, label)
	}
	for i := 1; i < nodes; i++ {
		link := []string{"-->", "-.->", "==>", "-->|label|", "---"}[r.IntN(5)]
		fmt.Fprintf(&b, "  N%d %s N%d\n", r.IntN(i), link, i)
		if r.IntN(4) == 0 {
			fmt.Fprintf(&b, "  N%d --> N%d\n", r.IntN(nodes), r.IntN(nodes))
		}
	}
	return b.String()
}

func TestFlowchartRandomLayoutsStayReadable(t *testing.T) {
	for _, dir := range []string{"TB", "BT", "LR", "RL"} {
		for seed := range uint64(40) {
			src := randomFlow(seed, dir, 4+int(seed)%12)
			t.Run(fmt.Sprintf("%s/%d", dir, seed), func(t *testing.T) {
				d := layoutFlow(t, src)
				assertDiagramBounds(t, d)
				assertNoOverlap(t, shapesOf(d, RoleNode))
				assertNoPathCutsNonEndpointNodes(t, d)
				if t.Failed() {
					t.Log(src)
				}
				for _, p := range d.Paths {
					for i := 1; i < len(p.Points); i++ {
						if a, b := p.Points[i-1], p.Points[i]; abs32(a[0]-b[0]) > 0.5 && abs32(a[1]-b[1]) > 0.5 {
							t.Fatalf("edge %v has a slanted piece\n%s", p.Points, src)
						}
					}
				}
			})
		}
	}
}

func BenchmarkFlowchartLayout(b *testing.B) {
	for name, src := range map[string]string{"layered": layeredFlow, "100nodes": randomFlow(3, "TB", 100)} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				layoutFlow(b, src)
			}
		})
	}
}

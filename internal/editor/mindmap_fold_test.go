package editor

import (
	"fmt"
	"image/color"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/uitest"
	"github.com/egoist/mygo/ui"
)

// branchedMap is a document whose branches are tall enough that folding one
// moves the middle of the map.
func branchedMap() string {
	var b strings.Builder
	b.WriteString("# Root\n")
	for i := 1; i <= 4; i++ {
		fmt.Fprintf(&b, "\n## Branch %d\n\n- Leaf %d-1\n  - Twig %d-1\n  - Twig %d-2\n- Leaf %d-2\n- Leaf %d-3\n", i, i, i, i, i, i)
	}
	return b.String()
}

// mapTester shows the map of a document on its own in a pane of the given size,
// with the named nodes folded from the start.
func mapTester(markdown string, bothSides bool, w, h float32, folded ...string) (*Editor, *MindMap, *ui.Tester) {
	ed, m := New(markdown), &MindMap{}
	for _, b := range ed.Doc.Blocks {
		if slices.Contains(folded, b.Text()) {
			m.tree.SetFolded(b.ID, true)
		}
	}
	tt := ui.NewTester(func() {
		m.View(ed, Options{Theme: ui.Current().Theme()}, w, nil, bothSides, nil, "", nil)
	}, w, h)
	tt.Frame()
	tt.Frame()
	return ed, m, tt
}

func mapNode(t *testing.T, tt *ui.Tester, name string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(name)
	if !ok {
		t.Fatalf("%s is not on the map", name)
	}
	return r
}

// clickFoldDot clicks the dot at the outer end of a node, away from the root.
func clickFoldDot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	r := mapNode(t, tt, name)
	x := r.X + r.W + 6
	if r.X < mapNode(t, tt, "Root").X {
		x = r.X - 6
	}
	tt.ClickAt(ui.Point{X: x, Y: r.Y + r.H/2})
}

// sameSpot reports whether a node stayed where its parent's line meets it.
func sameSpot(was, now ui.Rect, left bool) bool {
	if left {
		was.X, now.X = was.X+was.W, now.X+now.W
	}
	return math.Abs(float64(now.X-was.X)) < .5 && math.Abs(float64(now.Y-was.Y)) < .5
}

// caretAfter puts the caret behind the text of a block.
func caretAfter(t *testing.T, ed *Editor, text string) {
	t.Helper()
	for _, b := range ed.Doc.Blocks {
		if b.Text() == text {
			leaf, _ := ed.Engine.LeafByID(b.ID)
			ed.SetSelection(leaf.End, leaf.End)
			ed.sync()
			return
		}
	}
	t.Fatalf("no block %q", text)
}

func mapCentered(m *MindMap) bool {
	return math.Abs(float64(m.panX-(m.viewW-m.tree.Width*m.zoom)/2)) < 1 && math.Abs(float64(m.panY-(m.viewH-m.tree.Height*m.zoom)/2)) < 1
}

// Whatever folds or opens a branch, the node it was done at stays where it is,
// then and as later changes refresh the map.
func TestMapFoldKeepsItsNodeInPlace(t *testing.T) {
	menu := func(fold, open string) func(*testing.T, *ui.Tester, string, bool) {
		return func(t *testing.T, tt *ui.Tester, name string, folded bool) {
			t.Helper()
			if err := tt.RightClick(name); err != nil {
				t.Fatal(err)
			}
			item := fold
			if folded {
				item = open
			}
			if err := uitest.ChooseMenuItem(tt, item); err != nil {
				t.Fatalf("%v: %q", err, uitest.Menu(tt))
			}
		}
	}
	ways := map[string]func(t *testing.T, tt *ui.Tester, name string, folded bool){
		"dot": func(t *testing.T, tt *ui.Tester, name string, _ bool) {
			t.Helper()
			clickFoldDot(t, tt, name)
		},
		"space": func(t *testing.T, tt *ui.Tester, name string, _ bool) {
			t.Helper()
			if err := tt.Focus(name); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeySpace)
		},
		"menu":        menu("折叠子分支", "展开子分支"),
		"menu, below": menu("折叠所有子分支", "展开所有子分支"),
	}
	for way, toggle := range ways {
		for _, bothSides := range []bool{false, true} {
			for _, view := range []string{"fitted", "moved", "at its end"} {
				t.Run(fmt.Sprintf("%s/both sides %v/%s", way, bothSides, view), func(t *testing.T) {
					height, names := float32(720), []string{"Branch 1", "Branch 2", "Branch 4"}
					if view == "at its end" {
						height, names = 300, names[2:]
					}
					ed, m, tt := mapTester(branchedMap(), bothSides, 760, height)
					switch view {
					case "moved":
						tt.Scroll(ui.Point{X: 380, Y: 200}, 12, 24)
					case "at its end":
						tt.Scroll(ui.Point{X: 380, Y: 200}, 0, 5000)
					}
					tt.Frame()
					for _, name := range names {
						root, _ := tt.Find("Root")
						left := bothSides && mapNode(t, tt, name).X < root.X
						for _, folded := range []bool{false, true} {
							was := mapNode(t, tt, name)
							toggle(t, tt, name, folded)
							tt.Frame()
							if m.HasFolded() == folded {
								t.Fatalf("%s: folded = %v after the toggle", name, folded)
							}
							if now := mapNode(t, tt, name); !sameSpot(was, now, left) {
								t.Fatalf("%s moved by %+.1f,%+.1f; folded before = %v", name, now.X-was.X, now.Y-was.Y, folded)
							}
							// Nor may a later change take the map back to its middle.
							caretAfter(t, ed, name)
							ed.ReplaceText(nil, "!")
							tt.Frame()
							name += "!"
							if now := mapNode(t, tt, name); !sameSpot(was, now, left) {
								t.Fatalf("%s moved from %v to %v as its text was edited", name, was, now)
							}
						}
					}
					if w := tt.OwnedWrites(); len(w) > 0 {
						t.Fatalf("signals written while the map was built: %q", w)
					}
				})
			}
		}
	}
}

// Writing in another branch after a fold must not push that branch away.
func TestMapStaysPutForWritingAfterFold(t *testing.T) {
	for _, fold := range []string{"Branch 1", "Branch 4"} {
		ed, _, tt := mapTester(branchedMap(), false, 760, 720)
		clickFoldDot(t, tt, fold)
		tt.Frame()
		caretAfter(t, ed, "Leaf 2-3")
		tt.Frame()
		was := mapNode(t, tt, "Leaf 2-3")
		ed.Engine.Enter(false)
		ed.sync()
		tt.Frame()
		ed.ReplaceText(nil, "New leaf")
		tt.Frame()
		if now := mapNode(t, tt, "Leaf 2-3"); !sameSpot(was, now, false) {
			t.Fatalf("with %s folded, Leaf 2-3 moved from %v to %v as a leaf was added after it", fold, was, now)
		}
		mapNode(t, tt, "New leaf")
	}
}

// The right arrow opens a folded branch on its way to the first child.
func TestMapArrowOpensBranchInPlace(t *testing.T) {
	_, _, tt := mapTester(branchedMap(), false, 760, 720)
	for _, name := range []string{"Branch 2", "Branch 1"} {
		clickFoldDot(t, tt, name)
		tt.Frame()
	}
	if err := tt.Focus("Branch 2"); err != nil {
		t.Fatal(err)
	}
	was := mapNode(t, tt, "Branch 2")
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	tt.Frame()
	if !tt.Focused("Leaf 2-1") {
		t.Fatal("the arrow did not open the branch and move into it")
	}
	if now := mapNode(t, tt, "Branch 2"); !sameSpot(was, now, false) {
		t.Fatalf("the opened node moved from %v to %v", was, now)
	}
}

// The branch the caret was just put in folds as any other.
func TestMapFoldsBranchWithCaret(t *testing.T) {
	ed, m, tt := mapTester(branchedMap(), false, 760, 720)
	caretAfter(t, ed, "Leaf 2-2")
	tt.Frame()
	clickFoldDot(t, tt, "Branch 2")
	tt.Frame()
	if !m.HasFolded() {
		t.Fatal("the branch with the caret did not fold")
	}
}

// The dotted paper stays under the node, too.
func TestMapFoldLeavesPaperInPlace(t *testing.T) {
	_, _, tt := mapTester(branchedMap(), false, 760, 720)
	box, _ := tt.Find("思维导图画布")
	root := mapNode(t, tt, "Root")
	before := tt.Image()
	clickFoldDot(t, tt, "Branch 1")
	tt.Frame()
	after := tt.Image()
	differ := func(a, b color.RGBA) bool { return max(a.R, b.R)-min(a.R, b.R) > 2 }
	blank, dots := before.RGBAAt(int(box.X)+1, int(box.Y)+1), 0
	for y := int(box.Y) + 1; y < int(box.Y+box.H)-1; y++ {
		for x := int(box.X) + 1; x < int(root.X)-8; x++ {
			if differ(before.RGBAAt(x, y), after.RGBAAt(x, y)) {
				t.Fatalf("the paper changed at %d,%d", x, y)
			}
			if differ(before.RGBAAt(x, y), blank) {
				dots++
			}
		}
	}
	if dots == 0 {
		t.Fatal("the paper has no dots to compare")
	}
}

// A level that hides the selected node shows the branch it is in, not the place
// where the node was.
func TestMapDepthMenuKeepsMapInView(t *testing.T) {
	var doc strings.Builder
	doc.WriteString("# Root\n")
	for i := 1; i <= 16; i++ {
		fmt.Fprintf(&doc, "\n## Branch %d\n\n- A leaf with a longer text\n  - A twig with a longer text\n    - Tip %d with a longer text\n", i, i)
	}
	for _, bothSides := range []bool{false, true} {
		ed, m, tt := mapTester(doc.String(), bothSides, 360, 240)
		caretAfter(t, ed, "Tip 16 with a longer text")
		tt.Frame()
		box, _ := tt.Find("思维导图画布")
		tt.Scroll(ui.Point{X: box.X + 100, Y: box.Y + 100}, 0, 10)
		tt.Frame()
		tt.RightClickAt(ui.Point{X: box.X + 4, Y: box.Y + box.H - 4})
		tt.Frame()
		for _, item := range []string{"显示层级", "仅显示第 1 层"} {
			if err := uitest.ChooseMenuItem(tt, item); err != nil {
				t.Fatalf("%v: %q", err, uitest.Menu(tt))
			}
		}
		tt.Frame()
		if !m.HasFolded() {
			t.Fatal("the menu did not fold the map")
		}
		mapInView(t, tt, "showing its first level only")
		if r := mapNode(t, tt, "Branch 16"); r.Y < box.Y || r.Y+r.H > box.Y+box.H {
			t.Fatalf("the branch with the caret is at %v, outside the pane %v", r, box)
		}
	}
}

// Following the caret to another part of the map shows that part, not only the
// node the caret is in.
func TestMapFollowsCaretToAllNodesThere(t *testing.T) {
	for _, moved := range []bool{false, true} {
		ed, _, tt := mapTester(branchedMap(), false, 480, 200)
		if moved {
			tt.Scroll(ui.Point{X: 240, Y: 120}, 0, 10)
			tt.Frame()
		}
		for _, branch := range []string{"4", "1", "4"} {
			caretAfter(t, ed, "Leaf "+branch+"-2")
			tt.Frame()
			tt.Frame()
			for _, name := range []string{"Branch " + branch, "Leaf " + branch + "-1", "Leaf " + branch + "-2", "Leaf " + branch + "-3"} {
				mapNode(t, tt, name)
			}
		}
	}
}

// Rich nodes get their size only once they are first shown, which lays the map
// out again after the branch opened.
func TestMapUnfoldStaysPutAsNodesAreMeasured(t *testing.T) {
	code := "```go\n" + strings.Repeat("fmt.Println(\"line\")\n", 12) + "```\n\n"
	_, m, tt := mapTester("# Root\n\n## First\n\n"+code+code+"## Second\n\n"+code+"## Third\n\n- Leaf", false, 760, 720, "First", "Second", "Third")
	for _, name := range []string{"Second", "First"} {
		was := mapNode(t, tt, name)
		height := m.tree.Height
		clickFoldDot(t, tt, name)
		for i := range 6 {
			if now := mapNode(t, tt, name); !sameSpot(was, now, false) {
				t.Fatalf("frame %d: %s moved by %+.1f,%+.1f", i, name, now.X-was.X, now.Y-was.Y)
			}
			tt.Frame()
		}
		if m.tree.Height < height+100 {
			t.Fatalf("the code under %s was not measured: the map grew from %v to %v", name, height, m.tree.Height)
		}
	}
}

// Only a few rich nodes are measured per frame, but a branch with more of them
// shows them all soon after it opens.
func TestMapUnfoldMeasuresAllNodes(t *testing.T) {
	var doc strings.Builder
	doc.WriteString("# Root\n\n## Branch\n")
	for i := range 2*mapPrepareBudget + 3 {
		fmt.Fprintf(&doc, "\nText with **bold** %d\n", i)
	}
	_, m, tt := mapTester(doc.String(), false, 760, 1200, "Branch")
	was := mapNode(t, tt, "Branch")
	clickFoldDot(t, tt, "Branch")
	tt.Frame()
	if now := mapNode(t, tt, "Branch"); m.HasFolded() || !sameSpot(was, now, false) {
		t.Fatalf("folded = %v, moved from %v to %v", m.HasFolded(), was, now)
	}
	for _, item := range m.items {
		if body := m.bodies[item.ID]; body != nil && body.editor == nil {
			t.Fatalf("%q was not measured", item.Text)
		}
	}
}

// The map is fitted to the measured sizes of its rich nodes, not to the first
// estimates.
func TestMapFitsItsMeasuredNodes(t *testing.T) {
	_, m, tt := mapTester("# Root\n\nText with **bold** and `code`.\n\n## First\n\n```go\nx := 1\n```\n\n## Second\n\n| A | B |\n| --- | --- |\n| 1 | 2 |", false, 610, 820)
	fitted := func(after string) {
		t.Helper()
		if want := min(1, m.viewW/m.tree.Width, m.viewH/m.tree.Height); m.zoom != want || !mapCentered(m) {
			t.Fatalf("zoom %v at %v,%v after %s; want %v in the middle", m.zoom, m.panX, m.panY, after, want)
		}
	}
	fitted("opening")
	for _, side := range []string{"双侧布局", "单侧布局"} {
		if err := tt.Click(side); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		fitted("choosing " + side)
	}
}

// A fold only holds the map still until the whole map is arranged anew.
func TestMapCentersAgainAfterFold(t *testing.T) {
	click := func(name string) func(*testing.T, *ui.Tester) {
		return func(t *testing.T, tt *ui.Tester) {
			t.Helper()
			if err := tt.Click(name); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, arrange := range map[string]func(*testing.T, *ui.Tester){
		"center":     click("居中并适应画布"),
		"unfold all": click("全部展开"),
		"both sides": click("双侧布局"),
		"resize":     func(_ *testing.T, tt *ui.Tester) { tt.Resize(900, 640) },
	} {
		t.Run(name, func(t *testing.T) {
			// Folding the only deep branch makes the map narrower.
			ed, m, tt := mapTester("# Root\n\n## Deep\n\n- Leaf\n  - A twig that makes the map wide\n\n## Flat", false, 760, 720)
			clickFoldDot(t, tt, "Deep")
			ed.RefreshResources()
			tt.Frame()
			if mapCentered(m) {
				t.Fatal("the fold did not hold the map")
			}
			arrange(t, tt)
			tt.Frame()
			tt.Frame()
			if !mapCentered(m) {
				t.Fatalf("the map is at %v,%v, not in the middle of its pane", m.panX, m.panY)
			}
		})
	}
}

// The toolbar offers to open what is folded, however it was folded.
func TestMapFoldButtonFollowsFoldDot(t *testing.T) {
	_, _, tt := mapTester(branchedMap(), false, 640, 480)
	for _, want := range []string{"全部展开", "折叠分支"} {
		clickFoldDot(t, tt, "Branch 1")
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("the toolbar does not offer %q", want)
		}
	}
}

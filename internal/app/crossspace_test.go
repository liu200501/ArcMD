package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/uitest"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

// exists reports whether rel is a file or folder of sp's folder.
func exists(sp *space.Space, rel string) bool {
	_, err := os.Stat(filepath.Join(sp.Root, filepath.FromSlash(rel)))
	return err == nil
}

// pressRow presses the row of rel and starts dragging it.
func pressRow(t *testing.T, a *App, tt *ui.Tester, rel string) (float32, float32) {
	t.Helper()
	tt.Frame()
	for _, r := range a.rows {
		if r.rel == rel {
			x, y := r.r.X+20, r.r.Y+r.r.H/2
			tt.Press(ui.Point{X: x, Y: y}, 0)
			tt.MoveTo(ui.Point{X: x, Y: y + 6})
			tt.Frame()
			return x, y + 6
		}
	}
	t.Fatalf("no row %s", rel)
	return 0, 0
}

// glide moves the pointer from (x0, y0) to (x1, y1) in steps.
func glide(tt *ui.Tester, x0, y0, x1, y1 float32) {
	for i := 1; i <= 6; i++ {
		k := float32(i) / 6
		tt.MoveTo(ui.Point{X: x0 + (x1-x0)*k, Y: y0 + (y1-y0)*k})
		tt.Frame()
	}
}

func TestMoveToSpaceMenu(t *testing.T) {
	a, tt := newTestApp(t)
	home := a.state.ActiveSpace()
	work := a.state.Add("Work", t.TempDir())
	a.modelChanged()
	tt.Frame()
	tt.Advance(time.Second)
	if err := tt.RightClick("Ideas"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, "移到空间", work.Icon+" Work"); err != nil {
		t.Fatalf("%v; menu %q", err, uitest.Menu(tt))
	}
	tt.Frame()
	if exists(home, "Journal/Ideas.md") || !exists(work, "Ideas.md") {
		t.Fatal("the document did not move to Work")
	}
	// The undo toast names the document; the list must not.
	if a.state.ActiveSpace() != home || vault.Find(a.tree, "Journal/Ideas.md") != nil || !tt.HasText("已移到空间「Work」") {
		t.Fatal("moving a closed document switched spaces or kept its row")
	}
}

func TestMoveOpenDocumentFollows(t *testing.T) {
	a, tt := newTestApp(t)
	work := a.state.Add("Work", t.TempDir())
	os.WriteFile(filepath.Join(work.Root, "Ideas.md"), []byte("taken"), 0o644)
	a.open("Journal/Ideas.md")
	tt.Advance(time.Second)
	a.history = append(a.history, place{a.state.Spaces[0].ID, "Journal/Ideas.md"})
	if a.moveAcross(a.state.Spaces[0].ID, "Journal", work.ID, "") != "Journal" {
		t.Fatal("the folder did not move")
	}
	tt.Advance(time.Second)
	if a.state.ActiveSpace() != work || a.doc.space != work || a.doc.rel != "Journal/Ideas.md" {
		t.Fatalf("the window did not follow the open document: %q in %s", a.doc.rel, a.state.ActiveSpace().Name)
	}
	if !work.IsExpanded("Journal") || a.history[len(a.history)-1].space != work.ID {
		t.Error("the folder's state or the history stayed behind")
	}
	if !tt.HasText("Ideas") {
		t.Errorf("Work does not list the moved folder: %q", tt.Texts())
	}
}

func dragRowToSpaceIcon(t *testing.T, a *App, tt *ui.Tester, rel string, dst *space.Space) ui.Point {
	t.Helper()
	a.modelChanged()
	settle(tt)
	icon, ok := tt.Find("切换到 " + dst.Name)
	if !ok {
		t.Fatalf("no space icon for %s", dst.Name)
	}
	at := icon.Center()
	x, y := pressRow(t, a, tt, rel)
	glide(tt, x, y, at.X, at.Y)
	return at
}

func TestDragOntoSpaceIcon(t *testing.T) {
	a, tt := newTestApp(t)
	home := a.state.ActiveSpace()
	work := a.state.Add("Work", t.TempDir())
	at := dragRowToSpaceIcon(t, a, tt, "Journal/Ideas.md", work)
	if a.spaceSpring.id != work.ID {
		t.Fatal("the icon does not take the drag")
	}
	if g := a.dragGrab; !g.active || g.x+g.grabX != at.X || g.y+g.grabY != at.Y {
		t.Errorf("drag card stopped at (%g, %g) before the space icon at %v", g.x+g.grabX, g.y+g.grabY, at)
	}
	// Pausing between the icons keeps the card under the pointer and
	// cancels the pending switch. The destination can then be re-entered.
	homeIcon, ok := tt.Find("切换到 " + home.Name)
	if !ok {
		t.Fatal("no source space icon")
	}
	gap := ui.Point{X: (homeIcon.Center().X + at.X) / 2, Y: at.Y}
	tt.MoveTo(gap)
	tt.Advance(spaceSpringDelay)
	if g := a.dragGrab; g.x+g.grabX != gap.X || g.y+g.grabY != gap.Y || a.state.ActiveSpace() != home {
		t.Fatal("the drag stopped or switched spaces between icons")
	}
	tt.MoveTo(at)
	tt.Release(at)
	tt.Frame()
	if !exists(work, "Ideas.md") || exists(home, "Journal/Ideas.md") || a.state.ActiveSpace() != home {
		t.Fatal("letting go on the icon did not move the document there")
	}
	if a.dragGrab.active || a.carried != nil || a.listDrop != nil {
		t.Errorf("space icon drop left drag state behind: grab=%+v carried=%+v drop=%+v", a.dragGrab, a.carried, a.listDrop)
	}
}

func TestCancelDragAfterSpaceSpring(t *testing.T) {
	a, tt := newTestApp(t)
	home := a.state.ActiveSpace()
	work := a.state.Add("Work", t.TempDir())
	dragRowToSpaceIcon(t, a, tt, "Journal/Ideas.md", work)
	tt.Advance(spaceSpringDelay + time.Second)
	if a.state.ActiveSpace() != work {
		t.Fatal("space did not open while dragging")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(dragSettleDur + time.Second/60)
	if a.carrying != nil || a.dragGrab.active || a.listDrop != nil {
		t.Errorf("cancel left a drag active outside its source space: carrying=%+v grab=%+v drop=%+v", a.carrying, a.dragGrab, a.listDrop)
	}
	if !exists(home, "Journal/Ideas.md") || exists(work, "Ideas.md") {
		t.Fatal("cancel moved the file")
	}
}

func TestDropInSpaceWhileItSlidesIntoView(t *testing.T) {
	a, tt := newTestApp(t)
	home := a.state.ActiveSpace()
	work := a.state.Add("Work", t.TempDir())
	icon := dragRowToSpaceIcon(t, a, tt, "Journal/Ideas.md", work)
	tt.Advance(spaceSpringDelay + 200*time.Millisecond)
	if a.state.ActiveSpace() != work || !a.pager.moving() {
		t.Fatal("expected Work to be sliding into view")
	}
	// The right side of Work's empty tree is already visible.
	target := ui.Point{X: sidebarWidth - 30, Y: icon.Y - 100}
	tt.MoveTo(target)
	tt.Release(target)
	tt.Advance(time.Second)
	if !exists(work, "Ideas.md") || exists(home, "Journal/Ideas.md") {
		t.Fatal("releasing over the visible destination during the slide lost the drop")
	}
	if a.dragGrab.active || a.dragSettle.active {
		t.Fatalf("cross-space drag did not finish: grab=%+v settle=%+v", a.dragGrab, a.dragSettle)
	}
}

func TestDragHoldsOnSpaceIconThenDrops(t *testing.T) {
	a, tt := newTestApp(t)
	home := a.state.ActiveSpace()
	work := a.state.Add("Work", t.TempDir())
	os.MkdirAll(filepath.Join(work.Root, "Inbox"), 0o755)
	icon := dragRowToSpaceIcon(t, a, tt, "Journal/Ideas.md", work)
	tt.Advance(spaceSpringDelay + 100*time.Millisecond)
	tt.Frame()
	if a.state.ActiveSpace() != work {
		t.Fatal("resting on the icon did not open Work")
	}
	tt.Advance(time.Second) // the pager settles
	tt.Frame()
	row := func() ui.Rect {
		for _, r := range a.rows {
			if r.rel == "Inbox" {
				return r.r
			}
		}
		t.Fatalf("Work's list has no Inbox row: %+v", a.rows)
		return ui.Rect{}
	}
	// Into the list first: its pinned placeholder opens and moves the rows.
	inbox := row()
	glide(tt, icon.X, icon.Y, inbox.X+40, inbox.Y+inbox.H/2)
	tt.Advance(time.Second)
	tt.Frame()
	inbox = row()
	tt.MoveTo(ui.Point{X: inbox.X + 40, Y: inbox.Y + inbox.H/2})
	tt.Frame()
	if a.carried == nil || a.carried.rel != "Journal/Ideas.md" {
		t.Fatal("the drag from Personal is not carried into Work")
	}
	if d := a.listDrop; d == nil || d.kind != dropInto || d.parent != "Inbox" {
		t.Fatalf("drop over Inbox = %+v", a.listDrop)
	}
	tt.Release(ui.Point{X: inbox.X + 40, Y: inbox.Y + inbox.H/2})
	tt.Frame()
	if !exists(work, "Inbox/Ideas.md") || exists(home, "Journal/Ideas.md") {
		t.Fatal("the document did not land in Work's Inbox")
	}
	tt.Frame()
	if a.carried != nil {
		t.Error("the carried row outlived the drag")
	}
}

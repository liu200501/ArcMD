package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/spacegit"
	"github.com/egoist/mygo/ui"
)

func countAppRemakes(remakes []ui.Remake, file string) map[string]int {
	suffix := "/internal/app/" + file + ":"
	counts := map[string]int{}
	for _, r := range remakes {
		if r.Remade() && strings.Contains(r.At, suffix) {
			counts[r.At] += r.Runs
		}
	}
	return counts
}

func stepAnimationFrames(tt *ui.Tester, frames int) {
	for range frames {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
}

func seedDeskRemakeSpace(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a, tt := newTestApp(t)
	dir := root(a)
	base := time.Now().Add(-10 * time.Minute)
	for i, f := range [][2]string{
		{"Welcome.md", "# Welcome\n\nHome note.\n"},
		{"Projects/Alpha.md", "# Alpha\n\nFirst project doc.\n"},
		{"Projects/Beta.md", "# Beta\n\nSecond project doc.\n"},
		{"Journal/Log.md", "# Log\n\nDaily notes.\n"},
		{"Notes/Idea.md", "# Idea\n\nSome idea.\n"},
		{"Archive/Old.md", "# Old\n\nArchived.\n"},
	} {
		writeGitTestDoc(t, dir, f[0], f[1])
		ts := base.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(filepath.Join(dir, filepath.FromSlash(f[0])), ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	if err := spacegit.Init(a.gitRoot()); err != nil {
		t.Fatal(err)
	}
	a.syncGitSpace()
	a.refreshTree()
	a.doc = nil
	a.modelChanged()
	tt.Resize(1360, 860)
	settle(tt)
	return a, tt
}

// Expanding the sidebar and sliding side panels must not repeatedly rebuild
// the toolbar or Space Desk DynamicOn subtrees on every animation frame (#598).
func TestToolbarAndSpaceHomeAvoidPerFrameDynamicOnRemakes(t *testing.T) {
	t.Run("sidebar unfold and git panel slide on space desk", func(t *testing.T) {
		a, tt := seedDeskRemakeSpace(t)
		a.toggleSidebar()
		settle(tt)
		settle(tt)

		base := len(tt.Remakes())
		a.toggleSidebar()
		a.openGitPanel()
		stepAnimationFrames(tt, 30)

		after := tt.Remakes()[base:]
		for at, n := range countAppRemakes(after, "view.go") {
			if n > 1 {
				t.Errorf("expected at most 1 remake at %s during sidebar unfold + git panel slide, got %d", at, n)
			}
		}
		for at, n := range countAppRemakes(after, "spacehome.go") {
			if n > 1 {
				t.Errorf("expected at most 1 remake at %s during sidebar unfold + git panel slide, got %d", at, n)
			}
		}
		if !a.gitPanel.open || a.folded() {
			t.Fatalf("expected sidebar unfolded and git panel open, folded=%v gitOpen=%v", a.folded(), a.gitPanel.open)
		}
	})

	t.Run("git and qa panel slides on document and top tabs", func(t *testing.T) {
		a, tt := seedDeskRemakeSpace(t)
		a.open("Welcome.md")
		settle(tt)

		// Opening and closing the Git panel beside a document should not
		// remake the toolbar at all.
		base := len(tt.Remakes())
		a.openGitPanel()
		stepAnimationFrames(tt, 25)
		a.closeGitPanel()
		stepAnimationFrames(tt, 25)
		if got := countAppRemakes(tt.Remakes()[base:], "view.go"); len(got) != 0 {
			t.Errorf("expected 0 app/view.go remakes while sliding git panel beside doc, got %v", got)
		}

		// Fold into top-tabs mode and slide the Git panel again.
		a.toggleSidebar()
		settle(tt)
		settle(tt)
		base = len(tt.Remakes())
		a.openGitPanel()
		stepAnimationFrames(tt, 25)
		a.closeGitPanel()
		stepAnimationFrames(tt, 25)
		if got := countAppRemakes(tt.Remakes()[base:], "view.go"); len(got) != 0 {
			t.Errorf("expected 0 app/view.go remakes while sliding git panel in top-tabs mode, got %v", got)
		}

		// Opening the QA panel toggles the toolbar QA active button once,
		// not on every frame of the slide animation.
		a.toggleSidebar()
		settle(tt)
		settle(tt)
		base = len(tt.Remakes())
		a.toggleQA()
		stepAnimationFrames(tt, 25)
		for at, n := range countAppRemakes(tt.Remakes()[base:], "view.go") {
			if n > 1 {
				t.Errorf("expected at most 1 remake at %s during QA slide, got %d", at, n)
			}
		}
	})

	t.Run("continuous window resize on space desk with footprint and folder drawer", func(t *testing.T) {
		a, tt := seedDeskRemakeSpace(t)
		a.home.footprintOpen = true
		a.home.openFolder = "Projects"
		a.modelChanged()
		settle(tt)

		wideCal, ok := tt.AccessNamed("文档更新日历")
		if !ok || wideCal.Bounds.W <= 0 {
			t.Fatalf("expected wide calendar mounted, got ok=%v bounds=%+v", ok, wideCal.Bounds)
		}

		// Resize continuously across the compact (940px) and folder column
		// breakpoints without triggering outer Space Desk rebuilds. Above
		// narrowWidth (900px), app/view.go has zero remakes; crossing 900px
		// triggers only the single auto-fold transition.
		base := len(tt.Remakes())
		for _, w := range []float32{1300, 1240, 1180, 1100, 1020, 960, 920} {
			tt.Resize(w, 860)
			tt.Frame()
		}
		if got := countAppRemakes(tt.Remakes()[base:], "view.go"); len(got) != 0 {
			t.Errorf("expected 0 app/view.go remakes above narrowWidth during Space Desk resize, got %v", got)
		}
		for _, w := range []float32{860, 800, 760} {
			tt.Resize(w, 860)
			tt.Frame()
		}
		after := tt.Remakes()[base:]
		for at, n := range countAppRemakes(after, "view.go") {
			if n > 1 {
				t.Errorf("expected at most 1 auto-fold remake at %s during 10-step resize, got %d", at, n)
			}
		}
		// Only the localized folder-grid column breakpoint (4 -> 2) may remake,
		// never the outer Space Desk or every pixel step.
		for at, n := range countAppRemakes(after, "spacehome.go") {
			if n > 2 {
				t.Errorf("expected at most 2 discrete breakpoint remakes at %s during 10-step resize, got %d", at, n)
			}
		}

		narrowCal, ok := tt.AccessNamed("文档更新日历")
		if !ok || narrowCal.Bounds.W <= 0 || narrowCal.Bounds.W >= wideCal.Bounds.W {
			t.Fatalf("expected calendar width to shrink reactively, wide=%v narrow=%v ok=%v", wideCal.Bounds.W, narrowCal.Bounds.W, ok)
		}

		// Resizing across the 4 -> 2 folder column breakpoint while a folder drawer
		// is open keeps lastOpenRowPlus1 synchronized with the folder's new row.
		tt.Resize(1360, 860)
		settle(tt)
		if btn, ok := tt.AccessNamed("Projects"); !ok {
			t.Fatal("expected Projects folder card on Space Desk")
		} else {
			tt.ClickAt(ui.Point{X: btn.Bounds.X + btn.Bounds.W/2, Y: btn.Bounds.Y + btn.Bounds.H/2})
		}
		settle(tt)
		if a.home.openFolder != "Projects" || a.home.lastOpenRowPlus1 != 1 {
			t.Fatalf("expected Projects open in row 1 at 4-col width, open=%q row=%d", a.home.openFolder, a.home.lastOpenRowPlus1)
		}
		tt.Resize(760, 860)
		settle(tt)
		if a.home.lastOpenRowPlus1 != 2 {
			t.Fatalf("expected lastOpenRowPlus1 updated to row 2 at 2-col width, got %d", a.home.lastOpenRowPlus1)
		}
	})

	t.Run("reactive toolbar controls adapt across widths without outer rebuilds", func(t *testing.T) {
		a, tt := seedDeskRemakeSpace(t)
		a.open("Welcome.md")
		tt.SetTitleBar(ui.TitleBar{Height: 46, Right: 138})
		settle(tt)

		// Opening the Git panel on Windows/Linux (right titlebar buttons)
		// updates toolbar padding reactively without rebuilding the toolbar.
		base := len(tt.Remakes())
		a.openGitPanel()
		stepAnimationFrames(tt, 25)
		a.closeGitPanel()
		stepAnimationFrames(tt, 25)
		if got := countAppRemakes(tt.Remakes()[base:], "view.go"); len(got) != 0 {
			t.Errorf("expected 0 app/view.go remakes with right titlebar buttons, got %v", got)
		}

		// Keep sidebar folded in classic mode so resizing below 720px tests
		// width reactivity without toggling auto-fold.
		tt.SetTitleBar(ui.TitleBar{Height: 46, Left: 78})
		a.setTopTabsOnFold(false)
		a.setSidebarHidden(true)
		a.setToolbarItems([]string{"table", "code-block", "bold", "source"})
		a.modelChanged()
		settle(tt)
		if _, ok := tt.Find("表格"); !ok {
			t.Fatal("expected custom toolbar button visible at wide width")
		}
		base = len(tt.Remakes())
		for _, w := range []float32{900, 700, 480} {
			tt.Resize(w, 860)
			tt.Frame()
		}
		if _, ok := tt.Find("表格"); !ok {
			if _, ok := tt.Find("更多快捷工具"); !ok {
				t.Fatal("neither inline nor overflow tools at 480 DIP")
			}
		}
		tt.Resize(1280, 860)
		tt.Frame()
		if got := countAppRemakes(tt.Remakes()[base:], "view.go"); len(got) != 0 {
			t.Errorf("expected 0 app/view.go remakes while resizing doc width, got %v", got)
		}
		if _, ok := tt.Find("表格"); !ok {
			t.Fatal("expected custom toolbar button visible again at wide width")
		}

		// Toggling document read-only lock updates custom toolbar button disabled state immediately.
		if btn, ok := tt.AccessNamed("表格"); !ok || btn.Disabled {
			t.Fatalf("expected custom toolbar button enabled before lock, ok=%v disabled=%v", ok, btn.Disabled)
		}
		a.setDocumentReadOnly(a.doc, true)
		tt.Frame()
		if btn, ok := tt.AccessNamed("表格"); !ok || !btn.Disabled {
			t.Fatalf("expected custom toolbar button disabled after locking doc, ok=%v disabled=%v", ok, btn.Disabled)
		}
		a.setDocumentReadOnly(a.doc, false)
		tt.Frame()
		if btn, ok := tt.AccessNamed("表格"); !ok || btn.Disabled {
			t.Fatalf("expected custom toolbar button re-enabled after unlocking doc, ok=%v disabled=%v", ok, btn.Disabled)
		}

		// What's New corner toggles its read-only badge and compact GitHub
		// button reactively without rebuilding the outer toolbar.
		a.openWhatsNew(Version)
		tt.Resize(1200, 860)
		settle(tt)
		wideGH, ok := tt.AccessNamed("在 GitHub 查看")
		if !ok || !tt.HasText("只读") || wideGH.Bounds.W < 80 {
			t.Fatalf("expected full What's New controls at wide width, ok=%v ghW=%v texts=%v", ok, wideGH.Bounds.W, tt.Texts())
		}
		base = len(tt.Remakes())
		tt.Resize(450, 860) // cardWidth < 480
		tt.Frame()
		if got := countAppRemakes(tt.Remakes()[base:], "view.go"); len(got) != 0 {
			t.Errorf("expected 0 app/view.go remakes while shrinking What's New width, got %v", got)
		}
		narrowGH, ok := tt.AccessNamed("在 GitHub 查看")
		if !ok || tt.HasText("只读") || narrowGH.Bounds.W > 32 {
			t.Fatalf("expected compact What's New controls at narrow width, ok=%v ghW=%v texts=%v", ok, narrowGH.Bounds.W, tt.Texts())
		}
		tt.Resize(1200, 860)
		tt.Frame()
		restoredGH, ok := tt.AccessNamed("在 GitHub 查看")
		if !ok || !tt.HasText("只读") || restoredGH.Bounds.W < 80 {
			t.Fatalf("expected full What's New controls restored at wide width, ok=%v ghW=%v texts=%v", ok, restoredGH.Bounds.W, tt.Texts())
		}
		if got := countAppRemakes(tt.Remakes()[base:], "view.go"); len(got) != 0 {
			t.Errorf("expected 0 app/view.go remakes across What's New width roundtrip, got %v", got)
		}
	})
}

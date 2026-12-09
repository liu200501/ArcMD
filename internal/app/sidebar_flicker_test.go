package app

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSpaceBarDoesNotCollapseOnDocOrSpaceSwitch(t *testing.T) {
	a, tt := switchApp(t)
	tt.Resize(1100, 720)
	tt.SetPreferences(ui.Preferences{ReduceMotion: false, TextScale: 1})

	personal := a.state.ActiveSpace()
	for _, name := range []string{"DocOne.md", "DocTwo.md"} {
		if err := os.WriteFile(filepath.Join(personal.Root, name), []byte("# "+name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshTree()
	tt.Frame()

	labels := []string{"切换到 Personal", "切换到 Work", "切换到 Travel"}
	measureX := func(stage string) []float32 {
		t.Helper()
		xs := make([]float32, len(labels))
		for i, lbl := range labels {
			r, ok := tt.Find(lbl)
			if !ok {
				t.Fatalf("%s: missing space button %q", stage, lbl)
			}
			xs[i] = r.X
		}
		return xs
	}
	assertSameX := func(stage string, want, got []float32) {
		t.Helper()
		for i := range want {
			if math.Abs(float64(want[i]-got[i])) > 0.5 {
				t.Fatalf("%s: button %q X shifted from %.2f to %.2f (all got=%v, want=%v)", stage, labels[i], want[i], got[i], got, want)
			}
		}
	}

	base := measureX("initial")
	if base[1]-base[0] < 40 || base[2]-base[1] < 40 {
		t.Fatalf("expected space buttons evenly distributed, got X=%v", base)
	}

	if err := tt.Click("DocOne"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	assertSameX("first frame after opening DocOne", base, measureX("after DocOne"))

	if err := tt.Click("DocTwo"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	assertSameX("first frame after opening DocTwo", base, measureX("after DocTwo"))

	tt.Key(ui.Ctrl, ui.Key3)
	tt.Frame()
	if !a.pager.moving() {
		t.Fatal("expected space switch spring to be moving on first frame")
	}
	assertSameX("first frame after space switch", base, measureX("space switch moving"))

	tt.Advance(time.Second)
	tt.Frame()
	assertSameX("after space switch settled", base, measureX("space switch settled"))
}

func TestSpaceSwitchKeepsPinnedSectionAndDocRowsStable(t *testing.T) {
	a, tt := switchApp(t)
	tt.Resize(1100, 720)
	tt.SetPreferences(ui.Preferences{ReduceMotion: false, TextScale: 1})

	work := a.state.Spaces[1]
	for _, name := range []string{"PinnedDoc.md", "BodyDoc.md"} {
		if err := os.WriteFile(filepath.Join(work.Root, name), []byte("# "+name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	work.Pin("PinnedDoc.md", 0)
	a.saveState()
	a.refreshTree()
	tt.Frame()

	tt.Key(ui.Ctrl, ui.Key2)
	tt.Advance(16 * time.Millisecond)
	tt.Frame()
	if !a.pager.moving() {
		t.Fatal("expected pager to still be sliding at 16ms")
	}

	pinRect, ok := tt.Find("PinnedDoc")
	if !ok {
		t.Fatal("expected PinnedDoc visible during slide")
	}
	if pinRect.H < 28 {
		t.Fatalf("pinned row collapsed during slide: rect=%+v", pinRect)
	}
	bodyFirst, ok := tt.Find("BodyDoc")
	if !ok {
		t.Fatal("expected BodyDoc visible during slide")
	}

	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	bodyMid, ok := tt.Find("BodyDoc")
	if !ok || math.Abs(float64(bodyMid.Y-bodyFirst.Y)) > 0.5 {
		t.Fatalf("BodyDoc jumped mid-slide: firstY=%.2f mid=%+v ok=%v", bodyFirst.Y, bodyMid, ok)
	}

	tt.Advance(time.Second)
	tt.Frame()
	if a.pager.moving() {
		t.Fatal("expected pager spring to have settled")
	}
	bodySettled, ok := tt.Find("BodyDoc")
	if !ok || math.Abs(float64(bodySettled.Y-bodyFirst.Y)) > 0.5 {
		t.Fatalf("BodyDoc jumped after settle: firstY=%.2f settled=%+v ok=%v", bodyFirst.Y, bodySettled, ok)
	}
}

func TestSpaceSwitchBackKeepsDatabaseNewViewRowVisible(t *testing.T) {
	a, tt := switchApp(t)
	tt.Resize(1100, 720)
	tt.SetPreferences(ui.Preferences{ReduceMotion: false, TextScale: 1})

	a.newDatabase("")
	tt.Frame()
	if !tt.HasText("新建视图") {
		t.Fatal("expected 新建视图 visible under expanded database")
	}

	// Switch away to Work and let the pager settle.
	tt.Key(ui.Ctrl, ui.Key2)
	tt.Advance(time.Second)
	tt.Frame()

	// Switch back to Personal and check while still sliding (live == false).
	tt.Key(ui.Ctrl, ui.Key1)
	tt.Advance(16 * time.Millisecond)
	tt.Frame()
	if !a.pager.moving() {
		t.Fatal("expected pager to still be sliding when switching back")
	}
	slidingRect, ok := tt.Find("新建视图")
	if !ok || slidingRect.H < 20 {
		t.Fatalf("expected 新建视图 already visible while switching back, ok=%v rect=%+v", ok, slidingRect)
	}

	tt.Advance(time.Second)
	tt.Frame()
	settledRect, ok := tt.Find("新建视图")
	if !ok || math.Abs(float64(settledRect.Y-slidingRect.Y)) > 0.5 {
		t.Fatalf("新建视图 jumped after settle: sliding=%+v settled=%+v ok=%v", slidingRect, settledRect, ok)
	}
}

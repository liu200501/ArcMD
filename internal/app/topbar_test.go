package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/uitest"
	"github.com/egoist/mygo/ui"
)

func newTopTabsTestApp(t *testing.T) (*App, *ui.Tester, *space.Space) {
	t.Helper()
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	writeTopTabFile(t, filepath.Join(sp.Root, "Overview.md"), "# Overview\n\nTop-level overview document.\n")
	writeTopTabFile(t, filepath.Join(sp.Root, "Roadmap.md"), "# Roadmap\n\nTop-level roadmap.\n")
	writeTopTabFile(t, filepath.Join(sp.Root, "Projects", "Alpha.md"), "# Alpha\n\nAlpha project spec.\n")
	writeTopTabFile(t, filepath.Join(sp.Root, "Projects", "Beta.md"), "# Beta\n\nBeta project spec.\n")
	writeTopTabFile(t, filepath.Join(sp.Root, "Projects", "Design", "Screens.md"), "# Screens\n\nNested screen specs.\n")
	writeTopTabFile(t, filepath.Join(sp.Root, "Projects", "Design", "Tokens.md"), "# Tokens\n\nDesign tokens.\n")
	a.treeFor = ""
	a.syncTree()
	a.openIn(sp, "Overview.md")
	tt.Resize(1200, 760)
	tt.Frame()
	settle(tt)
	return a, tt, sp
}

func writeTopTabFile(t *testing.T, full, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTopTabBarWheel(t *testing.T) {
	a, tt, sp := newTopTabsTestApp(t)
	a.togglePin(sp, "Overview.md")
	a.togglePin(sp, "Projects")
	for i := range 24 {
		rel := fmt.Sprintf("Note%02d.md", i)
		writeTopTabFile(t, filepath.Join(sp.Root, rel), "# Note\n")
		if i < 8 {
			a.toggleFavorite(sp, rel)
		}
	}
	a.refreshTree()
	settle(tt)
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(a.navMorph.duration)
	tabs, favs := a.topTabScroll.Track(), a.topFavScroll.Track()
	pin := a.topTabs.items[place{sp.ID, "Overview.md"}]
	pt, pf := pin.Bounds().Center(), a.topFavorites.viewport.Bounds().Center()
	doc := a.doc
	if tabs.MaxX() < 300 || favs.MaxX() < 80 {
		t.Fatalf("expected both strips to overflow: %v, %v", tabs.MaxX(), favs.MaxX())
	}
	check := func(x, f float32) {
		t.Helper()
		if abs32(tabs.X()-x) > .5 || abs32(favs.X()-f) > .5 || a.doc != doc || a.state.ActiveSpace() != sp {
			t.Fatalf("scroll = (%v, %v), want (%v, %v) without changing document or space", tabs.X(), favs.X(), x, f)
		}
	}
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "topbar-wheel-start.png"), tt)
	}
	// Each notch counts, even when the previous one is still gliding.
	tt.Wheel(pt, 0, 80, false, 0)
	if x := tabs.X(); x <= 0 || x >= 80 {
		t.Fatalf("expected a smooth first wheel frame over a pin, got x=%v", x)
	}
	tt.Wheel(pt, 0, 80, false, 0)
	tt.Wheel(pf, 0, 80, false, 0)
	settle(tt)
	check(160, 80)
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "topbar-wheel-scrolled.png"), tt)
	}
	tt.Wheel(pt, 0, 120, false, 0)
	turn := tabs.X()
	tt.Wheel(pt, 0, -40, false, 0)
	if tabs.X() >= turn {
		t.Fatal("reversing the wheel kept moving toward the old target")
	}
	settle(tt)
	check(turn-40, 80)

	// Keep native horizontal gestures and Shift+wheel single-counted.
	tt.Scroll(pt, 32, -2)
	check(turn-8, 80)
	tt.Wheel(pf, 0, -40, false, ui.Shift)
	settle(tt)
	check(turn-8, 40)
	tt.Scroll(pt, 0, 8)
	check(turn, 40)

	// Opening the sidebar must take off from the visible slots, even if
	// neither strip has reached the wheel's target yet.
	tt.Wheel(pt, 0, 80, false, 0)
	tt.Wheel(pf, 0, 80, false, 0)
	x, f := tabs.X(), favs.X()
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Wheel(pt, 0, 80, false, 0)
	tt.Advance(48 * time.Millisecond)
	check(x, f)
	tt.Key(ui.Cmd, ui.KeyBackslash)
	settle(tt)

	tt.Resize(740, 580)
	pt, pf = a.topTabs.viewport.Bounds().Center(), a.topFavorites.viewport.Bounds().Center()
	tt.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1})
	tt.Frame()
	tt.Wheel(pt, 0, 10000, false, 0)
	tt.Wheel(pf, 0, -10000, false, 0)
	check(tabs.MaxX(), 0)
	tt.Wheel(pt, 0, -10000, false, 0)
	check(0, 0)
}

// The first layout after a switch and the last few frames of a settling
// pager must agree. Both spaces have the same paths but different widths.
func TestTopTabBarSpaceSwitch(t *testing.T) {
	a, tt := switchApp(t)
	home, work := a.state.Spaces[0], a.state.Spaces[1]
	home.SetTheme(space.Theme{Colors: []string{"#86B2BE"}, Appearance: space.AppearanceLight})
	work.SetTheme(space.Theme{Colors: []string{"#253450"}, Appearance: space.AppearanceDark})
	for _, sp := range []*space.Space{home, work} {
		for _, path := range []string{"Plan.md", "Projects/Design.md", "Week.md", "Notes.md", "Meeting.md", "Draft.md"} {
			writeTopTabFile(t, filepath.Join(sp.Root, path), "# "+sp.Name+"\n")
		}
		sp.LastOpen = "Plan.md"
		sp.Pins = []string{"Plan.md", "Projects"}
	}
	a.refreshTree()
	a.openIn(home, "Plan.md")
	tt.Resize(1100, 640)
	settle(tt)
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(a.navMorph.duration)
	fav := a.topFavorites.items[place{home.ID, "Welcome.md"}]
	check := func(sp *space.Space, frames int) {
		t.Helper()
		strip := a.topTabs.viewport
		clip := strip.Bounds()
		want := topTabWidth(clip.W, float32(len(a.topTabNodes(sp))))
		for frame := range frames {
			if frame > 0 {
				tt.Frame()
			}
			if a.state.ActiveSpace() != sp || a.paperDark != (sp == work) {
				t.Fatalf("%s frame %d: wrong space or paper", sp.Name, frame)
			}
			if !strip.Valid() || strip != a.topTabs.viewport || clip.W <= 0 || strip.Bounds() != clip {
				t.Fatalf("%s frame %d: tab strip replaced or moved from %+v to %+v", sp.Name, frame, clip, a.topTabs.viewport.Bounds())
			}
			for i, rel := range sp.Pins {
				r := a.topTabs.items[place{sp.ID, rel}].Bounds()
				x := clip.X + float32(i)*(want+topTabGap)
				if abs32(r.W-want) > .5 || abs32(r.X-x) > .5 {
					t.Fatalf("%s frame %d: %s at %+v, want x=%v width=%v", sp.Name, frame, rel, r, x, want)
				}
			}
			if !fav.Valid() {
				t.Fatalf("%s frame %d: global favorite unmounted", sp.Name, frame)
			}
		}
	}
	if err := tt.Click("切换空间"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, work.Name); err != nil {
		t.Fatal(err)
	}
	check(work, 45)
	tt.Key(ui.Cmd, ui.Key1)
	check(home, 45)

	// Reverse a switch mid-spring with an overflowing tab strip.
	tt.Resize(720, 590)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key2)
	check(work, 5)
	tt.Key(ui.Cmd, ui.Key1)
	check(home, 45)
}

func TestTopTabBarFolderExpansionAndSubtree(t *testing.T) {
	a, tt, sp := newTopTabsTestApp(t)

	// Fold sidebar into top tab bar.
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(a.navMorph.duration)
	tt.Frame()
	if !a.topTabsActive() || a.navMorph.active() {
		t.Fatalf("expected resting top tab bar: active=%v morph=%v", a.topTabsActive(), a.navMorph.phase)
	}
	for _, label := range []string{"展开侧边栏", "切换空间", "Overview", "Roadmap", "Projects", "命令栏", "问答", "更多"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("expected %q in top tab bar", label)
		}
	}
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "topbar-resting.png"), tt)
	}

	// Switch top-level document tab.
	if err := tt.Click("Roadmap"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.doc == nil || a.doc.rel != "Roadmap.md" {
		t.Fatalf("expected Roadmap.md open, got %v", a.doc)
	}

	// Click top-level folder to expand inline horizontally.
	if err := tt.Click("Projects"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.topExpandedFolderPath(sp) != "Projects" {
		t.Fatalf("expected Projects expanded, got %q", a.topExpandedFolderPath(sp))
	}
	for _, child := range []string{"Alpha", "Beta", "Design"} {
		if _, ok := tt.Find(child); !ok {
			t.Fatalf("expected expanded child %q in top tab bar", child)
		}
	}
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "topbar-folder-expanded.png"), tt)
	}

	// Open direct child document inside expanded capsule.
	if err := tt.Click("Alpha"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.doc == nil || a.doc.rel != "Projects/Alpha.md" {
		t.Fatalf("expected Projects/Alpha.md open, got %v", a.doc)
	}

	// Open nested subfolder glass tree popover and open a deeply nested doc.
	if err := tt.Click("Design"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find("Screens"); !ok {
		t.Fatal("expected Screens inside subfolder glass popover")
	}
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "topbar-subfolder-popover.png"), tt)
	}
	if err := tt.Click("Screens"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.doc == nil || a.doc.rel != "Projects/Design/Screens.md" {
		t.Fatalf("expected Projects/Design/Screens.md open, got %v", a.doc)
	}

	// Collapse folder by clicking its header again.
	if err := tt.Click("Projects"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.topExpandedFolderPath(sp) != "" {
		t.Fatalf("expected Projects collapsed, got %q", a.topExpandedFolderPath(sp))
	}
	if _, ok := tt.Find("Alpha"); ok {
		t.Fatal("Alpha should be hidden after collapsing Projects")
	}
}

func TestTopTabBarOverflowPopover(t *testing.T) {
	a, tt, sp := newTopTabsTestApp(t)
	for i := 0; i < 12; i++ {
		writeTopTabFile(t, filepath.Join(sp.Root, "Many", fmt.Sprintf("Doc%02d.md", i)), fmt.Sprintf("# Doc %02d\n", i))
	}
	a.treeFor = ""
	a.syncTree()
	tt.Frame()

	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(a.navMorph.duration)
	tt.Frame()
	if err := tt.Click("Many"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find("展开其余 2 项"); !ok {
		t.Fatal("expected overflow button for +2 items in Many folder")
	}
}

func TestTopTabBarNavMorphBothDirectionsAndInterrupt(t *testing.T) {
	a, tt, _ := newTopTabsTestApp(t)
	tt.Frame()

	// Sidebar -> Top bar transition.
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(80 * time.Millisecond)
	tt.Frame()
	if a.navMorph.phase != navMorphToTopbar {
		t.Fatalf("expected navMorphToTopbar phase, got %v", a.navMorph.phase)
	}
	if !a.topTabsActive() {
		t.Fatal("expected top tab bar mounted during to-topbar transition")
	}
	// Mid-flight assertion: at least one slot is actively flying between source and dest.
	tt.Advance(140 * time.Millisecond)
	tt.Frame()
	flying := 0
	for _, slot := range a.navMorph.lastPose.slots {
		if slot.visible && slot.progress > 0 && slot.progress < 1 {
			flying++
		}
	}
	if flying == 0 {
		t.Fatalf("expected mid-flight items during sidebar->topbar morph, got 0 (frame=%d, items=%+v)", a.navMorph.lastPose.frame, a.navMorph.items)
	}
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "topbar-morph-to-topbar.png"), tt)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if a.navMorph.active() || !a.folded() || !a.topTabsActive() {
		t.Fatalf("expected settled top tab bar: morph=%v folded=%v topTabs=%v", a.navMorph.phase, a.folded(), a.topTabsActive())
	}

	// Top bar -> Sidebar transition: dock opens first while top bar remains alive.
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(90 * time.Millisecond)
	tt.Frame()
	if a.navMorph.phase != navMorphToSidebar {
		t.Fatalf("expected navMorphToSidebar phase, got %v", a.navMorph.phase)
	}
	if !a.navMorph.showsTopBar() {
		t.Fatal("expected top bar to stay mounted while dock slides open")
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	flying = 0
	for _, slot := range a.navMorph.lastPose.slots {
		if slot.visible && slot.progress > 0 && slot.progress < 1 {
			flying++
		}
	}
	if flying == 0 {
		t.Fatalf("expected mid-flight items during topbar->sidebar morph, got 0 (frame=%d)", a.navMorph.lastPose.frame)
	}
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "topbar-morph-to-sidebar.png"), tt)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if a.navMorph.active() || a.folded() || a.topTabsActive() {
		t.Fatalf("expected settled sidebar: morph=%v folded=%v topTabs=%v", a.navMorph.phase, a.folded(), a.topTabsActive())
	}

	// Rapid double toggle must never stall or leave hidden rows.
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(50 * time.Millisecond)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(time.Second)
	tt.Frame()
	if a.navMorph.active() || a.folded() {
		t.Fatalf("rapid double toggle did not settle back to sidebar: morph=%v folded=%v", a.navMorph.phase, a.folded())
	}
}

func TestTopTabBarSettingPersistsAndTogglesClassicPeek(t *testing.T) {
	a, tt, _ := newTopTabsTestApp(t)
	if !a.topTabsOnFoldEnabled() {
		t.Fatal("expected top tabs on fold enabled by default")
	}
	a.openSettings(tabGeneral)
	tt.Frame()
	scrollSettingsTo(t, tt, "收起侧边栏时显示顶部标签栏")
	if err := tt.Click("收起侧边栏时显示顶部标签栏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.topTabsOnFoldEnabled() || !a.prefs.NoTopTabsOnFold {
		t.Fatalf("expected NoTopTabsOnFold=true after toggling off")
	}
	saved, err := a.prefStore.Load()
	if err != nil || !saved.NoTopTabsOnFold {
		t.Fatalf("persisted NoTopTabsOnFold=%v err=%v", saved.NoTopTabsOnFold, err)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// Folding now uses classic mode (no top tab bar, left-edge auto-peek works).
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(time.Second)
	tt.Frame()
	if a.topTabsActive() {
		t.Fatal("classic fold should not mount top tab bar")
	}
}

// Sampled from the last tab of the 60 Hz reference. Check the travel
// between frames as well as the duration: a fast ease-out and a long
// pause at the destination would otherwise pass a timing-only test.
func TestNavMorphReferenceTiming(t *testing.T) {
	for _, sample := range []struct {
		frame int
		x     float32
	}{{0, 649}, {6, 615}, {10, 471}, {12, 287}, {15, 153}, {21, 64}, {27, 38}, {30, 36}} {
		d := time.Duration(sample.frame) * time.Second / 60
		x := lerp(649, 36, navProgress(d))
		if x < sample.x-3 || x > sample.x+3 {
			t.Errorf("frame %d: x=%.2f, want %.0f ±3", sample.frame, x, sample.x)
		}
	}
}

func TestNavMorphFrameHandoff(t *testing.T) {
	a, tt, sp := newTopTabsTestApp(t)
	a.doc.ed.Doc.Icon = "🌎"
	writeTopTabFile(t, filepath.Join(sp.Root, "Notes.md"), "# Notes\n")
	a.refreshTree()
	settle(tt)
	start, ok := tt.Find("收起侧边栏")
	if !ok {
		t.Fatal("missing sidebar button")
	}
	for _, label := range []string{"收起侧边栏", "展开侧边栏"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		m := &a.navMorph
		if len(m.items) != 5 || m.duration < 1299*time.Millisecond || m.duration > 1301*time.Millisecond {
			t.Fatalf("%s: %d items, %v", label, len(m.items), m.duration)
		}
		if i, ok := m.itemIndex[a.doc.rel]; !ok || m.items[i].tabEmoji != a.doc.ed.Doc.Icon {
			t.Fatalf("%s: active tab lost its page icon", label)
		}
		strip := a.topTabs.viewport
		if !strip.Valid() {
			t.Fatal("no strip to measure")
		}
		seen := make([]bool, len(m.items))
		for frame := 0; m.active(); frame++ {
			if frame > 90 {
				t.Fatal("motion did not settle")
			}
			if strip != a.topTabs.viewport {
				t.Fatalf("strip rebuilt at frame %d", frame)
			}
			if !a.folded() && m.head.Peek() < navFirstLaunch {
				last := a.topTabs.items[place{sp.ID, m.items[len(m.items)-1].node.Path}].Bounds()
				clip := strip.Bounds()
				if last.X+last.W+topTabGap+topTabHeight > clip.X+clip.W+1 {
					t.Fatalf("new tab button clipped while opening at frame %d", frame)
				}
			}
			for i, it := range m.items {
				rel := it.node.Path
				flight := m.lastPose.slots[i]
				top := !m.tabHidden(sp.ID, rel)
				side := m.rowOpacity(sp.ID, rel, 0) == 1
				if b2f(top)+b2f(side)+b2f(flight.visible) != 1 {
					t.Fatalf("%s %s frame %d: top=%v side=%v in flight=%v", label, rel, frame, top, side, flight.visible)
				}
				if flight.visible {
					seen[i] = true
					if flight.W <= 0 || flight.H <= 0 || flight.opacity != 1 {
						t.Fatalf("lost %s at frame %d: %+v", rel, frame, flight)
					}
				}
			}
			tt.Frame()
		}
		for i, flew := range seen {
			if !flew {
				t.Fatalf("%s: item %d skipped", label, i)
			}
		}
		// Check this exact frame, before another model update can hide
		// a one-frame flash of the old strip.
		if strip.Valid() != a.folded() {
			t.Fatalf("incorrect strip on final frame: valid=%v folded=%v", strip.Valid(), a.folded())
		}
		next := "展开侧边栏"
		if !a.folded() {
			next = "收起侧边栏"
		}
		if r, ok := tt.Find(next); !ok || r != start {
			t.Fatalf("button moved from %v to %v", start, r)
		}
	}
}

// Only a handful of tabs fit across the top. Every row visible in the
// destination tree must take a flight, including pins and virtual rows.
func TestNavMorphOverflow(t *testing.T) {
	for _, tc := range []struct {
		name string
		x, y float32
	}{
		{"start", 0, 0},
		{"both-edges", 375, 0},
		{"end", 30000, 0},
		{"virtual-tree", 0, 1850},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt, sp := newTopTabsTestApp(t)
			a.togglePin(sp, "Overview.md")
			a.togglePin(sp, "Projects")
			count := 42
			if tc.y > 0 {
				count += sidebarVirtualThreshold
			}
			for i := range count {
				writeTopTabFile(t, filepath.Join(sp.Root, fmt.Sprintf("文件%03d.md", i)), "# Note\n")
			}
			a.refreshTree()
			tt.Resize(964, 754)
			settle(tt)
			if tc.y > 0 {
				tt.Scroll(a.sideRows.viewport.Bounds().Center(), 0, tc.y)
				settle(tt)
			}
			tt.Key(ui.Cmd, ui.KeyBackslash)
			tt.Advance(a.navMorph.duration)
			if tc.x > 0 {
				tt.Scroll(a.topTabs.viewport.Bounds().Center(), tc.x, 0)
				settle(tt)
			}
			x := a.topTabScroll.X()
			tt.Key(ui.Cmd, ui.KeyBackslash)
			tt.Advance(200 * time.Millisecond)
			m := &a.navMorph
			if !m.active() || m.duration > 1300*time.Millisecond || abs32(a.session(sp.ID).tree.Y()-tc.y) > 1 {
				t.Fatalf("unexpected duration %v or tree scroll %v", m.duration, a.session(sp.ID).tree.Y())
			}
			var rows []int
			var left, right bool
			for _, n := range a.topTabNodes(sp) {
				key := place{sp.ID, n.Path}
				_, side := a.sideRows.visible(key)
				topRect, top := a.topTabs.visible(key)
				i, planned := m.itemIndex[n.Path]
				if planned != (side || top) {
					t.Fatalf("%s: planned=%v, tree=%v strip=%v", n.Path, planned, side, top)
				}
				if !side {
					continue
				}
				if len(rows) > 0 && m.items[rows[len(rows)-1]].at >= m.items[i].at {
					t.Fatalf("%s launched out of order", n.Path)
				}
				rows = append(rows, i)
				if !top {
					left = left || topRect.X < a.topTabs.viewport.Bounds().X
					right = right || topRect.X > a.topTabs.viewport.Bounds().X
				}
			}
			if len(rows) <= 10 || !left && !right || tc.name == "both-edges" && !(left && right) {
				t.Fatalf("expected overflow, got %d rows, left=%v right=%v", len(rows), left, right)
			}
			moved := make(map[int]bool)
			for frame := 0; m.active(); frame++ {
				if frame > 75 || abs32(a.topTabScroll.X()-x) > 1 {
					t.Fatalf("animation stalled or strip jumped from %v to %v", x, a.topTabScroll.X())
				}
				for _, i := range rows {
					it, p := m.items[i], m.lastPose.slots[i]
					rel := it.node.Path
					elapsed := m.head.Peek() - it.at
					if p.visible != (elapsed > 0 && elapsed < navFlightDur) ||
						m.rowOpacity(sp.ID, rel, 0) != b2f(elapsed >= navFlightDur) {
						t.Fatalf("%s at %v: flight and row did not hand off cleanly", rel, elapsed)
					}
					if p.visible && p.opacity > .25 && p.X > a.sidebarPaneWidth() && p.Y > topTabHeight {
						moved[i] = true
					}
				}
				if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" && frame == 39 {
					savePNG(t, filepath.Join(dir, "topbar-overflow-"+tc.name+".png"), tt)
				}
				tt.Frame()
			}
			if len(moved) != len(rows) || a.topTabsActive() {
				t.Fatalf("only %d of %d rows travelled into the sidebar", len(moved), len(rows))
			}
		})
	}
}

func TestNavMorphReverseFromCurrentFrame(t *testing.T) {
	a, tt, _ := newTopTabsTestApp(t)
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(a.navMorph.duration)
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(400 * time.Millisecond)
	m := &a.navMorph
	if !m.active() || !m.lastPose.slots[0].visible {
		t.Fatal("expected a mid-flight reversal")
	}
	head := m.head
	tt.Frame()
	at, slot, w := head.Peek(), m.lastPose.slots[0], a.dockWidth.Peek()
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyBackslash)
	if m.head != head || head.Peek() != at || m.lastPose.slots[0] != slot || a.dockWidth.Peek() != w {
		t.Fatalf("restarted instead of reversing: head=%v (was %v), dock=%v (was %v)", head.Peek(), at, a.dockWidth.Peek(), w)
	}
	tt.Advance(time.Second)
	if m.active() || !a.folded() || !a.topTabsActive() {
		t.Fatal("reverse did not reach strip")
	}
}

func TestNavMorphReverseWithScrolledStrips(t *testing.T) {
	a, tt, sp := newTopTabsTestApp(t)
	a.togglePin(sp, "Overview.md")
	for i := range 42 {
		rel := fmt.Sprintf("Note%02d.md", i)
		writeTopTabFile(t, filepath.Join(sp.Root, rel), "# Note\n")
		if i < 10 {
			a.toggleFavorite(sp, rel)
		}
	}
	a.refreshTree()
	settle(tt)
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(a.navMorph.duration)
	tt.Scroll(a.topTabs.viewport.Bounds().Center(), 30000, 0)
	tt.Scroll(a.topFavorites.viewport.Bounds().Center(), 30000, 0)
	settle(tt)
	x, favX := a.topTabScroll.X(), a.topFavScroll.X()
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(490 * time.Millisecond)
	m := &a.navMorph
	i, ok := m.itemIndex["Overview.md"]
	if !ok || x <= 0 || favX <= 0 || !m.lastPose.slots[i].visible {
		t.Fatal("offscreen pin did not take flight")
	}
	head, pose := m.head, m.lastPose.slots[i]
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyBackslash)
	if m.head != head || m.lastPose.slots[i] != pose {
		t.Fatalf("pin jumped on reversal: %+v -> %+v", pose, m.lastPose.slots[i])
	}
	tt.Advance(time.Second)
	if !a.folded() || m.active() || abs32(a.topTabScroll.X()-x) > 1 || abs32(a.topFavScroll.X()-favX) > 1 {
		t.Fatalf("strips moved on reversal: (%v,%v) -> (%v,%v)", x, favX, a.topTabScroll.X(), a.topFavScroll.X())
	}
}

func TestNavMorphReducedMotionAndNarrowWindow(t *testing.T) {
	a, tt, sp := newTopTabsTestApp(t)
	sp.SetTheme(space.Theme{Colors: []string{"#253450"}, Appearance: space.AppearanceDark})
	a.modelChanged()
	tt.Resize(640, 540)
	tt.SetTitleBar(windowsTitleBar)
	settle(tt)
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(450 * time.Millisecond)
	if a.folded() || !a.navMorph.active() {
		t.Fatal("expected narrow window to expand")
	}
	// Both the persistent button and the moving label must follow the
	// space's dark appearance even when the system theme stays light.
	img := tt.Image()
	bright := func(r ui.Rect) int {
		count := 0
		for y := int(r.Y); y < int(r.Y+r.H); y++ {
			for x := int(r.X); x < int(r.X+r.W); x++ {
				if img.RGBAAt(x, y).G > 120 {
					count++
				}
			}
		}
		return count
	}
	if button, ok := tt.Find("收起侧边栏"); !ok || bright(button) < 8 {
		t.Fatal("sidebar toggle lost contrast after changing space theme")
	}
	first := a.navMorph.lastPose.slots[0]
	if !first.visible || bright(first.Rect) > int(first.W*first.H/3) {
		t.Fatal("expected a dark backing where the flying title crosses the page")
	}
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "topbar-narrow-dark.png"), tt)
	}
	// The dock squeezes some tabs offscreen and the preceding tabs
	// release space under them. Never switch between fading and flying
	// in the middle of the transition.
	for range 22 {
		before := slices.Clone(a.navMorph.lastPose.slots)
		tt.Frame()
		for i, cur := range a.navMorph.lastPose.slots {
			prev := before[i]
			if prev.visible && cur.visible && (cur.opacity < prev.opacity-.01 || cur.opacity > prev.opacity+.25) {
				t.Fatalf("clipped tab %d flashed: %+v -> %+v", i, prev, cur)
			}
		}
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if a.navMorph.active() || a.topTabsActive() || a.dockWidth.Peek() != a.sidebarPaneWidth() {
		t.Fatal("enabling reduced motion did not finish expansion")
	}
	tt.Key(ui.Cmd, ui.KeyBackslash)
	if a.navMorph.active() || !a.topTabsActive() || a.dockWidth.Peek() != 0 {
		t.Fatal("reduced motion kept the folding animation")
	}
}

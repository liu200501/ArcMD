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

func TestTopFavoritesSpaceSwitchDuringFlight(t *testing.T) {
	a, tt := switchApp(t)
	home, work := a.state.Spaces[0], a.state.Spaces[1]
	home.SetTheme(space.Theme{Colors: []string{"#86B2BE"}, Appearance: space.AppearanceLight})
	work.SetTheme(space.Theme{Colors: []string{"#253450"}, Appearance: space.AppearanceDark})
	a.modelChanged()
	settle(tt)
	fav := a.state.Favorites[0]
	for _, key := range []ui.Key{ui.Key2, ui.Key1} {
		tt.Key(ui.Cmd, ui.KeyBackslash)
		m := &a.navMorph
		at := m.favoriteLaunch(0) + navFlightDur/2
		if a.folded() {
			at = m.duration - at
		}
		tt.Advance(at)
		head := m.head
		if !m.lastPose.favorites[0].visible {
			t.Fatal("expected the favorite to be in flight before paging")
		}
		tt.Key(ui.Cmd, key)
		if head != m.head || !m.lastPose.favorites[0].visible || len(m.items) != 0 {
			t.Fatal("paging interrupted the global favorite or kept the old space's rows")
		}
		grid := a.sideFavorites.viewport
		for frame := range 48 {
			if m.active() {
				copies := m.favoriteOpacity(fav, true) + m.favoriteOpacity(fav, false) + b2f(m.lastPose.favorites[0].visible)
				if copies != 1 {
					t.Fatalf("frame %d: %v copies of the favorite", frame, copies)
				}
			}
			if !a.folded() && (!grid.Valid() || grid != a.sideFavorites.viewport) {
				t.Fatalf("frame %d: the pager tint replaced the favorites grid", frame)
			}
			tt.Frame()
		}
		if m.active() || a.pager.moving() || a.folded() != (key == ui.Key2) {
			t.Fatal("paging and sidebar motion did not settle together")
		}
	}
}

func TestTopFavoritesFrameHandoffWithPins(t *testing.T) {
	a, tt, sp := newTopTabsTestApp(t)
	a.toggleFavorite(sp, "Roadmap.md")
	a.togglePin(sp, "Overview.md")
	a.togglePin(sp, "Projects")
	settle(tt)
	for _, label := range []string{"收起侧边栏", "展开侧边栏"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		m := &a.navMorph
		if len(m.favorites) != 2 || !slices.Equal(m.favorites, a.state.Favorites) {
			t.Fatalf("%s: favorites %v", label, m.favorites)
		}
		if len(m.items) != 3 || m.items[0].node.Path != "Overview.md" ||
			m.items[1].node.Path != "Projects" || m.items[2].node.Path != "Journal" {
			t.Fatalf("%s: expected pins first and no duplicate favorites: %v", label, m.itemIndex)
		}
		strip := a.topFavorites.viewport
		seen := make([]bool, len(m.favorites))
		for frame := 0; m.active(); frame++ {
			if frame > 90 || !strip.Valid() || strip != a.topFavorites.viewport {
				t.Fatalf("%s: lost the strip or stalled at frame %d", label, frame)
			}
			for i, f := range m.favorites {
				fly := m.lastPose.favorites[i]
				top, side := m.favoriteOpacity(f, true), m.favoriteOpacity(f, false)
				if top+side+b2f(fly.visible) != 1 {
					t.Fatalf("%s frame %d %v: top=%v side=%v flying=%v", label, frame, f, top, side, fly.visible)
				}
				if fly.visible {
					seen[i] = true
					if fly.opacity != 1 || fly.W < topFavoriteW || fly.H < topFavoriteH || fly.H > favoriteTileH {
						t.Fatalf("%s frame %d %v: invalid tile %+v", label, frame, f, fly)
					}
				}
			}
			tt.Frame()
		}
		if slices.Contains(seen, false) || strip.Valid() != a.folded() {
			t.Fatalf("%s: flights %v, strip mounted=%v", label, seen, strip.Valid())
		}
		if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" && a.folded() {
			savePNG(t, filepath.Join(dir, "topbar-favorites-pins.png"), tt)
		}
	}

	sp.PinsCollapsed = true
	a.sidebarChanged()
	settle(tt)
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(a.navMorph.duration)
	if _, ok := tt.Find("Projects"); ok {
		t.Fatal("collapsed pins exposed the inactive folder")
	}
	if _, ok := tt.Find("Overview"); !ok {
		t.Fatal("collapsed pins hid the active document")
	}
}

func TestTopFavoritesAcrossSpaces(t *testing.T) {
	a, tt := switchApp(t)
	home, work := a.state.ActiveSpace(), a.state.Spaces[1]
	for _, sp := range a.state.Spaces[:2] {
		writeTopTabFile(t, filepath.Join(sp.Root, "Shared.md"), "# Shared\n")
		a.toggleFavorite(sp, "Shared.md")
	}
	a.refreshTree()
	settle(tt)
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(a.navMorph.duration)
	if err := tt.Click("Shared · Work"); err != nil {
		t.Fatal(err)
	}
	if a.state.ActiveSpace() != home || a.doc == nil || a.doc.space != work || a.doc.rel != "Shared.md" {
		t.Fatal("opening a global favorite changed space or opened the wrong file")
	}
	if err := tt.Focus("Shared"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	if a.doc == nil || a.doc.space != home || a.doc.rel != "Shared.md" {
		t.Fatal("keyboard activation did not open the local favorite")
	}
	if err := tt.RightClick("Shared · Work"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, "重命名…"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.Focused("名称") {
		t.Fatal("favorite name field did not receive focus")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Renamed")
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if !a.state.IsFavorite(work.ID, "Renamed.md") || !a.state.IsFavorite(home.ID, "Shared.md") {
		t.Fatalf("rename confused owners: %v", a.state.Favorites)
	}
	if err := tt.RightClick("Renamed · Work"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, "从收藏中移除"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.state.IsFavorite(work.ID, "Renamed.md") || !a.state.IsFavorite(home.ID, "Shared.md") {
		t.Fatalf("unexpected favorites after removal: %v", a.state.Favorites)
	}
}

func TestTopFavoriteAndPinMenus(t *testing.T) {
	a, tt, sp := newTopTabsTestApp(t)
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(a.navMorph.duration)
	choose := func(label, action string) {
		t.Helper()
		if err := tt.RightClick(label); err != nil {
			t.Fatal(err)
		}
		if err := uitest.ChooseMenuItem(tt, action); err != nil {
			t.Fatal(err)
		}
		settle(tt)
	}
	key := place{sp.ID, "Overview.md"}
	choose("Overview", "添加到收藏")
	if !a.topFavorites.items[key].Valid() || a.topTabs.items[key].Valid() {
		t.Fatal("favorite should have only a tile")
	}
	choose("Overview", "置顶")
	if !sp.IsPinned(key.rel) || a.topFavorites.items[key].Valid() || !a.topTabs.items[key].Valid() {
		t.Fatal("pinning did not move the tile back to the strip")
	}
	choose("Overview", "关闭并保持置顶")
	if !sp.IsPinned(key.rel) || a.isOpen(sp, key.rel) {
		t.Fatal("closing a pin should leave it available")
	}
	if err := tt.Click("Overview"); err != nil {
		t.Fatal(err)
	}
	if !a.isOpen(sp, key.rel) {
		t.Fatal("clicking the closed pin did not reopen it")
	}
	choose("Overview", "取消置顶")
	if sp.IsPinned(key.rel) || !a.topTabs.items[key].Valid() {
		t.Fatal("unpinning did not leave a normal tab")
	}
}

func TestTopFavoritesOverflowAndReverse(t *testing.T) {
	a, tt := switchApp(t)
	home := a.state.ActiveSpace()
	for i := 1; i <= 8; i++ {
		path := fmt.Sprintf("Note%d.md", i)
		writeTopTabFile(t, filepath.Join(home.Root, path), "# Note\n")
		a.toggleFavorite(home, path)
	}
	tt.Key(ui.Ctrl, ui.Key2) // Work has no local tabs.
	settle(tt)
	a.openIn(home, "Note8.md")
	settle(tt)
	tt.Key(ui.Cmd, ui.KeyBackslash)
	m := &a.navMorph
	if !m.active() || len(m.items) != 0 || len(m.favorites) != topFavoriteMax ||
		m.favorites[len(m.favorites)-1].Path != "Note8.md" {
		t.Fatalf("unexpected flights in empty space: tabs=%v favorites=%v", m.itemIndex, m.favorites)
	}
	tt.Advance(m.duration)
	visible := func(name string) {
		t.Helper()
		r, ok := a.topFavorites.visible(place{home.ID, name})
		bar := a.topFavorites.viewport.Bounds()
		if !ok || r.X < bar.X || r.X+r.W > bar.X+bar.W {
			t.Fatalf("%s outside favorite strip: %v vs %v", name, r, bar)
		}
	}
	visible("Note8.md")
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(350 * time.Millisecond)
	// The first two favorites were to the left of the scrolled strip.
	// Both should be moving into the grid, staggered in reading order.
	offset := func(i int) float32 {
		f := a.state.Favorites[i]
		el := a.sideFavorites.items[place{f.Space, f.Path}]
		return el.Bounds().Y - el.LayoutBounds().Y
	}
	y := offset(0)
	if y >= 0 || offset(1) >= y {
		t.Fatalf("offscreen favorites appeared together: y offsets %v and %v", y, offset(1))
	}
	head, before := m.head, m.lastPose.favorites[0]
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyBackslash)
	if !before.visible || before.opacity != 1 || m.head != head || before != m.lastPose.favorites[0] || offset(0) != y {
		t.Fatalf("favorite jumped on reversal: %+v -> %+v", before, m.lastPose.favorites[0])
	}
	settle(tt)
	// Stop between slots. Both edges contain half a tile and should
	// stay clipped on takeoff, including over the sidebar button.
	a.topFavScroll.ScrollTo(topFavoriteStep/2, 0)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(m.favoriteLaunch(0))
	first := m.lastPose.favorites[0]
	if len(m.favorites) != topFavoriteMax+1 || !first.visible || first.clipLeft < 20 {
		t.Fatalf("partial tile lost its clip: %v, %+v", m.favorites, first)
	}
	tt.Advance(m.duration)
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(m.duration)
	visible("Note8.md")
	tt.Resize(640, 540)
	tt.SetTitleBar(windowsTitleBar)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settle(tt)
	visible("Note8.md")
	if err := tt.Focus("Welcome · Personal"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	visible("Welcome.md")
	tt.Key(ui.Cmd, ui.KeyBackslash)
	if m.active() || a.topFavorites.viewport.Valid() {
		t.Fatal("reduced motion left a second set of favorites")
	}
	tt.Key(ui.Cmd, ui.KeyBackslash)
	settle(tt)
	visible("Note8.md")
}

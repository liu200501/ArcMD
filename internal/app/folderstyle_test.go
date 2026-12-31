package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

func mustClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("click %q failed: %v", label, err)
	}
}

func mustRightClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.RightClick(label); err != nil {
		t.Fatalf("right click %q failed: %v", label, err)
	}
}

func seedFolderStyleSpace(t *testing.T, a *App) *space.Space {
	t.Helper()
	sp := a.state.ActiveSpace()
	files := [][2]string{
		{"Sylva/Alpha.md", "# Alpha\n\nBody.\n"},
		{"Sylva/Beta.md", "# Beta\n\nBody.\n"},
		{"Sylva/Sub/Nested.md", "# Nested\n\nBody.\n"},
		{"Notes/One.md", "# One\n"},
		{"Notes/Two.md", "# Two\n"},
		{"Closed/Hidden.md", "# Hidden\n"},
	}
	for _, f := range files {
		if err := vault.Write(sp.Root, f[0], f[1]); err != nil {
			t.Fatal(err)
		}
	}
	sp.SetExpanded("Sylva", true)
	sp.SetExpanded("Sylva/Sub", true)
	sp.SetExpanded("Notes", true)
	sp.SetExpanded("Closed", false)
	a.refreshTree()
	a.sidebarChanged()
	return sp
}

func TestFolderColorFromContextMenu(t *testing.T) {
	a, tt := newTestApp(t)
	sp := seedFolderStyleSpace(t, a)
	settle(tt)

	// Open context menu on "Sylva" and pick Amber.
	mustRightClick(t, tt, "Sylva")
	settle(tt)

	mustClick(t, tt, "琥珀色")
	settle(tt)

	if got := sp.FolderStyleOf("Sylva").Color; got != "amber" {
		t.Fatalf("expected Sylva color = amber, got %q", got)
	}
	reloaded, err := a.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Get(sp.ID).FolderStyleOf("Sylva").Color; got != "amber" {
		t.Fatalf("expected persisted Sylva color = amber, got %q", got)
	}

	// Open context menu again and reset to Default Color.
	mustRightClick(t, tt, "Sylva")
	settle(tt)
	mustClick(t, tt, "默认颜色")
	settle(tt)
	if got := sp.FolderStyleOf("Sylva").Color; got != "" {
		t.Fatalf("expected Sylva color cleared, got %q", got)
	}
}

func TestFolderIconPickerFlow(t *testing.T) {
	a, tt := newTestApp(t)
	sp := seedFolderStyleSpace(t, a)
	settle(tt)

	mustRightClick(t, tt, "Sylva")
	settle(tt)
	mustClick(t, tt, "更改图标…")
	settle(tt)

	// Switch to Icons tab and pick "star".
	mustClick(t, tt, "图标集")
	settle(tt)
	mustClick(t, tt, "图标 star")
	settle(tt)
	if got := sp.FolderStyleOf("Sylva"); got.Symbol != "star" || got.Icon != "" {
		t.Fatalf("expected symbol=star, got %+v", got)
	}

	// Re-open, switch to Emoji tab, close with Escape (must not overwrite).
	mustRightClick(t, tt, "Sylva")
	settle(tt)
	mustClick(t, tt, "更改图标…")
	tt.Frame()
	if !a.folderIconPicker.open {
		t.Fatal("expected folder icon picker open before Escape")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.folderIconPicker.open {
		t.Fatal("expected folder icon picker closed on Escape")
	}
	if got := sp.FolderStyleOf("Sylva").Symbol; got != "star" {
		t.Fatalf("expected symbol unchanged after Escape, got %q", got)
	}

	// Re-open and remove icon.
	mustRightClick(t, tt, "Sylva")
	settle(tt)
	mustClick(t, tt, "更改图标…")
	settle(tt)
	mustClick(t, tt, "移除图标")
	settle(tt)
	if got := sp.FolderStyleOf("Sylva"); !got.Empty() {
		t.Fatalf("expected empty style after remove, got %+v", got)
	}
}

func TestFolderStyleSurvivesRenameAndCardGapDrag(t *testing.T) {
	a, tt := newTestApp(t)
	sp := seedFolderStyleSpace(t, a)
	sp.SetFolderColor("Sylva", "purple")
	sp.SetFolderIcon("Sylva", "💜", "")
	a.saveState()
	settle(tt)

	// Rename folder and verify style moves with it.
	a.renameIn(sp, "Sylva")
	a.newName = "Studio"
	a.commitRename()
	settle(tt)
	if got := sp.FolderStyleOf("Studio"); got.Color != "purple" || got.Icon != "💜" {
		t.Fatalf("expected style migrated to Studio, got %+v", got)
	}
	if !sp.FolderStyleOf("Sylva").Empty() {
		t.Fatalf("expected old Sylva style cleared, got %+v", sp.FolderStyleOf("Sylva"))
	}

	// Verify resolveDrop bridges the gap between adjacent folder cards
	// without falling through to the root end.
	var studioLast, notesRow *rowFrame
	for i := range a.rows {
		r := &a.rows[i]
		if r.rel == "Studio/Sub/Nested.md" {
			studioLast = r
		}
		if r.rel == "Notes" {
			notesRow = r
		}
	}
	if studioLast == nil || notesRow == nil {
		t.Fatalf("expected both Studio/Sub/Nested.md and Notes rows, got rows=%d", len(a.rows))
	}
	midY := (studioLast.r.Y + studioLast.r.H + notesRow.r.Y) / 2
	drop := a.resolveDrop("Closed", notesRow.r.X+20, midY, a.rows)
	if drop == nil {
		t.Fatal("expected gap drop to snap to neighboring row, got nil")
	}
	if drop.kind == dropInsert && drop.parent == "" && drop.index == len(a.tree) {
		t.Fatalf("card gap drop fell through to end of root: %+v", drop)
	}
}

func TestExpandedFolderCardRuntimeColorSwitch(t *testing.T) {
	a, tt := colorsMain(t, followsDesktop, false)
	sp := a.state.ActiveSpace()
	sp.SetFolderColor("Plans", "amber")
	sp.SetFolderIcon("Plans", "", "star")
	sp.SetFolderColor("Shut", "blue")
	a.saveState()
	settle(tt)

	// Switch to dark system appearance at runtime.
	tt.SetDark(true)
	settle(tt)
	got := tt.Image()

	// Compare with a cold-started dark window.
	a2, tt2 := colorsMain(t, followsDesktop, true)
	sp2 := a2.state.ActiveSpace()
	sp2.SetFolderColor("Plans", "amber")
	sp2.SetFolderIcon("Plans", "", "star")
	sp2.SetFolderColor("Shut", "blue")
	a2.saveState()
	settle(tt2)
	want := tt2.Image()

	samePicture(t, "folder-cards-light-to-dark", got, want)
}

func TestDefaultColorExpandedFolderHasNoCard(t *testing.T) {
	a, tt := newTestApp(t)
	sp := seedFolderStyleSpace(t, a)
	sp.SetFolderColor("Sylva", "amber")
	a.saveState()
	settle(tt)

	snap := a.buildSidebarSnapshot(sp, false, nil)
	for _, span := range snap.todayCards {
		if span.path == "Notes" || span.path == "Journal" {
			t.Fatalf("default-color expanded folder %q should not produce a card span", span.path)
		}
	}
	if meta := snap.rowMeta["node:Notes"]; meta.marginTop != 0 || meta.marginBottom != 0 || meta.inCardDepth != 0 {
		t.Fatalf("default-color expanded folder Notes should have zero card meta, got %+v", meta)
	}
	if meta := snap.rowMeta["node:Notes/One.md"]; meta.inCardDepth != 0 {
		t.Fatalf("child of default-color folder should have inCardDepth=0, got %+v", meta)
	}
	if meta := snap.rowMeta["node:Sylva"]; meta.inCardDepth != 1 {
		t.Fatalf("colored expanded folder Sylva should have inCardDepth=1, got %+v", meta)
	}
	// Resetting color back to default removes the card span immediately.
	sp.SetFolderColor("Sylva", "")
	a.saveState()
	snap2 := a.buildSidebarSnapshot(sp, false, nil)
	if len(snap2.todayCards) != 0 {
		t.Fatalf("expected no card spans when all folders use default color, got %+v", snap2.todayCards)
	}
}

func TestFolderCardNavMorphSync(t *testing.T) {
	a, tt := newTestApp(t)
	sp := seedFolderStyleSpace(t, a)
	sp.SetFolderColor("Sylva", "amber")
	a.saveState()
	settle(tt)

	// Simulate an active navMorph expanding from topbar to sidebar.
	launchAt := 267 * time.Millisecond
	a.navMorph = navMorphState{
		phase:     navMorphToSidebar,
		spaceID:   sp.ID,
		itemIndex: map[string]int{"Sylva": 0},
		items:     []navMorphItem{{at: launchAt}},
		head:      ui.NewSignal(time.Duration(0)),
	}

	// Before the folder's row lands (elapsed < 325ms), the card must stay hidden.
	a.navMorph.head.Set(launchAt + 100*time.Millisecond)
	if got := a.navMorph.cardOpacity(sp.ID, "Sylva"); got != 0 {
		t.Fatalf("expected cardOpacity=0 before row landing window, got %v", got)
	}

	// Mid fade-in, cardOpacity matches the child rowOpacity exactly.
	a.navMorph.head.Set(launchAt + 412*time.Millisecond)
	cardA := a.navMorph.cardOpacity(sp.ID, "Sylva")
	rowA := a.navMorph.rowOpacity(sp.ID, "Sylva/Alpha.md", 1)
	if cardA <= 0 || cardA >= 1 {
		t.Fatalf("expected cardOpacity strictly between 0 and 1 mid-fade, got %v", cardA)
	}
	if cardA != rowA {
		t.Fatalf("expected cardOpacity (%v) == child rowOpacity (%v)", cardA, rowA)
	}

	// Once landed (elapsed >= 500ms), cardOpacity reaches 1.
	a.navMorph.head.Set(launchAt + 500*time.Millisecond)
	if got := a.navMorph.cardOpacity(sp.ID, "Sylva"); got != 1 {
		t.Fatalf("expected cardOpacity=1 after landing, got %v", got)
	}

	// When navMorph is inactive, cardOpacity is always 1.
	a.navMorph.reset()
	if got := a.navMorph.cardOpacity(sp.ID, "Sylva"); got != 1 {
		t.Fatalf("expected cardOpacity=1 when idle, got %v", got)
	}
}

func TestColoredFolderCardRendersVisibleTint(t *testing.T) {
	for _, tc := range []struct {
		name  string
		dark  bool
		theme space.Theme
		color string
	}{
		{"light-blue-on-warm-pink", false, space.Theme{Colors: []string{"#DDC2BD", "#E1D2C3"}, Intensity: 0.9, Appearance: space.AppearanceLight}, "blue"},
		{"dark-amber", true, space.Theme{Colors: []string{"#4A353B"}, Intensity: 0.6, Appearance: space.AppearanceDark}, "amber"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.Resize(920, 780)
			tt.SetDark(tc.dark)
			sp := seedFolderStyleSpace(t, a)
			th := tc.theme
			sp.Theme = &th
			a.state.Favorites = nil
			sp.SetFolderColor("Notes", tc.color)
			a.saveState()
			settle(tt)

			img := tt.Image()
			notesBounds, ok := tt.Find("Notes")
			if !ok {
				t.Fatal("Notes row not found")
			}
			closedBounds, ok := tt.Find("Closed")
			if !ok {
				t.Fatal("Closed row not found")
			}
			inside := img.RGBAAt(int(notesBounds.X+notesBounds.W-18), int(notesBounds.Y+notesBounds.H/2))
			outside := img.RGBAAt(int(closedBounds.X+closedBounds.W-18), int(closedBounds.Y+closedBounds.H/2))
			diff := absDiffU8(inside.R, outside.R) + absDiffU8(inside.G, outside.G) + absDiffU8(inside.B, outside.B)
			if diff < 30 {
				t.Fatalf("colored folder card tint too faint (diff=%d): inside=%+v outside=%+v", diff, inside, outside)
			}
		})
	}
}

func TestExpandingColoredFolderDoesNotShiftHeaderPosition(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(920, 780)
	sp := seedFolderStyleSpace(t, a)
	sp.SetFolderColor("Closed", "blue")
	a.saveState()
	settle(tt)

	before, ok := tt.Find("Closed")
	if !ok {
		t.Fatal("Closed folder row not found before expand")
	}

	mustClick(t, tt, "Closed")
	settle(tt)
	afterExpand, ok := tt.Find("Closed")
	if !ok {
		t.Fatal("Closed folder row not found after expand")
	}
	if afterExpand.X != before.X || afterExpand.Y != before.Y {
		t.Fatalf("expanding colored folder shifted header: before=(%v,%v) after=(%v,%v)", before.X, before.Y, afterExpand.X, afterExpand.Y)
	}

	mustClick(t, tt, "Closed")
	settle(tt)
	afterCollapse, ok := tt.Find("Closed")
	if !ok {
		t.Fatal("Closed folder row not found after collapse")
	}
	if afterCollapse.X != before.X || afterCollapse.Y != before.Y {
		t.Fatalf("collapsing colored folder shifted header: before=(%v,%v) after=(%v,%v)", before.X, before.Y, afterCollapse.X, afterCollapse.Y)
	}
}

func TestFolderCardExpandAndCollapseAnimateSmoothly(t *testing.T) {
	an := newFolderCardAnimator()
	now := time.Now()
	// Prime with folder collapsed.
	an.primed = true
	an.syncExpanded(nil)

	// Newly expanded folder starts at header height with alpha=0, then grows smoothly.
	e := &folderCardAnim{
		path:        "Sylva",
		colorName:   "amber",
		headerH:     32,
		fromH:       32,
		curH:        32,
		targetH:     128,
		fromAlpha:   0,
		curAlpha:    0,
		targetAlpha: 1,
		startAt:     now,
		dur:         listAnim.Duration,
	}
	if !e.sample(now) || e.curH != 32 || e.curAlpha != 0 {
		t.Fatalf("at t=0 expected (32, 0), got (%v, %v)", e.curH, e.curAlpha)
	}
	if !e.sample(now.Add(60*time.Millisecond)) || !(e.curH > 32 && e.curH < 128 && e.curAlpha > 0 && e.curAlpha < 1) {
		t.Fatalf("mid-expand expected interpolated values, got (%v, %v)", e.curH, e.curAlpha)
	}
	if e.sample(now.Add(listAnim.Duration)) || e.curH != 128 || e.curAlpha != 1 {
		t.Fatalf("after expand duration expected settled (128, 1), got (%v, %v)", e.curH, e.curAlpha)
	}

	// Real UI: clicking a collapsed colored folder shows a partial mid-frame tint
	// that grows stronger as it settles, and collapsing fades out rather than snapping.
	a, tt := newTestApp(t)
	tt.Resize(920, 780)
	sp := seedFolderStyleSpace(t, a)
	sp.SetFolderColor("Closed", "blue")
	a.saveState()
	settle(tt)

	closed, ok := tt.Find("Closed")
	if !ok {
		t.Fatal("Closed row not found")
	}
	// Baseline background pixel below the collapsed folder.
	bgBefore := tt.Image().RGBAAt(int(closed.X+closed.W-18), int(closed.Y+closed.H+16))

	mustClick(t, tt, "Closed")
	tt.Advance(60 * time.Millisecond)
	tt.Frame()
	midExpand := tt.Image().RGBAAt(int(closed.X+closed.W-18), int(closed.Y+closed.H+16))
	settle(tt)
	fullExpand := tt.Image().RGBAAt(int(closed.X+closed.W-18), int(closed.Y+closed.H+16))

	diffMid := absDiffU8(midExpand.R, bgBefore.R) + absDiffU8(midExpand.G, bgBefore.G) + absDiffU8(midExpand.B, bgBefore.B)
	diffFull := absDiffU8(fullExpand.R, bgBefore.R) + absDiffU8(fullExpand.G, bgBefore.G) + absDiffU8(fullExpand.B, bgBefore.B)
	if diffMid == 0 || diffMid >= diffFull {
		t.Fatalf("expected smooth card fade/grow on expand: diffMid=%d diffFull=%d (bg=%+v mid=%+v full=%+v)", diffMid, diffFull, bgBefore, midExpand, fullExpand)
	}

	mustClick(t, tt, "Closed")
	tt.Advance(20 * time.Millisecond)
	tt.Frame()
	midCollapse := tt.Image().RGBAAt(int(closed.X+closed.W-18), int(closed.Y+closed.H+4))
	diffCollapse := absDiffU8(midCollapse.R, bgBefore.R) + absDiffU8(midCollapse.G, bgBefore.G) + absDiffU8(midCollapse.B, bgBefore.B)
	if diffCollapse == 0 || diffCollapse >= diffFull {
		t.Fatalf("expected card still fading out mid-collapse: diffCollapse=%d diffFull=%d (bg=%+v mid=%+v full=%+v)", diffCollapse, diffFull, bgBefore, midCollapse, fullExpand)
	}
	settle(tt)
	afterCollapse := tt.Image().RGBAAt(int(closed.X+closed.W-18), int(closed.Y+closed.H+16))
	diffAfter := absDiffU8(afterCollapse.R, bgBefore.R) + absDiffU8(afterCollapse.G, bgBefore.G) + absDiffU8(afterCollapse.B, bgBefore.B)
	if diffAfter > 8 {
		t.Fatalf("expected card fully gone after collapse settle: diffAfter=%d (bg=%+v after=%+v)", diffAfter, bgBefore, afterCollapse)
	}
}

func TestTopBarFolderShowsColor(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1080, 720)
	sp := seedFolderStyleSpace(t, a)
	th := space.Theme{Colors: []string{"#DDC2BD", "#E1D2C3"}, Intensity: 0.9, Appearance: space.AppearanceLight}
	sp.Theme = &th
	a.state.Favorites = nil
	sp.SetFolderColor("Sylva", "green")
	sp.SetFolderIcon("Sylva", "", "star")
	a.saveState()
	a.setSidebarHidden(true)
	settle(tt)

	// Closed colored folder tab in the top bar must show a distinct green tint vs uncolored Notes.
	sylva, ok := tt.Find("Sylva")
	if !ok {
		t.Fatal("Sylva tab not found in folded top bar")
	}
	notes, ok := tt.Find("Notes")
	if !ok {
		t.Fatal("Notes tab not found in folded top bar")
	}
	imgClosed := tt.Image()
	sylvaPx := imgClosed.RGBAAt(int(sylva.X+sylva.W-4), int(sylva.Y+sylva.H/2))
	notesPx := imgClosed.RGBAAt(int(notes.X+notes.W-4), int(notes.Y+notes.H/2))
	diffClosed := absDiffU8(sylvaPx.R, notesPx.R) + absDiffU8(sylvaPx.G, notesPx.G) + absDiffU8(sylvaPx.B, notesPx.B)
	if diffClosed < 25 {
		t.Fatalf("expected colored closed top bar folder tab tint (diff=%d): sylva=%+v notes=%+v", diffClosed, sylvaPx, notesPx)
	}

	// Expanding the top bar folder capsule keeps the distinct tint across the inline group.
	mustClick(t, tt, "Sylva")
	settle(tt)
	alpha, ok := tt.Find("Alpha")
	if !ok {
		t.Fatal("expanded top bar child Alpha not found")
	}
	imgOpen := tt.Image()
	openPx := imgOpen.RGBAAt(int(alpha.X-3), int(alpha.Y+alpha.H/2))
	diffOpen := absDiffU8(openPx.R, notesPx.R) + absDiffU8(openPx.G, notesPx.G) + absDiffU8(openPx.B, notesPx.B)
	if diffOpen < 25 {
		t.Fatalf("expected colored expanded top bar folder capsule tint (diff=%d): open=%+v notes=%+v", diffOpen, openPx, notesPx)
	}

	// Right-clicking the top bar folder supports opening the anchored icon picker.
	mustRightClick(t, tt, "Sylva")
	settle(tt)
	mustClick(t, tt, "更改图标…")
	settle(tt)
	if !a.folderIconPicker.open {
		t.Fatal("expected folder icon picker to open from top bar folder context menu")
	}
}

func TestTopBarFolderExpandCollapseAnimatesWidth(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1080, 720)
	sp := seedFolderStyleSpace(t, a)
	sp.SetFolderColor("Sylva", "green")
	a.state.Favorites = nil
	a.saveState()
	a.setSidebarHidden(true)
	settle(tt)

	closedWelcome, ok := tt.Find("Welcome")
	if !ok {
		t.Fatal("Welcome tab not found in top bar")
	}
	mustClick(t, tt, "Sylva")
	prevX := closedWelcome.X
	var x215 float32
	var headW215 float32
	var midWelcomeX float32
	for _, dt := range []time.Duration{40 * time.Millisecond, 60 * time.Millisecond, 80 * time.Millisecond, 35 * time.Millisecond} {
		tt.Advance(dt)
		tt.Frame()
		w, ok := tt.Find("Welcome")
		if !ok {
			t.Fatal("Welcome tab not found during expand")
		}
		if w.X+0.1 < prevX {
			t.Fatalf("Welcome moved backwards during expand: prev=%v cur=%v", prevX, w.X)
		}
		if midWelcomeX == 0 {
			midWelcomeX = w.X
		}
		prevX = w.X
		x215 = w.X
		if h, ok := tt.Find("Sylva"); ok {
			headW215 = h.W
		}
	}
	tt.Advance(45 * time.Millisecond)
	tt.Frame()
	fullWelcome, ok := tt.Find("Welcome")
	if !ok {
		t.Fatal("Welcome tab not found after expand")
	}
	fullHead, ok := tt.Find("Sylva")
	if !ok {
		t.Fatal("Sylva head not found after expand")
	}
	if !(midWelcomeX > closedWelcome.X && midWelcomeX < fullWelcome.X) {
		t.Fatalf("expected smooth width expansion pushing Welcome: closed=%v mid=%v full=%v", closedWelcome.X, midWelcomeX, fullWelcome.X)
	}
	if abs32(fullWelcome.X-x215) > 4 || abs32(fullHead.W-headW215) > 4 {
		t.Fatalf("expected no end-of-animation snap: welcome 215ms=%v full=%v, headW 215ms=%v full=%v", x215, fullWelcome.X, headW215, fullHead.W)
	}

	mustClick(t, tt, "Sylva")
	tt.Advance(35 * time.Millisecond)
	tt.Frame()
	midCollapseWelcome, ok := tt.Find("Welcome")
	if !ok {
		t.Fatal("Welcome tab not found mid-collapse")
	}
	if !(midCollapseWelcome.X > closedWelcome.X && midCollapseWelcome.X < fullWelcome.X) {
		t.Fatalf("expected smooth width collapse pulling Welcome: closed=%v mid=%v full=%v", closedWelcome.X, midCollapseWelcome.X, fullWelcome.X)
	}
	settle(tt)
	afterCollapseWelcome, ok := tt.Find("Welcome")
	if !ok {
		t.Fatal("Welcome tab not found after collapse")
	}
	if abs32(afterCollapseWelcome.X-closedWelcome.X) > 1 {
		t.Fatalf("expected Welcome back at closed X: closed=%v after=%v", closedWelcome.X, afterCollapseWelcome.X)
	}
	if _, ok := tt.Find("Alpha"); ok {
		t.Fatal("expected expanded child Alpha unmounted after collapse")
	}
}

func TestFolderCardsSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render folder card snapshots")
	for _, tc := range []struct {
		name  string
		dark  bool
		theme space.Theme
	}{
		{"light", false, space.Theme{Colors: []string{"#F2EAE4"}, Intensity: 0.7, Appearance: space.AppearanceLight}},
		{"dark", true, space.Theme{Colors: []string{"#4A353B"}, Intensity: 0.6, Appearance: space.AppearanceDark}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.Resize(920, 780)
			tt.SetDark(tc.dark)
			sp := seedFolderStyleSpace(t, a)
			th := tc.theme
			sp.Theme = &th
			a.state.Favorites = nil
			sp.SetFolderColor("Sylva", "amber")
			sp.SetFolderIcon("Sylva", "", "star")
			sp.SetFolderColor("Sylva/Sub", "purple")
			sp.SetFolderColor("Closed", "green")
			sp.SetFolderIcon("Closed", "🌿", "")
			a.open("Sylva/Alpha.md")
			a.saveState()
			settle(tt)

			writePNG(t, filepath.Join(dir, "folder-cards-"+tc.name+".png"), tt.Image())

			// Also capture the folder context menu with the 8-dot color bar.
			mustRightClick(t, tt, "Sylva")
			settle(tt)
			writePNG(t, filepath.Join(dir, "folder-menu-"+tc.name+".png"), tt.Image())
			tt.Key(0, ui.KeyEscape)
			settle(tt)

			// Capture the anchored icon picker popover.
			mustRightClick(t, tt, "Sylva")
			settle(tt)
			mustClick(t, tt, "更改图标…")
			tt.Frame()
			writePNG(t, filepath.Join(dir, "folder-icon-picker-"+tc.name+".png"), tt.Image())
			tt.Key(0, ui.KeyEscape)
			tt.Frame()

			// Capture the folded top bar with colored folders (closed and expanded).
			a.setSidebarHidden(true)
			settle(tt)
			writePNG(t, filepath.Join(dir, "folder-topbar-closed-"+tc.name+".png"), tt.Image())
			mustClick(t, tt, "Sylva")
			settle(tt)
			writePNG(t, filepath.Join(dir, "folder-topbar-open-"+tc.name+".png"), tt.Image())
			_ = os.MkdirAll(dir, 0o755)
		})
	}
}

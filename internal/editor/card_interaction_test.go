package editor

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestCompactPairMarginControlsAndDrag(t *testing.T) {
	e := New("![[卡片/A|size=compact]]\n\n![[卡片/B|size=compact|pair=1]]\n\n正文")
	a, b := e.Doc.Blocks[0].ID, e.Doc.Blocks[1].ID
	var toggled string
	loads := 0
	tt := ui.NewTester(func() {
		View(e, Options{Width: 840, Theme: ui.Current().Theme(), LoadNoteSection: func(ref string) (NoteSection, error) {
			loads++
			return testCompactCardLoader(ref)
		}, Bookmarks: map[string]string{a: "", b: ""}, ToggleBookmark: func(id string) { toggled = id }, EditCardEmbed: func(string) {}})
	}, 840, 640)
	tt.Frame()
	left, right := e.handles[0], e.handles[1]
	e.SelectBlocks(a, a)
	if target := e.BookmarkTarget(); target == nil || target.ID != b {
		t.Fatal("left card shortcut should target the row bookmark")
	}
	e.clearBlocks()
	marks := e.visibleBookmarkButtons()
	if len(marks) != 1 || left.rect.Y != right.rect.Y || marks[0].y != right.rect.Y || marks[0].x+bookmarkMark > right.rect.X || right.plus().X+marginBtnSize > e.width {
		t.Fatalf("misaligned margin controls: %+v %+v %+v", left, right, marks)
	}
	for i, h := range []blockHandle{left, right} {
		tt.MoveTo(h.rect.Center())
		if e.hoverID != h.id || !e.hovered(h.rect, 0) {
			t.Fatalf("grip %d hover = %q, want %q", i, e.hoverID, h.id)
		}
		if e.hoveredBookmarkID() != b {
			t.Fatal("both grips should address the right bookmark")
		}
		toggled = ""
		tt.ClickAt(ui.Point{X: marks[0].x + 11, Y: marks[0].y + 11})
		if toggled != b {
			t.Fatalf("bookmark %d reached %q", i, toggled)
		}
	}
	for _, h := range []blockHandle{left, right} {
		tt.PressButton(h.rect.Center(), 0, 1)
		before := loads
		pt := h.rect.Center()
		pt.Y += 14
		tt.MoveTo(pt)
		tt.Advance(16 * time.Millisecond)
		plan := e.currentDragPlan()
		if !plan.active || plan.insertAt != -1 {
			t.Fatalf("drag within pair: %+v", plan)
		}
		slot, _ := e.dragSlotRect(ui.Rect{}, plan)
		float := e.dragFloatRect(ui.Rect{}, plan)
		r := e.rows[e.rowIDs[h.id]].rect
		if slot.X != r.X || slot.W != r.W || float.X != r.X || float.W != r.W || float.H != r.H-8 || slot.H != float.H || float.Y != r.Y+14 {
			t.Fatalf("column %+v slot %+v float %+v", r, slot, float)
		}
		if loads != before {
			t.Fatalf("drag reloaded %d sections", loads-before)
		}
		tt.ReleaseButton(pt, 0)
	}
	tt.Drag(right.rect.Center(), ui.Point{X: right.rect.Center().X, Y: e.rows[2].rect.Center().Y})
	if e.Doc.Blocks[2].ID != b || hasCardPairLabel(e.Doc.Blocks[2].Text()) {
		t.Fatal("right card did not move out of pair")
	}
	e.Undo()
	if e.Doc.Blocks[1].ID != b || !hasCardPairLabel(e.Doc.Blocks[1].Text()) {
		t.Fatal("one undo should restore order and pairing")
	}
}

func TestCardControlsFollowMotion(t *testing.T) {
	e := New("![[卡片/A]]\n\n![[卡片/B]]")
	tt := ui.NewTester(func() {
		View(e, Options{Width: 1040, Theme: ui.Current().Theme(), LoadNoteSection: func(ref string) (NoteSection, error) {
			sec, _ := testCompactCardLoader(ref)
			if ref == "卡片/A" {
				sec.Document = ImportMarkdown("one\n\ntwo\n\nthree\n\nfour\n\nfive\n\nsix\n\nseven")
			}
			sec.Card.HasSource = true
			sec.Card.SourceLabel = ref
			return sec, nil
		}, EditCardEmbed: func(string) {}, OpenCardSource: func(string) {}})
	}, 1040, 840)
	tt.Frame()
	check := func() {
		t.Helper()
		for i, ref := range []string{"卡片/A", "卡片/B"} {
			r := e.rows[i]
			_, dy := e.visualOffset(r)
			footer, ok := tt.Find("打开卡片出处 " + ref)
			if !ok || abs32(footer.Y+footer.H-(r.rect.Y+dy+r.rect.H-8)) > 1 {
				t.Fatalf("footer %q = %+v, row %+v, offset %v", ref, footer, r.rect, dy)
			}
			if i == 0 {
				btn, ok := tt.Find("编辑")
				if !ok || abs32(btn.Center().Y-(r.rect.Y+dy+cardEmbedLayoutOf(r.noteSection.cardSize).headerH/2)) > 1 {
					t.Fatalf("edit button = %+v, row %+v offset %v", btn, r.rect, dy)
				}
			}
		}
	}
	check()
	if err := tt.Click("大图尺寸"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if e.motion.blocks[e.handles[1].id].dy == 0 {
		t.Fatal("size change did not animate")
	}
	for range 8 {
		tt.Advance(16 * time.Millisecond)
		check()
	}
	pt := e.handles[0].rect.Center()
	tt.PressButton(pt, 0, 1)
	pt.Y += 18
	tt.MoveTo(pt)
	check()
	tt.ReleaseButton(pt, 0)
}

func saveDragSnapshot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("ARCMD_SNAPSHOT")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestCompactCardDragSnapshot(t *testing.T) {
	if os.Getenv("ARCMD_SNAPSHOT") == "" {
		t.Skip("set ARCMD_SNAPSHOT to render card drag controls")
	}
	e := New("![[卡片/人物设定|size=compact]]\n\n![[卡片/故事背景|size=compact|pair=1]]\n\n![[卡片/章节提纲|size=compact]]\n\n![[卡片/创作笔记|size=medium]]")
	tt := ui.NewTester(func() {
		View(e, Options{Width: 1020, Theme: ui.Current().Theme(), LoadNoteSection: testCompactCardLoader, EditCardEmbed: func(string) {}, ConvertCardEmbed: func(string, string) {}, RevealCardEmbed: func(string) {}, ToggleBookmark: func(string) {}})
	}, 1020, 530)
	tt.Frame()
	tt.MoveTo(e.handles[1].rect.Center())
	tt.Frame()
	saveDragSnapshot(t, tt, "card-grips")
	start := e.handles[2].rect.Center()
	tt.PressButton(start, 0, 1)
	start.Y += 36
	tt.MoveTo(start)
	tt.Advance(32 * time.Millisecond)
	saveDragSnapshot(t, tt, "card-drag")
	tt.ReleaseButton(start, 0)
}

func TestCardDragWheelAndEdgeScroll(t *testing.T) {
	var md strings.Builder
	for i := range 24 {
		fmt.Fprintf(&md, "![[卡片/故事背景%d|size=compact]]\n\n", i)
	}
	e := New(md.String())
	tt := ui.NewTester(func() {
		View(e, Options{Width: 920, Theme: ui.Current().Theme(), LoadNoteSection: testCompactCardLoader, EditCardEmbed: func(string) {}})
	}, 920, 480)
	tt.Frame()
	start := e.handles[0].rect.Center()
	id := e.handles[0].id
	tt.PressButton(start, 0, 1)
	pt := start
	pt.Y += e.handles[1].top - e.handles[0].top + 4
	tt.MoveTo(pt)
	if plan := e.currentDragPlan(); !plan.active || abs32(e.handles[0].top+plan.floatDY-plan.slotY) > .1 {
		t.Fatalf("not snapped: %+v", plan)
	}
	pt.Y = 210
	tt.MoveTo(pt)
	tt.Wheel(pt, 0, 950, false, 0)
	tt.Advance(750 * time.Millisecond)
	plan := e.currentDragPlan()
	if !plan.active || e.Scroll.Y() < 480 || e.dragCard == nil || plan.target < 3 || abs32(e.dragY-e.Scroll.Y()-pt.Y) > 1 {
		t.Fatalf("wheel lost preview: plan=%+v drag=%v scroll=%v", plan, e.dragY, e.Scroll.Y())
	}
	saveDragSnapshot(t, tt, "card-wheel")
	for _, edge := range []float32{478, 2} {
		before := e.Scroll.Y()
		pt.X = 320
		pt.Y = edge
		tt.MoveTo(pt)
		for range 25 {
			tt.Advance(16 * time.Millisecond)
			plan := e.currentDragPlan()
			if !plan.active {
				t.Fatal("edge scrolling switched to a side drop")
			}
			y := e.dragFloatRect(ui.Rect{}, plan).Y - e.Scroll.Y()
			if abs32(y-(edge-start.Y+e.rows[0].rect.Y)) > .1 {
				t.Fatalf("grip drift at %v: preview y=%v scroll=%v", edge, y, e.Scroll.Y())
			}
		}
		delta := e.Scroll.Y() - before
		if edge > 240 && delta < 140 || edge < 240 && delta > -140 || abs32(e.dragY-e.Scroll.Y()-edge) > 1 {
			t.Fatalf("edge=%v delta=%v cursor=%v", edge, delta, e.dragY-e.Scroll.Y())
		}
	}
	target := e.currentDragPlan().target
	tt.ReleaseButton(pt, 0)
	if e.dragActive || target < 2 || e.Doc.Blocks[target].ID != id {
		t.Fatalf("wrong drop after scrolling to %d", target)
	}
	y := e.Scroll.Y()
	tt.Advance(350 * time.Millisecond)
	if e.Scroll.Y() != y {
		t.Fatalf("scroll after release: %v -> %v", y, e.Scroll.Y())
	}
}

func TestBlockDragScrollStopsOnBlur(t *testing.T) {
	e := New(strings.Repeat("paragraph\n\n", 100))
	tt := ui.NewTester(func() { View(e, Options{Width: 760, Theme: ui.Current().Theme()}) }, 760, 420)
	tt.Frame()
	start := e.handles[0].rect.Center()
	tt.PressButton(start, 0, 1)
	tt.MoveTo(ui.Point{X: start.X, Y: 416})
	tt.Advance(700 * time.Millisecond)
	if e.Scroll.Y() < 420 || !e.dragActive {
		t.Fatalf("did not cross screen: %v", e.Scroll.Y())
	}
	top, bottom := e.dragPaintWindow(e.currentDragPlan(), true, 40)
	if e.rows[0].rect.Y < top || e.rows[0].rect.Y > bottom {
		t.Fatal("source text outside lifted paint window")
	}
	tt.SetFocused(false)
	tt.Frame()
	y := e.Scroll.Y()
	tt.Advance(300 * time.Millisecond)
	if e.dragActive || e.Scroll.Y() != y {
		t.Fatal("drag kept scrolling after focus loss")
	}
}

func TestPairBookmarkOwnership(t *testing.T) {
	for _, mask := range []int{1, 2, 3} {
		e := New("![[卡片/A|size=compact]]\n\n![[卡片/B|size=compact]]")
		a, b := e.Doc.Blocks[0].ID, e.Doc.Blocks[1].ID
		marks := map[string]string{}
		if mask&1 != 0 {
			marks[a] = "left"
		}
		if mask&2 != 0 {
			marks[b] = "right"
		}
		var toggled string
		tt := ui.NewTester(func() {
			View(e, Options{Width: 920, Theme: ui.Current().Theme(), LoadNoteSection: testCompactCardLoader, Bookmarks: marks, ToggleBookmark: func(id string) { toggled = id }})
		}, 920, 540)
		tt.Frame()
		if !e.PairCompactCards(b, a, true) {
			t.Fatal("pair failed")
		}
		tt.Advance(400 * time.Millisecond)
		btns := e.visibleBookmarkButtons()
		want := b
		if mask == 1 {
			want = a
		}
		if len(btns) != 1 || !btns[0].marked || btns[0].id != b || btns[0].target != want {
			t.Fatalf("mask %d: %+v", mask, btns)
		}
		tt.ClickAt(ui.Point{X: btns[0].x + 11, Y: btns[0].y + 11})
		if toggled != want {
			t.Fatalf("mask %d toggled %q want %q", mask, toggled, want)
		}
		tt.MoveTo(ui.Point{})
		if !e.SetCardEmbedAlign(b, "left") {
			t.Fatal("split failed")
		}
		tt.Advance(400 * time.Millisecond)
		got := 0
		for _, button := range e.visibleBookmarkButtons() {
			if button.marked {
				if button.id == a {
					got |= 1
				} else if button.id == b {
					got |= 2
				}
			}
		}
		if got != mask {
			t.Fatalf("split flags=%d want %d", got, mask)
		}
	}
}

func TestLargeCardDragPreviewSnapshot(t *testing.T) {
	e := New("![[卡片/章节设定|size=large]]\n\n段落")
	tt := ui.NewTester(func() {
		View(e, Options{Width: 920, Theme: ui.Current().Theme(), LoadNoteSection: func(ref string) (NoteSection, error) {
			sec, _ := testCompactCardLoader(ref)
			sec.Document = ImportMarkdown(strings.Repeat("完整内容保留在文档里。\n\n", 50))
			return sec, nil
		}})
	}, 920, 530)
	tt.Frame()
	start := e.handles[0].rect.Center()
	tt.PressButton(start, 0, 1)
	start.Y += 36
	tt.MoveTo(start)
	tt.Frame()
	plan := e.currentDragPlan()
	if !plan.active {
		t.Fatal("not dragging")
	}
	box := e.dragFloatRect(ui.Rect{}, plan)
	slot, _ := e.dragSlotRect(ui.Rect{}, plan)
	if slot.W != box.W || slot.H != box.H || slot.X != box.X || abs32(e.handles[1].top-slot.Y-slot.H-8) > .1 || box.H > 240 || box.H < 120 {
		t.Fatalf("preview=%+v slot=%v", box, plan.slotH)
	}
	start.Y -= 72
	tt.MoveTo(start)
	tt.Advance(350 * time.Millisecond)
	saveDragSnapshot(t, tt, "card-large-preview")
	start.Y = e.handles[1].top + 8
	tt.MoveTo(start)
	if moved := e.currentDragPlan(); moved.target != 1 || moved.slotH != plan.slotH {
		t.Fatalf("collapsed drop target: %+v", moved)
	}
	tt.ReleaseButton(start, 0)
	if e.rows[1].noteSection == nil || e.rows[1].noteSection.cardSize != CardSizeLarge || e.rows[1].rect.H < 800 {
		t.Fatal("large card changed on release")
	}
}

func TestCoveredCardDragSnapshot(t *testing.T) {
	for _, size := range []string{CardSizeCompact, CardSizeMedium, CardSizeLarge} {
		e := New("![[卡片/磁框视图|size=" + size + "]]\n\n段落")
		tt := ui.NewTester(func() {
			View(e, Options{Width: 1020, Theme: ui.Current().Theme(), LoadNoteSection: func(ref string) (NoteSection, error) {
				sec, _ := testCompactCardLoader(ref)
				sec.Card.Kind = "mixed"
				sec.Card.CoverImage = "image.png"
				sec.Options.LoadImage = func(string) ImageResource { return ImageResource{Loading: true, Width: 800, Height: 600} }
				sec.Document = ImportMarkdown(strings.Repeat("创作笔记。\n\n", 25))
				return sec, nil
			}})
		}, 1020, 660)
		tt.Frame()
		start := e.handles[0].rect.Center()
		tt.PressButton(start, 0, 1)
		start.Y += 35
		tt.MoveTo(start)
		tt.Frame()
		plan := e.currentDragPlan()
		if !plan.active {
			t.Fatal("missing drag plan")
		}
		box := e.dragFloatRect(ui.Rect{}, plan)
		if box.H < 200 || box.H > 430 {
			t.Fatalf("%s preview: %+v", size, box)
		}
		if size == CardSizeLarge {
			slot, _ := e.dragSlotRect(ui.Rect{}, plan)
			if slot.W != box.W || slot.H != box.H || e.handles[1].top != slot.Y+slot.H+8 {
				t.Fatalf("covered card box=%+v slot=%+v next=%v", box, slot, e.handles[1].top)
			}
		}
		saveDragSnapshot(t, tt, "card-cover-drag-"+size)
		tt.ReleaseButton(start, 0)
	}
}

func TestLargeCardDragCancelRestoresLayout(t *testing.T) {
	const ref = "![[卡片/章节设定|size=large]]"
	e := New(ref + "\n\n" + ref)
	tt := ui.NewTester(func() {
		View(e, Options{Width: 920, Theme: ui.Current().Theme(), LoadNoteSection: func(ref string) (NoteSection, error) {
			sec, _ := testCompactCardLoader(ref)
			sec.Document = ImportMarkdown(strings.Repeat("正文。\n\n", 30))
			return sec, nil
		}})
	}, 920, 530)
	tt.Frame()
	height, end := e.rows[0].rect.H, e.contentEnd
	pt := e.handles[0].rect.Center()
	tt.PressButton(pt, 0, 1)
	pt.Y += 22
	tt.MoveTo(pt)
	tt.Frame()
	if e.rows[0].rect.H >= height || e.rows[1].rect.H != height || e.contentEnd >= end {
		t.Fatalf("expected only the dragged occurrence to shrink: %v %v", e.rows[0].rect, e.rows[1].rect)
	}
	tt.SetFocused(false)
	tt.Advance(350 * time.Millisecond)
	if e.dragCardHeight != 0 || e.rows[0].rect.H != height || e.contentEnd != end {
		t.Fatal("canceled drag left the layout collapsed")
	}
}

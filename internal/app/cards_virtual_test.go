package app

import (
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/cards"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestCardVirtualMount(t *testing.T) {
	for _, n := range []int{100, 1000, 5000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			a, _ := newTestApp(t)
			id := a.state.ActiveSpace().ID
			cs := make([]cards.Card, n)
			for i := range cs {
				kind := cards.KindMixed
				if i%3 != 0 {
					kind = cards.KindImage
				}
				cs[i] = cards.Card{ID: fmt.Sprint(i), Title: fmt.Sprintf("Acceptance %d", i), Kind: kind, SpaceID: id, Body: "Hello **ArcMD**"}
			}
			runtime.GC()
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			start := time.Now()
			tt := ui.NewTester(func() {
				ui.ScrollView().TrackScroll(a.cardUI.scroll.Track()).Style(style.Height(720), style.Overflow(style.Scroll)).Children(func() {
					a.libraryCardsMasonry(ui.Current().Theme(), cs, 4, 228)
				})
			}, 980, 720)
			tt.Frame()
			elapsed := time.Since(start)
			runtime.ReadMemStats(&after)
			t.Logf("mount %d cards in %s, alloc %.1f MiB", n, elapsed, float64(after.TotalAlloc-before.TotalAlloc)/(1<<20))
			if _, ok := tt.Find("Acceptance 0"); !ok {
				t.Fatal("missing first card")
			}
			if _, ok := tt.Find(fmt.Sprintf("Acceptance %d", n-1)); ok {
				t.Fatal("mounted offscreen card")
			}
			a.cardUI.scroll.Track().ScrollTo(0, 10000000)
			settle(tt)
			if _, ok := tt.Find(fmt.Sprintf("Acceptance %d", n-1)); !ok {
				t.Fatal("missing last card")
			}
			a.cardUI.scroll.Track().ScrollTo(0, 0)
			settle(tt)
			if _, ok := tt.Find("Acceptance 0"); !ok {
				t.Fatal("missing first card on return")
			}
		})
	}
}

func TestCardVirtualAlbumScroll(t *testing.T) {
	a, _ := newTestApp(t)
	id := a.state.ActiveSpace().ID
	cs := make([]cards.Card, 2000)
	for i := range cs {
		cs[i] = cards.Card{ID: fmt.Sprint(i), Title: fmt.Sprintf("Photo %d", i), Kind: cards.KindImage, Tags: []string{fmt.Sprintf("Group %04d", i/40)}, SpaceID: id}
	}
	tt := ui.NewTester(func() {
		ui.ScrollView().TrackScroll(a.cardUI.scroll.Track()).Style(style.Height(720), style.Overflow(style.Scroll)).Children(func() {
			a.libraryCardsAlbum(ui.Current().Theme(), cs, 4)
		})
	}, 980, 720)
	settle(tt)
	for _, step := range []struct {
		f    float32
		near int
	}{{0, 0}, {0.5, 1000}, {1, 1999}, {0, 0}} {
		a.cardUI.scroll.Track().ScrollTo(0, step.f*a.cardUI.scroll.MaxY())
		settle(tt)
		found := false
		for i := max(0, step.near-12); i <= min(1999, step.near+12); i++ {
			name := fmt.Sprintf("Photo %d", i)
			if r, ok := tt.Find(name); ok && r.Y > 0 && r.Y+r.H < 720 {
				if err := tt.Click(name); err != nil {
					t.Fatal(err)
				}
				if a.cardUI.selectedID != fmt.Sprint(i) {
					t.Fatal("wrong selected ID", i, a.cardUI.selectedID)
				}
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("gap near %d, offset %.1f / %.1f", step.near, a.cardUI.scroll.Y(), a.cardUI.scroll.MaxY())
		}
	}
}

func BenchmarkCardMasonryLayout(b *testing.B) {
	items := make([]cards.Card, 5000)
	for i := range items {
		items[i].Kind = cards.KindImage
	}
	b.ReportAllocs()
	for b.Loop() {
		layout := buildCardMasonryLayout(items, 4)
		_ = layout[0].visibleSpan(12000, 13000)
	}
}

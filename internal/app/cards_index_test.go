package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/cards"
	"github.com/egoist/mygo"
)

func TestCardIndexSaveDuringRefresh(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	saved, _, err := cards.Save(sp.Root, cards.Card{SpaceID: sp.ID, Title: "one", Body: "before"})
	if err != nil {
		t.Fatal(err)
	}
	a.refreshCards()
	before := a.cardIndex
	callbacks := make(chan func(), 2)
	a.search.async = true
	a.runAsync = func(fn func()) { callbacks <- fn }
	next := func() func() {
		t.Helper()
		select {
		case fn := <-callbacks:
			return fn
		case <-time.After(5 * time.Second):
			t.Fatal("scan timed out")
			return nil
		}
	}
	a.refreshCards()
	stale := next()
	saved.Body = "after"
	saved, old, err := cards.Save(sp.Root, saved)
	if err != nil {
		t.Fatal(err)
	}
	a.syncSavedCard(sp, saved, old)
	gen := a.cardGen
	stale()
	verify := func(ix *cards.Index, want string) {
		t.Helper()
		c, ok := ix.FindByRel(sp.ID, saved.RelPath)
		if !ok || strings.TrimSpace(c.Body) != want {
			t.Fatalf("got %q, want %q", c.Body, want)
		}
	}
	verify(before, "before")
	verify(a.cardIndex, "after")
	next()()
	if a.cardGen != gen {
		t.Fatal("verifying a local save caused a second refresh")
	}
	verify(a.cardIndex, "after")
	disk, err := cards.LoadCache(a.cardIndexCachePath(), a.cardSpaceRefs())
	if err != nil {
		t.Fatal(err)
	}
	verify(disk, "after")

	a.refreshCards()
	stale = next()
	a.trashFile = os.Remove // Only touch the fixture in t.TempDir().
	if _, ok := a.trashCard(saved); !ok {
		t.Fatal("delete failed")
	}
	stale()
	if _, ok := a.cardIndex.FindByRel(sp.ID, saved.RelPath); ok {
		t.Fatal("stale scan restored deleted card")
	}
	next()()
	disk, err = cards.LoadCache(a.cardIndexCachePath(), a.cardSpaceRefs())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := disk.FindByRel(sp.ID, saved.RelPath); ok {
		t.Fatal("cache retained deleted card")
	}
}

func TestCardIndexWatcherBeforeWarmLoad(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	saved, _, err := cards.Save(sp.Root, cards.Card{SpaceID: sp.ID, Title: "Memo", Body: "before"})
	if err != nil {
		t.Fatal(err)
	}
	a.refreshCards()
	if _, err := os.Stat(a.cardIndexCachePath()); err != nil {
		t.Fatal(err)
	}
	a.cardIndex = nil
	full := filepath.Join(sp.Root, saved.RelPath)
	raw, err := os.ReadFile(full)
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(string(raw), "before", "edited", 1)
	if err := os.WriteFile(full, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(full, saved.Modified, saved.Modified); err != nil {
		t.Fatal(err)
	}
	a.filesChanged(sp.ID, []mygo.FileEvent{{Path: saved.RelPath, Op: mygo.FileWrite}})
	got, ok := a.ensureCardIndex().FindByRel(sp.ID, saved.RelPath)
	if !ok || strings.TrimSpace(got.Body) != "edited" {
		t.Fatalf("warm cache masked external edit: %q", got.Body)
	}
}

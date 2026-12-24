package app

import (
	"slices"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/dbview"
)

// A picture pasted into a database record's side peek must stay decoded while
// the peek is on screen. The peek sits beside the board, table or gallery, so
// excluding it from the visible documents made window maintenance evict its
// images every frame and the picture never left its loading placeholder.
func TestDatabasePeekKeepsPastedImageDecoded(t *testing.T) {
	a, tt := newTestApp(t)
	updates := make(chan func(), 256)
	a.search.async = true
	a.runAsync = func(fn func()) { updates <- fn }
	defer func() {
		a.search.async = false
		a.runAsync = nil
	}()

	_, dbRel := seedAppDatabase(t, a, "Tasks")
	a.refreshTree()
	a.open(dbRel)
	tt.Frame()

	store := a.doc.dbView.Store
	rec, err := store.CreateRecord("未命名记录", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	a.openRecordPeek(a.doc, store, a.state.ActiveSpace(), rec, dbview.OpenSidePeek)
	tt.Frame()
	pd := a.dbPeek.doc
	if pd == nil {
		t.Fatal("side peek did not open its record document")
	}
	if !slices.Contains(a.visibleDocuments(), pd) {
		t.Fatal("the side peek document must count as visible")
	}

	_, pngBytes := pngFile(t, "pasted.png")
	a.withDocument(pd, func() { a.pasteImage(pngBytes) })

	var url string
	for _, b := range pd.ed.Doc.Blocks {
		if b.Kind == "image" {
			url = b.URL
		}
	}
	if url == "" {
		t.Fatalf("pasting did not insert an image; blocks=%v", blockList(a))
	}

	// Deliver background decodes and render frames until the picture is
	// decoded, then keep rendering: maintenance must not take it away again.
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		tt.Frame()
		if c, ok := pd.imgCache[url]; ok && c.resource.HasVisual() {
			break
		}
		select {
		case update := <-updates:
			update()
		case <-deadline.C:
			t.Fatalf("pasted image never decoded in the side peek; cache=%+v", pd.imgCache[url])
		}
	}
	for range 5 {
		drainUpdates(updates)
		tt.Frame()
	}
	c, ok := pd.imgCache[url]
	if !ok || !c.resource.HasVisual() {
		t.Fatalf("maintenance evicted the decoded picture; cache=%+v", c)
	}
	if res := a.imageResourceFor(pd, url); !res.HasVisual() {
		t.Fatalf("image resource is not visual: %+v", res)
	}
	a.closeRecordPeek()
	if slices.Contains(a.visibleDocuments(), pd) {
		t.Fatal("closed peek still counts as visible")
	}
}

func drainUpdates(updates <-chan func()) {
	for {
		select {
		case fn := <-updates:
			fn()
		default:
			return
		}
	}
}

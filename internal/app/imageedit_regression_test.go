package app

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/cards"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const repeatedImageSrc = "assets/repeated.png"

func newCardImageFixture(t *testing.T, body string) (*App, cards.Card) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	full := filepath.Join(sp.Root, cards.DirName, repeatedImageSrc)
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, encodeSolidPNG(t, 32, 16, color.RGBA{A: 255}), 0644); err != nil {
		t.Fatal(err)
	}
	c, _, err := cards.Save(sp.Root, cards.Card{SpaceID: sp.ID, Title: "Repeated", Kind: cards.KindImage, Cover: repeatedImageSrc, Body: body})
	if err != nil {
		t.Fatal(err)
	}
	c.SpaceID = sp.ID
	a.refreshCards()
	return a, c
}

func TestCardImageHiddenCoverOccurrence(t *testing.T) {
	a, c := newCardImageFixture(t, "![cover](assets/repeated.png)\n\n![body](assets/repeated.png)")
	ed := a.ensureCardDetailEditor(c, true)
	if len(ed.Doc.Blocks) != 1 || ed.Doc.Blocks[0].URL != repeatedImageSrc || a.cardUI.detailCoverBlock == nil {
		t.Fatalf("fixture: %+v", ed.Doc.Blocks)
	}
	opts := a.cardImageOptions(c, ed)
	result, err := opts.EditImage(cardAnnotation(ed))
	next := result.Src
	if err != nil {
		t.Fatal(err)
	}
	saved, _ := a.cardIndex.FindByRel(c.SpaceID, c.RelPath)
	t.Logf("new=%s cover=%s body=%q", next, saved.Cover, saved.Body)
	if saved.Cover != repeatedImageSrc || editor.ImportMarkdown(saved.Body).Blocks[1].URL != next {
		t.Error("edited cover instead of body")
	}
}

func TestCardImageRejectsExternalEdit(t *testing.T) {
	a, c := newCardImageFixture(t, "![cover](assets/repeated.png)\n\nold")
	sp := a.state.ActiveSpace()
	opts := a.cardImageOptions(c, nil)
	other := c
	other.Body += "\n\nEXTERNAL_CHANGE"
	if _, _, err := cards.Save(sp.Root, other); err != nil {
		t.Fatal(err)
	}
	if err := a.checkCardFile(sp, c); err == nil {
		t.Fatal("expected conflict before test")
	}
	_, err := opts.EditImage(editor.ImageEdit{ImageTarget: editor.ImageTarget{InlineAt: -1, IsCover: true, Src: repeatedImageSrc}, Annotated: makeSolidRGBA(32, 16, color.RGBA{A: 255}), Mode: editor.ImageOverwriteCurrent})
	if err == nil {
		t.Fatal("accepted stale card")
	}
	text, _ := vault.Read(sp.Root, c.RelPath)
	if !strings.Contains(text, "EXTERNAL_CHANGE") {
		t.Errorf("lost newer text; save returned %v", err)
	}
}

func TestCardImageFailedCommitRollsBack(t *testing.T) {
	a, c := newCardImageFixture(t, "![cover](assets/repeated.png)")
	sp := a.state.ActiveSpace()
	// An unmatched ordinal forces failure after the sibling was created.
	_, err := a.saveAnnotatedCardImageMode(c, 5, repeatedImageSrc, makeSolidRGBA(32, 16, color.RGBA{A: 255}), editor.ImageOverwriteCurrent)
	files, _ := os.ReadDir(filepath.Join(sp.Root, cards.DirName, "assets"))
	if err == nil || len(files) != 1 {
		t.Errorf("err=%v, remaining=%v", err, files)
	}
}

func TestRotateSharedAbsoluteAndRelativeImage(t *testing.T) {
	for _, entry := range []string{"A.md", "B.md"} {
		t.Run(entry, func(t *testing.T) {
			a, tt := newTestApp(t)
			full := filepath.Join(root(a), "one.png")
			original := encodeSolidPNG(t, 32, 16, color.RGBA{A: 255})
			if err := os.WriteFile(full, original, 0644); err != nil {
				t.Fatal(err)
			}
			for rel, src := range map[string]string{"A.md": "one.png", "B.md": filepath.ToSlash(full)} {
				if err := vault.Write(root(a), rel, "![one](<"+src+">)"); err != nil {
					t.Fatal(err)
				}
			}
			a.open(entry)
			focusDocument(a, tt)
			settle(tt)
			if err := tt.Click("查看图片：one.png"); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyEnter)
			settle(tt)
			for _, label := range []string{"旋转与翻转", "顺时针旋转 90°"} {
				if err := tt.Click(label); err != nil {
					t.Fatalf("%v: %v", err, tt.Texts())
				}
				settle(tt)
			}
			if got, err := os.ReadFile(full); err != nil || !bytes.Equal(got, original) {
				t.Errorf("image changed before confirmation: %v", err)
			}
			if !tt.HasText("该图片在当前空间中有 2 处引用") || !tt.HasText("A") || !tt.HasText("B") {
				t.Fatalf("missing shared image confirmation: %v", tt.Texts())
			}
		})
	}
}

func TestImageRefsDetectNewDocumentBeforeWatcher(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := os.WriteFile(filepath.Join(sp.Root, "one.png"), encodeSolidPNG(t, 32, 16, color.RGBA{A: 255}), 0644); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(sp.Root, "A.md", "![one](one.png)"); err != nil {
		t.Fatal(err)
	}
	a.open("A.md")
	first := a.docImageRefInfo(a.doc, "one.png")
	if err := vault.Write(sp.Root, "B.md", "![one](one.png)"); err != nil {
		t.Fatal(err)
	}
	next := a.docImageRefInfo(a.doc, "one.png")
	count := a.collectSpaceAttachmentRefs(sp, false)[canonicalPath(filepath.Join(sp.Root, "one.png"))]
	if first.RefCount != 1 || count != 2 || next.RefCount != count {
		t.Errorf("opened=%d rechecked=%d scanned=%d canOverwriteAll=%v", first.RefCount, next.RefCount, count, next.CanOverwriteAll)
	}
}

func TestCardLibrarySwitchKeepsVisibleImages(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1800, 1000)
	sp := a.state.ActiveSpace()
	dir := filepath.Join(sp.Root, cards.DirName, "assets")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	ink := color.RGBA{R: 100, A: 255}
	data := encodeSolidPNG(t, 1920, 1200, ink)
	var items []cards.Card
	for i := range 6 {
		title := fmt.Sprintf("Switch %d", i)
		src := fmt.Sprintf("assets/%d.png", i)
		if err := os.WriteFile(filepath.Join(sp.Root, cards.DirName, src), data, 0644); err != nil {
			t.Fatal(err)
		}
		c, _, err := cards.Save(sp.Root, cards.Card{SpaceID: sp.ID, Title: title, Kind: cards.KindImage, Cover: src, Body: "![image](" + src + ")"})
		if err != nil {
			t.Fatal(err)
		}
		c.SpaceID = sp.ID
		items = append(items, c)
	}
	a.openCardInLibrary(items[0].ID, sp.ID)
	a.search.async = true
	ready := make(chan func(), 64)
	a.runAsync = func(fn func()) { ready <- fn }
	gen := a.cardGen
	settle(tt)
	h := a.cardImgDocs[sp.ID]
	for i := range items {
		select {
		case finish := <-ready:
			finish()
		case <-time.After(5 * time.Second):
			t.Fatal("missing image", i)
		}
		tt.Frame()
	}
	settle(tt)
	if gen != a.cardGen {
		t.Fatal("image decode rebuilt the library")
	}
	checkPaint := func() {
		t.Helper()
		if h == nil || len(h.cardViewport.tiles) != len(items) {
			t.Fatal("expected all six covers on screen")
		}
		frame := tt.Image()
		for el, tile := range h.cardViewport.tiles {
			r := el.Bounds()
			got := frame.RGBAAt(int(r.X+r.W/2), int(r.Y+r.H/2))
			if got != ink {
				t.Fatalf("cover %s painted %v, want %v", tile.key, got, ink)
			}
		}
	}
	checkPaint()
	for _, c := range items {
		if err := tt.Click(c.Title); err != nil {
			t.Fatal(err)
		}
		for range 4 {
			tt.Frame()
			for _, item := range items {
				key := filepath.Join(sp.Root, cards.DirName, item.CoverImage)
				if h.imgCache[key].resource.Bitmap == nil {
					t.Fatalf("selecting %s lost %s, cache=%d visible=%d", c.Title, item.Title, len(h.imgCache), len(h.cardViewport.tiles))
				}
			}
		}
		if a.cardUI.selectedID != c.ID {
			t.Fatal("card selection did not change", c.Title)
		}
		checkPaint()
	}
	a.cardUI.kind = cards.KindImage
	a.modelChanged()
	settle(tt)
	checkPaint()
}

func TestCardDetailImagesStayLoadedAcrossRefresh(t *testing.T) {
	const body = "![cover](assets/repeated.png)\n\n![a](assets/a.png)\n\n![b](assets/b.png)\n\n![c](assets/c.png)"
	a, c := newCardImageFixture(t, body)
	sp := a.state.ActiveSpace()
	// Four individually small images together exceed the 32 MiB cache.
	data := encodeSolidPNG(t, 1600, 1440, color.RGBA{A: 255})
	urls := cards.AllImages(body)
	for _, u := range urls {
		if err := os.WriteFile(filepath.Join(sp.Root, cards.DirName, u), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	a.search.async = true
	ready := make(chan func(), 16)
	a.runAsync = func(fn func()) { ready <- fn }
	refresh := ui.NewSignal(0)
	tt := ui.NewTester(func() {
		ui.DynamicOn(refresh.Get, func(n int) {
			if n >= 0 {
				a.libraryCardDetailContent(ui.Current().Theme(), c, 380)
			}
		})
	}, 380, 800)
	tt.Frame()
	initial, ok := tt.Find("设为封面 4")
	if !ok {
		t.Fatal("cover area missing during initial decode")
	}
	ed := a.cardUI.detailEd
	for i := range urls {
		select {
		case finish := <-ready:
			finish()
		case <-time.After(5 * time.Second):
			t.Fatal("missing card image decode", i)
		}
		refresh.Set(i + 1)
		tt.Advance(time.Millisecond)
	}
	h := a.cardImgDocs[c.SpaceID]
	for _, u := range urls {
		if h.imgCache[filepath.Join(sp.Root, cards.DirName, u)].resource.Bitmap == nil {
			t.Fatalf("detail image %s evicted or decoding again", u)
		}
	}
	if final, ok := tt.Find("设为封面 4"); !ok || final != initial || ed != a.cardUI.detailEd {
		t.Fatal("cover shifted or body editor was replaced during decode")
	}
	refresh.Set(-1)
	tt.Frame()
	tt.Advance(time.Millisecond)
	var total int64
	for _, item := range h.imgCache {
		total += bitmapBytes(item.resource)
	}
	if total > maxDocBitmapBytes {
		t.Fatal("closed detail still holds over-budget images")
	}
}

func TestCardImagesRespectBitmapBudget(t *testing.T) {
	a, c := newCardImageFixture(t, "![cover](assets/repeated.png)")
	sp := a.state.ActiveSpace()
	a.search.async = true
	done := make(chan func(), 32)
	a.runAsync = func(fn func()) { done <- fn }
	data := encodeSolidPNG(t, 1024, 512, color.RGBA{A: 255})
	for i := range 32 {
		url := "assets/test-" + string(rune(0x4e00+i)) + ".png"
		if err := os.WriteFile(filepath.Join(sp.Root, cards.DirName, url), data, 0644); err != nil {
			t.Fatal(err)
		}
		c.CoverImage = url
		res := a.cardCoverImage(c)
		if !res.Loading {
			t.Fatal("expected loading")
		}
		(<-done)()
		if a.cardCoverImage(c).Bitmap == nil {
			t.Fatal("missing bitmap")
		}
	}
	a.flushPendingCardImages()
	h := a.cardImgDocs[sp.ID]
	var n int64
	for _, entry := range h.imgCache {
		n += bitmapBytes(entry.resource)
	}
	t.Logf("card images=%d dims=%d pixel estimate=%d MiB clock=%d", len(h.imgCache), len(h.imgDims), n>>20, h.imgClock)
	if n > maxDocBitmapBytes || len(h.imgCache) > maxResidentDocImages || len(h.imgDims) > maxResidentDocImages {
		t.Errorf("card holder exceeds document budget")
	}
}

func TestCardImageQuickDiscard(t *testing.T) {
	a, c := newCardImageFixture(t, "![cover](assets/repeated.png)\n\n![body](assets/repeated.png)")
	sp := a.state.ActiveSpace()
	a.enterCardQuickEdit(c)
	ed := a.cardUI.detailEd
	opts := a.cardImageOptions(c, ed)
	result, err := opts.EditImage(cardAnnotation(ed))
	next := result.Src
	if err != nil {
		t.Fatal(err)
	}
	if !a.exitCardQuickEdit(false) {
		t.Fatal("cancel failed")
	}
	if _, err := os.Stat(filepath.Join(sp.Root, cards.DirName, next)); err == nil {
		t.Errorf("discarded edit kept unused file %s", next)
	}
}

func cardAnnotation(ed *editor.Editor) editor.ImageEdit {
	b := ed.Doc.Blocks[0]
	return editor.ImageEdit{ImageTarget: editor.ImageTarget{BlockID: b.ID, InlineAt: -1, Src: b.URL}, Annotated: makeSolidRGBA(32, 16, color.RGBA{R: 255, A: 255}), Mode: editor.ImageOverwriteCurrent}
}

func TestCardImageQuickEditPublication(t *testing.T) {
	for _, picker := range []bool{false, true} {
		name := "library"
		if picker {
			name = "picker"
		}
		t.Run(name, func(t *testing.T) {
			a, c := newCardImageFixture(t, "![cover](assets/repeated.png)\n\n![body](assets/repeated.png)")
			sp := a.state.ActiveSpace()
			var ed *editor.Editor
			var exit func(bool) bool
			if picker {
				a.enterPickerCardQuickEdit(c)
				ed, exit = a.cardPicker.detailEd, a.exitPickerCardQuickEdit
			} else {
				a.enterCardQuickEdit(c)
				ed, exit = a.cardUI.detailEd, a.exitCardQuickEdit
			}
			opts := a.cardImageOptions(c, ed)
			if caps := opts.ImageRefStatus(repeatedImageSrc); !caps.Draft || caps.CanOverwriteAll || !caps.CanOverwriteCurrent {
				t.Fatalf("unsafe draft permissions: %+v", caps)
			}
			first, err := opts.EditImage(cardAnnotation(ed))
			if err != nil {
				t.Fatal(err)
			}
			if opts.LoadRawImage(first.Src) == nil || opts.LoadImage(first.Src).Bitmap == nil {
				t.Fatal("draft unavailable for chained edits")
			}
			req := cardAnnotation(ed)
			req.Annotated = nil
			req.Transform = editor.ImageRotateCW
			next, err := opts.EditImage(req)
			if err != nil || next.Src == first.Src {
				t.Fatalf("chain failed: %+v %v", next, err)
			}
			dir := filepath.Join(sp.Root, cards.DirName, "assets")
			files, err := os.ReadDir(dir)
			if err != nil || len(files) != 1 {
				t.Fatalf("premature publish: %v %v", files, err)
			}
			if !exit(true) {
				t.Fatal("quick save failed")
			}
			raw, err := vault.Read(sp.Root, c.RelPath)
			if err != nil {
				t.Fatal(err)
			}
			saved := cards.Parse(c.RelPath, raw, time.Time{})
			body := editor.ImportMarkdown(saved.Body)
			if saved.Cover != repeatedImageSrc || len(body.Blocks) != 2 || body.Blocks[0].URL != repeatedImageSrc {
				t.Fatalf("wrong cover: %q", raw)
			}
			files, err = os.ReadDir(dir)
			if err != nil || len(files) != 2 {
				t.Fatalf("published intermediate draft: %v %v", files, err)
			}
			data, err := os.ReadFile(filepath.Join(sp.Root, cards.DirName, body.Blocks[1].URL))
			if err != nil {
				t.Fatal(err)
			}
			img, _, err := image.Decode(bytes.NewReader(data))
			if err != nil || img.Bounds().Size() != image.Pt(16, 32) {
				t.Fatal("published wrong pixels")
			}
		})
	}
}

func TestCardImageDraftConflictRollsBackAndRetainsEdits(t *testing.T) {
	a, c := newCardImageFixture(t, "![cover](assets/repeated.png)\n\n![body](assets/repeated.png)")
	sp := a.state.ActiveSpace()
	a.enterPickerCardQuickEdit(c)
	ed := a.cardPicker.detailEd
	opts := a.cardImageOptions(c, ed)
	result, err := opts.EditImage(cardAnnotation(ed))
	if err != nil {
		t.Fatal(err)
	}
	other := c
	other.Body += "\n\nnewer"
	if _, _, err := cards.Save(sp.Root, other); err != nil {
		t.Fatal(err)
	}
	if a.exitPickerCardQuickEdit(true) {
		t.Fatal("stale draft committed")
	}
	files, err := os.ReadDir(filepath.Join(sp.Root, cards.DirName, "assets"))
	if err != nil || len(files) != 1 || opts.LoadRawImage(result.Src) == nil {
		t.Fatalf("failed rollback: %v %v", files, err)
	}
	if !a.exitPickerCardQuickEdit(false) || a.cardPicker.detailAssets != nil {
		t.Fatal("cancel retained draft assets")
	}
}

func TestImageReferenceScanRejectsStaleResult(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := os.WriteFile(filepath.Join(sp.Root, "one.png"), encodeSolidPNG(t, 32, 16, color.RGBA{A: 255}), 0644); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(sp.Root, "A.md", "![one](one.png)"); err != nil {
		t.Fatal(err)
	}
	a.open("A.md")
	done := make(chan func(), 1)
	a.search.async = true
	a.runAsync = func(fn func()) { done <- fn }
	var called bool
	a.checkDocImageRefs(a.doc, editor.ImageTarget{Src: "one.png", InlineAt: -1}, func(info editor.ImageRefInfo, err error) {
		called = true
		if err == nil || info.CanOverwriteAll {
			t.Fatal("stale background check granted overwrite")
		}
	})
	finish := <-done
	a.invalidateResolvedImages()
	finish()
	if !called {
		t.Fatal("stale check did not release pending state")
	}
}

func TestCardGridSkipsOffscreenImages(t *testing.T) {
	a, c := newCardImageFixture(t, "![cover](assets/repeated.png)")
	sp := a.state.ActiveSpace()
	data := encodeSolidPNG(t, 64, 32, color.RGBA{A: 255})
	var items []cards.Card
	for i := range 40 {
		c.ID = fmt.Sprint(i)
		c.CoverImage = fmt.Sprintf("assets/%d.png", i)
		if err := os.WriteFile(filepath.Join(sp.Root, cards.DirName, c.CoverImage), data, 0644); err != nil {
			t.Fatal(err)
		}
		items = append(items, c)
	}
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Height(400), style.Overflow(style.Clip)).Children(func() {
			a.libraryCardsMasonry(ui.Current().Theme(), items, 2, 220)
		})
	}, 500, 400)
	tt.Frame()
	h := a.cardImgDocs[sp.ID]
	if h == nil || len(h.imgCache) == 0 || len(h.imgCache) > 6 {
		t.Fatal("grid decoded offscreen covers or skipped visible covers")
	}
}

func TestEditSeparateCoverAfterInlineImage(t *testing.T) {
	a, c := newCardImageFixture(t, "Text ![body](assets/repeated.png) end\n\n![cover](assets/repeated.png)")
	opts := a.cardImageOptions(c, nil)
	result, err := opts.EditImage(editor.ImageEdit{
		ImageTarget: editor.ImageTarget{Src: repeatedImageSrc, IsCover: true, InlineAt: -1},
		Mode:        editor.ImageOverwriteCurrent,
		Annotated:   makeSolidRGBA(32, 16, color.RGBA{A: 255}),
	})
	if err != nil {
		t.Fatal(err)
	}
	saved, ok := a.cardIndex.FindByRel(c.SpaceID, c.RelPath)
	if !ok || result.Src == repeatedImageSrc || saved.Cover != result.Src ||
		!strings.Contains(saved.Body, "![body]("+repeatedImageSrc+")") ||
		!strings.Contains(saved.Body, "![cover]("+result.Src+")") {
		t.Fatalf("unexpected cover edit: %q %q", saved.Cover, saved.Body)
	}
}

func TestPickerImageBeforeHiddenCover(t *testing.T) {
	a, c := newCardImageFixture(t, "Text ![body](assets/repeated.png) end\n\n![cover](assets/repeated.png)")
	ed := a.ensureCardPickerEditor(c, true)
	if a.cardPicker.detailCoverIdx != 1 {
		t.Fatal("expected a separately displayed cover after text")
	}
	opts := a.cardImageOptions(c, ed)
	req := editor.ImageEdit{ImageTarget: editor.ImageTarget{InlineAt: ed.Doc.Leaves()[0].Start + 5, Src: repeatedImageSrc}, Mode: editor.ImageOverwriteCurrent, Annotated: makeSolidRGBA(32, 16, color.RGBA{A: 255})}
	result, err := opts.EditImage(req)
	if err != nil {
		t.Fatal(err)
	}
	saved, ok := a.cardIndex.FindByRel(c.SpaceID, c.RelPath)
	if !ok || saved.Cover != repeatedImageSrc || !strings.Contains(saved.Body, result.Src) || !strings.Contains(saved.Body, repeatedImageSrc) {
		t.Fatalf("unexpected card after inline edit: %q %q", saved.Cover, saved.Body)
	}
}

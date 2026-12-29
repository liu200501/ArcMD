package app

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/cards"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func makeSolidRGBA(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func encodeSolidPNG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, makeSolidRGBA(w, h, c)); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func encodeSolidJPEG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, makeSolidRGBA(w, h, c), &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSaveAnnotatedImageCopyAndReplace(t *testing.T) {
	a, _ := newTestApp(t)
	a.now = time.Date(2026, 12, 21, 17, 5, 30, 0, time.Local)

	sp := a.state.ActiveSpace()
	assetsDir := filepath.Join(sp.Root, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pngPath := filepath.Join(assetsDir, "demo.png")
	jpgPath := filepath.Join(assetsDir, "photo.jpg")
	origPNG := encodeSolidPNG(t, 40, 30, color.RGBA{20, 40, 200, 255})
	origJPG := encodeSolidJPEG(t, 40, 30, color.RGBA{20, 200, 40, 255})
	if err := os.WriteFile(pngPath, origPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jpgPath, origJPG, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(sp.Root, "Notes.md", "# Notes\n\n![demo](assets/demo.png)\n\n![photo](assets/photo.jpg)\n"); err != nil {
		t.Fatal(err)
	}
	a.open("Notes.md")

	// 1. Save copy beside source file with native short semantic suffix (-批注 / -批注-2).
	annotated := makeSolidRGBA(40, 30, color.RGBA{220, 30, 30, 255})
	if err := a.saveAnnotatedImage(a.doc, "assets/demo.png", annotated, false); err != nil {
		t.Fatalf("saveAnnotatedImage copy failed: %v", err)
	}
	wantCopy := filepath.Join(assetsDir, "demo-批注.png")
	copyBytes, err := os.ReadFile(wantCopy)
	if err != nil {
		t.Fatalf("expected semantic-suffix copy %s: %v", wantCopy, err)
	}
	if decoded, _, err := image.Decode(bytes.NewReader(copyBytes)); err != nil {
		t.Fatalf("saved copy is not valid image: %v", err)
	} else if r, _, _, _ := decoded.At(5, 5).RGBA(); r < 50000 {
		t.Fatalf("saved copy did not preserve annotated red pixel: r=%d", r)
	}
	// Original file must remain untouched.
	afterOrig, _ := os.ReadFile(pngPath)
	if !bytes.Equal(afterOrig, origPNG) {
		t.Fatal("save copy unexpectedly modified original file")
	}

	// Saving a second copy gets -批注-2.png; annotating demo-批注.png strips prior
	// suffix and gets -批注-3.png instead of stacking -批注-批注.png.
	if err := a.saveAnnotatedImage(a.doc, "assets/demo.png", annotated, false); err != nil {
		t.Fatalf("second save copy failed: %v", err)
	}
	wantCopy2 := filepath.Join(assetsDir, "demo-批注-2.png")
	if _, err := os.Stat(wantCopy2); err != nil {
		t.Fatalf("expected sequential copy %s: %v", wantCopy2, err)
	}
	if err := a.saveAnnotatedImage(a.doc, "assets/demo-批注.png", annotated, false); err != nil {
		t.Fatalf("chained save copy failed: %v", err)
	}
	wantCopy3 := filepath.Join(assetsDir, "demo-批注-3.png")
	if _, err := os.Stat(wantCopy3); err != nil {
		t.Fatalf("expected stripped chained copy %s: %v", wantCopy3, err)
	}

	// 2. Replace source file in place (PNG) and verify backup in trashbin.
	var trashed []string
	a.trashFile = func(p string) error {
		trashed = append(trashed, p)
		return os.Remove(p)
	}
	if err := a.saveAnnotatedImage(a.doc, "assets/demo.png", annotated, true); err != nil {
		t.Fatalf("replace PNG source failed: %v", err)
	}
	if len(trashed) != 1 || filepath.Clean(trashed[0]) != filepath.Clean(pngPath) {
		t.Fatalf("expected original file to be backed up via trash before replace, got %v", trashed)
	}
	replacedBytes, err := os.ReadFile(pngPath)
	if err != nil {
		t.Fatal(err)
	}
	if decoded, _, err := image.Decode(bytes.NewReader(replacedBytes)); err != nil {
		t.Fatalf("replaced PNG invalid: %v", err)
	} else if r, _, _, _ := decoded.At(5, 5).RGBA(); r < 50000 {
		t.Fatalf("replaced PNG missing annotated red pixel: r=%d", r)
	}

	// 3. Replace JPEG source preserves JPEG encoding.
	if err := a.saveAnnotatedImage(a.doc, "assets/photo.jpg", annotated, true); err != nil {
		t.Fatalf("replace JPG source failed: %v", err)
	}
	jpgOut, err := os.ReadFile(jpgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(jpgOut, []byte{0xff, 0xd8, 0xff}) {
		t.Fatal("replacing a .jpg file should preserve JPEG format")
	}

	// 4. Remote image refuses replace, but allows saving copy to assets.
	if err := a.saveAnnotatedImage(a.doc, "https://example.com/remote.png", annotated, true); err == nil {
		t.Fatal("expected error replacing remote image")
	}
	if err := a.saveAnnotatedImage(a.doc, "https://example.com/remote.png", annotated, false); err != nil {
		t.Fatalf("expected remote image copy to save into assets: %v", err)
	}
	entries, _ := os.ReadDir(assetsDir)
	foundRemoteCopy := false
	for _, ent := range entries {
		if strings.HasPrefix(ent.Name(), "remote-批注") {
			foundRemoteCopy = true
			break
		}
	}
	if !foundRemoteCopy {
		t.Fatalf("expected remote copy in assets/, got %v", entries)
	}
}

func TestCardCoverZoomOpensLightboxAndRevealsSource(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	coverDir := filepath.Join(sp.Root, cards.DirName, "assets")
	if err := os.MkdirAll(coverDir, 0o755); err != nil {
		t.Fatal(err)
	}
	coverFile := filepath.Join(coverDir, "hero.png")
	if err := os.WriteFile(coverFile, encodeSolidPNG(t, 320, 200, color.RGBA{40, 130, 210, 255}), 0o644); err != nil {
		t.Fatal(err)
	}

	card := cards.Card{
		ID:      "card-cover-zoom",
		SpaceID: sp.ID,
		Title:   "封面放大测试卡",
		Kind:    cards.KindImage,
		Cover:   "assets/hero.png",
		Body:    "![hero](assets/hero.png)\n\n卡片正文",
	}
	saved, _, err := cards.Save(sp.Root, card)
	if err != nil {
		t.Fatal(err)
	}
	saved.SpaceID = sp.ID
	saved.SpaceName = sp.Name
	a.cardIndex = nil

	var revealed string
	a.revealFile = func(p string) { revealed = p }

	// Open card cover directly in the shared lightbox and verify reveal + Escape.
	a.openCardCoverLightbox(saved, saved.CoverImage, ui.Rect{X: 100, Y: 100, W: 200, H: 120})
	tt.Frame()
	if !a.cardLightbox.IsOpen() {
		t.Fatal("card cover lightbox did not open")
	}
	if !a.modalBlocksLibraryEsc() {
		t.Fatal("open card cover lightbox must block library Escape")
	}
	if err := tt.Click("打开源文件"); err != nil {
		t.Fatalf("click 打开源文件 in card lightbox failed: %v", err)
	}
	if filepath.Clean(revealed) != filepath.Clean(coverFile) {
		t.Fatalf("revealed = %q, want %q", revealed, coverFile)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.cardLightbox.IsOpen() {
		t.Fatal("Escape did not close card cover lightbox")
	}
}

func TestCardAssetSaveDoesNotBlackoutLibraryCovers(t *testing.T) {
	a, tt := newTestApp(t)
	a.now = time.Date(2026, 12, 21, 19, 30, 0, 0, time.Local)
	a.trashFile = func(p string) error { return os.Remove(p) }
	// Enable the real async image cache pipeline (holder.imgCache + background
	// decode + onImageChange) to faithfully reproduce production behavior.
	a.search.async = true
	decodedCh := make(chan func(), 32)
	a.runAsync = func(fn func()) { decodedCh <- fn }
	drainAsync := func(want int) {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for range want {
			select {
			case fn := <-decodedCh:
				fn()
			case <-deadline:
				t.Fatalf("timed out waiting for async card image decodes (active=%d)", activeImageDecodes.Load())
			}
		}
	}

	sp := a.state.ActiveSpace()
	coverDir := filepath.Join(sp.Root, cards.DirName, "assets")
	if err := os.MkdirAll(coverDir, 0o755); err != nil {
		t.Fatal(err)
	}

	colors := []color.RGBA{
		{30, 100, 210, 255},
		{40, 170, 90, 255},
		{200, 130, 40, 255},
	}
	var savedCards []cards.Card
	var paths []string
	for i, col := range colors {
		name := filepath.Join(coverDir, "card"+string(rune('1'+i))+".png")
		if err := os.WriteFile(name, encodeSolidPNG(t, 120, 80, col), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, name)
		saved, _, err := cards.Save(sp.Root, cards.Card{
			ID:      "card-blackout-" + string(rune('1'+i)),
			SpaceID: sp.ID,
			Title:   "卡片 " + string(rune('1'+i)),
			Kind:    cards.KindImage,
			Cover:   "assets/card" + string(rune('1'+i)) + ".png",
			Body:    "![c](assets/card" + string(rune('1'+i)) + ".png)",
		})
		if err != nil {
			t.Fatal(err)
		}
		saved.SpaceID = sp.ID
		saved.SpaceName = sp.Name
		savedCards = append(savedCards, saved)
	}
	a.cardIndex = nil
	a.ensureCardIndex()
	// Index publication shares the UI queue with image completion.
	drainAsync(1)
	if a.cardIdx.busy {
		t.Fatal("index scan did not publish")
	}

	// Warm all 3 card covers into the real async cardImgDocs cache.
	for _, c := range savedCards {
		_ = a.cardCoverImage(c)
	}
	drainAsync(len(savedCards))
	for _, c := range savedCards {
		res := a.cardCoverImage(c)
		if res.Bitmap == nil || res.Loading {
			t.Fatalf("expected warm bitmap for %s: bmp=%v loading=%v", c.ID, res.Bitmap != nil, res.Loading)
		}
	}
	holderBefore := a.cardImgDocs[sp.ID]
	if holderBefore == nil {
		t.Fatal("missing cardImgDocs holder")
	}

	// Open card 1 in the card lightbox.
	a.openCardCoverLightbox(savedCards[0], savedCards[0].CoverImage, ui.Rect{X: 80, Y: 80, W: 160, H: 100})
	tt.Frame()
	if !a.cardLightbox.IsOpen() {
		t.Fatal("card lightbox did not open")
	}

	// 1. Save an annotated copy beside card1.png AND deliver the OS file-watch event
	// while the lightbox is still open. Unaffected cards MUST stay cached and crisp.
	annotated := makeSolidRGBA(120, 80, color.RGBA{230, 40, 40, 255})
	if err := a.saveAnnotatedCardImage(savedCards[0], savedCards[0].CoverImage, annotated, false); err != nil {
		t.Fatalf("save copy failed: %v", err)
	}
	a.filesChanged(sp.ID, []mygo.FileEvent{
		{Op: mygo.FileCreate, Path: cards.DirName + "/assets/card1-批注.png"},
	})
	tt.Frame()
	if a.cardImgDocs[sp.ID] != holderBefore {
		t.Fatal("saving a card copy must not destroy cardImgDocs holder")
	}
	for i, p := range paths {
		if !holderBefore.hasCachedImage(p) {
			t.Fatalf("card %d bitmap was unexpectedly evicted on save copy", i+1)
		}
	}

	// 2. Overwrite card1.png in place AND deliver the OS watch event while lightbox
	// is still open. Card 2 & 3 stay untouched; Card 1 stays pre-seeded (no blank frame)
	// and cardImgDirty flushes cleanly on lightbox close.
	if err := a.saveAnnotatedCardImage(savedCards[0], savedCards[0].CoverImage, annotated, true); err != nil {
		t.Fatalf("overwrite original failed: %v", err)
	}
	a.filesChanged(sp.ID, []mygo.FileEvent{
		{Op: mygo.FileWrite, Path: cards.DirName + "/assets/card1.png"},
	})
	tt.Frame()
	if a.cardImgDocs[sp.ID] != holderBefore {
		t.Fatal("overwriting one card image must not destroy cardImgDocs holder")
	}
	if !a.cardImgDirty {
		t.Fatal("expected deferred cardImgDirty while lightbox is open")
	}
	genBeforeClose := a.cardGen
	a.cardLightbox.Close()
	tt.Frame()
	if a.cardImgDirty || a.cardGen <= genBeforeClose {
		t.Fatalf("closing lightbox must flush pending card image refresh: dirty=%v gen=%d/%d", a.cardImgDirty, a.cardGen, genBeforeClose)
	}
	for i, c := range savedCards {
		res := a.cardCoverImage(c)
		if res.Bitmap == nil || res.Loading {
			t.Fatalf("card %d cover blank/stuck after lightbox close: bmp=%v loading=%v", i+1, res.Bitmap != nil, res.Loading)
		}
	}
}

func TestMultiRefOverwriteCurrentVsAllAndSeparateCardDocScopes(t *testing.T) {
	a, _ := newTestApp(t)
	a.trashFile = func(p string) error { return os.Remove(p) }
	sp := a.state.ActiveSpace()
	docAssets := filepath.Join(sp.Root, "assets")
	cardAssets := filepath.Join(sp.Root, cards.DirName, "assets")
	if err := os.MkdirAll(docAssets, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cardAssets, 0o755); err != nil {
		t.Fatal(err)
	}

	bluePNG := encodeSolidPNG(t, 40, 30, color.RGBA{20, 80, 220, 255})
	redImg := makeSolidRGBA(40, 30, color.RGBA{220, 30, 30, 255})

	// Same filename "same.png" in doc assets/ and card assets/ must count independently (RefCount == 1 each).
	_ = os.WriteFile(filepath.Join(docAssets, "same.png"), bluePNG, 0o644)
	_ = os.WriteFile(filepath.Join(cardAssets, "same.png"), bluePNG, 0o644)
	_ = os.WriteFile(filepath.Join(docAssets, "shared.png"), bluePNG, 0o644)
	_ = os.WriteFile(filepath.Join(cardAssets, "cardshared.png"), bluePNG, 0o644)

	_ = vault.Write(sp.Root, "DocA.md", "![same](assets/same.png)\n\n![shared](assets/shared.png)\n")
	_ = vault.Write(sp.Root, "DocB.md", "![shared](assets/shared.png)\n")

	card1, _, err := cards.Save(sp.Root, cards.Card{
		ID:      "card-scope-1",
		SpaceID: sp.ID,
		Title:   "独立同名卡",
		Kind:    cards.KindImage,
		Cover:   "assets/same.png",
		Body:    "![same](assets/same.png)",
	})
	if err != nil {
		t.Fatal(err)
	}
	card1.SpaceID = sp.ID
	cardS1, _, err := cards.Save(sp.Root, cards.Card{
		ID:      "card-shared-1",
		SpaceID: sp.ID,
		Title:   "共享图卡1",
		Kind:    cards.KindImage,
		Cover:   "assets/cardshared.png",
		Body:    "![s](assets/cardshared.png)",
	})
	if err != nil {
		t.Fatal(err)
	}
	cardS1.SpaceID = sp.ID
	cardS2, _, err := cards.Save(sp.Root, cards.Card{
		ID:      "card-shared-2",
		SpaceID: sp.ID,
		Title:   "共享图卡2",
		Kind:    cards.KindImage,
		Cover:   "assets/cardshared.png",
		Body:    "![s](assets/cardshared.png)",
	})
	if err != nil {
		t.Fatal(err)
	}
	cardS2.SpaceID = sp.ID
	a.cardIndex = nil
	a.ensureCardIndex()
	a.refreshTree()
	a.open("DocA.md")

	// 1. Same filename in separate folders counts independently as RefCount=1.
	if info := a.docImageRefInfo(a.doc, "assets/same.png"); info.RefCount != 1 || !info.CanOverwriteAll {
		t.Fatalf("doc same.png should be RefCount=1, got %+v", info)
	}
	if info := a.cardImageRefInfo(card1, card1.CoverImage); info.RefCount != 1 || !info.CanOverwriteAll {
		t.Fatalf("card same.png should be RefCount=1, got %+v", info)
	}

	// 2. Shared doc image reports RefCount=2 with DocA marked Current and DocB listed;
	// ImageOverwriteCurrent branches for DocA only.
	sharedInfo := a.docImageRefInfoAt(a.doc, a.doc.ed.Doc.Blocks[1].ID, -1, false, "assets/shared.png")
	if sharedInfo.RefCount != 2 || !sharedInfo.CanOverwriteAll || !sharedInfo.CanOverwriteCurrent || len(sharedInfo.Refs) != 2 {
		t.Fatalf("doc shared.png should be RefCount=2 with 2 source docs, got %+v", sharedInfo)
	}
	if sharedInfo.Refs[0].Title != "DocA" || !sharedInfo.Refs[0].IsCurrent || sharedInfo.Refs[1].Title != "DocB" || sharedInfo.Refs[1].IsCurrent {
		t.Fatalf("unexpected doc ref list order/current flags: %+v", sharedInfo.Refs)
	}

	// 2b. Same document with side-by-side images on the same line + another line:
	// reports line numbers, Left/Right hints, and marks the exact active occurrence Current.
	_ = vault.Write(sp.Root, "SameDoc.md", "# 标题\n\n![left](assets/same.png) ![right](assets/same.png)\n\n![below](assets/same.png)\n")
	a.invalidateResolvedImages()
	a.open("SameDoc.md")
	// Find inline offsets on line 2 (paragraph with 2 inline images) and block ID on line 3.
	var inlineOffsets []int
	leaves := a.doc.ed.Doc.Leaves()
	for _, leaf := range leaves {
		if leaf.Block == nil {
			continue
		}
		off := leaf.Start
		for _, r := range leaf.Block.Runs {
			if r.Image.URL == "assets/same.png" {
				inlineOffsets = append(inlineOffsets, off)
			}
			off += len([]rune(r.Text))
		}
	}
	if len(inlineOffsets) != 2 {
		t.Fatalf("expected 2 inline occurrences in SameDoc.md, got %v", inlineOffsets)
	}
	// Querying the right inline image marks only the "右" occurrence as Current.
	sameInfo := a.docImageRefInfoAt(a.doc, "", inlineOffsets[1], false, "assets/same.png")
	if sameInfo.RefCount < 3 || len(sameInfo.Refs) < 3 {
		t.Fatalf("expected >= 3 occurrences for same.png across SameDoc + DocA, got %+v", sameInfo)
	}
	if !strings.Contains(sameInfo.Refs[0].Subtext, "第 2 行 · 左") || sameInfo.Refs[0].IsCurrent {
		t.Fatalf("expected first SameDoc ref to be line 2 Left (not current), got %+v", sameInfo.Refs[0])
	}
	if !strings.Contains(sameInfo.Refs[1].Subtext, "第 2 行 · 右") || !sameInfo.Refs[1].IsCurrent {
		t.Fatalf("expected second SameDoc ref to be line 2 Right (current), got %+v", sameInfo.Refs[1])
	}
	if !strings.Contains(sameInfo.Refs[2].Subtext, "第 3 行") || sameInfo.Refs[2].IsCurrent {
		t.Fatalf("expected third SameDoc ref to be line 3 (not current), got %+v", sameInfo.Refs[2])
	}
	// Restore DocA as active doc for the remaining assertions.
	a.open("DocA.md")
	sharedBlk := a.doc.ed.Doc.Blocks[1]
	nextURL, err := a.saveAnnotatedImageMode(a.doc, sharedBlk.ID, -1, false, "assets/shared.png", redImg, editor.ImageOverwriteCurrent)
	if err != nil {
		t.Fatalf("ImageOverwriteCurrent failed: %v", err)
	}
	if nextURL != "assets/shared-批注.png" || a.doc.ed.Doc.Blocks[1].URL != "assets/shared-批注.png" {
		t.Fatalf("DocA block URL not updated: next=%q blk=%q", nextURL, a.doc.ed.Doc.Blocks[1].URL)
	}
	// Original shared.png stays untouched (still blue) for DocB.
	origBytes, _ := os.ReadFile(filepath.Join(docAssets, "shared.png"))
	if !bytes.Equal(origBytes, bluePNG) {
		t.Fatal("ImageOverwriteCurrent unexpectedly modified shared original")
	}
	// Undo restores DocA's reference cleanly.
	a.doc.ed.Undo()
	if a.doc.ed.Doc.Blocks[1].URL != "assets/shared.png" {
		t.Fatalf("Undo did not restore original URL: %q", a.doc.ed.Doc.Blocks[1].URL)
	}

	// 3. ImageOverwriteAll overwrites shared.png in place for all docs.
	if _, err := a.saveAnnotatedImageMode(a.doc, sharedBlk.ID, -1, false, "assets/shared.png", redImg, editor.ImageOverwriteAll); err != nil {
		t.Fatalf("ImageOverwriteAll failed: %v", err)
	}
	overBytes, _ := os.ReadFile(filepath.Join(docAssets, "shared.png"))
	if bytes.Equal(overBytes, bluePNG) {
		t.Fatal("ImageOverwriteAll did not overwrite physical file")
	}

	// 4. Shared card image reports RefCount=2; ImageOverwriteCurrent updates ONLY cardS1.
	if info := a.cardImageRefInfo(cardS1, cardS1.CoverImage); info.RefCount != 2 || !info.CanOverwriteAll || !info.CanOverwriteCurrent {
		t.Fatalf("cardS1 cardshared.png should be RefCount=2, got %+v", info)
	}
	nextCardURL, err := a.saveAnnotatedCardImageMode(cardS1, 0, cardS1.CoverImage, redImg, editor.ImageOverwriteCurrent)
	if err != nil {
		t.Fatalf("card ImageOverwriteCurrent failed: %v", err)
	}
	if nextCardURL != "assets/cardshared-批注.png" {
		t.Fatalf("card nextURL = %q, want assets/cardshared-批注.png", nextCardURL)
	}
	// cardshared.png stays untouched for cardS2; cardS1 on disk points to cardshared-批注.png.
	cardOrigBytes, _ := os.ReadFile(filepath.Join(cardAssets, "cardshared.png"))
	if !bytes.Equal(cardOrigBytes, bluePNG) {
		t.Fatal("card ImageOverwriteCurrent unexpectedly modified shared card asset")
	}
	savedS1, ok := a.cardIndex.FindByRel(sp.ID, cardS1.RelPath)
	if !ok || savedS1.Cover != "assets/cardshared-批注.png" {
		t.Fatalf("cardS1 cover not updated in index: ok=%v cover=%q", ok, savedS1.Cover)
	}
	savedS2, ok := a.cardIndex.FindByRel(sp.ID, cardS2.RelPath)
	if !ok || savedS2.Cover != "assets/cardshared.png" {
		t.Fatalf("cardS2 cover should remain untouched: ok=%v cover=%q", ok, savedS2.Cover)
	}
}

func TestInsertSameImageDeduplicatesInTargetAssetsFolder(t *testing.T) {
	a, tt := dropApp(t)
	extDir := t.TempDir()
	imgA := filepath.Join(extDir, "dup.png")
	imgB := filepath.Join(extDir, "other", "dup.png")
	_ = os.MkdirAll(filepath.Dir(imgB), 0o755)
	pngA := encodeSolidPNG(t, 32, 24, color.RGBA{10, 120, 200, 255})
	pngB := encodeSolidPNG(t, 32, 24, color.RGBA{200, 50, 30, 255})
	_ = os.WriteFile(imgA, pngA, 0o644)
	_ = os.WriteFile(imgB, pngB, 0o644)

	// Insert imgA twice + the file already inside assets/:
	// all must reuse assets/dup.png without creating dup-2.png.
	a.insertImages([]string{imgA}, -1)
	a.insertImages([]string{imgA}, -1)
	a.insertImages([]string{filepath.Join(root(a), "assets", "dup.png")}, -1)
	tt.Frame()

	entries, err := os.ReadDir(filepath.Join(root(a), "assets"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "dup.png" {
		t.Fatalf("expected single deduplicated dup.png, got %v", entries)
	}

	// Different bytes with the same filename must NOT overwrite; it gets dup-2.png.
	// Inserting that same second file again reuses dup-2.png without creating dup-3.png.
	a.insertImages([]string{imgB}, -1)
	a.insertImages([]string{imgB}, -1)
	tt.Frame()
	entries, err = os.ReadDir(filepath.Join(root(a), "assets"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected exactly dup.png and dup-2.png, got %v", entries)
	}
	if _, err := os.Stat(filepath.Join(root(a), "assets", "dup-2.png")); err != nil {
		t.Fatalf("expected dup-2.png for different image bytes: %v", err)
	}
}

func TestCardModalCancelClosesDirectlyWhenHeadingPickerOpen(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	_ = vault.Write(sp.Root, "Guide.md", "# 概览\n\n## 细节\n\n正文\n")
	a.refreshTree()

	a.openNewCardModal()
	a.cardModal.sourcePath = "Guide.md"
	a.cardModal.sourceLabel = "Guide"
	a.cardModal.sourceLoc = "#"
	a.cardModal.headingOpen = true
	a.cardModal.headingMode = locModeHeading
	a.modelChanged()
	tt.Frame()
	tt.Frame()

	if !a.cardModal.open || !a.cardModal.headingOpen {
		t.Fatalf("expected card modal + heading picker open: open=%v heading=%v", a.cardModal.open, a.cardModal.headingOpen)
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("click 取消: %v", err)
	}
	tt.Frame()
	if a.cardModal.open {
		t.Fatal("clicking 取消 in card edit modal should close the modal immediately even when locator picker is open")
	}
}

func TestImageDecodeCompletionCannotReplaceNewerPixels(t *testing.T) {
	full := filepath.Join(t.TempDir(), "x.png")
	if err := os.WriteFile(full, encodeSolidPNG(t, 3, 2, color.RGBA{A: 255}), 0644); err != nil {
		t.Fatal(err)
	}
	d := &document{}
	done := make(chan func(), 1)
	if !d.imageResourceFrom(full, "x", func(f func()) { done <- f }).Loading {
		t.Fatal("expected async decode")
	}
	finish := <-done
	d.seedImageCache("x", full, makeSolidRGBA(3, 2, color.RGBA{R: 255, A: 255}))
	want := d.imgCache["x"].resource.Bitmap
	finish()
	if d.imgCache["x"].resource.Bitmap != want {
		t.Fatal("obsolete decode replaced a newer cache entry")
	}
}

func TestRotateSecondInlineImageAndUndo(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	if err := os.WriteFile(filepath.Join(root(a), "pic.png"), encodeSolidPNG(t, 6, 4, color.RGBA{A: 255}), 0644); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(root(a), "Inline.md", "x ![one](pic.png) 😀 ![two](pic.png) end\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Inline.md")
	tt.Frame()
	ed := a.doc.ed
	first, second := 2, 7
	if !ed.Engine.SetInlineImageSize(first, 21, 22) || !ed.Engine.SetInlineImageSize(second, 31, 32) {
		t.Fatal("fixture offsets")
	}
	a.transformImage(a.doc, "", second, "pic.png", editor.ImageRotateCW)
	check := func(w, h float32, original bool) {
		t.Helper()
		r := ed.Doc.Blocks[0].Runs[3].Image
		if r.Width != w || r.Height != h || (r.URL == "pic.png") != original {
			t.Fatalf("unexpected second image %+v", r)
		}
	}
	check(32, 31, false)
	ed.Undo()
	check(31, 32, true)
}

func TestInvalidateImageUsesResolvedFile(t *testing.T) {
	a, _ := newTestApp(t)
	const src = "pic.png"
	for _, dir := range []string{"A", "B"} {
		if err := os.MkdirAll(filepath.Join(root(a), dir), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root(a), dir, src), encodeSolidPNG(t, 3, 2, color.RGBA{A: 255}), 0644); err != nil {
			t.Fatal(err)
		}
	}
	d := &document{space: a.state.ActiveSpace(), rel: "A/doc.md"}
	other := &document{space: d.space, rel: "B/doc.md"}
	full := filepath.Join(root(a), "A", src)
	other.seedImageCache(src, filepath.Join(root(a), "B", src), makeSolidRGBA(3, 2, color.RGBA{A: 255}))
	want := other.imgCache[src].resource.Bitmap
	a.doc = other
	a.invalidateReplacedImageCaches(d, full, src, makeSolidRGBA(5, 4, color.RGBA{A: 255}))
	if other.imgCache[src].resource.Bitmap != want {
		t.Fatal("same URL in another folder was replaced")
	}
}

func TestCardImageCurrentPreservesOtherOccurrences(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	const src = "assets/repeated.png"
	full := filepath.Join(sp.Root, cards.DirName, src)
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, encodeSolidPNG(t, 8, 6, color.RGBA{A: 255}), 0644); err != nil {
		t.Fatal(err)
	}
	c, _, err := cards.Save(sp.Root, cards.Card{SpaceID: sp.ID, Title: "Repeated", Kind: cards.KindImage, Cover: src, Body: "![first](assets/repeated.png)\n\n![second](assets/repeated.png)"})
	if err != nil {
		t.Fatal(err)
	}
	c.SpaceID = sp.ID
	ed := editor.New(c.Body)
	opts := a.cardImageOptions(c, ed)
	result, err := opts.EditImage(editor.ImageEdit{ImageTarget: editor.ImageTarget{BlockID: ed.Doc.Blocks[1].ID, InlineAt: -1, Src: src}, Annotated: makeSolidRGBA(8, 6, color.RGBA{R: 255, A: 255}), Mode: editor.ImageOverwriteCurrent})
	next := result.Src
	if err != nil {
		t.Fatal(err)
	}
	text, err := vault.Read(sp.Root, c.RelPath)
	if err != nil {
		t.Fatal(err)
	}
	saved := cards.Parse(c.RelPath, text, time.Time{})
	doc := editor.ImportMarkdown(saved.Body)
	if next == src || saved.Cover != src || doc.Blocks[0].URL != src || doc.Blocks[1].URL != next {
		t.Fatalf("incorrect occurrence: %q %+v", next, saved)
	}
}

// Drive the same host contract as the viewer from headless document fixtures.
func (a *App) docImageRefInfoAt(d *document, id string, at int, cover bool, src string) (info editor.ImageRefInfo) {
	a.checkDocImageRefs(d, editor.ImageTarget{BlockID: id, InlineAt: at, IsCover: cover, Src: src}, func(res editor.ImageRefInfo, err error) { info = res })
	return
}
func (a *App) docImageRefInfo(d *document, src string) editor.ImageRefInfo {
	return a.docImageRefInfoAt(d, "", -1, false, src)
}
func (a *App) cardImageRefInfo(c cards.Card, src string) (info editor.ImageRefInfo) {
	a.cardImageOptions(c, nil).CheckImageRefs(editor.ImageTarget{InlineAt: -1, Src: src, IsCover: true}, func(res editor.ImageRefInfo, err error) { info = res })
	return
}
func (a *App) editTestImage(d *document, req editor.ImageEdit, auto bool) {
	if auto {
		a.checkDocImageRefs(d, req.ImageTarget, func(info editor.ImageRefInfo, err error) {
			if err != nil {
				return
			}
			if info.CanOverwriteAll && info.RefCount == 1 {
				req.Mode = editor.ImageOverwriteAll
			}
			a.applyDocImageEdit(d, req)
		})
	} else {
		a.applyDocImageEdit(d, req)
	}
}
func (a *App) cropImage(d *document, id, src string, r image.Rectangle, auto bool) {
	a.editTestImage(d, editor.ImageEdit{ImageTarget: editor.ImageTarget{BlockID: id, InlineAt: -1, Src: src}, Crop: r, Mode: editor.ImageOverwriteCurrent}, auto)
}
func (a *App) transformImage(d *document, id string, at int, src string, op editor.ImageTransform) {
	a.editTestImage(d, editor.ImageEdit{ImageTarget: editor.ImageTarget{BlockID: id, InlineAt: at, Src: src}, Transform: op, Mode: editor.ImageOverwriteCurrent}, true)
}
func (a *App) saveAnnotatedImageMode(d *document, id string, at int, cover bool, src string, img image.Image, mode editor.ImageOverwriteMode) (string, error) {
	res, err := a.applyDocImageEdit(d, editor.ImageEdit{ImageTarget: editor.ImageTarget{BlockID: id, InlineAt: at, IsCover: cover, Src: src}, Mode: mode, Annotated: img})
	return res.Src, err
}
func (a *App) saveAnnotatedImage(d *document, src string, img image.Image, replace bool) error {
	mode := editor.ImageOverwriteCopy
	id := ""
	if replace {
		mode = editor.ImageOverwriteAll
		for _, b := range d.ed.Doc.Blocks {
			if b.URL == src {
				id = b.ID
				break
			}
		}
	}
	_, err := a.saveAnnotatedImageMode(d, id, -1, false, src, img, mode)
	return err
}
func (a *App) saveAnnotatedCardImageMode(c cards.Card, ord int, src string, img image.Image, mode editor.ImageOverwriteMode) (string, error) {
	return a.saveCardImageEdit(&c, cardImageOccurrence{ordinal: ord}, src, img, mode, annotationEdit)
}
func (a *App) saveAnnotatedCardImage(c cards.Card, src string, img image.Image, replace bool) error {
	mode := editor.ImageOverwriteCopy
	if replace {
		mode = editor.ImageOverwriteAll
	}
	_, err := a.saveAnnotatedCardImageMode(c, 0, src, img, mode)
	return err
}

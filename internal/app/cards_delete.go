package app

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/cards"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/trashbin"
	"github.com/Ciao1019/ArcMD/internal/uistate"
	"github.com/Ciao1019/ArcMD/internal/vault"
)

// cardDeleteAsset describes a local attachment referenced by a card being deleted.
type cardDeleteAsset struct {
	rel      string
	info     os.FileInfo
	name     string
	size     int64
	shared   bool
	selected bool
}

// cardDeleteModalState holds the confirmation dialog shown when deleting a
// knowledge card that references local assets files.
type cardDeleteModalState struct {
	open   bool
	card   cards.Card
	assets []cardDeleteAsset

	scroll uistate.ScrollPosition
}

func (a *App) deleteCard(c cards.Card) {
	a.deleteCardWithAssets(c, nil)
}

// cardLocalAssets collects existing local asset files referenced by a card
// (typically under 卡片/assets/ or a card-local assets folder) and flags any
// file still referenced by another document or card in the same space.
func (a *App) cardLocalAssets(c cards.Card) []cardDeleteAsset {
	sp := a.state.Get(c.SpaceID)
	if sp == nil || sp.IsExternal() || sp.Root == "" || c.RelPath == "" {
		return nil
	}
	rawRefs := cards.AllImages(c.Body)
	if c.Cover != "" && !slices.Contains(rawRefs, c.Cover) {
		rawRefs = append(rawRefs, c.Cover)
	}
	// Also inspect parsed blocks to catch inline HTML or resized images.
	doc := editor.ImportMarkdown(c.Body)
	doc.MapImages(func(raw string) string {
		if raw != "" && !slices.Contains(rawRefs, raw) {
			rawRefs = append(rawRefs, raw)
		}
		return raw
	})
	if len(rawRefs) == 0 {
		return nil
	}

	otherRefs := a.collectSpaceAttachmentRefsExcept(sp, true, c.RelPath)
	seen := map[string]bool{}
	var out []cardDeleteAsset
	for _, raw := range rawRefs {
		base, _, _ := strings.Cut(strings.TrimSpace(raw), "#")
		if base == "" || isRemoteImageURL(base) || strings.HasPrefix(strings.ToLower(base), "data:") {
			continue
		}
		asset, err := locateCardAsset(sp, c.RelPath, base)
		if err != nil {
			continue
		}
		rel := filepath.ToSlash(asset.name)
		if vault.IsDocument(rel) || !isDisplayImageExt(rel) {
			continue
		}
		full := filepath.Join(asset.root, asset.name)
		canon := canonicalPath(full)
		if seen[canon] {
			continue
		}
		info, err := os.Stat(full)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		// Only offer deletion for assets living inside an assets directory
		// (e.g. 卡片/assets/..., 卡片/<stem>.assets/..., or space assets/).
		lowerRel := strings.ToLower(rel)
		inAssets := strings.Contains(lowerRel, "/assets/") ||
			strings.HasPrefix(lowerRel, "assets/") ||
			strings.Contains(lowerRel, ".assets/") ||
			strings.HasPrefix(lowerRel, strings.ToLower(attachmentAssetsName(sp))+"/")
		if !inAssets {
			continue
		}
		seen[canon] = true
		shared := otherRefs[canon] > 0
		out = append(out, cardDeleteAsset{
			rel:      rel,
			info:     info,
			name:     path.Base(rel),
			size:     info.Size(),
			shared:   shared,
			selected: false,
		})
	}
	return out
}

// requestDeleteCard deletes a card directly when it has no local assets, or
// opens a confirmation modal letting the user opt into deleting its associated
// assets files as well.
func (a *App) requestDeleteCard(c cards.Card) {
	if !a.canLeaveCardEdit() {
		return
	}
	sp := a.state.Get(c.SpaceID)
	if sp == nil || sp.IsExternal() {
		return
	}
	if err := a.checkCardFile(sp, c); err != nil {
		a.notify("删除卡片失败：%v", err)
		return
	}
	assets := a.cardLocalAssets(c)
	if len(assets) == 0 {
		a.deleteCard(c)
		return
	}
	a.cardDeleteModal = cardDeleteModalState{
		open:   true,
		card:   c,
		assets: assets,
	}
	a.modelChanged()
}

func (a *App) confirmDeleteCardModal() {
	if !a.cardDeleteModal.open {
		return
	}
	c := a.cardDeleteModal.card
	var chosen []cardDeleteAsset
	for _, it := range a.cardDeleteModal.assets {
		if it.selected && !it.shared {
			chosen = append(chosen, it)
		}
	}
	a.cardDeleteModal = cardDeleteModalState{}
	a.deleteCardWithAssets(c, chosen)
}

func (a *App) deleteCardWithAssets(c cards.Card, deleteAssets []cardDeleteAsset) {
	item, ok := a.trashCard(c)
	if !ok {
		return
	}
	sp := a.state.Get(c.SpaceID)
	var trashedAssets []trashbin.Item
	if sp != nil && !sp.IsExternal() && len(deleteAssets) > 0 {
		// References and files may have changed while the dialog was open.
		refs := a.collectSpaceAttachmentRefsExcept(sp, true, c.RelPath)
		for _, asset := range deleteAssets {
			full, err := vault.Resolve(sp.Root, asset.rel)
			if err != nil || asset.shared || refs[canonicalPath(full)] > 0 {
				continue
			}
			info, err := os.Lstat(full)
			if err != nil || asset.info == nil || !info.Mode().IsRegular() || !os.SameFile(asset.info, info) || info.Size() != asset.size || !info.ModTime().Equal(asset.info.ModTime()) {
				continue
			}
			if kept, err := a.trashCardFile(sp, asset.rel); err == nil {
				trashedAssets = append(trashedAssets, kept)
			}
		}
		if len(trashedAssets) > 0 {
			a.invalidateResolvedImages()
		}
	}
	label := i18n.T("已移到最近删除")
	if len(trashedAssets) > 0 {
		label = fmt.Sprintf(i18n.T("已删除卡片及 %d 个关联附件"), len(trashedAssets))
	}
	if retained := len(deleteAssets) - len(trashedAssets); retained > 0 {
		label += fmt.Sprintf(i18n.T("，保留了 %d 个附件"), retained)
	}
	a.offerUndo(label, c.Title, func() {
		sp := a.state.Get(item.Space)
		if sp == nil {
			a.notify("空间已不存在")
			return
		}
		if _, err := a.restoreTrashItem(sp, item); err != nil {
			a.notify("恢复「%s」失败。%v", item.Name(), err)
			return
		}
		for _, aItem := range trashedAssets {
			if _, err := a.restoreTrashItem(sp, aItem); err != nil {
				a.notify("恢复「%s」失败。%v", aItem.Name(), err)
			}
		}
		if len(trashedAssets) > 0 {
			a.invalidateResolvedImages()
		}
		a.cardIdx.invalidateAll()
		a.refreshCards()
	})
}

func (a *App) trashCard(c cards.Card) (trashbin.Item, bool) {
	sp := a.state.Get(c.SpaceID)
	if sp == nil || sp.IsExternal() {
		return trashbin.Item{}, false
	}
	if err := a.checkCardFile(sp, c); err != nil {
		a.notify("删除卡片失败：%v", err)
		return trashbin.Item{}, false
	}
	item, err := a.trashCardFile(sp, c.RelPath)
	if err != nil {
		a.notify("删除卡片失败：%v", err)
		return trashbin.Item{}, false
	}
	a.forgetRemovedFile(sp, c.RelPath)
	a.saveState()
	if a.cardUI.selectedID == c.ID && a.cardUI.selectedSp == c.SpaceID {
		a.cardUI.selectedID, a.cardUI.selectedSp = "", ""
		a.cardUI.detailOpen = false
	}
	a.cardIdx.revision++
	if a.cardIndex != nil {
		a.cardIndex = a.cardIndex.WithoutRel(sp.ID, c.RelPath)
		a.cardsChanged()
	}
	a.refreshCards()
	return item, true
}

// Back up exactly one file. The general document trash path can move
// whole attachment folders, including images the user opted to keep.
func (a *App) trashCardFile(sp *space.Space, rel string) (trashbin.Item, error) {
	full, err := vault.Resolve(sp.Root, rel)
	if err != nil {
		return trashbin.Item{}, err
	}
	item, err := a.bin.AddFile(sp.ID, sp.Name, sp.Root, rel, time.Now())
	if err != nil {
		return trashbin.Item{}, err
	}
	// item is the copy in Recently Deleted, so it can be the trash too.
	dest, err := a.trashItemWithCopy(full, item)
	if err != nil {
		return trashbin.Item{}, err
	}
	a.recordOSTrashPaths(&item, true, dest, "")
	return item, nil
}

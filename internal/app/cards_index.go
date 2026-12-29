package app

import (
	"maps"
	"path/filepath"
	"slices"

	"github.com/Ciao1019/ArcMD/internal/cards"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
)

type cardIndexState struct {
	busy, again       bool
	revision, indexed uint64
	forceAll          bool
	paths             map[string]bool
}

func (st *cardIndexState) invalidateAll() {
	st.revision++
	st.forceAll = true
}

func (st *cardIndexState) invalidatePath(id, rel string) {
	rel = filepath.ToSlash(rel)
	if !cards.IsCardPath(rel) || !vault.IsMarkdown(rel) {
		return
	}
	st.revision++
	if st.paths == nil {
		st.paths = make(map[string]bool)
	}
	st.paths[id+"\x00"+rel] = true
}

func (a *App) cardIndexCachePath() string {
	if a.cfg.ConfigDir == "" {
		return ""
	}
	return filepath.Join(a.cfg.ConfigDir, "cache", "cards-index.json")
}

func (a *App) recordSavedCard(sp *space.Space, saved cards.Card, oldRel string) {
	a.cardIdx.revision++
	saved.SpaceID, saved.SpaceName = sp.ID, sp.Name
	a.cardIndex = a.cardIndex.WithSaved(saved, oldRel, sp.Root)
	if a.isImageViewerActive() {
		a.noteRevision++
		a.cardImgDirty = true
		return
	}
	a.cardsChanged()
}

func (a *App) cardsChanged() {
	a.cardGen++
	a.noteRevision++
	a.pruneCardNoteCache()
	a.modelChanged()
}

func (a *App) ensureCardIndex() *cards.Index {
	if a.cardIndex == nil {
		a.refreshCards()
	}
	return a.cardIndex
}

// Run at most one scan at a time. Only the UI thread owns the published
// pointer and pending invalidations. A superseded scan cannot clear them.
func (a *App) refreshCards() {
	st := &a.cardIdx
	if st.busy {
		st.again = true
		return
	}
	st.busy = true
	cold := a.cardIndex == nil
	if cold {
		a.cardIndex = cards.NewIndex()
	}
	prev := a.cardIndex
	refs := a.cardSpaceRefs()
	cache := a.cardIndexCachePath()
	rev, persist := st.revision, st.revision != st.indexed
	paths, forceAll := maps.Clone(st.paths), st.forceAll
	scan := func() (*cards.Index, bool) {
		loaded := false
		if cold && cache != "" && !forceAll {
			if ix, err := cards.LoadCache(cache, refs); err == nil {
				prev, loaded = ix, true
			}
		}
		next, changed := cards.RefreshSnapshotForced(prev, refs, paths, forceAll)
		if cache != "" && (persist || changed || cold && !loaded) {
			_ = cards.SaveCache(cache, next)
		}
		return next, changed || loaded
	}
	done := func(next *cards.Index, changed bool) {
		again := st.again
		st.busy, st.again = false, false
		if st.revision != rev || !slices.Equal(refs, a.cardSpaceRefs()) {
			a.refreshCards()
			return
		}
		st.paths, st.forceAll, st.indexed = nil, false, rev
		a.cardIndex = next
		if changed {
			a.cardsChanged()
		}
		if again {
			a.refreshCards()
		}
	}
	if post := a.asyncPost(); post != nil {
		go func() {
			next, changed := scan()
			post(func() { done(next, changed) })
		}()
		return
	}
	done(scan())
}

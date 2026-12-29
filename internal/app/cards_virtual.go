package app

import (
	"fmt"
	"sort"

	"github.com/Ciao1019/ArcMD/internal/cards"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	cardAlbumHeaderHeight float32 = 24
	cardAlbumRowGap       float32 = 10
	cardAlbumGroupGap     float32 = 18

	cardVirtualOverscan float32 = 360
)

// offsets includes the trailing edge so either spacer is a single lookup,
// even when a short column has scrolled completely out of view.
type cardTrack[T any] struct {
	rows    []T
	offsets []float32
}

func (tr *cardTrack[T]) add(row T, height float32) {
	tr.rows = append(tr.rows, row)
	tr.offsets = append(tr.offsets, tr.height()+height)
}

func (tr cardTrack[T]) height() float32 {
	return tr.offsets[len(tr.offsets)-1]
}

type cardIndexSpan struct{ start, end int }

func (tr cardTrack[T]) visibleSpan(top, bottom float32) cardIndexSpan {
	n := len(tr.rows)
	start := sort.Search(n, func(i int) bool { return tr.offsets[i+1] > top })
	end := sort.Search(n, func(i int) bool { return tr.offsets[i] >= bottom })
	return cardIndexSpan{start, max(start, end)}
}

func drawCardTrack[T any](a *App, tr cardTrack[T], key func(T) string, draw func(T)) {
	ctx := ui.Current()
	scroll := a.cardUI.scroll.Track()
	// The window bounds the scroll area even before its first layout.
	// Only update the retained rows when a boundary crosses the buffer.
	span := ui.NewMemo(func() cardIndexSpan {
		y := scroll.Y()
		return tr.visibleSpan(y-cardVirtualOverscan, y+ctx.Size().Get().Height+cardVirtualOverscan)
	})
	ui.Box().Style(style.NoShrink(true), style.Height(func() float32 {
		return tr.offsets[span.Get().start]
	}))
	ui.For(func() []T {
		s := span.Get()
		return tr.rows[s.start:s.end]
	}, key, draw)
	ui.Box().Style(style.NoShrink(true), style.Height(func() float32 {
		return tr.height() - tr.offsets[span.Get().end]
	}))
}

type cardMasonryItem struct {
	card *cards.Card
	gap  float32
}

// Keep references into the filtered slice. Only mounted rows need a copy.
func buildCardMasonryLayout(items []cards.Card, cols int) []cardTrack[cardMasonryItem] {
	cols = max(1, cols)
	columns := make([]cardTrack[cardMasonryItem], cols)
	capacity := (len(items) + cols - 1) / cols
	for i := range columns {
		columns[i].rows = make([]cardMasonryItem, 0, capacity)
		columns[i].offsets = make([]float32, 1, capacity+1)
	}
	for i := range items {
		col := &columns[0]
		for j := 1; j < cols; j++ {
			if columns[j].height() < col.height() {
				col = &columns[j]
			}
		}
		if n := len(col.rows); n > 0 {
			col.rows[n-1].gap = cardGridGap
			col.offsets[n] += cardGridGap
		}
		col.add(cardMasonryItem{card: &items[i]}, cardTileHeight(items[i]))
	}
	return columns
}

type cardAlbumRow struct {
	isHeader  bool
	key       string
	groupName string
	count     int
	cards     []*cards.Card
	gapAfter  float32
}

// buildCardAlbumLayout groups image cards by primary tag and flattens group
// headers and fixed-height tile rows into a single virtualizable vertical track.
func buildCardAlbumLayout(items []cards.Card, cols int, uncategorized string) cardTrack[cardAlbumRow] {
	cols = max(1, cols)
	type albumGroup struct {
		name  string
		cards []*cards.Card
	}
	byName := make(map[string]int)
	var groups []albumGroup
	for index := range items {
		c := &items[index]
		album := uncategorized
		if len(c.Tags) > 0 {
			album = c.Tags[0]
		}
		idx, ok := byName[album]
		if !ok {
			idx = len(groups)
			byName[album] = idx
			groups = append(groups, albumGroup{name: album})
		}
		groups[idx].cards = append(groups[idx].cards, c)
	}

	tr := cardTrack[cardAlbumRow]{offsets: []float32{0}}
	for gi, g := range groups {
		tr.add(cardAlbumRow{isHeader: true, key: "album-head:" + g.name, groupName: g.name,
			count: len(g.cards), gapAfter: cardAlbumRowGap}, cardAlbumHeaderHeight+cardAlbumRowGap)
		for i := 0; i < len(g.cards); i += cols {
			end := min(len(g.cards), i+cols)
			gap := cardAlbumRowGap
			if end == len(g.cards) {
				gap = cardAlbumGroupGap
				if gi == len(groups)-1 {
					gap = 0
				}
			}
			tr.add(cardAlbumRow{key: fmt.Sprintf("album-row:%s:%d", g.name, i/cols),
				cards: g.cards[i:end], gapAfter: gap}, cardTileHeightCompact+gap)
		}
	}
	return tr
}

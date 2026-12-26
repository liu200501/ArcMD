package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Ciao1019/ArcMD/internal/history"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/snapshots"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/spacegit"
	"github.com/Ciao1019/ArcMD/internal/vault"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	snapshotDefaultInterval = 5 * time.Minute
	snapshotDefaultRetain   = 7 * 24 * time.Hour
	snapshotStableWindow    = 2 * time.Second
	snapshotDiffDebounce    = 220 * time.Millisecond
	snapshotBranchName      = "5min"
	snapshotDiffMaxLines    = 20000
	snapshotTimelineHeight  = 42
)

type snapshotState struct {
	mu        sync.Mutex
	interval  time.Duration
	retention time.Duration
	timer     *time.Timer
	stores    map[string]*snapshots.Store
	tickSeq   uint64
	lastTick  time.Time
	lastErr   string
	tl        snapshotTimeline
}

type snapshotTimeline struct {
	key         string
	fileID      string
	metas       []snapshots.Meta
	loadedSeq   uint64
	sel         int // -1 = latest/following, >=0 = pinned snapshot index
	hover       int
	dragging    bool
	previewText string
	previewErr  string
	previewFor  int
	cache       map[int]string
	diff        []history.Line
	diffFor     int
	diffSeq     int
	diffPending bool
	follow      bool
}

func (st *snapshotState) snapshotInterval() time.Duration {
	if st.interval > 0 {
		return st.interval
	}
	return snapshotDefaultInterval
}

func (st *snapshotState) snapshotRetention() time.Duration {
	if st.retention > 0 {
		return st.retention
	}
	return snapshotDefaultRetain
}

// startSnapshots arms the 5-minute snapshot timer. Tests drive scanSnapshots
// directly instead of waiting for the timer.
func (a *App) startSnapshots() {
	st := &a.snapshots
	st.mu.Lock()
	if st.timer != nil {
		st.mu.Unlock()
		return
	}
	if a.prefs != nil {
		if m := a.prefs.SnapshotIntervalMinutes; m > 0 {
			st.interval = time.Duration(m) * time.Minute
		}
		if d := a.prefs.SnapshotRetentionDays; d > 0 {
			st.retention = time.Duration(d) * 24 * time.Hour
		}
	}
	interval := st.snapshotInterval()
	st.timer = time.AfterFunc(interval, a.snapshotTimerFire)
	st.mu.Unlock()
}

func (a *App) snapshotTimerFire() {
	run := func() {
		next := a.scanSnapshots(time.Now())
		st := &a.snapshots
		st.mu.Lock()
		st.timer = nil
		if next <= 0 {
			next = st.snapshotInterval()
		}
		st.timer = time.AfterFunc(next, a.snapshotTimerFire)
		st.mu.Unlock()
		a.modelChanged()
	}
	if a.win != nil {
		a.win.Update(run)
		return
	}
	// No window (headless tests or early startup): arm the timer again and
	// leave scanning to the live window thread.
	st := &a.snapshots
	st.mu.Lock()
	st.timer = nil
	st.timer = time.AfterFunc(st.snapshotInterval(), a.snapshotTimerFire)
	st.mu.Unlock()
}

// snapshotTickNow runs one snapshot scan synchronously; tests and commands use it.
func (a *App) snapshotTickNow() {
	a.scanSnapshots(time.Now())
	a.modelChanged()
}

func (a *App) snapshotStore(sp *space.Space, create bool) *snapshots.Store {
	if sp == nil || sp.IsExternal() || sp.Root == "" {
		return nil
	}
	st := &a.snapshots
	st.mu.Lock()
	if st.stores == nil {
		st.stores = map[string]*snapshots.Store{}
	}
	store := st.stores[sp.ID]
	st.mu.Unlock()
	if store != nil {
		return store
	}
	dir := filepath.Join(sp.Root, ".arcmd", "snapshots")
	if !create {
		if _, err := os.Stat(dir); err != nil {
			return nil
		}
	}
	opened, err := snapshots.Open(dir)
	if err != nil {
		return nil
	}
	st.mu.Lock()
	if st.stores == nil {
		st.stores = map[string]*snapshots.Store{}
	}
	st.stores[sp.ID] = opened
	st.mu.Unlock()
	return opened
}

// scanSnapshots saves changed documents as snapshots, prunes expired ones and
// records new snapshots on branch 5min. It returns a delay when a file was
// still being written and should be rechecked soon.
func (a *App) scanSnapshots(now time.Time) time.Duration {
	repoRoot := a.gitRepoRoot()
	deferred := false
	st := &a.snapshots
	retention := st.snapshotRetention()
	for _, sp := range a.state.Spaces {
		if sp == nil || sp.IsExternal() || sp.Root == "" {
			continue
		}
		store := a.snapshotStore(sp, true)
		if store == nil {
			continue
		}
		docs, err := vault.ListStat(sp.Root)
		if err != nil {
			continue
		}
		branchFiles := map[string][]byte{}
		for _, doc := range docs {
			rel := doc.Path
			if vault.IsPDF(rel) || vault.IsEPUB(rel) || vault.IsMDZ(rel) || vault.IsHTML(rel) || vault.IsDatabase(rel) || vault.IsWhiteboard(rel) {
				continue
			}
			if now.Sub(doc.Modified) < snapshotStableWindow {
				deferred = true
				continue
			}
			size, modNano, oldHash, _, hasState := store.State(rel)
			if hasState && size == doc.Size && modNano == doc.Modified.UnixNano() {
				continue
			}
			content, err := vault.Read(sp.Root, rel)
			if err != nil {
				continue
			}
			hash := snapshots.Hash(content)
			if hasState && oldHash == hash {
				store.UpdateState(rel, doc.Size, doc.Modified.UnixNano(), hash, time.Time{})
				continue
			}
			id, ok := store.IDForPath(rel)
			if !ok {
				adopted := false
				if adoptedID, ok := store.AdoptByHash(rel, hash, func(oldRel string) bool {
					_, statErr := os.Stat(filepath.Join(sp.Root, filepath.FromSlash(oldRel)))
					return statErr == nil
				}); ok {
					id, adopted = adoptedID, true
				}
				if !adopted {
					id = store.EnsureID(rel)
				}
			}
			meta, err := store.Save(id, rel, content, now)
			if err != nil {
				st.mu.Lock()
				st.lastErr = err.Error()
				st.mu.Unlock()
				continue
			}
			store.UpdateState(rel, doc.Size, doc.Modified.UnixNano(), hash, meta.Time)
			if repoRoot != "" {
				branchPath := filepath.ToSlash(filepath.Join(".arcmd-snapshots", sp.ID, id, fmt.Sprintf("%d.md", meta.Time.UnixNano())))
				branchFiles[branchPath] = []byte(content)
			}
		}
		_, _ = store.Prune(retention, now)
		if len(branchFiles) > 0 && repoRoot != "" && spacegit.IsRepo(repoRoot) {
			msg := fmt.Sprintf("ArcMD snapshot %s", now.Format("2006-01-02 15:04:05"))
			if _, err := spacegit.WriteSnapshotBranch(repoRoot, snapshotBranchName, branchFiles, msg, now); err != nil {
				st.mu.Lock()
				st.lastErr = err.Error()
				st.mu.Unlock()
			}
		}
	}
	st.mu.Lock()
	st.tickSeq++
	st.lastTick = now
	st.mu.Unlock()
	if deferred {
		return snapshotStableWindow + 500*time.Millisecond
	}
	return 0
}

func snapshotDocKey(d *document) string {
	if d == nil || d.space == nil {
		return ""
	}
	return d.space.ID + "\x00" + d.rel
}

func (a *App) snapshotEligible(d *document) bool {
	return d != nil && d.loadErr == nil && d.space != nil && !d.space.IsExternal() &&
		!d.isPDF() && !d.isBook() && !d.isMDZ() && !d.isDatabase() && !d.isWhiteboard()
}

// snapshotEnsure refreshes the active document's snapshot metadata list when
// the document or the last scan changed. Content is never loaded here.
func (a *App) snapshotEnsure(d *document) *snapshotTimeline {
	if !a.snapshotEligible(d) {
		return nil
	}
	key := snapshotDocKey(d)
	st := &a.snapshots
	tl := &st.tl
	needReload := tl.key != key
	if needReload {
		*tl = snapshotTimeline{key: key, sel: -1, hover: -1, previewFor: -1, diffFor: -1, follow: true, cache: map[int]string{}}
	}
	st.mu.Lock()
	seq := st.tickSeq
	st.mu.Unlock()
	if !needReload && tl.loadedSeq == seq {
		return tl
	}
	tl.loadedSeq = seq
	store := a.snapshotStore(d.space, false)
	if store == nil {
		tl.metas, tl.fileID = nil, ""
		return tl
	}
	id, ok := store.IDForPath(d.rel)
	if !ok {
		tl.metas, tl.fileID = nil, ""
		return tl
	}
	metas, err := store.List(id)
	if err != nil {
		tl.metas, tl.fileID = nil, id
		return tl
	}
	tl.fileID, tl.metas = id, metas
	if tl.sel >= len(metas) {
		tl.sel = -1
	}
	if tl.follow {
		tl.sel = -1
	}
	return tl
}

func (tl *snapshotTimeline) currentIndex() int {
	n := len(tl.metas)
	if n == 0 {
		return -1
	}
	if tl.sel < 0 || tl.sel >= n {
		return n - 1
	}
	return tl.sel
}

func (tl *snapshotTimeline) previewing() bool {
	n := len(tl.metas)
	if n < 2 || tl.sel < 0 || tl.sel >= n {
		return false
	}
	return tl.sel < n-1
}

// snapshotLoadPreview reads only the selected snapshot (and keeps just its
// neighbours cached).
func (a *App) snapshotLoadPreview(d *document, idx int, dragging bool) {
	tl := &a.snapshots.tl
	n := len(tl.metas)
	if idx < 0 || idx >= n {
		return
	}
	store := a.snapshotStore(d.space, false)
	if store == nil {
		return
	}
	tl.sel = idx
	tl.follow = idx == n-1
	tl.dragging = dragging
	if tl.follow {
		tl.previewText, tl.previewErr, tl.previewFor = "", "", -1
		tl.diff, tl.diffFor = nil, -1
		return
	}
	if text, ok := tl.cache[idx]; ok {
		tl.previewText, tl.previewErr, tl.previewFor = text, "", idx
	} else {
		text, err := store.Read(tl.fileID, tl.metas[idx])
		if err != nil {
			tl.previewErr = err.Error()
			tl.previewText = ""
		} else {
			tl.previewText = text
			tl.previewErr = ""
		}
		tl.previewFor = idx
		if tl.cache == nil {
			tl.cache = map[int]string{}
		}
		if tl.previewErr == "" {
			tl.cache[idx] = tl.previewText
		}
		for k := range tl.cache {
			if k < idx-1 || k > idx+1 {
				delete(tl.cache, k)
			}
		}
	}
	tl.diffSeq++
	seq := tl.diffSeq
	tl.diffFor = -1
	tl.diffPending = true
	// Dragging only shows the light preview; the diff waits until the slider
	// is released or stops moving for the debounce window.
	ui.Current().After(snapshotDiffDebounce, func() {
		if tl.diffSeq != seq || tl.sel != idx || !tl.previewing() || tl.key != snapshotDocKey(d) {
			return
		}
		a.snapshotComputeDiff(d, idx)
		a.modelChanged()
	})
}

func (a *App) snapshotComputeDiff(d *document, idx int) {
	tl := &a.snapshots.tl
	tl.diffPending = false
	if idx <= 0 || idx >= len(tl.metas) {
		tl.diff, tl.diffFor = nil, idx
		return
	}
	cur, ok := tl.cache[idx]
	if !ok {
		store := a.snapshotStore(d.space, false)
		if store == nil {
			return
		}
		var err error
		cur, err = store.Read(tl.fileID, tl.metas[idx])
		if err != nil {
			return
		}
	}
	prev, ok := tl.cache[idx-1]
	if !ok {
		store := a.snapshotStore(d.space, false)
		if store == nil {
			return
		}
		var err error
		prev, err = store.Read(tl.fileID, tl.metas[idx-1])
		if err != nil {
			return
		}
	}
	curLines := strings.Split(cur, "\n")
	prevLines := strings.Split(prev, "\n")
	if len(curLines)+len(prevLines) > snapshotDiffMaxLines {
		tl.diff, tl.diffFor = nil, idx
		return
	}
	tl.diff = history.Diff(prevLines, curLines)
	tl.diffFor = idx
}

// snapshotSelect moves the timeline to idx; dragging defers the diff.
func (a *App) snapshotSelect(d *document, idx int, dragging bool) {
	tl := &a.snapshots.tl
	n := len(tl.metas)
	if n == 0 {
		return
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= n {
		idx = n - 1
	}
	a.snapshotLoadPreview(d, idx, dragging)
}

func (a *App) snapshotBackToLatest(d *document) {
	tl := &a.snapshots.tl
	n := len(tl.metas)
	if n == 0 {
		return
	}
	tl.dragging = false
	tl.diffSeq++
	a.snapshotSelect(d, n-1, false)
	a.modelChanged()
}

func snapshotTimeText(t time.Time) string {
	return t.Local().Format("2006-01-02 15:04:05")
}

// snapshotRename follows a rename in the snapshot index so the timeline does
// not break when a file changes its path.
func (a *App) snapshotRename(sp *space.Space, from, to string) {
	if sp == nil {
		return
	}
	if store := a.snapshotStore(sp, false); store != nil {
		store.Rename(from, to)
	}
}

// snapshotTimelineBar is the fixed bottom slider of the editor: ticks for
// snapshots, drag to preview history, release to show the line diff.
func (a *App) snapshotTimelineBar(d *document) {
	tl := a.snapshotEnsure(d)
	if tl == nil {
		return
	}
	bar := ui.Row().Key("snapshot-timeline").Style(s.Height(snapshotTimelineHeight), s.Width(s.Percent(100)), s.NoShrink(true), s.Padding(0, 12), s.Gap(10), s.Align(s.Center),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border.Alpha(0.4)), s.Background(s.Palette.Background))
	bar.Children(func() {
		n := len(tl.metas)
		cur := tl.currentIndex()
		status := i18n.T("暂无历史记录")
		if n > 0 && cur >= 0 {
			status = snapshotTimeText(tl.metas[cur].Time)
			if tl.hover >= 0 && tl.hover < n && tl.hover != cur {
				status += "  ·  " + snapshotTimeText(tl.metas[tl.hover].Time)
			}
		}
		ui.Text(status).Key("snapshot-status").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Font("monospace"), s.NoWrap(true), s.Shrink(0))
		if n == 1 {
			// One snapshot degenerates into a static time label.
			ui.Spacer()
			ui.Text(i18n.T("1 个快照")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted.Alpha(0.8)), s.NoWrap(true))
			return
		}
		track := ui.Box().Key("snapshot-track").Style(s.Grow(1), s.MinHeight(0), s.Height(30), s.Radius(8), s.Background(s.Transparent))
		if n == 0 {
			track.Style(s.Opacity(0.45))
			ui.Spacer()
			return
		}
		track.Focusable().Label(i18n.T("历史快照时间线"))
		track.Tooltip(func() string {
			if tl.hover >= 0 && tl.hover < len(tl.metas) {
				return snapshotTimeText(tl.metas[tl.hover].Time)
			}
			if cur := tl.currentIndex(); cur >= 0 && cur < len(tl.metas) {
				return snapshotTimeText(tl.metas[cur].Time)
			}
			return ""
		})
		track.OnShortcut(0, ui.KeyLeft, func() {
			idx := tl.currentIndex()
			idx--
			a.snapshotSelect(d, idx, false)
			a.modelChanged()
		})
		track.OnShortcut(0, ui.KeyRight, func() {
			idx := tl.currentIndex()
			idx++
			a.snapshotSelect(d, idx, false)
			a.modelChanged()
		})
		track.OnPointer(func(ev ui.PointerEvent) {
			bounds := track.LayoutBounds()
			if bounds.W <= 0 {
				return
			}
			idxAt := func(x float32) int {
				// PointerEvent coordinates are local to the track's box.
				frac := x / bounds.W
				if frac < 0 {
					frac = 0
				}
				if frac > 1 {
					frac = 1
				}
				return int(frac*float32(n-1) + 0.5)
			}
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button != 0 {
					return
				}
				track.Focus()
				tl.dragging = true
				idx := idxAt(ev.X)
				tl.hover = idx
				a.snapshotSelect(d, idx, true)
				a.modelChanged()
			case ui.PointerMove:
				idx := idxAt(ev.X)
				if idx != tl.hover {
					tl.hover = idx
					track.Repaint()
				}
				if tl.dragging && ev.Button == 0 && idx != tl.currentIndex() {
					a.snapshotSelect(d, idx, true)
					a.modelChanged()
				}
			case ui.PointerRelease, ui.PointerCancel:
				if tl.dragging {
					tl.dragging = false
					idx := tl.currentIndex()
					a.snapshotSelect(d, idx, false)
					a.modelChanged()
				}
			}
		})
		track.Draw(func(p *ui.Painter, r ui.Rect) {
			n := len(tl.metas)
			if n == 0 {
				return
			}
			cur := tl.currentIndex()
			cy := r.Y + r.H/2
			p.Fill(ui.Rect{X: r.X, Y: cy - 1, W: r.W, H: 2}, s.Palette.Border.Alpha(0.8), 1)
			pos := func(i int) float32 {
				if n == 1 {
					return r.X + r.W/2
				}
				return r.X + r.W*float32(i)/float32(n-1)
			}
			// Adaptive tick density: keep ticks readable for long timelines.
			maxTicks := max(6, int(r.W/10))
			step := 1
			if n > maxTicks {
				step = (n + maxTicks - 1) / maxTicks
			}
			for i := 0; i < n; i += step {
				x := pos(i)
				col := s.Palette.TextMuted.Alpha(0.45)
				h := float32(8)
				if i == cur {
					col = s.Palette.Accent
					h = 14
				}
				p.Fill(ui.Rect{X: x - 0.75, Y: cy - h/2, W: 1.5, H: h}, col, 1)
			}
			if n > 0 {
				if tl.hover >= 0 && tl.hover < n {
					x := pos(tl.hover)
					p.Fill(ui.Rect{X: x - 1, Y: cy - 6, W: 2, H: 12}, s.Palette.TextMuted.Alpha(0.5), 1)
				}
				x := pos(cur)
				p.Fill(ui.Rect{X: x - 6, Y: cy - 6, W: 12, H: 12}, s.Palette.Accent, 6)
				p.Border(ui.Rect{X: x - 6, Y: cy - 6, W: 12, H: 12}, s.Palette.Background, 1.5, 6)
			}
		})
		if tl.previewing() {
			if tl.diffFor == tl.sel && len(tl.diff) > 0 {
				added, removed := 0, 0
				for _, ln := range tl.diff {
					switch ln.Op {
					case history.Added:
						added++
					case history.Removed:
						removed++
					}
				}
				ui.Text(fmt.Sprintf("+%d -%d", added, removed)).Style(s.FontSize(11), s.Font("monospace"), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
			}
			a.button("snapshot-latest", i18n.T("回到最新"), sbtnSecondary, false).Style(s.Height(26)).OnClick(func() {
				a.snapshotBackToLatest(d)
			})
		}
	})
}

// snapshotPreviewView shows a read-only plain-text preview of the selected
// historical snapshot, with the line diff once the slider settles.
func (a *App) snapshotPreviewView(d *document, cardWidth float32) {
	tl := a.snapshotEnsure(d)
	if tl == nil || !tl.previewing() {
		return
	}
	c := ui.Current()
	col := ui.Column().Key("snapshot-preview").Style(s.Grow(1), s.MinHeight(0))
	col.Children(func() {
		cur := tl.currentIndex()
		title := i18n.T("历史快照 · 只读预览")
		if cur >= 0 && cur < len(tl.metas) {
			title += " · " + snapshotTimeText(tl.metas[cur].Time)
		}
		if tl.diffPending && !tl.dragging {
			title += " · " + i18n.T("计算差异中…")
		}
		ui.Text(title).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Padding(8, 14, 6, 14), s.NoShrink(true))
		if tl.previewErr != "" {
			ui.Text(tl.previewErr).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Padding(8, 14))
			return
		}
		ui.ScrollView().Key("snapshot-preview-scroll").Style(s.Grow(1), s.MinHeight(0), s.Padding(0, 14, 8, 14)).Children(func() {
			ui.Column().Style(s.Gap(0)).Children(func() {
				showDiff := tl.diffFor == tl.sel && len(tl.diff) > 0
				if showDiff {
					for i, ln := range tl.diff {
						if i >= 5000 {
							ui.Text(i18n.T("… 其余内容已省略")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Padding(4, 6))
							break
						}
						prefix := "  "
						var bg s.Color
						hasBg := false
						switch ln.Op {
						case history.Added:
							prefix, bg, hasBg = "+ ", s.RGBA(34, 197, 94, 0.18), true
						case history.Removed:
							prefix, bg, hasBg = "- ", s.RGBA(239, 68, 68, 0.18), true
						}
						txt := ui.Text(prefix+ln.Text).Style(s.Font(a.prefs.CodeFamily()), s.FontSize(12.5), s.TextColor(c.Theme().Text), s.Padding(1, 6), s.NoWrap(true))
						if hasBg {
							txt.Style(s.Background(bg))
						}
					}
					return
				}
				text := tl.previewText
				lines := strings.Split(text, "\n")
				for i, ln := range lines {
					if i >= 5000 {
						ui.Text(i18n.T("… 其余内容已省略")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Padding(4, 6))
						break
					}
					ui.Text(strconv.Itoa(i+1)+"  "+ln).Style(s.Font(a.prefs.CodeFamily()), s.FontSize(12.5), s.TextColor(c.Theme().Text), s.Padding(1, 6), s.NoWrap(true))
				}
			})
		})
		a.snapshotTimelineBar(d)
	})
}

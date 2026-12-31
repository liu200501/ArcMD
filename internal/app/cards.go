package app

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/bookdoc"
	"github.com/Ciao1019/ArcMD/internal/cards"
	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/fuzzy"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/pdfdoc"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/telemetry"
	"github.com/Ciao1019/ArcMD/internal/uistate"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/wiki"
	"github.com/egoist/mygo"
)

// cardLibraryState holds the UI filter and selection state of the Library's
// "卡片" page.
type cardLibraryState struct {
	allSpaces  bool
	query      string
	kind       string // "" for all, or cards.Kind*
	tags       []string
	sourceKey  string
	selectedID string
	selectedSp string
	scroll     uistate.ScrollPosition
	tagScroll  uistate.ScrollPosition
	detailOpen bool
	sourceMenu bool

	// Persistent rich-text editor reused for both read-only viewing and
	// zero-jitter inline quick editing in the card detail preview column.
	detailEd         *editor.Editor
	detailEdKey      string
	detailEdBody     string
	detailEdCover    string
	detailEdBaseVer  uint64
	detailCoverBlock *model.Block
	detailCoverIdx   int
	detailEditing    bool
	detailEditKey    string
	detailEditOrig   cards.Card
	detailEditTitle  string
	detailAssets     cardDraftAssets

	// Lightweight caches so switching between cards stays instant without
	// re-parsing Markdown or re-decoding detail editor state.
	digestCache   map[string]cardDigestCacheEntry
	detailEdCache []cardDetailEdCacheEntry

	// Cover reposition mode inside the card detail preview column.
	detailCoverMoving bool
	detailCoverKey    string
	detailCoverX      float64
	detailCoverY      float64
}

type cardDigestCacheEntry struct {
	body    string
	doc     *model.Document
	isPlain bool
}

type cardDetailEdCacheEntry struct {
	key      string
	body     string
	sepURL   string
	ed       *editor.Editor
	coverBlk *model.Block
	coverIdx int
	baseVer  uint64
}

// cardModalState holds the state of the Create / Edit Knowledge Card dialog.
type cardModalState struct {
	open          bool
	isNew         bool
	spaceID       string
	origRel       string
	origID        string
	original      cards.Card
	assets        *cardDraftAssets
	created       time.Time
	extraYAML     string
	title         string
	kind          string
	kindManual    bool
	tags          []string
	tagInput      string
	body          string
	cover         string  // Explicit cover URL chosen from body images ("" = auto first image).
	coverX        float64 // Horizontal cover focal offset in [-1, 1].
	coverY        float64 // Vertical cover focal offset in [-1, 1].
	coverFull     bool    // When true, preview displays the entire uncropped cover image.
	previewMode   bool    // Left pane toggle: false = card content editor (default), true = card preview.
	sourceSpace   string
	sourceKind    string
	sourcePath    string
	sourceURL     string
	sourceLoc     string
	sourceLabel   string
	editSource    bool
	sourceTab     int    // 0 = browse & search spaces, 1 = URL / manual entry
	sourceScope   string // "" = all spaces, or space ID
	sourceQuery   string
	headingOpen   bool                   // true when #/b/p/c locator picker is active
	headingMode   string                 // active locator mode: heading / block / page / chapter
	headingIdx    int                    // highlighted item index in locator picker
	headingPicked string                 // last picked locator so watch doesn't re-open immediately
	headingScroll uistate.ScrollPosition // scroll state for locator picker list
	locCacheKey   string                 // cache key for extracted source locator items
	locCacheItems []cardLocatorItem      // cached unfiltered locator items for current source+mode
	sourceScroll  uistate.ScrollPosition
	scopeScroll   uistate.ScrollPosition
	bodyScroll    uistate.ScrollPosition
	previewScroll uistate.ScrollPosition
	insertInto    *document
}

// Locator picker modes for quick source anchoring (# heading, b foldable block,
// p PDF page, c EPUB/HTML chapter).
const (
	locModeHeading = "heading"
	locModeBlock   = "block"
	locModePage    = "page"
	locModeChapter = "chapter"
)

// cardLocatorItem is a selectable target inside the Edit Card modal's smart
// locator picker (# headings, b foldable blocks, p PDF pages, c book chapters).
type cardLocatorItem struct {
	Mode   string
	Badge  string // e.g. "H2", "折叠", "列表", "P12", "C4"
	Title  string
	Hint   string
	Value  string // persisted Source.Locator value
	Depth  int
	Accent bool
}

// cardSourceCandidate is a document matched while picking a card's source from
// existing spaces.
type cardSourceCandidate struct {
	SpaceID   string
	SpaceName string
	RelPath   string
	Title     string
	Kind      string
	Hint      string
	Snippet   string
}

// cardPickerState holds the state of the Insert Knowledge Card picker dialog.
type cardPickerState struct {
	open             bool
	target           *document
	query            string
	kind             string
	tags             []string
	sourceKey        string
	allSpaces        bool
	selected         int
	tagScroll        uistate.ScrollPosition
	listScroll       uistate.ScrollPosition
	previewScroll    uistate.ScrollPosition
	detailEd         *editor.Editor
	detailEdKey      string
	detailEdBody     string
	detailEdCover    string
	detailEdBaseVer  uint64
	detailCoverBlock *model.Block
	detailCoverIdx   int
	detailEditing    bool
	detailEditKey    string
	detailEditOrig   cards.Card
	detailEditTitle  string
	detailAssets     cardDraftAssets
	detailEdCache    []cardDetailEdCacheEntry
}

func (a *App) cardSpaceRefs() []cards.SpaceRef {
	if a.state == nil {
		return nil
	}
	refs := make([]cards.SpaceRef, 0, len(a.state.Spaces))
	for _, sp := range a.state.Spaces {
		if sp == nil || sp.IsExternal() || strings.TrimSpace(sp.Root) == "" {
			continue
		}
		refs = append(refs, cards.SpaceRef{ID: sp.ID, Name: sp.Name, Root: sp.Root})
	}
	return refs
}

// A refresh can be the file watcher's echo of our own write. The section
// loader checks revisions, so only retire resources belonging to deleted cards.
func (a *App) pruneCardNoteCache() {
	for key, entry := range a.noteCache {
		if res := entry.resource; res != nil && res.space != nil && cards.IsCardPath(res.rel) {
			if _, ok := a.cardIndex.FindByRel(res.space.ID, res.rel); ok {
				continue
			}
			a.releaseNoteResource(entry.resource)
			delete(a.noteCache, key)
		}
	}
	a.invalidateNoteTargets()
}

func (a *App) openCardsLibrary() {
	a.openLibrary(libCards)
}

func (a *App) openCardInLibrary(cardID, spaceID string) {
	if !a.canLeaveCardEdit() {
		return
	}
	a.cardUI.query, a.cardUI.sourceKey, a.cardUI.kind, a.cardUI.tags = "", "", "", nil
	a.cardUI.selectedID = cardID
	a.cardUI.selectedSp = spaceID
	a.cardUI.detailOpen = cardID != ""
	if sp := a.state.ActiveSpace(); sp != nil && spaceID != "" && spaceID != sp.ID {
		a.cardUI.allSpaces = true
	}
	a.openLibrary(libCards)
}

func (a *App) openCardModal(draft cards.Card, isNew bool) bool {
	if !a.canLeaveCardEdit() {
		return false
	}
	a.ensureCardIndex()
	spID := draft.SpaceID
	if spID == "" {
		if sp := a.state.ActiveSpace(); sp != nil && !sp.IsExternal() {
			spID = sp.ID
		} else {
			for _, s := range a.state.Spaces {
				if s != nil && !s.IsExternal() {
					spID = s.ID
					break
				}
			}
		}
	}
	kind := draft.Kind
	if !cards.ValidKind(kind) {
		kind = cards.InferKind(draft.Body, draft.Source)
	}
	title := strings.TrimSpace(draft.Title)
	if title == "" && isNew {
		title = cards.DefaultTitle(draft.Body, draft.Source)
		if title == "未命名卡片" {
			title = ""
		}
	}
	sourceTab := 0
	if draft.Source.Kind == cards.SourceURL {
		sourceTab = 1
	}
	sourceScope := draft.SourceSpaceID()
	if sourceScope == "" {
		sourceScope = spID
	}
	a.cardModal = cardModalState{
		open:        true,
		isNew:       isNew,
		spaceID:     spID,
		origRel:     draft.RelPath,
		original:    draft,
		assets:      &cardDraftAssets{},
		sourceSpace: draft.SourceSpaceID(),
		origID:      draft.ID,
		created:     draft.Created,
		extraYAML:   draft.ExtraYAML,
		title:       title,
		kind:        kind,
		kindManual:  !isNew,
		tags:        slices.Clone(draft.Tags),
		body:        draft.Body,
		cover:       draft.Cover,
		coverFull:   draft.IsCoverContain(),
		coverX:      cards.ClampCoverOffset(draft.CoverX),
		coverY:      cards.ClampCoverOffset(draft.CoverY),
		sourceKind:  draft.Source.Kind,
		sourcePath:  draft.Source.Path,
		sourceURL:   draft.Source.URL,
		sourceLoc:   draft.Source.Locator,
		sourceLabel: draft.Source.Label,
		editSource:  true,
		previewMode: false,
		sourceTab:   sourceTab,
		sourceScope: sourceScope,
	}
	a.prepareCardSourceSearch()
	a.modelChanged()
	return true
}

func (a *App) openNewCardModal() {
	a.openCardModal(cards.Card{}, true)
}

func (a *App) openCreateCardFromSelection(d *document, text, imgURL, blockID string) {
	var body strings.Builder
	var src cards.Source
	spaceID := ""
	if d != nil && d.space != nil {
		if !d.space.IsExternal() {
			spaceID = d.space.ID
		}
		src.SpaceID = d.space.ID
		src.Kind = cards.SourceDoc
		src.Path = d.rel
		src.Label = d.title()
		if ed := d.activeRichEditor(); blockID != "" && ed != nil {
			if leaf, ok := ed.LeafByID(blockID); ok {
				blockID = leaf.Owner
			}
			src.Locator = cardSelectionLocator(ed.Doc, blockID)
		}
		// Check if document itself is a web clip with a source URL in frontmatter.
		if d.ed != nil && strings.Contains(d.ed.Doc.Frontmatter, "source:") {
			for _, line := range strings.Split(d.ed.Doc.Frontmatter, "\n") {
				k, v, ok := strings.Cut(strings.TrimSpace(line), ":")
				if ok && strings.EqualFold(strings.TrimSpace(k), "source") {
					u := strings.Trim(strings.TrimSpace(v), `"'`)
					if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
						src.Kind = cards.SourceURL
						src.URL = u
						src.Path = ""
						break
					}
				}
			}
		}
	}

	var assets cardDraftAssets
	if imgURL != "" {
		resolvedImg := imgURL
		if d != nil && !isRemoteImageURL(imgURL) && !strings.HasPrefix(imgURL, "data:") {
			asset, err := locateCardAsset(d.space, d.rel, imgURL)
			if err != nil {
				a.notify("插入 %s 失败。%v", imgURL, err)
				return
			}
			data, err := asset.readImage(maxLocalImageBytes)
			if err != nil {
				a.notify("插入 %s 失败。%v", imgURL, err)
				return
			}
			resolvedImg = assets.add(filepath.Base(asset.name), data, "")
		}
		body.WriteString("![")
		body.WriteString(strings.NewReplacer("\\", "\\\\", "]", "\\]").Replace(strings.TrimSpace(text)))
		body.WriteString("](")
		body.WriteString(resolvedImg)
		body.WriteString(")")
		if strings.TrimSpace(text) != "" {
			body.WriteString("\n\n")
			body.WriteString(strings.TrimSpace(text))
		}
	} else if strings.TrimSpace(text) != "" {
		markdown, err := assets.stageSelectionImages(d, strings.TrimSpace(text))
		if err != nil {
			a.notify("部分图片未复制，已保留原引用。%v", err)
		}
		body.WriteString(markdown)
	}

	draft := cards.Card{
		SpaceID: spaceID,
		Source:  src,
		Body:    body.String(),
	}
	draft.Kind = cards.InferKind(draft.Body, draft.Source)
	if a.openCardModal(draft, true) {
		a.cardModal.assets = &assets
	}
}

func (a *App) openCreateCardFromBook(d *document, text, locator, label string) {
	if d == nil || d.space == nil {
		return
	}
	srcKind := cards.SourceEPUB
	if vault.IsHTML(d.rel) {
		srcKind = cards.SourceHTML
	}
	spaceID := ""
	if !d.space.IsExternal() {
		spaceID = d.space.ID
	}
	draft := cards.Card{
		SpaceID: spaceID,
		Kind:    cards.KindQuote,
		Source: cards.Source{
			Kind:    srcKind,
			SpaceID: d.space.ID,
			Path:    d.rel,
			Locator: locator,
			Label:   label,
		},
		Body: strings.TrimSpace(text),
	}
	a.openCardModal(draft, true)
}

func (a *App) openCreateCardFromPDFCrop(d *document, imgData []byte, extractedText string, pageIndex int) {
	if d == nil || d.space == nil || len(imgData) == 0 {
		return
	}
	spaceID := ""
	if !d.space.IsExternal() {
		spaceID = d.space.ID
	}
	var assets cardDraftAssets
	name := fmt.Sprintf("pdf-p%d-%s.png", pageIndex+1, cards.NewID())
	url := assets.add(name, imgData, "")
	var body strings.Builder
	body.WriteString("![](" + url + ")")
	if txt := strings.TrimSpace(extractedText); txt != "" {
		body.WriteString("\n\n")
		body.WriteString(txt)
	}
	label := fmt.Sprintf("%s · %s", d.title(), fmt.Sprintf(i18n.T("第 %d 页"), pageIndex+1))
	draft := cards.Card{
		SpaceID: spaceID,
		Source: cards.Source{
			Kind:    cards.SourcePDF,
			SpaceID: d.space.ID,
			Path:    d.rel,
			Locator: fmt.Sprintf("page=%d", pageIndex+1),
			Label:   label,
		},
		Body: body.String(),
	}
	draft.Kind = cards.InferKind(draft.Body, draft.Source)
	if a.openCardModal(draft, true) {
		a.cardModal.assets = &assets
	}
}

func (a *App) pickImageForCardModal() {
	assets := a.cardModal.assets
	if assets == nil || a.win == nil {
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   a.win,
			Title:    i18n.T("选择卡片图片"),
			Multiple: false,
			Filters:  []mygo.FileFilter{{Name: i18n.T("图片"), Extensions: []string{"png", "jpg", "jpeg", "gif", "webp", "svg"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		src := paths[0]
		data, err := os.ReadFile(src)
		a.win.Update(func() {
			if !a.cardModal.open || a.cardModal.assets != assets {
				return
			}
			if err != nil {
				a.notify("插入 %s 失败。%v", filepath.Base(src), err)
				return
			}
			url := assets.add(filepath.Base(src), data, a.cardModal.body)
			imgMD := "![](" + url + ")"
			if strings.TrimSpace(a.cardModal.body) == "" {
				a.cardModal.body = imgMD
			} else {
				a.cardModal.body = imgMD + "\n\n" + a.cardModal.body
			}
			if !a.cardModal.kindManual {
				a.cardModal.kind = cards.InferKind(a.cardModal.body, a.cardModalSource())
			}
			a.modelChanged()
		})
	}()
}

func (a *App) cardModalSource() cards.Source {
	m := &a.cardModal
	return cards.Source{
		SpaceID: m.sourceSpace,
		Kind:    strings.TrimSpace(m.sourceKind),
		Path:    strings.TrimSpace(m.sourcePath),
		URL:     strings.TrimSpace(m.sourceURL),
		Locator: strings.TrimSpace(m.sourceLoc),
		Label:   strings.TrimSpace(m.sourceLabel),
	}
}

func (a *App) cardModalCanSave() bool {
	m := &a.cardModal
	return strings.TrimSpace(m.title) != "" || strings.TrimSpace(m.body) != "" || !a.cardModalSource().Empty()
}

func (a *App) cardModalKind() string {
	m := &a.cardModal
	if m.kindManual && cards.ValidKind(m.kind) {
		return m.kind
	}
	return cards.InferKind(m.body, a.cardModalSource())
}

func (a *App) cardModalDraft() cards.Card {
	m := &a.cardModal
	src := a.cardModalSource()
	kind := a.cardModalKind()
	if src.Kind == "" {
		if src.URL != "" {
			src.Kind = cards.SourceURL
		} else if src.Path != "" {
			src.Kind = cardSourceKindForPath(src.Path)
		}
	}
	coverFit := ""
	if m.coverFull {
		coverFit = cards.CoverFitContain
	}
	return cards.Card{
		ID:        m.origID,
		SpaceID:   m.spaceID,
		RelPath:   m.origRel,
		Title:     strings.TrimSpace(m.title),
		Created:   m.created,
		ExtraYAML: m.extraYAML,
		Kind:      kind,
		Tags:      slices.Clone(m.tags),
		Source:    src,
		Body:      m.body,
		Cover:     m.cover,
		CoverFit:  coverFit,
		CoverX:    cards.ClampCoverOffset(m.coverX),
		CoverY:    cards.ClampCoverOffset(m.coverY),
	}
}

func (a *App) cardModalPreview() cards.Card {
	c := a.cardModalDraft()
	if sp := a.state.Get(c.SpaceID); sp != nil {
		c.SpaceName = sp.Name
	}
	if c.Title == "" {
		c.Title = cards.DefaultTitle(c.Body, c.Source)
	}
	c.Excerpt = cards.PlainExcerpt(c.Body, 180)
	c.CoverImage = cards.ResolveCover(c.Cover, c.Body)
	c.ImageCount = len(cards.AllImages(c.Body))
	return c
}

func (a *App) checkCardFile(sp *space.Space, card cards.Card) error {
	if d := a.residentDocument(sp.ID, card.RelPath); d != nil {
		d.waitAsyncSave()
		if d.hasLiveEdits() {
			return errors.New(i18n.T("卡片文档有尚未保存的修改，请先保存正文。"))
		}
	}
	raw, err := vault.Read(sp.Root, card.RelPath)
	if err == nil && !card.MatchesContent(raw) {
		return errConflict
	}
	return err
}

func (a *App) syncSavedCard(sp *space.Space, saved cards.Card, oldRel string) {
	a.recordSavedCard(sp, saved, oldRel)
	if oldRel != "" && oldRel != saved.RelPath {
		a.moved(sp, oldRel, saved.RelPath)
	}
	if live := a.residentDocument(sp.ID, saved.RelPath); live != nil {
		a.withDocument(live, a.checkDisk)
	}
}

func (a *App) saveCardModal() bool {
	if !a.cardModal.open || !a.cardModalCanSave() {
		return false
	}
	m := &a.cardModal
	sp := a.state.Get(m.spaceID)
	if sp == nil || sp.IsExternal() || sp.Root == "" {
		a.notify("请选择一个有效的本地空间")
		return false
	}
	// Commit any pending tag text before saving.
	if pending := strings.TrimSpace(strings.TrimPrefix(m.tagInput, "#")); pending != "" {
		a.addCardModalTag(pending)
		m.tagInput = ""
	}
	c := a.cardModalDraft()
	c.SpaceName = sp.Name
	if !m.isNew {
		if err := a.checkCardFile(sp, m.original); err != nil {
			a.notify("保存知识卡片失败：%v", err)
			return false
		}
	}
	var copies assetCopies
	if m.assets != nil && len(*m.assets) > 0 {
		body, published, err := m.assets.publish(sp, c.Body, &copies)
		if err != nil {
			copies.rollback()
			a.notify("保存知识卡片失败：%v", err)
			return false
		}
		c.Body = body
		if nextCover, ok := published[c.Cover]; ok {
			c.Cover = nextCover
		}
	}
	saved, oldRel, err := cards.Save(sp.Root, c)
	if err != nil {
		copies.rollback()
		a.notify("保存知识卡片失败：%v", err)
		return false
	}

	a.syncSavedCard(sp, saved, oldRel)

	isNew := m.isNew
	if isNew {
		a.telemetryInc(telemetry.FeatCardsCreate)
	}
	insertInto := m.insertInto
	*m = cardModalState{}
	a.cardUI.selectedID = saved.ID
	a.cardUI.selectedSp = saved.SpaceID
	a.cardUI.detailOpen = true
	a.refreshCards()

	if insertInto != nil {
		if ed := a.insertCardIntoDoc(insertInto, saved, false); ed != nil {
			version := ed.Version()
			a.offerUndo(i18n.T("已插入知识卡片"), saved.Title, func() {
				if !a.isResidentDocument(insertInto) || cardTargetEditor(insertInto) != ed || ed.Version() != version || ed.Composing() || insertInto.sourceModeComposing() {
					a.notify("请在目标文档中撤销卡片插入。")
					return
				}
				ed.Undo()
				a.onEditorDocumentChange(insertInto)
			})
		}
	} else if isNew {
		a.offerUndo(i18n.T("已保存到卡片库"), saved.Title, func() {
			a.trashCard(saved)
		})
	} else {
		a.notify("已更新卡片「%s」", saved.Title)
	}
	return true
}

func (a *App) addCardModalTag(raw string) {
	tag := strings.TrimSpace(strings.TrimPrefix(raw, "#"))
	if tag == "" {
		return
	}
	for _, existing := range a.cardModal.tags {
		if strings.EqualFold(existing, tag) {
			return
		}
	}
	a.cardModal.tags = append(a.cardModal.tags, tag)
}

func cardSourceKindForPath(rel string) string {
	switch {
	case vault.IsEPUB(rel):
		return cards.SourceEPUB
	case vault.IsPDF(rel):
		return cards.SourcePDF
	case vault.IsHTML(rel):
		return cards.SourceHTML
	default:
		return cards.SourceDoc
	}
}

func (a *App) prepareCardSourceSearch() {
	if a.search.index == nil || a.search.indexedSeq != a.search.writeSeq {
		a.refreshSearch()
	}
}

// cardSourceCandidates searches existing spaces and documents by reusing
// ArcMD's space file trees, fuzzy pinyin matcher, and full-text search index.
func (a *App) cardSourceCandidates(scopeSpaceID, query string) []cardSourceCandidate {
	if a.state == nil {
		return nil
	}
	q := strings.TrimSpace(query)
	active := a.state.ActiveSpace()

	type docEntry struct {
		sp    *space.Space
		rel   string
		title string
		hint  string
	}
	var docs []docEntry
	addSpaceDocs := func(sp *space.Space) {
		if sp == nil {
			return
		}
		if active != nil && sp.ID == active.ID {
			for _, n := range a.docs {
				if n == nil || n.Dir || n.Missing || cards.IsCardPath(n.Path) {
					continue
				}
				docs = append(docs, docEntry{sp: sp, rel: n.Path, title: n.Title(), hint: a.docHint(sp.ID, n.Path)})
			}
			return
		}
		nodes, _ := a.treeOf(sp)
		var walk func([]*vault.Node)
		walk = func(list []*vault.Node) {
			for _, n := range list {
				if n == nil {
					continue
				}
				if n.Dir {
					walk(n.Children)
				} else if !n.Missing && !cards.IsCardPath(n.Path) {
					docs = append(docs, docEntry{sp: sp, rel: n.Path, title: n.Title(), hint: a.docHint(sp.ID, n.Path)})
				}
			}
		}
		walk(nodes)
	}

	if scopeSpaceID != "" {
		addSpaceDocs(a.state.Get(scopeSpaceID))
	} else {
		if active != nil {
			addSpaceDocs(active)
		}
		for _, sp := range a.state.Spaces {
			if active != nil && sp.ID == active.ID {
				continue
			}
			addSpaceDocs(sp)
		}
	}

	const maxResults = 36
	if q == "" {
		out := make([]cardSourceCandidate, 0, min(len(docs), maxResults))
		for _, d := range docs {
			if len(out) >= maxResults {
				break
			}
			out = append(out, cardSourceCandidate{
				SpaceID:   d.sp.ID,
				SpaceName: d.sp.Name,
				RelPath:   d.rel,
				Title:     d.title,
				Kind:      cardSourceKindForPath(d.rel),
				Hint:      d.hint,
			})
		}
		return out
	}

	type scored struct {
		cand  cardSourceCandidate
		score int
	}
	var ms []scored
	for _, d := range docs {
		hint := strings.TrimSpace(d.sp.Name + " " + d.rel + " " + d.hint)
		if sc, ok := fuzzy.ScoreWithHint(q, d.title, hint); ok {
			ms = append(ms, scored{
				cand: cardSourceCandidate{
					SpaceID:   d.sp.ID,
					SpaceName: d.sp.Name,
					RelPath:   d.rel,
					Title:     d.title,
					Kind:      cardSourceKindForPath(d.rel),
					Hint:      d.hint,
				},
				score: sc,
			})
		}
	}
	slices.SortStableFunc(ms, func(x, y scored) int { return y.score - x.score })

	out := make([]cardSourceCandidate, 0, maxResults)
	seen := make(map[place]bool, len(ms))
	for _, m := range ms {
		if len(out) >= maxResults {
			break
		}
		p := place{m.cand.SpaceID, m.cand.RelPath}
		seen[p] = true
		out = append(out, m.cand)
	}

	// Reuse the existing full-text search index so users can also find sources
	// by content phrases, not only by filename.
	if len(out) < maxResults {
		hits := a.liveIndex().SearchMulti(q, nil, 16)
		for _, h := range hits {
			if len(out) >= maxResults {
				break
			}
			if scopeSpaceID != "" && h.Space != scopeSpaceID {
				continue
			}
			if cards.IsCardPath(h.Path) {
				continue
			}
			p := place{h.Space, h.Path}
			if seen[p] {
				continue
			}
			sp := a.state.Get(h.Space)
			if sp == nil {
				continue
			}
			seen[p] = true
			out = append(out, cardSourceCandidate{
				SpaceID:   sp.ID,
				SpaceName: sp.Name,
				RelPath:   h.Path,
				Title:     vault.Title(h.Path),
				Kind:      cardSourceKindForPath(h.Path),
				Hint:      a.docHint(sp.ID, h.Path),
				Snippet:   h.Snippet,
			})
		}
	}
	return out
}

func (a *App) applyCardModalSourceCandidate(cand cardSourceCandidate) {
	m := &a.cardModal
	changedDoc := m.sourceSpace != cand.SpaceID || !strings.EqualFold(m.sourcePath, cand.RelPath)
	m.sourceSpace = cand.SpaceID
	m.sourcePath = cand.RelPath
	m.sourceURL = ""
	m.sourceKind = cand.Kind
	m.sourceLabel = cand.Title
	if changedDoc {
		m.sourceLoc = ""
		m.locCacheKey = ""
		m.locCacheItems = nil
	}
	m.headingOpen = false
	m.headingMode = ""
	m.headingIdx = 0
	if !m.kindManual {
		m.kind = cards.InferKind(m.body, a.cardModalSource())
	}
	a.modelChanged()
}

// cardSelectionLocator chooses the most stable, readable locator when creating
// a knowledge card from a selection inside a Markdown document:
//  1. Prefer the nearest enclosing heading ("#标题"), including when the
//     selected block itself is a heading.
//  2. Otherwise prefer the selected or enclosing foldable block ("block=…")
//     such as a toggle, nested list, or foldable code block.
//  3. Fall back to a non-trivial block excerpt only when >= 2 runes.
func cardSelectionLocator(doc *model.Document, blockID string) string {
	if doc == nil || blockID == "" {
		return ""
	}
	var enclosingToggle *model.Block
	var targetList []*model.Block
	idx := -1
	var findTarget func([]*model.Block, *model.Block) bool
	findTarget = func(blocks []*model.Block, toggle *model.Block) bool {
		for i, blk := range blocks {
			if blk == nil {
				continue
			}
			if blk.ID == blockID {
				targetList, idx, enclosingToggle = blocks, i, toggle
				return true
			}
			if blk.Kind == "toggle" && len(blk.Children) > 0 {
				if findTarget(blk.Children, blk) {
					return true
				}
			}
		}
		return false
	}
	if !findTarget(doc.Blocks, nil) || idx < 0 {
		return ""
	}
	// 1. Prefer the block itself if heading, otherwise nearest preceding heading in the same scope.
	for i := idx; i >= 0; i-- {
		blk := targetList[i]
		if blk != nil && blk.Kind == "heading" {
			if name := model.HeadingName(blk.Text()); name != "" {
				return "#" + name
			}
		}
	}
	// 2. Otherwise prefer self or enclosing foldable block (toggle / nested list / foldable code).
	foldable := doc.FoldableBlocks()
	target := targetList[idx]
	if target != nil && foldable[target.ID] && target.Kind != "heading" {
		if lbl := cardFoldableBlockLabel(target); lbl != "" {
			return "block=" + lbl
		}
	}
	if target != nil && target.Indent > 0 {
		for i := idx - 1; i >= 0; i-- {
			blk := targetList[i]
			if blk == nil || blk.Kind == "heading" {
				break
			}
			if blk.Indent < target.Indent && foldable[blk.ID] {
				if lbl := cardFoldableBlockLabel(blk); lbl != "" {
					return "block=" + lbl
				}
				break
			}
		}
	}
	if enclosingToggle != nil {
		if lbl := cardFoldableBlockLabel(enclosingToggle); lbl != "" {
			return "block=" + lbl
		}
	}
	// 3. Final fallback: meaningful block excerpt (>= 2 runes to avoid noisy 1-char anchors).
	if target != nil {
		if ex := strings.TrimSpace(editor.BlockExcerpt(target)); len([]rune(ex)) >= 2 {
			return "block=" + ex
		}
	}
	return ""
}

func cardFoldableBlockLabel(blk *model.Block) string {
	if blk == nil {
		return ""
	}
	if blk.Kind == "code" {
		firstLine := ""
		for _, ln := range strings.Split(blk.Text(), "\n") {
			if s := strings.TrimSpace(ln); s != "" {
				firstLine = s
				break
			}
		}
		lang := strings.TrimSpace(blk.Language)
		switch {
		case lang != "" && firstLine != "":
			return trimRunes(lang+": "+firstLine, 36)
		case firstLine != "":
			return trimRunes(firstLine, 36)
		case lang != "":
			return lang
		default:
			return i18n.T("代码块")
		}
	}
	if s := strings.TrimSpace(model.HeadingName(blk.Text())); s != "" {
		return trimRunes(s, 36)
	}
	return strings.TrimSpace(editor.BlockExcerpt(blk))
}

func cardFoldableBlockBadge(blk *model.Block) (badge string, accent bool) {
	if blk == nil {
		return i18n.T("块"), false
	}
	switch blk.Kind {
	case "toggle":
		return i18n.T("折叠"), true
	case "task":
		return i18n.T("任务"), false
	case "bullet", "numbered":
		return i18n.T("列表"), false
	case "code":
		return i18n.T("代码"), false
	default:
		return i18n.T("块"), false
	}
}

func trimRunes(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}

// cardSourceLocatorBadge formats a persisted Source.Locator into a concise,
// human-readable pill label (e.g. "#架构", "折叠 · 配置项", "第 12 页", "第 4 章").
func cardSourceLocatorBadge(loc string) string {
	loc = strings.TrimSpace(loc)
	if loc == "" {
		return ""
	}
	lower := strings.ToLower(loc)
	switch {
	case strings.HasPrefix(loc, "#"):
		if strings.TrimSpace(strings.TrimPrefix(loc, "#")) == "" {
			return ""
		}
		return loc
	case strings.HasPrefix(lower, "block="):
		rest := strings.TrimSpace(loc[6:])
		if rest == "" {
			return ""
		}
		return i18n.T("折叠 · ") + rest
	case strings.HasPrefix(lower, "page="):
		rest := strings.TrimSpace(loc[5:])
		if n, err := strconv.Atoi(rest); err == nil && n > 0 {
			return fmt.Sprintf(i18n.T("第 %d 页"), n)
		}
	case strings.HasPrefix(lower, "chapter="):
		rest := strings.TrimSpace(loc[8:])
		if cut, _, ok := strings.Cut(rest, "#"); ok {
			rest = cut
		}
		if n, err := strconv.Atoi(strings.TrimSpace(rest)); err == nil && n > 0 {
			return fmt.Sprintf(i18n.T("第 %d 章"), n)
		}
	}
	return ""
}

func cardSourceFooterLabel(src cards.Source) string {
	lbl := src.DisplayLabel()
	loc := strings.TrimSpace(src.Locator)
	if strings.HasPrefix(loc, "#") && strings.TrimSpace(strings.TrimPrefix(loc, "#")) != "" && lbl != "" && !strings.Contains(lbl, loc) {
		return lbl + " " + loc
	}
	return lbl
}

func (a *App) cardModalEffectiveSourceKind() string {
	m := &a.cardModal
	p := strings.TrimSpace(m.sourcePath)
	if p == "" {
		return ""
	}
	if m.sourceKind != "" {
		return m.sourceKind
	}
	return cardSourceKindForPath(p)
}

func (a *App) cardModalHasMarkdownSource() bool {
	return a.cardModalEffectiveSourceKind() == cards.SourceDoc && isNoteSectionDocument(strings.TrimSpace(a.cardModal.sourcePath))
}

func (a *App) cardModalHasLocatorSource() bool {
	switch a.cardModalEffectiveSourceKind() {
	case cards.SourceDoc:
		return isNoteSectionDocument(strings.TrimSpace(a.cardModal.sourcePath))
	case cards.SourcePDF, cards.SourceEPUB, cards.SourceHTML:
		return strings.TrimSpace(a.cardModal.sourcePath) != ""
	default:
		return false
	}
}

func cardDefaultLocatorMode(sourceKind string) string {
	switch sourceKind {
	case cards.SourcePDF:
		return locModePage
	case cards.SourceEPUB, cards.SourceHTML:
		return locModeChapter
	default:
		return locModeHeading
	}
}

// parseCardLocatorInput recognizes quick locator prefixes typed into the
// locator box (# headings, b/block= foldable blocks, p/page= PDF pages,
// c/chapter= book chapters) according to the attached source's type.
func parseCardLocatorInput(raw, sourceKind string) (mode, query string, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", false
	}
	lower := strings.ToLower(s)
	switch sourceKind {
	case cards.SourceDoc:
		if strings.HasPrefix(s, "#") {
			return locModeHeading, strings.TrimSpace(s[1:]), true
		}
		if strings.HasPrefix(lower, "block=") {
			return locModeBlock, strings.TrimSpace(s[6:]), true
		}
		if lower == "b" || lower == "bl" || lower == "blo" || lower == "bloc" || lower == "block" {
			return locModeBlock, "", true
		}
		if strings.HasPrefix(lower, "b") {
			return locModeBlock, strings.TrimSpace(strings.TrimPrefix(s[1:], ":")), true
		}
	case cards.SourcePDF:
		if strings.HasPrefix(lower, "page=") {
			return locModePage, strings.TrimSpace(s[5:]), true
		}
		if lower == "p" || lower == "pa" || lower == "pag" || lower == "page" {
			return locModePage, "", true
		}
		if strings.HasPrefix(lower, "p") {
			return locModePage, strings.TrimSpace(strings.TrimPrefix(s[1:], ":")), true
		}
	case cards.SourceEPUB, cards.SourceHTML:
		if strings.HasPrefix(lower, "chapter=") {
			return locModeChapter, strings.TrimSpace(s[8:]), true
		}
		if strings.HasPrefix(lower, "ch=") {
			return locModeChapter, strings.TrimSpace(s[3:]), true
		}
		if lower == "c" || lower == "ch" || lower == "cha" || lower == "chap" || lower == "chapt" || lower == "chapte" || lower == "chapter" {
			return locModeChapter, "", true
		}
		if strings.HasPrefix(lower, "c") {
			return locModeChapter, strings.TrimSpace(strings.TrimPrefix(s[1:], ":")), true
		}
	}
	return "", "", false
}

func (a *App) loadCardMarkdownSourceDoc(spaceID, relPath string) *model.Document {
	relPath = strings.TrimSpace(relPath)
	if relPath == "" || !isNoteSectionDocument(relPath) {
		return nil
	}
	sp := a.state.Get(spaceID)
	if sp == nil {
		sp = a.state.ActiveSpace()
	}
	if sp == nil {
		return nil
	}
	if live := a.residentDocument(sp.ID, relPath); live != nil && live.loadErr == nil {
		if live.ed != nil && live.ed.Doc != nil {
			return live.ed.Doc
		}
		live.noteSourceText()
		return live.committedForRead()
	}
	text, err := readFile(sp, relPath)
	if err != nil {
		return nil
	}
	doc, err := imageDocument(relPath, text)
	if err != nil {
		return nil
	}
	return doc
}

func (a *App) cardSourceRawLocatorItems(spaceID, relPath, mode string) []cardLocatorItem {
	relPath = strings.TrimSpace(relPath)
	if relPath == "" {
		return nil
	}
	sp := a.state.Get(spaceID)
	if sp == nil {
		sp = a.state.ActiveSpace()
	}
	if sp == nil {
		return nil
	}

	// Resident Markdown docs are read live in-memory; disk/PDF/EPUB/HTML items
	// are cached on cardModal so keystroke filtering incurs zero repeated I/O.
	liveMD := (mode == locModeHeading || mode == locModeBlock) && a.residentDocument(sp.ID, relPath) != nil
	cacheKey := sp.ID + "\x00" + relPath + "\x00" + mode
	if !liveMD && a.cardModal.locCacheKey == cacheKey && a.cardModal.locCacheItems != nil {
		return a.cardModal.locCacheItems
	}

	var items []cardLocatorItem
	switch mode {
	case locModeHeading:
		doc := a.loadCardMarkdownSourceDoc(sp.ID, relPath)
		if doc != nil {
			for _, block := range doc.Blocks {
				if block == nil || block.Kind != "heading" {
					continue
				}
				name := model.HeadingName(block.Text())
				if name == "" {
					continue
				}
				level := max(1, min(6, block.Level))
				items = append(items, cardLocatorItem{
					Mode:   locModeHeading,
					Badge:  fmt.Sprintf("H%d", level),
					Title:  name,
					Value:  "#" + name,
					Depth:  min(3, level-1),
					Accent: level <= 2,
				})
			}
		}

	case locModeBlock:
		doc := a.loadCardMarkdownSourceDoc(sp.ID, relPath)
		if doc != nil {
			foldable := doc.FoldableBlocks()
			for _, block := range doc.Blocks {
				if block == nil || block.Kind == "heading" || !foldable[block.ID] {
					continue
				}
				lbl := cardFoldableBlockLabel(block)
				if lbl == "" {
					continue
				}
				badge, accent := cardFoldableBlockBadge(block)
				items = append(items, cardLocatorItem{
					Mode:   locModeBlock,
					Badge:  badge,
					Title:  lbl,
					Value:  "block=" + lbl,
					Depth:  min(3, max(0, block.Indent)),
					Accent: accent,
				})
			}
		}

	case locModePage:
		var pdfDoc *pdfdoc.Document
		var closeDoc bool
		if live := a.residentDocument(sp.ID, relPath); live != nil && live.loadErr == nil && live.pdf != nil && live.pdf.Doc != nil {
			pdfDoc = live.pdf.Doc
		} else if full, err := resolveFile(sp, relPath); err == nil {
			if opened, err := pdfdoc.Open(full); err == nil {
				pdfDoc = opened
				closeDoc = true
			}
		}
		if pdfDoc != nil {
			if closeDoc {
				defer pdfDoc.Close()
			}
			outlineByPage := map[int]string{}
			var walkOutline func(list []pdfdoc.OutlineItem, depth int)
			walkOutline = func(list []pdfdoc.OutlineItem, depth int) {
				for _, it := range list {
					if it.Page >= 0 && strings.TrimSpace(it.Title) != "" {
						if _, exists := outlineByPage[it.Page]; !exists {
							outlineByPage[it.Page] = strings.TrimSpace(it.Title)
						}
					}
					if len(it.Children) > 0 {
						walkOutline(it.Children, depth+1)
					}
				}
			}
			walkOutline(pdfDoc.Outlines(), 0)
			n := pdfDoc.PageCount()
			for i := 0; i < n; i++ {
				p := i + 1
				title := fmt.Sprintf(i18n.T("第 %d 页"), p)
				hint := ""
				accent := false
				if ot := outlineByPage[i]; ot != "" {
					title = fmt.Sprintf(i18n.T("第 %d 页 · %s"), p, ot)
					accent = true
				}
				items = append(items, cardLocatorItem{
					Mode:   locModePage,
					Badge:  fmt.Sprintf("P%d", p),
					Title:  title,
					Hint:   hint,
					Value:  fmt.Sprintf("page=%d", p),
					Accent: accent,
				})
			}
		}

	case locModeChapter:
		var bookDoc *bookdoc.Document
		var closeDoc bool
		if live := a.residentDocument(sp.ID, relPath); live != nil && live.loadErr == nil && live.book != nil && live.book.Doc != nil {
			bookDoc = live.book.Doc
		} else if full, err := resolveFile(sp, relPath); err == nil {
			if opened, err := bookdoc.Open(full); err == nil {
				bookDoc = opened
				closeDoc = true
			}
		}
		if bookDoc != nil {
			if closeDoc {
				defer bookDoc.Close()
			}
			if toc := bookDoc.TOC(); len(toc) > 0 {
				var walkTOC func(list []bookdoc.TOCItem, depth int)
				walkTOC = func(list []bookdoc.TOCItem, depth int) {
					for _, it := range list {
						if it.Chapter >= 0 {
							chNum := it.Chapter + 1
							val := fmt.Sprintf("chapter=%d", chNum)
							if strings.TrimSpace(it.Anchor) != "" {
								val += "#" + strings.TrimSpace(it.Anchor)
							}
							title := strings.TrimSpace(it.Title)
							if title == "" {
								title = fmt.Sprintf(i18n.T("第 %d 章"), chNum)
							}
							items = append(items, cardLocatorItem{
								Mode:   locModeChapter,
								Badge:  fmt.Sprintf("C%d", chNum),
								Title:  title,
								Hint:   fmt.Sprintf(i18n.T("第 %d 章"), chNum),
								Value:  val,
								Depth:  min(3, depth),
								Accent: depth == 0,
							})
						}
						if len(it.Children) > 0 {
							walkTOC(it.Children, depth+1)
						}
					}
				}
				walkTOC(toc, 0)
			}
			if len(items) == 0 {
				for _, ch := range bookDoc.Chapters() {
					chNum := ch.Index + 1
					title := strings.TrimSpace(ch.Title)
					if title == "" {
						title = fmt.Sprintf(i18n.T("第 %d 章"), chNum)
					}
					items = append(items, cardLocatorItem{
						Mode:   locModeChapter,
						Badge:  fmt.Sprintf("C%d", chNum),
						Title:  title,
						Value:  fmt.Sprintf("chapter=%d", chNum),
						Accent: true,
					})
				}
			}
		}
	}

	if !liveMD {
		a.cardModal.locCacheKey = cacheKey
		a.cardModal.locCacheItems = items
	}
	return items
}

// cardSourceLocatorItems returns filtered selectable locator targets for the
// given source document and mode (# headings, b foldable blocks, p PDF pages,
// c book chapters).
func (a *App) cardSourceLocatorItems(spaceID, relPath, mode, typed string) []cardLocatorItem {
	raw := a.cardSourceRawLocatorItems(spaceID, relPath, mode)
	if len(raw) == 0 {
		return nil
	}
	q := strings.TrimSpace(typed)
	const maxDisplay = 80
	if q == "" {
		if len(raw) > maxDisplay {
			return raw[:maxDisplay]
		}
		return raw
	}
	type scored struct {
		it    cardLocatorItem
		score int
	}
	var out []scored
	for _, it := range raw {
		hay := strings.TrimSpace(it.Badge + " " + it.Value + " " + it.Hint)
		if sc, ok := fuzzy.ScoreWithHint(q, it.Title, hay); ok {
			// Boost exact page/chapter number matches to the very top.
			if mode == locModePage && it.Value == "page="+q {
				sc += 10000
			} else if mode == locModeChapter && (it.Value == "chapter="+q || strings.HasPrefix(it.Value, "chapter="+q+"#")) {
				sc += 10000
			}
			out = append(out, scored{it: it, score: sc})
		}
	}
	slices.SortStableFunc(out, func(x, y scored) int { return y.score - x.score })
	limit := min(len(out), maxDisplay)
	res := make([]cardLocatorItem, limit)
	for i := 0; i < limit; i++ {
		res[i] = out[i].it
	}
	return res
}

func cardSelectionKey(c cards.Card) string {
	return c.SpaceID + "\x00" + c.ID
}

func (a *App) clearCardDetailEditor() {
	if a.cardUI.detailEd != nil {
		key := a.cardUI.detailEdKey
		a.cardUI.detailEd.ClearImages()
		a.cardUI.detailEd = nil
		a.evictCardDetailEdCache(key)
	}
	a.cardUI.detailEdKey = ""
	a.cardUI.detailEdBody = ""
	a.cardUI.detailEdCover = ""
	a.cardUI.detailEdBaseVer = 0
	a.cardUI.detailAssets = nil
	a.cardUI.detailCoverBlock = nil
	a.cardUI.detailCoverIdx = -1
}

func (a *App) evictCardDetailEdCache(key string) {
	if key == "" || len(a.cardUI.detailEdCache) == 0 {
		return
	}
	a.cardUI.detailEdCache = slices.DeleteFunc(a.cardUI.detailEdCache, func(e cardDetailEdCacheEntry) bool {
		if e.key == key {
			if e.ed != nil {
				e.ed.ClearImages()
			}
			return true
		}
		return false
	})
}

func (a *App) parkCardDetailEditor() {
	st := &a.cardUI
	if st.detailEd == nil {
		return
	}
	if st.detailEditing && st.detailEditKey == st.detailEdKey {
		return
	}
	if st.detailEd.Version() != st.detailEdBaseVer {
		a.clearCardDetailEditor()
		return
	}
	entry := cardDetailEdCacheEntry{
		key:      st.detailEdKey,
		body:     st.detailEdBody,
		sepURL:   st.detailEdCover,
		ed:       st.detailEd,
		coverBlk: st.detailCoverBlock,
		coverIdx: st.detailCoverIdx,
		baseVer:  st.detailEdBaseVer,
	}
	st.detailEdCache = slices.DeleteFunc(st.detailEdCache, func(e cardDetailEdCacheEntry) bool {
		return e.key == entry.key
	})
	st.detailEdCache = append(st.detailEdCache, entry)
	const maxCachedDetailEds = 8
	for len(st.detailEdCache) > maxCachedDetailEds {
		oldest := st.detailEdCache[0]
		if oldest.ed != nil {
			oldest.ed.ClearImages()
		}
		st.detailEdCache = st.detailEdCache[1:]
	}
	st.detailEd = nil
	st.detailEdKey = ""
	st.detailEdBody = ""
	st.detailEdCover = ""
	st.detailEdBaseVer = 0
	st.detailCoverBlock = nil
	st.detailCoverIdx = -1
}

// ensureCardDetailEditor returns the persistent rich-text editor bound to card
// c inside the Library detail column so read-only preview and inline quick edit
// share the exact same renderer, geometry, and scroll position without jitter.
// Recently viewed read-only editors stay warm in a small LRU so switching
// between cards is instantaneous.
func (a *App) ensureCardDetailEditor(c cards.Card, separateCover bool) *editor.Editor {
	key := cardSelectionKey(c)
	sepURL := ""
	if separateCover {
		sepURL = c.CoverImage
	}
	editing := a.cardUI.detailEditing && a.cardUI.detailEditKey == key
	if a.cardUI.detailEd != nil && a.cardUI.detailEdKey == key && (editing || a.cardUI.detailEdCover == sepURL) {
		// While actively editing, keep live unsaved edits in place; in read-only
		// mode rebuild only when disk body changed.
		if editing || a.cardUI.detailEdBody == c.Body {
			a.cardUI.detailEd.SetReadOnly(!editing)
			return a.cardUI.detailEd
		}
	}
	if !editing {
		for i, entry := range a.cardUI.detailEdCache {
			if entry.key == key && entry.body == c.Body && entry.sepURL == sepURL {
				a.cardUI.detailEdCache = slices.Delete(a.cardUI.detailEdCache, i, i+1)
				a.parkCardDetailEditor()
				entry.ed.SetReadOnly(true)
				a.cardUI.detailEd = entry.ed
				a.cardUI.detailEdKey = entry.key
				a.cardUI.detailEdBody = entry.body
				a.cardUI.detailEdCover = entry.sepURL
				a.cardUI.detailEdBaseVer = entry.baseVer
				a.cardUI.detailCoverBlock = entry.coverBlk
				a.cardUI.detailCoverIdx = entry.coverIdx
				return entry.ed
			}
		}
	}
	a.parkCardDetailEditor()
	a.clearCardDetailEditor()

	doc := editor.ImportMarkdown(c.Body)
	var coverBlk *model.Block
	coverIdx := cardCoverBlockIndex(doc, sepURL)
	if coverIdx >= 0 {
		coverBlk = doc.Blocks[coverIdx].Clone()
		doc.Blocks = slices.Delete(doc.Blocks, coverIdx, coverIdx+1)
	}
	if len(doc.Blocks) == 0 {
		doc.Blocks = []*model.Block{model.NewBlock("paragraph", "")}
	}
	ed := editor.FromOwnedDocument(doc)
	ed.SetReadOnly(!editing)
	a.cardUI.detailEd = ed
	a.cardUI.detailEdKey = key
	a.cardUI.detailEdBody = c.Body
	a.cardUI.detailEdCover = sepURL
	a.cardUI.detailEdBaseVer = ed.Version()
	a.cardUI.detailCoverBlock = coverBlk
	a.cardUI.detailCoverIdx = coverIdx
	return ed
}

func (a *App) detailEditedBody(orig cards.Card) string {
	st := &a.cardUI
	return editedCardBody(orig, st.detailEd, st.detailEdBaseVer, st.detailCoverBlock, st.detailCoverIdx)
}

// Keep a dirty quick edit in place until the user saves or discards it.
// Never implicitly publish changes when opening another card or dialog.
func (a *App) canLeaveCardEdit() bool {
	st := &a.cardUI
	if !st.detailEditing {
		return true
	}
	if st.detailEditTitle != st.detailEditOrig.Title || st.detailEd != nil && st.detailEd.Version() != st.detailEdBaseVer {
		a.notify("请先保存或放弃当前卡片的修改")
		return false
	}
	return a.exitCardQuickEdit(false)
}

func (a *App) selectLibraryCard(c cards.Card) {
	key := cardSelectionKey(c)
	if a.cardUI.detailEditKey != key && !a.canLeaveCardEdit() {
		return
	}
	if a.cardUI.detailCoverKey != key {
		a.cardUI.detailCoverMoving = false
		a.cardUI.detailCoverKey = ""
	}
	if a.cardUI.detailEdKey != key {
		a.parkCardDetailEditor()
	}
	a.cardUI.selectedID = c.ID
	a.cardUI.selectedSp = c.SpaceID
	a.cardUI.detailOpen = true
	a.modelChanged()
}

func (a *App) enterCardQuickEdit(c cards.Card) {
	a.cardUI.detailCoverMoving = false
	ed := a.ensureCardDetailEditor(c, c.CoverImage != "")
	a.cardUI.detailEditing = true
	a.cardUI.detailEditKey = cardSelectionKey(c)
	a.cardUI.detailEditOrig = c
	a.cardUI.detailEditTitle = c.Title

	if ed != nil {
		ed.SetReadOnly(false)
		a.cardUI.detailEdBaseVer = ed.Version()
		ed.RequestFocus = true
	}
	a.modelChanged()
}

func (a *App) saveQuickCard(sp *space.Space, orig cards.Card, title, body string, assets cardDraftAssets) (cards.Card, string, error) {
	var copies assetCopies
	defer func() { copies.rollback() }()
	if len(assets) > 0 {
		published, _, err := assets.publish(sp, body, &copies)
		if err != nil {
			return cards.Card{}, "", err
		}
		body = published
	}
	if err := a.checkCardFile(sp, orig); err != nil {
		return cards.Card{}, "", err
	}
	updated := orig
	updated.Title, updated.Body = title, body
	saved, oldRel, err := cards.Save(sp.Root, updated)
	if err == nil {
		copies = nil
	}
	return saved, oldRel, err
}

func (a *App) exitCardQuickEdit(save bool) bool {
	if !a.cardUI.detailEditing {
		return true
	}
	orig := a.cardUI.detailEditOrig
	if !save {
		a.cardUI.detailEditing = false
		a.cardUI.detailEditKey = ""
		a.clearCardDetailEditor()
		a.modelChanged()
		return true
	}
	nextTitle := strings.TrimSpace(a.cardUI.detailEditTitle)
	nextBody := a.detailEditedBody(orig)
	if nextTitle == "" {
		nextTitle = orig.Title
	}
	if nextTitle == orig.Title && strings.TrimRight(nextBody, "\n") == strings.TrimRight(orig.Body, "\n") {
		a.cardUI.detailEditing = false
		a.cardUI.detailEditKey = ""
		a.cardUI.detailAssets = nil
		if a.cardUI.detailEd != nil {
			a.cardUI.detailEd.SetReadOnly(true)
		}
		a.modelChanged()
		return true
	}
	sp := a.state.Get(orig.SpaceID)
	if sp == nil || sp.IsExternal() || sp.Root == "" {
		a.notify("保存知识卡片失败：%s", i18n.T("请选择一个有效的本地空间"))
		return false
	}
	saved, oldRel, err := a.saveQuickCard(sp, orig, nextTitle, nextBody, a.cardUI.detailAssets)
	if err != nil {
		a.notify("保存知识卡片失败：%v", err)
		return false
	}
	a.syncSavedCard(sp, saved, oldRel)
	a.cardUI.detailEditing = false
	a.cardUI.detailEditKey = ""
	a.cardUI.selectedID = saved.ID
	a.cardUI.selectedSp = saved.SpaceID
	a.clearCardDetailEditor()
	a.refreshCards()
	a.notify("已更新卡片「%s」", saved.Title)
	return true
}

// revealCardFile reveals the card's local Markdown file in the OS file manager.
func (a *App) revealCardFile(c cards.Card) {
	sp := a.state.Get(c.SpaceID)
	if sp == nil || c.RelPath == "" {
		a.notify("找不到对应的知识卡片")
		return
	}
	full, err := resolveFile(sp, c.RelPath)
	if err != nil {
		a.notify("找不到对应的知识卡片")
		return
	}
	if a.revealFile != nil {
		a.revealFile(full)
		return
	}
	mygo.Shell.ShowItemInFolder(full)
}

func (a *App) saveCardCoverSettings(c cards.Card, cover, coverFit string, coverX, coverY float64) bool {
	if a.cardUI.detailEditKey == cardSelectionKey(c) && !a.canLeaveCardEdit() {
		return false
	}
	sp := a.state.Get(c.SpaceID)
	if sp == nil || sp.IsExternal() || sp.Root == "" {
		return false
	}
	if err := a.checkCardFile(sp, c); err != nil {
		a.notify("保存知识卡片失败：%v", err)
		return false
	}
	updated := c
	updated.Cover = cover
	updated.CoverFit = cards.NormalizeCoverFit(coverFit)
	updated.CoverX = cards.ClampCoverOffset(coverX)
	updated.CoverY = cards.ClampCoverOffset(coverY)
	saved, oldRel, err := cards.Save(sp.Root, updated)
	if err != nil {
		a.notify("保存知识卡片失败：%v", err)
		return false
	}
	a.syncSavedCard(sp, saved, oldRel)
	a.cardUI.detailCoverMoving = false
	a.cardUI.detailCoverKey = ""
	if oldRel != saved.RelPath || a.asyncPost() != nil {
		a.refreshCards()
	}
	a.modelChanged()
	return true
}

func cardTargetEditor(d *document) *editor.Editor {
	if d == nil || d.space == nil || d.isPDF() || d.isBook() || d.isDatabase() || d.isWhiteboard() || d.isMDZ() {
		return nil
	}
	ed := d.activeRichEditor()
	if ed == nil || ed.ReadOnly {
		return nil
	}
	return ed
}

func (a *App) clearCardPickerEditor() {
	pk := &a.cardPicker
	if pk.detailEd != nil {
		key := pk.detailEdKey
		pk.detailEd.ClearImages()
		pk.detailEd = nil
		a.evictCardPickerEdCache(key)
	}
	pk.detailEdKey = ""
	pk.detailEdBody = ""
	pk.detailEdCover = ""
	pk.detailEdBaseVer = 0
	pk.detailAssets = nil
	pk.detailCoverBlock = nil
	pk.detailCoverIdx = -1
}

func (a *App) evictCardPickerEdCache(key string) {
	pk := &a.cardPicker
	if key == "" || len(pk.detailEdCache) == 0 {
		return
	}
	pk.detailEdCache = slices.DeleteFunc(pk.detailEdCache, func(e cardDetailEdCacheEntry) bool {
		if e.key == key {
			if e.ed != nil {
				e.ed.ClearImages()
			}
			return true
		}
		return false
	})
}

func (a *App) releaseCardPickerEditors() {
	a.clearCardPickerEditor()
	for _, entry := range a.cardPicker.detailEdCache {
		if entry.ed != nil {
			entry.ed.ClearImages()
		}
	}
	a.cardPicker.detailEdCache = nil
	a.cardPicker.detailEditing = false
	a.cardPicker.detailEditKey = ""
}

func (a *App) parkCardPickerEditor() {
	pk := &a.cardPicker
	if pk.detailEd == nil {
		return
	}
	if pk.detailEditing && pk.detailEditKey == pk.detailEdKey {
		return
	}
	if pk.detailEd.Version() != pk.detailEdBaseVer {
		a.clearCardPickerEditor()
		return
	}
	entry := cardDetailEdCacheEntry{
		key:      pk.detailEdKey,
		body:     pk.detailEdBody,
		sepURL:   pk.detailEdCover,
		ed:       pk.detailEd,
		coverBlk: pk.detailCoverBlock,
		coverIdx: pk.detailCoverIdx,
		baseVer:  pk.detailEdBaseVer,
	}
	pk.detailEdCache = slices.DeleteFunc(pk.detailEdCache, func(e cardDetailEdCacheEntry) bool {
		return e.key == entry.key
	})
	pk.detailEdCache = append(pk.detailEdCache, entry)
	const maxCachedPickerEds = 6
	for len(pk.detailEdCache) > maxCachedPickerEds {
		oldest := pk.detailEdCache[0]
		if oldest.ed != nil {
			oldest.ed.ClearImages()
		}
		pk.detailEdCache = pk.detailEdCache[1:]
	}
	pk.detailEd = nil
	pk.detailEdKey = ""
	pk.detailEdBody = ""
	pk.detailEdCover = ""
	pk.detailEdBaseVer = 0
	pk.detailAssets = nil
	pk.detailCoverBlock = nil
	pk.detailCoverIdx = -1
}

// ensureCardPickerEditor returns the persistent rich-text editor bound to card
// c inside the Insert Card Picker preview so read-only text selection/copy and
// inline quick edit share the same unified scroll view with zero jitter.
func (a *App) ensureCardPickerEditor(c cards.Card, separateCover bool) *editor.Editor {
	pk := &a.cardPicker
	key := cardSelectionKey(c)
	sepURL := ""
	if separateCover {
		sepURL = c.CoverImage
	}
	editing := pk.detailEditing && pk.detailEditKey == key
	if pk.detailEd != nil && pk.detailEdKey == key && (editing || pk.detailEdCover == sepURL) {
		if editing || pk.detailEdBody == c.Body {
			pk.detailEd.SetReadOnly(!editing)
			return pk.detailEd
		}
	}
	if !editing {
		for i, entry := range pk.detailEdCache {
			if entry.key == key && entry.body == c.Body && entry.sepURL == sepURL {
				pk.detailEdCache = slices.Delete(pk.detailEdCache, i, i+1)
				a.parkCardPickerEditor()
				entry.ed.SetReadOnly(true)
				entry.ed.Scroll.SetY(0)
				pk.detailEd = entry.ed
				pk.detailEdKey = entry.key
				pk.detailEdBody = entry.body
				pk.detailEdCover = entry.sepURL
				pk.detailEdBaseVer = entry.baseVer
				pk.detailCoverBlock = entry.coverBlk
				pk.detailCoverIdx = entry.coverIdx
				return entry.ed
			}
		}
	}
	a.parkCardPickerEditor()
	a.clearCardPickerEditor()

	doc := editor.ImportMarkdown(c.Body)
	var coverBlk *model.Block
	coverIdx := cardCoverBlockIndex(doc, sepURL)
	if coverIdx >= 0 {
		coverBlk = doc.Blocks[coverIdx].Clone()
		doc.Blocks = slices.Delete(doc.Blocks, coverIdx, coverIdx+1)
	}
	if len(doc.Blocks) == 0 {
		doc.Blocks = []*model.Block{model.NewBlock("paragraph", "")}
	}
	ed := editor.FromOwnedDocument(doc)
	ed.SetReadOnly(!editing)
	pk.detailEd = ed
	pk.detailEdKey = key
	pk.detailEdBody = c.Body
	pk.detailEdCover = sepURL
	pk.detailEdBaseVer = ed.Version()
	pk.detailCoverBlock = coverBlk
	pk.detailCoverIdx = coverIdx
	return ed
}

func (a *App) pickerEditedBody(orig cards.Card) string {
	pk := &a.cardPicker
	return editedCardBody(orig, pk.detailEd, pk.detailEdBaseVer, pk.detailCoverBlock, pk.detailCoverIdx)
}

func editedCardBody(orig cards.Card, ed *editor.Editor, base uint64, cover *model.Block, idx int) string {
	// A title-only change must preserve the original Markdown bytes.
	if ed == nil || ed.Version() == base {
		return orig.Body
	}
	doc := ed.Doc.Clone()
	if cover != nil {
		isBlank := len(doc.Blocks) == 0 || (len(doc.Blocks) == 1 && doc.Blocks[0].Kind == "paragraph" && strings.TrimSpace(doc.Blocks[0].Text()) == "")
		if isBlank {
			doc.Blocks = []*model.Block{cover.Clone()}
		} else {
			idx := max(0, min(idx, len(doc.Blocks)))
			doc.Blocks = slices.Insert(doc.Blocks, idx, cover.Clone())
		}
	}
	return strings.TrimRight(editor.ExportMarkdown(doc), "\n")
}

func (a *App) canLeavePickerCardEdit() bool {
	pk := &a.cardPicker
	if !pk.detailEditing {
		return true
	}
	if pk.detailEditTitle != pk.detailEditOrig.Title || (pk.detailEd != nil && pk.detailEd.Version() != pk.detailEdBaseVer) {
		a.notify("请先保存或放弃当前卡片的修改")
		return false
	}
	return a.exitPickerCardQuickEdit(false)
}

func (a *App) enterPickerCardQuickEdit(c cards.Card) {
	pk := &a.cardPicker
	ed := a.ensureCardPickerEditor(c, c.CoverImage != "")
	pk.detailEditing = true
	pk.detailEditKey = cardSelectionKey(c)
	pk.detailEditOrig = c
	pk.detailEditTitle = c.Title
	if ed != nil {
		ed.SetReadOnly(false)
		pk.detailEdBaseVer = ed.Version()
		ed.RequestFocus = true
	}
	a.modelChanged()
}

func (a *App) exitPickerCardQuickEdit(save bool) bool {
	pk := &a.cardPicker
	if !pk.detailEditing {
		return true
	}
	orig := pk.detailEditOrig
	if !save {
		pk.detailEditing = false
		pk.detailEditKey = ""
		a.clearCardPickerEditor()
		a.modelChanged()
		return true
	}
	nextTitle := strings.TrimSpace(pk.detailEditTitle)
	nextBody := a.pickerEditedBody(orig)
	if nextTitle == "" {
		nextTitle = orig.Title
	}
	if nextTitle == orig.Title && strings.TrimRight(nextBody, "\n") == strings.TrimRight(orig.Body, "\n") {
		pk.detailEditing = false
		pk.detailEditKey = ""
		pk.detailAssets = nil
		if pk.detailEd != nil {
			pk.detailEd.SetReadOnly(true)
		}
		a.modelChanged()
		return true
	}
	sp := a.state.Get(orig.SpaceID)
	if sp == nil || sp.IsExternal() || sp.Root == "" {
		a.notify("保存知识卡片失败：%s", i18n.T("请选择一个有效的本地空间"))
		return false
	}
	saved, oldRel, err := a.saveQuickCard(sp, orig, nextTitle, nextBody, pk.detailAssets)
	if err != nil {
		a.notify("保存知识卡片失败：%v", err)
		return false
	}
	a.syncSavedCard(sp, saved, oldRel)
	pk.detailEditing = false
	pk.detailEditKey = ""
	a.clearCardPickerEditor()
	a.clearCardDetailEditor()
	a.refreshCards()
	spID := ""
	if !pk.allSpaces && pk.target != nil && !pk.target.space.IsExternal() {
		spID = pk.target.space.ID
	}
	if items := a.ensureCardIndex().Query(cards.Filter{
		SpaceID:   spID,
		Kind:      pk.kind,
		Tags:      pk.tags,
		SourceKey: pk.sourceKey,
		Query:     pk.query,
	}); len(items) > 0 {
		for i, it := range items {
			if it.ID == saved.ID && it.SpaceID == saved.SpaceID {
				pk.selected = i
				break
			}
		}
	}
	a.notify("已更新卡片「%s」", saved.Title)
	return true
}

func (a *App) openCardPicker() {
	if cardTargetEditor(a.doc) == nil {
		a.notify("请先打开一篇可编辑文档")
		return
	}
	a.releaseCardPickerEditors()
	a.refreshCards()
	a.cardPicker = cardPickerState{open: true, target: a.doc}
	a.modelChanged()
}

func (a *App) insertCardIntoActiveDoc(c cards.Card, asPlain bool) {
	a.insertCardIntoDoc(a.doc, c, asPlain)
}

func (a *App) insertCardIntoDoc(d *document, c cards.Card, asPlain bool) *editor.Editor {
	ed := cardTargetEditor(d)
	if ed == nil || !a.isResidentDocument(d) {
		a.notify("当前没有可编辑文档")
		return nil
	}
	var copies assetCopies
	if asPlain || d.space.IsExternal() {
		body, err := a.cardBodyForDocument(&c, d, &copies)
		if err != nil {
			copies.rollback()
			a.notify("插入 %s 失败。%v", c.Title, err)
			return nil
		}
		before := ed.Version()
		ed.InsertMarkdownBlocks(body)
		if ed.Version() == before {
			copies.rollback()
			return nil
		}
		a.onEditorDocumentChange(d)
		a.notify("已插入卡片内容「%s」", c.Title)
		return ed
	}
	if c.SpaceID != d.space.ID {
		target := &document{space: d.space, rel: cards.DirName + "/_preview.md"}
		body, err := a.cardBodyForDocument(&c, target, &copies)
		if err != nil {
			copies.rollback()
			a.notify("插入 %s 失败。%v", c.Title, err)
			return nil
		}
		c.Source.SpaceID = c.SourceSpaceID()
		c.ID, c.RelPath, c.SpaceID, c.SpaceName, c.Body = "", "", d.space.ID, d.space.Name, body
		saved, _, err := cards.Save(d.space.Root, c)
		if err != nil {
			copies.rollback()
			a.notify("保存知识卡片失败：%v", err)
			return nil
		}
		c = saved
		a.recordSavedCard(d.space, saved, "")
		a.refreshCards()
	}
	ed.InsertCardEmbed(cards.EmbedRef(c.RelPath))
	a.onEditorDocumentChange(d)
	return ed
}

func (a *App) resolveCardByRef(source *document, ref string) (cards.Card, bool) {
	a.ensureCardIndex()
	target, ok := wiki.ParseCardRef(ref)
	if !ok {
		return cards.Card{}, false
	}
	spID := ""
	if source != nil && source.space != nil {
		spID = source.space.ID
	}
	clean := strings.TrimPrefix(path.Clean(strings.ReplaceAll(target, `\`, "/")), "/")
	for _, cand := range noteTargetCandidates(clean) {
		if c, found := a.cardIndex.FindByRel(spID, cand); found {
			return c, true
		}
	}
	return cards.Card{}, false
}

func (a *App) editCardByRef(source *document, ref string) {
	if c, ok := a.resolveCardByRef(source, ref); ok {
		a.openCardModal(c, false)
		return
	}
	a.notify("找不到对应的知识卡片")
}

func (a *App) convertCardEmbedToPlain(d *document, blockID, ref string) {
	ed := cardTargetEditor(d)
	if ed == nil {
		return
	}
	c, ok := a.resolveCardByRef(d, ref)
	if !ok {
		a.notify("找不到对应的知识卡片")
		return
	}
	var copies assetCopies
	body, err := a.cardBodyForDocument(&c, d, &copies)
	if err != nil {
		copies.rollback()
		a.notify("插入 %s 失败。%v", c.Title, err)
		return
	}
	if ed.ReplaceBlockWithMarkdown(blockID, body) {
		a.onEditorDocumentChange(d)
		a.notify("已转为普通内容")
	} else {
		copies.rollback()
	}
}

func (a *App) openCardSourceByRef(source *document, ref string) {
	if c, ok := a.resolveCardByRef(source, ref); ok {
		a.openCardSource(c)
		return
	}
	a.notify("找不到卡片出处")
}

func (a *App) revealCardByRef(source *document, ref string) {
	if c, ok := a.resolveCardByRef(source, ref); ok {
		a.openCardInLibrary(c.ID, c.SpaceID)
		return
	}
	a.openCardsLibrary()
}

// openCardSource navigates to the card's original book chapter, PDF page,
// document excerpt, or web URL.
func (a *App) openCardSource(c cards.Card) {
	src := c.Source
	if src.Empty() {
		a.notify("这张卡片没有记录来源")
		return
	}
	if src.Kind == cards.SourceURL && src.URL != "" {
		a.followLink(src.URL)
		return
	}
	sp := a.state.Get(c.SourceSpaceID())
	if sp == nil || src.Path == "" {
		a.notify("来源文档所在空间不可用")
		return
	}
	if a.library.open {
		a.closeLibrary()
	}
	instant := a.residentDocument(sp.ID, src.Path) == nil
	a.openAnywhere(sp.ID, src.Path, func(d *document) {
		if d == nil || d.loadErr != nil {
			return
		}
		url := "source" + path.Ext(src.Path) + "#" + strings.TrimPrefix(src.Locator, "#")
		switch {
		case d.isPDF():
			if _, page := editor.ParsePDFURLPage(url); page > 0 {
				d.pdf.GoToPage(page-1, instant)
			}
		case d.isBook():
			_, chapter, anchor := editor.ParseBookURLRef(url)
			if anchor != "" {
				d.book.GoToChapterAnchor(max(0, chapter-1), anchor, instant)
			} else if chapter > 0 {
				d.book.GoToChapter(chapter-1, instant)
			}
		case d.ed != nil:
			loc := strings.TrimSpace(src.Locator)
			if strings.HasPrefix(loc, "#") || strings.HasPrefix(loc, "heading=") {
				want := model.HeadingName(strings.TrimPrefix(strings.TrimPrefix(loc, "heading="), "#"))
				if want != "" {
					var matched *model.Block
					for _, blk := range d.ed.Doc.Blocks {
						if blk != nil && blk.Kind == "heading" && strings.EqualFold(model.HeadingName(blk.Text()), want) {
							matched = blk
							break
						}
					}
					if matched == nil {
						wantLower := strings.ToLower(want)
						for _, blk := range d.ed.Doc.Blocks {
							if blk != nil && blk.Kind == "heading" && strings.Contains(strings.ToLower(model.HeadingName(blk.Text())), wantLower) {
								matched = blk
								break
							}
						}
					}
					if matched != nil {
						d.ed.Engine.Reveal(matched.ID)
						d.ed.ScrollToBlock(matched.ID)
					}
				}
			} else {
				loc = strings.TrimSpace(strings.TrimPrefix(loc, "block="))
				if loc != "" {
					foldable := d.ed.Doc.FoldableBlocks()
					var matched *model.Block
					// Pass 1: exact match among foldable blocks (toggle / nested list / foldable code).
					for _, blk := range d.ed.Doc.Blocks {
						if blk != nil && blk.Kind != "heading" && foldable[blk.ID] {
							if strings.EqualFold(cardFoldableBlockLabel(blk), loc) || strings.EqualFold(editor.BlockExcerpt(blk), loc) {
								matched = blk
								break
							}
						}
					}
					// Pass 2: case-insensitive substring match among foldable blocks.
					if matched == nil {
						locLower := strings.ToLower(loc)
						for _, blk := range d.ed.Doc.Blocks {
							if blk != nil && blk.Kind != "heading" && foldable[blk.ID] {
								if strings.Contains(strings.ToLower(cardFoldableBlockLabel(blk)), locLower) || strings.Contains(strings.ToLower(blk.Text()), locLower) {
									matched = blk
									break
								}
							}
						}
					}
					// Pass 3: legacy compatibility for older cards that stored raw block excerpts.
					if matched == nil {
						for _, blk := range d.ed.Doc.Blocks {
							if blk != nil && editor.BlockExcerpt(blk) == loc {
								matched = blk
								break
							}
						}
					}
					if matched == nil && len([]rune(loc)) >= 2 {
						for _, blk := range d.ed.Doc.Blocks {
							if blk != nil && strings.Contains(blk.Text(), loc) {
								matched = blk
								break
							}
						}
					}
					if matched != nil {
						d.ed.Engine.Reveal(matched.ID)
						d.ed.ScrollToBlock(matched.ID)
					}
				}
			}
		}
	})
}

// relatedCardsForDoc returns related cards whose source points to d.
func (a *App) relatedCardsForDoc(d *document) []cards.Card {
	if d == nil || d.space == nil || d.rel == "" {
		return nil
	}
	idx := a.ensureCardIndex()
	kind := cards.SourceDoc
	switch {
	case d.isPDF():
		kind = cards.SourcePDF
	case d.isBook():
		if vault.IsHTML(d.rel) {
			kind = cards.SourceHTML
		} else {
			kind = cards.SourceEPUB
		}
	}
	return idx.ForSource(d.space.ID, kind, d.rel)
}

func (a *App) relatedCardItemsForDoc(d *document) []editor.RelatedCardItem {
	list := a.relatedCardsForDoc(d)
	if len(list) == 0 {
		return nil
	}
	out := make([]editor.RelatedCardItem, len(list))
	for i, c := range list {
		out[i] = editor.RelatedCardItem{
			ID:      c.ID,
			SpaceID: c.SpaceID,
			RelPath: c.RelPath,
			Title:   c.Title,
			Kind:    c.Kind,
			Excerpt: c.Excerpt,
			Locator: c.Source.Locator,
			Tags:    c.Tags,
		}
	}
	return out
}

func (a *App) openRelatedCard(item editor.RelatedCardItem) {
	idx := a.ensureCardIndex()
	if c, ok := idx.FindByRel(item.SpaceID, item.RelPath); ok {
		a.openCardModal(c, false)
	}
}

// followCardSourceMove updates cards whose source.path points to a moved or
// renamed file/folder inside sp.
func (a *App) followCardSourceMove(sp *space.Space, from, to string) {
	if sp == nil || sp.IsExternal() || sp.Root == "" || from == to {
		return
	}
	changed := 0
	for _, store := range a.cardSpaceRefs() {
		n, err := store.UpdateSourcePath(sp.ID, from, to)
		changed += n
		if err != nil {
			a.notify("保存知识卡片失败：%v", err)
			break
		}
	}
	if changed > 0 {
		a.cardIdx.invalidateAll()
		a.refreshCards()
	}
}

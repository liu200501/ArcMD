package editor

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A draft belongs to one occurrence, even if other blocks use the same URL.
// Only layout sees the preview. Autosave, clipboard and undo see the document.
type imageSourceDraft struct {
	id         string
	revision   uint64
	initial    string
	source     string
	from, to   int
	indent     int
	lineIndent int
	inImageRow bool
	preview    *document.Block
	invalid    bool
}

func blockInImageRow(doc *document.Document, id string) bool {
	if doc == nil {
		return false
	}
	var walk func([]*document.Block) bool
	walk = func(blocks []*document.Block) bool {
		for _, top := range blocks {
			if top == nil {
				continue
			}
			if top.Kind == "toggle" && walk(top.Children) {
				return true
			}
			if !document.IsImageRow(top) {
				continue
			}
			for _, col := range top.Children {
				for _, child := range col.Children {
					if child != nil && child.ID == id {
						return true
					}
				}
			}
		}
		return false
	}
	return walk(doc.Blocks)
}

func findImageInChildren(docChildren, srcChildren []*document.Block, id string) ([]*document.Block, int) {
	for i, child := range docChildren {
		if child == nil || i >= len(srcChildren) || srcChildren[i] == nil {
			continue
		}
		if child.ID == id {
			return srcChildren, i
		}
		if child.Kind == "toggle" {
			if sibs, idx := findImageInChildren(child.Children, srcChildren[i].Children, id); idx >= 0 {
				return sibs, idx
			}
		} else if child.Kind == "columns" {
			if colIdx, childIdx, ok := findColumnChildPath(child, id); ok {
				if colIdx < len(srcChildren[i].Children) && childIdx < len(srcChildren[i].Children[colIdx].Children) {
					return srcChildren[i].Children[colIdx].Children, childIdx
				}
			}
		}
	}
	return nil, -1
}

func findImageInSourceMap(doc *document.Document, m *MarkdownSourceMap, id string) ([]*document.Block, int) {
	aligned := m.alignBlocks(doc)
	for i, block := range doc.Blocks {
		if block == nil {
			continue
		}
		if block.ID == id {
			if idx := aligned[i]; idx >= 0 {
				return m.doc.Blocks, idx
			}
			return nil, -1
		}
		if block.Kind == "toggle" {
			if idx := aligned[i]; idx >= 0 {
				if sibs, ci := findImageInChildren(block.Children, m.doc.Blocks[idx].Children, id); ci >= 0 {
					return sibs, ci
				}
			}
		}
		if block.Kind == "columns" {
			if colIdx, childIdx, ok := findColumnChildPath(block, id); ok {
				if idx := aligned[i]; idx >= 0 {
					srcCols := m.doc.Blocks[idx]
					if colIdx < len(srcCols.Children) && childIdx < len(srcCols.Children[colIdx].Children) {
						return srcCols.Children[colIdx].Children, childIdx
					}
				}
				return nil, -1
			}
		}
	}
	return nil, -1
}

// A standalone source line inside a toggle or indented wrapper parses without
// the enclosing indentation; allow that enclosing indent while matching every
// other semantic attribute of the picture block.
func sameImageSourceSemantics(b, got *document.Block) bool {
	if got.Indent > b.Indent {
		return false
	}
	want := *b
	want.Indent = got.Indent
	return sameBlockSemantics(&want, got)
}

func parseImageSource(raw string) *document.Block {
	raw = strings.TrimSpace(raw)
	if strings.ContainsAny(raw, "\r\n") || !(strings.HasPrefix(raw, "![") || strings.HasPrefix(raw, "<img ") || strings.HasPrefix(raw, "<p ")) {
		return nil
	}
	doc := ImportMarkdown(raw)
	if len(doc.Blocks) != 1 || !isPictureBlock(doc.Blocks[0]) || !validImportedImageSrc(doc.Blocks[0].URL) || doc.Validate() != nil {
		return nil
	}
	return doc.Blocks[0]
}

// Preserve the author's syntax, including titles and Obsidian size suffixes.
// Several consecutive embeds can share a paragraph span. Count their lines
// within that span instead of finding/replacing a URL across the document.
func (d *imageSourceDraft) locate(doc *document.Document, b *document.Block) {
	md := ExportMarkdown(doc)
	m := BuildMarkdownSourceMap(md)
	siblings, idx := findImageInSourceMap(doc, m, b.ID)
	if idx < 0 {
		return
	}
	sp, ok := m.spanOf(siblings[idx])
	if !ok {
		return
	}
	skip := 0
	for j := idx - 1; j >= 0 && m.blockSpans[siblings[j]] == sp; j-- {
		if isPictureBlock(siblings[j]) {
			skip++
		}
	}
	at := sp[0]
	for line := range strings.SplitAfterSeq(md[sp[0]:sp[1]], "\n") {
		raw := strings.TrimSpace(line)
		if got := parseImageSource(raw); got != nil {
			if skip == 0 {
				if sameImageSourceSemantics(b, got) {
					d.initial, d.source = raw, md
					d.from = at + strings.Index(line, raw)
					d.to = d.from + len(raw)
					d.lineIndent = got.Indent
				}
				return
			}
			skip--
		}
		at += len(line)
	}
}

func imageSourceSelection(raw, url string) (int, int) {
	// addressEdits understands escaped destinations, angle brackets and HTML.
	for _, edit := range addressEdits(raw, nil, map[string]string{url: url}) {
		a, z := edit.from, edit.to
		if z > a && raw[a] == '<' && raw[z-1] == '>' {
			a++
			z--
		}
		return utf8.RuneCountInString(raw[:a]), utf8.RuneCountInString(raw[:z])
	}
	if a := strings.Index(raw, url); a >= 0 {
		start := utf8.RuneCountInString(raw[:a])
		return start, start + utf8.RuneCountInString(url)
	}
	return 0, utf8.RuneCountInString(raw)
}

func (e *Editor) editImageSource(id string) {
	if e.ReadOnly {
		return
	}
	e.UnmarkText()
	leaf, ok := e.LeafByID(id)
	if !ok || !isPictureBlock(leaf.Block) {
		return
	}
	b := leaf.Block
	d := &imageSourceDraft{
		id:         id,
		revision:   e.Revision(),
		initial:    exportImageMarkdown(b, b.Align),
		indent:     b.Indent,
		inImageRow: blockInImageRow(e.Doc, id),
		preview:    b,
	}
	d.locate(e.Doc, b)
	e.clearBlocks()
	e.imageCaptionID = ""
	e.RequestFocus = false
	e.imageSource = d
	e.relayoutImageSource()
}

func (e *Editor) closeImageSource(d *imageSourceDraft, focus bool) {
	if e.imageSource != d {
		return
	}
	e.imageSource = nil
	if focus {
		e.Focus()
	}
	e.relayoutImageSource()
}

// patchSource replaces only this occurrence inside the captured document
// Markdown so sibling embeds (e.g. untouched columns or surrounding blocks)
// keep their original syntax even when the edited image's placement was
// normalized (such as stripping width/align in an image row or preserving
// standalone indentation).
func (d *imageSourceDraft) patchSource(doc *document.Document, b *document.Block, raw string) string {
	if d.source == "" {
		return ""
	}
	var candidates []string
	if strings.HasPrefix(raw, "![") {
		candidates = append(candidates, raw)
	}
	norm := *b
	norm.Indent = d.lineIndent
	if strings.HasPrefix(raw, "![[") && norm.ImageWidth == 0 && norm.ImageHeight == 0 && norm.Align == "" && norm.Indent == 0 &&
		!strings.ContainsAny(norm.URL, "|[]\r\n") && !strings.ContainsAny(norm.Text(), "|[]\r\n") {
		obs := "![[" + norm.URL + "]]"
		if alt := norm.Text(); alt != "" {
			obs = "![[" + norm.URL + "|" + alt + "]]"
		}
		if !slices.Contains(candidates, obs) {
			candidates = append(candidates, obs)
		}
	}
	if canon := exportImageMarkdown(&norm, norm.Align); canon != "" && !slices.Contains(candidates, canon) {
		candidates = append(candidates, canon)
	}
	for _, rep := range candidates {
		md := d.source[:d.from] + rep + d.source[d.to:]
		if sameDocumentSemantics(doc, ImportMarkdown(md)) {
			return md
		}
	}
	return ""
}

func (e *Editor) applyImageSource(d *imageSourceDraft, raw string) {
	if e.imageSource != d {
		return
	}
	l, ok := e.LeafByID(d.id)
	if !ok || e.ReadOnly || d.revision != e.Revision() || !isPictureBlock(l.Block) {
		e.closeImageSource(d, false)
		return
	}
	raw = strings.TrimSpace(raw)
	if raw == d.initial {
		e.closeImageSource(d, true)
		return
	}
	next := parseImageSource(raw)
	if next == nil {
		return
	}
	b := l.Block
	e.closeImageSource(d, true)
	e.Engine.Edit(func() {
		b.URL = next.URL
		if d.inImageRow {
			b.ImageWidth, b.ImageHeight, b.Align = 0, 0, ""
		} else {
			b.ImageWidth, b.ImageHeight, b.Align = next.ImageWidth, next.ImageHeight, next.Align
		}
		if b.Text() != next.Text() {
			n := document.Len(next.Text())
			b.Comments = document.ShiftComments(b.Comments, 0, document.Len(b.Text()), n, n)
			b.MarkdownEscapes = next.MarkdownEscapes
			b.Runs = next.Runs
		}
		if md := d.patchSource(e.Doc, b, raw); md != "" {
			e.Doc.ImportSource = md
		}
		e.Anchor, e.Caret = l.Start, l.Start
	})
	delete(e.cache, d.id)
	delete(e.heightHints, d.id)
	e.sync()
}

// Snap all affected rows together. The caption belongs to the same row as
// the preview while the next paragraph has its own movement animation.
func (e *Editor) relayoutImageSource() {
	e.ready, e.motion.ready = false, false
	e.invalidate()
}

func (d *imageSourceDraft) height() float32 {
	if d.invalid {
		return 62
	}
	return 44
}

// Mount independently of the image's controls. Replacing/loading a preview
// must not remount the field and reset its selection or an IME composition.
func (e *Editor) imageSourceControls() {
	rev := e.mount.revision
	c := ui.Current()
	ui.DynamicOn(func() *imageSourceDraft {
		rev.Get()
		if e.printing {
			return nil
		}
		return e.imageSource
	}, func(d *imageSourceDraft) {
		if d == nil {
			return
		}
		bounds := func() ui.Rect {
			rev.Get()
			if i, ok := e.rowIDs[d.id]; ok {
				r := e.indexedRow(i)
				if r.picture != nil {
					return ui.Rect{X: r.rect.X, Y: r.picture.bounds.Y - d.height(), W: r.rect.W, H: 36}
				}
			}
			return ui.Rect{}
		}
		value := ui.NewSignal(d.initial)
		// Copy follows the input immediately, even while the preview is pending.
		current := ui.NewSignal(d.preview)
		invalidSource := func() bool { return current.Get() == nil }
		apply := func() { e.applyImageSource(d, value.Peek()) }
		cancel := func() { e.closeImageSource(d, true) }
		bar := ui.Row().Key("image-source:"+d.id).Style(style.Position(style.Absolute),
			style.Left(func() float32 { return bounds().X }), style.Top(func() float32 { return bounds().Y }),
			style.Width(func() float32 { return bounds().W }), style.Height(36), style.Align(style.Center), style.Gap(3), style.Padding(3),
			style.Radius(10), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
		editMenuOpen := false
		ui.Effect(func() {
			if !c.PopoverMenuOpen() {
				editMenuOpen = false
			}
		})
		bar.OnPressOutside(func() {
			if editMenuOpen && c.PopoverMenuOpen() {
				return
			}
			e.closeImageSource(d, false)
		})
		bar.Children(func() {
			in := uimenu.BoundTextInputWithMenu(value, func() { editMenuOpen = true })
			in.OnFocus(func(focused bool) {
				if focused {
					editMenuOpen = false
				}
			})
			in.Label(i18n.T("图片源码")).Style(style.Width(0), style.Grow(1), style.MinWidth(0), style.Shrink(1), style.Height(28), style.FontSize(13))
			in.OnSubmit(apply)
			in.OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape && k.Mods == 0 {
					cancel()
					return true
				}
				return false
			})
			var stop func()
			ui.OnCleanup(func() {
				if stop != nil {
					stop()
				}
			})
			in.OnChange(func() {
				if stop != nil {
					stop()
				}
				raw := value.Peek()
				next := parseImageSource(raw)
				if next != nil {
					next.ID = d.id
					next.Indent = d.indent
					if d.inImageRow {
						next.ImageWidth, next.ImageHeight, next.Align = 0, 0, ""
					}
				}
				current.Set(next)
				if invalid := next == nil; invalid != d.invalid {
					d.invalid = invalid
					e.relayoutImageSource()
				}
				if next == nil {
					return
				}
				// Coalesce partial paths before asking the host to fetch a new image.
				stop = c.After(180*time.Millisecond, func() {
					if e.imageSource != d || e.Revision() != d.revision || value.Peek() != raw {
						return
					}
					d.preview = next
					e.relayoutImageSource()
				})
			})
			a, z := imageSourceSelection(d.initial, d.preview.URL)
			in.SetTextSelection(a, z).AutoFocus()
			button := func(key string, icon *ui.SVG, label string, click func()) ui.Element {
				return toolButton("image-source-"+key, icon, label, false).Style(style.Width(26), style.Height(26)).OnClick(click)
			}
			button("copy", iconCopy, i18n.T("复制链接"), func() {
				if b := current.Peek(); b != nil {
					c.WriteClipboard(b.URL)
				}
			}).Disabled(invalidSource).Hidden(func() bool { return bounds().W < 200 })
			button("cancel", iconClose, i18n.T("取消"), cancel).Hidden(func() bool { return bounds().W < 138 })
			button("apply", iconCheck, i18n.T("确定"), apply).Disabled(invalidSource)
			ui.Text(i18n.T("请输入有效的图片引用")).Style(
				style.Position(style.Absolute),
				style.Top(38),
				style.Left(0),
				style.MaxWidth(func() float32 { return max(0, bounds().W-2) }),
				style.MaxLines(1),
				style.FontSize(12),
				style.TextColor(style.Palette.Danger),
				style.Background(style.Palette.Background),
			).Hidden(func() bool { return !invalidSource() })
		})
	})
}

package editor

import (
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
	id       string
	revision uint64
	initial  string
	source   string
	from, to int
	preview  *document.Block
	invalid  bool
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
	for i, block := range doc.Blocks {
		if block.ID != b.ID {
			continue
		}
		md := ExportMarkdown(doc)
		m := BuildMarkdownSourceMap(md)
		idx := m.alignBlocks(doc)[i]
		if idx < 0 {
			return
		}
		sp, ok := m.spanOf(m.doc.Blocks[idx])
		if !ok {
			return
		}
		skip := 0
		for j := idx - 1; j >= 0 && m.blockSpans[m.doc.Blocks[j]] == sp; j-- {
			if isPictureBlock(m.doc.Blocks[j]) {
				skip++
			}
		}
		at := sp[0]
		for line := range strings.SplitAfterSeq(md[sp[0]:sp[1]], "\n") {
			raw := strings.TrimSpace(line)
			if got := parseImageSource(raw); got != nil {
				if skip == 0 {
					if sameBlockSemantics(b, got) {
						d.initial, d.source = raw, md
						d.from = at + strings.Index(line, raw)
						d.to = d.from + len(raw)
					}
					return
				}
				skip--
			}
			at += len(line)
		}
		return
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
	d := &imageSourceDraft{id: id, revision: e.Revision(), initial: exportImageMarkdown(b, b.Align), preview: b}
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
		b.URL, b.ImageWidth, b.ImageHeight = next.URL, next.ImageWidth, next.ImageHeight
		if b.Text() != next.Text() {
			n := document.Len(next.Text())
			b.Comments = document.ShiftComments(b.Comments, 0, document.Len(b.Text()), n, n)
			b.MarkdownEscapes = next.MarkdownEscapes
			b.Runs = next.Runs
		}
		b.Align = next.Align
		if d.source != "" && strings.HasPrefix(raw, "![") {
			// Do not carry arbitrary HTML or a change that swallows adjacent prose
			// into ImportSource. Fall back to the regular serializer in that case.
			md := d.source[:d.from] + raw + d.source[d.to:]
			if sameDocumentSemantics(e.Doc, ImportMarkdown(md)) {
				e.Doc.ImportSource = md
			}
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
		bar.OnPressOutside(func() { e.closeImageSource(d, false) })
		bar.Children(func() {
			in := uimenu.BoundTextInput(value)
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
				current.Set(next)
				if invalid := next == nil; invalid != d.invalid {
					d.invalid = invalid
					e.relayoutImageSource()
				}
				if next == nil {
					return
				}
				next.ID = d.id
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
			ui.Text(i18n.T("请输入有效的图片引用")).Style(style.Position(style.Absolute), style.Top(38), style.Left(0), style.MaxLines(1), style.FontSize(12), style.TextColor(style.Palette.Danger), style.Background(style.Palette.Background)).Hidden(func() bool { return !invalidSource() })
		})
	})
}

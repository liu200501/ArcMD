package editor

// Inline completion beyond [[links]]: ":name" offers emoji by name, as
// GitHub's :shortcodes:, and "@" offers today's, tomorrow's and
// yesterday's dates and documents to link to. Code fences offer the
// code card's languages as the name is typed. A list opens under the
// caret; the arrows step, Enter and Tab pick, Escape closes. Typing the
// closing colon of a shortcode that names one emoji puts the emoji in at
// once.

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/mention"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// EmojiItem is an emoji offered for a :shortcode:, with its shortcode.
type EmojiItem struct {
	Emoji, Name string
}

// completeItem is a row of the list: what it shows and what it puts in
// place of the trigger and what was typed after it.
type completeItem struct {
	icon, label, hint, insert string

	doc WikiItem // the document of a mention
}

// completion is the open list: start is the offset of ':' or '@', or the
// first character after a code fence. typed is the query, and dismissed the
// start Escape closed it at.
type completion struct {
	open      bool
	trigger   rune
	start     int
	typed     string
	index     int
	dismissed int
	items     []completeItem
	reveal    bool
	scroll    scrollPosition
}

// triggerBefore finds a trigger the caret is completing in before (the
// block's text up to the caret): the trigger at a word's start, and what
// follows it without spaces. A shortcode is letters, digits, _, + and -.
func triggerBefore(before string) (trigger rune, at int, typed string, ok bool) {
	for i := len(before); i > 0; {
		r, n := utf8.DecodeLastRuneInString(before[:i])
		i -= n
		if r == ':' || r == '@' {
			typed = before[i+n:]
			if i > 0 {
				prev, _ := utf8.DecodeLastRuneInString(before[:i])
				// An ASCII word before the trigger means an email or a URL,
				// not an emoji or mention; Chinese prose before "@" is fine.
				if prev >= 'a' && prev <= 'z' || prev >= 'A' && prev <= 'Z' || prev >= '0' && prev <= '9' || prev == ':' {
					return 0, 0, "", false
				}
			}
			if r == ':' {
				for _, c := range typed {
					if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '+' || c == '-') {
						return 0, 0, "", false
					}
				}
			}
			return r, i, typed, true
		}
		if unicode.IsSpace(r) || len(before)-i > 40 {
			return 0, 0, "", false
		}
	}
	return 0, 0, "", false
}

// fenceLanguageStart recognizes a paragraph consisting of a fence and
// a nonempty language prefix. The leading spaces and ticks are all ASCII.
func fenceLanguageStart(leaf document.Leaf, text string) int {
	if leaf.Block.Kind != "paragraph" || len(leaf.Block.MarkdownEscapes) != 0 {
		return -1
	}
	rest := strings.TrimLeft(text, " ")
	lead := len(text) - len(rest)
	if lead > 3 || !strings.HasPrefix(rest, "```") || len(rest) == 3 || strings.ContainsAny(rest[3:], " \t\r\n\u2028") {
		return -1
	}
	return lead + 3
}

// watchComplete opens, fills or closes the list for what is typed before
// a collapsed caret.
func (e *Editor) watchComplete(now time.Time, emoji func(string) []EmojiItem, docs func(string) []WikiItem) {
	m := &e.complete
	wasOpen := m.open
	m.open = false
	if !e.focused || e.Anchor != e.Caret || e.mark != nil || e.slashOpen || e.wiki.open || e.ReadOnly {
		return
	}
	leaf := e.Engine.LeafAt(e.Caret)
	if k := leaf.Block.Kind; k == "code" || k == "raw" || k == "math" || e.Engine.CurrentStyle().Code || e.Engine.CurrentStyle().Kbd {
		return
	}
	text := leaf.Block.Text()
	before := text[:document.ByteOffset(text, e.Caret-leaf.Start)]
	// A shortcode closed by its colon becomes its emoji.
	if emoji != nil && strings.HasSuffix(before, ":") {
		if r, at, typed, ok := triggerBefore(before[:len(before)-1]); ok && r == ':' && len(typed) >= 2 {
			for _, it := range emoji(typed) {
				if it.Name == strings.ToLower(typed) {
					start := leaf.Start + document.Len(before[:at])
					e.ReplaceText(&ui.TextInputRange{Start: start, End: e.Caret}, it.Emoji)
					m.items = nil
					return
				}
			}
		}
	}
	trigger, at, typed, ok := triggerBefore(before)
	if !ok && e.Caret == leaf.End {
		if i := fenceLanguageStart(leaf, text); i >= 0 {
			trigger, at, typed, ok = '`', i, text[i:], true
		}
	}
	if m.trigger != trigger && (m.trigger == '`' || trigger == '`') {
		m.dismissed = -1
	}
	if !ok {
		return
	}
	start := leaf.Start + document.Len(before[:at])
	if start == m.dismissed {
		return
	}
	if trigger != m.trigger || typed != m.typed || start != m.start || m.items == nil {
		m.items = nil
		switch trigger {
		case '`':
			matches := matchCodeLanguages(typed, true)
			m.items = make([]completeItem, 0, len(matches))
			for _, l := range matches {
				m.items = append(m.items, completeItem{label: i18n.T(l.label), insert: l.name})
			}
		case ':':
			if emoji != nil && len(typed) >= 2 {
				for _, it := range emoji(typed) {
					m.items = append(m.items, completeItem{icon: it.Emoji, label: ":" + it.Name + ":", insert: it.Emoji})
					if len(m.items) == 8 {
						break
					}
				}
			}
		case '@':
			m.items = mentionDates(now, typed)
			if docs != nil && typed != "" {
				for _, d := range docs(typed) {
					m.items = append(m.items, completeItem{label: d.Name, hint: d.Hint, insert: "[[" + d.LinkTarget() + "]]", doc: d})
					if len(m.items) >= 8 {
						break
					}
				}
			}
		}
		m.index = 0
		m.reveal = true

		m.scroll = scrollPosition{}
	}
	m.trigger, m.start, m.typed, m.open = trigger, start, typed, len(m.items) > 0
	if m.open && !wasOpen {
		m.reveal = true
		m.scroll = scrollPosition{}
	}
	m.index = max(0, min(m.index, len(m.items)-1))
}

// mentionDates are the dates "@" offers, those whose names start with what
// is typed: in Chinese, pinyin initials or English. Today is written to the
// second; tomorrow and yesterday stay plain dates.
func mentionDates(now time.Time, typed string) []completeItem {
	options := mention.Filter(mention.DateOptions(now), typed)
	out := make([]completeItem, 0, len(options))
	for _, option := range options {
		out = append(out, completeItem{icon: "📅", label: option.Label, hint: option.Insert, insert: option.Insert})
	}
	return out
}

// pick puts the item in place of the trigger and what was typed after it.
func (e *Editor) pick(it completeItem, tab bool) bool {
	m := &e.complete
	if m.trigger == '`' {
		// Recheck the range in case input advanced before the next frame.
		leaf := e.Engine.LeafAt(e.Caret)
		text := leaf.Block.Text()
		i := fenceLanguageStart(leaf, text)
		if e.ReadOnly || e.mark != nil || e.Anchor != e.Caret || e.Caret != leaf.End || i < 0 || leaf.Start+i != m.start || text[i:] != m.typed {
			m.open = false
			return false
		}
		// One undo restores the user's prefix, including after a click.
		e.Engine.Edit(func() {
			if it.insert != m.typed {
				e.Engine.ReplaceLiteral(m.start, e.Caret, it.insert)
			}
			if !tab {
				e.Engine.Enter(false)
			}
		})
		e.sync()
		e.reveal, e.vertical = true, false
	} else if it.doc.URL != "" {
		e.insertDocumentLink(m.start, e.Caret, it.doc)
	} else {
		e.ReplaceText(&ui.TextInputRange{Start: m.start, End: e.Caret}, it.insert)
	}
	m.open, m.items, m.typed = false, nil, ""
	m.dismissed = m.start
	return true
}

// completeKeys moves through the list.
func (e *Editor) completeKeys(ev canvasinput.Event) bool {
	m := &e.complete
	if !m.open || e.mark != nil || ev.Mods != 0 {
		return false
	}
	switch ev.Key {
	case ui.KeyEscape:
		m.open, m.dismissed = false, m.start
	case ui.KeyDown:
		if len(m.items) == 0 {
			return false
		}
		m.index = min(len(m.items)-1, m.index+1)
		m.reveal = true
	case ui.KeyUp:
		if len(m.items) == 0 {
			return false
		}
		m.index = max(0, m.index-1)
		m.reveal = true
	case ui.KeyEnter, ui.KeyTab:
		if len(m.items) == 0 {
			return false
		}
		return e.pick(m.items[m.index], ev.Key == ui.KeyTab)
	default:
		return false
	}
	return true
}

// completeMenu is the list under the caret.
func (e *Editor) completeMenu(surface ui.Element) {
	c := ui.Current()
	m := &e.complete
	if !m.open || !e.focused {
		return
	}
	bounds := e.surfaceBounds(surface)
	caret, _, _ := e.BoundsForRange(e.Selection().Range)

	windowW, windowH := c.Size().Peek().Width, c.Size().Peek().Height
	width, rowH, headerH := float32(280), float32(34), float32(34)
	fence := m.trigger == '`'
	if fence {
		width, rowH, headerH = 196, GlassMenuRowHeight, 0
	}
	height := float32(min(len(m.items), 8))*(rowH+2) + 10 + headerH
	anchor := ui.Rect{X: bounds.X + caret.X, Y: bounds.Y + caret.Y, W: caret.W, H: caret.H}
	if fence {
		// Keep the typed prefix visible even in a short window.
		room := max(anchor.Y, windowH-anchor.Y-anchor.H) - 12
		height = min(height, max(rowH+10, room))
	}
	x, y, maxH := placeMenu(anchor, width, height, 4, windowW, windowH)
	listH := max(rowH, min(height, maxH)-headerH)
	title := i18n.T("表情")
	if m.trigger == '@' {
		title = i18n.T("提及日期或文档")
	}
	themedOverlay(func() {
		menu := ui.Column().Key("complete-menu").Style(s.Position(s.Absolute), s.Left(x), s.Top(y), s.Width(width))
		panel, pal := e.glassPopover(menu)
		panel.Children(func() {
			if !fence {
				ui.Text(title).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(pal.muted), s.Padding(8, 12, 5, 12), s.AlignSelf(s.Start))
				ui.Box().Style(s.Height(1), s.Margin(0, 6), s.Background(pal.sep), s.NoShrink(true))
			}
			ui.ScrollView().Key("complete-scroll").Style(s.MaxHeight(listH)).TrackScroll(m.scroll.Track()).Children(func() {
				topAnchor := ui.Box().Key("complete-top").Style(s.Height(0))
				var selectedEl ui.Element
				var hasSelected bool
				ui.Column().Style(s.Padding(4, 6, 6, 6), s.Gap(2)).Children(func() {
					for i, it := range m.items {
						selected := i == m.index
						row := ui.ButtonBase().Key("complete-row:"+it.label+it.hint).Style(s.Height(rowH), s.Padding(0, 10), s.Gap(9), s.Radius(contextRowRadius), s.Cursor(s.CursorPointer), s.Align(s.Center)).KeepFocus().Label(it.label)
						fg, ic, mut := pal.text, pal.muted, pal.muted
						if selected {
							row.Style(s.Background(pal.highlight))
							fg, ic, mut = pal.onHighlight, pal.onHighlight, pal.onHighlightMuted
						} else {
							row.Style(s.Hover(s.Background(pal.hoverBg)))
						}
						hover := hoverSignal(row)
						iconInk := func() s.Color {
							if !selected && hover.Get() {
								return pal.icon
							}
							return ic
						}
						row.Children(func() {
							if it.icon != "" {
								ui.Text(it.icon).Style(s.FontSize(16), s.Width(20), s.NoWrap(true), s.NoShrink(true))
							} else if !fence {
								ui.Box().Style(s.Width(20), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
									ui.Icon(iconLink).Style(s.FontSize(15), s.TextColor(iconInk))
								})
							}
							ui.Text(it.label).Style(s.FontSize(13), s.TextColor(fg), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
							if it.hint != "" {
								ui.Text(it.hint).Style(s.FontSize(11.5), s.TextColor(mut), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
							}
						})
						if selected {
							selectedEl, hasSelected = row, true
						}
						row.OnClick(func() {
							e.pick(it, false)
							e.Focus()
						})
					}
				})
				bottomAnchor := ui.Box().Key("complete-bottom").Style(s.Height(0))
				if m.reveal {
					m.reveal = false
					if len(m.items) > 0 {
						if m.index == 0 {
							topAnchor.ScrollIntoView(ui.ScrollIntoViewOptions{})
						} else if m.index == len(m.items)-1 {
							bottomAnchor.ScrollIntoView(ui.ScrollIntoViewOptions{})
						}
						if hasSelected {
							selectedEl.ScrollIntoView(ui.ScrollIntoViewOptions{})
						}
					}
				}
			})
		})
	})
}

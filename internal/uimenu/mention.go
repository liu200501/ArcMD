package uimenu

import (
	"time"

	"github.com/Ciao1019/ArcMD/internal/mention"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type mentionItem struct {
	label  string
	insert string
}

type mentionState struct {
	Open  bool
	Items []mentionItem
	Index int
	Start int
	End   int
}

// Mention drives the "@" date suggestions of a plain text field: typing "@"
// opens the list of dates below the field, Up/Down step, Enter or Tab picks
// and Escape closes. Call HandleKey at the top of the field's OnTextKey so
// the list sees those keys before the field does.
type Mention struct {
	text      *string
	sel       func() (int, int)
	replace   func(start, end int, insert string)
	state     *ui.Signal[*mentionState]
	dismissed int
	now       func() time.Time
}

// AttachMention wires the "@" date suggestions to el, whose text is *text.
// sel reports the field's rune selection and replace puts insert in place of
// the runes from start to end. The caller keeps the returned Mention to route
// key presses through HandleKey.
func AttachMention(el ui.Element, text *string, sel func() (int, int), replace func(start, end int, insert string)) *Mention {
	m := &Mention{
		text:      text,
		sel:       sel,
		replace:   replace,
		state:     ui.NewSignal[*mentionState](nil),
		dismissed: -1,
		now:       time.Now,
	}
	el.OnChange(func() { m.refresh() })
	ui.Show(func() bool {
		st := m.state.Get()
		return st != nil && st.Open
	}, func() {
		ui.AttachTo(el, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 4, MatchWidth: true}, func(panel ui.Element) {
			panel.Style(Panel()).Children(func() {
				ui.Dynamic(func() {
					st := m.state.Get()
					if st == nil || !st.Open {
						return
					}
					hl := Highlight(ui.Current().Theme().Dark)
					for i, item := range st.Items {
						idx := i
						active := st.Index == idx
						row := ui.ButtonBase().Style(
							s.Direction(s.Horizontal),
							s.Align(s.Center),
							s.Gap(12),
							s.Width(s.Fill),
							s.Height(30),
							s.Padding(0, 8),
							s.Radius(8),
							s.Cursor(s.CursorPointer),
							s.TextColor(s.Palette.Text),
							s.Hover(s.Background(hl.Fill)),
							s.When(func() bool { return active }, s.Background(hl.Fill), s.TextColor(hl.OnFill)),
						).Label(item.label + " " + item.insert).KeepFocus()
						row.Children(func() {
							ui.Text(item.label).Style(s.FontSize(13), s.Grow(1), s.SingleLine(true))
							ui.Text(item.insert).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						})
						row.OnClick(func() { m.choose(idx) })
					}
				})
			})
		})
	})
	return m
}

func (m *Mention) closeState() {
	if st := m.state.Peek(); st != nil && st.Open {
		m.state.Set(nil)
	}
}

// Close dismisses the list until another "@" starts.
func (m *Mention) Close() {
	if st := m.state.Peek(); st != nil && st.Open {
		m.dismissed = st.Start
	}
	m.closeState()
}

func (m *Mention) refresh() {
	if m.text == nil || m.sel == nil {
		return
	}
	runes := []rune(*m.text)
	start, end := m.sel()
	if start != end {
		m.closeState()
		return
	}
	at, typed, ok := mention.Trigger(runes, end)
	if !ok || at == m.dismissed {
		m.closeState()
		return
	}
	options := mention.Filter(mention.DateOptions(m.now()), typed)
	if len(options) == 0 {
		m.closeState()
		return
	}
	prev := m.state.Peek()
	index := 0
	if prev != nil && prev.Open && prev.Start == at {
		index = min(prev.Index, len(options)-1)
	}
	items := make([]mentionItem, len(options))
	for i, option := range options {
		items[i] = mentionItem{label: option.Label, insert: option.Insert}
	}
	m.state.Set(&mentionState{Open: true, Items: items, Index: index, Start: at, End: end})
}

func (m *Mention) choose(index int) {
	st := m.state.Peek()
	if st == nil || !st.Open || index < 0 || index >= len(st.Items) {
		return
	}
	item := st.Items[index]
	m.dismissed = st.Start
	m.state.Set(nil)
	if m.text != nil {
		runes := []rune(*m.text)
		start, end := max(0, min(st.Start, len(runes))), max(0, min(st.End, len(runes)))
		if start <= end {
			*m.text = string(runes[:start]) + item.insert + string(runes[end:])
		}
	}
	if m.replace != nil {
		m.replace(st.Start, st.End, item.insert)
	}
}

// HandleKey lets the open list take the arrow keys, Enter, Tab and Escape.
// It reports whether the key was used.
func (m *Mention) HandleKey(ev ui.TextKey) bool {
	st := m.state.Peek()
	if st == nil || !st.Open || len(st.Items) == 0 {
		return false
	}
	switch {
	case ev.Key == ui.KeyEscape && ev.Mods == 0:
		m.dismissed = st.Start
		m.state.Set(nil)
	case ev.Key == ui.KeyDown && ev.Mods == 0:
		next := *st
		next.Index = (st.Index + 1) % len(st.Items)
		m.state.Set(&next)
	case ev.Key == ui.KeyUp && ev.Mods == 0:
		next := *st
		next.Index = (st.Index + len(st.Items) - 1) % len(st.Items)
		m.state.Set(&next)
	case (ev.Key == ui.KeyEnter || ev.Key == ui.KeyTab) && ev.Mods == 0:
		m.choose(st.Index)
	default:
		return false
	}
	return true
}

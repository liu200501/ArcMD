package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// qaNarrativeRow renders pre-tool text archived on StepDone in a quiet
// secondary style so intermediate explanations stay visible in timeline order.
func (a *App) qaNarrativeRow(turn *qaTurn, index int) {
	if turn == nil || index < 0 || index >= len(turn.narratives) {
		return
	}
	text := strings.TrimSpace(turn.narratives[index].text)
	if text == "" {
		return
	}
	spaceID := ""
	if a != nil && a.state != nil {
		if sp := a.state.ActiveSpace(); sp != nil {
			spaceID = sp.ID
		}
	}
	runs := qaParseInlineRuns(text)
	fade := &qaFade{}
	idx := 0

	ui.Row().Key("narrative").Style(s.Gap(8), s.Padding(1, 2, 1, 2), s.Align(s.Stretch)).Children(func() {
		ui.Box().Key("rail").Style(s.Width(2), s.Radius(1), s.Margin(3, 0, 3, 0), s.Background(s.Palette.Border.Alpha(0.65)), s.NoShrink(true))
		a.qaMarkdownText("text", spaceID, nil, turn, runs, fade, &idx, s.Palette.TextMuted, 13, nil).
			Style(s.LineHeight(1.6), s.Shrink(1), s.MinWidth(0))
	})
}

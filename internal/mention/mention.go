// Package mention builds the dates "@" offers and finds the "@" being typed
// before the caret. The document editor and the plain text fields that edit
// metadata and document names share it, so they offer the same words and
// formats: today is written to the second (yyyy-mm-dd hh-mm-ss), while
// tomorrow and yesterday stay plain dates (yyyy-mm-dd).
package mention

import (
	"strings"
	"time"
	"unicode"

	"github.com/Ciao1019/ArcMD/internal/i18n"
)

// TodayLayout is the format of today's date: to the second, dashes between
// the date and the time.
const TodayLayout = "2006-01-02 15-04-05"

// DayLayout is the format of tomorrow's and yesterday's dates.
const DayLayout = "2006-01-02"

// Option is one date offered for "@": its name, the lower-case words it
// matches, and what picking it puts in the text.
type Option struct {
	Label  string
	Keys   string
	Insert string
}

// DateOptions returns today's, tomorrow's and yesterday's dates for now.
func DateOptions(now time.Time) []Option {
	return []Option{
		{Label: i18n.T("今天"), Keys: "today jt jintian", Insert: now.Format(TodayLayout)},
		{Label: i18n.T("明天"), Keys: "tomorrow mt mingtian", Insert: now.AddDate(0, 0, 1).Format(DayLayout)},
		{Label: i18n.T("昨天"), Keys: "yesterday zt zuotian", Insert: now.AddDate(0, 0, -1).Format(DayLayout)},
	}
}

// Filter keeps the options whose name or key starts with typed, ignoring
// case. An empty typed keeps them all.
func Filter(options []Option, typed string) []Option {
	if typed == "" {
		return options
	}
	typed = strings.ToLower(typed)
	out := make([]Option, 0, len(options))
	for _, option := range options {
		match := strings.HasPrefix(strings.ToLower(option.Label), typed)
		for _, key := range strings.Fields(option.Keys) {
			match = match || strings.HasPrefix(key, typed)
		}
		if match {
			out = append(out, option)
		}
	}
	return out
}

// Trigger finds an "@" the caret is completing in runes[:caret]: the "@" at a
// word's start, and what follows it up to the caret without spaces. It returns
// the "@"'s rune offset and what is typed after it.
func Trigger(runes []rune, caret int) (at int, typed string, ok bool) {
	if caret > len(runes) {
		caret = len(runes)
	}
	for i := caret - 1; i >= 0; i-- {
		r := runes[i]
		if r == '@' {
			if i > 0 {
				prev := runes[i-1]
				// Only an ASCII word keeps "@" from starting a mention (an
				// email address like a@b). Chinese and other letters before
				// "@" are ordinary prose: "标题@", "中文@".
				if prev >= 'a' && prev <= 'z' || prev >= 'A' && prev <= 'Z' || prev >= '0' && prev <= '9' {
					return 0, "", false
				}
			}
			typed = string(runes[i+1 : caret])
			if strings.ContainsAny(typed, " \t\n\r") || len(typed) > 30 {
				return 0, "", false
			}
			return i, typed, true
		}
		if unicode.IsSpace(r) || caret-i > 40 {
			return 0, "", false
		}
	}
	return 0, "", false
}

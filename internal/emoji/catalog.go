// Package emoji supplies the offline catalog shared by ArcMD's icon pickers.
package emoji

import (
	_ "embed"
	"strings"
	"sync"
)

// zh.tsv contains the glyph, Simplified and Traditional names and deduplicated
// keywords from Unicode CLDR 47 common/{annotations,annotationsDerived}/zh{,_Hant}.xml.
// Entries in zh.tsv are matched against Groups with variation selectors
// normalized when generated. See UNICODE-LICENSE.txt.
//
//go:embed zh.tsv
var annotations string

type Entry struct {
	Glyph, English, Simplified, Traditional string
	Group                                   int
	keywords                                string
}

var hints = map[string]string{
	"🎯": "目标 目標 重点 重點", "💡": "灵感 靈感 技巧 提示", "📌": "重点 重點 标记 標記",
	"⚠️": "注意 警告", "✅": "完成 待办 待辦", "❓": "问题 問題", "📚": "学习 學習", "⭐": "重点 重點",
}

// All returns the read-only catalog in category order.
var All = sync.OnceValue(func() []Entry {
	names := make(map[string][]string)
	for line := range strings.SplitSeq(annotations, "\n") {
		if fields := strings.Split(line, "\t"); len(fields) == 4 {
			names[fields[0]] = fields
		}
	}
	var all []Entry
	for i, g := range Groups {
		for line := range strings.SplitSeq(g.Lines, "\n") {
			glyph, name, ok := strings.Cut(line, " ")
			if !ok {
				continue
			}
			e := Entry{Glyph: glyph, English: name, Group: i}
			if f := names[glyph]; f != nil {
				e.Simplified, e.Traditional, e.keywords = f[1], f[2], f[3]
			}
			e.keywords = strings.ToLower(strings.Join([]string{name, e.Simplified, e.Traditional, e.keywords, hints[glyph]}, " "))
			all = append(all, e)
		}
	}
	return all
})

// Search ranks exact names and glyphs above keyword matches.
func Search(query string) []*Entry {
	q := strings.ToLower(strings.TrimSpace(query))
	terms := strings.Fields(q)
	var exact, other []*Entry
	all := All()
	for i := range all {
		e := &all[i]
		if e.Glyph == q || strings.TrimSuffix(e.Glyph, "️") == q || strings.EqualFold(e.English, q) || e.Simplified == q || e.Traditional == q {
			exact = append(exact, e)
			continue
		}
		match := true
		for _, term := range terms {
			if !strings.Contains(e.keywords, term) {
				match = false
				break
			}
		}
		if match {
			other = append(other, e)
		}
	}
	return append(exact, other...)
}

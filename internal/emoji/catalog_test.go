package emoji

import "testing"

func TestCatalog(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range All() {
		if seen[e.Glyph] || len(e.Glyph) > 32 || e.Simplified == "" || e.Traditional == "" {
			t.Errorf("invalid entry: %+v", e)
		}
		seen[e.Glyph] = true
	}
	for q, want := range map[string]string{
		"火箭": "🚀", "ROCKET": "🚀", "燈泡": "💡", "目标": "🎯",
		"🚀": "🚀", "⚠": "⚠️", "👩‍🚀": "👩‍🚀",
		"ok hand": "👌", "OK HAND": "👌", "zzz": "💤", "ZZZ": "💤", "t-rex": "🦖", "santa": "🎅",
	} {
		matches := Search(q)
		if len(matches) == 0 || matches[0].Glyph != want {
			t.Errorf("search %s: %v", q, matches)
		}
	}
}

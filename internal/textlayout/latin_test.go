package textlayout

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSplitLatinSegments(t *testing.T) {
	type piece struct {
		text  string
		latin bool
	}
	split := func(s string) []piece {
		segs := SplitLatinSegments(s)
		out := make([]piece, len(segs))
		for i, seg := range segs {
			out[i] = piece{text: s[seg.Start:seg.End], latin: seg.Latin}
		}
		return out
	}

	cases := []struct {
		name string
		in   string
		want []piece
	}{
		{
			name: "pure cjk",
			in:   "测试正文字体显示",
			want: []piece{{"测试正文字体显示", false}},
		},
		{
			name: "cjk with spaces stays single body run",
			in:   "测试 正文 字体",
			want: []piece{{"测试 正文 字体", false}},
		},
		{
			name: "pure latin with spaces and punctuation",
			in:   "Quiet words, written slowly.",
			want: []piece{{"Quiet words, written slowly.", true}},
		},
		{
			name: "settings appearance sample",
			in:   "写作可以很简单。打开一页，记下此刻的想法，让文字慢慢成为自己的形状。Quiet words, written slowly.",
			want: []piece{
				{"写作可以很简单。打开一页，记下此刻的想法，让文字慢慢成为自己的形状。", false},
				{"Quiet words, written slowly.", true},
			},
		},
		{
			name: "symmetric boundary spaces around inline english",
			in:   "中文 English words 中文",
			want: []piece{
				{"中文 ", false},
				{"English words", true},
				{" 中文", false},
			},
		},
		{
			name: "digits and ascii punctuation inside cjk",
			in:   "版本 v1.2.3（2026-12-18）发布了 100% 兼容的 API。",
			want: []piece{
				{"版本 ", false},
				{"v1.2.3", true},
				{"（", false},
				{"2026-12-18", true},
				{"）发布了 ", false},
				{"100%", true},
				{" 兼容的 ", false},
				{"API", true},
				{"。", false},
			},
		},
		{
			name: "fullwidth latin and chinese punctuation stay on body font",
			in:   "全角ＡＢＣ１２３《达·芬奇》“测试”——完成…",
			want: []piece{{"全角ＡＢＣ１２３《达·芬奇》“测试”——完成…", false}},
		},
		{
			name: "accented latin and combining mark stay attached",
			in:   "café e\u0301 中文",
			want: []piece{
				{"café e\u0301", true},
				{" 中文", false},
			},
		},
		{
			name: "keycap emoji stays on body font",
			in:   "步骤 1\uFE0F\u20E3 完成",
			want: []piece{{"步骤 1\uFE0F\u20E3 完成", false}},
		},
		{
			name: "line breaks isolate leading space context",
			in:   "English\n  中文",
			want: []piece{
				{"English", true},
				{"\n  中文", false},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := split(tc.in)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("SplitLatinSegments(%q)\n got: %#v\nwant: %#v", tc.in, got, tc.want)
			}
		})
	}
}

func TestSplitLatinSpansPreservesExplicitFontsAndPaddedBadges(t *testing.T) {
	const latin = `"Maple Mono NF CN", "KaiTi", system-ui`
	codeStyle := style.Of(style.Font("monospace"), style.Background(style.RGB(240, 240, 240)))
	kbdStyle := style.Of(style.Font("system-ui"))
	hlStyle := style.Of(style.Background(style.RGB(255, 245, 150)), style.Radius(2))
	tagStyle := style.Of(style.PaddingLeft(6), style.PaddingRight(6), style.Radius(5), style.Background(style.RGB(230, 240, 255)))

	in := []ui.Span{
		{Text: "中文 English"},
		{Text: "code123", Style: codeStyle},
		{Text: "Ctrl+K", Style: kbdStyle},
		{Text: "高亮中文 Highlight", Style: hlStyle},
		{Text: "#前端React", Style: tagStyle},
		{Text: "#React", Style: tagStyle},
		{Text: "\ufffc", ObjectWidth: 16, ObjectHeight: 16},
	}

	got := SplitLatinSpans(in, latin)
	type check struct {
		text  string
		font  string
		hasBg bool
	}
	want := []check{
		{text: "中文 ", font: ""},
		{text: "English", font: latin},
		{text: "code123", font: "monospace", hasBg: true},
		{text: "Ctrl+K", font: "system-ui"},
		{text: "高亮中文 ", font: "", hasBg: true},
		{text: "Highlight", font: latin, hasBg: true},
		{text: "#前端React", font: "", hasBg: true},
		{text: "#React", font: latin, hasBg: true},
		{text: "\ufffc", font: ""},
	}
	if len(got) != len(want) {
		t.Fatalf("span count = %d, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		res := style.Resolve(got[i].Style)
		if got[i].Text != w.text || res.Font() != w.font || res.Background().IsSet() != w.hasBg {
			t.Fatalf("span[%d] = (text=%q font=%q bg=%v), want (text=%q font=%q bg=%v)",
				i, got[i].Text, res.Font(), res.Background().IsSet(), w.text, w.font, w.hasBg)
		}
	}

	// Ensure mixed highlighted spans shape and render cleanly with merged hugs.
	hlOnly := SplitLatinSpans([]ui.Span{{Text: "高亮中文 Highlight 结束", Style: hlStyle}}, latin)
	l := ShapeRichText(hlOnly, style.Of(style.Font("system-ui"), style.FontSize(16)), 0)
	if len(l.Lines()) == 0 {
		t.Fatal("expected shaped lines for mixed highlight spans")
	}
	l.initBackgrounds()
	if !l.bgReady || !l.bgHugs {
		t.Fatalf("expected hugging highlight background: ready=%v hugs=%v", l.bgReady, l.bgHugs)
	}
}

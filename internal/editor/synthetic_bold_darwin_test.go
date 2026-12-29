package editor

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

func TestSyntheticBoldToggle(t *testing.T) {
	const family = "ArcMDRegularOnlyProbe"
	if err := ui.RegisterFont(goregular.TTF, family); err != nil {
		t.Fatal(err)
	}
	e, tt := newTester("ArcMD")
	changeOptions(e, func(o *Options) { o.FontFamily = family })
	tt.Frame()
	normal := bytes.Clone(tt.Image().Pix)
	focus(e, tt)
	e.SetSelection(0, 5)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyB)
	tt.Frame()
	md := ExportMarkdown(e.Doc)
	if !e.Doc.Blocks[0].Runs[0].Style.Bold {
		t.Fatal("missing bold mark")
	}
	render := func(markdown string) []byte {
		ed, view := newTester(markdown)
		changeOptions(ed, func(o *Options) { o.FontFamily = family })
		view.Frame()
		return view.Image().Pix
	}
	if bytes.Equal(normal, render(md)) {
		t.Fatal("bold rendered like regular")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if !bytes.Equal(normal, render(ExportMarkdown(e.Doc))) {
		t.Fatal("undo did not restore regular text")
	}
}

func TestSyntheticBoldFontRevision(t *testing.T) {
	// Registered faces persist across test runs in the same process.
	family := fmt.Sprintf("ArcMDRevision%p", t)
	if err := ui.RegisterFont(goregular.TTF, family); err != nil {
		t.Fatal(err)
	}
	e, tt := newTester("**ArcMD**")
	md := ExportMarkdown(e.Doc)
	changeOptions(e, func(o *Options) { o.FontFamily = family })
	tt.Frame()
	k := boldProbe{family, 600, false, "A"}
	if !e.boldFaces[k] {
		t.Fatal("expected a cached regular-only face")
	}
	before := bytes.Clone(tt.Image().Pix)
	if err := ui.RegisterFont(gobold.TTF, family); err != nil {
		t.Fatal(err)
	}
	changeOptions(e, func(o *Options) { o.FontRevision++ })
	tt.Frame()
	if same, ok := e.boldFaces[k]; !ok || same {
		t.Fatal("expected a fresh native bold face")
	}
	if bytes.Equal(before, tt.Image().Pix) {
		t.Fatal("stale rendering after registering bold")
	}
	if md != ExportMarkdown(e.Doc) {
		t.Fatal("font switch changed Markdown")
	}
	sp := ui.Span{Text: "ArcMD", Style: style.FontWeight(600)}
	got := e.appendBoldSpan(nil, sp, textlayout.Font{Family: family, Size: 16}, ui.LightTheme().Text)
	if len(got) != 1 || got[0].Style != sp.Style {
		t.Fatal("native bold received synthetic effects")
	}
}

func TestSyntheticBoldMixedScripts(t *testing.T) {
	// Supply independent face matches so the test needs no installed CJK fonts.
	for _, tc := range []struct {
		name       string
		han, latin bool
	}{
		{"Han", true, false}, {"Latin", false, true}, {"both", true, true}, {"neither", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := New("")
			e.latinFontFamily = "Latin"
			e.boldFaces = map[boldProbe]bool{
				{"Body", 600, false, "永"}:  tc.han,
				{"Latin", 600, false, "A"}: tc.latin,
			}
			sp := ui.Span{Text: "文字ArcMD123", Style: style.FontWeight(600)}
			got := e.appendBoldSpan(nil, sp, textlayout.Font{Family: "Body", Size: 16}, ui.LightTheme().Text)
			if tc.han == tc.latin {
				if len(got) != 1 || got[0].Text != sp.Text || (got[0].Style != sp.Style) != tc.han {
					t.Fatal("uniform styling should keep the span intact")
				}
				return
			}
			if len(got) != 2 || got[0].Text != "文字" || got[1].Text != "ArcMD123" {
				t.Fatalf("unexpected script split: %+v", got)
			}
			if (got[0].Style != sp.Style) != tc.han || (got[1].Style != sp.Style) != tc.latin {
				t.Fatal("applied synthetic bold to the wrong script")
			}
		})
	}
}

func TestSyntheticBoldWeightAndColor(t *testing.T) {
	e := New("")
	e.boldFaces = map[boldProbe]bool{{"Body", 700, false, "永"}: true, {"Body", 500, false, "永"}: true}
	red := style.RGB(200, 20, 24)
	for _, tc := range []struct {
		text         string
		weight, base int
		paint        bool
	}{
		{"", 700, 400, false}, {"文字", 500, 400, false}, {"文字", 700, 700, false}, {"文字", 700, 400, true},
	} {
		sp := ui.Span{Text: tc.text, Style: style.Of(style.FontWeight(style.Weight(tc.weight)), style.TextColor(red), style.FontSize(14))}
		got := e.appendBoldSpan(nil, sp, textlayout.Font{Family: "Body", Size: 16, Weight: tc.base}, ui.LightTheme().Text)
		if len(got) != 1 || got[0].Text != sp.Text || style.Resolve(got[0].Style).TextColor() != red || (got[0].Style != sp.Style) != tc.paint {
			t.Errorf("unexpected styling for %+v", tc)
		}
	}
}

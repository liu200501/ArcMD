package app

import (
	"image/color"
	"math"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/mermaid"
	s "github.com/egoist/mygo/style"
)

// The paper follows the system appearance, back and forth, in the editor
// and the Markdown preview alike.
func TestPaperFollowsSystemAppearance(t *testing.T) {
	a, tt := newTestApp(t)
	for _, dark := range []bool{false, true, false} {
		tt.SetDark(dark)
		tt.Frame()
		tt.Frame()
		if a.docTheme.Dark != dark {
			t.Fatal("test did not apply the system appearance")
		}
		for _, source := range []bool{false, true} {
			a.doc.source = source
			a.modelChanged()
			tt.Frame()
			label := "文档"
			if source {
				label = "Markdown 源码编辑器"
			}
			surface, ok := tt.AccessNamed(label)
			bounds := surface.Bounds
			if !ok {
				t.Fatal("writing surface missing")
			}
			pixel := color.NRGBAModel.Convert(tt.Image().At(int(bounds.X+bounds.W-20), int(bounds.Y+bounds.H-20))).(color.NRGBA)
			want := documentTheme(dark).Background
			if pixel.R != want.R || pixel.G != want.G || pixel.B != want.B {
				t.Fatalf("dark=%v source=%v paper=%v, want %v", dark, source, pixel, want)
			}
		}
	}
	if theme := documentTheme(false); theme.Dark || theme.Text != s.Hex("#1F2329") {
		t.Fatal("light paper did not use the light text palette")
	}
	if theme := documentTheme(true); !theme.Dark || theme.Background != s.Hex("#1F2023") {
		t.Fatal("dark paper did not use the dark palette")
	}
}

// Every color a document keeps by name has a color on dark paper too, so
// nothing falls back to the theme's generic one there.
func TestDarkPageKeepsNamedColors(t *testing.T) {
	light, dark := pageStyle(false), pageStyle(true)
	for name, m := range map[string][2]map[string]s.Color{
		"text colors": {light.TextColors, dark.TextColors},
		"highlights":  {light.Highlights, dark.Highlights},
		"cell fills":  {light.CellFills, dark.CellFills},
		"tints":       {light.Tints, dark.Tints},
	} {
		for k := range m[0] {
			if _, ok := m[1][k]; !ok {
				t.Errorf("%s: %q missing on dark paper", name, k)
			}
		}
	}
	for k := range light.Callouts {
		if _, ok := dark.Callouts[k]; !ok {
			t.Errorf("callout %q missing on dark paper", k)
		}
	}
}

func TestDiagramSolidToneWhiteContrast(t *testing.T) {
	relLum := func(c s.Color) float64 {
		ch := func(v uint8) float64 {
			f := float64(v) / 255
			if f <= 0.03928 {
				return f / 12.92
			}
			return math.Pow((f+0.055)/1.055, 2.4)
		}
		return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
	}
	for _, dark := range []bool{false, true} {
		pg := pageStyle(dark)
		if len(pg.Diagram.Tones) != mermaid.FlowTones {
			t.Fatalf("dark=%v len(Diagram.Tones)=%d, want %d", dark, len(pg.Diagram.Tones), mermaid.FlowTones)
		}
		for i, tone := range pg.Diagram.Tones {
			ratio := (1.0 + 0.05) / (relLum(tone.Solid) + 0.05)
			if ratio < 4.5 {
				t.Errorf("dark=%v Diagram.Tones[%d].Solid (%#02x%02x%02x) contrast vs white = %.2f:1, want >= 4.5:1",
					dark, i, tone.Solid.R, tone.Solid.G, tone.Solid.B, ratio)
			}
		}
	}
}

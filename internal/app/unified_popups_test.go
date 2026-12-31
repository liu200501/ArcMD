package app

import (
	"image"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/space"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// near reports whether two colors differ by at most tol in every channel.
func near(a, b s.Color, tol int) bool {
	d := func(x, y uint8) bool { return int(x)-int(y) <= tol && int(y)-int(x) <= tol }
	return d(a.R, b.R) && d(a.G, b.G) && d(a.B, b.B)
}

func pixelAt(img image.Image, x, y float32) s.Color {
	r, g, b, a := img.At(int(x), int(y)).RGBA()

	return s.RGBA(uint8(r>>8), uint8(g>>8), uint8(b>>8), float32(a)/65535)
}

// neutral reports whether c is close to an achromatic gray within tol.
func neutral(c s.Color, tol int) bool {
	diff := func(a, b uint8) bool { return int(a)-int(b) <= tol && int(b)-int(a) <= tol }
	return diff(c.R, c.G) && diff(c.G, c.B) && diff(c.R, c.B)
}

// Menus use a fixed light/dark neutral gray highlight instead of following the
// space's accent color, while primary dialog buttons still use the space accent.
func TestMenusUseNeutralHighlightAndDialogsShareSpaceAccent(t *testing.T) {
	themes := []space.Theme{
		{Colors: []string{"#7FA287"}, Appearance: space.AppearanceAuto, Intensity: 0.6},
		{Colors: []string{"#9E4755"}, Appearance: space.AppearanceAuto, Intensity: 0.6},
	}
	for _, dark := range []bool{false, true} {
		sampleForTheme := func(th space.Theme) (map[string]s.Color, s.Color) {
			a, tt := newTestApp(t)
			a.state.ActiveSpace().SetTheme(th)
			a.modelChanged()
			tt.Resize(1120, 760)
			tt.SetDark(dark)
			settle(tt)
			spaceAccent := accentFill(a.look)

			highlight := func(open func() error, row string) s.Color {
				t.Helper()
				if err := open(); err != nil {
					t.Fatal(err)
				}
				settle(tt)
				r, ok := tt.Find(row)
				if !ok {
					t.Fatalf("dark=%v: missing row %q", dark, row)
				}
				tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
				settle(tt)
				// Sample the row's own highlight just inside its right end,
				// clear of its icon, label and shortcut.
				r, _ = tt.Find(row)
				got := pixelAt(tt.Image(), r.X+r.W-4, r.Y+r.H/2)
				tt.Key(0, ui.KeyEscape)
				settle(tt)
				return got
			}
			got := make(map[string]s.Color)
			for _, tc := range []struct {
				name, row string
				open      func() error
			}{
				{"format menu", "段落", func() error { return tt.Click("格式") }},
				{"more menu", "打印…", func() error { return tt.Click("更多") }},
				{"sidebar menu", "重命名…", func() error { return tt.RightClick("Ideas") }},
				{"space menu", "排序方式", func() error {
					if r, ok := tt.Find("空间菜单"); ok {
						tt.MoveTo(r.Center())
						settle(tt)
					}
					return tt.Click("空间菜单")
				}},
				{"whiteboard menu", "重置缩放", func() error {
					a.newWhiteboard("")
					a.renaming = ""
					settle(tt)
					return tt.RightClick("手绘白板")
				}},
			} {
				col := highlight(tc.open, tc.row)
				if near(col, spaceAccent, 24) {
					t.Errorf("dark=%v: %s highlight = %v, should not follow space accent %v", dark, tc.name, col, spaceAccent)
				}
				got[tc.name] = col
			}

			a.openCustomToolbar()
			settle(tt)
			done, ok := tt.Find("完成")
			if !ok {
				t.Fatalf("dark=%v: custom toolbar has no 完成 button", dark)
			}
			// The primary face runs from the accent lightened at its top to the
			// accent at its foot.
			if btnCol := pixelAt(tt.Image(), done.X+4, done.Y+done.H-4); !near(btnCol, spaceAccent, 14) {
				t.Errorf("dark=%v: 完成 button = %v, want the space's accent %v", dark, btnCol, spaceAccent)
			}
			return got, spaceAccent
		}

		first, _ := sampleForTheme(themes[0])
		second, _ := sampleForTheme(themes[1])
		for _, name := range []string{"format menu", "more menu", "whiteboard menu"} {
			if !neutral(first[name], 8) {
				t.Errorf("dark=%v: %s highlight = %v, want neutral gray", dark, name, first[name])
			}
			if !near(first[name], second[name], 6) {
				t.Errorf("dark=%v: %s highlight changed across space themes: %v vs %v", dark, name, first[name], second[name])
			}
		}
	}
}

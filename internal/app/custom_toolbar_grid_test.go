package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/egoist/mygo/ui"
)

func TestToolbarParagraphGrid(t *testing.T) {
	for _, tc := range []struct {
		name, language string
		width          float32
	}{
		{"standard", "zh-Hans", 940},
		{"four-columns", "zh-Hans", 616},
		{"three-columns", "zh-Hans", 615},
		{"two-columns", "zh-Hans", 539},
		{"compact", "zh-Hans", 540},
		{"traditional", "zh-Hant", 940},
		{"english", "en", 940},
		{"compact-en", "en", 540},
		{"below-three-en", "en", 599},
		{"three-en", "en", 600},
		{"narrow", "en", 420},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer i18n.SetLanguage(i18n.Language())
			a, tt := newTestApp(t)
			a.prefs.Language = tc.language
			a.applyLanguage()
			tt.SetLocale(tc.language)
			tt.Resize(tc.width, 760)
			a.setToolbarItems(nil)
			a.openCustomToolbar()
			settle(tt)
			clickToolbarPicker(t, tt, i18n.T("排版"))
			tt.Scroll(toolbarToolBox(t, tt, i18n.T("粗体")).Center(), 0, 850)
			settle(tt)
			labels := []string{"无序列表", "有序列表", "折叠块", "标题编号", "多级列表编号"}
			ref := toolbarToolBox(t, tt, i18n.T(labels[0]))
			if tc.language == "en" {
				first := toolbarToolBox(t, tt, i18n.T("任务列表"))
				third := toolbarToolBox(t, tt, i18n.T("有序列表"))
				if (first.Y == third.Y) != (tc.width >= 600) {
					t.Fatalf("unexpected English column count at width %v", tc.width)
				}
			}
			if tc.language == "zh-Hans" {
				cols := 2
				if tc.width >= 616 {
					cols = 4
				} else if tc.width >= 540 {
					cols = 3
				}
				first := toolbarToolBox(t, tt, "任务列表")
				for i, label := range []string{"无序列表", "有序列表", "引用", "折叠块"} {
					if (toolbarToolBox(t, tt, label).Y == first.Y) != (i+1 < cols) {
						t.Fatalf("expected %d columns at width %v", cols, tc.width)
					}
				}
				if ref.H != 34 {
					t.Fatalf("unexpected tile height %v", ref.H)
				}
			}
			for _, state := range []string{"empty", "added"} {
				if state == "added" {
					for _, label := range labels {
						clickToolbarPicker(t, tt, i18n.T(label))
					}
				}
				tt.MoveTo(ui.Point{X: 1, Y: 1})
				settle(tt)
				for _, label := range labels {
					if tt.Checked(i18n.T(label)) != (state == "added") {
						t.Fatalf("%s: unexpected selection for %q", state, label)
					}
					box := toolbarToolBox(t, tt, i18n.T(label))
					if box.W != ref.W || box.H != ref.H {
						t.Errorf("%s %s: got %v, want same size as %v", state, label, box, ref)
					}
				}
				if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
					savePNG(t, filepath.Join(dir, "toolbar-grid-"+tc.name+"-"+state+".png"), tt)
				}
			}
		})
	}
}

func TestToolbarTileSpacing(t *testing.T) {
	for _, tc := range []struct {
		name  string
		width float32
	}{{"standard", 940}, {"narrow", 480}} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.Resize(tc.width, 760)
			a.openCustomToolbar()
			settle(tt)
			shot := func(name string) {
				if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
					savePNG(t, filepath.Join(dir, "tile-"+tc.name+"-"+name+".png"), tt)
				}
			}
			for _, item := range []struct{ category, label string }{{"文档", "只读模式"}, {"视图", "思维导图"}, {"插入", "手绘白板"}} {
				clickToolbarPicker(t, tt, item.category)
				if r := toolbarToolBox(t, tt, item.label); r.H != 34 {
					t.Errorf("%s wrapped: %v", item.label, r)
				}
				shot(item.category)
			}
			const name = "代码块"
			tile := toolbarToolBox(t, tt, name)
			tt.MoveTo(tile.Center())
			tt.Advance(260 * time.Millisecond)
			shot("grip")
			clickToolbarPicker(t, tt, name)
			tt.MoveTo(ui.Point{X: 15, Y: 100})
			settle(tt)
			shot("added")
			if tc.name == "narrow" {
				tt.Scroll(tile.Center(), 0, 850)
				settle(tt)
				shot("bottom")
				tt.Scroll(toolbarToolBox(t, tt, "手绘白板").Center(), 0, -850)
				settle(tt)
			}
			if got := toolbarToolBox(t, tt, name); got != tile || !tt.Checked(name) {
				t.Fatalf("tile moved or failed to toggle: %v -> %v", tile, got)
			}
		})
	}
}

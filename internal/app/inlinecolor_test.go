package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/egoist/mygo/ui"
)

func TestInlineColorLegacyFileVersion(t *testing.T) {
	a, tt := newTestApp(t)
	const old = `{"format":"arcmd","version":15,"blocks":[{"id":"p","kind":"paragraph","runs":[{"text":"hello"}]}]}`
	writePage(t, a, "Legacy.arcmd", old)
	a.open("Legacy.arcmd")
	caretAtEnd(a, tt)
	tt.Type("!")
	save := func(wantVersion, background string) {
		t.Helper()
		if err := a.doc.save(); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(root(a), "Legacy.arcmd"))
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := model.Decode(string(data))
		if err != nil || !strings.Contains(string(data), `"version": `+wantVersion) || decoded.PlainText() != "hello!" ||
			decoded.Blocks[0].Runs[0].Style.Background != background {
			t.Fatalf("saved document should use version %s and background %q: %s, %v", wantVersion, background, data, err)
		}
	}
	save("15", "")
	ed := a.doc.ed
	ed.SetSelection(0, ed.Len())
	ed.ApplyColorPreset(0)
	save("16", "light-yellow")
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	save("15", "")
}

func TestInlineColorSwatchDoesNotToggleHighlighter(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	ed := a.doc.ed
	ed.Focus()
	ed.SetSelection(0, 7)
	tt.Frame()
	for _, label := range []string{"文字颜色", "背景色：浅黄", "文字颜色", "背景色：浅蓝"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
		tt.Frame()
		if a.toolbarItemActive(a.doc, "highlight") {
			t.Fatal("背景色激活了高亮笔", label)
		}
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyY)
	if !a.toolbarItemActive(a.doc, "highlight") {
		t.Fatal("高亮快捷键未生效")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyY)
	if a.toolbarItemActive(a.doc, "highlight") || ed.CurrentStyle().Background != "light-blue" {
		t.Fatal("关闭高亮笔未保留蓝色背景", ed.CurrentStyle())
	}
}

func TestInlineColorPreviewWhileEditingSnapshot(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	ed := a.doc.ed
	ed.Focus()
	ed.SetSelection(0, 7)
	tt.Frame()
	for _, label := range []string{"文字颜色", "编辑配色", "背景色：深橙", "字色：绿色"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
		tt.Frame()
	}
	for _, label := range []string{"背景色：保持原样", "字色：保持原样"} {
		if _, ok := tt.AccessNamed(label); ok {
			t.Errorf("编辑配色仍显示 %s", label)
		}
	}
	for _, label := range []string{"背景色：深橙", "字色：绿色"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatal("找不到色块", label)
		}
		tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		settle(tt)
		if _, shown := tt.AccessByRole(ui.RoleTooltip, ""); shown {
			t.Errorf("悬停色块仍显示提示 %s", label)
		}
	}
	if tt.HasText("Aa") {
		t.Error("配色预览仍然显示大小写组合")
	}
	for _, label := range []string{"常用配色 1", "常用配色 2", "常用配色 3", "常用配色 4"} {
		if info, ok := tt.AccessNamed(label); !ok || info.Disabled {
			t.Errorf("修改后预设被禁用：%s", label)
		}
	}
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		settle(tt)
		savePNG(t, filepath.Join(dir, "inline-color-edit.png"), tt)
	}
	for _, label := range []string{"常用配色 2", "字色：蓝色", "常用配色 1", "保存"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
		tt.Frame()
	}
	first, second := a.prefs.InlineColorPresets[1], a.prefs.InlineColorPresets[2]
	if first.Color == nil || *first.Color != "green" || first.Background == nil || *first.Background != "orange" || second.Color == nil || *second.Color != "blue" {
		t.Fatal("切换预设丢失草稿", first, second)
	}
}

func TestInlineColorPresetsAndShortcuts(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	ed := a.doc.ed
	ed.Focus()
	ed.SetSelection(0, 7)
	v := ed.Version()
	tt.Frame()
	for _, label := range []string{"更多格式", "文字", "文字颜色", "编辑配色", "字色：蓝色", "背景色：浅绿", "保存"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
		tt.Frame()
	}
	if ed.Version() != v {
		t.Fatal("编辑常用配色改动了正文")
	}
	stored, err := a.prefStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := stored.InlineColorPresets[1]
	if p.Color == nil || *p.Color != "blue" || p.Background == nil || *p.Background != "light-green" {
		t.Fatal("未保存预设", p)
	}
	tt.Key(0, ui.KeyEscape)
	combo := editor.Combo{Mods: ui.Cmd | ui.Alt, Key: ui.KeyBackslash}
	if !a.rebind("inline-color-1", &combo) {
		t.Fatal("改绑预设失败")
	}
	tt.Frame()
	tt.Key(combo.Mods, combo.Key)
	tt.Frame()
	if st := ed.CurrentStyle(); st.Color != "blue" || st.Background != "light-green" {
		t.Fatal("改绑未生效", st)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if st := ed.CurrentStyle(); st.Color != "" || st.Background != "" {
		t.Fatal("组合颜色没有同时撤销", st)
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("常用配色 1")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if st := ed.CurrentStyle(); st.Color != "blue" || st.Background != "light-green" {
		t.Fatal("命令栏应用失败", st)
	}
	a.setToolbarItems([]string{"inline-color"})
	tt.Frame()
	a.runToolbarItem(a.doc, "inline-color")
	tt.Frame()
	for _, label := range []string{"编辑配色", "恢复默认", "保存"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
		tt.Frame()
	}
	if len(a.prefs.InlineColorPresets) != 0 {
		t.Fatal("恢复默认后仍有覆盖")
	}
}

func TestInlineColorCustomSnapshot(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	ed := a.doc.ed
	ed.Focus()
	ed.SetSelection(0, 7)
	tt.Frame()
	before := ed.Version()
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	snap := func(name string) {
		settle(tt)
		if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
			savePNG(t, filepath.Join(dir, name+".png"), tt)
		}
	}
	click("文字颜色")
	click("编辑配色")
	click("常用配色 2")
	click("自定义字色")
	snap("inline-picker")
	input := func(label, value string) {
		t.Helper()
		click(label)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(value)
		tt.Frame()
	}
	input("HEX", "#7A0D00")
	snap("inline-hex")
	click("完成")
	click("自定义背景色")
	input("HEX", "#FFCC99")
	input("不透明度 (%)", "47")
	snap("inline-alpha")
	click("保存")
	if ed.Version() != before {
		t.Fatal("editing presets changed the document")
	}
	stored, err := a.prefStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	preset := stored.InlineColorPresets[2]
	if preset.Color == nil || *preset.Color != "#7A0D00" || preset.Background == nil || *preset.Background != "#FFCC9978" {
		t.Fatalf("incorrect saved colors: %v", stored.InlineColorPresets)
	}
	click("常用配色 2")
	if st := ed.CurrentStyle(); st.Color != "#7A0D00" || st.Background != "#FFCC9978" {
		t.Fatal(st)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if ed.CurrentStyle().Color != "" {
		t.Fatal("undo did not restore the text")
	}
}

func TestInlineColorNarrowDarkSnapshot(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.ActiveSpace().SetTheme(space.Theme{Colors: []string{"#7394B5"}, Appearance: space.AppearanceDark, Intensity: .6})
	tt.SetDark(true)
	tt.Resize(480, 660)
	settle(tt)
	ed := a.doc.ed
	ed.Focus()
	ed.SetSelection(0, 7)
	tt.Frame()
	ed.OpenInlineColors()
	tt.Frame()
	if err := tt.Click("自定义背景色"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if _, ok := tt.Find("清除颜色"); ok {
		t.Fatal("narrow window did not switch panels")
	}
	if r, ok := tt.Find("HEX"); !ok || r.X < 0 || r.X+r.W > 480 {
		t.Fatal("missing field", r)
	}
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "inline-color-narrow.png"), tt)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !tt.HasText("清除颜色") || tt.HasText("HEX") {
		t.Fatal("Escape did not return to the palette", tt.Texts())
	}
}

func TestInlineColorEditMenuSnapshot(t *testing.T) {
	for _, appearance := range []string{space.AppearanceLight, space.AppearanceDark} {
		t.Run(appearance, func(t *testing.T) {
			a, tt := newTestApp(t)
			dark := appearance == space.AppearanceDark
			// Keep the system and the paper opposite to expose mixed menu themes.
			a.state.ActiveSpace().SetTheme(space.Theme{Colors: []string{"#7394B5"}, Appearance: appearance, Intensity: .6})
			tt.SetDark(!dark)
			settle(tt)
			ed := a.doc.ed
			ed.Focus()
			ed.SetSelection(0, 7)
			tt.Frame()
			ed.OpenInlineColors()
			tt.Frame()
			if err := tt.Click("自定义背景色"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			tt.SetClipboard("#7A0D00")
			if err := tt.RightClick("HEX"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
				savePNG(t, filepath.Join(dir, "inline-menu-"+appearance+".png"), tt)
			}
			r, ok := tt.Find("粘贴")
			if !ok {
				r, ok = tt.Find("Paste")
			}
			if !ok {
				t.Fatal("missing Paste command")
			}
			bg := tt.Image().RGBAAt(int(r.X+r.W-8), int(r.Y+r.H/2))
			if (bg.G < 128) != dark {
				t.Fatalf("Paste menu background %v does not match %s paper", bg, appearance)
			}
		})
	}
}

func TestInlineColorPickerInteraction(t *testing.T) {
	for _, name := range []string{"blank", "paste", "unchanged", "preset", "resize"} {
		t.Run(name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.Frame()
			ed := a.doc.ed
			ed.Focus()
			ed.SetSelection(0, 7)
			tt.Frame()
			before := ed.Version()
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			click("文字颜色")
			if name == "preset" {
				click("编辑配色")
			}
			click("自定义字色")
			settle(tt)
			switch name {
			case "blank":
				tt.Type("#7A0D00")
				tt.Frame()
				r, ok := tt.Find("色相")
				if !ok {
					t.Fatal("missing hue slider")
				}
				// Try the preview chip, the gap above the track, and the label below the field.
				hex, ok := tt.Find("HEX")
				if !ok {
					t.Fatal("missing HEX field")
				}
				for _, pt := range []ui.Point{
					{X: r.X + r.W + 22, Y: r.Y + r.H},
					{X: r.X + 12, Y: r.Y - 3},
					{X: hex.X + hex.W/2, Y: hex.Y + hex.H + 7},
				} {
					tt.ClickAt(pt)
					tt.Frame()
					if !tt.HasText("HEX") || ed.Anchor != 0 || ed.Caret != 7 {
						t.Fatalf("press at %v dismissed the picker or changed the selection", pt)
					}
				}
			case "paste":
				tt.SetClipboard("#7A0D00")
				if err := tt.RightClick("HEX"); err != nil {
					t.Fatal(err)
				}
				settle(tt)
				if tt.HasText("粘贴") {
					click("粘贴")
				} else {
					click("Paste")
				}
				settle(tt)
				if !tt.HasText("HEX") {
					t.Fatal("context menu dismissed the picker")
				}
			case "unchanged":
				click("自定义字色")
				if ed.Version() != before || ed.CurrentStyle().Color != "" || !tt.HasText("清除颜色") {
					t.Fatal("untouched picker changed text or dismissed the palette", ed.CurrentStyle())
				}
				click("背景色：浅黄")
				click("文字颜色")
				click("自定义背景色")
				click("应用颜色")
				if ed.CurrentStyle().Background != "light-yellow" {
					t.Fatal("named background was replaced", ed.CurrentStyle())
				}
				return
			case "preset":
				if b, ok := tt.AccessNamed("保存"); !ok || !b.Disabled {
					t.Fatal("opening the picker made the preset dirty")
				}
				click("完成")
				click("背景色：浅蓝")
				click("保存")
				preset := a.prefs.InlineColorPresets[1]
				if preset.Color != nil || preset.Background == nil || *preset.Background != "light-blue" {
					t.Fatal("unchanged text color was written", preset)
				}
				return
			case "resize":
				tt.Type("#7A0D00")
				tt.Frame()
				click("G")
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type("1")
				tt.Frame()
				for _, width := range []float32{1100, 480, 1200} {
					tt.Resize(width, 690)
					settle(tt)
					if tt.HasText("清除颜色") != (width > 480) {
						t.Fatalf("wrong palette visibility at %.0f", width)
					}
					if !tt.Focused("G") {
						t.Fatalf("green channel lost focus at %.0f", width)
					}
				}
				tt.Type("3")
				tt.Frame()
			}
			click("应用颜色")
			if st := ed.CurrentStyle(); st.Color != "#7A0D00" || ed.Anchor != 0 || ed.Caret != 7 {
				t.Fatal("lost custom input or selection", st, ed.Anchor, ed.Caret)
			}
		})
	}
}

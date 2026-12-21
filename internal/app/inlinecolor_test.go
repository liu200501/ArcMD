package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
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

package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/comments"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/plugin"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/spacegit"
	"github.com/Ciao1019/ArcMD/internal/uitest"
	"github.com/egoist/mygo/ui"
)

// A synthetic enabled plugin makes Changes available without a network account.
func TestToolbarOverflowPanelStates(t *testing.T) {
	for _, lang := range []string{"zh-Hans", "zh-Hant", "en"} {
		t.Run(lang, func(t *testing.T) {
			a, tt := titleBarTestApp(t, "folded-classic", 640, ui.TitleBar{Height: 46, Left: 78})
			useOverflowLanguage(t, a, lang)
			tt.SetLocale(lang)
			tt.SetDark(lang == "zh-Hant")
			tt.Resize(640, 520)
			a.installed = append(a.installed, &plugin.Installed{Manifest: &plugin.Manifest{ID: cloudSyncPluginID}, Enabled: true})
			a.setToolbarItems([]string{"comments", "qa", "separator", "page-zoom", "page-width", "separator", "read-only", "bold", "italic", "separator", "git"})
			a.toggleQA()
			a.gitPanel.snap.IsRepo = true
			a.doc.comments = &comments.Session{}
			gitKey, commentKey := combo(ui.Cmd|ui.Alt, ui.KeyG), combo(ui.Cmd|ui.Alt, ui.KeyC)
			a.prefs.Keys = map[string]string{"git": gitKey.String(), "comments": commentKey.String()}
			a.bindingsChanged()
			check := func(name, git, cloud string, dot bool) {
				t.Helper()
				a.modelChanged()
				settle(tt)
				clickToolbarPicker(t, tt, i18n.T("更多快捷工具"))
				tt.MoveTo(ui.Point{X: 8, Y: 8})
				settle(tt)
				trigger, ok := tt.AccessByRole(ui.RoleMenuButton, i18n.T("更多快捷工具"))
				if !ok {
					t.Fatal("missing overflow")
				}
				c := tt.Image().RGBAAt(int(trigger.Bounds.X+trigger.Bounds.W-5), int(trigger.Bounds.Y+4))
				if (int(c.R)-int(c.G) > 80 && int(c.R)-int(c.B) > 80) != dot {
					t.Fatalf("%s: unexpected dot %v", name, c)
				}
				for _, pair := range []struct{ label, want string }{{"版本控制", git}, {"变更", cloud}} {
					row, ok := tt.AccessNamed(i18n.T(pair.label))
					if !ok || row.Description != pair.want || pair.want != "" && !tt.HasText(pair.want) {
						t.Fatalf("%s %s: want %q, got %q in %v", name, pair.label, pair.want, row.Description, uitest.Menu(tt))
					}
				}
				if row, ok := tt.AccessNamed(i18n.T("版本控制")); !ok || row.KeyShortcuts == "" {
					t.Fatalf("%s: shortcut binding disappeared", name)
				}
				if tt.HasText(ui.ShortcutText(gitKey.Mods, gitKey.Key)) != (git == "") {
					t.Fatalf("%s: incorrect Git key", name)
				}
				if tt.HasText(ui.ShortcutText(commentKey.Mods, commentKey.Key)) != (len(a.doc.comments.Threads) == 0) {
					t.Fatalf("%s: incorrect comments key", name)
				}
				if len(a.doc.comments.Threads) > 99 && !tt.HasText("99+") {
					t.Fatal("missing count cap")
				}
				if !tt.HasText("100%") || !tt.HasText(i18n.T("设为只读")) {
					t.Fatalf("%s: missing commands", name)
				}
				if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
					savePNG(t, filepath.Join(dir, "overflow-"+lang+"-"+name+".png"), tt)
				}
				uitest.CloseMenu(tt)
				settle(tt)
			}
			check("normal", "", "", false)
			a.doc.conflict = true
			a.doc.comments.Threads = make([]comments.Thread, 100)
			one := gitPlural("%d 项冲突", 1)
			if lang == "en" && (one != "1 conflict" || gitPlural("%d 项改动", 1) != "1 change") {
				t.Fatal("missing singular")
			}
			check("single", "", one, true)
			a.gitPanel.snap.PendingMerge = &spacegit.PendingMerge{Conflicts: make([]spacegit.MergeConflict, 2)}
			check("dual", gitPlural("%d 项冲突", 2), one, true)
			a.doc.conflict = false
			a.gitPanel.snap.PendingMerge.Conflicts = nil
			check("pending", i18n.T("合并待完成"), "", true)
			a.gitPanel.snap.PendingMerge = nil
			a.doc.comments.Threads = nil
			check("restored", "", "", false)
			a.gitPanel.snap.Changes = make([]spacegit.FileChange, 3)
			check("changes", gitPlural("%d 项改动", 3), "", false)
			a.cloud.failed = "test"
			a.gitPanel.failed = &gitFailure{kind: gitPushing}
			check("failed", i18n.T("推送失败"), i18n.T("同步失败"), false)
			a.gitPanel.failed.kind = gitPulling
			check("pull", i18n.T("拉取失败"), i18n.T("同步失败"), false)
			a.gitPanel.busy = gitPulling
			a.cloud.sending = true
			check("busy", i18n.T("正在拉取…"), i18n.T("正在同步"), false)
		})
	}
}

func TestToolbarOverflowReadOnlyAction(t *testing.T) {
	a, _ := newTestApp(t)
	a.setToolbarItems([]string{prefs.ToolbarReadOnly, prefs.ToolbarFormat})
	tt := ui.NewTester(func() { a.documentToolbar(a.doc, func() float32 { return 30 }, false) }, 480, 420)
	defer tt.Close()
	settle(tt)
	for _, label := range []string{"设为只读", "恢复编辑"} {
		clickToolbarPicker(t, tt, "更多快捷工具")
		if !slices.Contains(uitest.Menu(tt), label) || tt.Checked(label) {
			t.Fatalf("expected plain action %s", label)
		}
		clickToolbarPicker(t, tt, label)
		if a.doc.locked() != (label == "设为只读") {
			t.Fatal("read-only action failed")
		}
	}
}

func TestToolbarOverflowPanelChecks(t *testing.T) {
	a, _ := newTestApp(t)
	d := a.doc
	if d.ed.OutlineOpen() {
		d.ed.ToggleOutline()
	}
	layout := toolbarLayout{overflow: []string{"comments", "qa", toolbarCloud, "git", "outline", "heading-numbering", "focus", "bold"}}
	tt := ui.NewTester(func() { a.toolbarOverflow(d, layout, documentToolbarState{}) }, 480, 440)
	defer tt.Close()
	settle(tt)
	open := func() {
		t.Helper()
		clickToolbarPicker(t, tt, "更多快捷工具")
		tt.MoveTo(ui.Point{X: 420, Y: 20})
		settle(tt)
	}
	// Compare the trailing pixels against the closed state on a fixed
	// background. A hidden check must still be exposed to accessibility.
	trailing := func(label string) []byte {
		t.Helper()
		row, ok := tt.AccessNamed(label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		b, img := row.Bounds, tt.Image()
		var pixels []byte
		for y := int(b.Y) + 2; y < int(b.Y+b.H)-2; y++ {
			start := img.PixOffset(int(b.X)+110, y)
			end := img.PixOffset(int(b.X+b.W)-4, y)
			pixels = append(pixels, img.Pix[start:end]...)
		}
		return pixels
	}
	for _, label := range []string{"批注", "问答", "变更", "版本控制", "目录"} {
		open()
		row, ok := tt.AccessByRole(ui.RoleMenuItemCheckBox, label)
		if !ok || row.Checked {
			t.Fatalf("%s: expected closed panel", label)
		}
		before := trailing(label)
		clickToolbarPicker(t, tt, label)
		open()
		if row, ok := tt.AccessByRole(ui.RoleMenuItemCheckBox, label); !ok || !row.Checked {
			t.Fatalf("%s: missing open state", label)
		}
		if !slices.Equal(before, trailing(label)) {
			t.Fatalf("%s: opening panel changed the trailing area", label)
		}
		clickToolbarPicker(t, tt, label)
		open()
		if row, ok := tt.AccessByRole(ui.RoleMenuItemCheckBox, label); !ok || row.Checked {
			t.Fatalf("%s: failed to close", label)
		}
		uitest.CloseMenu(tt)
		settle(tt)
	}
	leaf := d.ed.Doc.Leaves()[1]
	d.ed.SetSelection(leaf.Start, leaf.Start+3)
	open()
	number, focus, bold := trailing("标题编号"), trailing("专注模式"), trailing("粗体")
	clickToolbarPicker(t, tt, "粗体")
	d.ed.Doc.HeadingNumbering = !d.ed.Doc.HeadingNumbering
	a.focus = !a.focus
	open()
	if slices.Equal(number, trailing("标题编号")) || slices.Equal(focus, trailing("专注模式")) || slices.Equal(bold, trailing("粗体")) {
		t.Fatal("missing non-panel checkmarks")
	}
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "overflow-panel-checks.png"), tt)
	}
}

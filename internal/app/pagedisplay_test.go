package app

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/uitest"
	"github.com/egoist/mygo/ui"
)

func TestPageDisplayOrderAndDestinations(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1240, 800)
	settle(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settle(tt)
	}
	click("更多")
	rows := uitest.Menu(tt)
	last := -1
	for _, label := range []string{"专注模式", "目录", "Markdown 源码模式", "思维导图", "页面显示", "添加分屏", "查找和替换", "批注…", "版本历史…", "导出", "导入数据", "打印…", i18n.RevealDocumentInFileManager(), "资料库", "自定义工具栏…", "设置…"} {
		i := slices.Index(rows, label)
		if i <= last {
			t.Fatalf("unexpected position of %s in %q", label, rows)
		}
		last = i
	}
	if tt.HasText("页面宽度") || tt.HasText("页面缩放") || tt.HasText("100%") {
		t.Fatal("unexpected display details in More")
	}
	click("页面显示")
	click("放大页面")
	click("放大页面")
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if !a.moreMenuOpen || !tt.HasText("120%") || tt.HasText("页面宽度") {
		t.Fatal("missing live zoom in More")
	}
	click("页面显示")
	click("重置为 100%")
	click("更多外观设置…")
	if a.moreMenuOpen || !a.settingsOpen || a.settingsTab != tabAppearance {
		t.Fatal("appearance link did not switch to settings")
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	click("更多")
	if tt.HasText("100%") || tt.HasText("120%") {
		t.Fatal("stale zoom in More")
	}
	click("自定义工具栏…")
	if a.moreMenuOpen || !a.toolbarModal.open {
		t.Fatal("customization not opened")
	}
}

func TestPageDisplaySnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT for Page Display")
	for _, tc := range []struct {
		name, lang string
		w, h       float32
		dark       bool
	}{
		{"light", "zh-Hans", 1180, 760, false}, {"dark", "zh-Hant", 1060, 700, true}, {"compact", "en", 640, 420, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prev := i18n.Language()
			defer i18n.SetLanguage(prev)
			a, tt := newTestApp(t)
			a.prefs.Language = tc.lang
			a.applyLanguage()
			tt.SetLocale(tc.lang)
			tt.SetDark(tc.dark)
			tt.Resize(tc.w, tc.h)
			a.setPageWidth("wide")
			a.setPageZoom(1.25)
			settle(tt)
			for _, label := range []string{"更多", "页面显示"} {
				if err := tt.Click(i18n.T(label)); err != nil {
					t.Fatal(err)
				}
				settle(tt)
			}
			if !tt.HasText(i18n.T("更多外观设置…")) {
				t.Fatal("missing appearance link")
			}
			savePNG(t, filepath.Join(dir, "page-display-"+tc.name+".png"), tt)
		})
	}
}

func TestPageDisplayShortWindowDestinations(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(640, 420)
	settle(tt)
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	r, ok := tt.Find("添加分屏")
	if !ok {
		t.Fatal("missing split row")
	}
	tt.Scroll(r.Center(), 0, 800)
	settle(tt)
	last, ok := tt.Find("设置…")
	if !ok || last.Y+last.H > 420 {
		t.Fatalf("unreachable settings: %v", last)
	}
	if err := tt.Click("自定义工具栏…"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !a.toolbarModal.open {
		t.Fatal("unreachable toolbar customization")
	}
}

func TestPageDisplayReleaseNotesZoomIsolation(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1280, 800)
	doc := a.doc
	a.setPageZoomFor(doc, 1.2)
	a.openWhatsNew(Version)
	settle(tt)
	for _, label := range []string{"更多", "页面显示", "放大页面", "放大页面"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settle(tt)
	}
	if a.pageZoom() != 1.4 || a.pageZoomFor(doc) != 1.2 || !tt.HasText("140%") {
		t.Fatalf("release notes zoom %v, background zoom %v", a.pageZoom(), a.pageZoomFor(doc))
	}
	if err := tt.Click("重置为 100%"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.pageZoom() != 1 || a.pageZoomFor(doc) != 1.2 || !tt.HasText("更多外观设置…") {
		t.Fatal("reset affected the background document or closed the submenu")
	}
}

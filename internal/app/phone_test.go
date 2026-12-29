package app

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/plugin"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

func phoneTest(t *testing.T, width, height float32) (*App, *ui.Tester) {
	t.Helper()
	dir := t.TempDir()
	cfg := Config{ConfigDir: filepath.Join(dir, "config"), DocumentsDir: filepath.Join(dir, "spaces"), Phone: true}
	// New creates the localized starter files before the tester sets its locale.
	store := prefs.Store{Path: filepath.Join(cfg.ConfigDir, "prefs.json")}
	if err := store.Save(&prefs.Prefs{Language: "zh-Hans"}); err != nil {
		t.Fatal(err)
	}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans"); a.closePlugins(); mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Material)
	tt := ui.NewTester(a.phoneView, width, height)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	return a, tt
}

func phoneTap(t *testing.T, tt *ui.Tester, key string) {
	t.Helper()
	tt.Frame()
	r, ok := tt.Find(key)
	if !ok {
		t.Fatalf("missing %s", key)
	}
	pt := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.FingerDown(pt)
	tt.FingerUp(pt)
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
}

func TestPhoneNewDocument(t *testing.T) {
	a, tt := phoneTest(t, 360, 760)
	phoneTap(t, tt, "新建文档")
	if a.doc == nil || !isUntitled(a.doc.title()) {
		t.Fatal("new document did not open")
	}
	tt.Type("旅行计划")
	tt.Key(0, ui.KeyEnter)
	tt.Type("出发前")
	tt.Frame()
	phoneTap(t, tt, "任务列表")
	tt.Type("查天气")
	phoneTap(t, tt, "返回")
	raw, err := vault.Read(root(a), "旅行计划.md")
	if err != nil || !strings.Contains(raw, "- [ ] 出发前查天气") {
		t.Fatalf("saved %q, %v • doc %s", raw, err, a.doc.text())
	}
	phoneTap(t, tt, "搜索文档")
	tt.Type("查天气")
	tt.Frame()
	phoneTap(t, tt, "旅行计划")
	if _, ok := tt.Find("文档操作"); !ok {
		t.Fatal("result did not open")
	}
}

func TestPhoneSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT for native phone views")
	a, tt := phoneTest(t, 393, 826)
	shot := func(name string) {
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		savePNG(t, filepath.Join(dir, "android-"+name+".png"), tt)
	}
	shot("start")
	for _, rel := range []string{"写作/留一点空白.md", "待读清单.md", "周末徒步.md", "灵感收集.md"} {
		if err := vault.Write(root(a), rel, writingSample); err != nil {
			t.Fatal(err)
		}
	}
	sp := a.state.ActiveSpace()
	a.refreshTree()
	a.open("写作/留一点空白.md")
	sp.SetExpanded("写作", false)
	a.toggleFavorite(sp, "灵感收集.md")
	a.toggleFavorite(sp, "待读清单.md")
	a.togglePin(sp, "周末徒步.md")
	shot("home")
	phoneTap(t, tt, "留一点空白")
	shot("editor")
	phoneTap(t, tt, "文档操作")
	shot("actions")
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	phoneTap(t, tt, "返回")
	tt.SetDark(true)
	tt.Resize(320, 664)
	shot("narrow-dark")
	phoneTap(t, tt, "搜索文档")
	tt.Type("留一点")
	shot("search")
}

func TestPhoneSpaceSwipeAndTheme(t *testing.T) {
	a, tt := phoneTest(t, 375, 760)
	first := a.state.ActiveSpace()
	phoneTap(t, tt, "空间")
	phoneTap(t, tt, "新建空间")
	tt.Type("旅途")
	phoneTap(t, tt, "创建")
	sp := a.state.ActiveSpace()
	if sp == first || sp.Name != "旅途" || len(a.state.Spaces) != 2 {
		t.Fatalf("space not created: %v", tt.Texts())
	}
	// Swipe right to go back to the first space.
	swipe := func(start, end float32) {
		tt.FingerDown(ui.Point{X: start, Y: 153})
		for i := 1; i <= 8; i++ {
			tt.FingerMove(ui.Point{X: start + (end-start)*float32(i)/8, Y: 154})
			tt.Advance(16 * time.Millisecond)
		}
		tt.FingerUp(ui.Point{X: end, Y: 154})
		tt.Advance(time.Second)
		tt.Frame()
	}
	swipe(44, 336)
	if a.state.ActiveSpace() != first {
		t.Fatal("swiping right did not select first space")
	}
	swipe(315, 40)
	if a.state.ActiveSpace() != sp {
		t.Fatal("swiping left did not return to second space")
	}
	phoneTap(t, tt, "空间")
	phoneTap(t, tt, first.Name)
	if a.state.ActiveSpace() != first {
		t.Fatal("space switcher did not switch")
	}
	phoneTap(t, tt, "空间菜单")
	phoneTap(t, tt, "编辑主题")
	phoneTap(t, tt, "下一页预设颜色")
	phoneTap(t, tt, "将空间颜色设为 Brand pairs 3")
	phoneTap(t, tt, "深色")
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	state, err := a.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	th := state.ActiveSpace().Theme
	if !a.paperDark || th.Appearance != "dark" || !slices.Equal(th.Colors, space.PresetPages[1].Swatches[2]) {
		t.Fatalf("theme not saved or displayed: %+v", th)
	}
}

func TestPhoneLongPressAndPin(t *testing.T) {
	a, tt := phoneTest(t, 390, 810)
	d := a.doc
	r, ok := tt.Find(d.title())
	if !ok {
		t.Fatal("missing preview")
	}
	pt := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.FingerDown(pt)
	tt.Advance(650 * time.Millisecond)
	tt.FingerUp(pt)
	tt.Frame()
	tt.Advance(time.Second)
	phoneTap(t, tt, "添加到收藏")
	if !a.state.IsFavorite(d.space.ID, d.rel) || tt.HasText("返回") {
		t.Fatal("long press should only favorite the document")
	}
	phoneTap(t, tt, d.title())
	phoneTap(t, tt, "文档操作")
	phoneTap(t, tt, "置顶")
	if !d.space.IsPinned(d.rel) || a.state.IsFavorite(d.space.ID, d.rel) {
		t.Fatal("pin must remove the favorite")
	}
	phoneTap(t, tt, "锁定文档（只读）")
	if !a.doc.ed.ReadOnly || !d.space.IsReadOnly(d.rel) {
		t.Fatal("not locked")
	}
	phoneTap(t, tt, "文档操作")
	phoneTap(t, tt, "解锁文档")
	if a.doc.ed.ReadOnly || d.space.IsReadOnly(d.rel) {
		t.Fatal("still locked")
	}
	tt.Key(0, ui.KeyBack)
	tt.Advance(time.Second)
	if !tt.HasText("搜索文档") {
		t.Fatal("back did not return to space")
	}
}

func TestPhoneInputAndSuspend(t *testing.T) {
	a, tt := phoneTest(t, 320, 670)
	tt.SetInsets(30, 0, 24, 0)
	phoneTap(t, tt, "新建文档")
	tt.Compose("zhong", 5)
	tt.SetInsets(30, 0, 280, 0)
	if !a.doc.ed.Composing() {
		t.Fatal("keyboard interrupted composition")
	}
	tt.Type("中文")
	tt.Key(0, ui.KeyEnter)
	tt.Type("自动保存")
	tt.Frame()
	tt.Advance(autosaveDelay + time.Second)
	tt.Frame()
	if s, err := vault.Read(root(a), "中文.md"); err != nil || !strings.Contains(s, "自动保存") {
		t.Fatalf("autosave: %q %v", s, err)
	}
	for _, key := range []string{"返回", "文档操作", "撤销", "加粗", "斜体", "无序列表", "任务列表", "锁定文档（只读）"} {
		r, ok := tt.Find(key)
		if !ok || r.Y < 30 || r.X < 0 || r.X+r.W > 320 || r.Y+r.H > 390 {
			t.Errorf("%s outside safe area: %v", key, r)
		}
	}
	tt.Type("与后台保存")
	if !a.savePhoneSession() {
		t.Fatal("suspend failed")
	}
	s, err := vault.Read(root(a), a.doc.rel)
	if err != nil || !strings.Contains(s, "自动保存与后台保存") {
		t.Fatalf("suspend: %q %v", s, err)
	}
}

func TestPhoneCollapseAllFolders(t *testing.T) {
	a, tt := phoneTest(t, 320, 664)
	if err := vault.Write(root(a), "Projects/Plans/Trip.md", "# Trip\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	phoneTap(t, tt, "Projects")
	phoneTap(t, tt, "Plans")
	phoneTap(t, tt, "收起所有文件夹")
	if len(a.state.ActiveSpace().Expanded) != 0 || tt.HasText("Plans") || tt.HasText("Trip") {
		t.Fatalf("nested folders remained open: %q", tt.Texts())
	}
}

func TestPhoneFoldersAndDaily(t *testing.T) {
	a, tt := phoneTest(t, 390, 824)
	phoneTap(t, tt, "空间菜单")
	phoneTap(t, tt, "新建文件夹")
	tt.Type("旅行")
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	phoneTap(t, tt, "在其中新建文档")
	if !strings.HasPrefix(a.doc.rel, "旅行/") {
		t.Fatalf("wrong folder %q", a.doc.rel)
	}
	phoneTap(t, tt, "返回")
	phoneTap(t, tt, "旅行")
	if a.state.ActiveSpace().IsExpanded("旅行") {
		t.Fatal("folder still expanded")
	}
	phoneTap(t, tt, "今日笔记")
	if todayRel, ok := a.dailyNotePath(a.state.ActiveSpace(), today()); !ok || a.doc.rel != todayRel || !tt.HasText("返回") {
		t.Fatal("daily note did not open")
	}
}

func phoneAddSpaces(t *testing.T, a *App, names ...string) {
	t.Helper()
	for _, name := range names {
		a.newSpaceForm()
		a.spaceForm.name = name
		a.spaceForm.theme = phoneTheme(len(a.state.Spaces))
		a.submitSpace()
		if a.state.ActiveSpace().Name != name {
			t.Fatal("failed to add", name)
		}
	}
	a.switchSpaceAt(0)
}

func TestPhoneSpaceProgress(t *testing.T) {
	a, tt := phoneTest(t, 390, 840)
	phoneAddSpaces(t, a, "旅行", "工作")
	tt.Advance(time.Second)
	tt.Frame()
	from := a.state.ActiveSpace()
	to := a.state.Spaces[1]
	start := ui.Point{X: 320, Y: 260}
	half := ui.Point{X: 125, Y: 260}
	tt.FingerDown(start)
	tt.FingerMove(half)
	tt.Advance(time.Second)
	tt.Frame()
	if math.Abs(a.pagerShown(a.now)-.5) > .02 || a.state.ActiveSpace() != from || a.pager.spring != nil {
		t.Fatalf("finger hold: width %v, offset %+v", a.pager.width, a.pager)
	}
	want := mixLooks(lookOf(space.ThemeOf(from), false), lookOf(space.ThemeOf(to), false), .5)
	if !looksEqual(a.look, want) {
		t.Fatalf("halfway look %+v, want %+v", a.look, want)
	}
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "android-mid-swipe.png"), tt)
	}
	tt.FingerMove(ui.Point{X: 300, Y: 260})
	tt.Advance(200 * time.Millisecond)
	tt.FingerUp(ui.Point{X: 300, Y: 260})
	tt.Advance(time.Second)
	if a.pager.moving() || a.state.ActiveSpace() != from {
		t.Fatal("reversing swipe should return home")
	}
	phoneTap(t, tt, "切换到 工作")
	tt.Advance(time.Second)
	if a.state.ActiveSpace().Name != "工作" {
		t.Fatal("direct tap did not jump")
	}
	tt.SetReduceMotion(true)
	tt.Frame()
	phoneTap(t, tt, "切换到 旅行")
	if a.pager.moving() || a.state.ActiveSpace() != to {
		t.Fatal("reduce motion did not settle immediately")
	}
}

func TestPhoneSpaceGestures(t *testing.T) {
	a, tt := phoneTest(t, 390, 824)
	phoneAddSpaces(t, a, "旅行", "工作")
	check := func(step string, index int) {
		t.Helper()
		tt.Advance(time.Second)
		tt.Frame()
		if a.activeIndex() != index || a.pager.moving() {
			t.Fatalf("%s: got index %d, pager %+v", step, a.activeIndex(), a.pager)
		}
	}
	check("initial position", 0)
	left, right := ui.Point{X: 40, Y: 350}, ui.Point{X: 350, Y: 350}
	tt.FingerDown(right)
	tt.FingerMove(left)
	tt.FingerCancel()
	check("system cancelled the swipe", 0)
	tt.FingerDown(left)
	tt.FingerMove(right)
	tt.Frame()
	if pos := a.pagerShown(a.now); pos >= 0 || pos < -.25 {
		t.Fatalf("expected resistance at first page, got %v", pos)
	}
	tt.FingerUp(right)
	check("release at edge", 0)
	// A fast flick moves just one page even before the halfway point.
	tt.FingerDown(right)
	for i := 1; i <= 4; i++ {
		tt.FingerMove(ui.Point{X: right.X - float32(i*20), Y: right.Y})
		tt.Advance(12 * time.Millisecond)
	}
	tt.FingerUp(ui.Point{X: right.X - 80, Y: right.Y})
	check("short flick", 1)
	tt.Drag(right, left)
	check("desktop preview mouse drag", 2)
	tt.Scroll(left, -254, 2)
	if pos := a.pagerShown(a.now); pos >= 1.5 || pos <= 1 || a.activeIndex() != 2 {
		t.Fatalf("trackpad didn't follow gesture, got position %v", pos)
	}
	tt.Advance(swipeLift + time.Millisecond)
	tt.Frame()
	check("desktop preview trackpad", 1)
	tt.Scroll(left, 12, 300)
	check("vertical scroll", 1)
}

func TestPhoneLibraryThemeAndRecents(t *testing.T) {
	a, tt := phoneTest(t, 360, 728)
	phoneTap(t, tt, "资料库")
	phoneTap(t, tt, "新建空间")
	tt.Type("旅途")
	phoneTap(t, tt, "编辑主题")
	phoneTap(t, tt, "深色")
	phoneTap(t, tt, "创建")
	if sp := a.state.ActiveSpace(); sp.Name != "旅途" || sp.Theme.Appearance != "dark" || a.library.open {
		t.Fatalf("library didn't create space with its theme: %s, %+v", sp.Name, sp.Theme)
	}
	phoneTap(t, tt, "资料库")
	phoneTap(t, tt, "上一个空间")
	phoneTap(t, tt, "编辑主题")
	phoneTap(t, tt, "浅色")
	phoneTap(t, tt, "完成")
	if a.activeIndex() != 0 || a.state.ActiveSpace().Theme.Appearance != "light" || a.state.Spaces[1].Theme.Appearance != "dark" {
		t.Fatal("theme was applied to the wrong space")
	}
	phoneTap(t, tt, "灵感收集")
	phoneTap(t, tt, "返回")
	phoneTap(t, tt, "继续写作")
	phoneTap(t, tt, "灵感收集")
	if a.doc == nil || a.doc.title() != "灵感收集" || !tt.HasText("返回") {
		t.Fatalf("recent card didn't resume the document: %v", tt.Texts())
	}
}

func TestPhoneDarkSpaceWithLightSystem(t *testing.T) {
	a, tt := phoneTest(t, 390, 840)
	tt.SetInsets(24, 0, 48, 0)
	phoneAddSpaces(t, a, "夜读")
	night := a.state.Spaces[1]
	theme := space.ThemeOf(night)
	theme.Appearance = "dark"
	night.SetTheme(theme)
	tt.Advance(time.Second)
	phoneTap(t, tt, "切换到 夜读")
	tt.Advance(time.Second)
	tt.Frame()
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "android-dark-space.png"), tt)
	}
	img := tt.Image()
	for _, y := range []int{3, 836} {
		if px := img.RGBAAt(10, y); px.R > 100 || px.G > 100 || px.B > 100 {
			t.Errorf("space stopped before the system bar at y=%d: %v", y, px)
		}
	}
	// The + is drawn in the dock's text color. A light system must not
	// leave dark controls against the newly selected dark space.
	r, ok := tt.Find("新建文档")
	if !ok || r.Y+r.H > 840-48 {
		t.Fatal("missing or obscured add button", r)
	}
	var bright uint8
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			bright = max(bright, img.RGBAAt(x, y).R)
		}
	}
	if bright < 150 {
		t.Fatal("dark dock failed to switch ink", bright)
	}
}

func TestPhoneLibraryOverview(t *testing.T) {
	a, tt := phoneTest(t, 390, 640)
	phoneAddSpaces(t, a, "旅行", "工作")
	tt.Advance(time.Second)
	for _, name := range "ABCDEFGHIJKLMNO" {
		rel := string(name) + ".md"
		if err := vault.Write(root(a), rel, "# "+rel); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshTree()
	first := a.state.ActiveSpace()
	a.togglePin(first, "D.md")
	phoneTap(t, tt, "资料库")
	bounds := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q in %v", label, tt.Texts())
		}
		return r
	}
	header, row := bounds(first.Name), bounds("C")
	if bounds("D").Y >= bounds("A").Y || row.Y >= bounds("空间").Y {
		t.Fatalf("expected pinned documents first, then all files: %v", tt.Texts())
	}
	swipe := func(from, to ui.Point) {
		tt.FingerDown(from)
		for i := 1; i <= 8; i++ {
			f := float32(i) / 8
			tt.FingerMove(ui.Point{X: from.X + (to.X-from.X)*f, Y: from.Y + (to.Y-from.Y)*f})
			tt.Advance(16 * time.Millisecond)
		}
		tt.FingerUp(to)
		tt.Advance(time.Second)
		tt.Frame()
	}
	swipe(row.Center(), ui.Point{X: row.Center().X - 3, Y: 180})
	if bounds("C").Y >= row.Y || bounds(first.Name) != header || !a.library.open {
		t.Fatal("scrolling the file list should leave the header in place")
	}
	check := func(name string) {
		t.Helper()
		r := bounds(name)
		if r.X < 0 || r.X+r.W > 390 || !a.library.open || a.state.ActiveSpace() != first {
			t.Fatalf("expected to preview %q without opening it, header %v, active %s", name, r, a.state.ActiveSpace().Name)
		}
	}
	left, right := ui.Point{X: 55, Y: 215}, ui.Point{X: 310, Y: 212}
	swipe(right, left)
	check("旅行")
	swipe(right, left)
	check("工作")
	swipe(right, left)
	check("工作")
	swipe(left, right)
	check("旅行")
	phoneTap(t, tt, "卡片")
	phoneTap(t, tt, "空间")
	check("旅行")
	phoneTap(t, tt, "旅行")
	if a.library.open || a.activeIndex() != 1 {
		t.Fatal("tapping the preview header should open that space")
	}
}

func TestPhoneLibraryTabs(t *testing.T) {
	a, tt := phoneTest(t, 320, 670)
	tt.SetInsets(24, 0, 24, 0)
	phoneTap(t, tt, "资料库")
	tab := func(idx libraryPage) ui.Rect {
		t.Helper()
		b, ok := tt.Find(libraryPages[idx].title)
		if !ok || b.H < 48 || b.W < 48 {
			t.Fatalf("bad touch target %d: %v", idx, b)
		}
		return b
	}
	check := func(want libraryPage) {
		t.Helper()
		tt.Frame()
		if a.library.page != want || !a.library.open {
			t.Fatalf("library on %v, want %v", a.library.page, want)
		}
		for _, pg := range libraryPages {
			if tt.Checked(pg.title) != (pg.page == want) {
				t.Fatalf("incorrect selection on %q, page %v", pg.title, want)
			}
		}
	}
	start, end := tab(libSpaces).Center(), tab(libTrash).Center()
	tt.FingerDown(start)
	tt.FingerMove(tab(libCards).Center())
	tt.FingerMove(tab(libPlugins).Center())
	check(libSpaces)
	tt.FingerMove(end)
	tt.FingerUp(end)
	check(libTrash)
	tt.FingerDown(end)
	tt.FingerMove(start)
	tt.FingerCancel()
	check(libTrash)
	tt.FingerDown(end)
	tt.FingerMove(start)
	tt.FingerUp(ui.Point{X: start.X, Y: start.Y - 80})
	check(libTrash)
	tt.FingerDown(end)
	tt.FingerMove(start)
	tt.FingerUp(start)
	check(libSpaces)
	for i, page := range []libraryPage{libPlugins, libCards, libTrash, libSpaces, libTrash, libCards} {
		r := tab(page)
		if r.W != tab(libSpaces).W || r.Y != tab(libSpaces).Y {
			t.Fatalf("uneven tab %v: %v", page, r)
		}
		pt := ui.Point{X: r.Center().X, Y: r.Y + 12 + float32(i%2)*34}
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		check(page)
	}
	phoneTap(t, tt, "全部空间")
	if !a.cardUI.allSpaces || !tt.Checked("全部空间") {
		t.Fatal("card scope did not change")
	}
	phoneTap(t, tt, "搜索卡片")
	tt.SetInsets(24, 0, 280, 0)
	tt.Frame()
	if r := tab(libTrash); r.Y+r.H > 390 {
		t.Fatal("keyboard overlaps library tabs", r)
	}
	if r, ok := tt.Find("还没有知识卡片"); !ok || r.Y+r.H > tab(libCards).Y {
		t.Fatal("empty state overlaps library tabs", r)
	}
	phoneTap(t, tt, "空间")
	check(libSpaces)
	tt.SetInsets(24, 0, 24, 0)
	tt.Resize(670, 320)
	tt.Frame()
	if r := tab(libSpaces); r.Y+r.H > 296 {
		t.Fatal("landscape tabs outside safe area", r)
	}
	if err := tt.Focus("空间"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyRight)
	check(libCards)
	tt.Key(0, ui.KeyEnd)
	check(libTrash)
	tt.Key(0, ui.KeyHome)
	check(libSpaces)
}

func TestPhoneLibraryManySpaces(t *testing.T) {
	a, tt := phoneTest(t, 320, 665)
	phoneAddSpaces(t, a, "旅行", "工作", "写作", "阅读", "运动", "美食", "日记", "摄影", "生活")
	tt.SetDark(true)
	tt.SetReduceMotion(true)
	tt.Advance(time.Second)
	phoneTap(t, tt, "资料库")
	for range 9 {
		tt.Key(ui.Alt, ui.KeyRight)
		tt.Frame()
	}
	if !tt.HasText("10 / 10") || a.activeIndex() != 0 {
		t.Fatalf("expected the last preview, got %v", tt.Texts())
	}
	tt.Key(ui.Alt, ui.KeyLeft)
	tt.Frame()
	if r, ok := tt.Find("摄影"); !ok || r.X < 0 || r.X+r.W > 320 || !tt.HasText("9 / 10") {
		t.Fatal("reduced motion should show the previous space immediately", r)
	}
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "android-library-dark.png"), tt)
	}
}

func TestPhoneThemePad(t *testing.T) {
	a, tt := phoneTest(t, 320, 665)
	original := space.ThemeOf(a.state.ActiveSpace())
	phoneTap(t, tt, "空间主题")
	phoneTap(t, tt, "减少颜色")
	if len(a.spaceForm.theme.Colors) != 2 {
		t.Fatalf("colors: %+v", a.spaceForm.theme)
	}
	phoneTap(t, tt, "增加颜色")
	touch := func(label string, x, y float32) {
		r, ok := tt.Find(label)
		if !ok || r.X < 0 || r.Y < 0 || r.X+r.W > 320 || r.Y+r.H > 665 {
			t.Fatalf("%s out of bounds %v", label, r)
		}
		point := ui.Point{X: r.X + r.W*x, Y: r.Y + r.H*y}
		tt.FingerDown(ui.Point{X: r.X + r.W*.5, Y: r.Y + r.H*.5})
		tt.FingerMove(point)
		tt.FingerUp(point)
		tt.Advance(250 * time.Millisecond)
		tt.Frame()
	}
	touch("空间颜色", .84, .45)
	touch("强度", .3, .5)
	touch("颗粒", .5, .9)
	th := a.spaceForm.theme
	if len(th.Colors) != 3 || slices.Equal(th.Colors, original.Colors) || math.Abs(th.Intensity-.3) > .06 || math.Abs(th.Noise-.5) > .03 {
		t.Fatalf("pad: %+v", th)
	}
	phoneTap(t, tt, "随时间流转")
	if !a.spaceForm.theme.IsTimeGradient() {
		t.Fatal("sun cycle unavailable")
	}
	phoneTap(t, tt, "取消")
	if !slices.Equal(original.Colors, space.ThemeOf(a.state.ActiveSpace()).Colors) || a.spaceForm.open {
		t.Fatal("cancel persisted")
	}
}

func TestPhoneLibrary(t *testing.T) {
	a, tt := phoneTest(t, 375, 812)
	phoneTap(t, tt, "资料库")
	if !a.library.open {
		t.Fatal("library did not open")
	}
	for _, tab := range libraryPages {
		if _, ok := tt.Find(tab.title); !ok {
			t.Fatalf("missing %s", tab.title)
		}
	}
	phoneTap(t, tt, "卡片")
	phoneTap(t, tt, "新建卡片")
	tt.Type("捕捉灵感")
	if err := tt.Click("内容"); err != nil {
		t.Fatal(err)
	}
	tt.Type("有风的下午")
	phoneTap(t, tt, "保存")
	if !tt.HasText("有风的下午") {
		t.Fatalf("card was not saved: %v", tt.Texts())
	}
	phoneTap(t, tt, "插件")
	if _, ok := tt.Find("搜索插件"); !ok {
		t.Fatal("plugin library missing")
	}
	phoneTap(t, tt, "最近删除")
	if !tt.HasText("这里什么都没有") {
		t.Fatal(tt.Texts())
	}
	phoneTap(t, tt, "关闭资料库")
	phoneTap(t, tt, "资料库")
	if a.library.page != libTrash {
		t.Fatal("last tab not kept")
	}
	phoneTap(t, tt, "空间")
	phoneTap(t, tt, "灵感收集")
	if a.library.open || a.doc.title() != "灵感收集" {
		t.Fatal("document did not open from library")
	}
	phoneTap(t, tt, "文档操作")
	phoneTap(t, tt, "移到最近删除")
	phoneTap(t, tt, "移到最近删除")
	tt.Advance(time.Second)
	if _, err := vault.Read(root(a), "灵感收集.md"); !os.IsNotExist(err) {
		t.Fatalf("expected trashed file, got %v %v", err, tt.Texts())
	}
	phoneTap(t, tt, "资料库")
	phoneTap(t, tt, "最近删除")
	phoneTap(t, tt, "恢复 灵感收集.md")
	if _, err := vault.Read(root(a), "灵感收集.md"); err != nil {
		t.Fatalf("failed to restore: %v", err)
	}
}

// TestPhoneTellsHowASyncEnds checks the phone, which has no panel for the
// changes: nothing leads there, and a sync that fails is told of.
func TestPhoneTellsHowASyncEnds(t *testing.T) {
	a, tt := phoneTest(t, 390, 820)
	a.pluginsUI.sync = true
	installCloudSyncViaUI(t, a, tt)
	a.pluginsUI.settings.open = false
	a.modelChanged()
	settle(tt)
	if _, ok := tt.AccessNamed("查看变更和冲突"); ok {
		t.Fatal("the plugin offers a panel the phone does not have")
	}
	a.clearLibraryState()
	a.openCloudPanel()
	settle(tt)
	if a.cloud.open {
		t.Fatal("the panel opened")
	}
	sync := func(answer *plugin.Response) {
		a.pluginsUI.instances[cloudSyncPluginID] = pullCommand(func(plugin.Request) *plugin.Response { return answer })
		a.runPluginCommand(a.cloudPlugin(), "sync-now", nil, false)
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
	}
	sync(&plugin.Response{Toast: "云端同步部分失败：云端拒绝写入。", Status: "同步失败：云端拒绝写入。"})
	if !tt.HasText("云端同步部分失败：云端拒绝写入。") {
		t.Fatalf("nothing tells that the sync failed: %q", tt.Texts())
	}
	// It cannot settle conflicts either, so it does not offer to.
	sp := a.state.ActiveSpace()
	a.savePersistedConflicts([]persistedConflict{{SpaceID: sp.ID, SpaceName: sp.Name, Path: "计划.md", RemoteText: "# 计划\n"}})
	sync(&plugin.Response{Toast: "云端同步完成：上传 0，待合并冲突 1"})
	if _, ok := tt.AccessNamed("查看"); ok || !tt.HasText("云端同步完成：上传 0，待合并冲突 1") {
		t.Fatalf("got %q", tt.Texts())
	}
}

func TestPhonePluginInstallScroll(t *testing.T) {
	a, tt := phoneTest(t, 360, 760)
	openCloudSyncInstallConfirm(t, a, tt)
	tt.Resize(320, 390)
	settle(tt)

	// On a short screen the actions are below the list of permissions.
	tt.FingerDown(ui.Point{X: 160, Y: 276})
	tt.FingerMove(ui.Point{X: 160, Y: 250})
	tt.FingerMove(ui.Point{X: 160, Y: 80})
	tt.FingerUp(ui.Point{X: 160, Y: 80})
	settle(tt)
	if r, ok := tt.Find("下载并安装"); !ok || r.X < 0 || r.X+r.W > 320 || r.Y < 0 || r.Y+r.H > 390 {
		t.Fatalf("install button outside the phone screen after scrolling: %+v", r)
	}
	phoneTap(t, tt, "取消")
	if a.pluginsUI.install.open || len(a.installed) != 0 {
		t.Fatal("cancel did not dismiss the confirmation without installing the plugin")
	}
}

func TestPhoneLibrarySnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT for the library and color editor")
	a, tt := phoneTest(t, 393, 826)
	shot := func(name string) {
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		savePNG(t, filepath.Join(dir, "android-"+name+".png"), tt)
	}
	phoneAddSpaces(t, a, "旅行", "工作")
	shot("multi")
	phoneTap(t, tt, "资料库")
	shot("library")
	phoneTap(t, tt, "下一个空间")
	shot("library-next")
	phoneTap(t, tt, "卡片")
	shot("cards")
	tt.Resize(320, 670)
	tt.SetInsets(24, 0, 280, 0)
	shot("cards-keyboard")
	tt.SetInsets(0, 0, 0, 0)
	tt.Resize(393, 826)
	phoneTap(t, tt, "插件")
	shot("plugins")
	phoneTap(t, tt, "最近删除")
	shot("trash")
	phoneTap(t, tt, "关闭资料库")
	phoneTap(t, tt, "空间主题")
	shot("theme")
	phoneTap(t, tt, "深色")
	shot("theme-dark")
	phoneTap(t, tt, "完成")
	phoneTap(t, tt, "继续写作")
	shot("recent")
	phoneTap(t, tt, "关闭")
	phoneTap(t, tt, "空间菜单")
	phoneTap(t, tt, "更改空间图标")
	shot("icons")
}

func TestPhoneToolsAndSource(t *testing.T) {
	a, tt := phoneTest(t, 360, 790)
	phoneTap(t, tt, "新建文档")
	tt.Type("芦苇")
	tt.Key(0, ui.KeyEnter)
	tt.Type("水边")
	tt.Frame()
	phoneTap(t, tt, "更多快捷工具")
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "android-format.png"), tt)
	}
	phoneTap(t, tt, "插入表格")
	if !strings.Contains(a.doc.text(), "|") {
		t.Fatalf("missing table: %s", a.doc.text())
	}
	phoneTap(t, tt, "文档操作")
	phoneTap(t, tt, "源码")
	if !a.doc.source {
		t.Fatal("source did not open")
	}
	phoneTap(t, tt, "文档操作")
	phoneTap(t, tt, "富文本")
	if a.doc.source || !strings.Contains(a.doc.text(), "水边") {
		t.Fatal("did not return from source")
	}
}

func TestPhoneOtherDocumentTypes(t *testing.T) {
	for _, label := range []string{"新建白板", "新建数据库"} {
		t.Run(label, func(t *testing.T) {
			a, tt := phoneTest(t, 390, 820)
			phoneTap(t, tt, "空间菜单")
			phoneTap(t, tt, label)
			if a.doc == nil || (!a.doc.isDatabase() && !a.doc.isWhiteboard()) || !tt.HasText("返回") {
				t.Fatalf("did not open document %v", tt.Texts())
			}
			if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
				savePNG(t, filepath.Join(dir, "android-"+label+".png"), tt)
			}
			phoneTap(t, tt, "返回")
			if !tt.HasText("空间菜单") {
				t.Fatal("did not return home")
			}
		})
	}
}

func TestPhoneFormatNoBlankAndCenteredTitle(t *testing.T) {
	_, tt := phoneTest(t, 393, 826)
	phoneTap(t, tt, "灵感收集")
	if r, ok := tt.Find("灵感收集"); !ok {
		t.Fatal("missing editor title")
	} else if math.Abs(float64(r.Center().X)-393.0/2.0) > 2 {
		t.Fatalf("title not centered: centerX=%v, want ~196.5", r.Center().X)
	}
	phoneTap(t, tt, "更多快捷工具")
	if _, ok := tt.Find("可重复添加，用竖线给工具分组"); ok {
		t.Fatal("separator button should not appear in expanded format bar")
	}
	if !tt.HasText("表格") || !tt.HasText("代码块") {
		t.Fatalf("missing tool labels in expanded format bar: %v", tt.Texts())
	}
}

func TestPhoneSheetDetentsAndUnsavedBounds(t *testing.T) {
	a, tt := phoneTest(t, 390, 820)
	phoneTap(t, tt, "搜索文档")
	tallClose, ok := tt.Find("关闭")
	if !ok {
		t.Fatal("missing close button on tall search sheet")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(500 * time.Millisecond)

	phoneTap(t, tt, a.doc.title())
	phoneTap(t, tt, "文档操作")
	compactClose, ok := tt.Find("关闭")
	if !ok {
		t.Fatal("missing close button on compact actions sheet")
	}
	if compactClose.Y <= tallClose.Y+100 {
		t.Fatalf("expected compact sheet (%v) to open notably lower than tall sheet (%v)", compactClose.Y, tallClose.Y)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(500 * time.Millisecond)

	tt.Resize(320, 670)
	a.unsaved = unsavedPrompt{open: true, docs: []*document{a.doc}}
	a.modelChanged()
	tt.Frame()
	for _, label := range []string{"不保存", "取消", "保存"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q in unsaved prompt", label)
		}
		if r.X < 0 || r.X+r.W > 320 || r.Y < 0 || r.Y+r.H > 670 {
			t.Fatalf("%q overflows 320x670 screen: %+v", label, r)
		}
	}
}

func TestPhoneEdgeSwipeBack(t *testing.T) {
	a, tt := phoneTest(t, 390, 820)
	phoneTap(t, tt, a.doc.title())
	if !tt.HasText("返回") {
		t.Fatal("did not enter editor")
	}
	drag := func(fromX, toX, y float32) {
		tt.FingerDown(ui.Point{X: fromX, Y: y})
		for i := 1; i <= 6; i++ {
			tt.FingerMove(ui.Point{X: fromX + (toX-fromX)*float32(i)/6, Y: y})
			tt.Advance(16 * time.Millisecond)
		}
		tt.FingerUp(ui.Point{X: toX, Y: y})
		tt.Advance(500 * time.Millisecond)
		tt.Frame()
	}
	// Swiping from the middle of the page must not dismiss the editor.
	drag(140, 300, 320)
	if !tt.HasText("返回") {
		t.Fatal("middle swipe unexpectedly dismissed editor")
	}
	// Swiping from the left edge returns home.
	drag(12, 240, 320)
	if !tt.HasText("空间菜单") {
		t.Fatalf("left-edge swipe did not return home: %v", tt.Texts())
	}
}

func TestPhoneTrashSwipeActions(t *testing.T) {
	_, tt := phoneTest(t, 390, 820)
	phoneTap(t, tt, "灵感收集")
	phoneTap(t, tt, "文档操作")
	phoneTap(t, tt, "移到最近删除")
	phoneTap(t, tt, "移到最近删除")
	tt.Advance(500 * time.Millisecond)

	phoneTap(t, tt, "资料库")
	phoneTap(t, tt, "最近删除")
	swipeOpen := func() {
		r, ok := tt.Find("恢复 灵感收集.md")
		if !ok {
			t.Fatalf("missing trash row restore button: %v", tt.Texts())
		}
		y := r.Center().Y
		tt.FingerDown(ui.Point{X: 330, Y: y})
		for i := 1; i <= 6; i++ {
			tt.FingerMove(ui.Point{X: 330 - float32(i)*35, Y: y})
			tt.Advance(16 * time.Millisecond)
		}
		tt.FingerUp(ui.Point{X: 120, Y: y})
		tt.Advance(500 * time.Millisecond)
		tt.Frame()
	}

	// Swiping open and tapping the row body must close the swipe menu instead of restoring.
	swipeOpen()
	rowTitle, ok := tt.Find("灵感收集")
	if !ok {
		t.Fatalf("missing trash row title: %v", tt.Texts())
	}
	tt.FingerDown(rowTitle.Center())
	tt.FingerUp(rowTitle.Center())
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if _, stillInTrash := tt.Find("恢复 灵感收集.md"); !stillInTrash {
		t.Fatalf("tapping row body while swipe actions were open unexpectedly restored item: %v", tt.Texts())
	}

	swipeOpen()
	phoneTap(t, tt, "移除")
	tt.Advance(500 * time.Millisecond)
	if !tt.HasText("这里什么都没有") {
		t.Fatalf("expected item to be forgotten from trash: %v", tt.Texts())
	}
}

func TestPhoneWideLandscapeEdgeSwipeAndBottomLeftUndo(t *testing.T) {
	// 1. Width > 740 centers phone-document; left-edge swipe on paper must still return home.
	a, tt := phoneTest(t, 844, 390)
	phoneTap(t, tt, a.doc.title())
	paper, ok := tt.Find("文档")
	if !ok {
		t.Fatalf("missing document surface: %v", tt.Texts())
	}
	if paper.X < 40 {
		t.Fatalf("expected document surface to be horizontally centered on 844px screen, got X=%v", paper.X)
	}
	y := paper.Center().Y
	fromX, toX := paper.X+2, paper.X+280
	tt.FingerDown(ui.Point{X: fromX, Y: y})
	for i := 1; i <= 6; i++ {
		tt.FingerMove(ui.Point{X: fromX + (toX-fromX)*float32(i)/6, Y: y})
		tt.Advance(16 * time.Millisecond)
	}
	tt.FingerUp(ui.Point{X: toX, Y: y})
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("空间菜单") {
		t.Fatalf("left-edge swipe on centered wide screen did not return home: %v", tt.Texts())
	}

	// 2. Narrow screen: left-edge swipe strip must not block tapping the bottom-left undo button.
	tt.Resize(320, 670)
	tt.Frame()
	phoneTap(t, tt, a.doc.title())
	before := a.doc.text()
	a.doc.ed.Focus()
	tt.Frame()
	tt.Type("edit-marker")
	tt.Frame()
	if a.doc.text() == before {
		t.Fatal("failed to insert text for undo test")
	}
	undoBtn, ok := tt.Find("撤销")
	if !ok {
		t.Fatalf("missing bottom undo button: %v", tt.Texts())
	}
	tapPt := ui.Point{X: undoBtn.X + 4, Y: undoBtn.Center().Y}
	tt.FingerDown(tapPt)
	tt.FingerUp(tapPt)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if a.doc.text() != before {
		t.Fatalf("bottom-left undo tap was blocked (text=%q, want=%q)", a.doc.text(), before)
	}
}

func TestPhoneCompactToTallSheetSwitchAndCleanup(t *testing.T) {
	a, tt := phoneTest(t, 390, 820)
	phoneTap(t, tt, "空间菜单")
	phoneTap(t, tt, "更改空间图标")
	if !a.spaceForm.open || a.spaceForm.edit != "icon" {
		t.Fatalf("expected spaceForm icon editor to be open, got %+v", a.spaceForm)
	}
	if !tt.HasText("表情符号") {
		t.Fatalf("expected icon picker sheet content, got %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if a.spaceForm.open {
		t.Fatal("expected spaceForm to be canceled when tall icon sheet closes")
	}
}

// Whatever the page is, the user can say which version stays.
func TestPhoneConflictOfEveryKind(t *testing.T) {
	for _, kind := range []string{"新建白板", "新建数据库", "源码", "文档"} {
		for _, press := range []string{"保留我的修改", "使用磁盘上的版本"} {
			t.Run(kind+" "+press, func(t *testing.T) {
				a, tt := phoneTest(t, 390, 820)
				if kind == "源码" || kind == "文档" {
					phoneTap(t, tt, "新建文档")
					tt.Type("芦苇")
					tt.Frame()
				} else {
					phoneTap(t, tt, "空间菜单")
					phoneTap(t, tt, kind)
				}
				if kind == "源码" {
					phoneTap(t, tt, "文档操作")
					phoneTap(t, tt, "源码")
				}
				if !a.savePhoneSession() {
					t.Fatal("setup: not saved")
				}
				d := a.doc
				full := filepath.Join(d.space.Root, filepath.FromSlash(d.rel))
				was, err := os.ReadFile(full)
				if err != nil {
					t.Fatal(err)
				}
				a.prefs.NoAutosave = true
				switch {
				case d.isWhiteboard():
					d.board.InsertDocCardAt(40, 40, "卡片", "还没保存")
				case d.isDatabase():
					if err := d.dbView.Store.SetTitle("还没保存"); err != nil {
						t.Fatal(err)
					}
				default:
					caretAtEnd(a, tt)
					tt.Type("还没保存")
				}
				tt.Frame()
				theirs := string(was) + "\n"
				if err := os.WriteFile(full, []byte(theirs), 0o600); err != nil {
					t.Fatal(err)
				}
				later := time.Now().Add(time.Hour)
				if err := os.Chtimes(full, later, later); err != nil {
					t.Fatal(err)
				}
				a.checkDisk()
				settle(tt)
				if !d.conflict {
					t.Fatal("setup: no conflict")
				}
				if b, ok := tt.AccessNamed(press); !ok || !tt.HasText("文件已在其他地方修改") || b.Bounds.W < 300 || b.Bounds.H < 44 || b.Bounds.Y+b.Bounds.H > 260 {
					t.Fatalf("nothing asks which version stays: %+v %q", b.Bounds, tt.Texts())
				}
				if tt.HasText("文件在别处改过，这里还有没保存的修改") {
					t.Fatal("the strip of a wide window shows, too")
				}
				if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" && press == "保留我的修改" {
					savePNG(t, filepath.Join(dir, "phone-conflict-"+kind+".png"), tt)
				}
				phoneTap(t, tt, press)
				settle(tt)
				if a.doc.conflict || tt.HasText("文件已在其他地方修改") {
					t.Fatal("the question stays")
				}
				// The file has the name of its title, which may be another now.
				b, err := os.ReadFile(filepath.Join(d.space.Root, filepath.FromSlash(a.doc.rel)))
				if err != nil {
					t.Fatal(err)
				}
				if kept := string(b) != theirs && strings.Contains(string(b), "还没保存"); kept != (press == "保留我的修改") {
					t.Fatalf("got %.200q", b)
				}

				// The phone shows no versions, but what was deleted recently.
				items, err := a.bin.List(time.Now())
				if err != nil || len(items) != 1 {
					t.Fatalf("kept %v, %v", items, err)
				}
				other, err := os.ReadFile(filepath.Join(a.bin.Dir, items[0].ID, "item"))
				if err != nil {
					t.Fatal(err)
				}
				if mine := string(other) != theirs && strings.Contains(string(other), "还没保存"); mine != (press != "保留我的修改") {
					t.Fatalf("the copy is %.200q", other)
				}
				if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" && kind == "文档" {
					savePNG(t, filepath.Join(dir, "phone-conflict-kept-"+press+".png"), tt)
				}
				if !tt.HasText("已经放进「最近删除」") {
					t.Fatalf("nothing tells of the copy: %q", tt.Texts())
				}
				phoneTap(t, tt, "查看")
				settle(tt)
				if !a.library.open || a.library.page != libTrash || !tt.HasText("恢复") {
					t.Fatalf("the copy does not show: %q", tt.Texts())
				}
			})
		}
	}
}

func TestPhoneEditorTouchScrollNoIMESelectionAndEdgeBack(t *testing.T) {
	a, tt := phoneTest(t, 390, 820)
	var b strings.Builder
	b.WriteString("# 长文档浏览测试\n\n")
	for i := 1; i <= 18; i++ {
		b.WriteString("这是一段用于测试 Android 手型滑动浏览与输入法控制的普通正文内容，确保下滑不会误触发选择复制或弹出软键盘。Alpha Beta Gamma Delta.\n\n")
	}
	b.WriteString("- [ ] 待办事项检查项\n\n")
	b.WriteString("```go\npackage main\n\nfunc main() {\n\tprintln(\"hello world from a very wide line that might scroll horizontally on phone\")\n}\n```\n\n")
	b.WriteString("| 列一 | 列二 |\n| --- | --- |\n| 单元格一 | 单元格二 |\n\n")
	for i := 1; i <= 14; i++ {
		b.WriteString("尾部补充段落内容，保证文档拥有充足的垂直滚动空间，方便验证惯性滑动、只读浏览和长按复制。\n\n")
	}
	if err := vault.Write(root(a), "长文档浏览.md", b.String()); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()

	// 1. Open an existing long document via phone UI (starts unfocused, browse mode).
	phoneTap(t, tt, "长文档浏览")
	d := a.doc
	if d == nil || d.ed == nil {
		t.Fatal("expected opened document editor")
	}
	if active, _ := tt.TextInputActive(); active {
		t.Fatal("opening an existing doc on phone must not activate IME")
	}
	if d.ed.Scroll.Y() != 0 {
		t.Fatalf("expected initial scroll Y=0, got %v", d.ed.Scroll.Y())
	}

	dragVertical := func(x, fromY, toY float32, steps int, stepDT time.Duration) {
		tt.FingerDown(ui.Point{X: x, Y: fromY})
		for i := 1; i <= steps; i++ {
			f := float32(i) / float32(steps)
			tt.FingerMove(ui.Point{X: x, Y: fromY + (toY-fromY)*f})
			tt.Advance(stepDT)
		}
		tt.FingerUp(ui.Point{X: x, Y: toY})
		tt.Frame()
	}

	// 2. Fast vertical finger drag scrolls and coasts with fling inertia,
	// without selecting text or summoning the soft keyboard.
	dragVertical(200, 620, 220, 8, 12*time.Millisecond)
	yAtLift := d.ed.Scroll.Y()
	if yAtLift <= 0 {
		t.Fatalf("expected vertical finger drag to scroll down, got Y=%v", yAtLift)
	}
	if d.ed.Anchor != d.ed.Caret {
		t.Fatalf("vertical drag created selection: Anchor=%d Caret=%d", d.ed.Anchor, d.ed.Caret)
	}
	if active, _ := tt.TextInputActive(); active {
		t.Fatal("vertical drag must not activate IME")
	}
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	yAfterFling := d.ed.Scroll.Y()
	if yAfterFling <= yAtLift {
		t.Fatalf("expected fling inertia after lift: lift=%v after=%v", yAtLift, yAfterFling)
	}
	if d.ed.Anchor != d.ed.Caret {
		t.Fatalf("fling created selection: Anchor=%d Caret=%d", d.ed.Anchor, d.ed.Caret)
	}
	if active, _ := tt.TextInputActive(); active {
		t.Fatal("fling must not activate IME")
	}

	// 3. Tapping during active fling stops the fling without summoning IME;
	// a clean tap once at rest places caret and summons IME.
	// Vertical drag while composing + IME insets scrolls without losing composition/selection/IME.
	tapPt := ui.Point{X: 160, Y: 220}
	tt.FingerDown(tapPt)
	tt.FingerUp(tapPt)
	tt.Frame()
	if active, _ := tt.TextInputActive(); active {
		t.Fatal("tap to stop active fling must not activate IME")
	}
	yStopped := d.ed.Scroll.Y()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if d.ed.Scroll.Y() != yStopped {
		t.Fatalf("expected fling to stop after tap: stopped=%v after=%v", yStopped, d.ed.Scroll.Y())
	}
	tt.FingerDown(tapPt)
	tt.FingerUp(tapPt)
	tt.Frame()
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("clean tap on editable text should activate IME")
	}
	tt.Compose("zhong", 5)
	tt.SetInsets(30, 0, 280, 0)
	tt.Frame()
	if !d.ed.Composing() {
		t.Fatal("expected active IME composition after insets")
	}
	selAnchor, selCaret := d.ed.Anchor, d.ed.Caret
	scrollBefore := d.ed.Scroll.Y()
	dragVertical(200, 380, 180, 6, 16*time.Millisecond)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if d.ed.Scroll.Y() <= scrollBefore {
		t.Fatalf("expected scroll while composing: before=%v after=%v", scrollBefore, d.ed.Scroll.Y())
	}
	if !d.ed.Composing() {
		t.Fatal("vertical scroll dropped active IME composition")
	}
	if d.ed.Anchor != selAnchor || d.ed.Caret != selCaret {
		t.Fatalf("vertical scroll altered selection while composing: got (%d,%d), want (%d,%d)", d.ed.Anchor, d.ed.Caret, selAnchor, selCaret)
	}
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("vertical scroll dismissed active IME while editing")
	}

	// Reset insets before testing read-only lock & long-press copy.
	tt.SetInsets(0, 0, 0, 0)
	tt.Frame()

	// 4. Locking document to ReadOnly dismisses IME; drag scrolls without selection/IME;
	// 500ms long-press selects a word without summoning IME and offers Copy.
	phoneTap(t, tt, "锁定文档（只读）")
	if !d.ed.ReadOnly {
		t.Fatal("expected document to be locked ReadOnly")
	}
	if active, _ := tt.TextInputActive(); active {
		t.Fatal("locking document ReadOnly must dismiss IME")
	}
	roScrollBefore := d.ed.Scroll.Y()
	dragVertical(200, 600, 260, 6, 16*time.Millisecond)
	tt.Advance(3 * time.Second)
	tt.Frame()
	if d.ed.Scroll.Y() <= roScrollBefore {
		t.Fatalf("expected vertical scroll in ReadOnly: before=%v after=%v", roScrollBefore, d.ed.Scroll.Y())
	}
	if d.ed.Anchor != d.ed.Caret {
		t.Fatalf("ReadOnly vertical drag created selection: Anchor=%d Caret=%d", d.ed.Anchor, d.ed.Caret)
	}
	if active, _ := tt.TextInputActive(); active {
		t.Fatal("ReadOnly vertical drag must not activate IME")
	}

	// Long-press on body text in ReadOnly selects a word without summoning IME.
	holdPt := ui.Point{X: 160, Y: 220}
	tt.FingerDown(holdPt)
	tt.Advance(600 * time.Millisecond)
	tt.FingerUp(holdPt)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if d.ed.Anchor == d.ed.Caret {
		t.Fatalf("500ms long-press in ReadOnly did not select a word (Anchor=Caret=%d)", d.ed.Caret)
	}
	if active, _ := tt.TextInputActive(); active {
		t.Fatal("long-press selection in ReadOnly must not activate IME")
	}
	if _, ok := tt.Find("复制"); !ok {
		t.Fatalf("expected Copy action in phone selection bar after long-press, got texts=%v", tt.Texts())
	}

	// 5. Left-edge rightward swipe still dismisses the document back to home.
	tt.FingerDown(ui.Point{X: 12, Y: 320})
	for i := 1; i <= 6; i++ {
		tt.FingerMove(ui.Point{X: 12 + float32(i)*40, Y: 320})
		tt.Advance(16 * time.Millisecond)
	}
	tt.FingerUp(ui.Point{X: 252, Y: 320})
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("空间菜单") {
		t.Fatalf("left-edge swipe did not return home: %v", tt.Texts())
	}
}

func TestPhoneEditorOnePlusPad2Regressions(t *testing.T) {
	a, tt := phoneTest(t, 390, 820)
	var b strings.Builder
	b.WriteString("# 平板回归测试\n\n")
	for i := 1; i <= 24; i++ {
		b.WriteString("Alpha Beta Gamma Delta Epsilon Zeta Eta Theta Iota Kappa Lambda Mu Nu Xi Omicron.\n\n")
	}
	if err := vault.Write(root(a), "平板回归.md", b.String()); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()

	phoneTap(t, tt, "平板回归")
	d := a.doc
	if d == nil || d.ed == nil {
		t.Fatal("expected opened document editor")
	}

	// 1. Rapid second swipe (within double-click window so Clicks >= 2) must
	// scroll without selecting text or summoning IME.
	swipe := func(x, fromY, toY float32) {
		tt.FingerDown(ui.Point{X: x, Y: fromY})
		for i := 1; i <= 5; i++ {
			f := float32(i) / 5
			tt.FingerMove(ui.Point{X: x, Y: fromY + (toY-fromY)*f})
			tt.Advance(10 * time.Millisecond)
		}
		tt.FingerUp(ui.Point{X: x, Y: toY})
	}
	swipe(200, 560, 320)
	yAfterFirst := d.ed.Scroll.Y()
	// Start second swipe immediately at the same area (< 300ms) so Clicks >= 2.
	tt.Advance(20 * time.Millisecond)
	tt.FingerDown(ui.Point{X: 200, Y: 325})
	tt.FingerMove(ui.Point{X: 200, Y: 280})
	tt.FingerMove(ui.Point{X: 200, Y: 200})
	tt.Advance(16 * time.Millisecond)
	tt.FingerUp(ui.Point{X: 200, Y: 200})
	tt.Frame()
	if d.ed.Scroll.Y() <= yAfterFirst {
		t.Fatalf("rapid second swipe did not scroll: first=%v second=%v", yAfterFirst, d.ed.Scroll.Y())
	}
	if d.ed.Anchor != d.ed.Caret {
		t.Fatalf("rapid second swipe accidentally selected text: Anchor=%d Caret=%d", d.ed.Anchor, d.ed.Caret)
	}
	if active, _ := tt.TextInputActive(); active {
		t.Fatal("rapid second swipe must not activate IME")
	}
	// Let any fling settle before tapping into edit mode.
	tt.Advance(4 * time.Second)
	tt.Frame()

	// 2. Clean tap enters edit mode (IME active).
	// First, long-pressing directly on the active caret keeps the collapsed caret
	// and opens caretMenu without calling selectWord or summoning IME.
	tapPt := ui.Point{X: 140, Y: 260}
	tt.FingerDown(tapPt)
	tt.FingerUp(tapPt)
	tt.Frame()
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("clean tap on editable text should activate IME")
	}
	if items, _ := tt.EditMenu(); len(items) != 0 {
		t.Fatalf("expected no native EditMenu on single tap, got %v", items)
	}
	// Second tap on same caret must also not pop native EditMenu.
	tt.FingerDown(tapPt)
	tt.FingerUp(tapPt)
	tt.Frame()
	if items, _ := tt.EditMenu(); len(items) != 0 {
		t.Fatalf("expected no native EditMenu on second tap, got %v", items)
	}

	caretBeforeHold := d.ed.Caret
	tt.FingerDown(tapPt)
	tt.Advance(600 * time.Millisecond)
	tt.FingerUp(tapPt)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if d.ed.Anchor != d.ed.Caret || d.ed.Caret != caretBeforeHold {
		t.Fatalf("long-pressing existing caret should keep collapsed caret %d, got (%d,%d)", caretBeforeHold, d.ed.Anchor, d.ed.Caret)
	}
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("existing-caret long-press menu should preserve active IME while editing")
	}
	if items, _ := tt.EditMenu(); len(items) != 0 {
		t.Fatalf("expected empty native EditMenu on caretMenu, got %v", items)
	}
	if _, ok := tt.Find("全选"); !ok {
		t.Fatalf("expected Select All in caretMenu on non-empty doc, got %v", tt.Texts())
	}

	// Re-enter edit mode, then long-press a word >20 DIP away from the active caret
	// to verify word selection, single phoneSelectionBar, and ArcMD teardrop handle drag.
	tt.FingerDown(tapPt)
	tt.FingerUp(tapPt)
	tt.Frame()
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("expected tap to re-enter edit mode")
	}
	surfaceRect, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing editor surface")
	}
	wordPt := ui.Point{X: tapPt.X + 90, Y: tapPt.Y}
	foundWord := false
	caretR, _, hasCaretR := d.ed.BoundsForRange(ui.TextInputRange{Start: d.ed.Caret, End: d.ed.Caret})
	for off := max(0, d.ed.Caret-80); off < min(d.ed.Len()-4, d.ed.Caret+240); off++ {
		r0, _, ok0 := d.ed.BoundsForRange(ui.TextInputRange{Start: off, End: off})
		r1, _, ok1 := d.ed.BoundsForRange(ui.TextInputRange{Start: off + 1, End: off + 1})
		if !ok0 || !ok1 || r0.H <= 0 || r0.Y != r1.Y || r1.X <= r0.X+3 {
			continue
		}
		if hasCaretR && abs32(r0.X-caretR.X) <= 30 && abs32(r0.Y-caretR.Y) <= 30 {
			continue
		}
		cand := ui.Point{X: surfaceRect.X + (r0.X+r1.X)/2, Y: surfaceRect.Y + r0.Y + r0.H/2}
		if cand.X >= 30 && cand.X <= 360 && cand.Y >= 80 && cand.Y <= 700 {
			wordPt = cand
			foundWord = true
			break
		}
	}
	if !foundWord {
		t.Fatalf("failed to locate a glyph >30 DIP away from caret %d (caretR=%+v, surface=%+v)", d.ed.Caret, caretR, surfaceRect)
	}
	tt.FingerDown(wordPt)
	tt.Advance(600 * time.Millisecond)
	tt.FingerUp(wordPt)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if d.ed.Anchor == d.ed.Caret {
		t.Fatalf("edit-mode long-press on word %+v did not select a word (Anchor=Caret=%d)", wordPt, d.ed.Caret)
	}
	if active, _ := tt.TextInputActive(); active {
		t.Fatal("edit-mode long-press selection must deactivate IME so ArcMD handles own selection")
	}
	if items, _ := tt.EditMenu(); len(items) != 0 {
		t.Fatalf("expected empty native EditMenu alongside phoneSelectionBar, got %v", items)
	}
	if _, ok := tt.Find("复制"); !ok {
		t.Fatalf("expected Copy in phoneSelectionBar after edit-mode long-press, got %v", tt.Texts())
	}

	// Drag the end teardrop handle to extend selection rather than scrolling.
	sel := d.ed.Selection().Range
	endR, _, ok := d.ed.BoundsForRange(ui.TextInputRange{Start: sel.End, End: sel.End})
	if !ok {
		t.Fatal("missing selection end bounds")
	}
	handleStart := ui.Point{X: surfaceRect.X + endR.X + 9, Y: surfaceRect.Y + endR.Y + endR.H + 11}
	handleEnd := ui.Point{X: surfaceRect.X + endR.X + 80, Y: handleStart.Y + 42}
	scrollBeforeDrag := d.ed.Scroll.Y()
	initialEnd := max(d.ed.Anchor, d.ed.Caret)
	tt.FingerDown(handleStart)
	tt.FingerMove(ui.Point{X: handleStart.X + 40, Y: handleStart.Y + 20})
	tt.FingerMove(handleEnd)
	tt.FingerUp(handleEnd)
	tt.Frame()
	if d.ed.Scroll.Y() != scrollBeforeDrag {
		t.Fatalf("dragging teardrop handle scrolled page: before=%v after=%v", scrollBeforeDrag, d.ed.Scroll.Y())
	}
	if max(d.ed.Anchor, d.ed.Caret) <= initialEnd {
		t.Fatalf("dragging end teardrop handle did not extend selection: beforeEnd=%d after=(%d,%d)", initialEnd, d.ed.Anchor, d.ed.Caret)
	}
	if items, _ := tt.EditMenu(); len(items) != 0 {
		t.Fatalf("expected empty native EditMenu after handle drag, got %v", items)
	}

	// 3. Hardware keyboard editing key after touch scroll on editable phone doc
	// wakes TextInputActive() == true.
	phoneTap(t, tt, "返回")
	phoneTap(t, tt, "平板回归")
	swipe(200, 560, 320)
	tt.Advance(3 * time.Second)
	tt.Frame()
	if active, _ := tt.TextInputActive(); active {
		t.Fatal("expected IME suppressed after touch scroll in browse mode")
	}
	tt.Key(0, ui.KeyA)
	tt.Frame()
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("hardware keyboard editing key should wake TextInputActive on editable phone doc")
	}
}

func TestPhoneEditorPR538HandleVsEdgeBackAndEmptyDocPaste(t *testing.T) {
	a, tt := phoneTest(t, 390, 820)
	if err := vault.Write(root(a), "行首手柄.md", "人工智能改变了日常写作和知识管理的方式，长按行首可以拖动左侧选择手柄。\n\n第二段文字用于提供页面高度。\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()

	// 1. Line-start left teardrop handle must beat phone-edge-back on 36 DIP and 144 DIP drags.
	phoneTap(t, tt, "行首手柄")
	d := a.doc
	if d == nil || d.ed == nil {
		t.Fatal("expected opened document editor")
	}
	surfaceRect, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing editor surface")
	}
	firstChar, _, ok := d.ed.BoundsForRange(ui.TextInputRange{Start: 0, End: 1})
	if !ok {
		t.Fatal("missing first character bounds")
	}
	longPressStart := func() ui.Point {
		pt := ui.Point{X: surfaceRect.X + firstChar.X + max(2, firstChar.W/2), Y: surfaceRect.Y + firstChar.Y + firstChar.H/2}
		tt.FingerDown(pt)
		tt.Advance(650 * time.Millisecond)
		tt.FingerUp(pt)
		tt.Advance(80 * time.Millisecond)
		tt.Frame()
		if d.ed.Anchor == d.ed.Caret {
			t.Fatalf("long-press at line start did not select text (Anchor=Caret=%d)", d.ed.Caret)
		}
		sel := d.ed.Selection().Range
		sr, _, ok := d.ed.BoundsForRange(ui.TextInputRange{Start: sel.Start, End: sel.Start})
		if !ok {
			t.Fatal("missing selection start bounds")
		}
		// Match left teardrop knob center (touchHandleRadius = 9).
		knob := ui.Point{X: surfaceRect.X + sr.X - 9, Y: surfaceRect.Y + sr.Y + sr.H + 11}
		if !d.ed.HitsTouchSelectionHandle(knob) {
			t.Fatalf("expected left handle knob %+v to satisfy HitsTouchSelectionHandle (surface=%+v, startR=%+v)", knob, surfaceRect, sr)
		}
		return knob
	}
	dragRight := func(from ui.Point, dx float32) {
		tt.FingerDown(from)
		for i := 1; i <= 6; i++ {
			tt.FingerMove(ui.Point{X: from.X + dx*float32(i)/6, Y: from.Y})
			tt.Advance(16 * time.Millisecond)
		}
		tt.FingerUp(ui.Point{X: from.X + dx, Y: from.Y})
		tt.Advance(200 * time.Millisecond)
		tt.Frame()
	}

	leftKnob := longPressStart()
	// Confirm the line-start handle actually sits inside the 26 DIP left edge-back zone.
	if leftKnob.X > 26 {
		t.Fatalf("expected line-start left handle inside phone-edge-back strip (<=26 DIP), got X=%v", leftKnob.X)
	}
	beforeSel := d.ed.Selection().Range
	dragRight(leftKnob, 36)
	if !tt.HasText("返回") {
		t.Fatal("36 DIP drag on left handle unexpectedly left editor")
	}
	if afterSel := d.ed.Selection().Range; afterSel == beforeSel {
		t.Fatalf("36 DIP drag on left handle did not adjust selection (remained %+v)", beforeSel)
	}

	// Re-select at line start and drag right 144 DIP (well past edge-back threshold).
	leftKnob = longPressStart()
	dragRight(leftKnob, 144)
	if !tt.HasText("返回") {
		t.Fatal("144 DIP drag on left handle triggered phone-edge-back navigation")
	}

	// Normal left-edge swipe outside any handle must still navigate home.
	dragRight(ui.Point{X: 12, Y: 600}, 240)
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("空间菜单") {
		t.Fatalf("left-edge swipe outside handle did not return home: %v", tt.Texts())
	}

	// 2. Empty doc long-press shows Paste in phoneSelectionBar (no native EditMenu).
	const clipText = "从剪贴板粘贴的内容"
	tt.SetClipboard(clipText)
	phoneTap(t, tt, "新建文档")
	if a.doc == nil || a.doc.ed == nil {
		t.Fatal("new document did not open")
	}
	emptySurface, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing editor surface on new doc")
	}
	holdPt := ui.Point{X: emptySurface.X + 80, Y: emptySurface.Y + 60}
	tt.FingerDown(holdPt)
	tt.Advance(650 * time.Millisecond)
	tt.FingerUp(holdPt)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if items, _ := tt.EditMenu(); len(items) != 0 {
		t.Fatalf("expected empty native EditMenu on empty doc long-press, got %v", items)
	}
	if _, ok := tt.Find("粘贴"); !ok {
		t.Fatalf("expected Paste in phoneSelectionBar on empty doc long-press, got texts=%v", tt.Texts())
	}
	phoneTap(t, tt, "粘贴")
	if got := a.doc.text(); !strings.Contains(got, clipText) {
		t.Fatalf("expected clipboard text %q pasted into new doc, got %q", clipText, got)
	}
}

func TestPhoneEditorPhase7CaretMenuAndStopFling(t *testing.T) {
	a, tt := phoneTest(t, 390, 820)
	var b strings.Builder
	b.WriteString("短行\n\n")
	for i := 1; i <= 26; i++ {
		b.WriteString("这是用于验证只读模式惯性停止与行尾空白长按菜单的段落内容，确保交互行为自然可靠。\n\n")
	}
	if err := vault.Write(root(a), "第七阶段.md", b.String()); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()

	const clipText = "剪贴板文本"
	tt.SetClipboard(clipText)

	phoneTap(t, tt, "第七阶段")
	d := a.doc
	if d == nil || d.ed == nil {
		t.Fatal("expected opened document editor")
	}
	if active, _ := tt.TextInputActive(); active {
		t.Fatal("opening existing doc must not activate IME")
	}

	// 1. Unfocused line-end blank space long-press focuses and opens caretMenu
	// with Paste without selecting the short line or summoning IME.
	surfaceRect, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing editor surface")
	}
	firstChar, _, ok := d.ed.BoundsForRange(ui.TextInputRange{Start: 0, End: 1})
	if !ok {
		t.Fatal("missing first character bounds")
	}
	blankPt := ui.Point{X: surfaceRect.X + 300, Y: surfaceRect.Y + firstChar.Y + firstChar.H/2}
	tt.FingerDown(blankPt)
	tt.Advance(650 * time.Millisecond)
	tt.FingerUp(blankPt)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if d.ed.Anchor != d.ed.Caret {
		t.Fatalf("line-end blank long-press should not select word: Anchor=%d Caret=%d", d.ed.Anchor, d.ed.Caret)
	}
	if active, _ := tt.TextInputActive(); active {
		t.Fatal("unfocused blank long-press caretMenu must not activate IME")
	}
	if items, _ := tt.EditMenu(); len(items) != 0 {
		t.Fatalf("expected empty native EditMenu on blank long-press, got %v", items)
	}
	if _, ok := tt.Find("粘贴"); !ok {
		t.Fatalf("expected Paste in caretMenu after unfocused line-end blank long-press, got texts=%v", tt.Texts())
	}

	// 2. Tapping a bottom editBar button (calls ed.Focus()) dismisses caretMenu.
	phoneTap(t, tt, "加粗")
	if _, ok := tt.Find("粘贴"); ok {
		t.Fatalf("expected editBar bold tap (ed.Focus) to dismiss caretMenu, got texts=%v", tt.Texts())
	}

	// 3. ReadOnly mode fling -> tap-to-stop-fling stops fling without selecting or summoning IME.
	phoneTap(t, tt, "锁定文档（只读）")
	if !d.ed.ReadOnly {
		t.Fatal("expected document to be locked ReadOnly")
	}
	tt.FingerDown(ui.Point{X: 200, Y: 620})
	for i := 1; i <= 8; i++ {
		f := float32(i) / 8
		tt.FingerMove(ui.Point{X: 200, Y: 620 - 400*f})
		tt.Advance(12 * time.Millisecond)
	}
	tt.FingerUp(ui.Point{X: 200, Y: 220})
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	yDuringFling := d.ed.Scroll.Y()
	if yDuringFling <= 0 {
		t.Fatalf("expected ReadOnly swipe to scroll and fling, got Y=%v", yDuringFling)
	}
	stopPt := ui.Point{X: 180, Y: 260}
	tt.FingerDown(stopPt)
	tt.FingerUp(stopPt)
	tt.Frame()
	yStopped := d.ed.Scroll.Y()
	if d.ed.Anchor != d.ed.Caret {
		t.Fatalf("ReadOnly tap-to-stop-fling selected text: Anchor=%d Caret=%d", d.ed.Anchor, d.ed.Caret)
	}
	if active, _ := tt.TextInputActive(); active {
		t.Fatal("ReadOnly tap-to-stop-fling must not activate IME")
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if d.ed.Scroll.Y() != yStopped {
		t.Fatalf("expected ReadOnly fling to remain stopped after tap: stopped=%v after=%v", yStopped, d.ed.Scroll.Y())
	}
}

func TestPhoneEditorPhase8EditModePasteAndEdges(t *testing.T) {
	a, tt := phoneTest(t, 390, 820)
	const body = "Alpha Beta Gamma Delta Epsilon Zeta Eta Theta Iota Kappa Lambda Mu Nu Xi Omicron Pi Rho Sigma Tau Upsilon.\n\n"
	if err := vault.Write(root(a), "第八阶段.md", body); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()

	const clipText = "PASTE_ME"
	tt.SetClipboard(clipText)

	phoneTap(t, tt, "第八阶段")
	d := a.doc
	if d == nil || d.ed == nil {
		t.Fatal("expected opened document editor")
	}
	surfaceRect, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing editor surface")
	}

	// Find a glyph on line 1 and enter edit mode (soft keyboard open).
	r0, _, ok0 := d.ed.BoundsForRange(ui.TextInputRange{Start: 0, End: 0})
	r1, _, ok1 := d.ed.BoundsForRange(ui.TextInputRange{Start: 1, End: 1})
	if !ok0 || !ok1 || r0.H <= 0 {
		t.Fatalf("missing line 1 glyph bounds: r0=%+v r1=%+v", r0, r1)
	}
	line1Pt := ui.Point{X: surfaceRect.X + (r0.X+r1.X)/2, Y: surfaceRect.Y + r0.Y + r0.H/2}
	tt.FingerDown(line1Pt)
	tt.FingerUp(line1Pt)
	tt.Frame()
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("clean tap on line 1 should activate IME")
	}

	// Hardware keyboard input keeps edit mode active.
	tt.Key(0, ui.KeyRight)
	tt.Type("ok")
	tt.Frame()
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("expected IME active after hardware keyboard typing")
	}

	// 1. Long-pressing the inline caret opens caretMenu ("粘贴") while keeping IME active.
	caretPos := d.ed.Caret
	caretR, _, ok := d.ed.BoundsForRange(ui.TextInputRange{Start: caretPos, End: caretPos})
	if !ok {
		t.Fatalf("missing caret bounds at %d", caretPos)
	}
	caretPt := ui.Point{X: surfaceRect.X + caretR.X, Y: surfaceRect.Y + caretR.Y + caretR.H/2}
	tt.FingerDown(caretPt)
	tt.Advance(650 * time.Millisecond)
	tt.FingerUp(caretPt)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if d.ed.Anchor != d.ed.Caret || d.ed.Caret != caretPos {
		t.Fatalf("inline caret long-press should keep collapsed caret %d, got (%d,%d)", caretPos, d.ed.Anchor, d.ed.Caret)
	}
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("inline caret long-press in edit mode must keep IME active")
	}
	if items, _ := tt.EditMenu(); len(items) != 0 {
		t.Fatalf("expected empty native EditMenu on inline caret menu, got %v", items)
	}
	if _, ok := tt.Find("粘贴"); !ok {
		t.Fatalf("expected Paste in caretMenu after hardware typing, got texts=%v", tt.Texts())
	}

	// 2. Re-long-pressing the same caret while caretMenu is already open keeps caretMenu.
	tt.FingerDown(caretPt)
	tt.Advance(650 * time.Millisecond)
	tt.FingerUp(caretPt)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if d.ed.Anchor != d.ed.Caret || d.ed.Caret != caretPos {
		t.Fatalf("re-long-press on open caretMenu should keep collapsed caret %d, got (%d,%d)", caretPos, d.ed.Anchor, d.ed.Caret)
	}
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("re-long-press on open edit-mode caretMenu must keep IME active")
	}
	if _, ok := tt.Find("粘贴"); !ok {
		t.Fatalf("expected Paste to remain visible after re-long-pressing caretMenu, got texts=%v", tt.Texts())
	}

	// 3. Tapping "粘贴" inserts clipboard text and dismisses caretMenu.
	phoneTap(t, tt, "粘贴")
	if !strings.Contains(a.doc.text(), clipText) {
		t.Fatalf("expected pasted text %q in doc, got %q", clipText, a.doc.text())
	}
	if _, ok := tt.Find("粘贴"); ok {
		t.Fatalf("expected caretMenu dismissed after pasting, got texts=%v", tt.Texts())
	}

	// 4. Two adjacent wrapped lines: caret on line 1, long-pressing directly below
	// on line 2 selects the word on line 2 instead of opening line 1's caretMenu.
	tt.FingerDown(line1Pt)
	tt.FingerUp(line1Pt)
	tt.Frame()
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("expected IME active after tapping line 1")
	}
	c1, _, ok := d.ed.BoundsForRange(ui.TextInputRange{Start: d.ed.Caret, End: d.ed.Caret})
	if !ok {
		t.Fatal("missing line 1 caret bounds")
	}
	var line2Pt ui.Point
	foundLine2 := false
	for off := d.ed.Caret + 1; off < d.ed.Len()-1; off++ {
		g0, _, ok0 := d.ed.BoundsForRange(ui.TextInputRange{Start: off, End: off})
		g1, _, ok1 := d.ed.BoundsForRange(ui.TextInputRange{Start: off + 1, End: off + 1})
		if !ok0 || !ok1 || g0.Y <= c1.Y+1 || g0.Y != g1.Y || g1.X <= g0.X+2 {
			continue
		}
		if g0.Y > c1.Y+c1.H+10 {
			break
		}
		midX := (g0.X + g1.X) / 2
		if abs32(midX-c1.X) <= 12 {
			line2Pt = ui.Point{X: surfaceRect.X + midX, Y: surfaceRect.Y + g0.Y + g0.H/2}
			foundLine2 = true
			break
		}
	}
	if !foundLine2 {
		t.Fatalf("could not find wrapped line 2 glyph directly below line 1 caret %+v", c1)
	}
	tt.FingerDown(line2Pt)
	tt.Advance(650 * time.Millisecond)
	tt.FingerUp(line2Pt)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if d.ed.Anchor == d.ed.Caret {
		t.Fatalf("long-pressing line 2 directly below line 1 caret %+v did not select a word (Anchor=Caret=%d)", c1, d.ed.Caret)
	}
	selStartR, _, ok := d.ed.BoundsForRange(ui.TextInputRange{Start: min(d.ed.Anchor, d.ed.Caret), End: min(d.ed.Anchor, d.ed.Caret)})
	if !ok || selStartR.Y <= c1.Y+1 {
		t.Fatalf("expected selection on line 2 below c1.Y=%v, got selStartR=%+v", c1.Y, selStartR)
	}
}

package app

import (
	"path/filepath"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/egoist/mygo/ui"
)

var gitWayShots = []struct {
	name string
	way  gitOwner
	do   func(d *gitWays)
}{
	{"pick", gitEach, func(d *gitWays) { d.unused(); d.show() }},
	{"pickshared", gitEach, func(d *gitWays) { d.unused(); d.show(); d.click("所有空间共用一个仓库") }},
	{"off", gitEach, func(d *gitWays) { d.named(); d.show(); d.visit(d.diary) }},
	{"each", gitEach, func(d *gitWays) { d.changes(3); d.named(); d.show() }},
	{"shared", gitShared, func(d *gitWays) { d.changesInAll(); d.named(); d.show() }},
	{"outside", gitShared, func(d *gitWays) { d.named(); d.show(); d.visit(d.books) }},
	{"outsideoff", gitShared, func(d *gitWays) { d.named(); d.show(); d.noRepository(d.books); d.visit(d.books) }},
	{"movein", gitShared, func(d *gitWays) { d.named(); d.show(); d.visit(d.books); d.click("移进主目录…") }},
	{"menu", gitEach, func(d *gitWays) {
		d.named()
		d.show()
		d.click("版本控制的更多操作")
		d.must(d.tt.Hover("Git 仓库"))
		d.settle()
	}},
	{"toshared", gitEach, func(d *gitWays) { d.named(); d.changes(3); d.show(); d.ask(gitShared) }},
	{"toeach", gitShared, func(d *gitWays) { d.named(); d.show(); d.ask(gitEach) }},
	{"changed", gitEach, func(d *gitWays) { d.named(); d.show(); d.ask(gitShared); d.press("切换"); d.settle() }},
	{"stop", gitEach, func(d *gitWays) { d.conflict(); d.ask(gitShared) }},
	{"back", gitShared, func(d *gitWays) {
		d.commitInWork()
		d.named()
		d.show()
		d.a.gitRewind(d.at("更新灰度范围"), ui.Element{})
		d.settle()
	}},
	{"misfit", gitEach, func(d *gitWays) { d.remoteOfAll() }},
	{"misfitone", gitShared, func(d *gitWays) { d.remoteOfOne() }},
	{"settings", gitEach, func(d *gitWays) {
		d.named()
		d.show()
		d.a.settingsTab, d.a.settingsOpen = tabSpaces, true
		d.a.modelChanged()
		d.settle()
	}},
	{"buttons", gitEach, func(d *gitWays) {
		d.tt.SetTitleBar(ui.TitleBar{Height: 46, Right: 138})
		d.changes(3)
		d.named()
		d.show()
	}},
}

func TestGitWaySnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render the two ways to have repositories")
	for _, shot := range gitWayShots {
		for _, bottom := range []bool{false, true} {
			for _, dark := range []bool{false, true} {
				name := "gitway-" + shot.name + "-" + map[bool]string{false: "right", true: "bottom"}[bottom] + "-" + map[bool]string{false: "light", true: "dark"}[dark]
				t.Run(name, func(t *testing.T) {
					d := newGitWays(t, shot.way)
					d.tt.Resize(1360, 820)
					d.tt.SetScale(2)
					d.tt.SetDark(dark)
					if bottom {
						d.a.prefs.PanelPlace = prefs.PanelBottom
					}
					shot.do(d)
					savePNG(t, filepath.Join(dir, name+".png"), d.tt)
				})
			}
		}
	}
}

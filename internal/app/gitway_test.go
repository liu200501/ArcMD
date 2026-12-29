package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/spacegit"
	"github.com/egoist/mygo/ui"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// gitWays is a gitDemo with more spaces: two in the main folder, and books
// somewhere else.
type gitWays struct {
	*gitDemo
	home, work, diary, books *space.Space
}

// newGitWays has repositories of one kind. With one for each space, that of the
// diary is not made yet.
func newGitWays(t *testing.T, way gitOwner) *gitWays {
	t.Helper()
	gitFor(t, way)
	d := &gitWays{gitDemo: newGitDemo(t)}
	d.home = d.a.state.ActiveSpace()
	add := func(name, icon, dir string, color string) *space.Space {
		writeGitTestDoc(t, dir, name+"清单.md", gitLines(name+"清单", 6))
		sp := d.a.state.Add(name, dir)
		sp.Icon = icon
		theme := space.NewTheme(0)
		theme.Colors, theme.Noise = []string{color}, 0
		sp.SetTheme(theme)
		return sp
	}
	d.work = add("工作", "💼", filepath.Join(d.a.gitMain(), "Work"), "#C98B5A")
	d.diary = add("日记", "📔", filepath.Join(d.a.gitMain(), "Diary"), "#7BAE7F")
	d.books = add("读书笔记", "📚", filepath.Join(t.TempDir(), "Books"), "#A58BD6")
	d.must(spacegit.Init(d.books.Root))
	if way == gitEach {
		d.must(spacegit.Init(d.work.Root))
		d.must(spacegit.SetRemote(d.work.Root, "origin", "https://example.com/studio/work.git"))
	} else {
		_, err := d.a.writeGitSpacesManifest()
		d.must(err)
		d.commit("新建三个空间", "", "林夏", time.Date(2026, 10, 14, 19, 2, 0, 0, time.Local))
	}
	d.a.saveState()
	return d
}

// unused takes every repository away, as before Git is first used.
func (d *gitWays) unused() {
	d.t.Helper()
	d.write(gitDemoMinutes, gitDemoMinutesV2)
	for _, sp := range d.a.state.Spaces {
		d.noRepository(sp)
	}
	p := &d.a.gitPanel
	p.way, p.chosen, d.a.prefs.GitRepository = gitEach, false, ""
}

func (d *gitWays) noRepository(sp *space.Space) {
	d.t.Helper()
	d.must(os.RemoveAll(filepath.Join(sp.Root, ".git")))
}

func (d *gitWays) changesInAll() {
	d.changes(2)
	writeGitTestDoc(d.t, d.work.Root, "值班表.md", gitLines("值班表", 7))
	writeGitTestDoc(d.t, d.diary.Root, "日记清单.md", gitLines("日记清单", 8))
}

func (d *gitWays) commitInWork() {
	writeGitTestDoc(d.t, d.work.Root, "工作清单.md", gitLines("工作清单", 9))
	d.commit("改工作清单", "", "林夏", time.Date(2026, 10, 14, 20, 0, 0, 0, time.Local))
}

func (d *gitWays) ask(way gitOwner) {
	d.a.askGitWay(way, nil)
	d.settle()
}

// remoteOf makes a remote with files in it.
func (d *gitWays) remoteOf(files map[string]string) (bare string) {
	d.t.Helper()
	bare, dir := d.t.TempDir(), d.t.TempDir()
	_, err := git.PlainInitWithOptions(bare, &git.PlainInitOptions{
		InitOptions: git.InitOptions{DefaultBranch: plumbing.NewBranchReferenceName("main")}, Bare: true,
	})
	d.must(err)
	for rel, text := range files {
		writeGitTestDoc(d.t, dir, rel, text)
	}
	d.must(spacegit.Init(dir))
	d.must(spacegit.SetRemote(dir, "origin", bare))
	d.must(pushFrom(dir))
	return bare
}

// remoteOfAll puts the address of a shared repository into the settings of a
// space.
func (d *gitWays) remoteOfAll() (bare string) {
	d.t.Helper()
	bare = d.remoteOf(map[string]string{spacegit.SpacesManifestFile: `{"version":1,"spaces":{}}`, "Work/a.md": "# A\n"})
	d.offerRemote(bare)
	return bare
}

// remoteOfOne puts the address of a space into those of the shared one.
func (d *gitWays) remoteOfOne() {
	d.t.Helper()
	d.offerRemote(d.remoteOf(map[string]string{"a.md": "# A\n"}))
}

func (d *gitWays) offerRemote(url string) {
	d.t.Helper()
	d.show()
	d.a.openGitRemoteModal()
	d.settle()
	d.a.gitPanel.remote.url = url
	d.a.modelChanged()
	d.settle()
	d.press("保存")
}

// head returns where the repository at root is and how many files are changed.
func (d *gitWays) head(root string) string {
	d.t.Helper()
	snap, err := spacegit.Status(root)
	if err != nil {
		return err.Error()
	}
	return fmt.Sprintf("%.7s with %d changes", snap.HeadHash, len(snap.Changes))
}

// putAway does with the repository of a space what ArcMD 1.0.1 did.
func (d *gitWays) putAway(sp *space.Space, stamp string) string {
	d.t.Helper()
	to := filepath.Join(d.a.cfg.ConfigDir, "git-backups", filepath.Base(sp.Root)+"-"+stamp+".git")
	d.must(os.MkdirAll(filepath.Dir(to), 0o755))
	d.must(os.Rename(filepath.Join(sp.Root, ".git"), to))
	return to
}

// is fails unless the spaces have repositories of this kind, also after the next
// start.
func (d *gitWays) is(way gitOwner) {
	d.t.Helper()
	d.stays(way)
	if kept, err := d.a.prefStore.Load(); err != nil || kept.GitRepository != way.pref() {
		d.t.Fatalf("kept %q: %v", kept.GitRepository, err)
	}
}

func (d *gitWays) stays(way gitOwner) {
	d.t.Helper()
	if p := &d.a.gitPanel; p.way != way || !p.chosen || p.change.working {
		d.t.Fatalf("way %d, chosen %v", p.way, p.chosen)
	}
}

// owned tells whose repository the panel names.
func (d *gitWays) owned() string {
	for _, n := range d.tt.AccessAll() {
		if name, _, ok := strings.Cut(n.Name, " · 这个仓库里"); ok {
			return name
		}
	}
	return ""
}

// sharedFiles are those in the last commit of the shared repository.
func (d *gitWays) sharedFiles() (paths []string) {
	d.t.Helper()
	repo, err := git.PlainOpen(d.a.gitMain())
	d.must(err)
	head, err := repo.Head()
	d.must(err)
	commit, err := repo.CommitObject(head.Hash())
	d.must(err)
	files, err := commit.Files()
	d.must(err)
	d.must(files.ForEach(func(f *object.File) error { paths = append(paths, f.Name); return nil }))
	return paths
}

func (d *gitWays) inShared(rel string) bool {
	d.t.Helper()
	return slices.Contains(d.sharedFiles(), rel)
}

// sameURL compares folders that stand for remotes.
func sameURL(a, b string) bool { return filepath.ToSlash(a) == filepath.ToSlash(b) }

func TestGitWayOfWhoUsedGitBefore(t *testing.T) {
	const none = "not chosen"
	for _, c := range []struct {
		name string
		want string
		do   func(a *App, home, work, main string) error
	}{
		{"nothing", none, func(*App, string, string, string) error { return nil }},
		{"only the list of 1.0.1", none, func(_ *App, _, _, main string) error {
			return os.WriteFile(filepath.Join(main, spacegit.SpacesManifestFile), []byte("{}"), 0o644)
		}},
		{"1.0.0", prefs.GitEach, func(_ *App, _, work, _ string) error { return spacegit.Init(work) }},
		{"1.0.1", prefs.GitShared, func(_ *App, _, _, main string) error {
			return errors.Join(os.WriteFile(filepath.Join(main, spacegit.SpacesManifestFile), []byte("{}"), 0o644), spacegit.Init(main))
		}},
		{"1.0.1 with one from 1.0.0", prefs.GitShared, func(_ *App, _, work, main string) error {
			return errors.Join(os.WriteFile(filepath.Join(main, spacegit.SpacesManifestFile), []byte("{}"), 0o644), spacegit.Init(main), spacegit.Init(work))
		}},
		{"1.0.0 in a repository of the user", prefs.GitEach, func(_ *App, _, work, main string) error {
			return errors.Join(spacegit.Init(main), spacegit.Init(work))
		}},
		{"the main folder is a space", prefs.GitEach, func(a *App, home, _, main string) error {
			a.state.ActiveSpace().Root = main
			return spacegit.Init(main)
		}},
		{"chosen before", prefs.GitShared, func(a *App, _, work, _ string) error {
			a.prefs.GitRepository = prefs.GitShared
			return spacegit.Init(work)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			gitFor(t, gitEach)
			d := newGitSpace(t)
			a, work := d.a, filepath.Join(d.a.gitMain(), "Work")
			d.must(os.MkdirAll(work, 0o755))
			a.state.Add("工作", work)
			a.prefs.GitRepository = ""
			d.must(c.do(a, d.spaceRoot, work, a.gitMain()))
			a.findGitWay()
			got := a.gitPanel.way.pref()
			if !a.gitPanel.chosen {
				got = none
			}
			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestGitAsksWhichWayBeforeItIsFirstUsed(t *testing.T) {
	for _, way := range []gitOwner{gitEach, gitShared} {
		t.Run(way.pref(), func(t *testing.T) {
			d := newGitWays(t, gitEach)
			d.unused()
			d.show()
			d.has("还没有开启 Git", "每个空间一个仓库", "所有空间共用一个仓库", "以后可以在「⋯」菜单和设置里更改")
			on := func() (names []string) {
				for _, n := range d.tt.AccessAll() {
					if n.Role == ui.RoleRadio && n.Checked {
						names = append(names, n.Name)
					}
				}
				return names
			}
			if got := on(); !slices.Equal(got, []string{"每个空间一个仓库"}) {
				t.Fatalf("at first it is %q", got)
			}
			// Both by a click and by the keys.
			d.click("所有空间共用一个仓库")
			if way == gitEach {
				d.tt.Key(0, ui.KeyUp)
				d.settle()
			}
			if got := on(); !slices.Equal(got, []string{gitWayNames[way]}) {
				t.Fatalf("then it is %q", got)
			}
			if d.a.prefs.GitRepository != "" {
				t.Fatal("it is kept before Git is on")
			}
			d.press("开启 Git")
			d.settle()
			d.is(way)
			own, shared := spacegit.IsRepo(d.home.Root), spacegit.IsRepo(d.a.gitMain())
			if own != (way == gitEach) || shared != (way == gitShared) || spacegit.IsRepo(d.work.Root) {
				t.Fatalf("a repository of the space: %v, a shared one: %v", own, shared)
			}
			if way == gitShared {
				d.has("主目录里的空间都开启了 Git")
				if d.owned() != "所有空间" || !d.inShared("Work/工作清单.md") || !d.inShared("Diary/日记清单.md") {
					t.Fatalf("it is of %q", d.owned())
				}
				return
			}
			d.has("「Personal」开启了 Git")
			if d.owned() != "Personal" {
				t.Fatalf("it is of %q", d.owned())
			}
			d.visit(d.diary)
			d.has("「日记」还没有开启 Git", "每个空间一个仓库")
			d.lacks("以后可以在「⋯」菜单和设置里更改")
			d.click("更改…")
			d.has("所有空间共用一个仓库？")
		})
	}
}

// Every repository stays where it is, and goes on when the user changes back.
func TestGitChangesOverAndBack(t *testing.T) {
	d := newGitWays(t, gitEach)
	d.changes(3)
	d.named()
	d.show()
	home, work, main := d.head(d.home.Root), d.head(d.work.Root), d.a.gitMain()

	d.ask(gitShared)
	d.has("所有空间共用一个仓库？", "切换以后使用", "新建，包含 3 个空间 · 远端要另外设置",
		"先停用，换回来时接着用", "9 个版本 · example.com/linxia/notes", "1 个版本 · example.com/studio/work",
		"不受影响", "不在主目录里，仍然用自己的仓库", "还有 3 个改动没有提交，它们会直接记进共用仓库的「初始提交」。")
	d.press("取消")
	d.settle()
	d.stays(gitEach)
	if spacegit.IsRepo(main) {
		t.Fatal("it did not wait for the answer")
	}
	d.ask(gitShared)
	d.press("切换")
	d.settle()
	d.is(gitShared)
	d.has("现在所有空间共用一个仓库", "1 个版本 · 1 个分支", "没有要提交的改动", "还没有设置远端")
	if d.owned() != "所有空间" {
		t.Fatalf("it is of %q", d.owned())
	}
	for _, rel := range []string{"Personal/" + gitDemoMinutes, "Work/工作清单.md", "Diary/日记清单.md", spacegit.SpacesManifestFile} {
		if !d.inShared(rel) {
			t.Errorf("%s is not in the shared repository", rel)
		}
	}
	files := d.sharedFiles()
	if at := slices.IndexFunc(files, func(f string) bool { return strings.Contains(f, ".git/") }); at >= 0 {
		t.Errorf("%s is in it", files[at])
	}
	if a, b := d.head(d.home.Root), d.head(d.work.Root); a != home || b != work {
		t.Fatalf("the other ones were at %s and %s, now at %s and %s", home, work, a, b)
	}

	writeGitTestDoc(t, d.work.Root, "值班表.md", gitLines("值班表", 7))
	shared := d.head(main)
	d.press("换回去")
	d.settle()
	d.is(gitEach)
	d.has("现在每个空间一个仓库", "9 个版本 · 2 个分支", "周会纪要", "发布清单")
	if a, b := d.head(d.home.Root), d.head(main); a != home || b != shared {
		t.Fatalf("the space is at %s, not %s, and the shared one at %s, not %s", a, home, b, shared)
	}

	// The second time there is nothing to make.
	d.ask(gitShared)
	d.has("1 个版本 · 没有远端", "停用期间改过的文件，会显示成没有提交的改动。")
	d.press("切换")
	d.settle()
	d.is(gitShared)
	d.has("值班表")
	if d.owned() != "所有空间" || d.head(main) != shared {
		t.Fatalf("the shared one is at %s, not %s", d.head(main), shared)
	}
	d.ask(gitEach)
	d.has("每个空间一个仓库？", "还没有开启 Git，需要时再开启", "停用期间改过的文件，会在各个空间里显示成没有提交的改动。")
	if d.press("切换"); d.owned() != "Personal" {
		t.Fatalf("it is of %q", d.owned())
	}
}

func TestGitChangesOverAtOnceWhenNothingIsThere(t *testing.T) {
	d := newGitWays(t, gitEach)
	d.unused()
	d.a.gitPanel.chosen = true
	d.show()
	d.ask(gitShared)
	d.is(gitShared)
	if d.a.gitPanel.change.open || spacegit.IsRepo(d.a.gitMain()) {
		t.Fatal("there is nothing to ask, and nothing to make")
	}
	d.has("还没有开启 Git", "所有空间共用一个仓库")
}

func TestGitStaysWhileAMergeWaits(t *testing.T) {
	d := newGitWays(t, gitEach)
	d.conflict()
	d.ask(gitShared)
	d.has("现在还不能切换", "「Personal」里还有 2 个文件需要你决定。处理完再切换，没有决定的内容就不会混进另一个仓库。")
	d.lacks("切换以后使用")
	d.press("以后再说")
	d.settle()
	d.stays(gitEach)

	// Also where the user does not see it.
	d.a.switchSpace(d.work.ID)
	d.settle()
	settleGit(d.tt)
	d.ask(gitShared)
	d.press("去处理")
	d.settle()
	d.stays(gitEach)
	if d.a.state.ActiveSpace() != d.home || d.a.gitPanel.change.open {
		t.Fatalf("it is at %q", d.a.state.ActiveSpace().Name)
	}
	if m := d.merge(); m.source != mergeGit || m.rel != gitDemoMinutes {
		t.Fatalf("it is about %q", m.rel)
	}
	d.has("还有 1 处需要你决定")
}

// Another space's repository is still being read as the user gets there.
func TestGitWayLeadsToWhatAnotherSpaceHasOpen(t *testing.T) {
	for _, first := range []string{gitDemoMinutes, gitDemoPicture} {
		t.Run(first, func(t *testing.T) {
			d := newGitWays(t, gitEach)
			d.conflict()
			at := filepath.Join(d.home.Root, ".git", "arcmd-merge.json")
			raw, err := os.ReadFile(at)
			d.must(err)
			var pending spacegit.PendingMerge
			d.must(json.Unmarshal(raw, &pending))
			if len(pending.Conflicts) != 2 {
				t.Fatalf("%d conflicts", len(pending.Conflicts))
			}
			if pending.Conflicts[0].Path != first {
				slices.Reverse(pending.Conflicts)
			}
			raw, err = json.Marshal(pending)
			d.must(err)
			d.must(os.WriteFile(at, raw, 0o600))

			d.a.switchSpace(d.work.ID)
			d.settle()
			settleGit(d.tt)
			d.ask(gitShared)
			release := d.held()
			d.press("去处理")
			release()
			d.settle()
			d.stays(gitEach)
			if m := d.merge(); m.source != mergeGit || m.rel != first {
				t.Fatalf("it is about %q", m.rel)
			}
			d.has("采用")
		})
	}
}

func TestGitStaysWhilePushing(t *testing.T) {
	d := newGitWays(t, gitEach)
	d.show()
	release := d.held()
	d.a.gitPush()
	d.visit(d.work)
	d.a.askGitWay(gitShared, nil)
	d.settle()
	d.has("现在还不能切换", "「Personal」正在推送。推送完成以后就可以切换。")
	d.press("好")
	d.stays(gitEach)
	release()
	d.settle()
	if d.ask(gitShared); !d.tt.HasText("切换以后使用") {
		t.Fatalf("it still does not change: %q", d.tt.Texts())
	}
}

// ArcMD 1.0.1 put the repositories of the spaces away.
func TestGitFindsWhatAnUpdatePutAway(t *testing.T) {
	d := newGitWays(t, gitShared)
	d.must(spacegit.Init(d.work.Root))
	d.putAway(d.work, "20261130-101010")
	d.must(spacegit.Init(d.work.Root))
	writeGitTestDoc(t, d.work.Root, "工作清单.md", gitLines("工作清单", 9))
	_, err := spacegit.CommitAll(d.work.Root, "第二版", "", "林夏", "linxia@example.com")
	d.must(err)
	was := d.head(d.work.Root)
	last := d.putAway(d.work, "20261201-101010-2")
	d.show()

	d.ask(gitEach)
	d.has("找回升级前的 2 个版本 · 没有远端", "还没有开启 Git，需要时再开启")
	d.press("切换")
	d.settle()
	d.is(gitEach)
	if _, err := os.Stat(last); err == nil || d.head(d.work.Root) != was {
		t.Fatalf("it is at %s, not %s", d.head(d.work.Root), was)
	}
	d.visit(d.work)
	d.has("2 个版本 · 1 个分支", "第二版")
}

// Whoever chose one for each space at the start gets them back there.
func TestGitTurnedOnFindsWhatAnUpdatePutAway(t *testing.T) {
	d := newGitWays(t, gitEach)
	was := d.head(d.work.Root)
	d.putAway(d.work, "20261201-101010")
	d.show()
	d.visit(d.work)
	d.has("「工作」还没有开启 Git")
	d.press("开启 Git")
	d.settle()
	d.has("「工作」开启了 Git", "升级前的版本也找回来了", "1 个版本 · 1 个分支")
	if got := d.head(d.work.Root); got != was {
		t.Fatalf("it is at %s, not %s", got, was)
	}
}

func TestGitStaysWhenItCannotPutBack(t *testing.T) {
	d := newGitWays(t, gitShared)
	d.must(spacegit.Init(d.work.Root))
	old := d.putAway(d.work, "20261201-101010")
	d.show()
	d.ask(gitEach)
	d.must(os.Rename(old, old+".gone"))
	d.press("切换")
	d.settle()
	d.stays(gitShared)
	if !d.a.gitPanel.change.open || !strings.HasPrefix(d.a.gitPanel.change.failed, "没能找回「工作」原来的仓库。") {
		t.Fatalf("it says %q", d.a.gitPanel.change.failed)
	}
	d.must(os.Rename(old+".gone", old))
	d.press("切换")
	d.settle()
	d.is(gitEach)
	if !spacegit.IsRepo(d.work.Root) {
		t.Fatal("the versions are not there")
	}
}

// The panel shows the repository of another space meanwhile.
func TestGitMakesTheSharedRepositoryFromOutside(t *testing.T) {
	d := newGitWays(t, gitEach)
	d.show()
	d.visit(d.books)
	d.ask(gitShared)
	d.press("切换")
	d.settle()
	d.is(gitShared)
	d.has("「读书笔记」不在主目录里，用自己的仓库。", "移进主目录…")
	if d.owned() != "读书笔记" || !d.inShared("Work/工作清单.md") {
		t.Fatalf("it is of %q", d.owned())
	}
	d.visit(d.diary)
	d.has("1 个版本 · 1 个分支", "没有要提交的改动")
	d.lacks("移进主目录…")
}

func TestGitKeepsALoginForEachRepository(t *testing.T) {
	d := newGitWays(t, gitEach)
	d.show()
	d.a.openGitRemoteModal()
	d.settle()
	d.press("访问令牌")
	d.a.gitPanel.remote.username, d.a.gitPanel.remote.token = "linxia", "secret-token"
	d.press("保存")
	d.ask(gitShared)
	d.press("切换")
	d.settle()
	if cfg := d.a.loadGitRemoteConfig(); cfg.URL != "" || cfg.Token != "" || !cfg.Spaces || len(d.gitSignIn(gitGlobalKey)) != 0 {
		t.Fatalf("the shared one has %q and a token: %v", cfg.URL, cfg.Token != "")
	}
	d.press("换回去")
	d.settle()
	if cfg := d.a.loadGitRemoteConfig(); !sameURL(cfg.URL, d.bare) || cfg.Token != "secret-token" || cfg.Spaces {
		t.Fatalf("that of the space has %q and a token: %v", cfg.URL, cfg.Token != "")
	}
}

func TestGitRemoteOfAllSpacesIsNotForOne(t *testing.T) {
	d := newGitWays(t, gitEach)
	bare := d.remoteOfAll()
	d.has("这个远端里是所有空间的共用仓库，不能连到单个空间。", "改用共用仓库…")
	if d.offers("保存") || !sameURL(d.a.gitPanel.snap.RemoteURL, d.bare) {
		t.Fatalf("it was saved: %q", d.a.gitPanel.snap.RemoteURL)
	}
	d.press("测试连接")
	d.has("这个远端里是所有空间的共用仓库，不能连到单个空间。")

	d.press("改用共用仓库…")
	d.settle()
	d.has("所有空间共用一个仓库？", "连接 "+gitOrigin("", bare), "这台电脑上的文档会和远端的内容合并，不一样的地方逐处问你。")
	d.press("切换")
	d.settle()
	settleGit(d.tt)
	d.settle()
	d.is(gitShared)
	if snap := d.a.gitPanel.snap; !sameURL(snap.RemoteURL, bare) || !snap.IsRepo || snap.PendingMerge != nil {
		t.Fatalf("the shared one is connected to %q: %+v", snap.RemoteURL, snap.PendingMerge)
	}
	for _, rel := range []string{"Work/a.md", "Work/工作清单.md", "Personal/Welcome.md"} {
		if !d.inShared(rel) {
			t.Errorf("%s is not there", rel)
		}
	}
	if snap, err := spacegit.Status(d.home.Root); err != nil || !sameURL(snap.RemoteURL, d.bare) {
		t.Fatalf("the space has %q: %v", snap.RemoteURL, err)
	}
}

func TestGitRemoteOfOneSpaceIsNotForAll(t *testing.T) {
	d := newGitWays(t, gitShared)
	d.remoteOfOne()
	d.has("这个远端里只有一个空间，共用仓库要用另一个空的远端。")
	d.lacks("改用共用仓库…")
	if d.offers("保存") || !sameURL(d.a.gitPanel.snap.RemoteURL, d.bare) {
		t.Fatalf("it was saved: %q", d.a.gitPanel.snap.RemoteURL)
	}
	// Another address may be the right one.
	d.a.gitPanel.remote.url = d.bare
	d.tt.Key(0, ui.KeyTab)
	d.fill("地址", " ")
	d.settle()
	d.lacks("这个远端里只有一个空间，共用仓库要用另一个空的远端。")
	d.press("保存")
	d.settle()
	if d.a.gitPanel.remote.open {
		t.Fatalf("it is not saved: %q", d.a.gitPanel.remote.testMsg)
	}
}

// Another program may have set the address.
func TestGitPullLeavesARemoteOfTheOtherKind(t *testing.T) {
	d := newGitWays(t, gitEach)
	d.must(spacegit.SetRemote(d.home.Root, "origin", d.remoteOf(map[string]string{spacegit.SpacesManifestFile: "{}", "Work/a.md": "# A\n"})))
	was := d.head(d.home.Root)
	d.show()
	d.a.gitPull()
	settleGit(d.tt)
	d.settle()
	d.has("拉取失败", "这个远端里是所有空间的共用仓库，不能连到单个空间。")
	if got := d.head(d.home.Root); got != was || d.exists("Work/a.md") {
		t.Fatalf("it was at %s and is at %s", was, got)
	}
	d.press("打开远端设置")
	d.settle()
	d.has("远端设置", "改用共用仓库…")
}

func TestGitMovesASpaceIn(t *testing.T) {
	d := newGitWays(t, gitShared)
	d.show()
	from := d.books.Root
	writeGitTestDoc(t, d.a.gitMain(), "Books/别的.md", "# 别的\n") // the name is taken
	d.visit(d.books)
	d.a.refreshTree()
	d.a.open("读书笔记清单.md")
	d.settle()
	was := d.head(from)
	d.has("「读书笔记」不在主目录里，用自己的仓库。")
	d.click("移进主目录…")
	d.has("把「读书笔记」移进主目录？")
	if !slices.ContainsFunc(d.tt.Texts(), func(s string) bool {
		return strings.Contains(s, "以后跟其他空间一起提交。它自己的 1 个版本会保留，换回「每个空间一个仓库」时接着用。")
	}) {
		t.Fatalf("it says %q", d.tt.Texts())
	}
	d.press("移动")
	d.settle()
	to := filepath.Join(d.a.gitMain(), "Books-2")
	if _, err := os.Stat(from); err == nil || d.books.Root != to || d.head(to) != was {
		t.Fatalf("it is in %s at %s", d.books.Root, d.head(to))
	}
	d.has("「读书笔记」已移进主目录")
	d.lacks("移进主目录…")
	if d.owned() != "所有空间" || d.a.doc == nil || d.a.doc.rel != "读书笔记清单.md" {
		t.Fatalf("it is of %q", d.owned())
	}
	if !slices.ContainsFunc(d.a.gitPanel.snap.Changes, func(c spacegit.FileChange) bool { return c.Path == "Books-2/读书笔记清单.md" }) {
		t.Fatalf("its files are not in the shared one: %+v", d.a.gitPanel.snap.Changes)
	}
	again, err := space.NewStore(filepath.Join(d.a.cfg.ConfigDir, "spaces.json")).Load()
	d.must(err)
	if sp := again.Get(d.books.ID); sp == nil || sp.Root != to {
		t.Fatal("it is forgotten after the next start")
	}
	d.ask(gitEach)
	d.press("切换")
	d.settle()
	d.has("1 个版本 · 1 个分支")
	if d.owned() != "读书笔记" || d.head(to) != was {
		t.Fatalf("it is at %s, not %s", d.head(to), was)
	}
}

func TestGitDoesNotMoveASpaceWithAMerge(t *testing.T) {
	d := newGitWays(t, gitShared)
	d.show()
	d.visit(d.books)
	d.a.gitPanel.running[d.books.Root]++
	d.a.gitMoveIn(d.books.ID, filepath.Join(d.a.gitMain(), "Books"))
	d.settle()
	d.has("「读书笔记」里还有没完成的操作或合并，完成以后再移动。")
	if _, err := os.Stat(d.books.Root); err != nil {
		t.Fatal(err)
	}
}

// The shared repository does not go with the main folder.
func TestGitOfAnotherMainFolder(t *testing.T) {
	d := newGitWays(t, gitShared)
	d.show()
	was, now := d.a.gitMain(), t.TempDir()
	d.a.gitPanel.running[was]++
	d.a.setDefaultSpacesDir(now)
	d.settle()
	d.has("共用仓库里还有操作没有完成，完成以后再更改文件夹。")
	if d.a.gitMain() != was {
		t.Fatal("it changed during an operation")
	}
	delete(d.a.gitPanel.running, was)
	d.a.setDefaultSpacesDir(now)
	d.settle()
	d.has(fmt.Sprintf("共用仓库还在原来的文件夹 %s 里，改回去就能接着用。", shortPath(was)))
	if d.a.gitMain() != now || d.a.gitRoot() != d.home.Root {
		t.Fatalf("the space has the repository at %s", d.a.gitRoot())
	}
	d.a.setDefaultSpacesDir("")
	d.settle()
	d.has("10 个版本 · 2 个分支")
}

// Other spaces go back with this one.
func TestGitAsksBeforeOtherSpacesGoBack(t *testing.T) {
	d := newGitWays(t, gitShared)
	d.commitInWork()
	d.show()
	was := d.head(d.a.gitMain())
	back := func() {
		d.a.gitRewind(d.at("新建三个空间"), ui.Element{})
		settleGit(d.tt)
		d.settle()
	}
	back()
	d.has("会更新 1 个空间里的 1 个文件。后面的版本都会保留。")
	d.press("取消")
	d.settle()
	if got := d.head(d.a.gitMain()); got != was {
		t.Fatalf("it went back to %s", got)
	}
	d.write(gitDemoIdeas, gitLines("Ideas", 8))
	d.a.refreshGitPanel()
	settleGit(d.tt)
	back()
	d.has("会更新 2 个空间里的 2 个文件，不只是「Personal」。现在的内容会先自动提交一次，不会丢。")
	d.press("提交并回到这个版本")
	d.settle()
	settleGit(d.tt)
	d.settle()
	if got, err := os.ReadFile(filepath.Join(d.work.Root, "工作清单.md")); err != nil || string(got) != gitLines("工作清单", 6) {
		t.Fatalf("the other space has %q: %v", got, err)
	}
	if d.read(gitDemoIdeas) == gitLines("Ideas", 8) || len(d.a.gitPanel.snap.Changes) != 0 {
		t.Fatalf("changes are left: %+v", d.a.gitPanel.snap.Changes)
	}
}

func TestGitWayInTheMenuTheCommandsAndTheSettings(t *testing.T) {
	d := newGitWays(t, gitEach)
	d.show()
	asked := func(how, title string) {
		t.Helper()
		d.settle()
		if !d.tt.HasText(title) {
			t.Fatalf("%s does not ask: %q", how, d.tt.Texts())
		}
		d.press("取消")
		d.settle()
	}
	d.click("版本控制的更多操作")
	d.press("Git 仓库")
	d.settle()
	d.press("所有空间共用一个")
	asked("the menu", "所有空间共用一个仓库？")

	command := func(name string) {
		t.Helper()
		d.a.openPalette()
		d.tt.Frame()
		d.tt.Type("git 仓库")
		d.settle()
		d.press(name)
	}
	command("Git：改为所有空间共用一个仓库…")
	asked("the command", "所有空间共用一个仓库？")

	d.a.settingsTab, d.a.settingsOpen = tabSpaces, true
	d.a.modelChanged()
	d.settle()
	d.has("每个空间各有自己的历史和远端。")
	d.press("所有空间共用")
	d.settle()
	d.has("所有空间共用一个仓库？")
	d.tt.Key(0, ui.KeyEscape) // only the question goes
	d.settle()
	d.lacks("所有空间共用一个仓库？")
	d.has("每个空间各有自己的历史和远端。")
	d.press("所有空间共用")
	d.settle()
	d.press("切换")
	d.settle()
	d.is(gitShared)
	d.has("主目录里的空间一起提交，一起推送。")
	d.a.settingsOpen = false
	d.a.modelChanged()
	d.settle()

	command("Git：改为每个空间一个仓库…")
	asked("the command", "每个空间一个仓库？")
	d.visit(d.books)
	d.a.openPalette()
	d.tt.Frame()
	d.tt.Type("git 移动")
	d.settle()
	d.press("Git：把「读书笔记」移进主目录…")
	asked("the command", "把「读书笔记」移进主目录？")
}

// A space came after the version that the user goes back to.
func TestGitVersionBeforeASpace(t *testing.T) {
	d := newGitWays(t, gitShared)
	d.show()
	old := d.a.gitPanel.snap.HeadHash
	recipes := filepath.Join(d.a.gitMain(), "菜谱")
	d.must(os.MkdirAll(recipes, 0o755))
	d.must(os.WriteFile(filepath.Join(recipes, "汤.md"), []byte("# 汤\n"), 0o644))
	sp := d.a.state.Add("菜谱", recipes)
	d.a.saveState()
	d.settle()
	settleGit(d.tt)
	d.a.gitSubmitCommit()
	d.settle()
	d.a.switchSpace(sp.ID)
	d.settle()
	settleGit(d.tt)
	if n := len(d.a.gitPanel.snap.Changes); n != 0 || d.a.state.ActiveSpace() != sp {
		t.Fatalf("%d changes in %q", n, d.a.state.ActiveSpace().Name)
	}
	calm := func() {
		t.Helper()
		d.a.saveState()
		d.a.refreshGitPanel()
		d.settle()
		if n := d.a.gitPanel.snap.Changes; len(n) != 0 {
			t.Fatalf("nobody changed %v", n)
		}
	}

	d.a.gitRewindNow(spacegit.CommitNode{Hash: old, When: d.now}, ui.Element{})
	d.settle()
	settleGit(d.tt)
	d.has("现在的版本里没有这个空间", "分支「main」里有它。", "切换到这个分支")
	d.lacks("无法访问空间文件夹", "重新定位…")
	calm()

	d.a.switchSpace(d.home.ID)
	d.settle()
	d.lacks("现在的版本里没有这个空间")
	d.press("切换到 菜谱")
	if d.a.state.ActiveSpace() != d.home {
		t.Fatal("there is nothing to see in it")
	}
	d.has("现在的版本里没有「菜谱」", "分支「main」里有它。")
	calm()
	d.press("切换到这个分支")
	d.settle()
	settleGit(d.tt)
	if b := d.a.gitPanel.snap.Branch; b != "main" || d.a.state.ActiveSpace() != sp {
		t.Fatalf("it is at %q in %q", b, d.a.state.ActiveSpace().Name)
	}
	calm()
	d.has("汤")
	d.lacks("现在的版本里没有这个空间")

	// The version has the space, but its folder is gone.
	d.a.switchSpace(d.home.ID)
	d.settle()
	d.must(os.RemoveAll(recipes))
	d.press("切换到 菜谱")
	d.lacks("现在的版本里没有「菜谱」")
	if !strings.Contains(strings.Join(d.tt.Texts(), "\n"), "无法打开空间「菜谱」，找不到它的文件夹：") {
		t.Fatalf("it does not say so: %q", d.tt.Texts())
	}
}

// The list of the spaces has an ID and a color for each. A computer that knows a
// space by others leaves them, or the list would change back and forth.
func TestGitListOfSpacesStaysAsItCame(t *testing.T) {
	d := newGitWays(t, gitShared)
	main := d.a.gitMain()
	for name, entry := range map[string]string{
		"another computer's": `{"id":"theirs","name":"Work","color":"#112233"}`,
		"none":               `{"name":"Work"}`,
	} {
		t.Run(name, func(t *testing.T) {
			d.must(os.WriteFile(filepath.Join(main, spacegit.SpacesManifestFile), []byte(`{"version":1,"spaces":{"Work":`+entry+`}}`), 0o644))
			was, _, err := spacegit.ReadSpacesManifest(main)
			d.must(err)
			d.a.applyGitSpacesManifest(main)
			_, err = d.a.writeGitSpacesManifest()
			d.must(err)
			now, _, err := spacegit.ReadSpacesManifest(main)
			d.must(err)
			if was, now := was.Spaces["Work"], now.Spaces["Work"]; was.ID != now.ID || was.Color != now.Color {
				t.Fatalf("%q %q became %q %q", was.ID, was.Color, now.ID, now.Color)
			}
			if d.work.ID == "theirs" {
				t.Fatal("the space goes by its own ID here")
			}
		})
	}
	d.work.SetTheme(space.Theme{Colors: []string{"#445566"}})
	_, err := d.a.writeGitSpacesManifest()
	d.must(err)
	now, _, err := spacegit.ReadSpacesManifest(main)
	d.must(err)
	if e := now.Spaces["Work"]; e.Color != d.work.Color || e.Color == "" {
		t.Fatalf("the user chose %q, and it says %q", d.work.Color, e.Color)
	}
}

// The keys stay with a question until it is answered.
func TestGitQuestionKeepsTheKeys(t *testing.T) {
	d := newGitWays(t, gitShared)
	d.visit(d.books)
	d.show()
	for name, test := range map[string]struct {
		ask     func()
		no, yes string
		danger  bool
	}{
		"moving": {func() { d.click("移进主目录…") }, "取消", "移动", false},
		"danger": {func() {
			d.a.gitAsk(gitQuestion{title: "放弃？", action: "放弃", danger: true, run: func() {}}, ui.Element{})
		}, "取消", "放弃", true},
	} {
		t.Run(name, func(t *testing.T) {
			at := func(want string) {
				t.Helper()
				if !d.tt.Focused(want) {
					t.Fatalf("the focus is not at %q", want)
				}
			}
			first, second := test.yes, test.no
			if test.danger {
				first, second = second, first
			}
			for _, mods := range []ui.Modifiers{0, ui.Shift} {
				test.ask()
				d.settle()
				for range 2 {
					at(first)
					d.tt.Key(mods, ui.KeyTab)
					d.settle()
					at(second)
					d.tt.Key(mods, ui.KeyTab)
					d.settle()
				}
				d.tt.Key(0, ui.KeyEscape)
				d.settle()
				d.lacks(test.yes)
				if d.a.gitPanel.question != nil {
					t.Fatal("it still asks")
				}
			}
		})
	}
}

// The user moves the folder of a space with its repository, and tells ArcMD.
func TestGitMergeGoesWithTheFolderOfItsSpace(t *testing.T) {
	d := newGitWays(t, gitEach)
	d.conflict()
	d.press("解决冲突")
	d.settle()
	m := d.merge()
	to := filepath.Join(t.TempDir(), "Notes")
	d.must(os.Rename(d.home.Root, to))
	if !d.a.applySpaceFolderRelocation(d.home.ID, to) {
		t.Fatalf("it stays: %q", d.tt.Texts())
	}
	settleGit(d.tt)
	d.settle()
	if m.repo != to || !m.waits() || d.merge() != m {
		t.Fatalf("the merge is about %s", m.repo)
	}
}

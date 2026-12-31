package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/history"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/spacegit"
	"github.com/egoist/mygo/ui"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

// askToCommit asks what is asked before a pull that needs everything committed.
func (d *gitDemo) askToCommit() {
	a := d.a
	a.gitAskCommit(len(a.gitPanel.snap.Changes), i18n.T("拉取会更新文件夹里的文档，要先把现在的内容提交下来。"), i18n.T("提交并拉取"), ui.Element{}, a.gitPull)
}

// unborn has the documents in a repository without a commit, for a remote that
// has some, and shows it.
func (d *gitDemo) unborn() {
	d.t.Helper()
	d.push()
	d.must(os.RemoveAll(filepath.Join(d.root, ".git")))
	_, err := git.PlainInitWithOptions(d.root, &git.PlainInitOptions{
		InitOptions: git.InitOptions{DefaultBranch: plumbing.NewBranchReferenceName("main")},
	})
	d.must(err)
	d.must(spacegit.SetRemote(d.root, "origin", d.bare))
	d.show()
}

// rewritten has someone push a commit in which edit changed one file.
func (d *gitDemo) rewritten(rel, title string, edit func(text string) string) {
	d.t.Helper()
	d.sent(title, func(dir string) {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(d.repoRel(rel))))
		d.must(err)
		writeGitTestDoc(d.t, dir, d.repoRel(rel), edit(string(b)))
	})
}

// sent has someone push a commit with what change did to the files in dir.
func (d *gitDemo) sent(title string, change func(dir string)) {
	d.t.Helper()
	dir := d.t.TempDir()
	_, err := git.PlainClone(dir, false, &git.CloneOptions{URL: d.bare})
	d.must(err)
	change(dir)
	gitCommitAt(d.t, dir, title, "", "周远", time.Date(2026, 10, 15, 11, 20, 0, 0, time.Local))
	_, err = spacegit.Push(context.Background(), dir, spacegit.RemoteConfig{Name: "origin"})
	d.must(err)
}

// pulled prepares a pull that leaves nothing to decide: three documents are
// changed here, and someone has added to Welcome.md or given another document a
// new title.
func (d *gitDemo) pulled(rel string) {
	d.t.Helper()
	d.changes(3)
	d.push()
	if rel == "Welcome.md" {
		d.someone("Welcome.md", "灰度期间怎么回退。\n", "写下灰度期间怎么回退")
	} else {
		d.rewritten(rel, "改了标题", func(text string) string {
			_, rest, _ := strings.Cut(text, "\n")
			return "# 十月第三周周会纪要\n" + rest
		})
	}
	d.show()
}

// twoSteps pulls when commits of this machine conflict with those of the remote
// about a picture, and changes that are not committed about the minutes.
func (d *gitDemo) twoSteps() {
	d.t.Helper()
	d.push()
	d.mine()
	d.changes(3)
	d.theirs()
	d.show()
	d.pull()
}

// pull presses the button that pulls and waits for the end.
func (d *gitDemo) pull() {
	d.t.Helper()
	d.a.gitPull()
	d.tt.Advance(3 * time.Second)
	settleGit(d.tt)
}

// uncommitted lists the paths of what is not committed.
func (d *gitDemo) uncommitted() []string {
	var out []string
	for _, ch := range d.a.gitPanel.snap.Changes {
		out = append(out, ch.Path)
	}
	slices.Sort(out)
	return out
}

func (d *gitDemo) wantUncommitted(rels ...string) {
	d.t.Helper()
	for i := range rels {
		rels[i] = d.repoRel(rels[i])
	}
	slices.Sort(rels)
	if got := d.uncommitted(); !slices.Equal(got, rels) {
		d.t.Fatalf("not committed are %q, not %q", got, rels)
	}
}

func (d *gitDemo) wantPage(text string) {
	d.t.Helper()
	if got := d.page(); !strings.Contains(got, text) {
		d.t.Fatalf("the page with changes says %q", got)
	}
}

func (d *gitDemo) wantFoot(title, sub, button string) {
	d.t.Helper()
	if f := d.a.gitFoot(); f.title != title || f.sub != sub || f.button != button {
		d.t.Fatalf("the last line says %q, %q, %q", f.title, f.sub, f.button)
	}
}

// recorded reports whether a version of the document holds text.
func (d *gitDemo) recorded(rel, text string) bool {
	d.t.Helper()
	at := d.a.historyRoot(d.a.state.ActiveSpace())
	versions, err := history.List(at, rel)
	d.must(err)
	return slices.ContainsFunc(versions, func(v history.Version) bool {
		was, err := history.Read(at, rel, v)
		return err == nil && was == text
	})
}

// Changes that the remote's commits have nothing to do with stay as they are,
// and nobody is asked anything.
func TestGitPullLeavesChangesAlone(t *testing.T) {
	bothPlaces(t, func(t *testing.T, d *gitDemo) {
		d.changes(3)
		d.push()
		d.someone("Welcome.md", "灰度期间怎么回退。\n", "写下灰度期间怎么回退")
		d.show()
		d.pull()
		d.has("已拉取 1 个新提交", "本机的 3 个改动都还在，没有提交")
		d.lacks("先提交现在的")
		d.wantUncommitted(gitDemoMinutes, gitDemoIdeas, gitDemoCheck)
		if d.remoteHead("main") != d.a.gitPanel.snap.HeadHash || !strings.Contains(d.read("Welcome.md"), "灰度期间怎么回退") {
			t.Fatal("expected the version of the remote")
		}
		if d.read(gitDemoMinutes) != gitDemoMinutesV2 {
			t.Fatalf("the minutes are %q", d.read(gitDemoMinutes))
		}
		d.wantFoot("和远端一致", gitOrigin("origin", d.a.gitPanel.snap.RemoteURL), "拉取")
	})
}

func TestGitPullWithChangesFindsNothing(t *testing.T) {
	d := newGitDemo(t)
	d.changes(3)
	d.push()
	d.show()
	d.pull()
	d.has("远端没有新提交")
	d.lacks("先提交现在的")
	d.wantUncommitted(gitDemoMinutes, gitDemoIdeas, gitDemoCheck)
}

// A document that both sides changed is put together. The list says so until it
// is committed, and what was written here is in its versions.
func TestGitPullPutsADocumentTogether(t *testing.T) {
	bothPlaces(t, func(t *testing.T, d *gitDemo) {
		d.changes(3)
		d.push()
		d.rewritten(gitDemoMinutes, "改了标题", func(text string) string {
			return strings.Replace(text, "# 周会纪要\n", "# 十月第三周周会纪要\n", 1)
		})
		d.show()
		d.pull()
		d.has("已拉取 1 个新提交", "「周会纪要」两边都改过，已自动合并", "查看")
		d.wantUncommitted(gitDemoMinutes, gitDemoIdeas, gitDemoCheck)
		want := strings.Replace(gitDemoMinutesV2, "# 周会纪要\n", "# 十月第三周周会纪要\n", 1)
		if got := d.read(gitDemoMinutes); got != want {
			t.Fatalf("the minutes are %q", got)
		}
		if !d.recorded(gitDemoMinutes, gitDemoMinutesV2) {
			t.Fatal("no version has what was written here")
		}
		if !strings.Contains(d.a.doc.text(), "十月第三周周会纪要") {
			t.Fatal("the open document does not follow")
		}
		marked := func() bool {
			return slices.ContainsFunc(d.tt.Texts(), func(text string) bool {
				return strings.HasSuffix(text, "已自动合并") && !strings.Contains(text, "「")
			})
		}
		if !marked() {
			t.Fatalf("the list does not say so: %q", d.tt.Texts())
		}

		d.press("查看")
		d.has("和上次提交相比", "返回编辑")
		d.press("返回编辑")
		d.a.gitSubmitCommit()
		settleGit(d.tt)
		if marked() {
			t.Fatal("the list says so of what is committed")
		}
		d.wantUncommitted()
	})
}

// What cannot be put together is decided on the page of the document, and in the
// end nothing is committed.
func TestGitPullAsksAboutChanges(t *testing.T) {
	bothPlaces(t, func(t *testing.T, d *gitDemo) {
		d.changes(3)
		d.push()
		d.theirs()
		d.show()
		before := d.a.gitPanel.snap.HeadHash
		d.pull()
		d.has("需要你决定", "其他改动", "合进本机的改动", "还没完成", "等你决定")
		d.wantFoot("正在合并远端的提交", "合并完成后不会自动提交", "放弃合并")
		rows := d.a.gitCommitRows()
		if last := rows[len(rows)-1]; last.count != 3 || rows[len(rows)-2].title != "调整灰度时间" || rows[len(rows)-2].dot != gitDotCurrent {
			t.Fatalf("the timeline ends with %+v", rows[len(rows)-2:])
		}
		if d.a.gitPanel.snap.HeadHash != before {
			t.Fatal("the branch has moved already")
		}
		var others []string
		for _, ch := range d.a.gitWorkChanges() {
			others = append(others, ch.Path)
		}
		if want := []string{d.repoRel(gitDemoIdeas), d.repoRel(gitDemoCheck)}; !slices.Equal(others, want) {
			t.Fatalf("the other changes are %q", others)
		}

		d.a.gitResolve(gitDemoMinutes)
		settleMerge(d.tt)
		d.has("没有提交 · 今天 13:55", "周远 · 今天 13:47")
		for m := d.merge(); len(m.left()) > 0; {
			d.tap("采用本机")
		}
		d.tap("完成合并")
		settleGit(d.tt)
		d.has("合并完成，已拉取 3 个新提交", "本机的 3 个改动都还在，没有提交")
		d.lacks("合进本机的改动", "还没完成")
		if d.a.gitPanel.snap.PendingMerge != nil || d.remoteHead("main") != d.a.gitPanel.snap.HeadHash {
			t.Fatalf("expected the version of the remote, got %+v", d.a.gitPanel.snap)
		}
		d.wantUncommitted(gitDemoMinutes, gitDemoIdeas, gitDemoCheck)
		if got := d.read(gitDemoMinutes); got != gitDemoMinutesV2 {
			t.Fatalf("the minutes are %q", got)
		}
	})
}

// Giving up brings back what was not committed as well, and keeps what was
// decided meanwhile.
func TestGitPullWithChangesIsGivenUp(t *testing.T) {
	for _, commits := range []bool{false, true} {
		d := newGitDemo(t)
		d.changes(3)
		if !commits {
			d.push()
		}
		d.theirs()
		d.show()
		before, versions := d.a.gitPanel.snap.HeadHash, len(d.a.gitCommitRows())
		d.pull()
		d.a.gitResolve(gitDemoMinutes)
		settleMerge(d.tt)
		for m := d.merge(); len(m.left()) > 0; {
			d.tap("两段都保留")
		}
		if commits { // from the palette
			d.a.openPalette()
			d.tt.Frame()
			d.tt.Type("放弃合并")
			d.settle()
			d.tt.Key(0, ui.KeyEnter)
		} else {
			d.press("放弃合并")
		}
		settleGit(d.tt)
		d.has("已放弃合并", "文档回到了拉取之前的样子，没提交的改动也在")
		if d.a.gitPanel.snap.PendingMerge != nil || d.a.gitPanel.snap.HeadHash != before || len(d.a.gitCommitRows()) != versions {
			t.Fatalf("expected the version from before, got %+v", d.a.gitPanel.snap)
		}
		d.wantUncommitted(gitDemoMinutes, gitDemoIdeas, gitDemoCheck)
		if got := d.read(gitDemoMinutes); got != gitDemoMinutesV2 {
			t.Fatalf("the minutes are %q", got)
		}
		if !d.a.gitReady() || d.a.gitPanel.timeline.Behind != 3 {
			t.Fatalf("expected the commits of the remote to wait, got %d", d.a.gitPanel.timeline.Behind)
		}
	}
}

// A space that came with a pull goes when that is given up, unless it holds
// something of the user.
func TestGitPullIsGivenUpWithItsSpace(t *testing.T) {
	const recipes = "菜谱"
	for name, test := range map[string]struct {
		during func(d *gitDemo, sp *space.Space)
		stays  bool
	}{
		"gone": {},
		"visited": {during: func(d *gitDemo, sp *space.Space) {
			d.visit(sp)
			d.a.openIn(sp, "汤.md")
			d.settle()
			d.has("汤")
		}},
		"a document in it": {during: func(d *gitDemo, sp *space.Space) {
			d.must(os.WriteFile(filepath.Join(sp.Root, "面.md"), []byte("# 面\n"), 0o644))
		}, stays: true},
		"a change to what came": {during: func(d *gitDemo, sp *space.Space) {
			d.must(os.WriteFile(filepath.Join(sp.Root, "汤.md"), []byte("# 汤\n\n少放盐。\n"), 0o644))
		}, stays: true},
	} {
		t.Run(name, func(t *testing.T) {
			gitFor(t, gitShared)
			d := newGitDemo(t)
			d.changes(3)
			d.push()
			d.theirs()
			d.sent("新空间", func(dir string) {
				writeGitTestDoc(t, dir, recipes+"/汤.md", "# 汤\n")
				m, _, err := spacegit.ReadSpacesManifest(dir)
				d.must(err)
				if m.Spaces == nil {
					m = spacegit.SpacesManifest{Version: spacegit.SpacesManifestVersion, Spaces: map[string]spacegit.SpaceManifestEntry{}}
				}
				m.Spaces[recipes] = spacegit.SpaceManifestEntry{Name: recipes, Icon: "🍅"}
				_, err = spacegit.WriteSpacesManifest(dir, m)
				d.must(err)
			})
			d.show()
			was, spaces, before := d.a.state.ActiveSpace(), len(d.a.state.Spaces), d.uncommitted()
			d.pull()
			sp := d.a.findSpaceByRoot(filepath.Join(d.root, recipes))
			if sp == nil || len(d.a.state.Spaces) != spaces+1 {
				t.Fatalf("expected the new space, got %d", len(d.a.state.Spaces))
			}
			if test.during != nil {
				test.during(d, sp)
				settleGit(d.tt)
			}
			shown := d.a.doc
			d.press("放弃合并")
			var told []string
			for range 6 {
				d.tt.Frame()
				told = append(told, d.tt.Texts()...)
			}
			settleGit(d.tt)
			d.has("已放弃合并")
			for _, text := range told {
				if strings.HasPrefix(text, "读取空间文件夹失败") {
					t.Fatalf("it says %q", text)
				}
			}
			if name == "visited" && !slices.Contains(told, "「"+shown.title()+"」不在现在这个版本里。") {
				t.Fatalf("it does not say where the document is: %q", told)
			}
			if stays := d.a.state.Get(sp.ID) != nil; stays != test.stays {
				t.Fatalf("the space stays: %v", stays)
			}
			if test.stays {
				return
			}
			if len(d.a.state.Spaces) != spaces || d.a.state.ActiveSpace() != was {
				t.Fatalf("%d spaces are left, and %q shows", len(d.a.state.Spaces), d.a.state.ActiveSpace().Name)
			}
			d.lacks("切换到 "+recipes, "找不到它的文件夹")
			d.a.refreshGitPanel()
			d.settle()
			if got := d.uncommitted(); !slices.Equal(got, before) {
				t.Fatalf("not committed are %q, not %q", got, before)
			}

			// The next pull brings it again.
			d.pull()
			if d.a.findSpaceByRoot(filepath.Join(d.root, recipes)) == nil {
				t.Fatal("expected the space again")
			}
		})
	}
}

// With commits that are not pushed the commits are merged first, and get a
// commit of their own. The changes come after that.
func TestGitPullInTwoSteps(t *testing.T) {
	bothPlaces(t, func(t *testing.T, d *gitDemo) {
		d.changes(3)
		d.theirs()
		d.show()
		d.pull()
		d.has("需要你决定", "没提交的改动", "合并远端的 3 个提交", "还没完成", "已自动合并")
		d.lacks("其他改动")
		d.wantFoot("正在合并远端的提交", "随后合进没提交的改动", "放弃合并")
		if n := len(d.a.gitWorkChanges()); n != 3 {
			t.Fatalf("%d changes are not committed: %+v", n, d.a.gitWorkChanges())
		}

		// The document holds what is committed meanwhile, and says so.
		if got := d.read(gitDemoMinutes); got == gitDemoMinutesV2 {
			t.Fatal("the minutes have changes that are not committed")
		}
		pm := d.a.gitPanel.snap.PendingMerge
		d.a.gitReview(d.repoRel(gitDemoMinutes), pm.Work)
		settleMerge(d.tt)
		d.has("没提交的改动，合并后放回来")
		d.wantPage("每天下午五点在群里同步一次数据。")

		d.a.gitResolve(gitDemoMinutes)
		settleMerge(d.tt)
		d.lacks("没有提交 · ")
		for m := d.merge(); len(m.left()) > 0; {
			d.tap("采用远端")
		}
		d.tap("完成合并")
		settleGit(d.tt)
		settleMerge(d.tt)

		// The commits are merged by now, and the same place is asked about once
		// more, with what was not committed.
		d.has("两边的提交已经合并", "没提交的改动里还有 1 个文件需要你决定", "其他改动", "合进本机的改动", "合并远端的 3 个提交")
		d.wantFoot("正在合并远端的提交", "合并完成后不会自动提交", "放弃合并")
		d.a.gitResolve(gitDemoMinutes)
		settleMerge(d.tt)
		d.has("没有提交", "周远 · 今天 13:47") // not who committed the merge
		for m := d.merge(); len(m.left()) > 0; {
			d.tap("采用本机")
		}
		d.tap("完成合并")
		settleGit(d.tt)
		d.has("合并完成，已经自动提交", "没提交的 3 个改动都还在", "推送")
		d.wantUncommitted(gitDemoMinutes, gitDemoIdeas, gitDemoCheck)
		if got := d.read(gitDemoMinutes); got != gitDemoMinutesV2 {
			t.Fatalf("the minutes are %q", got)
		}
		head := d.a.gitPanel.node(d.a.gitPanel.snap.HeadHash)
		if head == nil || !head.IsMerge || slices.ContainsFunc(head.Files, func(ch spacegit.FileChange) bool { return ch.Path == d.repoRel(gitDemoCheck) }) {
			t.Fatalf("expected a merge without what was not committed, got %+v", head)
		}
	})
}

// A document that nobody has to decide about can hold less than the user wrote
// for a while, too. A strip over it says so.
func TestGitPullSaysWhatIsPutAside(t *testing.T) {
	d := newGitDemo(t)
	d.push()
	d.mine()
	d.changes(3)
	d.theirs()
	d.show()
	d.pull()
	if got := d.read(gitDemoMinutes); strings.Contains(got, "每天下午五点") || !strings.Contains(got, "十月第四周") {
		t.Fatalf("the minutes are %q", got)
	}
	d.has("这里是上次提交的内容，没提交的改动在合并完成后放回来")
	d.press("查看改动")
	d.has("没提交的改动，合并后放回来")
	d.wantPage("每天下午五点在群里同步一次数据。")

	d.a.gitResolve(gitDemoPicture)
	settleMerge(d.tt)
	d.must(d.tt.Click("采用远端"))
	settleGit(d.tt)
	settleMerge(d.tt)
	d.has("两边的提交已经合并", "没提交的改动里还有 1 个文件需要你决定")
	d.lacks("没提交的改动，合并后放回来", "这里是上次提交的内容，没提交的改动在合并完成后放回来")
}

// Before the first commit there is nothing to merge with, so that one is still
// asked for.
func TestGitPullBeforeTheFirstCommit(t *testing.T) {
	d := newGitDemo(t)
	d.unborn()
	d.pull()
	if q := d.a.gitPanel.question; q == nil || q.action != "提交并拉取" {
		t.Fatalf("expected to be asked, got %+v, %q", q, d.tt.Texts())
	}
}

// inTerminal does what git reset --hard does in a terminal.
func (d *gitDemo) inTerminal() {
	d.t.Helper()
	repo, err := git.PlainOpen(d.root)
	d.must(err)
	wt, err := repo.Worktree()
	d.must(err)
	var tracked []string
	idx, err := repo.Storer.Index()
	d.must(err)
	for _, e := range idx.Entries {
		tracked = append(tracked, e.Name)
	}
	d.must(wt.Reset(&git.ResetOptions{Mode: git.HardReset, Files: tracked}))
	d.a.refreshGitPanel()
	d.settle()
}

// A merge that cannot go on can only be given up, and says so at once.
func TestGitPullThatCannotGoOn(t *testing.T) {
	d := newGitDemo(t)
	d.changes(3)
	d.push()
	d.theirs()
	d.show()
	d.pull()
	d.inTerminal()
	d.wantFoot("合并还没有完成", "没提交的改动都留着，放弃合并就放回来", "放弃合并")
	d.press("放弃合并")
	settleGit(d.tt)
	d.has("已放弃合并")
	d.wantUncommitted(gitDemoMinutes, gitDemoIdeas, gitDemoCheck)
}

// That is also so when everything the remote has changed waits for the user, who
// may be at it. The documents no longer hold what they wrote, and the version of
// the remote would take its place without a question.
func TestGitPullWhoseConflictsAreReset(t *testing.T) {
	bothPlaces(t, func(t *testing.T, d *gitDemo) {
		d.changes(3)
		d.push()
		d.rewritten(gitDemoMinutes, "改了标题", func(string) string { return "# 十月第三周周会纪要\n\n都换掉了。\n" })
		d.show()
		d.pull()
		if !d.recorded(gitDemoMinutes, gitDemoMinutesV2) {
			t.Error("no version of the minutes has what is not committed")
		}
		d.a.gitResolve(gitDemoMinutes)
		settleMerge(d.tt)
		d.merge()
		d.inTerminal()
		d.wantFoot("合并还没有完成", "没提交的改动都留着，放弃合并就放回来", "放弃合并")
		d.lacks("需要你决定", "解决", "解决冲突", "完成合并", "等你决定")
		d.has("没提交的改动", "Ideas", "发布清单", "查看改动") // all that the user had, not what the reset did
		if got := len(d.a.gitWorkChanges()); got != 3 {
			t.Errorf("%d changes are listed", got)
		}
		if b := d.a.gitBadge(); b.kind != gitBadgeFailed || !strings.Contains(d.a.gitToolbarTooltip(), "合并还没有完成") {
			t.Errorf("the button shows %+v, %q", b, d.a.gitToolbarTooltip())
		}
		if m := d.a.openMerge(d.a.doc); m != nil {
			t.Error("the conflict still shows")
		}
		d.press("放弃合并")
		settleGit(d.tt)
		d.has("已放弃合并")
		d.wantUncommitted(gitDemoMinutes, gitDemoIdeas, gitDemoCheck)
		if got := d.read(gitDemoMinutes); got != gitDemoMinutesV2 {
			t.Errorf("the minutes are %q", got)
		}
	})
}

// Giving up after the commits are merged also keeps what was written before that
// in a document that has a conflict now, and shows the text from before the pull.
func TestGitPullKeepsWhatWasWrittenMeanwhile(t *testing.T) {
	d := newGitDemo(t)
	d.twoSteps()
	d.add(gitDemoMinutes, "\n合并的时候写的一行。\n")
	d.a.checkDisk()
	settleGit(d.tt)
	d.a.gitResolve(gitDemoPicture)
	settleMerge(d.tt)
	d.tap("采用远端")
	settleGit(d.tt)
	settleMerge(d.tt)
	if pm := d.a.gitPanel.snap.PendingMerge; pm == nil || !pm.Uncommitted || strings.Contains(d.read(gitDemoMinutes), "合并的时候写的一行。") {
		t.Fatalf("setup: %+v, the minutes are %q", pm, d.read(gitDemoMinutes))
	}
	d.press("放弃合并")
	for range 6 {
		d.tt.Frame()
	}
	d.has("已放弃合并", "合并时改过的 1 篇在「最近删除」里")
	if got := d.read(gitDemoMinutes); got != gitDemoMinutesV2 {
		t.Errorf("the minutes are %q", got)
	}
	items := d.deleted()
	if len(items) != 1 || items[0].Path != gitDemoMinutes {
		t.Fatalf("copies: %+v", items)
	}
	if data, err := os.ReadFile(filepath.Join(d.a.bin.Dir, items[0].ID, "item")); err != nil || !strings.HasSuffix(string(data), "合并的时候写的一行。\n") {
		t.Errorf("the copy is %q, %v", data, err)
	}
}

// The strip that goes on to the next file is about one merge. Given up, or with
// a conflict of its own by the next pull, the document does not say it is merged.
func TestGitPullForgetsTheMergeBefore(t *testing.T) {
	d := newMergeDemo(t, gitDemoMinutes, gitDemoRoadmap)
	d.tap("解决冲突")
	d.merge().chooseRest(1)
	settleMerge(d.tt)
	d.tap("完成合并")
	settleGit(d.tt)
	settleMerge(d.tt)
	d.has("「周会纪要」已合并，还有 1 个文件需要你决定")
	d.press("放弃合并")
	settleGit(d.tt)
	d.lacks("「周会纪要」已合并，还有 1 个文件需要你决定")
	d.pull()
	settleMerge(d.tt)
	d.has("这篇文档在本机和远端都改过", "解决冲突")
	d.lacks("「周会纪要」已合并，还有 1 个文件需要你决定", "「周会纪要」已合并，还有 2 个文件需要你决定")
}

// Once all is decided, the document says the same as the panel, and not that
// there is a conflict.
func TestStripOfAMergeThatOnlyHasToEnd(t *testing.T) {
	d := newMergeDemo(t, gitDemoMinutes)
	d.tap("解决冲突")
	d.merge().chooseRest(1)
	settleMerge(d.tt)
	d.tap("以后再说")
	settleMerge(d.tt)
	if st := d.a.docStripFor(d.a.doc); st.tone != stripOK || st.buttons[0].label != "去完成" {
		t.Fatalf("the strip is %+v", st)
	}
	d.tap("去完成")
	d.has("2 处都决定好了", "完成合并")
}

// The pet leaves a page that shows changes, too.
func TestPetLeavesPagesOfChanges(t *testing.T) {
	d := newGitDemo(t)
	d.a.prefs.PetHidden = false
	d.changes(3)
	d.show()
	if !d.a.petShows() {
		t.Fatal("setup: no pet")
	}
	d.a.gitReview(d.repoRel(gitDemoMinutes), "")
	settleMerge(d.tt)
	d.review()
	if d.a.petShows() {
		t.Error("the pet sits on the changes")
	}
	d.press("返回编辑")
	if !d.a.petShows() {
		t.Error("the pet does not come back")
	}
}

// Messages show over the page and not over the panel, whose last line has
// buttons.
func TestToastsLeaveTheSidePanelFree(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		bothPlaces(t, func(t *testing.T, d *gitDemo) {
			i18n.SetLanguage(language)
			t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
			d.tt.Resize(1240, 800)
			d.a.prefs.GitPanelWidth = 500
			d.show()
			for _, sub := range []string{"文档回到了拉取之前的样子，没提交的改动也在", "这里是上次提交的内容，没提交的改动在合并完成后放回来"} {
				d.a.gitToast(i18n.T("已放弃合并"), i18n.T(sub), i18n.T("解决"), func() {})
				for range 6 {
					d.tt.Frame()
				}
				panel := d.sideParts()[sideFoot]
				at, ok := d.tt.AccessNamed(i18n.T("解决"))
				if !ok {
					t.Fatalf("no message in %q", d.tt.Texts())
				}
				if end := at.Bounds.X + at.Bounds.W; !d.a.sideBelow() && end > panel.X || d.a.sideBelow() && at.Bounds.Y+at.Bounds.H > panel.Y || at.Bounds.Y < 800/3 || !d.a.sideBelow() && at.Bounds.X < d.a.sidebarRoom() {
					t.Errorf("%s: the message %+v is over the panel %+v", language, at.Bounds, panel)
				}
			}
		})
	}
}

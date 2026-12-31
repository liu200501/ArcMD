package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/history"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/merge"
	"github.com/Ciao1019/ArcMD/internal/spacegit"
	"github.com/Ciao1019/ArcMD/internal/vault"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A pull does not need everything to be committed. The commits of both sides
// are merged first, and get a commit as always, and then the changes that are
// not committed. They stay uncommitted. Both steps may have something to decide.

// gitRetains returns what records the texts that a pull has put together with
// those of the remote, or asks about, as they were before, in the versions of
// their documents. No commit has them.
func (a *App) gitRetains() func(r spacegit.PullResult) {
	find := a.gitPlaces()
	return func(r spacegit.PullResult) {
		before := slices.Clone(r.Joined)
		for _, cf := range r.Conflicts {
			if r.Uncommitted && cf.LocalExists && !cf.Binary {
				before = append(before, spacegit.Joined{Path: cf.Path, Was: []byte(cf.LocalText)})
			}
		}
		for _, j := range before {
			if at, rel, ok := find(j.Path); ok && vault.IsDocument(rel) {
				_ = history.Retain(at.versions, rel, string(j.Was), time.Now().Add(-time.Second))
			}
		}
	}
}

// gitPulledToast tells how a pull ended that brought count commits by some
// people. left is how many changes are not committed, and settled says that the
// user had something to decide.
func (a *App) gitPulledToast(r spacegit.PullResult, count int, by string, left int, settled bool) {
	var joined []string
	for _, j := range r.Joined {
		if j.Path != spacegit.SpacesManifestFile { // ArcMD writes it by itself
			joined = append(joined, j.Path)
		}
	}
	if r.AutoMerged && left == 0 {
		a.gitMergedToast(count, by, len(r.Renumbered))
		return
	}
	title, sub, action, run := gitPlural("已拉取 %d 个新提交", count), "", "", func() {}
	switch {
	case r.AutoMerged:
		title, action, run = i18n.T("合并完成，已经自动提交"), i18n.T("推送"), a.gitPush
	case settled:
		title = gitPlural("合并完成，已拉取 %d 个新提交", count)
	}
	switch {
	case len(r.Renumbered) > 0:
		sub = renumberedNotice(len(r.Renumbered))
	case len(joined) == 1:
		sub = fmt.Sprintf(i18n.T("「%s」两边都改过，已自动合并"), gitFileName(joined[0]))
	case len(joined) > 1:
		sub = gitPlural("「%s」等 %d 个文件两边都改过，已自动合并", gitFileName(joined[0]), len(joined))
	case left > 0 && r.AutoMerged:
		sub = gitPlural("没提交的 %d 个改动都还在", left)
	case left > 0:
		sub = gitPlural("本机的 %d 个改动都还在，没有提交", left)
	case by != "":
		sub = fmt.Sprintf(i18n.T("来自 %s"), by)
	}
	if len(joined) > 0 {
		action, run = i18n.T("查看"), func() { a.gitReview(joined[0], "") }
	}
	a.gitToast(title, sub, action, run)
}

// gitFinishPull goes on with a pull that found changes which were not
// committed, once nothing of its current step is left to decide.
func (a *App) gitFinishPull() {
	p := &a.gitPanel
	pm, root := a.gitWorkMerge(), a.gitRoot()
	if pm == nil || !a.flushGitSpaces() {
		return
	}
	title, count, by, row := fmt.Sprintf(i18n.T("合并 %s"), pm.RemoteBranch), 0, pm.RemoteAuthor, ""
	if p.pending != nil {
		count, row = p.pending.Count, gitMergeKey(p.pending)
	}
	locked, retain := slices.Collect(maps.Keys(a.gitLockedRepoPaths())), a.gitRetains()
	type result struct {
		spacegit.PullResult
		err error
	}
	gitRun(a, gitCommitting, func(_ context.Context, root string) result {
		res, err := spacegit.FinishPull(root, title, locked...)
		retain(res)
		return result{res, err}
	}, func(r result, d gitData) {
		if r.err == nil && !pm.Uncommitted && row != "" {
			// The row of the merge turns into that of its commit.
			made := r.CommitHash
			if d.pending != nil {
				made = d.pending.RemoteHash
			}
			p.commits.alias[gitCommitKey(made)], p.events.alias[gitCommitKey(made)] = row, row
		}
		a.refreshTree()
		a.gitEnd(d, gitCue{drop: 45})
		switch {
		case r.err != nil:
			p.failed = &gitFailure{kind: gitCommitting, why: gitWhy(r.err), final: errors.Is(r.err, spacegit.ErrMergeHeadMoved)}
		case len(r.Conflicts) > 0:
			a.gitToast(i18n.T("两边的提交已经合并"), gitPlural("没提交的改动里还有 %d 个文件需要你决定", len(r.Conflicts)), i18n.T("解决"), func() { a.settleNext(mergeGit) })
		case r.CommitHash != "":
			a.gitLater(420, func() { a.gitPulledToast(r.PullResult, count, by, len(d.snap.Changes), true) })
		}
	}, func(r result) {
		if r.err != nil {
			a.notify("「%s」的合并没有完成。%v", a.gitNameOf(root), gitWhy(r.err))
		}
	})
}

// gitWorkMerge is the merge that waits when it belongs to a pull that found
// changes which were not committed.
func (a *App) gitWorkMerge() *spacegit.PendingMerge {
	if pm := a.gitPanel.snap.PendingMerge; pm != nil && pm.Work != "" {
		return pm
	}
	return nil
}

// gitAside reports whether the changes of the file rel are kept aside: while
// the commits are merged, and when another program took the file back, it holds
// what is committed.
func (a *App) gitAside(rel string) bool {
	pm := a.gitWorkMerge()
	return pm != nil && (!pm.Uncommitted || pm.Undone) && slices.Contains(pm.Aside, rel)
}

// gitWorkChanges are the changes that are not committed while a merge waits,
// without those the merge has made itself or asks about.
func (a *App) gitWorkChanges() []spacegit.FileChange {
	p := &a.gitPanel
	pm := a.gitWorkMerge()
	if pm == nil {
		return nil
	}
	all := slices.Clone(p.snap.Aside)
	if pm.Undone {
		return all
	}
	for _, ch := range p.snap.Changes {
		switch {
		case slices.Contains(pm.Resolved, ch.Path), slices.ContainsFunc(pm.Conflicts, func(c spacegit.MergeConflict) bool { return c.Path == ch.Path }):
		case !pm.Uncommitted && slices.Contains(pm.WrittenPaths, ch.Path):
		default:
			all = append(all, ch)
		}
	}
	return all
}

// gitMergedFiles are the files that the merge of the commits has changed without
// asking.
func (a *App) gitMergedFiles() []string {
	pm := a.gitPanel.snap.PendingMerge
	if pm == nil || pm.Uncommitted || pm.Undone {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(pm.WrittenPaths), func(rel string) bool {
		return slices.ContainsFunc(pm.Conflicts, func(c spacegit.MergeConflict) bool { return c.Path == rel }) || slices.Contains(pm.Resolved, rel)
	})
}

// workFiles lists the changes that are not committed below what a merge asks.
func (v *gitView) workFiles(few int, comes s.Attr) {
	a, p := v.a, v.p
	files := func() []spacegit.FileChange { a.watchModel(); return a.gitWorkChanges() }
	all := func() bool { a.watchModel(); return p.allFiles }
	ui.Show(func() bool { return len(files()) > 0 }, func() {
		ui.DynamicOn(func() bool { a.watchModel(); pm := a.gitWorkMerge(); return pm != nil && pm.Uncommitted && !pm.Undone }, func(last bool) {
			title := i18n.T("没提交的改动")
			if last {
				title = i18n.T("其他改动")
			}
			v.subhead(title, func() string { return fmt.Sprint(len(files())) }, func() {
				ui.DynamicOn(func() (n [2]int) {
					for _, ch := range files() {
						n[0], n[1] = n[0]+ch.Added, n[1]+ch.Removed
					}
					return n
				}, func(n [2]int) { v.numbers(n[0], n[1]) })
			}, comes)
		})
		ui.For(func() []string {
			var rels []string
			for _, ch := range files() {
				if rels = append(rels, ch.Path); len(rels) == few && !all() {
					break
				}
			}
			return rels
		}, func(rel string) string { return rel }, v.workFile)
		ui.Show(func() bool { return len(files()) > few }, func() {
			v.moreFiles("git-more-work", sideChanges, all, func() int { return len(files()) - few }, func() { p.allFiles = !p.allFiles })
		})
		ui.Box().Style(s.Height(7))
	})
}

// workFile is a file whose changes are not committed, while a merge waits. They
// cannot be discarded before that is over.
func (v *gitView) workFile(rel string) {
	a, p := v.a, v.p
	var last spacegit.FileChange // while the row leaves
	change := func() spacegit.FileChange {
		a.watchModel()
		all := a.gitWorkChanges()
		if i := slices.IndexFunc(all, func(ch spacegit.FileChange) bool { return ch.Path == rel }); i >= 0 {
			last = all[i]
		}
		return last
	}
	version := func() string {
		if a.gitAside(rel) {
			return a.gitWorkMerge().Work
		}
		return ""
	}
	v.fileRow(sideFile{
		key: "git-work-" + rel, rel: rel,
		change: func() sideChange { return gitSideChange(change()) },
		note: func() string {
			a.watchModel()
			when := ""
			if !a.gitAside(rel) { // else its file was written by the merge
				when = gitEdited(p.edited[rel], a.gitNow())
			}
			return a.gitFileFolder(rel, when)
		},
		mark:  func() string { return gitJoinedMark(change()) },
		shown: func() bool { a.watchModel(); return a.reviewing(rel, version()) },
		open:  func() { a.gitReview(rel, version()) },
		menu: func(m *editor.PopupMenu, _ ui.Element, gone bool) {
			menuItem(m, iconFile, i18n.T("打开")).Disabled(gone).OnClick(func() { a.gitOpenRepoFile(rel) })
			v.copyPath(m, rel)
		},
		enter: s.Enter(s.Opacity(0), s.Y(6), s.Collapse(true)),
	})
}

func gitSideChange(ch spacegit.FileChange) sideChange {
	out := sideChange{known: ch.Path != "", added: ch.Added, removed: ch.Removed}
	switch ch.Status {
	case spacegit.StatusAdded, spacegit.StatusUntracked:
		out.status = merge.StatusAdded
	case spacegit.StatusDeleted:
		out.status = merge.StatusDeleted
	}
	return out
}

// gitJoinedMark says of a change that a pull has put it together with one of
// the remote.
func gitJoinedMark(ch spacegit.FileChange) string {
	if !ch.Joined {
		return ""
	}
	return i18n.T("已自动合并")
}

// gitMergeFoot is the last line of the panel while a merge waits.
func (a *App) gitMergeFoot() gitFoot {
	p, pm := &a.gitPanel, a.gitPanel.snap.PendingMerge
	last := pm.Uncommitted
	pick := func(uncommitted, committed string) string {
		if last {
			return i18n.T(uncommitted)
		}
		return i18n.T(committed)
	}
	giveUp := func(f gitFoot) gitFoot {
		f.button, f.do = i18n.T("放弃合并"), gitDoAbort
		return f
	}
	failed := gitFoot{whole: true, icon: iconAlert, tone: gitFootFailed, title: pick("合并还没有完成", "合并还没有提交")}
	switch {
	case pm.Undone:
		failed.sub, failed.reason = i18n.T("没提交的改动都留着，放弃合并就放回来"), i18n.T("拉取没有做完，或者另一个 Git 程序改回了文件，没法接着合并。")
		return giveUp(failed)
	case len(pm.Conflicts) > 0:
		f := gitFoot{whole: true, icon: iconGitMerge, title: i18n.T("正在合并远端的提交"), sub: pick("合并完成后不会自动提交", "都决定好以后自动提交")}
		if pm.Work != "" && !last {
			f.sub = i18n.T("随后合进没提交的改动")
		}
		return giveUp(f)
	case p.failed != nil && p.failed.kind == gitCommitting:
		failed.reason = p.failed.why
		if p.failed.final {
			failed.sub = i18n.T("现在的内容会先存进「最近删除」")
			return giveUp(failed)
		}
		failed.sub, failed.button, failed.do = i18n.T("决定都还在，没有丢"), i18n.T("重试"), gitDoFinish
		return failed
	case p.busy == gitCommitting:
		return gitFoot{icon: iconLoader, tone: gitFootBusy, title: pick("正在完成合并…", "正在提交合并…"), sub: i18n.T("都决定好了")}
	}
	f := gitFoot{whole: true, icon: iconGitMerge, title: i18n.T("冲突都解决了"), sub: i18n.T("提交以后合并就完成了"), button: gitCommitWord(), do: gitDoFinish}
	if last {
		f.sub, f.button = i18n.T("合并完成后不会自动提交"), i18n.T("完成合并")
	}
	return f
}

// asideStrip is over a document that holds what is committed while the commits
// of both sides are merged. Nobody should write again what is only put aside.
func (a *App) asideStrip(d *document) docStrip {
	if rel, ok := a.gitRepoRel(d.space, d.rel); !ok || !a.gitAside(rel) {
		return docStrip{}
	}
	text := "这里是上次提交的内容，没提交的改动在合并完成后放回来"
	if a.gitWorkMerge().Undone {
		text = "没提交的改动都留着，放弃合并就放回来"
	}
	return docStrip{
		icon: iconGitMerge, text: i18n.T(text),
		buttons: [3]stripButton{{do: stripDoAside, label: i18n.T("查看改动")}},
	}
}

func (a *App) reviewAside(d *document) {
	if pm := a.gitWorkMerge(); pm != nil {
		if rel, ok := a.gitRepoRel(d.space, d.rel); ok {
			a.gitReview(rel, pm.Work)
		}
	}
}

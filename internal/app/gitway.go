package app

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/spacegit"
	"github.com/egoist/mygo/ui"
)

// gitOwner is which repositories keep the versions of the spaces.
type gitOwner uint8

const (
	gitEach   gitOwner = iota // every space has its own
	gitShared                 // the spaces in the main folder have one together
)

func (w gitOwner) pref() string {
	if w == gitShared {
		return prefs.GitShared
	}
	return prefs.GitEach
}

// findGitWay reads what the user has chosen. Who has used Git before there was a
// choice goes on as before.
func (a *App) findGitWay() {
	p := &a.gitPanel
	p.way, p.chosen = gitEach, true
	switch a.prefs.GitRepository {
	case prefs.GitShared:
		p.way = gitShared
		return
	case prefs.GitEach:
		return
	}
	own := slices.ContainsFunc(a.state.Spaces, func(sp *space.Space) bool {
		root, _ := a.gitPlaceOf(sp)
		return spacegit.IsRepo(root)
	})
	main := a.gitMain()
	_, err := os.Stat(filepath.Join(main, spacegit.SpacesManifestFile))
	switch {
	case spacegit.IsRepo(main) && a.findSpaceByRoot(main) == nil && (err == nil || !own):
		p.way = gitShared
	case !own:
		p.chosen = false
		return
	}
	a.prefs.GitRepository = p.way.pref() // saved with the next change
}

// gitKeyOf returns what the login of the repository at root is kept under.
func (a *App) gitKeyOf(root string) string {
	if a.gitShares(root) {
		return gitGlobalKey
	}
	for _, sp := range a.gitSpacesIn(root) {
		return sp.ID
	}
	return ""
}

// gitNameOf returns what the repository at root is called.
func (a *App) gitNameOf(root string) string {
	if a.gitShares(root) {
		return i18n.T("所有空间")
	}
	for _, sp := range a.gitSpacesIn(root) {
		return sp.Name
	}
	return filepath.Base(root)
}

// gitPickWay is the answer to the question a panel asks before Git is first
// used.
func (a *App) gitPickWay(way gitOwner) {
	p := &a.gitPanel
	if p.chosen || p.way == way || p.busy != gitIdle && p.busy != gitReading {
		return
	}
	p.way = way
	a.syncGitSpace()
	a.modelChanged()
}

// storeGitWay keeps the way for the next launch.
func (a *App) storeGitWay() {
	if now := a.gitPanel.way.pref(); a.prefs.GitRepository != now {
		a.prefs.GitRepository = now
		a.savePrefs()
	}
}

// ---- changing it

// gitSwitch is the question whether the repositories are changed over.
type gitSwitch struct {
	open bool
	to   gitOwner
	stop string // why it cannot be done now
	goTo func() // leads to what has to be decided first

	shared  gitHeld
	spaces  []gitHeld // those in the main folder
	outside []gitHeld // theirs stays as it is either way
	changes int       // what is in no commit yet, for a shared one that is new
	join    *gitRemoteModalState
	working bool
	failed  string
	asked   uint64
}

// gitHeld is what the user has in a repository.
type gitHeld struct {
	space *space.Space // nil for the shared one
	root  string
	is    bool
	old   string // where ArcMD 1.0.1 put it away, "" when it is at root
	read  bool
	kept  spacegit.Kept
}

// askGitWay asks before the spaces get other repositories. With join the shared
// one is connected to the remote that it has.
func (a *App) askGitWay(to gitOwner, join *gitRemoteModalState) {
	p := &a.gitPanel
	if to == p.way || p.change.working {
		return
	}
	a.closeToast(gitWayToast) // what it offers is asked here
	p.change = gitSwitch{open: true, to: to, join: join, asked: p.change.asked + 1}
	c := &p.change
	defer a.modelChanged()
	if c.stop, c.goTo = a.gitStaysFor(); c.stop != "" {
		return
	}
	main := a.gitMain()
	c.shared = gitHeld{root: main, is: spacegit.IsRepo(main)}
	for _, sp := range a.state.Spaces {
		switch {
		case sp.IsExternal() || sp.TemporarySpace || strings.TrimSpace(sp.Root) == "":
		case a.gitFolderOf(sp) == "":
			c.outside = append(c.outside, gitHeld{space: sp, is: spacegit.IsRepo(sp.Root)})
		default:
			h := gitHeld{space: sp, root: filepath.Clean(sp.Root)}
			if h.is = spacegit.IsRepo(h.root); !h.is && to == gitEach {
				h.old = a.gitPutAway(sp)
				h.is = h.old != ""
			}
			c.spaces = append(c.spaces, h)
		}
	}
	if !c.shared.is && join == nil && !slices.ContainsFunc(c.spaces, func(h gitHeld) bool { return h.is }) {
		c.open = false // there is nothing to know about it
		a.setGitWay(to)
		return
	}
	id, shared, spaces := c.asked, c.shared, slices.Clone(c.spaces)
	ask := func(read func() func()) {
		a.inBackground(func() func() {
			tell := read()
			return func() {
				if c.asked == id {
					tell()
					a.modelChanged()
				}
			}
		})
	}
	ask(func() func() {
		for _, h := range append([]*gitHeld{&shared}, pointers(spaces)...) {
			if h.is {
				h.kept, _ = spacegit.KeptIn(cmp.Or(h.old, h.root))
			}
			h.read = true
		}
		return func() { c.shared, c.spaces = shared, spaces }
	})
	if to == gitShared && !shared.is && join == nil {
		ask(func() func() {
			n := 0
			for _, h := range spaces {
				if h.is {
					snap, _ := spacegit.Status(h.root)
					n += len(snap.Changes)
				}
			}
			return func() { c.changes = n }
		})
	}
}

func pointers[T any](list []T) []*T {
	out := make([]*T, len(list))
	for i := range list {
		out[i] = &list[i]
	}
	return out
}

func (a *App) closeGitSwitch() {
	if c := &a.gitPanel.change; !c.working {
		c.open = false
		a.modelChanged()
	}
}

// gitStaysFor returns why the spaces cannot get other repositories now, or
// nothing. goTo leads to what has to be decided first.
func (a *App) gitStaysFor() (why string, goTo func()) {
	p := &a.gitPanel
	for root := range p.running {
		busy := p.busy
		if root != p.repoRoot {
			busy = p.away[root].busy
		}
		text := i18n.T("「%s」里还有操作没有完成，完成以后就可以切换。")
		switch busy {
		case gitPushing:
			text = i18n.T("「%s」正在推送。推送完成以后就可以切换。")
		case gitPulling:
			text = i18n.T("「%s」正在拉取。拉取完成以后就可以切换。")
		}
		return fmt.Sprintf(text, a.gitNameOf(root)), nil
	}
	for _, sp := range a.state.Spaces {
		root, _ := a.gitPlaceOf(sp)
		if root == "" || a.gitFolderOf(sp) == "" || spacegit.MergeSince(root).IsZero() {
			continue
		}
		merging, err := spacegit.LoadPendingMerge(root)
		if err == nil && merging == nil {
			continue
		}
		why = fmt.Sprintf(i18n.T("「%s」的合并还没有完成。完成以后就可以切换。"), a.gitNameOf(root))
		if merging != nil && len(merging.Conflicts) > 0 {
			why = gitPlural("「%s」里还有 %d 个文件需要你决定。处理完再切换，没有决定的内容就不会混进另一个仓库。", a.gitNameOf(root), len(merging.Conflicts))
		}
		return why, func() {
			if a.gitRoot() != root {
				a.switchSpace(sp.ID)
			}
			a.settingsOpen = false
			a.gitCommand(func() {
				if a.gitRoot() == root {
					a.settleNext(mergeGit)
				}
			})
		}
	}
	return "", nil
}

// gitDoSwitch is the answer to askGitWay.
func (a *App) gitDoSwitch() {
	c := &a.gitPanel.change
	if !c.open || c.working || c.stop != "" {
		return
	}
	if c.stop, c.goTo = a.gitStaysFor(); c.stop != "" {
		a.modelChanged()
		return
	}
	c.working, c.failed = true, ""
	a.modelChanged()
	back := slices.DeleteFunc(slices.Clone(c.spaces), func(h gitHeld) bool { return h.old == "" })
	a.inBackground(func() func() {
		var err error
		var of string
		for _, h := range back {
			if err = gitPutBack(h.old, h.root); err != nil {
				of = h.space.Name
				break
			}
		}
		return func() {
			c.working = false
			if err != nil {
				c.failed = fmt.Sprintf(i18n.T("没能找回「%s」原来的仓库。%v"), of, gitWhy(err))
				a.modelChanged()
				return
			}
			to, join, create := c.to, c.join, c.creates()
			c.open = false
			a.setGitWay(to)
			switch {
			case join != nil:
				a.gitJoin(*join)
			case create:
				a.gitCreateShared()
			}
		}
	})
}

// setGitWay gives the spaces their other repositories. Those from before stay
// where they are.
func (a *App) setGitWay(way gitOwner) {
	p := &a.gitPanel
	if way == p.way {
		return
	}
	was := p.way
	a.closeGitReviews("")
	p.way, p.chosen = way, true
	a.storeGitWay()
	if main := a.gitMain(); way == gitShared && spacegit.IsRepo(main) {
		// The list of the spaces is as old as the last time it was in use.
		_, _ = a.writeGitSpacesManifest()
	}
	a.leaveGitRoot(a.gitRoot())
	a.syncGitSpace()
	title := i18n.T("现在每个空间一个仓库")
	if way == gitShared {
		title = i18n.T("现在所有空间共用一个仓库")
	}
	// What else happens with it does not take this one away.
	a.undos = append(a.undos, ui.Toast{ID: gitWayToast, Title: title, Timeout: gitToastTime, Action: i18n.T("换回去"), OnAction: func() {
		if why, _ := a.gitStaysFor(); why != "" {
			a.askGitWay(was, nil) // it tells that
			return
		}
		a.setGitWay(was)
	}})
	a.modelChanged()
}

// gitCreateShared begins the shared repository.
func (a *App) gitCreateShared() {
	p, main := &a.gitPanel, a.gitMain()
	if a.gitRoot() == main {
		a.gitInit(nil)
		return
	}
	// The current space is somewhere else, and so the panel shows another one.
	if !a.flush() {
		return
	}
	_, err := a.writeGitSpacesManifest()
	if err != nil {
		a.notify("开启 Git 失败。%v", gitWhy(err))
		return
	}
	p.running[main]++
	a.inBackground(func() func() {
		err := spacegit.Init(main)
		if err == nil {
			_ = spacegit.LogActivity(main, spacegit.Activity{Kind: spacegit.ActivityInit, When: a.gitNow()})
		}
		return func() {
			a.gitEnded(main)
			if err != nil {
				a.notify("开启 Git 失败。%v", gitWhy(err))
			}
			a.gitBack(main)
		}
	})
}

// gitJoin connects the shared repository to the remote in with and takes in
// what is there.
func (a *App) gitJoin(with gitRemoteModalState) {
	p := &a.gitPanel
	root := a.gitMain()
	p.remote.tests++
	with.key, with.repoRoot, with.tests = gitGlobalKey, root, p.remote.tests
	with.authorName, with.authorEmail, with.ownAuthor, with.userAuthor = "", "", [2]string{}, [2]string{} // they were about the space
	a.inBackground(func() func() {
		var err error
		if kept, _ := spacegit.KeptIn(root); kept.URL == "" || kept.URL == strings.TrimSpace(with.url) {
			err = a.saveGitRemoteConfig(root, &with)
		} // else it goes on with the one it has
		return func() {
			switch {
			case err != nil:
				a.notify("远端设置没有保存。%v", gitWhy(err))
			case a.gitRoot() != root:
			case spacegit.IsRepo(root):
				a.syncGitSpace()
				a.gitCommand(a.gitPull)
			default:
				a.openGitPanel()
				a.gitInit(func(bool) { a.gitCommand(a.gitPull) })
			}
		}
	})
}

// ---- repositories from before

// gitPutAway returns where ArcMD 1.0.1 put the repository of sp when all spaces
// got one together, or "".
func (a *App) gitPutAway(sp *space.Space) string {
	dir := filepath.Join(a.cfg.ConfigDir, "git-backups")
	files, err := os.ReadDir(dir)
	if err != nil || !isDir(sp.Root) {
		return ""
	}
	name := a.gitFolderOf(sp)
	if name == "" || name == "." {
		name = sp.ID
	}
	name = strings.NewReplacer("/", "_", `\`, "_", ":", "_").Replace(name)
	is := regexp.MustCompile("^" + regexp.QuoteMeta(name) + `-\d{8}-\d{6}(-\d+)?\.git$`)
	last := ""
	for _, f := range files {
		if f.IsDir() && is.MatchString(f.Name()) {
			last = f.Name() // they are sorted by name, and so by time
		}
	}
	if last == "" {
		return ""
	}
	return filepath.Join(dir, last)
}

// gitPutBack is the way back, unless there is another repository by now.
func gitPutBack(old, root string) error {
	if spacegit.IsRepo(root) {
		return nil
	}
	return movePathAcrossVolumes(old, filepath.Join(root, ".git"))
}

// ---- a space that is somewhere else

// gitAskMoveIn asks before the folder of a space goes into the main folder,
// where the shared repository is.
func (a *App) gitAskMoveIn(from ui.Element) {
	sp := a.state.ActiveSpace()
	if !a.gitOutside(sp) || a.gitPanel.moving != "" {
		return
	}
	target, id := a.gitRoomFor(sp), sp.ID
	ask := func(kept spacegit.Kept) {
		text := fmt.Sprintf(i18n.T("文件夹会从 %s 移到 %s，以后跟其他空间一起提交。"), shortPath(sp.Root), shortPath(target))
		if kept.Versions > 0 {
			text += gitPlural("它自己的 %d 个版本会保留，换回「每个空间一个仓库」时接着用。", kept.Versions)
		}
		a.gitAsk(gitQuestion{
			title: fmt.Sprintf(i18n.T("把「%s」移进主目录？"), sp.Name), text: text, action: i18n.T("移动"),
			run: func() { a.gitMoveIn(id, target) },
		}, from)
	}
	gitDo(a, func() spacegit.Kept {
		kept, _ := spacegit.KeptIn(sp.Root)
		return kept
	}, ask)
}

// gitRoomFor returns the folder sp gets in the main folder.
func (a *App) gitRoomFor(sp *space.Space) string {
	name := strings.TrimSpace(filepath.Base(sp.Root))
	if name == "" || strings.HasPrefix(name, ".") || strings.ContainsAny(name, `/\:`) {
		name = filepath.Base(a.defaultRoot(sp.Name))
	}
	return uniquePath(a.gitMain(), name)
}

// gitMoveIn moves the folder of a space to target. On another disk it is copied
// first, and the old one goes to the trash after that.
func (a *App) gitMoveIn(id, target string) {
	p := &a.gitPanel
	sp := a.state.Get(id)
	if sp == nil || !a.gitOutside(sp) || p.moving != "" || !a.flush() {
		return
	}
	from, main := filepath.Clean(sp.Root), a.gitMain()
	switch {
	case p.running[from] > 0 || p.running[main] > 0 || !spacegit.MergeSince(from).IsZero():
		a.notify("「%s」里还有没完成的操作或合并，完成以后再移动。", sp.Name)
		return
	case a.cloudSyncing():
		a.notify("云端同步正在进行，完成以后再移动。")
		return
	}
	err := os.MkdirAll(main, 0o755)
	if err != nil {
		a.notify("移动空间「%s」失败。%v", sp.Name, err)
		return
	}
	a.releasePDFHandles(sp, "")
	a.beforeFolderChange(sp)
	moved := func() {
		sp.Root = target
		for _, d := range a.residentDocuments() {
			if d.space == sp {
				d.historyRoot = a.historyRoot(sp)
			}
		}
		delete(a.pageTrees, sp.ID)
		a.invalidatePageDBCache(sp.ID)
		a.invalidateConflictsCache()
		a.invalidateResolvedImages()
		a.home.indexDirty = true
		a.saveState()
		a.syncWatches()
		a.refreshTree()
		a.refreshSearch()
		if a.settingsOpen && a.settingsTab == tabSpaces {
			a.refreshSettingsSpacesCache()
		}
		a.onCloudFilesChanged(sp.ID)
		a.syncGitSpace()
		a.syncGitSpacesManifestOnSave()
		a.gitToast(fmt.Sprintf(i18n.T("「%s」已移进主目录"), sp.Name), "", "", nil)
	}
	if os.Rename(from, target) == nil {
		moved()
		return
	}
	p.moving = sp.Name
	a.modelChanged()
	a.inBackground(func() func() {
		err := copyDirRecursive(from, target)
		if err != nil {
			_ = os.RemoveAll(target) // nothing but the copy is in it
		}
		return func() {
			if p.moving = ""; err != nil {
				a.notify("移动空间「%s」失败。%v", sp.Name, err)
				a.modelChanged()
				return
			}
			moved()
			if err := a.trashItem(from); err != nil {
				a.notify("原来的文件夹 %s 没能移到废纸篓，可以自己删除。", shortPath(from))
			}
		}
	})
}

// gitLetsMainGo reports whether another folder can take the place of the main
// one, and says why not.
func (a *App) gitLetsMainGo() bool {
	if a.gitPanel.way == gitShared && a.gitPanel.running[a.gitMain()] > 0 {
		a.notify("共用仓库里还有操作没有完成，完成以后再更改文件夹。")
		return false
	}
	return true
}

// gitMainMoved is told that another folder has taken the place of was. The
// shared repository does not go with it.
func (a *App) gitMainMoved(was string) {
	a.syncGitSpace()
	if a.gitPanel.way == gitShared && was != a.gitMain() && spacegit.IsRepo(was) {
		a.notify("共用仓库还在原来的文件夹 %s 里，改回去就能接着用。", shortPath(was))
	}
}

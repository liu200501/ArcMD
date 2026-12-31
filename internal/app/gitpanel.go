package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/spacegit"
	"github.com/Ciao1019/ArcMD/internal/telemetry"
	"github.com/Ciao1019/ArcMD/internal/trashbin"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

// This file has the state of the version control panel and what its buttons
// do. gitrows.go makes the rows of its two timelines from the state,
// gitrail.go draws the lines between them, and gitview.go the panel.

const (
	// gitNetworkTimeout is how long the remote may take to answer a question.
	// A push or a pull takes as long as it goes on.
	gitNetworkTimeout = 30 * time.Second
	// gitLookTimeout is the same while the user waits for something to be saved.
	gitLookTimeout = 10 * time.Second
	// gitPatience is how long closing the app waits for the network.
	gitPatience = 10 * time.Second
	// gitFrame is enough time for what changed to show.
	gitFrame = 32 * time.Millisecond
	// gitSoon is how long an operation takes before the buttons that wait for
	// it show that, and gitTwice how close a second click counts as part of a
	// double click.
	gitSoon  = 300 * time.Millisecond
	gitTwice = 400 * time.Millisecond
	// gitWorkShown is the least time, in milliseconds, that the panel says
	// what it is doing, so that quick work does not flash.
	gitWorkShown = float32(500)
	gitPage      = 60
	gitCheckGap  = 5 * time.Minute
	gitToastTime = 6500 * time.Millisecond
	gitToastID   = "git"
	gitWayToast  = "git-way" // offers to have the other kind of repositories again
	// gitFewFiles is how many changed files show before the others are asked
	// for.
	gitFewFiles = 4
)

// gitBusy is what the panel is doing.
type gitBusy uint8

const (
	gitIdle gitBusy = iota
	gitReading
	gitStarting // making the repository
	gitCommitting
	gitPushing
	gitPulling
	gitWorking // something short that needs no words
)

// gitPending is a merge that is not finished.
type gitPending struct {
	*spacegit.PendingMerge
	Since time.Time
	Count int // the commits it brings
	Files int // the files with changes that are not committed
	// Places counts where the user has to decide in each file.
	Places map[string]int
	Gone   map[string]bool // the files to decide about that the folder no longer has
}

// gitOp is a push on its way, as the activity tells it.
type gitOp struct{ act spacegit.Activity }

// gitAway is a push or a pull that goes on while its repository does not show.
type gitAway struct {
	busy   gitBusy
	op     *gitOp
	cancel context.CancelFunc
}

// gitFailure is what went wrong last, for the last line of the panel.
type gitFailure struct {
	kind   gitBusy
	why    string
	remote bool // the settings of the remote may help
	behind bool // the remote has to be pulled first
	final  bool // trying again does not
	misfit bool // the remote is for the other kind of repository
}

// gitQuestion asks before something that changes files or loses commits.
type gitQuestion struct {
	title, text, action string
	danger              bool
	left                bool // it is aligned with the left of what it points to
	run                 func()
	// at is what it points to in the panel, once it was shown: a panel that is
	// made anew has nothing there yet.
	at ui.Rect
}

type gitDraft struct {
	msg, body string
	note      bool
}

// gitCached holds the last verified state of a repository so switching back to
// its space renders without flashing while a fresh read checks the disk.
type gitCached struct {
	snap     spacegit.RepoSnapshot
	edited   map[string]time.Time
	timeline spacegit.Timeline
	branch   string
	origin   string
	author   string
	pending  *gitPending
	log      []spacegit.Activity
	limit    int
	whole    bool
}

type gitPanelState struct {
	open     bool
	activity bool // shows what happened instead of the versions
	repoRoot string

	// chosen says that the user chose way, and folders are where the spaces are
	// in the shared repository (see gitPlaceOf).
	way     gitOwner
	chosen  bool
	folders map[[2]string]string
	change  gitSwitch
	moving  string // the space whose folder is copied into the main one

	// The cards tell about snap; edited is when its files were written, and
	// changeAt where each is among its changes. cached says that the shown
	// state came from cache and has not been verified against disk yet.
	snap     spacegit.RepoSnapshot
	edited   map[string]time.Time
	changeAt map[string]int
	loadErr  string
	planned  string // the address of the remote that is set before Git is on
	cache    map[string]gitCached
	cached   bool

	// The timelines tell about these. They run ahead of the cards while a
	// pull brings its commits in one after another.
	timeline        spacegit.Timeline
	branch, origin  string
	author          string
	pending         *gitPending
	brought         map[string]int // the newest commit of pending to change a file
	log             []spacegit.Activity
	limit           int
	commits, events *gitList
	sides           map[string]gitSide
	expanded        string // the version that shows its files
	fx              *gitFX

	busy     gitBusy
	begun    time.Time // when the operation or the question began, by the clock of the motions
	op       *gitOp
	failed   *gitFailure
	cancelOp context.CancelFunc // of a push or a pull that was not canceled yet
	canceled bool               // it was, and has not ended
	opID     uint64
	leaving  []func() // what gitLater waits with, for when the space is left first

	// running counts the operations of each repository that have not ended, also
	// of one that no longer shows. left says that the one of this repository
	// began before it was left for a while: only its end will be known. away are
	// the pushes and pulls of the others. missed are files that went during an
	// operation, and rested is what waits for all of them to end.
	running map[string]int
	left    bool
	away    map[string]gitAway
	missed  map[string][]string
	rested  func()
	// awayPins are the pins of each space that are known to be in another
	// version of it only.
	awayPins map[string]string
	// follows is the repository whose documents follow what just changed it.
	follows string

	// reads numbers what is read from the repository. reading is the one on
	// its way, 0 without one, and again says to read once more after it, whole
	// that this is for the timelines too. stale is when files changed during
	// an operation, look says that the remote should be asked for news, and
	// after what to do once the repository is read.
	reads, reading uint64
	again, whole   bool
	stale          time.Time
	look           bool
	refreshQueued  bool
	after          func()
	checked        map[string]time.Time
	stopCheck      context.CancelFunc

	commitMsg, commitBody string
	noteOpen              bool
	noteFocus             bool // the note takes the keys
	pushAfter             bool // committing also pushes
	drafts                map[string]gitDraft
	allFiles, allMerged   bool   // the lists show all their files
	allOf                 string // and so does this version

	branchOpen  bool
	branchFocus bool // the name of the new branch takes the keys
	branchName  string
	question    *gitQuestion
	from        ui.Element // what the question points to
	asker       string     // the version whose button asked it
	branchBtn   ui.Element
	message     ui.Element

	remote gitRemoteModalState
	saves  sync.Map // the *gitSaved of each login

	// Tests replace these: clock is the time of day, and background runs
	// work and then, in the window, what it returns.
	clock      func() time.Time
	background func(work func() (done func()))
}

// gitSpace returns the current space when it is a folder Git can keep.
func (a *App) gitSpace() *space.Space {
	sp := a.state.ActiveSpace()
	if sp == nil || sp.IsExternal() || sp.Root == "" {
		return nil
	}
	return sp
}

func (a *App) gitNow() time.Time {
	if a.gitPanel.clock != nil {
		return a.gitPanel.clock()
	}
	return time.Now()
}

// inBackground runs work in the background and then, in the window, what it
// returns. Without a window it waits for the work.
func (a *App) inBackground(work func() (done func())) {
	switch {
	case a.gitPanel.background != nil:
		a.gitPanel.background(work)
	case a.win == nil:
		work()()
	default:
		go func() { a.win.Update(work()) }()
	}
}

// gitDo runs work in the background and then done in the window, unless the
// panel shows another repository by then.
func gitDo[T any](a *App, work func() T, done func(T)) {
	root := a.gitRoot()
	if root == "" {
		return
	}
	a.inBackground(func() func() {
		v := work()
		return func() {
			if a.gitRoot() == root {
				done(v)
				a.modelChanged()
			}
		}
	})
}

// gitData is what a repository holds at one moment. A limit of 0 reads only
// what the cards tell.
type gitData struct {
	snap     spacegit.RepoSnapshot
	edited   map[string]time.Time
	timeline spacegit.Timeline
	pending  *gitPending
	log      []spacegit.Activity
	author   string
	whole    bool
	err      error
}

func readGit(root string, limit int) gitData {
	var d gitData
	d.snap, d.err = spacegit.Status(root)
	if pm := d.snap.PendingMerge; pm != nil && pm.Undone {
		pm.Conflicts, pm.Resolved = nil, nil // the files are not what they were about any more
	}
	if d.err != nil || !d.snap.IsRepo || limit == 0 {
		return d
	}
	d.edited = map[string]time.Time{}
	for _, ch := range d.snap.Changes {
		if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(ch.Path))); err == nil {
			d.edited[ch.Path] = info.ModTime()
		}
	}
	// What was written last is what the user is at.
	slices.SortStableFunc(d.snap.Changes, func(a, b spacegit.FileChange) int { return d.edited[b.Path].Compare(d.edited[a.Path]) })
	if pm := d.snap.PendingMerge; pm != nil {
		d.pending = &gitPending{PendingMerge: pm, Since: spacegit.MergeSince(root)}
		d.pending.Count, _ = spacegit.CommitsAfter(root, pm.LocalHash, pm.RemoteHash)
		if pm.Merged {
			d.pending.Count-- // the merge itself
		}
		d.pending.Files = len(d.snap.Changes)
		for _, cf := range pm.Conflicts {
			if !slices.ContainsFunc(d.snap.Changes, func(ch spacegit.FileChange) bool { return ch.Path == cf.Path }) {
				d.pending.Files++
			}
		}
		d.pending.Places, d.pending.Gone = countPlaces(pm.Conflicts), map[string]bool{}
		for _, cf := range pm.Conflicts {
			if full, err := vault.Resolve(root, cf.Path); err == nil {
				_, err = os.Lstat(full)
				d.pending.Gone[cf.Path] = fsutil.IsMissingFile(full, err)
			}
		}
	}
	d.author, _ = spacegit.Author(root)
	d.log = spacegit.ReadActivity(root)
	d.timeline, d.err = spacegit.BuildTimeline(root, limit)
	d.whole = true
	return d
}

// ensure makes what the panel keeps while the app runs.
func (p *gitPanelState) ensure() {
	if p.commits == nil {
		p.commits, p.events = newGitList(false), newGitList(true)
		p.limit = gitPage
	}
	if p.sides == nil {
		p.sides = map[string]gitSide{}
	}
	if p.drafts == nil {
		p.drafts, p.checked = map[string]gitDraft{}, map[string]time.Time{}
		p.cache = map[string]gitCached{}
		p.running, p.missed, p.awayPins = map[string]int{}, map[string][]string{}, map[string]string{}
		p.away = map[string]gitAway{}
	}
}

// gitShow has the panel tell what d holds, the rows moving as cue says.
func (a *App) gitShow(d gitData, cue gitCue) {
	a.gitShowRows(d, cue)
	a.gitShowCards(d)
}

// gitShowCards has the cards tell what d holds. Where it could not be read
// whole, what was read before is better.
func (a *App) gitShowCards(d gitData) {
	p := &a.gitPanel
	p.loadErr = ""
	if d.err != nil {
		p.loadErr = gitWhy(d.err)
		var switched *spacegit.MergeBranchError
		if errors.As(d.err, &switched) {
			p.pending = nil // stale controls would act on the wrong branch
		} else if !d.whole && (p.snap.IsRepo || !d.snap.IsRepo) && !errors.Is(d.err, spacegit.ErrFilters) {
			a.modelChanged()
			return
		}
	}
	p.snap, p.edited = d.snap, d.edited
	if n := a.mergeNote; n != nil && n.source == mergeGit && p.snap.PendingMerge == nil {
		a.mergeNote = nil // the next pull has nothing to do with it
	}
	if p.snap.PendingMerge == nil && p.failed != nil && p.failed.kind == gitCommitting {
		p.failed = nil // another program has ended the merge
	}
	p.changeAt = make(map[string]int, len(p.snap.Changes))
	for i, ch := range p.snap.Changes {
		p.changeAt[ch.Path] = i
	}
	if n := len(p.snap.Changes); n <= gitFewFiles {
		p.allFiles = false
	}
	a.modelChanged()
	a.refreshMerges()
	a.refreshReviews(false)
}

func (a *App) gitShowRows(d gitData, cue gitCue) {
	p := &a.gitPanel
	if !d.whole || d.err != nil {
		return
	}
	was := p.pending
	p.timeline, p.branch, p.origin, p.log, p.author, p.pending = d.timeline, d.snap.Branch, d.snap.RemoteName, d.log, d.author, d.pending
	p.brought = nil
	if p.pending != nil {
		p.brought = map[string]int{}
		pm := d.snap.PendingMerge
		for i, n := range p.timeline.Nodes {
			// A commit that merges both sides was made here.
			if n.Incoming && !(pm != nil && pm.Merged && n.Hash == pm.RemoteHash) {
				for _, ch := range n.Files {
					p.brought[ch.Path] = i
				}
			}
		}
	}
	if was != nil && p.pending != nil && was.RemoteHash == p.pending.RemoteHash && was.LocalHash == p.pending.LocalHash {
		p.pending.Since = was.Since
	}
	a.gitRows(cue)
}

// gitRows brings the rows of both timelines up to date with the state.
func (a *App) gitRows(cue gitCue) {
	p := &a.gitPanel
	p.ensure()
	hidden := gitCue{quiet: true}
	if p.activity {
		p.commits.update(p.fx, a.gitCommitRows(), hidden)
		p.events.update(p.fx, a.gitEventRows(), cue)
	} else {
		p.commits.update(p.fx, a.gitCommitRows(), cue)
		p.events.update(p.fx, a.gitEventRows(), hidden)
	}
	a.modelChanged()
}

// gitLoading reports whether the current repository exists on disk and is
// still being read for the first time without cached data or an error yet.
func (a *App) gitLoading() bool {
	p := &a.gitPanel
	return p.reading != 0 && !p.snap.IsRepo && p.loadErr == ""
}

func gitSamePending(a, b *spacegit.PendingMerge) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.LocalHash == b.LocalHash && a.RemoteHash == b.RemoteHash && len(a.Conflicts) == len(b.Conflicts)
}

func gitSameHead(a, b spacegit.RepoSnapshot) bool {
	return a.HasHead == b.HasHead && a.HeadHash == b.HeadHash && a.Branch == b.Branch &&
		a.Detached == b.Detached && a.RemoteName == b.RemoteName && gitSamePending(a.PendingMerge, b.PendingMerge)
}

func (a *App) gitSaveCache(root string) {
	p := &a.gitPanel
	if root == "" {
		return
	}
	if !p.snap.IsRepo || p.loadErr != "" {
		delete(p.cache, root)
		return
	}
	if p.cached {
		return
	}
	if p.cache == nil {
		p.cache = map[string]gitCached{}
	}
	entry := gitCached{
		snap:   p.snap,
		edited: p.edited,
		limit:  max(gitPage, p.limit),
	}
	if p.commits != nil && p.commits.filled {
		entry.timeline = p.timeline
		entry.branch = p.branch
		entry.origin = p.origin
		entry.author = p.author
		entry.pending = p.pending
		entry.log = p.log
		entry.whole = true
	} else if prev, ok := p.cache[root]; ok && prev.whole && gitSameHead(prev.snap, p.snap) {
		entry.timeline = prev.timeline
		entry.branch = prev.branch
		entry.origin = prev.origin
		entry.author = prev.author
		entry.pending = prev.pending
		entry.log = prev.log
		entry.limit = prev.limit
		entry.whole = true
	}
	p.cache[root] = entry
}

func (a *App) gitCacheData(root string, d gitData, limit int) {
	p := &a.gitPanel
	if root == "" {
		return
	}
	if d.err != nil || !d.snap.IsRepo {
		delete(p.cache, root)
		return
	}
	if p.cache == nil {
		p.cache = map[string]gitCached{}
	}
	entry := gitCached{
		snap:   d.snap,
		edited: d.edited,
		limit:  max(gitPage, limit),
	}
	if d.whole {
		entry.timeline = d.timeline
		entry.branch = d.snap.Branch
		entry.origin = d.snap.RemoteName
		entry.author = d.author
		entry.pending = d.pending
		entry.log = d.log
		entry.whole = true
	}
	p.cache[root] = entry
}

func (a *App) gitRestoreCache(c gitCached) {
	p := &a.gitPanel
	p.snap, p.edited = c.snap, c.edited
	p.changeAt = make(map[string]int, len(p.snap.Changes))
	for i, ch := range p.snap.Changes {
		p.changeAt[ch.Path] = i
	}
	if c.limit > gitPage {
		p.limit = c.limit
	}
	p.cached = true
	if !p.open || !c.whole {
		return
	}
	p.timeline, p.branch, p.origin, p.log, p.author, p.pending = c.timeline, c.branch, c.origin, c.log, c.author, c.pending
	p.brought = nil
	if p.pending != nil {
		p.brought = map[string]int{}
		for i, n := range p.timeline.Nodes {
			if n.Incoming {
				for _, ch := range n.Files {
					p.brought[ch.Path] = i
				}
			}
		}
	}
	p.commits.update(nil, a.gitCommitRows(), gitCue{quiet: true})
	p.events.update(nil, a.gitEventRows(), gitCue{quiet: true})
}

func (a *App) gitClearShown() {
	p := &a.gitPanel
	p.cached = false
	p.snap, p.edited, p.changeAt, p.loadErr = spacegit.RepoSnapshot{}, nil, nil, ""
	p.timeline, p.branch, p.origin, p.author, p.pending, p.brought, p.log = spacegit.Timeline{}, "", "", "", nil, nil, nil
	p.commits, p.events = newGitList(false), newGitList(true)
	p.sides, p.expanded, p.allFiles, p.allMerged = map[string]gitSide{}, "", false, false
	p.branchOpen, p.branchName, p.question = false, "", nil
}

// leaveGitRoot forgets the repository that the panel has shown. A push or a pull
// goes on, and shows again when the user comes back.
func (a *App) leaveGitRoot(next string) {
	p := &a.gitPanel
	p.ensure()
	prevRoot := p.repoRoot
	switch {
	case p.cancelOp == nil:
	case prevRoot != next:
		p.away[prevRoot] = gitAway{p.busy, p.op, p.cancelOp}
	default:
		p.cancelOp()
	}
	if p.stopCheck != nil {
		p.stopCheck()
	}
	if prevRoot != "" {
		p.drafts[prevRoot] = gitDraft{p.commitMsg, p.commitBody, p.noteOpen}
	}
	if prevRoot != "" && prevRoot != next {
		a.gitSaveCache(prevRoot)
	} else if prevRoot == next && next != "" {
		delete(p.cache, next)
	}
	var leaving []func()
	if prevRoot != next {
		a.closeGitToast() // its button is about what was left
		leaving = p.leaving
	}
	p.leaving = nil
	draft := p.drafts[next]
	p.repoRoot = next
	p.commitMsg, p.commitBody, p.noteOpen = draft.msg, draft.body, draft.note
	a.gitClearShown()
	p.limit = gitPage
	p.busy, p.op, p.failed, p.cancelOp, p.canceled, p.stopCheck = gitIdle, nil, nil, nil, false, nil
	if p.left = p.running[next] > 0; p.left {
		p.busy = gitWorking
		if w, ok := p.away[next]; ok {
			p.busy, p.op, p.cancelOp = w.busy, w.op, w.cancel
		}
	}
	delete(p.away, next)
	p.opID++
	p.reading, p.again, p.whole = 0, false, false
	p.stale, p.look, p.after = time.Time{}, p.open, nil
	if prevRoot != next && next != "" {
		if c, ok := p.cache[next]; ok {
			if !spacegit.IsRepo(next) {
				delete(p.cache, next)
			} else if !p.open || c.whole {
				a.gitRestoreCache(c)
			}
		}
	}
	for _, fn := range leaving {
		fn()
	}
	a.modelChanged()
}

// syncGitSpace has the panel show the repository of the current space. The
// toolbar tells about it even while the panel is closed.
func (a *App) syncGitSpace() {
	clear(a.gitPanel.folders)
	root := a.gitRoot()
	if a.gitPanel.repoRoot != root || a.gitPanel.commits == nil {
		a.leaveGitRoot(root)
	}
	a.refreshGitState(a.gitPanel.open)
}

func (a *App) gitPanelConflictCount() int {
	if pm := a.gitPanel.snap.PendingMerge; pm != nil {
		return len(pm.Conflicts)
	}
	return 0
}

func (a *App) toggleGitPanel() {
	if a.gitRoot() == "" && a.state.ActiveSpace() == nil {
		return
	}
	a.toggleRightbarTab("git")
}

func (a *App) openGitPanel() {
	if a.gitRoot() == "" && a.state.ActiveSpace() == nil {
		return
	}
	a.leaveToSidePanel()
	if a.cloud.open {
		a.closeCloudPanel()
	}
	p := &a.gitPanel
	p.ensure()
	if !p.open {
		p.sides, p.limit, p.expanded, p.allFiles, p.allMerged = map[string]gitSide{}, gitPage, "", false, false
		p.commits.placed, p.events.placed = false, false
	}
	p.open, p.look = true, true
	a.makeRoomBeside()
	a.refreshGitPanel()
	a.modelChanged()
}

// showGitPanel opens version control where it does not show.
func (a *App) showGitPanel() {
	if a.sideShows() != sideGit {
		a.openGitPanel()
	}
}

func (a *App) closeGitPanel() {
	p := &a.gitPanel
	p.open, p.branchOpen, p.question, p.after = false, false, nil, nil
	a.modelChanged()
}

// gitCommand opens the panel and runs do once it knows the repository.
func (a *App) gitCommand(do func()) {
	p := &a.gitPanel
	if a.focus || a.library.open {
		a.openGitPanel()
	}
	if p.open && p.commits != nil && p.commits.filled && !p.cached {
		do()
		return
	}
	p.after = do
	a.openGitPanel()
	// Right after another space came, its repository is still being read.
	if p.after != nil && (p.commits.filled && !p.cached || !p.snap.IsRepo && p.reading == 0) {
		p.after = nil
		do()
	}
}

// gitWriteMessage opens the panel with the caret in the message of the next
// commit.
func (a *App) gitWriteMessage() {
	a.gitCommand(func() {
		focus := func() {
			if a.gitPanel.message.Valid() {
				a.gitPanel.message.Focus(ui.FocusOptions{PreventScroll: true})
			}
		}
		if a.mainCtx == nil {
			focus()
			return
		}
		// The command bar gives the focus back first, and a panel that
		// opens has no message yet.
		a.mainCtx.After(200*time.Millisecond, focus)
	})
}

// onGitSpaceChanged is told that files of a space changed.
func (a *App) onGitSpaceChanged(spaceID string) {
	p := &a.gitPanel
	if p.refreshQueued || a.gitRoot() == "" {
		return
	}
	if spaceID != "" && !a.gitManagedSpace(a.state.Get(spaceID)) {
		return
	}
	run := func() {
		p.refreshQueued = false
		a.refreshGitState(p.open)
	}
	if a.mainCtx == nil {
		run()
		return
	}
	p.refreshQueued = true
	a.mainCtx.After(180*time.Millisecond, run)
}

func (a *App) refreshGitPanel() { a.refreshGitState(true) }

// refreshGitState reads the repository again. During an operation it waits:
// the operation reads what it leaves.
func (a *App) refreshGitState(whole bool) {
	p := &a.gitPanel
	p.ensure()
	root := a.gitRoot()
	if p.repoRoot != root {
		a.leaveGitRoot(root)
	}
	if root == "" || !spacegit.IsRepo(root) {
		delete(p.cache, root)
		if p.snap.IsRepo {
			a.leaveGitRoot(root)
		}
		p.loadErr, p.planned = "", a.gitPlannedRemote(root)
		a.modelChanged()
		return
	}
	if p.busy != gitIdle && p.busy != gitReading && !p.left {
		p.stale = time.Now()
		return
	}
	if p.reading != 0 {
		// Files may change faster than a large repository can be read.
		p.again, p.whole = true, p.whole || whole
		return
	}
	limit := 0
	if whole {
		limit = p.limit
	}
	p.reads++
	n := p.reads
	p.reading = n
	if a.gitLoading() {
		a.modelChanged()
	}
	gitDo(a, func() gitData { return readGit(root, limit) }, func(d gitData) {
		if p.reading != n {
			return // an operation changed the repository since
		}
		p.reading = 0
		if p.again {
			whole := p.whole
			p.again, p.whole = false, false
			defer a.refreshGitState(whole)
		}
		switch {
		case d.err != nil:
			delete(p.cache, root)
			if p.cached {
				a.gitClearShown()
			}
		case !d.snap.IsRepo:
			delete(p.cache, root)
			a.gitClearShown()
			p.after = nil
			p.planned = a.gitPlannedRemote(root)
			a.modelChanged()
			return
		default:
			if d.whole || !p.commits.filled {
				p.cached = false
			}
			a.applyGitSpacesManifest(root)
		}
		if d.whole && !p.commits.filled {
			a.side.layout.ease(sideTimeline, 170*time.Millisecond)
		}
		a.gitShow(d, gitCue{})
		if d.err != nil {
			p.after = nil // it would come as a surprise later
		}
		if !d.whole {
			return
		}
		if do := p.after; do != nil {
			p.after = nil
			do()
		}
		if p.look {
			p.look = false
			a.gitCheckRemote()
		}
	})
}

// gitReload reads the repository again because the user asked for it, and
// says so.
func (a *App) gitReload() {
	p := &a.gitPanel
	if p.busy != gitIdle {
		return
	}
	p.busy, p.failed = gitReading, nil
	p.look = true
	delete(p.checked, p.repoRoot)
	a.refreshGitPanel()
	a.gitLater(650, func() {
		if p.busy == gitReading {
			a.gitFree()
		}
	})
}

// gitCheckRemote asks the remote for news in the background. It says nothing
// when that fails: pushing and pulling do.
func (a *App) gitCheckRemote() {
	p := &a.gitPanel
	root := a.gitRoot()
	if root == "" || p.snap.RemoteURL == "" || p.busy != gitIdle && p.busy != gitReading ||
		a.win == nil && p.background == nil {
		return
	}
	now := a.gitNow()
	if now.Sub(p.checked[root]) < gitCheckGap {
		return
	}
	p.checked[root] = now
	cfg := a.loadGitRemoteConfig()
	ctx, cancel := context.WithCancel(context.Background())
	p.stopCheck = cancel
	gitDo(a, func() bool {
		defer cancel()
		soon, late := context.WithTimeout(ctx, gitNetworkTimeout)
		defer late()
		moved, err := spacegit.RemoteMoved(soon, root, cfg)
		return err == nil && moved && spacegit.Fetch(ctx, root, cfg) == nil
	}, func(moved bool) {
		if moved {
			a.refreshGitPanel()
		}
	})
}

// gitReady reports whether an operation can begin.
func (a *App) gitReady() bool {
	p := &a.gitPanel
	root := a.gitRoot()
	return root != "" && root == p.repoRoot && p.snap.IsRepo && !p.cached && (p.busy == gitIdle || p.busy == gitReading) && p.rested == nil
}

// gitRun changes the repository in the background. The panel is busy with
// kind until finish has called gitFree; finish takes what work returned and
// what the repository holds then, so that the panel changes once. When another
// one shows by then only the documents follow, and away, if there is one, takes
// what work returned.
func gitRun[T any](a *App, kind gitBusy, work func(ctx context.Context, root string) T, finish func(res T, d gitData), away ...func(res T)) {
	p := &a.gitPanel
	root := a.gitRoot()
	keys := a.sideHasFocus() || p.question != nil
	if p.stopCheck != nil {
		p.stopCheck()
		p.stopCheck = nil
	}
	a.closeGitToast() // its button is about what was there before
	p.busy, p.begun, p.canceled, p.failed, p.question, p.leaving = kind, a.gitClockNow(), false, nil, nil, nil
	p.opID++
	p.reading, p.again, p.whole = 0, false, false
	id, limit := p.opID, max(p.limit, gitPage)
	ctx, cancel := context.WithCancel(context.Background())
	if kind == gitPushing || kind == gitPulling {
		p.cancelOp = cancel
	}
	p.running[root]++
	if a.mainCtx != nil {
		a.mainCtx.After(gitSoon, a.modelChanged)
	}
	a.modelChanged()
	a.inBackground(func() func() {
		defer cancel()
		res := work(ctx, root)
		read := time.Now()
		data := readGit(root, limit)
		return func() {
			a.gitEnded(root)
			a.applyGitSpacesManifest(root)
			a.reloadOpenDocsForGitSpaces(root)
			if p.opID == id {
				if p.cancelOp, p.canceled = nil, false; p.stale.Before(read) {
					p.stale = time.Time{}
				}
				finish(res, data)
				if keys {
					a.sideRefocus(kind)
				}
			} else {
				a.gitCacheData(root, data, limit)
				a.gitBack(root)
				for _, tell := range away {
					tell(res)
				}
			}
			a.gitRest()
		}
	})
}

// gitBack has the panel show the repository at root again after an operation that
// began before it was left, in case the user is back.
func (a *App) gitBack(root string) {
	p := &a.gitPanel
	if p.repoRoot == root {
		a.refreshTree()
		p.busy, p.op, p.cancelOp, p.canceled, p.left = gitIdle, nil, nil, false, false
		a.refreshGitState(p.open)
	}
}

// gitRest runs what waits for the end of all operations when none is left.
func (a *App) gitRest() {
	a.modelChanged()
	p := &a.gitPanel
	if then := p.rested; then != nil && len(p.running) == 0 {
		p.rested = nil
		then()
	}
}

// sideHasFocus reports whether something in the side panel takes the keys.
func (a *App) sideHasFocus() bool {
	l := a.side.layout
	return l != nil && l.layer.Valid() && ui.Untrack(l.layer.FocusWithin)
}

// sideRefocus gives the keyboard back to the panel when an operation took the
// button away that had it. A push and a pull keep theirs.
func (a *App) sideRefocus(kind gitBusy) {
	if a.mainCtx == nil || kind == gitPushing || kind == gitPulling {
		return
	}
	p := &a.gitPanel
	a.mainCtx.After(gitFrame, func() {
		l := a.side.layout
		if l == nil || a.sideShows() != sideGit || a.sideHasFocus() || a.mainCtx.FocusTakesText() || a.mainCtx.FocusInOverlay() {
			return
		}
		current := ui.Element{}
		for k, r := range p.commits.rows {
			if el, ok := p.commits.at[k]; ok && r.dot == gitDotCurrent && !p.activity {
				current = el
			}
		}
		next := []ui.Element{p.message, l.footBtn, current}
		if kind == gitWorking {
			next = []ui.Element{current, p.message, l.footBtn}
		}
		for _, el := range next {
			if el.Valid() && el.Bounds().W > 0 {
				el.Focus(ui.FocusOptions{PreventScroll: true})
				return
			}
		}
	})
}

// gitSoonAfter reports whether an operation or a question began a moment ago:
// a click then may be the second half of a double click on what began it.
func (a *App) gitSoonAfter() bool {
	return a.gitClockNow().Sub(a.gitPanel.begun) < gitTwice
}

// gitEnded counts an operation on the repository at root as over.
func (a *App) gitEnded(root string) {
	p := &a.gitPanel
	if p.running[root]--; p.running[root] > 0 {
		return
	}
	delete(p.running, root)
	delete(p.away, root)
	clear(p.awayPins)
	missed := maps.Clone(p.missed)
	clear(p.missed)
	for spID, rels := range missed {
		if sp := a.state.Get(spID); sp != nil {
			a.forgetMissing(sp, rels)
		}
	}
}

// waitForGit has then wait for the operations that run, and reports whether
// any does. The app must not end while one writes files: they would be partly
// of one version and partly of another. A push or a pull stops where it can,
// and is left alone when the network keeps it.
func (a *App) waitForGit(then func()) bool {
	p := &a.gitPanel
	if len(p.running) == 0 {
		return false
	}
	a.cancelGitOp()
	for _, w := range p.away {
		w.cancel()
	}
	p.rested = then
	if a.mainCtx != nil {
		var leave func()
		leave = func() {
			switch then := p.rested; {
			case then == nil:
			case a.gitWritesFiles():
				a.mainCtx.After(time.Second, leave)
			default:
				p.rested, p.running = nil, map[string]int{}
				then()
			}
		}
		a.mainCtx.After(gitPatience, leave)
	}
	return true
}

// gitWritesFiles reports whether an operation that runs may be at files, in
// contrast to one that waits for the network.
func (a *App) gitWritesFiles() bool {
	p := &a.gitPanel
	for root := range p.running {
		busy := p.busy
		if p.repoRoot != root {
			busy = p.away[root].busy
		}
		if busy != gitPushing && busy != gitPulling || root != "" && spacegit.Working(root) {
			return true
		}
	}
	return false
}

// gitFree ends an operation, and reads what changed during it.
func (a *App) gitFree() {
	p := &a.gitPanel
	p.busy, p.op, p.cancelOp = gitIdle, nil, nil
	if !p.stale.IsZero() {
		p.stale = time.Time{}
		a.refreshGitPanel()
	}
	a.modelChanged()
}

// gitEnd ends an operation and has the panel show d, what it left.
func (a *App) gitEnd(d gitData, cue gitCue) {
	a.gitPanel.busy, a.gitPanel.op = gitIdle, nil
	a.gitShow(d, cue)
	a.gitFree()
}

// gitLater runs fn after a part of a motion took ms, or at once when nothing
// moves. Another operation or another space drops it. A step that must not be
// lost has left, which runs when the space is left first.
func (a *App) gitLater(ms float32, fn func(), left ...func()) {
	p := &a.gitPanel
	if ms <= 0 || p.fx.still() || a.mainCtx == nil {
		fn()
		return
	}
	id := p.opID
	if left != nil {
		p.leaving = left
	}
	a.mainCtx.After(millis(ms), func() {
		if p.opID == id {
			if left != nil {
				p.leaving = nil
			}
			fn()
			a.modelChanged()
		}
	})
}

// gitShownFor is how long what the panel does still has to show for.
func (a *App) gitShownFor(start time.Time) float32 {
	if a.mainCtx == nil {
		return 0
	}
	return gitWorkShown - float32(a.mainCtx.Now().Sub(start).Milliseconds())
}

// gitStop is the button that stops a push or a pull. It takes the place of the
// one that began it, where a double click would press it too.
func (a *App) gitStop() {
	if !a.gitSoonAfter() {
		a.cancelGitOp()
	}
}

// cancelGitOp has a push or a pull stop, unless all that is left of it is on
// this machine. How it ended tells which.
func (a *App) cancelGitOp() {
	p := &a.gitPanel
	if p.cancelOp == nil {
		return
	}
	p.cancelOp()
	p.cancelOp, p.canceled = nil, true
	a.modelChanged()
}

// gitToast says what was done. A new one takes the place of the last.
func (a *App) gitToast(title, sub, action string, run func()) {
	a.undos = append(a.undos, ui.Toast{
		ID: gitToastID, Title: title, Description: sub, Timeout: gitToastTime, Action: action, OnAction: run,
	})
	a.modelChanged()
}

func (a *App) closeGitToast() { a.closeToast(gitToastID) }

func (a *App) closeToast(id string) {
	a.undos = slices.DeleteFunc(a.undos, func(t ui.Toast) bool { return t.ID == id })
	if a.mainCtx != nil {
		a.mainCtx.CloseToast(id)
	}
}

// gitAsk asks q at from, or at the last line of the panel.
func (a *App) gitAsk(q gitQuestion, from ui.Element) {
	a.showGitPanel()
	p := &a.gitPanel
	p.question, p.from, p.asker, p.begun = &q, from, "", a.gitClockNow()
	a.modelChanged()
}

// gitAskCommit offers to commit n changes before what would overwrite them. An
// open merge comes first, and the foot of the panel tells how it goes on.
func (a *App) gitAskCommit(n int, text, action string, from ui.Element, then func()) {
	if a.gitPanel.snap.PendingMerge != nil {
		return
	}
	a.gitAsk(gitQuestion{
		title: gitPlural("先提交现在的 %d 个改动？", n), text: text, action: action,
		run: func() { a.gitCommitFirst(then) },
	}, from)
}

// gitCommitFirst commits everything and then goes on.
func (a *App) gitCommitFirst(then func()) {
	if a.flushGitSpaces() {
		a.gitCommitDraft(func() { a.gitLater(320, then) })
	}
}

// gitCommitDraft commits with the message in the panel. One that is written
// while the commit is made stays for the next.
func (a *App) gitCommitDraft(done func(), left ...func(node spacegit.CommitNode)) {
	p := &a.gitPanel
	root, title, body := p.repoRoot, p.commitMsg, p.commitBody
	used := func() {
		if d := p.drafts[root]; d.msg == title && d.body == body {
			delete(p.drafts, root)
		}
		if p.repoRoot == root && p.commitMsg == title && p.commitBody == body {
			p.commitMsg, p.commitBody, p.noteOpen = "", "", false
		}
	}
	a.gitCommit(strings.TrimSpace(title), strings.TrimSpace(body), func(node spacegit.CommitNode) {
		used()
		if n := len(node.Renumbered); n > 0 {
			a.notify("%s", renumberedNotice(n))
		}
		done()
	}, func(node spacegit.CommitNode) {
		used()
		for _, fn := range left {
			fn(node)
		}
	})
}

// gitWhy says why Git did not do something here, in plain words when it knows
// some.
func gitWhy(err error) string {
	if why := gitKnown(err); why != "" {
		return why
	}
	return err.Error()
}

func gitKnown(err error) string {
	way, name := new(spacegit.InTheWayError), new(spacegit.NameError)
	taken, open := new(spacegit.BranchTakenError), new(spacegit.BranchOpenError)
	branch, staged := new(spacegit.MergeBranchError), new(spacegit.StagedFileError)
	keep := new(gitKeepError)
	switch {
	case errors.As(err, &keep) && trashbin.TooLarge(err):
		return fmt.Sprintf(i18n.T("「%s」超过 200 MB，「最近删除」不保留这么大的副本。"), gitFileName(keep.rel))
	case errors.As(err, &way):
		text := i18n.T("文件夹里已经有「%s」，而且它不在任何提交里。请先给它改名或移走，免得被覆盖。")
		switch way.Is {
		case spacegit.IsFolder:
			text = i18n.T("「%s」在这里是文件夹，在那个版本里是文件。请先给它改名或移走，再试一次。")
		case spacegit.IsNoFolder:
			text = i18n.T("「%s」在那个版本里是文件夹，在这里不是。请先给它改名或移走，再试一次。")
		}
		return fmt.Sprintf(text, way.Path)
	case errors.As(err, &open):
		return fmt.Sprintf(i18n.T("分支「%s」正在另一个文件夹里使用：%s。请先在那边切换到别的分支。"), open.Name, open.Folder)
	case errors.As(err, &name):
		return fmt.Sprintf(i18n.T("那个版本里有一个文件叫「%s」，这台电脑不能用这样的名字。请先在别的电脑上给它改名。"), name.Path)
	case errors.As(err, &taken):
		return fmt.Sprintf(i18n.T("已经有分支「%s」，不能再用这个名字。"), taken.Name)
	case errors.As(err, &branch):
		return fmt.Sprintf(i18n.T("拉取开始后切换了分支。请用原来的 Git 程序切回「%s」，再继续。"), branch.Name)
	case errors.As(err, &staged):
		return fmt.Sprintf(i18n.T("「%s」的暂存版本与文件内容不同。请先用其他 Git 程序处理暂存的改动，再拉取。"), staged.Path)
	case errors.Is(err, spacegit.ErrUnfinished):
		return i18n.T("另一个 Git 程序在这个文件夹里还有没做完的操作，例如合并。请先在那个程序里完成或取消。")
	case errors.Is(err, spacegit.ErrBranchMoved):
		return i18n.T("另一个 Git 程序刚刚在这个分支上提交过。请再试一次。")
	case errors.Is(err, spacegit.ErrDirtyWorktree):
		return i18n.T("文件夹里的内容刚刚又变了，还没有提交。请再试一次。")
	case errors.Is(err, spacegit.ErrMergeHeadMoved):
		return i18n.T("合并开始以后，另一个 Git 程序换了版本，这次合并接不上了。请放弃合并，再拉取一次。")
	case errors.Is(err, spacegit.ErrShallow):
		return i18n.T("这个文件夹里只有最近的提交，找不到两边共同的版本，所以不能合并。请先用别的 Git 程序取回全部提交。")
	case errors.Is(err, spacegit.ErrDetached):
		return i18n.T("现在不在任何分支上。请先新建一个分支，再推送或拉取。")
	case errors.Is(err, spacegit.ErrFilters):
		return i18n.T("这个仓库的文件要经过 Git LFS 这样的附加程序，ArcMD 还不支持。请改用别的 Git 程序。")
	case errors.Is(err, spacegit.ErrNotSupported):
		return i18n.T("这个仓库用了 ArcMD 还不支持的 Git 功能，例如只取回一部分文件。请改用别的 Git 程序。")
	case errors.Is(err, spacegit.ErrSparse):
		return i18n.T("这个文件夹里只取出了一部分文件，ArcMD 还不能在这里换版本或拉取。请改用别的 Git 程序。")
	case errors.Is(err, spacegit.ErrBrokenBranch):
		return i18n.T("有一个分支的记录损坏了，读不出它停在哪个提交，可能是断电造成的。请先用别的 Git 程序修复。")
	}
	if at := gitHeldFile(err); at != "" {
		return fmt.Sprintf(i18n.T("不能改写「%s」，它可能正被别的程序使用。请关掉那个程序，再试一次。"), at)
	}
	return ""
}

// gitHeldFile returns the file that could not be written or removed because of
// another program, or because of what it allows, if that is what err tells.
func gitHeldFile(err error) string {
	file, move := new(fs.PathError), new(os.LinkError)
	at, why := "", error(nil)
	switch {
	case errors.As(err, &file):
		at, why = file.Path, file.Err
	case errors.As(err, &move):
		at, why = move.New, move.Err
	}
	const sharing, locked = syscall.Errno(32), syscall.Errno(33) // on Windows
	if errors.Is(why, fs.ErrPermission) || runtime.GOOS == "windows" && (why == sharing || why == locked) {
		return filepath.Base(at)
	}
	return ""
}

// gitReason says in plain words why a push or a pull did not work, and whether
// the settings of the remote may help.
func gitReason(err error, cfg spacegit.RemoteConfig) (why string, remote bool) {
	switch {
	case errors.Is(err, spacegit.ErrRemoteOfSpaces):
		return i18n.T("这个远端里是所有空间的共用仓库，不能连到单个空间。"), true
	case errors.Is(err, spacegit.ErrRemoteOfSpace):
		return i18n.T("这个远端里只有一个空间，共用仓库要用另一个空的远端。"), true
	}
	if why := gitKnown(err); why != "" {
		return why, false
	}
	switch spacegit.ProblemOf(err) {
	case spacegit.ProblemLogin:
		switch cfg.AuthType {
		case spacegit.AuthHTTPSToken:
			return i18n.T("登录没有通过。访问令牌可能已经过期，换一个新的令牌再试一次。"), true
		case spacegit.AuthSSHKey:
			return i18n.T("登录没有通过。请检查这把密钥的公钥有没有加到远端的账号里。"), true
		}
		return i18n.T("这个仓库需要登录。请在远端设置里填写访问令牌或 SSH 密钥。"), true
	case spacegit.ProblemSSHKey:
		return i18n.T("私钥用不了。请检查私钥文件的位置和私钥密码。"), true
	case spacegit.ProblemHostKey:
		return i18n.T("这台电脑还不认识这个服务器。请先在终端里用 ssh 连接一次，再回来重试。"), false
	case spacegit.ProblemNotFound:
		return i18n.T("没有找到这个仓库，请检查地址有没有写错。"), true
	case spacegit.ProblemTimeout:
		return i18n.T("远端没有回应，请检查网络，稍后再试一次。"), false
	case spacegit.ProblemUnreachable:
		return i18n.T("连接不上远端，请检查网络和仓库地址。"), true
	case spacegit.ProblemBehind:
		return i18n.T("远端有这台电脑还没有的提交，先拉取，再推送。"), false
	}
	file := new(fs.PathError)
	return err.Error(), !errors.As(err, &file)
}

func gitMisfit(err error) bool {
	return errors.Is(err, spacegit.ErrRemoteOfSpaces) || errors.Is(err, spacegit.ErrRemoteOfSpace)
}

// gitFailureOf tells why a push or a pull failed.
func gitFailureOf(kind gitBusy, err error, cfg spacegit.RemoteConfig) *gitFailure {
	why, remote := gitReason(err, cfg)
	return &gitFailure{
		kind: kind, why: why, remote: remote, misfit: gitMisfit(err),
		behind: kind == gitPushing && spacegit.ProblemOf(err) == spacegit.ProblemBehind,
	}
}

// gitFailedAway tells that a push or a pull failed whose repository was left
// before.
func (a *App) gitFailedAway(root string, kind gitBusy, err error, cfg spacegit.RemoteConfig) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	f := gitFailureOf(kind, err, cfg)
	if errors.Is(err, spacegit.ErrDirtyWorktree) {
		f.why = i18n.T("拉取会更新文件夹里的文档，要先把现在的内容提交下来。")
	}
	switch {
	case a.gitPanel.repoRoot == root:
		a.gitPanel.failed = f
	case kind == gitPulling:
		a.notify("「%s」拉取失败。%v", a.gitNameOf(root), f.why)
	default:
		a.notify("「%s」推送失败。%v", a.gitNameOf(root), f.why)
	}
}

func (a *App) gitInitRepo() {
	root, sp := a.gitRoot(), a.state.ActiveSpace()
	a.gitInit(func(back bool) {
		if a.gitRoot() != root {
			return
		}
		title, sub := i18n.T("主目录里的空间都开启了 Git"), ""
		if !a.gitShares(root) {
			title = fmt.Sprintf(i18n.T("「%s」开启了 Git"), sp.Name)
		}
		if back {
			sub = i18n.T("升级前的版本也找回来了")
		}
		a.gitToast(title, sub, "", nil)
	})
}

// gitInit turns Git on, and runs then after that unless it fails. back says that
// the repository from before is there again.
func (a *App) gitInit(then func(back bool)) {
	p := &a.gitPanel
	root := a.gitRoot()
	if root == "" || p.busy != gitIdle || !a.flushGitSpaces() {
		return
	}
	if spacegit.IsRepo(root) { // another program was faster
		a.refreshGitPanel()
		return
	}
	p.chosen = true
	a.storeGitWay()
	cfg, old := a.loadGitRemoteConfig(), ""
	if sp := a.state.ActiveSpace(); !a.gitShares(root) && a.gitFolderOf(sp) != "" {
		old = a.gitPutAway(sp)
	}
	if a.gitShares(root) {
		if _, err := a.writeGitSpacesManifest(); err != nil {
			a.notify("开启 Git 失败。%v", gitWhy(err))
			return
		}
	}
	start, act := a.gitClockNow(), spacegit.Activity{Kind: spacegit.ActivityInit, When: a.gitNow()}
	failed := func(err error) {
		if err != nil {
			a.notify("开启 Git 失败。%v", gitWhy(err))
		}
	}
	gitRun(a, gitStarting, func(_ context.Context, root string) error {
		if old != "" { // its versions are there again
			return gitPutBack(old, root)
		}
		if err := spacegit.Init(root); err != nil {
			return err
		}
		if strings.TrimSpace(cfg.URL) != "" {
			_ = spacegit.SetRemote(root, cfg.Name, cfg.URL)
		}
		if tl, err := spacegit.BuildTimeline(root, 1); err == nil && len(tl.Nodes) > 0 {
			act.Commit = tl.Nodes[0].Hash
		}
		_ = spacegit.LogActivity(root, act)
		return nil
	}, func(err error, d gitData) {
		if failed(err); err != nil {
			a.gitFree()
			return
		}
		a.gitLater(a.gitShownFor(start), func() {
			a.refreshTree()
			a.gitShowCards(d)
			p.commits.filled, p.events.filled = true, true
			a.gitLater(260, func() {
				a.gitEnd(d, gitCue{})
				if then != nil {
					then(old != "")
				}
			})
		})
	}, failed)
}

// gitClockNow is the time motions go by.
func (a *App) gitClockNow() time.Time {
	if a.mainCtx != nil {
		return a.mainCtx.Now()
	}
	return a.now
}

// gitCommit commits everything, a merge whose files are all decided too, and
// runs done when that worked, or left when the repository was left meanwhile. An
// empty title is one that counts the files.
func (a *App) gitCommit(title, body string, done, left func(node spacegit.CommitNode)) {
	p := &a.gitPanel
	if !a.gitReady() {
		return
	}
	root := a.gitRoot()
	if p.pending == nil && a.gitShares(root) {
		if _, err := os.Stat(filepath.Join(root, spacegit.SpacesManifestFile)); err == nil {
			_, _ = a.writeGitSpacesManifest()
		}
	}
	begun, merging, locked := a.gitBegun(), p.pending, slices.Collect(maps.Keys(a.gitLockedRepoPaths()))
	type result struct {
		node spacegit.CommitNode
		err  error
	}
	why := func(err error) string {
		if name := new(spacegit.NameError); errors.As(err, &name) {
			return fmt.Sprintf(i18n.T("Git 不能保存叫「%s」的文件，请先给它改名。"), name.Path)
		}
		return gitWhy(err)
	}
	merged := i18n.T("合并 %s")
	titled := func(func() int) string { return title }
	gitRun(a, gitCommitting, func(_ context.Context, root string) result {
		if title == "" {
			snap, err := spacegit.Status(root)
			switch {
			case err != nil:
				return result{err: err}
			case snap.PendingMerge != nil:
				title = fmt.Sprintf(merged, snap.PendingMerge.RemoteBranch)
			case len(snap.Changes) == 0:
				return result{err: spacegit.ErrNothingToCommit}
			default:
				titled = func(files func() int) string {
					n := files()
					if n == 0 {
						n = len(snap.Changes)
					}
					return gitPlural("更新 %d 个文件", n)
				}
			}
		}
		node, err := spacegit.CommitAllTitled(root, titled, body, "", "", locked...)
		return result{node, err}
	}, func(r result, d gitData) {
		switch key := gitCommitKey(r.node.Hash); {
		case r.err != nil:
		case merging != nil:
			p.commits.alias[key], p.events.alias[key] = gitMergeKey(merging), gitMergeKey(merging)
		case begun != nil:
			p.commits.alias[key] = gitStartKey(begun)
		}
		if r.err == nil {
			p.expanded, p.allFiles = "", false
			if merging != nil {
				a.reloadOpenDocsForGitSpaces(root) // the tables of databases were written anew
			}
		}
		a.gitEnd(d, gitCue{})
		switch {
		case r.err == nil:
			a.telemetryInc(telemetry.FeatGitCommit)
			done(r.node)
		case errors.Is(r.err, spacegit.ErrNothingToCommit):
			a.gitToast(i18n.T("没有要提交的改动"), "", "", nil)
		case merging != nil:
			p.failed = &gitFailure{kind: gitCommitting, why: gitWhy(r.err), final: errors.Is(r.err, spacegit.ErrMergeHeadMoved)}
		default:
			a.notify("提交失败。%v", why(r.err))
		}
	}, func(r result) {
		switch {
		case r.err == nil:
			a.telemetryInc(telemetry.FeatGitCommit)
			left(r.node)
		case !errors.Is(r.err, spacegit.ErrNothingToCommit):
			a.notify("「%s」提交失败。%v", a.gitNameOf(root), why(r.err))
		}
	})
}

// gitSubmitCommit is the button below the message.
func (a *App) gitSubmitCommit() {
	p := &a.gitPanel
	if !a.gitReady() {
		return
	}
	if a.gitPanelConflictCount() > 0 {
		a.settleNext(mergeGit)
		return
	}
	if p.pushAfter && p.snap.RemoteURL == "" {
		a.notify("请先设置远端，再提交并推送。")
		a.openGitRemoteModal()
		return
	}
	if !a.flushGitSpaces() {
		return
	}
	if !p.pushAfter {
		a.gitCommitDraft(func() {})
		return
	}
	root, act := a.gitRoot(), a.gitPushAct()
	a.gitCommitDraft(func() {
		act := a.gitPushAct()
		a.gitLater(160, func() { a.gitStartPush(true) }, func() { a.gitPushLeft(root, act) })
	}, func(node spacegit.CommitNode) {
		act.Count, act.Head = act.Count+1, node.Hash
		a.gitPushLeft(root, act)
	})
}

// gitFinishMerge commits a merge once nothing of it is left to decide.
func (a *App) gitFinishMerge() {
	p := &a.gitPanel
	if !a.gitReady() || a.gitPanelConflictCount() > 0 || p.snap.PendingMerge == nil {
		return
	}
	if a.gitWorkMerge() != nil {
		a.gitFinishPull()
		return
	}
	n, by := 0, ""
	if p.pending != nil {
		n, by = p.pending.Count, p.pending.RemoteAuthor
	}
	a.gitCommit("", "", func(node spacegit.CommitNode) {
		a.gitLater(420, func() { a.gitMergedToast(n, by, len(node.Renumbered)) })
	}, func(spacegit.CommitNode) {})
}

func (a *App) gitMergedToast(n int, by string, renumbered int) {
	sub := ""
	if n > 0 && by != "" {
		sub = gitPlural("来自 %s 的 %d 个提交", by, n)
	}
	if renumbered > 0 {
		sub = renumberedNotice(renumbered)
	}
	a.gitToast(i18n.T("合并完成，已经自动提交"), sub, i18n.T("推送"), a.gitPush)
}

// gitNeedsBranch has the user start a branch when the open version is on none:
// a push or a pull would not know where to.
func (a *App) gitNeedsBranch() bool {
	if !a.gitPanel.snap.Detached {
		return false
	}
	a.showGitPanel()
	a.openBranchCard()
	a.gitToast(i18n.T("现在不在任何分支上"), i18n.T("新建一个分支，就可以推送和拉取了"), "", nil)
	return true
}

func (a *App) gitPush() { a.gitStartPush(false) }

// gitPushAct is what the activity tells of a push that begins now.
func (a *App) gitPushAct() spacegit.Activity {
	p := &a.gitPanel
	return spacegit.Activity{
		Kind: spacegit.ActivityPush, When: a.gitNow(), Branch: p.snap.Branch, Remote: p.snap.RemoteName,
		Count: p.timeline.Ahead, Head: p.snap.HeadHash, Author: p.author,
	}
}

func gitPushNow(ctx context.Context, root string, cfg spacegit.RemoteConfig, act spacegit.Activity) (spacegit.PushResult, error) {
	res, err := spacegit.Push(ctx, root, cfg)
	switch {
	case err == nil:
	case errors.Is(err, context.Canceled):
		act.Result = spacegit.ActivityCanceled
	default:
		act.Result = spacegit.ActivityFailed
	}
	_ = spacegit.LogActivity(root, act)
	return res, err
}

// gitPushLeft pushes what was committed for that in a repository that was left
// before the push began.
func (a *App) gitPushLeft(root string, act spacegit.Activity) {
	p := &a.gitPanel
	if p.rested != nil {
		return // the app is closing
	}
	cfg := a.loadGitRemoteConfigForRoot(root)
	ctx, cancel := context.WithCancel(context.Background())
	p.running[root]++
	if p.repoRoot == root {
		p.busy, p.op, p.cancelOp, p.left = gitPushing, &gitOp{act}, cancel, true
	} else {
		p.away[root] = gitAway{gitPushing, &gitOp{act}, cancel}
	}
	a.inBackground(func() func() {
		defer cancel()
		_, err := gitPushNow(ctx, root, cfg, act)
		return func() {
			a.gitEnded(root)
			a.gitBack(root)
			a.gitFailedAway(root, gitPushing, err, cfg)
			a.gitRest()
		}
	})
}

// gitStartPush pushes the current branch. The activity tells it from the
// start, and then how it ended.
func (a *App) gitStartPush(committed bool) {
	p := &a.gitPanel
	root := a.gitRoot()
	if !a.gitReady() || !p.snap.HasHead || p.snap.PendingMerge != nil || a.gitNeedsBranch() {
		return
	}
	if p.snap.RemoteURL == "" {
		a.openGitRemoteModal()
		return
	}
	a.recordCrashOp(telemetry.OpStartSync)
	a.telemetryInc(telemetry.FeatGitSync)
	cfg, start, act := a.loadGitRemoteConfig(), a.gitClockNow(), a.gitPushAct()
	p.op = &gitOp{act}
	a.gitRows(gitCue{})
	away := func(err error) { a.gitFailedAway(root, gitPushing, err, cfg) }
	var res spacegit.PushResult
	gitRun(a, gitPushing, func(ctx context.Context, root string) (err error) {
		res, err = gitPushNow(ctx, root, cfg, act)
		return err
	}, func(err error, d gitData) {
		if errors.Is(err, context.Canceled) {
			a.gitEnd(d, gitCue{})
			return
		}
		a.gitLater(a.gitShownFor(start), func() {
			if err != nil {
				p.failed = gitFailureOf(gitPushing, err, cfg)
				a.gitEnd(d, gitCue{})
				return
			}
			n := float32(p.commits.ups())
			drop := min(200, 1200/max(1, n))
			a.gitShowRows(d, gitCue{drop: drop})
			a.gitLater(n*drop+200, func() {
				a.gitEnd(d, gitCue{})
				switch {
				case committed:
					a.gitToast(fmt.Sprintf(i18n.T("已提交并推送到 %s"), act.Remote), "", "", nil)
				case res.UpToDate:
					a.gitToast(i18n.T("没有要推送的提交"), "", "", nil)
				}
			})
		}, func() { away(err) })
	}, away)
}

// gitPull brings in what the remote has: its commits come in one after
// another, then the merge when this machine has commits of its own. Changes
// that are not committed stay that way (see gitpull.go).
func (a *App) gitPull() {
	p := &a.gitPanel
	root := a.gitRoot()
	if !a.gitReady() || p.snap.PendingMerge != nil || a.gitNeedsBranch() {
		return
	}
	if p.snap.RemoteURL == "" {
		a.openGitRemoteModal()
		return
	}
	if !a.flushGitSpaces() {
		return
	}
	a.recordCrashOp(telemetry.OpStartSync)
	a.telemetryInc(telemetry.FeatGitSync)
	cfg, start, retain := a.loadGitRemoteConfig(), a.gitClockNow(), a.gitRetains()
	head, locked := p.snap.HeadHash, slices.Collect(maps.Keys(a.gitLockedRepoPaths()))
	type result struct {
		spacegit.PullResult
		count int
		by    string
		err   error
	}
	cfg.MergeTitle = i18n.T("合并 %s")
	away := func(r result) { a.gitFailedAway(root, gitPulling, r.err, cfg) }
	gitRun(a, gitPulling, func(ctx context.Context, root string) result {
		res, err := spacegit.Pull(ctx, root, cfg, locked...)
		retain(res)
		r := result{PullResult: res, err: err}
		if err == nil && res.CommitHash != "" {
			r.count, _ = spacegit.CommitsAfter(root, head, res.CommitHash)
			if res.AutoMerged {
				r.count-- // the merge itself
			}
		}
		return r
	}, func(r result, d gitData) {
		if errors.Is(r.err, context.Canceled) {
			a.gitEnd(d, gitCue{})
			return
		}
		a.gitLater(a.gitShownFor(start), func() {
			switch {
			case errors.Is(r.err, spacegit.ErrDirtyWorktree) && len(d.snap.Changes) > 0: // Git cannot merge these
				a.gitEnd(d, gitCue{})
				a.gitAskCommit(len(d.snap.Changes), i18n.T("拉取会更新文件夹里的文档，要先把现在的内容提交下来。"), i18n.T("提交并拉取"), ui.Element{}, a.gitPull)
				return
			case r.err != nil:
				p.failed = gitFailureOf(gitPulling, r.err, cfg)
				a.gitEnd(d, gitCue{})
				return
			case r.NoBranch:
				a.gitEnd(d, gitCue{})
				a.gitNoBranchToast(r.Others)
				return
			case r.AlreadyUpToDate:
				a.gitEnd(d, gitCue{})
				a.gitToast(i18n.T("远端没有新提交"), "", "", nil)
				return
			}
			a.refreshTree()
			known := map[string]bool{}
			for _, n := range p.timeline.Nodes {
				known[n.Hash] = true
			}
			fresh, people := 0, []string{}
			for _, n := range d.timeline.Nodes {
				if known[n.Hash] {
					continue
				}
				fresh++
				if n.Hash != r.CommitHash || r.FastForwarded {
					people = append(people, n.Author)
				}
			}
			if d.pending != nil {
				fresh++
			}
			gap := min(620, 1900/max(1, float32(fresh)))
			a.gitShowRows(d, gitCue{gap: gap})
			a.gitLater(gap*float32(fresh), func() {
				a.gitEnd(d, gitCue{})
				by := gitPeople(people)
				switch {
				case r.AutoMerged, r.FastForwarded:
					a.gitPulledToast(r.PullResult, r.count, by, len(d.snap.Changes), false)
				case len(r.Renumbered) > 0:
					a.gitToast(renumberedNotice(len(r.Renumbered)), "", "", nil)
				}
			})
		}, func() { away(r) })
	}, away)
}

// gitNoBranchToast tells that the remote has nothing for the current branch,
// only others.
func (a *App) gitNoBranchToast(others []string) {
	p := &a.gitPanel
	title, sub, action := i18n.T("远端还没有内容"), "", ""
	if len(others) > 0 {
		title = fmt.Sprintf(i18n.T("远端还没有 %s 分支"), p.snap.Branch)
		sub = fmt.Sprintf(i18n.T("那里有：%s"), strings.Join(others[:min(3, len(others))], i18n.T("、")))
		if len(others) > 3 {
			sub = gitPlural("那里有：%s 等 %d 个分支", strings.Join(others[:3], i18n.T("、")), len(others))
		}
	}
	if p.snap.HasHead {
		action = i18n.T("推送")
	}
	a.gitToast(title, sub, action, a.gitPush)
}

// gitPeople names those who made commits, each once.
func gitPeople(authors []string) string {
	var names []string
	for _, n := range authors {
		if n != "" && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	if len(names) > 3 {
		return gitPlural("%s 等 %d 人", names[0], len(names))
	}
	return strings.Join(names, i18n.T("、"))
}

// gitAbortMerge takes the files back to what they were before the pull. What
// was changed since, the decided conflicts too, is kept in 最近删除 first.
func (a *App) gitAbortMerge() {
	p := &a.gitPanel
	if !a.gitReady() || p.snap.PendingMerge == nil || !a.flushGitSpaces() {
		return
	}
	kept, keep := a.gitKeepsGlobal()
	keepText := a.gitKeepsText(kept)
	work, dropSpaces := a.gitWorkMerge() != nil, a.gitDropsSpaces()
	gone := func() string {
		switch {
		case len(kept) == 0 && work:
			return i18n.T("文档回到了拉取之前的样子，没提交的改动也在")
		case len(kept) == 0:
			return i18n.T("文档回到了拉取之前的样子")
		}
		return gitPlural("文档回到了拉取之前的样子，合并时改过的 %d 篇在「最近删除」里", len(kept))
	}
	gitRun(a, gitWorking, func(_ context.Context, root string) error {
		since, err := spacegit.WrittenSince(root)
		for _, j := range since {
			if err == nil {
				err = keepText(j)
			}
		}
		if err != nil {
			return err
		}
		return spacegit.AbortMerge(root, keep)
	}, func(err error, d gitData) {
		a.refreshTree()
		a.gitEnd(d, gitCue{drop: 45})
		if err != nil {
			a.notify("放弃合并失败。%v", gitWhy(err))
			return
		}
		dropSpaces(kept)
		sub := gone()
		if len(kept) > 0 { // the whole of it would reach over the panel
			sub = gitPlural("合并时改过的 %d 篇在「最近删除」里", len(kept))
		}
		a.gitToast(i18n.T("已放弃合并"), sub, "", nil)
	}, func(err error) {
		if err != nil {
			a.notify("放弃合并失败。%v", gitWhy(err))
			return
		}
		dropSpaces(kept)
		if len(kept) > 0 {
			a.notify("%s", gone())
		}
	})
}

// gitKeepError tells which file could not be copied to 最近删除.
type gitKeepError struct {
	rel string
	err error
}

func (e *gitKeepError) Error() string { return e.rel + ": " + e.err.Error() }
func (e *gitKeepError) Unwrap() error { return e.err }

// gitKeeps returns what copies a file of sp to 最近删除 before Git replaces it,
// and the files it copied.
func (a *App) gitKeeps(sp *space.Space) (kept map[string]bool, keep func(rel string) error) {
	bin, id, name, root := a.bin, sp.ID, sp.Name, sp.Root
	kept = map[string]bool{}
	return kept, func(rel string) error {
		if _, err := bin.AddFile(id, name, root, rel, time.Now()); err != nil {
			return &gitKeepError{rel, err}
		}
		kept[rel] = true
		return nil
	}
}

// gitAskDiscard asks before the changes of a file are thrown away. The answer
// is about what the file holds when it is asked, and not about what is written
// while the question is open.
func (a *App) gitAskDiscard(rel string, from ui.Element) {
	repoRel := a.gitNormalizeRepoRel(rel)
	ch, ok := a.gitChange(repoRel)
	if !ok || !a.gitReady() {
		return
	}
	sp, docRel, inSpace := a.gitResolveRepoPath(repoRel)
	if inSpace && sp != nil {
		if d := a.residentDocument(sp.ID, docRel); d != nil && a.autosaveEnabled() && (!a.flushDocs([]*document{d}) || d.rel != docRel) {
			return
		}
	}
	asked := a.gitRepoStamp(repoRel)
	text := i18n.T("文档会变回上次提交的样子。现在的内容会放进「最近删除」，30 天内可以找回。")
	switch ch.Status {
	case spacegit.StatusAdded, spacegit.StatusUntracked:
		text = i18n.T("这个文件还没有提交过，放弃后会移到废纸篓，30 天内也可以在「最近删除」里找回。")
	case spacegit.StatusDeleted:
		text = i18n.T("文件会恢复成上次提交的样子。")
	}
	a.gitAsk(gitQuestion{
		title: fmt.Sprintf(i18n.T("放弃「%s」的改动？"), gitFileName(repoRel)), text: text,
		action: i18n.T("放弃改动"), danger: true, run: func() {
			if a.gitRepoStamp(repoRel) != asked {
				a.gitNotDiscarded(repoRel, spacegit.ErrDirtyWorktree)
				return
			}
			a.gitDiscardFile(repoRel)
		},
	}, from)
}

func (a *App) gitRepoStamp(repoRel string) string {
	if sp, docRel, ok := a.gitResolveRepoPath(repoRel); ok && sp != nil {
		return a.gitStamp(sp, docRel)
	}
	full, _ := vault.Resolve(a.gitRoot(), repoRel)
	return fileStamp(full)
}

// fileStamp is another one after each change of the file at full, and empty when
// there is none.
func fileStamp(full string) string {
	info, err := os.Lstat(full)
	if err != nil {
		return ""
	}
	return fmt.Sprint(info.Size(), info.ModTime().UnixNano())
}

// gitStamp is another one after each change of a file, also after what is typed
// in its document and not saved. It is empty when there is no file.
func (a *App) gitStamp(sp *space.Space, rel string) string {
	stamp := ""
	if full, err := vault.Resolve(sp.Root, rel); err == nil {
		if info, err := os.Lstat(full); err == nil {
			stamp = fmt.Sprint(info.Size(), info.ModTime().UnixNano())
		}
	}
	if d := a.residentDocument(sp.ID, rel); d != nil && d.hasUnsavedChanges() {
		stamp += fmt.Sprint(" ", d.mdzRevision(), d.ed.Revision(), d.text())
	}
	return stamp
}

func (a *App) gitChange(rel string) (spacegit.FileChange, bool) {
	i, ok := a.gitPanel.changeAt[a.gitNormalizeRepoRel(rel)]
	if !ok {
		return spacegit.FileChange{}, false
	}
	return a.gitPanel.snap.Changes[i], true
}

// gitNotDiscarded says why the changes of a file are still there.
func (a *App) gitNotDiscarded(rel string, err error) {
	if errors.Is(err, spacegit.ErrDirtyWorktree) {
		a.notify("「%s」刚刚又改过，没有放弃它的改动。", gitFileName(rel))
		return
	}
	a.notify("放弃「%s」的改动失败。%v", gitFileName(rel), gitWhy(err))
}

// gitDiscardFile takes a file back to the last commit. What it held is copied
// to 最近删除 first, and 撤销 puts it back. A document that waits for its title
// is not named by it now.
func (a *App) gitDiscardFile(rel string) {
	repoRoot := a.gitRoot()
	repoRel := a.gitNormalizeRepoRel(rel)
	if !a.gitReady() || repoRoot == "" || repoRel == "" || a.gitPanel.snap.PendingMerge != nil {
		return
	}
	sp, docRel, inSpace := a.gitResolveRepoPath(repoRel)
	if inSpace && sp != nil && !a.saveEach([]*document{a.residentDocument(sp.ID, docRel)}, a.saveCurrent) {
		return
	}
	ch, ok := a.gitChange(repoRel)
	var full string
	var err error
	if inSpace && sp != nil {
		full, err = vault.Resolve(sp.Root, docRel)
	} else {
		full, err = vault.Resolve(repoRoot, repoRel)
	}
	if !ok || err != nil {
		return
	}
	var was []byte
	var kept trashbin.Item
	switch ch.Status {
	case spacegit.StatusAdded, spacegit.StatusUntracked:
		if inSpace && sp != nil {
			a.gitDiscardNew(sp, repoRel, docRel, full)
			return
		}
		a.gitDiscardNewRootFile(repoRel, full)
		return
	case spacegit.StatusDeleted:
		if inSpace && sp != nil {
			if is := vault.Spelling(sp.Root, docRel); is != docRel {
				a.notify("「%s」没有被删除，它现在叫「%s」。", docRel, is)
				return
			}
		} else if is := vault.Spelling(repoRoot, repoRel); is != repoRel {
			a.notify("「%s」没有被删除，它现在叫「%s」。", repoRel, is)
			return
		}
		if info, err := os.Lstat(full); err == nil && !info.IsDir() { // only Git leaves it out
			a.notify("「%s」还在文件夹里，不需要恢复。", gitFileName(repoRel))
			return
		}
	default:
		if was, err = spacegit.ReadFile(full); err == nil && inSpace && sp != nil {
			kept, err = a.bin.AddFile(sp.ID, sp.Name, sp.Root, docRel, time.Now())
		}
		if err != nil {
			a.notify("没有放弃「%s」的改动，因为现在的内容留不下副本。%v", gitFileName(repoRel), gitWhy(&gitKeepError{repoRel, err}))
			return
		}
	}
	type result struct {
		undo  func() error
		clean []byte // what the file holds once its changes are gone
		err   error
	}
	failed := func(r result) {
		if r.err != nil {
			a.gitNotDiscarded(repoRel, r.err)
		}
	}
	gitRun(a, gitWorking, func(_ context.Context, root string) result {
		undo, err := spacegit.DiscardFile(root, repoRel, was)
		if err != nil {
			return result{err: err}
		}
		clean, _ := os.ReadFile(full)
		return result{undo: undo, clean: clean}
	}, func(r result, d gitData) {
		if inSpace && sp != nil {
			a.gitFileChanged(sp, docRel)
		} else {
			a.refreshTree()
		}
		a.gitEnd(d, gitCue{})
		if r.err != nil {
			failed(r)
			return
		}
		a.gitToast(fmt.Sprintf(i18n.T("已放弃「%s」的改动"), gitFileName(repoRel)), "", i18n.T("撤销"), func() {
			if ch.Status != spacegit.StatusDeleted {
				a.gitTakeBack(sp, repoRel, docRel, r.undo, kept)
				return
			}
			if now, err := os.ReadFile(full); err != nil || (inSpace && sp != nil && a.gitTyped(sp, docRel)) || !bytes.Equal(now, r.clean) {
				a.notify("「%s」又改过了，没有撤销。", gitFileName(repoRel))
				return
			}
			if err := a.trashItem(full); err != nil {
				a.notify("撤销失败。%v", err)
				return
			}
			if inSpace && sp != nil {
				a.forgetRemovedFile(sp, docRel)
				a.gitFileChanged(sp, docRel)
			}
			a.refreshGitPanel()
		})
	}, failed)
}

func (a *App) gitDiscardNewRootFile(repoRel, full string) {
	was := fileStamp(full)
	discard := func(err error) bool {
		if err == nil && fileStamp(full) != was {
			err = spacegit.ErrDirtyWorktree
		}
		if err != nil {
			a.gitNotDiscarded(repoRel, err)
			return false
		}
		if err := a.trashItem(full); err != nil {
			a.notify("将 %s 移到废纸篓失败。%v", path.Base(repoRel), saveProblem(err))
			return false
		}
		return true
	}
	gitRun(a, gitWorking, func(_ context.Context, root string) error { return spacegit.Unlist(root, repoRel) }, func(err error, d gitData) {
		gone := discard(err)
		if gone {
			d.dropGone(a.gitRoot())
		}
		a.gitEnd(d, gitCue{})
		if gone {
			a.gitToast(fmt.Sprintf(i18n.T("已放弃「%s」的改动"), gitFileName(repoRel)), i18n.T("文件在系统的废纸篓里"), "", nil)
		}
	}, func(err error) { _ = discard(err) })
}

// gitTyped reports whether something was typed in a file that it does not hold
// yet.
func (a *App) gitTyped(sp *space.Space, rel string) bool {
	if sp == nil {
		return false
	}
	d := a.residentDocument(sp.ID, rel)
	return d != nil && d.hasUnsavedChanges()
}

// gitTakeBack puts the discarded changes of a file back with undo.
func (a *App) gitTakeBack(sp *space.Space, repoRel, docRel string, undo func() error, kept trashbin.Item) {
	if !a.gitReady() {
		return
	}
	if sp != nil && a.gitTyped(sp, docRel) {
		undo = func() error { return spacegit.ErrDirtyWorktree }
	}
	told := func(err error) {
		switch {
		case errors.Is(err, spacegit.ErrDirtyWorktree):
			a.notify("「%s」又改过了，没有撤销。放弃的内容在「最近删除」里。", gitFileName(repoRel))
		case err != nil:
			a.notify("撤销失败。%v", gitWhy(err))
		case kept.ID != "":
			_ = a.bin.Forget(kept)
		}
	}
	gitRun(a, gitWorking, func(context.Context, string) error { return undo() }, func(err error, d gitData) {
		if sp != nil {
			a.gitFileChanged(sp, docRel)
		}
		a.gitEnd(d, gitCue{})
		told(err)
	}, told)
}

// gitDiscardNew moves a file that was never committed to the trash. Git goes
// first: when it cannot let go of the file, or has committed it meanwhile, the
// file stays, with its pins, its lock and its comments.
func (a *App) gitDiscardNew(sp *space.Space, repoRel, docRel, full string) {
	repoRoot, was := a.gitRoot(), a.gitStamp(sp, docRel)
	var kept trashbin.Item
	discard := func(err error) bool {
		if err == nil && a.gitStamp(sp, docRel) != was {
			err = spacegit.ErrDirtyWorktree
		}
		if err != nil {
			a.gitNotDiscarded(repoRel, err)
			return false
		}
		var ok bool
		kept, ok = a.gitTrashFile(sp, docRel, full)
		return ok
	}
	gitRun(a, gitWorking, func(_ context.Context, root string) error { return spacegit.Unlist(root, repoRel) }, func(err error, d gitData) {
		gone := discard(err)
		if gone {
			d.dropGone(a.gitRoot())
		}
		a.gitFileChanged(sp, docRel)
		a.gitEnd(d, gitCue{})
		if !gone {
			return
		}
		done := fmt.Sprintf(i18n.T("已放弃「%s」的改动"), gitFileName(repoRel))
		if kept.ID == "" {
			a.gitToast(done, i18n.T("文件在系统的废纸篓里"), "", nil)
			return
		}
		a.gitToast(done, "", i18n.T("撤销"), func() {
			if at, err := a.restoreTrashItem(sp, kept); at == "" {
				a.notify("恢复「%s」失败。%v", gitFileName(repoRel), err)
				return
			}
			a.gitFileChanged(sp, docRel)
			a.refreshGitPanel()
		})
	}, func(err error) {
		if discard(err) {
			a.gitFileChanged(sp, docRel)
			a.gitBack(repoRoot)
		}
	})
}

// dropGone takes the new files out of d that went after it was read, such as a
// document with its pictures.
func (d *gitData) dropGone(root string) {
	snap := &d.snap
	snap.TotalAdded, snap.TotalRemoved = 0, 0
	snap.Changes = slices.DeleteFunc(snap.Changes, func(ch spacegit.FileChange) bool {
		if ch.Status == spacegit.StatusAdded || ch.Status == spacegit.StatusUntracked {
			if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(ch.Path))); errors.Is(err, fs.ErrNotExist) {
				return true
			}
		}
		snap.TotalAdded, snap.TotalRemoved = snap.TotalAdded+ch.Added, snap.TotalRemoved+ch.Removed
		return false
	})
}

// gitTrashFile moves a file that was never committed to the system's trash,
// with a copy for 最近删除 unless it is too large.
func (a *App) gitTrashFile(sp *space.Space, rel, full string) (trashbin.Item, bool) {
	kept, ok, comment, err := a.keepDeletedChecked(sp.ID, sp.Name, sp.Root, rel)
	if err != nil {
		a.notify("将 %s 移到废纸篓失败。%v", path.Base(rel), saveProblem(err))
		return kept, false
	}
	a.releasePDFHandles(sp, rel)
	item, assets, err := a.trashDocOrItemResult(sp, rel, full, kept, comment)
	if err != nil {
		a.reopenResidentPDFs(sp, rel)
		a.notify("将 %s 移到废纸篓失败。%v", path.Base(rel), saveProblem(err))
		return kept, false
	}
	a.recordOSTrashPaths(&kept, ok, item, assets)
	a.forgetRemovedFile(sp, rel)
	return kept, true
}

// gitFileChanged has the app follow a file that an operation wrote.
func (a *App) gitFileChanged(sp *space.Space, rel string) {
	for _, d := range a.residentDocuments() {
		if d.space == sp && d.rel == rel {
			a.withDocument(d, a.checkDisk)
		}
	}
	a.invalidateConflictsCache()
	a.saveState()
	a.refreshTree()
	a.refreshSearch()
}

func (p *gitPanelState) node(hash string) *spacegit.CommitNode {
	for i := range p.timeline.Nodes {
		if p.timeline.Nodes[i].Hash == hash {
			return &p.timeline.Nodes[i]
		}
	}
	return nil
}

// gitLeaveBegun deletes a branch that going back started when it is left
// without a commit of its own: nobody made it, and nothing is lost with it.
func gitLeaveBegun(root string, begun *spacegit.Activity) bool {
	if begun == nil {
		return false
	}
	n, err := spacegit.BranchOnlyCommits(root, begun.Branch)
	return err == nil && n == 0 && spacegit.DeleteBranch(root, begun.Branch) == nil
}

// gitRewind goes back to an older version on a branch of its own, so that
// what came after it stays.
func (a *App) gitRewind(hash string, from ui.Element) {
	if node := a.gitPanel.node(hash); node != nil {
		a.gitRewindTo(*node, from)
	}
}

// gitRewindTo also takes a version that the list has no room for any more. With
// other spaces in the repository it asks first, because they go back too.
func (a *App) gitRewindTo(node spacegit.CommitNode, from ui.Element) {
	p := &a.gitPanel
	root, head := a.gitRoot(), p.snap.HeadHash
	if len(a.gitSpacesIn(root)) < 2 || !a.gitReady() || node.Hash == head || p.snap.PendingMerge != nil {
		a.gitRewindNow(node, from)
		return
	}
	gitDo(a, func() []string {
		files, _ := spacegit.FilesBetween(root, head, node.Hash)
		return files
	}, func(files []string) {
		if !a.gitReady() || p.snap.HeadHash != head || !a.flushGitSpaces() {
			return
		}
		all, spaces := map[string]bool{}, map[*space.Space]bool{}
		for _, c := range p.snap.Changes {
			files = append(files, c.Path)
		}
		for _, f := range files {
			if sp, _, ok := a.gitResolveIn(root, f); ok {
				all[f], spaces[sp] = true, true
			}
		}
		here := a.state.ActiveSpace()
		if len(spaces) == 0 || len(spaces) == 1 && spaces[here] {
			a.gitRewindNow(node, from)
			return
		}
		text := gitPlural("会更新 %d 个空间里的 %d 个文件。", len(spaces), len(all))
		if spaces[here] {
			text = gitPlural("会更新 %d 个空间里的 %d 个文件，不只是「%s」。", len(spaces), len(all), here.Name)
		}
		q := gitQuestion{
			title: gitFill(i18n.T("回到%s的版本？"), gitWhen(node.When, a.gitNow())), action: i18n.T("回到这个版本"),
			text: text + i18n.T("后面的版本都会保留。"),
			run:  func() { a.gitRewindNow(node, ui.Element{}) },
		}
		if len(p.snap.Changes) > 0 {
			q.text, q.action = text+i18n.T("现在的内容会先自动提交一次，不会丢。"), i18n.T("提交并回到这个版本")
			q.run = func() { a.gitCommitFirst(func() { a.gitRewindNow(node, ui.Element{}) }) }
		}
		a.gitAsk(q, from)
	})
}

func (a *App) gitRewindNow(node spacegit.CommitNode, from ui.Element) {
	p := &a.gitPanel
	root, hash := a.gitRoot(), node.Hash
	if !a.gitReady() || hash == p.snap.HeadHash || p.snap.PendingMerge != nil || !a.flushGitSpaces() {
		return
	}
	when := gitWhen(node.When, a.gitNow())
	ask := func(n int) {
		a.gitAskCommit(n, gitFill(i18n.T("会先自动提交一次，再回到%s的版本，现在的内容不会丢。"), when),
			i18n.T("提交并回到这个版本"), from, func() { a.gitRewindNow(node, ui.Element{}) })
	}
	if n := len(p.snap.Changes); n > 0 {
		ask(n)
		return
	}
	begun := a.gitBegun()
	old, head := a.gitCurrentBranch(), p.snap.HeadHash
	if begun != nil && begun.From != "" {
		old = begun.From
	}
	act := spacegit.Activity{
		Kind: spacegit.ActivityRewind, When: a.gitNow(), From: old, Head: head, Commit: hash, CommitTime: node.When,
	}
	type result struct {
		kept  string
		after int
		err   error
	}
	failed := func(r result) {
		if r.err != nil {
			a.notify("回到旧版本失败。%v", gitWhy(r.err))
		}
	}
	gitRun(a, gitWorking, func(_ context.Context, root string) result {
		tip := head
		if infos, err := spacegit.ListBranches(root); err == nil {
			for _, b := range infos {
				if b.Name == old {
					tip = b.Hash
				}
			}
		}
		branch, kept, err := spacegit.RewindToCommit(root, hash)
		if err != nil {
			return result{err: err}
		}
		if act.Branch = branch; kept != "" {
			act.From = kept
		}
		gitLeaveBegun(root, begun)
		_ = spacegit.LogActivity(root, act)
		n, _ := spacegit.CommitsAfter(root, hash, tip)
		return result{kept: kept, after: n}
	}, func(r result, d gitData) {
		if errors.Is(r.err, spacegit.ErrDirtyWorktree) {
			a.gitEnd(d, gitCue{})
			ask(len(d.snap.Changes))
			return
		}
		a.refreshTree()
		if r.err != nil {
			a.gitEnd(d, gitCue{})
			failed(r)
			return
		}
		a.closeGitReviews(root)
		a.gitTab(false)
		p.expanded = ""
		if r.kept != "" {
			old = r.kept
		}
		sub, back := "", ""
		if old != "" {
			if begun == nil {
				p.sides[old] = gitSideLeft
			}
			if back = fmt.Sprintf(i18n.T("切回 %s"), old); r.after > 0 {
				sub = gitPlural("%s 后面的 %d 个提交还在", old, r.after)
			}
		}
		a.gitEnd(d, gitCue{})
		a.gitLater(260, func() {
			a.gitToast(gitFill(i18n.T("已回到%s的版本"), when), sub, back, func() { a.gitSwitchBranch(old) })
		})
	}, failed)
}

// gitCurrentBranch is the branch the open version is on, empty for none.
func (a *App) gitCurrentBranch() string {
	if p := &a.gitPanel; !p.snap.Detached {
		return p.snap.Branch
	}
	return ""
}

// gitSwitchBranch goes to the newest version of another branch.
func (a *App) gitSwitchBranch(name string) { a.gitSwitchBranchAnd(name, func() {}) }

// gitSwitchBranchAnd runs then after that, unless it fails.
func (a *App) gitSwitchBranchAnd(name string, then func()) {
	p := &a.gitPanel
	if !a.gitReady() || name == p.snap.Branch || p.snap.PendingMerge != nil || !a.flushGitSpaces() {
		return
	}
	a.closeGitToast()
	ask := func(n int) {
		a.gitAskCommit(n, i18n.T("切换分支会更新文件夹里的文档，要先把现在的内容提交下来。"),
			i18n.T("提交并切换"), p.branchBtn, func() { a.gitSwitchBranchAnd(name, then) })
	}
	if n := len(p.snap.Changes); n > 0 {
		ask(n)
		return
	}
	begun := a.gitBegun()
	old := a.gitCurrentBranch()
	act := spacegit.Activity{Kind: spacegit.ActivitySwitch, When: a.gitNow(), Branch: name, From: old, Head: p.snap.HeadHash}
	type result struct {
		kept string
		err  error
	}
	failed := func(r result) {
		if r.err != nil {
			a.notify("切换分支失败。%v", gitWhy(r.err))
		}
	}
	run := func() {
		if !a.gitReady() {
			return
		}
		gitRun(a, gitWorking, func(_ context.Context, root string) result {
			kept, err := spacegit.SwitchBranch(root, name)
			if err != nil {
				return result{err: err}
			}
			if kept != "" {
				act.From = kept
			}
			gitLeaveBegun(root, begun)
			_ = spacegit.LogActivity(root, act)
			return result{kept: kept}
		}, func(r result, d gitData) {
			if errors.Is(r.err, spacegit.ErrDirtyWorktree) {
				a.gitEnd(d, gitCue{})
				ask(len(d.snap.Changes))
				return
			}
			a.refreshTree()
			if r.err != nil {
				a.gitEnd(d, gitCue{})
				failed(r)
				return
			}
			p.expanded = ""
			delete(p.sides, name)
			for _, left := range []string{old, r.kept} {
				if left != "" {
					p.sides[left] = gitSideLeft
				}
			}
			a.gitEnd(d, gitCue{})
			if r.kept != "" {
				a.gitToast(fmt.Sprintf(i18n.T("已切换到 %s"), name), fmt.Sprintf(i18n.T("刚才的提交不在任何分支上，已经放进新分支 %s"), r.kept), "", nil)
			}
			a.gitLater(420, a.gitRevealHead)
			then()
		}, failed)
	}
	a.gitTab(false)
	if p.commits.rows[gitFoldKey(name)] == nil {
		run()
		return
	}
	// The commits of the branch unfold before the line reaches them.
	p.sides[name] = gitSideLeft
	a.gitRows(gitCue{})
	a.gitLater(190, run)
}

// gitRevealHead scrolls to the current version when it is out of sight.
func (a *App) gitRevealHead() {
	p := &a.gitPanel
	reveal := func(how *ui.Animation) {
		for _, k := range p.commits.order {
			if el, ok := p.commits.at[k]; ok && el.Valid() && p.commits.rows[k].dot == gitDotCurrent {
				el.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true, Animation: how})
			}
		}
	}
	switch {
	case !p.fx.still():
		reveal(&ui.Animation{Duration: 240 * time.Millisecond, Ease: sideEase})
	case a.mainCtx != nil:
		a.mainCtx.After(gitFrame, func() { reveal(nil) }) // the rows are not there yet
	}
}

// gitCreateBranch starts the branch named in the card at the current version.
// Uncommitted changes go along.
func (a *App) gitCreateBranch() {
	p := &a.gitPanel
	name := strings.Join(strings.Fields(p.branchName), "-")
	if !a.gitReady() || p.snap.PendingMerge != nil {
		return
	}
	if name == "" {
		a.notify("先填写分支名。")
		return
	}
	begun := a.gitBegun()
	act := spacegit.Activity{Kind: spacegit.ActivityCreate, When: a.gitNow(), Branch: name, From: a.gitCurrentBranch(), Head: p.snap.HeadHash}
	failed := func(err error) {
		switch {
		case err == nil:
		case strings.Contains(err.Error(), "invalid branch name"):
			// Git keeps some names to itself, and Windows others, such as con.
			if !strings.ContainsAny(name, "~^:?*[\\") && !strings.Contains(name, "..") && strings.Trim(name, "./") == name {
				a.notify("不能用「%s」作为分支名，请换一个名字。", name)
				return
			}
			a.notify("分支名里不能有 ~ ^ : ? * [ \\ 和连续的点，也不能以点或斜杠开头或结尾。")
		default:
			a.notify("新建分支失败。%v", gitWhy(err))
		}
	}
	gitRun(a, gitWorking, func(_ context.Context, root string) error {
		if err := spacegit.CreateBranch(root, name); err != nil {
			return err
		}
		gitLeaveBegun(root, begun)
		_ = spacegit.LogActivity(root, act)
		return nil
	}, func(err error, d gitData) {
		if err != nil {
			a.gitEnd(d, gitCue{})
			failed(err)
			return
		}
		a.closeBranchCard()
		a.gitTab(false)
		a.gitEnd(d, gitCue{})
		p.commits.greet(p.fx, p.commits.keyOf(gitCommitKey(d.snap.HeadHash)))
	}, failed)
}

func (a *App) openBranchCard() {
	p := &a.gitPanel
	p.branchOpen, p.branchFocus, p.branchName = true, true, ""
	a.modelChanged()
}

func (a *App) closeBranchCard() {
	p := &a.gitPanel
	p.branchOpen, p.branchName = false, ""
	if p.branchBtn.Valid() && a.sideHasFocus() {
		p.branchBtn.Focus(ui.FocusOptions{PreventScroll: true})
	}
	a.modelChanged()
}

// gitAskDelete asks before a branch is deleted, saying what is lost with it.
func (a *App) gitAskDelete(name string) {
	root := a.gitRoot()
	if !a.gitReady() || root == "" || name == a.gitPanel.snap.Branch {
		return
	}
	gitDo(a, func() int {
		n, err := spacegit.BranchOnlyCommits(root, name)
		if err != nil {
			return -1
		}
		return n
	}, func(n int) {
		if p := &a.gitPanel; !a.sideOpen() || p.question != nil || !a.gitReady() || name == p.snap.Branch {
			return // something else came up meanwhile
		}
		text := i18n.T("这个分支上的提交在别的分支上也有，删除以后不会丢内容。")
		if n > 0 {
			text = gitPlural("有 %d 个提交只在这个分支上，删除以后就找不回来了。", n)
		} else if n < 0 {
			text = i18n.T("只在这个分支上的提交，删除以后就找不回来了。")
		}
		a.gitAsk(gitQuestion{
			title: fmt.Sprintf(i18n.T("删除分支 %s？"), name), text: text, action: i18n.T("删除"),
			danger: true, left: true, run: func() { a.gitDeleteBranch(name) },
		}, a.gitPanel.branchBtn)
	})
}

func (a *App) gitDeleteBranch(name string) {
	p := &a.gitPanel
	if !a.gitReady() {
		return
	}
	root, act := a.gitRoot(), spacegit.Activity{Kind: spacegit.ActivityDelete, When: a.gitNow(), Branch: name, Head: p.snap.HeadHash}
	ended := func(err error) {
		if err != nil {
			a.notify("删除分支失败。%v", gitWhy(err))
			return
		}
		for _, sp := range a.gitSpacesIn(root) {
			a.forgetGone(sp)
		}
	}
	gitRun(a, gitWorking, func(_ context.Context, root string) error {
		if err := spacegit.DeleteBranch(root, name); err != nil {
			return err
		}
		_ = spacegit.LogActivity(root, act)
		return nil
	}, func(err error, d gitData) {
		a.gitEnd(d, gitCue{})
		if ended(err); err != nil {
			return
		}
		delete(p.sides, name)
		a.gitLater(gitLeave, func() { a.gitToast(fmt.Sprintf(i18n.T("已删除分支 %s"), name), "", "", nil) })
	}, ended)
}

// gitTab shows the versions, or what happened.
func (a *App) gitTab(activity bool) {
	p := &a.gitPanel
	if p.activity == activity {
		return
	}
	p.activity = activity
	l := p.commits
	if activity {
		l = p.events
	}
	l.placed = false
	l.settle()
	l.rev.Set(l.rev.Peek() + 1)
	a.side.layout.ease(sideTimeline, 170*time.Millisecond)
	l.arrive(p.fx)
	a.modelChanged()
}

// gitFold shows or hides the commits of a branch left behind.
func (a *App) gitFold(name string) {
	p := &a.gitPanel
	if p.sides[name] == gitSideOpen {
		delete(p.sides, name)
	} else {
		p.sides[name] = gitSideOpen
	}
	p.commits.hold(p.fx, 170)
	a.gitRows(gitCue{})
}

// gitMore reads older versions and what happened before.
func (a *App) gitMore() {
	p := &a.gitPanel
	if p.busy != gitIdle {
		return
	}
	p.limit += gitPage
	p.commits.older, p.events.older = !p.activity, p.activity
	a.refreshGitPanel()
}

// gitResolve has the user decide about a file that both sides changed.
func (a *App) gitResolve(rel string) {
	if c, ok := a.gitConflictAt(rel); ok && a.gitReady() {
		a.openConflict(c)
	}
}

// followNames has the open documents of sp go by the names they have on the
// disk now. Another version may spell one or its folder in another case, which
// saving it under the old name would take back.
func (a *App) followNames(sp *space.Space) {
	for _, d := range a.residentDocuments() {
		if d.space != sp || sp.IsExternal() {
			continue
		}
		for i, name := range strings.Split(vault.Spelling(sp.Root, d.rel), "/") {
			was := strings.Split(d.rel, "/")
			if was[i] != name {
				a.moved(sp, path.Join(was[:i+1]...), path.Join(path.Join(was[:i]...), name))
			}
		}
	}
}

// gitNameConflicts has what a pull left in sp go by the names the files have on
// the disk now, before the panel reads them again. Only their case can differ.
func (a *App) gitNameConflicts(sp *space.Space) {
	p := &a.gitPanel
	folder, ok := a.gitSpacePrefix(sp)
	if p.pending == nil || !ok {
		return
	}
	for i, cf := range p.pending.Conflicts {
		in, ok := gitPathIn(folder, cf.Path)
		if !ok {
			continue
		}
		name := gitPath(folder, vault.Spelling(sp.Root, in))
		p.pending.Conflicts[i].Path = name
		p.pending.Places[name], p.pending.Gone[name] = p.pending.Places[cf.Path], p.pending.Gone[cf.Path]
	}
}

func (a *App) reloadOpenDocsForSpace(sp *space.Space) {
	if sp == nil {
		return
	}
	for _, d := range a.residentDocuments() {
		if d.space == sp {
			a.withDocument(d, a.checkDisk)
		}
	}
}

package spacegit

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// workRefs lead to the commits that a PendingMerge with Work is about, so that no
// Git program removes what only they have. A name has the hash of its commit:
// folders of one repository may each have a merge that waits.
const workRefs = "refs/arcmd/work/"

// workFiles are the documents as they are now, as a commit would have them.
func workFiles(root string, repo *git.Repository, wt *git.Worktree) (map[string]object.TreeEntry, error) {
	files, changes, err := notListed(root, repo, wt)
	if err != nil {
		return nil, err
	}
	for _, ch := range changes {
		if delete(files, ch.rel); !ch.to.Hash.IsZero() {
			files[ch.rel] = ch.to
		}
	}
	return files, nil
}

// commitFrom makes a commit of files. No branch leads to it yet.
func commitFrom(root string, repo *git.Repository, files map[string]object.TreeEntry, title string, parents ...plumbing.Hash) (string, error) {
	var entries []*index.Entry
	for rel, e := range files {
		entries = append(entries, &index.Entry{Name: rel, Mode: e.Mode, Hash: e.Hash})
	}
	tree, err := buildTreeFromIndex(repo.Storer, entries)
	if err != nil {
		return "", err
	}
	name, email := Author(root)
	hash, err := commitTree(repo, tree, title, &object.Signature{Name: name, Email: email, When: time.Now()}, parents)
	return hash.String(), err
}

// saveWork makes the commit of PendingMerge.Work.
func saveWork(root string, repo *git.Repository, files map[string]object.TreeEntry, on plumbing.Hash) (string, error) {
	return commitFrom(root, repo, files, "What was not committed before a pull", on)
}

// end forgets the merge. The references go last: nothing is lost with one that
// stays.
func (pm *PendingMerge) end(root string, repo *git.Repository) error {
	if err := savePendingMerge(root, nil); err != nil || pm.Work == "" {
		return err
	}
	forgetWork(root, repo, pm.Work, pm.RemoteHash, pm.Plan, pm.Chosen, pm.Incoming)
	return nil
}

// keepWork pins a private commit until the pending merge no longer needs it.
// Only the caller that created the reference may undo it on failure.
func keepWork(repo *git.Repository, hash string) (bool, error) {
	if hash == "" {
		return false, nil
	}
	name := plumbing.ReferenceName(workRefs + hash)
	if _, err := repo.Storer.Reference(name); err == nil {
		return false, nil
	} else if !errors.Is(err, plumbing.ErrReferenceNotFound) {
		return false, err
	}
	err := repo.Storer.SetReference(plumbing.NewHashReference(name, plumbing.NewHash(hash)))
	return err == nil, err
}

func forgetWork(root string, repo *git.Repository, commits ...string) {
	for _, hash := range commits {
		if hash == "" {
			continue
		}
		name := plumbing.ReferenceName(workRefs + hash)
		if _, err := repo.Storer.Reference(name); err == nil {
			_ = forgetRef(root, repo, name)
		}
	}
}

// pullUnder brings theirs, the commit at the end of from, in under the changes
// that are not committed. local is the current version. Without common files it
// is a part of the history of theirs. Otherwise the commits of both sides are
// merged first, base being what they have in common, and get a commit with the
// title.
func pullUnder(root string, repo *git.Repository, wt *git.Worktree, base map[string]object.TreeEntry, local, theirs *object.Commit, branch, from, title string, locked []string) (PullResult, error) {
	before, err := commitFiles(repo, local.Hash)
	if err != nil {
		return PullResult{}, err
	}
	work, err := workFiles(root, repo, wt)
	if err != nil {
		return PullResult{}, err
	}
	for _, rel := range allPaths(before, work) {
		// Which version of a submodule goes with the space is for other Git
		// programs to say, and only the index has their answer.
		if was, is := before[rel], work[rel]; !sameFileAs(was, is) && (was.Mode == filemode.Submodule || is.Mode == filemode.Submodule) {
			return PullResult{}, ErrDirtyWorktree
		}
	}
	pm := &PendingMerge{
		LocalBranch: branch, LocalHash: local.Hash.String(), RemoteHash: theirs.Hash.String(), RemoteBranch: from, RemoteAuthor: theirs.Author.Name,
	}
	if base == nil {
		pm.Uncommitted = true
		return joinWork(root, repo, wt, pm, work, work, locked)
	}

	mine := maps.Clone(before)
	their, err := commitFiles(repo, theirs.Hash)
	if err != nil {
		return PullResult{}, err
	}
	if err := filtersIn(root, repo, their); err != nil {
		return PullResult{}, err
	}
	j, err := joinVersions(root, repo, base, mine, their, local.Hash, theirs.Hash, locked)
	if err != nil {
		return PullResult{}, err
	}
	if len(j.toDecide) == 0 && len(j.tables) == 0 {
		next := *pm
		next.Uncommitted, next.Merged = true, true
		if next.RemoteHash, err = commitFrom(root, repo, j.files, title, local.Hash, theirs.Hash); err != nil {
			return PullResult{}, err
		}
		res, err := joinWork(root, repo, wt, &next, work, work, locked)
		res.Renumbered = append(j.renumbered, res.Renumbered...)
		return res, err
	}
	// What the merge is about holds what the commits come to, with a database all
	// of its records, which its table is written from. Everything else stays as
	// it is.
	want := maps.Clone(work)
	for _, rel := range allPaths(before, j.files, work) {
		if sameFileAs(before[rel], j.files[rel]) && j.conflicts[rel] == nil && !inTables(rel, j.tables) {
			continue
		}
		for other := range work {
			if other != rel && strings.EqualFold(other, rel) && before[other].Hash.IsZero() {
				delete(want, other) // the same document, which got another name here
			}
		}
		if delete(want, rel); !j.files[rel].Hash.IsZero() {
			want[rel] = j.files[rel]
		}
	}
	changes, err := changesTo(work, want)
	if err != nil {
		return PullResult{}, err
	}
	if pm.Work, err = saveWork(root, repo, work, local.Hash); err != nil {
		return PullResult{}, err
	}
	if pm.Plan, err = commitFrom(root, repo, j.files, "Merge before conflict decisions", local.Hash, theirs.Hash); err != nil {
		return PullResult{}, err
	}
	pm.Conflicts, pm.Tables = j.toDecide, j.tables
	for rel, committed := range before {
		if !sameFileAs(committed, work[rel]) && sameFileAs(work[rel], want[rel]) && j.conflicts[rel] == nil && !isIgnoredPath(rel) {
			pm.Drafts = append(pm.Drafts, rel)
		}
	}
	slices.Sort(pm.Drafts)
	for _, ch := range changes {
		if !sameFileAs(work[ch.rel], before[ch.rel]) {
			pm.Aside = append(pm.Aside, ch.rel)
		}
		if j.conflicts[ch.rel] == nil {
			pm.wrote(ch)
		}
	}
	idx := pullIndex{base: before, target: j.files, work: work}
	undo, err := pm.begin(root, repo, wt, idx, changes)
	if err != nil {
		return PullResult{}, err
	}
	if len(pm.Conflicts) > 0 {
		return PullResult{Conflicts: slices.Clone(pm.Conflicts), Renumbered: j.renumbered}, nil
	}
	res, err := finishPull(root, repo, wt, pm, title, locked)
	if err != nil {
		undo()
		return PullResult{}, err
	}
	res.Renumbered = append(j.renumbered, res.Renumbered...)
	return res, nil
}

// inTables reports whether rel is one of the databases, or a record of one.
func inTables(rel string, databases []string) bool {
	return slices.ContainsFunc(databases, func(db string) bool {
		return rel == db || strings.HasPrefix(rel, vault.RecordsDir(db)+"/")
	})
}

// StagedFileError identifies a separate staged version in the way of a pull.
// Committing the working files would overwrite that version too.
type StagedFileError struct{ Path string }

func (e *StagedFileError) Error() string {
	return fmt.Sprintf("%q has a separate staged version", e.Path)
}

// pullIndex moves the index from the previous step to the new target. A mixed
// reset leaves entries from the original HEAD, which are not new staged edits.
// At the start, a staged change that is also on disk goes with the other drafts.
// Keep any distinct staged content out of both the working copy and the commit.
type pullIndex struct {
	base, target map[string]object.TreeEntry
	previous     map[string]object.TreeEntry // the last step's index, if it wrote one
	work         map[string]object.TreeEntry // the drafts on disk, only when starting a pull
}

func (p pullIndex) files(idx *index.Index) (map[string]object.TreeEntry, error) {
	actual := make(map[string]object.TreeEntry, len(idx.Entries))
	for _, e := range idx.Entries {
		if e.Stage != 0 {
			return nil, ErrUnfinished
		}
		actual[e.Name] = object.TreeEntry{Mode: e.Mode, Hash: e.Hash}
	}
	out := maps.Clone(p.target)
	for _, rel := range allPaths(actual, p.base, p.previous) {
		now := actual[rel]
		switch {
		case sameFileAs(now, p.base[rel]):
			continue
		case p.previous != nil && sameFileAs(now, p.previous[rel]):
			continue
		case p.work != nil && sameFileAs(now, p.work[rel]):
			continue
		case p.work != nil && !sameFileAs(p.base[rel], p.target[rel]):
			return nil, &StagedFileError{rel}
		}
		if delete(out, rel); !now.Hash.IsZero() {
			out[rel] = now
		}
	}
	return out, nil
}

// checkHead also verifies the branch name. A new branch can point to precisely
// the commit at which the pull began.
func (pm *PendingMerge) checkHead(repo *git.Repository) error {
	if err := pm.checkBranch(repo); err != nil {
		return err
	}
	head, err := repo.Head()
	if err != nil {
		return err
	}
	if head.Hash() != plumbing.NewHash(pm.LocalHash) {
		return ErrMergeHeadMoved
	}
	return nil
}

// begin writes the merge down and then changes the documents, with idx for
// the index. Should ArcMD end in between, the merge can still be given up. undo
// takes all of it back, except where somebody wrote since.
func (pm *PendingMerge) begin(root string, repo *git.Repository, wt *git.Worktree, idx pullIndex, changes []fileChange) (undo func(), err error) {
	if err := pm.checkHead(repo); err != nil {
		return nil, err
	}
	was, err := repo.Storer.Index()
	if err != nil {
		return nil, err
	}
	listed, err := idx.files(was)
	if err != nil {
		return nil, err
	}
	old, err := os.ReadFile(pendingMergePath(root))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var refs []string
	back := func() {}
	undo = func() {
		_ = repo.Storer.SetIndex(was)
		back()
		if len(old) == 0 {
			_ = savePendingMerge(root, nil)
		} else {
			_ = fsutil.WriteFileAtomic(pendingMergePath(root), old, 0o600)
		}
		forgetWork(root, repo, refs...)
	}
	for _, hash := range []string{pm.Work, pm.RemoteHash, pm.Plan, pm.Incoming} {
		var made bool
		if made, err = keepWork(repo, hash); err != nil {
			break
		}
		if made {
			refs = append(refs, hash)
		}
	}
	pm.Partly = true
	if err == nil {
		err = savePendingMerge(root, pm)
	}
	if err == nil {
		var made func()
		if made, err = applyChanges(root, repo, wt, changes); err == nil {
			back = made
			if err = pm.checkHead(repo); err == nil {
				err = indexFiles(repo, listed, changes)
			}
		}
	}
	if err == nil {
		pm.Partly = false
		err = savePendingMerge(root, pm)
	}
	if err != nil {
		undo()
		return nil, err
	}
	return undo, nil
}

// joinWork merges the changes in work, which are changes of pm.LocalHash, with
// the version pm.RemoteHash. now is what the documents hold. Unless something
// has to be decided the branch then goes to that version, and what is left of
// the changes is not committed.
func joinWork(root string, repo *git.Repository, wt *git.Worktree, pm *PendingMerge, work, now map[string]object.TreeEntry, locked []string) (PullResult, error) {
	head, err := repo.Head()
	if err != nil {
		return PullResult{}, err
	}
	base, err := commitFiles(repo, plumbing.NewHash(pm.LocalHash))
	if err != nil {
		return PullResult{}, err
	}
	target := plumbing.NewHash(pm.RemoteHash)
	files, err := commitFiles(repo, target)
	if err != nil {
		return PullResult{}, err
	}
	if err := filtersIn(root, repo, files); err != nil {
		return PullResult{}, err
	}
	// What came in with the merge of the commits is no change of the user, and
	// for what was put aside the version before it counts.
	mine := maps.Clone(now)
	put := func(rel string, from map[string]object.TreeEntry) {
		if delete(mine, rel); !from[rel].Hash.IsZero() {
			mine[rel] = from[rel]
		}
	}
	for _, rel := range allPaths(now, files) {
		if sameFileAs(now[rel], files[rel]) {
			put(rel, base)
		}
	}
	for _, rel := range pm.Aside {
		put(rel, work)
	}
	// What the user wrote in a document after the merge of the commits had is in
	// no commit (commitUnder), and goes along.
	their := maps.Clone(files)
	since := map[string]string{}
	touched := slices.Concat(pm.WrittenPaths, pm.Resolved)
	for _, rel := range touched {
		if sameFileAs(now[rel], files[rel]) {
			continue
		}
		if delete(their, rel); now[rel].Hash.IsZero() {
			since[rel] = ""
		} else {
			their[rel], since[rel] = now[rel], now[rel].Hash.String()
		}
	}
	// sameNames can change the spelling of a path in each of its inputs. The
	// index and the incoming side still use their original names.
	var incoming string
	if len(since) > 0 {
		if incoming, err = commitFrom(root, repo, their, "Incoming files with edits during the pull", target); err != nil {
			return PullResult{}, err
		}
	}
	j, err := joinVersions(root, repo, maps.Clone(base), mine, their, plumbing.NewHash(pm.LocalHash), target, locked)
	if err != nil {
		return PullResult{}, err
	}
	changes, err := changesTo(now, j.files)
	if err != nil {
		return PullResult{}, err
	}

	res := PullResult{CommitHash: pm.RemoteHash, FastForwarded: !pm.Merged, AutoMerged: pm.Merged, Conflicts: slices.Clone(j.toDecide), Renumbered: j.renumbered}
	next := *pm
	next.Aside, next.Conflicts, next.Tables, next.Joined = nil, j.toDecide, j.tables, nil
	next.Plan, next.Chosen, next.Drafts, next.Incoming = "", "", nil, incoming
	next.WrittenPaths = touched
	next.Written, next.Resolved, next.Decided, next.Since = maps.Clone(pm.Written), nil, nil, since
	for _, rel := range allPaths(j.files) {
		is, l, r := j.files[rel].Hash, mine[rel].Hash, their[rel].Hash
		if l.IsZero() || r.IsZero() || is == l || is == r || j.base[rel].Hash == l || j.base[rel].Hash == r || j.conflicts[rel] != nil {
			continue
		}
		was, err := readBlob(repo, l)
		if err != nil {
			return PullResult{}, err
		}
		next.Joined = append(next.Joined, rel)
		res.Joined = append(res.Joined, Joined{rel, was})
	}
	for _, ch := range changes {
		if j.conflicts[ch.rel] != nil {
			continue
		}
		next.wrote(ch)
		if _, ok := since[ch.rel]; ok {
			delete(next.Written, ch.rel) // giving up keeps a copy of it
		}
	}
	if next.Work == "" {
		if next.Work, err = saveWork(root, repo, work, head.Hash()); err != nil {
			return PullResult{}, err
		}
	}
	idx := pullIndex{base: base, target: files}
	if pm.Plan == "" {
		idx.work = work
	} else if idx.previous, err = commitFiles(repo, plumbing.NewHash(pm.Plan)); err != nil {
		return PullResult{}, err
	}
	undo, err := next.begin(root, repo, wt, idx, changes)
	if err != nil {
		return PullResult{}, err
	}
	if len(j.toDecide) > 0 {
		res.CommitHash, res.FastForwarded, res.AutoMerged, res.Uncommitted = "", false, false, true
		return res, nil
	}
	refreshTables(root, repo, j.tables, changes)
	if err := next.arrive(root, repo, head, files, changes); err != nil {
		undo()
		return PullResult{}, err
	}
	return res, nil
}

// arrive moves the branch from head to pm.RemoteHash, a version with files, and
// ends the merge. The documents are as they shall be by then, and changes are
// what was just written to them.
func (pm *PendingMerge) arrive(root string, repo *git.Repository, head *plumbing.Reference, files map[string]object.TreeEntry, changes []fileChange) error {
	if err := pm.checkHead(repo); err != nil {
		return err
	}
	target := plumbing.NewHash(pm.RemoteHash)
	if head.Hash().String() != pm.LocalHash || !reachable(repo, root+"\x00to", []plumbing.Hash{target})[head.Hash()] {
		return ErrMergeHeadMoved
	}
	base, err := commitFiles(repo, head.Hash())
	if err != nil {
		return err
	}
	was, err := repo.Storer.Index()
	if err != nil {
		return err
	}
	listed, err := (pullIndex{base: base, previous: files, target: files}).files(was)
	if err != nil {
		return err
	}
	if err = indexFiles(repo, listed, changes); err == nil {
		if err = pm.checkHead(repo); err == nil {
			err = replaceRef(repo, head, plumbing.NewHashReference(head.Name(), target))
		}
	}
	if err != nil {
		_ = repo.Storer.SetIndex(was)
		return err
	}
	joined := readJoined(root)
	for _, rel := range pm.Joined {
		joined[rel] = files[rel].Hash.String()
	}
	_ = writeJoined(root, joined)
	// The branch has it all. A merge that cannot be forgotten now is forgotten
	// the next time it is read.
	_ = pm.end(root, repo)
	return nil
}

// FinishPull goes on with a pull that found changes which were not committed,
// once all of its conflicts are decided. After the merge of the commits, which
// gets the title, it merges the changes themselves, and that may ask again. In
// the end the changes are not committed, but are changes of the new version.
func FinishPull(root, title string, locked ...string) (PullResult, error) {
	if root == "" {
		return PullResult{}, errors.New("empty repository root")
	}
	defer lockRepo(root)()
	for tries := 1; ; tries++ {
		if err := unfinished(root); err != nil {
			return PullResult{}, err
		}
		repo, wt, err := openTree(root)
		if err != nil {
			return PullResult{}, err
		}
		pm, err := loadPendingMergeUnlocked(root)
		switch {
		case err != nil:
			return PullResult{}, err
		case pm == nil:
			return PullResult{AlreadyUpToDate: true}, nil
		case len(pm.Conflicts) > 0 || pm.Work == "":
			return PullResult{}, ErrUnresolvedConflicts
		}
		res, err := finishPull(root, repo, wt, pm, title, locked)
		if tries == 5 || !errors.Is(err, ErrDirtyWorktree) {
			return res, err
		}
	}
}

func finishPull(root string, repo *git.Repository, wt *git.Worktree, pm *PendingMerge, title string, locked []string) (PullResult, error) {
	if pm.Undone {
		return PullResult{}, ErrMergeHeadMoved
	}
	if err := pm.checkHead(repo); err != nil {
		return PullResult{}, err
	}
	head, err := repo.Head()
	if err != nil {
		return PullResult{}, err
	}
	if !pm.Uncommitted {
		return commitUnder(root, repo, wt, pm, head, title, locked)
	}
	now, err := workFiles(root, repo, wt)
	if err != nil {
		return PullResult{}, err
	}
	refreshTables(root, repo, pm.Tables, nil)
	renumbered, undo, err := numberDecided(root, repo, wt, pm, now, locked)
	if err != nil {
		return PullResult{}, err
	}
	files, err := commitFiles(repo, plumbing.NewHash(pm.RemoteHash))
	if err == nil {
		err = pm.arrive(root, repo, head, files, nil)
	}
	if err != nil {
		undo()
		return PullResult{}, err
	}
	return PullResult{CommitHash: pm.RemoteHash, FastForwarded: !pm.Merged, AutoMerged: pm.Merged, Renumbered: renumbered}, nil
}

// commitUnder commits the merge of the commits of both sides, the first step of
// a pull with changes, and goes on with the second. Only the documents that the
// merge is about are part of the commit, and what the user wrote in them since is
// not, as in the others. A database and its records stay together.
func commitUnder(root string, repo *git.Repository, wt *git.Worktree, pm *PendingMerge, head *plumbing.Reference, title string, locked []string) (PullResult, error) {
	files, err := commitFiles(repo, plumbing.NewHash(cmp.Or(pm.Chosen, pm.Plan)))
	if err != nil {
		return PullResult{}, err
	}
	var databases []string
	for rel := range files {
		if vault.IsDatabase(rel) {
			databases = append(databases, rel)
		}
	}
	if len(databases) > 0 || len(pm.Tables) > 0 {
		refreshTables(root, repo, pm.Tables, nil)
		now, err := workFiles(root, repo, wt)
		if err != nil {
			return PullResult{}, err
		}
		for _, rel := range slices.Concat(pm.WrittenPaths, pm.Resolved, pm.Tables) {
			if inTables(rel, databases) || slices.Contains(pm.Tables, rel) {
				if delete(files, rel); !now[rel].Hash.IsZero() {
					files[rel] = now[rel]
				}
			}
		}
	}
	renumbered, undo, err := numberDecided(root, repo, wt, pm, files, locked)
	if err != nil {
		return PullResult{}, err
	}
	res, err := func() (PullResult, error) {
		if title == "" {
			title = fmt.Sprintf("合并 %s", pm.RemoteBranch)
		}
		made, err := commitFrom(root, repo, files, title, head.Hash(), plumbing.NewHash(pm.RemoteHash))
		if err != nil {
			return PullResult{}, err
		}
		work, err := commitFiles(repo, plumbing.NewHash(pm.Work))
		if err != nil {
			return PullResult{}, err
		}
		now, err := workFiles(root, repo, wt)
		if err != nil {
			return PullResult{}, err
		}
		next := *pm
		next.RemoteHash, next.Uncommitted, next.Merged = made, true, true
		return joinWork(root, repo, wt, &next, work, now, locked)
	}()
	if err != nil {
		undo()
		return PullResult{}, err
	}
	forgetWork(root, repo, pm.RemoteHash, pm.Plan, pm.Chosen)
	res.Renumbered = append(renumbered, res.Renumbered...)
	return res, nil
}

// takeBack is AbortMerge for a pull that found changes which were not committed.
// It is only about documents that the merge has changed or asked about, and
// about those that another program has reset. The others keep what was written
// into them since.
func takeBack(root string, repo *git.Repository, wt *git.Worktree, pm *PendingMerge, keep func(rel string) error) error {
	var versions [3]map[string]object.TreeEntry
	for i, hash := range []string{pm.Work, pm.LocalHash, pm.RemoteHash} {
		files, err := commitFiles(repo, plumbing.NewHash(hash))
		if err != nil {
			return err
		}
		versions[i] = files
	}
	before, committed, theirs := versions[0], versions[1], versions[2]
	listed, err := repo.Storer.Index()
	if err != nil {
		return err
	}
	head, err := repo.Head()
	if err != nil {
		return err
	}
	idx := pullIndex{base: committed, previous: theirs}
	if pm.Plan != "" {
		if idx.previous, err = commitFiles(repo, plumbing.NewHash(pm.Plan)); err != nil {
			return err
		}
	}
	if idx.target, err = commitFiles(repo, head.Hash()); err != nil {
		return err
	}
	files, err := idx.files(listed)
	if err != nil {
		return err
	}
	about := map[string]bool{}
	for _, rel := range slices.Concat(pm.WrittenPaths, pm.Resolved, pm.Aside) {
		about[rel] = true
	}
	for _, cf := range pm.Conflicts {
		about[filepath.ToSlash(cf.Path)] = true
	}
	// A reset may also have reverted unrelated drafts. Leave newer edits to
	// those files alone, including deliberate deletions when no reset occurred.
	if pm.Undone {
		for _, rel := range allPaths(before, committed) {
			if !sameFileAs(before[rel], committed[rel]) && isCommitted(root, rel, committed[rel].Hash) {
				about[rel] = true
			}
		}
	}
	// Copies are for what can be found nowhere else.
	known := map[string][]plumbing.Hash{}
	for rel := range about {
		known[rel] = []plumbing.Hash{plumbing.NewHash(pm.Written[rel]), committed[rel].Hash}
	}
	var changes []fileChange
	var undo func()
	for tries := 1; ; tries++ {
		changes = nil
		for _, rel := range slices.Sorted(maps.Keys(about)) {
			to := before[rel]
			ch, err := changeOf(rel, object.TreeEntry{Mode: theirs[rel].Mode, Hash: plumbing.NewHash(pm.Written[rel])}, to)
			now := vault.Spelling(root, rel)
			switch {
			case err != nil:
			case to.Mode == filemode.Submodule || theirs[rel].Mode == filemode.Submodule || isIgnoredPath(rel): // nobody edits these here
			case now != rel: // no file has this name, only one whose name differs in case
				ch.from, ch.gone = object.TreeEntry{}, to.Hash.IsZero()
				if !about[now] {
					var old fileChange
					old, err = keptChange(root, repo, now, object.TreeEntry{}, heldOf(root, now, append(known[rel], known[now]...)), keep)
					known[now] = append(known[now], old.from.Hash)
					changes = append(changes, old)
				}
			default:
				ch, err = keptChange(root, repo, rel, to, heldOf(root, rel, known[rel]), keep)
				known[rel] = append(known[rel], ch.from.Hash)
			}
			if err != nil {
				return err
			}
			changes = append(changes, ch)
		}
		if undo, err = applyChanges(root, repo, wt, changes); err == nil {
			break
		}
		// What somebody wrote in between gets a copy as well.
		if tries == 5 || !errors.Is(err, ErrDirtyWorktree) {
			return err
		}
	}
	if err = pm.checkBranch(repo); err == nil {
		err = stillAt(repo, head.Name(), head)
	}
	if err == nil {
		err = indexFiles(repo, files, changes)
	}
	if err == nil {
		err = pm.end(root, repo)
	}
	if err != nil {
		_ = repo.Storer.SetIndex(listed)
		undo()
	}
	return err
}

// WrittenSince returns what the user wrote while the commits of both sides were
// merged and what no file holds any more: the changes that were merged next have
// a conflict there, or another program took the document back. AbortMerge finds
// no copy to keep of it.
func WrittenSince(root string) ([]Joined, error) {
	if root == "" {
		return nil, errors.New("empty repository root")
	}
	defer lockRepo(root)()
	pm, err := loadPendingMergeUnlocked(root)
	if err != nil || pm == nil || len(pm.Since) == 0 {
		return nil, err
	}
	repo, err := openRepo(root)
	if err != nil {
		return nil, err
	}
	before, err := commitFiles(repo, plumbing.NewHash(pm.Work))
	if err != nil {
		return nil, err
	}
	committed, err := commitFiles(repo, plumbing.NewHash(pm.LocalHash))
	if err != nil {
		return nil, err
	}
	var out []Joined
	for _, rel := range slices.Sorted(maps.Keys(pm.Since)) {
		hash := plumbing.NewHash(pm.Since[rel])
		if hash.IsZero() || hash == before[rel].Hash || hash == committed[rel].Hash {
			continue
		}
		f, err := readDisk(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return nil, err
		}
		if f.info != nil && !f.holds(before[rel].Hash) && !f.holds(committed[rel].Hash) {
			continue // it is in there, or the user has decided about it
		}
		was, err := readBlob(repo, hash)
		if errors.Is(err, plumbing.ErrObjectNotFound) {
			continue // Git throws away what no commit has after some weeks
		}
		if err != nil {
			return nil, err
		}
		out = append(out, Joined{rel, was})
	}
	return out, nil
}

// isCommitted reports whether the file rel is as the last commit has it, in which
// a zero hash stands for no such file.
func isCommitted(root, rel string, committed plumbing.Hash) bool {
	f, err := readDisk(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return false
	}
	if committed.IsZero() {
		return f.info == nil
	}
	return f.info != nil && f.holds(committed)
}

// heldOf returns which of these versions the file rel holds, or zero.
func heldOf(root, rel string, versions []plumbing.Hash) plumbing.Hash {
	f, err := readDisk(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil || f.info == nil {
		return plumbing.ZeroHash
	}
	for _, v := range versions {
		if !v.IsZero() && f.holds(v) {
			return v
		}
	}
	return plumbing.ZeroHash
}

func joinedPath(root string) string { return filepath.Join(gitDir(root), "arcmd-joined.json") }

// readJoined returns the documents with changes that a pull put together with
// those of the remote, and the hash that each had in the last commit then. It
// only says what was done, so nothing is lost when it cannot be read.
func readJoined(root string) map[string]string {
	joined := map[string]string{}
	if raw, err := os.ReadFile(joinedPath(root)); err == nil {
		_ = json.Unmarshal(raw, &joined)
	}
	if joined == nil { // the file says null
		joined = map[string]string{}
	}
	return joined
}

func writeJoined(root string, joined map[string]string) error {
	if len(joined) == 0 {
		if err := os.Remove(joinedPath(root)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	raw, err := json.Marshal(joined)
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(joinedPath(root), raw, 0o600)
}

// markJoined tells which of changes a pull has put together, until they are
// committed or gone. last is the version they are changes of.
func markJoined(root string, last *object.Tree, pm *PendingMerge, changes []FileChange) {
	joined := readJoined(root)
	left := map[string]string{}
	for i := range changes {
		ch := &changes[i]
		hash, ok := joined[ch.Path]
		if ok && entryOf(last, ch.Path).Hash.String() == hash {
			left[ch.Path], ch.Joined = hash, true
		}
		ch.Joined = ch.Joined || pm != nil && slices.Contains(pm.Joined, ch.Path)
	}
	if pm == nil && len(left) < len(joined) {
		_ = writeJoined(root, left)
	}
}

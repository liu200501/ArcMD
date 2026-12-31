package spacegit

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// ErrNothingToCommit is returned when CommitAll finds no staged or unstaged changes.
var ErrNothingToCommit = errors.New("nothing to commit")

// ErrUnresolvedConflicts is returned when attempting to commit while merge conflicts remain.
var ErrUnresolvedConflicts = errors.New("unresolved merge conflicts remain")

// ErrMergeHeadMoved is returned if HEAD moved away from PendingMerge.LocalHash before completing merge.
var ErrMergeHeadMoved = errors.New("HEAD moved since merge started; abort merge first")

// MergeBranchError identifies a merge that belongs to another local branch.
// The tip alone cannot distinguish two branches at the same commit.
type MergeBranchError struct{ Name string }

func (e *MergeBranchError) Error() string {
	return fmt.Sprintf("switch back to %q to resume the merge", e.Name)
}

func (e *MergeBranchError) Unwrap() error { return ErrBranchMoved }

func onBranch(repo *git.Repository, branch string) error {
	now, err := currentBranch(repo)
	if errors.Is(err, ErrDetached) || err == nil && now != branch {
		return &MergeBranchError{branch}
	}
	return err
}

func (pm *PendingMerge) checkBranch(repo *git.Repository) error {
	if pm.LocalBranch == "" { // Merges begun before the branch was recorded.
		return nil
	}
	return onBranch(repo, pm.LocalBranch)
}

// CheckBranch checks just HEAD before an editor writes a resolution. The
// repository may have switched branches since the last status refresh.
func (pm *PendingMerge) CheckBranch(root string) error {
	repo, err := openConfig(root)
	if err != nil {
		return err
	}
	return pm.checkBranch(repo)
}

// CommitAll stages all non-ignored working tree changes and creates a commit.
// If a PendingMerge exists with zero unresolved conflicts, it writes a two-parent
// merge commit and clears .git/arcmd-merge.json. Records whose numbers turn out
// to be the same in that merge get new ones, except for those in locked.
func CommitAll(root, title, body, authorName, authorEmail string, locked ...string) (CommitNode, error) {
	return CommitAllTitled(root, func(func() int) string { return title }, body, authorName, authorEmail, locked...)
}

// CommitAllTitled is CommitAll for a title that may tell how many files the
// commit changes. They are counted as the timeline counts them, which takes a
// file under another name for one, or are 0 when that is not possible.
func CommitAllTitled(root string, titled func(files func() int) string, body, authorName, authorEmail string, locked ...string) (CommitNode, error) {
	if root == "" {
		return CommitNode{}, errors.New("empty repository root")
	}
	unlock := lockRepo(root)
	defer unlock()

	if err := unfinished(root); err != nil {
		return CommitNode{}, err
	}
	repo, wt, err := openTree(root)
	if err != nil {
		return CommitNode{}, err
	}
	pm, err := loadPendingMergeUnlocked(root)
	if err != nil {
		return CommitNode{}, err
	}
	if pm != nil && (len(pm.Conflicts) > 0 || pm.Work != "") {
		return CommitNode{}, ErrUnresolvedConflicts // see FinishPull
	}
	head, err := repo.Head()
	if err != nil && !errors.Is(err, plumbing.ErrReferenceNotFound) {
		return CommitNode{}, err
	}
	if pm != nil {
		// Another program may have committed meanwhile, on top of what the
		// merge began with.
		if head == nil || countBeyond(repo, plumbing.NewHash(pm.LocalHash), reachable(repo, root+"\x00head", []plumbing.Hash{head.Hash()})) > 0 {
			return CommitNode{}, ErrMergeHeadMoved
		}
		refreshTables(root, repo, pm.Tables, nil)
	}

	if err := stageAll(root, repo, wt); err != nil {
		return CommitNode{}, err
	}
	var renumbered []database.Renumbered
	undo := func() {}
	if pm != nil {
		files, err := listedFiles(repo)
		if err != nil {
			return CommitNode{}, err
		}
		if renumbered, undo, err = numberDecided(root, repo, wt, pm, files, locked); err != nil {
			return CommitNode{}, err
		}
	}

	title := strings.TrimSpace(titled(func() int { return stagedFiles(repo, head) }))
	if title == "" {
		if pm != nil {
			title = fmt.Sprintf("合并 %s", pm.RemoteBranch)
		} else {
			title = "更新文档"
		}
	}
	msg := title
	if b := strings.TrimSpace(body); b != "" {
		msg = title + "\n\n" + b
	}

	defName, defEmail := Author(root)
	if strings.TrimSpace(authorName) == "" {
		authorName = defName
	}
	if strings.TrimSpace(authorEmail) == "" {
		authorEmail = defEmail
	}
	now := time.Now()
	sig := &object.Signature{Name: authorName, Email: authorEmail, When: now}

	var before []plumbing.Hash
	if head != nil {
		before = append(before, head.Hash())
	}
	if pm != nil {
		before = append(before, plumbing.NewHash(pm.RemoteHash))
	}
	hash, err := writeCommit(repo, msg, sig, before)
	if err != nil {
		undo()
		return CommitNode{}, err
	}
	if pm != nil {
		_ = savePendingMerge(root, nil)
	}
	var parents []string
	for _, p := range before {
		parents = append(parents, p.String())
	}

	h := hash.String()
	short := h
	if len(short) > 7 {
		short = short[:7]
	}
	return CommitNode{
		Hash:       h,
		ShortHash:  short,
		Title:      title,
		Body:       strings.TrimSpace(body),
		Author:     authorName,
		When:       now,
		Parents:    parents,
		IsHead:     true,
		Reachable:  true,
		IsMerge:    len(parents) > 1,
		Renumbered: renumbered,
	}, nil
}

// stagedFiles counts the files that a commit of the index on top of head
// changes.
func stagedFiles(repo *git.Repository, head *plumbing.Reference) int {
	if head == nil {
		return 0
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return 0
	}
	hash, err := buildTreeFromIndex(repo.Storer, idx.Entries)
	if err != nil {
		return 0
	}
	now, err := repo.TreeObject(hash)
	if err != nil {
		return 0
	}
	last, err := repo.CommitObject(head.Hash())
	if err != nil {
		return 0
	}
	before, err := last.Tree()
	if err != nil {
		return 0
	}
	changes, err := before.Diff(now)
	if err != nil {
		return 0
	}
	n := 0
	for _, ch := range changes {
		if !isIgnoredPath(filepath.ToSlash(cmp.Or(ch.To.Name, ch.From.Name))) {
			n++
		}
	}
	return n
}

// writeCommit builds a commit object from the current index tree and updates the
// active branch (or detached HEAD) reference to point at it. Unless it is a
// merge it has to change something.
func writeCommit(repo *git.Repository, message string, sig *object.Signature, parents []plumbing.Hash) (plumbing.Hash, error) {
	commitHash, err := commitIndex(repo, message, sig, parents)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	headRef, err := repo.Reference(plumbing.HEAD, false)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	targetName := plumbing.HEAD
	if headRef.Type() == plumbing.SymbolicReference {
		targetName = headRef.Target()
	}
	var was *plumbing.Reference
	if len(parents) > 0 {
		was = plumbing.NewHashReference(targetName, parents[0])
	}
	if err := replaceRef(repo, was, plumbing.NewHashReference(targetName, commitHash)); err != nil {
		return plumbing.ZeroHash, err
	}
	return commitHash, nil
}

// commitIndex builds the commit alone. Nothing leads to it yet.
func commitIndex(repo *git.Repository, message string, sig *object.Signature, parents []plumbing.Hash) (plumbing.Hash, error) {
	idx, err := repo.Storer.Index()
	if err != nil {
		return plumbing.ZeroHash, err
	}
	treeHash, err := buildTreeFromIndex(repo.Storer, idx.Entries)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	switch len(parents) {
	case 0:
		if len(idx.Entries) == 0 {
			return plumbing.ZeroHash, ErrNothingToCommit
		}
	case 1:
		if before, err := repo.CommitObject(parents[0]); err != nil {
			return plumbing.ZeroHash, err
		} else if before.TreeHash == treeHash {
			return plumbing.ZeroHash, ErrNothingToCommit
		}
	}
	return commitTree(repo, treeHash, message, sig, parents)
}

func commitTree(repo *git.Repository, treeHash plumbing.Hash, message string, sig *object.Signature, parents []plumbing.Hash) (plumbing.Hash, error) {
	// These end a name in a commit.
	plain := strings.NewReplacer("<", "", ">", "", "\n", "")
	by := object.Signature{Name: plain.Replace(sig.Name), Email: plain.Replace(sig.Email), When: sig.When}
	commit := &object.Commit{
		Author:       by,
		Committer:    by,
		Message:      message,
		TreeHash:     treeHash,
		ParentHashes: parents,
	}
	obj := repo.Storer.NewEncodedObject()
	if err := commit.Encode(obj); err != nil {
		return plumbing.ZeroHash, err
	}
	return repo.Storer.SetEncodedObject(obj)
}

// MarkConflictResolved removes rel from .git/arcmd-merge.json and returns the
// remaining unresolved conflicts slice directly to avoid UI reload races.
func MarkConflictResolved(root, rel string) ([]MergeConflict, error) {
	if root == "" {
		return nil, errors.New("empty repository root")
	}
	unlock := lockRepo(root)
	defer unlock()
	return markConflictResolvedUnlocked(root, rel)
}

func markConflictResolvedUnlocked(root, rel string) ([]MergeConflict, error) {
	pm, err := loadPendingMergeUnlocked(root)
	if err != nil {
		return nil, err
	}
	switch {
	case pm == nil:
		return nil, nil
	case pm.Undone: // what the file holds is not what the user was asked about
		return nil, ErrMergeHeadMoved
	}
	return pm.decide(root, vault.Spelling(root, filepath.ToSlash(rel)), nil)
}

// decide takes rel off the conflicts and returns those that are left.
func (pm *PendingMerge) decide(root, rel string, chosen *object.TreeEntry) ([]MergeConflict, error) {
	left := slices.DeleteFunc(slices.Clone(pm.Conflicts), func(cf MergeConflict) bool { return filepath.ToSlash(cf.Path) == rel })
	if len(left) < len(pm.Conflicts) {
		pm.Resolved = append(pm.Resolved, rel)
		repo, err := openRepo(root)
		if err != nil {
			return nil, err
		}
		before, err := commitEntry(repo, pm.LocalHash, rel)
		if err != nil {
			return nil, err
		}
		if !isCommitted(root, rel, before.Hash) {
			pm.Decided = append(pm.Decided, rel)
		}
		if pm.Plan != "" {
			cf := pm.conflictAt(rel)
			pm.Conflicts = left
			return slices.Clone(left), pm.saveChoice(root, repo, cf, chosen)
		}
	}
	pm.Conflicts = left
	return slices.Clone(left), savePendingMerge(root, pm)
}

func (pm *PendingMerge) conflictAt(rel string) MergeConflict {
	for _, cf := range pm.Conflicts {
		if filepath.ToSlash(cf.Path) == rel {
			return cf
		}
	}
	return MergeConflict{Path: rel}
}

// saveChoice freezes the chosen bytes and mode, or the deletion, before the
// user can edit another file. The private commit is never a parent of the
// public merge. Keep the old one until its replacement is durable.
func (pm *PendingMerge) saveChoice(root string, repo *git.Repository, cf MergeConflict, chosen *object.TreeEntry) error {
	rel := filepath.ToSlash(cf.Path)
	files, err := commitFiles(repo, plumbing.NewHash(cmp.Or(pm.Chosen, pm.Plan)))
	if err != nil {
		return err
	}
	old := cmp.Or(cf.LocalPath, rel)
	var entry object.TreeEntry
	if chosen != nil {
		entry = *chosen
	} else {
		dst, err := resolveRepoPath(root, rel)
		if err != nil {
			return err
		}
		f, err := readDisk(dst)
		if err != nil {
			return err
		}
		if f.info != nil {
			if entry, err = f.store(repo, files[old], tellsModes(repo)); err != nil {
				return err
			}
		}
	}
	delete(files, old)
	if !entry.Hash.IsZero() {
		files[rel] = entry
	}
	hash, err := commitFrom(root, repo, files, "Conflict decisions during a pull", plumbing.NewHash(pm.Plan))
	if err != nil {
		return err
	}
	made, err := keepWork(repo, hash)
	if err != nil {
		return err
	}
	previous := pm.Chosen
	pm.Chosen = hash
	if err := savePendingMerge(root, pm); err != nil {
		if made {
			forgetWork(root, repo, hash)
		}
		return err
	}
	if previous != hash {
		forgetWork(root, repo, previous)
	}
	return nil
}

// commitEntry distinguishes a deletion from an unreadable tree. Treating the
// latter as a deletion could remove the local file on a whole-file decision.
func commitEntry(repo *git.Repository, hash, rel string) (object.TreeEntry, error) {
	commit, err := repo.CommitObject(plumbing.NewHash(hash))
	if err != nil {
		return object.TreeEntry{}, err
	}
	tree, err := commit.Tree()
	if err != nil {
		return object.TreeEntry{}, err
	}
	e, err := tree.FindEntry(rel)
	if errors.Is(err, object.ErrEntryNotFound) || errors.Is(err, object.ErrDirectoryNotFound) {
		return object.TreeEntry{}, nil
	}
	if err != nil {
		return object.TreeEntry{}, err
	}
	if !e.Mode.IsFile() {
		return object.TreeEntry{}, &InTheWayError{rel, IsFolder}
	}
	return *e, nil
}

// incomingEntry is shared by the whole-file preview and the decision. During
// the second step the incoming version may include edits made in the first.
func (pm *PendingMerge) incomingEntry(repo *git.Repository, cf MergeConflict) (object.TreeEntry, error) {
	rel := cmp.Or(cf.RemotePath, filepath.ToSlash(cf.Path))
	e, err := commitEntry(repo, cmp.Or(pm.Incoming, pm.RemoteHash), rel)
	if err != nil {
		return object.TreeEntry{}, err
	}
	// Older pending merges saved the blob but not a complete incoming tree.
	if hash, ok := pm.Since[rel]; ok && pm.Incoming == "" {
		if hash == "" {
			return object.TreeEntry{}, nil
		}
		e.Hash, e.Mode = plumbing.NewHash(hash), cmp.Or(e.Mode, filemode.Regular)
	}
	return e, nil
}

// IncomingEdited reports whether the incoming side includes a local edit
// made during the merge of the commits. Only a private backup has that edit.
func (pm *PendingMerge) IncomingEdited(rel string) bool {
	if len(pm.Since) == 0 {
		return false
	}
	rel = filepath.ToSlash(rel)
	_, edited := pm.Since[cmp.Or(pm.conflictAt(rel).RemotePath, rel)]
	return edited
}

// IncomingFile reads the other side of a pending whole-file decision.
func (pm *PendingMerge) IncomingFile(root, rel string) ([]byte, bool, error) {
	repo, err := openRepo(root)
	if err != nil {
		return nil, false, err
	}
	e, err := pm.incomingEntry(repo, pm.conflictAt(filepath.ToSlash(rel)))
	if err != nil || e.Hash.IsZero() {
		return nil, false, err
	}
	data, err := readBlob(repo, e.Hash)
	return data, true, err
}

// ResolveBinaryConflict takes one side of a file whose sides cannot be merged
// and marks the conflict resolved. The local side is what the file holds by
// now. What was changed in it since the last commit goes to keep before the
// remote side replaces it.
func ResolveBinaryConflict(root, rel string, chooseRemote bool, keep func(rel string) error) ([]MergeConflict, error) {
	if root == "" {
		return nil, errors.New("empty repository root")
	}
	unlock := lockRepo(root)
	defer unlock()

	pm, err := loadPendingMergeUnlocked(root)
	if err != nil {
		return nil, err
	}
	switch {
	case pm == nil:
		return nil, nil
	case pm.Undone:
		return nil, ErrMergeHeadMoved
	}
	rel = vault.Spelling(root, filepath.ToSlash(rel))
	var chosen *object.TreeEntry
	if chooseRemote {
		repo, err := openRepo(root)
		if err != nil {
			return nil, err
		}
		cf := pm.conflictAt(rel)
		var local object.TreeEntry
		if !pm.Uncommitted { // else no commit has the local side
			if local, err = commitEntry(repo, pm.LocalHash, cmp.Or(cf.LocalPath, rel)); err != nil {
				return nil, err
			}
		}
		remote, err := pm.incomingEntry(repo, cf)
		if err != nil {
			return nil, err
		}
		ch, err := replaceKept(root, repo, rel, remote, local.Hash, keep)
		if err != nil {
			return nil, err
		}
		if pm.Work == "" {
			if err := indexChanges(repo, []fileChange{ch}); err != nil {
				return nil, err
			}
		}
		chosen = &ch.to
		pm.wrote(ch)
		if pm.IncomingEdited(rel) {
			// This version includes a user's edit. Giving up must keep a
			// copy before dropping the private incoming commit.
			delete(pm.Written, rel)
		}
	}
	return pm.decide(root, rel, chosen)
}

// wrote remembers what the merge made of a file.
func (pm *PendingMerge) wrote(ch fileChange) {
	pm.WrittenPaths = append(pm.WrittenPaths, ch.rel)
	if ch.to.Hash.IsZero() {
		delete(pm.Written, ch.rel)
	} else {
		if pm.Written == nil {
			pm.Written = map[string]string{}
		}
		pm.Written[ch.rel] = ch.to.Hash.String()
	}
}

// AbortMerge takes the documents back to what they were before the pull, the
// last commit and the changes that were not committed, and forgets the merge.
// What was written into them since goes to keep first. New documents stay. It
// does all of it or nothing: with a part of the documents back, the merge could
// still be committed, and would then undo what the remote has in them.
func AbortMerge(root string, keep func(rel string) error) error {
	if root == "" {
		return errors.New("empty repository root")
	}
	unlock := lockRepo(root)
	defer unlock()

	pm, err := loadPendingMergeUnlocked(root)
	if err != nil {
		return err
	}
	if pm == nil {
		return nil
	}
	repo, wt, err := openTree(root)
	if err != nil {
		return err
	}
	if pm.Work != "" {
		return takeBack(root, repo, wt, pm, keep)
	}
	head, err := repo.Head()
	if err != nil {
		return err
	}
	before, err := commitFiles(repo, head.Hash())
	if err != nil {
		return err
	}
	listed, err := repo.Storer.Index()
	if err != nil {
		return err
	}
	modes := map[string]filemode.FileMode{}
	for _, e := range listed.Entries {
		modes[e.Name] = e.Mode
	}
	known := map[string]plumbing.Hash{}
	for rel, hash := range pm.Written {
		known[rel] = plumbing.NewHash(hash)
	}
	// touched tells whether giving the merge up is about the file rel.
	touched := func(rel string) bool {
		_, had := before[rel]
		return slices.Contains(pm.WrittenPaths, rel) || !isIgnoredPath(rel) && (had || slices.Contains(pm.Resolved, rel))
	}
	var changes []fileChange
	var undo func()
	for tries := 1; ; tries++ {
		st, err := workingStatus(root, repo, wt)
		if err != nil {
			return err
		}
		changes = nil
		for rel, s := range st {
			to := before[rel]
			if s.Worktree == git.Unmodified && s.Staging == git.Unmodified || to.Mode == filemode.Submodule || !touched(rel) {
				continue
			}
			ch, err := changeOf(rel, object.TreeEntry{Mode: modes[rel], Hash: known[rel]}, to)
			switch {
			case modes[rel] == filemode.Submodule:
			case s.Worktree == git.Deleted, s.Worktree == git.Unmodified && s.Staging == git.Deleted:
				// The name may still lead to a file, one whose name differs in
				// case. That one is a change of its own, also when it has that
				// name from the user.
				ch.from, ch.gone = object.TreeEntry{}, to.Hash.IsZero()
				if now := vault.Spelling(root, rel); now != rel && !touched(now) {
					var old fileChange
					old, err = keptChange(root, repo, now, object.TreeEntry{}, cmp.Or(known[now], known[rel], to.Hash), keep)
					known[now] = old.from.Hash
					changes = append(changes, old)
				}
			case !isIgnoredPath(rel):
				ch, err = keptChange(root, repo, rel, to, known[rel], keep)
				known[rel] = ch.from.Hash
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
	// Only the index is reset. go-git would write the branch as well, over a
	// commit that another program makes at the same time.
	if head, err = repo.Head(); err == nil {
		err = indexVersion(repo, head.Hash())
	}
	if err == nil {
		err = indexChanges(repo, changes)
	}
	if err == nil {
		err = savePendingMerge(root, nil)
	}
	if err != nil {
		_ = repo.Storer.SetIndex(listed)
		undo()
	}
	return err
}

// Unlist has Git know nothing of a file that no commit has, before the caller
// takes the file away. One that was committed meanwhile stays, and the answer
// is ErrBranchMoved.
func Unlist(root, rel string) error {
	if root == "" {
		return errors.New("empty repository root")
	}
	defer lockRepo(root)()
	if _, err := resolveRepoPath(root, rel); err != nil {
		return err
	}
	repo, err := openRepo(root)
	if err != nil {
		return err
	}
	head, err := lastTree(repo)
	if err != nil {
		return err
	}
	rel = filepath.ToSlash(rel)
	if !entryOf(head, rel).Hash.IsZero() {
		return ErrBranchMoved
	}
	idx, err := repo.Storer.Index()
	if err != nil || !slices.ContainsFunc(idx.Entries, func(e *index.Entry) bool { return e.Name == rel }) {
		return err
	}
	return indexChanges(repo, []fileChange{{rel: rel}})
}

// DiscardFile reverts rel in the working tree (and index) back to HEAD, or
// deletes rel if it is untracked / newly added since HEAD. was is what the
// caller has a copy of, nil for no file: a file that holds something else by
// now is left alone, and the answer is ErrDirtyWorktree. So it is with undo,
// which puts back what was there.
func DiscardFile(root, rel string, was []byte) (undo func() error, err error) {
	if root == "" {
		return nil, errors.New("empty repository root")
	}
	unlock := lockRepo(root)
	defer unlock()

	dst, err := resolveRepoPath(root, rel)
	if err != nil {
		return nil, err
	}
	repo, err := openRepo(root)
	if err != nil {
		return nil, err
	}
	if err := filtersHere(root, repo); err != nil {
		return nil, err
	}
	var head map[string]object.TreeEntry
	ref, err := repo.Head()
	if err == nil {
		head, err = commitFiles(repo, ref.Hash())
	}
	if err != nil && !errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, err
	}
	rel = filepath.ToSlash(rel)
	ch, err := changeOf(rel, object.TreeEntry{Mode: head[rel].Mode}, head[rel])
	if err != nil {
		return nil, err
	}
	if was != nil {
		if ch.from.Hash, err = writeBlob(repo, was); err != nil {
			return nil, err
		}
		if info, err := os.Lstat(dst); err == nil {
			ch.from.Mode, _ = filemode.NewFromOSFileMode(info.Mode())
		}
	}
	if err := ch.apply(root, repo); err != nil {
		return nil, err
	}
	back := fileChange{rel: rel, from: ch.to, to: ch.from}
	if err := indexChanges(repo, []fileChange{ch}); err != nil {
		_ = back.apply(root, repo)
		return nil, err
	}
	return func() error {
		defer lockRepo(root)()
		repo, err := openRepo(root)
		if err != nil {
			return err
		}
		return back.apply(root, repo)
	}, nil
}

// ReadFile returns what a file at path holds for Git. Of a link that is where
// it leads.
func ReadFile(path string) ([]byte, error) {
	f, err := readDisk(path)
	if err == nil && f.info == nil {
		err = os.ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	return f.data, nil
}

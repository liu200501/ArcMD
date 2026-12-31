package spacegit

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/merge"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// FileStatus classifies a working tree or commit file change.
type FileStatus uint8

const (
	StatusModified FileStatus = iota
	StatusAdded
	StatusDeleted
	StatusUntracked
	StatusConflicted
)

func (s FileStatus) String() string {
	switch s {
	case StatusAdded:
		return "A"
	case StatusDeleted:
		return "D"
	case StatusUntracked:
		return "?"
	case StatusConflicted:
		return "!"
	default:
		return "M"
	}
}

// FileChange holds one changed path and its line diff counts.
type FileChange struct {
	Path    string
	Status  FileStatus
	Added   int
	Removed int
	Binary  bool
	// Joined says that a pull has put changes of the remote into the document
	// since the last commit of it.
	Joined bool
}

// ConflictSnippet is a compact single-hunk preview of conflicting lines
// between the remote commit and local working branch.
type ConflictSnippet struct {
	Line       int    `json:"line"`
	LocalLine  string `json:"localLine"`
	RemoteLine string `json:"remoteLine"`
}

// MergeConflict stores one unresolved three-way merge conflict produced by Pull.
type MergeConflict struct {
	Path string `json:"path"`
	// RemotePath is what the remote calls the file, and LocalPath what the
	// last commit does, if that differs in case.
	RemotePath   string            `json:"remotePath,omitempty"`
	LocalPath    string            `json:"localPath,omitempty"`
	Binary       bool              `json:"binary,omitempty"`
	LocalExists  bool              `json:"localExists,omitempty"`
	RemoteExists bool              `json:"remoteExists,omitempty"`
	BaseText     string            `json:"baseText,omitempty"`
	LocalText    string            `json:"localText,omitempty"`
	RemoteText   string            `json:"remoteText,omitempty"`
	Snippets     []ConflictSnippet `json:"snippets,omitempty"`
}

// PendingMerge persists an in-progress merge initiated by Pull.
type PendingMerge struct {
	LocalBranch  string   `json:"localBranch,omitempty"`
	LocalHash    string   `json:"localHash"`
	RemoteHash   string   `json:"remoteHash"`
	RemoteBranch string   `json:"remoteBranch"`
	RemoteAuthor string   `json:"remoteAuthor,omitempty"`
	WrittenPaths []string `json:"writtenPaths,omitempty"`
	// Written holds the hash of what the merge wrote to each path, which
	// tells later edits apart (AbortMerge).
	Written   map[string]string `json:"written,omitempty"`
	Conflicts []MergeConflict   `json:"conflicts"`
	// Resolved are the files that were among Conflicts. Decided are those of
	// them that did not become what the last commit has.
	Resolved []string `json:"resolved,omitempty"`
	Decided  []string `json:"decided,omitempty"`
	// Tables are the databases both sides changed. Their tables are written
	// anew from the records when the merge is committed.
	Tables []string `json:"tables,omitempty"`

	// Work is set for a pull that found changes which were not committed: a
	// commit of the documents as they were, to which only a reference of ArcMD
	// leads. Such a merge ends with FinishPull and has up to two steps. The
	// first merges the commits of both sides, as without such changes. Documents
	// that it is about hold committed versions meanwhile, and those of them that
	// had changes are in Aside.
	Work  string   `json:"work,omitempty"`
	Aside []string `json:"aside,omitempty"`
	// Plan is the merge of the two commits before any decisions. Chosen is
	// that same tree with each decision as it was made. Neither changes when
	// another Git program stages a file or the user edits it again.
	Plan   string `json:"plan,omitempty"`
	Chosen string `json:"chosen,omitempty"`
	// Drafts are the original changes left on disk during the first step.
	// They may be the only indication that another program reset the files.
	Drafts []string `json:"drafts,omitempty"`
	// Uncommitted tells the second step, which merges the changes themselves with
	// RemoteHash: the end of the remote's branch, or a merge of the commits when
	// Merged is set. The branch goes there once all is decided.
	Uncommitted bool `json:"uncommitted,omitempty"`
	Merged      bool `json:"merged,omitempty"`
	// Joined are documents with changes that were put together with those of the
	// remote without asking.
	Joined []string `json:"joined,omitempty"`
	// Since holds what the user wrote in documents of the merge of the commits
	// before the second step began: the hash of each (WrittenSince).
	Since map[string]string `json:"since,omitempty"`
	// Incoming is the second step's incoming version when it includes edits
	// made during the first. RemoteHash remains the target of the branch.
	Incoming string `json:"incoming,omitempty"`
	// Partly is set while the documents are being written, and stays when ArcMD
	// ended before it was done.
	Partly bool `json:"partly,omitempty"`
	// Undone says that another program took back what the merge wrote, or that it
	// was written partly. Such a merge can only be given up, which brings back the
	// changes in Work.
	Undone bool `json:"-"`
}

// BranchInfo describes a local branch.
type BranchInfo struct {
	Name      string
	Hash      string
	IsCurrent bool
}

// RepoSnapshot captures the current repository status for UI display.
type RepoSnapshot struct {
	IsRepo       bool
	HasHead      bool
	Detached     bool
	Branch       string
	HeadHash     string
	RemoteName   string
	RemoteURL    string
	TotalAdded   int
	TotalRemoved int
	Changes      []FileChange
	// Aside are the changes of the documents in PendingMerge.Aside.
	Aside        []FileChange
	PendingMerge *PendingMerge
	Branches     []BranchInfo
}

func pendingMergePath(root string) string {
	return filepath.Join(gitDir(root), "arcmd-merge.json")
}

// LoadPendingMerge reads .git/arcmd-merge.json if present.
func LoadPendingMerge(root string) (*PendingMerge, error) {
	if root == "" {
		return nil, nil
	}
	unlock := lockRepo(root)
	defer unlock()
	return loadPendingMergeUnlocked(root)
}

func loadPendingMergeUnlocked(root string) (*PendingMerge, error) {
	raw, err := os.ReadFile(pendingMergePath(root))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var pm PendingMerge
	if err := json.Unmarshal(raw, &pm); err != nil {
		return nil, fmt.Errorf("%s: %w", pendingMergePath(root), err)
	}
	// Another program may have brought what was pulled into the branch.
	repo, err := openRepo(root)
	if err != nil {
		return nil, err
	}
	if err := pm.checkBranch(repo); err != nil {
		return nil, err
	}
	if head, err := repo.Head(); err == nil && (pm.Work == "" || pm.Uncommitted && len(pm.Conflicts) == 0) &&
		reachable(repo, root+"\x00head", []plumbing.Hash{head.Hash()})[plumbing.NewHash(pm.RemoteHash)] {
		return nil, pm.end(root, repo)
	}
	if pm.Undone, err = pm.undone(root, repo); err != nil {
		return nil, err
	} else if pm.Undone && pm.Work == "" {
		return nil, savePendingMerge(root, nil)
	}
	// Older first steps have no record of what went into the index or which
	// version the user selected. Only the pre-pull backup is reliable.
	pm.Undone = pm.Undone || pm.Partly || pm.Work != "" && !pm.Uncommitted && pm.Plan == ""
	// The user may have given a file that waits a name that differs in case. On
	// many disks it is still the same file.
	for i := range pm.Conflicts {
		cf := &pm.Conflicts[i]
		if is := vault.Spelling(root, cf.Path); is != cf.Path {
			cf.Path, cf.RemotePath, cf.LocalPath = is, cmp.Or(cf.RemotePath, cf.Path), cmp.Or(cf.LocalPath, cf.Path)
		}
	}
	return &pm, nil
}

// undone reports whether another program took the documents back to the last
// commit, as git reset and git stash do, which know nothing of the merge. A
// commit would still be one of both sides, and undo what the other one changed,
// and in the second step the changes of the user are gone from the documents.
func (pm *PendingMerge) undone(root string, repo *git.Repository) (bool, error) {
	treeOf := func(hash string) (*object.Tree, error) {
		c, err := repo.CommitObject(plumbing.NewHash(hash))
		if err != nil {
			return nil, err
		}
		return c.Tree()
	}
	before, err := treeOf(pm.LocalHash)
	if err != nil {
		return false, err
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return false, err
	}
	listed := map[string]plumbing.Hash{}
	for _, e := range idx.Entries {
		listed[e.Name] = e.Hash
	}
	back := func(rel string) bool {
		f, err := readDisk(filepath.Join(root, filepath.FromSlash(rel)))
		return err == nil && f.holds(entryOf(before, rel).Hash)
	}

	// The index lists what the merge brings, which only a reset changes. The user
	// may have written into some of the documents since.
	about, brings := pm.WrittenPaths, func(rel string) plumbing.Hash { return plumbing.NewHash(pm.Written[rel]) }
	if pm.Uncommitted {
		theirs, err := treeOf(pm.RemoteHash)
		if err != nil {
			return false, err
		}
		brings = func(rel string) plumbing.Hash { return entryOf(theirs, rel).Hash }
		about = slices.Concat(about, pm.Resolved)
		for _, cf := range pm.Conflicts {
			about = append(about, cmp.Or(cf.LocalPath, filepath.ToSlash(cf.Path)))
		}
	}
	reset, undone := false, false
	for _, rel := range about {
		was := entryOf(before, rel).Hash
		if was == brings(rel) {
			continue
		}
		if listed[rel] != was {
			return false, nil
		}
		reset, undone = true, undone || back(rel)
	}
	if undone || pm.Uncommitted {
		return undone, nil
	}
	// Everything had to be decided, and the index does not tell about that.
	// A reset before the first decision may only show in an unrelated draft.
	if !reset && len(pm.Decided) > 0 && !slices.ContainsFunc(pm.Decided, func(rel string) bool { return !back(rel) }) {
		return true, nil
	}
	if len(pm.Drafts) > 0 {
		modes := tellsModes(repo)
		for _, rel := range pm.Drafts {
			was := entryOf(before, rel)
			if listed[rel] != was.Hash {
				continue
			}
			f, err := readDisk(filepath.Join(root, filepath.FromSlash(rel)))
			if err == nil && f.info != nil && f.is(was, modes) && vault.Spelling(root, rel) == rel {
				return true, nil
			}
		}
	}
	return false, nil
}

func savePendingMerge(root string, pm *PendingMerge) error {
	p := pendingMergePath(root)
	if pm == nil {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	out, err := json.MarshalIndent(pm, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(p, out, 0o600)
}

// Status scans root and returns a complete snapshot of branches, diffs and
// any pending merge conflicts.
func Status(root string) (RepoSnapshot, error) {
	if !IsRepo(root) {
		return RepoSnapshot{IsRepo: false}, nil
	}
	unlock := lockRepo(root)
	defer unlock()
	_ = tellDisk(root, false) // ArcMD did not do so at first
	repo, wt, err := openTree(root)
	if err != nil {
		return RepoSnapshot{}, err
	}
	snap := RepoSnapshot{IsRepo: true}

	if name := remoteName(repo); name != "" {
		if r, err := findRemote(repo, name); err == nil {
			snap.RemoteName, snap.RemoteURL = name, r.Config().URLs[0]
		}
	}

	var headTree *object.Tree
	if head, err := repo.Head(); err == nil && head != nil {
		snap.HasHead = true
		snap.HeadHash = head.Hash().String()
		if head.Name().IsBranch() {
			snap.Branch = head.Name().Short()
		} else {
			snap.Detached = true
			snap.Branch = snap.HeadHash[:min(7, len(snap.HeadHash))]
		}
		if c, err := repo.CommitObject(head.Hash()); err == nil {
			headTree, _ = c.Tree()
		}
	} else if snap.Branch, err = currentBranch(repo); err != nil {
		return snap, err
	}

	if branches, err := listBranchesFromRepo(repo, snap.Branch, snap.Detached); err == nil {
		snap.Branches = branches
	}

	if snap.PendingMerge, err = loadPendingMergeUnlocked(root); err != nil {
		return snap, err
	}

	conflictSet := make(map[string]bool)
	if snap.PendingMerge != nil {
		for _, cf := range snap.PendingMerge.Conflicts {
			conflictSet[filepath.ToSlash(cf.Path)] = true
		}
	}

	pm := snap.PendingMerge
	if pm != nil && pm.Uncommitted {
		// The version to come is what the changes are changes of.
		if c, err := repo.CommitObject(plumbing.NewHash(pm.RemoteHash)); err == nil {
			headTree, _ = c.Tree()
		}
	}
	st, err := workingStatus(root, repo, wt)
	if errors.Is(err, ErrFilters) {
		return RepoSnapshot{}, err
	}
	if err != nil {
		return snap, err
	}
	modes := tellsModes(repo)

	var changes []FileChange
	seen := make(map[string]bool)
	for rawPath, fs := range st {
		rel := filepath.ToSlash(rawPath)
		if isIgnoredPath(rel) {
			continue
		}
		if pm != nil && pm.Uncommitted && fs.Worktree != git.Untracked {
			fs.Staging = git.Unmodified // that is how the index differs from the last commit
		}
		if !conflictSet[rel] && asCommitted(root, headTree, rel, fs, modes) {
			continue
		}
		seen[rel] = true
		changes = append(changes, classifyAndDiffWorking(root, headTree, rel, fs, conflictSet[rel]))
	}
	// Ensure any unresolved conflict file appears even if working tree matches HEAD.
	for rel := range conflictSet {
		if !seen[rel] && !isIgnoredPath(rel) {
			changes = append(changes, FileChange{Path: rel, Status: StatusConflicted})
		}
	}

	sort.Slice(changes, func(i, j int) bool {
		if changes[i].Status == StatusConflicted && changes[j].Status != StatusConflicted {
			return true
		}
		if changes[i].Status != StatusConflicted && changes[j].Status == StatusConflicted {
			return false
		}
		return changes[i].Path < changes[j].Path
	})

	if pm != nil && pm.Work != "" && (!pm.Uncommitted || pm.Undone) {
		if work, err := repo.CommitObject(plumbing.NewHash(pm.Work)); err == nil {
			if pm.Undone {
				pm.Aside = nil // none of them has its changes for sure
			}
			for _, ch := range computeCommitStats(work).files {
				if pm.Undone {
					pm.Aside = append(pm.Aside, ch.Path)
				}
				if slices.Contains(pm.Aside, ch.Path) {
					snap.Aside = append(snap.Aside, ch)
				}
			}
		}
	}
	markJoined(root, headTree, pm, changes)
	for _, ch := range changes {
		snap.TotalAdded += ch.Added
		snap.TotalRemoved += ch.Removed
	}
	snap.Changes = changes

	return snap, nil
}

// asCommitted reports whether a commit made here would have the file rel as
// head has it, nil when nothing is committed. Another program may have changed
// the index alone, which is then listed anew.
func asCommitted(root string, head *object.Tree, rel string, fs *git.FileStatus, modes bool) bool {
	was := entryOf(head, rel)
	switch {
	case fs.Worktree == git.Unmodified:
		return fs.Staging == git.Unmodified
	case fs.Worktree == git.Deleted, was.Hash.IsZero():
		return fs.Worktree == git.Deleted && was.Hash.IsZero()
	}
	dst, err := resolveRepoPath(root, rel)
	if err != nil {
		return false
	}
	f, err := readDisk(dst)
	return err == nil && f.info != nil && f.is(was, modes)
}

// entryOf is the file rel of a commit, one of zero hash when it has none or
// something else of that name.
func entryOf(tree *object.Tree, rel string) object.TreeEntry {
	if tree != nil {
		if e, err := tree.FindEntry(rel); err == nil && e.Mode.IsFile() {
			return *e
		}
	}
	return object.TreeEntry{}
}

func classifyAndDiffWorking(root string, headTree *object.Tree, rel string, fs *git.FileStatus, conflicted bool) FileChange {
	fc := FileChange{Path: rel}
	var oldBytes, newBytes []byte
	var oldOK, newOK bool
	if headTree != nil {
		oldBytes, oldOK, _ = readTreeFile(headTree, rel)
	}
	switch {
	case conflicted:
		fc.Status = StatusConflicted
	case fs.Worktree == git.Untracked && oldOK:
		fc.Status = StatusModified
	case fs.Worktree == git.Untracked:
		fc.Status = StatusUntracked
	case fs.Worktree == git.Deleted || fs.Staging == git.Deleted:
		fc.Status = StatusDeleted
	case fs.Staging == git.Added:
		fc.Status = StatusAdded
	default:
		fc.Status = StatusModified
	}

	if fc.Status != StatusDeleted {
		if full, rerr := resolveRepoPath(root, rel); rerr == nil {
			if f, err := readDisk(full); err == nil && f.info != nil {
				newBytes = f.data
				newOK = true
			}
		}
	}
	if (oldOK && isBinaryBytes(oldBytes)) || (newOK && isBinaryBytes(newBytes)) {
		fc.Binary = true
		return fc
	}
	oldText := ""
	newText := ""
	if oldOK {
		oldText = string(oldBytes)
	}
	if newOK {
		newText = string(newBytes)
	}
	diff := merge.UnifiedDiff(oldText, newText, 0)
	fc.Added = diff.Added
	fc.Removed = diff.Removed
	return fc
}

func extractConflictSnippets(baseText, localText, remoteText string, maxSnippets int) []ConflictSnippet {
	if maxSnippets <= 0 {
		maxSnippets = 4
	}
	sess := merge.NewSession(baseText, localText, remoteText)
	sess.ApplyNonConflicting()
	var out []ConflictSnippet
	for _, ch := range sess.Chunks {
		if ch.Kind != merge.ChunkConflict {
			continue
		}
		line := ch.LeftStart + 1
		localLine := strings.TrimSpace(strings.Join(ch.LeftLines, " "))
		remoteLine := strings.TrimSpace(strings.Join(ch.RightLines, " "))
		if len(ch.LeftLines) > 0 {
			localLine = ch.LeftLines[0]
		}
		if len(ch.RightLines) > 0 {
			remoteLine = ch.RightLines[0]
		}
		out = append(out, ConflictSnippet{
			Line:       line,
			LocalLine:  localLine,
			RemoteLine: remoteLine,
		})
		if len(out) >= maxSnippets {
			break
		}
	}
	return out
}

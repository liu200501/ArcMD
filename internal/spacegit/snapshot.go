package spacegit

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// WriteSnapshotBranch records files on branch without touching the working
// tree, index or checked-out branch. Each call creates one commit whose tree
// accumulates every snapshot file written so far.
func WriteSnapshotBranch(root, branch string, files map[string][]byte, message string, when time.Time) (string, error) {
	if root == "" {
		return "", errors.New("empty repository root")
	}
	if branch == "" {
		return "", errors.New("empty snapshot branch")
	}
	unlock := lockRepo(root)
	defer unlock()
	repo, err := openRepo(root)
	if err != nil {
		return "", err
	}
	refName := plumbing.NewBranchReferenceName(branch)
	entries := map[string]object.TreeEntry{}
	var parents []plumbing.Hash
	if ref, err := repo.Reference(refName, true); err == nil && ref != nil && !ref.Hash().IsZero() {
		if commit, err := repo.CommitObject(ref.Hash()); err == nil {
			parents = []plumbing.Hash{ref.Hash()}
			if tree, err := commit.Tree(); err == nil {
				if iter := tree.Files(); iter != nil {
					_ = iter.ForEach(func(f *object.File) error {
						entries[f.Name] = object.TreeEntry{Name: f.Name, Mode: f.Mode, Hash: f.Hash}
						return nil
					})
				}
			}
		}
	}
	for name, data := range files {
		rel := strings.TrimPrefix(filepath.ToSlash(name), "/")
		if rel == "" {
			continue
		}
		obj := repo.Storer.NewEncodedObject()
		obj.SetType(plumbing.BlobObject)
		w, err := obj.Writer()
		if err != nil {
			return "", err
		}
		if _, err := w.Write(data); err != nil {
			_ = w.Close()
			return "", err
		}
		if err := w.Close(); err != nil {
			return "", err
		}
		hash, err := repo.Storer.SetEncodedObject(obj)
		if err != nil {
			return "", err
		}
		entries[rel] = object.TreeEntry{Name: rel, Mode: filemode.Regular, Hash: hash}
	}
	if len(entries) == 0 {
		return "", errors.New("no snapshot files")
	}
	treeHash, err := buildTreeFromEntries(repo, entries)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(message) == "" {
		message = fmt.Sprintf("ArcMD snapshot %s", when.Format("2006-01-02 15:04:05"))
	}
	sig := object.Signature{Name: defaultAuthorName, Email: defaultAuthorEmail, When: when}
	commit := &object.Commit{
		Author:       sig,
		Committer:    sig,
		Message:      message,
		TreeHash:     treeHash,
		ParentHashes: parents,
	}
	obj := repo.Storer.NewEncodedObject()
	if err := commit.Encode(obj); err != nil {
		return "", err
	}
	commitHash, err := repo.Storer.SetEncodedObject(obj)
	if err != nil {
		return "", err
	}
	if err := repo.Storer.SetReference(plumbing.NewHashReference(refName, commitHash)); err != nil {
		return "", err
	}
	return commitHash.String(), nil
}

func buildTreeFromEntries(repo *git.Repository, entries map[string]object.TreeEntry) (plumbing.Hash, error) {
	type dirNode struct {
		dirs  map[string]*dirNode
		files []object.TreeEntry
	}
	root := &dirNode{dirs: map[string]*dirNode{}}
	for rel, entry := range entries {
		parts := strings.Split(strings.Trim(rel, "/"), "/")
		if len(parts) == 0 || parts[0] == "" {
			continue
		}
		cur := root
		for _, part := range parts[:len(parts)-1] {
			next, ok := cur.dirs[part]
			if !ok {
				next = &dirNode{dirs: map[string]*dirNode{}}
				cur.dirs[part] = next
			}
			cur = next
		}
		entry.Name = parts[len(parts)-1]
		cur.files = append(cur.files, entry)
	}
	var writeDir func(d *dirNode) (plumbing.Hash, error)
	writeDir = func(d *dirNode) (plumbing.Hash, error) {
		var tEntries []object.TreeEntry
		for name, sub := range d.dirs {
			subHash, err := writeDir(sub)
			if err != nil {
				return plumbing.ZeroHash, err
			}
			tEntries = append(tEntries, object.TreeEntry{Name: name, Mode: filemode.Dir, Hash: subHash})
		}
		tEntries = append(tEntries, d.files...)
		sort.Slice(tEntries, func(i, j int) bool {
			ni, nj := tEntries[i].Name, tEntries[j].Name
			if tEntries[i].Mode == filemode.Dir {
				ni += "/"
			}
			if tEntries[j].Mode == filemode.Dir {
				nj += "/"
			}
			return ni < nj
		})
		tree := &object.Tree{Entries: tEntries}
		obj := repo.Storer.NewEncodedObject()
		if err := tree.Encode(obj); err != nil {
			return plumbing.ZeroHash, err
		}
		return repo.Storer.SetEncodedObject(obj)
	}
	return writeDir(root)
}

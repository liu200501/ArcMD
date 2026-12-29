package spacegit

import (
	"os"
	"path/filepath"

	"github.com/go-git/go-billy/v5/osfs"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/storage/filesystem"
)

// Kept is what a repository keeps.
type Kept struct {
	Versions int    // the commits of all its branches
	URL      string // of its remote
}

// KeptIn tells what the repository at root keeps. root may also be a .git folder
// itself that was put somewhere else.
func KeptIn(root string) (k Kept, err error) {
	defer lockRepo(root)()
	repo, err := openConfig(root)
	if _, not := os.Stat(filepath.Join(root, ".git")); not != nil {
		repo, err = git.Open(filesystem.NewStorage(osfs.New(root), cache.NewObjectLRUDefault()), nil)
	}
	if err != nil {
		return k, err
	}
	if name := remoteName(repo); name != "" {
		if remote, err := findRemote(repo, name); err == nil {
			k.URL = remote.Config().URLs[0]
		}
	}
	var tips []plumbing.Hash
	if head, err := repo.Head(); err == nil {
		tips = append(tips, head.Hash())
	}
	refs, err := repo.Branches()
	if err != nil {
		return k, err
	}
	err = refs.ForEach(func(ref *plumbing.Reference) error {
		tips = append(tips, ref.Hash())
		return nil
	})
	k.Versions = len(reachable(repo, root+"\x00local", tips))
	return k, err
}

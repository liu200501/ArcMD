package spacegit

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage/memory"
)

// Holds is what the files of a repository are.
type Holds uint8

const (
	HoldsNothing Holds = iota // or it is not known
	HoldsSpace                // the documents of one space
	HoldsSpaces               // the folders of several, and the list of them
)

// Errors of a remote that is for the other kind of repository. Merged with it,
// the documents would be in the wrong folders on every device.
var (
	ErrRemoteOfSpace  = errors.New("the remote holds the documents of one space")
	ErrRemoteOfSpaces = errors.New("the remote holds the folders of all spaces")
)

func holdsOf(files *object.Tree) Holds {
	if slices.ContainsFunc(files.Entries, func(e object.TreeEntry) bool { return e.Name == SpacesManifestFile }) {
		return HoldsSpaces
	}
	for _, e := range files.Entries {
		// A new repository may come with these.
		name, _, _ := strings.Cut(strings.ToLower(e.Name), ".")
		if name != "" && name != "readme" && name != "license" || !e.Mode.IsFile() {
			return HoldsSpace
		}
	}
	return HoldsNothing
}

// Misfit is the error for a repository of all spaces, or else of one, whose
// remote holds what holds says.
func Misfit(spaces bool, holds Holds) error {
	switch {
	case spaces && holds == HoldsSpace:
		return ErrRemoteOfSpace
	case !spaces && holds == HoldsSpaces:
		return ErrRemoteOfSpaces
	}
	return nil
}

// misfit is Misfit for the commit theirs of the remote, which has nothing in
// common with local, nil when there is no commit yet.
func (cfg RemoteConfig) misfit(local, theirs *object.Commit) error {
	files, err := theirs.Tree()
	if err != nil {
		return err
	}
	if local != nil {
		if mine, err := local.Tree(); err == nil && holdsOf(mine) == holdsOf(files) {
			return nil
		}
	}
	return Misfit(cfg.Spaces, holdsOf(files))
}

// RemoteHolds asks the remote at cfg.URL what it holds. It does not take more of
// it than it needs to know that. When only that cannot be found out, there is no
// error.
func RemoteHolds(ctx context.Context, cfg RemoteConfig) (Holds, error) {
	ctx, perr := gitProxyContext(ctx, cfg.Proxy)
	if perr != nil {
		return HoldsNothing, perr
	}
	at := &config.RemoteConfig{Name: "origin", URLs: []string{strings.TrimSpace(cfg.URL)}}
	refs, err := list(ctx, git.NewRemote(memory.NewStorage(), at), cfg)
	if err != nil {
		return HoldsNothing, err
	}
	branches := map[plumbing.ReferenceName]bool{}
	branch, any := plumbing.NewBranchReferenceName(defaultBranch), plumbing.ReferenceName("")
	for _, ref := range refs {
		switch name := ref.Name(); {
		case name.IsBranch():
			branches[name], any = true, name
		case name == plumbing.HEAD && ref.Type() == plumbing.SymbolicReference:
			branch = ref.Target()
		}
	}
	if len(branches) == 0 {
		return HoldsNothing, nil
	}
	if !branches[branch] {
		branch = any
	}
	auth, err := BuildAuth(cfg)
	if err != nil {
		return HoldsNothing, err
	}
	peek := &peekStorer{Storage: memory.NewStorage()}
	err = overLink(ctx, func(ctx context.Context, _ *link) error {
		via, done := overSSH(ctx, cfg.URL)
		defer done()
		return git.NewRemote(peek, at).FetchContext(ctx, &git.FetchOptions{
			RemoteName: at.Name, Auth: auth, ProxyOptions: via, Depth: 1, Tags: git.NoTags,
			RefSpecs: []config.RefSpec{config.RefSpec("+" + string(branch) + ":refs/remotes/origin/it")},
		})
	})
	switch {
	case peek.files != nil:
		return holdsOf(peek.files), nil
	case errors.Is(err, context.Canceled):
		return HoldsNothing, err
	}
	return HoldsNothing, nil
}

var errPeeked = errors.New("this is all it wants to know")

// peekStorer reads the names in the root folder of the first commit in a pack,
// and stops the pack there. The files come at its end.
type peekStorer struct {
	*memory.Storage
	files *object.Tree
}

type peekWriter struct {
	*io.PipeWriter
	done chan struct{}
}

func (w peekWriter) Close() error {
	w.PipeWriter.Close()
	<-w.done
	return nil
}

var _ storer.PackfileWriter = (*peekStorer)(nil)

func (p *peekStorer) PackfileWriter() (io.WriteCloser, error) {
	from, to := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.files = rootOfPack(from)
		from.CloseWithError(errPeeked)
	}()
	return peekWriter{to, done}, nil
}

func rootOfPack(pack io.Reader) *object.Tree {
	s := packfile.NewScanner(pack)
	_, n, err := s.Header()
	if err != nil {
		return nil
	}
	var root plumbing.Hash
	byHash, byOffset := map[plumbing.Hash][]byte{}, map[int64][]byte{}
	for range n {
		h, err := s.NextObjectHeader()
		if err != nil {
			return nil
		}
		if h.Type != plumbing.CommitObject && h.Type != plumbing.TreeObject && !h.Type.IsDelta() {
			if _, _, err := s.NextObject(io.Discard); err != nil {
				return nil
			}
			continue
		}
		var raw bytes.Buffer
		if _, _, err := s.NextObject(&raw); err != nil {
			return nil
		}
		data := raw.Bytes()
		switch h.Type {
		case plumbing.CommitObject:
			c := &object.Commit{}
			if c.Decode(memoryObject(plumbing.CommitObject, data)) == nil && root.IsZero() {
				root = c.TreeHash
			}
			continue
		case plumbing.OFSDeltaObject, plumbing.REFDeltaObject:
			base, ok := byOffset[h.OffsetReference]
			if h.Type == plumbing.REFDeltaObject {
				base, ok = byHash[h.Reference]
			}
			if !ok {
				continue // it is of a file
			}
			if data, err = packfile.PatchDelta(base, data); err != nil {
				return nil
			}
		}
		is := memoryObject(plumbing.TreeObject, data)
		byHash[is.Hash()], byOffset[h.Offset] = data, data
		if is.Hash() == root {
			files := &object.Tree{}
			if files.Decode(is) != nil {
				return nil
			}
			return files
		}
	}
	return nil
}

func memoryObject(t plumbing.ObjectType, data []byte) *plumbing.MemoryObject {
	o := &plumbing.MemoryObject{}
	o.SetType(t)
	_, _ = o.Write(data)
	return o
}

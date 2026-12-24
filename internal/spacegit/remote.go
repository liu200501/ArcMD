package spacegit

import (
	"context"
	"errors"
	"fmt"
	"net"
	stdhttp "net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/merge"
	"github.com/Ciao1019/ArcMD/internal/sysproxy"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	"github.com/go-git/go-git/v5/plumbing/transport/http"
	gitssh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
)

var installProxyOnce sync.Once

const localAutoProxyURL = "http://127.0.0.1:10808"

type gitProxyMode uint8

const (
	gitProxyAuto gitProxyMode = iota
	gitProxyDirect
	gitProxyCustom
)

type gitProxySetting struct {
	mode gitProxyMode
	url  *url.URL
}

type gitProxyCtxKey struct{}

// NormalizeProxy validates and normalizes a Git proxy setting. An empty value
// means automatic detection, "direct"/"none"/"off" disables proxying, and a
// bare host:port is treated as an HTTP proxy.
func NormalizeProxy(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	switch strings.ToLower(s) {
	case "direct", "none", "off":
		return "direct", nil
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", err
	}
	if u.Host == "" {
		return "", errors.New("proxy URL needs a host")
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return "", fmt.Errorf("unsupported proxy scheme %q", u.Scheme)
	}
	return u.String(), nil
}

func parseGitProxySetting(raw string) (gitProxySetting, error) {
	norm, err := NormalizeProxy(raw)
	if err != nil {
		return gitProxySetting{}, err
	}
	switch norm {
	case "":
		return gitProxySetting{mode: gitProxyAuto}, nil
	case "direct":
		return gitProxySetting{mode: gitProxyDirect}, nil
	}
	u, err := url.Parse(norm)
	if err != nil {
		return gitProxySetting{}, err
	}
	return gitProxySetting{mode: gitProxyCustom, url: u}, nil
}

func gitProxyContext(ctx context.Context, raw string) (context.Context, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	setting, err := parseGitProxySetting(raw)
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, gitProxyCtxKey{}, setting), nil
}

var (
	autoProxyMu      sync.Mutex
	autoProxyChecked time.Time
	autoProxyURL     *url.URL
)

func autoDetectLocalProxy() *url.URL {
	autoProxyMu.Lock()
	defer autoProxyMu.Unlock()
	if !autoProxyChecked.IsZero() && time.Since(autoProxyChecked) < 5*time.Second {
		return autoProxyURL
	}
	autoProxyChecked = time.Now()
	autoProxyURL = nil
	conn, err := net.DialTimeout("tcp", "127.0.0.1:10808", 300*time.Millisecond)
	if err != nil {
		return nil
	}
	_ = conn.Close()
	if u, perr := url.Parse(localAutoProxyURL); perr == nil {
		autoProxyURL = u
	}
	return autoProxyURL
}

func isLocalProxyHost(host string) bool {
	if host == "" || strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func gitTransportProxy(req *stdhttp.Request) (*url.URL, error) {
	if req == nil || req.URL == nil {
		return nil, nil
	}
	if setting, ok := req.Context().Value(gitProxyCtxKey{}).(gitProxySetting); ok {
		switch setting.mode {
		case gitProxyDirect:
			return nil, nil
		case gitProxyCustom:
			return setting.url, nil
		}
	}
	if p, err := sysproxy.Proxy(req); err != nil || p != nil {
		return p, err
	}
	if isLocalProxyHost(req.URL.Hostname()) {
		return nil, nil
	}
	return autoDetectLocalProxy(), nil
}

func ensureHTTPProxyTransport() {
	installProxyOnce.Do(func() {
		var tr *stdhttp.Transport
		if base, ok := stdhttp.DefaultTransport.(*stdhttp.Transport); ok && base != nil {
			tr = base.Clone()
		} else {
			tr = &stdhttp.Transport{}
		}
		tr.Proxy = gitTransportProxy
		hc := &stdhttp.Client{Transport: tr}
		gitClient := http.NewClient(hc)
		client.InstallProtocol("http", gitClient)
		client.InstallProtocol("https", gitClient)
	})
}

// ExpandHomePath expands a leading "~/" (or "~\" on Windows) to the current user's home directory.
func ExpandHomePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "~" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return home
		}
		return p
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// AuthType identifies the authentication strategy for remote Git operations.
type AuthType uint8

const (
	AuthNone AuthType = iota
	AuthHTTPSToken
	AuthSSHKey
)

// RemoteConfig holds remote endpoint details and ephemeral credentials.
// Callers must persist secrets outside the Space directory via prefs.Secrets.
type RemoteConfig struct {
	Name          string
	URL           string
	Proxy         string
	AuthType      AuthType
	Username      string
	Token         string
	SSHKeyPath    string
	SSHKeyPEM     string
	SSHPassphrase string
}

// PushResult summarizes a Push operation.
type PushResult struct {
	UpToDate bool
	Branch   string
}

// PullResult summarizes a Pull operation.
type PullResult struct {
	AlreadyUpToDate bool
	FastForwarded   bool
	AutoMerged      bool
	CommitHash      string
	Conflicts       []MergeConflict
}

// GetRemote reads the configured remote URL (origin preferred).
func GetRemote(root string) (name, url string, err error) {
	if root == "" {
		return "origin", "", errors.New("empty repository root")
	}
	unlock := lockRepo(root)
	defer unlock()
	repo, err := openRepo(root)
	if err != nil {
		return "", "", err
	}
	cfg, err := repo.Config()
	if err != nil {
		return "", "", err
	}
	if rem, ok := cfg.Remotes["origin"]; ok && len(rem.URLs) > 0 {
		return "origin", rem.URLs[0], nil
	}
	var names []string
	for n, rem := range cfg.Remotes {
		if len(rem.URLs) > 0 {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	if len(names) > 0 {
		n := names[0]
		return n, cfg.Remotes[n].URLs[0], nil
	}
	return "origin", "", nil
}

// SetRemote creates or updates a named remote (defaulting to origin).
func SetRemote(root, name, url string) error {
	if root == "" {
		return errors.New("empty repository root")
	}
	unlock := lockRepo(root)
	defer unlock()
	if strings.TrimSpace(name) == "" {
		name = "origin"
	}
	url = strings.TrimSpace(url)
	repo, err := openRepo(root)
	if err != nil {
		return err
	}
	cfg, err := repo.Config()
	if err != nil {
		return err
	}
	if url == "" {
		delete(cfg.Remotes, name)
	} else {
		cfg.Remotes[name] = &config.RemoteConfig{
			Name: name,
			URLs: []string{url},
			Fetch: []config.RefSpec{
				config.RefSpec(fmt.Sprintf("+refs/heads/*:refs/remotes/%s/*", name)),
			},
		}
	}
	return repo.SetConfig(cfg)
}

// BuildAuth converts RemoteConfig into a go-git transport.AuthMethod.
func BuildAuth(cfg RemoteConfig) (transport.AuthMethod, error) {
	switch cfg.AuthType {
	case AuthHTTPSToken:
		if strings.TrimSpace(cfg.Token) == "" {
			return nil, nil
		}
		user := strings.TrimSpace(cfg.Username)
		if user == "" {
			user = "git"
		}
		return &http.BasicAuth{
			Username: user,
			Password: cfg.Token,
		}, nil
	case AuthSSHKey:
		user := strings.TrimSpace(cfg.Username)
		if user == "" {
			user = "git"
		}
		if strings.TrimSpace(cfg.SSHKeyPEM) != "" {
			return gitssh.NewPublicKeys(user, []byte(cfg.SSHKeyPEM), cfg.SSHPassphrase)
		}
		if strings.TrimSpace(cfg.SSHKeyPath) != "" {
			return gitssh.NewPublicKeysFromFile(user, ExpandHomePath(cfg.SSHKeyPath), cfg.SSHPassphrase)
		}
		return nil, errors.New("SSH key path or PEM is required")
	default:
		return nil, nil
	}
}

// Fetch updates remote-tracking references for cfg.Name.
func Fetch(ctx context.Context, root string, cfg RemoteConfig) error {
	if root == "" {
		return errors.New("empty repository root")
	}
	ctx, err := gitProxyContext(ctx, cfg.Proxy)
	if err != nil {
		return err
	}
	ensureHTTPProxyTransport()
	unlock := lockRepo(root)
	defer unlock()
	return fetchUnlocked(ctx, root, cfg)
}

func fetchUnlocked(ctx context.Context, root string, cfg RemoteConfig) error {
	if strings.TrimSpace(cfg.Name) == "" {
		cfg.Name = "origin"
	}
	repo, err := openRepo(root)
	if err != nil {
		return err
	}
	auth, err := BuildAuth(cfg)
	if err != nil {
		return err
	}
	err = repo.FetchContext(ctx, &git.FetchOptions{
		RemoteName: cfg.Name,
		Auth:       auth,
		RefSpecs: []config.RefSpec{
			config.RefSpec(fmt.Sprintf("+refs/heads/*:refs/remotes/%s/*", cfg.Name)),
		},
		Tags: git.NoTags,
	})
	if errors.Is(err, git.NoErrAlreadyUpToDate) {
		return nil
	}
	return err
}

// Push pushes the current branch to cfg.Name.
func Push(ctx context.Context, root string, cfg RemoteConfig) (PushResult, error) {
	if root == "" {
		return PushResult{}, errors.New("empty repository root")
	}
	ctx, err := gitProxyContext(ctx, cfg.Proxy)
	if err != nil {
		return PushResult{}, err
	}
	ensureHTTPProxyTransport()
	unlock := lockRepo(root)
	defer unlock()
	if strings.TrimSpace(cfg.Name) == "" {
		cfg.Name = "origin"
	}
	repo, err := openRepo(root)
	if err != nil {
		return PushResult{}, err
	}
	head, err := repo.Head()
	if err != nil {
		return PushResult{}, err
	}
	if !head.Name().IsBranch() {
		return PushResult{}, errors.New("cannot push from detached HEAD")
	}
	branch := head.Name().Short()
	auth, err := BuildAuth(cfg)
	if err != nil {
		return PushResult{}, err
	}
	refSpec := config.RefSpec(fmt.Sprintf("refs/heads/%s:refs/heads/%s", branch, branch))
	err = repo.PushContext(ctx, &git.PushOptions{
		RemoteName: cfg.Name,
		Auth:       auth,
		RefSpecs:   []config.RefSpec{refSpec},
	})
	if errors.Is(err, git.NoErrAlreadyUpToDate) {
		return PushResult{UpToDate: true, Branch: branch}, nil
	}
	if err != nil {
		return PushResult{}, err
	}
	// Update local remote-tracking ref so ahead/behind drops to zero immediately.
	remRef := plumbing.NewHashReference(plumbing.NewRemoteReferenceName(cfg.Name, branch), head.Hash())
	_ = repo.Storer.SetReference(remRef)
	return PushResult{Branch: branch}, nil
}

// Pull fetches the remote branch and merges it into HEAD. If the histories diverge,
// it computes the MergeBase and runs internal/merge 3-way merging per file.
// Clean merges create a two-parent commit automatically; conflicting files are
// persisted in .git/arcmd-merge.json and returned for interactive resolution.
func Pull(ctx context.Context, root string, cfg RemoteConfig) (PullResult, error) {
	if root == "" {
		return PullResult{}, errors.New("empty repository root")
	}
	ctx, err := gitProxyContext(ctx, cfg.Proxy)
	if err != nil {
		return PullResult{}, err
	}
	ensureHTTPProxyTransport()
	unlock := lockRepo(root)
	defer unlock()
	if strings.TrimSpace(cfg.Name) == "" {
		cfg.Name = "origin"
	}
	repo, err := openRepo(root)
	if err != nil {
		return PullResult{}, err
	}
	wt, err := repo.Worktree()
	if err != nil {
		return PullResult{}, err
	}
	dirty, err := isWorktreeDirty(root, wt)
	if err != nil {
		return PullResult{}, err
	}
	if dirty {
		return PullResult{}, ErrDirtyWorktree
	}
	if err := fetchUnlocked(ctx, root, cfg); err != nil {
		return PullResult{}, err
	}
	// Re-open after fetch so remote-tracking refs are fresh.
	repo, err = openRepo(root)
	if err != nil {
		return PullResult{}, err
	}
	wt, err = repo.Worktree()
	if err != nil {
		return PullResult{}, err
	}
	head, err := repo.Head()
	if err != nil {
		return PullResult{}, err
	}
	if !head.Name().IsBranch() {
		return PullResult{}, errors.New("cannot pull into detached HEAD")
	}
	branch := head.Name().Short()
	remRefName := plumbing.NewRemoteReferenceName(cfg.Name, branch)
	remRef, err := repo.Reference(remRefName, true)
	if err != nil {
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			return PullResult{AlreadyUpToDate: true}, nil
		}
		return PullResult{}, err
	}
	localHash := head.Hash()
	remoteHash := remRef.Hash()
	if localHash == remoteHash {
		return PullResult{AlreadyUpToDate: true}, nil
	}

	localCommit, err := repo.CommitObject(localHash)
	if err != nil {
		return PullResult{}, err
	}
	remoteCommit, err := repo.CommitObject(remoteHash)
	if err != nil {
		return PullResult{}, err
	}

	// Check ancestry via MergeBase.
	bases, _ := localCommit.MergeBase(remoteCommit)
	var baseCommit *object.Commit
	if len(bases) > 0 {
		baseCommit = bases[0]
		if baseCommit.Hash == remoteHash {
			return PullResult{AlreadyUpToDate: true}, nil
		}
		if baseCommit.Hash == localHash {
			// Fast-forward: move branch ref and checkout cleanly.
			if err := repo.Storer.SetReference(plumbing.NewHashReference(head.Name(), remoteHash)); err != nil {
				return PullResult{}, err
			}
			if err := wt.Reset(&git.ResetOptions{Commit: remoteHash, Mode: git.HardReset}); err != nil {
				return PullResult{}, err
			}
			return PullResult{FastForwarded: true, CommitHash: remoteHash.String()}, nil
		}
	}

	// Diverged histories: perform 3-way merge per file.
	var baseTree *object.Tree
	if baseCommit != nil {
		baseTree, _ = baseCommit.Tree()
	}
	localTree, err := localCommit.Tree()
	if err != nil {
		return PullResult{}, err
	}
	remoteTree, err := remoteCommit.Tree()
	if err != nil {
		return PullResult{}, err
	}

	type fileAction struct {
		rel    string
		dst    string
		remove bool
		data   []byte
	}
	allPaths := collectTreePaths(baseTree, localTree, remoteTree)
	var actions []fileAction
	var conflicts []MergeConflict
	for _, rel := range allPaths {
		if isIgnoredPath(rel) {
			continue
		}
		dst, err := resolveRepoPath(root, rel)
		if err != nil {
			return PullResult{}, fmt.Errorf("unsafe remote path %q: %w", rel, err)
		}
		baseBytes, baseOK, _ := readTreeFile(baseTree, rel)
		localBytes, localOK, _ := readTreeFile(localTree, rel)
		remoteBytes, remoteOK, _ := readTreeFile(remoteTree, rel)

		// Equal on both sides: nothing to change.
		if localOK == remoteOK && string(localBytes) == string(remoteBytes) {
			continue
		}
		// Only remote changed relative to base.
		if localOK == baseOK && string(localBytes) == string(baseBytes) {
			actions = append(actions, fileAction{
				rel:    rel,
				dst:    dst,
				remove: !remoteOK,
				data:   remoteBytes,
			})
			continue
		}
		// Only local changed relative to base: keep local.
		if remoteOK == baseOK && string(remoteBytes) == string(baseBytes) {
			continue
		}

		// Both sides changed: handle binary conflict without destroying binary bytes, or 3-way text merge.
		if (baseOK && isBinaryBytes(baseBytes)) || (localOK && isBinaryBytes(localBytes)) || (remoteOK && isBinaryBytes(remoteBytes)) {
			conflicts = append(conflicts, MergeConflict{
				Path:         rel,
				Binary:       true,
				LocalExists:  localOK,
				RemoteExists: remoteOK,
			})
			continue
		}

		sess := merge.NewSession(string(baseBytes), string(localBytes), string(remoteBytes))
		sess.ApplyNonConflicting()
		if sess.UnresolvedConflicts() == 0 {
			actions = append(actions, fileAction{
				rel:  rel,
				dst:  dst,
				data: []byte(sess.ResultText()),
			})
			continue
		}

		snippets := extractConflictSnippets(string(baseBytes), string(localBytes), string(remoteBytes), 4)
		conflicts = append(conflicts, MergeConflict{
			Path:         rel,
			LocalExists:  localOK,
			RemoteExists: remoteOK,
			BaseText:     string(baseBytes),
			LocalText:    string(localBytes),
			RemoteText:   string(remoteBytes),
			Snippets:     snippets,
		})
	}

	// Apply validated non-conflicting file updates atomically with rollback on I/O failure.
	var writtenPaths []string
	rollback := func() {
		for _, rel := range writtenPaths {
			_, existedInLocal, _ := readTreeFile(localTree, rel)
			if !existedInLocal {
				if dst, perr := resolveRepoPath(root, rel); perr == nil {
					_ = os.Remove(dst)
				}
			}
		}
		_ = wt.Reset(&git.ResetOptions{Commit: localHash, Mode: git.HardReset})
	}
	for _, act := range actions {
		writtenPaths = append(writtenPaths, act.rel)
		if act.remove {
			if err := os.Remove(act.dst); err != nil && !errors.Is(err, os.ErrNotExist) {
				rollback()
				return PullResult{}, err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(act.dst), 0o755); err != nil {
			rollback()
			return PullResult{}, err
		}
		if err := fsutil.WriteFileAtomic(act.dst, act.data, 0o644); err != nil {
			rollback()
			return PullResult{}, err
		}
	}

	if len(conflicts) > 0 {
		pm := &PendingMerge{
			LocalHash:    localHash.String(),
			RemoteHash:   remoteHash.String(),
			RemoteBranch: cfg.Name + "/" + branch,
			RemoteAuthor: remoteCommit.Author.Name,
			WrittenPaths: writtenPaths,
			Conflicts:    conflicts,
		}
		if err := savePendingMerge(root, pm); err != nil {
			rollback()
			return PullResult{}, err
		}
		return PullResult{Conflicts: conflicts}, nil
	}

	// All files merged cleanly: stage and create a two-parent merge commit.
	if err := stageAllFiles(root, wt); err != nil {
		rollback()
		return PullResult{}, err
	}
	name, email := authorFromRepo(repo)
	sig := &object.Signature{Name: name, Email: email, When: time.Now()}
	msg := fmt.Sprintf("Merge %s/%s into %s", cfg.Name, branch, branch)
	mergeHash, err := writeCommitWithParents(repo, msg, sig, []plumbing.Hash{localHash, remoteHash})
	if err != nil {
		rollback()
		return PullResult{}, err
	}
	return PullResult{AutoMerged: true, CommitHash: mergeHash.String()}, nil
}

func collectTreePaths(trees ...*object.Tree) []string {
	set := make(map[string]bool)
	for _, tr := range trees {
		if tr == nil {
			continue
		}
		_ = tr.Files().ForEach(func(f *object.File) error {
			set[filepath.ToSlash(f.Name)] = true
			return nil
		})
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// buildTreeFromIndex recursively builds Git tree objects from flat index entries.
func buildTreeFromIndex(s storer.EncodedObjectStorer, entries []*index.Entry) (plumbing.Hash, error) {
	type dirNode struct {
		dirs  map[string]*dirNode
		files []object.TreeEntry
	}
	root := &dirNode{dirs: make(map[string]*dirNode)}
	for _, e := range entries {
		rel := strings.TrimSpace(filepath.ToSlash(e.Name))
		if rel == "" || isIgnoredPath(rel) || e.Stage != 0 {
			continue
		}
		parts := strings.Split(rel, "/")
		cur := root
		for _, part := range parts[:len(parts)-1] {
			next, ok := cur.dirs[part]
			if !ok {
				next = &dirNode{dirs: make(map[string]*dirNode)}
				cur.dirs[part] = next
			}
			cur = next
		}
		cur.files = append(cur.files, object.TreeEntry{
			Name: parts[len(parts)-1],
			Mode: e.Mode,
			Hash: e.Hash,
		})
	}
	var writeDir func(d *dirNode) (plumbing.Hash, error)
	writeDir = func(d *dirNode) (plumbing.Hash, error) {
		var tEntries []object.TreeEntry
		for name, sub := range d.dirs {
			subHash, err := writeDir(sub)
			if err != nil {
				return plumbing.ZeroHash, err
			}
			tEntries = append(tEntries, object.TreeEntry{
				Name: name,
				Mode: filemode.Dir,
				Hash: subHash,
			})
		}
		tEntries = append(tEntries, d.files...)
		// Git requires tree entries sorted with directories compared as if suffixed by '/'.
		sort.Slice(tEntries, func(i, j int) bool {
			ni := tEntries[i].Name
			nj := tEntries[j].Name
			if tEntries[i].Mode == filemode.Dir {
				ni += "/"
			}
			if tEntries[j].Mode == filemode.Dir {
				nj += "/"
			}
			return ni < nj
		})
		tree := &object.Tree{Entries: tEntries}
		obj := s.NewEncodedObject()
		if err := tree.Encode(obj); err != nil {
			return plumbing.ZeroHash, err
		}
		return s.SetEncodedObject(obj)
	}
	return writeDir(root)
}

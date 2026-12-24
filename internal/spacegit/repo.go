// Package spacegit provides pure-Go Git repository management backed by
// go-git/v5 with zero cgo and zero UI dependencies.
package spacegit

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

var (
	repoLocksMu sync.Mutex
	repoLocks   = map[string]*sync.Mutex{}
)

func lockRepo(root string) func() {
	key := filepath.Clean(root)
	repoLocksMu.Lock()
	mu, ok := repoLocks[key]
	if !ok {
		mu = &sync.Mutex{}
		repoLocks[key] = mu
	}
	repoLocksMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

// resolveRepoPath validates that rel stays strictly within root (blocking .. and
// external symlinks via vault.Resolve).
func resolveRepoPath(root, rel string) (string, error) {
	clean := filepath.ToSlash(rel)
	if isIgnoredPath(clean) && clean != ".gitignore" {
		return "", fmt.Errorf("refusing internal path %q", rel)
	}
	return vault.Resolve(root, clean)
}

const (
	defaultBranch      = "main"
	defaultAuthorName  = "ArcMD"
	defaultAuthorEmail = "arcmd@local"
)

// defaultGitignoreEntries are appended idempotently when initializing a Space repo.
var defaultGitignoreEntries = []string{
	".arcmd/",
	".DS_Store",
}

// IsRepo reports whether root itself is a Git repository (it does not walk parent directories).
func IsRepo(root string) bool {
	if root == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(root, ".git"))
	return err == nil && (info.IsDir() || info.Mode().IsRegular())
}

// openRepo opens the repository strictly at root without upward discovery.
func openRepo(root string) (*git.Repository, error) {
	if root == "" {
		return nil, errors.New("empty repository root")
	}
	return git.PlainOpenWithOptions(root, &git.PlainOpenOptions{
		DetectDotGit: false,
	})
}

// Init initializes a new Git repository at root using main as the default branch,
// ensures .gitignore excludes ArcMD internal directories, and creates an initial
// commit if trackable files already exist.
func Init(root string) error {
	if root == "" {
		return errors.New("empty repository root")
	}
	unlock := lockRepo(root)
	defer unlock()
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	if IsRepo(root) {
		return EnsureGitignore(root)
	}
	repo, err := git.PlainInitWithOptions(root, &git.PlainInitOptions{
		InitOptions: git.InitOptions{
			DefaultBranch: plumbing.NewBranchReferenceName(defaultBranch),
		},
		Bare: false,
	})
	if err != nil {
		return fmt.Errorf("git init: %w", err)
	}
	if err := EnsureGitignore(root); err != nil {
		return err
	}
	if hasTrackableFiles(root) {
		wt, err := repo.Worktree()
		if err != nil {
			return err
		}
		if err := stageAllFiles(root, wt); err != nil {
			return err
		}
		name, email := authorFromRepo(repo)
		sig := &object.Signature{Name: name, Email: email, When: time.Now()}
		if _, err := wt.Commit("初始提交", &git.CommitOptions{
			Author:    sig,
			Committer: sig,
		}); err != nil {
			return fmt.Errorf("initial commit: %w", err)
		}
	}
	return nil
}

// EnsureGitignore appends missing default ignore entries without overwriting user rules.
func EnsureGitignore(root string) error {
	p := filepath.Join(root, ".gitignore")
	existing, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	text := strings.ReplaceAll(string(existing), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	have := make(map[string]bool, len(lines))
	for _, l := range lines {
		have[strings.TrimSpace(l)] = true
	}
	var missing []string
	for _, entry := range defaultGitignoreEntries {
		if !have[entry] {
			missing = append(missing, entry)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	var sb strings.Builder
	sb.WriteString(text)
	if len(text) > 0 && !strings.HasSuffix(text, "\n") {
		sb.WriteByte('\n')
	}
	for _, m := range missing {
		sb.WriteString(m)
		sb.WriteByte('\n')
	}
	return fsutil.WriteFileAtomic(p, []byte(sb.String()), 0o644)
}

// Author returns the local repository author name and email, falling back to defaults.
func Author(root string) (name, email string) {
	if root == "" {
		return defaultAuthorName, defaultAuthorEmail
	}
	unlock := lockRepo(root)
	defer unlock()
	repo, err := openRepo(root)
	if err != nil {
		return defaultAuthorName, defaultAuthorEmail
	}
	return authorFromRepo(repo)
}

func authorFromRepo(repo *git.Repository) (name, email string) {
	name, email = defaultAuthorName, defaultAuthorEmail
	if repo == nil {
		return name, email
	}
	cfg, err := repo.Config()
	if err != nil || cfg == nil {
		return name, email
	}
	if strings.TrimSpace(cfg.User.Name) != "" {
		name = strings.TrimSpace(cfg.User.Name)
	}
	if strings.TrimSpace(cfg.User.Email) != "" {
		email = strings.TrimSpace(cfg.User.Email)
	}
	return name, email
}

// SetAuthor writes user.name and user.email to the local repository config.
func SetAuthor(root, name, email string) error {
	if root == "" {
		return errors.New("empty repository root")
	}
	unlock := lockRepo(root)
	defer unlock()
	repo, err := openRepo(root)
	if err != nil {
		return err
	}
	cfg, err := repo.Config()
	if err != nil {
		return err
	}
	cfg.User.Name = strings.TrimSpace(name)
	cfg.User.Email = strings.TrimSpace(email)
	return repo.SetConfig(cfg)
}

func isIgnoredPath(rel string) bool {
	s := filepath.ToSlash(rel)
	s = strings.TrimPrefix(s, "./")
	s = strings.TrimPrefix(s, "/")
	if s == ".git" || strings.HasPrefix(s, ".git/") ||
		s == ".arcmd" || strings.HasPrefix(s, ".arcmd/") {
		return true
	}
	parts := strings.Split(s, "/")
	for _, p := range parts {
		if p == ".DS_Store" {
			return true
		}
	}
	return false
}

func hasTrackableFiles(root string) bool {
	found := false
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == ".arcmd" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		if !isIgnoredPath(rel) {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

func isBinaryBytes(b []byte) bool {
	limit := len(b)
	if limit > 8192 {
		limit = 8192
	}
	for i := 0; i < limit; i++ {
		if b[i] == 0 {
			return true
		}
	}
	return false
}

func readTreeFile(tree *object.Tree, rel string) (data []byte, exists bool, err error) {
	if tree == nil {
		return nil, false, nil
	}
	f, err := tree.File(filepath.ToSlash(rel))
	if err != nil {
		if errors.Is(err, object.ErrFileNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	content, err := f.Contents()
	if err != nil {
		return nil, false, err
	}
	return []byte(content), true, nil
}

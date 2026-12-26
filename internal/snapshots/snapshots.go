// Package snapshots stores per-file revision snapshots for the 5-minute
// timeline. Metadata and content live in separate files so listing a
// timeline reads only small metadata records and content is loaded on demand.
package snapshots

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Meta describes one snapshot without its content.
type Meta struct {
	ID   string    `json:"id"`
	Time time.Time `json:"time"`
	Size int64     `json:"size"`
	Path string    `json:"path"`
	Hash string    `json:"hash,omitempty"`
}

type fileState struct {
	Path         string `json:"path"`
	Size         int64  `json:"size"`
	ModNano      int64  `json:"modNano"`
	Hash         string `json:"hash,omitempty"`
	LastSnapNano int64  `json:"lastSnapNano,omitempty"`
}

type indexFile struct {
	Next   int                   `json:"next"`
	ByPath map[string]string     `json:"byPath"`
	ByID   map[string]*fileState `json:"byID"`
}

// Store is one space's snapshot directory.
type Store struct {
	mu   sync.Mutex
	root string
	idx  indexFile
}

// Open opens or creates the store at root.
func Open(root string) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("empty snapshot root")
	}
	if err := os.MkdirAll(filepath.Join(root, "files"), 0o755); err != nil {
		return nil, err
	}
	s := &Store{root: root}
	s.idx = indexFile{ByPath: map[string]string{}, ByID: map[string]*fileState{}}
	raw, err := os.ReadFile(s.indexPath())
	if err == nil {
		if err := json.Unmarshal(raw, &s.idx); err != nil {
			return nil, fmt.Errorf("snapshot index: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if s.idx.ByPath == nil {
		s.idx.ByPath = map[string]string{}
	}
	if s.idx.ByID == nil {
		s.idx.ByID = map[string]*fileState{}
	}
	return s, nil
}

func (s *Store) indexPath() string { return filepath.Join(s.root, "index.json") }

func (s *Store) metaPath(id string) string {
	return filepath.Join(s.root, "files", id, "meta.jsonl")
}

func (s *Store) contentPath(id string, t time.Time) string {
	return filepath.Join(s.root, "files", id, fmt.Sprintf("%d.snap", t.UnixNano()))
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Store) saveIndexLocked() error {
	raw, err := json.MarshalIndent(&s.idx, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(s.indexPath(), append(raw, '\n'))
}

// Hash returns the content hash stored in snapshot metadata.
func Hash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// IDForPath returns the stable file ID already assigned to rel.
func (s *Store) IDForPath(rel string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.idx.ByPath[filepath.ToSlash(rel)]
	return id, ok
}

// EnsureID returns the file's stable ID, assigning one on first sight.
func (s *Store) EnsureID(rel string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	rel = filepath.ToSlash(rel)
	if id, ok := s.idx.ByPath[rel]; ok {
		return id
	}
	s.idx.Next++
	id := fmt.Sprintf("f%06d", s.idx.Next)
	s.idx.ByPath[rel] = id
	s.idx.ByID[id] = &fileState{Path: rel}
	_ = s.saveIndexLocked()
	return id
}

// State returns the last known scan state of rel.
func (s *Store) State(rel string) (size int64, modNano int64, hash string, lastSnapNano int64, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, found := s.idx.ByPath[filepath.ToSlash(rel)]
	if !found {
		return 0, 0, "", 0, false
	}
	st := s.idx.ByID[id]
	if st == nil {
		return 0, 0, "", 0, false
	}
	return st.Size, st.ModNano, st.Hash, st.LastSnapNano, true
}

// UpdateState records the file's current size, modification time and hash.
func (s *Store) UpdateState(rel string, size, modNano int64, hash string, lastSnap time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rel = filepath.ToSlash(rel)
	id, ok := s.idx.ByPath[rel]
	if !ok {
		return
	}
	st := s.idx.ByID[id]
	if st == nil {
		st = &fileState{Path: rel}
		s.idx.ByID[id] = st
	}
	st.Path = rel
	st.Size = size
	st.ModNano = modNano
	st.Hash = hash
	if !lastSnap.IsZero() {
		st.LastSnapNano = lastSnap.UnixNano()
	}
	_ = s.saveIndexLocked()
}

// Rename follows a rename or move, keeping the file's stable ID.
func (s *Store) Rename(oldRel, newRel string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	oldRel, newRel = filepath.ToSlash(oldRel), filepath.ToSlash(newRel)
	moved := false
	prefix := oldRel + "/"
	for rel, id := range s.idx.ByPath {
		if rel != oldRel && !strings.HasPrefix(rel, prefix) {
			continue
		}
		next := newRel + strings.TrimPrefix(rel, oldRel)
		delete(s.idx.ByPath, rel)
		s.idx.ByPath[next] = id
		if st := s.idx.ByID[id]; st != nil {
			st.Path = next
		}
		moved = true
	}
	if !moved {
		return false
	}
	_ = s.saveIndexLocked()
	return true
}

// AdoptByHash lets a renamed file keep its timeline when the rename event was
// missed: an unknown path whose content hash matches an existing ID whose old
// path no longer exists adopts that ID.
func (s *Store) AdoptByHash(rel, hash string, exists func(string) bool) (string, bool) {
	if hash == "" {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rel = filepath.ToSlash(rel)
	if _, ok := s.idx.ByPath[rel]; ok {
		return "", false
	}
	var foundID string
	matches := 0
	for id, st := range s.idx.ByID {
		if st == nil || st.Hash != hash {
			continue
		}
		if exists != nil && exists(st.Path) {
			continue
		}
		foundID = id
		matches++
	}
	if matches != 1 {
		return "", false
	}
	if st := s.idx.ByID[foundID]; st != nil {
		delete(s.idx.ByPath, st.Path)
		st.Path = rel
	}
	s.idx.ByPath[rel] = foundID
	_ = s.saveIndexLocked()
	return foundID, true
}

// List returns a file's snapshot metadata, oldest first.
func (s *Store) List(id string) ([]Meta, error) {
	if id == "" {
		return nil, nil
	}
	f, err := os.Open(s.metaPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Meta
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var m Meta
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			continue
		}
		if m.ID == "" {
			m.ID = id
		}
		out = append(out, m)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out, nil
}

// Read returns one snapshot's full content.
func (s *Store) Read(id string, m Meta) (string, error) {
	if id == "" {
		id = m.ID
	}
	raw, err := os.ReadFile(s.contentPath(id, m.Time))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// Save writes a snapshot's content and appends its metadata record.
func (s *Store) Save(id, rel, content string, t time.Time) (Meta, error) {
	if id == "" {
		return Meta{}, errors.New("empty file id")
	}
	if err := os.MkdirAll(filepath.Join(s.root, "files", id), 0o755); err != nil {
		return Meta{}, err
	}
	// Two snapshots must not share a content filename.
	for {
		if _, err := os.Stat(s.contentPath(id, t)); errors.Is(err, os.ErrNotExist) {
			break
		}
		t = t.Add(time.Millisecond)
	}
	meta := Meta{ID: id, Time: t, Size: int64(len(content)), Path: filepath.ToSlash(rel), Hash: Hash(content)}
	if err := writeAtomic(s.contentPath(id, t), []byte(content)); err != nil {
		return Meta{}, err
	}
	line, err := json.Marshal(meta)
	if err != nil {
		return Meta{}, err
	}
	f, err := os.OpenFile(s.metaPath(id), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return Meta{}, err
	}
	_, werr := f.Write(append(line, '\n'))
	cerr := f.Close()
	if werr != nil {
		return Meta{}, werr
	}
	if cerr != nil {
		return Meta{}, cerr
	}
	return meta, nil
}

// Prune removes snapshots older than retention and returns how many were
// removed.
func (s *Store) Prune(retention time.Duration, now time.Time) (int, error) {
	if retention <= 0 {
		return 0, nil
	}
	cutoff := now.Add(-retention)
	filesDir := filepath.Join(s.root, "files")
	entries, err := os.ReadDir(filesDir)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		id := ent.Name()
		metas, err := s.List(id)
		if err != nil || len(metas) == 0 {
			continue
		}
		var keep []Meta
		for _, m := range metas {
			if m.Time.Before(cutoff) {
				_ = os.Remove(s.contentPath(id, m.Time))
				removed++
				continue
			}
			keep = append(keep, m)
		}
		if len(keep) == len(metas) {
			continue
		}
		var b strings.Builder
		for _, m := range keep {
			line, _ := json.Marshal(m)
			b.Write(line)
			b.WriteByte('\n')
		}
		if err := writeAtomic(s.metaPath(id), []byte(b.String())); err != nil {
			return removed, err
		}
	}
	return removed, nil
}

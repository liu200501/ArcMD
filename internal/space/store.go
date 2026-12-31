package space

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
)

// Store reads and writes the state as JSON at a path, usually
// <config dir>/ArcMD/spaces.json.
type Store struct{ path string }

// NewStore returns a store of the file at path.
func NewStore(path string) *Store { return &Store{path: path} }

// Path returns the file the store keeps the state in.
func (s *Store) Path() string { return s.path }

// Load reads the state. A missing file is an empty state, not an error.
func (s *Store) Load() (*State, error) {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return &State{Version: CurrentVersion}, nil
	}
	if err != nil {
		return nil, err
	}
	var st State
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, fmt.Errorf("space: reading %s: %w", s.path, err)
	}
	if st.Version > CurrentVersion {
		return nil, fmt.Errorf("space: %s has version %d, newer than this ArcMD understands (%d)", s.path, st.Version, CurrentVersion)
	}
	st.migrate()
	st.Version = CurrentVersion
	if st.Active != "" && st.Active != ExternalID && st.Get(st.Active) != nil {
		st.LastRegularActive = st.Active
	}
	return &st, nil
}

// Save writes the state atomically. Keep the live state on the current
// schema, but only require v15/v16 on disk for features that survive a restart.
func (s *Store) Save(st *State) error {
	st.Version = CurrentVersion
	wire := *st.persistedCopy()
	hasLocks := slices.ContainsFunc(wire.Spaces, func(sp *Space) bool {
		return sp != nil && len(sp.ReadOnlyDocs) > 0
	})
	hasFolderStyles := slices.ContainsFunc(wire.Spaces, func(sp *Space) bool {
		return sp != nil && len(sp.FolderStyles) > 0
	})
	switch {
	case hasFolderStyles:
		wire.Version = 16
	case hasLocks:
		wire.Version = 15
	default:
		wire.Version = 14
	}
	b, err := json.MarshalIndent(&wire, "", "  ")
	if err != nil {
		return err
	}
	if wire.Version >= 15 {
		if err := s.backupBeforeLocks(); err != nil {
			return fmt.Errorf("space: backing up %s before upgrading to v%d: %w", s.path, wire.Version, err)
		}
	}
	return fsutil.WriteFileAtomic(s.path, append(b, '\n'), 0o644)
}

// Preserve the exact pre-upgrade bytes, including fields older clients know
// about. Never replace the first backup on later lock/unlock cycles.
func (s *Store) backupBeforeLocks() error {
	backup := s.path + ".pre-v15.bak"
	if info, err := os.Lstat(backup); err == nil {
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("invalid backup file %s", backup)
		}
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	old, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var header struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(old, &header); err != nil {
		return err
	}
	if header.Version >= 15 {
		return nil
	}
	return fsutil.CreateFileAtomic(backup, old, 0o600)
}

func (st *State) persistedCopy() *State {
	ext := st.Get(ExternalID)
	if ext == nil || (!ext.TemporarySpace && len(ext.TemporaryExternal) == 0) {
		return st
	}
	dropWholeExternal := ext.TemporarySpace && !ext.HasPermanentExternal()
	isDropped := func(spaceID, rel string) bool {
		if spaceID != ExternalID {
			return false
		}
		if dropWholeExternal {
			return true
		}
		return ext.TemporaryExternal[rel]
	}

	out := *st
	out.Spaces = make([]*Space, 0, len(st.Spaces))
	for _, sp := range st.Spaces {
		if sp == nil {
			continue
		}
		if sp == ext {
			if dropWholeExternal {
				continue
			}
			out.Spaces = append(out.Spaces, cloneExternalWithoutTemp(sp, ext.TemporaryExternal))
			continue
		}
		if sp.Split != nil && splitDropsAny(sp.Split, func(p SplitPane) bool { return isDropped(p.Space, p.Path) }) {
			cp := *sp
			cp.Split = cloneSplitWithout(sp.Split, func(p SplitPane) bool { return isDropped(p.Space, p.Path) })
			out.Spaces = append(out.Spaces, &cp)
			continue
		}
		out.Spaces = append(out.Spaces, sp)
	}

	if dropWholeExternal && out.Active == ExternalID {
		out.Active = ""
		if st.LastRegularActive != "" {
			for _, sp := range out.Spaces {
				if sp.ID == st.LastRegularActive {
					out.Active = sp.ID
					break
				}
			}
		}
		if out.Active == "" && len(out.Spaces) > 0 {
			out.Active = out.Spaces[0].ID
		}
	}

	if len(st.Favorites) > 0 {
		favs := make([]Favorite, 0, len(st.Favorites))
		for _, f := range st.Favorites {
			if !isDropped(f.Space, f.Path) {
				favs = append(favs, f)
			}
		}
		out.Favorites = favs
	}
	if len(st.Bookmarks) > 0 {
		bms := make([]Bookmark, 0, len(st.Bookmarks))
		for _, b := range st.Bookmarks {
			if !isDropped(b.Space, b.Path) {
				bms = append(bms, b)
			}
		}
		out.Bookmarks = bms
	}
	if len(st.BookmarkNoInherit) > 0 {
		noInherit := make(map[string]string, len(st.BookmarkNoInherit))
		for k, v := range st.BookmarkNoInherit {
			if sid, rel, ok := splitBookmarkDocKey(k); ok && isDropped(sid, rel) {
				continue
			}
			noInherit[k] = v
		}
		out.BookmarkNoInherit = noInherit
	}
	return &out
}

func cloneExternalWithoutTemp(sp *Space, temp map[string]bool) *Space {
	cp := *sp
	cp.ReadOnlyDocs = maps.Clone(sp.ReadOnlyDocs)
	cp.FolderStyles = cloneFolderStyles(sp.FolderStyles)
	for rel := range temp {
		delete(cp.ReadOnlyDocs, rel)
	}
	if len(sp.ExternalFiles) > 0 {
		cp.ExternalFiles = make(map[string]string, len(sp.ExternalFiles))
		for rel, full := range sp.ExternalFiles {
			if !temp[rel] {
				cp.ExternalFiles[rel] = full
			}
		}
	}
	if len(sp.Pins) > 0 {
		cp.Pins = make([]string, 0, len(sp.Pins))
		for _, p := range sp.Pins {
			if !temp[p] {
				cp.Pins = append(cp.Pins, p)
			}
		}
	}
	if len(sp.Order) > 0 {
		cp.Order = make(map[string][]string, len(sp.Order))
		for dir, items := range sp.Order {
			kept := make([]string, 0, len(items))
			for _, item := range items {
				if dir != "" || !temp[item] {
					kept = append(kept, item)
				}
			}
			if len(kept) > 0 {
				cp.Order[dir] = kept
			}
		}
	}
	if sp.Split != nil {
		cp.Split = cloneSplitWithout(sp.Split, func(p SplitPane) bool {
			return (p.Space == "" || p.Space == ExternalID) && temp[p.Path]
		})
	}
	if temp[cp.LastOpen] {
		cp.LastOpen = ""
	}
	return &cp
}

func splitDropsAny(s *Split, drop func(SplitPane) bool) bool {
	if s == nil {
		return false
	}
	for _, p := range s.Panes {
		if drop(p) {
			return true
		}
	}
	return false
}

func cloneSplitWithout(s *Split, drop func(SplitPane) bool) *Split {
	if s == nil {
		return nil
	}
	cp := *s
	cp.Panes = make([]SplitPane, len(s.Panes))
	for i, p := range s.Panes {
		if drop(p) {
			p.Space, p.Path = "", ""
		}
		cp.Panes[i] = p
	}
	return &cp
}

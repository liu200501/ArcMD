package trashbin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Ciao1019/ArcMD/internal/vault"
)

var errDifferentCopy = errors.New("trashbin: the original and the recovery copy differ")

// Matches reports whether the whole original is still in place after a trash
// error. A partial move must not discard the only copy of the missing files.
func (b Bin) Matches(it Item, original string) bool {
	saved, err := b.recoveryPath(it, original, false)
	if err != nil || checkTree(original, saved, nil) != nil {
		return false
	}
	if !it.Assets {
		return true
	}
	assets, err := vault.Resolve(it.sourceRoot, restoredAssetsRel(it, it.Path))
	return err == nil && checkTree(assets, filepath.Join(filepath.Dir(saved), "assets"), nil) == nil
}

// HasRecovery reports whether a system deletion left a usable recovery record.
func (b Bin) HasRecovery(it Item, original string, assets bool) bool {
	_, err := b.recoveryPath(it, original, assets)
	return err == nil
}

// RemoveBackedUp is for volumes without a system trash. Only a complete,
// restorable Recently Deleted entry can take its place. The caller must keep
// the entry on error, including if only part of a directory could be removed.
func (b Bin) RemoveBackedUp(it Item, original string, assets bool) error {
	saved, err := b.recoveryPath(it, original, assets)
	if err != nil {
		return err
	}
	// Refuse stale or incomplete copies before moving anything. Move the
	// original aside on its own volume so a new file at the old name cannot
	// be caught up in the removal. Check again against the actual object.
	if err := checkTree(original, saved, nil); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(original), ".arcmd-trash-*")
	if err != nil {
		return err
	}
	defer os.Remove(stage) // Only when empty. Never discard a failed rollback.
	moved := filepath.Join(stage, "original")
	if err := os.Rename(original, moved); err != nil {
		return err
	}
	// The copy or its restore record may have disappeared during the move.
	if _, err = b.recoveryPath(it, original, assets); err == nil {
		err = checkTree(moved, saved, os.Remove)
	}
	if err != nil {
		if back := putBack(moved, original); back != nil {
			return errors.Join(err, fmt.Errorf("trashbin: original retained at %s: %w", moved, back))
		}
		return err
	}
	return nil
}

// recoveryPath checks the restore record too. A leftover data file without
// item.json cannot be listed or restored from Recently Deleted.
func (b Bin) recoveryPath(it Item, original string, assets bool) (string, error) {
	if it.sourceRoot == "" || (assets && (!it.Assets || it.Dir)) {
		return "", errDifferentCopy
	}
	rel := it.Path
	if assets {
		rel = restoredAssetsRel(it, it.Path)
	}
	expected, err := vault.Resolve(it.sourceRoot, rel)
	if err != nil || expected != filepath.Clean(original) {
		return "", errDifferentCopy
	}
	dir, err := b.itemDir(it)
	if err != nil {
		return "", err
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return "", errDifferentCopy
	}
	meta := filepath.Join(dir, "item.json")
	if info, err := os.Lstat(meta); err != nil || !info.Mode().IsRegular() {
		return "", errDifferentCopy
	}
	data, err := os.ReadFile(meta)
	if err != nil {
		return "", err
	}
	var stored Item
	if err := json.Unmarshal(data, &stored); err != nil {
		return "", err
	}
	if stored.Path != it.Path || stored.Space != it.Space || stored.Dir != it.Dir ||
		stored.Assets != it.Assets || stored.AssetsRel != it.AssetsRel || stored.RestoredPath != "" ||
		!stored.Deleted.Equal(it.Deleted) {
		return "", errDifferentCopy
	}
	body := filepath.Join(dir, "item")
	info, err := os.Lstat(body)
	if err != nil || (it.Dir && !info.IsDir()) || (!it.Dir && !info.Mode().IsRegular()) {
		return "", errDifferentCopy
	}
	if it.Assets {
		images := filepath.Join(dir, "assets")
		if info, err := os.Lstat(images); err != nil || !info.IsDir() {
			return "", errDifferentCopy
		}
		if assets {
			return images, nil
		}
	}
	return body, nil
}

// checkTree compares both listings so a lost or newly created child, including
// a symlink skipped by copyAll, stops the fallback. Remove only verified leaves
// and empty directories. A file added during the walk makes os.Remove fail.
func checkTree(src, saved string, remove func(string) error) error {
	a, err := os.Lstat(src)
	if err != nil {
		return err
	}
	b, err := os.Lstat(saved)
	if err != nil {
		return err
	}
	switch {
	case a.IsDir() && b.IsDir():
		left, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		right, err := os.ReadDir(saved)
		if err != nil {
			return err
		}
		if len(left) != len(right) {
			return errDifferentCopy
		}
		for i, entry := range left {
			name := entry.Name()
			if name != right[i].Name() {
				return errDifferentCopy
			}
			if err := checkTree(filepath.Join(src, name), filepath.Join(saved, name), remove); err != nil {
				return err
			}
		}
	case a.Mode().IsRegular() && b.Mode().IsRegular() && a.Size() == b.Size():
		if err := compareFiles(src, saved); err != nil {
			return err
		}
	default:
		return errDifferentCopy
	}
	if remove != nil {
		return remove(src)
	}
	return nil
}

func compareFiles(src, saved string) error {
	a, err := os.Open(src)
	if err != nil {
		return err
	}
	defer a.Close()
	b, err := os.Open(saved)
	if err != nil {
		return err
	}
	defer b.Close()
	var left, right [32 * 1024]byte
	for {
		n, err := io.ReadFull(a, left[:])
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return err
		}
		m, other := io.ReadFull(b, right[:])
		if other != nil && other != io.EOF && other != io.ErrUnexpectedEOF {
			return other
		}
		if n != m || !bytes.Equal(left[:n], right[:m]) {
			return errDifferentCopy
		}
		if err != nil {
			return nil
		}
	}
}

//go:build !windows

package trashbin

import "os"

// Never rename a regular file over a new file created during removal.
func putBack(from, to string) error {
	info, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return os.Rename(from, to) // A directory cannot replace a file.
	}
	if err := os.Link(from, to); err != nil {
		return err
	}
	return os.Remove(from)
}

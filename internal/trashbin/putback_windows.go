package trashbin

import "golang.org/x/sys/windows"

// MoveFile, unlike os.Rename on Windows, never replaces an existing file.
func putBack(from, to string) error {
	src, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	dst, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFile(src, dst)
}

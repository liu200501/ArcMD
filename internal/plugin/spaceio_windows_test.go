package plugin

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// A file that another program has open stops a sync, and is named without its
// whole path and what Windows says.
func TestFolderSpacesOfAFileInUse(t *testing.T) {
	root := t.TempDir()
	full := filepath.Join(root, "封面.png")
	if err := os.WriteFile(full, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	spaces := NewFolderSpaces([]SpaceSnapshot{{ID: "sp1", Root: root}}, nil, func(_, _, _, _ string) error { return os.Remove(full) })
	const want = "不能读写「封面.png」，它可能正被别的程序使用。请关掉那个程序，再试一次。"
	for how, hold := range map[string]func(*testing.T, string) windows.Handle{"nobody else reads": lock, "others read": keep} {
		h := hold(t, full)
		if _, _, err := spaces.ReadFile("sp1", "封面.png"); how == "nobody else reads" && (err == nil || err.Error() != want) {
			t.Errorf("%s: reading it: %v", how, err)
		}
		if _, err := spaces.WriteFile("sp1", "封面.png", []byte("new"), sha256Hex([]byte("old")), 0); err == nil || err.Error() != want {
			t.Errorf("%s: writing it: %v", how, err)
		}
		if err := spaces.DeleteFile("sp1", "封面.png", ""); err == nil || err.Error() != want {
			t.Errorf("%s: deleting it: %v", how, err)
		}
		windows.CloseHandle(h)
		if b, err := os.ReadFile(full); err != nil || string(b) != "old" {
			t.Fatalf("%s: the file has %q, %v", how, b, err)
		}
	}
}

// keep opens the file at full so that others can read it only.
func keep(t *testing.T, full string) windows.Handle {
	t.Helper()
	name, err := windows.UTF16PtrFromString(full)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// lock has others not read the file at full either. To open it without sharing
// it does not do on every machine.
func lock(t *testing.T, full string) windows.Handle {
	t.Helper()
	h := keep(t, full)
	if err := windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1<<30, 0, &windows.Overlapped{}); err != nil {
		t.Fatal(err)
	}
	return h
}

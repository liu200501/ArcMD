package app

import (
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

// While a sync or a virus scanner has the file of a board, nobody else can read
// it. The board opens with all it has once the other is done, though its file
// did not change.
func TestEmbeddedBoardLockedForAMoment(t *testing.T) {
	b := embedBoard(t, boardFile, boardFile, boardWith(t, "one", "two"))
	b.a.wbCache = nil
	// Opening the file without sharing it does not keep others from reading it
	// on every machine, a lock on what is in it does.
	f, err := os.OpenFile(b.full, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1<<30, 0, &windows.Overlapped{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(b.full); err == nil {
		t.Fatal("setup: the file can be read")
	}
	opened := b.open()
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if opened {
		t.Error("a board that cannot be read opens")
	}
	settle(b.tt)
	if !b.open() {
		t.Fatal("the board does not open now that it can be read")
	}
	b.draw(40, nil)
	b.want("one", "two", "rectangle")
}

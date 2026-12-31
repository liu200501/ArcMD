//go:build windows

package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Windows renames no file that another program has open. A new document gets the
// name of its title once that is over.
func TestTitleNamesAFileThatWasInUse(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	a.renaming, a.renameSpace = a.doc.rel, a.doc.space.ID // so that it is saved first
	tt.Type("Plan")
	settle(tt)
	held, err := os.Open(filepath.Join(root(a), untitled+".md"))
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	a.renaming = ""
	a.modelChanged()
	settle(tt)
	if a.doc.rel != untitled+".md" || a.doc.hasUnsavedChanges() {
		t.Fatalf("setup: the file is %q", a.doc.rel)
	}
	held.Close()
	tt.Advance(2 * time.Second)
	settle(tt)
	if a.doc.rel != "Plan.md" {
		t.Errorf("the file is %q, want Plan.md", a.doc.rel)
	}
}

// That is also so when another document was made before it was over.
func TestTitleNamesAFileThatWasLeft(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	first := a.doc
	tt.Type("Plan")
	first.ed.LeavePreedit()
	if err := first.save(); err != nil {
		t.Fatal(err)
	}
	hold := func() *os.File {
		f, err := os.Open(filepath.Join(root(a), untitled+".md"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	held := hold()
	a.modelChanged()
	if tt.Frame(); first.nameAgain.IsZero() {
		t.Fatal("setup: the file was not to be renamed yet")
	}
	held.Close() // as something else does, and soon again
	tt.Type(" B")
	first.ed.LeavePreedit()
	if err := first.save(); err != nil {
		t.Fatal(err)
	}
	held = hold()
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	tt.Type("List")
	settle(tt)
	if a.doc == first || statBelow(root(a), untitled+".md") == nil {
		t.Fatalf("setup: %q shows", a.doc.rel)
	}
	tt.Advance(2 * time.Second) // it is still in use
	settle(tt)
	held.Close()
	tt.Advance(2 * time.Second)
	settle(tt)
	if a.doc.rel != "List.md" || statBelow(root(a), "Plan B.md") == nil || statBelow(root(a), untitled+".md") != nil {
		t.Errorf("%q shows, and Plan B.md is there: %v", a.doc.rel, statBelow(root(a), "Plan B.md") != nil)
	}
}

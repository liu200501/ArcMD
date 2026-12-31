package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/trashbin"
	"github.com/Ciao1019/ArcMD/internal/vault"
)

// noBinTrash answers the system trash like mygo does on Windows for a space
// on a WSL share (\\wsl.localhost\Ubuntu\...): there is no recycle bin there,
// and mygo refuses rather than let Windows delete the file for good.
func noBinTrash(p string) error {
	return fmt.Errorf("mygo: cannot move %s to the recycle bin: it would be deleted permanently", p)
}

// A delete in a space the system has no recycle bin for still works: the copy
// in Recently Deleted is the trash, so Undo and restoring bring the file back.
func TestTrashOnVolumeWithoutRecycleBin(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	const rel = "Journal/Ideas.md"
	was, err := vault.Read(sp.Root, rel)
	if err != nil {
		t.Fatal(err)
	}
	a.trashFile = noBinTrash
	settle(tt)

	a.trash(rel)
	tt.Frame()

	texts := strings.Join(tt.Texts(), "|")
	if strings.Contains(texts, "移到废纸篓失败") {
		t.Fatalf("the delete failed: %q", texts)
	}
	if !tt.HasText("已移到废纸篓") {
		t.Fatalf("no toast: %q", texts)
	}
	if _, err := os.Lstat(filepath.Join(sp.Root, filepath.FromSlash(rel))); !os.IsNotExist(err) {
		t.Fatalf("the file is still in the space: %v", err)
	}
	items, err := a.bin.List(time.Now())
	if err != nil || len(items) != 1 || items[0].Path != rel {
		t.Fatalf("Recently Deleted: %+v, %v", items, err)
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got, err := vault.Read(sp.Root, rel); err != nil || got != was {
		t.Fatalf("undo did not put it back: %q, %v", got, err)
	}
}

// Without a copy in Recently Deleted the file stays: a volume with no
// recycle bin must not delete it for good.
func TestTrashOnVolumeWithoutRecycleBinKeepsFileWithoutCopy(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	const rel = "录像.bin"
	full := filepath.Join(sp.Root, rel)
	if err := os.WriteFile(full, []byte("small\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(full, trashbin.MaxSize+1); err != nil {
		t.Fatal(err)
	}
	a.trashFile = noBinTrash
	settle(tt)

	a.trash(rel)
	tt.Frame()

	texts := strings.Join(tt.Texts(), "|")
	if !strings.Contains(texts, "移到废纸篓失败") || !strings.Contains(texts, "「录像.bin」所在的位置没有系统废纸篓") {
		t.Fatalf("the reason was not told: %q", texts)
	}
	if _, err := os.Lstat(full); err != nil {
		t.Fatalf("a file with no copy was deleted: %v", err)
	}
	if items, _ := a.bin.List(time.Now()); len(items) != 0 {
		t.Fatalf("Recently Deleted: %+v", items)
	}
}

// Windows removes a file for good when the recycle bin is turned off or too
// small, then reports the error. The copy in Recently Deleted is then all
// that is left, so it stays and the delete counts as done.
func TestTrashWhenWindowsDeletesInsteadOfRecycling(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	const rel = "Journal/Ideas.md"
	full := filepath.Join(sp.Root, filepath.FromSlash(rel))
	a.trashFile = func(p string) error {
		_ = os.RemoveAll(p)
		return fmt.Errorf("mygo: cannot move %s to the recycle bin: Windows deleted it permanently", p)
	}
	settle(tt)

	a.trash(rel)
	tt.Frame()

	texts := strings.Join(tt.Texts(), "|")
	if strings.Contains(texts, "移到废纸篓失败") || !tt.HasText("已移到废纸篓") {
		t.Fatalf("toast %q", texts)
	}
	if _, err := os.Lstat(full); !os.IsNotExist(err) {
		t.Fatalf("the file is still there: %v", err)
	}
	items, err := a.bin.List(time.Now())
	if err != nil || len(items) != 1 || items[0].Path != rel {
		t.Fatalf("Recently Deleted: %+v, %v", items, err)
	}
}

// The plugin path keeps a synced file the same way when there is no recycle bin.
func TestPluginTrashOnVolumeWithoutRecycleBin(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	const rel = "同步删除说明.md"
	full := filepath.Join(sp.Root, rel)
	if err := os.WriteFile(full, []byte("# 说明\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.trashFile = noBinTrash
	if err := a.trashPluginFile(sp.ID, sp.Name, sp.Root, rel); err != nil {
		t.Fatalf("plugin trash failed: %v", err)
	}
	if _, err := os.Lstat(full); !os.IsNotExist(err) {
		t.Fatalf("the synced file is still there: %v", err)
	}
	items, err := a.bin.List(time.Now())
	if err != nil || len(items) != 1 || items[0].Path != rel {
		t.Fatalf("Recently Deleted: %+v, %v", items, err)
	}
}

func TestSystemTrashUnavailable(t *testing.T) {
	const p = `C:\a.md`
	const unc = `\\wsl.localhost\Ubuntu\a.md`
	const prefix = "mygo: cannot move " + p + " to the recycle bin: "
	for _, tc := range []struct {
		path                 string
		err                  error
		unavailable, deleted bool
	}{
		{p, nil, false, false},
		{unc, noBinTrash(unc), true, false},
		{p, errors.New(prefix + "Windows deleted it permanently"), true, true},
		{p, errors.New(prefix + "it is larger than the recycle bin (16 MB)"), true, false},
		{unc, errors.New("recycle bin: refusing to trash network UNC path"), true, false},
		{`\\?\C:\a.md`, errors.New("recycle bin: refusing to trash network UNC path"), false, false},
		{`\\?\UNC\server\share\a.md`, errors.New("recycle bin: refusing to trash network UNC path"), true, false},
		{p, errors.New(prefix + "The system cannot find the file specified."), false, false},
		{p, errors.New("busy"), false, false},
		{p, noBinTrash(unc), false, false},
		{p, errors.New(prefix + "it is larger than the recycle bin ( MB)"), false, false},
		{p, errors.New(prefix + "it would be deleted permanently: busy"), false, false},
		{p, errors.New("refusing to trash network UNC path: permission denied"), false, false},
	} {
		if got, deleted := systemTrashUnavailable(tc.path, tc.err); got != tc.unavailable || deleted != tc.deleted {
			t.Errorf("systemTrashUnavailable(%q, %v) = (%v, %v), want (%v, %v)", tc.path, tc.err, got, deleted, tc.unavailable, tc.deleted)
		}
	}
}

func TestTrashNoBinRefusesIncompleteFolder(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Bundle/a.md", "kept"); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(sp.Root, "Bundle", "link.md")
	if err := os.Symlink(filepath.FromSlash("../Journal/Ideas.md"), link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	a.trashFile = noBinTrash
	a.trash("Bundle")
	if _, err := os.Readlink(link); err != nil {
		t.Fatalf("lost link skipped by the backup: %v", err)
	}
	if got, err := vault.Read(sp.Root, "Bundle/a.md"); err != nil || got != "kept" {
		t.Fatalf("partial deletion: %q, %v", got, err)
	}
}

func TestTrashNoBinIgnoresFilename(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	const name = "would be deleted permanently.md"
	if err := vault.Write(sp.Root, name, "draft"); err != nil {
		t.Fatal(err)
	}
	a.trashFile = func(path string) error {
		return fmt.Errorf("mygo: cannot move %s to the recycle bin: Access is denied.", path)
	}
	a.trash(name)
	if got, err := vault.Read(sp.Root, name); err != nil || got != "draft" {
		t.Fatalf("removed on a permission error: %q, %v", got, err)
	}
}

func TestTrashNoBinPreservesEdits(t *testing.T) {
	for _, change := range []string{"rewrite", "recreate", "assets"} {
		t.Run(change, func(t *testing.T) {
			a, _ := newTestApp(t)
			sp := a.state.ActiveSpace()
			const note = "Unopened.md"
			const image = "Unopened.assets/photo.png"
			rel := note
			if change == "assets" {
				rel = image
			}
			for _, p := range []string{note, image} {
				if err := vault.Write(sp.Root, p, "old"); err != nil {
					t.Fatal(err)
				}
			}
			a.trashFile = func(p string) error {
				if filepath.Base(p) == note {
					if change == "recreate" {
						if err := os.Remove(p); err != nil {
							t.Fatal(err)
						}
					}
					if err := vault.Write(sp.Root, rel, "new"); err != nil {
						t.Fatal(err)
					}
					if change == "recreate" {
						return fmt.Errorf("mygo: cannot move %s to the recycle bin: Windows deleted it permanently", p)
					}
				}
				return noBinTrash(p)
			}
			a.trash(note)
			if got, err := vault.Read(sp.Root, rel); err != nil || got != "new" {
				t.Fatalf("lost newer content: %q %v", got, err)
			}
			if change != "rewrite" {
				items, err := a.bin.List(time.Now())
				if err != nil || len(items) != 1 {
					t.Fatalf("lost recovery copy: %v %v", items, err)
				}
				restored, err := a.restoreTrashItem(sp, items[0])
				if err != nil {
					t.Fatal(err)
				}
				if got, err := vault.Read(sp.Root, restored); err != nil || got != "old" {
					t.Fatalf("old note: %q %v", got, err)
				}
				if got, err := vault.Read(sp.Root, rel); err != nil || got != "new" {
					t.Fatalf("restore overwrote newer content: %q %v", got, err)
				}
			}
		})
	}
}

func TestTrashKeepsCopyOnPartialSystemFailure(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	for _, name := range []string{"a.md", "b.md"} {
		if err := vault.Write(sp.Root, "Bundle/"+name, name); err != nil {
			t.Fatal(err)
		}
	}
	a.trashFile = func(p string) error {
		if err := os.Remove(filepath.Join(p, "a.md")); err != nil {
			t.Fatal(err)
		}
		return errors.New("filesystem: I/O error")
	}
	a.trash("Bundle")
	items, err := a.bin.List(time.Now())
	if err != nil || len(items) != 1 {
		t.Fatalf("lost recovery copy after partial deletion: %v %v", items, err)
	}
	restored, err := a.restoreTrashItem(sp, items[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.md", "b.md"} {
		if got, err := vault.Read(sp.Root, restored+"/"+name); err != nil || got != name {
			t.Fatalf("restored %s: %q %v", name, got, err)
		}
	}
}

func TestTrashNoBinCrossVolumeCopyDoesNotAuthorizeRemoval(t *testing.T) {
	a, _ := newTestApp(t)
	src := a.state.ActiveSpace()
	dst := a.state.Add("Other", t.TempDir())
	const name = "Journal/Ideas.md"
	went, err := a.relocate(src, name, dst, func(root, rel string) (string, bool, error) {
		data, err := vault.Read(root, rel)
		if err != nil {
			return "", false, err
		}
		return "Ideas.md", true, vault.Write(dst.Root, "Ideas.md", data)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(src.Root, name, "newer"); err != nil {
		t.Fatal(err)
	}
	a.trashFile = noBinTrash
	_, err = a.movedAcross(src, name, dst, went)
	if data, readErr := vault.Read(src.Root, name); readErr != nil || data != "newer" {
		t.Errorf("removed changed source on copy, read %q %v, operation error %v", data, readErr, err)
	}
}

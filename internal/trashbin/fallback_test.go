package trashbin

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRemoveBackedUpChecksBothTreesAndRecord(t *testing.T) {
	for _, what := range []string{"missing copy", "missing record", "same length rewrite", "new child", "missing child", "other path", "old record"} {
		t.Run(what, func(t *testing.T) {
			root, bin := t.TempDir(), Bin{Dir: t.TempDir()}
			write(t, root, "Note/a.md", "old")
			write(t, root, "Note/b.md", "bee")
			it, err := bin.Add("id", "Space", root, "Note", time.Now())
			if err != nil {
				t.Fatal(err)
			}
			src := filepath.Join(root, "Note")
			switch what {
			case "missing copy":
				err = os.Remove(filepath.Join(bin.Dir, it.ID, "item", "a.md"))
			case "missing record":
				err = os.Remove(filepath.Join(bin.Dir, it.ID, "item.json"))
			case "same length rewrite":
				write(t, root, "Note/a.md", "new")
			case "new child":
				write(t, root, "Note/c.md", "extra")
			case "missing child":
				err = os.Remove(filepath.Join(src, "b.md"))
			case "other path":
				write(t, root, "Other/a.md", "old")
				write(t, root, "Other/b.md", "bee")
				src = filepath.Join(root, "Other")
			case "old record":
				items, listErr := bin.List(time.Now())
				if listErr != nil || len(items) != 1 {
					t.Fatalf("%v %v", items, listErr)
				}
				it = items[0]
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := bin.RemoveBackedUp(it, src, false); err == nil {
				t.Fatal("accepted an unverified original or recovery copy")
			}
			if _, err := os.Lstat(filepath.Join(src, "a.md")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRemoveBackedUpRestoresFolderAndCompanion(t *testing.T) {
	for _, rel := range []string{"Note", "Note.md"} {
		t.Run(rel, func(t *testing.T) {
			root, bin := t.TempDir(), Bin{Dir: t.TempDir()}
			body, images := "Note/body.md", "Note/assets"
			if rel == "Note.md" {
				body, images = rel, "assets/Note"
			}
			text := strings.Repeat("body", 8192) + "!"
			write(t, root, body, text)
			write(t, root, images+"/pic.png", "image")
			var companion string
			if body == rel {
				companion = images
			}
			it, err := bin.AddWithAssets("id", "Space", root, rel, companion, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			src := filepath.Join(root, rel)
			if !bin.Matches(it, src) {
				t.Fatal("cannot verify complete backup")
			}
			if err := bin.RemoveBackedUp(it, src, false); err != nil {
				t.Fatal(err)
			}
			if it.Assets {
				if err := bin.RemoveBackedUp(it, filepath.Join(root, images), true); err != nil {
					t.Fatal(err)
				}
			}
			for _, file := range []string{body, images + "/pic.png"} {
				if _, err := os.Lstat(filepath.Join(root, file)); !os.IsNotExist(err) {
					t.Fatalf("%s still present: %v", file, err)
				}
			}
			if restored, err := bin.Restore(it, root); err != nil || restored != rel {
				t.Fatalf("%q, %v", restored, err)
			}
			for file, want := range map[string]string{body: text, images + "/pic.png": "image"} {
				data, err := os.ReadFile(filepath.Join(root, file))
				if err != nil || string(data) != want {
					t.Fatalf("wrong content after restoring %s: %v", file, err)
				}
			}
		})
	}
}

func TestMatchesIncludesCompanion(t *testing.T) {
	root, bin := t.TempDir(), Bin{Dir: t.TempDir()}
	write(t, root, "Notes/A.md", "unchanged")
	write(t, root, "Notes/A.assets/img.png", "only copy")
	it, err := bin.Add("id", "Space", root, "Notes/A.md", time.Now())
	if err != nil || !it.Assets {
		t.Fatalf("%+v %v", it, err)
	}
	if err := os.Remove(filepath.Join(root, "Notes", "A.assets", "img.png")); err != nil {
		t.Fatal(err)
	}
	if bin.Matches(it, filepath.Join(root, "Notes", "A.md")) {
		t.Fatal("missing asset treated as unchanged")
	}
}

func TestCheckTreePartialRemovalKeepsRecoveryCopy(t *testing.T) {
	root, bin := t.TempDir(), Bin{Dir: t.TempDir()}
	write(t, root, "Note/a.md", "first")
	write(t, root, "Note/b.md", "second")
	it, err := bin.Add("id", "Space", root, "Note", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(root, "Note")
	err = checkTree(src, filepath.Join(bin.Dir, it.ID, "item"), func(p string) error {
		if filepath.Base(p) == "b.md" {
			return os.ErrPermission
		}
		return os.Remove(p)
	})
	if !errors.Is(err, os.ErrPermission) || bin.Matches(it, src) {
		t.Fatalf("partial removal reported a complete original: %v", err)
	}
	restored, err := bin.Restore(it, root)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(root, restored, "a.md")); err != nil || string(data) != "first" {
		t.Fatalf("lost earlier file: %q %v", data, err)
	}
}

func TestPutBackPreservesReplacement(t *testing.T) {
	root := t.TempDir()
	write(t, root, "staged", "original")
	write(t, root, "note", "replacement")
	src, dst := filepath.Join(root, "staged"), filepath.Join(root, "note")
	if err := putBack(src, dst); err == nil {
		t.Fatal("overwrote occupied destination")
	}
	for file, want := range map[string]string{src: "original", dst: "replacement"} {
		if data, err := os.ReadFile(file); err != nil || string(data) != want {
			t.Fatalf("%s: %q %v", file, data, err)
		}
	}
}

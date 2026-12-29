package spacegit

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestVersionsOfAFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	must(t, Init(dir))
	must(t, SetAuthor(dir, "Alice", "a@e.com"))
	check := func(v *Versions, rel, before, after string) {
		t.Helper()
		for _, side := range []struct {
			read func(string) ([]byte, bool, error)
			want string
		}{{v.Old, before}, {v.New, after}} {
			data, ok, err := side.read(rel)
			must(t, err)
			if got := string(data); got != side.want || ok != (side.want != "") {
				t.Fatalf("%s: want %q, got %q (%t)", rel, side.want, got, ok)
			}
		}
	}
	open := func(hash string) *Versions {
		t.Helper()
		v, err := OpenVersions(dir, hash)
		must(t, err)
		return v
	}

	writeTestFile(t, dir, "a/doc.md", "one\n")
	check(open(""), "a/doc.md", "", "one\n") // nothing is committed yet
	first, err := CommitAll(dir, "first", "", "", "")
	must(t, err)
	writeTestFile(t, dir, "a/doc.md", "two\n")
	writeTestFile(t, dir, "new.md", "new\n")
	second, err := CommitAll(dir, "second", "", "", "")
	must(t, err)
	writeTestFile(t, dir, "a/doc.md", "three\n")
	must(t, os.Remove(filepath.Join(dir, "new.md")))

	check(open(""), "a/doc.md", "two\n", "three\n")
	check(open(""), "new.md", "new\n", "")
	check(open(""), "none.md", "", "")
	check(open(second.Hash), "a/doc.md", "one\n", "two\n")
	check(open(second.Hash), "new.md", "", "new\n")
	check(open(first.Hash), "a/doc.md", "", "one\n") // it has no parent

	if _, _, err := open("").New("../outside.md"); err == nil {
		t.Fatal("want an error for a path outside of the space")
	}
	if _, err := OpenVersions(dir, "0123456789012345678901234567890123456789"); err == nil {
		t.Fatal("want an error for a commit that is not there")
	}
}

func TestFilesThatTwoVersionsDoNotShare(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	must(t, Init(dir))
	for _, rel := range []string{"same.md", "a/changed.md", "gone.md"} {
		writeTestFile(t, dir, rel, "one\n")
	}
	first, err := CommitAll(dir, "first", "", "Alice", "a@e.com")
	must(t, err)
	writeTestFile(t, dir, "a/changed.md", "two\n")
	writeTestFile(t, dir, "b/new.md", "new\n")
	must(t, os.Remove(filepath.Join(dir, "gone.md")))
	second, err := CommitAll(dir, "second", "", "Alice", "a@e.com")
	must(t, err)

	for _, pair := range [][2]string{{first.Hash, second.Hash}, {second.Hash, first.Hash}} {
		files, err := FilesBetween(dir, pair[0], pair[1])
		must(t, err)
		if slices.Sort(files); !slices.Equal(files, []string{"a/changed.md", "b/new.md", "gone.md"}) {
			t.Fatalf("got %q", files)
		}
	}
	if files, err := FilesBetween(dir, second.Hash, second.Hash); err != nil || len(files) != 0 {
		t.Fatalf("got %q: %v", files, err)
	}
}

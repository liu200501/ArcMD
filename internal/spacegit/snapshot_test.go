package spacegit

import (
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
)

func TestWriteSnapshotBranchDoesNotTouchWorktreeOrHead(t *testing.T) {
	root := t.TempDir()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	repo, err := openRepo(root)
	if err != nil {
		t.Fatal(err)
	}
	headBefore, err := repo.Reference(plumbing.HEAD, false)
	if err != nil {
		t.Fatal(err)
	}
	t1 := time.Now().Add(-time.Minute)
	if _, err := WriteSnapshotBranch(root, "5min", map[string][]byte{".arcmd-snapshots/s/f1/1.md": []byte("one")}, "first", t1); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteSnapshotBranch(root, "5min", map[string][]byte{".arcmd-snapshots/s/f1/2.md": []byte("two")}, "second", t1.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	headAfter, err := repo.Reference(plumbing.HEAD, false)
	if err != nil {
		t.Fatal(err)
	}
	if headBefore.Target() != headAfter.Target() {
		t.Fatal("snapshot branch moved HEAD")
	}
	ref, err := repo.Reference(plumbing.NewBranchReferenceName("5min"), true)
	if err != nil {
		t.Fatal(err)
	}
	commit, err := repo.CommitObject(ref.Hash())
	if err != nil {
		t.Fatal(err)
	}
	if len(commit.ParentHashes) != 1 {
		t.Fatalf("snapshot commit parents = %d, want 1", len(commit.ParentHashes))
	}
	tree, err := commit.Tree()
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		".arcmd-snapshots/s/f1/1.md": "one",
		".arcmd-snapshots/s/f1/2.md": "two",
	} {
		f, err := tree.File(name)
		if err != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
		got, err := f.Contents()
		if err != nil || got != want {
			t.Fatalf("%s = %q, %v; want %q", name, got, err, want)
		}
	}
}

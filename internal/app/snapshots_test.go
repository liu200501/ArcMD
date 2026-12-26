package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSnapshotScanSkipsUnchangedAndDefersUnstableWrites(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	rel := "SnapshotNote.md"
	full := filepath.Join(sp.Root, rel)
	if err := os.WriteFile(full, []byte("first"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	// A file written just now is still being written: defer it.
	if delay := a.scanSnapshots(now); delay <= 0 {
		t.Fatal("freshly written file was not deferred")
	}
	old := now.Add(-time.Minute)
	if err := os.Chtimes(full, old, old); err != nil {
		t.Fatal(err)
	}
	a.scanSnapshots(now)
	store := a.snapshotStore(sp, false)
	id, ok := store.IDForPath(rel)
	if !ok {
		t.Fatal("snapshot did not assign a file ID")
	}
	metas, err := store.List(id)
	if err != nil || len(metas) != 1 {
		t.Fatalf("metas = %v, %v; want 1", metas, err)
	}
	// No change: no empty snapshot.
	a.scanSnapshots(now.Add(time.Second))
	metas, _ = store.List(id)
	if len(metas) != 1 {
		t.Fatalf("unchanged file produced a snapshot: %d", len(metas))
	}
	// Changed content: a second snapshot is recorded.
	if err := os.WriteFile(full, []byte("second"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(full, old, old); err != nil {
		t.Fatal(err)
	}
	a.scanSnapshots(now.Add(2 * time.Second))
	metas, _ = store.List(id)
	if len(metas) != 2 {
		t.Fatalf("changed file snapshots = %d, want 2", len(metas))
	}
}

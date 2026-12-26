package snapshots

import (
	"testing"
	"time"
)

func TestStoreSaveListReadRenameAndPrune(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id := st.EnsureID("Notes/A.md")
	if id == "" || st.EnsureID("Notes/A.md") != id {
		t.Fatal("file ID is not stable")
	}
	t1 := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	t2 := t1.Add(time.Hour)
	m1, err := st.Save(id, "Notes/A.md", "first", t1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Save(id, "Notes/A.md", "second", t2); err != nil {
		t.Fatal(err)
	}
	st.UpdateState("Notes/A.md", 6, 42, Hash("second"), t2)
	metas, err := st.List(id)
	if err != nil || len(metas) != 2 {
		t.Fatalf("List = %v, %v", metas, err)
	}
	if metas[0].Time.After(metas[1].Time) {
		t.Fatal("metadata is not oldest first")
	}
	got, err := st.Read(id, m1)
	if err != nil || got != "first" {
		t.Fatalf("Read = %q, %v", got, err)
	}
	if !st.Rename("Notes/A.md", "Notes/B.md") {
		t.Fatal("rename did not follow the file ID")
	}
	if gotID, ok := st.IDForPath("Notes/B.md"); !ok || gotID != id {
		t.Fatalf("renamed ID = %q, %v", gotID, ok)
	}
	if _, ok := st.IDForPath("Notes/A.md"); ok {
		t.Fatal("old path still mapped")
	}
	removed, err := st.Prune(90*time.Minute, t2.Add(90*time.Minute))
	if err != nil || removed != 1 {
		t.Fatalf("Prune removed %d, %v; want 1", removed, err)
	}
	metas, err = st.List(id)
	if err != nil || len(metas) != 1 {
		t.Fatalf("after prune: %v, %v", metas, err)
	}
}

func TestStoreAdoptByHashKeepsTimelineAfterMissedRename(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id := st.EnsureID("Old.md")
	content := "same content"
	if _, err := st.Save(id, "Old.md", content, time.Now()); err != nil {
		t.Fatal(err)
	}
	st.UpdateState("Old.md", int64(len(content)), 1, Hash(content), time.Now())
	got, ok := st.AdoptByHash("New.md", Hash(content), func(oldRel string) bool { return false })
	if !ok || got != id {
		t.Fatalf("AdoptByHash = %q, %v; want %q", got, ok, id)
	}
	if gotID, ok := st.IDForPath("New.md"); !ok || gotID != id {
		t.Fatalf("new path ID = %q, %v", gotID, ok)
	}
}

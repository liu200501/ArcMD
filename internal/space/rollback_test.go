package space

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func savedSpaces(t *testing.T, path string, version int) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var wire State
	if err := json.Unmarshal(raw, &wire); err != nil || wire.Version != version {
		t.Fatalf("wanted v%d, got %s (%v)", version, raw, err)
	}
	if version == 14 && bytes.Contains(raw, []byte(`"readOnlyDocs"`)) {
		t.Fatalf("lock metadata in v14: %s", raw)
	}
	return raw
}

func TestSpaceFileVersionTracksPersistentLocks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spaces.json")
	store := NewStore(path)
	st := &State{}
	work := st.Add("Work", "/work")
	home := st.Add("Home", "/home")
	work.LastOpen = "Today.md"
	st.ToggleFavorite(work.ID, work.LastOpen)
	save := func(v int) []byte {
		t.Helper()
		if err := store.Save(st); err != nil {
			t.Fatal(err)
		}
		if st.Version != CurrentVersion {
			t.Fatalf("wire version leaked into live state: %d", st.Version)
		}
		return savedSpaces(t, path, v)
	}
	previous := save(14)
	backup := path + ".pre-v15.bak"
	if _, err := os.Stat(backup); !os.IsNotExist(err) {
		t.Fatal("writing an unlocked file is not a format upgrade")
	}
	home.SetReadOnly("Plan.md", true)
	save(15)
	if got := savedSpaces(t, backup, 14); !bytes.Equal(got, previous) {
		t.Fatalf("backup differs from the pre-lock file: %s", got)
	}
	loaded, err := NewStore(path).Load()
	if err != nil || !loaded.Get(home.ID).IsReadOnly("Plan.md") || !loaded.IsFavorite(work.ID, "Today.md") {
		t.Fatalf("lock or favorite lost on restart: %+v, %v", loaded, err)
	}
	work.SetReadOnly("Today.md", true)
	home.SetReadOnly("Plan.md", false)
	save(15)
	st.Forget(work.ID, "Today.md")
	save(14)
	home.SetReadOnly("Plan.md", true)
	save(15)
	if got := savedSpaces(t, backup, 14); !bytes.Equal(got, previous) {
		t.Fatal("a later lock replaced the upgrade backup")
	}
	home.SetReadOnly("Plan.md", false)
	save(14)
}

func TestTransientLocksDoNotRequireSpaceUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spaces.json")
	st := &State{}
	st.Add("Main", t.TempDir())
	ext := st.EnsureExternal("External", t.TempDir())
	ext.AddExternal(filepath.Join(t.TempDir(), "saved.md"))
	tmp := ext.AddExternalTemporary(filepath.Join(t.TempDir(), "temporary.md"))
	ext.SetReadOnly(tmp, true)
	if err := NewStore(path).Save(st); err != nil {
		t.Fatal(err)
	}
	savedSpaces(t, path, 14)
	if !ext.IsReadOnly(tmp) {
		t.Fatal("save unlocked a temporary external document")
	}
}

func TestSpaceUpgradeBackupFailurePreservesOriginal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spaces.json")
	raw := []byte(`{"version":14,"spaces":[{"id":"a","name":"A","root":"/a"}]}`)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewStore(path)
	st, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	st.Get("a").SetReadOnly("doc.md", true)
	if err := os.Mkdir(path+".pre-v15.bak", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(st); err == nil {
		t.Fatal("overwrote spaces.json without a usable backup")
	}
	if got := savedSpaces(t, path, 14); !bytes.Equal(got, raw) {
		t.Fatal("failed upgrade changed the original")
	}
}

func TestResaveUnlockedV15AsV14(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spaces.json")
	raw := []byte(`{"version":15,"active":"a","spaces":[{"id":"a","name":"A","root":"/a","readOnlyDocs":{"old.md":false}}]}`)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewStore(path)
	st, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(st); err != nil {
		t.Fatal(err)
	}
	savedSpaces(t, path, 14)
}

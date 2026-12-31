package space

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestFolderStylePersistenceAndVersions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spaces.json")
	store := NewStore(path)
	st := &State{}
	work := st.Add("Work", "/work")

	checkWireVersion := func(want int) {
		t.Helper()
		if err := store.Save(st); err != nil {
			t.Fatal(err)
		}
		if st.Version != CurrentVersion {
			t.Fatalf("live version = %d, want %d", st.Version, CurrentVersion)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var wire State
		if err := json.Unmarshal(raw, &wire); err != nil {
			t.Fatal(err)
		}
		if wire.Version != want {
			t.Fatalf("wire version = %d, want %d (raw=%s)", wire.Version, want, raw)
		}
	}

	// Plain space stays v14.
	checkWireVersion(14)

	// Adding only read-only lock uses v15.
	work.SetReadOnly("Note.md", true)
	checkWireVersion(15)

	// Adding folder style upgrades wire version to v16.
	work.SetFolderColor("Projects", "amber")
	work.SetFolderIcon("Projects", "🚀", "")
	work.SetFolderIcon("Archive", "📦", "archive") // symbol wins over emoji
	work.SetFolderColor("Invalid", "neon-pink")   // invalid color ignored
	if got := work.FolderStyleOf("Invalid"); !got.Empty() {
		t.Fatalf("invalid color should normalize to empty, got %+v", got)
	}
	if got := work.FolderStyleOf("Archive"); got.Icon != "" || got.Symbol != "archive" {
		t.Fatalf("symbol should override emoji, got %+v", got)
	}
	checkWireVersion(16)

	// Reload preserves styles.
	loaded, err := NewStore(path).Load()
	if err != nil {
		t.Fatal(err)
	}
	lw := loaded.Get(work.ID)
	if got := lw.FolderStyleOf("Projects"); got.Color != "amber" || got.Icon != "🚀" || got.Symbol != "" {
		t.Fatalf("reloaded Projects style = %+v", got)
	}
	if got := lw.FolderStyleOf("Archive"); got.Symbol != "archive" || got.Icon != "" {
		t.Fatalf("reloaded Archive style = %+v", got)
	}

	// Clearing folder styles drops wire version back down.
	work.SetFolderColor("Projects", "")
	work.SetFolderIcon("Projects", "", "")
	work.SetFolderIcon("Archive", "", "")
	if work.FolderStyles != nil {
		t.Fatalf("expected nil FolderStyles after clearing, got %+v", work.FolderStyles)
	}
	checkWireVersion(15)

	work.SetReadOnly("Note.md", false)
	checkWireVersion(14)
}

func TestFolderStyleFollowsRenameMoveAndForget(t *testing.T) {
	st := &State{}
	a := st.Add("A", "/a")
	b := st.Add("B", "/b")

	a.SetFolderColor("Projects", "blue")
	a.SetFolderIcon("Projects", "", "layers")
	a.SetFolderColor("Projects/Sub", "green")
	a.SetFolderIcon("Projects/Sub", "🌱", "")
	a.SetFolderColor("Other", "red")

	st.Renamed(a.ID, "Projects", "Work")
	if got := a.FolderStyleOf("Work"); got.Color != "blue" || got.Symbol != "layers" {
		t.Fatalf("renamed Work style = %+v", got)
	}
	if got := a.FolderStyleOf("Work/Sub"); got.Color != "green" || got.Icon != "🌱" {
		t.Fatalf("renamed Work/Sub style = %+v", got)
	}
	if !a.FolderStyleOf("Projects").Empty() || !a.FolderStyleOf("Projects/Sub").Empty() {
		t.Fatalf("stale keys left after rename: %+v", a.FolderStyles)
	}

	st.MovedAcross(a.ID, "Work", b.ID, "Imported/Work")
	if got := b.FolderStyleOf("Imported/Work"); got.Color != "blue" || got.Symbol != "layers" {
		t.Fatalf("moved Work style = %+v", got)
	}
	if got := b.FolderStyleOf("Imported/Work/Sub"); got.Color != "green" || got.Icon != "🌱" {
		t.Fatalf("moved Work/Sub style = %+v", got)
	}
	if !a.FolderStyleOf("Work").Empty() || !a.FolderStyleOf("Work/Sub").Empty() {
		t.Fatalf("source still has moved styles: %+v", a.FolderStyles)
	}

	st.Forget(b.ID, "Imported/Work")
	if len(b.FolderStyles) != 0 {
		t.Fatalf("expected forgotten styles cleared, got %+v", b.FolderStyles)
	}
	if got := a.FolderStyleOf("Other"); got.Color != "red" {
		t.Fatalf("unrelated style affected: %+v", got)
	}
}

func TestFolderStyleMigrateCleansInvalidEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spaces.json")
	raw := []byte(`{"version":16,"active":"a","spaces":[{"id":"a","name":"A","root":"/a","folderStyles":{"bad":{"color":"nope"},"sym":{"icon":"x","symbol":"star"},"empty":{}}}]}`)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := NewStore(path).Load()
	if err != nil {
		t.Fatal(err)
	}
	sp := st.Get("a")
	if len(sp.FolderStyles) != 1 {
		t.Fatalf("expected 1 cleaned style, got %+v", sp.FolderStyles)
	}
	if got := sp.FolderStyleOf("sym"); got.Icon != "" || got.Symbol != "star" {
		t.Fatalf("expected normalized symbol style, got %+v", got)
	}
}

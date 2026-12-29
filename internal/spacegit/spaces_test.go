package spacegit

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/database"
)

func TestSpacesManifestReadWriteAndThreeWayMerge(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	base := SpacesManifest{
		Version: 1,
		Spaces: map[string]SpaceManifestEntry{
			"Personal": {
				ID:    "sp-personal",
				Name:  "个人笔记",
				Icon:  "🌱",
				Color: "#F29DAB",
			},
			"Old": {
				ID:   "sp-old",
				Name: "旧空间",
			},
		},
	}

	changed, err := WriteSpacesManifest(dir, base)
	if err != nil || !changed {
		t.Fatalf("first WriteSpacesManifest: changed=%v err=%v", changed, err)
	}
	changed, err = WriteSpacesManifest(dir, base)
	if err != nil || changed {
		t.Fatalf("idempotent WriteSpacesManifest should report changed=false: changed=%v err=%v", changed, err)
	}
	got, ok, err := ReadSpacesManifest(dir)
	if err != nil || !ok || len(got.Spaces) != 2 || got.Spaces["Personal"].Name != "个人笔记" {
		t.Fatalf("ReadSpacesManifest: ok=%v err=%v got=%+v", ok, err, got)
	}

	// Device A renames Personal, adds Work, and deletes Old.
	local := SpacesManifest{
		Version: 1,
		Spaces: map[string]SpaceManifestEntry{
			"Personal": {
				ID:    "sp-personal",
				Name:  "整理文档",
				Icon:  "🌱",
				Color: "#F29DAB",
			},
			"Work": {
				ID:     "sp-work",
				Name:   "工作空间",
				Symbol: "briefcase",
				Color:  "#2563EB",
			},
		},
	}
	// Device B pins a file in Personal, adds Reading, and leaves Old unchanged.
	remote := SpacesManifest{
		Version: 1,
		Spaces: map[string]SpaceManifestEntry{
			"Personal": {
				ID:    "sp-personal",
				Name:  "个人笔记",
				Icon:  "🌱",
				Color: "#F29DAB",
				Pins:  []string{"Welcome.md"},
			},
			"Old": {
				ID:   "sp-old",
				Name: "旧空间",
			},
			"Reading": {
				ID:   "sp-reading",
				Name: "阅读",
				Icon: "📚",
			},
		},
	}

	bRaw, _ := EncodeSpacesManifest(base)
	lRaw, _ := EncodeSpacesManifest(local)
	rRaw, _ := EncodeSpacesManifest(remote)
	mergedRaw, ok := MergeSpacesManifest(string(bRaw), string(lRaw), string(rRaw))
	if !ok {
		t.Fatal("MergeSpacesManifest returned ok=false")
	}
	merged, err := DecodeSpacesManifest([]byte(mergedRaw))
	if err != nil {
		t.Fatalf("DecodeSpacesManifest: %v", err)
	}
	if _, exists := merged.Spaces["Old"]; exists {
		t.Fatalf("expected untouched Old deleted by local to be removed: %+v", merged.Spaces)
	}
	if merged.Spaces["Work"].Name != "工作空间" || merged.Spaces["Reading"].Name != "阅读" {
		t.Fatalf("expected both newly added spaces to survive: %+v", merged.Spaces)
	}
	p := merged.Spaces["Personal"]
	if p.Name != "整理文档" || len(p.Pins) != 1 || p.Pins[0] != "Welcome.md" {
		t.Fatalf("expected field-level merge on Personal, got %+v", p)
	}
}

func TestMultiSpaceNestedArcmdIgnoredAndPullAutoMergesManifest(t *testing.T) {
	t.Parallel()
	a, b := remotePair(t)

	// Nested .arcmd directories inside individual Space subfolders must never appear as changes.
	writeTestFile(t, a, "Personal/Welcome.md", "# Welcome\n")
	writeTestFile(t, a, "Personal/.arcmd/history/Welcome.md/1.md", "# Snapshot\n")
	writeTestFile(t, a, "Work/Plan.md", "# Plan\n")
	writeTestFile(t, a, "Work/.arcmd/templates/Daily.md", "# {{date}}\n")
	_, err := WriteSpacesManifest(a, SpacesManifest{
		Version: 1,
		Spaces: map[string]SpaceManifestEntry{
			"Personal": {ID: "p1", Name: "个人"},
			"Work":     {ID: "w1", Name: "工作"},
		},
	})
	must(t, err)

	snap, err := Status(a)
	must(t, err)
	for _, ch := range snap.Changes {
		if ch.Path == "Personal/.arcmd/history/Welcome.md/1.md" || ch.Path == "Work/.arcmd/templates/Daily.md" {
			t.Fatalf("nested .arcmd path leaked into Status: %+v", snap.Changes)
		}
	}
	_, err = CommitAll(a, "Initial spaces", "", "Alice", "alice@example.com")
	must(t, err)
	push(t, a)
	pull(t, b)

	// Concurrent edits to different Spaces + manifest on A and B must auto-merge cleanly on Pull.
	writeTestFile(t, a, "Archive/Note.md", "# Archive\n")
	_, err = WriteSpacesManifest(a, SpacesManifest{
		Version: 1,
		Spaces: map[string]SpaceManifestEntry{
			"Personal": {ID: "p1", Name: "个人（改名）"},
			"Work":     {ID: "w1", Name: "工作"},
			"Archive":  {ID: "a1", Name: "归档"},
		},
	})
	must(t, err)
	_, err = CommitAll(a, "Add Archive on A", "", "Alice", "alice@example.com")
	must(t, err)
	push(t, a)

	writeTestFile(t, b, "Reading/Book.md", "# Book\n")
	_, err = WriteSpacesManifest(b, SpacesManifest{
		Version: 1,
		Spaces: map[string]SpaceManifestEntry{
			"Personal": {ID: "p1", Name: "个人", Icon: "🌿"},
			"Work":     {ID: "w1", Name: "工作"},
			"Reading":  {ID: "r1", Name: "阅读"},
		},
	})
	must(t, err)
	_, err = CommitAll(b, "Add Reading on B", "", "Bob", "bob@example.com")
	must(t, err)

	name, url, err := GetRemote(b)
	must(t, err)
	res, err := Pull(context.Background(), b, RemoteConfig{Name: name, URL: url})
	must(t, err)
	if !res.AutoMerged || len(res.Conflicts) != 0 {
		t.Fatalf("expected clean auto-merge of .arcmd-spaces.json, got %+v", res)
	}
	m, ok, err := ReadSpacesManifest(b)
	if err != nil || !ok || len(m.Spaces) != 4 {
		t.Fatalf("ReadSpacesManifest after Pull: ok=%v err=%v spaces=%+v", ok, err, m.Spaces)
	}
	if m.Spaces["Personal"].Name != "个人（改名）" || m.Spaces["Personal"].Icon != "🌿" {
		t.Fatalf("Personal entry did not merge fields: %+v", m.Spaces["Personal"])
	}
}

func TestMultiSpaceDatabaseRenumberingStaysScopedToOwnSpace(t *testing.T) {
	t.Parallel()
	a, b := remotePair(t)

	_, err := WriteSpacesManifest(a, SpacesManifest{
		Version: 1,
		Spaces: map[string]SpaceManifestEntry{
			"Personal": {ID: "p1", Name: "个人"},
			"Work":     {ID: "w1", Name: "工作"},
		},
	})
	must(t, err)

	personalRoot := filepath.Join(a, "Personal")
	workRoot := filepath.Join(a, "Work")
	store := database.NewStore(personalRoot, "Tasks.db.md", database.NewDefault("Tasks", database.SourceConfig{Type: database.SourceSpace}))
	must(t, store.AddProperty(database.Property{ID: "no", Key: "no", Name: "No", Type: database.PropUniqueID, UniqueID: &database.UniqueIDConfig{Prefix: "P", Next: 1}}))
	_, err = store.CreateRecord("First", nil, "")
	must(t, err)
	dbText, err := store.EncodeMarkdown(time.Now())
	must(t, err)
	writeTestFile(t, a, "Personal/Tasks.db.md", dbText)
	writeTestFile(t, workRoot, "WorkNote.md", "---\nno: P-1\n---\n# Work Note\n")
	_, err = CommitAll(a, "Setup multi-space DB", "", "Alice", "a@e.com")
	must(t, err)
	push(t, a)
	pull(t, b)

	// Add P-2 concurrently in Personal on A and B; WorkNote.md in Work must never be touched.
	storeB, err := database.Open(filepath.Join(b, "Personal"), "Tasks.db.md", nil)
	must(t, err)
	_, err = storeB.CreateRecord("Theirs", nil, "")
	must(t, err)
	textB, err := storeB.EncodeMarkdown(time.Now())
	must(t, err)
	writeTestFile(t, b, "Personal/Tasks.db.md", textB)
	_, err = CommitAll(b, "Add Theirs", "", "Bob", "b@e.com")
	must(t, err)
	commitLater(t, b, 5)
	push(t, b)

	storeA, err := database.Open(personalRoot, "Tasks.db.md", nil)
	must(t, err)
	_, err = storeA.CreateRecord("Mine", nil, "")
	must(t, err)
	textA, err := storeA.EncodeMarkdown(time.Now())
	must(t, err)
	writeTestFile(t, a, "Personal/Tasks.db.md", textA)
	_, err = CommitAll(a, "Add Mine", "", "Alice", "a@e.com")
	must(t, err)
	commitLater(t, a, 10)

	got := pull(t, a)
	if !got.AutoMerged || len(got.Renumbered) != 1 || got.Renumbered[0].Path != "Personal/Mine.md" || got.Renumbered[0].Number() != "P-3" {
		t.Fatalf("expected Personal/Mine.md renumbered to P-3, got %+v", got)
	}
	if workText := readTestFile(t, a, "Work/WorkNote.md"); !strings.Contains(workText, "no: P-1") {
		t.Fatalf("sibling Space file Work/WorkNote.md was modified: %s", workText)
	}
}

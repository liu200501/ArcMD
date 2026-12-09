package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/uitest"
)

func TestFolderSortByNameAndTime(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	dir := filepath.Join(root(a), "Journal")
	base := time.Now().Add(-time.Hour)
	for i, name := range []string{"b.md", "a.md", "c.md"} {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte("# x\n"), 0o644)
		at := base.Add(time.Duration(i) * time.Minute)
		os.Chtimes(p, at, at)
	}
	idea := filepath.Join(dir, "Ideas.md")
	os.Chtimes(idea, base.Add(-time.Hour), base.Add(-time.Hour))
	a.refreshTree()
	settle(tt)
	names := func() string {
		out := ""
		for _, n := range a.childrenOf("Journal") {
			out += n.Title() + ","
		}
		return out
	}
	sp := a.state.ActiveSpace()
	if err := tt.RightClick("Journal"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, "排序方式", "按修改时间（新→旧）"); err != nil {
		t.Fatal(err, uitest.Menu(tt))
	}
	tt.Frame()
	if names() != "c,a,b,Ideas," {
		t.Fatal("newest first", names())
	}
	a.setSort(sp, "Journal", "name")
	if names() != "a,b,c,Ideas," {
		t.Fatal("by name", names())
	}
	if sp.SortOf("Journal") != "name" {
		t.Fatal("kept")
	}
}

func TestPaletteRecentCommandsAndConfirm(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	a.openPalette()
	a.palette.query = "开启打字机滚动"
	a.modelChanged()
	tt.Frame()
	a.runPaletteAction(a.results()[0])
	if !a.prefs.Typewriter || len(a.prefs.RecentCommands) != 1 || a.prefs.RecentCommands[0] != "开启打字机滚动" {
		t.Fatal("remembered", a.prefs.RecentCommands)
	}
	a.prefs.Typewriter = false
	a.openPalette()
	tt.Frame()
	idle := a.idleResults()
	first := -1
	for i, act := range idle {
		if act.kind == "命令" {
			first = i
			break
		}
	}
	if first < 0 || idle[first].title != "开启打字机滚动" {
		t.Fatal("the command used last comes first", idle)
	}
	// A dangerous command asks twice.
	ran := 0
	act := action{kind: "命令", title: "放弃修改并关闭", danger: true, run: func() { ran++ }}
	a.runPaletteAction(act)
	if ran != 0 || a.palette.confirm != act.title || !a.palette.open {
		t.Fatal("the first Enter asks")
	}
	a.runPaletteAction(act)
	if ran != 1 {
		t.Fatal("the second runs it")
	}
}

// Modified sort keeps folders above documents, matching name sort's grouping (#228).
func TestFolderSortModifiedFoldersFirst(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	sp := a.state.ActiveSpace()
	dir := filepath.Join(root(a), "Journal")
	base := time.Now().Add(-time.Hour)
	// Newer file, older folder, newest folder — folders must still lead.
	olderFolder := filepath.Join(dir, "OldFolder")
	newerFolder := filepath.Join(dir, "NewFolder")
	if err := os.Mkdir(olderFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(newerFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(olderFolder, base.Add(-30*time.Minute), base.Add(-30*time.Minute))
	os.Chtimes(newerFolder, base.Add(40*time.Minute), base.Add(40*time.Minute))
	for i, name := range []string{"fresh.md", "stale.md"} {
		path := filepath.Join(dir, name)
		os.WriteFile(path, []byte("# x\n"), 0o644)
		at := base.Add(time.Duration(10+i*5) * time.Minute)
		os.Chtimes(path, at, at)
	}
	idea := filepath.Join(dir, "Ideas.md")
	os.Chtimes(idea, base.Add(-time.Hour), base.Add(-time.Hour))
	a.setSort(sp, "Journal", "modified")
	a.refreshTree()
	settle(tt)
	var names []string
	for _, n := range a.childrenOf("Journal") {
		names = append(names, n.Name)
	}
	// Folders first (NewFolder newer than OldFolder), then files newest-first.
	want := []string{"NewFolder", "OldFolder", "stale.md", "fresh.md", "Ideas.md"}
	if !slices.Equal(names, want) {
		t.Fatalf("modified folders-first: got %v want %v", names, want)
	}
	// Name sort still folders first, then by title.
	a.setSort(sp, "Journal", "name")
	var byName []string
	for _, n := range a.childrenOf("Journal") {
		byName = append(byName, n.Name)
	}
	wantName := []string{"NewFolder", "OldFolder", "fresh.md", "Ideas.md", "stale.md"}
	if !slices.Equal(byName, wantName) {
		t.Fatalf("name folders-first: got %v want %v", byName, wantName)
	}
}

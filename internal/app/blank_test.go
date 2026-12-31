package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/templates"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

// saveSettle lets autosave write the document, and the file follow its title.
func saveSettle(tt *ui.Tester) {
	tt.Frame()
	tt.Advance(autosaveDelay + 50*time.Millisecond)
	tt.Frame()
	tt.Frame()
}

// A new document starts in its empty title, with the starter below, and
// its file is named by the title written, and renamed while it changes.
func TestNewDocumentIsNamedByItsTitle(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	if a.doc == nil || a.doc.rel != "未命名.md" {
		t.Fatalf("new document %+v", a.doc)
	}
	if !tt.Focused("文档") || a.doc.ed.Caret != 0 || !a.doc.ed.Blank() {
		t.Fatal("the new page is not blank with the caret in its title")
	}
	if !tt.HasText("快速开始") {
		t.Errorf("starter missing: %q", tt.Texts())
	}
	tt.Type("Trip")
	settle(tt)
	if a.doc.rel != "Trip.md" || !tt.HasText("Trip") {
		t.Fatalf("file %q, want Trip.md", a.doc.rel)
	}
	if _, err := os.Stat(filepath.Join(root(a), "未命名.md")); !os.IsNotExist(err) {
		t.Error("the untitled file is still there")
	}
	tt.Type(" Plan")
	settle(tt)
	if a.doc.rel != "Trip Plan.md" || !tt.Focused("文档") {
		t.Fatalf("file %q after the title grew", a.doc.rel)
	}
	// A name given by hand stays, whatever the title becomes.
	a.renameIn(a.doc.space, a.doc.rel)
	a.newName = "Mine"
	a.commitRename()
	a.doc.ed.SetSelection(9, 9)
	tt.Type(" 2026")
	settle(tt)
	if a.doc.rel != "Mine.md" {
		t.Errorf("file %q, want the name given by hand", a.doc.rel)
	}
}

// What another program writes in a new document does not end that the title names its
// file. The file keeps its name when that program changes the title, though, as it
// knows the file by that.
func TestNewDocumentIsNamedByItsTitleAfterAnotherProgramWrote(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	tt.Type("Trip")
	settle(tt)
	writtenElsewhere(t, a, tt, "Trip.md", "# Trip\n\nPack.\n")
	tt.Type(" Plan")
	settle(tt)
	if got := a.doc.rel; got != "Trip Plan.md" {
		t.Fatalf("file %q after the title grew", got)
	}
	writtenElsewhere(t, a, tt, "Trip Plan.md", "# Journey\n\nPack.\n")
	a.flush()
	settle(tt)
	if got := a.doc.rel; got != "Trip Plan.md" {
		t.Fatalf("file %q after another program changed the title", got)
	}
	a.doc.ed.SetSelection(7, 7)
	tt.Type(" 2026")
	settle(tt)
	if got := mustRead(t, root(a), "Journey 2026.md"); a.doc.rel != "Journey 2026.md" || got != "# Journey 2026\n\nPack.\n" {
		t.Errorf("file %q after the title changed, with %q", a.doc.rel, got)
	}

	// The number that a title taken already got stays, too.
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	tt.Type("Journey 2026")
	settle(tt)
	writtenElsewhere(t, a, tt, "Journey 2026 2.md", "# Journey 2026\n\nPack.\n")
	a.flush()
	settle(tt)
	if got := a.doc.rel; got != "Journey 2026 2.md" {
		t.Errorf("file %q, though its title is the same", got)
	}
}

func TestNewDocumentFromLibraryWaitsForUnsavedDecision(t *testing.T) {
	a, tt := newTestApp(t)
	a.prefs.NoAutosave = true
	caretAtEnd(a, tt)
	tt.Type(" pending edit")
	old := a.doc
	tt.Key(ui.Cmd|ui.Shift, ui.KeyL)
	settle(tt)
	tt.Key(ui.Cmd, ui.KeyN)
	settle(tt)
	if !a.unsaved.open || !a.library.open {
		t.Fatal("creating a document should ask before leaving Library")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !a.library.open || a.doc != old || !old.dirty() {
		t.Fatal("canceling should keep Library and the pending edit")
	}
	if _, err := os.Stat(filepath.Join(root(a), untitled+".md")); !os.IsNotExist(err) {
		t.Fatalf("canceling left a new document on disk: stat error %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyN)
	settle(tt)
	if err := tt.Click("不保存"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.library.open || a.unsaved.open || a.doc == nil || a.doc.rel != untitled+".md" || !tt.Focused("文档") {
		t.Fatal("confirming should create a single document and focus its editor")
	}
}

// A title another file has is numbered, and an existing document is
// never renamed for its title.
func TestTitleNameTakenAndOldDocuments(t *testing.T) {
	a, tt := newTestApp(t)
	// Welcome's title is "Welcome to ArcMD", its file Welcome.
	a.doc.ed.SetSelection(0, 0)
	tt.Type("Hi ")
	settle(tt)
	if a.doc.rel != "Welcome.md" {
		t.Fatalf("an existing document was renamed to %q", a.doc.rel)
	}
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	tt.Type("Welcome")
	settle(tt)
	if a.doc.rel != "Welcome 2.md" {
		t.Errorf("file %q, want Welcome 2.md", a.doc.rel)
	}
	if !isUntitled("未命名") || !isUntitled("未命名 12") || isUntitled("未命名 a") || isUntitled("未命名的") || isUntitled("未命名 ") {
		t.Error("isUntitled")
	}
}

// The starter's buttons begin the body with a block, as one step of the
// history, and the starter goes once something is written.
func TestStarterBeginsTheBody(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	tt.Type("Plan")
	tt.Frame()
	if err := tt.Click("插入任务"); err != nil {
		t.Fatalf("no task button: %v %q", err, tt.Texts())
	}
	tt.Frame()
	blocks := a.doc.ed.Doc.Blocks
	if len(blocks) != 2 || blocks[1].Kind != "task" || a.doc.ed.Engine.LeafAt(a.doc.ed.Caret).Block.ID != blocks[1].ID {
		t.Fatalf("blocks %v", kindsOf(a))
	}
	if tt.HasText("快速开始") {
		t.Error("starter still shown under a task")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if got := kindsOf(a); len(got) != 2 || got[1] != "paragraph" || !tt.HasText("快速开始") {
		t.Errorf("undo left %v", got)
	}
	// With only a title, the button makes the body.
	a.doc.ed.Engine.DeleteBlock(a.doc.ed.Doc.Blocks[1].ID)
	tt.Frame()
	tt.Click("插入表格")
	tt.Frame()
	if got := kindsOf(a); len(got) != 2 || got[1] != "table" {
		t.Errorf("title only: %v", got)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if got := kindsOf(a); len(got) != 1 {
		t.Errorf("one undo did not take the table back: %v", got)
	}
	// Writing in the body puts the starter away.
	a.doc.ed.Engine.InsertAt(1)
	end := a.doc.ed.Len()
	a.doc.ed.SetSelection(end, end)
	tt.Key(0, ui.KeyEnter)
	tt.Type("text")
	tt.Frame()
	if tt.HasText("快速开始") {
		t.Error("starter shown over written text")
	}
}

func kindsOf(a *App) []string {
	var out []string
	for _, b := range a.doc.ed.Doc.Blocks {
		out = append(out, b.Kind)
	}
	return out
}

// Typing a title with an input method: the file is not renamed while a
// word is being composed, and when it is renamed the editor stays the same
// element, so the focus and the next composition carry on.
func TestTitleFollowKeepsComposition(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	tt.Compose("lv", 2)
	tt.Type("旅行")
	tt.Compose("ji", 2)
	saveSettle(tt)
	if a.doc.rel != "未命名.md" {
		t.Fatalf("renamed to %q mid-composition", a.doc.rel)
	}
	if _, composing := a.doc.ed.MarkedRange(); !composing || !tt.Focused("文档") {
		t.Fatal("the composition ended while autosave ran")
	}
	tt.Type("计划")
	saveSettle(tt)
	if a.doc.rel != "旅行计划.md" {
		t.Fatalf("file %q, want 旅行计划.md", a.doc.rel)
	}
	if !tt.Focused("文档") {
		t.Fatal("the editor lost the focus when the file followed the title")
	}
	tt.Compose("a", 1)
	saveSettle(tt)
	tt.Type("啊")
	tt.Frame()
	if got := docTitle(a.doc.ed.Doc); got != "旅行计划啊" {
		t.Fatalf("title %q", got)
	}
}

// Naming a new page by its title updates the already-read sidebar tree
// without re-reading the whole space folder.
func TestTitleRenameUpdatesSidebarTreeInPlace(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	tt.Type("Trip")
	saveSettle(tt)
	if a.doc == nil || a.doc.rel != "Trip.md" {
		t.Fatalf("file %q, want Trip.md", a.doc.rel)
	}
	if vault.Find(a.tree, "Trip.md") == nil {
		t.Fatal("sidebar tree missed the renamed document")
	}
	if vault.Find(a.tree, "未命名.md") != nil {
		t.Fatal("sidebar tree still holds the untitled document")
	}
	found := false
	for _, n := range a.docs {
		if n.Path == "Trip.md" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("docs list missed the renamed document")
	}
}

func TestCreateFileWithAutosaveOff(t *testing.T) {
	for _, tc := range []struct {
		name   string
		target string
		create func(*App)
	}{
		{"database", "Project.db.md", func(a *App) { a.newDatabaseNamed("", "Project") }},
		{"named board", "Sketch" + vault.ExtWhiteboard, func(a *App) { a.newWhiteboardNamed("", "Sketch") }},
		{"untitled board", untitledBoard + vault.ExtWhiteboard, func(a *App) { a.newWhiteboard("") }},
		{"named document", "Plan.md", func(a *App) { a.newDocNamed("", "Plan") }},
		{"template", "Welcome to ArcMD.md", func(a *App) { a.newFromTemplate("", templates.Template{Path: "Welcome.md"}) }},
		{"daily", templates.DailyPath(today()), func(a *App) { a.openDaily() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			old := a.doc
			original := old.diskText
			target := filepath.Join(root(a), tc.target)
			a.prefs.NoAutosave = true
			caretAtEnd(a, tt)
			tt.Type(" unsaved text")
			tc.create(a)
			settle(tt)
			if !a.unsaved.open || a.doc != old || !old.dirty() {
				t.Fatal("creation bypassed the unsaved prompt")
			}
			if _, err := os.Stat(target); !os.IsNotExist(err) {
				t.Fatalf("created file before receiving a decision: %v", err)
			}
			if err := tt.Click("取消"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if a.doc != old || !old.dirty() {
				t.Fatal("canceling lost pending edits")
			}
			tc.create(a)
			settle(tt)
			if err := tt.Click("不保存"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if a.doc == nil || a.doc.rel != tc.target || a.unsaved.open {
				t.Fatalf("expected newly created %s to be open", tc.target)
			}
			if data, err := vault.Read(root(a), old.rel); err != nil || data != original {
				t.Fatalf("original file changed: %q, %v", data, err)
			}
		})
	}
}

func TestReopeningDailyWithAutosaveOffKeepsEdits(t *testing.T) {
	a, tt := newTestApp(t)
	a.openDaily()
	settle(tt)
	a.prefs.NoAutosave = true
	d := a.doc
	original := d.diskText
	caretAtEnd(a, tt)
	tt.Type(" unfinished")
	a.openDaily()
	settle(tt)
	if a.doc != d || a.unsaved.open || !d.dirty() {
		t.Fatal("reopening today's note should keep the editor and its changes")
	}
	if data, err := vault.Read(root(a), d.rel); err != nil || data != original {
		t.Fatalf("reopening today's note wrote pending edits: %q, %v", data, err)
	}
}

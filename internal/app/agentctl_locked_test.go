package app

import (
	"encoding/base64"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/agent"
	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/history"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
)

// An agent cannot change what the user locked, whether it is open, closed or
// there is no window at all. The try leaves nothing behind, and the same call
// works once the document is unlocked.
func TestAgentLeavesALockedDocumentAlone(t *testing.T) {
	// The window locks no database, but a locked note can be renamed to one.
	const note, board, base, daily = "Note.md", "Board.excalidraw.svg", "Tasks.db.md", ""
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"))
	element := []any{map[string]any{"type": "rectangle", "x": 500, "y": 100, "text": "fromagent"}}
	for _, c := range []struct {
		name, rel, action string
		params            map[string]any
	}{
		{"replace", note, "doc.edit", map[string]any{"path": note, "content": "# fromagent\n"}},
		{"patch", note, "doc.edit", map[string]any{"path": note, "mode": "patch", "oldText": "Task", "newText": "fromagent"}},
		{"append", note, "doc.edit", map[string]any{"path": note, "mode": "append", "content": "fromagent"}},
		{"prepend", note, "doc.edit", map[string]any{"path": note, "mode": "prepend", "content": "fromagent"}},
		{"icon", note, "doc.edit", map[string]any{"path": note, "mode": "frontmatter", "icon": "🔥"}},
		{"other letters", note, "doc.edit", map[string]any{"path": "NOTE.md", "mode": "append", "content": "fromagent"}},
		{"overwrite", note, "doc.create", map[string]any{"path": note, "overwrite": true, "content": "fromagent"}},
		{"daily note", daily, "doc.create", map[string]any{"daily": true, "content": "fromagent"}},
		{"append to the daily note", daily, "daily.append", map[string]any{"content": "fromagent"}},
		{"prepend to the daily note", daily, "daily.prepend", map[string]any{"content": "fromagent"}},
		{"task", note, "tasks.update", map[string]any{"path": note, "line": 7, "op": "done"}},
		{"set a property", note, "prop.set", map[string]any{"path": note, "name": "status", "value": "fromagent"}},
		{"remove a property", note, "prop.remove", map[string]any{"path": note, "name": "status"}},
		{"restore a version", note, "history.restore", map[string]any{"path": note, "version": "1"}},
		{"board", board, "whiteboard.write", map[string]any{"path": board, "elements": element}},
		{"add to a board", board, "whiteboard.write", map[string]any{"path": board, "append": true, "elements": element}},
		{"restore a board", board, "history.restore", map[string]any{"path": board, "version": "1"}},
		{"embed a board", note, "whiteboard.write", map[string]any{"path": "New.excalidraw.svg", "elements": element, "embedInDoc": note}},
		{"embed a database", note, "database.schema", map[string]any{"op": "embed_view", "path": "Tasks.db.md", "embedInDoc": note}},
		{"clip", note, "clip.save", map[string]any{"mode": "append", "path": note, "content": "![](assets/shot.png)"}},
		{"clip to the daily note", daily, "clip.save", map[string]any{"mode": "daily", "content": "![](assets/shot.png)"}},
		{"upload an image", note, "clip.upload_asset", map[string]any{"docPath": note, "filename": "a.png", "mimeType": "image/png", "dataBase64": png}},
		{"export over it", note, "export.doc", map[string]any{"path": "Welcome.md", "format": "md"}},
		{"replace a database", base, "database.schema", map[string]any{"op": "create", "path": base, "overwrite": true, "title": "fromagent"}},
		{"add a column", base, "database.schema", map[string]any{"op": "add_property", "path": base, "property": map[string]any{"name": "fromagent", "type": "text"}}},
		{"add a record", base, "database.records", map[string]any{"op": "add", "path": base, "title": "fromagent"}},
		{"change a record", base, "database.records", map[string]any{"op": "update", "path": base, "record": "A", "title": "fromagent"}},
		{"delete a record", base, "database.records", map[string]any{"op": "delete", "path": base, "record": "A"}},
		{"clip to a database", base, "clip.save", map[string]any{"mode": "database", "path": base, "title": "fromagent"}},
	} {
		for _, how := range []string{"open", "closed", "no window"} {
			t.Run(c.name+", "+how, func(t *testing.T) {
				a, tt := newTestApp(t)
				a.trashFile = os.RemoveAll
				sp := a.state.ActiveSpace()
				rel := c.rel
				if rel == daily {
					rel, _ = a.dailyNotePath(sp, time.Now())
				}
				scene := func(text string) string {
					s := whiteboard.NewScene()
					el := whiteboard.NewElement(whiteboard.KindNote, 100, 100, 220, 130)
					el.Text = text
					s.Elements = append(s.Elements, el)
					encoded, err := encodeWhiteboardFile(board, s)
					if err != nil {
						t.Fatal(err)
					}
					return encoded
				}
				text, older := "---\nstatus: todo\n---\n\n# Note\n\n- [ ] Task\n", "# Older\n"
				tasks := encodedDatabase(t, "", database.NewDefault("Tasks", database.SourceConfig{Type: database.SourceFolder}))
				switch rel {
				case board:
					text, older = scene("mine"), scene("older")
				case base:
					text = tasks
				}
				sp.PerDocAssets = true // a clip takes its images along
				writeSpaceFiles(t, sp, map[string]string{
					base:              tasks,
					rel:               text,
					"Tasks/A.md":      "# A\n",
					"assets/shot.png": "image",
				})
				if err := history.Retain(a.historyRoot(sp), rel, older, time.Now().Add(-time.Hour)); err != nil {
					t.Fatal(err)
				}
				a.refreshTree()

				params := maps.Clone(c.params)
				if c.action == "export.doc" {
					params["out"] = filepath.Join(sp.Root, rel)
				}
				ask := func() error { _, err := askWindow(t, a, c.action, params); return err }
				unlock := func() { sp.SetReadOnly(rel, false) }
				switch how {
				case "open":
					a.open(rel)
					settle(tt)
					a.setDocumentReadOnly(a.doc, true)
					unlock = func() { a.setDocumentReadOnly(a.doc, false) }
				case "closed":
					sp.SetReadOnly(rel, true)
				case "no window":
					sp.SetReadOnly(rel, true)
					a.saveState()
					h, err := newHeadlessApp(a.cfg)
					if err != nil {
						t.Fatal(err)
					}
					h.trashFile = os.RemoveAll
					sp = h.state.ActiveSpace()
					ask = func() error {
						raw, err := json.Marshal(params)
						if err != nil {
							t.Fatal(err)
						}
						_, err = h.handleControl(ControlRequest{Action: c.action, Params: raw})
						return err
					}
				}

				versions := func() int {
					list, err := history.List(a.historyRoot(sp), rel)
					if err != nil {
						t.Fatal(err)
					}
					return len(list)
				}
				before, kept := spaceFiles(t, sp), versions()
				shown := ""
				if how == "open" {
					shown = a.doc.text()
				}
				otherLetters := params["path"] == "NOTE.md" && !a.exists(sp, "NOTE.md") // the disk tells them apart
				if err := ask(); err == nil || !otherLetters && !strings.Contains(err.Error(), "已锁定") {
					t.Errorf("the agent is told %v", err)
				}
				checkSpaceFiles(t, sp, before)
				if now := versions(); now != kept {
					t.Errorf("%d versions, before %d", now, kept)
				}
				if how == "open" && (a.doc.rel != rel || !a.doc.locked() || a.doc.dirty() || a.doc.text() != shown) {
					t.Errorf("%s, locked %v, dirty %v, shows %q", a.doc.rel, a.doc.locked(), a.doc.dirty(), a.doc.text())
				}

				unlock()
				if otherLetters {
					return
				}
				if err := ask(); err != nil {
					t.Fatalf("once it is unlocked: %v", err)
				}
				if maps.Equal(spaceFiles(t, sp), before) {
					t.Error("nothing changed once it is unlocked")
				}
			})
		}
	}
}

// A lock is on the file: a hard link to it and a space that has it too lead to
// the same document.
func TestAgentCannotGoAroundALock(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	writeSpaceFiles(t, sp, map[string]string{"Sub/Note.md": "# Note\n", "Sub/Other.md": "# Other\n"})
	sp.SetReadOnly("Sub/Note.md", true)
	if err := os.Link(filepath.Join(sp.Root, "Sub", "Note.md"), filepath.Join(sp.Root, "Link.md")); err != nil {
		t.Fatal(err)
	}
	inner := a.state.Add("Inner", filepath.Join(sp.Root, "Sub"))
	before := spaceFiles(t, sp)
	for id, rel := range map[string]string{sp.ID: "Link.md", inner.ID: "Note.md"} {
		_, err := askWindow(t, a, "doc.edit", map[string]any{"space": id, "path": rel, "content": "fromagent"})
		if err == nil || !strings.Contains(err.Error(), "「Note」已锁定") {
			t.Errorf("%s: the agent is told %v", rel, err)
		}
	}
	checkSpaceFiles(t, sp, before)
	if _, err := askWindow(t, a, "doc.edit", map[string]any{"space": sp.ID, "path": "Sub/Other.md", "content": "fromagent"}); err != nil {
		t.Errorf("another document beside it: %v", err)
	}
}

// The built-in assistant is told that the user locked the document meanwhile,
// also when it may write without asking. The edit that it made before is undone
// only once the document is unlocked.
func TestAssistantLeavesALockedDocumentAlone(t *testing.T) {
	var a *App
	file := func() string {
		text, err := vault.Read(a.state.ActiveSpace().Root, "Welcome.md")
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	edit := call(agent.ToolEditDoc, `{"path":"Welcome.md","mode":"append","content":"fromagent"}`)
	edited, told := "", ""
	a, _ = assistantTestApp(t, &scripted{steps: []func(agent.Request) agent.Message{
		edit,
		func(req agent.Request) agent.Message {
			edited = file()
			a.setDocumentReadOnly(a.doc, true)
			return edit(req)
		},
		func(req agent.Request) agent.Message {
			if last := req.Messages[len(req.Messages)-1]; last.IsError {
				told = last.Text
			}
			return agent.Message{Role: agent.Assistant, Text: "It is locked."}
		},
	}})
	a.prefs.AI.WritePolicy = prefs.AIWriteAuto
	original := file()

	a.qa.input = "Add two lines."
	a.askQA()
	made := a.qaSession(a.state.ActiveSpace().ID).turns[0].actions
	if len(made) != 1 || !strings.Contains(edited, "fromagent") || !strings.Contains(told, "已锁定") {
		t.Fatalf("%d actions, the assistant is told %q, the file had %q", len(made), told, edited)
	}
	a.undoQAActionCard(made[0])
	if made[0].Undone || !strings.Contains(strings.Join(a.notices, "\n"), "已锁定") {
		t.Errorf("undone %v, the user is told %q", made[0].Undone, a.notices)
	}
	if now := file(); now != edited {
		t.Errorf("the locked file has %q", now)
	}

	a.setDocumentReadOnly(a.doc, false)
	a.undoQAActionCard(made[0])
	if now := file(); !made[0].Undone || strings.TrimSpace(now) != strings.TrimSpace(original) {
		t.Errorf("undone %v, the file has %q", made[0].Undone, now)
	}
}

// A lock is on what a document says: an agent can give it another name, as the
// user can. It stays locked under the name of a database.
func TestAgentRenamesALockedDocument(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	a.setDocumentReadOnly(a.doc, true)
	want, _ := vault.Read(sp.Root, "Welcome.md")
	rel := "Welcome.md"
	for _, name := range []string{"Hello", "Hello.db"} {
		if _, err := askWindow(t, a, "doc.organize", map[string]any{"op": "rename", "path": rel, "newName": name}); err != nil {
			t.Fatal(err)
		}
		rel = name + ".md"
		if now, err := vault.Read(sp.Root, rel); err != nil || now != want || !sp.IsReadOnly(rel) {
			t.Errorf("%s: locked %v, %v, the file has %q", rel, sp.IsReadOnly(rel), err, now)
		}
	}
	_, err := askWindow(t, a, "database.schema", map[string]any{"op": "create", "path": rel, "overwrite": true})
	if now, _ := vault.Read(sp.Root, rel); err == nil || now != want {
		t.Errorf("the agent is told %v, the file has %q", err, now)
	}
}

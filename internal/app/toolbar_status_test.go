package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/comments"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/spacegit"
	"github.com/Ciao1019/ArcMD/internal/uitest"
	"github.com/egoist/mygo/ui"
)

// Use persisted sync records, not a document modified on disk. The two
// sources must stay distinct even when both refer to the same document.
func TestToolbarOverflowConflictDescription(t *testing.T) {
	a, tt := titleBarTestApp(t, "folded-classic", 640, ui.TitleBar{Height: 46, Left: 78})
	tt.SetDark(false)
	sp := a.state.ActiveSpace()
	saved := append(prefs.DefaultDocumentToolbar(), "table", "link", "image")
	a.setToolbarItems(saved)
	a.setPageZoom(1.25)
	tt.Resize(640, 420)
	a.toggleQA()
	settle(tt)
	check := func(git, cloud string) {
		t.Helper()
		a.modelChanged()
		settle(tt)
		b, ok := tt.AccessByRole(ui.RoleMenuButton, "更多快捷工具")
		if !ok {
			t.Fatal("missing overflow")
		}
		for _, p := range []struct{ source, want string }{{"版本控制", git}, {"变更", cloud}} {
			if strings.Contains(b.Description, p.source) != (p.want != "") || !strings.Contains(b.Description, p.want) {
				t.Fatalf("expected %q for %s in %q", p.want, p.source, b.Description)
			}
		}
		// The center of the round indicator sits inside the overflow button.
		c := tt.Image().RGBAAt(int(b.Bounds.X+b.Bounds.W-5), int(b.Bounds.Y+4))
		red := int(c.R)-int(c.G) > 80 && int(c.R)-int(c.B) > 80
		if red != (git != "" || cloud != "") {
			t.Fatalf("unexpected dot color %v for %q", c, b.Description)
		}
		checkToolbarPickerOrder(t, a, saved...)
	}
	syncRecords := func(paths ...string) {
		t.Helper()
		var records []persistedConflict
		for _, path := range paths {
			records = append(records, persistedConflict{SpaceID: sp.ID, SpaceName: sp.Name, Path: path, BaseText: "base", LocalText: "mine", RemoteText: "theirs"})
		}
		a.savePersistedConflicts(records)
		if got := len(a.syncedConflicts()); got != len(paths) {
			t.Fatalf("loaded %d of %d conflicts", got, len(paths))
		}
	}
	a.gitPanel.busy = gitPulling
	check("", "")
	a.gitPanel.busy = gitIdle
	syncRecords(a.doc.rel, "Journal/Ideas.md")
	a.gitPanel.snap.PendingMerge = &spacegit.PendingMerge{Conflicts: make([]spacegit.MergeConflict, 3)}
	const cloud = "变更：2 项冲突"
	check("版本控制：3 项冲突", cloud)
	for range 40 {
		if tt.Focused("更多快捷工具") {
			break
		}
		tt.Key(0, ui.KeyTab)
	}
	if !tt.Focused("更多快捷工具") {
		t.Fatal("cannot tab to overflow")
	}
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if !slices.Contains(uitest.Menu(tt), "变更") || !tt.HasText("2 项冲突") {
		t.Fatalf("cloud conflicts missing: %v", uitest.Menu(tt))
	}
	for _, prefix := range []string{"变更：2 项冲突", "版本控制：3 项冲突"} {
		found := false
		for range len(uitest.Menu(tt)) + 1 {
			for _, item := range tt.AccessAll() {
				if item.Focused && item.Name+"："+item.Description == prefix {
					found = true
					break
				}
			}
			if found {
				break
			}
			tt.Key(0, ui.KeyDown)
		}
		if !found {
			t.Fatalf("cannot reach %q by keyboard in %v", prefix, uitest.Menu(tt))
		}
	}
	tt.Key(0, ui.KeyEscape)
	check("版本控制：3 项冲突", cloud)
	a.gitPanel.snap.PendingMerge.Conflicts = nil
	check("合并待完成", cloud)
	a.gitPanel.failed = &gitFailure{kind: gitPulling}
	check("拉取失败\n合并待完成", cloud)
	a.gitPanel.failed = nil
	a.gitPanel.snap.PendingMerge = nil
	check("", cloud)
	syncRecords()
	check("", "")
}

func TestToolbarCommentBadgeLimit(t *testing.T) {
	for _, n := range []int{99, 100} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			a, _ := newTestApp(t)
			a.setToolbarItems([]string{prefs.ToolbarFormat, prefs.ToolbarComments})
			a.doc.comments = &comments.Session{Threads: make([]comments.Thread, n)}
			a.doc.comments.Threads = append(a.doc.comments.Threads, comments.Thread{Status: comments.StatusResolved})
			want := "99"
			if n > 99 {
				want = "99+"
			}
			width := ui.NewSignal(float32(600))
			tt := ui.NewTester(func() { a.documentToolbar(a.doc, width.Get, false) }, 600, 400)
			defer tt.Close()
			settle(tt)
			if !slices.Contains(tt.Texts(), want) {
				t.Fatalf("missing %s inline", want)
			}
			width.Set(30)
			settle(tt)
			clickToolbarPicker(t, tt, "更多快捷工具")
			if !slices.Contains(uitest.Menu(tt), "批注") || !tt.HasText(want) {
				t.Fatalf("bad overflow badge %v", uitest.Menu(tt))
			}
		})
	}
}

func TestToolbarLayoutAcrossWidthsAndStates(t *testing.T) {
	var all []string
	for _, section := range documentToolbarSections {
		for _, action := range section.actions {
			all = append(all, action.id)
		}
	}
	for _, size := range []int{5, 10, 20, 40} {
		items := slices.Clone(all[:size])
		if size == 5 {
			items = prefs.DefaultDocumentToolbar()
		}
		saved := slices.Clone(items)
		for bits := 0; bits < 16; bits++ {
			state := documentToolbarState{locked: bits&1 != 0, zoomed: bits&2 != 0, gitConflict: bits&4 != 0, cloudConflict: bits&8 != 0}
			wide := layoutDocumentToolbar(items, state, 2000)
			if len(wide.overflow) != 0 || wide.dot || len(wide.inline) < len(items) || !slices.Equal(wide.inline[len(wide.inline)-len(items):], items) {
				t.Fatalf("wide layout lost the saved order: %+v", wide)
			}
			for _, width := range []float32{30, 62, 94, 250, 310, 519, 520, 521, 622, 1200} {
				got := layoutDocumentToolbar(items, state, width)
				// These layouts have no dividers and always include the lock.
				used := float32(-toolbarGap)
				for _, id := range got.inline {
					used += toolbarButtonWidth + toolbarGap
					if id == prefs.ToolbarPageZoom && state.zoomed {
						used += toolbarZoomWidth - toolbarButtonWidth
					}
				}
				if len(got.overflow) > 0 {
					used += toolbarButtonWidth + toolbarGap
				}
				if used > width {
					t.Fatalf("used %g of %g: %+v", used, width, got)
				}
				count := map[string]int{}
				for _, group := range [][]string{got.inline, got.overflow} {
					last := -1
					for _, id := range group {
						i := slices.Index(wide.inline, id)
						if i <= last {
							t.Fatalf("size %d, state %d, width %g: changed order %v", size, bits, width, group)
						}
						last = i
						count[id]++
					}
				}
				for _, id := range wide.inline {
					if count[id] != 1 {
						t.Fatalf("%s appears %d times in %+v", id, count[id], got)
					}
				}
				wantDot := state.gitConflict && slices.Contains(got.overflow, prefs.ToolbarGit) || state.cloudConflict && slices.Contains(got.overflow, toolbarCloud)
				if got.dot != wantDot || !slices.Equal(saved, items) {
					t.Fatalf("wrong conflict indicator or changed preferences: %+v", got)
				}
			}
		}
	}
}

func TestToolbarOverflowBoldUndo(t *testing.T) {
	a, tt := titleBarTestApp(t, "folded-classic", 640, ui.TitleBar{Height: 46, Left: 78})
	a.setToolbarItems(append(slices.Clone(legacyWritingLayout), "bold"))
	tt.Resize(640, 420)
	focusDocument(a, tt)
	ed := a.doc.ed
	leaf := ed.Doc.Leaves()[1]
	ed.SetSelection(leaf.Start, leaf.Start+3)
	settle(tt)
	selected := ed.SelectedText()
	before := editor.ExportMarkdown(ed.Doc)
	if selected == "" {
		t.Fatal("missing selection")
	}
	clickToolbarPicker(t, tt, "更多快捷工具")
	clickToolbarPicker(t, tt, "粗体")
	if ed.SelectedText() != selected || !ed.CurrentStyle().Bold || editor.ExportMarkdown(ed.Doc) == before || !ed.Focused() {
		t.Fatalf("bold did not preserve %q or focus (now %q, focused=%v)", selected, ed.SelectedText(), ed.Focused())
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	settle(tt)
	if editor.ExportMarkdown(ed.Doc) != before {
		t.Fatal("one undo did not restore the document")
	}
}

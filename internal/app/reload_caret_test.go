package app

import (
	"fmt"
	"image"
	"image/color"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/mdz"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// writtenElsewhere is what another program does to a document, or the sync.
func writtenElsewhere(t *testing.T, a *App, tt *ui.Tester, rel, text string) {
	t.Helper()
	writeElsewhere(t, a, rel, text)
	a.filesChanged(a.state.ActiveSpace().ID, []mygo.FileEvent{written(rel)})
	settle(tt)
}

// caretBehind puts the caret behind the text of a paragraph.
func caretBehind(t *testing.T, a *App, text string) {
	t.Helper()
	for _, l := range a.doc.ed.Doc.Leaves() {
		if l.Block.Text() == text {
			a.doc.ed.SetSelection(l.End, l.End)
			a.doc.ed.Focus()
			return
		}
	}
	t.Fatalf("no paragraph %q", text)
}

const (
	readingClub      = "# 读书会\n\n开头。\n\n这个月\n\n- 第一本\n- 第二本\n\n结尾。\n"
	readingClubLater = "# 读书会安排\n\n新的一段。\n\n开头改了。\n\n这个月读\n\n- 第一本\n- 第二本\n\n结尾也改了。\n"
)

// readingClubViews open the reading club with the caret behind "这个月".
var readingClubViews = []struct {
	name string
	open func(t *testing.T, a *App, tt *ui.Tester, rel string)
	ed   func(d *document) *editor.Editor // that has the caret, nil for the source
}{
	{"page", func(t *testing.T, a *App, tt *ui.Tester, rel string) {
		writePage(t, a, rel, readingClub)
		a.open(rel)
		settle(tt)
		caretBehind(t, a, "这个月")
		settle(tt)
	}, func(d *document) *editor.Editor { return d.ed }},
	{"source", func(t *testing.T, a *App, tt *ui.Tester, rel string) {
		caretInSource(t, a, openSource(t, a, tt, rel, readingClub), "这个月")
		settle(tt)
	}, func(*document) *editor.Editor { return nil }},
	{"source beside the page", func(t *testing.T, a *App, tt *ui.Tester, rel string) {
		d := openSource(t, a, tt, rel, readingClub)
		a.toggleSourceSplit(d)
		settle(tt)
		caretInSource(t, a, d, "这个月")
		settle(tt)
	}, func(*document) *editor.Editor { return nil }},
	{"page beside the source", func(t *testing.T, a *App, tt *ui.Tester, rel string) {
		besideSource(t, a, tt, rel, "这个月")
	}, func(d *document) *editor.Editor { return d.sourcePreviewEd }},
}

// Another place of the document changes while the user writes: the caret stays
// in the words it stands in.
func TestTypingGoesOnWhereItWasAfterAReload(t *testing.T) {
	const rel = "读书会.md"
	want := strings.Replace(readingClubLater, "这个月读", "这个月读XYZ", 1)
	for _, view := range readingClubViews {
		t.Run(view.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			view.open(t, a, tt, rel)
			tt.Type("读")
			settle(tt)
			saveSettle(tt)
			writtenElsewhere(t, a, tt, rel, readingClubLater)
			tt.Type("XYZ")
			settle(tt)
			saveSettle(tt)
			if got := mustRead(t, root(a), rel); got != want {
				t.Errorf("the file is\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// Where nobody tells that a file changed, ⌘R has the document read it. The user goes
// on writing there too, also in the middle of a word, and undo stops at what the file
// said.
func TestTypingGoesOnWhereItWasAfterReadingAgain(t *testing.T) {
	const rel = "读书会.md"
	want := strings.Replace(readingClubLater, "这个月读", "这个月读世界", 1)
	for _, view := range readingClubViews {
		for _, composing := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, composing %v", view.name, composing), func(t *testing.T) {
				a, tt := newTestApp(t)
				view.open(t, a, tt, rel)
				tt.Type("读")
				settle(tt)
				saveSettle(tt)
				told := 0
				t.Cleanup(editor.StubIMEDismissal(func() { told++ }))
				if composing {
					tt.Compose("shi'jie", 3)
				}
				input := tt.TextInputState().Client
				writeElsewhere(t, a, rel, readingClubLater)
				tt.Key(ui.Cmd, ui.KeyR)
				settle(tt)
				if tt.TextInputState().Client != input || told != 0 {
					t.Errorf("the input method was interrupted, and told to stop %d times", told)
				}
				tt.Type("世界")
				settle(tt)
				saveSettle(tt)
				if got := mustRead(t, root(a), rel); got != want {
					t.Errorf("the file is\n%s\nwant\n%s", got, want)
				}
				for range 3 {
					tt.Key(ui.Cmd, ui.KeyZ)
					settle(tt)
				}
				saveSettle(tt)
				if got := mustRead(t, root(a), rel); got != readingClubLater {
					t.Errorf("undone, the file is\n%s", got)
				}
			})
		}
	}
}

// The user takes back what they typed while a save writes it to the file, and presses
// ⌘R. What the file says by now is from ArcMD itself, and does not come back.
func TestReadingAgainKeepsWhatWasTakenBackDuringASave(t *testing.T) {
	const rel, before = "甲.md", "# 甲\n\n正文\n"
	a, tt := newTestApp(t)
	writePage(t, a, rel, before)
	a.open(rel)
	settle(tt)
	caretBehind(t, a, "正文")
	settle(tt)
	tt.Type("多写")
	d, turn, saved := a.doc, fsutil.Exclusive(), make(chan struct{})
	d.startAsyncAutosave(func(func()) { close(saved) })
	tt.Key(ui.Cmd, ui.KeyZ)
	turn()
	<-saved
	if got := mustRead(t, root(a), rel); !d.saving || d.ed.Text() != "甲\n正文" || !strings.Contains(got, "多写") {
		t.Fatalf("setup: saving %v, the page shows %q, and the file is\n%s", d.saving, d.ed.Text(), got)
	}
	tt.Key(ui.Cmd, ui.KeyR)
	settle(tt)
	saveSettle(tt)
	if got := mustRead(t, root(a), rel); got != before || a.doc.text() != before {
		t.Errorf("the page shows %q, and the file is\n%s", a.doc.text(), got)
	}
}

// An agent may write the pictures of a page together with its text. The page shows
// both, however it comes to read the text again, and also beside the source.
func TestReadingAgainShowsTheNewPicture(t *testing.T) {
	const rel, page = "相册.md", "# 相册\n\n![](图.png)\n\n![](新图.png)\n\n"
	red, green, blue := color.RGBA{200, 30, 30, 255}, color.RGBA{30, 160, 60, 255}, color.RGBA{40, 80, 200, 255}
	for _, view := range []string{"alone", "beside its source", "beside its map"} {
		for _, how := range []string{"told", "asked", "opened again at once", "opened again"} {
			t.Run(how+", "+view, func(t *testing.T) {
				a, tt := newTestApp(t)
				a.state.Favorites = nil
				sp, other := a.state.ActiveSpace(), a.doc.rel
				drain := setupAsyncHarness(a) // a window decodes its pictures in the background
				shown := func() {
					for range 2 {
						settle(tt)
						drain()
					}
					settle(tt)
				}
				draw := func(name string, c color.RGBA) {
					if err := os.WriteFile(filepath.Join(root(a), name), encodeSolidPNG(t, 200, 80, c), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				count := func(c color.RGBA) (n int) {
					img := tt.Image()
					for y := range img.Rect.Dy() {
						for x := range img.Rect.Dx() {
							if img.RGBAAt(x, y) == c {
								n++
							}
						}
					}
					return n
				}
				draw("图.png", red)
				writePage(t, a, rel, page+"一张图，另一张还没画。\n")
				a.open(rel)
				a.togglePin(sp, rel) // it stays open while another document shows
				shown()
				least := 10000
				switch view {
				case "beside its source":
					a.toggleSource()
					a.toggleSourceSplit(a.doc)
				case "beside its map":
					least = count(red) + 1000 // the one on the page, and the one in the map
					a.toggleDocumentMap(a.doc)
				}
				shown()
				if n := count(red); n < least {
					t.Fatalf("%d pixels of the picture, want %d", n, least)
				}

				d := a.doc
				if strings.HasPrefix(how, "opened again") {
					a.open(other)
				}
				if how == "opened again" {
					shown()
				}
				draw("图.png", green)
				draw("新图.png", blue)
				writeElsewhere(t, a, rel, page+"两张图都画好了。\n")
				switch how {
				case "told":
					a.filesChanged(sp.ID, []mygo.FileEvent{written("图.png"), written("新图.png"), written(rel)})
				case "asked":
					tt.Key(ui.Cmd, ui.KeyR)
				default:
					a.open(rel)
				}
				shown()
				if a.doc != d || !strings.Contains(d.text(), "两张图都画好了。") {
					t.Fatalf("the page shows %q", a.doc.text())
				}
				if old, now, added := count(red), count(green), count(blue); old > 0 || now < least || added < least {
					t.Errorf("%d pixels of the old picture, %d of the new, and %d of the one that was missing, want 0 and %d", old, now, added, least)
				}
			})
		}
	}
}

// besideSource opens the reading club's page beside its source, with the caret
// on the page behind the text of a paragraph.
func besideSource(t *testing.T, a *App, tt *ui.Tester, rel, text string) {
	t.Helper()
	d := openSource(t, a, tt, rel, readingClub)
	a.toggleSourceSplit(d)
	settle(tt)
	for _, l := range d.sourcePreviewEd.Doc.Leaves() {
		if l.Block.Text() == text {
			d.sourcePreviewEd.SetSelection(l.End, l.End)
		}
	}
	d.sourceActiveSide = sourceSidePreview
	d.sourcePreviewEd.Focus()
	settle(tt)
}

// An agent that writes by way of ArcMD changes the open document, not its file.
// The caret stays in the words it stands in here, too.
func TestTypingGoesOnWhereItWasAfterAnAgentWrote(t *testing.T) {
	const rel = "读书会.md"
	want := strings.Replace(readingClubLater, "这个月读", "这个月读XYZ", 1)
	for _, view := range readingClubViews {
		for _, shown := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, shown %v", view.name, shown), func(t *testing.T) {
				a, tt := newTestApp(t)
				view.open(t, a, tt, rel)
				tt.Type("读")
				settle(tt)
				saveSettle(tt)
				if err := a.commitMarkdownForControl(a.state.ActiveSpace(), rel, readingClubLater); err != nil {
					t.Fatal(err)
				}
				if shown {
					settle(tt)
				}
				tt.Type("XYZ")
				settle(tt)
				saveSettle(tt)
				if got := mustRead(t, root(a), rel); got != want {
					t.Errorf("the file is\n%s\nwant\n%s", got, want)
				}
			})
		}
	}
}

// A document that stays open behind another one takes what is written there, also
// when nobody noticed that its file changed. Shown again, it has the caret in the
// words it stood in.
func TestTypingGoesOnWhereItWasOnceTheDocumentIsBack(t *testing.T) {
	const rel = "读书会.md"
	want := strings.Replace(readingClubLater, "这个月读", "这个月读XYZ", 1)
	for _, view := range readingClubViews {
		for _, writes := range []string{"an agent", "a program", "a program, unnoticed"} {
			t.Run(fmt.Sprintf("%s, %s", view.name, writes), func(t *testing.T) {
				a, tt := newTestApp(t)
				a.state.Favorites = nil
				sp, other := a.state.ActiveSpace(), a.doc.rel
				view.open(t, a, tt, rel)
				a.togglePin(sp, rel) // which keeps it open
				tt.Type("读")
				settle(tt)
				saveSettle(tt)
				d := a.doc
				a.open(other)
				settle(tt)
				switch writes {
				case "an agent":
					if err := a.commitMarkdownForControl(sp, rel, readingClubLater); err != nil {
						t.Fatal(err)
					}
					settle(tt)
				case "a program":
					writtenElsewhere(t, a, tt, rel, readingClubLater)
				default:
					writeElsewhere(t, a, rel, readingClubLater)
				}
				a.open(rel)
				settle(tt)
				if a.doc != d || d.hasUnsavedChanges() {
					t.Fatalf("the same document %v, unsaved changes %v", a.doc == d, d.hasUnsavedChanges())
				}
				if ed := view.ed(d); ed != nil { // a source waits for a click
					ed.Focus()
				} else {
					d.sourceFocusPending = true
				}
				a.modelChanged()
				settle(tt)
				tt.Type("XYZ")
				settle(tt)
				saveSettle(tt)
				if got := mustRead(t, root(a), rel); got != want {
					t.Errorf("the file is\n%s\nwant\n%s", got, want)
				}
			})
		}
	}
}

// What another program wrote is no step of the user's. Undo stops there, however
// often it is asked, and what it took back before can be redone.
func TestUndoStopsAtWhatAnotherProgramWrote(t *testing.T) {
	const rel = "读书会.md"
	want := strings.Replace(readingClubLater, "这个月读", "这个月读XYZ", 1)
	for _, view := range readingClubViews {
		for _, menu := range []bool{false, true} { // the Edit menu of macOS takes the keys
			t.Run(fmt.Sprintf("%s, menu %v", view.name, menu), func(t *testing.T) {
				a, tt := newTestApp(t)
				view.open(t, a, tt, rel)
				tt.Type("读")
				settle(tt)
				saveSettle(tt)
				writtenElsewhere(t, a, tt, rel, readingClubLater)
				press := func(command string, want string) { // more often than there are steps
					t.Helper()
					for range 3 {
						switch {
						case menu:
							tt.Command(command)
						case command == "undo":
							tt.Key(ui.Cmd, ui.KeyZ)
						default:
							tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
						}
						settle(tt)
					}
					saveSettle(tt)
					if got := mustRead(t, root(a), rel); got != want || a.doc.hasUnsavedChanges() {
						t.Errorf("%s: unsaved changes %v, and the file is\n%s", command, a.doc.hasUnsavedChanges(), got)
					}
				}
				press("undo", readingClubLater)
				tt.Type("XYZ")
				settle(tt)
				saveSettle(tt)
				if got := mustRead(t, root(a), rel); got != want {
					t.Fatalf("the file is\n%s\nwant\n%s", got, want)
				}
				press("undo", readingClubLater)
				if !menu || view.ed(a.doc) != nil { // else the text area has the text put back as an edit
					press("redo", want)
				}
				// A word typed and deleted again is there to undo, too.
				press("undo", readingClubLater)
				tt.Type("字")
				settle(tt)
				tt.Key(0, ui.KeyBackspace)
				settle(tt)
				if menu {
					tt.Command("undo")
				} else {
					tt.Key(ui.Cmd, ui.KeyZ)
				}
				settle(tt)
				saveSettle(tt)
				if got, want := mustRead(t, root(a), rel), strings.Replace(readingClubLater, "这个月读", "这个月读字", 1); got != want {
					t.Errorf("the word is not back:\n%s", got)
				}
			})
		}
	}
}

// What an agent, or another program, wrote is in the source by the next frame. What
// the user does before that is done to it all the same, and undo takes back that and
// nothing else.
func TestEditingBeforeTheNextFrameKeepsWhatOthersWrote(t *testing.T) {
	const rel = "读书会.md"
	for _, tc := range []struct {
		name     string
		view     int // of readingClubViews
		do       func(tt *ui.Tester)
		old, now string
	}{
		{"typed", 1, func(tt *ui.Tester) { tt.Type("XYZ") }, "这个月读", "这个月读XYZ"},
		{"typed beside the page", 2, func(tt *ui.Tester) { tt.Type("XYZ") }, "这个月读", "这个月读XYZ"},
		{"typed on the page beside it", 3, func(tt *ui.Tester) { tt.Type("XYZ") }, "这个月读", "这个月读XYZ"},
		{"composed", 1, func(tt *ui.Tester) { tt.Compose("shi'jie", 7); tt.Type("世界") }, "这个月读", "这个月读世界"},
		{"deleted", 1, func(tt *ui.Tester) { tt.Key(0, ui.KeyBackspace) }, "这个月读", "这个月"},
		{"indented", 1, func(tt *ui.Tester) { tt.Key(0, ui.KeyTab) }, "这个月读", "这个月读  "},
		{"line up", 1, func(tt *ui.Tester) { tt.Key(ui.Alt, ui.KeyUp) }, "\n这个月读", "这个月读\n"},
		{"line down", 1, func(tt *ui.Tester) { tt.Key(ui.Alt, ui.KeyDown) }, "这个月读\n", "\n这个月读"},
	} {
		for _, agent := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, agent %v", tc.name, agent), func(t *testing.T) {
				a, tt := newTestApp(t)
				readingClubViews[tc.view].open(t, a, tt, rel)
				tt.Type("读")
				settle(tt)
				saveSettle(tt)
				if agent {
					if err := a.commitMarkdownForControl(a.state.ActiveSpace(), rel, readingClubLater); err != nil {
						t.Fatal(err)
					}
				} else {
					writeElsewhere(t, a, rel, readingClubLater)
					a.filesChanged(a.state.ActiveSpace().ID, []mygo.FileEvent{written(rel)})
				}
				tc.do(tt)
				settle(tt)
				saveSettle(tt)
				if got, want := mustRead(t, root(a), rel), strings.Replace(readingClubLater, tc.old, tc.now, 1); got != want {
					t.Fatalf("the file is\n%s\nwant\n%s", got, want)
				}
				d := a.doc
				caretInSource(t, a, d, "这个月") // where the undo is asked for
				d.sourceFocusPending, d.sourceActiveSide = true, sourceSideCode
				settle(tt)
				for i := range 3 { // more often than the user did something
					tt.Key(ui.Cmd, ui.KeyZ)
					settle(tt)
					saveSettle(tt)
					if got := mustRead(t, root(a), rel); got != readingClubLater {
						t.Fatalf("undone %d times, the file is\n%s", i+1, got)
					}
					if agent {
						break // what an agent wrote can be undone as well
					}
				}
			})
		}
	}
}

// Back from the source, the page has the caret where the source had it, whatever
// was typed there, and whoever else changed the document meanwhile.
func TestTypingGoesOnWhereItWasAfterTheSource(t *testing.T) {
	const rel = "读书会.md"
	agent := func(t *testing.T, a *App, tt *ui.Tester) {
		if err := a.commitMarkdownForControl(a.state.ActiveSpace(), rel, readingClubLater); err != nil {
			t.Fatal(err)
		}
		settle(tt)
	}
	program := func(t *testing.T, a *App, tt *ui.Tester) { writtenElsewhere(t, a, tt, rel, readingClubLater) }
	for _, split := range []bool{false, true} {
		for _, tc := range []struct {
			name, typed string
			key         ui.Key // pressed after that
			writes      func(t *testing.T, a *App, tt *ui.Tester)
			want        string
		}{
			{"nothing", "", 0, nil, strings.Replace(readingClub, "这个月", "这个月XYZ", 1)},
			{"typed", "读", 0, nil, strings.Replace(readingClub, "这个月", "这个月读XYZ", 1)},
			{"moved", "", ui.KeyHome, nil, strings.Replace(readingClub, "这个月", "XYZ这个月", 1)},
			{"an agent wrote", "", 0, agent, strings.Replace(readingClubLater, "这个月", "这个月XYZ", 1)},
			{"typed, and an agent wrote", "读", 0, agent, strings.Replace(readingClubLater, "这个月读", "这个月读XYZ", 1)},
			{"moved, and an agent wrote", "", ui.KeyHome, agent, strings.Replace(readingClubLater, "这个月", "XYZ这个月", 1)},
			{"a program wrote", "", 0, program, strings.Replace(readingClubLater, "这个月", "这个月XYZ", 1)},
			{"typed, and a program wrote", "读", 0, program, strings.Replace(readingClubLater, "这个月读", "这个月读XYZ", 1)},
			{"moved, and a program wrote", "", ui.KeyHome, program, strings.Replace(readingClubLater, "这个月", "XYZ这个月", 1)},
		} {
			t.Run(fmt.Sprintf("%s, split %v", tc.name, split), func(t *testing.T) {
				a, tt := newTestApp(t)
				a.prefs.SourceSplit = split
				writePage(t, a, rel, readingClub)
				a.open(rel)
				settle(tt)
				caretBehind(t, a, "这个月")
				settle(tt)
				tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
				settle(tt)
				if !a.doc.source {
					t.Fatal("no source")
				}
				if tc.typed != "" {
					tt.Type(tc.typed)
				}
				if tc.key != 0 {
					tt.Key(0, tc.key)
				}
				settle(tt)
				saveSettle(tt)
				if tc.writes != nil {
					tc.writes(t, a, tt)
				}
				tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
				settle(tt)
				if a.doc.source {
					t.Fatal("still the source")
				}
				tt.Type("XYZ")
				settle(tt)
				saveSettle(tt)
				if got := mustRead(t, root(a), rel); got != tc.want {
					t.Errorf("the file is\n%s\nwant\n%s", got, tc.want)
				}
			})
		}
	}
}

// movedIn is where two pictures of the window differ, other than in the scrollbar
// at its right edge.
func movedIn(a, b *image.RGBA) (r image.Rectangle) {
	for y := a.Rect.Min.Y; y < a.Rect.Max.Y; y++ {
		for x := a.Rect.Min.X; x < a.Rect.Max.X-20; x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				r = r.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return r
}

// shownPlace is what a view shows at its top.
type shownPlace struct {
	text string
	by   float32
}

func (p shownPlace) same(as shownPlace) bool { return p.text == as.text && abs32Doc(p.by-as.by) < 1 }

// placesShown returns where the source is scrolled to, and the page beside it.
func placesShown(d *document) (source, page shownPlace) {
	pos := d.sourcePositionAt(d.previewScroll.Y())
	source = shownPlace{strings.Split(d.preview, "\n")[pos.line], pos.offset}
	if d.sourceSplit {
		pos := d.capturePreviewPosition()
		page = shownPlace{d.sourcePreviewEd.Doc.Blocks[pos.block].Text(), pos.offset}
	}
	return source, page
}

// longSource opens the source of a long document, beside its page when split, with
// the caret in the middle and scrolled there, or away from it.
func longSource(t *testing.T, a *App, tt *ui.Tester, rel string, split, away bool) *document {
	t.Helper()
	var b strings.Builder
	b.WriteString("# 长文档\n\n- 第一条\n\n")
	for i := range 100 { // of one row and of many, and only those shown are measured
		fmt.Fprintf(&b, "第 %d 段。%s\n\n", i+1, strings.Repeat("桌面端完成了两轮回归测试，剩下的问题周四前处理完。", 1+i%5))
	}
	text := b.String()
	before, _, _ := strings.Cut(text, "第 50 段")
	caret := utf8.RuneCountInString(before)
	d := openSource(t, a, tt, rel, text)
	if split {
		a.toggleSourceSplit(d)
	}
	settle(tt)
	d.previewCaret, d.previewCaretPending, d.previewScrollCenterPending = caret, true, true
	d.sourceCaret, d.sourceSelStart, d.sourceSelEnd = caret, caret, caret
	a.modelChanged()
	settle(tt)
	if away {
		d.sourceScrollLeader = sourceScrollCode
		d.previewScroll.SetY(1200)
		settle(tt)
	}
	return d
}

// What is read in the source, and on the page beside it, stays where it is while
// another program adds to the document above, wherever the caret is, and in every
// frame.
func TestSourceStaysInPlace(t *testing.T) {
	const rel = "长.md"
	for _, agent := range []bool{true, false} {
		for _, split := range []bool{false, true} {
			for _, away := range []bool{false, true} {
				t.Run(fmt.Sprintf("agent %v, split %v, caret away %v", agent, split, away), func(t *testing.T) {
					a, tt := newTestApp(t)
					longSource(t, a, tt, rel, split, away)
					source, page := placesShown(a.doc)
					for range 2 {
						now := strings.Replace(a.doc.preview, "- 第一条\n", "- 第一条\n- 又一条\n", 1)
						if !agent {
							writeElsewhere(t, a, rel, now)
							a.filesChanged(a.state.ActiveSpace().ID, []mygo.FileEvent{written(rel)})
						} else if err := a.commitMarkdownForControl(a.state.ActiveSpace(), rel, now); err != nil {
							t.Fatal(err)
						}
						tt.Frame()
						first := tt.Image()
						for range 5 {
							tt.Frame()
						}
						if r := movedIn(first, tt.Image()); !r.Empty() {
							t.Errorf("the first frame shows %v elsewhere", r)
						}
						settle(tt)
						if s, p := placesShown(a.doc); !s.same(source) || !p.same(page) {
							t.Errorf("shows %+v and %+v, not %+v and %+v", s, p, source, page)
						}
					}
				})
			}
		}
	}
}

// Another document is read meanwhile. Back in the source, and on the page beside it,
// is what was read there, wherever the caret is, and whoever wrote in it by then. The
// source has it in the first frame.
func TestSourceIsWhereItWasLeft(t *testing.T) {
	const rel = "长.md"
	for _, writes := range []string{"nobody", "an agent", "a program"} {
		for _, split := range []bool{false, true} {
			for _, away := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s wrote, split %v, caret away %v", writes, split, away), func(t *testing.T) {
					a, tt := newTestApp(t)
					a.state.Favorites = nil
					sp, other := a.state.ActiveSpace(), a.doc.rel
					d := longSource(t, a, tt, rel, split, away)
					a.togglePin(sp, rel) // which keeps it open
					settle(tt)
					source, page := placesShown(d)
					a.open(other)
					settle(tt)
					now := strings.Replace(d.preview, "- 第一条\n", "- 第一条\n- 又一条\n", 1)
					switch writes {
					case "an agent":
						if err := a.commitMarkdownForControl(sp, rel, now); err != nil {
							t.Fatal(err)
						}
						settle(tt)
					case "a program":
						writtenElsewhere(t, a, tt, rel, now)
					}
					a.open(rel)
					tt.Frame()
					code, _ := tt.Find("Markdown 源码视口")
					shown := image.Rect(int(code.X), int(code.Y), int(code.X+code.W), int(code.Y+code.H))
					first := tt.Image().SubImage(shown).(*image.RGBA)
					settle(tt)
					if s, p := placesShown(d); a.doc != d || !s.same(source) || !p.same(page) {
						t.Errorf("shows %+v and %+v, not %+v and %+v", s, p, source, page)
					}
					if r := movedIn(first, tt.Image()); !r.Empty() {
						t.Errorf("the first frame shows %v elsewhere", r)
					}
				})
			}
		}
	}
}

// meetingNotes is of lines that take one row in the source and two, with a place
// to write in the middle.
func meetingNotes() string {
	var b strings.Builder
	b.WriteString("# 周会纪要\n\n## 进展\n\n- 第一条\n\n")
	for half := range 2 {
		for i := range 25 {
			fmt.Fprintf(&b, "%d. 讨论记录：桌面端完成了两轮回归测试，剩下的问题周四前处理完，负责人是第 %d 组。\n", i+1, 25*half+i+1)
		}
		if half == 0 {
			b.WriteString("\n## 要写字的地方\n\n写在这里：\n\n留着不动。\n\n## 下午的讨论\n\n")
		}
	}
	return b.String()
}

// pageBesideSource opens the meeting notes with their page beside the source, and
// clicks behind "写在这里：" on the page. It returns the middle of the page, and
// where the source is with its numbers.
func pageBesideSource(t *testing.T, a *App, tt *ui.Tester, rel string) (d *document, page ui.Point, code image.Rectangle) {
	t.Helper()
	d = openSource(t, a, tt, rel, meetingNotes())
	a.toggleSourceSplit(d)
	settle(tt)
	source, _ := tt.Find("Markdown 源码视口")
	left, _ := tt.Find("文档")
	ed := d.sourcePreviewEd
	for _, l := range ed.Doc.Leaves() {
		if l.Block.Text() != "写在这里：" {
			continue
		}
		var r ui.Rect
		for range 4 { // It comes near as the page measures what is above it.
			d.beginPreviewScroll()
			r, _, _ = ed.BoundsForRange(ui.TextInputRange{Start: l.End, End: l.End})
			ed.SetScrollYImmediate(r.Y - 240)
			settle(tt)
		}
		tt.ClickAt(ui.Point{X: left.X + r.X + 2, Y: source.Y + r.Y - ed.Scroll.Y() + r.H/2})
		settle(tt)
		if ed.Caret != l.End {
			t.Fatalf("clicked at %d, not %d", ed.Caret, l.End)
		}
		return d, ui.Point{X: left.Center().X, Y: source.Center().Y}, image.Rect(int(left.X+left.W)+1, int(source.Y), int(source.X+source.W), int(source.Y+source.H))
	}
	t.Fatal("no place to write")
	return
}

// What is written on the page beside the source stays where it is while another
// program adds to the document above, and so does its caret, and the source with
// the numbers of its lines, in every frame. An input method that composes, and is
// done, is no reason to move them.
func TestSourceStaysBesideWhatIsWrittenOnThePage(t *testing.T) {
	const rel = "周会.md"
	for _, agent := range []bool{true, false} {
		for _, composes := range []bool{true, false} {
			t.Run(fmt.Sprintf("agent %v, composes %v", agent, composes), func(t *testing.T) {
				a, tt := newTestApp(t)
				d, _, code := pageBesideSource(t, a, tt, rel)
				if composes {
					for _, letters := range []string{"s", "sh", "shi"} {
						tt.Compose(letters, len(letters))
						settle(tt)
					}
				}
				source, page := placesShown(d)
				check := func(when string, area image.Rectangle) {
					t.Helper()
					shown := func() *image.RGBA { return tt.Image().SubImage(area).(*image.RGBA) }
					var frames []*image.RGBA
					for range 6 {
						tt.Frame()
						frames = append(frames, shown())
					}
					settle(tt)
					for i, m := range frames {
						if r := movedIn(m, shown()); !r.Empty() {
							t.Errorf("%s, frame %d shows %v elsewhere", when, i+1, r)
						}
					}
					if s, p := placesShown(d); !s.same(source) || !p.same(page) {
						t.Errorf("%s, it shows %+v and %+v, not %+v and %+v", when, s, p, source, page)
					}
				}
				for i := range 3 {
					now := strings.Replace(mustRead(t, root(a), rel), "- 第一条\n", "- 第一条\n- 又一条\n", 1)
					if !agent {
						writeElsewhere(t, a, rel, now)
						a.filesChanged(a.state.ActiveSpace().ID, []mygo.FileEvent{written(rel)})
					} else if err := a.commitMarkdownForControl(a.state.ActiveSpace(), rel, now); err != nil {
						t.Fatal(err)
					}
					check(fmt.Sprintf("after write %d", i+1), tt.Image().Rect)
				}
				tt.Type("是")
				page.text = "写在这里：是"
				check("typed", code)
			})
		}
	}
}

// The numbers of the source are beside their lines in every frame while the page
// beside it is scrolled or written on, so that the next frame shows them the same.
func TestNumbersKeepUpWithTheSource(t *testing.T) {
	for _, tc := range []struct {
		name  string
		times int
		do    func(tt *ui.Tester, page ui.Point, i int)
	}{
		{"scrolled up", 60, func(tt *ui.Tester, page ui.Point, _ int) { tt.Wheel(page, 0, -45, true, 0) }},
		{"scrolled down", 60, func(tt *ui.Tester, page ui.Point, _ int) { tt.Wheel(page, 0, 45, true, 0) }},
		{"written on", 16, func(tt *ui.Tester, _ ui.Point, i int) {
			if i%2 == 0 {
				tt.Key(0, ui.KeyEnter)
			} else {
				tt.Type("新的一行。" + strings.Repeat("一句很长的话，会折行。", i%5))
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			d, page, code := pageBesideSource(t, a, tt, "周会.md")
			tt.Advance(sourceFlashHold + sourceFlashFade)
			shown := func() *image.RGBA {
				tt.Frame()
				return tt.Image().SubImage(code).(*image.RGBA)
			}
			at := d.previewScroll.Y()
			for i := range tc.times {
				tc.do(tt, page, i)
				if r := movedIn(shown(), shown()); !r.Empty() {
					t.Fatalf("time %d, the next frame shows %v elsewhere", i+1, r)
				}
			}
			if d.previewScroll.Y() == at {
				t.Error("the source did not follow")
			}
		})
	}
}

// The arrow keys move the caret on the page out of the view, and the page scrolls to
// it. The source beside it follows line by line, without a jump and without going
// back, however fast they come.
func TestSourceFollowsTheArrowKeysOnThePage(t *testing.T) {
	for frames := range 4 { // from one key to the next, after the first
		t.Run(fmt.Sprint(frames+1), func(t *testing.T) {
			a, tt := newTestApp(t)
			d, _, _ := pageBesideSource(t, a, tt, "周会.md")
			follow := func(k ui.Key, way float32) {
				t.Helper()
				from := d.sourceLines.ScrollY
				at := from
				for i := range 60 {
					tt.Key(0, k)
					for range frames + 1 {
						tt.Frame()
						if by := (d.sourceLines.ScrollY - at) * way; by < -1.5 || by > 100 {
							t.Fatalf("key %d takes it from %.1f to %.1f", i+1, at, d.sourceLines.ScrollY)
						}
						at = d.sourceLines.ScrollY
					}
				}
				if (at-from)*way < 200 {
					t.Errorf("it goes only from %.1f to %.1f", from, at)
				}
			}
			for range 30 { // to the top of the view
				tt.Key(0, ui.KeyUp)
				settle(tt)
			}
			follow(ui.KeyUp, -1)
			for range 30 {
				tt.Key(0, ui.KeyDown)
				settle(tt)
			}
			follow(ui.KeyDown, 1)
		})
	}
}

// The same once a conflict is settled, whichever side the words are from.
func TestTypingGoesOnWhereItWasAfterAMerge(t *testing.T) {
	for side, line := range map[string]string{
		"采用这里的修改":  "灰度期间只发布修复，不发布新功能，写在这里。",
		"采用磁盘上的文件": "灰度期间暂停其他功能发布，紧急修复除外，写在这里。",
		"自己改":      "All other work waits，写在这里",
	} {
		t.Run(side, func(t *testing.T) {
			d := newDiskDemo(t) // where the caret is behind what was typed
			d.a.doc.ed.Focus()
			settle(d.tt)
			d.tap("逐处选择")
			d.tap(side)
			if side == "自己改" {
				d.tt.Type("All other work waits")
				settle(d.tt)
				d.tap("用这段")
			}
			d.tap("完成合并")
			d.noMerge()
			d.tt.Type("，写在这里")
			settle(d.tt)
			saveSettle(d.tt)
			if got := d.read(gitDemoMinutes); !strings.Contains(got, line) {
				t.Errorf("no %q in\n%s", line, got)
			}
		})
	}
}

// And once one side is taken as a whole, right from the strip.
func TestTypingGoesOnWhereItWasAfterOneSideIsTaken(t *testing.T) {
	for press, line := range map[string]string{
		"保留我的修改":  "灰度期间只发布修复，不发布新功能，写在这里。",
		"用磁盘上的版本": "灰度期间暂停其他功能发布，紧急修复除外，写在这里。",
	} {
		for _, source := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, source %v", press, source), func(t *testing.T) {
				d := newDiskDemo(t)
				if source {
					d.a.toggleSource()
				}
				settle(d.tt)
				d.tap(press)
				d.tt.Type("，写在这里")
				settle(d.tt)
				saveSettle(d.tt)
				if got := d.read(gitDemoMinutes); !strings.Contains(got, line) {
					t.Errorf("no %q in\n%s", line, got)
				}
			})
		}
	}
}

// And once an older version is back.
func TestTypingGoesOnWhereItWasAfterAVersionIsBack(t *testing.T) {
	a, tt := newTestApp(t)
	writePage(t, a, "读书会.md", readingClubLater)
	a.open("读书会.md")
	settle(tt)
	if err := a.commitMarkdownForControl(a.state.ActiveSpace(), "读书会.md", readingClub); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	caretBehind(t, a, "这个月")
	settle(tt)
	a.openVersions()
	settle(tt)
	a.selectVersion(len(a.versions.versions) - 1)
	a.restoreVersion()
	settle(tt)
	tt.Type("XYZ")
	settle(tt)
	saveSettle(tt)
	if got, want := mustRead(t, root(a), "读书会.md"), strings.Replace(readingClubLater, "这个月读", "这个月XYZ读", 1); got != want {
		t.Errorf("the file is\n%s\nwant\n%s", got, want)
	}
}

// An input method composes while another place of the document changes. What it
// composes is not in the document yet, and goes where it was begun.
func TestComposingGoesOnWhereItWasAfterAReload(t *testing.T) {
	const text = "# 日记\n\n今天\n\n明天要做的事情有很多，先列在这里。\n\n| 事情 | 时间 |\n| --- | --- |\n| 开会 | 十点 |\n\n结尾。\n"
	later := strings.Replace("先看这里。\n\n"+text, "结尾。", "结尾改了。", 1)
	for _, tc := range []struct{ name, block, selected, typed, becomes string }{
		{"behind a word", "今天", "", "今天", "今天下雨了"},
		{"in a cell", "开会", "", "开会", "开会下雨了"},
		{"instead of words", "明天要做的事情有很多，先列在这里。", "先列在这里。", "先列在这里。", "下雨了"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			writePage(t, a, "日记.md", text)
			a.open("日记.md")
			settle(tt)
			caretBehind(t, a, tc.block)
			end := a.doc.ed.Caret
			a.doc.ed.SetSelection(end-utf8.RuneCountInString(tc.selected), end)
			settle(tt)
			tt.Compose("xia'yu", 6)
			tt.Frame()
			writtenElsewhere(t, a, tt, "日记.md", later)
			tt.Compose("xia'yu'le", 9)
			tt.Frame()
			tt.Type("下雨了")
			settle(tt)
			saveSettle(tt)
			if got, want := mustRead(t, root(a), "日记.md"), strings.Replace(later, tc.typed, tc.becomes, 1); got != want {
				t.Errorf("the file is\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// caretInSource puts the caret of the source behind the first text in it.
func caretInSource(t *testing.T, a *App, d *document, text string) {
	t.Helper()
	before, _, ok := strings.Cut(d.preview, text)
	if !ok {
		t.Fatalf("no %q in the source", text)
	}
	at := utf8.RuneCountInString(before + text)
	d.previewCaret, d.previewCaretPending = at, true
	d.sourceCaret, d.sourceSelStart, d.sourceSelEnd = at, at, at
	a.modelChanged()
}

// An agent, or another program, changes another place of the document while an
// input method composes. It is not to notice: a new text input would end what it
// composes, and so would telling it to stop. Its word goes in where it was begun,
// whether it gets more letters or not.
func TestComposingGoesOnWhileTheDocumentChanges(t *testing.T) {
	const rel = "读书会.md"
	for _, view := range readingClubViews {
		for _, agent := range []bool{true, false} {
			for _, then := range []string{"its word", "more letters", "nothing"} {
				t.Run(fmt.Sprintf("%s, agent %v, %s", view.name, agent, then), func(t *testing.T) {
					a, tt := newTestApp(t)
					view.open(t, a, tt, rel)
					tt.Type("读")
					settle(tt)
					saveSettle(tt)
					told := 0
					t.Cleanup(editor.StubIMEDismissal(func() { told++ }))
					tt.Compose("shi'jie", 3)
					input := tt.TextInputState().Client
					if agent {
						if err := a.commitMarkdownForControl(a.state.ActiveSpace(), rel, readingClubLater); err != nil {
							t.Fatal(err)
						}
						settle(tt)
					} else {
						writtenElsewhere(t, a, tt, rel, readingClubLater)
					}
					if tt.TextInputState().Client != input || told != 0 {
						t.Errorf("the input method was interrupted, and told to stop %d times", told)
					}
					if got := mustRead(t, root(a), rel); got != readingClubLater || a.doc.hasUnsavedChanges() {
						t.Errorf("unsaved changes %v, and the file is\n%s", a.doc.hasUnsavedChanges(), got)
					}
					if ed := view.ed(a.doc); ed != nil {
						m, _ := ed.MarkedRange()
						if got, _ := ed.TextForRange(m); got != "shi'jie" || ed.Caret != m.Start+3 {
							t.Errorf("it composes %q with the caret at %d of it", got, ed.Caret-m.Start)
						}
					}
					want := strings.Replace(readingClubLater, "这个月读", "这个月读世界", 1)
					switch then {
					case "more letters":
						tt.Compose("shi'jie'bei", 11)
						want = strings.Replace(readingClubLater, "这个月读", "这个月读世界杯", 1)
						tt.Type("世界杯")
					case "its word":
						tt.Type("世界")
					case "nothing":
						tt.Compose("", 0)
						want = readingClubLater
					}
					settle(tt)
					saveSettle(tt)
					if got := mustRead(t, root(a), rel); got != want {
						t.Errorf("the file is\n%s\nwant\n%s", got, want)
					}
					if then != "nothing" {
						tt.Key(ui.Cmd, ui.KeyZ)
						settle(tt)
						saveSettle(tt)
						if got := mustRead(t, root(a), rel); got != readingClubLater {
							t.Errorf("undone, the file is\n%s", got)
						}
					}
				})
			}
		}
	}
}

// An agent exports the document while an input method composes in it, which goes
// on. The letters are in the document no more than in its file.
func TestComposingGoesOnWhileAnAgentExports(t *testing.T) {
	const rel = "读书会.md"
	for _, format := range []string{"md", "mdz", "pdf"} {
		t.Run(format, func(t *testing.T) {
			a, tt := newTestApp(t)
			readingClubViews[0].open(t, a, tt, rel)
			told := 0
			t.Cleanup(editor.StubIMEDismissal(func() { told++ }))
			tt.Compose("shi'jie", 7)
			out := filepath.Join(t.TempDir(), "out."+format)
			if _, err := a.ctlExportDoc(fmt.Appendf(nil, `{"path":%q,"out":%q}`, rel, out)); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !a.doc.ed.Composing() || told != 0 {
				t.Errorf("composing %v, told to stop %d times", a.doc.ed.Composing(), told)
			}
			var got string
			switch format {
			case "md":
				got = mustRead(t, filepath.Dir(out), filepath.Base(out))
			case "mdz":
				archive, err := mdz.Open(out)
				if err != nil {
					t.Fatal(err)
				}
				defer archive.Close()
				if got, err = archive.ReadMarkdown("index.md"); err != nil {
					t.Fatal(err)
				}
			}
			if strings.Contains(got, "shi") || format != "pdf" && !strings.Contains(got, "这个月") {
				t.Errorf("the agent gets\n%s", got)
			}
			tt.Type("世界")
			settle(tt)
			saveSettle(tt)
			if got, want := mustRead(t, root(a), rel), strings.Replace(readingClub, "这个月", "这个月世界", 1); got != want {
				t.Errorf("the file is\n%s", got)
			}
		})
	}
}

// What is selected stays selected, and the page where it was scrolled to.
func TestReloadKeepsSelectionAndScroll(t *testing.T) {
	a, tt := newTestApp(t)
	text := "# 长文档\n\n" + strings.Repeat("一段。\n\n", 200) + "选中这几个字。\n"
	writePage(t, a, "长.md", text)
	a.open("长.md")
	settle(tt)
	caretBehind(t, a, "选中这几个字。")
	settle(tt)
	end := a.doc.ed.Caret
	a.doc.ed.SetSelection(end-5, end-1)
	a.doc.ed.SetScrollYImmediate(300)
	settle(tt)
	writtenElsewhere(t, a, tt, "长.md", strings.Replace(text, "一段。", "这一段改了。", 1))
	if y := a.doc.ed.Scroll.Y(); y != 300 {
		t.Errorf("scrolled to %v", y)
	}
	all := []rune(a.doc.ed.Text())
	if got := string(all[a.doc.ed.Anchor:a.doc.ed.Caret]); got != "这几个字" {
		t.Errorf("%q is selected", got)
	}
}

// The page shows what another program wrote in one frame, and the outline beside it
// does not come in anew.
func TestReloadShowsInOneFrame(t *testing.T) {
	a, tt := newTestApp(t)
	text := "# 长文档\n\n" + strings.Repeat("## 小节\n\n一段。\n\n", 40)
	writePage(t, a, "长.md", text)
	a.open("长.md")
	settle(tt)
	if !a.doc.ed.OutlineOpen() {
		t.Fatal("no outline")
	}
	writeElsewhere(t, a, "长.md", strings.Replace(text, "一段。", "一段。\n\n又一段。", 1))
	a.filesChanged(a.state.ActiveSpace().ID, []mygo.FileEvent{written("长.md")})
	tt.Frame()
	first := tt.Image()
	for range 5 {
		tt.Frame()
	}
	if r := movedIn(first, tt.Image()); !r.Empty() {
		t.Errorf("the first frame shows %v elsewhere", r)
	}
	if !strings.Contains(a.doc.text(), "又一段。") {
		t.Error("the page does not show what was written")
	}
}

// A page scrolled to its end stays there: the backlinks below the text are part
// of its height from the first frame on.
func TestReloadAtTheEndKeepsScroll(t *testing.T) {
	a, tt := newTestApp(t)
	text := "# 长文档\n\n" + strings.Repeat("一段。\n\n", 200)
	writePage(t, a, "长.md", text)
	a.open("长.md")
	settle(tt)
	a.doc.ed.SetScrollYImmediate(a.doc.ed.Scroll.MaxY())
	settle(tt)
	at := a.doc.ed.Scroll.Y()
	if at < 1000 {
		t.Fatalf("the end of the page is at %v", at)
	}
	writtenElsewhere(t, a, tt, "长.md", strings.Replace(text, "一段。", "这一段改了。", 1))
	if y := a.doc.ed.Scroll.Y(); y != at {
		t.Errorf("scrolled from %v to %v", at, y)
	}
}

// The button that syncs leaves the caret in the document.
func TestTypingGoesOnAfterTheSyncButton(t *testing.T) {
	const line = "桌面端完成了两轮回归测试，剩下 12 个问题。周四前把安装包发给内测用户，收集启动速度和同步稳定性的反馈。"
	for _, changed := range []bool{false, true} {
		t.Run(fmt.Sprint(changed), func(t *testing.T) {
			d := newCloudDemo(t)
			a := d.a
			a.open(gitDemoMinutes)
			a.openCloudPanel()
			settle(d.tt)
			caretBehind(t, a, line)
			settle(d.tt)
			want := strings.Replace(d.read(gitDemoMinutes), line, line+"接着写", 1)
			if changed {
				d.cloudGets(a.state.ActiveSpace(), gitDemoMinutes, "先看这里。\n\n"+d.read(gitDemoMinutes))
				want = "先看这里。\n\n" + want
			}
			d.tap("立即同步")
			settle(d.tt)
			d.tt.Type("接着写")
			settle(d.tt)
			if got := d.read(gitDemoMinutes); got != want {
				t.Errorf("the file is\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// A dialog has the keys while another place of the document changes. The
// document has them again once the dialog is closed.
func TestTypingGoesOnAfterADialogOverAReload(t *testing.T) {
	const rel = "读书会.md"
	want := strings.Replace(readingClubLater, "这个月读", "这个月读XYZ", 1)
	for name, dialog := range map[string]func(a *App){
		"command bar": func(a *App) { a.openPalette() },
		"settings":    func(a *App) { a.settingsOpen = true; a.modelChanged() },
	} {
		for _, view := range readingClubViews {
			t.Run(name+" over the "+view.name, func(t *testing.T) {
				a, tt := newTestApp(t)
				view.open(t, a, tt, rel)
				tt.Type("读")
				settle(tt)
				saveSettle(tt)
				dialog(a)
				settle(tt)
				writtenElsewhere(t, a, tt, rel, readingClubLater)
				tt.Key(0, ui.KeyEscape)
				settle(tt)
				tt.Type("XYZ")
				settle(tt)
				saveSettle(tt)
				if got := mustRead(t, root(a), rel); got != want {
					t.Errorf("the file is\n%s\nwant\n%s", got, want)
				}
			})
		}
	}
}

func TestFollowPlaces(t *testing.T) {
	for _, tc := range []struct{ name, was, now string }{ // | is the place
		{"nothing changed", "一\n二|\n三", "一\n二|\n三"},
		{"a line before", "一\n二|\n三", "新\n一\n二|\n三"},
		{"lines on both sides", "一\n二|\n三", "一改\n二|\n三改"},
		{"more in the line", "一\n今天下雨|\n三", "一\n今天下雨|，不出门\n三"},
		{"more before it in the line", "今天|下雨", "听说今天|下雨"},
		{"other words around it", "今天下|雨了", "今天放晴|了"},
		{"the line and those beside it", "一一\n今天下雨|\n三三", "一二三\n四五六\n今天下雨|了\n七八九"},
		{"the line is gone", "一\n二|\n三", "一\n|三"},
		{"the last line is gone", "一\n二|", "一|"},
		{"all is gone", "一\n二|", "|"},
		{"all is new", "|", "|一\n二"},
		{"another line in its place", "一\n今天下雨|\n三", "一\n出门去|\n三"},
		{"other lines in its place", "一\n二\n今天|下雨\n三", "一\n四\n出门去|\n五\n三"},
		{"an emoji half alike", "😀|", "😁|"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at := strings.Index(tc.was, "|")
			was, now := strings.Replace(tc.was, "|", "", 1), strings.Replace(tc.now, "|", "", 1)
			got := followPlaces(was, now, at)[0]
			if shown := now[:got] + "|" + now[got:]; shown != tc.now {
				t.Errorf("at %q, want %q", shown, tc.now)
			}
		})
	}
	r := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		was, now := randomText(r), randomText(r)
		at := []int{}
		for i := range was + " " {
			at = append(at, i)
		}
		for i, b := range followPlaces(was, now, at...) {
			if b < 0 || b > len(now) || !utf8.ValidString(now[:b]) {
				t.Fatalf("%q at %d is at %d of %q", was, at[i], b, now)
			}
		}
	}
}

func randomText(r *rand.Rand) string {
	var b strings.Builder
	for range r.IntN(12) {
		b.WriteString([]string{"\n", "a", "字", "😀", "\n\n", "é"}[r.IntN(6)])
	}
	return b.String()
}

func TestFollowEdit(t *testing.T) {
	for _, tc := range []struct{ name, was, typed, now, want string }{
		{"typed", "一\n二三", "一\n二X三", "新\n一\n二三", "新\n一\n二X三"},
		{"deleted", "一\n二三", "一\n三", "新\n一\n二三", "新\n一\n三"},
		{"a new line", "一\n二三", "一\n二\n三", "新\n一\n二三四", "新\n一\n二\n三四"},
		{"instead of words", "一\n今天下雨", "一\n今天出门", "一改\n今天下雨，在家", "一改\n今天出门，在家"},
		{"in a line that is gone", "一\n二\n三", "一\n二X\n三", "一\n三", "一\nX三"},
	} {
		if got := followEdit(tc.was, tc.typed, tc.now); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	r := rand.New(rand.NewPCG(3, 4))
	for range 20000 {
		was, typed, now := randomText(r), randomText(r), randomText(r)
		if got := followEdit(was, typed, now); !utf8.ValidString(got) {
			t.Fatalf("%q typed of %q is %q in %q", typed, was, got, now)
		}
		if got := followEdit(was, typed, was); got != typed {
			t.Fatalf("%q typed of %q is %q", typed, was, got)
		}
		if got := followEdit(was, was, now); got != now {
			t.Fatalf("%q without an edit is %q", now, got)
		}
	}
}

// A program that changes every line of a long document must not stop the window:
// each line looks a little like all the others.
func TestFollowingACaretIsQuick(t *testing.T) {
	text := func(head string) string {
		var b strings.Builder
		for i := range 10000 {
			fmt.Fprintf(&b, "%s第 %d 行，剩下的问题周四前处理完，再收集启动速度的反馈。\n", head, i)
		}
		return b.String()
	}
	was, now := text("- "), text("* ")
	at := strings.Index(was, "第 5000 行")
	start := time.Now()
	got := followPlaces(was, now, at)[0]
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("it took %v", took)
	}
	if got != at {
		t.Errorf("at %d, want %d", got, at)
	}
}

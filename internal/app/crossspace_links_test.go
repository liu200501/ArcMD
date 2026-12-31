package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/wiki"
)

// Both forms point to the same section before the move. Check the document
// actually loaded from the stored reference, not just its new spelling.
func TestLinksFollowFolderAcrossSpaces(t *testing.T) {
	a, _ := newTestApp(t)
	from := a.state.ActiveSpace()
	to := a.state.Add("Other", t.TempDir())
	third := a.state.Add("Third", t.TempDir())
	const file = "Bundle/Trip.md"
	const refs = "[[/Bundle/Trip#Details|Shown]]\n\n![[/Bundle/Trip#Details|Shown]]\n"
	noteSectionFile(t, from, "Trip.md", "# Details\n\nRoot")
	noteSectionFile(t, from, file, "# Details\n\nInside Bundle")
	noteSectionFile(t, from, "Host.md", refs)
	noteSectionFile(t, from, "Locked.md", refs)
	from.SetReadOnly("Locked.md", true)
	noteSectionFile(t, third, file, "# Details\n\nUnrelated")
	noteSectionFile(t, third, "Other.md", strings.ReplaceAll(refs, "/Bundle/", "//"+from.ID+"/Bundle/"))
	noteSectionFile(t, third, "Local.md", refs)
	a.refreshTree()

	check := func(host *space.Space, rel string, want *space.Space) {
		t.Helper()
		text := mustRead(t, host.Root, rel)
		links := wiki.Links(text)
		if len(links) != 1 || !strings.HasSuffix(text[links[0].Start:links[0].End], "#Details|Shown]]") {
			t.Fatalf("%s lost a link or its label: %q", rel, text)
		}
		if sp, p, ok := a.findWiki(host.ID, rel, links[0].Target); !ok || sp != want || p != file {
			t.Errorf("%s link %q resolved to %v/%s, want %s/%s", rel, links[0].Target, sp, p, want.ID, file)
		}
		doc := openDocument(host, rel, text, false)
		urls := doc.ed.ImageURLs()
		if len(urls) != 1 || !strings.Contains(text, "![["+links[0].Target+"#Details|Shown]]") {
			t.Errorf("%s has different references: %q", rel, text)
		}
		if len(urls) == 1 {
			section, err := a.loadNoteSectionFor(doc, urls[0])
			if err != nil || !strings.Contains(section.Document.PlainText(), "Inside Bundle") {
				t.Errorf("%s embedded the wrong note with %q: %v", rel, urls[0], err)
			}
		}
	}
	check(from, "Host.md", from)
	for _, step := range [][2]*space.Space{{from, to}, {to, from}} {
		if got := a.moveAcross(step[0].ID, "Bundle", step[1].ID, ""); got != "Bundle" {
			t.Fatalf("moved to %q", got)
		}
		check(from, "Host.md", step[1])
		check(third, "Other.md", step[1])
		if got := mustRead(t, third.Root, "Local.md"); got != refs {
			t.Errorf("other space changed: %q", got)
		}
		if got := mustRead(t, from.Root, "Locked.md"); got != refs {
			t.Errorf("locked host changed: %q", got)
		}
	}
}

func TestLinksFollowNumberedMoveWithDraft(t *testing.T) {
	a, _ := newTestApp(t)
	from := a.state.ActiveSpace()
	to := a.state.Add("Other", t.TempDir())
	noteSectionFile(t, from, "Bundle/Trip.md", "# Details\n\nMoving")
	noteSectionFile(t, to, "Bundle/Trip.md", "# Details\n\nOccupied")
	noteSectionFile(t, from, "Notes/Bundle/Trip.md", "# Details\n\nNearby")
	const keep = "[[Bundle/Trip]] and [[Trip]] and `[[/Bundle/Trip]]`"
	noteSectionFile(t, from, "Notes/Index.md", keep+"\n")
	noteSectionFile(t, from, "Links.md", "[[Bundle/Trip.md|Trip]]\n")
	a.refreshTree()
	a.open("Notes/Index.md")
	d := a.doc
	d.source = true
	d.ensureSourceInit()
	d.preview += "\nDraft [[../Bundle/Trip#Details|Read]]\n\n![[/Bundle/Trip#Details|Shown]]\n"
	a.prefs.NoAutosave = true
	moved := a.moveAcross(from.ID, "Bundle", to.ID, "")
	if moved == "" || moved == "Bundle" {
		t.Fatalf("expected a numbered folder, got %q", moved)
	}
	target := "//" + to.ID + "/" + moved + "/Trip.md"
	if !strings.Contains(d.preview, keep) || !strings.Contains(d.preview, "Draft [["+target+"#Details|Read]]") ||
		!strings.Contains(d.preview, "![["+target+"#Details|Shown]]") {
		t.Errorf("source after move: %q", d.preview)
	}
	if data := mustRead(t, from.Root, "Notes/Index.md"); data != keep+"\n" {
		t.Fatalf("moving the target saved an unrelated draft: %q", data)
	}
	if !a.flush() {
		t.Fatal("could not save draft")
	}
	inFile(t, a, "Links.md", "[["+target+"|Trip]]")
	inFile(t, a, "Notes/Index.md", keep, "Draft [["+target+"#Details|Read]]")
	checkSectionFile(t, a, from, "Notes/Index.md", to.ID, moved+"/Trip.md", 1)
}

// With two extensions the link resolver prefers the lexically first file,
// while a section checks .md first. Preserve the original choice of each.
func TestCrossSpaceLinksKeepDistinctExtensions(t *testing.T) {
	a, _ := newTestApp(t)
	from := a.state.ActiveSpace()
	to := a.state.Add("Other", t.TempDir())
	noteSectionFile(t, from, "Bundle/Trip.md", "# Details\n\nShort")
	noteSectionFile(t, from, "Bundle/Trip.markdown", "# Details\n\nLong")
	noteSectionFile(t, from, "Host.md", "[[/Bundle/Trip#Details|Shown]]\n\n![[/Bundle/Trip#Details|Shown]]\n")
	a.refreshTree()
	if _, file, ok := a.findWiki(from.ID, "Host.md", "/Bundle/Trip"); !ok || file != "Bundle/Trip.markdown" {
		t.Fatalf("initial link: %s", file)
	}
	checkSectionFile(t, a, from, "Host.md", from.ID, "Bundle/Trip.md", 1)
	if got := a.moveAcross(from.ID, "Bundle", to.ID, ""); got != "Bundle" {
		t.Fatal(got)
	}
	inFile(t, a, "Host.md", "[[//"+to.ID+"/Bundle/Trip.markdown#Details|Shown]]", "![[//"+to.ID+"/Bundle/Trip.md#Details|Shown]]")
	checkSectionFile(t, a, from, "Host.md", to.ID, "Bundle/Trip.md", 1)
}

// A qualified target can be moved or renamed again in its new space.
func TestCrossSpaceLinksFollowAnotherRename(t *testing.T) {
	a, _ := newTestApp(t)
	src := a.state.ActiveSpace()
	dst := a.state.Add("Other", t.TempDir())
	noteSectionFile(t, src, "Plan.md", "# Details\n\nOriginal")
	noteSectionFile(t, src, "Index.md", "[[Plan.md#Details|Shown]]\n\n![[Plan.md#Details|Shown]]\n")
	noteSectionFile(t, dst, "Plan.md", "# Details\n\nAlready here")
	a.refreshTree()
	moved := a.moveAcross(src.ID, "Plan.md", dst.ID, "")
	if moved == "" || moved == "Plan.md" {
		t.Fatalf("expected a numbered file, got %q", moved)
	}
	checkSectionFile(t, a, src, "Index.md", dst.ID, moved, 1)
	a.renameIn(dst, moved)
	a.newName = "Itinerary"
	a.commitRename()
	text := mustRead(t, src.Root, "Index.md")
	links := wiki.Links(text)
	if len(links) != 1 {
		t.Fatalf("expected one link in %q", text)
	}
	if sp, rel, ok := a.findWiki(src.ID, "Index.md", links[0].Target); !ok || sp != dst || rel != "Itinerary.md" {
		t.Errorf("link after rename: %q", text)
	}
	checkSectionFile(t, a, src, "Index.md", dst.ID, "Itinerary.md", 1)
}

// Relocation already updates embedded sections of a moving note. Its
// wikilinks should agree before the user next saves the document.
func TestCrossSpaceLinksMoveWithHost(t *testing.T) {
	for _, open := range []bool{true, false} {
		t.Run(map[bool]string{true: "open", false: "closed"}[open], func(t *testing.T) {
			a, _ := newTestApp(t)
			src := a.state.ActiveSpace()
			dst := a.state.Add("Other", t.TempDir())
			const suffix = "/Notes/Host.md"
			const relative = "[[../Trip#Details|Relative]]"
			const body = "[[/Bundle/Trip#Details|Shown]]\n\n" + relative + "\n\n![[/Bundle/Trip#Details|Shown]]\n"
			noteSectionFile(t, src, "Bundle/Trip.md", "# Details\n\nMoving")
			noteSectionFile(t, src, "Bundle"+suffix, body)
			noteSectionFile(t, dst, "Bundle/Trip.md", "# Details\n\nOccupied")
			a.refreshTree()
			if open {
				a.open("Bundle" + suffix)
			}
			moved := a.moveAcross(src.ID, "Bundle", dst.ID, "")
			if moved == "" || moved == "Bundle" {
				t.Fatalf("expected a numbered folder, got %q", moved)
			}
			rel := moved + suffix
			got := mustRead(t, dst.Root, rel)
			if !strings.Contains(got, relative) || !strings.Contains(got, "[[/"+moved+"/Trip.md#Details|Shown]]") {
				t.Fatalf("wrong links after moving host: %q", got)
			}
			if open && (a.doc.diskText != got || a.doc.hasUnsavedChanges()) {
				t.Errorf("moving host disagrees with disk: %q", a.doc.diskText)
			}
			checkSectionFile(t, a, dst, rel, dst.ID, moved+"/Trip.md", 1)
		})
	}
}

func TestCrossSpaceLinksKeepOriginalOnFailedRemoval(t *testing.T) {
	a, _ := newTestApp(t)
	src := a.state.ActiveSpace()
	dst := a.state.Add("Other", t.TempDir())
	const refs = "[[Trip.md#Details|Shown]]\n\n![[Trip.md#Details|Shown]]\n"
	const text = "# Details\n\nOriginal"
	noteSectionFile(t, src, "Trip.md", text)
	noteSectionFile(t, src, "Host.md", refs)
	a.refreshTree()
	went, err := a.relocate(src, "Trip.md", dst, func(root, rel string) (string, bool, error) {
		return rel, true, vault.Write(dst.Root, rel, text)
	})
	if err != nil {
		t.Fatal(err)
	}
	busy := errors.New("busy")
	a.trashFile = func(string) error { return busy }
	if _, err = a.movedAcross(src, "Trip.md", dst, went); err == nil {
		t.Fatal("expected the source to remain")
	}
	if got := mustRead(t, src.Root, "Host.md"); got != refs {
		t.Errorf("retargeted references to a copy: %q", got)
	}
}

// A batch moves its entries one at a time. The destination already has
// namesakes of both the moving target and the note that stays behind.
func TestCrossSpaceLinksFollowSeparateItems(t *testing.T) {
	for i, order := range []string{"host first", "target first"} {
		for _, open := range []bool{false, true} {
			t.Run(order+"/"+map[bool]string{true: "open", false: "closed"}[open], func(t *testing.T) {
				a, _ := newTestApp(t)
				src := a.state.ActiveSpace()
				dst := a.state.Add("Other", t.TempDir())
				const body = "[[/Trip#Details|Root]] and [[../Trip.md#Details|Relative]] and [[Stay.md#Details|Local]]\n\n" +
					"![[../Trip#Details|Shown]]\n\n![[./Stay#Details|Kept]]\n"
				noteSectionFile(t, src, "Group/Host.md", body)
				noteSectionFile(t, src, "Group/Stay.md", "# Details\n\nSource")
				noteSectionFile(t, src, "Trip.md", "# Details\n\nMoving")
				for _, rel := range []string{"Trip.md", "Inbox/Trip.md", "Inbox/Stay.md"} {
					noteSectionFile(t, dst, rel, "# Details\n\nUnrelated")
				}
				a.refreshTree()
				if open {
					a.open("Group/Host.md")
					a.prefs.NoAutosave = true
				}
				group := make([]string, 2)
				group[i], group[1-i] = "Group/Host.md", "Trip.md"
				moved := a.moveGroupAcross(src.ID, group, dst.ID, "Inbox")
				if len(moved) != 2 || moved[1-i] != "Inbox/Trip 2.md" {
					t.Fatalf("expected a numbered destination, got %q", moved)
				}
				host := moved[i]
				text := mustRead(t, dst.Root, host)
				if open && (a.doc.diskText != text || a.doc.hasUnsavedChanges()) {
					t.Errorf("resident host differs from disk: %q, disk: %q", a.doc.diskText, text)
				}
				links := wiki.Links(text)
				d := openDocument(dst, host, text, false)
				embeds := d.ed.ImageURLs()
				if len(links) != 3 || len(embeds) != 2 || !strings.Contains(text, "#Details|Shown]]") || !strings.Contains(text, "#Details|Kept]]") {
					t.Fatalf("lost references in %q", text)
				}
				trip, stay := place{dst.ID, moved[1-i]}, place{src.ID, "Group/Stay.md"}
				for j, want := range []place{trip, trip, stay} {
					if sp, rel, ok := a.findWiki(dst.ID, host, links[j].Target); !ok || sp.ID != want.space || rel != want.rel {
						t.Errorf("link %q in %q did not resolve to %v", links[j].Target, text, want)
					}
				}
				for j, want := range []place{trip, stay} {
					sp, rel, heading, err := a.resolveNoteSection(d, embeds[j])
					if err != nil || sp.ID != want.space || rel != want.rel || heading != "Details" {
						t.Errorf("section %q in %q did not resolve to %v: %v", embeds[j], text, want, err)
					}
				}
			})
		}
	}
}

func TestCrossSpaceLinksKeepDestinationDraft(t *testing.T) {
	a, _ := newTestApp(t)
	src := a.state.ActiveSpace()
	dst := a.state.Add("Other", t.TempDir())
	const refs = "[[/Trip#Details|Shown]]\n\n![[/Trip#Details|Shown]]\n"
	noteSectionFile(t, src, "Host.md", refs)
	noteSectionFile(t, src, "Trip.md", "# Details\n\nMoving")
	noteSectionFile(t, dst, "Trip.md", "# Details\n\nUnrelated")
	a.refreshTree()
	a.open("Host.md")
	a.prefs.NoAutosave = true
	if got := a.moveAcross(src.ID, "Host.md", dst.ID, ""); got != "Host.md" {
		t.Fatal(got)
	}
	checkSectionFile(t, a, dst, "Host.md", src.ID, "Trip.md", 1)
	before := mustRead(t, dst.Root, "Host.md")
	d := a.doc
	d.source = true
	d.ensureSourceInit()
	d.preview += "\nDraft\n"
	if got := a.moveAcross(src.ID, "Trip.md", dst.ID, ""); got != "Trip 2.md" {
		t.Fatal(got)
	}
	if text := mustRead(t, dst.Root, "Host.md"); text != before {
		t.Errorf("moving the target saved a draft: %q", text)
	}
	if strings.Count(d.preview, "[[/Trip 2.md#Details|Shown]]") != 2 || !strings.Contains(d.preview, "Draft") || !d.hasUnsavedChanges() {
		t.Errorf("draft lost its links or pending edits: %q", d.preview)
	}
}

// A local section prefers .md. Qualifying the stem for another space can
// reverse the result when the original space also has a .markdown file.
func TestCrossSpaceLinksKeepSectionLeftBehind(t *testing.T) {
	a, _ := newTestApp(t)
	src := a.state.ActiveSpace()
	dst := a.state.Add("Other", t.TempDir())
	noteSectionFile(t, src, "Group/Trip.md", "# Details\n\nOriginal")
	noteSectionFile(t, src, "Group/Trip.markdown", "# Details\n\nUnrelated")
	noteSectionFile(t, src, "Host.md", "![[/Group/Trip#Details|Shown]]\n")
	a.refreshTree()
	checkSectionFile(t, a, src, "Host.md", src.ID, "Group/Trip.md", 1)
	if got := a.moveAcross(src.ID, "Host.md", dst.ID, ""); got != "Host.md" {
		t.Fatal(got)
	}
	checkSectionFile(t, a, dst, "Host.md", src.ID, "Group/Trip.md", 1)
}

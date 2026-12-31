package app

import (
	"path"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/wiki"
)

// A wikilink matches case and Unicode variants. A local section follows the
// filesystem, so only an embed that really worked should follow the move.
func TestCrossSpaceLinksFollowPathSpelling(t *testing.T) {
	for _, tc := range []struct{ name, from, child, target string }{
		{"case", "Bundle", "/Trip.md", "/bundle/Trip"},
		{"unicode", "Café", "/Trip.md", "/Cafe\u0301/Trip"},
		{"child case", "Bundle", "/Trip.md", "/Bundle/trip"},
		{"child unicode", "Bundle", "/Café.md", "/Bundle/Cafe\u0301"},
		{"nested case", "Bundle", "/Notes/Trip.md", "/Bundle/notes/Trip"},
		{"file", "Trip.md", "", "/trip"},
		{"parent", "Notes/Bundle", "/Trip.md", "/notes/Bundle/Trip"},
		{"dot", "Bundle", "/Trip.md", "./Bundle/Trip"},
		{"slashes", "Bundle", "/Trip.md", "Bundle//Trip"},
		{"invalid section", "Bundle", "/Trip.md", "Other/../Bundle/Trip"},
		{"markdown folder", "Folder.md", "/Trip.md", "/Folder.md/Trip"},
		{"pdf folder", "Folder.pdf", "/Trip.md", "/Folder.pdf/Trip"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newTestApp(t)
			src := a.state.ActiveSpace()
			dst := a.state.Add("Other", t.TempDir())
			link := "[[" + tc.target + "#Details|Shown]]"
			body := link + "\n\n!" + link + "\n"
			noteSectionFile(t, src, tc.from+tc.child, "# Details\n\nMoved")
			noteSectionFile(t, src, "Host.md", body)
			noteSectionFile(t, dst, path.Base(tc.from)+tc.child, "# Details\n\nUnrelated")
			a.refreshTree()
			before := openDocument(src, "Host.md", body, false)
			urls := before.ed.ImageURLs()
			if len(urls) != 1 {
				t.Fatalf("missing section in %q", body)
			}
			_, err := a.loadNoteSectionFor(before, urls[0])
			moved := a.moveAcross(src.ID, tc.from, dst.ID, "")
			if moved == "" || moved == path.Base(tc.from) {
				t.Fatalf("expected a numbered destination, got %q", moved)
			}
			got := mustRead(t, src.Root, "Host.md")
			links := wiki.Links(got)
			if len(links) != 1 || links[0].Target != "//"+dst.ID+"/"+moved+tc.child {
				t.Errorf("wrong link in %q", got)
			}
			if err == nil {
				if !strings.Contains(got, "![[//"+dst.ID+"/"+moved+tc.child+"#Details|Shown]]") {
					t.Errorf("section did not retain the source file's spelling: %q", got)
				}
				checkSectionFile(t, a, src, "Host.md", dst.ID, moved+tc.child, 1)
			} else if !strings.Contains(got, "!"+link) {
				t.Errorf("rewrote a missing embed in %q", got)
			}
		})
	}
}

// On case-sensitive volumes TRIP.md and Trip.md coexist. Other volumes
// number the incoming file. Both references must still lead to the new file.
func TestCrossSpaceLinksDistinctCase(t *testing.T) {
	a, _ := newTestApp(t)
	src := a.state.ActiveSpace()
	dst := a.state.Add("Other", t.TempDir())
	const body = "[[/Trip.md#Details|Shown]]\n\n![[/Trip.md#Details|Shown]]\n"
	noteSectionFile(t, src, "Trip.md", "# Details\n\nMoving")
	noteSectionFile(t, src, "Host.md", body)
	noteSectionFile(t, dst, "TRIP.md", "# Details\n\nOther")
	a.refreshTree()
	moved := a.moveAcross(src.ID, "Trip.md", dst.ID, "")
	if moved == "" || moved == "TRIP.md" {
		t.Fatalf("unexpected destination %q", moved)
	}
	got := mustRead(t, src.Root, "Host.md")
	links := wiki.Links(got)
	if len(links) != 1 {
		t.Fatalf("lost link in %q", got)
	}
	if sp, rel, ok := a.findWiki(src.ID, "Host.md", links[0].Target); !ok || sp != dst || rel != moved {
		t.Errorf("%q resolved to %q, want %q", links[0].Target, rel, moved)
	}
	checkSectionFile(t, a, src, "Host.md", dst.ID, moved, 1)
	if text := mustRead(t, dst.Root, moved); !strings.Contains(text, "Moving") {
		t.Errorf("wrong target content: %q", text)
	}
	if text := mustRead(t, dst.Root, "TRIP.md"); !strings.Contains(text, "Other") {
		t.Errorf("overwrote namesake: %q", text)
	}
}

// On a case-sensitive volume only one of these two explicitly named
// documents moves. Keep the other link and embed in their original space.
func TestCrossSpaceLinksLeaveCaseVariantInSource(t *testing.T) {
	a, _ := newTestApp(t)
	src := a.state.ActiveSpace()
	dst := a.state.Add("Other", t.TempDir())
	noteSectionFile(t, src, "Trip.md", "# Details\n\nMoving")
	if _, err := vault.Read(src.Root, "TRIP.md"); err == nil {
		t.Skip("the volume treats TRIP.md and Trip.md as the same file")
	}
	noteSectionFile(t, src, "TRIP.md", "# Details\n\nStaying")
	const body = "[[/Trip.md#Details|Move]] and [[/TRIP.md#Details|Stay]]\n\n![[/Trip.md#Details|Move]]\n\n![[/TRIP.md#Details|Stay]]\n"
	noteSectionFile(t, src, "Host.md", body)
	a.refreshTree()
	if moved := a.moveAcross(src.ID, "Trip.md", dst.ID, ""); moved != "Trip.md" {
		t.Fatal(moved)
	}
	want := strings.ReplaceAll(body, "/Trip.md#", "//"+dst.ID+"/Trip.md#")
	if got := mustRead(t, src.Root, "Host.md"); got != want {
		t.Errorf("wrong references after moving one name: %q, want %q", got, want)
	}
}

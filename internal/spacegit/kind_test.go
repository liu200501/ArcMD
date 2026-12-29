package spacegit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
)

// remoteWith makes a remote that holds files.
func remoteWith(t *testing.T, files map[string]string) string {
	t.Helper()
	bare, dir := t.TempDir(), t.TempDir()
	if _, err := git.PlainInit(bare, true); err != nil {
		t.Fatal(err)
	}
	for rel, text := range files {
		writeTestFile(t, dir, rel, text)
	}
	if err := Init(dir); err != nil {
		t.Fatal(err)
	}
	if len(files) > 0 {
		if err := SetRemote(dir, "origin", bare); err != nil {
			t.Fatal(err)
		}
		if _, err := Push(t.Context(), dir, RemoteConfig{Name: "origin", URL: bare}); err != nil {
			t.Fatal(err)
		}
	}
	return bare
}

func TestWhatARemoteHolds(t *testing.T) {
	list := func(folders ...string) string {
		m := SpacesManifest{Version: SpacesManifestVersion, Spaces: map[string]SpaceManifestEntry{}}
		for _, f := range folders {
			m.Spaces[f] = SpaceManifestEntry{Name: f}
		}
		raw, err := EncodeSpacesManifest(m)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	// Many folders that are alike, and files that would take long.
	many := map[string]string{SpacesManifestFile: list("Work")}
	for i := range 40 {
		many[fmt.Sprintf("Work/Folder %d/Note.md", i)] = fmt.Sprintf("# Note %d\n", i)
		many[fmt.Sprintf("Work %d/Note.md", i)] = fmt.Sprintf("# Note %d\n", i)
	}
	for _, it := range []struct {
		name  string
		files map[string]string
		want  Holds
	}{
		{"nothing", nil, HoldsNothing},
		{"what a new one comes with", map[string]string{"README.md": "# Notes\n", "LICENSE": "MIT\n"}, HoldsNothing},
		{"one space", map[string]string{"Plan.md": "# Plan\n", "Journal/Today.md": "Sun\n"}, HoldsSpace},
		{"a space with only a folder", map[string]string{"Journal/Today.md": "Sun\n"}, HoldsSpace},
		{"all spaces", map[string]string{SpacesManifestFile: list("Work"), "Work/Plan.md": "# Plan\n"}, HoldsSpaces},
		{"many files", many, HoldsSpaces},
	} {
		t.Run(it.name, func(t *testing.T) {
			got, err := RemoteHolds(t.Context(), RemoteConfig{URL: remoteWith(t, it.files)})
			if err != nil || got != it.want {
				t.Fatalf("it holds %d, %v, want %d", got, err, it.want)
			}
		})
	}
	if _, err := RemoteHolds(t.Context(), RemoteConfig{URL: filepath.Join(t.TempDir(), "none")}); err == nil {
		t.Fatal("a remote that is not there holds something")
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	if _, err := RemoteHolds(stopped, RemoteConfig{URL: remoteWith(t, many)}); !errors.Is(err, context.Canceled) {
		t.Fatalf("it went on after it was stopped: %v", err)
	}
}

// Only the names in the root folder are of interest. A remote sends them before
// the files.
func TestAskingWhatARemoteHoldsStopsThePack(t *testing.T) {
	dir := t.TempDir()
	noise := make([]byte, 4<<20)
	rand.New(rand.NewSource(1)).Read(noise)
	writeTestFile(t, dir, "Plan.md", "# Plan\n")
	writeTestFile(t, dir, "photo.bin", string(noise))
	if err := Init(dir); err != nil {
		t.Fatal(err)
	}
	repo, err := openRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	head, _ := repo.Head()
	commit, err := repo.CommitObject(head.Hash())
	if err != nil {
		t.Fatal(err)
	}
	photo, err := commit.File("photo.bin")
	if err != nil {
		t.Fatal(err)
	}
	var pack bytes.Buffer
	if _, err := packfile.NewEncoder(&pack, repo.Storer, false).Encode([]plumbing.Hash{commit.Hash, commit.TreeHash, photo.Hash}, 0); err != nil {
		t.Fatal(err)
	}
	peek := &peekStorer{}
	w, err := peek.PackfileWriter()
	if err != nil {
		t.Fatal(err)
	}
	took, size := 0, pack.Len()
	for err == nil && pack.Len() > 0 {
		var n int
		n, err = w.Write(pack.Next(32 << 10))
		took += n
	}
	if w.Close(); peek.files == nil || holdsOf(peek.files) != HoldsSpace {
		t.Fatal("it did not find the root folder")
	}
	if took > 256<<10 || !errors.Is(err, errPeeked) {
		t.Fatalf("it took %d of %d bytes: %v", took, size, err)
	}
}

func TestPullLeavesTheOtherKindAlone(t *testing.T) {
	spaces, err := EncodeSpacesManifest(SpacesManifest{Version: SpacesManifestVersion, Spaces: map[string]SpaceManifestEntry{"Work": {Name: "Work"}}})
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]string{SpacesManifestFile: string(spaces), "Work/Plan.md": "# Plan\n"}
	one := map[string]string{"Plan.md": "# Plan\n"}
	fresh := map[string]string{"README.md": "# Notes\n"}
	for _, it := range []struct {
		name         string
		mine, theirs map[string]string
		spaces       bool
		want         error
	}{
		{"a space from all spaces", one, all, false, ErrRemoteOfSpaces},
		{"an empty space from all spaces", nil, all, false, ErrRemoteOfSpaces},
		{"all spaces from a space", all, one, true, ErrRemoteOfSpace},
		{"no space yet from a space", nil, one, true, ErrRemoteOfSpace},
		{"a space from another device", one, one, false, nil},
		{"all spaces from another device", all, all, true, nil},
		{"all spaces from a new one", all, fresh, true, nil},
		{"the main folder as a space", all, all, false, nil},
	} {
		t.Run(it.name, func(t *testing.T) {
			dir := t.TempDir()
			for rel, text := range it.mine {
				writeTestFile(t, dir, rel, text)
			}
			if it.mine == nil {
				if _, err := git.PlainInitWithOptions(dir, &git.PlainInitOptions{InitOptions: git.InitOptions{DefaultBranch: "refs/heads/main"}}); err != nil {
					t.Fatal(err)
				}
			} else if err := Init(dir); err != nil {
				t.Fatal(err)
			}
			cfg := RemoteConfig{Name: "origin", URL: remoteWith(t, it.theirs), Spaces: it.spaces}
			if err := SetRemote(dir, cfg.Name, cfg.URL); err != nil {
				t.Fatal(err)
			}
			before := names(t, dir)
			_, err := Pull(t.Context(), dir, cfg)
			if !errors.Is(err, it.want) || it.want == nil && err != nil {
				t.Fatalf("Pull: %v, want %v", err, it.want)
			}
			if after := names(t, dir); it.want != nil && after != before {
				t.Fatalf("the folder has %q, and had %q", after, before)
			}
		})
	}
}

func names(t *testing.T, dir string) string {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range files {
		out = append(out, f.Name())
	}
	return strings.Join(out, " ")
}

func TestWhatARepositoryKeeps(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "Plan.md", "# Plan\n")
	if err := Init(dir); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, dir, "Plan.md", "# The plan\n")
	if _, err := CommitAll(dir, "Name it", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := SetRemote(dir, "origin", "https://example.com/notes.git"); err != nil {
		t.Fatal(err)
	}
	want := Kept{Versions: 2, URL: "https://example.com/notes.git"}
	if got, err := KeptIn(dir); err != nil || got != want {
		t.Fatalf("it keeps %+v, %v", got, err)
	}
	away := filepath.Join(t.TempDir(), "Work-20261201-080000.git")
	if err := os.Rename(filepath.Join(dir, ".git"), away); err != nil {
		t.Fatal(err)
	}
	if got, err := KeptIn(away); err != nil || got != want {
		t.Fatalf("put elsewhere it keeps %+v, %v", got, err)
	}
	if got, err := KeptIn(dir); err == nil {
		t.Fatalf("without a repository it keeps %+v", got)
	}
}

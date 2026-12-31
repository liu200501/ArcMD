package spacegit

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

func stageDraft(t *testing.T, root, rel, text string) plumbing.Hash {
	t.Helper()
	repo, err := openRepo(root)
	must(t, err)
	wt, err := repo.Worktree()
	must(t, err)
	writeTestFile(t, root, rel, text)
	staged, err := wt.Add(rel)
	must(t, err)
	return staged
}

func checkDraft(t *testing.T, root, rel string, staged plumbing.Hash, working string) {
	t.Helper()
	repo, err := openRepo(root)
	must(t, err)
	listed, err := listedFiles(repo)
	must(t, err)
	if got := listed[rel].Hash; got != staged {
		text, err := readBlob(repo, got)
		must(t, err)
		t.Errorf("index for %s now contains %q, want %s", rel, text, staged)
	}
	if got := readTestFile(t, root, rel); got != working {
		t.Errorf("%s now contains %q, want %q", rel, got, working)
	}
}

// The index can hold a draft distinct from both HEAD and the working file.
// This must also survive a pull when the file itself is back at HEAD.
func TestPullPreserveStagedAndWorkingVersions(t *testing.T) {
	for _, scenario := range []string{"fast-forward", "working file at HEAD", "abort", "merge", "overlap"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			a, b := sharedPair(t)
			if scenario == "overlap" {
				writeTestFile(t, a, "plan.md", "incoming\n")
			}
			commitFile(t, a, "doc.md", "remote update\n", "Remote")
			push(t, a)
			if scenario == "abort" || scenario == "merge" {
				commitFile(t, b, "doc.md", "local update\n", "Local")
			}
			before := headOf(t, b)
			working := "later draft\n"
			if scenario == "working file at HEAD" {
				working = readTestFile(t, b, "plan.md")
			}
			staged := stageDraft(t, b, "plan.md", "staged draft\n")
			writeTestFile(t, b, "plan.md", working)
			files := readAll(t, b)
			if scenario == "overlap" {
				_, err := Pull(t.Context(), b, RemoteConfig{})
				var problem *StagedFileError
				if !errors.As(err, &problem) || problem.Path != "plan.md" || headOf(t, b) != before {
					t.Fatalf("pull should stop before overwriting the index: %v", err)
				}
				same(t, "after refusal", readAll(t, b), files)
			} else {
				res := pull(t, b)
				switch scenario {
				case "abort", "merge":
					if len(res.Conflicts) != 1 || res.Uncommitted {
						t.Fatalf("expected a first-step conflict: %+v", res)
					}
					checkDraft(t, b, "plan.md", staged, working)
					if scenario == "abort" {
						must(t, AbortMerge(b, noKeep(t)))
						same(t, "after abort", readAll(t, b), files)
					} else {
						decide(t, b, "doc.md", "resolved\n")
						if !finish(t, b).AutoMerged || filesAt(t, b, headOf(t, b))["plan.md"] != filesAt(t, b, before)["plan.md"] {
							t.Fatal("merge commit contains the staged or working version")
						}
					}
				default:
					if !res.FastForwarded || headOf(t, b) != headOf(t, a) {
						t.Fatalf("expected a fast-forward: %+v", res)
					}
				}
			}
			checkDraft(t, b, "plan.md", staged, working)
			nothingWaits(t, b)
		})
	}
}

// Another Git client may stage an unrelated draft or unstage incoming files
// between the first conflict and the decision that completes the merge.
func TestPullPreserveMergeTreeWhenIndexChanges(t *testing.T) {
	for _, stage := range []bool{true, false} {
		name := "unstage incoming"
		if stage {
			name = "stage unrelated draft"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, b := sharedPair(t)
			writeTestFile(t, a, "plan.md", "incoming\n")
			commitFile(t, a, "doc.md", "remote\n", "Remote")
			push(t, a)
			commitFile(t, b, "doc.md", "local\n", "Local")
			writeTestFile(t, b, "draft.md", "unpublished\n")
			if r := pull(t, b); r.Uncommitted || len(r.Conflicts) != 1 {
				t.Fatalf("expected a conflict in the first step: %+v", r)
			}
			repo, err := openRepo(b)
			must(t, err)
			wt, err := repo.Worktree()
			must(t, err)
			var draft plumbing.Hash
			if stage {
				draft, err = wt.Add("draft.md")
				must(t, err)
			} else {
				must(t, wt.Reset(&git.ResetOptions{Mode: git.MixedReset}))
			}
			decide(t, b, "doc.md", "resolved\n")
			if !finish(t, b).AutoMerged {
				t.Fatal("could not finish the merge")
			}
			checkDraft(t, b, "draft.md", draft, "unpublished\n")
			nothingWaits(t, b)
			files := filesAt(t, b, headOf(t, b))
			if _, ok := files["draft.md"]; ok {
				t.Error("automatic merge commit includes an unrelated draft")
			}
			if got := files["plan.md"]; got != "incoming\n" {
				t.Errorf("merge commit drops the remote update: %q (working file %q)", got, readTestFile(t, b, "plan.md"))
			}
		})
	}
}

// Switching to a new branch at the same commit preserves the index and the
// worktree. Finishing a pull started on main must never move the new branch.
func TestPullPreserveBranchAfterExternalSwitch(t *testing.T) {
	t.Parallel()
	a, b := sharedPair(t)
	commitFile(t, a, "doc.md", "remote\n", "Remote")
	push(t, a)
	writeTestFile(t, b, "doc.md", "local draft\n")
	if r := pull(t, b); !r.Uncommitted || len(r.Conflicts) != 1 {
		t.Fatalf("expected an uncommitted conflict: %+v", r)
	}
	repo, err := openRepo(b)
	must(t, err)
	head, err := repo.Head()
	must(t, err)
	branch := plumbing.NewBranchReferenceName("scratch")
	must(t, repo.Storer.SetReference(plumbing.NewHashReference(branch, head.Hash())))
	must(t, repo.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, branch)))

	for _, op := range []func() error{
		func() error { _, err := MarkConflictResolved(b, "doc.md"); return err },
		func() error { _, err := ResolveBinaryConflict(b, "doc.md", true, noKeep(t)); return err },
		func() error { _, err := FinishPull(b, "Finish main"); return err },
		func() error { return AbortMerge(b, noKeep(t)) },
	} {
		err := op()
		var switched *MergeBranchError
		if !errors.As(err, &switched) || switched.Name != head.Name().Short() || !errors.Is(err, ErrBranchMoved) {
			t.Fatalf("expected a branch change error, got %v", err)
		}
	}
	if got := readTestFile(t, b, "doc.md"); got != "local draft\n" {
		t.Fatalf("changed files on scratch: %q", got)
	}
	must(t, repo.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, head.Name())))
	if pm := pendingOf(t, b); pm == nil || len(pm.Conflicts) != 1 {
		t.Fatalf("lost the merge after switching back: %+v", pm)
	}
	decide(t, b, "doc.md", "resolved\n")
	// Even if the other branch contains the remote tip, its history must
	// not cause the original merge and private backups to be forgotten.
	must(t, repo.Storer.SetReference(plumbing.NewHashReference(branch, plumbing.NewHash(headOf(t, a)))))
	must(t, repo.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, branch)))
	if _, err := LoadPendingMerge(b); !errors.Is(err, ErrBranchMoved) {
		t.Fatalf("load on scratch: %v", err)
	}
	must(t, repo.Storer.SetReference(plumbing.NewHashReference(branch, head.Hash())))
	must(t, repo.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, head.Name())))
	if pm := pendingOf(t, b); pm == nil || len(pm.Conflicts) != 0 {
		t.Fatalf("lost the decision after switching back: %+v", pm)
	}
	if !finish(t, b).FastForwarded || headOf(t, b) != headOf(t, a) {
		t.Fatal("could not finish the original pull")
	}
	after, err := repo.Storer.Reference(branch)
	must(t, err)
	if after.Hash() != head.Hash() {
		t.Fatalf("pull on %q moved %q from %s to %s", head.Name(), branch, head.Hash(), after.Hash())
	}
	nothingWaits(t, b)
}

// The original draft and a later edit both belong in the second step. A
// whole-file decision has to use the same incoming version as its preview.
func TestPullPreserveWholeFileVersions(t *testing.T) {
	for _, action := range []string{"replace", "delete", "executable", "symlink", "abort"} {
		t.Run(action, func(t *testing.T) {
			if runtime.GOOS == "windows" && (action == "executable" || action == "symlink") {
				t.Skip("Windows may not expose links or executable mode")
			}
			t.Parallel()
			a, b := sharedPair(t)
			const rel = "logo.png"
			const remote, draft = "\x00incoming", "\x00draft"
			writeTestFile(t, a, rel, remote)
			commitFile(t, a, "doc.md", "remote\n", "Remote")
			push(t, a)
			commitFile(t, b, "doc.md", "local\n", "Local")
			writeTestFile(t, b, rel, draft)
			if r := pull(t, b); len(r.Conflicts) != 1 || r.Uncommitted {
				t.Fatalf("first step: %+v", r)
			}
			full := filepath.Join(b, rel)
			want := "\x00later"
			switch action {
			case "delete":
				want = ""
				must(t, os.Remove(full))
			case "symlink":
				want = "plan.md"
				must(t, os.Remove(full))
				must(t, os.Symlink(want, full))
			default:
				writeTestFile(t, b, rel, want)
				if action == "executable" {
					must(t, os.Chmod(full, 0o755))
				}
			}
			decide(t, b, "doc.md", "resolved\n")
			if r := finish(t, b); len(r.Conflicts) != 1 || !r.Uncommitted || r.Conflicts[0].Path != rel {
				t.Fatalf("second step: %+v", r)
			}
			pm := pendingOf(t, b)
			got, ok, err := pm.IncomingFile(b, rel)
			must(t, err)
			if string(got) != want || ok != (action != "delete") {
				t.Fatalf("incoming version: %q, %v", got, ok)
			}
			var kept []string
			_, err = ResolveBinaryConflict(b, rel, true, func(file string) error {
				kept = append(kept, readTestFile(t, b, file))
				return nil
			})
			must(t, err)
			equalLists(t, "kept", kept, draft)
			if action == "abort" {
				var saved []string
				must(t, AbortMerge(b, func(file string) error {
					if file == rel {
						saved = append(saved, readTestFile(t, b, file))
					}
					return nil
				}))
				equalLists(t, "kept on abort", saved, want)
				if got := readTestFile(t, b, rel); got != draft {
					t.Errorf("original draft after abort: %q", got)
				}
				nothingWaits(t, b)
				return
			}
			if !finish(t, b).AutoMerged || filesAt(t, b, headOf(t, b))[rel] != remote {
				t.Fatal("the automatic commit must contain only the remote version")
			}
			f, err := readDisk(full)
			must(t, err)
			if string(f.data) != want || (f.info == nil) != (action == "delete") {
				t.Fatalf("file on disk: %q, %v", f.data, f.info)
			}
			if action == "executable" && f.info.Mode()&0o111 == 0 || action == "symlink" && f.info.Mode()&os.ModeSymlink == 0 {
				t.Errorf("lost %s mode: %v", action, f.info.Mode())
			}
			nothingWaits(t, b)
		})
	}
}

// A decision, a later edit and the original draft can all be for the same
// path. The decision alone goes into history. Both edits must survive.
func TestPullPreserveDraftAndEditsAfterDecision(t *testing.T) {
	t.Parallel()
	a, b := sharedPair(t)
	const rel = "plan.md"
	commitFile(t, a, rel, "remote\ntwo\nthree\nfour\nfive\n", "Remote")
	push(t, a)
	commitFile(t, b, rel, "local\ntwo\nthree\nfour\nfive\n", "Local")
	writeTestFile(t, b, rel, "local\ntwo\nthree\nfour\ndraft\n")
	if r := pull(t, b); len(r.Conflicts) != 1 || r.Uncommitted {
		t.Fatalf("first step: %+v", r)
	}
	const chosen = "chosen\ntwo\nthree\nfour\nfive\n"
	decide(t, b, rel, chosen)
	writeTestFile(t, b, rel, "chosen\ntwo\nlater\nfour\nfive\n")
	if r := finish(t, b); len(r.Conflicts) > 0 || !r.AutoMerged {
		t.Fatalf("second step: %+v", r)
	}
	if got := filesAt(t, b, headOf(t, b))[rel]; got != chosen {
		t.Errorf("committed %q, want %q", got, chosen)
	}
	if got := readTestFile(t, b, rel); got != "chosen\ntwo\nlater\nfour\ndraft\n" {
		t.Errorf("draft and later edit: %q", got)
	}
	nothingWaits(t, b)
}

// A reset can restore a deleted file as well as remove a modification.
// Newer edits to other paths should not be rolled back together with it.
func TestPullPreserveDeletionsOnEarlyReset(t *testing.T) {
	t.Parallel()
	a, b := sharedPair(t)
	commitFile(t, a, "doc.md", "remote\n", "Remote")
	push(t, a)
	commitFile(t, b, "doc.md", "local\n", "Local")
	must(t, os.Remove(filepath.Join(b, "gone.md")))
	writeTestFile(t, b, "plan.md", "draft\n")
	before := readAll(t, b)
	pull(t, b)
	resetHard(t, b)
	before["plan.md"] = "newer edit\n"
	writeTestFile(t, b, "plan.md", before["plan.md"])
	if pm := pendingOf(t, b); pm == nil || !pm.Undone {
		t.Fatalf("expected the merge to stop: %+v", pm)
	}
	must(t, AbortMerge(b, noKeep(t)))
	same(t, "restored", readAll(t, b), before)
	nothingWaits(t, b)
}

func TestPullPreserveUnrelatedDeletionOnAbort(t *testing.T) {
	t.Parallel()
	a, b := sharedPair(t)
	commitFile(t, a, "doc.md", "remote\n", "Remote")
	push(t, a)
	commitFile(t, b, "doc.md", "local\n", "Local")
	before := readAll(t, b)
	writeTestFile(t, b, "draft.md", "untracked draft\n")
	pull(t, b)
	must(t, os.Remove(filepath.Join(b, "draft.md")))
	if pm := pendingOf(t, b); pm == nil || pm.Undone {
		t.Fatalf("deleting an untracked file is not a reset: %+v", pm)
	}
	must(t, AbortMerge(b, noKeep(t)))
	same(t, "after abort", readAll(t, b), before)
	nothingWaits(t, b)
}

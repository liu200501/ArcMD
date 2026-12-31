package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/spacegit"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

// The first conflict is resolved. Text typed into that document while the
// second conflict is still open must stay outside the automatic merge commit.
func TestGitPullPreserveEditsAfterResolution(t *testing.T) {
	d := newGitDemo(t)
	d.mine()
	d.add(gitDemoIdeas, "Uncommitted draft\n")
	d.theirs()
	d.show()
	d.pull()
	if pm := d.a.gitPanel.snap.PendingMerge; pm == nil || pm.Work == "" || pm.Uncommitted || len(pm.Conflicts) != 2 {
		t.Fatalf("expected two conflicts between commits: %+v", pm)
	}
	d.a.gitResolve(gitDemoMinutes)
	settleMerge(d.tt)
	for m := d.merge(); len(m.left()) > 0; {
		d.tap("采用远端")
	}
	d.tap("完成合并")
	settleGit(d.tt)
	resolved := d.read(gitDemoMinutes)
	if d.a.doc.rel != gitDemoMinutes {
		t.Fatalf("expected the minutes to stay open, got %q", d.a.doc.rel)
	}
	const edit = "Private notes after resolution"
	ed := d.a.doc.ed
	ed.Focus()
	d.tt.Frame()
	ed.SetSelection(ed.Len(), ed.Len())
	d.tt.Type(edit)
	if !d.a.flush() || !strings.Contains(d.read(gitDemoMinutes), edit) {
		t.Fatal("could not edit the resolved file")
	}
	d.a.gitResolve(gitDemoPicture)
	settleMerge(d.tt)
	d.tap("采用远端")
	settleGit(d.tt)
	settleMerge(d.tt)

	s := d.a.gitPanel.snap
	if s.PendingMerge != nil {
		t.Fatalf("merge still active: %+v", s.PendingMerge)
	}
	v, err := spacegit.OpenVersions(d.root, s.HeadHash)
	d.must(err)
	got, ok, err := v.New(d.repoRel(gitDemoMinutes))
	d.must(err)
	if !ok || string(got) != resolved {
		t.Errorf("merge commit differs from the chosen version, includes later edit = %v", strings.Contains(string(got), edit))
	}
	if !strings.Contains(d.read(gitDemoMinutes), edit) {
		t.Error("post-resolution edit missing from the working file")
	}
	d.wantUncommitted(gitDemoMinutes, gitDemoIdeas)
}

// The only incoming change is in conflict, so the first step writes nothing.
// A hard reset also reverts an unrelated tracked draft in the worktree.
func TestGitPullPreserveDraftOnAbortBeforeFirstDecision(t *testing.T) {
	d := newGitDemo(t)
	d.push()
	d.mine()
	d.add(gitDemoIdeas, "Uncommitted draft\n")
	want := d.read(gitDemoIdeas)
	d.rewritten(gitDemoPicture, "New picture", func(string) string { return "\x89PNG\r\n\x1a\n\x00theirs" })
	d.show()
	d.pull()
	pm := d.a.gitPanel.snap.PendingMerge
	if pm == nil || pm.Uncommitted || len(pm.Conflicts) != 1 || pm.Work == "" {
		t.Fatalf("expected one conflict between commits: %+v", pm)
	}
	v, err := spacegit.OpenVersions(d.root, pm.Work)
	d.must(err)
	saved, ok, err := v.New(d.repoRel(gitDemoIdeas))
	d.must(err)
	if !ok || string(saved) != want {
		t.Fatal("the backup should include the draft before reset")
	}
	d.inTerminal()
	if pm := d.a.gitPanel.snap.PendingMerge; pm == nil || !pm.Undone {
		t.Fatalf("a reset before the first decision must stop the merge: %+v", pm)
	}
	d.press("放弃合并")
	settleGit(d.tt)
	d.has("已放弃合并")
	if got := d.read(gitDemoIdeas); got != want {
		t.Errorf("abort did not restore the draft from the backup, changes = %q", d.uncommitted())
	}
}

// The window may not have heard about a branch switch yet. The decision must
// be checked before the editor writes the text, not just when moving HEAD.
func TestGitPullPreserveBranchBeforeSavingText(t *testing.T) {
	d := newGitDemo(t)
	d.mine()
	d.add(gitDemoIdeas, "Uncommitted draft\n")
	d.theirs()
	d.show()
	d.pull()
	d.a.gitResolve(gitDemoMinutes)
	settleMerge(d.tt)
	for m := d.merge(); len(m.left()) > 0; {
		d.tap("采用远端")
	}
	repo, err := git.PlainOpen(d.root)
	d.must(err)
	head, err := repo.Head()
	d.must(err)
	other := plumbing.NewBranchReferenceName("scratch")
	d.must(repo.Storer.SetReference(plumbing.NewHashReference(other, head.Hash())))
	d.must(repo.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, other)))
	before := d.read(gitDemoMinutes)
	d.tap("完成合并")
	settleGit(d.tt)
	d.has("拉取开始后切换了分支", "你的选择都还在", "重试")
	if got := d.read(gitDemoMinutes); got != before {
		t.Fatalf("saved a resolution on the wrong branch: %q", got)
	}
	d.must(repo.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, head.Name())))
	pm, err := spacegit.LoadPendingMerge(d.root)
	d.must(err)
	if pm == nil || len(pm.Conflicts) != 2 {
		t.Fatalf("lost the decisions on the original branch: %+v", pm)
	}
	d.tap("重试")
	settleGit(d.tt)
	pm, err = spacegit.LoadPendingMerge(d.root)
	d.must(err)
	if pm == nil || len(pm.Conflicts) != 1 || pm.Conflicts[0].Path != d.repoRel(gitDemoPicture) || d.read(gitDemoMinutes) == before {
		t.Fatalf("could not retry the original decision: %+v", pm)
	}
}

// Committing all files to work around a failed pull would overwrite the
// distinct version in the index. Only offer to retry after it is dealt with.
func TestGitPullPreserveStagedMessage(t *testing.T) {
	d := newGitDemo(t)
	d.push()
	d.add(gitDemoIdeas, "staged\n")
	repo, err := git.PlainOpen(d.root)
	d.must(err)
	wt, err := repo.Worktree()
	d.must(err)
	_, err = wt.Add(d.repoRel(gitDemoIdeas))
	d.must(err)
	d.add(gitDemoIdeas, "private\n")
	d.rewritten(gitDemoIdeas, "Remote update", func(text string) string { return text + "other\n" })
	d.show()
	d.a.gitPull()
	settleGit(d.tt)
	d.settle()
	d.has("暂存版本与文件内容不同", "重试")
	if p := &d.a.gitPanel; p.question != nil || p.failed == nil {
		t.Fatalf("unexpected pull prompt: %+v / %+v", p.failed, p.question)
	}
}

// With a local deletion, the second decision is between deletion and the
// incoming document including the edit made during the first step.
func TestGitPullPreserveWholeFileEdit(t *testing.T) {
	for _, name := range []string{"editor save", "external save", "keep deletion"} {
		t.Run(name, func(t *testing.T) {
			d := newGitDemo(t)
			d.push()
			d.mine()
			d.must(os.Remove(d.file(gitDemoIdeas)))
			d.sent("Remote update", func(dir string) {
				writeGitTestDoc(t, dir, d.repoRel(gitDemoPicture), "\x89PNG\r\n\x1a\n\x00theirs")
				writeGitTestDoc(t, dir, d.repoRel(gitDemoIdeas), "# Ideas\n\nremote\n")
			})
			d.show()
			d.pull()
			pm := d.a.gitPanel.snap.PendingMerge
			if pm == nil || pm.Uncommitted || len(pm.Conflicts) != 1 {
				t.Fatalf("expected one conflict between commits: %+v", pm)
			}
			const edit = "Written while the first conflict was open"
			if name == "editor save" {
				d.a.open(gitDemoIdeas)
				d.settle()
				ed := d.a.doc.ed
				ed.Focus()
				d.tt.Frame()
				ed.SetSelection(ed.Len(), ed.Len())
				d.tt.Type(edit)
				if !d.a.flush() || !strings.Contains(d.read(gitDemoIdeas), edit) {
					t.Fatal("could not edit the incoming document")
				}
			} else {
				d.add(gitDemoIdeas, edit+"\n")
			}
			want := d.read(gitDemoIdeas)
			d.a.checkDisk()
			settleGit(d.tt)
			d.a.gitResolve(gitDemoPicture)
			settleMerge(d.tt)
			d.tap("采用远端")
			settleGit(d.tt)
			settleMerge(d.tt)
			pm = d.a.gitPanel.snap.PendingMerge
			if pm == nil || !pm.Uncommitted || len(pm.Conflicts) != 1 {
				t.Fatalf("expected a delete/modify conflict: %+v", pm)
			}
			d.a.gitResolve(gitDemoIdeas)
			settleMerge(d.tt)
			m := d.merge()
			if m.whole == nil {
				t.Fatal("expected a whole-file decision")
			}
			if got := string(m.whole.sides[1].data); got != want {
				t.Errorf("preview omits the edit: got %q, want %q", got, want)
			}
			d.has("合并时在本机改过")
			if name == "keep deletion" {
				d.tap("删掉这个文件")
				settleGit(d.tt)
				settleMerge(d.tt)
				items := d.deleted()
				if len(items) != 1 || items[0].Path != gitDemoIdeas {
					t.Fatalf("missing copy of the incoming edit: %+v", items)
				}
				got, err := os.ReadFile(filepath.Join(d.a.bin.Dir, items[0].ID, "item"))
				d.must(err)
				if string(got) != want {
					t.Errorf("saved %q in Recently Deleted, want %q", got, want)
				}
				if _, err := os.Stat(d.file(gitDemoIdeas)); !os.IsNotExist(err) {
					t.Errorf("deletion was not kept: %v", err)
				}
				return
			}
			d.tap("采用远端")
			settleGit(d.tt)
			settleMerge(d.tt)
			if got := d.read(gitDemoIdeas); got != want {
				t.Errorf("selected file lost the edit: got %q, history contains edit = %t, trash entries = %d", got, d.recorded(gitDemoIdeas, want), len(d.deleted()))
			}
		})
	}
}

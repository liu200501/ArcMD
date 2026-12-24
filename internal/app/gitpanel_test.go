package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/spacegit"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

func writeGitTestDoc(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// repoPathForSpaceFile returns the repository-relative path of a file inside
// the active space.
func repoPathForSpaceFile(a *App, rel string) string {
	r, err := filepath.Rel(a.gitRepoRoot(), filepath.Join(root(a), filepath.FromSlash(rel)))
	if err != nil {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(r)
}

func TestGitPanelToggleAndMutex(t *testing.T) {
	a, tt := newTestApp(t)
	if err := vault.Write(root(a), "Hello.md", "# Hello\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Hello.md")
	tt.Resize(1280, 820)
	tt.Frame()

	// Summon button is visible while bottom Git panel is collapsed.
	if !tt.HasText("版本控制") {
		t.Fatalf("expected bottom summon button visible when closed, texts=%v", tt.Texts())
	}

	a.toggleGitPanel()
	tt.Frame()
	if !a.gitPanel.open {
		t.Fatal("expected bottom git panel open")
	}

	// Opening right-side QA panel keeps bottom Git panel open (no conflict).
	a.toggleQA()
	tt.Frame()
	if !a.gitPanel.open || !a.qa.open || a.rightPanelKind() != rightPanelQA {
		t.Fatalf("expected bottom Git and right QA to coexist: git=%v qa=%v", a.gitPanel.open, a.qa.open)
	}

	// Closing bottom Git panel leaves QA intact.
	a.toggleGitPanel()
	tt.Frame()
	if a.gitPanel.open || !a.qa.open {
		t.Fatalf("expected bottom Git closed and QA still open: git=%v qa=%v", a.gitPanel.open, a.qa.open)
	}
}

func TestGitPanelInitCommitAndAnimation(t *testing.T) {
	a, tt := newTestApp(t)
	if err := vault.Write(root(a), "Notes.md", "# Notes\nline 1\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Notes.md")
	tt.Resize(1280, 860)
	tt.Frame()

	a.openGitPanel()
	tt.Frame()
	if a.gitPanel.snap.IsRepo {
		t.Fatal("expected space not to be a git repo yet")
	}

	a.gitInitRepo()
	tt.Frame()
	if !a.gitPanel.snap.IsRepo || !a.gitPanel.snap.HasHead {
		t.Fatalf("expected initialized repo with initial commit, got %+v", a.gitPanel.snap)
	}

	// Edit file and refresh.
	if err := vault.Write(root(a), "Notes.md", "# Notes\nline 1\nline 2\nline 3\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshGitPanel()
	tt.Frame()
	if len(a.gitPanel.snap.Changes) != 1 || a.gitPanel.snap.TotalAdded < 2 {
		t.Fatalf("expected 1 modified file with >=2 added lines, got %+v", a.gitPanel.snap)
	}

	// Commit and verify wave animation starts then settles.
	a.gitPanel.commitMsg = "Add two lines"
	a.gitSubmitCommit()
	tt.Frame()
	if a.gitPanel.anim.phase != gitAnimMergedWave {
		t.Fatalf("expected gitAnimMergedWave right after commit, got %d", a.gitPanel.anim.phase)
	}
	if len(a.gitPanel.timeline.Nodes) != 2 {
		t.Fatalf("expected 2 commits on timeline, got %d", len(a.gitPanel.timeline.Nodes))
	}

	// Advance past scramble and wave durations.
	tt.Advance(gitWaveDuration + 120*time.Millisecond)
	tt.Frame()
	if a.gitPanel.anim.phase != gitAnimIdle {
		t.Fatalf("expected animation settled to idle, got %d", a.gitPanel.anim.phase)
	}

	// Switch to Activity tab and verify commit message & file chip are shown.
	a.gitPanel.tab = gitTabActivity
	a.gitPanel.revision++
	a.modelChanged()
	tt.Frame()
	tt.Advance(260 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("Add two lines") || !tt.HasText("Notes.md") {
		t.Fatalf("expected commit and file chip in Activity view, got %v", tt.Texts())
	}
}

func TestGitPanelRewindAndDirtyGuard(t *testing.T) {
	a, tt := newTestApp(t)
	dir := root(a)
	repo := a.gitRepoRoot()
	if err := vault.Write(dir, "doc.md", "v1\n"); err != nil {
		t.Fatal(err)
	}
	if err := spacegit.Init(repo); err != nil {
		t.Fatal(err)
	}
	tl0, err := spacegit.BuildTimeline(repo, 10)
	if err != nil || len(tl0.Nodes) != 1 {
		t.Fatalf("expected 1 node, got %+v err=%v", tl0, err)
	}
	firstHash := tl0.Nodes[0].Hash

	writeGitTestDoc(t, dir, "doc.md", "v2\n")
	if _, err := spacegit.CommitAll(repo, "Second step", "", "Alice", "a@e.com"); err != nil {
		t.Fatal(err)
	}
	writeGitTestDoc(t, dir, "doc.md", "v3\n")
	if _, err := spacegit.CommitAll(repo, "Third step", "", "Alice", "a@e.com"); err != nil {
		t.Fatal(err)
	}

	a.refreshTree()
	a.open("doc.md")
	tt.Resize(1280, 860)
	a.openGitPanel()
	tt.Frame()

	// Dirty worktree triggers confirmation guard instead of discarding changes.
	writeGitTestDoc(t, dir, "doc.md", "dirty local draft\n")
	a.refreshGitPanel()
	a.gitRewind(firstHash, false)
	tt.Frame()
	if a.gitPanel.rewindPending != firstHash {
		t.Fatalf("expected rewindPending guard set, got %q", a.gitPanel.rewindPending)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "doc.md")); string(got) != "dirty local draft\n" {
		t.Fatalf("expected dirty draft preserved, got %q", string(got))
	}

	// Confirm commit-and-rewind forks cleanly onto checkpoint-2.
	a.gitRewind(firstHash, true)
	tt.Frame()
	if a.gitPanel.rewindPending != "" {
		t.Fatalf("expected rewindPending cleared after rewind")
	}
	if a.gitPanel.snap.Branch != "checkpoint-2" {
		t.Fatalf("expected branch checkpoint-2, got %q", a.gitPanel.snap.Branch)
	}
	if a.gitPanel.timeline.MaxLane < 1 || a.gitPanel.timeline.BranchCount != 2 {
		t.Fatalf("expected forked side lane and 2 branches, got MaxLane=%d BranchCount=%d",
			a.gitPanel.timeline.MaxLane, a.gitPanel.timeline.BranchCount)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "doc.md")); string(got) != "v1\n" {
		t.Fatalf("expected doc.md rewound to v1, got %q", string(got))
	}
}

func TestGitPanelRemoteConflictAndThreeWayMerge(t *testing.T) {
	ctx := context.Background()
	bareDir := t.TempDir()
	if _, err := git.PlainInitWithOptions(bareDir, &git.PlainInitOptions{
		InitOptions: git.InitOptions{DefaultBranch: plumbing.NewBranchReferenceName("main")},
		Bare:        true,
	}); err != nil {
		t.Fatal(err)
	}

	a, tt := newTestApp(t)
	dir := root(a)
	repo := a.gitRepoRoot()
	sharedRepoPath := repoPathForSpaceFile(a, "shared.md")
	writeGitTestDoc(t, dir, "shared.md", "alpha\nbeta\ngamma\n")
	if err := spacegit.Init(repo); err != nil {
		t.Fatal(err)
	}
	if err := spacegit.SetRemote(repo, "origin", bareDir); err != nil {
		t.Fatal(err)
	}
	if _, err := spacegit.Push(ctx, repo, spacegit.RemoteConfig{Name: "origin"}); err != nil {
		t.Fatal(err)
	}

	other := t.TempDir()
	if _, err := git.PlainClone(other, false, &git.CloneOptions{URL: bareDir}); err != nil {
		t.Fatal(err)
	}
	writeGitTestDoc(t, other, sharedRepoPath, "REMOTE-CHANGE\nbeta\ngamma\n")
	if _, err := spacegit.CommitAll(other, "Remote edits line 1", "", "Lena", "lena@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := spacegit.Push(ctx, other, spacegit.RemoteConfig{Name: "origin"}); err != nil {
		t.Fatal(err)
	}

	writeGitTestDoc(t, dir, "shared.md", "LOCAL-CHANGE\nbeta\ngamma\n")
	if _, err := spacegit.CommitAll(repo, "Local edits line 1", "", "You", "you@example.com"); err != nil {
		t.Fatal(err)
	}

	a.refreshTree()
	a.open("shared.md")
	tt.Resize(1280, 860)
	a.openGitPanel()
	tt.Frame()

	a.gitPull()
	tt.Frame()
	if a.gitPanel.anim.phase != gitAnimConflict || a.gitPanelConflictCount() != 1 {
		t.Fatalf("expected conflict state with 1 conflict, phase=%d count=%d", a.gitPanel.anim.phase, a.gitPanelConflictCount())
	}

	// Open floating conflict snippet popover.
	a.gitPanel.conflictPop = true
	a.gitPanel.revision++
	a.modelChanged()
	tt.Frame()
	tt.Advance(260 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("冲突详情") || !tt.HasText("REMOTE-CHANGE") {
		t.Fatalf("expected conflict snippet popover text, got %v", tt.Texts())
	}

	// Open three-way merge, accept local side for conflict, commit merge.
	a.gitOpenNextConflict()
	tt.Frame()
	if !a.mergeUI.open || !a.mergeUI.gitMerge || a.mergeUI.session == nil {
		t.Fatalf("expected git 3-way merge modal open")
	}
	for i := range a.mergeUI.session.Chunks {
		if a.mergeUI.session.Chunks[i].Kind == 4 { // merge.ChunkConflict
			a.mergeUI.session.AcceptLeft(i)
		}
	}
	a.commitThreeWayMerge()
	tt.Frame()
	if a.mergeUI.open {
		t.Fatal("expected merge modal closed after resolving last conflict")
	}
	if a.gitPanelConflictCount() != 0 {
		t.Fatalf("expected 0 remaining conflicts, got %d", a.gitPanelConflictCount())
	}
	if a.gitPanel.anim.phase != gitAnimMergedWave {
		t.Fatalf("expected purple merged wave after completing merge, got %d", a.gitPanel.anim.phase)
	}
	got := a.gitPanel.timeline.Nodes[len(a.gitPanel.timeline.Nodes)-1]
	if !got.IsMerge || len(got.Parents) != 2 {
		t.Fatalf("expected 2-parent merge commit at HEAD, got %+v", got)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "shared.md")); !strings.Contains(string(data), "LOCAL-CHANGE") {
		t.Fatalf("expected resolved content written to disk, got %q", string(data))
	}
}

func TestGitPanelClosedSummaryAndSpaceSwitch(t *testing.T) {
	a, tt := newTestApp(t)
	dirA := root(a)
	repo := a.gitRepoRoot()
	writeGitTestDoc(t, dirA, "a.md", "# A\n")
	if err := spacegit.Init(repo); err != nil {
		t.Fatal(err)
	}
	if err := spacegit.CreateBranch(repo, "feature-a"); err != nil {
		t.Fatal(err)
	}
	writeGitTestDoc(t, dirA, "a.md", "# A modified\n")

	// Even while closed, onGitSpaceChanged debounces (180ms) and refreshes branch & dirty count.
	a.onGitSpaceChanged(a.state.ActiveSpace().ID)
	a.refreshTree()
	a.open("a.md")
	tt.Resize(1280, 820)
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	if a.gitPanel.open {
		t.Fatal("panel should still be closed")
	}
	if !a.gitPanel.snap.IsRepo || a.gitPanel.snap.Branch != "feature-a" || len(a.gitPanel.snap.Changes) != 1 {
		t.Fatalf("expected closed summary to track feature-a + 1 dirty file, got %+v", a.gitPanel.snap)
	}
	if !tt.HasText("feature-a") {
		t.Fatalf("expected summon pill to show feature-a, texts=%v", tt.Texts())
	}

	// Add a second Space outside the shared spaces folder and switch to it:
	// the Git panel now covers the whole spaces folder, so its state persists.
	dirB := t.TempDir()
	writeGitTestDoc(t, dirB, "b.md", "# B\n")
	spB := a.state.Add("Work", dirB)
	a.switchSpace(spB.ID)
	tt.Frame()
	if !a.gitPanel.snap.IsRepo || a.gitPanel.snap.Branch != "feature-a" || len(a.gitPanel.snap.Changes) != 1 {
		t.Fatalf("expected shared spaces repo state kept after switching space, got %+v", a.gitPanel.snap)
	}
	if !tt.HasText("feature-a") {
		t.Fatalf("expected branch badge visible in the second space, texts=%v", tt.Texts())
	}
}

func TestGitPanelComposerFocusStableAndRemotePrompt(t *testing.T) {
	a, tt := newTestApp(t)
	dir := root(a)
	repo := a.gitRepoRoot()
	writeGitTestDoc(t, dir, "note.md", "# Note\n")
	if err := spacegit.Init(repo); err != nil {
		t.Fatal(err)
	}
	writeGitTestDoc(t, dir, "note.md", "# Note\nedited\n")
	a.refreshTree()
	a.open("note.md")
	tt.Resize(1280, 860)
	a.openGitPanel()
	for range 4 {
		tt.Frame()
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	// Focus commit title input, type partial text, fire background refreshGitPanel(), then type more.
	if err := tt.Click("输入提交说明…"); err != nil {
		t.Fatalf("click commit input: %v", err)
	}
	tt.Type("Fix ")
	a.refreshGitPanel()
	tt.Frame()
	tt.Type("header")
	tt.Frame()
	if a.gitPanel.commitMsg != "Fix header" {
		t.Fatalf("expected commit input to keep focus across refresh, got %q", a.gitPanel.commitMsg)
	}

	// Selecting Remote target without RemoteURL opens remote config modal instead of silently committing locally.
	a.gitPanel.syncTarget = 1
	a.gitSubmitCommit()
	tt.Frame()
	if !a.gitPanel.remote.open {
		t.Fatal("expected remote settings modal to open when submitting with Remote target and no URL")
	}
	if len(a.gitPanel.snap.Changes) != 1 {
		t.Fatalf("expected uncommitted change preserved (not silently committed locally), got %+v", a.gitPanel.snap.Changes)
	}
	a.closeGitRemoteModal()
}

func TestGitPanelMultiConflictSequenceAbortAndBinary(t *testing.T) {
	ctx := context.Background()
	bareDir := t.TempDir()
	if _, err := git.PlainInitWithOptions(bareDir, &git.PlainInitOptions{
		InitOptions: git.InitOptions{DefaultBranch: plumbing.NewBranchReferenceName("main")},
		Bare:        true,
	}); err != nil {
		t.Fatal(err)
	}

	a, tt := newTestApp(t)
	dir := root(a)
	repo := a.gitRepoRoot()
	firstRepoPath := repoPathForSpaceFile(a, "first.md")
	secondRepoPath := repoPathForSpaceFile(a, "second.md")
	imgRepoPath := repoPathForSpaceFile(a, "img.png")
	extraRepoPath := repoPathForSpaceFile(a, "extra.md")
	binBase := "\x89PNG\r\n\x1a\n\x00BASE"
	binRem := "\x89PNG\r\n\x1a\n\x00REMOTE"
	binLoc := "\x89PNG\r\n\x1a\n\x00LOCAL"

	writeGitTestDoc(t, dir, "first.md", "one\n")
	writeGitTestDoc(t, dir, "second.md", "two\n")
	writeGitTestDoc(t, dir, "img.png", binBase)
	if err := spacegit.Init(repo); err != nil {
		t.Fatal(err)
	}
	if err := spacegit.SetRemote(repo, "origin", bareDir); err != nil {
		t.Fatal(err)
	}
	if _, err := spacegit.Push(ctx, repo, spacegit.RemoteConfig{Name: "origin"}); err != nil {
		t.Fatal(err)
	}

	other := t.TempDir()
	if _, err := git.PlainClone(other, false, &git.CloneOptions{URL: bareDir}); err != nil {
		t.Fatal(err)
	}
	writeGitTestDoc(t, other, firstRepoPath, "REMOTE-1\n")
	writeGitTestDoc(t, other, secondRepoPath, "REMOTE-2\n")
	writeGitTestDoc(t, other, imgRepoPath, binRem)
	writeGitTestDoc(t, other, extraRepoPath, "remote extra\n")
	if _, err := spacegit.CommitAll(other, "Remote multi", "", "Lena", "l@e.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := spacegit.Push(ctx, other, spacegit.RemoteConfig{Name: "origin"}); err != nil {
		t.Fatal(err)
	}

	writeGitTestDoc(t, dir, "first.md", "LOCAL-1\n")
	writeGitTestDoc(t, dir, "second.md", "LOCAL-2\n")
	writeGitTestDoc(t, dir, "img.png", binLoc)
	if _, err := spacegit.CommitAll(repo, "Local multi", "", "You", "y@e.com"); err != nil {
		t.Fatal(err)
	}

	a.refreshTree()
	a.open("first.md")
	tt.Resize(1280, 860)
	a.openGitPanel()
	tt.Frame()

	// Pull produces 3 conflicts (first.md, img.png, second.md) + writes extra.md.
	a.gitPull()
	tt.Frame()
	if a.gitPanelConflictCount() != 3 {
		t.Fatalf("expected 3 conflicts, got %d", a.gitPanelConflictCount())
	}

	// Abort merge rolls back extra.md and clears conflict state.
	a.gitAbortMerge()
	tt.Frame()
	if a.gitPanelConflictCount() != 0 {
		t.Fatalf("expected 0 conflicts after abort, got %d", a.gitPanelConflictCount())
	}
	if _, err := os.Stat(filepath.Join(dir, "extra.md")); !os.IsNotExist(err) {
		t.Fatalf("expected extra.md rolled back on abort, err=%v", err)
	}

	// Pull again and resolve all 3 conflicts cleanly without race re-opening first.md.
	a.gitPull()
	tt.Frame()
	a.gitOpenNextConflict()
	tt.Frame()
	if !a.mergeUI.open || a.mergeUI.rel != "first.md" {
		t.Fatalf("expected first.md opened first, got open=%v rel=%q", a.mergeUI.open, a.mergeUI.rel)
	}
	a.mergeUI.session.AcceptAllLeft()
	a.commitThreeWayMerge()
	tt.Frame()

	// Next conflict in alphabetical order is img.png (binary), so modal closes and focuses panel; resolve binary to remote.
	if a.mergeUI.open {
		t.Fatalf("expected binary conflict not to open text merge modal, got rel=%q", a.mergeUI.rel)
	}
	a.gitResolveBinaryConflict(imgRepoPath, true)
	tt.Frame()
	if got, _ := os.ReadFile(filepath.Join(dir, "img.png")); string(got) != binRem {
		t.Fatalf("expected binary img.png resolved to remote bytes, got %q", string(got))
	}

	// Now resolve the final text conflict (second.md) -> auto-creates 2-parent merge commit.
	a.gitOpenNextConflict()
	tt.Frame()
	if !a.mergeUI.open || a.mergeUI.rel != "second.md" {
		t.Fatalf("expected second.md opened next (never re-opening first.md), got open=%v rel=%q", a.mergeUI.open, a.mergeUI.rel)
	}
	a.mergeUI.session.AcceptAllRight()
	a.commitThreeWayMerge()
	tt.Frame()
	if a.mergeUI.open || a.gitPanelConflictCount() != 0 {
		t.Fatalf("expected all conflicts resolved and merge committed, open=%v conflicts=%d", a.mergeUI.open, a.gitPanelConflictCount())
	}
}

func TestGitPanelDiscardBranchAndFoldedTopBar(t *testing.T) {
	a, tt := newTestApp(t)
	dir := root(a)
	repo := a.gitRepoRoot()
	writeGitTestDoc(t, dir, "doc.md", "clean\n")
	if err := spacegit.Init(repo); err != nil {
		t.Fatal(err)
	}
	writeGitTestDoc(t, dir, "doc.md", "dirty edit\n")
	a.refreshTree()
	a.open("doc.md")
	tt.Resize(1280, 860)
	a.openGitPanel()
	tt.Frame()

	// Discard uncommitted change via UI action restores "clean\n".
	a.gitDiscardFile(repoPathForSpaceFile(a, "doc.md"))
	tt.Frame()
	if len(a.gitPanel.snap.Changes) != 0 {
		t.Fatalf("expected 0 changes after discard, got %+v", a.gitPanel.snap.Changes)
	}
	if got := a.doc.text(); strings.TrimSpace(got) != "clean" {
		t.Fatalf("expected live open document reloaded to clean, got %q", got)
	}

	// Create and switch/delete branch.
	a.gitPanel.newBranchName = "draft-v2"
	a.gitCreateBranch()
	tt.Frame()
	if a.gitPanel.snap.Branch != "draft-v2" {
		t.Fatalf("expected active branch draft-v2, got %q", a.gitPanel.snap.Branch)
	}
	a.gitSwitchBranch("main")
	a.gitDeleteBranch("draft-v2")
	tt.Frame()
	if len(a.gitPanel.snap.Branches) != 1 {
		t.Fatalf("expected 1 remaining branch after delete, got %+v", a.gitPanel.snap.Branches)
	}

	// Fold sidebar into topTabBar and verify top-git-panel button is present.
	a.toggleSidebar()
	for range 4 {
		tt.Frame()
	}
	tt.Advance(800 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("收起版本控制面板"); err != nil {
		t.Fatalf("collapse git panel: %v", err)
	}
	tt.Frame()
	if err := tt.Click("版本控制"); err != nil {
		t.Fatalf("expected Git button accessible when sidebar is folded into topTabBar: %v", err)
	}
	if !a.gitPanel.open {
		t.Fatal("expected Git panel reopened from folded top bar")
	}
}

func TestGitPanelCoversWholeSpacesFolder(t *testing.T) {
	a, tt := newTestApp(t)
	repo := a.gitRepoRoot()
	spA := a.state.ActiveSpace()
	dirA := spA.Root
	dirB := filepath.Join(repo, "Work")
	if err := os.MkdirAll(dirB, 0o755); err != nil {
		t.Fatal(err)
	}
	spB := a.state.Add("Work", dirB)
	outside := t.TempDir()
	a.state.Add("Outside", outside)

	writeGitTestDoc(t, dirA, "a.md", "# A\n")
	writeGitTestDoc(t, dirB, "b.md", "# B\n")
	writeGitTestDoc(t, dirA, ".arcmd/history/a.json", "{}")
	writeGitTestDoc(t, dirB, ".arcmd/history/b.json", "{}")
	writeGitTestDoc(t, outside, "o.md", "# Outside\n")

	a.refreshTree()
	tt.Resize(1280, 860)
	a.openGitPanel()
	tt.Frame()
	a.gitInitRepo()
	tt.Frame()
	if !a.gitPanel.snap.IsRepo || !a.gitPanel.snap.HasHead {
		t.Fatalf("expected shared spaces repo initialized, got %+v", a.gitPanel.snap)
	}
	if len(a.gitPanel.timeline.Nodes) == 0 {
		t.Fatal("expected initial commit in timeline")
	}
	for _, f := range a.gitPanel.timeline.Nodes[0].Files {
		if strings.Contains(f.Path, ".arcmd") {
			t.Fatalf("internal .arcmd file must not be committed: %+v", f)
		}
	}

	// Changes in every space inside the spaces folder appear in one list.
	writeGitTestDoc(t, dirA, "a.md", "# A2\n")
	writeGitTestDoc(t, dirB, "b.md", "# B2\n")
	writeGitTestDoc(t, outside, "o.md", "# Outside 2\n")
	a.refreshGitPanel()
	tt.Frame()
	if len(a.gitPanel.snap.Changes) != 2 {
		t.Fatalf("expected 2 changes across spaces (outside space excluded), got %+v", a.gitPanel.snap.Changes)
	}
	seen := map[string]bool{}
	for _, ch := range a.gitPanel.snap.Changes {
		seen[ch.Path] = true
	}
	if !seen[filepath.ToSlash(filepath.Join(filepath.Base(dirA), "a.md"))] ||
		!seen[filepath.ToSlash(filepath.Join("Work", "b.md"))] {
		t.Fatalf("expected repo-relative paths with space folder names, got %+v", a.gitPanel.snap.Changes)
	}

	a.gitPanel.commitMsg = "Update all spaces"
	a.gitSubmitCommit()
	tt.Frame()
	if len(a.gitPanel.snap.Changes) != 0 {
		t.Fatalf("expected clean tree after global commit, got %+v", a.gitPanel.snap.Changes)
	}

	// Switching spaces keeps the shared repository panel and tracks edits in
	// the newly active space too.
	a.switchSpace(spB.ID)
	tt.Frame()
	if !a.gitPanel.snap.IsRepo {
		t.Fatalf("expected shared repo visible in second space, got %+v", a.gitPanel.snap)
	}
	writeGitTestDoc(t, dirB, "b.md", "# B3\n")
	a.refreshGitPanel()
	tt.Frame()
	if len(a.gitPanel.snap.Changes) != 1 {
		t.Fatalf("expected 1 change after editing active space, got %+v", a.gitPanel.snap.Changes)
	}
}

func TestGitRemoteConfigAdoptsLegacySpaceSecrets(t *testing.T) {
	a, _ := newTestApp(t)
	repo := a.gitRepoRoot()
	if err := spacegit.Init(repo); err != nil {
		t.Fatal(err)
	}
	sp := a.state.ActiveSpace()
	sec := a.gitSecrets()
	legacy := map[string]string{
		"remote-url": "https://example.com/notes.git",
		"auth":       "https",
		"user":       "alice",
		"token":      "secret-token",
	}
	for kind, val := range legacy {
		if err := sec.Set(gitSecretKey(sp.ID, kind), []byte(val)); err != nil {
			t.Fatal(err)
		}
	}

	cfg := a.loadGitRemoteConfig(repo)
	if cfg.URL != legacy["remote-url"] || cfg.AuthType != spacegit.AuthHTTPSToken ||
		cfg.Username != "alice" || cfg.Token != "secret-token" {
		t.Fatalf("legacy credentials not adopted: %+v", cfg)
	}
	if raw, err := sec.Get(gitSecretKey(gitSpacesSecretID, "token")); err != nil || string(raw) != "secret-token" {
		t.Fatalf("expected shared token copied, got %q err=%v", string(raw), err)
	}

	if err := a.saveGitRemoteConfig(repo, &gitRemoteModalState{
		remoteName: "origin",
		url:        "https://example.com/new.git",
		proxy:      "127.0.0.1:10808",
		authType:   spacegit.AuthHTTPSToken,
		username:   "bob",
		token:      "new-token",
	}); err != nil {
		t.Fatal(err)
	}
	cfg = a.loadGitRemoteConfig(repo)
	if cfg.URL != "https://example.com/new.git" || cfg.Username != "bob" || cfg.Token != "new-token" {
		t.Fatalf("shared remote config not updated: %+v", cfg)
	}
	if cfg.Proxy != "http://127.0.0.1:10808" {
		t.Fatalf("proxy setting = %q, want normalized http://127.0.0.1:10808", cfg.Proxy)
	}
	if err := a.saveGitRemoteConfig(repo, &gitRemoteModalState{
		remoteName: "origin",
		url:        "https://example.com/new.git",
		proxy:      "direct",
	}); err != nil {
		t.Fatal(err)
	}
	if cfg = a.loadGitRemoteConfig(repo); cfg.Proxy != "direct" {
		t.Fatalf("proxy setting = %q, want direct", cfg.Proxy)
	}
	if err := a.saveGitRemoteConfig(repo, &gitRemoteModalState{proxy: "ftp://127.0.0.1:21"}); err == nil {
		t.Fatal("expected invalid proxy scheme to be rejected")
	}
}

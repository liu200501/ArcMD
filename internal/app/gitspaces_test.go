package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/spacegit"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

func TestGlobalGitMultiSpaceInitPushAndNewDevicePullRestoresSpaces(t *testing.T) {
	// Device A has 3 Spaces with custom names, icons, symbols, themes, pins, and documents.
	a1, tt1 := newTestApp(t)
	shareGit(a1)
	personal := a1.state.ActiveSpace()
	personal.Name = "个人灵感"
	personal.Icon = "🌿"
	personal.Pins = []string{"Welcome.md"}
	if err := vault.Write(personal.Root, "Welcome.md", "# 个人首页\n第一台电脑写的。\n"); err != nil {
		t.Fatal(err)
	}

	workDir := filepath.Join(a1.gitRoot(), "Work")
	if err := vault.Write(workDir, "Roadmap.md", "# Q1 路线图\n全局单仓库方案。\n"); err != nil {
		t.Fatal(err)
	}
	work := a1.state.Add("工作项目", workDir)
	work.Icon = ""
	work.Symbol = "briefcase"
	workTheme := space.NewTheme(0)
	workTheme.Colors = []string{"#2563EB", "#38BDF8"}
	workTheme.Appearance = space.AppearanceDark
	work.SetTheme(workTheme)

	readDir := filepath.Join(a1.gitRoot(), "Reading")
	if err := vault.Write(readDir, "Books/Design.md", "# 设计笔记\n安静克制。\n"); err != nil {
		t.Fatal(err)
	}
	reading := a1.state.Add("阅读书单", readDir)
	reading.Icon = "📚"
	a1.saveState()

	bare := t.TempDir()
	if _, err := git.PlainInitWithOptions(bare, &git.PlainInitOptions{
		InitOptions: git.InitOptions{DefaultBranch: plumbing.NewBranchReferenceName("main")},
		Bare:        true,
	}); err != nil {
		t.Fatal(err)
	}

	tt1.Resize(1280, 860)
	a1.openGitPanel()
	settleGit(tt1)
	if err := tt1.Click("开启 Git"); err != nil {
		t.Fatal(err)
	}
	settleGit(tt1)
	if !a1.gitPanel.snap.IsRepo || !spacegit.IsRepo(a1.gitRoot()) {
		t.Fatalf("expected global repo at %s", a1.gitRoot())
	}
	if err := spacegit.SetRemote(a1.gitRoot(), "origin", bare); err != nil {
		t.Fatal(err)
	}
	a1.refreshGitPanel()
	settleGit(tt1)
	a1.gitPush()
	settleGit(tt1)

	// Device B starts fresh with only default Personal space, initializes Git, sets remote, and pulls.
	a2, tt2 := newTestApp(t)
	shareGit(a2)
	// Remove default welcome files so Device B has a clean slate before pulling, or commit & pull-merge.
	_ = os.RemoveAll(filepath.Join(a2.gitRoot(), "Personal"))
	if err := os.MkdirAll(filepath.Join(a2.gitRoot(), "Personal"), 0o755); err != nil {
		t.Fatal(err)
	}
	tt2.Resize(1280, 860)
	a2.openGitPanel()
	settleGit(tt2)
	if err := tt2.Click("开启 Git"); err != nil {
		t.Fatal(err)
	}
	settleGit(tt2)
	if err := spacegit.SetRemote(a2.gitRoot(), "origin", bare); err != nil {
		t.Fatal(err)
	}
	a2.refreshGitPanel()
	settleGit(tt2)
	a2.gitPull()
	settleGit(tt2)
	settleGit(tt2)

	// Verify all 3 Spaces and their metadata + documents exist on Device B.
	var names []string
	for _, sp := range a2.gitSpaces() {
		names = append(names, sp.Name)
	}
	for _, want := range []string{"个人灵感", "工作项目", "阅读书单"} {
		if !slices.Contains(names, want) {
			t.Fatalf("Device B missing space %q, got %v", want, names)
		}
	}
	p2 := a2.findSpaceByRoot(filepath.Join(a2.gitRoot(), "Personal"))
	w2 := a2.findSpaceByRoot(filepath.Join(a2.gitRoot(), "Work"))
	r2 := a2.findSpaceByRoot(filepath.Join(a2.gitRoot(), "Reading"))
	if p2 == nil || p2.Icon != "🌿" || !slices.Equal(p2.Pins, []string{"Welcome.md"}) {
		t.Fatalf("Personal metadata not restored: %+v", p2)
	}
	if w2 == nil || w2.Symbol != "briefcase" || w2.Theme == nil || w2.Theme.Appearance != space.AppearanceDark {
		t.Fatalf("Work metadata/theme not restored: %+v", w2)
	}
	if r2 == nil || r2.Icon != "📚" {
		t.Fatalf("Reading metadata not restored: %+v", r2)
	}
	if got, err := vault.Read(w2.Root, "Roadmap.md"); err != nil || !strings.Contains(got, "全局单仓库方案") {
		t.Fatalf("Work/Roadmap.md not pulled: %q %v", got, err)
	}
}

func TestGlobalGitCrossSpaceDiffReviewAndConflictMerge(t *testing.T) {
	ctx := context.Background()
	a, tt := newTestApp(t)
	shareGit(a)
	workDir := filepath.Join(a.gitRoot(), "Work")
	writeGitTestDoc(t, workDir, "Plan.md", "# 计划\n\n第一版计划。\n")
	work := a.state.Add("工作", workDir)
	a.saveState()

	if _, err := a.writeGitSpacesManifest(); err != nil {
		t.Fatal(err)
	}
	if err := spacegit.Init(a.gitRoot()); err != nil {
		t.Fatal(err)
	}
	other := gitRemotePair(t, a.gitRoot())

	// Edit Work/Plan.md while staying in Personal Space, then click it in the Git panel to review diff.
	writeGitTestDoc(t, workDir, "Plan.md", "# 计划\n\n本机改过的第二版计划。\n")
	a.refreshGitPanel()
	tt.Resize(1280, 860)
	a.openGitPanel()
	settleGit(tt)

	if !tt.HasText("工作") || !tt.HasText("Plan") {
		t.Fatalf("expected Work space subtitle and Plan file in global Git panel, got %v", tt.Texts())
	}
	a.gitReview("Work/Plan.md", "")
	settleGit(tt)
	if a.state.ActiveSpace() != work || a.doc == nil || a.doc.rel != "Plan.md" || !a.reviewing("Work/Plan.md", "") {
		t.Fatalf("expected clicking Work/Plan.md to switch to Work and open in-page diff, active=%v doc=%v", a.state.ActiveSpace(), a.doc)
	}
	if r := a.reviewFor(a.doc); r != nil {
		r.leave()
	}

	// Switch back to Personal, commit local Work/Plan.md, create a remote conflict on Work/Plan.md, and pull.
	a.switchSpace(a.state.Spaces[0].ID)
	settleGit(tt)
	if _, err := spacegit.CommitAll(a.gitRoot(), "Local Work edit", "", "You", "y@e.com"); err != nil {
		t.Fatal(err)
	}
	writeGitTestDoc(t, other, "Work/Plan.md", "# 计划\n\n远端同事改过的计划。\n")
	if _, err := spacegit.CommitAll(other, "Remote Work edit", "", "Lena", "l@e.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := spacegit.Push(ctx, other, spacegit.RemoteConfig{Name: "origin"}); err != nil {
		t.Fatal(err)
	}

	a.refreshGitPanel()
	settleGit(tt)
	a.gitPull()
	settleGit(tt)
	if a.gitPanelConflictCount() != 1 {
		t.Fatalf("expected 1 cross-space conflict, got %d", a.gitPanelConflictCount())
	}

	// Resolve Work/Plan.md while currently viewing Personal Space!
	a.gitResolve("Work/Plan.md")
	settleGit(tt)
	settleMerge(tt)
	if a.state.ActiveSpace() != work {
		t.Fatalf("expected gitResolve to switch to Work Space, got %v", a.state.ActiveSpace())
	}
	m := a.openMerge(a.doc)
	if m == nil || m.source != mergeGit {
		t.Fatalf("expected open merge on Work/Plan.md, got %+v", m)
	}
	if err := tt.Click("采用远端"); err != nil {
		t.Fatal(err)
	}
	settleMerge(tt)
	if err := tt.Click("完成合并"); err != nil {
		t.Fatal(err)
	}
	settleGit(tt)
	if a.gitPanelConflictCount() != 0 || a.gitPanel.snap.PendingMerge != nil {
		t.Fatalf("expected conflict resolved and merge committed, left=%d", a.gitPanelConflictCount())
	}
	if got, _ := vault.Read(workDir, "Plan.md"); !strings.Contains(got, "远端同事改过的计划") {
		t.Fatalf("expected merged text saved to Work/Plan.md, got %q", got)
	}
}

func TestGlobalGitReviewSpacesManifestOnOrderChangeDoesNotCrash(t *testing.T) {
	a, tt := newTestApp(t)
	shareGit(a)
	personal := a.state.ActiveSpace()
	writeGitTestDoc(t, personal.Root, "A.md", "# A\n")
	writeGitTestDoc(t, personal.Root, "B.md", "# B\n")
	a.refreshTree()
	a.open("A.md")
	a.openGitPanel()
	settleGit(tt)

	if err := tt.Click("开启 Git"); err != nil {
		t.Fatal(err)
	}
	settleGit(tt)

	// Simulate dragging file order in the sidebar, which writes .arcmd-spaces.json.
	if personal.Order == nil {
		personal.Order = map[string][]string{}
	}
	personal.Order[""] = []string{"B.md", "A.md"}
	a.saveState()
	a.refreshGitState(true)
	settleGit(tt)

	if _, ok := a.gitChange(spacegit.SpacesManifestFile); !ok {
		t.Fatalf("expected %s in Git changes, got %+v", spacegit.SpacesManifestFile, a.gitPanel.snap.Changes)
	}

	// Clicking .arcmd-spaces.json in Git changes (both single-pane and split-pane) must render diff without crashing.
	if err := tt.Click(spacegit.SpacesManifestFile); err != nil {
		t.Fatal(err)
	}
	settleGit(tt)
	settleMerge(tt)
	r := a.reviewFor(a.doc)
	if r == nil || r.repoRel != spacegit.SpacesManifestFile {
		t.Fatalf("expected review for %s, got %+v", spacegit.SpacesManifestFile, r)
	}
	if !tt.HasText("ArcMD /") || !tt.HasText(spacegit.SpacesManifestFile) {
		t.Fatalf("expected ArcMD / %s in toolbar address, got %v", spacegit.SpacesManifestFile, tt.Texts())
	}
	r.leave()
	settleMerge(tt)

	// Also verify inside split-pane header rendering.
	a.openSplit(personal, "B.md", false, false)
	settleMerge(tt)
	a.gitReview(spacegit.SpacesManifestFile, "")
	settleGit(tt)
	settleMerge(tt)
	if r := a.reviewFor(a.doc); r == nil || r.repoRel != spacegit.SpacesManifestFile {
		t.Fatalf("expected split-pane review for %s, got %+v", spacegit.SpacesManifestFile, r)
	}
}

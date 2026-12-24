package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/spacegit"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

func TestGitPanelSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render Git panel snapshots")

	cases := []struct {
		name     string
		dark     bool
		tab      uint8
		hoverIdx int
		wave     bool
		conflict bool
		closed   bool
	}{
		{name: "git-bottom-closed-dark", dark: true, closed: true},
		{name: "git-checkpoints-light", dark: false, tab: gitTabCheckpoints, hoverIdx: 1},
		{name: "git-checkpoints-dark", dark: true, tab: gitTabCheckpoints, hoverIdx: 1},
		{name: "git-activity-light", dark: false, tab: gitTabActivity},
		{name: "git-activity-dark", dark: true, tab: gitTabActivity},
		{name: "git-conflict-dark", dark: true, tab: gitTabCheckpoints, conflict: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			spRoot := root(a)
			repoRoot := a.gitRepoRoot()
			writeGitTestDoc(t, spRoot, "pricing.md", "# Pricing Page\n\n## Plans\n- Free\n- Pro\n")
			writeGitTestDoc(t, spRoot, "copy.md", "Keep the annual toggle clear and concise.\n")
			if err := spacegit.Init(repoRoot); err != nil {
				t.Fatal(err)
			}
			_ = spacegit.SetAuthor(repoRoot, "Alice", "alice@example.com")

			writeGitTestDoc(t, spRoot, "pricing.md", "# Pricing Page\n\n## Plans\n- Free\n- Pro\n- Team\n")
			c2, err := spacegit.CommitAll(repoRoot, "Scaffolded the pricing page", "", "Alice", "alice@example.com")
			if err != nil {
				t.Fatal(err)
			}
			writeGitTestDoc(t, spRoot, "copy.md", "Keep the annual toggle clear and concise.\nHighlight 20% savings right next to it.\n")
			if _, err := spacegit.CommitAll(repoRoot, "Drafted annual plan copy", "Kept the annual toggle — Maya asked for it last week, and put the savings right next to it.", "Copywriter", "copy@example.com"); err != nil {
				t.Fatal(err)
			}
			// Fork off c2 so the graph shows a realistic side branch (checkpoint-2).
			if _, err := spacegit.RewindToCommit(repoRoot, c2.Hash); err != nil {
				t.Fatal(err)
			}
			writeGitTestDoc(t, spRoot, "checkout.md", "Stripe Elements integration\nAnnual toggle enabled\n")
			c4, err := spacegit.CommitAll(repoRoot, "Switched to Stripe Elements", "Cleaned up legacy checkout hooks.", "Builder", "builder@example.com")
			if err != nil {
				t.Fatal(err)
			}

			if tc.conflict {
				bare := t.TempDir()
				if _, err := git.PlainInitWithOptions(bare, &git.PlainInitOptions{
					InitOptions: git.InitOptions{DefaultBranch: plumbing.NewBranchReferenceName("checkpoint-2")},
					Bare:        true,
				}); err != nil {
					t.Fatal(err)
				}
				_ = spacegit.SetRemote(repoRoot, "origin", bare)
				if _, err := spacegit.Push(context.Background(), repoRoot, spacegit.RemoteConfig{Name: "origin"}); err != nil {
					t.Fatal(err)
				}
				other := t.TempDir()
				if _, err := git.PlainClone(other, false, &git.CloneOptions{URL: bare, ReferenceName: plumbing.NewBranchReferenceName("checkpoint-2"), SingleBranch: true}); err != nil {
					t.Fatal(err)
				}
				writeGitTestDoc(t, other, repoPathForSpaceFile(a, "pricing.md"), "# Pricing v2 (Lena)\n\n## Plans\n- Free\n- Pro\n- Enterprise\n")
				if _, err := spacegit.CommitAll(other, "Rotate pricing tiers", "", "Lena", "lena@example.com"); err != nil {
					t.Fatal(err)
				}
				if _, err := spacegit.Push(context.Background(), other, spacegit.RemoteConfig{Name: "origin"}); err != nil {
					t.Fatal(err)
				}
				writeGitTestDoc(t, spRoot, "pricing.md", "# Pricing v2 (You)\n\n## Plans\n- Free\n- Pro\n- Team\n")
				if _, err := spacegit.CommitAll(repoRoot, "Update pricing header", "", "You", "you@example.com"); err != nil {
					t.Fatal(err)
				}
			} else {
				// Leave a small uncommitted diff so the ref3 diff squares show green & red blocks.
				writeGitTestDoc(t, spRoot, "pricing.md", "# Pricing Page\n\n## Plans\n- Free\n- Pro Plus\n- Team\n- Enterprise\n")
			}

			tt.Resize(1280, 860)
			if tc.dark {
				tt.SetDark(true)
			}
			a.refreshTree()
			a.open("pricing.md")
			if tc.closed {
				a.refreshGitPanel()
			} else {
				a.openGitPanel()
				a.gitPanel.tab = tc.tab
				if tc.conflict {
					a.gitPull()
					a.gitPanel.conflictPop = true
				}
				if tc.hoverIdx >= 0 && tc.hoverIdx < len(a.gitPanel.timeline.Nodes) {
					a.gitPanel.hoveredHash = a.gitPanel.timeline.Nodes[tc.hoverIdx].Hash
				}
				if tc.wave {
					a.gitPanel.anim = gitAnimState{
						phase:        gitAnimMergedWave,
						startedAt:    a.now.Add(-260 * time.Millisecond),
						targetHash:   c4.Hash,
						waveDoneHash: c4.Hash,
						isMerge:      true,
					}
				}
			}
			a.gitPanel.revision++
			a.modelChanged()
			for range 6 {
				tt.Frame()
			}
			tt.Advance(320 * time.Millisecond)
			for range 4 {
				tt.Frame()
			}

			if tc.wave {
				// Re-pin wave halfway for snapshot visibility after advancing drawer slide.
				a.gitPanel.anim.phase = gitAnimMergedWave
				a.gitPanel.anim.startedAt = a.now.Add(-240 * time.Millisecond)
				a.gitPanel.revision++
				a.modelChanged()
				tt.Frame()
			}

			savePNG(t, filepath.Join(dir, tc.name+".png"), tt)
		})
	}
}

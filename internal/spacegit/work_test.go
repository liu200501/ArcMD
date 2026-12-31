package spacegit

import (
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/index"
)

// changesOf lists what is not committed, as "path: status".
func changesOf(t *testing.T, root string) []string {
	t.Helper()
	st, err := Status(root)
	must(t, err)
	var out []string
	for _, ch := range st.Changes {
		out = append(out, ch.Path+": "+ch.Status.String())
	}
	return out
}

func pendingOf(t *testing.T, root string) *PendingMerge {
	t.Helper()
	pm, err := LoadPendingMerge(root)
	must(t, err)
	return pm
}

// decide resolves a conflict with text.
func decide(t *testing.T, root, rel, text string) {
	t.Helper()
	writeTestFile(t, root, rel, text)
	_, err := MarkConflictResolved(root, rel)
	must(t, err)
}

func finish(t *testing.T, root string) PullResult {
	t.Helper()
	res, err := FinishPull(root, "Put together")
	must(t, err)
	return res
}

// nothingWaits checks that no trace of a merge is left.
func nothingWaits(t *testing.T, root string) {
	t.Helper()
	if pm := pendingOf(t, root); pm != nil {
		t.Errorf("a merge waits: %+v", pm)
	}
	repo, err := openRepo(root)
	must(t, err)
	refs, err := repo.References()
	must(t, err)
	must(t, refs.ForEach(func(ref *plumbing.Reference) error {
		if strings.HasPrefix(string(ref.Name()), workRefs) {
			t.Errorf("%s is left", ref.Name())
		}
		return nil
	}))
}

func same(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	for _, rel := range slices.Sorted(maps.Keys(got)) {
		if is, ok := want[rel]; !ok {
			t.Errorf("%s: %s is there: %q", what, rel, got[rel])
		} else if is != got[rel] {
			t.Errorf("%s: %s is %q, want %q", what, rel, got[rel], is)
		}
	}
	for _, rel := range slices.Sorted(maps.Keys(want)) {
		if _, ok := got[rel]; !ok {
			t.Errorf("%s: %s is gone", what, rel)
		}
	}
}

func equalLists(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: %q, want %q", what, got, want)
	}
}

func noKeep(t *testing.T) func(string) error {
	return func(rel string) error {
		t.Errorf("%s is copied, and nobody has changed it", rel)
		return nil
	}
}

// sharedPair is remotePair with more documents.
func sharedPair(t *testing.T) (a, b string) {
	t.Helper()
	a, b = remotePair(t)
	for _, rel := range []string{"plan.md", "notes/list.md", "gone.md"} {
		writeTestFile(t, a, rel, "one\ntwo\nthree\nfour\nfive\n")
	}
	commitFile(t, a, "logo.png", "\x00logo", "More")
	push(t, a)
	pull(t, b)
	return a, b
}

func TestPullWithNothingNewLeavesTheChanges(t *testing.T) {
	t.Parallel()
	_, b := remotePair(t)
	for _, commit := range []bool{false, true} {
		if commit {
			commitFile(t, b, "mine.md", "mine\n", "Mine")
		}
		writeTestFile(t, b, "doc.md", fmt.Sprintln("changed", commit))
		before := readAll(t, b)
		if res := pull(t, b); !res.AlreadyUpToDate {
			t.Fatalf("pull: %+v", res)
		}
		same(t, "after the pull", readAll(t, b), before)
		equalLists(t, "changes", changesOf(t, b), "doc.md: M")
	}
}

// The remote's changes come in under those that are not committed, which stay
// so, whether or not this computer has commits of its own.
func TestPullUnderChangesElsewhere(t *testing.T) {
	t.Parallel()
	for _, diverged := range []bool{false, true} {
		a, b := sharedPair(t)
		writeTestFile(t, a, "new.md", "from a\n")
		commitFile(t, a, "plan.md", "one\nremote\nthree\nfour\nfive\n", "Remote")
		push(t, a)
		if diverged {
			commitFile(t, b, "mine.md", "mine\n", "Mine")
		}
		was := headOf(t, b)
		writeTestFile(t, b, "doc.md", "changed\n")
		writeTestFile(t, b, "draft.md", "a draft\n")
		must(t, os.Remove(filepath.Join(b, "gone.md")))
		want := readAll(t, b)
		want["new.md"], want["plan.md"] = "from a\n", "one\nremote\nthree\nfour\nfive\n"
		// Another program may have listed some of it.
		repo, err := openRepo(b)
		must(t, err)
		wt, err := repo.Worktree()
		must(t, err)
		_, err = wt.Add("draft.md")
		must(t, err)

		res := pull(t, b)
		if res.FastForwarded == diverged || res.AutoMerged != diverged || len(res.Conflicts)+len(res.Joined) > 0 || res.CommitHash != headOf(t, b) {
			t.Fatalf("diverged %v: pull: %+v", diverged, res)
		}
		same(t, "after the pull", readAll(t, b), want)
		equalLists(t, "changes", changesOf(t, b), "doc.md: M", "draft.md: ?", "gone.md: D")
		committed := filesAt(t, b, headOf(t, b))
		theirs := filesAt(t, a, headOf(t, a))
		if diverged {
			theirs["mine.md"] = "mine\n"
			n := timeline(t, b, 10).Nodes
			if last := n[len(n)-1]; !last.IsHead || !slices.Equal(last.Parents, []string{was, headOf(t, a)}) {
				t.Errorf("the merge is %+v", last)
			}
		} else if headOf(t, b) != headOf(t, a) {
			t.Errorf("at %s", headOf(t, b))
		}
		same(t, "committed", committed, theirs)
		nothingWaits(t, b)

		// All of it can be committed and pushed.
		_, err = CommitAll(b, "All", "", "Bob", "b@e.com")
		must(t, err)
		push(t, b)
		pull(t, a)
		same(t, "at the other side", readAll(t, a), want)
	}
}

// Changes on both sides of one document are put together. The panel tells so
// until the document is committed.
func TestPullPutsADocumentTogether(t *testing.T) {
	t.Parallel()
	for _, diverged := range []bool{false, true} {
		a, b := sharedPair(t)
		commitFile(t, a, "doc.md", "ONE\ntwo\nthree\nfour\nfive\n", "Remote")
		push(t, a)
		if diverged {
			commitFile(t, b, "doc.md", "one\ntwo\nTHREE\nfour\nfive\n", "Local")
		}
		mine := strings.Replace(readTestFile(t, b, "doc.md"), "five", "FIVE", 1)
		writeTestFile(t, b, "doc.md", mine)
		writeTestFile(t, b, "plan.md", "changed\n")
		res := pull(t, b)
		if len(res.Joined) != 1 || res.Joined[0].Path != "doc.md" || string(res.Joined[0].Was) != mine {
			t.Fatalf("diverged %v: joined: %+v", diverged, res.Joined)
		}
		if got, want := readTestFile(t, b, "doc.md"), strings.Replace(mine, "one", "ONE", 1); got != want {
			t.Errorf("diverged %v: %q, want %q", diverged, got, want)
		}
		if got, want := filesAt(t, b, headOf(t, b))["doc.md"], strings.Replace(strings.Replace(mine, "one", "ONE", 1), "FIVE", "five", 1); got != want {
			t.Errorf("diverged %v: committed %q, want %q", diverged, got, want)
		}
		joined := func() (rels []string) {
			st, err := Status(b)
			must(t, err)
			for _, ch := range st.Changes {
				if ch.Joined {
					rels = append(rels, ch.Path)
				}
			}
			return rels
		}
		equalLists(t, "joined", joined(), "doc.md")
		commitFile(t, b, "doc.md", readTestFile(t, b, "doc.md"), "All")
		writeTestFile(t, b, "doc.md", "changed again\n")
		equalLists(t, "joined after a commit", joined())
	}
}

// What both sides changed in one place waits for the user. The branch stays
// where it is until all is decided.
func TestPullAsksAboutChanges(t *testing.T) {
	t.Parallel()
	a, b := sharedPair(t)
	writeTestFile(t, a, "new.md", "from a\n")
	writeTestFile(t, a, "plan.md", "ONE\ntwo\nthree\nfour\nfive\n")
	commitFile(t, a, "doc.md", "one\nremote\nthree\nfour\nfive\n", "Remote")
	push(t, a)
	was := headOf(t, b)
	writeTestFile(t, b, "doc.md", "one\nmine\nthree\nfour\nfive\n")
	writeTestFile(t, b, "plan.md", "one\ntwo\nthree\nfour\nFIVE\n")
	writeTestFile(t, b, "draft.md", "a draft\n")
	before := readAll(t, b)

	begin := func() {
		t.Helper()
		res := pull(t, b)
		if len(res.Conflicts) != 1 || len(res.Joined) != 1 || res.CommitHash != "" || res.FastForwarded || res.AutoMerged {
			t.Fatalf("pull: %+v", res)
		}
		cf := res.Conflicts[0]
		if cf.Path != "doc.md" || cf.BaseText != "one\ntwo\nthree\nfour\nfive\n" || cf.LocalText != before["doc.md"] || cf.RemoteText != "one\nremote\nthree\nfour\nfive\n" {
			t.Errorf("the conflict is %+v", cf)
		}
		pm := pendingOf(t, b)
		if pm == nil || !pm.Uncommitted || pm.Merged || pm.Undone || pm.LocalHash != was || pm.RemoteHash != headOf(t, a) || len(pm.Aside) > 0 {
			t.Fatalf("what waits: %+v", pm)
		}
		if headOf(t, b) != was {
			t.Error("the branch has moved")
		}
		want := maps.Clone(before)
		want["new.md"], want["plan.md"] = "from a\n", "ONE\ntwo\nthree\nfour\nFIVE\n"
		same(t, "while it waits", readAll(t, b), want)
		// Only what the user has changed, not what comes in.
		equalLists(t, "changes", changesOf(t, b), "doc.md: !", "draft.md: ?", "plan.md: M")
		if _, err := Pull(t.Context(), b, RemoteConfig{Name: "origin"}); !errors.Is(err, ErrDirtyWorktree) {
			t.Errorf("a second pull: %v", err)
		}
		if _, err := FinishPull(b, ""); !errors.Is(err, ErrUnresolvedConflicts) {
			t.Errorf("finishing: %v", err)
		}
	}

	begin()
	must(t, AbortMerge(b, noKeep(t)))
	same(t, "given up", readAll(t, b), before)
	equalLists(t, "changes", changesOf(t, b), "doc.md: M", "draft.md: ?", "plan.md: M")
	nothingWaits(t, b)

	// What was written meanwhile gets a copy, and where the merge changed
	// nothing it stays.
	begin()
	writeTestFile(t, b, "draft.md", "a longer draft\n")
	writeTestFile(t, b, "plan.md", "written meanwhile\n")
	writeTestFile(t, b, "new.md", "from a, then me\n")
	decide(t, b, "doc.md", "one\nboth\nthree\nfour\nfive\n")
	if _, err := CommitAll(b, "All", "", "", ""); !errors.Is(err, ErrUnresolvedConflicts) {
		t.Errorf("committing meanwhile: %v", err)
	}
	var kept []string
	must(t, AbortMerge(b, func(rel string) error {
		kept = append(kept, rel+": "+readTestFile(t, b, rel))
		return nil
	}))
	slices.Sort(kept)
	equalLists(t, "kept", kept, "doc.md: one\nboth\nthree\nfour\nfive\n", "new.md: from a, then me\n", "plan.md: written meanwhile\n")
	after := maps.Clone(before)
	after["draft.md"] = "a longer draft\n"
	same(t, "given up after edits", readAll(t, b), after)
	nothingWaits(t, b)

	writeTestFile(t, b, "draft.md", before["draft.md"])
	begin()
	decide(t, b, "doc.md", "one\nboth\nthree\nfour\nfive\n")
	if res := finish(t, b); !res.FastForwarded || res.CommitHash != headOf(t, a) {
		t.Errorf("finish: %+v", res)
	}
	if headOf(t, b) != headOf(t, a) {
		t.Errorf("at %s, want %s", headOf(t, b), headOf(t, a))
	}
	want := maps.Clone(before)
	want["new.md"], want["plan.md"], want["doc.md"] = "from a\n", "ONE\ntwo\nthree\nfour\nFIVE\n", "one\nboth\nthree\nfour\nfive\n"
	same(t, "in the end", readAll(t, b), want)
	equalLists(t, "changes", changesOf(t, b), "doc.md: M", "draft.md: ?", "plan.md: M")
	nothingWaits(t, b)
	if res, err := FinishPull(b, ""); err != nil || !res.AlreadyUpToDate {
		t.Errorf("finishing twice: %+v, %v", res, err)
	}
}

// Commits of both sides are merged first, without what is not committed. Then
// that is merged, and each step may ask.
func TestPullInTwoSteps(t *testing.T) {
	t.Parallel()
	begin := func() (a, b, local string, before map[string]string) {
		t.Helper()
		a, b = sharedPair(t)
		writeTestFile(t, a, "new.md", "from a\n")
		writeTestFile(t, a, "plan.md", "one\nremote\nthree\nfour\nfive\n")
		writeTestFile(t, a, "notes/list.md", "ONE\ntwo\nthree\nfour\nfive\n")
		commitFile(t, a, "doc.md", "one\nremote\nthree\nfour\nfive\n", "Remote")
		push(t, a)
		local = commitFile(t, b, "doc.md", "one\nlocal\nthree\nfour\nfive\n", "Local")
		writeTestFile(t, b, "doc.md", "one\nlocal\nthree\nfour\nmy five\n")
		writeTestFile(t, b, "plan.md", "one\nmine\nthree\nfour\nfive\n")
		writeTestFile(t, b, "notes/list.md", "one\ntwo\nthree\nfour\nmy five\n")
		writeTestFile(t, b, "draft.md", "a draft\n")
		before = readAll(t, b)
		res := pull(t, b)
		if len(res.Conflicts) != 1 || res.Conflicts[0].Path != "doc.md" || res.Conflicts[0].LocalText != "one\nlocal\nthree\nfour\nfive\n" {
			t.Fatalf("pull: %+v", res)
		}
		return a, b, local, before
	}

	a, b, local, before := begin()
	pm := pendingOf(t, b)
	if pm.Uncommitted || pm.Work == "" || !slices.Equal(pm.Aside, []string{"doc.md", "notes/list.md", "plan.md"}) {
		t.Fatalf("the first step: %+v", pm)
	}
	during := maps.Clone(before)
	during["new.md"], during["doc.md"] = "from a\n", "one\nlocal\nthree\nfour\nfive\n"
	during["plan.md"], during["notes/list.md"] = "one\nremote\nthree\nfour\nfive\n", "ONE\ntwo\nthree\nfour\nfive\n"
	same(t, "in the first step", readAll(t, b), during)
	st, err := Status(b)
	must(t, err)
	var aside []string
	for _, ch := range st.Aside {
		aside = append(aside, fmt.Sprint(ch.Path, " +", ch.Added, " -", ch.Removed))
	}
	equalLists(t, "put aside", aside, "doc.md +1 -1", "notes/list.md +1 -1", "plan.md +1 -1")

	decide(t, b, "doc.md", "one\nboth\nthree\nfour\nfive\n")
	res := finish(t, b)
	if len(res.Conflicts) != 1 || res.Conflicts[0].Path != "plan.md" || res.Conflicts[0].LocalText != before["plan.md"] || res.CommitHash != "" {
		t.Fatalf("the second step: %+v", res)
	}
	var joined []string
	for _, j := range res.Joined {
		joined = append(joined, j.Path+": "+string(j.Was))
	}
	equalLists(t, "joined", joined, "doc.md: "+before["doc.md"], "notes/list.md: "+before["notes/list.md"])
	pm = pendingOf(t, b)
	if !pm.Uncommitted || !pm.Merged || len(pm.Aside) > 0 || headOf(t, b) != local {
		t.Fatalf("the second step: %+v at %s", pm, headOf(t, b))
	}
	want := maps.Clone(before)
	want["new.md"], want["doc.md"], want["notes/list.md"] = "from a\n", "one\nboth\nthree\nfour\nmy five\n", "ONE\ntwo\nthree\nfour\nmy five\n"
	same(t, "in the second step", readAll(t, b), want)
	equalLists(t, "changes", changesOf(t, b), "plan.md: !", "doc.md: M", "draft.md: ?", "notes/list.md: M")

	decide(t, b, "plan.md", "one\nboth\nthree\nfour\nfive\n")
	if res = finish(t, b); !res.AutoMerged || res.CommitHash != headOf(t, b) || len(res.Conflicts) > 0 {
		t.Errorf("finish: %+v", res)
	}
	want["plan.md"] = "one\nboth\nthree\nfour\nfive\n"
	same(t, "in the end", readAll(t, b), want)
	equalLists(t, "changes", changesOf(t, b), "doc.md: M", "draft.md: ?", "notes/list.md: M", "plan.md: M")
	committed := filesAt(t, a, headOf(t, a))
	committed["doc.md"] = "one\nboth\nthree\nfour\nfive\n"
	same(t, "committed", filesAt(t, b, headOf(t, b)), committed)
	nodes := timeline(t, b, 10).Nodes
	if last := nodes[len(nodes)-1]; last.Title != "Put together" || !slices.Equal(last.Parents, []string{local, headOf(t, a)}) {
		t.Errorf("the merge is %+v", last)
	}
	nothingWaits(t, b)

	// Either step can be given up.
	for _, second := range []bool{false, true} {
		_, b, local, before := begin()
		if second {
			decide(t, b, "doc.md", "one\nboth\nthree\nfour\nfive\n")
			if res := finish(t, b); len(res.Conflicts) != 1 {
				t.Fatalf("the second step: %+v", res)
			}
		}
		must(t, AbortMerge(b, noKeep(t)))
		same(t, "given up", readAll(t, b), before)
		if headOf(t, b) != local {
			t.Errorf("at %s, want %s", headOf(t, b), local)
		}
		equalLists(t, "changes", changesOf(t, b), "doc.md: M", "draft.md: ?", "notes/list.md: M", "plan.md: M")
		nothingWaits(t, b)
	}
}

// What the user writes in the documents of the merge while it waits is a change
// like the others: it is not committed, and giving up leaves a copy of it.
func TestPullWithEditsWhileItWaits(t *testing.T) {
	t.Parallel()
	for _, givenUp := range []bool{false, true} {
		a, b := sharedPair(t)
		writeTestFile(t, a, "new.md", "from a\n")
		writeTestFile(t, a, "gone.md", "from a too\n")
		writeTestFile(t, a, "plan.md", "one\nremote\nthree\nfour\nfive\n")
		writeTestFile(t, a, "notes/list.md", "ONE\ntwo\nthree\nfour\nfive\n")
		commitFile(t, a, "doc.md", "one\nremote\nthree\nfour\nfive\n", "Remote")
		push(t, a)
		commitFile(t, b, "doc.md", "one\nlocal\nthree\nfour\nfive\n", "Local")
		writeTestFile(t, b, "plan.md", "one\nmine\nthree\nfour\nfive\n")
		writeTestFile(t, b, "notes/list.md", "one\ntwo\nthree\nfour\nmy five\n")
		before := readAll(t, b)
		pull(t, b)

		writeTestFile(t, b, "new.md", "from a, and more\n")
		writeTestFile(t, b, "notes/list.md", "ONE\ntwo\nsince\nfour\nfive\n")
		must(t, os.Remove(filepath.Join(b, "gone.md")))
		decide(t, b, "doc.md", "one\nboth\nthree\nfour\nfive\n")
		if res := finish(t, b); len(res.Conflicts) != 1 || res.Conflicts[0].Path != "plan.md" {
			t.Fatalf("the second step: %+v", res)
		}
		want := maps.Clone(before)
		delete(want, "gone.md")
		want["new.md"], want["doc.md"], want["notes/list.md"] = "from a, and more\n", "one\nboth\nthree\nfour\nfive\n", "ONE\ntwo\nsince\nfour\nmy five\n"
		same(t, "in the second step", readAll(t, b), want)

		if givenUp {
			kept := map[string]string{}
			must(t, AbortMerge(b, func(rel string) error {
				data, err := os.ReadFile(filepath.Join(b, rel))
				kept[rel] = string(data)
				return err
			}))
			same(t, "given up", readAll(t, b), before)
			same(t, "kept", kept, map[string]string{"doc.md": want["doc.md"], "new.md": want["new.md"], "notes/list.md": want["notes/list.md"]})
			nothingWaits(t, b)
			continue
		}
		decide(t, b, "plan.md", "one\nboth\nthree\nfour\nfive\n")
		finish(t, b)
		want["plan.md"] = "one\nboth\nthree\nfour\nfive\n"
		same(t, "in the end", readAll(t, b), want)
		equalLists(t, "changes", changesOf(t, b), "gone.md: D", "new.md: M", "notes/list.md: M", "plan.md: M")
		committed := filesAt(t, a, headOf(t, a))
		committed["doc.md"] = "one\nboth\nthree\nfour\nfive\n"
		same(t, "committed", filesAt(t, b, headOf(t, b)), committed)
		nothingWaits(t, b)
	}
}

// What the user wrote while the commits were merged can be in no file afterwards:
// in the second step its document has a conflict and shows the text from before
// the pull, or another program takes everything back.
func TestWrittenSinceIsKept(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"asked", "decided", "reset"} {
		a, b := sharedPair(t)
		writeTestFile(t, a, "new.md", "from a\n")
		writeTestFile(t, a, "plan.md", "one\nremote\nthree\nfour\nfive\n")
		commitFile(t, a, "doc.md", "one\nremote\nthree\nfour\nfive\n", "Remote")
		push(t, a)
		commitFile(t, b, "doc.md", "one\nlocal\nthree\nfour\nfive\n", "Local")
		writeTestFile(t, b, "plan.md", "one\nmine\nthree\nfour\nfive\n")
		before := readAll(t, b)
		since := func() map[string]string {
			out := map[string]string{}
			list, err := WrittenSince(b)
			must(t, err)
			for _, j := range list {
				out[j.Path] = string(j.Was)
			}
			return out
		}
		pull(t, b)
		plan, added := "one\nremote\nthree\nfour\nfive\nsince\n", "from a, and more\n"
		writeTestFile(t, b, "plan.md", plan)
		writeTestFile(t, b, "new.md", added)
		same(t, "in the first step", since(), nil)
		decide(t, b, "doc.md", "one\nboth\nthree\nfour\nfive\n")
		if res := finish(t, b); len(res.Conflicts) != 1 || res.Conflicts[0].Path != "plan.md" {
			t.Fatalf("the second step: %+v", res)
		}
		want := map[string]string{"plan.md": plan} // new.md holds what was written
		switch how {
		case "decided":
			decide(t, b, "plan.md", "one\nboth\nthree\nfour\nfive\nsince\n")
			want = nil
		case "reset":
			resetHard(t, b)
			want["new.md"] = added
		}
		same(t, how, since(), want)
		must(t, AbortMerge(b, func(string) error { return nil }))
		same(t, how+", given up", readAll(t, b), before)
		same(t, how+", over", since(), nil)
	}
}

// Files that cannot be put together are taken as a whole. The version of this
// computer is in no commit, so it gets a copy before it goes.
func TestPullAsksAboutWholeFiles(t *testing.T) {
	t.Parallel()
	for _, remote := range []bool{false, true} {
		a, b := sharedPair(t)
		must(t, os.Remove(filepath.Join(a, "gone.md")))
		writeTestFile(t, a, "plan.md", "one\nremote\nthree\nfour\nfive\n")
		writeTestFile(t, a, "both.md", "from a\n")
		writeTestFile(t, a, "alike.md", "alike\n")
		commitFile(t, a, "logo.png", "\x00theirs", "Remote")
		push(t, a)
		writeTestFile(t, b, "logo.png", "\x00mine")
		writeTestFile(t, b, "gone.md", "one\nmine\nthree\nfour\nfive\n")
		must(t, os.Remove(filepath.Join(b, "plan.md")))
		writeTestFile(t, b, "both.md", "from b\n")
		writeTestFile(t, b, "alike.md", "alike\n")
		before := readAll(t, b)
		res := pull(t, b)
		var asked []string
		for _, cf := range res.Conflicts {
			asked = append(asked, fmt.Sprint(cf.Path, " ", cf.Binary, " ", cf.LocalExists, " ", cf.RemoteExists, " ", cf.BaseText == ""))
		}
		equalLists(t, "asked", asked, "both.md false true true true", "gone.md false true false false", "logo.png true true true true", "plan.md false false true false")
		var kept []string
		for _, cf := range res.Conflicts {
			_, err := ResolveBinaryConflict(b, cf.Path, remote, func(rel string) error {
				kept = append(kept, rel+": "+readTestFile(t, b, rel))
				return nil
			})
			must(t, err)
		}
		want := maps.Clone(before)
		if remote {
			want = filesAt(t, a, headOf(t, a))
			equalLists(t, "kept", kept, "both.md: from b\n", "gone.md: one\nmine\nthree\nfour\nfive\n", "logo.png: \x00mine")
		} else {
			equalLists(t, "kept", kept)
		}
		finish(t, b)
		same(t, "in the end", readAll(t, b), want)
		if remote {
			equalLists(t, "changes", changesOf(t, b))
		} else {
			equalLists(t, "changes", changesOf(t, b), "both.md: M", "gone.md: ?", "logo.png: M", "plan.md: D")
		}
		same(t, "committed", filesAt(t, b, headOf(t, b)), filesAt(t, a, headOf(t, a)))
		nothingWaits(t, b)
	}
}

// A choice can be taken back with all the rest.
func TestGivenUpPullTakesBackAWholeFileChoice(t *testing.T) {
	t.Parallel()
	a, b := sharedPair(t)
	must(t, os.Remove(filepath.Join(a, "gone.md")))
	commitFile(t, a, "logo.png", "\x00theirs", "Remote")
	push(t, a)
	writeTestFile(t, b, "logo.png", "\x00mine")
	writeTestFile(t, b, "gone.md", "mine\n")
	before := readAll(t, b)
	pull(t, b)
	for _, rel := range []string{"logo.png", "gone.md"} {
		_, err := ResolveBinaryConflict(b, rel, true, func(string) error { return nil })
		must(t, err)
	}
	must(t, AbortMerge(b, noKeep(t)))
	same(t, "given up", readAll(t, b), before)
	nothingWaits(t, b)
}

// While the changes are merged the branch is still at the old version. What it is
// about to lead to counts as the current one already.
func TestTimelineWhileChangesAreMerged(t *testing.T) {
	t.Parallel()
	a, b := sharedPair(t)
	commitFile(t, a, "doc.md", "one\nremote\nthree\nfour\nfive\n", "Remote")
	push(t, a)
	writeTestFile(t, b, "doc.md", "one\nmine\nthree\nfour\nfive\n")
	old := headOf(t, b)
	if res := pull(t, b); len(res.Conflicts) != 1 {
		t.Fatalf("pull: %+v", res)
	}
	tl := timeline(t, b, 10)
	if tl.Behind != 1 || tl.Ahead != 0 {
		t.Errorf("%d ahead, %d behind", tl.Ahead, tl.Behind)
	}
	heads := 0
	for _, n := range tl.Nodes {
		if !n.IsHead {
			if n.Hash == old && slices.Contains(n.Branches, "main") {
				t.Errorf("the old version still has the branch: %+v", n)
			}
			continue
		}
		if heads++; n.Hash != headOf(t, a) || !n.Reachable || !n.Incoming || n.Unpushed || !slices.Contains(n.Branches, "main") {
			t.Errorf("the current version is %+v", n)
		}
	}
	if heads != 1 {
		t.Errorf("%d current versions", heads)
	}
	v, err := OpenVersions(b, "")
	must(t, err)
	if got, _, err := v.Old("doc.md"); err != nil || !strings.Contains(string(got), "remote") {
		t.Errorf("the changes are compared with %q, %v", got, err)
	}
}

// A file that Git ignores here and the remote has stops the pull, and all is as
// it was.
func TestPullStopsAtAnIgnoredFile(t *testing.T) {
	t.Parallel()
	for _, diverged := range []bool{false, true} {
		a, b := sharedPair(t)
		writeTestFile(t, a, "plan.md", "ONE\ntwo\nthree\nfour\nfive\n")
		commitFile(t, a, "notes/secret.md", "from a\n", "Remote")
		push(t, a)
		if diverged {
			commitFile(t, b, "mine.md", "mine\n", "Mine")
		}
		writeTestFile(t, b, ".git/info/exclude", "secret.md\n")
		writeTestFile(t, b, "notes/secret.md", "mine\n")
		writeTestFile(t, b, "plan.md", "one\ntwo\nthree\nfour\nFIVE\n")
		before, was := readAll(t, b), headOf(t, b)
		way := new(InTheWayError)
		if res, err := Pull(t.Context(), b, RemoteConfig{Name: "origin"}); !errors.As(err, &way) || way.Path != "notes/secret.md" {
			t.Fatalf("diverged %v: pull: %+v, %v", diverged, res, err)
		}
		same(t, "after the pull", readAll(t, b), before)
		if headOf(t, b) != was {
			t.Error("the branch has moved")
		}
		equalLists(t, "changes", changesOf(t, b), "plan.md: M")
		nothingWaits(t, b)
	}
}

// Another Git program may take the merge back or commit in between. It can be
// given up then, and nothing is lost.
func TestPullThatAnotherProgramMeddlesWith(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		diverged bool
		meddle   func(t *testing.T, root string)
	}{
		{"reset", false, func(t *testing.T, root string) {
			repo, err := openRepo(root)
			must(t, err)
			wt, err := repo.Worktree()
			must(t, err)
			must(t, wt.Reset(&git.ResetOptions{Mode: git.HardReset}))
		}},
		{"commit", false, func(t *testing.T, root string) {
			inTerminal(t, root, func(*index.Index) {}, headOf(t, root))
		}},
		{"other version", true, func(t *testing.T, root string) {
			nodes := timeline(t, root, 10).Nodes
			repo, err := openRepo(root)
			must(t, err)
			must(t, repo.Storer.SetReference(plumbing.NewHashReference("refs/heads/main", plumbing.NewHash(nodes[0].Hash))))
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a, b := sharedPair(t)
			writeTestFile(t, a, "new.md", "from a\n")
			commitFile(t, a, "doc.md", "one\nremote\nthree\nfour\nfive\n", "Remote")
			push(t, a)
			if c.diverged {
				commitFile(t, b, "doc.md", "one\nlocal\nthree\nfour\nfive\n", "Local")
			}
			writeTestFile(t, b, "doc.md", "one\nmine\nthree\nfour\nfive\n")
			writeTestFile(t, b, "plan.md", "changed\n")
			before := readAll(t, b)
			if res := pull(t, b); len(res.Conflicts) != 1 {
				t.Fatalf("pull: %+v", res)
			}
			c.meddle(t, b)
			pm := pendingOf(t, b)
			if pm == nil || pm.Undone != (c.name == "reset") {
				t.Fatalf("what waits: %+v", pm)
			}
			if c.name == "reset" { // then nothing can be decided any more
				if left, err := MarkConflictResolved(b, "doc.md"); !errors.Is(err, ErrMergeHeadMoved) {
					t.Fatalf("deciding: %+v, %v", left, err)
				}
			} else {
				decide(t, b, "doc.md", "one\nboth\nthree\nfour\nfive\n")
				if res, err := FinishPull(b, ""); !errors.Is(err, ErrMergeHeadMoved) {
					t.Fatalf("finish: %+v, %v", res, err)
				}
			}
			writeTestFile(t, b, "doc.md", "one\nmine\nthree\nfour\nfive\n")
			at := headOf(t, b)
			must(t, AbortMerge(b, noKeep(t)))
			same(t, "given up", readAll(t, b), before)
			if headOf(t, b) != at {
				t.Error("the branch has moved")
			}
			nothingWaits(t, b)
		})
	}
}

// resetHard does what git reset --hard does: the files that the index or the
// last commit has are as committed, and others stay.
func resetHard(t *testing.T, root string) {
	t.Helper()
	repo, err := openRepo(root)
	must(t, err)
	wt, err := repo.Worktree()
	must(t, err)
	listed, err := listedFiles(repo)
	must(t, err)
	files := maps.Clone(filesAt(t, root, headOf(t, root)))
	for rel := range listed {
		files[rel] = ""
	}
	must(t, wt.Reset(&git.ResetOptions{Mode: git.HardReset, Files: slices.Sorted(maps.Keys(files))}))
}

// A pull may have changed nothing yet, as all that it brings has to be decided.
// When another program resets the documents then, what is left of them is no
// longer what the user has written, and nothing may be decided about that.
func TestPullWhoseConflictsAreReset(t *testing.T) {
	t.Parallel()
	for decided := range 4 {
		t.Run(fmt.Sprint(decided), func(t *testing.T) {
			t.Parallel()
			a, b := sharedPair(t)
			must(t, os.Remove(filepath.Join(a, "gone.md")))
			writeTestFile(t, a, "logo.png", "\x00theirs")
			commitFile(t, a, "doc.md", "one\nremote\nthree\nfour\nfive\n", "Remote")
			push(t, a)
			writeTestFile(t, b, "doc.md", "one\nmine\nthree\nfour\nfive\n")
			writeTestFile(t, b, "gone.md", "one\nmine\nthree\nfour\nfive\n")
			writeTestFile(t, b, "logo.png", "\x00mine")
			writeTestFile(t, b, "draft.md", "a draft\n")
			before := readAll(t, b)
			res := pull(t, b)
			if len(res.Conflicts) != 3 || !res.Uncommitted {
				t.Fatalf("pull: %+v", res)
			}
			keep := func(string) error { return nil }
			for i, cf := range res.Conflicts[:decided] {
				if cf.Path == "doc.md" {
					decide(t, b, cf.Path, "one\nboth\nthree\nfour\nfive\n")
				} else if _, err := ResolveBinaryConflict(b, cf.Path, i > 0, keep); err != nil {
					t.Fatal(err)
				}
			}
			if pm := pendingOf(t, b); pm.Undone {
				t.Fatalf("nobody has reset it: %+v", pm)
			}
			resetHard(t, b)
			undone := func(when string) {
				t.Helper()
				if pm := pendingOf(t, b); pm == nil || !pm.Undone {
					t.Fatalf("%s: %+v", when, pm)
				}
			}
			undone("after the reset")
			// The user may write before ArcMD has told them.
			writeTestFile(t, b, "doc.md", "written since\n")
			undone("after an edit")
			if _, err := MarkConflictResolved(b, "doc.md"); !errors.Is(err, ErrMergeHeadMoved) {
				t.Errorf("deciding: %v", err)
			}
			if _, err := ResolveBinaryConflict(b, "gone.md", false, keep); !errors.Is(err, ErrMergeHeadMoved) {
				t.Errorf("taking a side: %v", err)
			}
			if _, err := FinishPull(b, ""); err == nil {
				t.Error("the pull went on")
			}
			var kept []string
			must(t, AbortMerge(b, func(rel string) error {
				kept = append(kept, rel+": "+readTestFile(t, b, rel))
				return nil
			}))
			equalLists(t, "kept", kept, "doc.md: written since\n")
			same(t, "given up", readAll(t, b), before)
			nothingWaits(t, b)
		})
	}
}

// The same for a merge of commits. What was decided is gone, and to commit now
// would take back what the remote has changed.
func TestMergeWhoseDecisionsAreReset(t *testing.T) {
	t.Parallel()
	for _, changed := range []bool{false, true} {
		a, b := sharedPair(t)
		writeTestFile(t, a, "plan.md", "one\nremote\nthree\nfour\nfive\n")
		commitFile(t, a, "doc.md", "one\nremote\nthree\nfour\nfive\n", "Remote")
		push(t, a)
		writeTestFile(t, b, "plan.md", "one\nlocal\nthree\nfour\nfive\n")
		commitFile(t, b, "doc.md", "one\nlocal\nthree\nfour\nfive\n", "Local")
		if changed {
			writeTestFile(t, b, "gone.md", "changed\n")
		}
		before := readAll(t, b)
		if res := pull(t, b); len(res.Conflicts) != 2 || res.Uncommitted {
			t.Fatalf("changed %v: pull: %+v", changed, res)
		}
		// To take what this side has, or to write that once more, is no reset.
		decide(t, b, "plan.md", before["plan.md"])
		if pm := pendingOf(t, b); pm == nil || pm.Undone {
			t.Fatalf("changed %v: with the version of this side: %+v", changed, pm)
		}
		decide(t, b, "doc.md", "one\nboth\nthree\nfour\nfive\n")
		if pm := pendingOf(t, b); pm == nil || pm.Undone {
			t.Fatalf("changed %v: with both decided: %+v", changed, pm)
		}
		resetHard(t, b)
		pm := pendingOf(t, b)
		if !changed {
			nothingWaits(t, b)
			same(t, "after the reset", readAll(t, b), before)
			continue
		}
		if pm == nil || !pm.Undone {
			t.Fatalf("changed %v: after the reset: %+v", changed, pm)
		}
		must(t, AbortMerge(b, noKeep(t)))
		same(t, "given up", readAll(t, b), before)
		nothingWaits(t, b)
	}
}

// ArcMD may end while it writes the documents. Going on from there would take
// what is not written yet for a decision of the user.
func TestPullThatWasWrittenPartly(t *testing.T) {
	t.Parallel()
	a, b := sharedPair(t)
	writeTestFile(t, a, "new.md", "from a\n")
	commitFile(t, a, "plan.md", "ONE\ntwo\nthree\nfour\nfive\n", "Remote")
	commitFile(t, a, "doc.md", "one\nremote\nthree\nfour\nfive\n", "Remote")
	push(t, a)
	writeTestFile(t, b, "doc.md", "one\nmine\nthree\nfour\nfive\n")
	writeTestFile(t, b, "plan.md", "one\ntwo\nthree\nfour\nFIVE\n")
	before := readAll(t, b)
	pull(t, b)
	pm := pendingOf(t, b)
	pm.Partly = true
	must(t, savePendingMerge(b, pm))
	must(t, os.Remove(filepath.Join(b, "new.md")))
	if pm := pendingOf(t, b); pm == nil || !pm.Undone {
		t.Fatalf("what waits: %+v", pm)
	}
	if _, err := MarkConflictResolved(b, "doc.md"); !errors.Is(err, ErrMergeHeadMoved) {
		t.Fatalf("deciding: %v", err)
	}
	pm.Conflicts = nil
	must(t, savePendingMerge(b, pm))
	if _, err := FinishPull(b, ""); !errors.Is(err, ErrMergeHeadMoved) {
		t.Fatalf("finish: %v", err)
	}
	must(t, AbortMerge(b, func(string) error { return nil }))
	same(t, "given up", readAll(t, b), before)
	nothingWaits(t, b)
}

// Names that differ only in case are one document on most disks.
func TestPullUnderARenameInCase(t *testing.T) {
	t.Parallel()
	for _, diverged := range []bool{false, true} {
		a, b := sharedPair(t)
		commitFile(t, a, "plan.md", "ONE\ntwo\nthree\nfour\nfive\n", "Remote")
		push(t, a)
		if diverged {
			commitFile(t, b, "plan.md", "one\ntwo\nTHREE\nfour\nfive\n", "Local")
		}
		text := strings.Replace(readTestFile(t, b, "plan.md"), "five", "FIVE", 1)
		must(t, os.Remove(filepath.Join(b, "plan.md")))
		writeTestFile(t, b, "Plan.md", text)
		res := pull(t, b)
		if len(res.Conflicts) > 0 {
			t.Fatalf("diverged %v: pull: %+v", diverged, res)
		}
		files := readAll(t, b)
		if want := strings.Replace(text, "one", "ONE", 1); files["Plan.md"] != want {
			t.Errorf("diverged %v: %q, want %q", diverged, files, want)
		}
		if _, ok := files["plan.md"]; ok {
			t.Errorf("diverged %v: the document has two names", diverged)
		}
		nothingWaits(t, b)
	}
}

// Notes that Windows programs wrote keep their line ends.
func TestPullUnderAChangeWithWindowsLines(t *testing.T) {
	t.Parallel()
	a, b := sharedPair(t)
	commitFile(t, a, "doc.md", "ONE\ntwo\nthree\nfour\nfive\n", "Remote")
	push(t, a)
	writeTestFile(t, b, "doc.md", "one\r\ntwo\r\nthree\r\nfour\r\nFIVE\r\n")
	if res := pull(t, b); len(res.Conflicts) > 0 {
		t.Fatalf("pull: %+v", res)
	}
	if got := readTestFile(t, b, "doc.md"); got != "ONE\r\ntwo\r\nthree\r\nfour\r\nFIVE\r\n" {
		t.Errorf("the document is %q", got)
	}
	st, err := Status(b)
	must(t, err)
	if len(st.Changes) != 1 || st.Changes[0].Added != 1 || st.Changes[0].Removed != 1 {
		t.Errorf("changes: %+v", st.Changes)
	}
}

// A record without a commit makes way for one that has its number already.
func TestPullNumbersRecordsApartUnderChanges(t *testing.T) {
	t.Parallel()
	for _, diverged := range []bool{false, true} {
		a, b := numberedPair(t)
		addTask(t, b, "Theirs") // T-2
		push(t, b)
		want := "Mine T-3, One T-1, Theirs T-2"
		if diverged {
			setStatus(t, a, "One", "Done")
		}
		c := headOf(t, a)
		addTask(t, a, "Mine")
		back := inTerminalIndex(t, a, func(*index.Index) {})
		must(t, back.Storer.SetReference(plumbing.NewHashReference("refs/heads/main", plumbing.NewHash(c))))
		must(t, indexVersion(back, plumbing.NewHash(c)))
		if n := len(changesOf(t, a)); n == 0 {
			t.Fatal("the record is committed")
		}
		res := pull(t, a)
		if len(res.Renumbered) != 1 || len(res.Conflicts) > 0 || res.AutoMerged != diverged {
			t.Fatalf("diverged %v: %d conflicts, renumbered %+v, merged %v, the records are %s", diverged, len(res.Conflicts), res.Renumbered, res.AutoMerged, numbersOf(t, a))
		}
		if now := numbersOf(t, a); now != want {
			t.Errorf("diverged %v: the records are %s, want %s", diverged, now, want)
		}
		if table := database.SnapshotMarkdown(readTestFile(t, a, taskFile)); !strings.Contains(table, "T-3") {
			t.Errorf("diverged %v: the table is not renewed:\n%s", diverged, table)
		}
		committed := filesAt(t, a, headOf(t, a))
		if _, ok := committed["Tasks/Mine.md"]; ok || strings.Contains(committed[taskFile], "Mine") || strings.Contains(committed[taskFile], "T-3") {
			t.Errorf("diverged %v: something of the record is committed:\n%s", diverged, committed[taskFile])
		}
		equalLists(t, "changes", changesOf(t, a), taskFile+": M", "Tasks/Mine.md: ?")
		nothingWaits(t, a)
	}
}

// Which version of a submodule goes with the space is not for ArcMD to say.
func TestPullUnderAChangedSubmodule(t *testing.T) {
	t.Parallel()
	a, b := sharedPair(t)
	commitFile(t, a, "doc.md", "remote\n", "Remote")
	push(t, a)
	inTerminalIndex(t, b, func(idx *index.Index) {
		idx.Entries = append(idx.Entries, &index.Entry{Name: "lib", Mode: filemode.Submodule, Hash: plumbing.NewHash(headOf(t, a))})
	})
	was := headOf(t, b)
	if _, err := Pull(t.Context(), b, RemoteConfig{Name: "origin"}); !errors.Is(err, ErrDirtyWorktree) {
		t.Fatalf("pull: %v", err)
	}
	if headOf(t, b) != was || readTestFile(t, b, "doc.md") == "remote\n" {
		t.Error("something came in")
	}
	nothingWaits(t, b)
}

// Whatever both sides did, all of it is there in the end, no commit has what
// was not committed, and giving up brings back what was there before.
func TestPullUnderRandomChanges(t *testing.T) {
	for seed := range uint64(48) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewPCG(seed, 579))
			a, b := remotePair(t)
			names := []string{"a.md", "b.md", "c/d.md", "c/e.md", "f.png"}
			fresh := func(name string) string {
				var lines []string
				for i := range 12 {
					lines = append(lines, fmt.Sprintf("%s line %d", name, i))
				}
				if name == "f.png" {
					return "\x00" + strings.Join(lines, " ")
				}
				return strings.Join(lines, "\n") + "\n"
			}
			for _, name := range names[:4] {
				writeTestFile(t, a, name, fresh(name))
			}
			commitFile(t, a, "f.png", fresh("f.png"), "Begin")
			push(t, a)
			pull(t, b)
			n := 0
			edit := func(root, who string) {
				for range 1 + r.IntN(4) {
					n++
					token := fmt.Sprintf("%s-%d", who, n)
					name := names[r.IntN(len(names))]
					full := filepath.Join(root, name)
					data, err := os.ReadFile(full)
					switch {
					case r.IntN(8) == 0:
						writeTestFile(t, root, "new "+token+".md", token+"\n")
					case r.IntN(12) == 0:
						writeTestFile(t, root, "new.md", token+"\n")
					case err != nil || r.IntN(10) == 0:
						_ = os.Remove(full)
					case name == "f.png":
						writeTestFile(t, root, name, "\x00"+token)
					default:
						lines := strings.Split(string(data), "\n")
						lines[r.IntN(len(lines)-1)] = token
						writeTestFile(t, root, name, strings.Join(lines, "\n"))
					}
				}
			}
			commit := func(root, who string) {
				edit(root, who)
				if _, err := CommitAll(root, who, "", who, "x@e.com"); err != nil && !errors.Is(err, ErrNothingToCommit) {
					t.Fatal(err)
				}
			}
			base := filesAt(t, a, headOf(t, a))
			commit(a, "remote")
			push(t, a)
			if r.IntN(2) == 0 {
				commit(b, "local")
			}
			local := filesAt(t, b, headOf(t, b))
			edit(b, "mine")
			before, was, changes := readAll(t, b), headOf(t, b), changesOf(t, b)
			theirs := filesAt(t, a, headOf(t, a))

			res := pull(t, b)
			asked := map[string]bool{}
			for len(res.Conflicts) > 0 {
				if headOf(t, b) != was {
					t.Fatal("the branch has moved")
				}
				for _, cf := range res.Conflicts {
					asked[cf.Path] = true
				}
				if r.IntN(3) == 0 {
					must(t, AbortMerge(b, noKeep(t)))
					same(t, "given up", readAll(t, b), before)
					equalLists(t, "changes", changesOf(t, b), changes...)
					nothingWaits(t, b)
					return
				}
				for _, cf := range res.Conflicts {
					_, err := ResolveBinaryConflict(b, cf.Path, r.IntN(2) == 0, func(string) error { return nil })
					must(t, err)
				}
				res = finish(t, b)
			}
			nothingWaits(t, b)
			if res.AlreadyUpToDate {
				return // the edits were none
			}
			committed, files := filesAt(t, b, headOf(t, b)), readAll(t, b)
			for rel, text := range committed {
				if strings.Contains(text, "mine-") {
					t.Errorf("%s is committed with what was not: %q", rel, text)
				}
			}
			// Line by line, where nothing was asked.
			line := func(text string, ok bool, i int) string {
				lines := strings.Split(text, "\n")
				if !ok || i >= len(lines) {
					return ""
				}
				return lines[i]
			}
			for _, rel := range slices.Sorted(maps.Keys(files)) {
				if asked[rel] {
					continue
				}
				for i := range strings.Split(files[rel], "\n") {
					var is [4]string
					for v, version := range []map[string]string{base, theirs, local, before} {
						text, ok := version[rel]
						is[v] = line(text, ok, i)
					}
					wantCommitted := is[2]
					if is[2] == is[0] {
						wantCommitted = is[1]
					}
					want := is[3]
					if is[3] == is[2] {
						want = wantCommitted
					}
					text, ok := committed[rel]
					if got := line(text, ok, i); got != wantCommitted {
						t.Errorf("%s:%d is committed as %q, want %q", rel, i, got, wantCommitted)
					}
					if got := line(files[rel], true, i); got != want {
						t.Errorf("%s:%d is %q, want %q", rel, i, got, want)
					}
				}
			}
			for rel := range before {
				if _, ok := files[rel]; !ok && !asked[rel] && before[rel] != local[rel] {
					t.Errorf("%s is gone, and it was changed", rel)
				}
			}
		})
	}
}

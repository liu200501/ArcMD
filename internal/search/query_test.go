package search

import (
	"path/filepath"
	"testing"
)

func queryIndex(t *testing.T, files map[string]string) *Index {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		write(t, root, name, text)
	}
	return Refresh(nil, []Root{{Space: "s", Path: root}}, (&plain{}).extract)
}

func queryPaths(t *testing.T, ix *Index, q string) []string {
	t.Helper()
	hits, err := ix.Query(q, nil, 100, Opts{})
	if err != nil {
		t.Fatalf("Query(%q): %v", q, err)
	}
	var out []string
	for _, h := range hits {
		out = append(out, filepath.Base(h.Path))
	}
	return out
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestQueryBooleanAndPhraseSemantics(t *testing.T) {
	ix := queryIndex(t, map[string]string{
		"A.md": "alpha beta\nstar wars here",
		"B.md": "alpha only\nstar warship",
		"C.md": "beta only",
	})
	if got := queryPaths(t, ix, "alpha beta"); !sameStrings(got, []string{"A.md"}) {
		t.Fatalf("implicit AND = %v", got)
	}
	if got := queryPaths(t, ix, "alpha OR beta"); len(got) != 3 {
		t.Fatalf("OR = %v", got)
	}
	if got := queryPaths(t, ix, "alpha -beta"); !sameStrings(got, []string{"B.md"}) {
		t.Fatalf("NOT = %v", got)
	}
	if got := queryPaths(t, ix, `"star wars"`); !sameStrings(got, []string{"A.md"}) {
		t.Fatalf("phrase word boundary = %v", got)
	}
	if got := queryPaths(t, ix, `/\d{4}-\d{2}-\d{2}/`); len(got) != 0 {
		t.Fatalf("regex zero-length should not match: %v", got)
	}
	if got := queryPaths(t, ix, `/star\s+wars/`); !sameStrings(got, []string{"A.md", "B.md"}) {
		t.Fatalf("regex = %v", got)
	}
	if _, err := ix.Query(`/[unclosed/`, nil, 10, Opts{}); err == nil {
		t.Fatal("invalid regex accepted")
	}
}

func TestQueryOperatorsAndScopes(t *testing.T) {
	ix := queryIndex(t, map[string]string{
		"Tasks.md": "# Plan\n\n- [ ] call Alice\n- [x] email Bob\n- [ ] write docs\n\n## Later\n\n- [ ] call Bob\n",
		"Tags.md":  "#a/b and #myjob/work\n\n```\n#a/code\n```\n",
		"Other.md": "nothing\n#a/b\n",
	})
	if got := queryPaths(t, ix, "tag:#a"); len(got) != 2 {
		t.Fatalf("tag prefix = %v", got)
	}
	if got := queryPaths(t, ix, "tag:#a -file:Tags.md"); !sameStrings(got, []string{"Other.md"}) {
		t.Fatalf("tag minus file = %v", got)
	}
	if got := queryPaths(t, ix, "task-todo:call"); !sameStrings(got, []string{"Tasks.md"}) {
		t.Fatalf("task-todo = %v", got)
	}
	if got := queryPaths(t, ix, "task-done:email"); !sameStrings(got, []string{"Tasks.md"}) {
		t.Fatalf("task-done = %v", got)
	}
	if got := queryPaths(t, ix, "task:(call OR email)"); !sameStrings(got, []string{"Tasks.md"}) {
		t.Fatalf("nested task = %v", got)
	}
	if got := queryPaths(t, ix, "line:(call Bob)"); !sameStrings(got, []string{"Tasks.md"}) {
		t.Fatalf("line scope = %v", got)
	}
	if got := queryPaths(t, ix, "block:(call Alice)"); !sameStrings(got, []string{"Tasks.md"}) {
		t.Fatalf("block scope = %v", got)
	}
	if got := queryPaths(t, ix, "section:(call Bob)"); !sameStrings(got, []string{"Tasks.md"}) {
		t.Fatalf("section scope = %v", got)
	}
	if got := queryPaths(t, ix, "file:Other"); !sameStrings(got, []string{"Other.md"}) {
		t.Fatalf("file op = %v", got)
	}
	if got := queryPaths(t, ix, "path:Tasks"); !sameStrings(got, []string{"Tasks.md"}) {
		t.Fatalf("path op = %v", got)
	}
	hits, err := ix.Query("call Alice", nil, 10, Opts{})
	if err != nil || len(hits) != 1 || len(hits[0].Matches) == 0 {
		t.Fatalf("positions = %+v, %v", hits, err)
	}
	m := hits[0].Matches[0]
	if m.Line != 3 || m.Start < 0 || m.End <= m.Start {
		t.Fatalf("match position = %+v", m)
	}
}

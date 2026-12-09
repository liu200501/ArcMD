package editor

import (
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
)

func TestHeadingNumberingPreservesMarkdownMetadata(t *testing.T) {
	const key = document.HeadingNumberingKey
	const body = "# Title\n\nSection\n-------\n"
	const metadata = "icon: '📘'\ninfo:\n  value: 42 # keep nested\n"
	for _, tc := range []struct {
		entry   string
		enabled bool
	}{
		{key + ": false # keep option", false},
		{"'" + key + "': \"TRUE\" # keep option", true},
		{"\"" + key + "\": False # keep option", false},
	} {
		t.Run(tc.entry, func(t *testing.T) {
			raw := strings.ReplaceAll("---\n"+metadata+tc.entry+"\n---\n\n"+body, "\n", "\r\n")
			doc := ImportMarkdown(raw)
			if doc.HeadingNumbering != tc.enabled || strings.Contains(doc.Frontmatter, key) || ExportMarkdown(doc) != raw {
				t.Fatalf("imported option = %v, metadata = %q, export = %q", doc.HeadingNumbering, doc.Frontmatter, ExportMarkdown(doc))
			}
			doc.HeadingNumbering = !tc.enabled
			got := strings.ReplaceAll(ExportMarkdown(doc), "\r\n", "\n")
			if strings.Count(got, key) > 1 || strings.Count(got, "# keep option") != 1 ||
				!strings.Contains(got, metadata) || !strings.HasSuffix(got, body) || ImportMarkdown(got).HeadingNumbering != doc.HeadingNumbering {
				t.Fatalf("toggling changed unrelated content or failed to persist: %q", got)
			}
		})
	}
}

func TestHeadingNumberingReplacesConflictingMetadata(t *testing.T) {
	const key = document.HeadingNumberingKey
	raw := "---\n" + key + ": # keep note\n  previous: value\nother: untouched\n---\n\n## Section\n"
	doc := ImportMarkdown(raw)
	if doc.HeadingNumbering || ExportMarkdown(doc) != raw {
		t.Fatal("unrecognized metadata should round trip unchanged")
	}
	doc.HeadingNumbering = true
	got := ExportMarkdown(doc)
	if strings.Count(got, key) != 1 || strings.Contains(got, "previous: value") || !strings.Contains(got, "# keep note") ||
		!strings.Contains(got, "other: untouched") || !ImportMarkdown(got).HeadingNumbering {
		t.Fatalf("could not replace the existing mapping: %q", got)
	}

	for _, enabled := range []bool{true, false} {
		engine := document.NewEngine(ImportMarkdown(got))
		engine.SetFrontmatter(key + ": TRUE # pasted\ntags: [a, b]")
		engine.SetHeadingNumbering(enabled)
		saved := ExportMarkdown(engine.Doc)
		if strings.Count(saved, key) > 1 || !strings.Contains(saved, "# pasted") ||
			!strings.Contains(saved, "tags: [a, b]") || ImportMarkdown(saved).HeadingNumbering != enabled {
			t.Fatalf("could not save the page setting with edited metadata: %q", saved)
		}
	}
}

func TestHeadingNumberingOnlyEditPreservesBodyBytes(t *testing.T) {
	const key = document.HeadingNumberingKey
	for _, suffix := range []string{"# Title\n\n\n", "\n\n\n# Title\n\n\n", "\n\n\n", ""} {
		src := "---\ntags: [a, b]\n---\n" + suffix
		doc := ImportMarkdown(src)
		doc.HeadingNumbering = true
		got := ExportMarkdown(doc)
		want := "---\ntags: [a, b]\n" + key + ": true\n---\n" + suffix
		if got != want {
			t.Errorf("toggle on: got %q, want %q", got, want)
		}
		doc = ImportMarkdown(got)
		doc.HeadingNumbering = false
		if got := ExportMarkdown(doc); got != src {
			t.Errorf("toggle off: got %q, want %q", got, src)
		}
	}

	for _, src := range []string{"\n\n\n# Title\n\n\n", "\n\n", "## Section\n\n", "\r\n# Title\r\n", "\r\n\r\n"} {
		doc := ImportMarkdown(src)
		doc.HeadingNumbering = true
		numbered := ExportMarkdown(doc)
		if strings.HasPrefix(src, "\r\n") && strings.Contains(strings.ReplaceAll(numbered, "\r\n", ""), "\n") {
			t.Errorf("numbering introduced a bare LF into CRLF Markdown: %q", numbered)
		}
		doc = ImportMarkdown(numbered)
		doc.HeadingNumbering = false
		if got := ExportMarkdown(doc); got != src {
			t.Errorf("round trip from bare Markdown: got %q, want %q", got, src)
		}
	}
}

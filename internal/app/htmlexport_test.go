package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/vault"
)

// An exported page keeps the editor's code highlighting and draws Mermaid
// blocks as vector diagrams instead of their source.
func TestExportHTMLDrawsCodeAndDiagrams(t *testing.T) {
	a, tt := newTestApp(t)
	settle(tt)
	source := "# 测试\n\n```java\npublic static void main() {}\n```\n\n" +
		"```mermaid\nflowchart LR\n  A[开始] --> B[结束]\n```\n"
	if err := vault.Write(root(a), "Diagram.md", source); err != nil {
		t.Fatal(err)
	}
	a.open("Diagram.md")
	settle(tt)
	a.exportHTML()
	page, err := os.ReadFile(filepath.Join(root(a), "Diagram.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<span class="arcmd-tok-keyword">public</span>`,
		`<figure class="arcmd-mermaid"><span class="arcmd-diagram-light"><svg`,
		`<span class="arcmd-diagram-dark"><svg`,
		"开始",
		"结束",
		".arcmd-tok-keyword",
		"figure.arcmd-mermaid",
	} {
		if !strings.Contains(string(page), want) {
			t.Fatalf("exported page missing %q", want)
		}
	}
	if strings.Contains(string(page), "language-mermaid") {
		t.Fatal("exported page still shows the Mermaid source")
	}
	if strings.Count(string(page), "<html") != 1 || strings.Count(string(page), "<body>") != 1 || strings.Contains(string(page), "<!--StartFragment-->") {
		t.Fatalf("exported page has nested clipboard html/body wrapper:\n%s", page)
	}
}

func TestHTMLPageStylesCodeAndDiagrams(t *testing.T) {
	page := htmlPage("Title", `<figure class="arcmd-mermaid"><svg></svg></figure>`+
		`<pre><code class="language-go"><span class="arcmd-tok-keyword">func</span></code></pre>`)
	for _, want := range []string{
		"<title>Title</title>",
		".arcmd-tok-keyword { color: #cf222e; }",
		".arcmd-tok-keyword { color: #ff7b72; }",
		"figure.arcmd-mermaid svg { max-width: 100%; height: auto; }",
		"figure.arcmd-mermaid .arcmd-diagram-dark { display: none; }",
		"figure.arcmd-mermaid .arcmd-diagram-light { display: none; }",
		`<span class="arcmd-tok-keyword">func</span>`,
		"prefers-color-scheme: dark",
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("exported page missing %q", want)
		}
	}
}

func TestHTMLPageTableStyleCSS(t *testing.T) {
	page := htmlPage("Tables", `<table data-style="three-line" data-header-col="true"><tbody><tr><th>A</th><th>B</th></tr><tr><th scope="row">1</th><td>2</td></tr></tbody></table>`)
	for _, want := range []string{
		`table[data-style="horizontal"] th, table[data-style="horizontal"] td`,
		`table[data-style="three-line"] { border-top: 2px solid #1f2329; border-bottom: 2px solid #1f2329; }`,
		`table[data-style="striped"]`,
		`table[data-style="three-line"] { border-top-color: #d5d8df; border-bottom-color: #d5d8df; }`,
		`table[data-style="striped"][data-header-col="true"] th[scope="row"]`,
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("exported htmlPage missing table style CSS %q", want)
		}
	}
}

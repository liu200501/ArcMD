package editor

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestPerLanguageSyntaxHighlightingAndNoLimit(t *testing.T) {
	pg := pageOf(Page{}, ui.LightTheme())
	concat := func(spans []ui.Span) string {
		var b strings.Builder
		for _, sp := range spans {
			b.WriteString(sp.Text)
		}
		return b.String()
	}
	hasSpan := func(spans []ui.Span, sub string, want s.Color) bool {
		for _, sp := range spans {
			if strings.Contains(sp.Text, sub) && s.Resolve(sp.Style).TextColor() == want {
				return true
			}
		}
		return false
	}

	// Rust: #[derive(Debug)] and lifetimes use Decorator, NOT Comment; macros & raw strings work.
	rustSrc := "#[derive(Debug)]\nfn parse<'a>(input: &'a str) -> Option<&'a str> {\n    let s = r#\"hello # not comment\"#;\n    println!(\"{}\", s);\n    None // real comment\n}"
	rustSpans := CodeSpansFor("rust", rustSrc, pg)
	if concat(rustSpans) != rustSrc {
		t.Fatal("rust spans altered text")
	}
	if !hasSpan(rustSpans, "#[derive(Debug)]", pg.Tokens.Decorator) {
		t.Fatalf("rust attribute not highlighted as decorator: %+v", rustSpans)
	}
	if hasSpan(rustSpans, "#[derive(Debug)]", pg.Tokens.Comment) {
		t.Fatal("rust attribute misclassified as comment")
	}
	if !hasSpan(rustSpans, "'a", pg.Tokens.Decorator) {
		t.Fatalf("rust lifetime not highlighted as decorator: %+v", rustSpans)
	}
	if !hasSpan(rustSpans, "parse", pg.Tokens.Function) || !hasSpan(rustSpans, "println", pg.Tokens.Function) {
		t.Fatalf("rust function/macro not highlighted: %+v", rustSpans)
	}
	if !hasSpan(rustSpans, "None", pg.Tokens.Constant) {
		t.Fatalf("rust None not highlighted as constant: %+v", rustSpans)
	}
	if !hasSpan(rustSpans, "r#\"hello # not comment\"#", pg.Tokens.String) {
		t.Fatalf("rust raw string misclassified: %+v", rustSpans)
	}
	if !hasSpan(rustSpans, "// real comment", pg.Tokens.Comment) {
		t.Fatal("rust line comment missed")
	}

	// Go: method receivers, anonymous func return types, generics, constants, operators.
	goSrc := "const MAX_RETRY = 3\nfunc (e *Editor) Map[T any](fn func(int) error) bool {\n\tx := true\n\treturn x && e != nil\n}"
	goSpans := CodeSpansFor("golang", goSrc, pg)
	if concat(goSpans) != goSrc {
		t.Fatal("go spans altered text")
	}
	if !hasSpan(goSpans, "MAX_RETRY", pg.Tokens.Constant) || !hasSpan(goSpans, "true", pg.Tokens.Constant) || !hasSpan(goSpans, "nil", pg.Tokens.Constant) {
		t.Fatalf("go constants not highlighted: %+v", goSpans)
	}
	if !hasSpan(goSpans, "Map", pg.Tokens.Function) {
		t.Fatalf("go method name after receiver not highlighted as function: %+v", goSpans)
	}
	if !hasSpan(goSpans, "error", pg.Tokens.Type) || !hasSpan(goSpans, "Editor", pg.Tokens.Type) {
		t.Fatalf("go types misclassified: %+v", goSpans)
	}
	if !hasSpan(goSpans, ":=", pg.Tokens.Operator) || !hasSpan(goSpans, "&&", pg.Tokens.Operator) {
		t.Fatalf("go symbolic operators not highlighted: %+v", goSpans)
	}

	// TypeScript: @Decorator, regex literal with // inside, arrow =>, generics.
	tsSrc := "@Injectable()\nexport const matchUrl = (s: string): Promise<boolean> => /^https?:\\/\\/arcmd\\.dev/i.test(s ?? undefined);"
	tsSpans := CodeSpansFor("ts", tsSrc, pg)
	if concat(tsSpans) != tsSrc {
		t.Fatal("ts spans altered text")
	}
	if !hasSpan(tsSpans, "@Injectable", pg.Tokens.Decorator) {
		t.Fatalf("ts decorator missed: %+v", tsSpans)
	}
	if !hasSpan(tsSpans, "/^https?:\\/\\/arcmd\\.dev/i", pg.Tokens.String) {
		t.Fatalf("ts regex literal with slashes misclassified: %+v", tsSpans)
	}
	if !hasSpan(tsSpans, "undefined", pg.Tokens.Constant) || !hasSpan(tsSpans, "Promise", pg.Tokens.Type) || !hasSpan(tsSpans, "=>", pg.Tokens.Operator) {
		t.Fatalf("ts constant/type/operator missed: %+v", tsSpans)
	}

	// Python: @decorator, f-string prefix, self/None/True constants.
	pySrc := "@dataclass\ndef load(self, path: str) -> bool:\n    msg = f\"path={path}\"\n    return True if path is not None else False\n"
	pySpans := CodeSpansFor("py", pySrc, pg)
	if concat(pySpans) != pySrc {
		t.Fatal("python spans altered text")
	}
	if !hasSpan(pySpans, "@dataclass", pg.Tokens.Decorator) || !hasSpan(pySpans, "load", pg.Tokens.Function) || !hasSpan(pySpans, "self", pg.Tokens.Constant) || !hasSpan(pySpans, "None", pg.Tokens.Constant) {
		t.Fatalf("python tokens incorrect: %+v", pySpans)
	}

	// CSS: .card selector, property Type, #1f2023 hex Number, !important Decorator.
	cssSrc := ".card {\n  color: #1f2023 !important;\n  /* comment */\n}"
	cssSpans := CodeSpansFor("css", cssSrc, pg)
	if concat(cssSpans) != cssSrc {
		t.Fatal("css spans altered text")
	}
	if !hasSpan(cssSpans, ".card", pg.Tokens.Function) {
		t.Fatalf("css class selector not highlighted: %+v", cssSpans)
	}
	if !hasSpan(cssSpans, "#1f2023", pg.Tokens.Number) {
		t.Fatalf("css hex color not highlighted as number: %+v", cssSpans)
	}
	if !hasSpan(cssSpans, "color", pg.Tokens.Type) || !hasSpan(cssSpans, "!important", pg.Tokens.Decorator) {
		t.Fatalf("css property/important not highlighted: %+v", cssSpans)
	}

	// JSON & YAML: keys MUST stay pg.Tokens.Type; booleans/null use Constant.
	jsonSrc := "{\n  \"name\": \"ArcMD\",\n  \"count\": 42,\n  \"ok\": true\n}"
	jsonSpans := CodeSpansFor("json", jsonSrc, pg)
	if concat(jsonSpans) != jsonSrc {
		t.Fatal("json spans altered text")
	}
	if !hasSpan(jsonSpans, "\"name\"", pg.Tokens.Type) || !hasSpan(jsonSpans, "\"ArcMD\"", pg.Tokens.String) || !hasSpan(jsonSpans, "true", pg.Tokens.Constant) {
		t.Fatalf("json spans incorrect: %+v", jsonSpans)
	}

	// HTML: tag Type, attribute Decorator, value String, comment Comment.
	htmlSrc := "a<0<!-- header -->\n<<div class=\"ray-card\" data-open='true'>1 < 2</div><"
	htmlSpans := CodeSpansFor("html", htmlSrc, pg)
	if concat(htmlSpans) != htmlSrc {
		t.Fatal("html spans altered text")
	}
	if !hasSpan(htmlSpans, "a<0", pg.CodeText) || !hasSpan(htmlSpans, "1 < 2", pg.CodeText) || !hasSpan(htmlSpans, "<!-- header -->", pg.Tokens.Comment) {
		t.Fatalf("html text or comment incorrectly highlighted: %+v", htmlSpans)
	}
	if !hasSpan(htmlSpans, "div", pg.Tokens.Type) || !hasSpan(htmlSpans, "class", pg.Tokens.Decorator) || !hasSpan(htmlSpans, "\"ray-card\"", pg.Tokens.String) {
		t.Fatalf("html spans incorrect: %+v", htmlSpans)
	}

	// SQL & newly supported languages (Zig, Lua, GraphQL, Protobuf, Terraform).
	sqlSrc := "-- list notes\nselect id, title from notes where active = true;"
	sqlSpans := CodeSpansFor("sql", sqlSrc, pg)
	if concat(sqlSpans) != sqlSrc || !hasSpan(sqlSpans, "-- list notes", pg.Tokens.Comment) || !hasSpan(sqlSpans, "select", pg.Tokens.Keyword) || !hasSpan(sqlSpans, "true", pg.Tokens.Constant) {
		t.Fatalf("sql spans incorrect: %+v", sqlSpans)
	}
	for _, tc := range []struct{ lang, src string }{
		{"zig", "const std = @import(\"std\");\npub fn main() !void {}"},
		{"lua", "--[[\nblock\n]]\nlocal function greet() return nil end"},
		{"graphql", "query GetDoc($id: ID!) @cached { doc(id: $id) { title } }"},
		{"proto", "syntax = \"proto3\";\nmessage Note { repeated string tags = 1; }"},
		{"hcl", "resource \"aws_s3_bucket\" \"docs\" {\n  bucket = \"arcmd\"\n  versioning = true\n}"},
	} {
		sp := CodeSpansFor(tc.lang, tc.src, pg)
		if concat(sp) != tc.src {
			t.Fatalf("%s altered text", tc.lang)
		}
	}

	// Zero-value fallback for legacy 6-field CodeTokens callers.
	legacyPg := Page{
		CodeText: s.RGB(10, 10, 10),
		Tokens: CodeTokens{
			Comment:  s.RGB(1, 0, 0),
			Keyword:  s.RGB(2, 0, 0),
			String:   s.RGB(3, 0, 0),
			Number:   s.RGB(4, 0, 0),
			Type:     s.RGB(5, 0, 0),
			Function: s.RGB(6, 0, 0),
		},
	}
	legacySpans := CodeSpansFor("rust", "#[inline]\nfn f() -> bool { true }", legacyPg)
	for _, sp := range legacySpans {
		if s.Resolve(sp.Style).TextColor() == (s.Color{}) {
			t.Fatalf("zero-alpha fallback color emitted for legacy CodeTokens: %+v", legacySpans)
		}
	}
	if !hasSpan(legacySpans, "#[inline]", legacyPg.Tokens.Keyword) || !hasSpan(legacySpans, "true", legacyPg.Tokens.Number) {
		t.Fatalf("legacy CodeTokens fallback mapping unexpected: %+v", legacySpans)
	}

	// Plain text: no false-positive keyword coloring.
	plainSrc := "return value if true # not comment"
	plainSpans := codeSpansFor("b5", "", plainSrc, pg, nil)
	if len(plainSpans) != 1 || plainSpans[0].Text != plainSrc || s.Resolve(plainSpans[0].Style).TextColor() != pg.CodeText {
		t.Fatalf("plain text unexpectedly colored: %+v", plainSpans)
	}

	// Canonical language labels.
	for in, want := range map[string]string{
		"":       "Plain Text",
		"  ":     "Plain Text",
		"golang": "Go",
		"py":     "Python",
		"ts":     "TypeScript",
		"rs":     "Rust",
		"yml":    "YAML",
	} {
		if got := CodeLanguageLabel(in); got != want {
			t.Fatalf("CodeLanguageLabel(%q) = %q, want %q", in, got, want)
		}
	}

	// Over 64 KB code block must still be highlighted (64 KB limit removed), and incremental cache must match full lexing.
	big := strings.Repeat("func step(x int) int { return x + 1 }\n", 2600) // ~98 KB
	if len(big) <= 64<<10 {
		t.Fatalf("fixture too small: %d", len(big))
	}
	cache := map[string]*codeLexCache{}
	bigSpans := codeSpansFor("big", "go", big, pg, cache)
	if concat(bigSpans) != big {
		t.Fatal("large go spans altered text")
	}
	if !hasSpan(bigSpans, "return", pg.Tokens.Keyword) {
		t.Fatal("large code block > 64KB lost syntax highlighting")
	}
	edited := strings.Replace(big, "return x + 1", "return x + 2", 1)
	incSpans := codeSpansFor("big", "go", edited, pg, cache)
	freshSpans := codeSpansFor("big", "go", edited, pg, nil)
	if len(incSpans) != len(freshSpans) || concat(incSpans) != edited {
		t.Fatalf("incremental lexing diverged: inc=%d fresh=%d", len(incSpans), len(freshSpans))
	}
	for i := range incSpans {
		if incSpans[i].Text != freshSpans[i].Text || !reflect.DeepEqual(s.Resolve(incSpans[i].Style), s.Resolve(freshSpans[i].Style)) {
			t.Fatalf("incremental span %d differs: %+v vs %+v", i, incSpans[i], freshSpans[i])
		}
	}
}

func TestHighlightDarkThemeContrastTokens(t *testing.T) {
	pg := pageOf(Page{}, ui.DarkTheme())
	src := "package demo\nfunc Run() { return }"
	spans := CodeSpansFor("go", src, pg)
	if len(spans) < 3 {
		t.Fatalf("expected multiple highlighted spans in dark theme, got %+v", spans)
	}
	for _, sp := range spans {
		if s.Resolve(sp.Style).TextColor().A == 0 {
			t.Fatalf("transparent span color in dark theme: %+v", sp)
		}
	}
}

func TestCodeWrapToggleAndHorizontalScroll(t *testing.T) {
	longLine := "value := \"" + strings.Repeat("abcdefghij", 16) + "\""
	e, tt := newTester("```go\n" + longLine + "\n```")
	tt.Frame()

	b := e.Doc.Blocks[0]
	wrappedH := e.rows[0].rect.H
	if e.isCodeNoWrap(b) {
		t.Fatal("expected code wrap enabled by default")
	}

	e.ToggleCodeWrap(b.ID)
	tt.Frame()
	if !e.isCodeNoWrap(b) {
		t.Fatal("expected code wrap disabled after toggle")
	}
	unwrappedH := e.rows[0].rect.H
	if unwrappedH >= wrappedH {
		t.Fatalf("expected unwrapped height (%v) < wrapped height (%v)", unwrappedH, wrappedH)
	}
	_, _, availW, contentW, _, _ := e.codeScrollFor(e.rows[0])
	if contentW <= availW {
		t.Fatalf("expected unwrapped code contentW (%v) > availW (%v)", contentW, availW)
	}

	// Wheel horizontal scroll inside the unwrapped code block.
	bounds, _ := tt.Find("文档")
	r := e.rows[0].rect

	if !e.handleCodeScrollInput(canvasinput.Event{Kind: canvasinput.Scroll, X: r.X + 80, Y: r.Y + 48, DX: 120}) {
		t.Fatal("expected horizontal scroll event inside unwrapped code block to be handled")
	}
	tt.Frame()
	if e.codeScrollX[b.ID] <= 0 {
		t.Fatalf("expected codeScrollX > 0, got %v", e.codeScrollX[b.ID])
	}
	_ = bounds

	// Read-only mode still allows toggling code wrap.
	e.SetReadOnly(true)
	tt.Frame()
	e.ToggleCodeWrap(b.ID)
	tt.Frame()
	if e.isCodeNoWrap(b) {
		t.Fatal("expected code wrap toggle back to wrapped in ReadOnly")
	}
}

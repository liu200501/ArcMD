package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/acp"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func TestQAMarkdownMathAndSetextProtection(t *testing.T) {
	// Exact pattern from user report: opening $$ with inline expression followed
	// by standalone "=" line must parse as qaMathBlock, never a Setext heading.
	src := "### 第一轮：填空记忆\n\n" +
		"$$ P{T=k}\n=\n\\frac{\\lambda^{\\square}}{\\square!} e^{-\\square} $$\n\n" +
		"假设 $T\\sim P(\\lambda)$ 且 $x_1 + x_2 = 1$。\n\n" +
		"```markdown\n$$ A\n=\nB $$\n```"

	var v qaTurnView
	v.parse(src, false)

	var mathBlocks, headings, codeBlocks []qaBlock
	var inlineMath []string
	var sawItalic bool
	for _, b := range v.blocks {
		switch b.kind {
		case qaMathBlock:
			mathBlocks = append(mathBlocks, b)
		case qaHeading:
			headings = append(headings, b)
		case qaCodeBlock:
			codeBlocks = append(codeBlocks, b)
		}
		for _, r := range b.runs {
			if r.math != "" {
				inlineMath = append(inlineMath, r.math)
			}
			if r.italic {
				sawItalic = true
			}
		}
	}

	if len(headings) != 1 || headings[0].text != "第一轮：填空记忆" {
		t.Fatalf("unexpected headings (possible Setext corruption): %+v", headings)
	}
	if len(mathBlocks) != 1 {
		t.Fatalf("expected 1 math block, got %d: %+v", len(mathBlocks), v.blocks)
	}
	if !strings.Contains(mathBlocks[0].text, "=") || !strings.Contains(mathBlocks[0].text, `\frac`) {
		t.Fatalf("math block lost content: %q", mathBlocks[0].text)
	}
	if len(inlineMath) != 2 || inlineMath[0] != `T\sim P(\lambda)` || inlineMath[1] != `x_1 + x_2 = 1` {
		t.Fatalf("unexpected inline math runs: %#v", inlineMath)
	}
	if sawItalic {
		t.Fatalf("underscores inside inline math were parsed as emphasis")
	}
	if len(codeBlocks) != 1 || !strings.Contains(codeBlocks[0].text, "$$ A\n=\nB $$") {
		t.Fatalf("code fence math was altered: %+v", codeBlocks)
	}
}

func TestQAMarkdownStreamingMathHealing(t *testing.T) {
	var v qaTurnView
	v.parse("$$ P{T=k}\n=\n\\frac{a}{b}", true)
	if len(v.blocks) != 1 || v.blocks[0].kind != qaMathBlock || !v.blocks[0].open {
		t.Fatalf("streaming unclosed display math should stay qaMathBlock(open=true), got %+v", v.blocks)
	}
	v.parse("$$ P{T=k}\n=\n\\frac{a}{b} $$", false)
	if len(v.blocks) != 1 || v.blocks[0].kind != qaMathBlock || v.blocks[0].open {
		t.Fatalf("closed display math should become qaMathBlock(open=false), got %+v", v.blocks)
	}
}

func TestQAMarkdownAlertsDetailsAndHTML(t *testing.T) {
	src := strings.Join([]string{
		"<!-- hidden comment -->",
		"",
		"> [!NOTE]",
		"> 注意事项内容",
		"",
		"> [!WARNING]",
		"> 警告信息",
		"",
		"<details>",
		"<summary>点击查看答案</summary>",
		"",
		"答案是 $x = 42$。",
		"",
		"</details>",
		"",
		"<details open><summary>默认展开</summary>内部文本</details>",
		"",
		"| 项目 | 说明 |",
		"| --- | --- |",
		"| 快捷键 | 按 <kbd>Ctrl</kbd>+<kbd>K</kbd><br/>第二行 |",
		"",
		"上标 H<sup>2</sup>O 与 下标 x<sub>i</sub> 与 <mark>重点</mark> 与 <u>下划线</u>。",
	}, "\n")

	var v qaTurnView
	v.parse(src, false)

	var alerts []parser.Alert
	var details []qaBlock
	var hasCodeBlock bool
	var tableHasNewline bool
	var hasKbd, hasSup, hasSub, hasMark, hasUnderline bool

	for _, b := range v.blocks {
		switch b.kind {
		case qaCodeBlock:
			hasCodeBlock = true
		case qaAlert:
			alerts = append(alerts, b.alert)
		case qaDetails:
			details = append(details, b)
		case qaTableRow:
			for _, cell := range b.cells {
				for _, r := range cell.runs {
					if strings.Contains(r.text, "\n") {
						tableHasNewline = true
					}
					if r.kbd {
						hasKbd = true
					}
				}
			}
		}
		for _, r := range b.runs {
			if r.sup {
				hasSup = true
			}
			if r.sub {
				hasSub = true
			}
			if r.mark {
				hasMark = true
			}
			if r.underline {
				hasUnderline = true
			}
		}
	}

	if hasCodeBlock {
		t.Fatalf("HTML comments or details blocks should not degrade into code blocks: %+v", v.blocks)
	}
	if len(alerts) != 2 || alerts[0] != parser.AlertNote || alerts[1] != parser.AlertWarning {
		t.Fatalf("expected Note and Warning alerts, got %+v", alerts)
	}
	if len(details) != 2 || details[0].summary != "点击查看答案" || details[0].detailsOpen || details[1].summary != "默认展开" || !details[1].detailsOpen {
		t.Fatalf("unexpected details blocks: %+v", details)
	}
	if len(details[0].children) == 0 {
		t.Fatalf("expected parsed child blocks inside details")
	}
	if !tableHasNewline || !hasKbd {
		t.Fatalf("expected <br/> newline (%v) and <kbd> (%v) inside table cell", tableHasNewline, hasKbd)
	}
	if !hasSup || !hasSub || !hasMark || !hasUnderline {
		t.Fatalf("expected inline HTML styles sup=%v sub=%v mark=%v u=%v", hasSup, hasSub, hasMark, hasUnderline)
	}
}

func TestQAMarkdownNestedQuotesAndListIndent(t *testing.T) {
	src := "> 1. 引用中的有序项\n>\n>    引用中的续段\n\n- 外层项\n\n  列表续段\n\n  ```go\n  x := 1\n  ```"
	var v qaTurnView
	v.parse(src, false)

	var quotedList, listCont, indentedCode bool
	for _, b := range v.blocks {
		if b.kind == qaListItem && b.quoteDepth > 0 {
			quotedList = true
		}
		if b.kind == qaParagraph && b.indent > 0 && b.listCont {
			listCont = true
		}
		if b.kind == qaCodeBlock && b.indent > 0 {
			indentedCode = true
		}
	}
	if !quotedList || !listCont || !indentedCode {
		t.Fatalf("expected quotedList=%v listCont=%v indentedCode=%v; blocks=%+v", quotedList, listCont, indentedCode, v.blocks)
	}
}

func TestQAMarkdownWideTableAndFootnotes(t *testing.T) {
	src := "| C1 | C2 | C3 | C4 | C5 |\n" +
		"| --- | --- | --- | --- | --- |\n" +
		"| a | b | c | d | e |\n\n" +
		"正文引用脚注[^1]。\n\n" +
		"[^1]: 这是脚注说明。"

	var v qaTurnView
	v.parse(src, false)

	var wideTables, footDefs int
	var hasFootRef bool
	for _, b := range v.blocks {
		if b.kind == qaWideTable {
			wideTables++
			if len(b.children) != 2 {
				t.Fatalf("expected 2 rows inside wide table, got %d", len(b.children))
			}
		}
		if b.kind == qaFootnoteDef {
			footDefs++
		}
		for _, r := range b.runs {
			if r.footnote == "1" {
				hasFootRef = true
			}
		}
	}
	if wideTables != 1 || footDefs != 1 || !hasFootRef {
		t.Fatalf("expected wideTables=1 footDefs=1 hasFootRef=true; got %d %d %v", wideTables, footDefs, hasFootRef)
	}
}

func TestQAMarkdownInternalLinksWikiAndRenderSmoke(t *testing.T) {
	a, tt := newTestApp(t)
	spaceID := a.state.ActiveSpace().ID

	subDir := filepath.Join(root(a), "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "target.md"), []byte("# 目标文档\n\n内容\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root(a), "泊松分布.md"), []byte("# 泊松分布\n\n公式笔记\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var pngBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.Set(0, 0, color.RGBA{R: 80, G: 140, B: 220, A: 255})
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root(a), "chart.png"), pngBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()

	s := a.qaSession(spaceID)
	s.turns = []*qaTurn{{
		question: "测试渲染",
		narratives: []qaNarrative{
			{text: "先读取 `target.md` 和公式 $a+b$", stepIndex: 0},
		},
		answer: "$$ P{T=k}\n=\n\\frac{\\lambda^k}{k!} e^{-\\lambda} $$\n\n" +
			"参考 [相对目标](sub/target.md) 与 [[泊松分布|泊松笔记]]。\n\n" +
			"![示意](chart.png)\n\n" +
			"> [!TIP]\n> 提示内容\n\n" +
			"<details><summary>展开答案</summary>\n\n隐藏内容\n\n</details>\n\n" +
			"| A | B | C | D | E |\n| - | - | - | - | - |\n| 1 | 2 | 3 | 4 | 5 |",
	}}

	a.toggleQA()
	tt.Frame()
	tt.Advance(slide)
	tt.Frame()

	// Relative link and wikilink resolve cleanly; path traversal and dangerous schemes fail safely.
	if !a.openQALink(spaceID, "sub/target.md#L1") {
		t.Fatal("expected relative space link to open")
	}
	if a.doc == nil || a.doc.rel != "sub/target.md" {
		t.Fatalf("expected sub/target.md open, got %v", a.doc)
	}
	if !a.openQAWikiLink(spaceID, "泊松分布") {
		t.Fatal("expected wikilink to open")
	}
	if a.doc == nil || a.doc.rel != "泊松分布.md" {
		t.Fatalf("expected 泊松分布.md open, got %v", a.doc)
	}
	if a.openQALink(spaceID, "../../outside.md") {
		t.Fatal("path traversal link must be rejected")
	}
	if a.openQALink(spaceID, "javascript:alert(1)") {
		t.Fatal("javascript link must be rejected")
	}
	if _, ok := a.qaResolveSpaceImage(spaceID, "chart.png"); !ok {
		t.Fatal("expected local space image to resolve")
	}
	if _, ok := a.qaResolveSpaceImage(spaceID, "../../secret.png"); ok {
		t.Fatal("path traversal image must be rejected")
	}

	// Click details toggle in UI and ensure it expands without panic.
	if err := tt.Click("展开答案"); err != nil {
		t.Fatalf("clicking details summary failed: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("隐藏内容"); !ok {
		t.Fatal("expected details child content to appear after click")
	}

	// Verify narrative inline parser handles code + math.
	narRuns := qaParseInlineRuns("先读取 `target.md` 和公式 $a+b$")
	var sawCode, sawMath bool
	for _, r := range narRuns {
		if r.code && r.text == "target.md" {
			sawCode = true
		}
		if r.math == "a+b" {
			sawMath = true
		}
	}
	if !sawCode || !sawMath {
		t.Fatalf("expected narrative inline runs to parse code and math, got %+v", narRuns)
	}
}

func TestQAMarkdownUnicodeAndNestedDetails(t *testing.T) {
	// 'Ⱥ' (U+023A, 2 UTF-8 bytes) lowercases to 'ⱥ' (U+2C65, 3 UTF-8 bytes).
	// ASCII-only tag scanning must never slice out of bounds or corrupt content.
	src := "<DETAILS open><SUMMARY>ȺȺȺȺ标题</SUMMARY>正文内容</DETAILS>" +
		"<details><summary>第二块</summary>第二内容</details>"
	var v qaTurnView
	v.parse(src, false)

	var details []qaBlock
	for _, b := range v.blocks {
		if b.kind == qaDetails {
			details = append(details, b)
		}
	}
	if len(details) != 2 {
		t.Fatalf("expected 2 consecutive details blocks, got %d: %+v", len(details), v.blocks)
	}
	if details[0].summary != "ȺȺȺȺ标题" || !details[0].detailsOpen || details[0].text != "正文内容" {
		t.Fatalf("unicode details corrupted: %+v", details[0])
	}
	if details[1].summary != "第二块" || details[1].text != "第二内容" {
		t.Fatalf("second details corrupted: %+v", details[1])
	}

	// Nested <details> must not close early on the inner </details>.
	nested := "<details>\n<summary>外层</summary>\n\n<details><summary>内层</summary>内层内容</details>\n\n外层尾部\n\n</details>\n\n外部段落"
	var v2 qaTurnView
	v2.parse(nested, false)
	if len(v2.blocks) < 2 || v2.blocks[0].kind != qaDetails {
		t.Fatalf("expected outer details + trailing paragraph, got %+v", v2.blocks)
	}
	if !strings.Contains(v2.blocks[0].text, "外层尾部") {
		t.Fatalf("outer details truncated before inner close: %q", v2.blocks[0].text)
	}
	var sawInnerDetails bool
	for _, ch := range v2.blocks[0].children {
		if ch.kind == qaDetails && ch.summary == "内层" {
			sawInnerDetails = true
		}
	}
	if !sawInnerDetails {
		t.Fatalf("expected nested inner details child, got %+v", v2.blocks[0].children)
	}

	// Outer details without <summary> must NOT steal inner <summary> or drop outer prose.
	noOuterSum := "<details>外层正文<details><summary>内层标题</summary>内层正文</details>外层结尾</details>"
	var v3 qaTurnView
	v3.parse(noOuterSum, false)
	if len(v3.blocks) != 1 || v3.blocks[0].kind != qaDetails {
		t.Fatalf("expected 1 outer details block, got %+v", v3.blocks)
	}
	if v3.blocks[0].summary != "" {
		t.Fatalf("outer details stole inner summary: %q", v3.blocks[0].summary)
	}
	if !strings.Contains(v3.blocks[0].text, "外层正文") || !strings.Contains(v3.blocks[0].text, "外层结尾") {
		t.Fatalf("outer prose lost: %q", v3.blocks[0].text)
	}
}

func TestQAMarkdownCitationsExcludeCodeAndMath(t *testing.T) {
	src := "示例 `code [fake1.md#L1]` 与公式 $[fake2.md#L2]$。\n\n" +
		"```md\n[fake3.md#L3]\n```\n\n" +
		"真实引用见 [real.md#L4]。"
	var v qaTurnView
	v.parse(src, false)
	if len(v.refs) != 1 || v.refs[0].cite.Path != "real.md" || v.refs[0].n != 1 {
		t.Fatalf("expected only real.md#L4 as citation #1, got %+v", v.refs)
	}
}

func TestQAMarkdownImageRefreshesInMountedAnswer(t *testing.T) {
	a, tt := newTestApp(t)
	id := a.state.ActiveSpace().ID
	writeImage := func(dir string, h int) {
		t.Helper()
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 120, h))); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root(a), dir, "chart.png"), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root(a), "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root(a), "sub", "note.md"), []byte("# Note"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeImage("", 64)
	writeImage("sub", 92)
	a.refreshTree()
	a.qaSession(id).turns = []*qaTurn{{question: "Q", answer: "![Local chart](chart.png)"}}
	a.toggleQA()
	settle(tt)
	waitHeight := func(want float32) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for {
			tt.Frame()
			r, found := tt.Find("Local chart")
			if found && r.H == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("image found=%v, bounds=%+v, want height %v", found, r, want)
			}
			runtime.Gosched()
		}
	}
	waitHeight(64)
	a.open("sub/note.md")
	waitHeight(92)
	writeImage("sub", 108)
	a.invalidateResolvedImages()
	a.modelChanged()
	waitHeight(108)
}

func TestQAMarkdownExternalLinksUseRegisteredFilesOnly(t *testing.T) {
	a, _ := newTestApp(t)
	sp, err := a.externalSpace()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"metadata.md", "metadata.png"} {
		if err := os.WriteFile(filepath.Join(sp.Root, name), []byte("private"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := a.qaResolveSpaceImage(sp.ID, "metadata.png"); ok {
		t.Fatal("external metadata directory was used as an image root")
	}
	if _, _, ok := a.qaResolveSpaceFile(sp.ID, "metadata.md", true); ok {
		t.Fatal("unregistered external document resolved")
	}
	full := filepath.Join(t.TempDir(), "registered.md")
	if err := os.WriteFile(full, []byte("# Registered"), 0o600); err != nil {
		t.Fatal(err)
	}
	name := sp.AddExternal(full)
	if _, got, ok := a.qaResolveSpaceFile(sp.ID, name, true); !ok || got != full {
		t.Fatalf("registered external file resolved to %q, want %q", got, full)
	}
}

func TestQAMarkdownRelativePrioritySpaceIsolationAndSymlinkEscape(t *testing.T) {
	a, _ := newTestApp(t)
	spaceID := a.state.ActiveSpace().ID

	// Create root note.md, folder/current.md, folder/note.md, and assets/pic.png.
	if err := os.WriteFile(filepath.Join(root(a), "note.md"), []byte("# 根目录笔记\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	folderDir := filepath.Join(root(a), "folder")
	assetsDir := filepath.Join(root(a), "assets")
	if err := os.MkdirAll(folderDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folderDir, "current.md"), []byte("# 当前文档\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folderDir, "note.md"), []byte("# 同目录笔记\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var pngBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	_ = png.Encode(&pngBuf, img)
	if err := os.WriteFile(filepath.Join(assetsDir, "pic.png"), pngBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root(a), "pic.md"), []byte("# Unrelated"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Create a second space with a doc that does not exist in spaceID.
	otherRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(otherRoot, "OnlyInOther.md"), []byte("# Other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.state.Add("OtherSpace", otherRoot)
	a.refreshTree()

	// Open folder/current.md so relative paths resolve against folder/ first.
	a.open("folder/current.md")
	if !a.openQALink(spaceID, "./note.md") {
		t.Fatal("expected ./note.md to open")
	}
	if a.doc == nil || a.doc.rel != "folder/note.md" {
		t.Fatalf("expected ./note.md to prefer folder/note.md over root note.md, got %v", a.doc)
	}

	// Re-open folder/current.md and verify ../assets/pic.png resolves cleanly inside space.
	a.open("folder/current.md")
	if _, ok := a.qaResolveSpaceImage(spaceID, "../assets/pic.png"); !ok {
		t.Fatal("expected ../assets/pic.png from folder/current.md to resolve inside space")
	}
	if a.openQALink(spaceID, "/assets/pic.png") || a.doc.rel != "folder/current.md" {
		t.Fatal("an image attachment must not open as an editable document")
	}
	if cands := a.qaSpaceCandidateRels(spaceID, "bad%00path.png"); len(cands) != 0 {
		t.Fatalf("image cache separator accepted in a path: %q", cands)
	}

	// Relative Markdown link must NOT fall back to a document in another space.
	if a.openQALink(spaceID, "OnlyInOther.md") {
		t.Fatal("relative markdown link must not jump across spaces")
	}

	// Symlink pointing outside space root must be rejected by vault.Resolve.
	outsideDir := t.TempDir()
	outsideImg := filepath.Join(outsideDir, "secret.png")
	if err := os.WriteFile(outsideImg, pngBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(root(a), "escape.png")
	if err := os.Symlink(outsideImg, linkPath); err == nil {
		if _, ok := a.qaResolveSpaceImage(spaceID, "escape.png"); ok {
			t.Fatal("symlink escaping space root must be rejected")
		}
	}

	// Protocol-relative URLs, non-web schemes, and drive prefixes must be blocked.
	for _, blocked := range []string{"//cdn.example.com/pic.png", "about:blank", "obsidian://open?vault=x", "C:/secret.md"} {
		if !qaBlockedLinkScheme(blocked) {
			t.Fatalf("expected %q to be blocked", blocked)
		}
		if cands := a.qaSpaceCandidateRels(spaceID, blocked); len(cands) != 0 {
			t.Fatalf("blocked target %q produced candidates %q", blocked, cands)
		}
	}
}

func TestQAMarkdownNestedFadeReuseContainerCitationsAndEdgeCases(t *testing.T) {
	// 1. Wide table parent and rows keep distinct, reusable *qaFade pointers across appends.
	src1 := "| C1 | C2 | C3 | C4 | C5 |\n| - | - | - | - | - |\n| 1 | 2 | 3 | 4 | 5 |"
	src2 := src1 + "\n| 6 | 7 | 8 | 9 | 10 |"
	var v qaTurnView
	v.parse(src1, true)
	if len(v.blocks) != 1 || v.blocks[0].kind != qaWideTable || len(v.blocks[0].children) != 2 {
		t.Fatalf("unexpected wide table: %+v", v.blocks)
	}
	parentFade := v.blocks[0].fade
	row0Fade := v.blocks[0].children[0].fade
	row1Fade := v.blocks[0].children[1].fade
	if parentFade == row0Fade {
		t.Fatal("wide table parent and first row must not share the same *qaFade")
	}
	v.parse(src2, true)
	if v.blocks[0].fade != parentFade || v.blocks[0].children[0].fade != row0Fade || v.blocks[0].children[1].fade != row1Fade {
		t.Fatal("wide table parent and existing row fades must be reused across streaming appends")
	}

	// 2. Container block propagates shifted partBase when an earlier citation appears.
	var vc qaTurnView
	vc.parse("前文\n\n> [!NOTE]\n> 见 [b.md#L2]", true)
	if len(vc.blocks) != 2 || vc.blocks[1].kind != qaAlert || vc.blocks[1].partBase != 1 {
		t.Fatalf("expected alert partBase=1, got %+v", vc.blocks)
	}
	vc.parse("前文 [a.md#L1]\n\n> [!NOTE]\n> 见 [b.md#L2]", false)
	if len(vc.blocks) != 2 || vc.blocks[1].kind != qaAlert || vc.blocks[1].partBase != 2 {
		t.Fatalf("expected alert partBase to shift to 2, got %+v", vc.blocks)
	}

	// 3. HTML comments sandwiching <details> must not be dropped, and quoted "open" attr must not open it.
	htmlSrc := "<!-- c1 -->\n<details class=\"not open\"><summary>标题</summary>正文</details>\n<!-- c2 -->"
	var vh qaTurnView
	vh.parse(htmlSrc, false)
	if len(vh.blocks) != 1 || vh.blocks[0].kind != qaDetails || vh.blocks[0].detailsOpen || vh.blocks[0].summary != "标题" {
		t.Fatalf("unexpected details parse for commented/quoted attrs: %+v", vh.blocks)
	}

	// 4. Unclosed $$ inside a blockquote must not swallow a following outside paragraph's $$.
	quoteMath := "> $$ x = 1\n> + 2\n\n外部公式 $$y = 3$$ 正常。"
	var vq qaTurnView
	vq.parse(quoteMath, false)
	var sawOutsideInlineMath bool
	for _, b := range vq.blocks {
		for _, r := range b.runs {
			if r.math == "y = 3" {
				sawOutsideInlineMath = true
			}
		}
	}
	if !sawOutsideInlineMath {
		t.Fatalf("unclosed quoted math leaked across quote boundary: %+v", vq.blocks)
	}

	// 5. Image cache must never let a stale lower-generation entry overwrite a newer generation.
	key := "test-gen-guard\x00pic.png"
	t1 := time.Now()
	t2 := t1.Add(time.Second)
	qaImageStoreCached(key, qaImageCacheEntry{generation: 2, absPath: "new.png", ok: true, checkedAt: t1})
	qaImageStoreCached(key, qaImageCacheEntry{generation: 1, absPath: "old.png", ok: true, checkedAt: t2})
	got, ok := qaImageLookupCached(key)
	if !ok || got.generation != 2 || got.absPath != "new.png" {
		t.Fatalf("stale lower-generation entry overwrote newer cache entry: %+v", got)
	}
	qaImageCacheMu.Lock()
	delete(qaImageCache, key)
	for i := 0; i < len(qaImageLRU); i++ {
		if qaImageLRU[i] == key {
			qaImageLRU = append(qaImageLRU[:i], qaImageLRU[i+1:]...)
			break
		}
	}
	qaImageCacheMu.Unlock()
}

func TestQAMarkdownPreservesOriginalMathOffsetsAndNestedCitations(t *testing.T) {
	const src = "$$ x\n=\ny $$\n\n> [!NOTE]\n> 见 [one.md#L1]\n\n普通引用 [two.md#L2]"
	var turn qaTurn
	for _, streaming := range []bool{true, false} {
		turn.view.parse(src, streaming)
		blocks := turn.view.blocks
		if len(blocks) != 3 || blocks[0].kind != qaMathBlock || !strings.Contains(blocks[0].text, "=") || blocks[1].kind != qaAlert {
			t.Fatalf("incorrect formula or alert: %+v", blocks)
		}
		for _, b := range blocks {
			if got := src[b.start:b.end]; got != b.raw {
				t.Fatalf("source offset changed: got %q, want %q", got, b.raw)
			}
		}
		s := &qaSession{}
		turn.hoverSource = 1
		if !s.isClaimLit(&turn, 1) || s.isClaimLit(&turn, 2) {
			t.Fatal("nested alert citation did not track the selected source")
		}
		turn.hoverSource = 2
		if s.isClaimLit(&turn, 1) || !s.isClaimLit(&turn, 2) {
			t.Fatal("citation after alert is out of order")
		}
	}
}

func TestQAMarkdownRichSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render assistant math and wide tables")
	for _, name := range []string{"light", "narrow-dark"} {
		a, tt := newTestApp(t)
		tt.Resize(1020, 800)
		if name == "narrow-dark" {
			tt.SetDark(true)
			a.setQAPrefsWidth(qaMinWidth)
			a.prefs.AssistantFontSize = 17
		}
		id := a.state.ActiveSpace().ID
		a.qaSession(id).turns = []*qaTurn{{
			question: "怎样计算泊松分布的概率？",
			answer:   "当平均发生次数为 $\\lambda$ 时，恰好发生 $k$ 次的概率为\n\n$$ P(X=k)\n=\n\\frac{\\lambda^k}{k!} e^{-\\lambda} $$\n\n> [!TIP]\n> 取 $k=0$ 时，结果为 $e^{-\\lambda}$。\n\n| 次数 | 概率 | 累计概率 | 备注 |\n|---|---|---|---|\n| 0 | 0.135 | 0.135 | 未发生 |\n| 1 | 0.271 | 0.406 | 发生一次 |",
		}}
		a.toggleQA()
		settle(tt)
		savePNG(t, filepath.Join(dir, "qa-formula-"+name+".png"), tt)
	}
}

func TestQAMarkdownWideTableScrollsInNarrowSidebar(t *testing.T) {
	a, tt := newTestApp(t)
	a.setQAPrefsWidth(qaMinWidth)
	s := a.qaSession(a.state.ActiveSpace().ID)
	s.turns = []*qaTurn{{question: "表格", answer: "| FirstCol | SecondCol | ThirdCol | LastCol |\n|---|---|---|---|\n| 11 | 22 | 33 | 44 |"}}
	a.toggleQA()
	settle(tt)
	first := qaTextBounds(t, tt, "FirstCol")
	tt.Scroll(first.Center(), 600, 0)
	settle(tt)
	last := qaTextBounds(t, tt, "LastCol")
	panel := qaTextBounds(t, tt, "助手对话")
	if last.X < panel.X || last.X+last.W > panel.X+panel.W+1 {
		t.Fatalf("last column is outside the visible panel after scrolling: %v, panel %v", last, panel)
	}
	tt.Scroll(last.Center(), -600, 0)
	settle(tt)
	if got := qaTextBounds(t, tt, "FirstCol"); got.X != first.X {
		t.Fatalf("first column moved from %v to %v", first, got)
	}
}

// Windows has to be told the font of 1️⃣ where text is not regular. Else it draws
// the digit and puts a box over it.
func TestQAKeycapEmojiAreWhole(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows needs the font named")
	}
	const keycap = "1\ufe0f\u20e3"
	a, tt := newTestApp(t)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.SetScale(2)
	tt.Resize(1100, 1000)
	a.qaSession(a.state.ActiveSpace().ID).turns = []*qaTurn{{
		question: "x",
		answer: strings.ReplaceAll("K regular\n\n**K bold**\n\n`K code`\n\n<kbd>K key</kbd>\n\n## K heading\n\n| K cell |\n| --- |\n| x |\n\n"+
			"<details><summary>K summary</summary>\n\nx\n\n</details>\n\nx[^Knote]\n\n[^Knote]: x\n\n```\nK folded\n```", "K", keycap),
	}, {
		question: "x",
		running:  true,
		pendingQuestion: &qaPendingQuestion{
			parsed:   &acp.ParsedQuestion{Questions: []acp.QuestionItem{{Header: keycap + " header", Question: keycap + " question"}}},
			selected: [][]string{nil},
			custom:   []string{""},
		},
	}}
	a.toggleQA()
	tt.Frame()
	tt.Frame()
	if err := tt.Click("折叠代码"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	img := tt.Image()
	// Only the two sides of the emoji's frame are as high as all of the text. A
	// box over the digit is no higher than the digit itself and the letters.
	whole := func(text string) bool {
		r := qaTextBounds(t, tt, keycap+text)
		x0, y0, x1, y1 := int(2*r.X), int(2*r.Y), int(2*(r.X+r.W)), int(2*(r.Y+r.H))
		gray := func(x, y int) int { return int(color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y) }
		paper, darkest := gray(x1-1, y0), 255
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				darkest = min(darkest, gray(x, y))
			}
		}
		ink := make([]int, x1-x0) // in every column
		for i := range ink {
			for y := y0; y < y1; y++ {
				if gray(x0+i, y) < (paper+darkest)/2 {
					ink[i]++
				}
			}
		}
		sides, high := 0, slices.Max(ink)*9/10
		for i, n := range ink {
			if n > high && (i == 0 || ink[i-1] <= high) {
				sides++
			}
		}
		return sides == 2
	}
	if !whole(" regular") {
		t.Skip("no font here has the emoji")
	}
	for _, text := range []string{" bold", " code", " key", " heading", " cell", " summary", "note", " folded", " header", " question"} {
		if !whole(text) {
			t.Errorf("the emoji in %q is a digit and a box", keycap+text)
		}
	}
}

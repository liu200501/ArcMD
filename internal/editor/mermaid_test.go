package editor

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/mermaid"
	"github.com/Ciao1019/ArcMD/internal/pdf"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const flowMermaidMD = "```mermaid\nflowchart LR\n    A[Begin] --> B[End]\n```"
const seqMermaidMD = "```mermaid\nsequenceDiagram\n    Alice->>Bob: Ping\n    Bob-->>Alice: Pong\n```"

func TestMermaidReadingAndEditing(t *testing.T) {
	e, tt := newTester("Before\n\n" + flowMermaidMD + "\n\nAfter")
	r := e.rows[1]
	if !isMermaidBlock(r.leaf.Block) || r.mermaid == nil || r.mermaidErr != "" {
		t.Fatalf("mermaid block did not lay out: row=%+v", r)
	}
	if !r.mermaidHidden || r.mermaidPanel != 0 {
		t.Fatalf("expected collapsed mermaid diagram at rest, hidden=%v panel=%v", r.mermaidHidden, r.mermaidPanel)
	}

	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	bounds, _ := tt.Find("文档")
	nextY, rev := e.rows[2].rect.Y, e.Revision()
	x, y := bounds.X+r.rect.X+r.rect.W/2, bounds.Y+r.rect.Y+r.mermaidTop+12
	frameY := int(bounds.Y + r.rect.Y + 1)
	paperX, paperY := int(x-r.mermaid.W*r.mermaidScale/2-1), int(y-13)
	before := tt.Image()
	tt.ClickAt(ui.Point{X: x, Y: y})
	if r = e.rows[1]; !r.mermaidHidden || r.mermaidPanel != 0 || e.rows[2].rect.Y != nextY || e.Revision() != rev {
		t.Fatal("first click should select the diagram without opening source or reflowing the page")
	}
	selected := tt.Image()
	if selected.RGBAAt(int(x), frameY) == before.RGBAAt(int(x), frameY) ||
		selected.RGBAAt(paperX, paperY) != before.RGBAAt(paperX, paperY) || len(e.BlockSelection()) != 0 {
		t.Fatal("first click should frame the diagram without tinting it")
	}
	tt.Advance(time.Second)
	tt.ClickAt(ui.Point{X: x, Y: y})
	r = e.rows[1]
	if r.mermaidHidden || r.mermaidPanel == 0 || r.y <= r.rect.Y+r.mermaidTop || e.Revision() != rev {
		t.Fatalf("second click did not expand mermaid preview + source well: hidden=%v panel=%v r.y=%v", r.mermaidHidden, r.mermaidPanel, r.y)
	}

	e.SetSelection(r.leaf.End, r.leaf.End)
	tt.Frame()
	tt.Type("\n    B --> C[Done]")
	if !strings.Contains(e.mermaids[r.leaf.Block.ID].src, "C[Done]") {
		t.Fatalf("live preview did not re-parse updated source: %q", e.mermaids[r.leaf.Block.ID].src)
	}

	// Moving caret outside collapses the source well back to centered vector diagram.
	e.SetSelection(e.Len(), e.Len())
	tt.Frame()
	if !e.rows[1].mermaidHidden || e.rows[1].mermaidPanel != 0 {
		t.Fatalf("expected mermaid to collapse after leaving block")
	}
}

func TestMermaidActivationIsLimitedToTheTarget(t *testing.T) {
	e, tt := newTester(integralMarkdown + "\n\n" + flowMermaidMD + "\n\nAfter")
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	b, _ := tt.Find("文档")
	math, diagram := e.rows[0], e.rows[1]
	tt.ClickAt(ui.Point{X: b.X + math.rect.X + math.rect.W/2, Y: b.Y + math.rect.Y + math.mathTop + 8})
	x, y := b.X+diagram.rect.X+diagram.rect.W/2, b.Y+diagram.rect.Y+diagram.mermaidTop+12
	tt.ClickAt(ui.Point{X: x, Y: y})
	if !e.rows[0].mathHidden || !e.rows[1].mermaidHidden || e.sourcePreview.id != diagram.leaf.Block.ID || !e.sourcePreview.selected {
		t.Fatal("a click on a different block should move the preview selection without expanding it")
	}
	tt.Key(0, ui.KeyEnter)
	if e.rows[1].mermaidHidden || !e.rows[0].mathHidden {
		t.Fatal("Enter should expand only the selected diagram")
	}
	e.SetReadOnly(true)
	tt.Frame()
	tt.PressButton(ui.Point{X: x, Y: y}, 0, 2)
	tt.Release(ui.Point{X: x, Y: y})
	if !e.rows[1].mermaidHidden || !e.mermaidViewer.open {
		t.Fatal("double-clicking in a locked document should enlarge the diagram without opening its source")
	}
}

func TestMermaidContextMenuKeepsSourceState(t *testing.T) {
	e, tt := newTester("Before\n\n" + flowMermaidMD + "\n\nAfter")
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	focus(e, tt)
	b, _ := tt.Find("文档")
	r := e.rows[1]
	x, y := b.X+r.rect.X+r.rect.W/2, b.Y+r.rect.Y+r.mermaidTop+12
	rev := e.Revision()
	tt.RightClickAt(ui.Point{X: x, Y: y})
	if !e.ctxMenuOpen || !e.rows[1].mermaidHidden || e.sourcePreview.selected || e.Revision() != rev {
		t.Fatal("right-click should open the normal menu without selecting or expanding the preview")
	}
	tt.Key(0, ui.KeyEscape)
	tt.ClickAt(ui.Point{X: x, Y: y})
	if !e.rows[1].mermaidHidden || !e.sourcePreview.selected {
		t.Fatal("the context menu should not count as a first click")
	}
	tt.ClickAt(ui.Point{X: x, Y: y})
	if e.rows[1].mermaidHidden {
		t.Fatal("double click did not expand the diagram")
	}

	const selected = "flowchart"
	r = e.rows[1]
	e.SetSelection(r.leaf.Start, r.leaf.Start+len(selected))
	tt.Frame()
	p := r.layout.Caret(1)
	tt.RightClickAt(ui.Point{X: b.X + r.x + p.X, Y: b.Y + r.y + p.Y + p.H/2})
	if !e.ctxMenuOpen || e.rows[1].mermaidHidden {
		t.Fatal("right-clicking open source collapsed it")
	}
	if err := tt.Click("复制"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != selected || e.rows[1].mermaidHidden || e.Revision() != rev {
		t.Fatalf("copy should keep the source open without editing; copied %q, want %q", got, selected)
	}
}

func TestMermaidSourceTabIndent(t *testing.T) {
	const header = "flowchart TD\n"
	const edges = "A --> B\nB --> C"
	e, tt := newTester("```mermaid\n" + header + edges + "\n```\n\nAfter")
	focus(e, tt)
	checkSource := func(want string) {
		t.Helper()
		if got := e.Doc.Blocks[0].Text(); got != want {
			t.Fatalf("Mermaid source = %q, want %q", got, want)
		}
		if e.rows[0].mermaidHidden || e.LeafAt(e.Caret).Block != e.Doc.Blocks[0] {
			t.Fatal("indentation moved the caret out of the Mermaid source")
		}
	}

	start := e.rows[0].leaf.Start + document.Len(header)
	e.SetSelection(start, start)
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	checkSource(header + "\t" + edges)
	if e.Anchor != start+1 || e.Caret != start+1 {
		t.Fatalf("selection after Tab = (%d, %d), want caret at %d", e.Anchor, e.Caret, start+1)
	}
	tt.Key(ui.Shift, ui.KeyTab)
	checkSource(header + edges)

	e.SetSelection(start, e.rows[0].leaf.End)
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	checkSource(header + "\tA --> B\n\tB --> C")
	tt.Key(ui.Shift, ui.KeyTab)
	checkSource(header + edges)
}

func TestMermaidPreviewTab(t *testing.T) {
	e, tt := newTester(flowMermaidMD + "\n\nAfter")
	b, _ := tt.Find("文档")
	r := e.rows[0]
	tt.ClickAt(ui.Point{X: b.X + r.rect.X + r.rect.W/2, Y: b.Y + r.rect.Y + r.mermaidTop + 12})
	if !e.sourcePreview.selected || !e.rows[0].mermaidHidden {
		t.Fatal("expected a selected diagram preview")
	}
	rev := e.Revision()
	tt.Key(0, ui.KeyTab)
	if e.Caret != e.rows[1].leaf.Start || e.Revision() != rev || !e.rows[0].mermaidHidden {
		t.Fatal("Tab on the preview should move to the next paragraph without editing the diagram")
	}
}

func TestMermaidDoubleEnterExit(t *testing.T) {
	e, tt := newTester("Intro\n\n" + seqMermaidMD)
	focus(e, tt)
	r := e.rows[1]
	e.SetSelection(r.leaf.End, r.leaf.End)
	tt.Frame()
	if e.mermaidEditing != r.leaf.Block.ID {
		t.Fatalf("expected mermaidEditing=%q, got %q", r.leaf.Block.ID, e.mermaidEditing)
	}

	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if e.mermaidEditing != "" || !e.rows[1].mermaidHidden {
		t.Fatalf("double Enter did not exit & collapse mermaid block: editing=%q hidden=%v", e.mermaidEditing, e.rows[1].mermaidHidden)
	}
	if len(e.Doc.Blocks) != 3 || e.Doc.Blocks[2].Kind != "paragraph" || e.Caret != e.rows[2].leaf.Start {
		t.Fatal("double Enter should focus a new paragraph below the diagram")
	}
}

func TestMermaidErrorStaysVisibleAndInsertHelpers(t *testing.T) {
	badMD := "```mermaid\nunknownDiagram\nfoo -> bar\n```"
	e, _ := newTester(badMD)
	r := e.rows[0]
	if r.mermaidErr == "" || r.mermaidHidden {
		t.Fatalf("malformed mermaid should remain visible with error: err=%q hidden=%v", r.mermaidErr, r.mermaidHidden)
	}
	if !strings.HasPrefix(r.mermaidErr, "暂不支持该图表类型：") {
		t.Fatalf("unsupported diagram error should use clear unsupported prefix, got %q", r.mermaidErr)
	}

	e2, tt2 := newTester("")
	focus(e2, tt2)
	e2.InsertMermaidFlowchart()
	tt2.Frame()
	if !isMermaidBlock(e2.Doc.Blocks[0]) || e2.Doc.Blocks[0].Kind != "code" {
		t.Fatalf("InsertMermaidFlowchart did not convert empty block: %+v", e2.Doc.Blocks[0])
	}
	if !e2.rows[0].mermaidHidden && e2.rows[0].mermaid == nil {
		t.Fatalf("inserted flowchart did not parse: err=%q", e2.rows[0].mermaidErr)
	}

	e3, tt3 := newTester("First")
	focus(e3, tt3)
	e3.SetSelection(e3.Len(), e3.Len())
	e3.InsertMermaidSequence()
	tt3.Frame()
	if len(e3.Doc.Blocks) != 2 || !isMermaidBlock(e3.Doc.Blocks[1]) || e3.mermaidEditing != e3.Doc.Blocks[1].ID {
		t.Fatalf("InsertMermaidSequence did not insert and focus block: blocks=%+v editing=%q", e3.Doc.Blocks, e3.mermaidEditing)
	}
	for _, it := range turnItems(document.NewBlock("paragraph", "hi")) {
		if strings.HasPrefix(it.kind, "mermaid-") {
			t.Fatalf("mermaid insert item %q leaked into turnItems", it.kind)
		}
	}

	e4, tt4 := newTester("")
	focus(e4, tt4)
	e4.InsertMermaidState()
	tt4.Frame()
	if !isMermaidBlock(e4.Doc.Blocks[0]) || e4.rows[0].mermaid == nil || e4.rows[0].mermaidErr != "" {
		t.Fatalf("InsertMermaidState did not parse: err=%q", e4.rows[0].mermaidErr)
	}
	if e4.rows[0].mermaid.Kind != "state" {
		t.Fatalf("InsertMermaidState kind = %q, want state", e4.rows[0].mermaid.Kind)
	}

	e5, tt5 := newTester("")
	focus(e5, tt5)
	e5.InsertMermaidTimeline()
	tt5.Frame()
	if !isMermaidBlock(e5.Doc.Blocks[0]) || e5.rows[0].mermaid == nil || e5.rows[0].mermaidErr != "" {
		t.Fatalf("InsertMermaidTimeline did not parse: err=%q", e5.rows[0].mermaidErr)
	}
	if e5.rows[0].mermaid.Kind != "timeline" {
		t.Fatalf("InsertMermaidTimeline kind = %q, want timeline", e5.rows[0].mermaid.Kind)
	}

	e6, tt6 := newTester("")
	focus(e6, tt6)
	e6.InsertMermaidER()
	tt6.Frame()
	if !isMermaidBlock(e6.Doc.Blocks[0]) || e6.rows[0].mermaid == nil || e6.rows[0].mermaidErr != "" {
		t.Fatalf("InsertMermaidER did not parse: err=%q", e6.rows[0].mermaidErr)
	}
	if e6.rows[0].mermaid.Kind != "er" {
		t.Fatalf("InsertMermaidER kind = %q, want er", e6.rows[0].mermaid.Kind)
	}
}

func TestMermaidStateDiagramPreviewExportAndWhiteboard(t *testing.T) {
	stateSrc := "stateDiagram-v2\n" +
		"    [*] --> 已捕获原消息\n" +
		"    已捕获原消息 --> 媒体处理中\n" +
		"    媒体处理中 --> 已缓存: 校验通过\n" +
		"    媒体处理中 --> 缓存失败: 下载失败或内容不完整\n" +
		"    媒体处理中 --> 已撤回等待缓存: 撤回通知先到\n" +
		"    已撤回等待缓存 --> 单次补发: 缓存完成且连接仍有效\n" +
		"    已缓存 --> 单次补发: 随后收到撤回\n" +
		"    单次补发 --> [*]\n" +
		"    缓存失败 --> [*]"
	stateMD := "```mermaid\n" + stateSrc + "\n```"

	e, tt := newTester(stateMD)
	r := e.rows[0]
	if r.mermaid == nil || r.mermaidErr != "" || !r.mermaidHidden {
		t.Fatalf("stateDiagram-v2 failed to lay out cleanly: err=%q hidden=%v", r.mermaidErr, r.mermaidHidden)
	}
	if r.mermaid.Kind != "state" {
		t.Fatalf("mermaid Kind = %q, want state", r.mermaid.Kind)
	}

	// Open zoom preview modal and verify Chinese title.
	if !e.openMermaidPreview(r.leaf.Block.ID) {
		t.Fatal("openMermaidPreview returned false for state diagram")
	}
	tt.Frame()
	if !e.mermaidViewer.open || !tt.HasText("状态图") {
		t.Fatalf("expected zoom preview modal titled 状态图, open=%v title=%q", e.mermaidViewer.open, e.mermaidViewer.title)
	}

	// HTML inline SVG export should render stateDiagram-v2 as SVG with 状态图 alt text.
	svg, ok := mermaidSVG(stateSrc, testHTMLTheme())
	if !ok || !strings.Contains(svg, `aria-label="状态图"`) || !strings.Contains(svg, `>已捕获原消息</text>`) {
		t.Fatalf("mermaidSVG failed for stateDiagram-v2: ok=%v", ok)
	}

	// Whiteboard conversion should create editable nodes and bound arrows.
	elems, err := ConvertMermaidToWhiteboard(stateSrc, 0, 0)
	if err != nil || len(elems) < 10 {
		t.Fatalf("ConvertMermaidToWhiteboard failed for stateDiagram-v2: elems=%d err=%v", len(elems), err)
	}
}

func TestMermaidTimelinePreviewExportAndWhiteboard(t *testing.T) {
	timelineSrc := "timeline\n" +
		"    title 项目迭代流程\n" +
		" B版本 : 模式继承至 A\n" +
		"    C 测试版本 : 更换硬件\n" +
		"                 : 增加通话功能\n" +
		"                 : 去除 TTS\n" +
		"  D版本 : 更换 PCB\n" +
		"             : 软件型号暂定为 D"
	timelineMD := "```mermaid\n" + timelineSrc + "\n```"

	e, tt := newTester(timelineMD)
	r := e.rows[0]
	if r.mermaid == nil || r.mermaidErr != "" || !r.mermaidHidden {
		t.Fatalf("timeline failed to lay out cleanly: err=%q hidden=%v", r.mermaidErr, r.mermaidHidden)
	}
	if r.mermaid.Kind != "timeline" {
		t.Fatalf("mermaid Kind = %q, want timeline", r.mermaid.Kind)
	}

	if !e.openMermaidPreview(r.leaf.Block.ID) {
		t.Fatal("openMermaidPreview returned false for timeline")
	}
	tt.Frame()
	if !e.mermaidViewer.open || !tt.HasText("时间线图") {
		t.Fatalf("expected zoom preview modal titled 时间线图, open=%v title=%q", e.mermaidViewer.open, e.mermaidViewer.title)
	}

	svg, ok := mermaidSVG(timelineSrc, testHTMLTheme())
	if !ok || !strings.Contains(svg, `aria-label="时间线图"`) || !strings.Contains(svg, `>项目迭代流程</text>`) || !strings.Contains(svg, `>增加通话功能</text>`) {
		t.Fatalf("mermaidSVG failed for timeline: ok=%v", ok)
	}

	elems, err := ConvertMermaidToWhiteboard(timelineSrc, 0, 0)
	if err != nil || len(elems) < 10 {
		t.Fatalf("ConvertMermaidToWhiteboard failed for timeline: elems=%d err=%v", len(elems), err)
	}
}

func TestMermaidERDiagramPreviewExportAndWhiteboard(t *testing.T) {
	erSrc := "erDiagram\n" +
		"    shop_tree_daily ||--o{ report_shop_daily : \"同一account+stat_date的shop_id归属/名称/地区\"\n" +
		"    shop_tree_daily ||--o{ report_user_daily : \"同一account+stat_date的shop_id归属/名称\"\n" +
		"    report_user_daily {\n" +
		"        UInt64 account_id PK\n" +
		"        Date stat_date PK\n" +
		"        String user_id PK\n" +
		"        String shop_id FK\n" +
		"    }\n" +
		"    report_shop_daily {\n" +
		"        UInt64 account_id PK\n" +
		"        String shop_id PK,FK\n" +
		"        Float64 value\n" +
		"    }\n" +
		"    shop_tree_daily {\n" +
		"        UInt64 account_id PK,FK\n" +
		"        String shop_id PK,FK\n" +
		"        String shop_name\n" +
		"    }"
	erMD := "```mermaid\n" + erSrc + "\n```"

	e, tt := newTester(erMD)
	r := e.rows[0]
	if r.mermaid == nil || r.mermaidErr != "" || !r.mermaidHidden {
		t.Fatalf("erDiagram failed to lay out cleanly: err=%q hidden=%v", r.mermaidErr, r.mermaidHidden)
	}
	if r.mermaid.Kind != "er" {
		t.Fatalf("mermaid Kind = %q, want er", r.mermaid.Kind)
	}

	if !e.openMermaidPreview(r.leaf.Block.ID) {
		t.Fatal("openMermaidPreview returned false for erDiagram")
	}
	tt.Frame()
	if !e.mermaidViewer.open || !tt.HasText("实体关系图") {
		t.Fatalf("expected zoom preview modal titled 实体关系图, open=%v title=%q", e.mermaidViewer.open, e.mermaidViewer.title)
	}

	svg, ok := mermaidSVG(erSrc, testHTMLTheme())
	if !ok || !strings.Contains(svg, `aria-label="实体关系图"`) || !strings.Contains(svg, `>shop_tree_daily</text>`) || !strings.Contains(svg, `>PK</text>`) {
		t.Fatalf("mermaidSVG failed for erDiagram: ok=%v", ok)
	}

	elems, err := ConvertMermaidToWhiteboard(erSrc, 0, 0)
	if err != nil || len(elems) < 5 {
		t.Fatalf("ConvertMermaidToWhiteboard failed for erDiagram: elems=%d err=%v", len(elems), err)
	}
	// A table becomes one element, with a line for each of its columns.
	if !slices.ContainsFunc(elems, func(el *whiteboard.Element) bool {
		return strings.HasPrefix(el.Text, "shop_tree_daily\n") && strings.Contains(el.Text, "\nshop_id  String  ") && strings.HasSuffix(el.Text, "\nshop_name  String")
	}) {
		t.Fatal("no whiteboard element holds the rows of shop_tree_daily")
	}

	// Vector PDF export should render ER entity cards and Crow's Foot markers cleanly.
	pdfEd := New(erMD)
	opts := Options{Width: 700, Theme: ui.LightTheme()}
	tops := pdfEd.Paginate(opts, 1027)
	if len(tops) == 0 {
		t.Fatal("Paginate produced no pages for erDiagram")
	}
	var pdfBuf bytes.Buffer
	pw := pdf.NewWriter(&pdfBuf, "ER PDF")
	for i, top := range tops {
		bottom := top + 1027
		if i+1 < len(tops) {
			bottom = tops[i+1]
		}
		vp := pw.NewVectorPage(pdf.A4Width, pdf.A4Height)
		pdfEd.ExportVectorPage(vp, opts, top, bottom, i, len(tops), tops, 794, 1123, 48)
		if err := pw.FinishVectorPage(vp); err != nil {
			t.Fatalf("FinishVectorPage %d: %v", i, err)
		}
	}
	if err := pw.Close(); err != nil {
		t.Fatalf("pdf.Writer.Close: %v", err)
	}
	if !bytes.HasPrefix(pdfBuf.Bytes(), []byte("%PDF-")) || pdfBuf.Len() < 1000 {
		t.Fatalf("unexpected vector PDF output for erDiagram: len=%d", pdfBuf.Len())
	}

	// Offscreen PNG export (used by DOCX bridge) should succeed with non-empty image.
	pngBytes, pwDIP, phDIP, err := RenderMermaidPNG(erSrc, 700, ui.LightTheme(), Page{}, 2)
	if err != nil || len(pngBytes) < 200 || pwDIP <= 0 || phDIP <= 0 {
		t.Fatalf("RenderMermaidPNG failed for erDiagram: len=%d size=%.1fx%.1f err=%v", len(pngBytes), pwDIP, phDIP, err)
	}
}

func TestTallSequenceDiagramRendersFullWidthAndZoomPreview(t *testing.T) {
	tallSeq := "```mermaid\nsequenceDiagram\n" +
		"  participant User as Client\n" +
		"  participant CoreSvc as CoreService\n" +
		"  participant Gateway as Gateway\n" +
		"  participant MQ as MessageQueue\n" +
		"  participant Worker as RemoteWorker\n" +
		"  rect rgb(200,250,200)\n" +
		"    note over User,CoreSvc: Authoring Phase\n" +
		"    User ->> CoreSvc: 1.1 Create item\n" +
		"    CoreSvc ->> CoreSvc: 1.2 Attach resources / configure parameters\n" +
		"    User ->> CoreSvc: 1.3 Save draft\n" +
		"    User ->> CoreSvc: 2.1 Submit for review\n" +
		"    alt Restricted pattern detected\n" +
		"      ScriptSvc ->> User: 2.2 Reject publication\n" +
		"    else Passed check\n" +
		"      CoreSvc ->> User: 2.3 Publish succeeded\n" +
		"    end\n" +
		"  end\n" +
		"  rect rgb(200,200,250)\n" +
		"    note over User,Worker: Testing Phase\n" +
		"    User ->> CoreSvc: 3.1 Trigger test run\n" +
		"    CoreSvc ->> Gateway: 3.2 RPC invoke\n" +
		"    Gateway ->> Worker: 3.3 HTTP request\n" +
		"    Worker -->> Worker: 3.4 Execute asynchronously\n" +
		"    Worker ->> Gateway: 3.5 RPC response\n" +
		"    Gateway ->> MQ: 3.6 Publish test result\n" +
		"    MQ -->> CoreSvc: 3.7 Consume message\n" +
		"    CoreSvc ->> CoreSvc: 3.8 Update test status\n" +
		"    CoreSvc ->> User: 3.9 View test result in monitor\n" +
		"  end\n" +
		"  rect rgb(134, 190, 220)\n" +
		"    note over User,CoreSvc: Release Phase\n" +
		"    User ->> CoreSvc: 4.1 Export bundle\n" +
		"    CoreSvc ->> User: 4.2 Download archive\n" +
		"    User ->> CoreSvc: 4.3 Import bundle to target environment\n" +
		"    CoreSvc ->> CoreSvc: 4.4 Parse, persist, and auto-publish\n" +
		"  end\n" +
		"  rect rgb(200,250,250)\n" +
		"    note over User,Worker: Production Execution Phase\n" +
		"    User ->> CoreSvc: 5.1 Submit execution job\n" +
		"    CoreSvc ->> Gateway: 5.2 RPC invoke\n" +
		"    Gateway ->> Worker: 5.3 HTTP request\n" +
		"    Worker ->> Worker: 5.4 Execute asynchronously\n" +
		"    Worker ->> Gateway: 5.5 RPC response\n" +
		"    Gateway ->> MQ: 5.6 Publish job result\n" +
		"    MQ -->> CoreSvc: 5.7 Consume message\n" +
		"    CoreSvc ->> CoreSvc: 5.8 Update job status\n" +
		"    CoreSvc ->> User: 5.9 View execution result in monitor\n" +
		"  end\n```"

	e, tt := newTester(tallSeq)
	r := e.rows[0]
	if r.mermaid == nil || r.mermaidErr != "" || !r.mermaidHidden {
		t.Fatalf("tall sequence failed to lay out cleanly at rest: err=%q hidden=%v", r.mermaidErr, r.mermaidHidden)
	}
	// Previously mermaidMaxH=520 shrank this diagram below 35% scale.
	if r.mermaidScale < 0.80 || r.rect.H < 1000 {
		t.Fatalf("tall sequence diagram was overly shrunk at rest: scale=%.3f rectH=%.1f diag=%vx%v", r.mermaidScale, r.rect.H, r.mermaid.W, r.mermaid.H)
	}

	// Hover the diagram and click its Zoom button to open the vector preview modal.
	bounds, _ := tt.Find("文档")
	var dec decoration
	for _, d := range e.decorations {
		if d.kind == "mermaid" {
			dec = d
			break
		}
	}
	zb := mermaidZoomButton(dec, false)
	zx, zy := bounds.X+zb.X+zb.W/2, bounds.Y+zb.Y+zb.H/2
	tt.MoveTo(ui.Point{X: zx, Y: zy})
	tt.Frame()
	tt.ClickAt(ui.Point{X: zx, Y: zy})
	tt.Frame()
	if !e.mermaidViewer.open || !tt.HasText("时序图") {
		t.Fatalf("clicking zoom button did not open diagram preview: open=%v", e.mermaidViewer.open)
	}
	if err := tt.Click("放大图表"); err != nil {
		t.Fatal(err)
	}
	if e.mermaidViewer.zoom <= 1 {
		t.Fatalf("expected zoom > 1 after clicking zoom in, got %v", e.mermaidViewer.zoom)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if e.mermaidViewer.open {
		t.Fatal("Escape did not close diagram preview")
	}

	// Paginate for A4 paper still constrains height so a single diagram fits a page.
	ePrint := New(tallSeq)
	ePrint.Paginate(Options{Width: 794, Theme: ui.LightTheme()}, 1027)
	if ePrint.rows[0].mermaid.H*ePrint.rows[0].mermaidScale > 851 {
		t.Fatalf("printed diagram exceeded A4 height cap: %.1f", ePrint.rows[0].mermaid.H*ePrint.rows[0].mermaidScale)
	}
}

func TestMermaidDataChartsInsertRenderPDFAndPNG(t *testing.T) {
	cases := []struct {
		kind   string
		title  string
		insert func(*Editor)
	}{
		{"sankey", "桑基图", (*Editor).InsertMermaidSankey},
		{"pie", "饼图", (*Editor).InsertMermaidPie},
		{"quadrant", "四象限图", (*Editor).InsertMermaidQuadrant},
		{"xychart", "柱状折线图", (*Editor).InsertMermaidXYChart},
		{"gitgraph", "Git 分支图", (*Editor).InsertMermaidGitGraph},
		{"mindmap", "思维导图", (*Editor).InsertMermaidMindmap},
		{"gantt", "甘特图", (*Editor).InsertMermaidGantt},
		{"class", "类图", (*Editor).InsertMermaidClass},
		{"journey", "用户旅程图", (*Editor).InsertMermaidJourney},
		{"c4", "C4 架构图", (*Editor).InsertMermaidC4},
		{"radar", "雷达图", (*Editor).InsertMermaidRadar},
		{"kanban", "看板图", (*Editor).InsertMermaidKanban},
		{"packet", "协议报文图", (*Editor).InsertMermaidPacket},
	}

	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			e, tt := newTester("")
			focus(e, tt)
			tc.insert(e)
			tt.Frame()
			if len(e.rows) == 0 || !isMermaidBlock(e.Doc.Blocks[0]) {
				t.Fatalf("insert %s did not create mermaid block", tc.kind)
			}
			r := e.rows[0]
			if r.mermaid == nil || r.mermaidErr != "" {
				t.Fatalf("insert %s failed to parse: err=%q", tc.kind, r.mermaidErr)
			}
			if r.mermaid.Kind != tc.kind {
				t.Fatalf("insert %s kind = %q, want %q", tc.kind, r.mermaid.Kind, tc.kind)
			}

			// Open lightbox preview and verify localized diagram title.
			if !e.openMermaidPreview(e.Doc.Blocks[0].ID) {
				t.Fatalf("openMermaidPreview failed for %s", tc.kind)
			}
			tt.Frame()
			if !e.mermaidViewer.open || e.mermaidViewer.title != tc.title {
				t.Fatalf("viewer title = %q (open=%v), want %q", e.mermaidViewer.title, e.mermaidViewer.open, tc.title)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()

			// Vector PDF export.
			md := "```mermaid\n" + e.Doc.Blocks[0].Text() + "\n```\n"
			pdfEd := New(md)
			opts := Options{Width: 700, Theme: ui.LightTheme()}
			tops := pdfEd.Paginate(opts, 1027)
			if len(tops) == 0 {
				t.Fatalf("Paginate returned 0 pages for %s", tc.kind)
			}
			var pdfBuf bytes.Buffer
			pw := pdf.NewWriter(&pdfBuf, tc.kind)
			for i, top := range tops {
				bottom := top + 1027
				if i+1 < len(tops) {
					bottom = tops[i+1]
				}
				vp := pw.NewVectorPage(pdf.A4Width, pdf.A4Height)
				pdfEd.ExportVectorPage(vp, opts, top, bottom, i, len(tops), tops, 794, 1123, 48)
				if err := pw.FinishVectorPage(vp); err != nil {
					t.Fatalf("FinishVectorPage(%s): %v", tc.kind, err)
				}
			}
			if err := pw.Close(); err != nil {
				t.Fatalf("pdf Close(%s): %v", tc.kind, err)
			}
			if pdfBuf.Len() < 400 || !bytes.HasPrefix(pdfBuf.Bytes(), []byte("%PDF-")) {
				t.Fatalf("unexpected vector PDF for %s: len=%d", tc.kind, pdfBuf.Len())
			}

			// Offscreen PNG export in both light and dark modes.
			for _, theme := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
				pngBytes, pwDIP, phDIP, err := RenderMermaidPNG(e.Doc.Blocks[0].Text(), 700, theme, Page{}, 2)
				if err != nil || len(pngBytes) < 200 || pwDIP <= 0 || phDIP <= 0 {
					t.Fatalf("RenderMermaidPNG(%s, dark=%v) failed: len=%d size=%.1fx%.1f err=%v", tc.kind, theme.Dark, len(pngBytes), pwDIP, phDIP, err)
				}
			}

			// HTML/SVG export (both light and dark inline SVGs with localized aria-label).
			htmlOut := ExportHTMLPage(e.Doc, HTMLTheme{
				Light: HTMLStyle{Theme: ui.LightTheme()},
				Dark:  HTMLStyle{Theme: ui.DarkTheme()},
			})
			if !strings.Contains(htmlOut, "<svg") || !strings.Contains(htmlOut, `aria-label="`+tc.title+`"`) {
				t.Fatalf("ExportHTMLPage(%s) missing embedded SVG or aria-label %q", tc.kind, tc.title)
			}
		})
	}
}

func TestMermaidSankeyTitleDoesNotFadeOnHover(t *testing.T) {
	src := "---\ntitle: 能源流向总览\n---\nsankey\nSolar,Grid,100\nGrid,Homes,60\nGrid,Export,40\n"
	diag, err := mermaid.ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout sankey failed: %v", err)
	}
	var titleLb *mermaid.LabelOp
	for i := range diag.Labels {
		if diag.Labels[i].Text == "能源流向总览" {
			titleLb = &diag.Labels[i]
			break
		}
	}
	if titleLb == nil {
		t.Fatal("missing sankey title label")
	}
	theme := ui.LightTheme()
	pg := Page{}
	base := flowInk(titleLb.Ink, theme, &pg)
	hovered := flowLabelInk(&diag, titleLb, theme, &pg, flowFocus{node: 1, amount: 1}, flowNeighbours(&diag, 1))
	if hovered != base {
		t.Fatalf("diagram title dimmed during node hover: got %v, want %v", hovered, base)
	}
}

func TestMermaidGitGraphHoverKeepsBranchPillsAndTitle(t *testing.T) {
	src := "---\ntitle: 发布流\n---\ngitGraph\n  commit id: \"c1\"\n  branch dev\n  commit id: \"c2\"\n  checkout main\n  merge dev\n"
	diag, err := mermaid.ParseAndLayout(src, nil)
	if err != nil {
		t.Fatalf("ParseAndLayout gitGraph failed: %v", err)
	}
	theme := ui.LightTheme()
	pg := Page{}
	focus := flowFocus{node: 1, amount: 1}
	near := flowNeighbours(&diag, 1)
	for i := range diag.Labels {
		lb := &diag.Labels[i]
		if lb.Text == "发布流" || lb.Text == "main" || lb.Text == "dev" {
			base := flowInk(lb.Ink, theme, &pg)
			got := flowLabelInk(&diag, lb, theme, &pg, focus, near)
			if got != base {
				t.Fatalf("label %q dimmed during gitGraph hover: got %v, want %v", lb.Text, got, base)
			}
		}
	}
}

func TestMermaidSlashMenuSearchKeywords(t *testing.T) {
	e, _ := newTester("")
	for _, tc := range []struct {
		query string
		want  string
	}{
		{"柱状图", "mermaid-xychart"},
		{"折线图", "mermaid-xychart"},
		{"zhuzhuangtu", "mermaid-xychart"},
		{"zhexiantu", "mermaid-xychart"},
		{"zhuzhuangzhe", "mermaid-xychart"},
		{"zzt", "mermaid-xychart"},
		{"桑基图", "mermaid-sankey"},
		{"饼图", "mermaid-pie"},
		{"四象限图", "mermaid-quadrant"},
		{"git分支", "mermaid-gitgraph"},
		{"gitgraph", "mermaid-gitgraph"},
		{"思维导图", "mermaid-mindmap"},
		{"脑图", "mermaid-mindmap"},
		{"mindmap", "mermaid-mindmap"},
		{"甘特图", "mermaid-gantt"},
		{"排期图", "mermaid-gantt"},
		{"gantt", "mermaid-gantt"},
		{"类图", "mermaid-class"},
		{"classdiagram", "mermaid-class"},
		{"用户旅程图", "mermaid-journey"},
		{"旅程图", "mermaid-journey"},
		{"journey", "mermaid-journey"},
		{"架构图", "mermaid-c4"},
		{"c4", "mermaid-c4"},
		{"c4container", "mermaid-c4"},
		{"雷达图", "mermaid-radar"},
		{"蛛网图", "mermaid-radar"},
		{"radar", "mermaid-radar"},
		{"看板图", "mermaid-kanban"},
		{"kanban", "mermaid-kanban"},
		{"报文图", "mermaid-packet"},
		{"协议图", "mermaid-packet"},
		{"packet", "mermaid-packet"},
	} {
		e.slashQuery = tc.query
		entries := e.slashEntries()
		found := false
		for _, ent := range entries {
			if ent.item.kind == tc.want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("slash query %q did not match %q", tc.query, tc.want)
		}
	}
}

func TestMermaidLeadingBlankLinePreservesErrorLineNumber(t *testing.T) {
	// Leading blank lines inside a Mermaid block must not shift reported error line numbers.
	src := "```mermaid\n\nclassDiagram\n    class A\n    bad stmt here\n```"
	e, _ := newTester(src)
	if len(e.rows) == 0 {
		t.Fatal("missing mermaid row")
	}
	if !strings.Contains(e.rows[0].mermaidErr, "line 4:") {
		t.Fatalf("expected error on line 4 (accounting for leading blank line), got %q", e.rows[0].mermaidErr)
	}
}

func TestMermaidHighlightHyphenatedAndContextKeywords(t *testing.T) {
	pg := Page{
		CodeText: style.RGB(20, 20, 20),
		Tokens: CodeTokens{
			Keyword:  style.RGB(210, 30, 30),
			String:   style.RGB(20, 140, 40),
			Comment:  style.RGB(130, 130, 130),
			Function: style.RGB(30, 80, 210),
		},
	}
	kwColor := pg.Tokens.Keyword
	textColor := pg.CodeText

	spanColorOf := func(line, wantText string) (style.Color, bool) {
		for _, sp := range lexMermaidLine(line, pg) {
			if sp.Text == wantText {
				return style.Resolve(sp.Style).TextColor(), true
			}
		}
		return style.Color{}, false
	}

	// Whole hyphenated keywords must highlight as one token, not split half-red.
	for _, line := range []string{"xychart-beta", "sankey-beta", "radar-beta", "packet-beta", "  x-axis [A, B]", "  y-axis \"Count\" 0 --> 100"} {
		tok := strings.Fields(line)[0]
		if got, ok := spanColorOf(line, tok); !ok || got != kwColor {
			t.Errorf("line %q: token %q highlighted=%v color=%v, want full Keyword color", line, tok, ok, got)
		}
	}

	// Line-leading chart keywords and their option values highlight properly.
	for _, tc := range []struct {
		line string
		tok  string
	}{
		{"  axis a, b, c", "axis"},
		{"  curve x{1, 2, 3}", "curve"},
		{"  graticule polygon", "graticule"},
		{"  graticule polygon", "polygon"},
		{"  showLegend true", "showLegend"},
		{"  showLegend true", "true"},
		{"  max 100", "max"},
		{"  min 0", "min"},
		{"  ticks 5", "ticks"},
	} {
		if got, ok := spanColorOf(tc.line, tc.tok); !ok || got != kwColor {
			t.Errorf("line %q: expected %q to be Keyword (found=%v color=%v)", tc.line, tc.tok, ok, got)
		}
	}

	// Words inside titles or card text must not highlight as keywords.
	for _, line := range []string{
		"  title Find max and min values",
		"    t1[check max min true false circle polygon]",
		"    t2[Fix radar kanban packet pie gantt radar-beta chart]",
		"    A[pie chart] --> B[packet loss]",
	} {
		for _, sp := range lexMermaidLine(line, pg) {
			c := style.Resolve(sp.Style).TextColor()
			if c == kwColor && strings.TrimSpace(sp.Text) != "title" {
				t.Errorf("line %q: unexpected Keyword highlight on %q (want %v)", line, sp.Text, textColor)
			}
		}
	}
}

package editor

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/pdf"
	"github.com/Ciao1019/ArcMD/internal/pdfdoc"
	"github.com/egoist/mygo/ui"
)

func TestCenteredHeadingNumberPaintAndHitTesting(t *testing.T) {
	e := New("# Title\n\n## Chapter\n\n### Centered heading with words that wrap to the next line")
	e.SetHeadingNumbering(true)
	b := e.Doc.Blocks[2]
	b.Align = "center"
	tt := ui.NewTester(func() {
		c := ui.Current()
		View(e, Options{Width: c.Size().Get().Width, Theme: c.Theme()})
	}, 460, 440)
	tt.Frame()
	r := *e.indexedRow(e.rowIDs[b.ID])
	lines := r.layout.Lines()
	if len(lines) < 2 || lines[0].Rect.X <= 0 {
		t.Fatalf("expected centered, wrapped text: %+v", lines)
	}
	font := headingNumberFont(r.size)
	marker := e.markerLayouts[markerLayoutKey{"1.1", font}]
	if marker == nil {
		t.Fatal("painting did not retain the section number")
	}
	x, baseline := headingNumberPosition(r, "1.1")
	w, _ := marker.Size()
	first := lines[0]
	if x+w >= r.x+first.Rect.X || baseline != r.y+first.Baseline {
		t.Fatalf("marker at (%v, %v) width %v, first line %+v", x, baseline, w, first)
	}
	if at, ok := e.IndexForPoint(ui.Point{X: x + w/2, Y: baseline - 1}); !ok || at != r.leaf.Start {
		t.Fatalf("clicking the number gave offset %d, want start of heading %d", at, r.leaf.Start)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		e.markerLayout("1.1", font).FirstLinePosition()
		headingNumberPosition(r, "1.1")
	}); allocs != 0 {
		t.Fatalf("repainting unchanged marker geometry allocated %v times", allocs)
	}
}

func TestWrappedHeadingNumberInVectorPDF(t *testing.T) {
	const width, height, margin = 420, 480, 104
	title := strings.TrimSpace(strings.Repeat("Wrapped heading ", 60))
	e := New("# Title\n\n## Chapter\n\n### " + title)
	e.SetHeadingNumbering(true)
	opts := Options{Width: width, Theme: ui.LightTheme()}
	tops := e.Paginate(opts, height-2*margin)
	if len(tops) < 2 {
		t.Fatal("heading should wrap across pages")
	}
	var buf bytes.Buffer
	w := pdf.NewWriter(&buf, "Numbered sections")
	w.SetOutlines(e.ExportOutlines(tops, height, margin, height))
	for i, top := range tops {
		bottom := top + height - 2*margin
		if i+1 < len(tops) {
			bottom = tops[i+1]
		}
		page := w.NewVectorPage(width, height)
		e.ExportVectorPage(page, opts, top, bottom, i, len(tops), tops, width, height, margin)
		if err := w.FinishVectorPage(page); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	doc, err := pdfdoc.OpenBytes(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	roots := doc.Outlines()
	if len(roots) != 1 || roots[0].Title != "Title" || len(roots[0].Children) != 1 {
		t.Fatalf("unexpected bookmarks: %+v", roots)
	}
	chapter := roots[0].Children[0]
	if chapter.Title != "1 Chapter" || len(chapter.Children) != 1 || chapter.Children[0].Title != "1.1 "+title {
		t.Fatalf("unexpected chapter bookmarks: %+v", chapter)
	}
	for i := range tops {
		count := strings.Count(doc.PageText(i), "1.1")
		if (i == chapter.Children[0].Page && count != 1) || (i != chapter.Children[0].Page && count != 0) {
			t.Fatalf("first line belongs to page %d, found %d section numbers on page %d", chapter.Children[0].Page, count, i)
		}
	}
}

func TestHeadingNumbersFollowSections(t *testing.T) {
	const body = "# Title\n\n## Intro\n\n## Method\n\n### Materials\n\n### Tests\n\n##### Samples\n"
	e := New("---\narcmd-heading-numbering: true\n---\n\n" + body)
	tt := ui.NewTester(func() {
		c := ui.Current()
		View(e, Options{Width: c.Size().Get().Width, Theme: c.Theme(), Outline: true, SetOutline: func(bool) {}})
	}, 1400, 720)
	tt.Frame()

	assertHeading := func(index int, label string, numbered bool) {
		t.Helper()
		if !tt.HasText(label) {
			t.Fatalf("outline missing %q: %v", label, tt.Texts())
		}
		b := e.Doc.Blocks[index]
		r := e.indexedRow(e.rowIDs[b.ID])
		if got := r.x > r.rect.X; got != numbered {
			t.Fatalf("body heading %q: reserved number space = %v, want %v", b.VisibleText(), got, numbered)
		}
	}
	assertHeading(0, "Title", false)
	assertHeading(3, "2.1 Materials", true)
	assertHeading(4, "2.2 Tests", true)
	assertHeading(5, "2.2.1 Samples", true)
	if got := ExportMarkdown(e.Doc); got != "---\narcmd-heading-numbering: true\n---\n\n"+body {
		t.Fatalf("numbering rewrote heading source: %q", got)
	}

	e.Engine.MoveSection(e.Doc.Blocks[2].ID, e.Doc.Blocks[1].ID)
	e.sync()
	e.invalidate()
	tt.Frame()
	assertHeading(2, "1.1 Materials", true)
	assertHeading(4, "1.2.1 Samples", true)

	leaf, _ := e.Engine.LeafByID(e.Doc.Blocks[2].ID)
	e.ReplaceText(&ui.TextInputRange{Start: leaf.Start, End: leaf.End}, "")
	tt.Frame()
	empty := e.indexedRow(e.rowIDs[leaf.Block.ID])
	if empty.x != empty.rect.X {
		t.Fatal("empty heading still reserves number space")
	}
	assertHeading(3, "1.1 Tests", true)
}

func TestHasManualHeadingNumber(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		// Positive: Arabic single-level and multi-level prefixes.
		{"2. 快速开始", true},
		{"2.快速开始", true},
		{"01. 环境准备", true},
		{"2. Overview", true},
		{"2.", true},
		{"2.1 环境准备", true},
		{"2.1环境准备", true},
		{"2.1. 安装配置", true},
		{"2.1.3 架构设计", true},
		{"10.2.1 Overview", true},
		{"2.1: Overview", true},
		{"2.1：环境准备", true},
		{"2.1、环境准备", true},
		{"2.1) 环境准备", true},
		{"2.1）环境准备", true},
		{"2.1 - 概述", true},
		{"2.1", true},
		{"1、背景", true},
		{"01、总览", true},
		{"1) 准备", true},
		{"1)准备", true},
		{"1）准备", true},
		{"(1) 步骤", true},
		{"(1)步骤", true},
		{"（1）步骤", true},
		{"（12）概述", true},
		{"  2.1 环境准备", true},

		// Positive: Chinese numeral and ordinal chapter prefixes.
		{"一、总览", true},
		{"十二、附录", true},
		{"（一）总则", true},
		{"(二) 目标", true},
		{"一）原则", true},
		{"一) 原则", true},
		{"第一章 引言", true},
		{"第一章：引言", true},
		{"第 1 章 引言", true},
		{"第2节 环境准备", true},
		{"第 2.1 节 详解", true},
		{"第三部分 附录", true},
		{"第十二篇 总结", true},

		// Negative: plain prose, years, dates, versions, quantities, filenames, IPs.
		{"", false},
		{"   ", false},
		{"项目介绍", false},
		{"功能说明", false},
		{"Chapter", false},
		{"2026 年工作计划", false},
		{"2026. 年度回顾", false},
		{"2026.03 复盘", false},
		{"2026.12.30 日记", false},
		{"2026-12-30 日志", false},
		{"Python 3.12 新特性", false},
		{"v1.0.3 发布说明", false},
		{"0.9.5 更新日志", false},
		{"0.5 小时上手", false},
		{"0. 前言", false},
		{"00. 前言", false},
		{"1.0 正式版", false},
		{"2.0.0 迁移指南", false},
		{"1.05 倍速", false},
		{"01.05 会议纪要", false},
		{"192.168.1.1 服务器配置", false},
		{"3 个实用技巧", false},
		{"10 分钟入门", false},
		{"100% 测试覆盖", false},
		{"42", false},
		{"2.go 文件结构", false},
		{"1.md 说明", false},
		{"2.1.go 源码", false},
		{"2.1-alpha 说明", false},
		{"2.5GB 内存", false},
		{"3.14% 提升", false},
		{"1... 省略号", false},
		{"2.1.. 省略", false},
		{"1、、并列", false},
		{"1.2:30 比例", false},
		{"(1)+2 运算", false},
		{"(1)px", false},
		{"（1）+（2）", false},
		{"一体化设计", false},
		{"一般情况", false},
		{"一", false},
		{"第一次使用", false},
		{"第三方插件", false},
		{"第一步", false},
		{"第0章 无效", false},
		{"第 2.0 节 无效", false},
		{"第 3 章", false},
	}
	for _, tc := range cases {
		if got := hasManualHeadingNumber(tc.text); got != tc.want {
			t.Errorf("hasManualHeadingNumber(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}
}

func TestHeadingNumbersSkipManualPrefixesAndStayContinuous(t *testing.T) {
	const body = "# 产品研发手册\n\n" +
		"## 项目介绍\n\n" +
		"## 2. 快速开始\n\n" +
		"### 2.1 环境准备\n\n" +
		"### 2.2 安装配置\n\n" +
		"## 功能说明\n\n" +
		"## 2026 年工作计划\n\n" +
		"## Python 3.12 新特性\n\n" +
		"## 一、架构总览\n\n" +
		"### 痛点分析\n\n" +
		"## **7. 核心配置**\n\n" +
		"## 第一章 附录\n\n" +
		"## 收尾\n"

	source := "---\narcmd-heading-numbering: true\n---\n\n" + body
	e := New(source)
	tt := ui.NewTester(func() {
		c := ui.Current()
		View(e, Options{Width: c.Size().Get().Width, Theme: c.Theme(), Outline: true, SetOutline: func(bool) {}})
	}, 1400, 900)
	tt.Frame()

	want := []struct {
		index    int
		number   string
		outline  string
		reserved bool
	}{
		{0, "", "产品研发手册", false},
		{1, "1", "1 项目介绍", true},
		{2, "", "2. 快速开始", false},
		{3, "", "2.1 环境准备", false},
		{4, "", "2.2 安装配置", false},
		{5, "3", "3 功能说明", true},
		{6, "4", "4 2026 年工作计划", true},
		{7, "5", "5 Python 3.12 新特性", true},
		{8, "", "一、架构总览", false},
		{9, "6.1", "6.1 痛点分析", true},
		{10, "", "7. 核心配置", false},
		{11, "", "第一章 附录", false},
		{12, "9", "9 收尾", true},
	}

	for _, tc := range want {
		b := e.Doc.Blocks[tc.index]
		if got := e.layoutInputs.headingNumbers[b.ID]; got != tc.number {
			t.Fatalf("heading[%d] %q: headingNumbers = %q, want %q", tc.index, b.VisibleText(), got, tc.number)
		}
		if !tt.HasText(tc.outline) {
			t.Fatalf("outline missing %q: %v", tc.outline, tt.Texts())
		}
		r := e.indexedRow(e.rowIDs[b.ID])
		if got := r.x > r.rect.X; got != tc.reserved {
			t.Fatalf("body heading %q: reserved number space = %v, want %v", b.VisibleText(), got, tc.reserved)
		}
	}

	for _, duplicate := range []string{"2 2. 快速开始", "2.1 2.1 环境准备", "2.2 2.2 安装配置", "6 一、架构总览", "7 7. 核心配置", "8 第一章 附录"} {
		if tt.HasText(duplicate) {
			t.Fatalf("outline duplicated manual heading number %q: %v", duplicate, tt.Texts())
		}
	}

	if got := ExportMarkdown(e.Doc); got != source {
		t.Fatalf("manual heading compatibility rewrote markdown source:\ngot:\n%s\nwant:\n%s", got, source)
	}

	// Vector PDF bookmarks must mirror the same non-duplicated labels.
	const width, height, margin = 520, 720, 72
	opts := Options{Width: width, Theme: ui.LightTheme()}
	tops := e.Paginate(opts, height-2*margin)
	outlines := e.ExportOutlines(tops, height, margin, height)
	if len(outlines) != len(want) {
		t.Fatalf("PDF bookmark count = %d, want %d: %+v", len(outlines), len(want), outlines)
	}
	for i, tc := range want {
		if outlines[i].Title != tc.outline {
			t.Fatalf("PDF bookmark[%d] = %q, want %q", i, outlines[i].Title, tc.outline)
		}
	}
}

func TestHeadingNumberLiveEditTogglesManualPrefix(t *testing.T) {
	e := New("# 手册\n\n## 项目介绍\n\n## 快速开始\n\n## 功能说明\n")
	e.SetHeadingNumbering(true)
	tt := ui.NewTester(func() {
		c := ui.Current()
		View(e, Options{Width: c.Size().Get().Width, Theme: c.Theme(), Outline: true, SetOutline: func(bool) {}})
	}, 1400, 720)
	tt.Frame()

	assertBlock := func(index int, wantNum, wantOutline string, wantReserved bool) {
		t.Helper()
		b := e.Doc.Blocks[index]
		if got := e.layoutInputs.headingNumbers[b.ID]; got != wantNum {
			t.Fatalf("block[%d] %q: number = %q, want %q", index, b.VisibleText(), got, wantNum)
		}
		if !tt.HasText(wantOutline) {
			t.Fatalf("outline missing %q: %v", wantOutline, tt.Texts())
		}
		r := e.indexedRow(e.rowIDs[b.ID])
		if got := r.x > r.rect.X; got != wantReserved {
			t.Fatalf("block[%d] %q: reserved = %v, want %v", index, b.VisibleText(), got, wantReserved)
		}
	}

	assertBlock(1, "1", "1 项目介绍", true)
	assertBlock(2, "2", "2 快速开始", true)
	assertBlock(3, "3", "3 功能说明", true)

	// 1. Typing "2. " at the start of an auto-numbered heading drops the duplicate prefix immediately.
	leaf, _ := e.Engine.LeafByID(e.Doc.Blocks[2].ID)
	e.ReplaceText(&ui.TextInputRange{Start: leaf.Start, End: leaf.Start}, "2. ")
	tt.Frame()
	assertBlock(2, "", "2. 快速开始", false)
	assertBlock(3, "3", "3 功能说明", true)
	if tt.HasText("2 2. 快速开始") {
		t.Fatalf("live edit left duplicated outline label: %v", tt.Texts())
	}

	// 2. Removing "2. " restores the automatic number immediately.
	leaf, _ = e.Engine.LeafByID(e.Doc.Blocks[2].ID)
	e.ReplaceText(&ui.TextInputRange{Start: leaf.Start, End: leaf.Start + 3}, "")
	tt.Frame()
	assertBlock(2, "2", "2 快速开始", true)
	assertBlock(3, "3", "3 功能说明", true)

	// 3. Clearing the heading drops following section numbers, and pasting a manual
	// heading directly into the empty heading advances following section numbers again.
	leaf, _ = e.Engine.LeafByID(e.Doc.Blocks[2].ID)
	e.ReplaceText(&ui.TextInputRange{Start: leaf.Start, End: leaf.End}, "")
	tt.Frame()
	assertBlock(3, "2", "2 功能说明", true)

	leaf, _ = e.Engine.LeafByID(e.Doc.Blocks[2].ID)
	e.ReplaceText(&ui.TextInputRange{Start: leaf.Start, End: leaf.End}, "2. 快速开始")
	tt.Frame()
	assertBlock(2, "", "2. 快速开始", false)
	assertBlock(3, "3", "3 功能说明", true)

	// 4. Clearing a manually numbered heading back to empty decrements following numbers.
	leaf, _ = e.Engine.LeafByID(e.Doc.Blocks[2].ID)
	e.ReplaceText(&ui.TextInputRange{Start: leaf.Start, End: leaf.End}, "")
	tt.Frame()
	assertBlock(3, "2", "2 功能说明", true)
}

func TestHeadingNumbersSkipManualPrefixesInsideToggle(t *testing.T) {
	const md = "---\narcmd-heading-numbering: true\n---\n\n" +
		"# 手册\n\n" +
		"## 概述\n\n" +
		"<details>\n<summary>展开详情</summary>\n\n" +
		"### 1.1 手动子节\n\n" +
		"### 自动子节\n\n" +
		"</details>\n\n" +
		"## 2. 总结\n\n" +
		"## 附录\n"

	doc := ImportMarkdown(md)
	nums := headingNumbers(doc)

	got := map[string]string{}
	var collect func([]*document.Block)
	collect = func(blocks []*document.Block) {
		for _, b := range blocks {
			if b == nil {
				continue
			}
			if b.Kind == "toggle" {
				collect(b.Children)
				continue
			}
			if b.Kind == "heading" {
				got[b.VisibleText()] = nums[b.ID]
			}
		}
	}
	collect(doc.Blocks)

	want := map[string]string{
		"手册":       "",
		"概述":       "1",
		"1.1 手动子节": "",
		"自动子节":     "1.2",
		"2. 总结":    "",
		"附录":       "3",
	}
	for title, wantNum := range want {
		if got[title] != wantNum {
			t.Fatalf("heading %q: got %q, want %q (all=%v)", title, got[title], wantNum, got)
		}
	}
}

func TestPasteSingleLineManualNumberIntoHeading(t *testing.T) {
	e := New("# 手册\n\n## 项目介绍\n\n## 快速开始\n\n## 功能说明\n")
	e.SetHeadingNumbering(true)
	tt := ui.NewTester(func() {
		c := ui.Current()
		View(e, Options{Width: c.Size().Get().Width, Theme: c.Theme(), Outline: true, SetOutline: func(bool) {}})
	}, 1400, 720)
	tt.Frame()
	focus(e, tt)

	// 1. Clear H2 "快速开始" and Cmd+V paste single-line "2. 手动粘贴标题".
	leaf, _ := e.Engine.LeafByID(e.Doc.Blocks[2].ID)
	e.ReplaceText(&ui.TextInputRange{Start: leaf.Start, End: leaf.End}, "")
	tt.Frame()
	if got := e.layoutInputs.headingNumbers[e.Doc.Blocks[3].ID]; got != "2" {
		t.Fatalf("after clearing heading: next number = %q, want 2", got)
	}
	leaf, _ = e.Engine.LeafByID(e.Doc.Blocks[2].ID)
	e.SetSelection(leaf.Start, leaf.End)
	tt.SetClipboard("2. 手动粘贴标题")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()

	b := e.Doc.Blocks[2]
	if b.Kind != "heading" || b.Level != 2 || b.Text() != "2. 手动粘贴标题" {
		t.Fatalf("Cmd+V into empty heading gave kind=%q level=%d text=%q", b.Kind, b.Level, b.Text())
	}
	if got := e.layoutInputs.headingNumbers[b.ID]; got != "" {
		t.Fatalf("pasted manual heading got duplicate auto number %q", got)
	}
	if got := e.layoutInputs.headingNumbers[e.Doc.Blocks[3].ID]; got != "3" {
		t.Fatalf("next heading number after Cmd+V = %q, want 3", got)
	}
	if !tt.HasText("2. 手动粘贴标题") || !tt.HasText("3 功能说明") {
		t.Fatalf("outline out of sync after Cmd+V: %v", tt.Texts())
	}

	// Undo restores the empty heading and decrements the following heading back to 2.
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if e.Doc.Blocks[2].Kind != "heading" || e.Doc.Blocks[2].Text() != "" {
		t.Fatalf("undo did not restore empty heading: %+v", e.Doc.Blocks[2])
	}
	if got := e.layoutInputs.headingNumbers[e.Doc.Blocks[3].ID]; got != "2" {
		t.Fatalf("after undo: next number = %q, want 2", got)
	}

	// 2. Single-line paste with trailing newline and inline bold preserves both heading and bold.
	leaf, _ = e.Engine.LeafByID(e.Doc.Blocks[2].ID)
	e.SetSelection(leaf.Start, leaf.End)
	tt.SetClipboard("2. **快速开始**\n")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	b = e.Doc.Blocks[2]
	if b.Kind != "heading" || b.Level != 2 || b.Text() != "2. 快速开始" {
		t.Fatalf("formatted paste into heading gave kind=%q level=%d text=%q", b.Kind, b.Level, b.Text())
	}
	if len(b.Runs) != 2 || b.Runs[0].Text != "2. " || !b.Runs[1].Style.Bold || b.Runs[1].Text != "快速开始" {
		t.Fatalf("unexpected runs after formatted manual heading paste: %+v", b.Runs)
	}
	if got := e.layoutInputs.headingNumbers[e.Doc.Blocks[3].ID]; got != "3" {
		t.Fatalf("next heading number after formatted paste = %q, want 3", got)
	}

	// 3. Pasting "2. " at the start of a non-empty heading keeps it a heading.
	e2, tt2 := newTester("## 快速开始")
	focus(e2, tt2)
	e2.SetSelection(0, 0)
	tt2.SetClipboard("2. ")
	tt2.Key(ui.Cmd, ui.KeyV)
	tt2.Frame()
	if e2.Doc.Blocks[0].Kind != "heading" || e2.Doc.Blocks[0].Text() != "2. 快速开始" {
		t.Fatalf("prefix paste into heading gave %+v", e2.Doc.Blocks[0])
	}

	// 4. Control: pasting "1. 第一项" into a paragraph still creates an ordered list.
	e3, tt3 := newTester("")
	focus(e3, tt3)
	tt3.SetClipboard("1. 第一项")
	tt3.Key(ui.Cmd, ui.KeyV)
	tt3.Frame()
	if e3.Doc.Blocks[0].Kind != "numbered" || e3.Doc.Blocks[0].Text() != "第一项" {
		t.Fatalf("paragraph numbered paste regressed: %+v", e3.Doc.Blocks[0])
	}

	// 5. Control: pasting a multi-line ordered list into an empty heading still pastes a list.
	e4, tt4 := newTester("## 标题")
	focus(e4, tt4)
	leaf4, _ := e4.Engine.LeafByID(e4.Doc.Blocks[0].ID)
	e4.ReplaceText(&ui.TextInputRange{Start: leaf4.Start, End: leaf4.End}, "")
	tt4.Frame()
	leaf4, _ = e4.Engine.LeafByID(e4.Doc.Blocks[0].ID)
	e4.SetSelection(leaf4.Start, leaf4.End)
	tt4.SetClipboard("1. 第一项\n2. 第二项")
	tt4.Key(ui.Cmd, ui.KeyV)
	tt4.Frame()
	if len(e4.Doc.Blocks) != 2 || e4.Doc.Blocks[0].Kind != "numbered" || e4.Doc.Blocks[1].Kind != "numbered" {
		t.Fatalf("multi-line list paste regressed: %+v", e4.Doc.Blocks)
	}
}

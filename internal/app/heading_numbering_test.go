package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/vault"
)

func TestHeadingNumberingSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render numbered headings")
	a, tt := newTestApp(t)
	const note = "---\narcmd-heading-numbering: true\n---\n\n# 实验记录\n\n## 目的\n\n## 方法\n\n### 材料\n\n### 测试\n\n#### 样本\n"
	if err := vault.Write(root(a), "实验记录.md", note); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("实验记录.md")
	tt.Resize(1360, 860)
	settle(tt)
	if !tt.HasText("2.2.1 样本") {
		t.Fatalf("missing nested heading: %v", tt.Texts())
	}
	savePNG(t, filepath.Join(dir, "heading-numbering.png"), tt)
}

func TestHeadingNumberingCommandPersistsPerDocument(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1360, 860)
	const body = "# Title\n\n## Section\n"
	for _, rel := range []string{"Numbered.md", "Other.md"} {
		if err := vault.Write(root(a), rel, body); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshTree()
	a.open("Numbered.md")
	settle(tt)

	runCommand := func(label string) {
		t.Helper()
		a.openPalette()
		tt.Frame()
		tt.Type("标题编号")
		tt.Frame()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		tt.Advance(autosaveDelay + time.Millisecond)
	}
	checkFile := func(want bool) {
		t.Helper()
		got, err := vault.Read(root(a), "Numbered.md")
		if err != nil || strings.Contains(got, "arcmd-heading-numbering: true") != want || !strings.HasSuffix(got, body) {
			t.Fatalf("saved Markdown = %q, err = %v", got, err)
		}
	}

	runCommand("开启标题编号")
	if !tt.HasText("1 Section") {
		t.Fatalf("numbered heading missing: %v", tt.Texts())
	}
	a.open("Other.md")
	settle(tt)
	checkFile(true)
	if !tt.HasText("Section") || tt.HasText("1 Section") {
		t.Fatalf("numbering leaked to a different document: %v", tt.Texts())
	}
	a.open("Numbered.md")
	settle(tt)
	if !tt.HasText("1 Section") {
		t.Fatalf("numbering missing after reopening: %v", tt.Texts())
	}
	runCommand("关闭标题编号")
	a.open("Other.md")
	settle(tt)
	checkFile(false)
}

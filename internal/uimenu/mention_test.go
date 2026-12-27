package uimenu

import (
	"regexp"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestRenameInputMentionAfterChinese(t *testing.T) {
	draft := "周报"
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Gap(10)).Children(func() {
			RenameInput(&draft, func() {}, func() {}, func() {}).Label("Name")
			ui.Button("Other")
		})
	}, 520, 420)
	tt.Frame()
	if err := tt.Focus("Name"); err != nil {
		t.Fatal(err)
	}
	tt.Type("@")
	tt.Frame()
	if !tt.HasText("今天") {
		t.Fatalf("mention list did not open after Chinese text; draft = %q", draft)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	want := regexp.MustCompile(`^周报\d{4}-\d{2}-\d{2} \d{2}-\d{2}-\d{2}$`)
	if !want.MatchString(draft) {
		t.Fatalf("picking today inserted %q, want 周报 plus yyyy-mm-dd hh-mm-ss", draft)
	}
}

func TestRenameInputMentionPicksTomorrow(t *testing.T) {
	draft := "计划"
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Gap(10)).Children(func() {
			RenameInput(&draft, func() {}, func() {}, func() {}).Label("Name")
		})
	}, 520, 420)
	tt.Frame()
	if err := tt.Focus("Name"); err != nil {
		t.Fatal(err)
	}
	tt.Type("@")
	tt.Frame()
	if !tt.HasText("明天") {
		t.Fatalf("mention list did not open; draft = %q", draft)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	want := regexp.MustCompile(`^计划\d{4}-\d{2}-\d{2}$`)
	if !want.MatchString(draft) {
		t.Fatalf("picking tomorrow inserted %q, want 计划 plus yyyy-mm-dd", draft)
	}
}

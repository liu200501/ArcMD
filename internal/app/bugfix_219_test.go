package app

import (
	"testing"

	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

func TestSidebarF2RenamesSingleSelectedDocument(t *testing.T) {
	a, tt := newTestApp(t)
	settle(tt)
	if err := tt.Click("Ideas"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	tt.Key(0, ui.KeyF2)
	settle(tt)
	if a.renaming == "" || !tt.Focused("名称") {
		t.Fatalf("F2 on selected sidebar document did not start renaming: renaming=%q focused=%v", a.renaming, tt.Focused("名称"))
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("计划")
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if _, err := vault.Read(root(a), "Journal/计划.md"); err != nil {
		t.Fatalf("F2 rename did not write Journal/计划.md: %v", err)
	}
	if _, err := vault.Read(root(a), "Journal/Ideas.md"); err == nil {
		t.Fatal("old Journal/Ideas.md still exists after F2 rename")
	}
}

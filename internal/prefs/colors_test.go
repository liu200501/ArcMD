package prefs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInlineColorPresetsIsolateBadSlots(t *testing.T) {
	store := Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	data := []byte(`{"version":1,"noAutoPair":true,"inlineColorPresets":{"1":{"color":""},"2":{"highlight":42},"3":{"highlight":"light-blue"},"5":{"color":"red"}}}`)
	if err := os.WriteFile(store.Path, data, 0600); err != nil {
		t.Fatal(err)
	}
	p, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(p); err != nil {
		t.Fatal(err)
	}
	p, err = store.Load()
	if err != nil {
		t.Fatal(err)
	}
	first, third := p.InlineColorPresets[1], p.InlineColorPresets[3]
	if !p.NoAutoPair || len(p.InlineColorPresets) != 2 || first.Color == nil || *first.Color != "" || first.Background != nil || third.Color != nil || third.Background == nil || *third.Background != "light-blue" {
		t.Fatalf("预设未保留清除和不修改的区别：%+v", p.InlineColorPresets)
	}
}

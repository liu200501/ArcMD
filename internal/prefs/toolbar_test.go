package prefs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDocumentToolbarUpgrade(t *testing.T) {
	const defaults = "format read-only git comments qa"
	for _, tc := range []struct{ name, fields, want string }{
		{"install", "", defaults},
		{"absent", "{}", defaults},
		{"null", `{"toolbarItems":null}`, defaults},
		{"empty", `{"toolbarItems":[]}`, defaults},
		{"unknown", `{"toolbarItems":["TABLE","unknown"]}`, defaults},
		{"dividers only", `{"toolbarItems":["separator","separator"]}`, defaults},
		{"custom", `{"toolbarItems":["table","code-block","separator","link","image"]}`, "table code-block separator link image separator " + defaults},
		{"repeated", `{"toolbarItems":["table","separator","separator","link","table","unknown"]}`, "table separator separator link separator " + defaults},
		{"boundary", `{"toolbarItems":["source","separator","separator","unknown","source"]}`, "source separator separator " + defaults},
		{"partial", `{"toolbarItems":["git","table","git"]}`, "git table separator format read-only comments qa"},
		{"version alone", `{"toolbarItems":["format","read-only","git","comments","qa"]}`, defaults},
		{"cleared", `{"toolbarVersion":1}`, ""},
		{"explicit empty", `{"toolbarVersion":1,"toolbarItems":[]}`, ""},
		{"new dividers", `{"toolbarVersion":1,"toolbarItems":["separator","separator"]}`, "separator separator"},
		{"removed defaults", `{"toolbarVersion":1,"toolbarItems":["page-width","git","separator","separator","git","unknown","bold"]}`, "page-width git separator separator bold"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
			if tc.fields != "" {
				raw := `{"version":1,"noDefaultTitle":true`
				if tc.fields != "{}" {
					raw += "," + tc.fields[1:]
				} else {
					raw += "}"
				}
				if err := os.WriteFile(s.Path, []byte(raw), 0600); err != nil {
					t.Fatal(err)
				}
			}
			want := strings.Fields(tc.want)
			for round := range 2 {
				p, err := s.LoadWithDocumentToolbar()
				if err != nil {
					t.Fatal(err)
				}
				if p.ToolbarVersion != 1 || !slices.Equal(p.ToolbarItems, want) || p.NoDefaultTitle != (tc.fields != "") {
					t.Fatalf("round %d: version %d items %v, want %v", round, p.ToolbarVersion, p.ToolbarItems, want)
				}
				// Check the upgrade itself persisted the marker before an explicit save.
				data, err := os.ReadFile(s.Path)
				if err != nil {
					t.Fatal(err)
				}
				var disk Prefs
				if err := json.Unmarshal(data, &disk); err != nil || disk.ToolbarVersion != 1 {
					t.Fatalf("missing version: %v", err)
				}
				if round == 0 && !strings.Contains(tc.fields, "toolbarVersion") && !slices.Equal(disk.ToolbarItems, want) {
					t.Fatalf("saved %v, want %v", disk.ToolbarItems, want)
				}
				if err := s.Save(p); err != nil {
					t.Fatal(err)
				}
				loaded, err := s.Load()
				if err != nil || loaded.ToolbarVersion != 1 || !slices.Equal(loaded.ToolbarItems, want) {
					t.Fatalf("round %d failed to round trip: %v", round, err)
				}
			}
		})
	}
}

func TestDocumentToolbarClearAndRestore(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	p, err := s.Load()
	if err != nil || p.ToolbarVersion != 0 || len(p.ToolbarItems) != 0 {
		t.Fatalf("ordinary load upgraded toolbar: %v", err)
	}
	if _, err := os.Stat(s.Path); !os.IsNotExist(err) {
		t.Fatal("ordinary load created preferences")
	}
	p, err = s.LoadWithDocumentToolbar()
	if err != nil {
		t.Fatal(err)
	}
	p.ToolbarItems = nil
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	p, err = s.LoadWithDocumentToolbar()
	if err != nil || len(p.ToolbarItems) != 0 {
		t.Fatalf("cleared layout was reset: %v", err)
	}
	p.ToolbarItems = DefaultDocumentToolbar()
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	restored, err := s.LoadWithDocumentToolbar()
	if err != nil || !slices.Equal(restored.ToolbarItems, DefaultDocumentToolbar()) {
		t.Fatalf("restore failed: %v", err)
	}
	p.ToolbarItems[0] = "table"
	if DefaultDocumentToolbar()[0] != "format" {
		t.Fatal("shared default layout")
	}
}

func TestDocumentToolbarReadProtection(t *testing.T) {
	for _, raw := range []string{`{"version":`, `{"version":2}`, `{"version":1,"toolbarVersion":2}`, `{"version":1,"toolbarVersion":-1}`, `{"version":1,"toolbarItems":42}`} {
		s := Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
		if err := os.WriteFile(s.Path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.LoadWithDocumentToolbar(); err == nil {
			t.Fatalf("accepted %s", raw)
		}
		data, err := os.ReadFile(s.Path)
		if err != nil || string(data) != raw {
			t.Fatalf("changed unreadable preferences: %v", err)
		}
	}
}

func TestDocumentToolbarUpgradeRetry(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(dir, nil, 0600); err != nil {
		t.Fatal(err)
	}
	s := Store{Path: filepath.Join(dir, "prefs.json")}
	p := &Prefs{Version: CurrentVersion, ToolbarItems: []string{"table"}}
	if got, err := s.upgradeToolbar(p, []byte(`{"version":1,"toolbarItems":["table"]}`)); err == nil || got == nil || got.ToolbarVersion != 1 || p.ToolbarVersion != 0 || !slices.Equal(p.ToolbarItems, []string{"table"}) {
		t.Fatal("failed save lost the retryable layout or modified the original")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := s.upgradeToolbar(p, []byte(`{"version":1,"toolbarItems":["table"]}`)); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil || got.ToolbarVersion != 1 || !slices.Equal(got.ToolbarItems, strings.Fields("table separator format read-only git comments qa")) {
		t.Fatalf("retry failed: %v", err)
	}
}

func TestDocumentToolbarCurrentLayoutDoesNotRewrite(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	const raw = `{"version":1,"toolbarVersion":1,"toolbarItems":["source"]}`
	if err := os.WriteFile(s.Path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := s.LoadWithDocumentToolbar(); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(s.Path)
	if err != nil || string(data) != raw {
		t.Fatal("current layout was rewritten")
	}
}

func TestSetDocumentToolbarVersionAndOrder(t *testing.T) {
	p := &Prefs{ToolbarItems: DefaultDocumentToolbar()}
	if !p.SetDocumentToolbar(DefaultDocumentToolbar()) || p.ToolbarVersion != 1 {
		t.Fatal("same list still needs its version")
	}
	if p.SetDocumentToolbar(DefaultDocumentToolbar()) {
		t.Fatal("saved unchanged toolbar again")
	}
	items := strings.Fields("page-width separator separator qa format qa invalid")
	if !p.SetDocumentToolbar(items) || !slices.Equal(p.ToolbarItems, items[:5]) {
		t.Fatalf("order = %v", p.ToolbarItems)
	}
	items[0] = "table"
	if p.ToolbarItems[0] != "page-width" {
		t.Fatal("preferences retained the caller's slice")
	}
}

func TestDocumentToolbarUpgradePreservesOtherSettings(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	const old = `{"version":1,"ai":{"acpEnvRef":"offline-demo","extra":true},"unknown":9007199254740993,"ToolbarItems":["table"],"ToolbarVersion":0}`
	if err := os.WriteFile(s.Path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := s.LoadWithDocumentToolbar()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(s.Path)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["unknown"]) != "9007199254740993" || !strings.Contains(string(fields["ai"]), `"extra": true`) || fields["ToolbarItems"] != nil || fields["ToolbarVersion"] != nil {
		t.Fatalf("unexpected migration: %s", raw)
	}
	if err := s.secrets().Set("acp-env-offline-demo", []byte(`{"TEST":"restored"}`)); err != nil {
		t.Fatal(err)
	}
	again, err := s.LoadWithDocumentToolbar()
	if err != nil {
		t.Fatal(err)
	}
	if again.AI.ACPEnv["TEST"] != "restored" || again.ToolbarVersion != 1 || !slices.Equal(again.ToolbarItems, p.ToolbarItems) {
		t.Fatal("credential or migrated toolbar did not survive reload")
	}
}

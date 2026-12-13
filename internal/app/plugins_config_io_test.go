package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/plugin"
)

func TestPluginConfigExportImportValues(t *testing.T) {
	p := &plugin.Installed{Manifest: &plugin.Manifest{
		ID:      "dev.arcmd.test",
		Version: "1.2.3",
		Contributes: plugin.Contributes{Settings: []plugin.SettingField{
			{ID: "url", Type: "string"},
			{ID: "on", Type: "bool"},
			{ID: "mode", Type: "segmented", Options: []plugin.SettingOption{{Value: "a", Label: "A"}, {Value: "b", Label: "B"}}},
			{ID: "spaces", Type: "spaces"},
			{ID: "token", Type: "secret"},
		}},
	}}
	cfg := map[string]any{
		"url": "https://example.com", "on": true, "mode": "b",
		"spaces": []string{"s1", "s2"}, "token": "must-not-leave", "junk": 1,
	}

	data, err := pluginConfigExport(p, cfg)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		ID     string         `json:"id"`
		Values map[string]any `json:"values"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.ID != p.Manifest.ID {
		t.Fatalf("export id = %q", doc.ID)
	}
	if _, ok := doc.Values["token"]; ok {
		t.Fatal("export leaked a secret")
	}
	if _, ok := doc.Values["junk"]; ok {
		t.Fatal("export kept an undeclared setting")
	}

	values, n, err := pluginConfigImportedValues(p, data)
	if err != nil {
		t.Fatal(err)
	}
	if n != 4 {
		t.Fatalf("imported %d settings; want 4: %v", n, values)
	}
	if values["url"] != "https://example.com" || values["on"] != true || values["mode"] != "b" {
		t.Fatalf("imported values = %v", values)
	}
	if got, ok := values["spaces"].([]string); !ok || len(got) != 2 || got[0] != "s1" {
		t.Fatalf("imported spaces = %#v", values["spaces"])
	}

	bad := []byte(`{"values":{"url":1,"on":"yes","mode":"z","token":"x","junk":1}}`)
	if values, n, err := pluginConfigImportedValues(p, bad); err != nil || n != 0 {
		t.Fatalf("invalid values accepted: %v, %d, %v", values, n, err)
	}

	flat := []byte(`{"url":"v","on":false}`)
	if values, n, err := pluginConfigImportedValues(p, flat); err != nil || n != 2 || values["url"] != "v" {
		t.Fatalf("flat import = %v, %d, %v", values, n, err)
	}
}

// The plugin settings modal exports to a chosen JSON file and imports it back,
// and the chosen file dialog hooks are the only user interaction.
func TestPluginSettingsExportImportButtons(t *testing.T) {
	a, tt := newTestApp(t)
	installCloudSyncViaUI(t, a, tt)
	p := a.findInstalledPlugin(cloudSyncPluginID)
	if p == nil {
		t.Fatal("cloud sync plugin did not install")
	}
	if err := a.pluginsUI.cfg.Save(p.Manifest, map[string]any{"provider": "s3", "s3Prefix": "Before"}); err != nil {
		t.Fatal(err)
	}
	a.pluginsUI.cachedConfigs[p.Manifest.ID] = map[string]any{"provider": "s3", "s3Prefix": "Before"}
	a.openPluginSettings(cloudSyncPluginID)
	settle(tt)
	if !tt.HasText("导出配置…") || !tt.HasText("导入配置…") {
		t.Fatalf("settings modal has no export/import buttons: %q", tt.Texts())
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "cloud-sync-config.json")
	a.saveImageDialog = func(_ string, done func(string)) { done(path) }
	if err := tt.Click("导出配置…"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), "Before") {
		t.Fatalf("exported file = %q, err=%v", raw, err)
	}

	// Change the live setting, then import the exported file to restore it.
	if err := a.pluginsUI.cfg.Save(p.Manifest, map[string]any{"provider": "s3", "s3Prefix": "After"}); err != nil {
		t.Fatal(err)
	}
	a.pluginsUI.cachedConfigs[p.Manifest.ID] = map[string]any{"provider": "s3", "s3Prefix": "After"}
	a.openPluginSettings(cloudSyncPluginID)
	settle(tt)
	a.pickFiles = func(done func([]string)) { done([]string{path}) }
	if err := tt.Click("导入配置…"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if got := a.pluginConfig(p)["s3Prefix"]; got != "Before" {
		t.Fatalf("imported s3Prefix = %v; want Before", got)
	}
}

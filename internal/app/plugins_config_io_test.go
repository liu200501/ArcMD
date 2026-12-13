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
// The library toolbar exports every installed plugin's settings into one JSON
// file and imports them all back from that file.
func TestPluginConfigExportImportAll(t *testing.T) {
	a, _ := newTestApp(t)
	syncP := &plugin.Installed{Manifest: &plugin.Manifest{
		ID: cloudSyncPluginID, Version: "2.1.3",
		Contributes: plugin.Contributes{Settings: []plugin.SettingField{
			{ID: "provider", Type: "segmented", Options: []plugin.SettingOption{{Value: "s3", Label: "S3"}, {Value: "webdav", Label: "WebDAV"}}},
			{ID: "s3Prefix", Type: "string"},
			{ID: "s3SecretKey", Type: "secret"},
		}},
	}}
	imgP := &plugin.Installed{Manifest: &plugin.Manifest{
		ID: imageHostPluginID, Version: "2.1.3",
		Contributes: plugin.Contributes{Settings: []plugin.SettingField{
			{ID: "autoUpload", Type: "bool"},
			{ID: "s3Prefix", Type: "string"},
		}},
	}}
	a.installed = []*plugin.Installed{syncP, imgP}
	a.pluginsUI.cfg = &plugin.ConfigStore{Dir: t.TempDir()}
	a.pluginsUI.cachedConfigs = map[string]map[string]any{}
	save := func(p *plugin.Installed, cfg map[string]any) {
		t.Helper()
		if err := a.pluginsUI.cfg.Save(p.Manifest, cfg); err != nil {
			t.Fatal(err)
		}
		a.pluginsUI.cachedConfigs[p.Manifest.ID] = cfg
	}
	save(syncP, map[string]any{"provider": "webdav", "s3Prefix": "Cloud", "s3SecretKey": "must-not-leave"})
	save(imgP, map[string]any{"autoUpload": true, "s3Prefix": "Images"})

	data, err := a.pluginConfigExportAll()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "must-not-leave") {
		t.Fatal("global export leaked a secret")
	}
	var doc struct {
		Plugins map[string]struct {
			Values map[string]any `json:"values"`
		} `json:"plugins"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc.Plugins[cloudSyncPluginID]; !ok {
		t.Fatalf("export missing cloud sync: %s", data)
	}
	if _, ok := doc.Plugins[imageHostPluginID]; !ok {
		t.Fatalf("export missing image host: %s", data)
	}
	if _, ok := doc.Plugins[cloudSyncPluginID].Values["s3SecretKey"]; ok {
		t.Fatal("export kept a secret field")
	}

	// Change both configs, then import the single file to restore them.
	save(syncP, map[string]any{"provider": "s3", "s3Prefix": "Changed"})
	save(imgP, map[string]any{"autoUpload": false, "s3Prefix": "Changed"})

	plugins, fields, err := a.pluginConfigImportAll(data)
	if err != nil {
		t.Fatal(err)
	}
	if plugins != 2 || fields != 4 {
		t.Fatalf("imported %d plugins / %d fields; want 2 / 4", plugins, fields)
	}
	if got := a.pluginConfig(syncP)["s3Prefix"]; got != "Cloud" {
		t.Fatalf("cloud sync s3Prefix = %v; want Cloud", got)
	}
	if got := a.pluginConfig(syncP)["provider"]; got != "webdav" {
		t.Fatalf("cloud sync provider = %v; want webdav", got)
	}
	if got := a.pluginConfig(imgP)["s3Prefix"]; got != "Images" {
		t.Fatalf("image host s3Prefix = %v; want Images", got)
	}
	if got := a.pluginConfig(imgP)["autoUpload"]; got != true {
		t.Fatalf("image host autoUpload = %v; want true", got)
	}

	// A single plugin's export imports through the same global entry point.
	single, err := pluginConfigExport(syncP, map[string]any{"provider": "webdav", "s3Prefix": "Solo"})
	if err != nil {
		t.Fatal(err)
	}
	save(syncP, map[string]any{"provider": "s3", "s3Prefix": "Changed"})
	if plugins, _, err := a.pluginConfigImportAll(single); err != nil || plugins != 1 {
		t.Fatalf("single import = %d, %v", plugins, err)
	}
	if got := a.pluginConfig(syncP)["s3Prefix"]; got != "Solo" {
		t.Fatalf("single import s3Prefix = %v; want Solo", got)
	}
}

// Every sync provider shares one category, image hosts another.
func TestPluginCategoryGrouping(t *testing.T) {
	if got := pluginCategoryOf("", "cloud", cloudSyncPluginID); got != plugin.CategorySync {
		t.Fatalf("cloud sync category = %q", got)
	}
	if got := pluginCategoryOf("", "cloud", githubSyncPluginID); got != plugin.CategorySync {
		t.Fatalf("github sync category = %q", got)
	}
	if got := pluginCategoryOf("", "image", imageHostPluginID); got != plugin.CategoryImage {
		t.Fatalf("image host category = %q", got)
	}
	if got := pluginCategoryOf("", "", "dev.example.other"); got != "" {
		t.Fatalf("unknown category = %q", got)
	}
	if pluginCategoryLabel(plugin.CategorySync) != "同步" || pluginCategoryLabel(plugin.CategoryImage) != "图床" {
		t.Fatalf("category labels = %q / %q", pluginCategoryLabel(plugin.CategorySync), pluginCategoryLabel(plugin.CategoryImage))
	}
}

func TestPluginListGroupsByCategory(t *testing.T) {
	a, tt := newTestApp(t)
	a.openPlugins()
	settle(tt)
	// openPlugins reloads installed plugins from disk; set the ones under test
	// afterwards and bump the list revision so the cards rebuild.
	a.installed = []*plugin.Installed{
		{Enabled: true, Manifest: &plugin.Manifest{ID: cloudSyncPluginID, Name: "云端同步", Version: "2.1.3", Icon: "cloud", Runtime: plugin.RuntimeWASM, Main: "plugin.wasm", Category: plugin.CategorySync}},
		{Enabled: true, Manifest: &plugin.Manifest{ID: imageHostPluginID, Name: "图床上传", Version: "2.1.3", Icon: "image", Runtime: plugin.RuntimeWASM, Main: "plugin.wasm", Category: plugin.CategoryImage}},
	}
	a.pluginsUI.catalogRevision++
	a.modelChanged()
	settle(tt)
	if !tt.HasText("同步") || !tt.HasText("图床") {
		t.Fatalf("category headers missing: %q", tt.Texts())
	}
}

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

package app

import (
	"testing"

	"github.com/Ciao1019/ArcMD/internal/plugin"
)

func TestCloudDiscoveryPreservesBindableFolderNames(t *testing.T) {
	a, tt := newTestApp(t)
	installCloudSyncViaUI(t, a, tt)
	p := a.findInstalledPlugin(cloudSyncPluginID)
	p.Manifest.Contributes.Commands = append(p.Manifest.Contributes.Commands, plugin.Command{ID: "list-remote-spaces", Hidden: true})
	ss := &a.pluginsUI.settings
	const notice = "已跳过 2 个目录，云同步插件无法按原名关联。"
	items := []remoteSpaceItem{{Folder: "Work:2026", Name: "Project"}, {Folder: "Work-2026", Name: "Work"}, {Folder: " Archive. ", Name: "Archive"}}
	data := map[string]any{"remoteSpaces": items}
	a.applyCloudDiscoveryResult(data)
	tt.Frame()
	if len(ss.remoteSpaces) != 1 || ss.remoteSpaces[0].Folder != "Work-2026" || !tt.HasText(notice) {
		t.Fatalf("previous plugin shows %+v; notice present = %v", ss.remoteSpaces, tt.HasText(notice))
	}
	if a.canBindCloudFolder("", items[0]) || !a.canBindCloudFolder("", items[1]) {
		t.Fatal("previous plugin can select a folder it rewrites")
	}
	data["exactRemoteFolderNames"] = true
	a.applyCloudDiscoveryResult(data)
	tt.Frame()
	if len(ss.remoteSpaces) != len(items) || tt.HasText(notice) {
		t.Fatalf("exact names result = %+v; notice present = %v", ss.remoteSpaces, tt.HasText(notice))
	}
	for _, item := range items {
		if !a.canBindCloudFolder("", item) {
			t.Fatalf("cannot bind %q", item.Folder)
		}
		vals := map[string]any{}
		setPluginSpaceBinding(vals, "new", item.Folder, "")
		if got := pluginSpaceBindingsMap(vals)["new"].RemoteFolder; got != item.Folder {
			t.Fatalf("persisted folder = %q, want %q", got, item.Folder)
		}
	}
}

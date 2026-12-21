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

func TestCloudRememberedAutomaticFolderAfterRename(t *testing.T) {
	a, _ := newTestApp(t)
	renamed := a.state.ActiveSpace()
	renamed.Name = "BB"
	other := a.state.Add("AA", t.TempDir())
	ss := &a.pluginsUI.settings
	ss.values = map[string]any{"spaces": []string{renamed.ID, other.ID}}
	ss.open, ss.pluginID = true, cloudSyncPluginID
	items := []remoteSpaceItem{{Folder: "AA", Name: "BB", RemoteID: renamed.ID}, {Folder: "Other"}}
	data := map[string]any{"remoteSpaces": items, "exactRemoteFolderNames": true, "automaticSpaceFolders": map[string]any{renamed.ID: "AA", other.ID: "../invalid"}}
	a.applyCloudDiscoveryResult(data)
	a.ensureSpacesViewCache()
	if ss.cachedLocalFolders[renamed.ID] != "AA" || ss.cachedLocalFolders[other.ID] != "AA-"+other.ID[:6] || len(ss.cachedUnpulled) != 1 || ss.cachedUnpulled[0].Folder != "Other" {
		t.Fatalf("automatic folders = %v, unpulled = %v", ss.cachedLocalFolders, ss.cachedUnpulled)
	}
	if a.canBindCloudFolder(other.ID, items[0]) || !a.canBindCloudFolder(renamed.ID, items[0]) || len(pluginSpaceBindingsMap(ss.values)) != 0 {
		t.Fatal("automatic folder should be reserved without altering explicit bindings")
	}
	setPluginSpaceBinding(ss.values, renamed.ID, "Other", "")
	ss.spacesViewDirty = true
	a.ensureSpacesViewCache()
	if ss.cachedFolderOwners["Other"] != renamed.ID || ss.cachedFolderOwners["AA"] != other.ID {
		t.Fatal("an explicit binding must override automatic discovery")
	}
	a.invalidateCloudDiscovery()
	if ss.autoCloudFolders != nil {
		t.Fatal("old connection retained its automatic mappings")
	}
	setPluginSpaceBinding(ss.values, renamed.ID, "", "")
	a.applyCloudDiscoveryResult(data)
	a.applyCloudDiscoveryResult(map[string]any{"remoteSpaces": items})
	a.ensureSpacesViewCache()
	if ss.cachedLocalFolders[renamed.ID] != "BB" || ss.autoCloudFolders != nil {
		t.Fatal("a previous plugin version must still map by name")
	}
}

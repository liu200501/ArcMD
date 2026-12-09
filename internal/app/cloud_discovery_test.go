package app

import (
	"testing"

	"github.com/Ciao1019/ArcMD/internal/plugin"
)

func TestLegacyCloudSyncKeepsLocalSyncControls(t *testing.T) {
	a, tt := newTestApp(t)
	installCloudSyncViaUI(t, a, tt)
	if !tt.HasText(a.state.ActiveSpace().Name) || !tt.HasText("当前版本的云同步插件仅支持同步本机空间。") {
		t.Fatalf("legacy plugin settings missing local space or capability notice: %q", tt.Texts())
	}
	if tt.HasText("仅在云端的空间") || tt.HasText("刷新云端") {
		t.Fatal("legacy plugin exposes remote discovery controls")
	}
	for _, action := range a.actions() {
		if action.title == "从云端拉取空间…" {
			t.Fatal("palette offers discovery with an unsupported plugin")
		}
	}
}

func TestCloudDiscoveryIgnoresStaleConnectionsAndDialogs(t *testing.T) {
	a, tt := newTestApp(t)
	installCloudSyncViaUI(t, a, tt)
	p := a.findInstalledPlugin(cloudSyncPluginID)
	p.Manifest.Contributes.Commands = append(p.Manifest.Contributes.Commands, plugin.Command{ID: "list-remote-spaces", Hidden: true})
	discovery := &multiDeviceMockInstance{}
	a.pluginsUI.instances[p.Manifest.ID] = discovery
	callbacks := make(chan func(), 1)
	a.runAsync = func(fn func()) { callbacks <- fn }
	a.pluginsUI.sync = false
	a.search.async = true

	ss := &a.pluginsUI.settings
	*ss.segBufs["provider"] = 1
	*ss.strBufs["webdavURL"] = "https://old.example.invalid"
	a.savePluginSettings()
	discovery.remoteSpaces = []remoteSpaceItem{{Folder: "obsolete list"}}
	a.openPluginSettings(cloudSyncPluginID)
	oldList := <-callbacks
	discovery.remoteSpaces = []remoteSpaceItem{{Folder: "obsolete test"}}
	a.runPluginCommand(p, "test-connection", nil, true)
	oldTest := <-callbacks

	// Saving a new server clears its predecessor's choices and releases the refresh control.
	*ss.strBufs["webdavURL"] = "https://new.example.invalid"
	a.savePluginSettings()
	if ss.remoteSpacesLoaded || ss.remoteSpacesLoading || len(ss.remoteSpaces) > 0 {
		t.Fatal("old connection's discovery state survived the change")
	}
	discovery.remoteSpaces = []remoteSpaceItem{{Folder: "current"}}
	a.fetchCloudSyncRemoteSpaces(true)
	(<-callbacks)()
	oldTest()
	oldList()
	if len(ss.remoteSpaces) != 1 || ss.remoteSpaces[0].Folder != "current" {
		t.Fatalf("displayed spaces = %+v", ss.remoteSpaces)
	}

	// Reopening the same account starts a new request, even though its settings are unchanged.
	discovery.remoteSpaces = []remoteSpaceItem{{Folder: "previous dialog"}}
	a.fetchCloudSyncRemoteSpaces(true)
	oldDialog := <-callbacks
	ss.open = false
	discovery.remoteSpaces = []remoteSpaceItem{{Folder: "reopened"}}
	a.openPluginSettings(cloudSyncPluginID)
	reopened := <-callbacks
	oldDialog()
	if !ss.remoteSpacesLoading || ss.remoteSpacesLoaded {
		t.Fatalf("old dialog completed active discovery: %+v", ss.remoteSpaces)
	}
	reopened()
	if len(ss.remoteSpaces) != 1 || ss.remoteSpaces[0].Folder != "reopened" {
		t.Fatalf("reopened spaces = %+v", ss.remoteSpaces)
	}

	// With a resolved list on screen, editing just the remote root also makes it unavailable.
	*ss.strBufs["webdavRoot"] = "second-root"
	a.savePluginSettings()
	if ss.remoteSpacesLoaded || len(ss.remoteSpaces) > 0 {
		t.Fatal("stale folders remained selectable after editing the root")
	}
}

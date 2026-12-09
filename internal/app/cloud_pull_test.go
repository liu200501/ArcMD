package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/plugin"
	"github.com/Ciao1019/ArcMD/internal/space"
)

func TestCloudPullChecksSelectedFolderBeforeBinding(t *testing.T) {
	a, tt := newTestApp(t)
	installCloudSyncViaUI(t, a, tt)
	p := a.findInstalledPlugin(cloudSyncPluginID)
	p.Manifest.Contributes.Commands = append(p.Manifest.Contributes.Commands, plugin.Command{ID: "list-remote-spaces", Hidden: true})
	dav, srv := newAppDAVServer(t, "alice", "pw")
	mock := &multiDeviceMockInstance{app: a, p: p, dav: dav, srv: srv}
	a.pluginsUI.instances[p.Manifest.ID] = mock
	item := remoteSpaceItem{Folder: "Team", Name: "Team"}
	a.setCloudSyncRemoteSpaces([]remoteSpaceItem{item})
	ss := &a.pluginsUI.settings
	local := a.state.ActiveSpace()
	spaces := len(a.state.Spaces)

	a.pullRemoteSpace(item, local.Root)
	if ss.bindConfirm == nil || ss.bindConfirm.spaceID != local.ID || len(mock.syncedRecords) != 0 {
		t.Fatal("choosing an existing space folder skipped bind confirmation")
	}
	ss.bindConfirm = nil
	a.pullRemoteSpace(item, filepath.Join(local.Root, "notes"))
	if len(a.state.Spaces) != spaces || ss.bindConfirm != nil || len(mock.syncedRecords) != 0 {
		t.Fatal("accepted a folder nested in an existing space")
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "local.md"), []byte("local"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.pullRemoteSpace(item, dir)
	tt.Frame()
	if ss.bindConfirm == nil || ss.bindConfirm.targetRoot != dir || len(a.state.Spaces) != spaces || len(mock.syncedRecords) != 0 {
		t.Fatal("nonempty folder was registered or synced before confirmation")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if a.findSpaceByRoot(dir) != nil {
		t.Fatal("cancel left a new space behind")
	}
	a.pullRemoteSpace(item, dir)
	tt.Frame()
	if err := tt.Click("确认关联并同步"); err != nil {
		t.Fatal(err)
	}
	sp := a.findSpaceByRoot(dir)
	if sp == nil || len(mock.syncedRecords) != 1 || !slices.Equal(mock.syncedRecords[0], []string{sp.ID}) {
		t.Fatalf("confirmed pull did not sync only the selected folder: %v", mock.syncedRecords)
	}
	a.requestBindRemoteSpace(local.ID, item)
	if ss.bindConfirm != nil || len(mock.syncedRecords) != 1 {
		t.Fatal("same remote folder could be bound to two local spaces")
	}
	for _, name := range []string{".", ".."} {
		if parent := filepath.Dir(a.uniqueSpaceRoot(name)); parent != a.defaultSpacesDir() {
			t.Errorf("default folder for %q escaped managed directory: %s", name, parent)
		}
	}
}

func TestCloudBindPreservesModifiedStarter(t *testing.T) {
	a, tt := newTestApp(t)
	installCloudSyncViaUI(t, a, tt)
	// Use a space whose only file is its starter page.
	dir := t.TempDir()
	if err := a.writeStarter(dir, starterFile()); err != nil {
		t.Fatal(err)
	}
	sp := a.state.Add("New", dir)
	a.switchSpace(sp.ID)
	a.open(starterFile())
	item := remoteSpaceItem{Folder: "Team", Name: "Team"}
	a.setCloudSyncRemoteSpaces([]remoteSpaceItem{item})
	ss := &a.pluginsUI.settings
	a.requestBindRemoteSpace(sp.ID, item)
	if ss.bindConfirm == nil || ss.bindConfirm.starterOnly != starterFile() {
		t.Fatal("unchanged starter was not recognized")
	}
	doc := a.doc
	doc.ed.ReplaceText(nil, "unsaved")
	a.confirmCloudBinding(ss.bindConfirm, true)
	if a.doc != doc || !doc.dirty() || ss.bindConfirm == nil || ss.bindConfirm.starterOnly != "" {
		t.Fatal("lost a live edit while confirming starter removal")
	}
	if _, ok := pluginSpaceBindingsMap(ss.values)[sp.ID]; ok {
		t.Fatal("bound a changed starter without the merge confirmation")
	}
	// An external edit after a fresh confirmation must also survive.
	a.closeSpaceStarterIfOpen(sp, starterFile())
	a.requestBindRemoteSpace(sp.ID, item)
	path := filepath.Join(dir, starterFile())
	if err := os.WriteFile(path, []byte("external edit"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.confirmCloudBinding(ss.bindConfirm, true)
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "external edit" {
		t.Fatalf("lost external edit: %q, %v", raw, err)
	}
	if err := a.writeStarter(dir, starterFile()); err != nil {
		t.Fatal(err)
	}
	a.requestBindRemoteSpace(sp.ID, item)
	a.trashFile = func(string) error { return errors.New("read-only") }
	a.confirmCloudBinding(ss.bindConfirm, true)
	cfg, err := a.pluginsUI.cfg.Load(a.findInstalledPlugin(cloudSyncPluginID).Manifest)
	if err != nil || pluginSpaceBindingsMap(cfg)[sp.ID].RemoteFolder != "" {
		t.Fatalf("failed starter removal left a persisted binding: %v, %v", cfg["spaceBindings"], err)
	}
}

func TestCloudAutoMappingAndAppearance(t *testing.T) {
	a, _ := newTestApp(t)
	first := a.state.ActiveSpace()
	first.Name = "Team"
	second := a.state.Add("Team", t.TempDir())
	ss := &a.pluginsUI.settings
	ss.values = map[string]any{"spaces": []string{first.ID, second.ID}}
	a.setCloudSyncRemoteSpaces([]remoteSpaceItem{{Folder: "Team-" + first.ID[:6]}, {Folder: "Team-" + second.ID[:6]}, {Folder: "Team"}})
	a.ensureSpacesViewCache()
	if len(ss.cachedUnpulled) != 1 || ss.cachedUnpulled[0].Folder != "Team" {
		t.Fatalf("cloud-only list for duplicate automatic names: %+v", ss.cachedUnpulled)
	}
	first.SetAttachmentsDir("existing")
	a.applyRemoteSpaceMeta(first, remoteSpaceItem{HasMeta: true, Color: "#112233", AttachmentsDir: "remote"})
	if first.Icon != "" || first.Symbol != "" || !slices.Equal(space.ThemeOf(first).Colors, []string{"#112233"}) || first.AttachmentsDir != "existing" {
		t.Fatalf("appearance sync kept the wrong theme or changed attachment settings: %+v", first)
	}
}

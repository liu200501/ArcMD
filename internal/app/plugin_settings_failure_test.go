package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/plugin"
	"github.com/egoist/mygo/ui"
)

func TestPluginSettingsKeepsPendingSecretOnFailure(t *testing.T) {
	a, tt := newTestApp(t)
	manifest, _, _ := buildMockPluginZip(t, testCloudSyncManifestJSON)
	a.installed = []*plugin.Installed{{Manifest: manifest, Enabled: true}}
	a.pluginsUI.startInstance = func(*plugin.Installed) (plugin.Instance, error) {
		t.Fatal("command started before settings could be saved")
		return nil, errors.New("unexpected start")
	}
	a.qa.secrets = failingSecrets{}
	a.openPluginSettings(manifest.ID)
	a.modelChanged()
	settle(tt)
	ss := &a.pluginsUI.settings
	*ss.secretBufs["webdavPassword"] = "new-password"
	if err := tt.Click("测试连接"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if !ss.open || ss.err != "locked" || *ss.secretBufs["webdavPassword"] != "new-password" {
		t.Fatalf("failed secret save must keep the dialog, error and input (open=%t, err=%q)", ss.open, ss.err)
	}
	a.qa.secrets = memSecrets{}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	key, _ := plugin.SecretKey(manifest.ID, "webdavPassword")
	got, err := a.qa.secrets.Get(key)
	if ss.open || err != nil || string(got) != "new-password" {
		t.Fatalf("retry failed to save the pending secret (open=%t, err=%v)", ss.open, err)
	}
}

func TestCloudPullRollsBackOnPluginStartupFailure(t *testing.T) {
	a, tt := newTestApp(t)
	installCloudSyncViaUI(t, a, tt)
	p := a.findInstalledPlugin(cloudSyncPluginID)
	p.Manifest.Contributes.Commands = append(p.Manifest.Contributes.Commands, plugin.Command{ID: "list-remote-spaces", Hidden: true})
	item := remoteSpaceItem{Folder: "Remote", Name: "Remote"}
	a.setCloudSyncRemoteSpaces([]remoteSpaceItem{item})
	a.closePluginInstance(p.Manifest.ID)
	a.pluginsUI.startInstance = func(*plugin.Installed) (plugin.Instance, error) {
		return nil, errors.New("cannot start plugin")
	}
	count := len(a.state.Spaces)
	a.pullRemoteSpace(item, "")
	st := a.pluginRunState(p.Manifest.ID)
	if len(a.state.Spaces) != count || len(a.pluginsUI.pendingPulls) != 0 || len(a.pluginsUI.settings.pullingFolders) != 0 || st.err == "" {
		t.Fatalf("failed startup left %d spaces, %d pending pulls and status %q", len(a.state.Spaces), len(a.pluginsUI.pendingPulls), st.err)
	}
}

func TestPluginSettingsDiscardAfterSaveFailure(t *testing.T) {
	a, tt := newTestApp(t)
	manifest, _, _ := buildMockPluginZip(t, testCloudSyncManifestJSON)
	a.installed = []*plugin.Installed{{Manifest: manifest, Enabled: true}}
	a.qa.secrets = failingSecrets{}
	a.openPluginSettings(manifest.ID)
	settle(tt)
	*a.pluginsUI.settings.secretBufs["webdavPassword"] = "draft"
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if err := tt.Click("放弃修改并关闭"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.pluginsUI.settings.open {
		t.Fatal("discard did not close settings after save failure")
	}
	a.openPluginSettings(manifest.ID)
	if draft := a.pluginsUI.settings.secretBufs["webdavPassword"]; draft == nil || *draft != "" {
		t.Fatal("discarded secret survived reopening")
	}
}

func TestPluginSettingsPreserveUnreadableConfiguration(t *testing.T) {
	a, tt := newTestApp(t)
	manifest, _, _ := buildMockPluginZip(t, testCloudSyncManifestJSON)
	a.installed = []*plugin.Installed{{Manifest: manifest, Enabled: true}}
	path, err := a.pluginsUI.cfg.SettingsPath(manifest.ID)
	if err != nil {
		t.Fatal(err)
	}
	const broken = `{"spaceBindings":{"local":{"remoteFolder":"Work"}}`
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	a.openPluginSettings(manifest.ID)
	settle(tt)
	if a.pluginsUI.settings.open || !tt.HasText("读取插件设置失败") {
		t.Fatal("unreadable settings should report the read error before opening the editor")
	}
	tt.Key(0, ui.KeyEscape)
	if raw, err := os.ReadFile(path); err != nil || string(raw) != broken {
		t.Fatalf("unreadable settings were overwritten: %q, %v", raw, err)
	}
}

type pullCommand func(plugin.Request) *plugin.Response

func (pullCommand) Close() error { return nil }
func (run pullCommand) Invoke(_ context.Context, req plugin.Request) (*plugin.Response, error) {
	return run(req), nil
}

func TestCloudPullPartialFailureRestoresActiveSplit(t *testing.T) {
	a, tt := newTestApp(t)
	original := a.state.ActiveSpace()
	if err := os.WriteFile(filepath.Join(original.Root, "Second.md"), []byte("# second"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.openSplit(original, "Second.md", false, false)
	group, doc := a.split, a.doc
	if group == nil || doc.rel != "Second.md" {
		t.Fatal("failed to open original split")
	}
	installCloudSyncViaUI(t, a, tt)
	items := []remoteSpaceItem{{Name: "Failed", Folder: "Failed"}, {Name: "Empty", Folder: "Empty"}}
	a.setCloudSyncRemoteSpaces(items)
	var failed, kept string
	a.pluginsUI.instances[cloudSyncPluginID] = pullCommand(func(req plugin.Request) *plugin.Response {
		ids := stringSliceValue(req.Args["spaceIds"])
		if len(ids) != 2 {
			t.Fatalf("pull did not include both spaces: %v", ids)
		}
		failed, kept = ids[0], ids[1]
		a.switchSpace(failed)
		a.pageTrees = map[string]pageTree{failed: {}}
		return &plugin.Response{Status: "同步失败", Data: map[string]any{"syncedSpaceIds": []any{kept}}}
	})
	a.pullAllRemoteSpaces(items)
	settle(tt)
	if a.state.Get(failed) != nil || a.sessions[failed] != nil || a.state.Get(kept) == nil || a.state.ActiveSpace() != original || a.split != group || a.doc != doc {
		t.Fatal("partial failure lost the successful empty space or did not restore the active split")
	}
	if _, ok := a.pageTrees[failed]; ok {
		t.Fatal("removed space still has a cached tree")
	}
	if !tt.HasText("已恢复未拉取状态") || !tt.HasText("已拉取空间「Empty」") {
		t.Fatalf("missing partial pull results: %v", tt.Texts())
	}
	vals, err := a.pluginsUI.cfg.Load(a.findInstalledPlugin(cloudSyncPluginID).Manifest)
	if err != nil {
		t.Fatal(err)
	}
	if b := pluginSpaceBindingsMap(vals); b[failed].RemoteFolder != "" || b[kept].RemoteFolder != "Empty" {
		t.Fatalf("incorrect persisted bindings after partial pull: %+v", b)
	}
	a.requestBindRemoteSpace(kept, items[1])
	if a.pluginsUI.settings.bindConfirm != nil {
		t.Fatal("already-bound folder requested another merge")
	}
}

func TestCloudPullChecksTemplatesInSelectedDirectory(t *testing.T) {
	a, tt := newTestApp(t)
	installCloudSyncViaUI(t, a, tt)
	item := remoteSpaceItem{Folder: "Work", Name: "Work"}
	a.setCloudSyncRemoteSpaces([]remoteSpaceItem{item})
	dir := t.TempDir()
	for _, path := range []string{".arcmd/templates/Note.md", ".arcmd/history/old.md", ".arcmd/meta.json"} {
		name := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a.pluginsUI.pickDir = func(done func(string)) { done(dir) }
	a.pickFolderAndPullRemoteSpace(item)
	settle(tt)
	if bc := a.pluginsUI.settings.bindConfirm; bc == nil || bc.fileCount != 1 || !tt.HasText("确认关联并同步") {
		t.Fatalf("templates should count toward merge confirmation: %+v", bc)
	}
	a.pluginsUI.instances[cloudSyncPluginID] = pullCommand(func(plugin.Request) *plugin.Response {
		return &plugin.Response{Status: "同步失败", Data: map[string]any{"syncedSpaceIds": []any{}}}
	})
	if err := tt.Click("确认关联并同步"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if sp := a.findSpaceByRoot(dir); sp == nil || pluginSpaceBindingsMap(a.pluginsUI.settings.values)[sp.ID].RemoteFolder != "Work" {
		t.Fatal("pull error discarded a space containing local templates")
	}
}

func TestCloudFolderPickerPublishesPendingPullBeforeCompletion(t *testing.T) {
	a, tt := newTestApp(t)
	a.prefs.NoAutosave = true
	caretAtEnd(a, tt)
	tt.Type(" pending edit")
	doc := a.doc
	installCloudSyncViaUI(t, a, tt)
	item := remoteSpaceItem{Folder: "Pending", Name: "Pending"}
	a.setCloudSyncRemoteSpaces([]remoteSpaceItem{item})
	settle(tt)
	dir := t.TempDir()
	var picked func(string)
	a.pluginsUI.pickDir = func(done func(string)) { picked = done }
	a.pickFolderAndPullRemoteSpace(item)

	// A native picker calls back independently of mouse or keyboard events.
	finished := make(chan func(), 1)
	a.search.async = true
	a.runAsync = func(done func()) { finished <- done }
	a.pluginsUI.sync = false
	a.pluginsUI.instances[cloudSyncPluginID] = pullCommand(func(req plugin.Request) *plugin.Response {
		return &plugin.Response{Data: map[string]any{"syncedSpaceIds": req.Args["spaceIds"]}}
	})
	before := a.sidebarRevision
	picked(dir)
	complete := <-finished
	a.search.async = false
	settle(tt)
	if a.sidebarRevision == before || !tt.HasText("正在拉取远端空间「Pending」") {
		t.Fatal("folder-picker callback did not publish the pending pull")
	}
	bind, ok := tt.AccessNamed("关联远端空间")
	if !ok || !bind.Disabled {
		t.Fatal("bind menu should be disabled during a pull")
	}
	if !doc.dirty() {
		t.Fatal("a pull with autosave disabled wrote an unrelated document")
	}
	complete()
	settle(tt)
	if !tt.HasText("已拉取空间「Pending」") {
		t.Fatal("pull completion did not clear pending controls")
	}
}

func TestLegacyCloudPullKeepsEmptySpacesOnAmbiguousBatchFailure(t *testing.T) {
	a, tt := newTestApp(t)
	installCloudSyncViaUI(t, a, tt)
	items := []remoteSpaceItem{{Name: "One", Folder: "One"}, {Name: "Two", Folder: "Two"}}
	a.setCloudSyncRemoteSpaces(items)
	a.pluginsUI.instances[cloudSyncPluginID] = pullCommand(func(req plugin.Request) *plugin.Response {
		return &plugin.Response{Status: "同步失败"}
	})
	count := len(a.state.Spaces)
	a.pullAllRemoteSpaces(items)
	if len(a.state.Spaces) != count+2 || len(pluginSpaceBindingsMap(a.pluginsUI.settings.values)) != 2 ||
		len(a.pluginsUI.pendingPulls) != 0 || a.pluginsUI.settings.lastPulledCount != 0 {
		t.Fatal("host should retain spaces with unknown outcomes without reporting success")
	}
}

func TestCloudPullRollbackRestoresDraftAfterDiskChange(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		removed, watcherNotified bool
	}{
		{"deleted before watcher ran", true, false},
		{"already marked missing", true, true},
		{"already in conflict", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			a.prefs.NoAutosave = true
			sp, draft := a.state.ActiveSpace(), a.doc
			path := filepath.Join(sp.Root, draft.rel)
			caretAtEnd(a, tt)
			tt.Type(" unfinished draft")
			want := draft.text()
			installCloudSyncViaUI(t, a, tt)
			item := remoteSpaceItem{Name: "Failed", Folder: "Failed"}
			a.setCloudSyncRemoteSpaces([]remoteSpaceItem{item})
			const outside = "# external edit\n"
			a.pluginsUI.instances[cloudSyncPluginID] = pullCommand(func(req plugin.Request) *plugin.Response {
				id := stringSliceValue(req.Args["spaceIds"])[0]
				a.switchSpace(id)
				var err error
				if tc.removed {
					err = os.Remove(path)
				} else {
					err = os.WriteFile(path, []byte(outside), 0o600)
				}
				if err != nil {
					t.Fatal(err)
				}
				if tc.watcherNotified {
					a.withDocument(draft, a.checkDisk)
				}
				return &plugin.Response{Status: "同步失败", Data: map[string]any{"syncedSpaceIds": []any{}}}
			})
			a.pullRemoteSpace(item, "")
			if a.state.ActiveSpace() != sp || a.doc != draft || a.session(sp.ID).doc != nil || !draft.dirty() || draft.text() != want {
				t.Fatal("rollback lost the resident draft or its editor")
			}
			if draft.missing != tc.removed || draft.conflict == tc.removed || a.flush() {
				t.Fatal("ordinary save bypassed the disk conflict")
			}
			raw, err := os.ReadFile(path)
			if tc.removed {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("save recreated the deleted file: %v", err)
				}
			} else if err != nil || string(raw) != outside || draft.diskNow != outside {
				t.Fatalf("external text was overwritten: %q, %v", raw, err)
			}
		})
	}
}

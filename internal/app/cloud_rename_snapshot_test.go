package app

import (
	"path/filepath"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/plugin"
	"github.com/egoist/mygo/ui"
)

func TestCloudRenameMappingSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render an automatic folder after rename")
	a, tt := newTestApp(t)
	tt.Resize(1150, 800)
	sp := a.state.ActiveSpace()
	sp.Name = "Research"
	installCloudSyncViaUI(t, a, tt)
	p := a.findInstalledPlugin(cloudSyncPluginID)
	p.Manifest.Contributes.Commands = append(p.Manifest.Contributes.Commands, plugin.Command{ID: "list-remote-spaces", Hidden: true})
	ss := &a.pluginsUI.settings
	*ss.spaceBufs[sp.ID] = true
	a.applyCloudDiscoveryResult(map[string]any{"remoteSpaces": []remoteSpaceItem{{Folder: "Notes", Name: "Research", RemoteID: sp.ID}}, "automaticSpaceFolders": map[string]string{sp.ID: "Notes"}, "exactRemoteFolderNames": true})
	settle(tt)
	for range 5 {
		tt.Scroll(ui.Point{X: 580, Y: 380}, 0, 180)
	}
	settle(tt)
	if err := tt.Click("关联远端空间"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("自动关联（改名保留云端目录）") {
		t.Fatal("could not find the automatic binding choice")
	}
	savePNG(t, filepath.Join(dir, "cloud-rename.png"), tt)
}

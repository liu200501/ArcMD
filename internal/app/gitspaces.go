package app

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/spacegit"
	"github.com/Ciao1019/ArcMD/internal/vault"
)

// gitGlobalKey stands for the shared repository where the ID of a space stands
// for its own.
const gitGlobalKey = "global"

// canonicalPathAny resolves symlinks on p or its nearest existing ancestor so
// paths under macOS /var -> /private/var compare consistently even before a
// child directory is created on disk.
func canonicalPathAny(p string) string {
	if strings.TrimSpace(p) == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	cur := filepath.Clean(p)
	var tail []string
	for {
		if eval, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				eval = filepath.Join(eval, tail[i])
			}
			return eval
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(p)
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

// gitMain returns the folder new spaces go into, where the shared repository is.
func (a *App) gitMain() string {
	if a == nil {
		return ""
	}
	dir := strings.TrimSpace(a.defaultSpacesDir())
	if dir == "" {
		return ""
	}
	return filepath.Clean(dir)
}

// gitShares reports whether root is the shared repository. It has a list of its
// spaces.
func (a *App) gitShares(root string) bool {
	return root != "" && a.gitPanel.way == gitShared && root == a.gitMain()
}

// gitPlaceOf returns the root of the repository that the files of sp belong to,
// whether there is one yet or not, and the folder of sp in it. The folder is ""
// where it is the root itself. A space without a folder has no root.
func (a *App) gitPlaceOf(sp *space.Space) (root, folder string) {
	if a == nil || sp == nil || sp.IsExternal() || sp.TemporarySpace || strings.TrimSpace(sp.Root) == "" {
		return "", ""
	}
	own := filepath.Clean(sp.Root)
	main := a.gitMain()
	if a.gitPanel.way != gitShared || main == "" {
		return own, ""
	}
	switch folder = a.gitFolderOf(sp); folder {
	case "":
		return own, ""
	case ".":
		return main, ""
	}
	return main, folder
}

// gitFolderOf is folderIn for sp in the main folder.
func (a *App) gitFolderOf(sp *space.Space) string {
	// This is asked all the time, and following links takes a while.
	key := [2]string{a.gitMain(), filepath.Clean(sp.Root)}
	folder, known := a.gitPanel.folders[key]
	if !known {
		folder = folderIn(key[0], key[1])
		if a.gitPanel.folders == nil {
			a.gitPanel.folders = map[[2]string]string{}
		}
		a.gitPanel.folders[key] = folder
	}
	return folder
}

// folderIn returns the path of dir in base with slashes, "." when they are the
// same folder and "" when it is not in it.
func folderIn(base, dir string) string {
	base, dir = canonicalPathAny(base), canonicalPathAny(dir)
	if (runtime.GOOS == "darwin" || runtime.GOOS == "windows") && strings.EqualFold(base, dir) {
		return "."
	}
	rel, err := filepath.Rel(base, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return ""
	}
	return strings.Trim(filepath.ToSlash(rel), "/")
}

// gitRoot returns the root of the repository that the panel shows: the one of
// the current space.
func (a *App) gitRoot() string {
	if a == nil || a.state == nil {
		return ""
	}
	if root, _ := a.gitPlaceOf(a.state.ActiveSpace()); root != "" {
		return root
	}
	if a.gitPanel.way == gitShared { // the space has files from many folders
		return a.gitMain()
	}
	return ""
}

// gitSpacePrefix returns the folder of sp in the repository that the panel
// shows, and whether it is in there.
func (a *App) gitSpacePrefix(sp *space.Space) (string, bool) {
	root, folder := a.gitPlaceOf(sp)
	return folder, root != "" && root == a.gitRoot()
}

// gitManagedSpace reports whether sp is in the repository that the panel shows.
func (a *App) gitManagedSpace(sp *space.Space) bool {
	_, ok := a.gitSpacePrefix(sp)
	return ok
}

// gitSpacesIn returns the spaces whose files belong to the repository at root.
func (a *App) gitSpacesIn(root string) []*space.Space {
	if a == nil || a.state == nil || root == "" {
		return nil
	}
	var out []*space.Space
	for _, sp := range a.state.Spaces {
		if at, _ := a.gitPlaceOf(sp); at == root {
			out = append(out, sp)
		}
	}
	return out
}

// gitSpaces returns the spaces in the repository that the panel shows.
func (a *App) gitSpaces() []*space.Space { return a.gitSpacesIn(a.gitRoot()) }

// gitOutside reports whether sp has a repository of its own although the spaces
// share one, because its folder is somewhere else.
func (a *App) gitOutside(sp *space.Space) bool {
	root, _ := a.gitPlaceOf(sp)
	return root != "" && a.gitPanel.way == gitShared && root != a.gitMain()
}

// gitPath joins a path in the folder of a space to that folder.
func gitPath(folder, rel string) string {
	if folder == "" {
		return rel
	}
	return folder + "/" + rel
}

// gitPathIn is the way back.
func gitPathIn(folder, rel string) (string, bool) {
	if folder == "" {
		return rel, true
	}
	return strings.CutPrefix(rel, folder+"/")
}

// gitRepoRel converts a path in sp into one in the repository that the panel
// shows.
func (a *App) gitRepoRel(sp *space.Space, docRel string) (string, bool) {
	folder, ok := a.gitSpacePrefix(sp)
	if !ok {
		return "", false
	}
	clean := strings.TrimPrefix(path.Clean(filepath.ToSlash(docRel)), "./")
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" || clean == "." {
		return folder, folder != ""
	}
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	return gitPath(folder, clean), true
}

// gitResolveRepoPath is the way back: the space a path in the repository is in,
// and the path there. Files beside the spaces, such as .gitignore and the list of
// the spaces, are in none.
func (a *App) gitResolveRepoPath(repoRel string) (*space.Space, string, bool) {
	return a.gitResolveIn(a.gitRoot(), repoRel)
}

func (a *App) gitResolveIn(root, repoRel string) (*space.Space, string, bool) {
	clean := strings.TrimPrefix(path.Clean(filepath.ToSlash(repoRel)), "./")
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return nil, clean, false
	}
	if clean == spacegit.SpacesManifestFile && a.gitShares(root) {
		return nil, clean, false
	}
	// A folder may be spelled in another case where the system does not mind.
	fold := func(s string) string { return s }
	for range 2 {
		var best *space.Space
		var at, in string
		for _, sp := range a.gitSpacesIn(root) {
			_, folder := a.gitPlaceOf(sp)
			if _, ok := gitPathIn(fold(folder), fold(clean)); ok && (best == nil || len(folder) > len(at)) {
				best, at, in = sp, folder, clean
				if folder != "" {
					in = clean[len(folder)+1:]
				}
			}
		}
		if best != nil {
			return best, in, true
		}
		if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
			break
		}
		fold = strings.ToLower
	}
	return nil, clean, false
}

// gitNormalizeRepoRel resolves rel as a repository-relative slash path, falling
// back to prefixing the active managed Space when rel names a path inside it.
func (a *App) gitNormalizeRepoRel(rel string) string {
	clean := strings.TrimPrefix(path.Clean(filepath.ToSlash(rel)), "./")
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" || clean == "." {
		return ""
	}
	if _, _, ok := a.gitResolveRepoPath(clean); ok {
		return clean
	}
	root := a.gitRoot()
	if root != "" {
		if _, ok := a.gitPanel.changeAt[clean]; ok {
			return clean
		}
		if pm := a.gitPanel.snap.PendingMerge; pm != nil {
			for _, cf := range pm.Conflicts {
				if cf.Path == clean {
					return clean
				}
			}
		}
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(clean))); err == nil {
			return clean
		}
	}
	if sp := a.state.ActiveSpace(); a.gitManagedSpace(sp) {
		if prefixed, ok := a.gitRepoRel(sp, clean); ok {
			return prefixed
		}
	}
	return clean
}

// gitOpenRepoFile opens a repository-relative file in its owning Space (or with
// the system default app for root-level repository files).
func (a *App) gitOpenRepoFile(repoRel string) {
	repoRel = a.gitNormalizeRepoRel(repoRel)
	if sp, docRel, ok := a.gitResolveRepoPath(repoRel); ok && sp != nil {
		a.openSpaceFile(sp.ID, docRel)
		return
	}
	if root := a.gitRoot(); root != "" {
		if full, err := vault.Resolve(root, repoRel); err == nil {
			a.openWithDefaultApp(full)
		}
	}
}

// gitDisplayRel names the space instead of its folder where the repository holds
// several.
func (a *App) gitDisplayRel(repoRel string) string {
	sp, docRel, ok := a.gitResolveRepoPath(repoRel)
	if !ok || docRel == repoRel || strings.TrimSpace(sp.Name) == "" {
		return repoRel
	}
	return sp.Name + "/" + docRel
}

// gitFileFolder formats the subtitle line (Space / subfolder · time) for a
// repository-relative file in the Git panel.
func (a *App) gitFileFolder(repoRel, when string) string {
	return gitFolder(a.gitDisplayRel(repoRel), when)
}

func spaceToManifestEntry(sp *space.Space) spacegit.SpaceManifestEntry {
	e := spacegit.SpaceManifestEntry{
		ID:              sp.ID,
		Name:            sp.Name,
		Icon:            sp.Icon,
		Symbol:          sp.Symbol,
		Color:           sp.Color,
		PinsCollapsed:   sp.PinsCollapsed,
		AttachmentsDir:  sp.AttachmentsDir,
		PerDocAssets:    sp.PerDocAssets,
		DocSubdirAssets: sp.DocSubdirAssets,
		AssetsDirName:   sp.AssetsDirName,
	}
	if len(sp.Pins) > 0 {
		e.Pins = slices.Clone(sp.Pins)
	}
	if len(sp.Order) > 0 {
		e.Order = make(map[string][]string, len(sp.Order))
		for k, v := range sp.Order {
			if len(v) > 0 {
				e.Order[k] = slices.Clone(v)
			}
		}
	}
	if len(sp.Sort) > 0 {
		e.Sort = maps.Clone(sp.Sort)
	}
	if sp.Theme != nil {
		e.Theme = &spacegit.SpaceThemeEntry{
			Colors:       slices.Clone(sp.Theme.Colors),
			Appearance:   sp.Theme.Appearance,
			Intensity:    sp.Theme.Intensity,
			Noise:        sp.Theme.Noise,
			TimeGradient: sp.Theme.TimeGradient,
		}
	}
	return e
}

func applyManifestEntryToSpace(sp *space.Space, e spacegit.SpaceManifestEntry) bool {
	before := spaceToManifestEntry(sp)
	if e.Name != "" {
		sp.Name = e.Name
	}
	sp.Icon = e.Icon
	sp.Symbol = e.Symbol
	if e.Color != "" {
		sp.Color = e.Color
	}
	if e.Theme != nil {
		sp.Theme = &space.Theme{
			Colors:       slices.Clone(e.Theme.Colors),
			Appearance:   e.Theme.Appearance,
			Intensity:    e.Theme.Intensity,
			Noise:        e.Theme.Noise,
			TimeGradient: e.Theme.TimeGradient,
		}
	} else {
		sp.Theme = nil
	}
	if len(e.Pins) > 0 {
		sp.Pins = slices.Clone(e.Pins)
	} else {
		sp.Pins = nil
	}
	sp.PinsCollapsed = e.PinsCollapsed
	if len(e.Order) > 0 {
		sp.Order = make(map[string][]string, len(e.Order))
		for k, v := range e.Order {
			sp.Order[k] = slices.Clone(v)
		}
	} else {
		sp.Order = nil
	}
	if len(e.Sort) > 0 {
		sp.Sort = maps.Clone(e.Sort)
	} else {
		sp.Sort = nil
	}
	sp.AttachmentsDir = e.AttachmentsDir
	sp.PerDocAssets = e.PerDocAssets
	sp.DocSubdirAssets = e.DocSubdirAssets
	sp.AssetsDirName = e.AssetsDirName
	after := spaceToManifestEntry(sp)
	b1, _ := spacegit.EncodeSpacesManifest(spacegit.SpacesManifest{Spaces: map[string]spacegit.SpaceManifestEntry{"_": before}})
	b2, _ := spacegit.EncodeSpacesManifest(spacegit.SpacesManifest{Spaces: map[string]spacegit.SpaceManifestEntry{"_": after}})
	return string(b1) != string(b2)
}

func (a *App) buildGitSpacesManifest() spacegit.SpacesManifest {
	m := spacegit.SpacesManifest{
		Version: spacegit.SpacesManifestVersion,
		Spaces:  map[string]spacegit.SpaceManifestEntry{},
	}
	listed, _, _ := spacegit.ReadSpacesManifest(a.gitMain())
	for _, sp := range a.gitSpacesIn(a.gitMain()) {
		_, folder := a.gitPlaceOf(sp)
		if folder == "" {
			continue
		}
		was, known := listed.Spaces[folder]
		if _, err := os.Stat(sp.Root); os.IsNotExist(err) {
			// The open version is from before the space, or the folder is empty,
			// which Git does not keep.
			if known {
				m.Spaces[folder] = was
			}
			continue
		}
		e := spaceToManifestEntry(sp)
		if known {
			// Each computer has an ID and a color of its own for a space until it
			// takes them over. The first to write them down is enough.
			e.ID = was.ID
			if was.Color == "" && reflect.DeepEqual(e.Theme, was.Theme) {
				e.Color = ""
			}
		}
		m.Spaces[folder] = e
	}
	return m
}

// gitBranchOf returns a branch that has the folder of sp, when only the open
// version of the shared repository lacks it.
func (a *App) gitBranchOf(sp *space.Space) string {
	root, folder := a.gitPlaceOf(sp)
	if folder == "" || !a.gitShares(root) {
		return ""
	}
	if _, err := os.Stat(sp.Root); !os.IsNotExist(err) {
		return ""
	}
	return spacegit.BranchWith(root, folder)
}

// gitGoToBranch opens the panel, has the shared repository show the branch with
// a space, and opens that space.
func (a *App) gitGoToBranch(name, id string) {
	from := a.state.Active
	a.gitCommand(func() {
		if a.gitRoot() == a.gitMain() {
			a.gitSwitchBranchAnd(name, func() {
				if a.state.Active == from {
					a.switchSpace(id)
				}
			})
		}
	})
}

// writeGitSpacesManifest writes the list of the spaces in the shared repository.
func (a *App) writeGitSpacesManifest() (bool, error) {
	root := a.gitMain()
	if !a.gitShares(root) {
		return false, errors.New("no shared repository")
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return false, err
	}
	return spacegit.WriteSpacesManifest(root, a.buildGitSpacesManifest())
}

// syncGitSpacesManifestOnSave keeps that list up to date once there is one, but
// not during an operation or a merge.
func (a *App) syncGitSpacesManifestOnSave() {
	if a == nil || a.gitApplyingManifest || a.gitPanel.way != gitShared {
		return
	}
	root := a.gitMain()
	if root == "" || a.gitPanel.running[root] > 0 {
		return
	}
	if _, err := os.Stat(filepath.Join(root, spacegit.SpacesManifestFile)); err != nil {
		return
	}
	if !spacegit.IsRepo(root) || !spacegit.MergeSince(root).IsZero() {
		return
	}
	if changed, err := a.writeGitSpacesManifest(); err == nil && changed && root == a.gitRoot() {
		a.onGitSpaceChanged("")
	}
}

// applyGitSpacesManifest takes over what the list in the shared repository at
// root says about the spaces, and adds those that came with it.
func (a *App) applyGitSpacesManifest(root string) bool {
	if a == nil || a.state == nil || !a.gitShares(root) {
		return false
	}
	m, ok, err := spacegit.ReadSpacesManifest(root)
	if err != nil || !ok || len(m.Spaces) == 0 {
		return false
	}
	a.gitApplyingManifest = true
	defer func() { a.gitApplyingManifest = false }()

	changed := false
	for _, folder := range slices.Sorted(maps.Keys(m.Spaces)) {
		clean := strings.Trim(path.Clean(filepath.ToSlash(folder)), "/")
		if clean == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, ".") {
			continue
		}
		dir := filepath.Join(root, filepath.FromSlash(clean))
		st, statErr := os.Stat(dir)
		if statErr != nil || !st.IsDir() {
			continue
		}
		entry := m.Spaces[folder]
		sp := a.findSpaceByRoot(dir)
		if sp == nil {
			name := cmp.Or(strings.TrimSpace(entry.Name), path.Base(clean))
			sp = a.state.Add(name, dir)
			if entry.ID != "" && a.state.Get(entry.ID) == nil {
				oldID := sp.ID
				sp.ID = entry.ID
				if a.state.Active == oldID {
					a.state.Active = entry.ID
				}
			}
			applyManifestEntryToSpace(sp, entry)
			changed = true
			continue
		}
		if applyManifestEntryToSpace(sp, entry) {
			changed = true
		}
	}
	if !changed {
		return false
	}
	if a.store != nil {
		_ = a.store.Save(a.state)
	}
	a.syncWatches()
	a.sidebarChanged()
	return true
}

// gitDropsSpaces returns what removes the spaces that only came with a merge,
// once that is given up and their folders are gone. One that holds something of
// the user stays, and so does one that is known without the merge. kept are the
// files that went to 最近删除: they come back only to a space there is.
func (a *App) gitDropsSpaces() (drop func(kept map[string]bool)) {
	root := a.gitRoot()
	var there []*space.Space
	if a.gitShares(root) {
		for _, sp := range a.gitSpacesIn(root) {
			if _, err := os.Stat(sp.Root); err == nil {
				there = append(there, sp)
			}
		}
	}
	return func(kept map[string]bool) {
		listed, _, _ := spacegit.ReadSpacesManifest(root)
		for _, sp := range there {
			_, folder := a.gitPlaceOf(sp)
			_, known := listed.Spaces[folder]
			if _, err := os.Stat(sp.Root); !os.IsNotExist(err) || known || a.state.Get(sp.ID) != sp || a.regularSpaceCount() < 2 || a.gitBranchOf(sp) != "" {
				continue
			}
			used := slices.ContainsFunc(a.residentDocuments(), func(d *document) bool { return d.space == sp && d.hasUnsavedChanges() })
			for rel := range kept {
				used = used || strings.HasPrefix(rel, folder+"/")
			}
			if !used {
				_, _ = a.forgetCloudSyncSpace(sp.ID)
				a.detachSpace(sp)
			}
		}
	}
}

func uniquePath(dir, name string) string {
	cand := filepath.Join(dir, name)
	if _, err := os.Lstat(cand); errors.Is(err, os.ErrNotExist) {
		return cand
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 2; ; i++ {
		cand = filepath.Join(dir, fmt.Sprintf("%s-%d%s", stem, i, ext))
		if _, err := os.Lstat(cand); errors.Is(err, os.ErrNotExist) {
			return cand
		}
	}
}

func movePathAcrossVolumes(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		data, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		if err := fsutil.WriteFileAtomic(dst, data, info.Mode().Perm()); err != nil {
			return err
		}
		return os.Remove(src)
	}
	if err := copyDirRecursive(src, dst); err != nil {
		_ = os.RemoveAll(dst)
		return err
	}
	return os.RemoveAll(src)
}

func copyDirRecursive(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		}
		if d.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, in)
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
}

// flushGitSpaces saves what is typed in documents of the repository that the
// panel shows.
func (a *App) flushGitSpaces() bool {
	for _, d := range a.residentDocuments() {
		if a.gitManagedSpace(d.space) && d.hasUnsavedChanges() {
			ok := false
			a.withDocument(d, func() { ok = a.flushCurrent() })
			if !ok {
				a.showSaveFailure(d)
				return false
			}
		}
	}
	return true
}

// gitLockedRepoPaths returns the locked documents in that repository.
func (a *App) gitLockedRepoPaths() map[string]bool {
	var out map[string]bool
	for _, sp := range a.gitSpaces() {
		for rel, on := range sp.ReadOnlyDocs {
			if !on {
				continue
			}
			repoRel, ok := a.gitRepoRel(sp, rel)
			if !ok {
				continue
			}
			if out == nil {
				out = map[string]bool{}
			}
			out[repoRel] = true
		}
	}
	return out
}

// reloadOpenDocsForGitSpaces has the open documents of the repository at root
// follow what it did to their files.
func (a *App) reloadOpenDocsForGitSpaces(root string) {
	a.gitPanel.follows = root
	defer func() { a.gitPanel.follows = "" }()
	for _, sp := range a.gitSpacesIn(root) {
		a.followNames(sp)
		a.reloadOpenDocsForSpace(sp)
	}
}

// gitSpaceAt is a space of the repository that the panel shows. versions is where
// the versions of its documents are.
type gitSpaceAt struct{ id, name, root, folder, versions string }

// gitPlaces returns what finds the space that a file of the repository is in,
// and its path there. That can run in the background.
func (a *App) gitPlaces() func(repoRel string) (at gitSpaceAt, docRel string, ok bool) {
	var places []gitSpaceAt
	for _, sp := range a.gitSpaces() {
		_, folder := a.gitPlaceOf(sp)
		places = append(places, gitSpaceAt{sp.ID, sp.Name, sp.Root, folder, a.historyRoot(sp)})
	}
	return func(repoRel string) (at gitSpaceAt, docRel string, ok bool) {
		for _, p := range places {
			if rel, in := gitPathIn(p.folder, repoRel); in && (!ok || len(p.folder) > len(at.folder)) {
				at, docRel, ok = p, rel, true
			}
		}
		return at, docRel, ok
	}
}

// gitKeepsGlobal returns what copies a file of the repository that the panel
// shows to 最近删除 before Git replaces it, and the files it copied.
func (a *App) gitKeepsGlobal() (kept map[string]bool, keep func(repoRel string) error) {
	bin, shared, now, find := a.bin, a.gitShares(a.gitRoot()), time.Now(), a.gitPlaces()
	kept = map[string]bool{}
	return kept, func(repoRel string) error {
		if shared && repoRel == spacegit.SpacesManifestFile {
			return nil // ArcMD writes it anew
		}
		in, docRel, ok := find(repoRel)
		if !ok {
			return nil // it is in no space, as .gitignore is
		}
		if _, err := bin.AddFile(in.id, in.name, in.root, docRel, now); err != nil {
			return &gitKeepError{repoRel, err}
		}
		kept[repoRel] = true
		return nil
	}
}

// gitKeepsText is gitKeepsGlobal for a text that is in no file.
func (a *App) gitKeepsText(kept map[string]bool) func(j spacegit.Joined) error {
	bin, now, find := a.bin, time.Now(), a.gitPlaces()
	return func(j spacegit.Joined) error {
		in, docRel, ok := find(j.Path)
		if !ok || j.Path == spacegit.SpacesManifestFile {
			return nil
		}
		if _, err := bin.AddText(in.id, in.name, docRel, string(j.Was), now); err != nil {
			return &gitKeepError{j.Path, err}
		}
		kept[j.Path] = true
		return nil
	}
}

package spacegit

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// merged are the files of two versions, mine and their, put together, with
// those that somebody has to decide about.
type merged struct {
	repo                     *git.Repository
	base, mine, their, files map[string]object.TreeEntry
	conflicts                map[string]*MergeConflict
	locked                   []string // the user locked these files here
}

// numberApart gives records of a database, which are files of their own, new
// numbers where each side gave the same one to another record: the one that was
// made first keeps it, unless the other one must stay as it is. made is when
// records were made. renewed are the databases with such records.
func (m merged) numberApart(made func(rels []string) map[string]time.Time) (records []database.Renumbered, renewed map[string]bool, err error) {
	texts := map[plumbing.Hash]string{}
	text := func(e object.TreeEntry) string {
		if e.Hash.IsZero() || e.Mode == filemode.Symlink || e.Mode == filemode.Submodule {
			return ""
		}
		known, ok := texts[e.Hash]
		if !ok {
			data, readErr := readBlob(m.repo, e.Hash)
			err = cmp.Or(err, readErr)
			if utf8.Valid(data) {
				known = string(data)
			}
			texts[e.Hash] = known
		}
		return known
	}
	stays := func(rel string) bool { return m.conflicts[rel] != nil || slices.Contains(m.locked, rel) }

	renewed = map[string]bool{}
	var knownSpaces map[string]bool
	if manifestRaw := text(m.files[SpacesManifestFile]); manifestRaw != "" {
		if manifest, decErr := DecodeSpacesManifest([]byte(manifestRaw)); decErr == nil && len(manifest.Spaces) > 0 {
			knownSpaces = make(map[string]bool, len(manifest.Spaces))
			for folder := range manifest.Spaces {
				knownSpaces[folder] = true
			}
		}
	}
	var added []string // what either side gave a number to
	for rel, e := range m.files {
		if vault.IsMarkdown(rel) && !vault.IsDatabase(rel) && (e != m.base[rel] || m.conflicts[rel] != nil) {
			added = append(added, rel)
		}
	}
	slices.Sort(added)
	for _, rel := range slices.Sorted(maps.Keys(m.files)) {
		if !vault.IsDatabase(rel) || len(added) < 2 {
			continue
		}
		rawDB := text(m.files[rel])
		prefix, subRel := databaseScopeOf(knownSpaces, rel, rawDB)
		numbering, ok := database.NumberingOf(subRel, rawDB)
		if !ok {
			continue
		}
		inScoped := func(files map[string]object.TreeEntry) func(string) string {
			return func(scopedRel string) string { return text(files[prefix+scopedRel]) }
		}
		var candidates []string
		for _, recRel := range added {
			scoped, hasPrefix := strings.CutPrefix(recRel, prefix)
			if !hasPrefix || (prefix == "" && knownSpaces != nil && strings.Contains(recRel, "/") && knownSpaces[strings.SplitN(recRel, "/", 2)[0]]) {
				continue
			}
			if !numbering.Has(scoped) {
				continue
			}
			new := func(was map[string]object.TreeEntry) bool {
				return numbering.Changed(text(was[recRel]), text(m.files[recRel]))
			}
			// The user may have taken a record back to the number it began with.
			if !new(m.base) && (m.conflicts[recRel] != nil || !new(m.mine) && !new(m.their)) {
				continue
			}
			candidates = append(candidates, scoped)
		}
		ids := numbering.Shared(candidates, inScoped(m.files))
		if len(ids) == 0 {
			continue
		}
		fullIDs := make([]string, len(ids))
		for i, id := range ids {
			fullIDs[i] = prefix + id
		}
		when := made(fullIDs)
		slices.SortFunc(ids, func(a, b string) int {
			fa, fb := prefix+a, prefix+b
			if stays(fa) != stays(fb) {
				if stays(fa) {
					return -1
				}
				return 1
			}
			return cmp.Or(when[fa].Compare(when[fb]), strings.Compare(fa, fb))
		})
		var all []string
		for fileRel := range m.files {
			if scoped, hasPrefix := strings.CutPrefix(fileRel, prefix); hasPrefix && numbering.Has(scoped) {
				all = append(all, scoped)
			}
		}
		for _, r := range numbering.Apart(ids, all, inScoped(m.files), inScoped(m.base), inScoped(m.mine), inScoped(m.their)) {
			fullPath := prefix + r.Path
			if stays(fullPath) {
				continue
			}
			e := m.files[fullPath]
			hash, writeErr := writeBlob(m.repo, []byte(database.ApplyFrontmatter(text(e), func(fm *database.FrontmatterDoc) { r.Apply(fm) })))
			if writeErr != nil {
				return nil, nil, writeErr
			}
			e.Hash = hash
			m.files[fullPath] = e
			r.Path = fullPath
			records = append(records, r)
			renewed[rel] = true
		}
	}
	return records, renewed, err
}

// numberDecided gives records new numbers once the user has decided about all
// files of the merge pm: the numbers of those were not known when it began. files
// are what came of it. undo takes back what this changes.
func numberDecided(root string, repo *git.Repository, wt *git.Worktree, pm *PendingMerge, files map[string]object.TreeEntry, locked []string) (records []database.Renumbered, undo func(), err error) {
	local, theirs := plumbing.NewHash(pm.LocalHash), plumbing.NewHash(pm.RemoteHash)
	upstream := reachable(repo, root+"\x00upstream", []plumbing.Hash{theirs})
	base, err := commonFiles(repo, mergeBases(repo, local, upstream))
	if err != nil {
		return nil, nil, err
	}
	ours := local
	if pm.Uncommitted {
		ours = plumbing.NewHash(pm.Work)
	}
	mine, err := commitFiles(repo, ours)
	if err != nil {
		return nil, nil, err
	}
	their, err := commitFiles(repo, theirs)
	if err != nil {
		return nil, nil, err
	}
	here, there := sameNames(base, mine, their)
	listed, err := repo.Storer.Index()
	if err != nil {
		return nil, nil, err
	}
	m := merged{repo: repo, base: base, mine: mine, their: their, files: files, locked: locked}
	for rel, is := range files {
		// What was made since the merge began was made here.
		if mine[rel].Hash.IsZero() && their[rel].Hash.IsZero() {
			mine[rel] = is
		}
	}
	before := maps.Clone(m.files)
	records, renewed, err := m.numberApart(func(rels []string) map[string]time.Time {
		when := firstWith(repo, theirs, reachable(repo, root+"\x00head", []plumbing.Hash{local}), rels, there)
		maps.Copy(when, firstWith(repo, local, upstream, rels, here))
		for _, rel := range rels {
			if _, ok := when[rel]; !ok {
				when[rel] = time.Now() // no commit has it yet
			}
		}
		return when
	})
	if err != nil || len(records) == 0 {
		return nil, func() {}, err
	}
	renumbered := map[string]bool{} // a record is in several databases, maybe
	for _, r := range records {
		renumbered[r.Path] = true
	}
	var changes []fileChange
	for _, rel := range slices.Sorted(maps.Keys(renumbered)) {
		changes = append(changes, fileChange{rel: rel, from: before[rel], to: m.files[rel]})
	}
	tables := slices.Sorted(maps.Keys(renewed))
	for _, rel := range tables {
		changes = append(changes, fileChange{rel: rel, from: before[rel], to: before[rel]})
	}
	back, err := applyChanges(root, repo, wt, changes)
	if err != nil {
		return nil, nil, err
	}
	refreshTables(root, repo, tables, changes)
	if pm.Work != "" {
		// The automatic commit is built from files, independently of the
		// user's index. Include the new table snapshots as well as the records.
		for _, ch := range changes {
			files[ch.rel] = ch.to
		}
		return records, back, nil
	}
	undo = func() {
		_ = repo.Storer.SetIndex(listed)
		back()
	}
	if err := indexChanges(repo, changes); err != nil {
		undo()
		return nil, nil, err
	}
	return records, undo, nil
}

// firstWith is when the first commit with each of the files was made on the way
// to tip, after those in known. names are the names of the files there.
func firstWith(repo *git.Repository, tip plumbing.Hash, known map[plumbing.Hash]bool, files []string, names map[string]string) map[string]time.Time {
	first := map[string]time.Time{}
	walkCommits(repo, []plumbing.Hash{tip}, known, func(h plumbing.Hash) {
		c, err := repo.CommitObject(h)
		if err != nil {
			return
		}
		tree, err := c.Tree()
		if err != nil {
			return
		}
		for _, rel := range files {
			if at, ok := first[rel]; ok && !c.Author.When.Before(at) {
				continue
			}
			if _, err := tree.FindEntry(cmp.Or(names[rel], rel)); err == nil {
				first[rel] = c.Author.When
			}
		}
	})
	return first
}

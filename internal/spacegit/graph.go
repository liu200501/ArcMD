package spacegit

import (
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Ciao1019/ArcMD/internal/merge"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// CommitNode is one row in the Checkpoints / Activity timeline graph.
type CommitNode struct {
	Hash           string
	ShortHash      string
	Title          string
	Body           string
	Author         string
	When           time.Time
	Parents        []string
	Branches       []string
	IsHead         bool
	OnActiveBranch bool
	IsStoppedTip   bool
	IsMerge        bool
	Lane           int
	Files          []FileChange
	FileCount      int
	TotalAdd       int
	TotalDel       int
}

// GraphEdge connects a parent node row/lane to a child node row/lane.
type GraphEdge struct {
	FromRow  int
	FromLane int
	ToRow    int
	ToLane   int
	Active   bool
	ColorIdx int
}

// Timeline holds chronologically ordered commits (oldest top, newest bottom)
// and lane-assigned edges for vector rail rendering.
type Timeline struct {
	Nodes       []CommitNode
	Edges       []GraphEdge
	MaxLane     int
	BranchCount int
}

type commitStatsEntry struct {
	files     []FileChange
	totalAdd  int
	totalDel  int
	fileCount int
}

var (
	commitStatsMu    sync.RWMutex
	commitStatsCache = map[string]commitStatsEntry{}
)

// BuildTimeline builds a lane-assigned commit timeline across all local branches
// plus HEAD. Commits on HEAD's ancestry chain are pinned to Lane 0 so rewound
// or inactive branches branch off neatly to Lane 1+.
func BuildTimeline(root string, limit int) (Timeline, error) {
	if limit <= 0 {
		limit = 60
	}
	if !IsRepo(root) {
		return Timeline{}, nil
	}
	unlock := lockRepo(root)
	defer unlock()
	repo, err := openRepo(root)
	if err != nil {
		return Timeline{}, err
	}

	var headHash plumbing.Hash
	headRef, headErr := repo.Head()
	if headErr == nil && headRef != nil {
		headHash = headRef.Hash()
	}

	branchTips := make(map[plumbing.Hash][]string)
	branchCount := 0
	if bIter, err := repo.Branches(); err == nil {
		_ = bIter.ForEach(func(ref *plumbing.Reference) error {
			branchCount++
			h := ref.Hash()
			branchTips[h] = append(branchTips[h], ref.Name().Short())
			return nil
		})
	}

	// Collect unique commits reachable from all local branches and HEAD.
	queue := make([]plumbing.Hash, 0, len(branchTips)+1)
	if !headHash.IsZero() {
		queue = append(queue, headHash)
	}
	for h := range branchTips {
		queue = append(queue, h)
	}
	if len(queue) == 0 {
		return Timeline{BranchCount: branchCount}, nil
	}

	seen := make(map[plumbing.Hash]*object.Commit)
	for len(queue) > 0 && len(seen) < limit*2 {
		h := queue[0]
		queue = queue[1:]
		if _, ok := seen[h]; ok {
			continue
		}
		c, err := repo.CommitObject(h)
		if err != nil {
			continue
		}
		seen[h] = c
		for _, ph := range c.ParentHashes {
			if _, ok := seen[ph]; !ok {
				queue = append(queue, ph)
			}
		}
	}

	commits := make([]*object.Commit, 0, len(seen))
	for _, c := range seen {
		commits = append(commits, c)
	}
	// Sort newest first to trim to limit cleanly.
	sort.Slice(commits, func(i, j int) bool {
		ti, tj := commits[i].Committer.When, commits[j].Committer.When
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		return commits[i].Hash.String() > commits[j].Hash.String()
	})
	if len(commits) > limit {
		commits = commits[:limit]
	}
	// Reverse to chronological order (oldest at index 0 / top, newest at bottom),
	// then stably reorder so every parent always precedes its children even when
	// multiple commits share the same second-granular timestamp.
	for i, j := 0, len(commits)-1; i < j; i, j = i+1, j-1 {
		commits[i], commits[j] = commits[j], commits[i]
	}
	commits = topoSortChronological(commits)

	// Compute active branch ancestry via HEAD's first-parent chain across all commits.
	activeChain := make(map[plumbing.Hash]bool)
	if !headHash.IsZero() {
		cur := headHash
		for !cur.IsZero() && !activeChain[cur] {
			c, ok := seen[cur]
			if !ok {
				var err error
				c, err = repo.CommitObject(cur)
				if err != nil {
					break
				}
			}
			activeChain[cur] = true
			if len(c.ParentHashes) == 0 {
				break
			}
			cur = c.ParentHashes[0]
		}
	}

	rowByHash := make(map[string]int, len(commits))
	nodes := make([]CommitNode, len(commits))
	for i, c := range commits {
		h := c.Hash.String()
		rowByHash[h] = i
		short := h
		if len(short) > 7 {
			short = short[:7]
		}
		title, body := splitCommitMessage(c.Message)
		parents := make([]string, len(c.ParentHashes))
		for k, ph := range c.ParentHashes {
			parents[k] = ph.String()
		}
		branches := append([]string(nil), branchTips[c.Hash]...)
		sort.Strings(branches)

		onActive := activeChain[c.Hash]
		isHead := !headHash.IsZero() && c.Hash == headHash
		isStoppedTip := !onActive && len(branches) > 0

		st := computeCommitStats(repo, c)
		nodes[i] = CommitNode{
			Hash:           h,
			ShortHash:      short,
			Title:          title,
			Body:           body,
			Author:         c.Author.Name,
			When:           c.Author.When,
			Parents:        parents,
			Branches:       branches,
			IsHead:         isHead,
			OnActiveBranch: onActive,
			IsStoppedTip:   isStoppedTip,
			IsMerge:        len(parents) > 1,
			Files:          st.files,
			FileCount:      st.fileCount,
			TotalAdd:       st.totalAdd,
			TotalDel:       st.totalDel,
		}
	}

	// Assign lanes: Lane 0 is strictly reserved for the active branch ancestry.
	// Inactive branch commits get stable lane indices >= 1 per branch tip.
	branchLane := make(map[string]int)
	nextLane := 1
	maxLane := 0
	// Walk newest-to-oldest to assign side branch lanes cleanly from their tips.
	for i := len(nodes) - 1; i >= 0; i-- {
		n := &nodes[i]
		if n.OnActiveBranch {
			n.Lane = 0
			continue
		}
		if n.Lane == 0 {
			lane, ok := branchLane[n.Hash]
			if !ok {
				lane = nextLane
				nextLane++
			}
			n.Lane = lane
			if lane > maxLane {
				maxLane = lane
			}
			if len(n.Parents) > 0 {
				if _, exists := branchLane[n.Parents[0]]; !exists {
					branchLane[n.Parents[0]] = lane
				}
			}
		}
	}

	var edges []GraphEdge
	for childRow, n := range nodes {
		for pIdx, ph := range n.Parents {
			parentRow, ok := rowByHash[ph]
			if !ok {
				continue
			}
			parent := nodes[parentRow]
			active := n.OnActiveBranch && parent.OnActiveBranch && pIdx == 0
			colorIdx := 0
			if !active {
				if n.Lane > 0 {
					colorIdx = n.Lane
				} else if parent.Lane > 0 {
					colorIdx = parent.Lane
				} else {
					colorIdx = 1
				}
			}
			edges = append(edges, GraphEdge{
				FromRow:  parentRow,
				FromLane: parent.Lane,
				ToRow:    childRow,
				ToLane:   n.Lane,
				Active:   active,
				ColorIdx: colorIdx,
			})
		}
	}

	return Timeline{
		Nodes:       nodes,
		Edges:       edges,
		MaxLane:     maxLane,
		BranchCount: branchCount,
	}, nil
}

// topoSortChronological ensures every parent commit appears strictly before
// its descendants while preserving chronological ordering where independent.
func topoSortChronological(commits []*object.Commit) []*object.Commit {
	if len(commits) <= 1 {
		return commits
	}
	byHash := make(map[plumbing.Hash]*object.Commit, len(commits))
	orderIdx := make(map[plumbing.Hash]int, len(commits))
	for i, c := range commits {
		byHash[c.Hash] = c
		orderIdx[c.Hash] = i
	}
	visited := make(map[plumbing.Hash]bool, len(commits))
	out := make([]*object.Commit, 0, len(commits))
	var visit func(c *object.Commit)
	visit = func(c *object.Commit) {
		if visited[c.Hash] {
			return
		}
		visited[c.Hash] = true
		// Visit parents in chronological order before emitting child.
		parents := make([]*object.Commit, 0, len(c.ParentHashes))
		for _, ph := range c.ParentHashes {
			if pc, ok := byHash[ph]; ok {
				parents = append(parents, pc)
			}
		}
		sort.Slice(parents, func(i, j int) bool {
			return orderIdx[parents[i].Hash] < orderIdx[parents[j].Hash]
		})
		for _, pc := range parents {
			visit(pc)
		}
		out = append(out, c)
	}
	for _, c := range commits {
		visit(c)
	}
	return out
}

func splitCommitMessage(msg string) (title, body string) {
	msg = strings.ReplaceAll(msg, "\r\n", "\n")
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return "(no message)", ""
	}
	if idx := strings.IndexByte(msg, '\n'); idx >= 0 {
		title = strings.TrimSpace(msg[:idx])
		body = strings.TrimSpace(msg[idx+1:])
		return title, body
	}
	return msg, ""
}

func computeCommitStats(repo interface{}, c *object.Commit) commitStatsEntry {
	_ = repo
	key := c.Hash.String()
	commitStatsMu.RLock()
	if cached, ok := commitStatsCache[key]; ok {
		commitStatsMu.RUnlock()
		return cached
	}
	commitStatsMu.RUnlock()

	var entry commitStatsEntry
	newTree, err := c.Tree()
	if err != nil {
		return entry
	}
	var oldTree *object.Tree
	if c.NumParents() > 0 {
		if parent, err := c.Parent(0); err == nil {
			oldTree, _ = parent.Tree()
		}
	}

	if oldTree == nil {
		_ = newTree.Files().ForEach(func(f *object.File) error {
			rel := filepath.ToSlash(f.Name)
			if isIgnoredPath(rel) {
				return nil
			}
			fc := FileChange{Path: rel, Status: StatusAdded}
			content, err := f.Contents()
			if err == nil {
				b := []byte(content)
				if isBinaryBytes(b) {
					fc.Binary = true
				} else {
					lines := merge.SplitLines(content)
					fc.Added = len(lines)
				}
			}
			entry.files = append(entry.files, fc)
			entry.totalAdd += fc.Added
			return nil
		})
	} else {
		changes, err := oldTree.Diff(newTree)
		if err == nil {
			for _, ch := range changes {
				rel := ch.To.Name
				st := StatusModified
				if rel == "" {
					rel = ch.From.Name
					st = StatusDeleted
				} else if ch.From.Name == "" {
					st = StatusAdded
				}
				rel = filepath.ToSlash(rel)
				if isIgnoredPath(rel) {
					continue
				}
				fc := FileChange{Path: rel, Status: st}
				oldBytes, oldOK, _ := readTreeFile(oldTree, rel)
				newBytes, newOK, _ := readTreeFile(newTree, rel)
				if (oldOK && isBinaryBytes(oldBytes)) || (newOK && isBinaryBytes(newBytes)) {
					fc.Binary = true
				} else {
					d := merge.UnifiedDiff(string(oldBytes), string(newBytes), 0)
					fc.Added = d.Added
					fc.Removed = d.Removed
				}
				entry.files = append(entry.files, fc)
				entry.totalAdd += fc.Added
				entry.totalDel += fc.Removed
			}
		}
	}
	sort.Slice(entry.files, func(i, j int) bool { return entry.files[i].Path < entry.files[j].Path })
	entry.fileCount = len(entry.files)

	commitStatsMu.Lock()
	if len(commitStatsCache) > 512 {
		commitStatsCache = map[string]commitStatsEntry{}
	}
	commitStatsCache[key] = entry
	commitStatsMu.Unlock()
	return entry
}

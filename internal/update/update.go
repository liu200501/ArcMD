// Package update holds what ArcMD's software updates decide without the
// window: what the sidebar's update banner says and when that goes into a
// toast (after Cra's UpdateNotice, MIT), how often the releases are
// checked, and the release notes made plain for the update window. The
// downloading and replacing of the app is MyGo's Updater; this package has
// no dependency on it.
package update

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
)

const (
	// FirstCheck is how long after launch the first background check runs,
	// so that it does not slow the start.
	FirstCheck = 10 * time.Second
	// Interval is the time between background checks while ArcMD runs.
	Interval = 2 * time.Hour
	// RetryInterval is how soon a failed background check is retried.
	RetryInterval = 15 * time.Minute
)

// Repository is where releases are published.
const Repository = "https://github.com/Ciao1019/ArcMD"

// ReleaseURL is the page of a release on GitHub, or of the latest one when
// version is empty.
func ReleaseURL(version string) string {
	if version == "" {
		return Repository + "/releases/latest"
	}
	return Repository + "/releases/tag/v" + strings.TrimPrefix(version, "v")
}

// Kind is what a notice is about.
type Kind int

const (
	// Ready is an update downloaded and one restart away.
	Ready Kind = iota + 1
	// Available is an update found while automatic updates are off.
	Available
)

// Notice is what the update banner says (Arc's SidebarBanner
// updateAvailable), and the toast for a window whose sidebar is hidden.
type Notice struct {
	Kind    Kind
	Version string
}

// Current is the banner's news: a downloaded update before a found one,
// nothing once its ✕ was pressed, which hides it until the next launch as
// in Arc.
func Current(ready, found string, dismissed bool) *Notice {
	switch {
	case dismissed:
		return nil
	case ready != "":
		return &Notice{Ready, ready}
	case found != "":
		return &Notice{Available, found}
	}
	return nil
}

// Title is the banner's title, also the toast's text.
func (n Notice) Title() string {
	if n.Kind == Ready {
		return i18n.T("更新已准备就绪！")
	}
	return i18n.T("ArcMD 有新版本")
}

// Subtitle is the banner's second line.
func (n Notice) Subtitle() string {
	if n.Kind == Ready {
		return i18n.T("点击重新启动")
	}
	return "ArcMD " + n.Version
}

// ToastTitle is the text shown on the top-right floating toast.
func (n Notice) ToastTitle() string {
	if n.Kind == Ready {
		return i18n.T("更新已准备就绪！")
	}
	return fmt.Sprintf(i18n.T("ArcMD %s 可用"), n.Version)
}

// Button is the toast's button: what clicking the banner does.
func (n Notice) Button() string {
	if n.Kind == Ready {
		return i18n.T("重新启动")
	}
	return i18n.T("查看更新")
}

// Toast returns the notice to toast, or nil: only while the sidebar, which
// carries the banner, is hidden, and once a launch for each notice (told is
// the last one toasted), so that hiding and showing the sidebar does not
// bring it back. A later notice, such as the found update finishing its
// download or a newer release, is news again.
func Toast(n *Notice, told *Notice, sidebarVisible bool) *Notice {
	if n == nil || sidebarVisible || told != nil && *told == *n {
		return nil
	}
	return n
}

// Due reports whether a background check is due at now, given when the
// next one was planned; a zero plan is the launch's first check.
func Due(next, now time.Time) bool { return !next.IsZero() && !now.Before(next) }

var (
	notesLink        = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	notesMarks       = regexp.MustCompile("\\*\\*|__|`")
	notesBullet      = regexp.MustCompile(`^\s*([-*+]|\d+[.)])\s+`)
	notesBare        = regexp.MustCompile(`https?://\S+`)
	notesComment     = regexp.MustCompile(`<!--[\s\S]*?-->`)
	notesQuote       = regexp.MustCompile(`^\s*>\s?`)
	notesAlertHeader = regexp.MustCompile(`(?i)^\s*\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]\s*$`)
	notesHTMLTag     = regexp.MustCompile(`<[^>]+>`)
)

// ReleaseMeta holds optional ArcMD page chrome metadata declared at the top of
// a CHANGELOG.md version section via an HTML comment:
//
//	<!-- arcmd-release: icon=🌅 cover=gradient:dawn -->
type ReleaseMeta struct {
	Icon  string
	Cover string
}

var validReleaseCovers = map[string]bool{
	"gradient:dawn":   true,
	"gradient:sea":    true,
	"gradient:forest": true,
	"gradient:dusk":   true,
	"gradient:sand":   true,
	"gradient:ink":    true,
}

// ExtractReleaseMeta parses an optional leading <!-- arcmd-release: ... -->
// directive from notes, returning resolved page chrome defaults alongside the
// remaining Markdown body.
func ExtractReleaseMeta(notes string) (ReleaseMeta, string) {
	meta := ReleaseMeta{Icon: "✨", Cover: "gradient:dawn"}
	norm := strings.ReplaceAll(notes, "\r\n", "\n")
	trimmed := strings.TrimLeft(norm, " \t\n")
	if trimmed == "" {
		return meta, ""
	}
	first, rest, hasRest := strings.Cut(trimmed, "\n")
	line := strings.TrimSpace(first)
	if strings.HasPrefix(line, "<!--") && strings.HasSuffix(line, "-->") {
		inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(line, "<!--"), "-->"))
		if body, ok := strings.CutPrefix(inner, "arcmd-release:"); ok {
			for _, tok := range strings.Fields(body) {
				k, v, ok := strings.Cut(tok, "=")
				if !ok {
					continue
				}
				v = strings.Trim(v, `"'`)
				switch k {
				case "icon":
					if v != "" {
						meta.Icon = v
					}
				case "cover":
					if validReleaseCovers[v] {
						meta.Cover = v
					}
				}
			}
			if !hasRest {
				return meta, ""
			}
			return meta, strings.TrimSpace(rest)
		}
	}
	return meta, strings.TrimSpace(norm)
}

// Lines turns release notes in Markdown into plain lines for the update
// window: headings as they are, list items with a bullet, links as their
// text, emphasis/code/HTML tags dropped, and runs of blank lines as one.
func Lines(notes string) []string {
	var out []string
	blank := true
	cleaned := notesComment.ReplaceAllString(strings.ReplaceAll(notes, "\r\n", "\n"), "")
	for _, line := range strings.Split(cleaned, "\n") {
		line = strings.TrimRight(line, " \t")
		if notesQuote.MatchString(line) {
			line = notesQuote.ReplaceAllString(line, "")
			if notesAlertHeader.MatchString(line) {
				continue
			}
		}
		line = notesHTMLTag.ReplaceAllString(line, "")
		if strings.TrimSpace(line) == "" {
			if !blank {
				out = append(out, "")
			}
			blank = true
			continue
		}
		blank = false
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "#"):
			line = strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
		case notesBullet.MatchString(line):
			line = "• " + notesBullet.ReplaceAllString(line, "")
		default:
			line = trimmed
		}
		line = notesLink.ReplaceAllString(line, "$1")
		line = notesMarks.ReplaceAllString(line, "")
		line = strings.TrimSpace(notesBare.ReplaceAllStringFunc(line, func(u string) string {
			// GitHub's generated notes end items with the pull request's
			// address: its number reads better.
			if i := strings.LastIndex(u, "/pull/"); i >= 0 {
				return "#" + u[i+len("/pull/"):]
			}
			return u
		}))
		out = append(out, line)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

// MaxCombinedReleases is the maximum number of releases shown together when
// a user skips multiple versions.
const MaxCombinedReleases = 20

// ReleaseEntry is one version section parsed from CHANGELOG.md.
type ReleaseEntry struct {
	Version string
	Notes   string
}

// CompareVersions compares two SemVer 2.0.0 version strings, ignoring leading
// "v" prefixes and "+build" metadata. It returns -1 if a < b, 0 if a == b, and
// +1 if a > b.
func CompareVersions(a, b string) int {
	aBase, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(a), "v"), "+")
	bBase, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(b), "v"), "+")
	aCore, aPre, aHasPre := strings.Cut(aBase, "-")
	bCore, bPre, bHasPre := strings.Cut(bBase, "-")

	aParts := strings.Split(aCore, ".")
	bParts := strings.Split(bCore, ".")
	for i := range max(len(aParts), len(bParts)) {
		var ap, bp string
		if i < len(aParts) {
			ap = aParts[i]
		}
		if i < len(bParts) {
			bp = bParts[i]
		}
		if ap == "" {
			ap = "0"
		}
		if bp == "" {
			bp = "0"
		}
		if c := compareIdentifier(ap, bp); c != 0 {
			return c
		}
	}
	switch {
	case !aHasPre && !bHasPre:
		return 0
	case !aHasPre:
		return 1
	case !bHasPre:
		return -1
	}
	aPreParts := strings.Split(aPre, ".")
	bPreParts := strings.Split(bPre, ".")
	for i := range min(len(aPreParts), len(bPreParts)) {
		if c := compareIdentifier(aPreParts[i], bPreParts[i]); c != 0 {
			return c
		}
	}
	return cmp.Compare(len(aPreParts), len(bPreParts))
}

func compareIdentifier(a, b string) int {
	aNum := isDigits(a)
	bNum := isDigits(b)
	switch {
	case aNum && bNum:
		if len(a) <= 18 && len(b) <= 18 {
			ai, _ := strconv.ParseInt(a, 10, 64)
			bi, _ := strconv.ParseInt(b, 10, 64)
			return cmp.Compare(ai, bi)
		}
		aTrim := strings.TrimLeft(a, "0")
		bTrim := strings.TrimLeft(b, "0")
		if c := cmp.Compare(len(aTrim), len(bTrim)); c != 0 {
			return c
		}
		return cmp.Compare(aTrim, bTrim)
	case aNum:
		return -1
	case bNum:
		return 1
	default:
		return cmp.Compare(a, b)
	}
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isReleaseVersion(v string) bool {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	base, build, hasBuild := strings.Cut(v, "+")
	core, pre, hasPre := strings.Cut(base, "-")
	if !strings.Contains(core, ".") || (hasPre && !isVersionIdentifiers(pre)) || (hasBuild && !isVersionIdentifiers(build)) {
		return false
	}
	for part := range strings.SplitSeq(core, ".") {
		if !isDigits(part) {
			return false
		}
	}
	return true
}

func isVersionIdentifiers(v string) bool {
	for part := range strings.SplitSeq(v, ".") {
		if part == "" || strings.ContainsFunc(part, func(r rune) bool {
			return r != '-' && (r < '0' || r > '9') && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z')
		}) {
			return false
		}
	}
	return true
}

func isPrerelease(v string) bool {
	base, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(v), "v"), "+")
	return strings.Contains(base, "-")
}

func changelogFence(line string) (mark byte, width int, tail string) {
	rest := strings.TrimLeft(line, " ")
	if len(line)-len(rest) > 3 || len(rest) == 0 || (rest[0] != '`' && rest[0] != '~') {
		return 0, 0, ""
	}
	mark = rest[0]
	for width < len(rest) && rest[width] == mark {
		width++
	}
	return mark, width, rest[width:]
}

func headingVersion(s string) string {
	if rest, ok := strings.CutPrefix(s, "["); ok {
		s, _, _ = strings.Cut(rest, "]")
	}
	return strings.TrimPrefix(strings.TrimSpace(s), "v")
}

// ParseChangelog parses version sections from CHANGELOG.md, preserving file
// order (newest first) and ignoring headings inside fenced code blocks.
// Duplicate versions keep their first occurrence.
func ParseChangelog(changelog string) []ReleaseEntry {
	norm := strings.ReplaceAll(changelog, "\r\n", "\n")
	var entries []ReleaseEntry
	seen := make(map[string]bool)
	var section string
	var body []string
	flush := func() {
		if section == "" {
			return
		}
		if !seen[section] {
			seen[section] = true
			entries = append(entries, ReleaseEntry{
				Version: section,
				Notes:   strings.TrimSpace(strings.Join(body, "\n")),
			})
		}
		section = ""
		body = nil
	}
	var fence byte
	var width int
	for _, line := range strings.Split(norm, "\n") {
		mark, count, tail := changelogFence(line)
		switch {
		case width > 0:
			if mark == fence && count >= width && strings.TrimSpace(tail) == "" {
				width = 0
			}
			if section != "" {
				body = append(body, line)
			}
		case count >= 3 && (mark != '`' || !strings.Contains(tail, "`")):
			fence, width = mark, count
			if section != "" {
				body = append(body, line)
			}
		case strings.HasPrefix(line, "## "):
			flush()
			if fields := strings.Fields(line[3:]); len(fields) > 0 {
				ver := headingVersion(fields[0])
				if isReleaseVersion(ver) {
					section = ver
				}
			}
		default:
			if section != "" {
				body = append(body, line)
			}
		}
	}
	flush()
	return entries
}

// ReleaseVersions returns the ordered list of release versions present in
// CHANGELOG.md.
func ReleaseVersions(changelog string) []string {
	entries := ParseChangelog(changelog)
	if len(entries) == 0 {
		return nil
	}
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Version
	}
	return out
}

// ReleaseNotesRange returns release notes for upgrading from fromVersion to
// toVersion, newest first, capped at MaxCombinedReleases. It returns nil if
// toVersion is empty, missing, or has empty notes.
func ReleaseNotesRange(changelog, fromVersion, toVersion string) []ReleaseEntry {
	to := strings.TrimPrefix(strings.TrimSpace(toVersion), "v")
	if to == "" {
		return nil
	}
	from := strings.TrimPrefix(strings.TrimSpace(fromVersion), "v")
	entries := ParseChangelog(changelog)
	var toEntry *ReleaseEntry
	for i := range entries {
		if entries[i].Version == to || (isReleaseVersion(entries[i].Version) && isReleaseVersion(to) && CompareVersions(entries[i].Version, to) == 0) {
			toEntry = &entries[i]
			break
		}
	}
	if toEntry == nil || strings.TrimSpace(toEntry.Notes) == "" {
		return nil
	}
	if from == "" || !isReleaseVersion(from) || !isReleaseVersion(to) || CompareVersions(from, to) >= 0 {
		return []ReleaseEntry{*toEntry}
	}
	toPre := isPrerelease(to)
	collected := []ReleaseEntry{*toEntry}
	// A re-release such as 2.2.1-re1 is published after the final 2.2.1 but
	// sorts below it in SemVer. Its range still covers the final release of
	// the same core version.
	toCore, _, _ := strings.Cut(to, "-")
	sameCore := func(v string) bool {
		core, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(v), "v"), "-")
		return core == toCore
	}
	for _, e := range entries {
		if strings.TrimSpace(e.Notes) == "" || !isReleaseVersion(e.Version) {
			continue
		}
		if CompareVersions(e.Version, to) == 0 || CompareVersions(e.Version, from) <= 0 {
			continue
		}
		below := CompareVersions(e.Version, to) < 0
		if !below && !(toPre && sameCore(e.Version)) {
			continue
		}
		if !toPre && isPrerelease(e.Version) {
			continue
		}
		collected = append(collected, e)
	}
	// Keep the changelog's own order (newest first): a re-release sits above
	// the final release of its core version, where SemVer ordering would put
	// it below.
	collected = slices.CompactFunc(collected, func(a, b ReleaseEntry) bool {
		return CompareVersions(a.Version, b.Version) == 0
	})
	if len(collected) > MaxCombinedReleases {
		collected = collected[:MaxCombinedReleases]
	}
	return collected
}

// ReleaseNotes returns the Markdown body for version from CHANGELOG.md,
// matching "## <version>" up to the next "## " heading (or EOF).
func ReleaseNotes(changelog, version string) string {
	want := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if want == "" {
		return ""
	}
	norm := strings.ReplaceAll(changelog, "\r\n", "\n")
	var body []string
	found := false
	for _, line := range strings.Split(norm, "\n") {
		if !found {
			if strings.TrimRight(line, " \t") == "## "+want {
				found = true
			}
			continue
		}
		if strings.HasPrefix(line, "## ") {
			break
		}
		body = append(body, line)
	}
	if !found {
		return ""
	}
	return strings.TrimSpace(strings.Join(body, "\n"))
}

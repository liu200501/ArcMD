package editor

import (
	"net/url"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/document"
	styl "github.com/egoist/mygo/style"
)

// LocalFilePathLink reports the local file path a link points to, when the
// link is an absolute Windows drive path (C:\dir\file or C:/dir/file) or a
// file:/// URL with a drive path (file:///C:/dir/file becomes C:\dir\file).
// Links to web addresses, Unix paths and relative document links are not
// local path links; hostless file URLs without a drive stay unsafe.
func LocalFilePathLink(link string) (string, bool) {
	s := strings.TrimSpace(link)
	if s == "" || hasURLControlChars(s) || strings.ContainsAny(s, "\r\n\x00") {
		return "", false
	}
	if isWindowsDrivePath(s) {
		return s, true
	}
	if len(s) < 8 || !strings.EqualFold(s[:7], "file://") {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil || !strings.EqualFold(u.Scheme, "file") {
		return "", false
	}
	if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		return "", false
	}
	p := u.Path
	if p == "" || strings.ContainsAny(p, "\r\n\x00") {
		return "", false
	}
	// file:///C:/Users/x -> C:\Users\x. Other hostless file URLs stay unsafe.
	if len(p) >= 3 && p[0] == '/' && isWindowsDrivePath(p[1:]) && p[2] == ':' {
		rest := strings.TrimLeft(p[3:], "/")
		if rest == "" {
			return p[1:3] + `\`, true
		}
		return p[1:3] + `\` + strings.ReplaceAll(rest, "/", `\`), true
	}
	return "", false
}

func isLocalFilePathLink(link string) bool {
	_, ok := LocalFilePathLink(link)
	return ok
}

// localPathFileURL turns an absolute Windows drive path into the file:/// URL
// a local path link stores, so Markdown backslash escapes cannot corrupt the
// path when the document is saved and read again.
func localPathFileURL(path string) (string, bool) {
	s := strings.TrimSpace(path)
	if s == "" || !isWindowsDrivePath(s) || hasURLControlChars(s) || strings.ContainsAny(s, "\r\n\x00") {
		return "", false
	}
	forward := strings.ReplaceAll(s, `\`, "/")
	u := url.URL{Scheme: "file", Path: "/" + forward}
	return u.String(), true
}

// pastedLocalPathLink reports whether text is a single Windows absolute file
// path, returning the label shown (the path as pasted) and the file URL the
// link stores.
func pastedLocalPathLink(text string) (label, link string, ok bool) {
	trimmed := strings.TrimSpace(text)
	if strings.ContainsAny(trimmed, "\r\n") {
		return "", "", false
	}
	// Explorer's "Copy as path" wraps the path in double quotes; accept it
	// the same way, dropping one matching outer pair.
	if len(trimmed) >= 2 && (trimmed[0] == '"' && trimmed[len(trimmed)-1] == '"' || trimmed[0] == '\'' && trimmed[len(trimmed)-1] == '\'') {
		trimmed = strings.TrimSpace(trimmed[1 : len(trimmed)-1])
	}
	u, ok := localPathFileURL(trimmed)
	if !ok {
		return "", "", false
	}
	// Require something below the drive root: C:\ alone is not a file link.
	rest := strings.Trim(trimmed[2:], `\/`)
	if rest == "" {
		return "", "", false
	}
	return trimmed, u, true
}

// localPathLinkInk is the fixed link blue of local path links, the same in
// every Space theme: a clear deep blue on light paper, a lighter blue on dark
// paper.
func localPathLinkInk(dark bool) styl.Color {
	if dark {
		return styl.RGB(88, 166, 255)
	}
	return styl.RGB(9, 105, 218)
}

// pasteLocalPathLink pastes one pasted local path as a link whose label is the
// path the user pasted. Like a pasted web address it is one undo step and
// leaves the caret after it.
func (e *Editor) pasteLocalPathLink(label, link string, st document.Style) {
	e.UnmarkText()
	st.Link = link
	st.Web = document.WebLink{}
	d := document.New()
	d.Blocks[0].Runs = []document.Run{{Text: label, Style: st}}
	e.Engine.Paste(d)
	e.sync()
}

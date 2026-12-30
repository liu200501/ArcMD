package app

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Hover preview of a link or a local path inside the document. A link under
// the pointer arms a timer; when the pointer rests, the target is read (a
// local file, or a network resource on a whitelisted domain) and shown in a
// card beside the pointer. The card never takes the pointer, so moving off the
// link closes it at once.
const (
	linkPreviewDelay     = 380 * time.Millisecond
	linkPreviewCacheMax  = 64
	linkPreviewTextLines = 16
	linkPreviewMaxBytes  = 96 << 10
	linkPreviewImageMax  = 12 << 20
	linkPreviewTimeout   = 8 * time.Second
)

type linkPreview struct {
	doc         *document
	url         string
	domainInput string
	at          ui.Point
	since       time.Time
	gen         uint64
	loading     bool
	loaded      bool
	shown       bool
	data        *linkPreviewData
	cache       map[string]*linkPreviewData
}

type linkPreviewData struct {
	kind   string // "image", "text", "file", "denied", "error"
	title  string
	note   string
	lines  []string
	bitmap *ui.Bitmap
}

// onLinkHover receives the editor's link under the pointer. An empty URL ends
// the preview at once; a new URL restarts the resting timer.
func (a *App) onLinkHover(h editor.LinkHover) {
	lp := &a.linkPreview
	if a.prefs == nil || !a.prefs.LinkPreviewEnabled() || h.URL == "" {
		if lp.url != "" || lp.shown {
			lp.url, lp.shown, lp.loading, lp.loaded, lp.data = "", false, false, false, nil
			lp.gen++
			a.modelChanged()
		}
		return
	}
	if lp.url == h.URL && (lp.shown || lp.loading) {
		return
	}
	lp.url, lp.at, lp.since = h.URL, h.Pointer, a.now
	lp.doc = a.doc
	lp.gen++
	lp.loading, lp.loaded, lp.shown, lp.data = false, false, false, nil
	if cached, ok := lp.cache[h.URL]; ok {
		lp.data, lp.loaded, lp.shown = cached, true, true
		a.modelChanged()
		return
	}
	a.wakeModelAfter(linkPreviewDelay)
	a.modelChanged()
}

// updateLinkPreview starts loading the rested-on link once the delay passes.
func (a *App) updateLinkPreview() {
	lp := &a.linkPreview
	if lp.doc != a.doc {
		lp.url, lp.shown, lp.loading, lp.loaded, lp.data = "", false, false, false, nil
		return
	}
	if lp.url == "" || lp.shown || lp.loading || lp.loaded {
		return
	}
	if a.prefs == nil || !a.prefs.LinkPreviewEnabled() {
		return
	}
	if wait := linkPreviewDelay - a.now.Sub(lp.since); wait > 0 {
		a.wakeModelAfter(wait)
		return
	}
	req := linkPreviewRequest{raw: lp.url, domains: a.prefs.EffectiveLinkPreviewDomains()}
	if a.doc != nil {
		req.dir = filepath.Dir(a.doc.fullPath())
	}
	gen, raw := lp.gen, lp.url
	lp.loading = true
	deliver := func(data *linkPreviewData) {
		lp := &a.linkPreview
		if lp.gen != gen || lp.url != raw {
			return
		}
		lp.loading = false
		lp.loaded = true
		lp.data = data
		lp.shown = true
		if lp.cache == nil || len(lp.cache) >= linkPreviewCacheMax {
			lp.cache = map[string]*linkPreviewData{}
		}
		lp.cache[raw] = data
		a.modelChanged()
	}
	load := func() *linkPreviewData {
		data := loadLinkPreviewData(req)
		if data == nil {
			data = &linkPreviewData{kind: "error", title: raw, note: i18n.T("无法预览")}
		}
		return data
	}
	if a.win == nil {
		// Headless hosts (tests) load in place; there is no window thread to
		// hand the result back to.
		deliver(load())
		return
	}
	go func() { a.win.Update(func() { deliver(load()) }) }()
}

// linkPreviewView draws the preview card over everything else while it shows.
// The region registers at build time whatever the preview state is: the card
// usually appears long after the view was first built, and a region that
// returned before binding to the model would never be asked to draw it.
func (a *App) linkPreviewView() {
	type previewKey struct {
		doc     *document
		url     string
		data    *linkPreviewData
		at      ui.Point
		shown   bool
		enabled bool
		shade   shade
	}
	modelView(a, func() previewKey {
		lp := &a.linkPreview
		enabled := a.prefs != nil && a.prefs.LinkPreviewEnabled()
		if !enabled || lp.doc != a.doc || lp.url == "" || !lp.shown || lp.data == nil {
			return previewKey{enabled: enabled, shade: a.shade}
		}
		return previewKey{doc: lp.doc, url: lp.url, data: lp.data, at: lp.at, shown: true, enabled: enabled, shade: a.shade}
	}, func() {
		lp := &a.linkPreview
		if lp.url == "" || !lp.shown || lp.data == nil || lp.doc != a.doc || a.prefs == nil || !a.prefs.LinkPreviewEnabled() {
			return
		}
		a.paintLinkPreviewCard()
	})
}

func (a *App) paintLinkPreviewCard() {
	c := ui.Current()
	lp := &a.linkPreview
	d := lp.data
	if d == nil {
		return
	}
	col := previewColors(ui.Untrack(func() *ui.Theme { return c.Theme() }), a.look)
	w := a.prefs.EffectiveLinkPreviewWidth()
	h := a.prefs.EffectiveLinkPreviewHeight()
	win := c.Size().Get()
	x := lp.at.X + 14
	if x+w > win.Width-12 {
		x = lp.at.X - w - 14
	}
	x = max(12, min(x, win.Width-w-12))
	y := lp.at.Y + 14
	if y+h > win.Height-12 {
		y = lp.at.Y - h - 14
	}
	y = max(12, min(y, win.Height-h-12))
	// Anchor the preview to the link toolbar when it is showing: directly above
	// the bar by default, or -- when the page has no room above -- below the
	// link, with the bar first and the preview right under it. The pointer
	// position is only a fallback for hosts that draw no toolbar.
	if lp.doc != nil && lp.doc.ed != nil {
		if bar, above, ok := lp.doc.ed.LinkBarPlacement(); ok {
			const gap, margin = float32(8), float32(12)
			x = max(margin, min(bar.X, win.Width-w-margin))
			if above {
				y = bar.Y - gap - h
				if y < margin {
					y = margin
				}
			} else {
				y = bar.Y + bar.H + gap
				if y+h > win.Height-margin {
					y = max(margin, win.Height-margin-h)
				}
			}
		}
	}

	ui.Overlay(func() {
		card := ui.Column().Key("link-preview").Style(
			style.Position(style.Absolute), style.Left(x), style.Top(y),
			style.Width(w), style.Height(h), style.Radius(12),
			style.Background(col.fill), style.Overflow(style.Clip),
			style.Shadow(style.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: 0, Color: col.shadow}),
			style.Padding(12), style.Gap(6),
		).PassThrough(true)
		card.Draw(func(pt *ui.Painter, b ui.Rect) {
			pt.Border(ui.Rect{X: b.X + 0.25, Y: b.Y + 0.25, W: b.W - 0.5, H: b.H - 0.5}, col.outline, 0.5, 11.75)
		})
		card.Children(func() {
			ui.Text(d.title).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true))
			if d.note != "" {
				ui.Text(d.note).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
			}
			switch d.kind {
			case "image":
				if d.bitmap != nil {
					ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Radius(8), style.Overflow(style.Clip), style.Background(style.Palette.Text.Alpha(0.05))).Draw(func(pt *ui.Painter, r ui.Rect) {
						pt.Image(d.bitmap, r, ui.Contain)
					})
				}
			case "text":
				ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(1), style.Overflow(style.Clip)).Children(func() {
					for _, line := range d.lines {
						ui.Text(line).Style(style.FontSize(11.5), style.TextColor(style.Palette.Text.Alpha(0.78)), style.SingleLine(true))
					}
				})
			}
		})
	})
}

type linkPreviewRequest struct {
	raw     string
	dir     string
	domains []string
}

// loadLinkPreviewData reads what a link points at: a local file of any common
// kind, or a network resource whose host is on the reader's whitelist.
func loadLinkPreviewData(req linkPreviewRequest) *linkPreviewData {
	raw := strings.TrimSpace(req.raw)
	if raw == "" {
		return nil
	}
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			return nil
		}
		if !prefs.LinkPreviewAllows(u.Hostname(), req.domains) {
			return &linkPreviewData{kind: "denied", title: u.Hostname(), note: i18n.T("该域名不在预览白名单里")}
		}
		return fetchNetworkPreview(raw, u)
	}
	// A local path link is stored as a file:/// URL (or a bare Windows drive
	// path): read the file it points at before rejecting other schemes.
	if p, ok := editor.LocalFilePathLink(raw); ok {
		return localFilePreview(p)
	}
	if strings.Contains(raw, "://") || strings.HasPrefix(lower, "mailto:") || strings.HasPrefix(raw, "#") || strings.HasPrefix(raw, "[[") {
		return nil
	}
	p := localPreviewPath(raw, req.dir)
	if p == "" {
		return nil
	}
	return localFilePreview(p)
}

// localPreviewPath turns a link target (a Windows drive path, a file:// URL or
// a path relative to the open document) into a filesystem path.
func localPreviewPath(raw, dir string) string {
	p := raw
	if strings.HasPrefix(strings.ToLower(p), "file://") {
		if u, err := url.Parse(p); err == nil && u.Path != "" {
			p = u.Path
		}
	}
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	// url.Parse of file:///C:/dir/x yields the path "/C:/dir/x": drop the
	// leading slash so the drive path counts as absolute on Windows.
	if len(p) >= 3 && p[0] == '/' && p[2] == ':' &&
		(p[1] >= 'a' && p[1] <= 'z' || p[1] >= 'A' && p[1] <= 'Z') {
		p = p[1:]
	}
	if !filepath.IsAbs(p) {
		if dir == "" {
			return ""
		}
		p = filepath.Join(dir, filepath.FromSlash(strings.ReplaceAll(p, "\\", "/")))
	}
	return filepath.Clean(p)
}

var (
	linkPreviewImageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".bmp": true, ".ico": true}
	linkPreviewTextExts  = map[string]bool{
		".md": true, ".markdown": true, ".txt": true, ".log": true, ".json": true, ".yaml": true, ".yml": true, ".toml": true,
		".ini": true, ".xml": true, ".html": true, ".htm": true, ".css": true, ".js": true, ".ts": true, ".go": true, ".py": true,
		".rs": true, ".c": true, ".h": true, ".cc": true, ".cpp": true, ".hpp": true, ".java": true, ".kt": true, ".swift": true,
		".sh": true, ".ps1": true, ".bat": true, ".sql": true, ".csv": true,
	}
)

func localFilePreview(p string) *linkPreviewData {
	info, err := os.Stat(p)
	if err != nil || info == nil {
		return &linkPreviewData{kind: "error", title: filepath.Base(p), note: i18n.T("找不到这个文件")}
	}
	if info.IsDir() {
		return &linkPreviewData{kind: "file", title: filepath.Base(p) + string(filepath.Separator), note: i18n.T("文件夹")}
	}
	base := filepath.Base(p)
	note := humanSize(info.Size()) + " · " + info.ModTime().Format("2006-01-02 15:04")
	ext := strings.ToLower(filepath.Ext(p))
	if linkPreviewImageExts[ext] {
		if data, err := os.ReadFile(p); err == nil && len(data) <= linkPreviewImageMax {
			if bmp, err := ui.DecodeBitmap(data); err == nil {
				return &linkPreviewData{kind: "image", title: base, note: note, bitmap: bmp}
			}
		}
		return &linkPreviewData{kind: "file", title: base, note: note}
	}
	if linkPreviewTextExts[ext] {
		if f, err := os.Open(p); err == nil {
			defer f.Close()
			buf := make([]byte, linkPreviewMaxBytes)
			n, _ := f.Read(buf)
			return &linkPreviewData{kind: "text", title: base, note: note, lines: previewTextLines(string(buf[:n]))}
		}
	}
	if ext == ".pdf" {
		return &linkPreviewData{kind: "file", title: base, note: note + " · PDF"}
	}
	return &linkPreviewData{kind: "file", title: base, note: note + " · " + strings.ToUpper(strings.TrimPrefix(ext, "."))}
}

func fetchNetworkPreview(raw string, u *url.URL) *linkPreviewData {
	c := newLinkClient()
	ctx, cancel := context.WithTimeout(context.Background(), linkPreviewTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil || !publicLink(req.URL) {
		return &linkPreviewData{kind: "error", title: u.Hostname(), note: i18n.T("无法预览")}
	}
	req.Header.Set("User-Agent", "ArcMD/"+Version)
	resp, err := c.Do(req)
	if err != nil {
		return &linkPreviewData{kind: "error", title: u.Hostname(), note: i18n.T("网络请求失败")}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &linkPreviewData{kind: "error", title: u.Hostname(), note: fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	ext := strings.ToLower(filepath.Ext(u.Path))
	if strings.HasPrefix(ct, "image/") || linkPreviewImageExts[ext] {
		data, err := io.ReadAll(io.LimitReader(resp.Body, linkPreviewImageMax))
		if err == nil {
			if bmp, err := ui.DecodeBitmap(data); err == nil {
				return &linkPreviewData{kind: "image", title: u.Hostname(), note: u.Path, bitmap: bmp}
			}
		}
		return &linkPreviewData{kind: "file", title: u.Hostname(), note: ct}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, linkPreviewMaxBytes))
	if err == nil && (strings.HasPrefix(ct, "text/") || looksLikeText(data)) {
		return &linkPreviewData{kind: "text", title: u.Hostname(), note: ct, lines: previewTextLines(string(data))}
	}
	return &linkPreviewData{kind: "file", title: u.Hostname(), note: ct}
}

func looksLikeText(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	bad := 0
	for _, b := range data {
		if b == 0 {
			bad++
		}
	}
	return bad == 0 && utf8.Valid(data)
}

// previewTextLines trims a text body to the first lines the card can show,
// with long lines cut so they fit the card's width.
func previewTextLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	raw := strings.Split(s, "\n")
	out := make([]string, 0, linkPreviewTextLines)
	for _, line := range raw {
		if len(out) >= linkPreviewTextLines {
			break
		}
		line = strings.TrimRight(line, " \t")
		if line == "" {
			if len(out) == 0 {
				continue
			}
			continue
		}
		out = append(out, truncatePreviewLine(line, 72))
	}
	if len(out) == 0 {
		out = []string{i18n.T("（没有可显示的文本）")}
	}
	return out
}

func truncatePreviewLine(line string, maxRunes int) string {
	rs := []rune(line)
	if len(rs) <= maxRunes {
		return line
	}
	return string(rs[:maxRunes]) + "…"
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

package app

// Renaming a #tag in every document (the command bar's tag results, a
// tag chip's menu): the tag and those under it take the new name, in
// prose only; a name another tag has merges the two. The open documents
// change through their editors, the others on disk, and a toast offers to
// put them back, as the find and replace across documents does.

import (
	"fmt"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/wiki"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// tagRename is the window renaming a tag.
type tagRename struct {
	open     bool
	from, to string
}

// openTagRename shows the window for the tag from.
func (a *App) openTagRename(from string) {
	a.palette.open = false
	a.tagRename = tagRename{open: true, from: from, to: from}
}

// tagCount is how many documents hold the tag name.
func (a *App) tagCount(name string) int {
	for _, tc := range a.liveIndex().Tags(nil) {
		if strings.EqualFold(tc.Name, name) {
			return tc.Count
		}
	}
	return 0
}

// renameTag renames the tag from to to in every space's documents.
func (a *App) renameTag(from, to string) {
	from, to = strings.TrimPrefix(strings.TrimSpace(from), "#"), strings.TrimPrefix(strings.TrimSpace(to), "#")
	if from == "" || !wiki.ValidTag(to) || from == to {
		return
	}
	change := func(s string) string {
		out, _ := wiki.RenameTag(s, from, to)
		return out
	}
	merging := !strings.EqualFold(from, to) && a.tagCount(to) > 0
	resident := map[place]*document{}
	var edited []*document
	skipped := 0
	rename := func(d *document) bool {
		if d.loadErr != nil || d.isPDF() || d.isBook() || d.isMDZ() || d.isDatabase() {
			return false
		}
		if d.isWhiteboard() {
			if d.boardReadOnly {
				if strings.Contains(strings.ToLower(d.board.Scene.PlainText()), "#"+strings.ToLower(from)) {
					skipped++
				}
				return false
			}
			return d.board.RewriteTags(from, to)
		}
		if d.ed.ReadOnly {
			text, spans := d.plainTextAndCodeSpans()
			for _, tn := range wiki.TagNamesExcluding(text, spans) {
				if strings.EqualFold(tn, from) || (len(tn) > len(from) && strings.EqualFold(tn[:len(from)], from) && tn[len(from)] == '/') {
					skipped++
					break
				}
			}
			return false
		}
		if d.sourceHasPendingEdits() {
			d.syncSourceToModel()
		}
		changed := d.ed.Engine.MapProse(change)
		if changed && d.source {
			d.refreshSourceFromModel()
		}
		return changed
	}
	for _, d := range a.residentDocuments() {
		resident[place{d.space.ID, d.rel}] = d
		if rename(d) {
			edited = append(edited, d)
		}
	}
	var files []replacedFile
	var places []place
	seenPlace := map[place]bool{}
	a.eachDoc(func(sp *space.Space, n *vault.Node) bool {
		p := place{sp.ID, n.Path}
		seenPlace[p] = true
		places = append(places, p)
		return true
	})
	for _, sp := range a.state.Spaces {
		if sp.IsExternal() {
			continue
		}
		if docs, err := vault.List(sp.Root); err == nil {
			for _, d := range docs {
				p := place{sp.ID, d.Path}
				if !seenPlace[p] {
					seenPlace[p] = true
					places = append(places, p)
				}
			}
		}
	}
	for _, p := range places {
		if resident[p] != nil || vault.IsPDF(p.rel) || vault.IsBook(p.rel) || vault.IsMDZ(p.rel) || vault.IsDatabase(p.rel) {
			continue
		}
		sp := a.state.Get(p.space)
		before, err := readFile(sp, p.rel)
		if err != nil || (!vault.IsWhiteboard(p.rel) && !strings.Contains(strings.ToLower(before), "#"+strings.ToLower(from))) {
			continue
		}
		d := a.openDoc(sp, p.rel, before, false)
		if !rename(d) {
			continue
		}
		if err := d.save(); err != nil {
			a.notify("更新 %s 的标签失败。%v", p.rel, err)
			continue
		}
		after, _ := readFile(sp, d.rel)
		files = append(files, replacedFile{sp.ID, d.rel, before, after})
	}
	a.refreshSearch()
	n := len(edited) + len(files)
	note := ""
	if skipped > 0 {
		note = fmt.Sprintf(i18n.T("，跳过 %d 篇只读文档"), skipped)
	}
	if n == 0 && skipped > 0 {
		a.notify("没有可替换的文档%s。", note)
		return
	}
	if n == 0 {
		a.notify("没有文档使用 #%s。", from)
		return
	}
	verb := i18n.T("已重命名")
	if merging {
		verb = i18n.T("已合并到")
	}
	a.offerUndo(fmt.Sprintf(i18n.T("%s #%s，共 %d 篇文档%s"), verb, to, n, note), "#"+from+" → #"+to, func() { a.undoReplace(files, edited) })
}

// tagRenameView is the window.
func (a *App) tagRenameView() {
	r := &a.tagRename
	if !r.open {
		return
	}
	a.spaceModal("tag-rename", &r.open, func(t *ui.Theme) {
		ui.Column().Key("tag-rename-body").Style(style.Width(380), style.Gap(12)).Children(func() {
			ui.Text(i18n.T("重命名标签 #")+r.from).Style(style.FontSize(16), style.FontWeight(600))
			ui.Textf(i18n.T("%d 篇文档使用这个标签；其下的标签（#%s/…）一起改名。代码中的不变。"), a.tagCount(r.from), r.from).
				Style(style.FontSize(12), style.TextColor(t.TextMuted))
			in := a.textInput(&r.to).Placeholder(i18n.T("新的标签名"))
			in.AutoFocus().Label(i18n.T("新的标签名"))
			submit := func() {
				name := strings.TrimPrefix(strings.TrimSpace(r.to), "#")
				if wiki.ValidTag(name) && name != r.from {
					r.open = false
					a.renameTag(r.from, name)
				}
			}
			in.OnSubmit(submit)
			ui.DynamicOn(func() string { a.watchModel(); return r.to }, func(string) {
				name := strings.TrimPrefix(strings.TrimSpace(r.to), "#")
				valid := wiki.ValidTag(name) && name != r.from
				hint := ""
				switch {
				case name == "" || name == r.from:
				case !wiki.ValidTag(name):
					hint = i18n.T("标签只能包含文字、数字和 _ - /，且至少有一个文字。")
				case !strings.EqualFold(name, r.from) && a.tagCount(name) > 0:
					hint = fmt.Sprintf(i18n.T("已有标签 #%s（%d 篇），将合并为一个。"), name, a.tagCount(name))
				}
				if hint != "" {
					ui.Text(hint).Style(style.FontSize(12), style.TextColor(t.Warning))
				}
				ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
					a.button("tag-rename-cancel", i18n.T("取消"), sbtnSecondary, false).OnClick(func() {
						r.open = false
					})
					a.button("tag-rename-go", i18n.T("重命名"), sbtnPrimary, !valid).OnClick(func() {
						submit()
					})
				})
			})
		})
	})
}

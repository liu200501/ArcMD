package app

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type gotoLineState struct {
	open  bool
	text  string
	focus bool
}

// openGotoLine asks for a logical line number and jumps to it in whichever
// editing mode the open document uses.
func (a *App) openGotoLine() {
	d := a.doc
	if d == nil || d.loadErr != nil || d.isPDF() || d.isBook() || d.isMDZ() || d.isDatabase() || d.isWhiteboard() {
		a.notify("当前文档不支持跳转到行。")
		return
	}
	a.gotoLine = gotoLineState{open: true, focus: true}
	a.modelChanged()
}

func (a *App) closeGotoLine() {
	a.gotoLine.open = false
	a.gotoLine.text = ""
	a.gotoLine.focus = false
	if d := a.doc; d != nil {
		if d.source {
			d.sourceFocusPending = true
		} else if d.ed != nil {
			d.ed.Focus()
		}
	}
	a.modelChanged()
}

// sourceLineRange returns the rune offsets of a 1-based line in text.
func sourceLineRange(text string, line int) (start, end int, ok bool) {
	if line < 1 {
		return 0, 0, false
	}
	lines := strings.Split(text, "\n")
	if line > len(lines) {
		return 0, 0, false
	}
	for i := 0; i < line-1; i++ {
		start += utf8.RuneCountInString(lines[i]) + 1
	}
	return start, start + utf8.RuneCountInString(lines[line-1]), true
}

func (a *App) submitGotoLine() {
	n, err := strconv.Atoi(strings.TrimSpace(a.gotoLine.text))
	if err != nil || n < 1 {
		a.notify("请输入大于 0 的行号。")
		return
	}
	d := a.doc
	if d == nil {
		a.closeGotoLine()
		return
	}
	if d.source {
		start, end, ok := sourceLineRange(d.preview, n)
		if !ok {
			a.notify("行号超出范围。")
			return
		}
		a.closeGotoLine()
		d.sourceActiveSide = sourceSideCode
		d.sourceJumpActive = true
		d.sourceJumpA, d.sourceJumpB = start, end
		d.sourceCaretMoved = true
		a.modelChanged()
		return
	}
	if d.ed == nil || !d.ed.GoToLine(n) {
		a.notify("行号超出范围。")
		return
	}
	a.closeGotoLine()
}

func (a *App) gotoLineModalView() {
	gl := &a.gotoLine
	if !gl.open {
		return
	}
	a.spaceModalWithDismiss("goto-line-modal", &gl.open, a.closeGotoLine, func(t *ui.Theme) {
		ui.Column().Style(s.Width(320), s.Gap(12)).Children(func() {
			ui.Text(i18n.T("跳转到行")).Style(s.FontSize(15), s.FontWeight(600))
			inp := a.textInput(&gl.text)
			inp.Placeholder(i18n.T("输入行号，例如 42")).Key("goto-line-input").
				Label(i18n.T("行号")).Style(s.Height(32), s.Padding(0, 10), s.Radius(8), s.FontSize(13), s.Background(field(t)),
				s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.5)))
			inp.OnSubmit(a.submitGotoLine)
			ui.DynamicOn(func() bool { a.watchModel(); return gl.focus }, func(focus bool) {
				if focus {
					gl.focus = false
					inp.AutoFocus()
				}
			})
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				a.button("goto-line-cancel", i18n.T("取消"), sbtnSecondary, false).OnClick(a.closeGotoLine)
				a.button("goto-line-ok", i18n.T("跳转"), sbtnPrimary, false).OnClick(a.submitGotoLine)
			})
		})
	})
}

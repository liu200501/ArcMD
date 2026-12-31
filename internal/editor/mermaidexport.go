package editor

import (
	"errors"
	"fmt"
	"image"
	"math"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/mermaid"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// MermaidExport holds the full layout at the time of the click, independent
// of the viewport, selection, hover state and any later edits.
type MermaidExport struct {
	diagram    mermaid.Diagram
	scale      int
	background string
	Copy, SVG  bool
}

func (r MermaidExport) WhitePaper() bool { return r.background == "白色" }

func (r MermaidExport) Title() string { return mermaidTitle(r.diagram.Kind) }

// Vector uses the HTML exporter's font metrics and formula renderer.
func (r MermaidExport) Vector(t *ui.Theme, pg Page) []byte {
	pal := exportMermaidPalette(HTMLStyle{Theme: t, Page: pg})
	pal.Transparent = r.background == "透明"
	return []byte(mermaid.ExportSVGWith(r.diagram, pal, r.Title(), renderMermaidSVGLabel))
}

// Raster keeps the requested scale even for long, narrow charts. Bound both
// dimensions and the overall allocation before handing them to the renderer.
func (r MermaidExport) Raster(t *ui.Theme, pg Page) (*image.RGBA, error) {
	const pad = 12
	w, h := math.Ceil(float64(r.diagram.W))+2*pad, math.Ceil(float64(r.diagram.H))+2*pad
	scale := float64(r.scale)
	if !(scale >= 1 && scale <= 3 && w > 2*pad && h > 2*pad && max(w, h)*scale <= 16384 && w*h*scale*scale <= 16<<20) {
		return nil, errors.New(i18n.T("图表过大，请导出 SVG 或降低 PNG 倍率。"))
	}
	ed := New("")
	ed.printing = true
	ed.page = pageOf(pg, t)
	return ed.renderDiagram(r.diagram, t, int(w), int(h), float32(scale), 1, r.background == "透明"), nil
}

func mermaidExportButton(d decoration) ui.Rect {
	return ui.Rect{X: d.rect.X + d.rect.W - 30, Y: d.rect.Y + 6, W: 24, H: 22}
}

func (e *Editor) canExportMermaid(d decoration) bool {
	return d.mermaidHidden && d.rect.W >= 36 && e.mount != nil && e.mount.options.ExportMermaid != nil
}

func (e *Editor) pressMermaidExport(d decoration, in func(ui.Rect) bool) bool {
	if !e.canExportMermaid(d) || !in(mermaidExportButton(d)) || !e.hovered(d.rect, 0) {
		return false
	}
	e.mermaidMenu = d.id
	e.invalidate()
	return true
}

func (e *Editor) mermaidExportMenu(surface ui.Element, id string) {
	idx, ok := e.decorationIDs[id]
	if !ok {
		return
	}
	at := mermaidExportButton(*e.indexedDecoration(idx))
	bounds := e.surfaceBounds(surface)
	themedOverlay(func() {
		open := ui.NewSignal(true)
		parts := ui.MenuBase(open)
		parts.Trigger.Key("mermaid-export:"+id).Label(i18n.T("导出图表")).KeepFocus().Style(
			style.Position(style.Absolute), style.Left(bounds.X+at.X), style.Top(bounds.Y+at.Y+e.ownerVisualDY(id)), style.Width(at.W), style.Height(at.H))
		opts := GlassPopoverMenuButtonOptions(ui.Current().Theme(), e.page, ui.PopoverMenuButtonOptions{Placement: ui.Placement{Side: ui.SideBottom, Align: style.End, Offset: 4}})
		GlassPopupPage(parts, opts, func() Page { return e.page }, nil, nil, func(m *PopupMenu) { e.buildMermaidExport(m, id) })
		ui.Watch(open.Get, func(on, prev bool) {
			if !on && prev {
				e.mermaidMenu = ""
				e.invalidate()
				surface.Focus(ui.FocusOptions{PreventScroll: true})
			}
		})
	})
}

func (e *Editor) buildMermaidExport(m *PopupMenu, id string) {
	scale := e.mermaidScale
	if scale == 0 {
		scale = 2
	}
	bg := e.mermaidBackground
	if bg == "" {
		bg = "跟随主题"
	}
	run := func(copyImage, svg bool) {
		if e.mount == nil || e.mount.options.ExportMermaid == nil {
			return
		}
		b := e.blockByID(id)
		if !isMermaidBlock(b) {
			return
		}
		shape := e.diagram(id, b.Text())
		if shape.err != nil {
			return
		}
		e.mount.options.ExportMermaid(MermaidExport{diagram: shape.diag, scale: scale, background: bg, Copy: copyImage, SVG: svg})
	}
	GlassMenuItem(m, iconCopy, i18n.T("复制为 PNG 图片")).OnClick(func() { run(true, false) })
	m.Separator()
	GlassMenuItem(m, iconImage, i18n.T("导出 PNG…")).OnClick(func() { run(false, false) })
	GlassMenuItem(m, iconFileCode, i18n.T("导出 SVG…")).OnClick(func() { run(false, true) })
	m.Separator()
	GlassSubmenuItem(m, iconMaximize, i18n.T("PNG 倍率"), func(sub *PopupMenu) {
		for n := 1; n <= 3; n++ {
			GlassChoiceItem(sub, fmt.Sprintf("%d×", n), scale == n).OnClick(func() { e.mermaidScale = n })
		}
	}).Trailing(fmt.Sprintf("%d×", scale))
	GlassSubmenuItem(m, iconPalette, i18n.T("图片背景"), func(sub *PopupMenu) {
		for _, name := range []string{"跟随主题", "白色", "透明"} {
			GlassChoiceItem(sub, i18n.T(name), bg == name).OnClick(func() { e.mermaidBackground = name })
		}
	}).Trailing(i18n.T(bg))
}

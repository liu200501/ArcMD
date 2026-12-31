package editor

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/colorutil"
	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	colorPanelHeight = 248
	pickerWidth      = 246
)

// inlinePaint preserves theme lookup for named colors. Literals are sRGB
// values independent of the theme, including fully transparent black.
func inlinePaint(name string, palette map[string]s.Color) (s.Color, bool) {
	if c, ok := document.ParseInlineHex(name); ok {
		return s.RGBA(c[0], c[1], c[2], float32(c[3])/255), true
	}
	c, ok := palette[name]
	return c, ok
}

// Keep hue and saturation even when the RGB value is gray or black.
type inlinePicker struct {
	changed         *ui.Signal[int]
	bg              bool
	hue, sat, value float64
	color           s.Color
	fields          [5]*ui.Signal[string]
	invalid         bool
	edited          bool // Opening a picker must not pin a theme color to its displayed RGB.
}

func pickerRGB(h, sat, v float64) s.Color {
	r, g, b := colorutil.FromHSB(h, sat, v)
	return s.RGB(uint8(r*255+.5), uint8(g*255+.5), uint8(b*255+.5))
}

func (d *inlinePicker) setRGB(c s.Color) {
	h, sat, v := colorutil.HSB(float64(c.R)/255, float64(c.G)/255, float64(c.B)/255)
	if sat > 0 {
		d.hue = h
	}
	if v > 0 {
		d.sat = sat
	}
	d.value = v
	d.color = c
}

func (d *inlinePicker) hex() string {
	c := d.color
	if c.A == 255 {
		return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
	}
	return fmt.Sprintf("#%02X%02X%02X%02X", c.R, c.G, c.B, c.A)
}

// Preserve the spelling and caret of the field currently being edited.
func (d *inlinePicker) syncFields(except int) {
	c := d.color
	values := [5]string{d.hex()[:7], strconv.Itoa(int(c.R)), strconv.Itoa(int(c.G)), strconv.Itoa(int(c.B)), strconv.Itoa((int(c.A)*100 + 127) / 255)}
	for i, value := range values {
		if i == except {
			continue
		}
		if d.fields[i] == nil {
			d.fields[i] = ui.NewSignal(value)
		} else {
			d.fields[i].Set(value)
		}
	}
	d.invalid = false
}

func (d *inlinePicker) edit(i int) {
	raw := strings.TrimSpace(d.fields[i].Peek())
	c := d.color
	d.invalid = true
	if i == 0 {
		raw = strings.TrimPrefix(raw, "#")
		v, ok := document.ParseInlineHex("#" + raw)
		if !ok {
			return
		}
		c.R, c.G, c.B = v[0], v[1], v[2]
		if len(raw) == 8 {
			c.A = v[3]
		}
	} else {
		n, err := strconv.ParseUint(raw, 10, 8)
		if err != nil {
			return
		}
		switch i {
		case 1:
			c.R = byte(n)
		case 2:
			c.G = byte(n)
		case 3:
			c.B = byte(n)
		case 4:
			if n > 100 {
				return
			}
			c.A = byte((n*255 + 50) / 100)
		}
	}
	d.edited = true
	d.setRGB(c)
	d.syncFields(i)
}

func (d *inlinePicker) choice() ColorPreset {
	v := d.hex()
	if d.bg {
		return ColorPreset{Background: &v}
	}
	return ColorPreset{Color: &v}
}

func (p *inlineColorPanel) preview(base ColorPreset) ColorPreset {
	if d := p.picker; d != nil && d.edited {
		if d.bg {
			base.Background = d.choice().Background
		} else {
			base.Color = d.choice().Color
		}
	}
	return base
}

func (p *inlineColorPanel) finishPicker(accept bool) {
	d, e := p.picker, p.editor
	if d == nil || e.colors != p || accept && d.invalid {
		return
	}
	accept = accept && d.edited
	if accept && p.slot >= 0 {
		p.drafts[p.slot] = p.preview(p.drafts[p.slot])
	}
	p.picker = nil
	if accept && p.slot < 0 {
		e.applyInlineColor(p, d.choice())
		return
	}
	e.Focus()
	e.invalidate()
}

func (p *inlineColorPanel) moreColors(bg bool, current *string, mixed bool) func() {
	e, pal := p.editor, p.palette
	title, label, palette := i18n.T("字色"), i18n.T("自定义字色"), e.page.TextColors
	if bg {
		title, label, palette = i18n.T("背景色"), i18n.T("自定义背景色"), e.page.Highlights
	}
	active := p.picker != nil && p.picker.bg == bg
	disabled := bg && p.kbd && p.slot < 0
	color := pal.text
	custom := false
	if current != nil && *current != "" {
		color, _ = inlinePaint(*current, palette)
		_, custom = document.ParseInlineHex(*current)
	} else if bg {
		color = e.page.Highlights["light-yellow"]
		color.A = 255
	}
	open := func() {
		if disabled || e.colors != p {
			return
		}
		if active {
			p.finishPicker(true)
			return
		}
		p.finishPicker(p.slot >= 0)
		if p.picker != nil {
			return
		}
		d := &inlinePicker{bg: bg, hue: 120, changed: ui.NewSignal(0)}
		d.setRGB(color)
		d.syncFields(-1)
		p.picker = d
		e.invalidate()
	}
	ui.Row().Style(s.Height(20), s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Text(title).Style(s.FontSize(12), s.TextColor(pal.muted))
		if mixed {
			ui.Text(i18n.T("混合")).Style(s.FontSize(12), s.TextColor(pal.muted))
		}
		ui.Box().Style(s.Grow(1))
		b := ui.ButtonBase().Key(fmt.Sprintf("inline-more-%t", bg)).Label(label).KeepFocus().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Height(20), s.Padding(0, 4), s.Radius(5), s.Cursor(s.CursorPointer), s.Hover(s.Background(pal.hoverBg)))
		if active || p.keyboard && p.row == len(p.buttons) && p.col == colorColumns {
			b.Style(s.Background(pal.hoverBg))
		}
		if disabled {
			b.Disabled(true).Style(s.Opacity(.38))
		} else {
			b.OnClick(open)
		}
		b.Children(func() {
			ui.Box().Style(s.Width(12), s.Height(12)).Draw(func(pt *ui.Painter, r ui.Rect) {
				if custom {
					pt.Fill(r, color, 3)
					pt.Border(r, pal.sep, 1, 3)
					return
				}
				for i := range 24 {
					a := float64(i) * math.Pi / 12
					x, y := float32(math.Cos(a)), float32(math.Sin(a))
					pt.Line(r.X+6+x*3, r.Y+6+y*3, r.X+6+x*5, r.Y+6+y*5, 1.6, pickerRGB(float64(i)*15, .78, 1))
				}
			})
			ui.Text(i18n.T("更多颜色")).Style(s.FontSize(11.5), s.TextColor(pal.muted))
			ui.Icon(iconChevronRight).Style(s.FontSize(11), s.TextColor(pal.muted))
		})
	})
	return open
}

func (p *inlineColorPanel) pickerView(layout *ui.Memo[inlineColorLayout]) {
	d, pal := p.picker, p.palette
	// The normal glass popover keeps the document focused. This panel also
	// needs to give keyboard focus to its five text fields.
	box := styleGlassSurface(ui.Column().Key(fmt.Sprintf("inline-picker-%t", d.bg)), pal, p.editor.page.CornerRadius(contextMenuRadius))
	box.Style(s.Dynamic(func() s.Attr {
		r := layout.Get()
		return s.Of(s.Width(min(r.width, pickerWidth)), s.Height(min(r.maxH, colorPanelHeight)))
	}), s.NoShrink(true), s.Padding(9), s.Gap(7), s.Overflow(s.Scroll), glassMenuTransition)
	box.OnKey(func(ev ui.KeyEvent) bool {
		if ev.Key == ui.KeyEscape {
			p.finishPicker(false)
			return true
		}
		return false
	})
	box.Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Height(24), s.Gap(4), s.NoShrink(true)).Children(func() {
			title := i18n.T("自定义字色")
			if d.bg {
				title = i18n.T("自定义背景色")
			}
			ui.Text(func() string {
				d.changed.Get()
				if d.invalid {
					return i18n.T("色值无效")
				}
				return title
			}).Style(s.TextColor(pal.text), s.FontSize(12), s.FontWeight(550), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			for _, accept := range []bool{false, true} {
				label := i18n.T("取消")
				if accept {
					label = i18n.T("完成")
					if p.slot < 0 {
						label = i18n.T("应用颜色")
					}
				}
				btn := ui.ButtonBase().Key(fmt.Sprintf("picker-action-%t", accept)).Label(label).KeepFocus().Style(s.Height(24), s.Padding(0, 7), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(pal.hoverBg)))
				ink := pal.muted
				if accept {
					ink = pal.onAccent
					btn.Style(s.Background(pal.accent), s.Hover(s.Background(pal.accent.Alpha(.88))))
					invalid := func() bool { d.changed.Get(); return d.invalid }
					btn.Disabled(invalid).Style(s.When(invalid, s.Opacity(.45)))
				}
				btn.Children(func() { ui.Text(label).Style(s.FontSize(12), s.TextColor(ink)) })
				btn.OnClick(func() { p.finishPicker(accept) })
			}
		})
		p.colorTrack(0)
		ui.Row().Style(s.Height(32), s.NoShrink(true), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { p.colorTrack(1); p.colorTrack(2) })
			sample := ui.Box().Style(s.Width(24), s.Height(24)).Draw(func(pt *ui.Painter, r ui.Rect) {
				pt.Clip(r, 12, func() { pickerChecks(pt, r, pal); pt.Fill(r, d.color, 0) })
				pt.Border(r, pal.sep, 1, 12)
			})
			ui.Effect(func() { d.changed.Get(); sample.Repaint() })
		})
		ui.Row().Style(s.Gap(4), s.NoShrink(true)).Children(func() {
			for i, label := range []string{"HEX", "R", "G", "B", "A"} {
				col := ui.Column().Style(s.MinWidth(0), s.Gap(3), s.Align(s.Center), s.Grow(1), s.Basis(0))
				if i == 0 {
					col.Style(s.Grow(2.6))
				}
				col.Children(func() {
					in := uimenu.BoundTextInput(d.fields[i])
					fieldLabel := label
					if i == 4 {
						fieldLabel = i18n.T("不透明度") + " (%)"
					}
					in.Key("picker-"+label).Label(fieldLabel).Style(s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Height(26), s.Padding(2, 2), s.TextAlign(s.Center), s.FontSize(11.5), s.TextColor(pal.text), s.Background(pal.opaqueBg), s.BorderColor(pal.sep), s.Focused(s.BorderColor(pal.accent)))
					if i == 0 {
						in.SetTextSelection(0, len(d.fields[i].Peek())).AutoFocus()
					}
					in.OnTextKey(func(k ui.TextKey) bool {
						if k.Key == ui.KeyEscape {
							p.finishPicker(false)
							return true
						}
						return false
					})
					in.OnChange(func() { d.edit(i); d.changed.Set(d.changed.Peek() + 1) })
					in.OnSubmit(func() { p.finishPicker(true) })
					ui.Text(label).Style(s.TextColor(pal.muted), s.FontSize(11))
				})
			}
		})
	})
}

func pickerChecks(pt *ui.Painter, r ui.Rect, pal glassMenuPalette) {
	pt.Fill(r, pal.opaqueBg, 0)
	for y := float32(0); y < r.H; y += 4 {
		for x := float32(int(y) % 8); x < r.W; x += 8 {
			pt.Fill(ui.Rect{X: r.X + x, Y: r.Y + y, W: min(4, r.W-x), H: min(4, r.H-y)}, pal.text.Alpha(.13), 0)
		}
	}
}

func (p *inlineColorPanel) colorTrack(kind int) {
	d, pal := p.picker, p.palette
	label := []string{i18n.T("饱和度与明度"), i18n.T("色相"), i18n.T("不透明度")}[kind]
	track := ui.Box().Key(fmt.Sprintf("picker-track-%d", kind)).Label(label).KeepFocus().Style(s.Cursor(s.CursorCrosshair))
	if kind == 0 {
		track.Style(s.Height(107), s.MinHeight(60))
	} else {
		track.Style(s.Height(16))
	}
	track.OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 || ev.Kind == ui.PointerCancel || p.picker != d {
			return
		}
		r := track.Bounds()
		if r.W <= 0 || r.H <= 0 {
			return
		}
		x := float64(min(1, max(0, ev.X/r.W)))
		switch kind {
		case 0:
			d.sat = x
			d.value = 1 - float64(min(1, max(0, ev.Y/r.H)))
		case 1:
			d.hue = x * 360
		case 2:
			d.color.A = uint8(x*255 + .5)
		}
		c := pickerRGB(d.hue, d.sat, d.value)
		c.A = d.color.A
		d.edited = true
		d.color = c
		d.syncFields(-1)
		d.changed.Set(d.changed.Peek() + 1)
	})
	ui.Effect(func() { d.changed.Get(); track.Repaint() })
	track.Draw(func(pt *ui.Painter, r ui.Rect) {
		white, black := pickerRGB(0, 0, 1), pickerRGB(0, 0, 0)
		ring := func(x, y, size float32) {
			pt.Border(ui.Rect{X: x - size/2 - 1, Y: y - size/2 - 1, W: size + 2, H: size + 2}, black.Alpha(.3), 1, size/2+1)
			pt.Border(ui.Rect{X: x - size/2, Y: y - size/2, W: size, H: size}, white, 2, size/2)
		}
		if kind == 0 {
			pt.FillGradient(r, ui.LinearGradient{From: white, To: pickerRGB(d.hue, 1, 1), Angle: 90}, 6)
			pt.FillGradient(r, ui.LinearGradient{From: black.Alpha(0), To: black, Angle: 180}, 6)
			ring(r.X+r.W*float32(d.sat), r.Y+r.H*float32(1-d.value), 12)
			return
		}
		r.Y += 4
		r.H = 8
		pos := float32(d.hue / 360)
		if kind == 1 {
			var stops [7]ui.GradientStop
			for i := range stops {
				stops[i] = ui.GradientStop{At: float32(i) / 6, Color: pickerRGB(float64(i)*60, 1, 1)}
			}
			pt.FillGradient(r, ui.LinearGradient{Stops: stops[:], Angle: 90}, 2)
		} else {
			pos = float32(d.color.A) / 255
			opaque := d.color
			opaque.A = 255
			pt.Clip(r, 2, func() {
				pickerChecks(pt, r, pal)
				pt.FillGradient(r, ui.LinearGradient{From: opaque.Alpha(0), To: opaque, Angle: 90}, 0)
			})
		}
		ring(r.X+r.W*pos, r.Y+4, 9)
	})
}

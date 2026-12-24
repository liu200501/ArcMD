package editor

import (
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	uiglass "github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ImageHUDLook holds the Liquid Glass material and theme-adaptive ink tokens
// for overlay HUD controls drawn over image and cover surfaces. It derives
// directly from ArcMD's right-click glass menu palette so image HUD pills,
// cover bars, and context menus share one frosted material.
type ImageHUDLook struct {
	Fill, HoverFill, ActiveFill, Border, Ink, MutedInk, Accent, AccentHover, OnAccent style.Color
	GlassTint, OpaqueBg, SheenTop, SheenBot, HoverTint                                style.Color
	Clarity                                                                           float32
	RimGrad                                                                           ui.LinearGradient
	Shadow                                                                            style.BoxShadow
}

// ImageHUDLookOf resolves Liquid Glass light/dark tokens matching ArcMD's
// right-click context menu surface for image and cover overlay controls.
func ImageHUDLookOf(t *ui.Theme, pg Page) ImageHUDLook {
	if t == nil {
		t = ui.LightTheme()
	}
	pal := glassMenuColors(t, pg)
	accent := pal.accent
	if accent.A == 0 {
		accent = style.RGB(59, 130, 246)
	}
	accentHover := accent.Mix(style.RGB(255, 255, 255), 0.12)
	onAccent := pal.onAccent
	if onAccent.A == 0 {
		onAccent = style.RGB(255, 255, 255)
	}

	if !t.Dark {
		return ImageHUDLook{
			Fill:        pal.glassTint,
			HoverFill:   pal.opaqueBg,
			ActiveFill:  pal.hoverBg,
			Border:      style.RGBA(0, 0, 0, 0.10),
			Ink:         pal.text,
			MutedInk:    pal.icon,
			Accent:      accent,
			AccentHover: accentHover,
			OnAccent:    onAccent,
			GlassTint:   pal.glassTint,
			OpaqueBg:    pal.opaqueBg,
			Clarity:     pal.clarity,
			SheenTop:    pal.sheenTop,
			SheenBot:    pal.sheenBot,
			HoverTint:   pal.hoverBg,
			RimGrad:     pal.rimGrad,
			Shadow:      style.BoxShadow{X: 0, Y: 4, Blur: 14, Spread: -2, Color: pal.shadow},
		}
	}

	return ImageHUDLook{
		Fill:        pal.glassTint,
		HoverFill:   pal.opaqueBg,
		ActiveFill:  pal.hoverBg,
		Border:      style.RGBA(255, 255, 255, 0.18),
		Ink:         pal.text,
		MutedInk:    pal.icon,
		Accent:      accent,
		AccentHover: accentHover,
		OnAccent:    onAccent,
		GlassTint:   pal.glassTint,
		OpaqueBg:    pal.opaqueBg,
		Clarity:     pal.clarity,
		SheenTop:    pal.sheenTop,
		SheenBot:    pal.sheenBot,
		HoverTint:   pal.hoverBg,
		RimGrad:     pal.rimGrad,
		Shadow:      style.BoxShadow{X: 0, Y: 6, Blur: 18, Spread: -2, Color: pal.shadow},
	}
}

func styleImageHUDGlass(el ui.Element, look ImageHUDLook, radius float32, hoverable bool) ui.Element {
	return el.
		Style(style.Background(style.Transparent), style.Radius(radius), style.BorderWidth(1)).
		Material(uimenu.GlassMaterial{
			Glass:  uiglass.Glass{Style: uiglass.Regular, Tint: look.GlassTint, Clarity: look.Clarity},
			Opaque: look.OpaqueBg,
		}).
		Style(ui.BorderGradient(look.RimGrad)).
		Style(style.Shadow(look.Shadow)).
		Draw(func(pt *ui.Painter, r ui.Rect) {
			pt.FillGradient(r, ui.LinearGradient{
				Angle: 135,
				Stops: []ui.GradientStop{
					{Color: look.SheenTop, At: 0},
					{Color: style.Transparent, At: 0.50},
					{Color: look.SheenBot, At: 1},
				},
			}, radius)
			if hoverable && pt.Hovered() {
				pt.Fill(r, look.HoverTint, radius)
			}
		})
}

// ImageHUDButtonOpts configures an ImageHUDButton.
type ImageHUDButtonOpts struct {
	Compact, Primary, KeepFocus bool
	Label, Tooltip              string
}

// ImageHUDButton builds a Liquid Glass pill button (or accent primary pill)
// for image and cover overlays.
func ImageHUDButton(key string, icon *ui.SVG, text string, look ImageHUDLook, opts ImageHUDButtonOpts) ui.Element {
	h, r, padX, gap, iconSize, fontSize := float32(28), float32(14), float32(10), float32(5), float32(13.5), float32(12.5)
	if opts.Compact {
		h, r, padX, gap, iconSize, fontSize = 24, 12, 8, 4, 11.5, 11
	}
	if text == "" {
		if opts.Compact {
			padX = 6
		} else {
			padX = 7
		}
	}

	b := ui.ButtonBase().Key(key).Style(
		style.Height(h),
		style.Radius(r),
		style.Padding(0, padX),
		style.Gap(gap),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Cursor(style.CursorPointer),
		style.FocusVisible(style.BorderWidth(2), style.BorderColor(style.Palette.Accent)),
	)

	ink := look.Ink
	if opts.Primary {
		b.Style(
			style.Background(look.Accent),
			style.Hover(style.Background(look.AccentHover)),
			style.Shadow(look.Shadow),
		)
		ink = look.OnAccent
	} else {
		styleImageHUDGlass(b, look, r, true)
	}

	label := opts.Label
	if label == "" {
		label = text
	}
	if label != "" {
		b.Label(label)
	}
	if opts.Tooltip != "" {
		b.Tooltip(opts.Tooltip)
	}
	if opts.KeepFocus {
		b.KeepFocus()
	}

	b.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(style.FontSize(iconSize), style.TextColor(ink))
		}
		if text != "" {
			ui.Text(text).Style(style.FontSize(fontSize), style.FontWeight(style.Medium), style.TextColor(ink), style.NoWrap(true))
		}
	})
	return b
}

// ImageHUDHint builds a non-interactive Liquid Glass hint pill drawn over an
// image or cover surface (such as during cover repositioning).
func ImageHUDHint(key string, icon *ui.SVG, text string, look ImageHUDLook, compact bool) ui.Element {
	h, r, padX, gap, iconSize, fontSize := float32(28), float32(14), float32(10), float32(5), float32(13), float32(12)
	if compact {
		h, r, padX, gap, iconSize, fontSize = 22, 11, 8, 4, 11, 10.5
	}

	row := ui.Row().Key(key).Style(
		style.Height(h),
		style.Padding(0, padX),
		style.Gap(gap),
		style.Align(style.Center),
	)
	styleImageHUDGlass(row, look, r, false)
	row.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(style.FontSize(iconSize), style.TextColor(look.MutedInk))
		}
		if text != "" {
			ui.Text(text).Style(style.FontSize(fontSize), style.TextColor(look.Ink), style.NoWrap(true))
		}
	})
	return row
}

// ImageHUDBadge builds a compact Liquid Glass badge drawn over a cover image
// (such as the "+N 图" multi-image indicator).
func ImageHUDBadge(key, text string, look ImageHUDLook) ui.Element {
	box := ui.Box().Key(key).Style(style.Padding(2, 7), style.Align(style.Center), style.Justify(style.Center))
	styleImageHUDGlass(box, look, 10, false)
	box.Children(func() {
		ui.Text(text).Style(style.FontSize(10.5), style.FontWeight(style.Medium), style.TextColor(look.Ink), style.NoWrap(true))
	})
	return box
}

// ImageHUDGroup builds the shared Liquid Glass pill container for grouped icon
// controls (such as image alignment and zoom pills).
func ImageHUDGroup(key string, look ImageHUDLook) ui.Element {
	row := ui.Row().Key(key).Style(
		style.Height(28),
		style.Padding(2),
		style.Gap(2),
		style.Align(style.Center),
	)
	return styleImageHUDGlass(row, look, 14, false)
}

// ImageHUDSegment builds an icon segment button designed to live inside an
// ImageHUDGroup.
func ImageHUDSegment(key string, icon *ui.SVG, tip string, look ImageHUDLook, active bool) ui.Element {
	btn := ui.ButtonBase().Key(key).Style(
		style.Width(24),
		style.Height(22),
		style.Radius(11),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(look.ActiveFill)),
		style.FocusVisible(style.BorderWidth(2), style.BorderColor(style.Palette.Accent)),
	).Label(tip).Tooltip(tip).KeepFocus()

	ink := look.MutedInk
	if active {
		btn.Style(style.Background(look.ActiveFill))
		ink = look.Accent
	}
	btn.Children(func() {
		ui.Icon(icon).Style(style.FontSize(13), style.TextColor(ink))
	})
	return btn
}

// CoverPositionBar renders the shared repositioning action buttons inside the
// caller's row: [居中], [取消], [保存位置].
func CoverPositionBar(prefix string, look ImageHUDLook, compact bool, onCenter, onCancel, onSave func()) {
	resetBtn := ImageHUDButton(prefix+"-reset", nil, i18n.T("居中"), look, ImageHUDButtonOpts{Compact: compact, KeepFocus: true})
	resetBtn.OnClick(func() {
		if onCenter != nil {
			onCenter()
		}
	})
	cancelBtn := ImageHUDButton(prefix+"-cancel", nil, i18n.T("取消"), look, ImageHUDButtonOpts{Compact: compact, KeepFocus: true})
	cancelBtn.OnClick(func() {
		if onCancel != nil {
			onCancel()
		}
	})
	saveBtn := ImageHUDButton(prefix+"-save", nil, i18n.T("保存位置"), look, ImageHUDButtonOpts{Compact: compact, Primary: true, KeepFocus: true})
	saveBtn.OnClick(func() {
		if onSave != nil {
			onSave()
		}
	})
}

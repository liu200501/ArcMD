package app

import (
	"bytes"
	"image/png"

	"github.com/Ciao1019/ArcMD/internal/editor"
)

func (a *App) exportMermaid(d *document, req editor.MermaidExport) {
	dark := a.paperDarkForDoc(d)
	t, pg := a.documentTheme(dark), a.pageStyleFor(d, dark)
	if req.WhitePaper() {
		t, pg = documentTheme(false), pageStyle(false)
	}
	win := a.hostWindowFor(d)
	name := d.title() + " - " + req.Title()
	if req.SVG {
		a.saveImageBytes(win, name+".svg", req.Vector(t, pg))
		return
	}
	img, err := req.Raster(t, pg)
	if err != nil {
		a.notify("导出失败。%v", err)
		return
	}
	done := func(data []byte, err error) {
		if err != nil {
			a.notify("导出失败。%v", err)
			return
		}
		if !req.Copy {
			a.saveImageBytes(win, name+".png", data)
			return
		}
		if err := a.writeClipboardImage(data); err != nil {
			a.notify("复制图片失败。%v", err)
			return
		}
		a.notify("已复制图片")
	}
	// MyGo shares text shaping with the window. Only the detached pixels
	// are handed to the encoder on a worker.
	a.inBackground(func() func() {
		var buf bytes.Buffer
		err := png.Encode(&buf, img)
		return func() { done(buf.Bytes(), err) }
	})
}

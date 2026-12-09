package editor

import (
	"bytes"
	"image"
	"image/draw"
	"image/gif"
	"math"
	"time"

	"github.com/Ciao1019/ArcMD/internal/imagecodec"
	"github.com/egoist/mygo/ui"
)

// Animation playback budgets: large or long animations adaptively downscale and/or
// sample frames (preserving total duration and compositing every intermediate
// frame) so real-world screen recordings and memes keep animating within
// bounded memory instead of silently freezing on frame 0.
const (
	animationMaxFrames = 300
	animationMaxSide   = 800
	animationMaxPixels = 32 << 20 // 32M pixels (~128 MiB RGBA upper bound across kept frames)
)

func shrinkRGBA(src *image.RGBA, dw, dh int) *image.RGBA {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	if dw >= sw && dh >= sh {
		out := image.NewRGBA(image.Rect(0, 0, sw, sh))
		copy(out.Pix, src.Pix)
		return out
	}
	out := image.NewRGBA(image.Rect(0, 0, dw, dh))
	if dw == 1 || dh == 1 {
		for y := range dh {
			sy := y * sh / dh
			srow := src.Pix[sy*src.Stride:]
			drow := out.Pix[y*out.Stride:]
			for x := range dw {
				sx := x * sw / dw
				copy(drow[x*4:x*4+4], srow[sx*4:sx*4+4])
			}
		}
		return out
	}
	// Fixed-point bilinear downsampling keeps screen-recording text and UI crisp.
	const shift = 16
	const one = 1 << shift
	scaleX := (int64(sw) << shift) / int64(dw)
	scaleY := (int64(sh) << shift) / int64(dh)
	maxSX := sw - 1
	maxSY := sh - 1
	for y := range dh {
		fy := (int64(y)*scaleY + (scaleY >> 1)) - (one >> 1)
		if fy < 0 {
			fy = 0
		}
		sy0 := int(fy >> shift)
		wy := int(fy & (one - 1))
		sy1 := sy0 + 1
		if sy0 >= maxSY {
			sy0, sy1, wy = maxSY, maxSY, 0
		}
		iwy := one - wy
		row0 := src.Pix[sy0*src.Stride:]
		row1 := src.Pix[sy1*src.Stride:]
		drow := out.Pix[y*out.Stride:]
		for x := range dw {
			fx := (int64(x)*scaleX + (scaleX >> 1)) - (one >> 1)
			if fx < 0 {
				fx = 0
			}
			sx0 := int(fx >> shift)
			wx := int(fx & (one - 1))
			sx1 := sx0 + 1
			if sx0 >= maxSX {
				sx0, sx1, wx = maxSX, maxSX, 0
			}
			iwx := one - wx
			o00 := sx0 * 4
			o10 := sx1 * 4
			d := x * 4
			for ch := range 4 {
				top := (int(row0[o00+ch])*iwx + int(row0[o10+ch])*wx + (one >> 1)) >> shift
				bot := (int(row1[o00+ch])*iwx + int(row1[o10+ch])*wx + (one >> 1)) >> shift
				drow[d+ch] = uint8((top*iwy + bot*wy + (one >> 1)) >> shift)
			}
		}
	}
	return out
}

func gifCanvasSize(g *gif.GIF) (int, int) {
	w, h := g.Config.Width, g.Config.Height
	if w > 0 && h > 0 {
		return w, h
	}
	for _, frame := range g.Image {
		if frame == nil {
			continue
		}
		b := frame.Bounds()
		if b.Max.X > w {
			w = b.Max.X
		}
		if b.Max.Y > h {
			h = b.Max.Y
		}
	}
	return w, h
}

func animationFitDimensions(w, h, keepCount int) (int, int) {
	dw, dh := w, h
	if dw > animationMaxSide || dh > animationMaxSide {
		if dw >= dh {
			dh = max(1, int(int64(dh)*animationMaxSide/int64(dw)))
			dw = animationMaxSide
		} else {
			dw = max(1, int(int64(dw)*animationMaxSide/int64(dh)))
			dh = animationMaxSide
		}
	}
	if total := int64(dw) * int64(dh) * int64(keepCount); total > animationMaxPixels {
		scale := math.Sqrt(float64(animationMaxPixels) / float64(total))
		dw = max(1, int(math.Floor(float64(dw)*scale)))
		dh = max(1, int(math.Floor(float64(dh)*scale)))
		for int64(dw)*int64(dh)*int64(keepCount) > animationMaxPixels && (dw > 1 || dh > 1) {
			if dw >= dh {
				dw--
			} else {
				dh--
			}
		}
	}
	return dw, dh
}

type animationSampler struct {
	frames                []*ui.Bitmap
	delays                []time.Duration
	width, height         int
	total, keep, lastSlot int
}

func newAnimationSampler(w, h, total int) animationSampler {
	keep := min(total, animationMaxFrames)
	width, height := animationFitDimensions(w, h, keep)
	return animationSampler{
		frames: make([]*ui.Bitmap, 0, keep),
		delays: make([]time.Duration, 0, keep),
		width:  width, height: height,
		total: total, keep: keep, lastSlot: -1,
	}
}

// add snapshots evenly spaced frames and accumulates skipped display time.
func (s *animationSampler) add(i int, canvas *image.RGBA, delay time.Duration) {
	// Include both endpoints so a finite animation holds its actual final frame.
	slot := int(int64(i) * int64(s.keep-1) / int64(max(1, s.total-1)))
	if slot == s.lastSlot {
		s.delays[len(s.delays)-1] += delay
		return
	}
	s.lastSlot = slot
	s.frames = append(s.frames, ui.NewBitmap(shrinkRGBA(canvas, s.width, s.height)))
	s.delays = append(s.delays, delay)
}

// DecodeAnimation loads composited frames for the document and book viewers.
func DecodeAnimation(data []byte) (ImageResource, bool) {
	if !imagecodec.IsAnimatedWebP(data) {
		frames, delays, w, h, ok := DecodeGIFFrames(data)
		if !ok {
			return ImageResource{}, false
		}
		return ImageResource{Bitmap: frames[0], Frames: frames, Delays: delays, Width: w, Height: h}, true
	}
	d, n, err := imagecodec.OpenWebPAnimation(data)
	if err != nil {
		return ImageResource{}, false
	}
	w, h := d.Bounds.Dx(), d.Bounds.Dy()
	sampler := newAnimationSampler(w, h, n)
	for i := range n {
		frame, delay, err := d.NextFrame()
		if err != nil {
			return ImageResource{}, false
		}
		if delay <= 10*time.Millisecond {
			delay = 100 * time.Millisecond
		}
		sampler.add(i, frame, delay)
	}
	return ImageResource{
		Bitmap: sampler.frames[0], Frames: sampler.frames, Delays: sampler.delays,
		Width: w, Height: h, LoopCount: d.LoopCount, LoadedAt: time.Now(),
	}, true
}

// DecodeThumbnail decodes a single displayed frame of a raster image, fitting
// it to maxSide without retaining the rest of an animation.
func DecodeThumbnail(data []byte, maxSide int) (*ui.Bitmap, error) {
	if !imagecodec.IsAnimatedWebP(data) {
		return ui.DecodeBitmapScaled(data, maxSide)
	}
	img, err := imagecodec.FirstWebPFrame(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if side := max(w, h); maxSide > 0 && side > maxSide {
		scale := func(n int) int { return max(1, int(int64(n)*int64(maxSide)/int64(side))) }
		img = shrinkRGBA(img, scale(w), scale(h))
	}
	return ui.NewBitmap(img), nil
}

// DecodeGIFFrames composes the frames of an animated GIF as a viewer shows them,
// honoring each frame's disposal and browser delay clamping (<= 10 ms -> 100 ms).
// Animations larger than the display or memory budget are adaptively downscaled
// and/or evenly sampled (accumulating skipped delays to preserve real playback
// speed) rather than freezing on frame 0. It returns the original logical width
// and height along with the composed frames and delays, or ok=false for still
// pictures or non-GIF data.
func DecodeGIFFrames(data []byte) (frames []*ui.Bitmap, delays []time.Duration, origW, origH int, ok bool) {
	if !bytes.HasPrefix(data, []byte("GIF8")) {
		return nil, nil, 0, 0, false
	}
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil || len(g.Image) < 2 {
		return nil, nil, 0, 0, false
	}
	w, h := gifCanvasSize(g)
	if w <= 0 || h <= 0 || int64(w)*int64(h) > imagecodec.MaxAnimationCanvasPixels {
		return nil, nil, 0, 0, false
	}
	n := len(g.Image)
	sampler := newAnimationSampler(w, h, n)

	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	var prevBuf *image.RGBA

	for i, frame := range g.Image {
		if frame == nil {
			continue
		}
		disposal := byte(0)
		if i < len(g.Disposal) {
			disposal = g.Disposal[i]
		}
		if disposal == gif.DisposalPrevious {
			if prevBuf == nil {
				prevBuf = image.NewRGBA(canvas.Bounds())
			}
			copy(prevBuf.Pix, canvas.Pix)
		}
		draw.Draw(canvas, frame.Bounds(), frame, frame.Bounds().Min, draw.Over)

		delay := 100 * time.Millisecond
		if i < len(g.Delay) && g.Delay[i] > 1 {
			delay = time.Duration(g.Delay[i]) * 10 * time.Millisecond
		}

		sampler.add(i, canvas, delay)

		switch disposal {
		case gif.DisposalBackground:
			draw.Draw(canvas, frame.Bounds(), image.Transparent, image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			copy(canvas.Pix, prevBuf.Pix)
		}
	}
	if len(sampler.frames) < 2 {
		return nil, nil, 0, 0, false
	}
	return sampler.frames, sampler.delays, w, h, true
}

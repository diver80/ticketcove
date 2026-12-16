package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

// RenderAppIconPNG renders the TicketCove app icon at size x size pixels,
// matching MailCove's visual family: dark navy squircle, sky-blue Kanban
// ticket board emblem, and bright green status sparkle badge.
func RenderAppIconPNG(size int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	s := float64(size) / 1024.0

	// 1. Dark navy macOS-style rounded squircle (padding 96px, radius 204px at 1024).
	pad := 96.0 * s
	rad := 204.0 * s
	minX, minY := pad, pad
	maxX, maxY := float64(size)-pad, float64(size)-pad

	sdfRoundRect := func(x, y, x0, y0, x1, y1, r float64) float64 {
		cx := (x0 + x1) * 0.5
		cy := (y0 + y1) * 0.5
		hx := (x1-x0)*0.5 - r
		hy := (y1-y0)*0.5 - r
		dx := math.Abs(x-cx) - hx
		dy := math.Abs(y-cy) - hy
		return math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - r
	}

	// Draw soft outer drop shadow + gradient squircle body + subtle top rim highlight.
	for y := 0; y < size; y++ {
		fy := float64(y) + 0.5
		t := clamp01((fy - minY) / (maxY - minY))
		// Deep MailCove navy vertical gradient: #252c48 -> #121524
		bgR := uint8(math.Round(37*(1-t) + 18*t))
		bgG := uint8(math.Round(44*(1-t) + 21*t))
		bgB := uint8(math.Round(72*(1-t) + 36*t))

		for x := 0; x < size; x++ {
			fx := float64(x) + 0.5
			dShadow := sdfRoundRect(fx, fy-16*s, minX, minY, maxX, maxY, rad)
			if dShadow < 32*s {
				shA := clamp01(1.0 - math.Max(0, dShadow)/(32*s))
				shA = shA * shA * 0.32
				blendPixel(img, x, y, color.NRGBA{R: 6, G: 8, B: 16, A: uint8(math.Round(shA * 255))})
			}

			d := sdfRoundRect(fx, fy, minX, minY, maxX, maxY, rad)
			cov := clamp01(0.5 - d)
			if cov > 0 {
				blendPixel(img, x, y, color.NRGBA{R: bgR, G: bgG, B: bgB, A: uint8(math.Round(cov * 255))})
				// Subtle inner bezel highlight along the rim.
				if d > -10*s && d <= 0 {
					rim := clamp01(1.0 - math.Abs(d+3*s)/(5*s))
					rimA := rim * (0.22*(1-t) + 0.08*t) * cov
					blendPixel(img, x, y, color.NRGBA{R: 185, G: 205, B: 255, A: uint8(math.Round(rimA * 255))})
				}
			}
		}
	}

	// Helper to paint an anti-aliased rounded rectangle.
	drawRoundRect := func(x0, y0, x1, y1, r float64, cTop, cBot color.NRGBA) {
		ix0 := max(0, int(math.Floor(x0-2)))
		ix1 := min(size-1, int(math.Ceil(x1+2)))
		iy0 := max(0, int(math.Floor(y0-2)))
		iy1 := min(size-1, int(math.Ceil(y1+2)))
		for y := iy0; y <= iy1; y++ {
			fy := float64(y) + 0.5
			t := clamp01((fy - y0) / math.Max(1, y1-y0))
			c := color.NRGBA{
				R: uint8(math.Round(float64(cTop.R)*(1-t) + float64(cBot.R)*t)),
				G: uint8(math.Round(float64(cTop.G)*(1-t) + float64(cBot.G)*t)),
				B: uint8(math.Round(float64(cTop.B)*(1-t) + float64(cBot.B)*t)),
				A: uint8(math.Round(float64(cTop.A)*(1-t) + float64(cBot.A)*t)),
			}
			for x := ix0; x <= ix1; x++ {
				fx := float64(x) + 0.5
				d := sdfRoundRect(fx, fy, x0, y0, x1, y1, r)
				cov := clamp01(0.5 - d)
				if cov > 0 {
					px := c
					px.A = uint8(math.Round(float64(c.A) * cov))
					blendPixel(img, x, y, px)
				}
			}
		}
	}

	// Helper to paint an anti-aliased rounded rectangle stroke (board frame).
	drawRoundRectStroke := func(x0, y0, x1, y1, r, stroke float64, cTop, cBot color.NRGBA) {
		half := stroke * 0.5
		ix0 := max(0, int(math.Floor(x0-half-2)))
		ix1 := min(size-1, int(math.Ceil(x1+half+2)))
		iy0 := max(0, int(math.Floor(y0-half-2)))
		iy1 := min(size-1, int(math.Ceil(y1+half+2)))
		for y := iy0; y <= iy1; y++ {
			fy := float64(y) + 0.5
			t := clamp01((fy - y0) / math.Max(1, y1-y0))
			c := color.NRGBA{
				R: uint8(math.Round(float64(cTop.R)*(1-t) + float64(cBot.R)*t)),
				G: uint8(math.Round(float64(cTop.G)*(1-t) + float64(cBot.G)*t)),
				B: uint8(math.Round(float64(cTop.B)*(1-t) + float64(cBot.B)*t)),
				A: 255,
			}
			for x := ix0; x <= ix1; x++ {
				fx := float64(x) + 0.5
				d := math.Abs(sdfRoundRect(fx, fy, x0, y0, x1, y1, r)) - half
				cov := clamp01(0.5 - d)
				if cov > 0 {
					px := c
					px.A = uint8(math.Round(255 * cov))
					blendPixel(img, x, y, px)
				}
			}
		}
	}

	// 2. Sky-blue outer board frame (matching MailCove's #8bb4ff -> #6b95f0).
	blueTop := color.NRGBA{R: 139, G: 180, B: 255, A: 255}
	blueBot := color.NRGBA{R: 103, G: 147, B: 242, A: 255}
	drawRoundRectStroke(256*s, 352*s, 736*s, 704*s, 52*s, 44*s, blueTop, blueBot)

	// 3. Three Kanban columns (Open / WIP / Done) inside the frame.
	colFillTop := color.NRGBA{R: 139, G: 180, B: 255, A: 245}
	colFillBot := color.NRGBA{R: 103, G: 147, B: 242, A: 245}
	// Column 1 (Open - medium height)
	drawRoundRect(322*s, 420*s, 420*s, 578*s, 22*s, colFillTop, colFillBot)
	// Column 2 (WIP - tallest)
	drawRoundRect(447*s, 420*s, 545*s, 636*s, 22*s, colFillTop, colFillBot)
	// Column 3 (Done - compact)
	drawRoundRect(572*s, 420*s, 670*s, 534*s, 22*s, colFillTop, colFillBot)

	// 4. MailCove-signature green badge at top-right with dark halo cutout + crisp white 4-point star.
	bx, by := 724.0*s, 344.0*s
	drawCircle(img, bx, by, 126*s, color.NRGBA{R: 22, G: 26, B: 44, A: 235})
	drawCircle(img, bx, by, 98*s, color.NRGBA{R: 170, G: 224, B: 112, A: 255})

	// White 4-point sparkle inside the green badge.
	starR := 56.0 * s
	sx0 := max(0, int(math.Floor(bx-starR-2)))
	sx1 := min(size-1, int(math.Ceil(bx+starR+2)))
	sy0 := max(0, int(math.Floor(by-starR-2)))
	sy1 := min(size-1, int(math.Ceil(by+starR+2)))
	for y := sy0; y <= sy1; y++ {
		fy := float64(y) + 0.5 - by
		for x := sx0; x <= sx1; x++ {
			fx := float64(x) + 0.5 - bx
			// Astroid curve: (|x|/R)^0.58 + (|y|/R)^0.58 <= 1
			v := math.Pow(math.Abs(fx)/starR, 0.58) + math.Pow(math.Abs(fy)/starR, 0.58)
			cov := clamp01((1.0 - v) * starR * 0.22)
			if cov > 0 {
				blendPixel(img, x, y, color.NRGBA{R: 255, G: 255, B: 255, A: uint8(math.Round(cov * 255))})
			}
		}
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

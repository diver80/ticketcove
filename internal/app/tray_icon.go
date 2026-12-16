package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"strconv"
	"strings"
)

func parseHexRGB(hex string) (uint8, uint8, uint8) {
	hex = strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(hex) != 6 {
		return 0x38, 0xbd, 0xf8
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return 0x38, 0xbd, 0xf8
	}
	return uint8(v >> 16), uint8((v >> 8) & 0xff), uint8(v & 0xff)
}

func blendPixel(img *image.NRGBA, x, y int, c color.NRGBA) {
	if c.A == 0 || x < 0 || y < 0 || x >= img.Bounds().Dx() || y >= img.Bounds().Dy() {
		return
	}
	dst := img.NRGBAAt(x, y)
	sa := float64(c.A) / 255.0
	da := float64(dst.A) / 255.0
	outA := sa + da*(1-sa)
	if outA <= 0 {
		return
	}
	blend := func(sc, dc uint8) uint8 {
		v := (float64(sc)*sa + float64(dc)*da*(1-sa)) / outA
		if v > 255 {
			v = 255
		}
		return uint8(math.Round(v))
	}
	img.SetNRGBA(x, y, color.NRGBA{
		R: blend(c.R, dst.R),
		G: blend(c.G, dst.G),
		B: blend(c.B, dst.B),
		A: uint8(math.Round(outA * 255)),
	})
}

func drawCircle(img *image.NRGBA, cx, cy, r float64, fill color.NRGBA) {
	minX := max(0, int(math.Floor(cx-r-1)))
	maxX := min(img.Bounds().Dx()-1, int(math.Ceil(cx+r+1)))
	minY := max(0, int(math.Floor(cy-r-1)))
	maxY := min(img.Bounds().Dy()-1, int(math.Ceil(cy+r+1)))
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
			cov := clamp01(r + 0.5 - d)
			if cov > 0 {
				c := fill
				c.A = uint8(math.Round(float64(fill.A) * cov))
				blendPixel(img, x, y, c)
			}
		}
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// renderBeaconPNG renders a 32x32 Retina (16x16 pt) menu bar beacon icon in
// the source's accent color, with optional unread (amber) or error (red) badge.
func renderBeaconPNG(hexColor string, hasUnread, hasError bool) []byte {
	const size = 32
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	r, g, b := parseHexRGB(hexColor)
	if hasError {
		r, g, b = 0xef, 0x44, 0x44
	}
	// Outer soft halo + solid colored beacon dot.
	drawCircle(img, 16, 16, 11.5, color.NRGBA{R: r, G: g, B: b, A: 65})
	drawCircle(img, 16, 16, 8.5, color.NRGBA{R: r, G: g, B: b, A: 255})
	// Subtle specular center highlight.
	drawCircle(img, 13.5, 13.5, 2.8, color.NRGBA{R: 255, G: 255, B: 255, A: 95})

	// Unread changes amber badge dot (top-right).
	if hasUnread && !hasError {
		drawCircle(img, 24.5, 7.5, 5.2, color.NRGBA{R: 20, G: 20, B: 24, A: 200})
		drawCircle(img, 24.5, 7.5, 3.8, color.NRGBA{R: 0xf5, G: 0x9e, B: 0x0b, A: 255})
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// renderFallbackTrayPNG renders a monochrome template icon for the fallback
// menu bar icon (shown when no individual source trays are active).
func renderFallbackTrayPNG() []byte {
	const size = 32
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	// Three tiny kanban columns in template black.
	cols := []struct{ x, h int }{
		{5, 16},
		{13, 22},
		{21, 12},
	}
	for _, c := range cols {
		for y := 6; y < 6+c.h; y++ {
			for x := c.x; x < c.x+6; x++ {
				img.SetNRGBA(x, y, color.NRGBA{R: 0, G: 0, B: 0, A: 255})
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// Package preview renders remote images inside a terminal.
package preview

import (
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"strings"
)

// Decode reads an image in any format the standard library supports.
func Decode(r io.Reader) (image.Image, error) {
	img, _, err := image.Decode(r)
	return img, err
}

// Fit returns the pixel size that fits src into a cols x rows character grid,
// assuming half-block rendering (2 image rows per text row) and terminal cells
// roughly twice as tall as wide.
func Fit(src image.Rectangle, cols, rows int) (w, h int) {
	sw, sh := src.Dx(), src.Dy()
	if sw <= 0 || sh <= 0 || cols <= 0 || rows <= 0 {
		return 0, 0
	}
	maxW, maxH := cols, rows*2
	scale := math.Min(float64(maxW)/float64(sw), float64(maxH)/float64(sh))
	if scale > 1 {
		scale = 1 // never upscale; blown-up thumbnails just look worse
	}
	w = int(math.Round(float64(sw) * scale))
	h = int(math.Round(float64(sh) * scale))
	return max(w, 1), max(h, 2)
}

// Resize downscales img to w x h by averaging source pixels, which keeps
// thumbnails readable where nearest-neighbour would alias badly.
func Resize(img image.Image, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	b := img.Bounds()
	if w <= 0 || h <= 0 || b.Empty() {
		return dst
	}
	xRatio := float64(b.Dx()) / float64(w)
	yRatio := float64(b.Dy()) / float64(h)

	for y := 0; y < h; y++ {
		y0 := b.Min.Y + int(float64(y)*yRatio)
		y1 := b.Min.Y + int(float64(y+1)*yRatio)
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < w; x++ {
			x0 := b.Min.X + int(float64(x)*xRatio)
			x1 := b.Min.X + int(float64(x+1)*xRatio)
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var rs, gs, bs, as, n uint64
			for sy := y0; sy < y1 && sy < b.Max.Y; sy++ {
				for sx := x0; sx < x1 && sx < b.Max.X; sx++ {
					r, g, bl, a := img.At(sx, sy).RGBA()
					rs += uint64(r >> 8)
					gs += uint64(g >> 8)
					bs += uint64(bl >> 8)
					as += uint64(a >> 8)
					n++
				}
			}
			if n == 0 {
				continue
			}
			dst.SetRGBA(x, y, color.RGBA{
				R: uint8(rs / n), G: uint8(gs / n), B: uint8(bs / n), A: uint8(as / n),
			})
		}
	}
	return dst
}

// HalfBlocks renders an image as text using the upper-half-block character:
// the foreground colour is the top pixel and the background the bottom one,
// giving two vertical pixels per character cell. Works in any 24-bit-colour
// terminal, including inside a full-screen TUI, unlike inline image protocols.
func HalfBlocks(img image.Image, cols, rows int) string {
	w, h := Fit(img.Bounds(), cols, rows)
	if w == 0 || h == 0 {
		return ""
	}
	if h%2 == 1 {
		h++
	}
	rgba := Resize(img, w, h)

	var b strings.Builder
	b.Grow(w * h / 2 * 40)
	for y := 0; y < h; y += 2 {
		for x := 0; x < w; x++ {
			top := rgba.RGBAAt(x, y)
			bot := rgba.RGBAAt(x, y+1)
			fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀",
				top.R, top.G, top.B, bot.R, bot.G, bot.B)
		}
		b.WriteString("\x1b[0m")
		if y+2 < h {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// BlockSize reports the character grid HalfBlocks will actually produce, so
// callers can lay out around it without measuring escape codes.
func BlockSize(src image.Rectangle, cols, rows int) (int, int) {
	w, h := Fit(src, cols, rows)
	if h%2 == 1 {
		h++
	}
	return w, h / 2
}

// asciiRamp goes from darkest to lightest.
const asciiRamp = " .:-=+*#%@"

// ASCII renders an image as monochrome characters, for terminals without
// 24-bit colour. One character is one pixel, so the source is squashed
// vertically to compensate for cells being about twice as tall as wide.
func ASCII(img image.Image, cols, rows int) string {
	b := img.Bounds()
	if b.Empty() || cols <= 0 || rows <= 0 {
		return ""
	}
	scale := math.Min(float64(cols)/float64(b.Dx()), float64(rows)/(float64(b.Dy())/2))
	if scale > 1 {
		scale = 1
	}
	w := max(int(math.Round(float64(b.Dx())*scale)), 1)
	h := max(int(math.Round(float64(b.Dy())*scale/2)), 1)
	rgba := Resize(img, w, h)

	var out strings.Builder
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := rgba.RGBAAt(x, y)
			// Rec. 601 luma, then index into the ramp.
			lum := (0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)) / 255
			i := int(lum * float64(len(asciiRamp)-1))
			out.WriteByte(asciiRamp[min(max(i, 0), len(asciiRamp)-1)])
		}
		if y+1 < h {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

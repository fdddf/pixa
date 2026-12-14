package preview

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"sync"
)

// InlineRows renders img with a graphics protocol as one string per text row,
// for full-screen UIs. Each row carries its own horizontal strip of the
// picture, drawn with the cursor saved and restored and then moved past it,
// so a row stands alone: when the UI repaints a single line (say, because
// the list cursor moved), that line redraws its slice of the picture instead
// of wiping it. A single tall image would be erased row by row, since the UI
// believes it occupies one line.
//
// ok is false when mode is not a graphics protocol.
func InlineRows(img image.Image, mode Mode, cols, rows int) (lines []string, ok bool) {
	if mode == ModeAuto {
		mode = Detect()
	}
	if mode != ModeITerm && mode != ModeKitty {
		return nil, false
	}
	w, h := BlockSize(img.Bounds(), cols, rows)
	if w <= 0 || h <= 0 {
		return nil, false
	}
	key := rowsKey{img: img, mode: mode, w: w, h: h}
	if lines, ok := rowsCache.get(key); ok {
		return lines, true
	}

	src := toRGBA(capPixels(img, w*20, h*40))
	b := src.Bounds()
	lines = make([]string, h)
	for i := range h {
		y0 := b.Min.Y + i*b.Dy()/h
		y1 := b.Min.Y + (i+1)*b.Dy()/h
		if y1 <= y0 {
			y1 = y0 + 1
		}
		strip := src.SubImage(image.Rect(b.Min.X, y0, b.Max.X, y1))
		var esc string
		if mode == ModeITerm {
			esc = itermStrip(strip, w)
		} else {
			esc = kittyStrip(strip, w, i)
		}
		if esc == "" {
			return nil, false
		}
		// DECSC/DECRC: terminals disagree on where the cursor ends up after
		// an image, so put it back and step over the strip ourselves.
		lines[i] = "\x1b7" + esc + "\x1b8" + fmt.Sprintf("\x1b[%dC", w)
	}
	rowsCache.put(key, lines)
	return lines, true
}

// itermStrip draws one row as JPEG, which keeps a photo's payload several
// times smaller than PNG; the strip is stretched to exactly w x 1 cells.
func itermStrip(img image.Image, w int) string {
	var raw bytes.Buffer
	if err := jpeg.Encode(&raw, img, &jpeg.Options{Quality: 90}); err != nil {
		return ""
	}
	data := base64.StdEncoding.EncodeToString(raw.Bytes())
	return fmt.Sprintf("\x1b]1337;File=inline=1;size=%d;width=%d;height=1;preserveAspectRatio=0:%s\a",
		raw.Len(), w, data)
}

// kittyStrip draws one row as PNG (the only compressed format Kitty takes).
// Each row reuses a fixed image id, so a repaint replaces the old strip
// rather than piling up images; q=2 stops the terminal from answering on
// stdin, where the UI would read the reply as key presses.
func kittyStrip(img image.Image, w, row int) string {
	var raw bytes.Buffer
	if err := png.Encode(&raw, img); err != nil {
		return ""
	}
	data := base64.StdEncoding.EncodeToString(raw.Bytes())
	const chunk = 4096
	var out bytes.Buffer
	first := true
	for len(data) > 0 {
		n := min(chunk, len(data))
		part := data[:n]
		data = data[n:]
		more := 0
		if len(data) > 0 {
			more = 1
		}
		if first {
			fmt.Fprintf(&out, "\x1b_Ga=T,f=100,q=2,C=1,i=%d,c=%d,r=1,m=%d;%s\x1b\\", kittyRowID+row, w, more, part)
			first = false
		} else {
			fmt.Fprintf(&out, "\x1b_Gm=%d;%s\x1b\\", more, part)
		}
	}
	return out.String()
}

// kittyRowID is an arbitrary base for the per-row image ids.
const kittyRowID = 0x70780000

func toRGBA(img image.Image) *image.RGBA {
	if r, ok := img.(*image.RGBA); ok {
		return r
	}
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	return dst
}

// rowsCache keeps the last few encodings: the view is redrawn on every
// keypress and progress tick, and encoding a picture each time would lag.
type rowsKey struct {
	img  image.Image
	mode Mode
	w, h int
}

type stripCache struct {
	mu      sync.Mutex
	order   []rowsKey
	entries map[rowsKey][]string
}

var rowsCache = &stripCache{entries: map[rowsKey][]string{}}

func (c *stripCache) get(k rowsKey) ([]string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.entries[k]
	return v, ok
}

func (c *stripCache) put(k rowsKey, v []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.entries[k]; !ok {
		c.order = append(c.order, k)
	}
	c.entries[k] = v
	for len(c.order) > 4 {
		delete(c.entries, c.order[0])
		c.order = c.order[1:]
	}
}

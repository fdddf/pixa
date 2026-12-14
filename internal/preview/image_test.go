package preview

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"strings"
	"testing"
)

func testImage(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 255 / max(w-1, 1)), G: uint8(y * 255 / max(h-1, 1)), B: 128, A: 255})
		}
	}
	return img
}

// noisyImage is incompressible enough that its PNG must span several chunks.
func noisyImage(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	rnd := rand.New(rand.NewSource(1))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(rnd.Intn(256)), G: uint8(rnd.Intn(256)), B: uint8(rnd.Intn(256)), A: 255})
		}
	}
	return img
}

// countLines is the number of terminal rows a rendered block occupies.
func countLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

func TestFitNeverUpscalesOrOverflows(t *testing.T) {
	tests := []struct {
		name         string
		srcW, srcH   int
		cols, rows   int
		wantW, wantH int
	}{
		{"wide image is limited by columns", 800, 400, 40, 40, 40, 20},
		{"tall image is limited by rows", 400, 800, 40, 10, 10, 20},
		{"small image is left alone", 20, 10, 40, 40, 20, 10},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w, h := Fit(image.Rect(0, 0, tc.srcW, tc.srcH), tc.cols, tc.rows)
			if w != tc.wantW || h != tc.wantH {
				t.Errorf("Fit = %dx%d, want %dx%d", w, h, tc.wantW, tc.wantH)
			}
			if w > tc.cols || h > tc.rows*2 {
				t.Errorf("Fit overflowed the %dx%d grid: %dx%d", tc.cols, tc.rows, w, h)
			}
		})
	}
}

func TestHalfBlocksFitsTheGrid(t *testing.T) {
	img := testImage(200, 100)
	const cols, rows = 30, 12

	out := HalfBlocks(img, cols, rows)
	if out == "" {
		t.Fatal("HalfBlocks produced nothing")
	}
	if got := countLines(out); got > rows {
		t.Errorf("rendered %d rows, want at most %d", got, rows)
	}
	// Every cell is one upper-half block with a foreground and a background.
	for i, line := range strings.Split(out, "\n") {
		if n := strings.Count(line, "▀"); n > cols {
			t.Errorf("line %d has %d cells, want at most %d", i, n, cols)
		}
		if !strings.Contains(line, "\x1b[38;2;") || !strings.Contains(line, "\x1b[48;2;") {
			t.Errorf("line %d is missing truecolor escapes", i)
		}
	}
	if !strings.HasSuffix(out, "\x1b[0m") {
		t.Error("output does not reset the terminal colour at the end")
	}

	wantCols, wantRows := BlockSize(img.Bounds(), cols, rows)
	if got := countLines(out); got != wantRows {
		t.Errorf("BlockSize said %d rows, HalfBlocks produced %d", wantRows, got)
	}
	if n := strings.Count(strings.Split(out, "\n")[0], "▀"); n != wantCols {
		t.Errorf("BlockSize said %d cols, HalfBlocks produced %d", wantCols, n)
	}
}

func TestASCIIFitsTheGrid(t *testing.T) {
	out := ASCII(testImage(400, 200), 40, 20)
	lines := strings.Split(out, "\n")
	if len(lines) > 20 {
		t.Errorf("rendered %d rows, want at most 20", len(lines))
	}
	for i, l := range lines {
		if len([]rune(l)) > 40 {
			t.Errorf("line %d is %d columns, want at most 40", i, len([]rune(l)))
		}
		if strings.ContainsRune(l, '\x1b') {
			t.Errorf("line %d contains escape codes; ASCII mode must be plain", i)
		}
	}
}

func TestRenderModes(t *testing.T) {
	img := testImage(120, 80)

	if got := Render(img, ModeNone, 40, 20); got != "" {
		t.Errorf("ModeNone rendered %d bytes, want nothing", len(got))
	}
	if got := Render(img, ModeASCII, 40, 20); strings.ContainsRune(got, '\x1b') {
		t.Error("ModeASCII emitted escape codes")
	}
	if got := Render(img, ModeBlocks, 40, 20); !strings.Contains(got, "▀") {
		t.Error("ModeBlocks did not use half blocks")
	}

	iterm := Render(img, ModeITerm, 40, 20)
	if !strings.HasPrefix(iterm, "\x1b]1337;File=inline=1;") || !strings.HasSuffix(iterm, "\a") {
		t.Errorf("iTerm2 output is not a well-formed inline image: %.60q", iterm)
	}

	kitty := Render(img, ModeKitty, 40, 20)
	if !strings.HasPrefix(kitty, "\x1b_Ga=T,f=100,") {
		t.Errorf("kitty output is not a graphics command: %.60q", kitty)
	}
	if !strings.HasSuffix(kitty, "\x1b\\") {
		t.Error("kitty output is not terminated")
	}
}

// The Kitty protocol requires the base64 payload to arrive in <=4096-byte
// chunks, with m=1 on every chunk but the last.
func TestKittyChunking(t *testing.T) {
	out := Render(noisyImage(600, 400), ModeKitty, 80, 40)
	parts := strings.Split(out, "\x1b\\")
	parts = parts[:len(parts)-1] // trailing empty piece after the final terminator
	if len(parts) < 2 {
		t.Fatalf("expected a chunked payload, got %d chunk(s)", len(parts))
	}
	for i, p := range parts {
		payload := p[strings.Index(p, ";")+1:]
		if len(payload) > 4096 {
			t.Errorf("chunk %d is %d bytes, over the 4096 limit", i, len(payload))
		}
		last := i == len(parts)-1
		if strings.Contains(p, "m=1") == last {
			t.Errorf("chunk %d (last=%v) has the wrong continuation flag", i, last)
		}
	}
}

func TestParseMode(t *testing.T) {
	for _, name := range Modes {
		if _, err := ParseMode(name); err != nil {
			t.Errorf("ParseMode(%q) = %v", name, err)
		}
	}
	if m, err := ParseMode(""); err != nil || m != ModeAuto {
		t.Errorf(`ParseMode("") = %v, %v; want auto`, m, err)
	}
	if _, err := ParseMode("sixel"); err == nil {
		t.Error("ParseMode accepted an unsupported mode")
	}
}

func TestDecodePNG(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, testImage(8, 8)); err != nil {
		t.Fatal(err)
	}
	img, err := Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 8 {
		t.Errorf("decoded %v", img.Bounds())
	}
}

func TestInlineRowsOneStripPerRow(t *testing.T) {
	img := testImage(640, 427)
	for _, mode := range []Mode{ModeITerm, ModeKitty} {
		lines, ok := InlineRows(img, mode, 40, 20)
		if !ok {
			t.Fatalf("%s: InlineRows not ok", mode)
		}
		_, h := BlockSize(img.Bounds(), 40, 20)
		if len(lines) != h {
			t.Errorf("%s: %d lines, want %d", mode, len(lines), h)
		}
		for i, l := range lines {
			if strings.Contains(l, "\n") {
				t.Fatalf("%s: row %d contains a newline", mode, i)
			}
			if !strings.HasPrefix(l, "\x1b7") || !strings.Contains(l, "\x1b8\x1b[") {
				t.Errorf("%s: row %d does not restore and advance the cursor", mode, i)
			}
		}
		again, _ := InlineRows(img, mode, 40, 20)
		if &again[0] != &lines[0] {
			t.Errorf("%s: second call was not served from the cache", mode)
		}
	}
	if _, ok := InlineRows(img, ModeBlocks, 40, 20); ok {
		t.Error("blocks mode should not produce inline rows")
	}
}

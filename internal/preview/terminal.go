package preview

import (
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"strings"
)

// Mode is how a preview is drawn.
type Mode string

const (
	ModeAuto   Mode = "auto"
	ModeITerm  Mode = "iterm"  // iTerm2 inline images protocol
	ModeKitty  Mode = "kitty"  // Kitty graphics protocol (also Ghostty, WezTerm)
	ModeBlocks Mode = "blocks" // half-block characters, works everywhere
	ModeASCII  Mode = "ascii"
	ModeNone   Mode = "none"
)

// Modes lists every accepted --preview value.
var Modes = []string{"auto", "iterm", "kitty", "blocks", "ascii", "none"}

// ParseMode validates a mode name.
func ParseMode(s string) (Mode, error) {
	m := Mode(strings.ToLower(strings.TrimSpace(s)))
	if m == "" {
		return ModeAuto, nil
	}
	for _, v := range Modes {
		if string(m) == v {
			return m, nil
		}
	}
	return "", fmt.Errorf("invalid preview mode %q (allowed: %s)", s, strings.Join(Modes, ", "))
}

// Detect picks the best mode for the current terminal. Inline image protocols
// are only reported when the terminal actually implements them; everything
// else falls back to half-blocks, which need nothing but 24-bit colour.
func Detect() Mode {
	if os.Getenv("PIXA_PREVIEW") != "" {
		if m, err := ParseMode(os.Getenv("PIXA_PREVIEW")); err == nil {
			return m
		}
	}
	term := os.Getenv("TERM")
	prog := strings.ToLower(os.Getenv("TERM_PROGRAM"))

	// tmux and screen multiplex the escape stream; passthrough for graphics
	// protocols is fiddly and often disabled, so stay with half-blocks.
	if strings.HasPrefix(term, "screen") || os.Getenv("TMUX") != "" {
		return ModeBlocks
	}
	switch {
	case term == "xterm-kitty" || os.Getenv("KITTY_WINDOW_ID") != "":
		return ModeKitty
	case prog == "ghostty" || os.Getenv("GHOSTTY_RESOURCES_DIR") != "":
		return ModeKitty
	case prog == "iterm.app" || os.Getenv("LC_TERMINAL") == "iTerm2":
		return ModeITerm
	case prog == "weztermticker" || strings.Contains(prog, "wezterm"):
		return ModeKitty
	case prog == "vscode":
		return ModeITerm
	case prog == "termon": // ServerPanel: xterm.js image addon, iTerm2 + Sixel
		return ModeITerm
	}
	if strings.Contains(term, "256color") || os.Getenv("COLORTERM") != "" {
		return ModeBlocks
	}
	return ModeASCII
}

// HiRes reports whether mode draws real pixels, so a larger source image is
// worth fetching. ModeAuto is resolved first.
func HiRes(mode Mode) bool {
	if mode == ModeAuto {
		mode = Detect()
	}
	return mode == ModeITerm || mode == ModeKitty
}

// Inline renders an image using a terminal graphics protocol. The returned
// string is a single escape sequence that draws at the cursor and occupies
// `cols` columns; ok is false when mode is not a graphics protocol.
func Inline(img image.Image, mode Mode, cols, rows int) (s string, ok bool) {
	switch mode {
	case ModeITerm, ModeKitty:
	default:
		return "", false
	}
	var buf strings.Builder
	enc := base64.NewEncoder(base64.StdEncoding, &buf)
	if err := png.Encode(enc, img); err != nil {
		return "", false
	}
	enc.Close()
	data := buf.String()

	if mode == ModeITerm {
		return fmt.Sprintf("\x1b]1337;File=inline=1;size=%d;width=%d;height=%d;preserveAspectRatio=1:%s\a",
			len(data), cols, rows, data), true
	}
	return kittyChunks(data, cols, rows), true
}

// kittyChunks emits a Kitty graphics command. The payload must be split into
// 4096-byte chunks, with m=1 on every chunk but the last.
func kittyChunks(data string, cols, rows int) string {
	const chunk = 4096
	var b strings.Builder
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
			// a=T transmit-and-display, f=100 PNG, c/r size in cells.
			fmt.Fprintf(&b, "\x1b_Ga=T,f=100,c=%d,r=%d,m=%d;%s\x1b\\", cols, rows, more, part)
			first = false
		} else {
			fmt.Fprintf(&b, "\x1b_Gm=%d;%s\x1b\\", more, part)
		}
	}
	return b.String()
}

// Render draws an image with the given mode, resolving ModeAuto first.
// The result always fits in cols x rows character cells.
func Render(img image.Image, mode Mode, cols, rows int) string {
	if mode == ModeAuto {
		mode = Detect()
	}
	switch mode {
	case ModeNone:
		return ""
	case ModeASCII:
		return ASCII(img, cols, rows)
	case ModeITerm, ModeKitty:
		w, h := BlockSize(img.Bounds(), cols, rows)
		// The terminal only ever shows w x h cells, so there is no point
		// pushing a 4000px original through the escape stream. Cap the pixel
		// size generously (no font has cells wider than ~20px) and never
		// upscale.
		if s, ok := Inline(capPixels(img, w*20, h*40), mode, w, h); ok {
			return s
		}
		fallthrough
	default:
		return HalfBlocks(img, cols, rows)
	}
}

// capPixels downscales img so it fits within maxW x maxH pixels, returning it
// unchanged when it already does.
func capPixels(img image.Image, maxW, maxH int) image.Image {
	b := img.Bounds()
	if b.Empty() || maxW <= 0 || maxH <= 0 || (b.Dx() <= maxW && b.Dy() <= maxH) {
		return img
	}
	scale := math.Min(float64(maxW)/float64(b.Dx()), float64(maxH)/float64(b.Dy()))
	return Resize(img, max(int(float64(b.Dx())*scale), 1), max(int(float64(b.Dy())*scale), 1))
}

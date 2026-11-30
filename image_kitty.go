package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/nfnt/resize"
)

// Image protocol values for the `image_protocol` config key.
const (
	ImageProtocolAuto      = "auto"
	ImageProtocolKitty     = "kitty"
	ImageProtocolHalfBlock = "halfblock"
)

// maxKittyImagePx caps the width/height of the PNG handed to the terminal.
const maxKittyImagePx = 2000

// normalizeImageProtocol maps arbitrary config input to a known protocol value.
func normalizeImageProtocol(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case ImageProtocolKitty:
		return ImageProtocolKitty
	case ImageProtocolHalfBlock, "half-block", "none", "off":
		return ImageProtocolHalfBlock
	}
	return ImageProtocolAuto
}

// detectKittyGraphics reports whether the terminal is known to support the Kitty graphics
// protocol with unicode placeholders (Ghostty and Kitty).
// getenv is injectable for tests.
func detectKittyGraphics(getenv func(string) string) bool {
	term := strings.ToLower(getenv("TERM"))
	prog := strings.ToLower(getenv("TERM_PROGRAM"))
	switch {
	case strings.Contains(term, "ghostty"), strings.Contains(term, "kitty"):
		return true
	case prog == "ghostty", prog == "kitty":
		return true
	case getenv("KITTY_WINDOW_ID") != "", getenv("GHOSTTY_RESOURCES_DIR") != "":
		return true
	}
	return false
}

// resolveKittyGraphics combines the configured protocol with terminal detection.
func resolveKittyGraphics(protocol string, getenv func(string) string) bool {
	switch normalizeImageProtocol(protocol) {
	case ImageProtocolKitty:
		return true
	case ImageProtocolHalfBlock:
		return false
	}
	return detectKittyGraphics(getenv)
}

// kittyImageID derives a stable non-zero 24-bit image id from a string.
// 24 bits lets the id travel in the placeholder cells' foreground colour.
func kittyImageID(s string) uint32 {
	sum := sha256.Sum256([]byte(s))
	id := binary.BigEndian.Uint32(sum[:4]) & 0xFFFFFF
	if id == 0 {
		id = 1
	}
	return id
}

// cellPixelSize returns the terminal cell size in pixels, defaulting to 8x16.
func cellPixelSize() (int, int) {
	w, h := terminalCellPixels()
	if w < 1 || h < 1 {
		return 8, 16
	}
	return w, h
}

// kittyFit returns the cell grid an imgW x imgH image occupies inside a cols x rows box.
func kittyFit(imgW, imgH, cols, rows, cellW, cellH int) (int, int) {
	if imgW < 1 || imgH < 1 {
		return 1, 1
	}
	boxW := float64(cols * cellW)
	boxH := float64(rows * cellH)
	scale := boxW / float64(imgW)
	if s := boxH / float64(imgH); s < scale {
		scale = s
	}
	if scale > 2 {
		scale = 2
	}
	gc := int(float64(imgW)*scale/float64(cellW) + 0.5)
	gr := int(float64(imgH)*scale/float64(cellH) + 0.5)
	if gc < 1 {
		gc = 1
	}
	if gr < 1 {
		gr = 1
	}
	if gc > cols {
		gc = cols
	}
	if gr > rows {
		gr = rows
	}
	return gc, gr
}

// kittyPlaceholderLines builds the text rows that the terminal replaces with image pixels.
func kittyPlaceholderLines(id uint32, cols, rows int) []string {
	fg := fmt.Sprintf("\x1b[38;2;%d;%d;%dm", (id>>16)&0xFF, (id>>8)&0xFF, id&0xFF)
	lines := make([]string, 0, rows)
	var sb strings.Builder
	for r := 0; r < rows; r++ {
		sb.Reset()
		sb.WriteString(fg)
		for c := 0; c < cols; c++ {
			sb.WriteRune(kitty.Placeholder)
			sb.WriteRune(kitty.Diacritic(r))
			sb.WriteRune(kitty.Diacritic(c))
		}
		sb.WriteString("\x1b[39m")
		lines = append(lines, sb.String())
	}
	return lines
}

var (
	kittyMu     sync.Mutex
	kittyLastID uint32
)

// kittyWrap wraps an escape sequence in a tmux passthrough when running inside tmux.
// tmux needs `set -g allow-passthrough on` for this to reach the outer terminal.
func kittyWrap(seq string) string {
	if os.Getenv("TMUX") == "" {
		return seq
	}
	return "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
}

// kittyTransmitSeq builds the command that loads a PNG file by path and creates a virtual
// placement of cols x rows cells for unicode placeholders.
func kittyTransmitSeq(id uint32, path string, cols, rows int) string {
	payload := base64.StdEncoding.EncodeToString([]byte(path))
	return fmt.Sprintf("\x1b_Ga=T,U=1,t=f,f=100,i=%d,c=%d,r=%d,q=2;%s\x1b\\", id, cols, rows, payload)
}

// prepareKittyImage downsizes the image to a PNG, sends it to the terminal and returns the
// placeholder lines to put in the view.
// Animated images return an error so the caller can fall back to half-block frames.
func prepareKittyImage(filePath string, cols, rows int) ([]string, error) {
	imgs, _, err := decodePreviewImages(filePath)
	if err != nil {
		return nil, err
	}
	if len(imgs) != 1 {
		return nil, fmt.Errorf("animated image")
	}
	img := imgs[0]
	b := img.Bounds()
	cw, ch := cellPixelSize()
	gc, gr := kittyFit(b.Dx(), b.Dy(), cols, rows, cw, ch)

	// Downscale only; the terminal stretches the PNG over the cell grid.
	targetW, targetH := b.Dx(), b.Dy()
	limitW, limitH := gc*cw*2, gr*ch*2
	if limitW > maxKittyImagePx {
		limitW = maxKittyImagePx
	}
	if limitH > maxKittyImagePx {
		limitH = maxKittyImagePx
	}
	if targetW > limitW || targetH > limitH {
		sx := float64(limitW) / float64(targetW)
		sy := float64(limitH) / float64(targetH)
		s := sx
		if sy < s {
			s = sy
		}
		targetW = int(float64(targetW)*s + 0.5)
		targetH = int(float64(targetH)*s + 0.5)
		if targetW < 1 {
			targetW = 1
		}
		if targetH < 1 {
			targetH = 1
		}
		img = resize.Resize(uint(targetW), uint(targetH), img, resize.Bilinear)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, imageToNRGBA(img)); err != nil {
		return nil, err
	}
	cacheDir, err := GetCacheDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(cacheDir, "previews", "kitty")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%dx%d", filePath, gc, gr)))
	pngPath := filepath.Join(dir, fmt.Sprintf("%x.png", sum[:12]))
	if _, err := os.Stat(pngPath); err != nil {
		tmp := pngPath + ".tmp"
		if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
			return nil, err
		}
		if err := os.Rename(tmp, pngPath); err != nil {
			return nil, err
		}
	}

	id := kittyImageID(fmt.Sprintf("%s:%dx%d", filePath, gc, gr))
	kittyMu.Lock()
	defer kittyMu.Unlock()
	var out strings.Builder
	if kittyLastID != 0 && kittyLastID != id {
		fmt.Fprintf(&out, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", kittyLastID)
	}
	out.WriteString(kittyTransmitSeq(id, pngPath, gc, gr))
	if _, err := os.Stdout.WriteString(kittyWrap(out.String())); err != nil {
		return nil, err
	}
	kittyLastID = id
	return kittyPlaceholderLines(id, gc, gr), nil
}

// imageToNRGBA converts any image to NRGBA so PNG encoding keeps transparency.
func imageToNRGBA(img image.Image) *image.NRGBA {
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			out.Set(x, y, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return out
}

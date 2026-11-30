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
	"time"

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
	kittyLastID []uint32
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

// prepareKittyImage downsizes every frame to a PNG, sends them to the terminal and returns
// the placeholder lines per frame plus their delays.
// Each frame is its own terminal image, so animation is just swapping which id the
// placeholder cells point at.
func prepareKittyImage(filePath string, cols, rows int) ([][]string, []time.Duration, error) {
	imgs, delays, err := decodePreviewImages(filePath)
	if err != nil {
		return nil, nil, err
	}
	b := imgs[0].Bounds()
	cw, ch := cellPixelSize()
	gc, gr := kittyFit(b.Dx(), b.Dy(), cols, rows, cw, ch)

	// Downscale only; the terminal stretches the PNG over the cell grid.
	// Animated images get a tighter cap since every frame stays in terminal memory.
	scale := 2
	maxPx := maxKittyImagePx
	if len(imgs) > 1 {
		scale, maxPx = 1, 800
	}
	limitW, limitH := gc*cw*scale, gr*ch*scale
	if limitW > maxPx {
		limitW = maxPx
	}
	if limitH > maxPx {
		limitH = maxPx
	}

	cacheDir, err := GetCacheDir()
	if err != nil {
		return nil, nil, err
	}
	dir := filepath.Join(cacheDir, "previews", "kitty")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}

	var out strings.Builder
	kittyMu.Lock()
	defer kittyMu.Unlock()
	for _, old := range kittyLastID {
		fmt.Fprintf(&out, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", old)
	}
	var ids []uint32
	frames := make([][]string, 0, len(imgs))
	for i, img := range imgs {
		key := fmt.Sprintf("%s:%dx%d:%d", filePath, gc, gr, i)
		sum := sha256.Sum256([]byte(key))
		pngPath := filepath.Join(dir, fmt.Sprintf("%x.png", sum[:12]))
		if _, err := os.Stat(pngPath); err != nil {
			if err := writeKittyPNG(pngPath, img, limitW, limitH); err != nil {
				return nil, nil, err
			}
		}
		id := kittyImageID(key)
		ids = append(ids, id)
		out.WriteString(kittyTransmitSeq(id, pngPath, gc, gr))
		frames = append(frames, kittyPlaceholderLines(id, gc, gr))
	}
	if _, err := os.Stdout.WriteString(kittyWrap(out.String())); err != nil {
		return nil, nil, err
	}
	kittyLastID = ids
	return frames, delays, nil
}

// writeKittyPNG downsizes img to fit limitW x limitH and writes it atomically as a PNG.
func writeKittyPNG(path string, img image.Image, limitW, limitH int) error {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > limitW || h > limitH {
		s := float64(limitW) / float64(w)
		if sy := float64(limitH) / float64(h); sy < s {
			s = sy
		}
		w = max(1, int(float64(w)*s+0.5))
		h = max(1, int(float64(h)*s+0.5))
		img = resize.Resize(uint(w), uint(h), img, resize.Bilinear)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, imageToNRGBA(img)); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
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

// prepareKittyInline sends a single image (the first frame of animations) to the terminal for
// use inside the chat and returns its placeholder lines and image id.
// Unlike prepareKittyImage it leaves other images alone, since many can be on screen at once.
func prepareKittyInline(filePath, key string, cols, rows int) ([]string, uint32, error) {
	imgs, _, err := decodePreviewImages(filePath)
	if err != nil {
		return nil, 0, err
	}
	img := imgs[0]
	b := img.Bounds()
	cw, ch := cellPixelSize()
	gc, gr := kittyFit(b.Dx(), b.Dy(), cols, rows, cw, ch)

	dir := inlineImageDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, 0, err
	}
	idKey := fmt.Sprintf("inline:%s:%dx%d", key, gc, gr)
	sum := sha256.Sum256([]byte(idKey))
	pngPath := filepath.Join(dir, fmt.Sprintf("%x.png", sum[:12]))
	if _, err := os.Stat(pngPath); err != nil {
		if err := writeKittyPNG(pngPath, img, min(gc*cw*2, maxKittyImagePx), min(gr*ch*2, maxKittyImagePx)); err != nil {
			return nil, 0, err
		}
	}
	id := kittyImageID(idKey)
	kittyMu.Lock()
	defer kittyMu.Unlock()
	if _, err := os.Stdout.WriteString(kittyWrap(kittyTransmitSeq(id, pngPath, gc, gr))); err != nil {
		return nil, 0, err
	}
	return kittyPlaceholderLines(id, gc, gr), id, nil
}

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbletea"
	"github.com/nfnt/resize"
)

// isImageAttachment checks if the attachment is an image based on ContentType or file extension.
func isImageAttachment(att MessageAttachment) bool {
	if att.ContentType != nil && strings.HasPrefix(strings.ToLower(*att.ContentType), "image/") {
		return true
	}
	if att.Name != nil {
		ext := strings.ToLower(filepath.Ext(*att.Name))
		if ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".gif" {
			return true
		}
	}
	if att.ContentURL != nil {
		ext := strings.ToLower(filepath.Ext(*att.ContentURL))
		if ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".gif" {
			return true
		}
	}
	return false
}

// getAttachmentCachePath returns the local cached path for an attachment.
func getAttachmentCachePath(att MessageAttachment) (string, error) {
	cacheDir, err := GetCacheDir()
	if err != nil {
		return "", err
	}
	previewsDir := filepath.Join(cacheDir, "previews")
	if err := os.MkdirAll(previewsDir, 0o700); err != nil {
		return "", err
	}

	var urlStr string
	if att.ContentURL != nil {
		urlStr = *att.ContentURL
	} else if att.Content != nil {
		urlStr = *att.Content
	} else {
		urlStr = att.ID
	}

	hash := sha256.Sum256([]byte(urlStr))
	hashStr := hex.EncodeToString(hash[:])

	ext := ".png"
	if att.Name != nil {
		if e := filepath.Ext(*att.Name); e != "" {
			ext = e
		}
	}

	return filepath.Join(previewsDir, hashStr+ext), nil
}

// MsgPreviewDownloaded is sent when a background preview image download completes.
type MsgPreviewDownloaded struct {
	DestPath string
	Err      error
}

// downloadPreviewCmd downloads a file attachment to cache silently.
func downloadPreviewCmd(clientID, fileURL, destPath string) tea.Cmd {
	return func() tea.Msg {
		token, err := GetValidTokenSilent(clientID)
		if err != nil {
			return MsgPreviewDownloaded{Err: err}
		}
		err = DownloadFile(token, fileURL, destPath)
		return MsgPreviewDownloaded{DestPath: destPath, Err: err}
	}
}

// renderImagePreview decodes the image at filePath and renders it as a block of
// terminal text using half-block characters ("▀") with 24-bit truecolor ANSI
// escapes. Two source pixel rows are packed into each terminal row (foreground
// = top pixel, background = bottom pixel), giving roughly square-looking output
// at normal font aspect ratios.
//
// This only relies on plain text + SGR truecolor codes, so it renders correctly
// in any truecolor terminal (including Alacritty), unlike protocols such as
// Kitty graphics or Sixel which Alacritty does not implement.
func renderImagePreview(filePath string, cols, rows int) ([]string, error) {
	frames, _, err := renderImagePreviewFrames(filePath, cols, rows)
	if err != nil {
		return nil, err
	}
	return frames[0], nil
}

// maxGifPreviewFrames caps how many frames of an animated GIF are rendered.
const maxGifPreviewFrames = 60

// renderImagePreviewFrames renders every frame of the image (one frame for
// non-animated formats) along with each frame's display delay.
func renderImagePreviewFrames(filePath string, cols, rows int) ([][]string, []time.Duration, error) {
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}

	imgs, delays, err := decodePreviewImages(filePath)
	if err != nil {
		return nil, nil, err
	}
	frames := make([][]string, 0, len(imgs))
	for _, img := range imgs {
		lines, err := renderImageLines(img, cols, rows, len(imgs) > 1)
		if err != nil {
			return nil, nil, err
		}
		frames = append(frames, lines)
	}
	return frames, delays, nil
}

// decodePreviewImages decodes a file into fully composited frames.
// Animated GIFs yield multiple frames; everything else yields one.
func decodePreviewImages(filePath string) ([]image.Image, []time.Duration, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, nil, err
	}
	if len(data) >= 4 && string(data[:4]) == "GIF8" {
		if g, err := gif.DecodeAll(bytes.NewReader(data)); err == nil && len(g.Image) > 1 {
			return compositeGif(g)
		}
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, nil, err
	}
	return []image.Image{img}, []time.Duration{0}, nil
}

func compositeGif(g *gif.GIF) ([]image.Image, []time.Duration, error) {
	bounds := image.Rect(0, 0, g.Config.Width, g.Config.Height)
	if bounds.Empty() {
		bounds = g.Image[0].Bounds()
	}
	canvas := image.NewRGBA(bounds)
	step := 1
	if len(g.Image) > maxGifPreviewFrames {
		step = (len(g.Image) + maxGifPreviewFrames - 1) / maxGifPreviewFrames
	}
	var imgs []image.Image
	var delays []time.Duration
	var acc time.Duration
	for i, frame := range g.Image {
		var prev *image.RGBA
		disposal := byte(0)
		if i < len(g.Disposal) {
			disposal = g.Disposal[i]
		}
		if disposal == gif.DisposalPrevious {
			prev = image.NewRGBA(bounds)
			copy(prev.Pix, canvas.Pix)
		}
		draw.Draw(canvas, frame.Bounds(), frame, frame.Bounds().Min, draw.Over)
		d := 100 * time.Millisecond
		if i < len(g.Delay) && g.Delay[i] > 0 {
			d = time.Duration(g.Delay[i]) * 10 * time.Millisecond
		}
		if d < 50*time.Millisecond {
			d = 50 * time.Millisecond
		}
		acc += d
		if i%step == 0 {
			snap := image.NewRGBA(bounds)
			copy(snap.Pix, canvas.Pix)
			imgs = append(imgs, snap)
			delays = append(delays, acc)
			acc = 0
		}
		switch disposal {
		case gif.DisposalBackground:
			draw.Draw(canvas, frame.Bounds(), image.Transparent, image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			copy(canvas.Pix, prev.Pix)
		}
	}
	return imgs, delays, nil
}

func renderImageLines(img image.Image, cols, rows int, fast bool) ([]string, error) {
	bounds := img.Bounds()
	origW := bounds.Dx()
	origH := bounds.Dy()
	if origW < 1 || origH < 1 {
		return nil, fmt.Errorf("image has zero dimensions")
	}

	// Each terminal row packs two source pixel rows via the half-block trick.
	targetPixelH := rows * 2

	// Preserve aspect ratio within the cols x targetPixelH box, accounting for
	// the fact that terminal cells are roughly twice as tall as they are wide.
	const fontAspect = 0.5 // width/height ratio of a single terminal cell
	scaleX := float64(cols) / float64(origW)
	scaleY := float64(targetPixelH) / float64(origH) * fontAspect
	scale := scaleX
	if scaleY < scale {
		scale = scaleY
	}

	newW := int(float64(origW) * scale)
	newH := int(float64(origH) * scale / fontAspect)
	if newW < 1 {
		newW = 1
	}
	if newH < 1 {
		newH = 1
	}
	if newW > cols {
		newW = cols
	}
	if newH > targetPixelH {
		newH = targetPixelH
	}
	if newH%2 != 0 {
		newH++
	}

	interp := resize.Lanczos3
	if fast {
		interp = resize.Bilinear
	}
	resized := resize.Resize(uint(newW), uint(newH), img, interp)

	lines := make([]string, 0, newH/2)
	var sb strings.Builder
	for y := 0; y < newH; y += 2 {
		sb.Reset()
		var last [6]uint32
		for x := 0; x < newW; x++ {
			tr, tg, tb, _ := resized.At(x, y).RGBA()
			br, bg, bb, _ := resized.At(x, y+1).RGBA()
			cur := [6]uint32{tr >> 8, tg >> 8, tb >> 8, br >> 8, bg >> 8, bb >> 8}
			if x == 0 || cur != last {
				fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm",
					cur[0], cur[1], cur[2], cur[3], cur[4], cur[5])
				last = cur
			}
			sb.WriteString("▀")
		}
		sb.WriteString("\x1b[0m")
		lines = append(lines, sb.String())
	}

	return lines, nil
}

// previewImage is used by the CLI subcommand "preview-image".
func previewImage(path string) {
	lines, err := renderImagePreview(path, 80, 24)
	if err != nil {
		fmt.Println("Failed to render preview:", err)
		return
	}
	fmt.Println(strings.Join(lines, "\n"))
}

// MsgPreviewFrame advances the animated preview.
type MsgPreviewFrame struct{}

func previewFrameTickCmd(d time.Duration) tea.Cmd {
	if d < 40*time.Millisecond {
		d = 40 * time.Millisecond
	}
	return tea.Tick(d, func(time.Time) tea.Msg { return MsgPreviewFrame{} })
}

// previewFrameAt returns the frame index to show based on elapsed wall time,
// and how long until the next frame is due.
func previewFrameAt(delays []time.Duration, start time.Time) (int, time.Duration) {
	if len(delays) <= 1 {
		return 0, 0
	}
	var total time.Duration
	for _, d := range delays {
		total += d
	}
	if total <= 0 {
		return 0, 0
	}
	el := time.Since(start) % total
	for i, d := range delays {
		if el < d {
			return i, d - el
		}
		el -= d
	}
	return len(delays) - 1, delays[len(delays)-1]
}

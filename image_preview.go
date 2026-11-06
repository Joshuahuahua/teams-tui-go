package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"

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
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}

	file, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(file)
	file.Close()
	if err != nil {
		return nil, err
	}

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

	resized := resize.Resize(uint(newW), uint(newH), img, resize.Lanczos3)

	lines := make([]string, 0, newH/2)
	var sb strings.Builder
	for y := 0; y < newH; y += 2 {
		sb.Reset()
		for x := 0; x < newW; x++ {
			tr, tg, tb, _ := resized.At(x, y).RGBA()
			br, bg, bb, _ := resized.At(x, y+1).RGBA()
			fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀",
				tr>>8, tg>>8, tb>>8, br>>8, bg>>8, bb>>8)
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

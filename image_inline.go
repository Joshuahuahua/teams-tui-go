package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const (
	// inlineImageMaxCols and inlineImageMaxRows bound an image drawn inside the chat.
	inlineImageMaxCols = 48
	inlineImageMaxRows = 14
	// inlineImagePrepPerRender limits how many images are decoded in a single View call.
	inlineImagePrepPerRender = 2
	// inlineImageMaxLoaded caps images kept in terminal memory before the oldest are dropped.
	inlineImageMaxLoaded = 150
	// inlineImageMaxDownloads limits how many background downloads run at once.
	inlineImageMaxDownloads = 3
	// inlineImageRetryAfter is how long a failed download waits before it is tried again.
	inlineImageRetryAfter = 15 * time.Second
	// inlineImageMaxFailures stops retrying an image that keeps failing (e.g. a 403).
	inlineImageMaxFailures = 4
	// inlineImageRetryTick is how often a failed download is re-checked while nothing else is pending.
	inlineImageRetryTick = 5 * time.Second
	// inlineImageTick is how often pending downloads and decodes are polled.
	inlineImageTick = 150 * time.Millisecond
)

// inlineImageDir is the temp directory holding downloaded inline images and their resized PNGs.
func inlineImageDir() string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("teams-tui-go-inline-%d", os.Getuid()))
}

// CleanupInlineImages removes the inline image temp directory.
func CleanupInlineImages() {
	_ = os.RemoveAll(inlineImageDir())
}

// inlineImagePath returns where an attachment is stored for inline display.
func inlineImagePath(att MessageAttachment) (string, error) {
	p, err := getAttachmentCachePath(att)
	if err != nil {
		return "", err
	}
	dir := inlineImageDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(dir, filepath.Base(p)), nil
}

// MsgInlineImageReady is sent when an inline image download finishes or more images are due
// to be prepared, so the view redraws.
type MsgInlineImageReady struct{}

type inlineImageState struct {
	mu        sync.Mutex
	lines     map[string][]string // "path:WxH" -> placeholder lines
	order     []string
	ids       map[string]uint32
	requested map[string]bool // path -> download started and not failed
	failedAt  map[string]time.Time
	failCount map[string]int
	ticking   bool // a MsgInlineImageReady tick is scheduled
	inflight  int
	pending   bool // more images are waiting to be prepared
}

var inlineImages = &inlineImageState{
	lines:     map[string][]string{},
	ids:       map[string]uint32{},
	requested: map[string]bool{},
	failedAt:  map[string]time.Time{},
	failCount: map[string]int{},
}

// inlineImageAttachments returns the image attachments of msg that can be shown inline.
func (m Model) inlineImageAttachments(msg *Message) []MessageAttachment {
	if !m.app.InlineImages {
		return nil
	}
	var out []MessageAttachment
	for _, att := range viewableAttachments(*msg) {
		if !isImageAttachment(att) || att.ContentURL == nil || *att.ContentURL == "" {
			continue
		}
		// Hosted (pasted) images need no extra scope; linked files need Files.Read.
		if !strings.HasPrefix(att.ID, "inline-img-") && !m.app.Features.FilePreview {
			continue
		}
		out = append(out, att)
	}
	return out
}

// inlineImageBlock returns the placeholder lines for each ready image of msg.
// Images still downloading are skipped and appear once ready.
func (m Model) inlineImageBlock(msg *Message, maxW int) [][]string {
	atts := m.inlineImageAttachments(msg)
	if len(atts) == 0 {
		return nil
	}
	cols := maxW
	if cols > inlineImageMaxCols {
		cols = inlineImageMaxCols
	}
	if cols < 4 {
		return nil
	}
	var blocks [][]string
	st := inlineImages
	st.mu.Lock()
	defer st.mu.Unlock()
	prepared := 0
	for _, att := range atts {
		path, err := inlineImagePath(att)
		if err != nil {
			continue
		}
		key := fmt.Sprintf("%s:%dx%d", path, cols, inlineImageMaxRows)
		if lines, ok := st.lines[key]; ok {
			blocks = append(blocks, lines)
			continue
		}
		if _, err := os.Stat(path); err != nil {
			continue
		}
		if prepared >= inlineImagePrepPerRender {
			st.pending = true
			continue
		}
		prepared++
		lines, id, err := prepareKittyInline(path, key, cols, inlineImageMaxRows)
		if err != nil {
			LogError("inline image prepare "+filepath.Base(path), err)
			st.lines[key] = nil // do not retry a broken image on every render
			continue
		}
		st.lines[key] = lines
		st.ids[key] = id
		st.order = append(st.order, key)
		blocks = append(blocks, lines)
	}
	if prepared > 0 {
		// Keep the tick loop alive one more round in case more images are waiting.
		st.pending = true
	}
	st.trim()
	return blocks
}

// trim drops the oldest images from the terminal once too many are loaded.
func (st *inlineImageState) trim() {
	for len(st.order) > inlineImageMaxLoaded {
		key := st.order[0]
		st.order = st.order[1:]
		if id, ok := st.ids[key]; ok {
			_, _ = os.Stdout.WriteString(kittyWrap(fmt.Sprintf("\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", id)))
		}
		delete(st.ids, key)
		delete(st.lines, key)
	}
}

// inlineImageCmd starts downloads for image attachments in the loaded messages that are not
// cached yet.
func (m Model) inlineImageCmd() tea.Cmd {
	if !m.app.InlineImages {
		return nil
	}
	st := inlineImages
	st.mu.Lock()
	defer st.mu.Unlock()
	var cmds []tea.Cmd
	retryWait := false
	for i := range m.app.Messages {
		if st.inflight >= inlineImageMaxDownloads {
			break
		}
		for _, att := range m.inlineImageAttachments(&m.app.Messages[i]) {
			path, err := inlineImagePath(att)
			if err != nil || st.requested[path] {
				continue
			}
			if t, failed := st.failedAt[path]; failed {
				if st.failCount[path] >= inlineImageMaxFailures {
					continue
				}
				if time.Since(t) < inlineImageRetryAfter {
					retryWait = true
					continue
				}
			}
			if _, err := os.Stat(path); err == nil {
				st.requested[path] = true
				continue
			}
			if st.inflight >= inlineImageMaxDownloads {
				break
			}
			st.requested[path] = true
			st.inflight++
			cmds = append(cmds, downloadInlineImageCmd(m.clientID, *att.ContentURL, path))
		}
	}
	if (st.pending || st.inflight > 0) && !st.ticking {
		st.ticking = true
		st.pending = false
		cmds = append(cmds, tea.Tick(inlineImageTick, func(time.Time) tea.Msg { return MsgInlineImageTick{} }))
	} else if retryWait && !st.ticking {
		// A failed download is waiting out its back-off; wake up later to retry it.
		st.ticking = true
		cmds = append(cmds, tea.Tick(inlineImageRetryTick, func(time.Time) tea.Msg { return MsgInlineImageTick{} }))
	}
	return tea.Batch(cmds...)
}

func downloadInlineImageCmd(clientID, url, dest string) tea.Cmd {
	return func() tea.Msg {
		defer func() {
			inlineImages.mu.Lock()
			inlineImages.inflight--
			inlineImages.mu.Unlock()
		}()
		token, err := GetValidTokenSilent(clientID)
		if err == nil {
			err = DownloadFile(token, url, dest)
		}
		if err != nil {
			LogError("inline image download "+filepath.Base(dest), err)
			inlineImages.mu.Lock()
			inlineImages.requested[dest] = false
			inlineImages.failedAt[dest] = time.Now()
			inlineImages.failCount[dest]++
			inlineImages.mu.Unlock()
		}
		return MsgInlineImageReady{}
	}
}

// MsgInlineImageTick re-checks pending inline images and redraws.
type MsgInlineImageTick struct{}

// inlineImageTriggers reports whether msg may add messages that need images downloaded.
func inlineImageTriggers(msg tea.Msg) bool {
	switch msg.(type) {
	case MsgMessagesLoaded, MsgMoreMessagesLoaded, MsgBackgroundMessagesLoaded,
		MsgChannelMessagesLoaded, MsgGapMessagesLoaded, MsgInlineImageReady:
		return true
	case MsgInlineImageTick:
		inlineImages.mu.Lock()
		inlineImages.ticking = false
		inlineImages.mu.Unlock()
		return true
	}
	return false
}

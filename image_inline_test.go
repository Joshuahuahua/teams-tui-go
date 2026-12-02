package main

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"testing"
)

func TestInlineImageAttachmentsGating(t *testing.T) {
	ct, url := "image/png", "https://example.com/a.png"
	name := "a.png"
	msg := &Message{Attachments: []MessageAttachment{
		{ID: "inline-img-1", Name: &name, ContentType: &ct, ContentURL: &url},
		{ID: "file-1", Name: &name, ContentType: &ct, ContentURL: &url},
	}}
	m := Model{app: &App{}}
	if got := m.inlineImageAttachments(msg); got != nil {
		t.Fatalf("disabled should return nil, got %d", len(got))
	}
	m.app.InlineImages = true
	if got := m.inlineImageAttachments(msg); len(got) != 1 || got[0].ID != "inline-img-1" {
		t.Fatalf("without file preview only hosted images show, got %v", got)
	}
	m.app.Features.FilePreview = true
	if got := m.inlineImageAttachments(msg); len(got) != 2 {
		t.Fatalf("with file preview both show, got %d", len(got))
	}
}

func TestInlineImageBlockMultipleImages(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Cleanup(CleanupInlineImages)

	html := ""
	var urls []string
	for i := 1; i <= 3; i++ {
		u := fmt.Sprintf("https://example.com/hostedContents/%d/$value", i)
		urls = append(urls, u)
		html += fmt.Sprintf(`<img src="%s">`, u)
	}
	msg := &Message{Body: &MessageBody{Content: &html}}
	msg.ProcessInlineImages()

	m := Model{app: &App{InlineImages: true}}
	atts := m.inlineImageAttachments(msg)
	if len(atts) != 3 {
		t.Fatalf("want 3 inline attachments, got %d", len(atts))
	}
	// Write a distinct PNG for each so every image is ready to prepare.
	for i, att := range atts {
		path, err := inlineImagePath(att)
		if err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rect(0, 0, 40+i*10, 30))
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		_ = png.Encode(f, img)
		f.Close()
	}
	var blocks [][]string
	for round := 0; round < 3 && len(blocks) < 3; round++ {
		blocks = m.inlineImageBlock(msg, 80)
	}
	if len(blocks) != 3 {
		t.Fatalf("want 3 stacked image blocks, got %d", len(blocks))
	}
}

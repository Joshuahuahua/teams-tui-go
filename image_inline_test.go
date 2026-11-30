package main

import "testing"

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

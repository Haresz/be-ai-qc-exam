package ai

import (
	"bytes"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/ai-qc-exam/backend/internal/domain"
)

func TestPrepareImages(t *testing.T) {
	t.Parallel()

	images := [][]byte{
		append([]byte("\x89PNG\r\n\x1a\n"), []byte("rest")...),
		append([]byte("\xff\xd8\xff\xe0"), []byte("rest")...),
		append([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "), []byte("rest")...),
	}
	got, err := prepareImages(images)
	if err != nil {
		t.Fatalf("prepareImages: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("images = %d, want 3", len(got))
	}
	wantMIME := []string{"image/png", "image/jpeg", "image/webp"}
	for i := range got {
		if got[i].mimeType != wantMIME[i] {
			t.Fatalf("image %d mime = %q, want %q", i, got[i].mimeType, wantMIME[i])
		}
		decoded, err := base64.StdEncoding.DecodeString(got[i].base64)
		if err != nil {
			t.Fatalf("decode base64: %v", err)
		}
		if !bytes.Equal(decoded, images[i]) {
			t.Fatalf("image %d changed after encoding", i)
		}
	}
	if encodedImageBytes(got) == 0 {
		t.Fatal("encodedImageBytes returned 0")
	}
}

func TestPrepareImagesRejectsInvalid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		images  [][]byte
		wantErr error
	}{
		{name: "none", images: nil, wantErr: domain.ErrUnreadableImage},
		{name: "empty", images: [][]byte{{}}, wantErr: domain.ErrUnreadableImage},
		{name: "unsupported", images: [][]byte{[]byte("plain text")}, wantErr: domain.ErrUnreadableImage},
		{name: "too large", images: [][]byte{bytes.Repeat([]byte{0xff}, maxInlineImageBytes+1)}, wantErr: domain.ErrPayloadTooLarge},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := prepareImages(tt.images)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

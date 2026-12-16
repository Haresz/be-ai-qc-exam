// Package storage talks to Supabase Storage for private exam images.
package storage

import (
	"context"
)

// BucketName is the private bucket that stores answer-key and answer-sheet images.
const BucketName = "exam-images"

// SignedUpload is a short-lived direct-upload target for one private object.
type SignedUpload struct {
	UploadURL string
	Path      string
	Token     string
}

// Client issues upload URLs and downloads private exam images.
type Client interface {
	CreateSignedUploadURL(ctx context.Context, objectPath string) (SignedUpload, error)
	Download(ctx context.Context, objectPath string) ([]byte, error)
}

// ObjectDeleter removes private objects during exam retention deletion.
type ObjectDeleter interface {
	DeleteObjects(ctx context.Context, objectPaths []string) error
}

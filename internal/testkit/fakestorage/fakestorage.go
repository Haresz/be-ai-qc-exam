// Package fakestorage provides an in-memory storage.Client for tests.
package fakestorage

import (
	"context"
	"fmt"
	"net/url"
	"sync"

	"github.com/ai-qc-exam/backend/internal/domain"
	"github.com/ai-qc-exam/backend/internal/storage"
)

// Client is a thread-safe in-memory storage backend.
type Client struct {
	mu      sync.Mutex
	objects map[string][]byte
}

var _ storage.Client = (*Client)(nil)

// New returns an empty fake storage client.
func New() *Client {
	return &Client{objects: make(map[string][]byte)}
}

// CreateSignedUploadURL returns a deterministic fake upload target.
func (c *Client) CreateSignedUploadURL(_ context.Context, objectPath string) (storage.SignedUpload, error) {
	return storage.SignedUpload{
		UploadURL: "https://fake.storage/upload/" + url.PathEscape(objectPath) + "?token=fake-token",
		Path:      objectPath,
		Token:     "fake-token",
	}, nil
}

// Download returns a previously put object.
func (c *Client) Download(_ context.Context, objectPath string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	image, ok := c.objects[objectPath]
	if !ok {
		return nil, fmt.Errorf("%w: object %s", domain.ErrNotFound, objectPath)
	}
	return append([]byte(nil), image...), nil
}

// Put stores an object as if the frontend had uploaded it.
func (c *Client) Put(objectPath string, image []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.objects[objectPath] = append([]byte(nil), image...)
}

// Has reports whether an object exists.
func (c *Client) Has(objectPath string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.objects[objectPath]
	return ok
}

// DeleteObjects removes previously stored objects.
func (c *Client) DeleteObjects(_ context.Context, objectPaths []string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, objectPath := range objectPaths {
		delete(c.objects, objectPath)
	}
	return nil
}

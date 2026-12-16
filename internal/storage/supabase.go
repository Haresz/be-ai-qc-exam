package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ai-qc-exam/backend/internal/domain"
)

const maxErrorBody = 4 << 10

// SupabaseConfig configures the Supabase Storage REST client.
type SupabaseConfig struct {
	BaseURL    string
	SecretKey  string
	Bucket     string
	HTTPClient *http.Client
}

// SupabaseClient implements Client with the Supabase Storage REST API.
type SupabaseClient struct {
	baseURL   string
	secretKey string
	bucket    string
	http      *http.Client
}

var _ Client = (*SupabaseClient)(nil)

// NewSupabase builds a Supabase Storage client. The secret key is sent only in
// the apikey header, never as a bearer token.
func NewSupabase(cfg SupabaseConfig) (*SupabaseClient, error) {
	if strings.TrimSpace(cfg.BaseURL) == "" {
		return nil, fmt.Errorf("%w: supabase url is required", domain.ErrInvalidInput)
	}
	if strings.TrimSpace(cfg.SecretKey) == "" {
		return nil, fmt.Errorf("%w: supabase secret key is required", domain.ErrInvalidInput)
	}
	bucket := cfg.Bucket
	if bucket == "" {
		bucket = BucketName
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &SupabaseClient{
		baseURL:   strings.TrimRight(cfg.BaseURL, "/"),
		secretKey: cfg.SecretKey,
		bucket:    bucket,
		http:      client,
	}, nil
}

// CreateSignedUploadURL asks Supabase for a short-lived direct-upload target.
func (c *SupabaseClient) CreateSignedUploadURL(ctx context.Context, objectPath string) (SignedUpload, error) {
	endpoint := c.baseURL + "/storage/v1/object/upload/sign/" + c.bucket + "/" + escapeObjectPath(objectPath)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader([]byte("{}")))
	if err != nil {
		return SignedUpload{}, fmt.Errorf("create signed upload request: %w", err)
	}
	c.setHeaders(req)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return SignedUpload{}, fmt.Errorf("create signed upload url: %w", domain.ErrAIUnavailable)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return SignedUpload{}, responseError("create signed upload url", resp)
	}

	var payload struct {
		URL   string `json:"url"`
		Token string `json:"token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return SignedUpload{}, fmt.Errorf("decode signed upload response: %w", err)
	}
	if payload.Token == "" {
		return SignedUpload{}, fmt.Errorf("decode signed upload response: missing token")
	}
	uploadURL := payload.URL
	if strings.HasPrefix(uploadURL, "/") {
		uploadURL = c.baseURL + "/storage/v1" + uploadURL
	}
	if uploadURL == "" {
		uploadURL = endpoint + "?token=" + url.QueryEscape(payload.Token)
	}
	return SignedUpload{UploadURL: uploadURL, Path: objectPath, Token: payload.Token}, nil
}

// Download fetches one private object with the server secret key.
func (c *SupabaseClient) Download(ctx context.Context, objectPath string) ([]byte, error) {
	endpoint := c.baseURL + "/storage/v1/object/" + c.bucket + "/" + escapeObjectPath(objectPath)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create storage download request: %w", err)
	}
	c.setHeaders(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download storage object: %w", domain.ErrAIUnavailable)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return nil, domain.ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, responseError("download storage object", resp)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return nil, fmt.Errorf("read storage object: %w", err)
	}
	return raw, nil
}

// DeleteObjects removes one or more private objects. Missing objects are
// treated as already deleted by Supabase.
func (c *SupabaseClient) DeleteObjects(ctx context.Context, objectPaths []string) error {
	if len(objectPaths) == 0 {
		return nil
	}
	payload, err := json.Marshal(struct {
		Prefixes []string `json:"prefixes"`
	}{Prefixes: objectPaths})
	if err != nil {
		return fmt.Errorf("encode storage delete request: %w", err)
	}
	endpoint := c.baseURL + "/storage/v1/object/" + c.bucket
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("create storage delete request: %w", err)
	}
	c.setHeaders(req)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("delete storage objects: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return responseError("delete storage objects", resp)
	}
	return nil
}

func (c *SupabaseClient) setHeaders(req *http.Request) {
	req.Header.Set("apikey", c.secretKey)
	req.Header.Set("Accept", "application/json")
}

func escapeObjectPath(objectPath string) string {
	parts := strings.Split(objectPath, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func responseError(action string, resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	message := strings.TrimSpace(string(body))
	if message == "" {
		return fmt.Errorf("%s: status %d", action, resp.StatusCode)
	}
	return fmt.Errorf("%s: status %d: %s", action, resp.StatusCode, message)
}

// IsNotFound reports whether err is a missing Storage object.
func IsNotFound(err error) bool {
	return errors.Is(err, domain.ErrNotFound)
}

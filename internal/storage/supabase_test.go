package storage

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ai-qc-exam/backend/internal/domain"
)

func TestSupabaseClientSignedUploadAndDownload(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	mux.HandleFunc("/storage/v1/object/upload/sign/exam-images/teacher/exam/key.jpg", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "sb_secret_test", r.Header.Get("apikey"))
		require.Empty(t, r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"url":"/object/upload/sign/exam-images/teacher/exam/key.jpg?token=abc","token":"abc"}`))
	})
	mux.HandleFunc("/storage/v1/object/exam-images/teacher/exam/key.jpg", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "sb_secret_test", r.Header.Get("apikey"))
		_, _ = w.Write([]byte("image-bytes"))
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client, err := NewSupabase(SupabaseConfig{BaseURL: server.URL, SecretKey: "sb_secret_test"})
	require.NoError(t, err)

	upload, err := client.CreateSignedUploadURL(t.Context(), "teacher/exam/key.jpg")
	require.NoError(t, err)
	require.Equal(t, "abc", upload.Token)
	require.Equal(t, "teacher/exam/key.jpg", upload.Path)
	require.Equal(t, server.URL+"/storage/v1/object/upload/sign/exam-images/teacher/exam/key.jpg?token=abc", upload.UploadURL)

	image, err := client.Download(t.Context(), "teacher/exam/key.jpg")
	require.NoError(t, err)
	require.Equal(t, []byte("image-bytes"), image)
}

func TestSupabaseClientDownloadNotFound(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)

	client, err := NewSupabase(SupabaseConfig{BaseURL: server.URL, SecretKey: "sb_secret_test"})
	require.NoError(t, err)

	_, err = client.Download(t.Context(), "teacher/exam/missing.jpg")
	require.ErrorIs(t, err, domain.ErrNotFound)
}

func TestSupabaseClientDeleteObjects(t *testing.T) {
	t.Parallel()

	var called bool
	var gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		require.Equal(t, http.MethodDelete, r.Method)
		require.Equal(t, "/storage/v1/object/exam-images", r.URL.Path)
		require.Equal(t, "sb_secret_test", r.Header.Get("apikey"))
		require.Equal(t, "application/json", r.Header.Get("Content-Type"))

		buf := make([]byte, 256)
		n, _ := r.Body.Read(buf)
		gotBody = string(buf[:n])
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(server.Close)

	client, err := NewSupabase(SupabaseConfig{BaseURL: server.URL, SecretKey: "sb_secret_test"})
	require.NoError(t, err)

	require.NoError(t, client.DeleteObjects(t.Context(), nil))
	require.False(t, called)

	require.NoError(t, client.DeleteObjects(t.Context(), []string{"teacher/exam/key.jpg", "teacher/exam/sub.jpg"}))
	require.True(t, called)
	require.JSONEq(t, `{"prefixes":["teacher/exam/key.jpg","teacher/exam/sub.jpg"]}`, gotBody)
}

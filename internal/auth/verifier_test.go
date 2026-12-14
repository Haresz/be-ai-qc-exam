package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/ai-qc-exam/backend/internal/config"
)

const (
	testSecret = "test-secret-that-is-long-enough"
	testIssuer = "https://test.supabase.co/auth/v1"
)

func hs256Config() *config.Config {
	return &config.Config{
		AuthMode:          config.AuthModeHS256,
		SupabaseJWTSecret: testSecret,
		SupabaseURL:       "https://test.supabase.co",
	}
}

func signHS256(t *testing.T, teacherID uuid.UUID, secret, issuer string, expiresAt time.Time) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": teacherID.String(),
		"exp": expiresAt.Unix(),
		"iss": issuer,
		"aud": "authenticated",
	})
	signed, err := token.SignedString([]byte(secret))
	require.NoError(t, err)
	return signed
}

func TestHS256Verifier(t *testing.T) {
	t.Parallel()

	verifier, err := NewVerifier(context.Background(), hs256Config())
	require.NoError(t, err)

	teacherID := uuid.New()
	valid := signHS256(t, teacherID, testSecret, testIssuer, time.Now().Add(time.Hour))

	got, err := verifier.Verify(context.Background(), valid)
	require.NoError(t, err)
	require.Equal(t, teacherID, got)

	tests := []struct {
		name  string
		token string
	}{
		{"expired", signHS256(t, teacherID, testSecret, testIssuer, time.Now().Add(-time.Hour))},
		{"wrong signature", signHS256(t, teacherID, "another-secret-that-is-long-enough", testIssuer, time.Now().Add(time.Hour))},
		{"wrong issuer", signHS256(t, teacherID, testSecret, "https://evil.example/auth/v1", time.Now().Add(time.Hour))},
		{"wrong audience", mustSign(t, jwt.MapClaims{
			"sub": teacherID.String(),
			"exp": time.Now().Add(time.Hour).Unix(),
			"iss": testIssuer,
			"aud": "service_role",
		}, testSecret)},
		{"missing audience", mustSign(t, jwt.MapClaims{
			"sub": teacherID.String(),
			"exp": time.Now().Add(time.Hour).Unix(),
			"iss": testIssuer,
		}, testSecret)},
		{"malformed", "not-a-jwt"},
		{"missing sub", mustSign(t, jwt.MapClaims{"exp": time.Now().Add(time.Hour).Unix(), "iss": testIssuer}, testSecret)},
		{"non-uuid sub", mustSign(t, jwt.MapClaims{"sub": "nope", "exp": time.Now().Add(time.Hour).Unix(), "iss": testIssuer}, testSecret)},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := verifier.Verify(context.Background(), tc.token)
			require.Error(t, err)
		})
	}
}

func mustSign(t *testing.T, claims jwt.MapClaims, secret string) string {
	t.Helper()
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	require.NoError(t, err)
	return signed
}

type jwkSet struct {
	Keys []jwk `json:"keys"`
}

type jwk struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	Crv string `json:"crv,omitempty"`
	X   string `json:"x,omitempty"`
	Y   string `json:"y,omitempty"`
	N   string `json:"n,omitempty"`
	E   string `json:"e,omitempty"`
}

func jwksJSON(t *testing.T, publicKey *rsa.PublicKey, kid string) []byte {
	t.Helper()
	payload := jwkSet{Keys: []jwk{{
		Kty: "RSA",
		Kid: kid,
		Use: "sig",
		Alg: "RS256",
		N:   base64.RawURLEncoding.EncodeToString(publicKey.N.Bytes()),
		E:   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(publicKey.E)).Bytes()),
	}}}
	raw, err := json.Marshal(payload)
	require.NoError(t, err)
	return raw
}

func signRS256(t *testing.T, key *rsa.PrivateKey, kid string, teacherID uuid.UUID) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"sub": teacherID.String(),
		"exp": time.Now().Add(time.Hour).Unix(),
		"iss": testIssuer,
		"aud": "authenticated",
	})
	token.Header["kid"] = kid
	signed, err := token.SignedString(key)
	require.NoError(t, err)
	return signed
}

func ecJWKSJSON(t *testing.T, publicKey *ecdsa.PublicKey, kid string) []byte {
	t.Helper()
	encoded, err := publicKey.Bytes()
	require.NoError(t, err)
	size := (publicKey.Curve.Params().BitSize + 7) / 8
	require.Len(t, encoded, 1+2*size)
	payload := jwkSet{Keys: []jwk{{
		Kty: "EC",
		Kid: kid,
		Use: "sig",
		Alg: "ES256",
		Crv: "P-256",
		X:   base64.RawURLEncoding.EncodeToString(encoded[1 : 1+size]),
		Y:   base64.RawURLEncoding.EncodeToString(encoded[1+size:]),
	}}}
	raw, err := json.Marshal(payload)
	require.NoError(t, err)
	return raw
}

func signES256(t *testing.T, key *ecdsa.PrivateKey, kid string, teacherID uuid.UUID, audience string) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
		"sub": teacherID.String(),
		"exp": time.Now().Add(time.Hour).Unix(),
		"iss": testIssuer,
		"aud": audience,
	})
	token.Header["kid"] = kid
	signed, err := token.SignedString(key)
	require.NoError(t, err)
	return signed
}

func TestJWKSVerifier(t *testing.T) {
	t.Parallel()

	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	jwks := jwksJSON(t, &privateKey.PublicKey, "kid-1")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(jwks)
	}))
	t.Cleanup(server.Close)

	cfg := &config.Config{
		AuthMode:        config.AuthModeJWKS,
		SupabaseJWKSURL: server.URL,
		SupabaseURL:     "https://test.supabase.co",
	}
	verifier, err := NewVerifier(context.Background(), cfg)
	require.NoError(t, err)

	teacherID := uuid.New()
	got, err := verifier.Verify(context.Background(), signRS256(t, privateKey, "kid-1", teacherID))
	require.NoError(t, err)
	require.Equal(t, teacherID, got)

	_, err = verifier.Verify(context.Background(), signRS256(t, privateKey, "unknown-kid", teacherID))
	require.Error(t, err)
}

func TestJWKSVerifierES256(t *testing.T) {
	t.Parallel()

	privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	jwks := ecJWKSJSON(t, &privateKey.PublicKey, "ec-kid")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(jwks)
	}))
	t.Cleanup(server.Close)

	cfg := &config.Config{
		AuthMode:        config.AuthModeJWKS,
		SupabaseJWKSURL: server.URL,
		SupabaseURL:     "https://test.supabase.co",
	}
	verifier, err := NewVerifier(context.Background(), cfg)
	require.NoError(t, err)

	teacherID := uuid.New()
	got, err := verifier.Verify(context.Background(), signES256(t, privateKey, "ec-kid", teacherID, "authenticated"))
	require.NoError(t, err)
	require.Equal(t, teacherID, got)

	_, err = verifier.Verify(context.Background(), signES256(t, privateKey, "ec-kid", teacherID, "service_role"))
	require.Error(t, err)
}

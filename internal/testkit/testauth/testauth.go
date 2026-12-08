// Package testauth mints Supabase-style JWTs for tests.
package testauth

import (
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	// Secret is the HS256 key the test app trusts.
	Secret = "test-secret-that-is-long-enough"
	// Issuer matches config.SupabaseIssuer for the test Supabase URL.
	Issuer = "https://test.supabase.co/auth/v1"
)

// Token returns a valid HS256 token for teacherID.
func Token(teacherID uuid.UUID) string {
	return sign(teacherID, time.Now().Add(time.Hour), Secret)
}

// ExpiredToken returns an already-expired HS256 token.
func ExpiredToken(teacherID uuid.UUID) string {
	return sign(teacherID, time.Now().Add(-time.Hour), Secret)
}

// WrongSignatureToken returns a valid-looking token signed with another key.
func WrongSignatureToken(teacherID uuid.UUID) string {
	return sign(teacherID, time.Now().Add(time.Hour), "another-secret-that-is-long-enough")
}

func sign(teacherID uuid.UUID, expiresAt time.Time, secret string) string {
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": teacherID.String(),
		"exp": expiresAt.Unix(),
		"iss": Issuer,
		"aud": "authenticated",
	})
	signed, err := token.SignedString([]byte(secret))
	if err != nil {
		panic(err)
	}
	return signed
}

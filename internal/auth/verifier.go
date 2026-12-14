package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/ai-qc-exam/backend/internal/config"
	"github.com/ai-qc-exam/backend/internal/domain"
)

// Verifier validates a bearer token and returns its subject as a teacher id.
type Verifier interface {
	Verify(ctx context.Context, token string) (uuid.UUID, error)
}

// NewVerifier builds the verifier selected by cfg.AuthMode.
func NewVerifier(ctx context.Context, cfg *config.Config) (Verifier, error) {
	switch cfg.AuthMode {
	case config.AuthModeHS256:
		if len(cfg.SupabaseJWTSecret) < 16 {
			return nil, errors.New("SUPABASE_JWT_SECRET must be at least 16 characters")
		}
		return &hs256Verifier{secret: []byte(cfg.SupabaseJWTSecret), issuer: cfg.SupabaseIssuer()}, nil
	case config.AuthModeJWKS:
		keys, err := keyfunc.NewDefaultCtx(ctx, []string{cfg.SupabaseJWKSURL})
		if err != nil {
			return nil, fmt.Errorf("load supabase jwks: %w", err)
		}
		return &jwksVerifier{keys: keys, issuer: cfg.SupabaseIssuer()}, nil
	default:
		return nil, fmt.Errorf("unsupported auth mode %q", cfg.AuthMode)
	}
}

type hs256Verifier struct {
	secret []byte
	issuer string
}

func (v *hs256Verifier) Verify(_ context.Context, raw string) (uuid.UUID, error) {
	return verifyToken(raw, func(*jwt.Token) (any, error) {
		return v.secret, nil
	}, []string{jwt.SigningMethodHS256.Alg()}, v.issuer)
}

type jwksVerifier struct {
	keys   keyfunc.Keyfunc
	issuer string
}

func (v *jwksVerifier) Verify(_ context.Context, raw string) (uuid.UUID, error) {
	return verifyToken(raw, v.keys.Keyfunc, []string{
		jwt.SigningMethodRS256.Alg(),
		jwt.SigningMethodES256.Alg(),
		jwt.SigningMethodEdDSA.Alg(),
	}, v.issuer)
}

func verifyToken(
	raw string,
	keyfunc jwt.Keyfunc,
	methods []string,
	issuer string,
) (uuid.UUID, error) {
	claims := jwt.MapClaims{}
	opts := []jwt.ParserOption{
		jwt.WithValidMethods(methods),
		jwt.WithExpirationRequired(),
		jwt.WithAudience(config.SupabaseAudience),
	}
	if issuer != "" {
		opts = append(opts, jwt.WithIssuer(issuer))
	}

	token, err := jwt.ParseWithClaims(raw, claims, keyfunc, opts...)
	if err != nil || !token.Valid {
		return uuid.Nil, fmt.Errorf("%w: token verification failed", domain.ErrUnauthorized)
	}

	sub, ok := claims["sub"].(string)
	if !ok || sub == "" {
		return uuid.Nil, fmt.Errorf("%w: token is missing sub", domain.ErrUnauthorized)
	}
	id, err := uuid.Parse(sub)
	if err != nil {
		return uuid.Nil, fmt.Errorf("%w: token sub is not a UUID", domain.ErrUnauthorized)
	}
	return id, nil
}

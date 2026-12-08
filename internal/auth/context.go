// Package auth verifies Supabase JWTs and carries the teacher id in context.
package auth

import (
	"context"

	"github.com/google/uuid"
)

type teacherIDKey struct{}

// WithTeacherID returns a context carrying the authenticated teacher id.
func WithTeacherID(ctx context.Context, id uuid.UUID) context.Context {
	return context.WithValue(ctx, teacherIDKey{}, id)
}

// TeacherID returns the authenticated teacher id, or uuid.Nil when absent.
func TeacherID(ctx context.Context) uuid.UUID {
	id, _ := ctx.Value(teacherIDKey{}).(uuid.UUID)
	return id
}

// Package supabase exposes the SQL migrations to the application and test harness.
package supabase

import "embed"

// Migrations holds every forward-only SQL migration in lexical order.
//
//go:embed migrations/*.sql
var Migrations embed.FS

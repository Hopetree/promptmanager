package migrations

import "embed"

// Files contains every SQL migration in order (001_... through ...).
//
//go:embed *.sql
var Files embed.FS

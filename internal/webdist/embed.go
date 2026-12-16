package webdist

import "embed"

// Files holds the Vite build output (copied from dist/web by build:web).
//
//go:embed all:files
var Files embed.FS

//go:build !ncade_desktop

package database

import "embed"

// Trusted administration tools and migration tests embed the complete supplied
// migration tree. The tracked README permits migration-free API tests to compile.
//
//go:embed migrations
var migrations embed.FS

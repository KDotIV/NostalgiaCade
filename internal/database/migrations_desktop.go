//go:build ncade_desktop

package database

import "embed"

// Cabinet binaries need only SQLite provisioning/upgrade assets. PostgreSQL SQL
// must not become a desktop build prerequisite or be embedded incidentally.
//
//go:embed migrations/sqlite
var migrations embed.FS

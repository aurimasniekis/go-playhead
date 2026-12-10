// Package migrations embeds PlayHead's forward-only SQL schema migrations.
package migrations

import (
	"embed"
	"io/fs"
)

//go:embed main/*.sql
var mainFS embed.FS

// Main returns the migrations for playhead.db.
func Main() fs.FS { sub, _ := fs.Sub(mainFS, "main"); return sub }

package migrations

import "embed"

// FS embeds all Studio SQL migration files.
//
//go:embed *.sql
var FS embed.FS

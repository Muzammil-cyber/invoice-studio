// Package db holds the SQL schema (goose migrations) and the sqlc query files.
// Generated query code lives in internal/db/dbq.
//
// Migration numbering: 00001 is the shared base schema. Feature work adds files in
// its own range so parallel branches never collide: auth 01xx, business 02xx,
// clients 03xx, invoicing 04xx, design 05xx.
package db

import "embed"

//go:embed migrations/*.sql
var Migrations embed.FS

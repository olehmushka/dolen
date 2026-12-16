// Package migrations embeds the backend's SQL migrations (goose, ADR 0004).
// One global sequence for every bounded context: add the next numbered file,
// e.g. 00002_devices.sql, with -- +goose Up and -- +goose Down sections.
package migrations

import "embed"

// FS holds every *.sql file in this directory.
//
//go:embed *.sql
var FS embed.FS

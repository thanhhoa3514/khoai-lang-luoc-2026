// Package migrations chứa migration goose, embed vào binary (server migrate up).
// sqlc cũng đọc thư mục này làm schema (tự bỏ qua phần "-- +goose Down").
package migrations

import "embed"

// FS chứa mọi file *.sql trong thư mục này.
//
//go:embed *.sql
var FS embed.FS

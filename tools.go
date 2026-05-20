//go:build tools

// Package tools pins versions of build-time tools used by `go generate` and
// the Makefile. Run `go mod tidy` after editing to keep go.sum honest.
package tools

import (
	_ "github.com/sqlc-dev/sqlc/cmd/sqlc"
)

//go:generate go run ./cmd/dump-openapi -output openapi/openapi.yaml
//go:generate npx --yes @hey-api/openapi-ts --input openapi/openapi.yaml --output sdk/src --client fetch

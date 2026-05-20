// Package migrations exposes the embedded SQL migration tree so binaries
// can apply schema changes without depending on an external tool.
package migrations

import "embed"

// FS holds the bundled .up.sql / .down.sql files keyed by NNNN_name.
//
//go:embed sql/*.sql
var FS embed.FS

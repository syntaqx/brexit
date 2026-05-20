// Package migrate is Brexit's minimal in-tree SQL migration runner. It reads
// numbered .up.sql files from an embedded filesystem and applies pending
// versions in order, tracking state in the schema_migrations table.
//
// We deliberately do not depend on golang-migrate at runtime: its transitive
// graph is enormous, and our needs are simple. golang-migrate stays
// available via tools.go only for ad-hoc use.
package migrate

import (
	"context"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

// Migration is a single forward step. Down migrations live next to the up
// files on disk but are not invoked by Apply; rollbacks are explicit and
// rare, and are handled via the standalone migrate CLI if ever needed.
type Migration struct {
	Version int
	Name    string
	SQL     string
}

// Apply runs every pending migration in the supplied filesystem against the
// pool. Each migration runs in its own transaction so a partial failure
// leaves the schema in a known-good state.
func Apply(ctx context.Context, pool *pgxpool.Pool, files fs.FS) (applied []Migration, err error) {
	if _, err := pool.Exec(ctx, `
        CREATE TABLE IF NOT EXISTS schema_migrations (
            version    int          PRIMARY KEY,
            name       text         NOT NULL,
            applied_at timestamptz  NOT NULL DEFAULT now()
        )`); err != nil {
		return nil, fmt.Errorf("migrate: ensure schema_migrations: %w", err)
	}

	migrations, err := load(files)
	if err != nil {
		return nil, err
	}

	current, err := loadApplied(ctx, pool)
	if err != nil {
		return nil, err
	}

	for _, m := range migrations {
		if _, ok := current[m.Version]; ok {
			continue
		}
		if err := applyOne(ctx, pool, m); err != nil {
			return applied, err
		}
		applied = append(applied, m)
	}
	return applied, nil
}

// ApplyRiver brings the River job-queue schema (river_job, river_leader,
// etc.) up to the latest version River ships. Idempotent: a no-op when
// already current. Both cmd/migrate and cmd/api call this after Apply.
func ApplyRiver(ctx context.Context, pool *pgxpool.Pool) ([]rivermigrate.MigrateVersion, error) {
	driver := riverpgxv5.New(pool)
	migrator, err := rivermigrate.New(driver, nil)
	if err != nil {
		return nil, fmt.Errorf("migrate: river migrator: %w", err)
	}
	res, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil)
	if err != nil {
		return nil, fmt.Errorf("migrate: river up: %w", err)
	}
	return res.Versions, nil
}

// load discovers every *.up.sql file in the embedded fs and parses its
// numeric version prefix.
func load(files fs.FS) ([]Migration, error) {
	var out []Migration
	err := fs.WalkDir(files, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !strings.HasSuffix(path, ".up.sql") {
			return nil
		}
		base := path[strings.LastIndexByte(path, '/')+1:]
		// Filename shape: NNNN_name.up.sql
		i := strings.IndexByte(base, '_')
		if i <= 0 {
			return fmt.Errorf("migrate: malformed filename %q", base)
		}
		ver, err := strconv.Atoi(base[:i])
		if err != nil {
			return fmt.Errorf("migrate: bad version in %q: %w", base, err)
		}
		body, err := fs.ReadFile(files, path)
		if err != nil {
			return err
		}
		out = append(out, Migration{
			Version: ver,
			Name:    strings.TrimSuffix(base[i+1:], ".up.sql"),
			SQL:     string(body),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

func loadApplied(ctx context.Context, pool *pgxpool.Pool) (map[int]struct{}, error) {
	rows, err := pool.Query(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("migrate: read applied: %w", err)
	}
	defer rows.Close()
	out := make(map[int]struct{})
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out[v] = struct{}{}
	}
	return out, rows.Err()
}

func applyOne(ctx context.Context, pool *pgxpool.Pool, m Migration) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("migrate: begin %04d: %w", m.Version, err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, m.SQL); err != nil {
		return fmt.Errorf("migrate: apply %04d %s: %w", m.Version, m.Name, err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO schema_migrations (version, name) VALUES ($1, $2)`,
		m.Version, m.Name,
	); err != nil {
		return fmt.Errorf("migrate: record %04d: %w", m.Version, err)
	}
	return tx.Commit(ctx)
}

// Package database owns the schema: numbered SQL migrations embedded in the
// binary and a runner that applies them in order.
//
// Rules
//   - Files in migrations/ are named NNNN_description.sql (four digits, starting at 0001,
//     with no gaps).
//   - A released migration is never edited. Change the schema by adding the next number.
//     The runner remembers a checksum of every applied file and refuses to start if one
//     has changed, so an accidental edit cannot silently diverge databases.
//   - Migrations only ever add or alter; nothing here drops data. Wiping a database is
//     the separate, explicit reset.sql.
package database

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"log"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var embedded embed.FS

const (
	// advisoryLockID serialises migration runs: two API instances starting at
	// once must not apply the same migration twice.
	advisoryLockID = 727002

	// trackingTable lives in public because it has to exist before the first
	// migration has created the flood_system schema.
	trackingTable = "public.flood_schema_migrations"

	// baselineVersion is the migration that creates the whole original schema.
	// A database that already has that schema (created before migrations existed)
	// is adopted at this version instead of having it re-applied.
	baselineVersion = 1
)

// Migration is one numbered schema change.
type Migration struct {
	Version  int
	Name     string
	SQL      string
	Checksum string
}

var fileNamePattern = regexp.MustCompile(`^(\d{4})_([a-z0-9_]+)\.sql$`)

// Checksum fingerprints a migration. Line endings are normalised first, so a
// checkout with CRLF endings (git autocrlf on Windows) matches one with LF.
func Checksum(sql string) string {
	normalised := strings.ReplaceAll(sql, "\r\n", "\n")
	sum := sha256.Sum256([]byte(normalised))
	return hex.EncodeToString(sum[:])
}

// parse reads the migrations in dir, in version order, and checks the numbering.
func parse(fsys fs.FS, dir string) ([]Migration, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("reading migrations: %w", err)
	}
	var out []Migration
	seen := map[int]string{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		m := fileNamePattern.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("migration file %q must be named NNNN_description.sql (lowercase, digits and underscores)", e.Name())
		}
		version, _ := strconv.Atoi(m[1])
		if other, dup := seen[version]; dup {
			return nil, fmt.Errorf("migrations %q and %q have the same version %d", other, e.Name(), version)
		}
		seen[version] = e.Name()
		body, err := fs.ReadFile(fsys, dir+"/"+e.Name())
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", e.Name(), err)
		}
		out = append(out, Migration{Version: version, Name: strings.TrimSuffix(e.Name(), ".sql"), SQL: string(body), Checksum: Checksum(string(body))})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	for i, m := range out {
		if m.Version != i+1 {
			return nil, fmt.Errorf("migration numbering must start at 0001 and have no gaps: expected version %d but found %d (%s)", i+1, m.Version, m.Name)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no migrations found")
	}
	return out, nil
}

// Load returns the migrations embedded in this binary.
func Load() ([]Migration, error) {
	return parse(embedded, "migrations")
}

// Migrate applies every migration that has not been applied yet and returns the
// versions it applied. It is safe to call concurrently and repeatedly.
func Migrate(ctx context.Context, pool *pgxpool.Pool) ([]int, error) {
	migrations, err := Load()
	if err != nil {
		return nil, err
	}
	return apply(ctx, pool, migrations)
}

func apply(ctx context.Context, pool *pgxpool.Pool, migrations []Migration) ([]int, error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("connecting for migrations: %w", err)
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", advisoryLockID); err != nil {
		return nil, fmt.Errorf("taking the migration lock: %w", err)
	}
	defer func() {
		// a cancelled ctx must not leave the lock held
		_, _ = conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", advisoryLockID)
		// migration 1 sets search_path for the session; do not leak that to the next user of this connection
		_, _ = conn.Exec(context.Background(), "RESET search_path")
	}()

	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS `+trackingTable+` (
		version    INTEGER PRIMARY KEY,
		name       TEXT NOT NULL,
		checksum   TEXT NOT NULL,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	)`); err != nil {
		return nil, fmt.Errorf("creating the migration table: %w", err)
	}

	applied := map[int]string{}
	rows, err := conn.Query(ctx, `SELECT version, checksum FROM `+trackingTable)
	if err != nil {
		return nil, fmt.Errorf("reading applied migrations: %w", err)
	}
	for rows.Next() {
		var v int
		var sum string
		if err := rows.Scan(&v, &sum); err != nil {
			rows.Close()
			return nil, err
		}
		applied[v] = sum
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// A database from before migrations existed already has the baseline schema.
	if len(applied) == 0 {
		var legacy bool
		if err := conn.QueryRow(ctx, `SELECT to_regclass('flood_system.road_segments') IS NOT NULL`).Scan(&legacy); err != nil {
			return nil, fmt.Errorf("checking for an existing schema: %w", err)
		}
		if legacy {
			base := migrations[baselineVersion-1]
			if _, err := conn.Exec(ctx, `INSERT INTO `+trackingTable+` (version, name, checksum) VALUES ($1, $2, $3)`,
				base.Version, base.Name, base.Checksum); err != nil {
				return nil, fmt.Errorf("adopting the existing database: %w", err)
			}
			applied[base.Version] = base.Checksum
			log.Printf("[migrate] existing database found: adopted at version %d (%s) without re-running it", base.Version, base.Name)
		}
	}

	known := map[int]bool{}
	for _, m := range migrations {
		known[m.Version] = true
	}
	for v := range applied {
		if !known[v] {
			return nil, fmt.Errorf("the database has migration %d applied, but this version of the program does not know it: refusing to run an older build against a newer schema", v)
		}
	}

	var ran []int
	for _, m := range migrations {
		if sum, done := applied[m.Version]; done {
			if sum != m.Checksum {
				return ran, fmt.Errorf("migration %s was edited after it was applied (recorded checksum %s..., file is %s...): never edit an applied migration, add a new one", m.Name, sum[:8], m.Checksum[:8])
			}
			continue
		}
		tx, err := conn.Begin(ctx)
		if err != nil {
			return ran, fmt.Errorf("starting migration %s: %w", m.Name, err)
		}
		if _, err := tx.Exec(ctx, m.SQL); err != nil {
			_ = tx.Rollback(context.Background())
			return ran, fmt.Errorf("migration %s failed (nothing from it was kept): %w", m.Name, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO `+trackingTable+` (version, name, checksum) VALUES ($1, $2, $3)`,
			m.Version, m.Name, m.Checksum); err != nil {
			_ = tx.Rollback(context.Background())
			return ran, fmt.Errorf("recording migration %s: %w", m.Name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return ran, fmt.Errorf("committing migration %s: %w", m.Name, err)
		}
		log.Printf("[migrate] applied %s", m.Name)
		ran = append(ran, m.Version)
	}
	if len(ran) == 0 {
		log.Printf("[migrate] schema is up to date (version %d)", migrations[len(migrations)-1].Version)
	}
	return ran, nil
}

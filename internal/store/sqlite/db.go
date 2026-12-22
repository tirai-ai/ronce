// Package sqlite is the SQLite-backed store. It uses two connection
// pools: a single-connection write pool serializing mutations, and a
// multi-connection read pool, per the SQLite operational policy.
package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// MigrationsFS supplies *.sql files. Tests may substitute their own.
var MigrationsFS fs.FS

// SetMigrations wires the embedded migration files; called by the binary
// entrypoint so this package stays testable without a fixed path.
func SetMigrations(fsys fs.FS) { MigrationsFS = fsys }

// timeFormat matches strftime('%Y-%m-%dT%H:%M:%fZ','now') so lexical
// ordering of stored strings equals chronological ordering.
const timeFormat = "2006-01-02T15:04:05.000Z"

func now() string { return time.Now().UTC().Format(timeFormat) }

// Now returns the current UTC timestamp in storage format.
func Now() string { return now() }

func formatTime(t time.Time) string { return t.UTC().Format(timeFormat) }

func parseTime(s string) (time.Time, error) {
	if t, err := time.Parse(timeFormat, s); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339Nano, s)
}

func parseTimePtr(s sql.NullString) (*time.Time, error) {
	if !s.Valid || s.String == "" {
		return nil, nil
	}
	t, err := parseTime(s.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// DB wraps the read and write pools.
type DB struct {
	Read  *sql.DB
	Write *sql.DB
	path  string
}

// Open opens (or creates) the database at path and applies migrations.
func Open(ctx context.Context, path string) (*DB, error) {
	if err := ensureDir(path); err != nil {
		return nil, err
	}
	dsn := "file:" + path + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	if path == ":memory:" {
		// A plain ":memory:" DSN gives every pooled connection its own
		// private database — the read pool would never see writes. A
		// named shared-cache memory DB keeps both pools on one store.
		dsn = "file:ronce-mem?mode=memory&cache=shared&_pragma=busy_timeout(10000)&_pragma=foreign_keys(1)"
	}

	write, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open write pool: %w", err)
	}
	write.SetMaxOpenConns(1) // serialize all writes

	read, err := sql.Open("sqlite", dsn)
	if err != nil {
		write.Close()
		return nil, fmt.Errorf("open read pool: %w", err)
	}
	read.SetMaxOpenConns(8)

	db := &DB{Read: read, Write: write, path: path}
	if err := db.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func ensureDir(path string) error {
	if path == ":memory:" {
		return nil
	}
	return mkdirAll(filepath.Dir(path))
}

func (db *DB) Close() error {
	db.Read.Close()
	return db.Write.Close()
}

func (db *DB) Path() string { return db.path }

// Ping is a readiness check.
func (db *DB) Ping(ctx context.Context) error {
	return db.Read.PingContext(ctx)
}

// BackupTo writes a consistent copy of the database to destPath using
// VACUUM INTO, SQLite's atomic online-copy mechanism. Safe to run while
// the database is live; result is a standalone, integrity-checked file.
func (db *DB) BackupTo(ctx context.Context, destPath string) error {
	if _, err := db.Write.ExecContext(ctx,
		"VACUUM INTO '"+strings.ReplaceAll(destPath, "'", "''")+"'"); err != nil {
		return fmt.Errorf("backup to %s: %w", destPath, err)
	}
	return nil
}

// IntegrityCheck runs PRAGMA integrity_check and returns nil if the
// database passes.
func (db *DB) IntegrityCheck(ctx context.Context) error {
	rows, err := db.Read.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return err
		}
		if line != "ok" {
			return fmt.Errorf("integrity check failed: %s", line)
		}
	}
	return rows.Err()
}

// migrationFile is one versioned *.sql file from MigrationsFS.
type migrationFile struct {
	version int
	name    string
}

// migrationFiles returns migration files sorted by schema version.
// Filenames must be <version>_<name>.sql with a positive version;
// malformed names and duplicate versions are rejected up front so a
// misnamed file can never be applied at the wrong position or silently
// skipped.
func migrationFiles() ([]migrationFile, error) {
	entries, err := fs.ReadDir(MigrationsFS, ".")
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	var files []migrationFile
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".sql") {
			continue
		}
		prefix, _, ok := strings.Cut(name, "_")
		ver, err := strconv.Atoi(prefix)
		if !ok || err != nil || ver <= 0 {
			return nil, fmt.Errorf("invalid migration filename %q: expected <version>_<name>.sql", name)
		}
		files = append(files, migrationFile{version: ver, name: name})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].version < files[j].version })
	for i := 1; i < len(files); i++ {
		if files[i].version == files[i-1].version {
			return nil, fmt.Errorf("duplicate migration version %d: %s and %s",
				files[i].version, files[i-1].name, files[i].name)
		}
	}
	return files, nil
}

// migrate applies pending SQL migrations in version order.
func (db *DB) migrate(ctx context.Context) error {
	if MigrationsFS == nil {
		return fmt.Errorf("migrations FS not configured")
	}
	files, err := migrationFiles()
	if err != nil {
		return err
	}

	conn, err := db.Write.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	// schema_migrations does not exist on a fresh database; check the
	// catalog instead of swallowing the error, so real failures surface.
	applied := map[int]bool{}
	var hasTable int
	if err := conn.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'schema_migrations'").Scan(&hasTable); err != nil {
		return err
	}
	if hasTable > 0 {
		rows, err := conn.QueryContext(ctx, "SELECT version FROM schema_migrations")
		if err != nil {
			return err
		}
		for rows.Next() {
			var v int
			if err := rows.Scan(&v); err != nil {
				rows.Close()
				return err
			}
			applied[v] = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
	}

	for _, f := range files {
		if applied[f.version] {
			continue
		}
		body, err := fs.ReadFile(MigrationsFS, f.name)
		if err != nil {
			return err
		}
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", f.name, err)
		}
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO schema_migrations (version) VALUES (?)", f.version); err != nil {
			tx.Rollback()
			return fmt.Errorf("record migration %s: %w", f.name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", f.name, err)
		}
		slog.Info("applied migration", "file", f.name, "version", f.version)
	}
	return nil
}

// MigrationVersion returns the highest applied schema version.
func (db *DB) MigrationVersion(ctx context.Context) (int, error) {
	var v int
	err := db.Read.QueryRowContext(ctx,
		"SELECT COALESCE(MAX(version),0) FROM schema_migrations").Scan(&v)
	return v, err
}

// InWriteTx runs fn inside a transaction on the serialized write pool.
// Services use it to compose multi-statement mutations atomically.
func (db *DB) InWriteTx(ctx context.Context, fn func(*sql.Tx) error) error {
	return db.inWriteTx(ctx, fn)
}

// IsUniqueViolation exposes the constraint check to callers.
func IsUniqueViolation(err error) bool { return isUniqueViolation(err) }

// inWriteTx runs fn inside a transaction on the serialized write pool.
func (db *DB) inWriteTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := db.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// InReadTx runs fn inside a read transaction for a consistent snapshot.
func (db *DB) InReadTx(ctx context.Context, fn func(*sql.Tx) error) error {
	return db.inReadTx(ctx, fn)
}

// inReadTx runs fn inside a read transaction for a consistent snapshot.
func (db *DB) inReadTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	return fn(tx)
}

// isUniqueViolation reports whether err is a SQLite UNIQUE constraint error.
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "UNIQUE constraint failed") ||
		strings.Contains(s, "constraint failed")
}

// cursor pagination helpers

// encodeCursor builds an opaque cursor from a row's sort timestamp and ID.
func encodeCursor(createdAt, id string) string {
	return base64Encode(createdAt + "|" + id)
}

func decodeCursor(c string) (createdAt, id string, err error) {
	raw, err := base64Decode(c)
	if err != nil {
		return "", "", fmt.Errorf("invalid cursor")
	}
	parts := strings.SplitN(raw, "|", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("invalid cursor")
	}
	return parts[0], parts[1], nil
}

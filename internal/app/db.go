package app

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"promptmanager/migrations"
)

func sha256Sum(data []byte) [32]byte { return sha256.Sum256(data) }

// App owns the database and configuration. All handlers are methods on App.
type App struct {
	cfg     Config
	db      *sql.DB
	schemaV int
	mux     *http.ServeMux
	webFS   fs.FS

	floodMu sync.Mutex
	flood   map[string][]time.Time
}

func New(cfg Config) (*App, error) {
	if err := os.MkdirAll(filepath.Join(cfg.DataDir, "media"), 0o755); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(cfg.DataDir, "pm.db")
	dsn := "file:" + dbPath + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	a := &App{cfg: cfg, db: db}
	if err := a.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := a.setupHTTP(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return a, nil
}

func (a *App) Close() error { return a.db.Close() }

func (a *App) migrate() error {
	if _, err := a.db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return err
	}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		return err
	}
	type mig struct {
		version int
		name    string
	}
	var files []mig
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".sql") {
			continue
		}
		prefix := name
		for i, r := range name {
			if r < '0' || r > '9' {
				prefix = name[:i]
				break
			}
		}
		if prefix == "" {
			continue
		}
		v, err := strconv.Atoi(prefix)
		if err != nil {
			continue
		}
		files = append(files, mig{v, name})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].version < files[j].version })
	done := map[int]bool{}
	rows, err := a.db.Query(`SELECT version FROM schema_migrations`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			_ = rows.Close()
			return err
		}
		done[v] = true
	}
	_ = rows.Close()
	for _, m := range files {
		if done[m.version] {
			continue
		}
		raw, err := migrations.Files.ReadFile(m.name)
		if err != nil {
			return err
		}
		tx, err := a.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(raw)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("迁移 %s 失败: %w", m.name, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`, m.version, m.name, nowIso()); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		a.schemaV = m.version
	}
	if a.schemaV == 0 {
		_ = a.db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&a.schemaV)
	}
	return nil
}

// query helpers reduce repetitive scan boilerplate.
type scanner interface {
	Scan(dest ...any) error
}

func nullInt(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

func nullStr(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	s := v.String
	return &s
}

func (a *App) begin() (*sql.Tx, error) { return a.db.Begin() }

func execAll(db execer, statements ...string) error {
	for _, stmt := range statements {
		if _, err := db.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

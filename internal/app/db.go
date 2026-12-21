package app

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	sqlite "modernc.org/sqlite"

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

// secureDatabaseFiles mirrors FR-155: pm.db and its WAL/SHM sidecars contain the full
// prompt text and must be 0600. Pre-creating WAL/SHM avoids SQLite creating them as 0644;
// existing files are chmod'ed too (never truncating an in-use WAL).
func secureDatabaseFiles(dbPath string) {
	for _, file := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		if f, err := os.OpenFile(file, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
			_ = f.Chmod(0o600)
			_ = f.Close()
		} else {
			_ = os.Chmod(file, 0o600)
		}
	}
}

var persistWALOnce sync.Once

// keepWALOnClose enables SQLITE_FCNTL_PERSIST_WAL on every new connection.
// The long-running server keeps a connection open; short-lived CLI processes
// (export / migrate / token / user ...) open a second connection to the same
// database. By default SQLite checkpoints and unlinks pm.db-wal / pm.db-shm
// when the CLI connection closes, while the server keeps writing to the now
// unlinked inodes — those commits disappear on the next restart. Persist WAL
// keeps the files in place so every process sees the same live WAL.
func keepWALOnClose() {
	persistWALOnce.Do(func() {
		sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, _ string) error {
			fc, ok := conn.(sqlite.FileControl)
			if !ok {
				return fmt.Errorf("sqlite connection does not support FileControl")
			}
			if _, err := fc.FileControlPersistWAL("main", 1); err != nil {
				return fmt.Errorf("enable persist_wal: %w", err)
			}
			return nil
		})
	})
}

func New(cfg Config) (*App, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		return nil, err
	}
	keepWALOnClose()
	dbPath := filepath.Join(cfg.DataDir, "pm.db")
	secureDatabaseFiles(dbPath)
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
	secureDatabaseFiles(dbPath)
	a := &App{cfg: cfg, db: db}
	if err := a.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	secureDatabaseFiles(dbPath)
	if err := a.setupHTTP(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return a, nil
}

func (a *App) Close() error { return a.db.Close() }

type migrationFile struct {
	version int
	name    string
	raw     []byte
}

// legacyV2MigrationMap：v2.0.0 曾从 008 起重新编号，与 Node 1.8/1.9 线占用的 008–010 冲突。
// 修复后 v2 的迁移改为 011–018；如果遇到旧 v2.0.0 已写入的版本行（手工绕过或部分迁移），
// 自动按此表把旧文件名/版本映射到新编号，不改动任何业务数据。
type legacyV2Target struct {
	version int
	name    string
}

var legacyV2MigrationMap = map[string]legacyV2Target{
	"008_ai.sql":                         {11, "011_ai.sql"},
	"009_conversation-prompt.sql":        {12, "012_conversation-prompt.sql"},
	"010_ai_assistant_settings.sql":      {13, "013_ai_assistant_settings.sql"},
	"011_version_change_note.sql":        {14, "014_version_change_note.sql"},
	"012_ai_assistant_change_note.sql":   {15, "015_ai_assistant_change_note.sql"},
	"013_version_note_limit.sql":         {16, "016_version_note_limit.sql"},
	"014_ai_conversation_management.sql": {17, "017_ai_conversation_management.sql"},
	"015_remove_usage_stats.sql":         {18, "018_remove_usage_stats.sql"},
}

var migrationFileRe = regexp.MustCompile(`^([0-9]{3})_[^/]+\.sql$`)

func loadMigrationFiles() ([]migrationFile, error) {
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		return nil, err
	}
	files := make([]migrationFile, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(name), ".sql") {
			continue
		}
		m := migrationFileRe.FindStringSubmatch(name)
		if m == nil {
			return nil, fmt.Errorf("迁移文件名不符合 NNN_*.sql 命名规范：%s（必须三位数字前缀 + 下划线 + .sql）", name)
		}
		version, err := strconv.Atoi(m[1])
		if err != nil {
			return nil, err
		}
		raw, err := migrations.Files.ReadFile(name)
		if err != nil {
			return nil, err
		}
		files = append(files, migrationFile{version: version, name: name, raw: raw})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].version < files[j].version })
	for i := 1; i < len(files); i++ {
		if files[i].version == files[i-1].version {
			return nil, fmt.Errorf("迁移文件版本号重复：%s / %s", files[i-1].name, files[i].name)
		}
	}
	return files, nil
}

func queryHasColumn(q interface {
	Query(query string, args ...any) (*sql.Rows, error)
}, table, column string) bool {
	rows, err := q.Query(fmt.Sprintf(`PRAGMA table_info(%s)`, table))
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk) == nil && name == column {
			return true
		}
	}
	return false
}

func triggerHasWhen(q interface {
	QueryRow(query string, args ...any) *sql.Row
}, name string) bool {
	var sqlText sql.NullString
	if err := q.QueryRow(`SELECT sql FROM sqlite_master WHERE type = 'trigger' AND name = ?`, name).Scan(&sqlText); err != nil || !sqlText.Valid {
		return false
	}
	return strings.Contains(strings.ToUpper(sqlText.String), "WHEN")
}

func migrationChecksum(raw []byte) string { return fmt.Sprintf("%x", sha256Sum(raw)) }

func insertMigrationRow(tx *sql.Tx, file migrationFile, appliedAt string, checksum bool) error {
	if appliedAt == "" {
		appliedAt = nowIso()
	}
	if checksum {
		_, err := tx.Exec(`INSERT INTO schema_migrations (version, name, applied_at, checksum) VALUES (?, ?, ?, ?)`,
			file.version, file.name, appliedAt, migrationChecksum(file.raw))
		return err
	}
	_, err := tx.Exec(`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`,
		file.version, file.name, appliedAt)
	return err
}

// reconcileLegacyMigrationRows 处理两类历史状态：
//  1. 旧 v2.0.0 编号（008–015 对应旧 v2 文件名）：映射为新的 011–018；如果物理上已有 Node 1.8/1.9 的
//     008/009/010 结构（prompts.remember_variables / FTS 触发器 WHEN / schema_migrations.checksum），
//     把这些版本标记为 Node 迁移已应用，避免重复 ADD COLUMN；否则留给后续正常迁移补齐。
//  2. 正常 Node 1.9 库（1–10 均为 Node 文件名）无需处理，后续直接执行 011–018。
func (a *App) reconcileLegacyMigrationRows(files []migrationFile) error {
	rows, err := a.db.Query(`SELECT version, name, applied_at FROM schema_migrations ORDER BY version ASC`)
	if err != nil {
		return err
	}
	type appliedRow struct {
		version int
		name    string
		at      string
	}
	var applied []appliedRow
	hasLegacy := false
	for rows.Next() {
		var r appliedRow
		if err := rows.Scan(&r.version, &r.name, &r.at); err != nil {
			_ = rows.Close()
			return err
		}
		applied = append(applied, r)
		if _, ok := legacyV2MigrationMap[r.name]; ok {
			hasLegacy = true
		}
	}
	_ = rows.Close()
	if !hasLegacy {
		return nil
	}
	byName := map[string]migrationFile{}
	for _, f := range files {
		byName[f.name] = f
	}
	oldApplied := map[string]string{}
	for _, r := range applied {
		if _, ok := legacyV2MigrationMap[r.name]; ok {
			oldApplied[r.name] = r.at
		}
	}
	hasChecksum := queryHasColumn(a.db, "schema_migrations", "checksum")
	hasRemember := queryHasColumn(a.db, "prompts", "remember_variables")
	hasFTSWhen := triggerHasWhen(a.db, "prompts_fts_au")

	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, r := range applied {
		if _, ok := legacyV2MigrationMap[r.name]; ok {
			if _, err := tx.Exec(`DELETE FROM schema_migrations WHERE version = ? AND name = ?`, r.version, r.name); err != nil {
				return err
			}
		}
	}
	exists := map[int]bool{}
	txRows, err := tx.Query(`SELECT version FROM schema_migrations`)
	if err != nil {
		return err
	}
	for txRows.Next() {
		var v int
		if err := txRows.Scan(&v); err != nil {
			_ = txRows.Close()
			return err
		}
		exists[v] = true
	}
	_ = txRows.Close()
	// 把旧 v2 约记迁移到新编号（11–18）。
	for oldName, at := range oldApplied {
		target := legacyV2MigrationMap[oldName]
		if exists[target.version] {
			continue
		}
		file, ok := byName[target.name]
		if !ok {
			return fmt.Errorf("旧迁移 %s 对应的新迁移文件 %s 不存在", oldName, target.name)
		}
		if err := insertMigrationRow(tx, file, at, hasChecksum); err != nil {
			return err
		}
		exists[target.version] = true
	}
	// 旧 v2 行占了 Node 的 8–10 编号时：按物理结构补记 Node 迁移已应用，避免重复 ADD COLUMN。
	nodePhysical := []struct {
		version int
		name    string
		present bool
	}{
		{8, "008_remember-variables.sql", hasRemember},
		{9, "009_fts-update-when.sql", hasFTSWhen},
		{10, "010_migration-checksums.sql", hasChecksum},
	}
	for _, n := range nodePhysical {
		if exists[n.version] || !n.present {
			continue
		}
		file, ok := byName[n.name]
		if !ok {
			return fmt.Errorf("缺少兼容迁移文件 %s", n.name)
		}
		if err := insertMigrationRow(tx, file, nowIso(), hasChecksum); err != nil {
			return err
		}
		exists[n.version] = true
	}
	return tx.Commit()
}

// verifyAppliedMigrations mirrors FR-144: detect deleted/renamed/tampered applied
// migrations before applying new ones, and backfill NULL checksums exactly once.
func (a *App) verifyAppliedMigrations(files []migrationFile) error {
	hasChecksum := queryHasColumn(a.db, "schema_migrations", "checksum")
	type appliedRow struct {
		version  int
		name     string
		checksum sql.NullString
	}
	rows, err := a.db.Query(`SELECT version, name FROM schema_migrations ORDER BY version ASC`)
	if err != nil {
		return err
	}
	var byVersion map[int]appliedRow
	if hasChecksum {
		byVersion = map[int]appliedRow{}
		query := `SELECT version, name, checksum FROM schema_migrations ORDER BY version ASC`
		rows.Close()
		rows, err = a.db.Query(query)
		if err != nil {
			return err
		}
		for rows.Next() {
			var r appliedRow
			if err := rows.Scan(&r.version, &r.name, &r.checksum); err != nil {
				_ = rows.Close()
				return err
			}
			byVersion[r.version] = r
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
	} else {
		byVersion = map[int]appliedRow{}
		for rows.Next() {
			var r appliedRow
			if err := rows.Scan(&r.version, &r.name); err != nil {
				_ = rows.Close()
				return err
			}
			byVersion[r.version] = r
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
	}
	_ = rows.Close()
	fileByVersion := map[int]migrationFile{}
	maxVersion := 0
	for _, f := range files {
		fileByVersion[f.version] = f
		if f.version > maxVersion {
			maxVersion = f.version
		}
	}
	for _, r := range byVersion {
		if r.version > maxVersion {
			continue // database is newer than this binary; downgrade is not a deletion
		}
		if _, ok := fileByVersion[r.version]; !ok {
			return fmt.Errorf("已应用的迁移文件不见了：%s（版本 %d）。已应用的迁移不能删除，请恢复文件（要变更就新增迁移）。", r.name, r.version)
		}
	}
	if !hasChecksum {
		return nil
	}
	for _, f := range files {
		r, ok := byVersion[f.version]
		if !ok {
			continue
		}
		if r.name != f.name {
			return fmt.Errorf("已应用的迁移文件名与记录不符：记录是 %s，目录里是 %s。已应用的迁移不许改名，请改回原名（要变更就新增迁移）。", r.name, f.name)
		}
		actual := migrationChecksum(f.raw)
		if !r.checksum.Valid {
			if _, err := a.db.Exec(`UPDATE schema_migrations SET checksum = ? WHERE version = ?`, actual, f.version); err != nil {
				return err
			}
			continue
		}
		if r.checksum.String != actual {
			return fmt.Errorf("已应用的迁移文件被改动过：%s（记录 checksum %s，实际 %s）。请恢复原文件，或新增迁移来做变更。", f.name, r.checksum.String, actual)
		}
	}
	return nil
}

func (a *App) migrate() error {
	if _, err := a.db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return err
	}
	files, err := loadMigrationFiles()
	if err != nil {
		return err
	}
	if err := a.reconcileLegacyMigrationRows(files); err != nil {
		return err
	}
	if err := a.verifyAppliedMigrations(files); err != nil {
		return err
	}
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
		tx, err := a.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(m.raw)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("迁移 %s 失败: %w", m.name, err)
		}
		hasChecksum := queryHasColumn(tx, "schema_migrations", "checksum")
		if err := insertMigrationRow(tx, m, nowIso(), hasChecksum); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		done[m.version] = true
	}
	if err := a.verifyAppliedMigrations(files); err != nil {
		return err
	}
	_ = a.db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&a.schemaV)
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

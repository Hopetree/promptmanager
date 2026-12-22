package app

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func openRawTestDB(t *testing.T, dir string) *sql.DB {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	dsn := "file:" + filepath.Join(dir, "pm.db") + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func rawInsertMigration(t *testing.T, tx *sql.Tx, version int, name, raw string, withChecksum bool) {
	t.Helper()
	if _, err := tx.Exec(raw); err != nil {
		t.Fatalf("apply raw %s: %v", name, err)
	}
	hasChecksum := queryHasColumn(tx, "schema_migrations", "checksum")
	if hasChecksum {
		var sum any
		if withChecksum {
			sum = migrationChecksum([]byte(raw))
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations (version, name, applied_at, checksum) VALUES (?, ?, ?, ?)`, version, name, nowIso(), sum); err != nil {
			t.Fatalf("record %s: %v", name, err)
		}
		return
	}
	if _, err := tx.Exec(`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`, version, name, nowIso()); err != nil {
		t.Fatalf("record %s: %v", name, err)
	}
}

func seedMigrationsUpTo(t *testing.T, dir string, upTo int) *sql.DB {
	t.Helper()
	db := openRawTestDB(t, dir)
	if _, err := db.Exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	files, err := loadMigrationFiles()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.version > upTo {
			break
		}
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		rawInsertMigration(t, tx, f.version, f.name, string(f.raw), true)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func assertMigratedToLatest(t *testing.T, dir string, db *sql.DB) {
	t.Helper()
	var maxV int
	if err := db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&maxV); err != nil {
		t.Fatal(err)
	}
	if maxV != 23 {
		t.Fatalf("max migration version = %d, want 23", maxV)
	}
	files, err := loadMigrationFiles()
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(`SELECT version, name FROM schema_migrations ORDER BY version ASC`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[int]string{}
	for rows.Next() {
		var v int
		var name string
		if err := rows.Scan(&v, &name); err != nil {
			t.Fatal(err)
		}
		got[v] = name
	}
	for _, f := range files {
		if got[f.version] != f.name {
			t.Fatalf("migration version %d name=%q want %q", f.version, got[f.version], f.name)
		}
	}
	// 关键结构与兼容列。
	for _, table := range []string{"llm_config", "llm_models", "llm_channels", "llm_temperature_settings", "llm_conversations", "llm_messages", "llm_pending_actions", "ai_assistant_settings"} {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&n); err != nil || n != 1 {
			t.Fatalf("missing table %s (err=%v count=%d)", table, err, n)
		}
	}
	if !queryHasColumn(db, "prompt_versions", "change_note") {
		t.Fatal("prompt_versions.change_note missing")
	}
	if !queryHasColumn(db, "ai_assistant_settings", "conversation_retention_days") {
		t.Fatal("ai_assistant_settings retention column missing")
	}
	if !queryHasColumn(db, "llm_models", "temperature_custom") {
		t.Fatal("llm_models.temperature_custom column missing")
	}
	if !queryHasColumn(db, "prompts", "remember_variables") {
		t.Fatal("legacy Node prompts.remember_variables column missing")
	}
	if !queryHasColumn(db, "schema_migrations", "checksum") {
		t.Fatal("legacy Node schema_migrations.checksum column missing")
	}
	if !triggerHasWhen(db, "prompts_fts_au") {
		t.Fatal("legacy Node FTS WHEN trigger missing")
	}
	var assistantPrompt string
	if err := db.QueryRow(`SELECT system_prompt FROM ai_assistant_settings WHERE id = 1`).Scan(&assistantPrompt); err != nil || !strings.Contains(assistantPrompt, "{{变量名 | default(默认值)}}") {
		t.Fatalf("default assistant prompt missing variable default guidance: %v", err)
	}
	var usageTables int
	_ = db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='usage_events'`).Scan(&usageTables)
	if usageTables != 0 {
		t.Fatal("usage_events table should be removed")
	}
	if queryHasColumn(db, "api_tokens", "last_used_at") {
		t.Fatal("api_tokens.last_used_at should be removed")
	}
}

func insertKeepPrompt(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO prompts (title, user_prompt, system_prompt, notes, version_no, created_at, updated_at)
		VALUES ('keep-me', 'user text', '', '', 1, '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z')`); err != nil {
		t.Fatalf("seed prompt: %v", err)
	}
}

func assertKeepPrompt(t *testing.T, db *sql.DB) {
	t.Helper()
	var title string
	if err := db.QueryRow(`SELECT title FROM prompts ORDER BY id LIMIT 1`).Scan(&title); err != nil || title != "keep-me" {
		t.Fatalf("existing data lost: %q err=%v", title, err)
	}
}

func TestMigrationFreshAndIdempotent(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{DataDir: dir, Version: Version}
	a, err := New(cfg)
	if err != nil {
		t.Fatalf("fresh migrate: %v", err)
	}
	if a.schemaV != 23 {
		t.Fatalf("schemaV = %d", a.schemaV)
	}
	assertMigratedToLatest(t, dir, a.db)
	_ = a.Close()

	a2, err := New(cfg)
	if err != nil {
		t.Fatalf("second start migrate: %v", err)
	}
	if a2.schemaV != 23 {
		t.Fatalf("second schemaV = %d", a2.schemaV)
	}
	var count int
	_ = a2.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&count)
	if count != 23 {
		t.Fatalf("migration rows count = %d, want 23", count)
	}
	_ = a2.Close()
}

func TestMigrationFromV7LegacyDatabase(t *testing.T) {
	dir := t.TempDir()
	db := seedMigrationsUpTo(t, dir, 7)
	insertKeepPrompt(t, db)
	_ = db.Close()
	a, err := New(Config{DataDir: dir, Version: Version})
	if err != nil {
		t.Fatalf("migrate v7: %v", err)
	}
	defer a.Close()
	assertMigratedToLatest(t, dir, a.db)
	assertKeepPrompt(t, a.db)
}

func TestMigrationFromNode19Database(t *testing.T) {
	dir := t.TempDir()
	db := seedMigrationsUpTo(t, dir, 10)
	insertKeepPrompt(t, db)
	_ = db.Close()
	a, err := New(Config{DataDir: dir, Version: Version})
	if err != nil {
		t.Fatalf("migrate v1.9: %v", err)
	}
	defer a.Close()
	assertMigratedToLatest(t, dir, a.db)
	assertKeepPrompt(t, a.db)
}

func TestMigrationFromPartialFailedOldV2State(t *testing.T) {
	dir := t.TempDir()
	db := seedMigrationsUpTo(t, dir, 10)
	// 旧 v2.0.0 在 v1.9 库上跳到旧 011_version_change_note 并提交，随后 012 失败的状态。
	files, _ := loadMigrationFiles()
	var noteFile migrationFile
	for _, f := range files {
		if f.name == "014_version_change_note.sql" {
			noteFile = f
		}
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	rawInsertMigration(t, tx, 11, "011_version_change_note.sql", string(noteFile.raw), false)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	insertKeepPrompt(t, db)
	_ = db.Close()
	a, err := New(Config{DataDir: dir, Version: Version})
	if err != nil {
		t.Fatalf("migrate partial old v2 state: %v", err)
	}
	defer a.Close()
	assertMigratedToLatest(t, dir, a.db)
	assertKeepPrompt(t, a.db)
}

func TestMigrationFromManualBypassStateWithNodeLegacy(t *testing.T) {
	dir := t.TempDir()
	db := seedMigrationsUpTo(t, dir, 10)
	// 模拟 106 手工绕过：Node 物理结构保留，删除 8–10 版本行后按旧 v2 008–015 重跑并写入旧名称。
	if _, err := db.Exec(`DELETE FROM schema_migrations WHERE version IN (8,9,10)`); err != nil {
		t.Fatal(err)
	}
	files, _ := loadMigrationFiles()
	oldNames := []string{
		"008_ai.sql", "009_conversation-prompt.sql", "010_ai_assistant_settings.sql",
		"011_version_change_note.sql", "012_ai_assistant_change_note.sql",
		"013_version_note_limit.sql", "014_ai_conversation_management.sql", "015_remove_usage_stats.sql",
	}
	var v2files []migrationFile
	for _, f := range files {
		if f.version >= 11 && f.version <= 18 {
			v2files = append(v2files, f)
		}
	}
	if len(v2files) != len(oldNames) {
		t.Fatalf("expected 8 v2 files, got %d", len(v2files))
	}
	for i, f := range v2files {
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		rawInsertMigration(t, tx, 8+i, oldNames[i], string(f.raw), false)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	insertKeepPrompt(t, db)
	_ = db.Close()
	a, err := New(Config{DataDir: dir, Version: Version})
	if err != nil {
		t.Fatalf("migrate manual bypass state (node legacy): %v", err)
	}
	defer a.Close()
	assertMigratedToLatest(t, dir, a.db)
	assertKeepPrompt(t, a.db)
}

func TestMigrationFromManualBypassStateWithoutNodeLegacy(t *testing.T) {
	dir := t.TempDir()
	db := seedMigrationsUpTo(t, dir, 7)
	files, _ := loadMigrationFiles()
	oldNames := []string{
		"008_ai.sql", "009_conversation-prompt.sql", "010_ai_assistant_settings.sql",
		"011_version_change_note.sql", "012_ai_assistant_change_note.sql",
		"013_version_note_limit.sql", "014_ai_conversation_management.sql", "015_remove_usage_stats.sql",
	}
	var v2files []migrationFile
	for _, f := range files {
		if f.version >= 11 && f.version <= 18 {
			v2files = append(v2files, f)
		}
	}
	for i, f := range v2files {
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		rawInsertMigration(t, tx, 8+i, oldNames[i], string(f.raw), false)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	insertKeepPrompt(t, db)
	_ = db.Close()
	a, err := New(Config{DataDir: dir, Version: Version})
	if err != nil {
		t.Fatalf("migrate manual bypass state (no node legacy): %v", err)
	}
	defer a.Close()
	assertMigratedToLatest(t, dir, a.db)
	assertKeepPrompt(t, a.db)
}

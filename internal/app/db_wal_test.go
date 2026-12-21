package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func testConfig(dir string) Config {
	return Config{Host: "127.0.0.1", Port: 0, DataDir: dir, SessionTTLHours: 1, LoginMaxFailures: 50, LoginWindowSeconds: 60, Version: Version, SyncGitHubAPIBase: "https://api.github.com"}
}

// Helper process that behaves like a short-lived CLI invocation against the
// database owned by the test server process.
func TestWALHelperProcess(t *testing.T) {
	dir := os.Getenv("PM_WAL_HELPER_DIR")
	if dir == "" {
		t.Skip("helper process for TestSecondConnectionCloseKeepsLiveWAL")
	}
	cli, err := New(testConfig(dir))
	if err != nil {
		t.Fatalf("New cli: %v", err)
	}
	defer cli.Close()
	if _, err := cli.ExportFile(); err != nil {
		t.Fatalf("cli export: %v", err)
	}
}

// A short-lived CLI process (export, migrate, token ...) opens a second
// connection to the live database and closes it while the server keeps running.
// SQLite must not unlink pm.db-wal / pm.db-shm on that close; otherwise the
// server keeps writing to deleted inodes and the data vanishes on restart.
func TestSecondConnectionCloseKeepsLiveWAL(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(dir)
	server, err := New(cfg)
	if err != nil {
		t.Fatalf("New server: %v", err)
	}
	defer server.Close()
	if err := server.setUserPassword("admin", "test-password-123"); err != nil {
		t.Fatalf("seed write: %v", err)
	}
	walPath := filepath.Join(dir, "pm.db-wal")
	shmPath := filepath.Join(dir, "pm.db-shm")
	walBefore, err := os.Stat(walPath)
	if err != nil {
		t.Fatalf("stat wal before: %v", err)
	}
	shmBefore, err := os.Stat(shmPath)
	if err != nil {
		t.Fatalf("stat shm before: %v", err)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestWALHelperProcess$")
	cmd.Env = append(os.Environ(), "PM_WAL_HELPER_DIR="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cli helper process failed: %v\n%s", err, out)
	}

	walAfter, err := os.Stat(walPath)
	if err != nil {
		t.Fatalf("wal disappeared after cli close: %v", err)
	}
	if !os.SameFile(walBefore, walAfter) {
		t.Fatalf("wal was replaced/unlinked by cli close (before=%v after=%v)", walBefore, walAfter)
	}
	shmAfter, err := os.Stat(shmPath)
	if err != nil {
		t.Fatalf("shm disappeared after cli close: %v", err)
	}
	if !os.SameFile(shmBefore, shmAfter) {
		t.Fatalf("shm was replaced/unlinked by cli close")
	}

	// The server connection remains fully usable after the CLI exits.
	if err := server.setUserPassword("admin", "test-password-456"); err != nil {
		t.Fatalf("write after cli close: %v", err)
	}
	if err := server.Close(); err != nil {
		t.Fatalf("close server: %v", err)
	}

	// Reopen and verify the last write is really on disk (not stuck in an unlinked WAL).
	reopened, err := New(cfg)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	var hash string
	if err := reopened.db.QueryRow(`SELECT password_hash FROM users WHERE username = 'admin'`).Scan(&hash); err != nil {
		t.Fatalf("read reopened: %v", err)
	}
	if !verifyPassword(hash, "test-password-456") {
		t.Fatalf("write after cli close was lost on restart")
	}
}

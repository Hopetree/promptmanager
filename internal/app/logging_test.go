package app

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotatingFileWriterRotatesAndKeepsLimit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "promptmanager.log")
	w, err := newRotatingFileWriter(path, 20, 2)
	if err != nil {
		t.Fatalf("newRotatingFileWriter: %v", err)
	}
	defer w.Close()
	for i := 1; i <= 5; i++ {
		if _, err := w.Write([]byte("line-" + string(rune('0'+i)) + "--\n")); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	read := func(p string) string {
		t.Helper()
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		return string(raw)
	}
	if got := read(path); got != "line-5--\n" {
		t.Fatalf("current log = %q", got)
	}
	if got := read(path + ".1"); got != "line-3--\nline-4--\n" {
		t.Fatalf("rotated .1 = %q", got)
	}
	if got := read(path + ".2"); got != "line-1--\nline-2--\n" {
		t.Fatalf("rotated .2 = %q", got)
	}
	if _, err := os.Stat(path + ".3"); !os.IsNotExist(err) {
		t.Fatalf("unexpected .3 file: %v", err)
	}
}

func TestSetupLoggingWritesToFile(t *testing.T) {
	old := slog.Default()
	defer slog.SetDefault(old)
	path := filepath.Join(t.TempDir(), "logs", "promptmanager.log")
	closeLog, err := SetupLogging(path)
	if err != nil {
		t.Fatalf("SetupLogging: %v", err)
	}
	slog.Info("test log entry", "path", "/api/prompts/1", "status", 200)
	closeLog()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	text := string(raw)
	for _, want := range []string{"msg=\"test log entry\"", "path=/api/prompts/1", "status=200"} {
		if !strings.Contains(text, want) {
			t.Fatalf("log missing %q: %s", want, text)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat log: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("log mode = %o, want 600", info.Mode().Perm())
	}
}

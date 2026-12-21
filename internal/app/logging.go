package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// slowRequestThreshold 是慢请求告警阈值。SQLite 是单连接模型，任何请求一旦
// 卡在数据库连接上，后续所有读写也会跟着阻塞；通过慢请求日志可以尽快定位到
// 卡住的方法和路径。
const slowRequestThreshold = time.Second

const (
	defaultLogMaxBytes = 10 * 1024 * 1024
	defaultLogMaxFiles = 5
)

// SetupLogging 配置全局结构化日志。日志始终写 stderr（便于 docker logs / journald），
// 设置 LOG_FILE 时同时写入宿主机文件；文件按大小轮转，保留 defaultLogMaxFiles 个历史文件。
func SetupLogging(logFile string) (func(), error) {
	var w io.Writer = os.Stderr
	closeFn := func() {}
	if logFile != "" {
		if err := os.MkdirAll(filepath.Dir(logFile), 0o755); err != nil {
			return nil, fmt.Errorf("创建日志目录失败：%w", err)
		}
		rw, err := newRotatingFileWriter(logFile, defaultLogMaxBytes, defaultLogMaxFiles)
		if err != nil {
			return nil, fmt.Errorf("打开日志文件 %s 失败：%w", logFile, err)
		}
		// stderr 放在前面：即使文件写入失败，控制台日志仍能输出。
		w = io.MultiWriter(os.Stderr, rw)
		closeFn = func() { _ = rw.Close() }
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelInfo})))
	return closeFn, nil
}

// rotatingFileWriter 是并发安全、按文件大小轮转的追加写入器。
// 仅 serve 进程使用（CLI 子命令不写日志文件），轮转不涉及跨进程竞争。
type rotatingFileWriter struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	maxFiles int
	file     *os.File
	size     int64
}

func newRotatingFileWriter(path string, maxBytes int64, maxFiles int) (*rotatingFileWriter, error) {
	w := &rotatingFileWriter{path: path, maxBytes: maxBytes, maxFiles: maxFiles}
	if err := w.open(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *rotatingFileWriter) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_ = f.Chmod(0o600)
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	w.file = f
	w.size = info.Size()
	return nil
}

func (w *rotatingFileWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return 0, os.ErrClosed
	}
	if w.maxBytes > 0 && w.size > 0 && w.size+int64(len(p)) > w.maxBytes {
		if err := w.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *rotatingFileWriter) rotate() error {
	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
	}
	if w.maxFiles <= 0 {
		_ = os.Remove(w.path)
	} else {
		oldest := fmt.Sprintf("%s.%d", w.path, w.maxFiles)
		_ = os.Remove(oldest)
		for i := w.maxFiles - 1; i >= 1; i-- {
			_ = os.Rename(fmt.Sprintf("%s.%d", w.path, i), fmt.Sprintf("%s.%d", w.path, i+1))
		}
		_ = os.Rename(w.path, w.path+".1")
	}
	return w.open()
}

func (w *rotatingFileWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

// statusResponseWriter records the status code, response size and keeps
// http.Flusher available for SSE endpoints.
type statusResponseWriter struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (w *statusResponseWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusResponseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytes += int64(n)
	return n, err
}

func (w *statusResponseWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func isLoggedPath(path string) bool {
	return path == "/api" || strings.HasPrefix(path, "/api/") || path == "/mcp"
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func (a *App) logRequestStarted(r *http.Request) {
	if !isLoggedPath(r.URL.Path) || !isMutatingMethod(r.Method) {
		return
	}
	slog.Info("request started",
		"method", r.Method,
		"path", r.URL.Path,
		"ip", a.clientIP(r),
	)
}

func (a *App) logRequestFinished(r *http.Request, rw *statusResponseWriter, start time.Time) {
	status := rw.status
	if status == 0 {
		status = http.StatusOK
	}
	duration := time.Since(start)
	loggedPath := isLoggedPath(r.URL.Path)
	// /healthz 每 30 秒一次且不涉及数据库，正常情况不记录，避免日志噪声。
	if r.URL.Path == "/healthz" {
		return
	}
	if !loggedPath && status < 500 && duration < slowRequestThreshold {
		return
	}
	attrs := []any{
		"method", r.Method,
		"path", r.URL.Path,
		"status", status,
		"duration_ms", float64(duration) / float64(time.Millisecond),
		"bytes", rw.bytes,
		"ip", a.clientIP(r),
	}
	if p := PrincipalFromContext(r); p != nil {
		attrs = append(attrs, "channel", p.Channel, "user", p.Username)
	}
	if err := r.Context().Err(); err != nil {
		attrs = append(attrs, "context_err", err.Error())
	}
	level := slog.LevelInfo
	msg := "http request"
	if status >= 500 {
		level = slog.LevelError
		msg = "request failed"
	} else if duration >= slowRequestThreshold {
		level = slog.LevelWarn
		msg = "slow request"
	}
	slog.Log(context.Background(), level, msg, attrs...)
}

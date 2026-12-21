package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"promptmanager/internal/app"
)

func usage() {
	fmt.Fprintln(os.Stderr, `promptmanager — Go 单二进制版 Prompt 管理器

用法：
  promptmanager [serve]                         启动 HTTP 服务（默认 0.0.0.0:8767）
  promptmanager migrate                         执行数据库迁移
  promptmanager healthcheck                     健康检查（容器 HEALTHCHECK 用）
  promptmanager user set-password --username X  从 stdin 读取新口令并写入
  promptmanager token list
  promptmanager token create --name N [--scope read|write]
  promptmanager token revoke <id>
  promptmanager token reveal <id>
  promptmanager token set-scope <id> <read|write>
  promptmanager export --out FILE.json
  promptmanager get <id>                        使用 PM_API_TOKEN 调本地 API
  promptmanager render <id> [--values '{"k":"v"}']
  promptmanager mcp                              MCP stdio 桥接（经 PM_API_URL + PM_API_TOKEN）
  promptmanager version`)
}

func main() {
	args := os.Args[1:]
	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "", "serve":
		if err := serve(); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "healthcheck":
		if err := healthcheck(); err != nil {
			os.Exit(1)
		}
	case "mcp":
		if err := app.RunMCPStdio(); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "version", "--version", "-v":
		fmt.Println("promptmanager", app.Version)
	case "migrate":
		a, err := newApp()
		if err != nil {
			fail(err)
		}
		defer a.Close()
		fmt.Printf("ok: schema at v%d\n", a.SchemaVersion())
	case "user":
		if len(args) >= 2 && args[1] == "set-password" {
			username := flagValue(args[2:], "--username", "admin")
			password, err := readPasswordFromStdin()
			if err != nil {
				fail(err)
			}
			if strings.TrimSpace(password) == "" {
				fail(errors.New("口令不能为空（请从 stdin 提供）"))
			}
			a, err := newApp()
			if err != nil {
				fail(err)
			}
			defer a.Close()
			if err := a.SetUserPassword(username, password); err != nil {
				fail(err)
			}
			fmt.Printf("ok: user %s password updated\n", username)
		} else {
			usage()
			os.Exit(2)
		}
	case "token":
		runTokenCmd(args[1:])
	case "export":
		out := flagValue(args[1:], "--out", "")
		if out == "" {
			fail(errors.New("缺少 --out FILE.json"))
		}
		a, err := newApp()
		if err != nil {
			fail(err)
		}
		defer a.Close()
		file, err := a.ExportFile()
		if err != nil {
			fail(err)
		}
		raw, _ := json.MarshalIndent(file, "", "  ")
		raw = append(raw, '\n')
		if err := os.WriteFile(out, raw, 0o600); err != nil {
			fail(err)
		}
		fmt.Printf("ok: exported %d prompts to %s\n", len(file.Prompts), out)
	case "get", "render":
		if len(args) < 2 {
			usage()
			os.Exit(2)
		}
		if err := runConsumerCmd(cmd, args[1:]); err != nil {
			fail(err)
		}
	case "help", "--help", "-h":
		usage()
	default:
		usage()
		os.Exit(2)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

func newApp() (*app.App, error) {
	cfg, err := app.LoadConfig()
	if err != nil {
		return nil, err
	}
	return app.New(cfg)
}

func flagValue(args []string, name, fallback string) string {
	for i := 0; i < len(args); i++ {
		if args[i] == name && i+1 < len(args) {
			return args[i+1]
		}
		if strings.HasPrefix(args[i], name+"=") {
			return strings.TrimPrefix(args[i], name+"=")
		}
	}
	return fallback
}

func readPasswordFromStdin() (string, error) {
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func serve() error {
	a, err := newApp()
	if err != nil {
		return err
	}
	defer a.Close()
	cfg := a.Config()
	closeLog, err := app.SetupLogging(cfg.LogFile)
	if err != nil {
		return err
	}
	defer closeLog()
	addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	srv := &http.Server{Addr: addr, Handler: a, ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// 定期清理过期登录会话/旧登录尝试与按策略过期的 AI 会话；启动时立即执行一次。
	a.RunMaintenance()
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.RunMaintenance()
			}
		}
	}()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	slog.Info("promptmanager listening",
		"addr", addr,
		"host", cfg.Host,
		"port", cfg.Port,
		"data_dir", cfg.DataDir,
		"log_file", cfg.LogFile,
		"version", app.Version,
		"schema_version", a.SchemaVersion(),
		"pid", os.Getpid(),
	)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func healthcheck() error {
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8767"
	}
	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("healthz returned %d", resp.StatusCode)
	}
	return nil
}

func runTokenCmd(args []string) {
	if len(args) == 0 {
		usage()
		os.Exit(2)
	}
	a, err := newApp()
	if err != nil {
		fail(err)
	}
	defer a.Close()
	switch args[0] {
	case "list":
		items, err := a.ListTokens()
		if err != nil {
			fail(err)
		}
		raw, _ := json.MarshalIndent(map[string]any{"items": items}, "", "  ")
		fmt.Println(string(raw))
	case "create":
		name := flagValue(args[1:], "--name", "")
		if name == "" {
			fail(errors.New("缺少 --name"))
		}
		scopeArg := flagValue(args[1:], "--scope", "")
		var scope *string
		if scopeArg != "" {
			if scopeArg != "read" && scopeArg != "write" {
				fail(errors.New("--scope 只能是 read 或 write"))
			}
			scope = &scopeArg
		}
		created, err := a.CreateToken(name, scope)
		if err != nil {
			fail(err)
		}
		fmt.Printf("id=%d name=%s scope=%s\n%s\n", created.ID, created.Name, created.Scope, created.Token)
	case "revoke":
		id, err := parseIntArg(args, 1)
		if err != nil {
			fail(err)
		}
		if err := a.RevokeToken(id); err != nil {
			fail(err)
		}
		fmt.Printf("ok: token %d revoked\n", id)
	case "reveal":
		id, err := parseIntArg(args, 1)
		if err != nil {
			fail(err)
		}
		token, err := a.RevealToken(id)
		if err != nil {
			fail(err)
		}
		fmt.Println(token)
	case "set-scope":
		if len(args) < 3 {
			fail(errors.New("用法：token set-scope <id> <read|write>"))
		}
		id, err := parseIntArg(args, 1)
		if err != nil {
			fail(err)
		}
		scope := args[2]
		if scope != "read" && scope != "write" {
			fail(errors.New("scope 只能是 read 或 write"))
		}
		if _, err := a.SetTokenScope(id, scope); err != nil {
			fail(err)
		}
		fmt.Printf("ok: token %d scope=%s\n", id, scope)
	default:
		usage()
		os.Exit(2)
	}
}

func parseIntArg(args []string, index int) (int64, error) {
	if len(args) <= index {
		return 0, errors.New("缺少 id")
	}
	id, err := strconv.ParseInt(args[index], 10, 64)
	if err != nil || id < 1 {
		return 0, errors.New("id 必须是正整数")
	}
	return id, nil
}

func runConsumerCmd(cmd string, args []string) error {
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil || id < 1 {
		return errors.New("id 必须是正整数")
	}
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("PM_API_URL")), "/")
	if base == "" {
		port := strings.TrimSpace(os.Getenv("PORT"))
		if port == "" {
			port = "8767"
		}
		base = "http://127.0.0.1:" + port
	}
	token := strings.TrimSpace(os.Getenv("PM_API_TOKEN"))
	method, path := http.MethodGet, fmt.Sprintf("/api/prompts/%d", id)
	var body io.Reader
	if cmd == "render" {
		method = http.MethodPost
		path = fmt.Sprintf("/api/prompts/%d/render", id)
		values := flagValue(args[1:], "--values", "{}")
		body = bytes.NewReader([]byte(fmt.Sprintf(`{"values":%s}`, values)))
	}
	req, err := http.NewRequest(method, base+path, body)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	fmt.Println(string(raw))
	return nil
}

package app

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const Version = "2.5.2-beta.1"

// Config is the runtime configuration (environment variable table preserved from the Node build).
type Config struct {
	Host               string
	Port               int
	DataDir            string
	SessionTTLHours    int
	LoginMaxFailures   int
	LoginWindowSeconds int
	CORSOrigins        []string
	TrustProxy         bool
	PublicOrigin       string
	SyncGitHubAPIBase  string
	LogFile            string
	Version            string
}

func envString(name string) string {
	return strings.TrimSpace(os.Getenv(name))
}

func envInt(name string, fallback, min, max int) (int, error) {
	raw := envString(name)
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < min || n > max {
		return 0, fmt.Errorf("配置错误：%s 必须是 %d..%d 的整数，实际为 %q", name, min, max, raw)
	}
	return n, nil
}

func LoadConfig() (Config, error) {
	cfg := Config{
		Host:              "0.0.0.0",
		Version:           Version,
		SyncGitHubAPIBase: "https://api.github.com",
	}
	if h := envString("HOST"); h != "" {
		cfg.Host = h
	}
	var err error
	if cfg.Port, err = envInt("PORT", 8767, 1, 65535); err != nil {
		return cfg, err
	}
	if cfg.SessionTTLHours, err = envInt("SESSION_TTL_HOURS", 720, 1, 876000); err != nil {
		return cfg, err
	}
	if cfg.LoginMaxFailures, err = envInt("LOGIN_MAX_FAILURES", 5, 1, 10000); err != nil {
		return cfg, err
	}
	if cfg.LoginWindowSeconds, err = envInt("LOGIN_WINDOW_SECONDS", 60, 1, 86400); err != nil {
		return cfg, err
	}
	cfg.DataDir = envString("DATA_DIR")
	if cfg.DataDir == "" {
		cfg.DataDir = "data"
	}
	abs, err := filepath.Abs(cfg.DataDir)
	if err == nil {
		cfg.DataDir = abs
	}
	cfg.LogFile = envString("LOG_FILE")
	if cfg.LogFile != "" {
		if abs, err := filepath.Abs(cfg.LogFile); err == nil {
			cfg.LogFile = abs
		}
	}
	cfg.PublicOrigin = envString("PUBLIC_ORIGIN")
	if cfg.PublicOrigin != "" {
		if !validPublicOrigin(cfg.PublicOrigin) {
			return cfg, fmt.Errorf("配置错误：PUBLIC_ORIGIN 只接受 https://host[:port] 形态（不带路径），实际 %q。公网 HTTPS 反代请填公开地址（cookie 会自动加 Secure 并下发 HSTS）；内网 HTTP 访问请把 PUBLIC_ORIGIN 留空。", cfg.PublicOrigin)
		}
	}
	cfg.TrustProxy = false
	if raw := strings.ToLower(envString("TRUST_PROXY")); raw != "" {
		switch raw {
		case "1", "true", "yes", "on":
			cfg.TrustProxy = true
		case "0", "false", "no", "off":
			cfg.TrustProxy = false
		default:
			return cfg, fmt.Errorf("配置错误：TRUST_PROXY 只接受 1/true/yes/on 或 0/false/no/off，实际 %q", raw)
		}
	}
	if raw := envString("CORS_ORIGINS"); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			origin := strings.TrimSpace(part)
			if origin == "" {
				continue
			}
			if strings.Contains(origin, "*") {
				return cfg, fmt.Errorf("配置错误：CORS_ORIGINS 不允许通配符 \"*\"（实际 %q）", origin)
			}
			if !validOrigin(origin) {
				return cfg, fmt.Errorf("配置错误：CORS_ORIGINS 里的 %q 不是合法的 origin（形如 https://host[:port]）", origin)
			}
			cfg.CORSOrigins = append(cfg.CORSOrigins, origin)
		}
	}
	if raw := strings.TrimRight(envString("SYNC_GITHUB_API_BASE"), "/"); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return cfg, fmt.Errorf("配置错误：SYNC_GITHUB_API_BASE 必须是 http(s):// 开头的地址，实际 %q", raw)
		}
		cfg.SyncGitHubAPIBase = raw
	}
	return cfg, nil
}

func validOrigin(value string) bool {
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	return u.Path == "" && u.RawQuery == "" && u.Fragment == ""
}

// validPublicOrigin mirrors FR-156: PUBLIC_ORIGIN only accepts https://host[:port].
// Cookie Secure/HSTS/config validation all share isHttpsOrigin.
func validPublicOrigin(value string) bool {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return false
	}
	return u.Path == "" && u.RawQuery == "" && u.Fragment == ""
}

func isHttpsOrigin(origin string) bool {
	return origin != "" && validPublicOrigin(origin)
}

func nowIso() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

func randomToken(bytes int) string {
	buf := make([]byte, bytes)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

func sha256Hex(value string) string {
	sum := sha256Sum([]byte(value))
	return hex.EncodeToString(sum[:])
}

// AppError carries an API error code, HTTP status, details and optional user-facing message.
type AppError struct {
	Status  int
	Code    string
	Details any
	Message string
}

func (e *AppError) Error() string { return e.Code }

func apiErr(status int, code, message string) *AppError {
	return &AppError{Status: status, Code: code, Message: message}
}

func invalidBody(details ...map[string]any) *AppError {
	if len(details) == 0 {
		details = []map[string]any{{"path": "body", "message": "请求体格式不正确"}}
	}
	return &AppError{Status: 400, Code: "invalid_body", Details: details}
}

func notFound() *AppError { return &AppError{Status: 404, Code: "not_found"} }

func conflict(code, message string) *AppError {
	return &AppError{Status: 409, Code: code, Message: message}
}

func asAppError(err error) *AppError {
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	return nil
}

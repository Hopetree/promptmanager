package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"promptmanager/internal/webdist"
)

type ctxKey string

const principalKey ctxKey = "principal"

func PrincipalFromContext(r *http.Request) *Principal {
	if p, ok := r.Context().Value(principalKey).(*Principal); ok {
		return p
	}
	return nil
}

func (a *App) setupHTTP() error {
	sub, err := fs.Sub(webdist.Files, "files")
	if err != nil {
		return err
	}
	a.webFS = sub
	a.flood = map[string][]time.Time{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"status": "ok", "version": a.cfg.Version})
	})
	mux.HandleFunc("POST /api/login", a.wrap(a.handleLogin))
	mux.HandleFunc("POST /api/logout", a.wrap(a.handleLogout))
	mux.HandleFunc("GET /api/me", a.wrap(func(w http.ResponseWriter, r *http.Request) error {
		writeJSON(w, map[string]any{"username": PrincipalFromContext(r).Username})
		return nil
	}))
	mux.HandleFunc("POST /api/password", a.wrap(a.handlePassword))

	mux.HandleFunc("GET /api/prompts", a.wrap(a.handleListPrompts))
	mux.HandleFunc("POST /api/prompts", a.wrap(a.handleCreatePrompt))
	mux.HandleFunc("PATCH /api/prompts/order", a.wrap(a.handleReorderPrompts))
	mux.HandleFunc("POST /api/prompts/bulk", a.wrap(a.handleBulkPrompts))
	mux.HandleFunc("GET /api/prompts/{id}", a.wrap(a.handleGetPrompt))
	mux.HandleFunc("PUT /api/prompts/{id}", a.wrap(a.handleUpdatePrompt))
	mux.HandleFunc("DELETE /api/prompts/{id}", a.wrap(a.handleDeletePrompt))
	mux.HandleFunc("GET /api/prompts/{id}/versions", a.wrap(a.handleListVersions))
	mux.HandleFunc("GET /api/prompts/{id}/diff", a.wrap(a.handleDiffVersions))
	mux.HandleFunc("GET /api/prompts/{id}/variables", a.wrap(a.handleVariables))
	mux.HandleFunc("POST /api/prompts/{id}/render", a.wrap(a.handleRenderPrompt))
	mux.HandleFunc("POST /api/prompts/{id}/versions/{n}/rollback", a.wrap(a.handleRollback))

	mux.HandleFunc("GET /api/folders", a.wrap(a.handleListFolders))
	mux.HandleFunc("POST /api/folders", a.wrap(a.handleCreateFolder))
	mux.HandleFunc("PATCH /api/folders/order", a.wrap(a.handleReorderFolders))
	mux.HandleFunc("PUT /api/folders/{id}", a.wrap(a.handleUpdateFolder))
	mux.HandleFunc("DELETE /api/folders/{id}", a.wrap(a.handleDeleteFolder))

	mux.HandleFunc("GET /api/tags", a.wrap(a.handleListTags))
	mux.HandleFunc("POST /api/tags", a.wrap(a.handleCreateTag))
	mux.HandleFunc("PUT /api/tags/{id}", a.wrap(a.handleRenameTag))
	mux.HandleFunc("DELETE /api/tags/{id}", a.wrap(a.handleDeleteTag))

	mux.HandleFunc("GET /api/export", a.wrap(a.handleExport))
	mux.HandleFunc("POST /api/import", a.wrap(a.handleImport))
	mux.HandleFunc("POST /api/render/markdown", a.wrap(a.handleRenderMarkdown))

	mux.HandleFunc("GET /api/tokens", a.wrap(a.handleListTokens))
	mux.HandleFunc("POST /api/tokens", a.wrap(a.handleCreateToken))
	mux.HandleFunc("PATCH /api/tokens/{id}", a.wrap(a.handlePatchToken))
	mux.HandleFunc("POST /api/tokens/{id}/reveal", a.wrap(a.handleRevealToken))
	mux.HandleFunc("DELETE /api/tokens/{id}", a.wrap(a.handleRevokeToken))
	mux.HandleFunc("DELETE /api/tokens/{id}/permanent", a.wrap(a.handleDeleteToken))

	mux.HandleFunc("GET /api/sync/config", a.wrap(a.handleGetSyncConfig))
	mux.HandleFunc("PUT /api/sync/config", a.wrap(a.handlePutSyncConfig))
	mux.HandleFunc("POST /api/sync/test", a.wrap(a.handleSyncTest))
	mux.HandleFunc("POST /api/sync/push", a.wrap(a.handleSyncPush))
	mux.HandleFunc("POST /api/sync/pull", a.wrap(a.handleSyncPull))

	mux.HandleFunc("GET /api/mcp/inventory", a.wrap(a.handleMCPInventory))

	mux.HandleFunc("GET /api/llm/config", a.wrap(a.handleGetLLMConfig))
	mux.HandleFunc("PUT /api/llm/config", a.wrap(a.handlePutLLMConfig))
	mux.HandleFunc("GET /api/llm/channels", a.wrap(a.handleListLLMChannels))
	mux.HandleFunc("POST /api/llm/channels", a.wrap(a.handleCreateLLMChannel))
	mux.HandleFunc("PUT /api/llm/channels/{id}", a.wrap(a.handleUpdateLLMChannel))
	mux.HandleFunc("DELETE /api/llm/channels/{id}", a.wrap(a.handleDeleteLLMChannel))
	mux.HandleFunc("POST /api/llm/channels/{id}/test", a.wrap(a.handleTestLLMChannel))
	mux.HandleFunc("GET /api/llm/models", a.wrap(a.handleListLLMModels))
	mux.HandleFunc("POST /api/llm/models", a.wrap(a.handleCreateLLMModel))
	mux.HandleFunc("PUT /api/llm/models/{id}", a.wrap(a.handleUpdateLLMModel))
	mux.HandleFunc("DELETE /api/llm/models/{id}", a.wrap(a.handleDeleteLLMModel))
	mux.HandleFunc("POST /api/llm/models/{id}/default", a.wrap(a.handleDefaultLLMModel))
	mux.HandleFunc("POST /api/llm/models/{id}/test", a.wrap(a.handleTestLLMModel))
	mux.HandleFunc("GET /api/llm/temperature-settings", a.wrap(func(w http.ResponseWriter, r *http.Request) error {
		writeJSON(w, a.llmTemperatureSettingsView())
		return nil
	}))
	mux.HandleFunc("PUT /api/llm/temperature-settings", a.wrap(func(w http.ResponseWriter, r *http.Request) error {
		body, err := decodeMapAny(r, 1024*1024)
		if err != nil {
			return err
		}
		view, err := a.saveLLMTemperatureSettings(body)
		if err != nil {
			return err
		}
		writeJSON(w, view)
		return nil
	}))
	mux.HandleFunc("GET /api/llm/assistant-settings", a.wrap(func(w http.ResponseWriter, r *http.Request) error {
		writeJSON(w, a.assistantSettingsView())
		return nil
	}))
	mux.HandleFunc("PUT /api/llm/assistant-settings", a.wrap(func(w http.ResponseWriter, r *http.Request) error {
		body, err := decodeMapAny(r, 1024*1024)
		if err != nil {
			return err
		}
		view, err := a.saveAssistantSettings(body)
		if err != nil {
			return err
		}
		writeJSON(w, view)
		return nil
	}))
	mux.HandleFunc("POST /api/llm/test", a.wrap(a.handleTestLLM))
	mux.HandleFunc("GET /api/llm/conversations", a.wrap(a.handleListConversations))
	mux.HandleFunc("POST /api/llm/conversations", a.wrap(a.handleCreateConversation))
	mux.HandleFunc("POST /api/llm/conversations/bulk-delete", a.wrap(a.handleBulkDeleteConversations))
	mux.HandleFunc("POST /api/llm/conversations/cleanup", a.wrap(a.handleCleanupConversations))
	mux.HandleFunc("GET /api/llm/conversations/{id}/messages", a.wrap(a.handleListMessages))
	mux.HandleFunc("DELETE /api/llm/conversations/{id}", a.wrap(a.handleDeleteConversation))
	mux.HandleFunc("POST /api/llm/chat", a.handleLLMChat)
	mux.HandleFunc("POST /api/llm/actions/{id}/approve", a.wrap(func(w http.ResponseWriter, r *http.Request) error {
		a.handleLLMAction(w, r, r.PathValue("id"), true)
		return nil
	}))
	mux.HandleFunc("POST /api/llm/actions/{id}/reject", a.wrap(func(w http.ResponseWriter, r *http.Request) error {
		a.handleLLMAction(w, r, r.PathValue("id"), false)
		return nil
	}))

	mux.HandleFunc("/", a.handleStatic)
	a.mux = mux
	return nil
}

func (a *App) wrap(fn func(http.ResponseWriter, *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := fn(w, r); err != nil {
			a.writeError(w, r, err)
		}
	}
}

func (a *App) writeError(w http.ResponseWriter, r *http.Request, err error) {
	appErr := asAppError(err)
	if appErr != nil {
		if appErr.Status >= 500 {
			attrs := []any{"method", r.Method, "path", r.URL.Path, "status", appErr.Status, "code", appErr.Code}
			if appErr.Message != "" {
				attrs = append(attrs, "error", appErr.Message)
			}
			slog.Error("handler error", attrs...)
		}
		body := map[string]any{"error": appErr.Code}
		if appErr.Details != nil {
			body["details"] = appErr.Details
		}
		if appErr.Message != "" {
			body["message"] = appErr.Message
		}
		writeJSONStatus(w, appErr.Status, body)
		return
	}
	var keyErr *TokenKeyUnavailableError
	if errors.As(err, &keyErr) {
		slog.Error("handler error", "method", r.Method, "path", r.URL.Path, "status", 500, "code", "token_enc_key_unavailable", "error", err)
		writeJSONStatus(w, 500, map[string]any{"error": "token_enc_key_unavailable", "message": "服务端加密密钥不可用：请确认 <DATA_DIR>/token-enc.key 可读写（或正确设置了 TOKEN_ENC_KEY）。"})
		return
	}
	slog.Error("handler error", "method", r.Method, "path", r.URL.Path, "status", 500, "code", "internal_error", "error", err)
	writeJSONStatus(w, 500, map[string]any{"error": "internal_error"})
}

func writeJSON(w http.ResponseWriter, value any) { writeJSONStatus(w, 200, value) }

func decodeObject(r *http.Request, limit int64) (map[string]json.RawMessage, error) {
	if limit <= 0 {
		limit = 2 * 1024 * 1024
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return nil, invalidBody()
	}
	if int64(len(raw)) > limit {
		return nil, &AppError{Status: 413, Code: "payload_too_large"}
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, invalidBody()
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return nil, invalidBody()
	}
	return obj, nil
}

func rawToString(raw map[string]json.RawMessage, key string, required bool) (string, error) {
	v, ok := raw[key]
	if !ok {
		if required {
			return "", invalidBody(map[string]any{"path": key, "message": "缺少必填字段"})
		}
		return "", nil
	}
	var s string
	if err := json.Unmarshal(v, &s); err != nil {
		return "", invalidBody(map[string]any{"path": key, "message": "必须是字符串"})
	}
	return s, nil
}

func rawToNullableID(raw map[string]json.RawMessage, key string) (bool, *int64, error) {
	v, ok := raw[key]
	if !ok {
		return false, nil, nil
	}
	if string(bytes.TrimSpace(v)) == "null" {
		return true, nil, nil
	}
	var id int64
	if err := json.Unmarshal(v, &id); err != nil || id < 1 {
		return true, nil, invalidBody(map[string]any{"path": key, "message": "必须是 >= 1 的整数或 null"})
	}
	return true, &id, nil
}

// ---- Server entry + middleware ----

func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rw := &statusResponseWriter{ResponseWriter: w}
	w = rw
	start := time.Now()
	a.logRequestStarted(r)
	defer a.logRequestFinished(r, rw, start)
	// Security headers on every response.
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'")
	if isHttpsOrigin(a.cfg.PublicOrigin) {
		h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
	}
	if strings.HasPrefix(strings.ToLower(r.URL.Path), "/api/") || strings.EqualFold(r.URL.Path, "/api") {
		h.Set("Cache-Control", "no-store")
	}
	if len(a.cfg.CORSOrigins) > 0 {
		origin := r.Header.Get("Origin")
		for _, allowed := range a.cfg.CORSOrigins {
			if origin == allowed {
				h.Set("Access-Control-Allow-Origin", origin)
				h.Set("Vary", "Origin")
				h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-PM-Channel")
				break
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	if r.URL.Path == "/mcp" {
		a.handleMCPHTTP(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/login" {
		principal, err := a.authenticate(r)
		if err != nil {
			a.writeError(w, r, err)
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), principalKey, principal))
	}
	a.mux.ServeHTTP(w, r)
}

func (a *App) authenticate(r *http.Request) (*Principal, error) {
	pathOnly := r.URL.Path
	plain := bearerPlaintext(r.Header.Get("Authorization"))
	if plain != "" {
		tokenID, _, scope, ok := a.resolveAPIToken(plain)
		if !ok {
			return nil, apiErr(401, "unauthorized", "")
		}
		if isSessionOnly(pathOnly) {
			return nil, apiErr(403, "session_required", "令牌管理与账号操作只允许浏览器会话（cookie）；请用界面操作，不要用 API 令牌。")
		}
		if !isResourceRead(r.Method, pathOnly) && scope != "write" {
			return nil, apiErr(403, "insufficient_scope", "该令牌是只读（read），只能检索 / 查看 / 渲染；修改资源需要读写（write）令牌。")
		}
		channel := "token"
		if strings.EqualFold(strings.TrimSpace(r.Header.Get("X-PM-Channel")), "mcp") {
			channel = "mcp"
		}
		return &Principal{Kind: "token", Username: "admin", Channel: channel, TokenID: &tokenID, Scope: scope}, nil
	}
	cookie, err := r.Cookie("pm_sid")
	if err != nil || cookie.Value == "" {
		return nil, apiErr(401, "unauthorized", "")
	}
	session := a.resolveSession(cookie.Value)
	if session == nil {
		return nil, apiErr(401, "unauthorized", "")
	}
	return &Principal{Kind: "session", Username: session.Username, Channel: "session", Scope: "write", SessionID: session.SessionID}, nil
}

func isSessionOnly(path string) bool {
	if path == "/api/password" || path == "/api/logout" {
		return true
	}
	for _, prefix := range []string{"/api/tokens", "/api/sync", "/api/llm", "/api/mcp"} {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

var readPostPatterns = []*regexp.Regexp{
	regexp.MustCompile(`^/api/prompts/\d+/render$`),
	regexp.MustCompile(`^/api/render/markdown$`),
}

func isResourceRead(method, path string) bool {
	if method == http.MethodPost {
		for _, re := range readPostPatterns {
			if re.MatchString(path) {
				return true
			}
		}
		return false
	}
	if method != http.MethodGet && method != http.MethodHead {
		return false
	}
	if path == "/api/me" {
		return true
	}
	for _, prefix := range []string{"/api/prompts", "/api/folders", "/api/tags", "/api/export"} {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

func (a *App) clientIP(r *http.Request) string {
	if a.cfg.TrustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			return strings.TrimSpace(parts[0])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (a *App) allowLoginFlood(ip string) bool {
	a.floodMu.Lock()
	defer a.floodMu.Unlock()
	cutoff := time.Now().Add(-60 * time.Second)
	list := a.flood[ip]
	filtered := list[:0]
	for _, t := range list {
		if t.After(cutoff) {
			filtered = append(filtered, t)
		}
	}
	if len(filtered) >= 30 {
		a.flood[ip] = filtered
		return false
	}
	a.flood[ip] = append(filtered, time.Now())
	return true
}

// ---- auth handlers ----

func (a *App) handleLogin(w http.ResponseWriter, r *http.Request) error {
	raw, err := decodeObject(r, 16*1024)
	if err != nil {
		return err
	}
	username, err := rawToString(raw, "username", true)
	if err != nil || username == "" {
		return invalidBody(map[string]any{"path": "username", "message": "用户名不能为空"})
	}
	password, err := rawToString(raw, "password", true)
	if err != nil || password == "" {
		return invalidBody(map[string]any{"path": "password", "message": "密码不能为空"})
	}
	ip := a.clientIP(r)
	if !a.allowLoginFlood(ip) {
		w.Header().Set("Retry-After", "60")
		return &AppError{Status: 429, Code: "rate_limited"}
	}
	outcome, err := a.attemptLogin(username, password, ip)
	if err != nil {
		return err
	}
	if outcome.Status == "rate_limited" {
		w.Header().Set("Retry-After", strconv.Itoa(outcome.RetryAfter))
		return &AppError{Status: 429, Code: "rate_limited"}
	}
	if outcome.Status == "invalid_credentials" {
		return &AppError{Status: 401, Code: "invalid_credentials"}
	}
	a.pruneExpiredSessions()
	token, expiresAt, err := a.createSession(outcome.UserID)
	if err != nil {
		return err
	}
	expires, _ := time.Parse(time.RFC3339Nano, expiresAt)
	cookie := &http.Cookie{
		Name: "pm_sid", Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Expires: expires, Secure: isHttpsOrigin(a.cfg.PublicOrigin),
	}
	if !expires.IsZero() {
		cookie.MaxAge = int(time.Until(expires).Seconds())
	}
	http.SetCookie(w, cookie)
	writeJSON(w, map[string]any{"ok": true, "username": outcome.Username})
	return nil
}

func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) error {
	p := PrincipalFromContext(r)
	if p == nil || p.Kind != "session" {
		return apiErr(401, "unauthorized", "")
	}
	if cookie, err := r.Cookie("pm_sid"); err == nil {
		a.deleteSession(cookie.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: "pm_sid", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *App) handlePassword(w http.ResponseWriter, r *http.Request) error {
	p := PrincipalFromContext(r)
	if p == nil || p.Kind != "session" {
		return apiErr(403, "session_required", "")
	}
	raw, err := decodeObject(r, 16*1024)
	if err != nil {
		return err
	}
	oldPassword, err := rawToString(raw, "old_password", true)
	if err != nil {
		return err
	}
	newPassword, err := rawToString(raw, "new_password", true)
	if err != nil {
		return err
	}
	appErr := a.changePassword(p.Username, oldPassword, newPassword, a.clientIP(r), p.SessionID)
	if appErr != nil {
		if appErr.Status == 429 {
			if retry, err := strconv.Atoi(appErr.Message); err == nil {
				w.Header().Set("Retry-After", appErr.Message)
				appErr.Message = ""
				_ = retry
			}
		}
		return appErr
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- prompts handlers ----

func (a *App) handleListPrompts(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	limit, err := parseBoundedInt(q.Get("limit"), 50, 1, 200, "limit")
	if err != nil {
		return err
	}
	offset, err := parseBoundedInt(q.Get("offset"), 0, 0, 1<<62, "offset")
	if err != nil {
		return err
	}
	params := ListParams{Q: q.Get("q"), Sort: q.Get("sort"), Limit: limit, Offset: offset}
	if f := q.Get("folder_id"); f != "" {
		id, err := strconv.ParseInt(f, 10, 64)
		if err != nil || id < 1 {
			return invalidBody(map[string]any{"path": "folder_id", "message": "folder_id 必须为正整数"})
		}
		params.FolderID = &id
	}
	if t := q.Get("tag"); t != "" {
		params.Tag = &t
	}
	if fav := q.Get("favorite"); fav != "" {
		if fav != "true" && fav != "false" {
			return invalidBody(map[string]any{"path": "favorite", "message": "favorite 只接受 true/false"})
		}
		b := fav == "true"
		params.Favorite = &b
	}
	if raw := q.Get("include"); raw != "" && raw != "folder_counts" {
		return invalidBody(map[string]any{"path": "include", "message": "include 只接受 folder_counts"})
	}
	if params.Sort != "recent_used" && params.Sort != "custom" {
		params.Sort = "updated"
	}
	result, err := a.listPrompts(params)
	if err != nil {
		return err
	}
	if q.Get("include") == "folder_counts" {
		counts, countErr := a.countPromptsByFolder()
		resp := map[string]any{
			"total": result.Total, "limit": result.Limit, "offset": result.Offset, "items": result.Items,
		}
		if countErr != nil {
			resp["folder_counts"] = nil
		} else {
			converted := map[string]int{}
			for id, n := range counts {
				converted[strconv.FormatInt(id, 10)] = n
			}
			resp["folder_counts"] = converted
		}
		// 侧栏需要「全库」口径的统计（不随搜索/筛选变化），与当前列表结果 total 区分开。
		var libraryTotal, libraryFavorites int
		if err := a.db.QueryRow(`SELECT COUNT(*) FROM prompts`).Scan(&libraryTotal); err != nil {
			return err
		}
		if err := a.db.QueryRow(`SELECT COUNT(*) FROM prompts WHERE favorite = 1`).Scan(&libraryFavorites); err != nil {
			return err
		}
		resp["library_counts"] = map[string]int{"prompts": libraryTotal, "favorites": libraryFavorites}
		writeJSON(w, resp)
		return nil
	}
	writeJSON(w, result)
	return nil
}

func (a *App) handleCreatePrompt(w http.ResponseWriter, r *http.Request) error {
	raw, err := decodeObject(r, 4*1024*1024)
	if err != nil {
		return err
	}
	in, err := parsePromptInput(raw)
	if err != nil {
		return err
	}
	p, err := a.createPrompt(in)
	if err != nil {
		return err
	}
	writeJSONStatus(w, http.StatusCreated, p)
	return nil
}

func (a *App) handleUpdatePrompt(w http.ResponseWriter, r *http.Request) error {
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		return err
	}
	raw, err := decodeObject(r, 4*1024*1024)
	if err != nil {
		return err
	}
	in, err := parsePromptInput(raw)
	if err != nil {
		return err
	}
	p, err := a.updatePrompt(id, in)
	if err != nil {
		return err
	}
	writeJSON(w, p)
	return nil
}

func (a *App) handleGetPrompt(w http.ResponseWriter, r *http.Request) error {
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		return err
	}
	p, err := a.getPrompt(id)
	if err != nil {
		return err
	}
	if p == nil {
		return notFound()
	}
	writeJSON(w, p)
	return nil
}

func (a *App) handleDeletePrompt(w http.ResponseWriter, r *http.Request) error {
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		return err
	}
	if err := a.deletePrompt(id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *App) handleReorderPrompts(w http.ResponseWriter, r *http.Request) error {
	raw, err := decodeObject(r, 1024*1024)
	if err != nil {
		return err
	}
	var ids []int64
	if err := json.Unmarshal(raw["ids"], &ids); err != nil {
		return invalidBody(map[string]any{"path": "ids", "message": "必须是整数数组"})
	}
	if err := a.reorderPrompts(ids); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *App) handleBulkPrompts(w http.ResponseWriter, r *http.Request) error {
	raw, err := decodeObject(r, 1024*1024)
	if err != nil {
		return err
	}
	action, err := rawToString(raw, "action", true)
	if err != nil {
		return err
	}
	var ids []int64
	if err := json.Unmarshal(raw["ids"], &ids); err != nil {
		return invalidBody(map[string]any{"path": "ids", "message": "必须是整数数组"})
	}
	folderSet, folderID, err := rawToNullableID(raw, "folder_id")
	if err != nil {
		return err
	}
	result, err := a.bulkPrompts(action, ids, folderSet, folderID)
	if err != nil {
		return err
	}
	writeJSON(w, result)
	return nil
}

func (a *App) handleListVersions(w http.ResponseWriter, r *http.Request) error {
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		return err
	}
	items, err := a.listVersions(id)
	if err != nil {
		return err
	}
	writeJSON(w, map[string]any{"items": items})
	return nil
}

func (a *App) handleDiffVersions(w http.ResponseWriter, r *http.Request) error {
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		return err
	}
	from, err := parseBoundedInt(r.URL.Query().Get("from"), 0, 1, 1<<31, "from")
	if err != nil || r.URL.Query().Get("from") == "" {
		return invalidBody(map[string]any{"path": "from", "message": "缺少 from 版本号"})
	}
	to, err := parseBoundedInt(r.URL.Query().Get("to"), 0, 1, 1<<31, "to")
	if err != nil || r.URL.Query().Get("to") == "" {
		return invalidBody(map[string]any{"path": "to", "message": "缺少 to 版本号"})
	}
	diff, err := a.diffVersions(id, from, to)
	if err != nil {
		return err
	}
	writeJSON(w, map[string]any{"diff": diff})
	return nil
}

func (a *App) handleVariables(w http.ResponseWriter, r *http.Request) error {
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		return err
	}
	p, err := a.getPrompt(id)
	if err != nil {
		return err
	}
	if p == nil {
		return notFound()
	}
	// user_prompt 是唯一会被复制执行/渲染的提示词。
	scan := scanVariables(p.UserPrompt)
	writeJSON(w, map[string]any{"variables": scan.Variables, "defaults": scan.Defaults})
	return nil
}

func (a *App) handleRenderPrompt(w http.ResponseWriter, r *http.Request) error {
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		return err
	}
	p, err := a.getPrompt(id)
	if err != nil {
		return err
	}
	if p == nil {
		return notFound()
	}
	raw, err := decodeObject(r, 1024*1024)
	if err != nil {
		return err
	}
	values := map[string]any{}
	if v, ok := raw["values"]; ok && string(bytes.TrimSpace(v)) != "null" {
		if err := json.Unmarshal(v, &values); err != nil {
			return invalidBody(map[string]any{"path": "values", "message": "必须是对象"})
		}
	}
	// 只渲染 user_prompt（唯一被复制给 agent 执行的内容）。
	scan := scanVariables(p.UserPrompt)
	user, missing := renderVariables(p.UserPrompt, values, scan.Defaults)
	writeJSON(w, map[string]any{"user_prompt": user, "missing": missing})
	return nil
}

func (a *App) handleRollback(w http.ResponseWriter, r *http.Request) error {
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		return err
	}
	n, err := parsePositiveID(r.PathValue("n"))
	if err != nil {
		return err
	}
	p, err := a.rollbackToVersion(id, int(n))
	if err != nil {
		return err
	}
	writeJSON(w, p)
	return nil
}

// ---- folders / tags handlers ----

func parseFolderInput(raw map[string]json.RawMessage) (FolderInput, error) {
	var in FolderInput
	for key, value := range raw {
		switch key {
		case "name":
			var name string
			if err := json.Unmarshal(value, &name); err != nil {
				return in, invalidBody(map[string]any{"path": "name", "message": "必须是字符串"})
			}
			in.NameSet = true
			in.Name = name
		case "parent_id":
			in.ParentIDSet = true
			if string(bytes.TrimSpace(value)) == "null" {
				in.ParentID = nil
			} else {
				var id int64
				if err := json.Unmarshal(value, &id); err != nil || id < 1 {
					return in, invalidBody(map[string]any{"path": "parent_id", "message": "必须是 >= 1 的整数或 null"})
				}
				in.ParentID = &id
			}
		case "sort_order":
			var n int
			if err := json.Unmarshal(value, &n); err != nil || n < 0 || n > 1000000 {
				return in, invalidBody(map[string]any{"path": "sort_order", "message": "必须是非负整数"})
			}
			in.SortOrderSet = true
			in.SortOrder = n
		default:
			return in, invalidBody(map[string]any{"path": key, "message": "不允许的字段"})
		}
	}
	return in, nil
}

func (a *App) handleListFolders(w http.ResponseWriter, r *http.Request) error {
	items, err := a.listFolders()
	if err != nil {
		return err
	}
	writeJSON(w, map[string]any{"items": items})
	return nil
}

func (a *App) handleCreateFolder(w http.ResponseWriter, r *http.Request) error {
	raw, err := decodeObject(r, 64*1024)
	if err != nil {
		return err
	}
	in, err := parseFolderInput(raw)
	if err != nil {
		return err
	}
	if !in.NameSet {
		return invalidBody(map[string]any{"path": "name", "message": "缺少 name"})
	}
	f, err := a.createFolder(in)
	if err != nil {
		return err
	}
	writeJSONStatus(w, http.StatusCreated, f)
	return nil
}

func (a *App) handleUpdateFolder(w http.ResponseWriter, r *http.Request) error {
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		return err
	}
	raw, err := decodeObject(r, 64*1024)
	if err != nil {
		return err
	}
	in, err := parseFolderInput(raw)
	if err != nil {
		return err
	}
	f, err := a.updateFolder(id, in)
	if err != nil {
		return err
	}
	writeJSON(w, f)
	return nil
}

func (a *App) handleDeleteFolder(w http.ResponseWriter, r *http.Request) error {
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		return err
	}
	if err := a.deleteFolder(id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *App) handleReorderFolders(w http.ResponseWriter, r *http.Request) error {
	raw, err := decodeObject(r, 1024*1024)
	if err != nil {
		return err
	}
	if _, ok := raw["parent_id"]; !ok {
		return invalidBody(map[string]any{"path": "parent_id", "message": "缺少 parent_id（可为 null）"})
	}
	_, parentID, err := rawToNullableID(raw, "parent_id")
	if err != nil {
		return err
	}
	var ids []int64
	if err := json.Unmarshal(raw["ids"], &ids); err != nil {
		return invalidBody(map[string]any{"path": "ids", "message": "必须是整数数组"})
	}
	if err := a.reorderFolders(parentID, ids); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *App) handleListTags(w http.ResponseWriter, r *http.Request) error {
	items, err := a.listTags()
	if err != nil {
		return err
	}
	writeJSON(w, map[string]any{"items": items})
	return nil
}

func (a *App) handleCreateTag(w http.ResponseWriter, r *http.Request) error {
	raw, err := decodeObject(r, 64*1024)
	if err != nil {
		return err
	}
	name, err := rawToString(raw, "name", true)
	if err != nil {
		return err
	}
	t, err := a.createTag(name)
	if err != nil {
		return err
	}
	writeJSONStatus(w, http.StatusCreated, t)
	return nil
}

func (a *App) handleRenameTag(w http.ResponseWriter, r *http.Request) error {
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		return err
	}
	raw, err := decodeObject(r, 64*1024)
	if err != nil {
		return err
	}
	name, err := rawToString(raw, "name", true)
	if err != nil {
		return err
	}
	t, err := a.renameTag(id, name)
	if err != nil {
		return err
	}
	writeJSON(w, t)
	return nil
}

func (a *App) handleDeleteTag(w http.ResponseWriter, r *http.Request) error {
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		return err
	}
	if err := a.deleteTag(id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- export/import/render ----

func (a *App) handleExport(w http.ResponseWriter, r *http.Request) error {
	file, err := a.buildExport()
	if err != nil {
		return err
	}
	writeJSON(w, file)
	return nil
}

func (a *App) handleImport(w http.ResponseWriter, r *http.Request) error {
	raw, err := decodeObject(r, 32*1024*1024)
	if err != nil {
		return err
	}
	mode, err := rawToString(raw, "mode", true)
	if err != nil {
		return err
	}
	dataRaw, ok := raw["data"]
	if !ok {
		return &AppError{Status: 400, Code: "invalid_import", Details: []map[string]any{{"path": "data", "message": "缺少 data"}}}
	}
	var data any
	decoder := json.NewDecoder(bytes.NewReader(dataRaw))
	decoder.UseNumber()
	if err := decoder.Decode(&data); err != nil {
		return &AppError{Status: 400, Code: "invalid_import", Details: []map[string]any{{"path": "data", "message": "不是合法 JSON"}}}
	}
	result, err := a.importData(mode, data)
	if err != nil {
		return err
	}
	writeJSON(w, result)
	return nil
}

func (a *App) handleRenderMarkdown(w http.ResponseWriter, r *http.Request) error {
	raw, err := decodeObject(r, 1024*1024)
	if err != nil {
		return err
	}
	md, err := rawToString(raw, "markdown", true)
	if err != nil {
		return err
	}
	if utf8.RuneCountInString(md) > 200_000 {
		return invalidBody(map[string]any{"path": "markdown", "message": "markdown 不能超过 200000 字符"})
	}
	writeJSON(w, map[string]any{"html": renderMarkdown(md)})
	return nil
}

// ---- token handlers ----

func (a *App) handleListTokens(w http.ResponseWriter, r *http.Request) error {
	items, err := a.listTokens()
	if err != nil {
		return err
	}
	writeJSON(w, map[string]any{"items": items})
	return nil
}

func (a *App) handleCreateToken(w http.ResponseWriter, r *http.Request) error {
	raw, err := decodeObject(r, 64*1024)
	if err != nil {
		return err
	}
	name, err := rawToString(raw, "name", true)
	if err != nil {
		return err
	}
	var scope *string
	if v, ok := raw["scope"]; ok {
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			return invalidBody(map[string]any{"path": "scope", "message": "scope 只能是 'read' 或 'write'"})
		}
		scope = &s
	}
	created, err := a.createToken(name, scope)
	if err != nil {
		return err
	}
	writeJSONStatus(w, http.StatusCreated, created)
	return nil
}

func (a *App) handlePatchToken(w http.ResponseWriter, r *http.Request) error {
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		return err
	}
	raw, err := decodeObject(r, 64*1024)
	if err != nil {
		return err
	}
	for key := range raw {
		if key != "scope" {
			return invalidBody(map[string]any{"path": key, "message": "该接口只接受 scope"})
		}
	}
	scope, err := rawToString(raw, "scope", true)
	if err != nil {
		return err
	}
	if scope != "read" && scope != "write" {
		return invalidBody(map[string]any{"path": "scope", "message": "scope 只能是 'read' 或 'write'"})
	}
	summary, err := a.setTokenScope(id, scope)
	if err != nil {
		return err
	}
	writeJSON(w, summary)
	return nil
}

func (a *App) handleRevealToken(w http.ResponseWriter, r *http.Request) error {
	p := PrincipalFromContext(r)
	if p == nil || p.Kind != "session" {
		return apiErr(403, "session_required", "查看 token 明文只允许浏览器会话（cookie）；不接受 Bearer，避免 token 互相窥视。")
	}
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		return err
	}
	token, err := a.revealToken(id)
	if err != nil {
		return err
	}
	writeJSON(w, map[string]any{"token": token})
	return nil
}

func (a *App) handleRevokeToken(w http.ResponseWriter, r *http.Request) error {
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		return err
	}
	if err := a.revokeToken(id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *App) handleDeleteToken(w http.ResponseWriter, r *http.Request) error {
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		return err
	}
	if err := a.deleteTokenPermanently(id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- sync handlers ----

func (a *App) handleGetSyncConfig(w http.ResponseWriter, r *http.Request) error {
	view, err := a.syncConfigView()
	if err != nil {
		return err
	}
	writeJSON(w, view)
	return nil
}

func (a *App) handlePutSyncConfig(w http.ResponseWriter, r *http.Request) error {
	body, err := decodeMapAny(r, 1024*1024)
	if err != nil {
		return err
	}
	fallback := defaultSyncInstance(a.cfg.PublicOrigin, r.Host)
	view, err := a.writeSyncConfig(body, fallback)
	if err != nil {
		return err
	}
	writeJSON(w, view)
	return nil
}

func decodeMapAny(r *http.Request, limit int64) (map[string]any, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, limit))
	if err != nil {
		return nil, invalidBody()
	}
	out := map[string]any{}
	if len(bytes.TrimSpace(raw)) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, invalidBody()
	}
	return out, nil
}

func (a *App) handleSyncTest(w http.ResponseWriter, r *http.Request) error {
	res, err := a.syncTest()
	if err != nil {
		return err
	}
	writeJSON(w, res)
	return nil
}

func (a *App) handleSyncPush(w http.ResponseWriter, r *http.Request) error {
	body, err := decodeMapAny(r, 64*1024)
	if err != nil {
		return err
	}
	dryRun, _ := body["dry_run"].(bool)
	res, err := a.syncPush(dryRun)
	if err != nil {
		return err
	}
	writeJSON(w, res)
	return nil
}

func (a *App) handleSyncPull(w http.ResponseWriter, r *http.Request) error {
	body, err := decodeMapAny(r, 64*1024)
	if err != nil {
		return err
	}
	mode := "merge"
	if v, ok := body["mode"].(string); ok && v != "" {
		mode = v
	}
	confirm, _ := body["confirm"].(bool)
	res, err := a.syncPull(mode, confirm)
	if err != nil {
		return err
	}
	writeJSON(w, res)
	return nil
}

// ---- MCP inventory ----

func (a *App) handleMCPInventory(w http.ResponseWriter, r *http.Request) error {
	tools := a.tools()
	items := make([]map[string]any, 0, len(tools))
	readCount, writeCount, destructive := 0, 0, 0
	for _, t := range tools {
		if t.Scope == "read" {
			readCount++
		} else {
			writeCount++
		}
		if t.Destructive {
			destructive++
		}
		items = append(items, map[string]any{
			"name": t.Name, "title": t.Title, "description": t.Description,
			"group": t.Group, "scope": t.Scope, "destructive": t.Destructive,
			"input_schema": t.InputSchema,
		})
	}
	origin := a.cfg.PublicOrigin
	if origin == "" {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		origin = scheme + "://" + r.Host
	}
	writeJSON(w, map[string]any{
		"endpoint": origin + "/mcp",
		"auth":     "Authorization: Bearer <API Token>（只读令牌只能调 read 工具；写入需 write 令牌）",
		"transports": []map[string]any{
			{"type": "streamable-http", "method": "POST", "url": origin + "/mcp", "stateless": true},
			{"type": "stdio", "command": "promptmanager mcp", "env": []string{"PM_API_URL", "PM_API_TOKEN"}},
		},
		"tools":  items,
		"counts": map[string]any{"total": len(tools), "read": readCount, "write": writeCount, "destructive": destructive},
	})
	return nil
}

// ---- LLM handlers ----

func (a *App) handleGetLLMConfig(w http.ResponseWriter, r *http.Request) error {
	view, err := a.llmConfigView()
	if err != nil {
		return err
	}
	writeJSON(w, view)
	return nil
}

func (a *App) handlePutLLMConfig(w http.ResponseWriter, r *http.Request) error {
	body, err := decodeMapAny(r, 1024*1024)
	if err != nil {
		return err
	}
	view, err := a.saveLLMConfig(body)
	if err != nil {
		return err
	}
	writeJSON(w, view)
	return nil
}

func (a *App) handleTestLLM(w http.ResponseWriter, r *http.Request) error {
	body, err := decodeMapAny(r, 1024*1024)
	if err != nil {
		return err
	}
	res, err := a.testLLM(body)
	if err != nil {
		return err
	}
	writeJSON(w, res)
	return nil
}

func parseLLMModelPathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, invalidBody(map[string]any{"path": "id", "message": "模型配置 id 必须为正整数"})
	}
	return id, nil
}

func (a *App) handleListLLMChannels(w http.ResponseWriter, r *http.Request) error {
	items, err := a.listLLMChannels()
	if err != nil {
		return err
	}
	writeJSON(w, map[string]any{"items": items})
	return nil
}

func (a *App) handleCreateLLMChannel(w http.ResponseWriter, r *http.Request) error {
	body, err := decodeMapAny(r, 1024*1024)
	if err != nil {
		return err
	}
	view, err := a.saveLLMChannel(body, nil)
	if err != nil {
		return err
	}
	writeJSONStatus(w, http.StatusCreated, view)
	return nil
}

func (a *App) handleUpdateLLMChannel(w http.ResponseWriter, r *http.Request) error {
	id, err := parseLLMModelPathID(r)
	if err != nil {
		return err
	}
	body, err := decodeMapAny(r, 1024*1024)
	if err != nil {
		return err
	}
	view, err := a.saveLLMChannel(body, &id)
	if err != nil {
		return err
	}
	writeJSON(w, view)
	return nil
}

func (a *App) handleDeleteLLMChannel(w http.ResponseWriter, r *http.Request) error {
	id, err := parseLLMModelPathID(r)
	if err != nil {
		return err
	}
	if err := a.deleteLLMChannel(id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *App) handleTestLLMChannel(w http.ResponseWriter, r *http.Request) error {
	id, err := parseLLMModelPathID(r)
	if err != nil {
		return err
	}
	body, err := decodeMapAny(r, 1024*1024)
	if err != nil {
		return err
	}
	body["channel_id"] = float64(id)
	res, err := a.testLLM(body)
	if err != nil {
		return err
	}
	writeJSON(w, res)
	return nil
}

func (a *App) handleListLLMModels(w http.ResponseWriter, r *http.Request) error {
	items, err := a.listLLMModels()
	if err != nil {
		return err
	}
	defaultID := any(nil)
	for _, item := range items {
		if item.IsDefault {
			defaultID = item.ID
			break
		}
	}
	writeJSON(w, map[string]any{"items": items, "default_id": defaultID})
	return nil
}

func (a *App) handleCreateLLMModel(w http.ResponseWriter, r *http.Request) error {
	body, err := decodeMapAny(r, 1024*1024)
	if err != nil {
		return err
	}
	view, err := a.saveLLMModel(body, nil)
	if err != nil {
		return err
	}
	writeJSONStatus(w, http.StatusCreated, view)
	return nil
}

func (a *App) handleUpdateLLMModel(w http.ResponseWriter, r *http.Request) error {
	id, err := parseLLMModelPathID(r)
	if err != nil {
		return err
	}
	body, err := decodeMapAny(r, 1024*1024)
	if err != nil {
		return err
	}
	view, err := a.saveLLMModel(body, &id)
	if err != nil {
		return err
	}
	writeJSON(w, view)
	return nil
}

func (a *App) handleDeleteLLMModel(w http.ResponseWriter, r *http.Request) error {
	id, err := parseLLMModelPathID(r)
	if err != nil {
		return err
	}
	if err := a.deleteLLMModel(id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *App) handleDefaultLLMModel(w http.ResponseWriter, r *http.Request) error {
	id, err := parseLLMModelPathID(r)
	if err != nil {
		return err
	}
	view, err := a.setDefaultLLMModel(id)
	if err != nil {
		return err
	}
	writeJSON(w, view)
	return nil
}

func (a *App) handleTestLLMModel(w http.ResponseWriter, r *http.Request) error {
	id, err := parseLLMModelPathID(r)
	if err != nil {
		return err
	}
	body, err := decodeMapAny(r, 1024*1024)
	if err != nil {
		return err
	}
	body["model_id"] = float64(id)
	res, err := a.testLLM(body)
	if err != nil {
		return err
	}
	writeJSON(w, res)
	return nil
}

func (a *App) handleListConversations(w http.ResponseWriter, r *http.Request) error {
	var promptFilter *int64
	if raw := r.URL.Query().Get("prompt_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id < 1 {
			return invalidBody(map[string]any{"path": "prompt_id", "message": "prompt_id 必须为正整数"})
		}
		promptFilter = &id
	}
	items, err := a.listLLMConversations(promptFilter)
	if err != nil {
		return err
	}
	writeJSON(w, map[string]any{"items": items})
	return nil
}

func (a *App) handleCreateConversation(w http.ResponseWriter, r *http.Request) error {
	body, err := decodeMapAny(r, 64*1024)
	if err != nil {
		return err
	}
	title, _ := body["title"].(string)
	var promptID *int64
	if raw, ok := body["prompt_id"]; ok && raw != nil {
		if n, ok := raw.(float64); ok && n == float64(int64(n)) && n >= 1 {
			id := int64(n)
			promptID = &id
		} else {
			return invalidBody(map[string]any{"path": "prompt_id", "message": "prompt_id 必须是 >= 1 的整数"})
		}
	}
	c, err := a.createLLMConversation(title, promptID)
	if err != nil {
		return err
	}
	writeJSONStatus(w, http.StatusCreated, c)
	return nil
}

func (a *App) handleListMessages(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	var one string
	err := a.db.QueryRow(`SELECT id FROM llm_conversations WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return notFound()
	}
	if err != nil {
		return err
	}
	items, err := a.loadLLMMessages(id)
	if err != nil {
		return err
	}
	if items == nil {
		items = []llmMessage{}
	}
	pending := []map[string]any{}
	prows, err := a.db.Query(`SELECT id, tool_name, arguments_json, tool_call_id, created_at FROM llm_pending_actions WHERE conversation_id = ? AND status = 'pending' ORDER BY created_at ASC`, id)
	if err == nil {
		defer prows.Close()
		for prows.Next() {
			var actionID, toolName, argsJSON, toolCallID, createdAt string
			if prows.Scan(&actionID, &toolName, &argsJSON, &toolCallID, &createdAt) == nil {
				toolTitle, toolDesc := toolName, ""
				if tool := a.findTool(toolName); tool != nil {
					toolTitle = tool.Title
					toolDesc = tool.Description
				}
				pending = append(pending, map[string]any{
					"action_id": actionID, "tool_name": toolName, "title": toolTitle,
					"description": toolDesc, "arguments": parseArgs(argsJSON),
					"tool_call_id": toolCallID, "created_at": createdAt,
				})
			}
		}
	}
	writeJSON(w, map[string]any{"items": items, "pending_actions": pending})
	return nil
}

func (a *App) handleDeleteConversation(w http.ResponseWriter, r *http.Request) error {
	if err := a.deleteLLMConversation(r.PathValue("id")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *App) handleBulkDeleteConversations(w http.ResponseWriter, r *http.Request) error {
	raw, err := decodeObject(r, 1024*1024)
	if err != nil {
		return err
	}
	var ids []string
	if err := json.Unmarshal(raw["ids"], &ids); err != nil {
		return invalidBody(map[string]any{"path": "ids", "message": "必须是字符串数组"})
	}
	deleted, err := a.bulkDeleteLLMConversations(ids)
	if err != nil {
		return err
	}
	writeJSON(w, map[string]any{"deleted": deleted})
	return nil
}

func (a *App) handleCleanupConversations(w http.ResponseWriter, r *http.Request) error {
	body, err := decodeMapAny(r, 64*1024)
	if err != nil {
		return err
	}
	var olderDays *int
	if v, ok := body["older_than_days"]; ok && v != nil {
		n, valid := settingInt(v)
		if !valid {
			return invalidBody(map[string]any{"path": "older_than_days", "message": "older_than_days 必须是 1..3650 的整数"})
		}
		olderDays = &n
	}
	emptyOnly, _ := body["empty_only"].(bool)
	deleted, err := a.cleanupLLMConversations(olderDays, emptyOnly)
	if err != nil {
		return err
	}
	writeJSON(w, map[string]any{"deleted": deleted})
	return nil
}

// ---- static assets ----

var mimeByExt = map[string]string{
	".html":  "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".json":  "application/json; charset=utf-8",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".ico":   "image/x-icon",
	".webp":  "image/webp",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".map":   "application/json",
}

func (a *App) serveEmbedded(w http.ResponseWriter, r *http.Request, name string) bool {
	data, err := fs.ReadFile(a.webFS, name)
	if err != nil {
		return false
	}
	ext := strings.ToLower(path.Ext(name))
	ct := mimeByExt[ext]
	if ct == "" {
		ct = mime.TypeByExtension(ext)
	}
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if name == "index.html" {
		w.Header().Set("Cache-Control", "no-cache")
	} else if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
	return true
}

func (a *App) handleStatic(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeJSONStatus(w, 404, map[string]any{"error": "not_found"})
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeJSONStatus(w, 404, map[string]any{"error": "not_found"})
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" || name == "." {
		name = "index.html"
	}
	if a.serveEmbedded(w, r, name) {
		return
	}
	if strings.HasPrefix(name, "assets/") || strings.HasPrefix(name, "assets") && path.Ext(name) != "" {
		writeJSONStatus(w, 404, map[string]any{"error": "not_found"})
		return
	}
	if !a.serveEmbedded(w, r, "index.html") {
		writeJSONStatus(w, 404, map[string]any{"error": "not_found"})
	}
}

var _ = fmt.Sprintf

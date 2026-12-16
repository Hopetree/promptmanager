package app

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

type Principal struct {
	Kind      string // "session" | "token"
	Username  string
	Channel   string // "session" | "token" | "mcp"
	TokenID   *int64
	Scope     string // "read" | "write"
	SessionID string
}

type SessionUser struct {
	SessionID string
	UserID    int64
	Username  string
	ExpiresAt string
}

type LoginOutcome struct {
	Status     string // ok / invalid_credentials / rate_limited
	UserID     int64
	Username   string
	RetryAfter int
}

func (a *App) pruneExpiredSessions() {
	_, _ = a.db.Exec(`DELETE FROM sessions WHERE expires_at <= ?`, nowIso())
}

func (a *App) createSession(userID int64) (string, string, error) {
	token := randomSessionToken()
	created := time.Now().UTC()
	expires := created.Add(time.Duration(a.cfg.SessionTTLHours) * time.Hour)
	if _, err := a.db.Exec(`INSERT INTO sessions (id, user_id, created_at, expires_at) VALUES (?, ?, ?, ?)`,
		sha256Hex(token), userID, created.UTC().Format("2006-01-02T15:04:05.000Z"), expires.Format("2006-01-02T15:04:05.000Z")); err != nil {
		return "", "", err
	}
	return token, expires.Format(time.RFC3339Nano), nil
}

func (a *App) resolveSession(token string) *SessionUser {
	if token == "" {
		return nil
	}
	id := sha256Hex(token)
	var u SessionUser
	err := a.db.QueryRow(`SELECT s.id, s.expires_at, u.id, u.username
		FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.id = ?`, id).
		Scan(&u.SessionID, &u.ExpiresAt, &u.UserID, &u.Username)
	if err != nil {
		return nil
	}
	expires, err := time.Parse(time.RFC3339Nano, u.ExpiresAt)
	if err == nil && !expires.After(time.Now()) {
		_, _ = a.db.Exec(`DELETE FROM sessions WHERE id = ?`, id)
		return nil
	}
	return &u
}

func (a *App) deleteSession(token string) {
	if token == "" {
		return
	}
	_, _ = a.db.Exec(`DELETE FROM sessions WHERE id = ?`, sha256Hex(token))
}

func (a *App) setUserPassword(username, password string) error {
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := nowIso()
	var id int64
	err = tx.QueryRow(`SELECT id FROM users WHERE username = ?`, username).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		res, err := tx.Exec(`INSERT INTO users (username, password_hash, created_at, updated_at) VALUES (?, ?, ?, ?)`, username, hash, now, now)
		if err != nil {
			return err
		}
		id, _ = res.LastInsertId()
	} else if err != nil {
		return err
	} else {
		if _, err := tx.Exec(`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, hash, now, id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM sessions WHERE user_id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (a *App) loginFailures(username, remoteAddr string) (int, string, error) {
	windowStart := time.Now().UTC().Add(-time.Duration(a.cfg.LoginWindowSeconds) * time.Second).Format("2006-01-02T15:04:05.000Z")
	var count int
	var oldest sql.NullString
	err := a.db.QueryRow(`SELECT COUNT(*), MIN(attempted_at) FROM login_attempts
		WHERE username = ? AND remote_addr = ? AND succeeded = 0 AND attempted_at >= ?`, username, remoteAddr, windowStart).Scan(&count, &oldest)
	if err != nil {
		return 0, "", err
	}
	return count, oldest.String, nil
}

func retryAfterSeconds(oldest string) int {
	t, err := time.Parse(time.RFC3339Nano, oldest)
	if err != nil {
		return 1
	}
	secs := int(t.Add(time.Duration(1) * time.Second).Sub(time.Now()).Seconds())
	// caller overrides using window below
	return secs
}

func (a *App) rateLimitRetry(oldest string) int {
	// oldest is the earliest failure in the rolling window; wait until it leaves the window.
	t, err := time.Parse(time.RFC3339Nano, oldest)
	if err != nil {
		// nowIso has milliseconds, Parse handles RFC3339Nano
		return 1
	}
	secs := int((t.Add(time.Duration(a.cfg.LoginWindowSeconds) * time.Second).Sub(time.Now())).Seconds()) + 1
	if secs < 1 {
		secs = 1
	}
	return secs
}

func (a *App) attemptLogin(username, password, remoteAddr string) (LoginOutcome, error) {
	now := nowIso()
	failures, oldest, err := a.loginFailures(username, remoteAddr)
	if err != nil {
		return LoginOutcome{}, err
	}
	if failures >= a.cfg.LoginMaxFailures {
		return LoginOutcome{Status: "rate_limited", RetryAfter: a.rateLimitRetry(oldest)}, nil
	}
	var userID int64
	var uname, hash string
	err = a.db.QueryRow(`SELECT id, username, password_hash FROM users WHERE username = ?`, username).Scan(&userID, &uname, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		_ = verifyPassword(timingEqualizerHash, password)
		_, _ = a.db.Exec(`INSERT INTO login_attempts (username, remote_addr, succeeded, attempted_at) VALUES (?, ?, 0, ?)`, username, remoteAddr, now)
		return LoginOutcome{Status: "invalid_credentials"}, nil
	}
	if err != nil {
		return LoginOutcome{}, err
	}
	if !verifyPassword(hash, password) {
		_, _ = a.db.Exec(`INSERT INTO login_attempts (username, remote_addr, succeeded, attempted_at) VALUES (?, ?, 0, ?)`, username, remoteAddr, now)
		return LoginOutcome{Status: "invalid_credentials"}, nil
	}
	tx, err := a.db.Begin()
	if err != nil {
		return LoginOutcome{}, err
	}
	defer func() { _ = tx.Rollback() }()
	_, _ = tx.Exec(`INSERT INTO login_attempts (username, remote_addr, succeeded, attempted_at) VALUES (?, ?, 1, ?)`, username, remoteAddr, now)
	_, _ = tx.Exec(`DELETE FROM login_attempts WHERE username = ? AND remote_addr = ? AND succeeded = 0`, username, remoteAddr)
	_ = tx.Commit()
	return LoginOutcome{Status: "ok", UserID: userID, Username: uname}, nil
}

func validateNewPassword(newPassword, oldPassword string) string {
	if utf8.RuneCountInString(newPassword) < 8 {
		return "新密码至少 8 个字符（按 Unicode 码点计），且不得与当前密码相同"
	}
	if newPassword == oldPassword {
		return "新密码不得与当前密码相同"
	}
	return ""
}

func (a *App) changePassword(username, oldPassword, newPassword, remoteAddr, keepSessionID string) *AppError {
	failures, oldest, err := a.loginFailures(username, remoteAddr)
	if err != nil {
		return apiErr(500, "internal_error", "")
	}
	if failures >= a.cfg.LoginMaxFailures {
		return &AppError{Status: 429, Code: "rate_limited", Message: fmt.Sprintf("%d", a.rateLimitRetry(oldest))}
	}
	var userID int64
	var hash string
	err = a.db.QueryRow(`SELECT id, password_hash FROM users WHERE username = ?`, username).Scan(&userID, &hash)
	if err != nil || !verifyPassword(hash, oldPassword) {
		_, _ = a.db.Exec(`INSERT INTO login_attempts (username, remote_addr, succeeded, attempted_at) VALUES (?, ?, 0, ?)`, username, remoteAddr, nowIso())
		return apiErr(400, "invalid_old_password", "")
	}
	if problem := validateNewPassword(newPassword, oldPassword); problem != "" {
		return &AppError{Status: 400, Code: "invalid_password", Message: problem}
	}
	newHash, err := hashPassword(newPassword)
	if err != nil {
		return apiErr(500, "internal_error", "")
	}
	tx, err := a.db.Begin()
	if err != nil {
		return apiErr(500, "internal_error", "")
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, newHash, nowIso(), userID); err != nil {
		return apiErr(500, "internal_error", "")
	}
	if keepSessionID != "" {
		_, _ = tx.Exec(`DELETE FROM sessions WHERE user_id = ? AND id != ?`, userID, keepSessionID)
	} else {
		_, _ = tx.Exec(`DELETE FROM sessions WHERE user_id = ?`, userID)
	}
	_, _ = tx.Exec(`DELETE FROM login_attempts WHERE username = ? AND remote_addr = ? AND succeeded = 0`, username, remoteAddr)
	_ = tx.Commit()
	return nil
}

// ---- API tokens ----

type TokenSummary struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	CreatedAt  string  `json:"created_at"`
	LastUsedAt *string `json:"last_used_at"`
	RevokedAt  *string `json:"revoked_at"`
	Revealable bool    `json:"revealable"`
	Scope      string  `json:"scope"`
}

type CreatedToken struct {
	TokenSummary
	Token string `json:"token"`
}

func normalizeScope(raw sql.NullString) string {
	if raw.Valid && (raw.String == "read" || raw.String == "write") {
		return raw.String
	}
	return "write"
}

func (a *App) listTokens() ([]TokenSummary, error) {
	rows, err := a.db.Query(`SELECT id, name, created_at, last_used_at, revoked_at, token_enc, scope FROM api_tokens ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []TokenSummary{}
	for rows.Next() {
		var t TokenSummary
		var last, revoked, enc sql.NullString
		var scope sql.NullString
		if err := rows.Scan(&t.ID, &t.Name, &t.CreatedAt, &last, &revoked, &enc, &scope); err != nil {
			return nil, err
		}
		t.LastUsedAt = nullStr(last)
		t.RevokedAt = nullStr(revoked)
		t.Revealable = enc.Valid
		t.Scope = normalizeScope(scope)
		items = append(items, t)
	}
	return items, nil
}

func (a *App) tokenSummaryByID(id int64) (TokenSummary, error) {
	var t TokenSummary
	var last, revoked, enc, scope sql.NullString
	err := a.db.QueryRow(`SELECT id, name, created_at, last_used_at, revoked_at, token_enc, scope FROM api_tokens WHERE id = ?`, id).
		Scan(&t.ID, &t.Name, &t.CreatedAt, &last, &revoked, &enc, &scope)
	if err != nil {
		return t, err
	}
	t.LastUsedAt = nullStr(last)
	t.RevokedAt = nullStr(revoked)
	t.Revealable = enc.Valid
	t.Scope = normalizeScope(scope)
	return t, nil
}

func (a *App) createToken(name string, scope *string) (CreatedToken, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return CreatedToken{}, invalidBody(map[string]any{"path": "name", "message": "token 名不能为空"})
	}
	if utf8.RuneCountInString(name) > 100 {
		return CreatedToken{}, invalidBody(map[string]any{"path": "name", "message": "token 名不能超过 100 字符"})
	}
	chosen := "read"
	if scope != nil {
		if *scope != "read" && *scope != "write" {
			return CreatedToken{}, invalidBody(map[string]any{"path": "scope", "message": "scope 只能是 'read' 或 'write'"})
		}
		chosen = *scope
	}
	token := "pm_" + randomToken(32)
	var enc sql.NullString
	if encrypted, err := a.encryptToken(token); err == nil {
		enc = sql.NullString{String: encrypted, Valid: true}
	} else {
		_, _ = fmt.Fprintf(os.Stderr, "warn: token 加密不可用，这条 token 之后无法查看（鉴权不受影响）\n")
	}
	now := nowIso()
	res, err := a.db.Exec(`INSERT INTO api_tokens (name, token_hash, token_enc, scope, created_at) VALUES (?, ?, ?, ?, ?)`,
		name, sha256Hex(token), enc, chosen, now)
	if err != nil {
		return CreatedToken{}, err
	}
	id, _ := res.LastInsertId()
	summary, err := a.tokenSummaryByID(id)
	if err != nil {
		return CreatedToken{}, err
	}
	return CreatedToken{TokenSummary: summary, Token: token}, nil
}

func (a *App) revokeToken(id int64) error {
	var revoked sql.NullString
	err := a.db.QueryRow(`SELECT revoked_at FROM api_tokens WHERE id = ?`, id).Scan(&revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return notFound()
	}
	if err != nil {
		return err
	}
	if revoked.Valid {
		return nil
	}
	_, err = a.db.Exec(`UPDATE api_tokens SET revoked_at = ? WHERE id = ?`, nowIso(), id)
	return err
}

func (a *App) setTokenScope(id int64, scope string) (TokenSummary, error) {
	var revoked sql.NullString
	err := a.db.QueryRow(`SELECT revoked_at FROM api_tokens WHERE id = ?`, id).Scan(&revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return TokenSummary{}, notFound()
	}
	if err != nil {
		return TokenSummary{}, err
	}
	if revoked.Valid {
		return TokenSummary{}, conflict("token_revoked", "该令牌已撤销，已撤销的令牌权限没有意义；要恢复请重建一个（撤销的行只保留历史记录）。")
	}
	if _, err := a.db.Exec(`UPDATE api_tokens SET scope = ? WHERE id = ?`, scope, id); err != nil {
		return TokenSummary{}, err
	}
	return a.tokenSummaryByID(id)
}

func (a *App) deleteTokenPermanently(id int64) error {
	var revoked sql.NullString
	err := a.db.QueryRow(`SELECT revoked_at FROM api_tokens WHERE id = ?`, id).Scan(&revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return notFound()
	}
	if err != nil {
		return err
	}
	if !revoked.Valid {
		return conflict("token_not_revoked", "")
	}
	_, err = a.db.Exec(`DELETE FROM api_tokens WHERE id = ?`, id)
	return err
}

func (a *App) revealToken(id int64) (string, error) {
	var enc sql.NullString
	err := a.db.QueryRow(`SELECT token_enc FROM api_tokens WHERE id = ?`, id).Scan(&enc)
	if errors.Is(err, sql.ErrNoRows) {
		return "", notFound()
	}
	if err != nil {
		return "", err
	}
	if !enc.Valid {
		return "", conflict("token_not_revealable", "")
	}
	return a.decryptToken(enc.String)
}

func (a *App) resolveAPIToken(plaintext string) (int64, string, string, bool) {
	if plaintext == "" {
		return 0, "", "", false
	}
	var id int64
	var name, scope string
	var revoked sql.NullString
	err := a.db.QueryRow(`SELECT id, name, scope, revoked_at FROM api_tokens WHERE token_hash = ?`, sha256Hex(plaintext)).
		Scan(&id, &name, &scope, &revoked)
	if err != nil || revoked.Valid {
		return 0, "", "", false
	}
	if scope != "read" && scope != "write" {
		scope = "write"
	}
	_, _ = a.db.Exec(`UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, nowIso(), id)
	return id, name, scope, true
}

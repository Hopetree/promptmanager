package app

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	syncDefaultBranch = "main"
	syncPathMarker    = "promptmanager/"
	maxSnapshotBytes  = 5 * 1024 * 1024
	preRestoreKeep    = 3
)

type SyncConfigView struct {
	Configured bool    `json:"configured"`
	Repo       *string `json:"repo"`
	Instance   *string `json:"instance"`
	Path       *string `json:"path"`
	Branch     *string `json:"branch"`
	TokenSet   bool    `json:"token_set"`
	TokenTail  *string `json:"token_tail"`
}

type SyncConfigRecord struct {
	Repo     string
	Instance string
	Path     string
	Branch   string
	TokenEnc string
}

type SyncTestResult struct {
	OK            bool    `json:"ok"`
	Stage         string  `json:"stage"`
	Message       string  `json:"message"`
	Repo          string  `json:"repo"`
	Path          string  `json:"path"`
	Branch        string  `json:"branch"`
	FileExists    *bool   `json:"file_exists"`
	FileSHA       *string `json:"file_sha"`
	CanPush       *bool   `json:"can_push"`
	DefaultBranch *string `json:"default_branch"`
}

type SyncPushResult struct {
	DryRun     bool    `json:"dry_run"`
	Repo       string  `json:"repo"`
	Path       string  `json:"path"`
	Branch     string  `json:"branch"`
	Prompts    int     `json:"prompts"`
	Folders    int     `json:"folders"`
	Tags       int     `json:"tags"`
	Bytes      int     `json:"bytes"`
	Exists     bool    `json:"exists"`
	Action     string  `json:"action"`
	CurrentSHA *string `json:"current_sha"`
	RemoteSHA  *string `json:"remote_sha"`
	CommitSHA  *string `json:"commit_sha"`
	Attempts   int     `json:"attempts"`
	ExportedAt string  `json:"exported_at"`
}

type SyncPullResult struct {
	Mode         string       `json:"mode"`
	Imported     ImportCounts `json:"imported"`
	RemoteSHA    string       `json:"remote_sha"`
	Snapshot     *string      `json:"snapshot"`
	SnapshotKept int          `json:"snapshot_kept"`
}

type syncGitHubFile struct {
	Content []byte
	SHA     string
}

type syncGitHubClient struct {
	base  string
	token string
	http  *http.Client
}

func syncErr(code, message string) *AppError {
	status := 400
	switch code {
	case "sync_network", "sync_upstream", "sync_rate_limited":
		status = 502
	case "sync_conflict":
		status = 409
	}
	return &AppError{Status: status, Code: code, Message: message}
}

func (c *syncGitHubClient) request(method, urlStr string, body any) (map[string]any, error) {
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, urlStr, reader)
	if err != nil {
		return nil, syncErr("sync_network", "连不上 GitHub：请求地址不可用。")
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "promptmanager-sync")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, syncErr("sync_network", "连不上 GitHub：请检查这台服务器的出网、代理与 DNS 设置后重试。")
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if resp.StatusCode >= 400 {
		lower := strings.ToLower(string(raw))
		switch resp.StatusCode {
		case 401:
			return nil, syncErr("sync_unauthorized", "GitHub 令牌无效或已过期（401）。请重新签发 fine-grained token（Contents: Read and write）。")
		case 403:
			if strings.Contains(lower, "rate limit") {
				return nil, syncErr("sync_rate_limited", "GitHub 限流了（403）。等几分钟再试。")
			}
			return nil, syncErr("sync_forbidden", "这个令牌没有该仓库的操作权限（403）。请确认勾选了该仓库且 Contents 为 Read and write。")
		case 404:
			return nil, syncErr("sync_not_found", "仓库或路径不存在、或令牌无权访问（404）。请核对仓库名与路径。")
		case 409:
			return nil, syncErr("sync_conflict", "云端文件被别人改动了（409 冲突）。请稍后重试。")
		case 422:
			return nil, syncErr("sync_rejected", "GitHub 拒绝了这次写入（422）：请检查分支是否存在、路径是否合法。")
		default:
			return nil, syncErr("sync_upstream", fmt.Sprintf("GitHub 暂时不可用（服务端返回 %d）。请稍后重试。", resp.StatusCode))
		}
	}
	out := map[string]any{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return out, nil
}

func (c *syncGitHubClient) getRepo(repo string) (defaultBranch *string, canPush *bool, err error) {
	jsonObj, err := c.request("GET", c.base+"/repos/"+repo, nil)
	if err != nil {
		return nil, nil, err
	}
	if v, ok := jsonObj["default_branch"].(string); ok {
		defaultBranch = &v
	}
	if perms, ok := jsonObj["permissions"].(map[string]any); ok {
		if v, ok := perms["push"].(bool); ok {
			canPush = &v
		}
	}
	return defaultBranch, canPush, nil
}

func (c *syncGitHubClient) getFile(repo, path, branch string) (*syncGitHubFile, error) {
	rawPath := strings.TrimLeft(path, "/")
	u := fmt.Sprintf("%s/repos/%s/contents/%s?ref=%s", c.base, repo, rawPath, url.QueryEscape(branch))
	jsonObj, err := c.request("GET", u, nil)
	if err != nil {
		if appErr := asAppError(err); appErr != nil && appErr.Code == "sync_not_found" {
			return nil, nil
		}
		return nil, err
	}
	content, _ := jsonObj["content"].(string)
	sha, _ := jsonObj["sha"].(string)
	if content == "" {
		return nil, syncErr("sync_upstream", "云端文件返回体里没有内容（可能是文件超过 1MB）。")
	}
	cleaned := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, content)
	decoded, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		return nil, syncErr("sync_upstream", "云端文件内容不是合法 base64。")
	}
	return &syncGitHubFile{Content: decoded, SHA: sha}, nil
}

func (c *syncGitHubClient) putFile(repo, path, branch string, content []byte, message string, sha string) (string, *string, int, error) {
	u := fmt.Sprintf("%s/repos/%s/contents/%s", c.base, repo, strings.TrimLeft(path, "/"))
	payload := map[string]any{
		"message": message,
		"content": base64.StdEncoding.EncodeToString(content),
		"branch":  branch,
	}
	if sha != "" {
		payload["sha"] = sha
	}
	for attempt := 1; attempt <= 2; attempt++ {
		jsonObj, err := c.request("PUT", u, payload)
		if err != nil {
			if appErr := asAppError(err); appErr != nil && appErr.Code == "sync_conflict" && attempt == 1 {
				latest, getErr := c.getFile(repo, path, branch)
				if getErr != nil || latest == nil {
					return "", nil, attempt, err
				}
				payload["sha"] = latest.SHA
				continue
			}
			return "", nil, attempt, err
		}
		shaOut := sha
		if contentObj, ok := jsonObj["content"].(map[string]any); ok {
			if v, ok := contentObj["sha"].(string); ok {
				shaOut = v
			}
		}
		var commitSHA *string
		if commitObj, ok := jsonObj["commit"].(map[string]any); ok {
			if v, ok := commitObj["sha"].(string); ok {
				commitSHA = &v
			}
		}
		return shaOut, commitSHA, attempt, nil
	}
	return "", nil, 2, syncErr("sync_conflict", "云端文件冲突重试后仍未成功。")
}

func (a *App) clientForSync(rec SyncConfigRecord) (*syncGitHubClient, error) {
	token, err := a.decryptToken(rec.TokenEnc)
	if err != nil {
		return nil, syncErr("token_enc_key_unavailable", "服务端加密密钥不可用：请确认 <DATA_DIR>/token-enc.key 可读写（或正确设置了 TOKEN_ENC_KEY），然后重试。")
	}
	return &syncGitHubClient{base: a.cfg.SyncGitHubAPIBase, token: token, http: newSyncHTTPClient()}, nil
}

// newSyncHTTPClient disables redirects and bounds time; request bodies are limited too.
// Following a redirect could leak the GitHub Authorization header to another host.
func newSyncHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (a *App) readSyncConfig() (*SyncConfigRecord, error) {
	var rec SyncConfigRecord
	err := a.db.QueryRow(`SELECT repo, instance, path, branch, token_enc FROM sync_config WHERE id = 1`).
		Scan(&rec.Repo, &rec.Instance, &rec.Path, &rec.Branch, &rec.TokenEnc)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (a *App) syncConfigView() (SyncConfigView, error) {
	rec, err := a.readSyncConfig()
	if err != nil {
		return SyncConfigView{}, err
	}
	if rec == nil {
		return SyncConfigView{Configured: false}, nil
	}
	repo, instance, path, branch := rec.Repo, rec.Instance, rec.Path, rec.Branch
	view := SyncConfigView{Configured: true, Repo: &repo, Instance: &instance, Path: &path, Branch: &branch, TokenSet: true}
	if plain, err := a.decryptToken(rec.TokenEnc); err == nil && len(plain) >= 4 {
		tail := plain[len(plain)-4:]
		view.TokenTail = &tail
	}
	return view, nil
}

var (
	syncRepoPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)^(?:https?://)?(?:www\.)?github\.com/([A-Za-z0-9._-]+)/([A-Za-z0-9._-]+?)(?:\.git)?/?$`),
		regexp.MustCompile(`(?i)^git@github\.com:([A-Za-z0-9._-]+)/([A-Za-z0-9._-]+?)(?:\.git)?$`),
		regexp.MustCompile(`(?i)^ssh://git@github\.com/([A-Za-z0-9._-]+)/([A-Za-z0-9._-]+?)(?:\.git)?$`),
		regexp.MustCompile(`^([A-Za-z0-9._-]+)/([A-Za-z0-9._-]+?)(?:\.git)?$`),
	}
	instancePattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	pathChars       = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
	branchPattern   = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
)

func normalizeSyncRepo(raw any) (string, error) {
	text := strings.TrimSpace(fmt.Sprint(raw))
	if raw == nil || text == "" || text == "<nil>" {
		return "", syncErr("invalid_sync_config", "仓库不能为空，请填 `owner/repo`（也支持直接粘贴仓库网页地址）。")
	}
	for _, re := range syncRepoPatterns {
		if m := re.FindStringSubmatch(text); m != nil {
			return m[1] + "/" + m[2], nil
		}
	}
	return "", syncErr("invalid_sync_config", "仓库格式不对：请填 `owner/repo`，或粘贴 GitHub 仓库的网页地址 / SSH 地址。")
}

func normalizeSyncInstance(raw any, fallback string) (string, error) {
	text := ""
	if raw != nil {
		text = strings.TrimSpace(fmt.Sprint(raw))
	}
	if text == "" {
		text = fallback
	}
	if text == "" {
		return "", syncErr("invalid_sync_config", "实例标识不能为空：它参与拼云端文件名，请填一个（如 `home-nas`）。")
	}
	if !instancePattern.MatchString(text) {
		return "", syncErr("invalid_sync_config", "实例标识只允许字母、数字、点、下划线和短横线（`[A-Za-z0-9._-]`），不能有空格或中文。")
	}
	if len(text) > 60 {
		return "", syncErr("invalid_sync_config", "实例标识太长（上限 60 字符）。")
	}
	return text, nil
}

func normalizeSyncPath(raw any, instance string) (string, error) {
	text := ""
	if raw != nil {
		text = strings.TrimSpace(fmt.Sprint(raw))
	}
	if text == "" {
		return "", syncErr("invalid_sync_config", "云端路径不能为空，形如 `promptmanager/<实例>.json`。")
	}
	if len(text) > 200 {
		return "", syncErr("invalid_sync_config", "云端路径太长（上限 200 字符）。")
	}
	cleaned := strings.TrimPrefix(text, "./")
	if strings.HasPrefix(cleaned, "/") {
		return "", syncErr("invalid_sync_config", "云端路径不要以 `/` 开头（这是仓库内相对路径）。")
	}
	if strings.Contains(cleaned, `\`) || !pathChars.MatchString(cleaned) {
		return "", syncErr("invalid_sync_config", "云端路径只允许字母、数字、点、下划线、短横线和 `/`。")
	}
	for _, seg := range strings.Split(cleaned, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", syncErr("invalid_sync_config", "云端路径不能出现空目录或 `..`。")
		}
	}
	if !strings.Contains(cleaned, syncPathMarker) {
		return "", syncErr("invalid_sync_config", fmt.Sprintf("云端路径必须放进 `%s` 目录里，例如 `%s%s.json`。", syncPathMarker, syncPathMarker, instance))
	}
	if cleaned != instance+".json" && !strings.HasSuffix(cleaned, "/"+instance+".json") {
		return "", syncErr("invalid_sync_config", fmt.Sprintf("云端路径必须以 `%s.json` 收尾（当前实例标识是 `%s`），否则多个实例会互相覆盖。", instance, instance))
	}
	return cleaned, nil
}

func defaultSyncInstance(publicOrigin, host string) string {
	pick := func(value string) string {
		if value == "" {
			return ""
		}
		if !strings.Contains(value, "://") {
			value = "http://" + value
		}
		u, err := url.Parse(value)
		if err != nil {
			return ""
		}
		return u.Hostname()
	}
	hostname := pick(publicOrigin)
	if hostname == "" {
		hostname = pick(host)
	}
	cleaned := regexp.MustCompile(`[^A-Za-z0-9._-]`).ReplaceAllString(hostname, "-")
	if cleaned == "" {
		return "promptmanager"
	}
	return cleaned
}

func (a *App) writeSyncConfig(body map[string]any, fallbackInstance string) (SyncConfigView, error) {
	existing, err := a.readSyncConfig()
	if err != nil {
		return SyncConfigView{}, err
	}
	repo, err := normalizeSyncRepo(body["repo"])
	if err != nil {
		return SyncConfigView{}, err
	}
	instance, err := normalizeSyncInstance(body["instance"], fallbackInstance)
	if err != nil {
		return SyncConfigView{}, err
	}
	pathValue, err := normalizeSyncPath(body["path"], instance)
	if err != nil {
		return SyncConfigView{}, err
	}
	branchRaw := ""
	if body["branch"] != nil {
		branchRaw = strings.TrimSpace(fmt.Sprint(body["branch"]))
	}
	if branchRaw != "" && !branchPattern.MatchString(branchRaw) {
		return SyncConfigView{}, syncErr("invalid_sync_config", "分支名只允许字母、数字、点、下划线、短横线和 `/`。")
	}
	branch := branchRaw
	if branch == "" {
		branch = syncDefaultBranch
	}
	tokenEnc := ""
	if rawToken, ok := body["token"].(string); ok && strings.TrimSpace(rawToken) != "" {
		encrypted, err := a.encryptToken(strings.TrimSpace(rawToken))
		if err != nil {
			return SyncConfigView{}, syncErr("token_enc_key_unavailable", "服务端加密密钥不可用：请确认 <DATA_DIR>/token-enc.key 可读写。")
		}
		tokenEnc = encrypted
	} else if existing != nil {
		tokenEnc = existing.TokenEnc
	} else {
		return SyncConfigView{}, syncErr("invalid_sync_config", "首次配置必须填 GitHub 令牌（保存后界面只显示「已设置」和尾 4 位，不再回显明文）。")
	}
	now := nowIso()
	_, err = a.db.Exec(`INSERT INTO sync_config (id, repo, instance, path, branch, token_enc, updated_at)
		VALUES (1, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET repo=excluded.repo, instance=excluded.instance, path=excluded.path,
		branch=excluded.branch, token_enc=excluded.token_enc, updated_at=excluded.updated_at`,
		repo, instance, pathValue, branch, tokenEnc, now)
	if err != nil {
		return SyncConfigView{}, err
	}
	return a.syncConfigView()
}

func (a *App) syncTest() (SyncTestResult, error) {
	rec, err := a.readSyncConfig()
	if err != nil {
		return SyncTestResult{}, err
	}
	if rec == nil {
		return SyncTestResult{}, syncErr("sync_not_configured", "还没有配置远程同步。请先填仓库、实例标识、云端路径与 GitHub 令牌，然后点「保存配置」。")
	}
	client, err := a.clientForSync(*rec)
	if err != nil {
		return SyncTestResult{}, err
	}
	out := SyncTestResult{Stage: "ok", Repo: rec.Repo, Path: rec.Path, Branch: rec.Branch}
	defaultBranch, canPush, err := client.getRepo(rec.Repo)
	if err != nil {
		appErr := asAppError(err)
		out.Stage = "upstream"
		if appErr != nil {
			out.Message = appErr.Message
			switch appErr.Code {
			case "sync_unauthorized":
				out.Stage = "unauthorized"
			case "sync_forbidden":
				out.Stage = "forbidden"
			case "sync_not_found":
				out.Stage = "not_found"
			case "sync_rate_limited":
				out.Stage = "rate_limited"
			case "sync_network":
				out.Stage = "network"
			}
		} else {
			out.Message = err.Error()
		}
		return out, nil
	}
	out.DefaultBranch = defaultBranch
	out.CanPush = canPush
	if canPush != nil && !*canPush {
		out.Stage = "forbidden"
		out.Message = fmt.Sprintf("令牌能读 `%s`，但没有写权限（permissions.push = false）。请把令牌的 Contents 权限改成 Read and write。", rec.Repo)
		return out, nil
	}
	file, err := client.getFile(rec.Repo, rec.Path, rec.Branch)
	if err != nil {
		appErr := asAppError(err)
		out.Stage = "upstream"
		if appErr != nil {
			out.Message = appErr.Message
			if appErr.Code == "sync_network" {
				out.Stage = "network"
			} else if appErr.Code == "sync_rate_limited" {
				out.Stage = "rate_limited"
			}
		}
		return out, nil
	}
	if file == nil {
		flag := false
		out.OK = true
		out.Stage = "no_file"
		out.FileExists = &flag
		out.Message = fmt.Sprintf("连接正常（仓库 `%s`、分支 `%s` 都可访问），但云端还没有 `%s`。第一次「立即上传」会新建它。", rec.Repo, rec.Branch, rec.Path)
		return out, nil
	}
	flag := true
	sha := file.SHA
	out.OK = true
	out.Stage = "ok"
	out.FileExists = &flag
	out.FileSHA = &sha
	out.Message = fmt.Sprintf("一切正常：云端已有 `%s`（%d 字节），上传会覆盖它。", rec.Path, len(file.Content))
	return out, nil
}

func (a *App) syncPush(dryRun bool) (SyncPushResult, error) {
	rec, err := a.readSyncConfig()
	if err != nil {
		return SyncPushResult{}, err
	}
	if rec == nil {
		return SyncPushResult{}, syncErr("sync_not_configured", "还没有配置远程同步。请先保存配置。")
	}
	file, err := a.buildExport()
	if err != nil {
		return SyncPushResult{}, err
	}
	raw, _ := json.MarshalIndent(file, "", "  ")
	text := append(raw, '\n')
	if len(text) > maxSnapshotBytes {
		return SyncPushResult{}, syncErr("snapshot_too_large", fmt.Sprintf("本地快照 %.1f MB，超过 5 MB 上限，已拒绝上传（不做截断、不做部分上传）。", float64(len(text))/1024/1024))
	}
	client, err := a.clientForSync(*rec)
	if err != nil {
		return SyncPushResult{}, err
	}
	current, err := client.getFile(rec.Repo, rec.Path, rec.Branch)
	if err != nil {
		return SyncPushResult{}, err
	}
	exists := current != nil
	out := SyncPushResult{
		DryRun: dryRun, Repo: rec.Repo, Path: rec.Path, Branch: rec.Branch,
		Prompts: len(file.Prompts), Folders: len(file.Folders), Tags: len(file.Tags),
		Bytes: len(text), Exists: exists, ExportedAt: file.ExportedAt,
	}
	if exists {
		out.Action = "overwrite"
		out.CurrentSHA = &current.SHA
		out.RemoteSHA = &current.SHA
	} else {
		out.Action = "create"
	}
	if dryRun {
		out.Attempts = 0
		return out, nil
	}
	sha := ""
	if current != nil {
		sha = current.SHA
	}
	message := fmt.Sprintf("sync(%s): 手动上传全量快照 %s", rec.Instance, nowIso())
	remoteSHA, commitSHA, attempts, err := client.putFile(rec.Repo, rec.Path, rec.Branch, text, message, sha)
	if err != nil {
		return SyncPushResult{}, err
	}
	out.RemoteSHA = &remoteSHA
	out.CommitSHA = commitSHA
	out.Attempts = attempts
	return out, nil
}

func (a *App) writePreRestoreSnapshot() (string, error) {
	file, err := a.buildExport()
	if err != nil {
		return "", err
	}
	raw, _ := json.MarshalIndent(file, "", "  ")
	raw = append(raw, '\n')
	if err := os.MkdirAll(a.cfg.DataDir, 0o755); err != nil {
		return "", err
	}
	ts := strings.NewReplacer(":", "-", ".", "-").Replace(nowIso())
	name := fmt.Sprintf("pre-restore-%s.json", ts)
	if err := os.WriteFile(filepath.Join(a.cfg.DataDir, name), raw, 0o600); err != nil {
		return "", err
	}
	entries, _ := os.ReadDir(a.cfg.DataDir)
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasPrefix(entry.Name(), "pre-restore-") && strings.HasSuffix(entry.Name(), ".json") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	if len(names) > preRestoreKeep {
		for _, stale := range names[:len(names)-preRestoreKeep] {
			_ = os.Remove(filepath.Join(a.cfg.DataDir, stale))
		}
	}
	return name, nil
}

func (a *App) syncPull(mode string, confirm bool) (SyncPullResult, error) {
	rec, err := a.readSyncConfig()
	if err != nil {
		return SyncPullResult{}, err
	}
	if rec == nil {
		return SyncPullResult{}, syncErr("sync_not_configured", "还没有配置远程同步。请先保存配置。")
	}
	if mode != "merge" && mode != "replace" {
		return SyncPullResult{}, syncErr("invalid_sync_mode", "恢复模式只支持 `merge`（缺省，只新增/更新）或 `replace`（清空重建）。")
	}
	client, err := a.clientForSync(*rec)
	if err != nil {
		return SyncPullResult{}, err
	}
	remote, err := client.getFile(rec.Repo, rec.Path, rec.Branch)
	if err != nil {
		return SyncPullResult{}, err
	}
	if remote == nil {
		return SyncPullResult{}, syncErr("sync_no_remote_file", fmt.Sprintf("云端还没有 `%s`。请先在上游实例点「立即上传」，或核对分支 `%s` 与路径。", rec.Path, rec.Branch))
	}
	if mode == "replace" && !confirm {
		return SyncPullResult{}, syncErr("confirm_required", "用 replace 恢复会清空本地全部内容表，必须显式二次确认（confirm: true）才会执行。")
	}
	var data any
	if err := json.Unmarshal(remote.Content, &data); err != nil {
		return SyncPullResult{}, syncErr("invalid_import", "云端文件不是合法 JSON，无法作为快照恢复。")
	}
	var snapshot *string
	if mode == "replace" {
		name, err := a.writePreRestoreSnapshot()
		if err != nil {
			return SyncPullResult{}, err
		}
		snapshot = &name
	}
	imported, err := a.importData(mode, data)
	if err != nil {
		return SyncPullResult{}, err
	}
	return SyncPullResult{Mode: mode, Imported: imported.Imported, RemoteSHA: remote.SHA, Snapshot: snapshot, SnapshotKept: preRestoreKeep}, nil
}

package app

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type llmConfigRecord struct {
	BaseURL     string
	Model       string
	APIKeyEnc   string
	Temperature float64
}

type LLMConfigView struct {
	Configured  bool    `json:"configured"`
	BaseURL     string  `json:"base_url"`
	Model       string  `json:"model"`
	APIKeySet   bool    `json:"api_key_set"`
	APIKeyTail  *string `json:"api_key_tail"`
	Temperature float64 `json:"temperature"`
}

type llmToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type llmMessage struct {
	ID         int64         `json:"id,omitempty"`
	Role       string        `json:"role"`
	Content    string        `json:"content"`
	ToolCalls  []llmToolCall `json:"tool_calls,omitempty"`
	ToolCallID string        `json:"tool_call_id,omitempty"`
	Name       string        `json:"name,omitempty"`
	CreatedAt  string        `json:"created_at,omitempty"`
}

type llmConversation struct {
	ID           string  `json:"id"`
	Title        string  `json:"title"`
	CreatedAt    string  `json:"created_at"`
	UpdatedAt    string  `json:"updated_at"`
	PromptID     *int64  `json:"prompt_id"`
	PromptTitle  *string `json:"prompt_title,omitempty"`
	MessageCount int     `json:"message_count"`
}

type llmPendingAction struct {
	ID           string
	Conversation string
	ToolName     string
	Arguments    string
	ToolCallID   string
	Status       string
}

func (a *App) getLLMConfig() (*llmConfigRecord, error) {
	var rec llmConfigRecord
	err := a.db.QueryRow(`SELECT base_url, model, api_key_enc, temperature FROM llm_config WHERE id = 1`).
		Scan(&rec.BaseURL, &rec.Model, &rec.APIKeyEnc, &rec.Temperature)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func normalizeLLMBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", invalidBody(map[string]any{"path": "base_url", "message": "Base URL 不能为空"})
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", invalidBody(map[string]any{"path": "base_url", "message": "Base URL 必须是 http(s):// 开头的地址"})
	}
	return strings.TrimRight(raw, "/"), nil
}

func (a *App) llmConfigView() (LLMConfigView, error) {
	rec, err := a.getLLMConfig()
	if err != nil {
		return LLMConfigView{}, err
	}
	if rec == nil {
		return LLMConfigView{Configured: false}, nil
	}
	view := LLMConfigView{Configured: true, BaseURL: rec.BaseURL, Model: rec.Model, APIKeySet: rec.APIKeyEnc != "", Temperature: rec.Temperature}
	if plain, err := a.decryptToken(rec.APIKeyEnc); err == nil && len(plain) >= 4 {
		tail := plain[len(plain)-4:]
		view.APIKeyTail = &tail
	}
	return view, nil
}

func (a *App) saveLLMConfig(body map[string]any) (LLMConfigView, error) {
	existing, err := a.getLLMConfig()
	if err != nil {
		return LLMConfigView{}, err
	}
	base := ""
	if existing != nil {
		base = existing.BaseURL
	}
	if v, ok := body["base_url"].(string); ok {
		base = v
	}
	base, err = normalizeLLMBaseURL(base)
	if err != nil {
		return LLMConfigView{}, err
	}
	model := ""
	if existing != nil {
		model = existing.Model
	}
	if v, ok := body["model"].(string); ok {
		model = strings.TrimSpace(v)
	}
	if model == "" {
		return LLMConfigView{}, invalidBody(map[string]any{"path": "model", "message": "模型名不能为空"})
	}
	temp := 0.2
	if existing != nil {
		temp = existing.Temperature
	}
	if v, ok := body["temperature"].(float64); ok {
		if v < 0 || v > 2 {
			return LLMConfigView{}, invalidBody(map[string]any{"path": "temperature", "message": "temperature 必须在 0 到 2 之间"})
		}
		temp = v
	}
	keyEnc := ""
	if existing != nil {
		keyEnc = existing.APIKeyEnc
	}
	if rawKey, ok := body["api_key"].(string); ok && strings.TrimSpace(rawKey) != "" {
		enc, err := a.encryptToken(strings.TrimSpace(rawKey))
		if err != nil {
			return LLMConfigView{}, apiErr(500, "token_enc_key_unavailable", "服务端加密密钥不可用：请确认 <DATA_DIR>/token-enc.key 可读写。")
		}
		keyEnc = enc
	}
	if keyEnc == "" {
		return LLMConfigView{}, invalidBody(map[string]any{"path": "api_key", "message": "首次配置必须填写 API Key"})
	}
	_, err = a.db.Exec(`INSERT INTO llm_config (id, base_url, model, api_key_enc, temperature, updated_at)
		VALUES (1, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET base_url=excluded.base_url, model=excluded.model,
		api_key_enc=excluded.api_key_enc, temperature=excluded.temperature, updated_at=excluded.updated_at`,
		base, model, keyEnc, temp, nowIso())
	if err != nil {
		return LLMConfigView{}, err
	}
	return a.llmConfigView()
}

func llmEndpoint(base string) string {
	if strings.HasSuffix(base, "/chat/completions") {
		return base
	}
	return strings.TrimRight(base, "/") + "/chat/completions"
}

func llmHTTPError(status int, body string) string {
	lower := strings.ToLower(body)
	switch status {
	case 401:
		return "API Key 无效或已过期（401），请检查模型配置。"
	case 403:
		return "模型服务拒绝访问（403），请检查 API Key 权限或模型是否可用。"
	case 404:
		return "模型服务返回 404：请检查 Base URL 是否正确（通常以 /v1 结尾）以及模型名是否可用。"
	case 429:
		if strings.Contains(lower, "quota") {
			return "模型服务返回 429（额度不足或限流），请稍后再试。"
		}
		return "模型服务限流了（429），请稍后再试。"
	}
	msg := strings.TrimSpace(body)
	if len(msg) > 300 {
		msg = msg[:300]
	}
	if msg != "" {
		return fmt.Sprintf("模型服务返回 %d：%s", status, msg)
	}
	return fmt.Sprintf("模型服务返回 %d", status)
}

const defaultAssistantSystemPrompt = `你是 PromptManager 的 AI 管理助手。你可以通过工具读取与管理提示词、文件夹、标签、版本和统计。先读取当前状态拿到准确 id，再执行修改；回答简洁、使用中文。字段语义非常重要：用户提示词 user_prompt 是唯一会被复制给 agent 执行的提示词，必须完整、自包含，包含角色、任务、约束、输出格式与 {{变量}} 占位（变量名与正文一致），绝不能写「按系统提示」「按 system_prompt」之类依赖其它字段的话；创建提示词时必须把所有实际执行要求都写进 user_prompt。系统不保存独立的「优化说明」字段；所有优化要求只以用户在本次对话里说的内容为准，并且每次修改都必须保证 user_prompt 自身完整自包含。notes 写用途、使用方法与示例。每次调用 prompt_create 或 prompt_update 都必须通过 change_note 用一句简短中文（不超过 30 字）说明本次创建/修改主要做了什么，便于版本历史追溯。用户指定文件夹或标签时复用已有项或先创建再关联；完成后可用 prompt_render 验证 user_prompt 的变量；变量语法必须准确掌握：普通变量写作 {{变量名}}；带默认值写作 {{变量名 | default(默认值)}}（只支持 default 过滤器，竖线也可转义写成 \|；变量名 1–64 位 Unicode 字母/数字/下划线/连字符；默认值是字面文本，内部不再解析占位符；两端成对引号会剥掉并保留引号内空白，同时把字面 \n 转为真实换行，如 default("第一行\n第二行")；default() 是空串；{{x | upper}}、{{x | default}} 等未识别写法不是变量、按字面输出）。渲染时用户提供值（包括空串）优先，未提供或非字符串才回落默认值，否则原样保留；prompt_get 返回的 variables/defaults 与 prompt_render 的 missing 都遵循这套语法；创建或修改提示词时正确使用并保留变量与默认值写法，除非用户明确要求才增删默认值。不要重复调用完全相同的查询工具。破坏性操作会由系统弹出确认，尚未得到工具结果前不要声称操作已完成。`

const defaultBoundPromptTemplate = `当前对话明确绑定到提示词 id={{prompt_id}}「{{prompt_title}}」。用户的要求默认针对这条提示词，且当前对话里用户最新提出的要求优先级最高：执行修改前先调用 prompt_get 读取它的最新内容，修改时调用 prompt_update 并传 id={{prompt_id}} 与简短的 change_note（不超过 30 字说明本次改了什么），只修改需要改动的字段并保留其它内容；除非用户明确要求新建，否则不要另建一条。修改时务必保证 user_prompt 自包含完整（角色/任务/约束/输出格式/变量都在 user_prompt 内，不引用其它字段）；如果旧 user_prompt 里写了「按系统提示」之类依赖其它字段的话，请把这些执行要求合并进 user_prompt。变量语法同样要严格保留：普通变量 {{变量名}} 或带默认值 {{变量名 | default(默认值)}}（只支持 default 过滤器，可加引号保留空白并支持字面 \n 表示换行，竖线可写 \|；不要改成其它过滤器，也不要把默认值展开成固定文本，除非用户明确要求）；修改前可参考 prompt_get 返回的 defaults。一切以用户本次对话要求为准。`

const (
	defaultConversationRetentionDays  = 90
	defaultMaxMessagesPerConversation = 200
)

type assistantSettings struct {
	SystemPrompt               string
	BoundPromptTemplate        string
	ConversationRetentionDays  int
	MaxMessagesPerConversation int
	UpdatedAt                  string
}

type AssistantSettingsView struct {
	SystemPrompt                      string `json:"system_prompt"`
	BoundPromptTemplate               string `json:"bound_prompt_template"`
	DefaultSystemPrompt               string `json:"default_system_prompt"`
	DefaultBoundPromptTemplate        string `json:"default_bound_prompt_template"`
	ConversationRetentionDays         int    `json:"conversation_retention_days"`
	MaxMessagesPerConversation        int    `json:"max_messages_per_conversation"`
	DefaultConversationRetentionDays  int    `json:"default_conversation_retention_days"`
	DefaultMaxMessagesPerConversation int    `json:"default_max_messages_per_conversation"`
	UpdatedAt                         string `json:"updated_at"`
}

func (a *App) getAssistantSettings() assistantSettings {
	settings := assistantSettings{
		SystemPrompt:               defaultAssistantSystemPrompt,
		BoundPromptTemplate:        defaultBoundPromptTemplate,
		ConversationRetentionDays:  defaultConversationRetentionDays,
		MaxMessagesPerConversation: defaultMaxMessagesPerConversation,
	}
	var prompt, bound, updated string
	var retention, maxMessages int
	if err := a.db.QueryRow(`SELECT system_prompt, bound_prompt_template, conversation_retention_days, max_messages_per_conversation, updated_at FROM ai_assistant_settings WHERE id = 1`).
		Scan(&prompt, &bound, &retention, &maxMessages, &updated); err == nil {
		if strings.TrimSpace(prompt) != "" {
			settings.SystemPrompt = prompt
		}
		settings.BoundPromptTemplate = bound
		if retention >= 0 {
			settings.ConversationRetentionDays = retention
		}
		if maxMessages >= 0 {
			settings.MaxMessagesPerConversation = maxMessages
		}
		settings.UpdatedAt = updated
	}
	return settings
}

func (a *App) assistantSettingsView() AssistantSettingsView {
	s := a.getAssistantSettings()
	return AssistantSettingsView{
		SystemPrompt: s.SystemPrompt, BoundPromptTemplate: s.BoundPromptTemplate,
		DefaultSystemPrompt: defaultAssistantSystemPrompt, DefaultBoundPromptTemplate: defaultBoundPromptTemplate,
		ConversationRetentionDays: s.ConversationRetentionDays, MaxMessagesPerConversation: s.MaxMessagesPerConversation,
		DefaultConversationRetentionDays:  defaultConversationRetentionDays,
		DefaultMaxMessagesPerConversation: defaultMaxMessagesPerConversation,
		UpdatedAt:                         s.UpdatedAt,
	}
}

func settingInt(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		if n != float64(int(n)) {
			return 0, false
		}
		return int(n), true
	case int:
		return n, true
	case json.Number:
		i, err := n.Int64()
		if err != nil {
			return 0, false
		}
		return int(i), true
	default:
		return 0, false
	}
}

func (a *App) saveAssistantSettings(body map[string]any) (AssistantSettingsView, error) {
	cur := a.getAssistantSettings()
	systemPrompt := cur.SystemPrompt
	boundTemplate := cur.BoundPromptTemplate
	retentionDays := cur.ConversationRetentionDays
	maxMessages := cur.MaxMessagesPerConversation
	if v, ok := body["conversation_retention_days"]; ok {
		n, valid := settingInt(v)
		if !valid || n < 0 || n > 3650 {
			return AssistantSettingsView{}, invalidBody(map[string]any{"path": "conversation_retention_days", "message": "会话保留天数必须是 0..3650 的整数（0 = 不自动清理）"})
		}
		retentionDays = n
	}
	if v, ok := body["max_messages_per_conversation"]; ok {
		n, valid := settingInt(v)
		if !valid || n < 0 || n > 2000 {
			return AssistantSettingsView{}, invalidBody(map[string]any{"path": "max_messages_per_conversation", "message": "单会话最大消息数必须是 0..2000 的整数（0 = 不限制）"})
		}
		maxMessages = n
	}
	if v, ok := body["system_prompt"]; ok {
		s, ok := v.(string)
		if !ok {
			return AssistantSettingsView{}, invalidBody(map[string]any{"path": "system_prompt", "message": "必须是字符串"})
		}
		systemPrompt = strings.TrimSpace(s)
		if systemPrompt == "" {
			return AssistantSettingsView{}, invalidBody(map[string]any{"path": "system_prompt", "message": "全局系统提示词不能为空"})
		}
	}
	if v, ok := body["bound_prompt_template"]; ok {
		s, ok := v.(string)
		if !ok {
			return AssistantSettingsView{}, invalidBody(map[string]any{"path": "bound_prompt_template", "message": "必须是字符串"})
		}
		boundTemplate = strings.TrimSpace(s)
	}
	now := nowIso()
	_, err := a.db.Exec(`INSERT INTO ai_assistant_settings (id, system_prompt, bound_prompt_template, conversation_retention_days, max_messages_per_conversation, updated_at)
		VALUES (1, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET system_prompt=excluded.system_prompt,
		bound_prompt_template=excluded.bound_prompt_template,
		conversation_retention_days=excluded.conversation_retention_days,
		max_messages_per_conversation=excluded.max_messages_per_conversation, updated_at=excluded.updated_at`,
		systemPrompt, boundTemplate, retentionDays, maxMessages, now)
	if err != nil {
		return AssistantSettingsView{}, err
	}
	return a.assistantSettingsView(), nil
}

func (a *App) testLLM(body map[string]any) (map[string]any, error) {
	rec, err := a.getLLMConfig()
	if err != nil {
		return nil, err
	}
	base, model, key, temp := "", "", "", 0.2
	if rec != nil {
		base, model, temp = rec.BaseURL, rec.Model, rec.Temperature
		if plain, err := a.decryptToken(rec.APIKeyEnc); err == nil {
			key = plain
		}
	}
	if v, ok := body["base_url"].(string); ok && strings.TrimSpace(v) != "" {
		base = strings.TrimSpace(v)
	}
	if v, ok := body["model"].(string); ok && strings.TrimSpace(v) != "" {
		model = strings.TrimSpace(v)
	}
	if v, ok := body["api_key"].(string); ok && strings.TrimSpace(v) != "" {
		key = strings.TrimSpace(v)
	}
	if base == "" || model == "" || key == "" {
		return map[string]any{"ok": false, "message": "请先填写完整的 Base URL、API Key 与模型名。"}, nil
	}
	base, err = normalizeLLMBaseURL(base)
	if err != nil {
		return map[string]any{"ok": false, "message": "Base URL 格式不正确。"}, nil
	}
	payload := map[string]any{
		"model":       model,
		"temperature": temp,
		"max_tokens":  8,
		"messages":    []map[string]any{{"role": "user", "content": "ping"}},
	}
	raw, _ := json.Marshal(payload)
	start := time.Now()
	req, _ := http.NewRequest(http.MethodPost, llmEndpoint(base), bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	client := &http.Client{Timeout: 25 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return map[string]any{"ok": false, "message": "无法连接模型服务：" + err.Error()}, nil
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	latency := time.Since(start).Milliseconds()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return map[string]any{"ok": false, "message": llmHTTPError(resp.StatusCode, string(respBody)), "latency_ms": latency}, nil
	}
	return map[string]any{"ok": true, "message": "连接成功，模型已响应。", "model": model, "latency_ms": latency}, nil
}

func (a *App) llmToolsPayload() []map[string]any {
	tools := a.tools()
	out := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		out = append(out, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"parameters":  t.InputSchema,
			},
		})
	}
	return out
}

func (a *App) loadLLMMessages(convID string) ([]llmMessage, error) {
	rows, err := a.db.Query(`SELECT id, role, content, tool_calls, tool_call_id, name, created_at FROM llm_messages WHERE conversation_id = ? ORDER BY id ASC`, convID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []llmMessage
	for rows.Next() {
		var m llmMessage
		var toolCalls, toolCallID, name sql.NullString
		if err := rows.Scan(&m.ID, &m.Role, &m.Content, &toolCalls, &toolCallID, &name, &m.CreatedAt); err != nil {
			return nil, err
		}
		if toolCalls.Valid && toolCalls.String != "" {
			_ = json.Unmarshal([]byte(toolCalls.String), &m.ToolCalls)
		}
		m.ToolCallID = toolCallID.String
		m.Name = name.String
		out = append(out, m)
	}
	return out, nil
}

func (a *App) appendLLMMessage(convID, role, content string, toolCalls []llmToolCall, toolCallID, name string) (int64, error) {
	now := nowIso()
	var tc sql.NullString
	if len(toolCalls) > 0 {
		raw, _ := json.Marshal(toolCalls)
		tc = sql.NullString{String: string(raw), Valid: true}
	}
	res, err := a.db.Exec(`INSERT INTO llm_messages (conversation_id, role, content, tool_calls, tool_call_id, name, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, convID, role, content, tc, toolCallID, name, now)
	if err != nil {
		return 0, err
	}
	_, _ = a.db.Exec(`UPDATE llm_conversations SET updated_at = ? WHERE id = ?`, now, convID)
	maxMessages := a.getAssistantSettings().MaxMessagesPerConversation
	a.pruneConversationMessages(convID, maxMessages)
	return res.LastInsertId()
}

// pruneConversationMessages 把单会话消息数限制在 maxMessages 以内：从最旧处按「用户轮次」边界裁剪，
// 避免留下孤立的 tool/assistant 消息导致后续模型请求缺少 tool_call 配对；有未处理待确认动作时跳过。
func (a *App) pruneConversationMessages(convID string, maxMessages int) {
	if maxMessages <= 0 {
		return
	}
	var count int
	if err := a.db.QueryRow(`SELECT COUNT(*) FROM llm_messages WHERE conversation_id = ?`, convID).Scan(&count); err != nil || count <= maxMessages {
		return
	}
	var pending int
	_ = a.db.QueryRow(`SELECT COUNT(*) FROM llm_pending_actions WHERE conversation_id = ? AND status = 'pending'`, convID).Scan(&pending)
	if pending > 0 {
		return
	}
	rows, err := a.db.Query(`SELECT id, role FROM llm_messages WHERE conversation_id = ? ORDER BY id ASC`, convID)
	if err != nil {
		return
	}
	var ids []int64
	var roles []string
	for rows.Next() {
		var id int64
		var role string
		if rows.Scan(&id, &role) == nil {
			ids = append(ids, id)
			roles = append(roles, role)
		}
	}
	_ = rows.Close()
	if len(ids) <= maxMessages {
		return
	}
	cut := len(ids) - maxMessages
	for cut < len(ids) && roles[cut] != "user" {
		cut++
	}
	if cut == 0 || cut >= len(ids) {
		return
	}
	_, _ = a.db.Exec(`DELETE FROM llm_messages WHERE conversation_id = ? AND id < ?`, convID, ids[cut])
}

func (a *App) listLLMConversations(promptID *int64) ([]llmConversation, error) {
	query := `SELECT c.id, c.title, c.created_at, c.updated_at, c.prompt_id, p.title,
		(SELECT COUNT(*) FROM llm_messages m WHERE m.conversation_id = c.id)
		FROM llm_conversations c LEFT JOIN prompts p ON p.id = c.prompt_id`
	args := []any{}
	if promptID != nil {
		query += ` WHERE c.prompt_id = ?`
		args = append(args, *promptID)
	}
	query += ` ORDER BY c.updated_at DESC`
	rows, err := a.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []llmConversation{}
	for rows.Next() {
		var c llmConversation
		var pid sql.NullInt64
		var ptitle sql.NullString
		if rows.Scan(&c.ID, &c.Title, &c.CreatedAt, &c.UpdatedAt, &pid, &ptitle, &c.MessageCount) == nil {
			c.PromptID = nullInt(pid)
			c.PromptTitle = nullStr(ptitle)
			out = append(out, c)
		}
	}
	return out, nil
}

func (a *App) bulkDeleteLLMConversations(ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, invalidBody(map[string]any{"path": "ids", "message": "ids 不得为空"})
	}
	seen := map[string]bool{}
	unique := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return 0, invalidBody(map[string]any{"path": "ids", "message": "ids 不得为空"})
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(unique)), ",")
	args := make([]any, len(unique))
	for i, id := range unique {
		args[i] = id
	}
	res, err := a.db.Exec(`DELETE FROM llm_conversations WHERE id IN (`+placeholders+`)`, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// cleanupLLMConversations 手动清理：empty_only 清理所有零消息会话；older_than_days > 0 清理该天数前未更新的会话。
func (a *App) cleanupLLMConversations(olderThanDays *int, emptyOnly bool) (int64, error) {
	var total int64
	if emptyOnly {
		res, err := a.db.Exec(`DELETE FROM llm_conversations WHERE id NOT IN (SELECT DISTINCT conversation_id FROM llm_messages)`)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		total += n
	}
	days := 0
	if olderThanDays != nil {
		if *olderThanDays < 1 || *olderThanDays > 3650 {
			return 0, invalidBody(map[string]any{"path": "older_than_days", "message": "older_than_days 必须是 1..3650 的整数"})
		}
		days = *olderThanDays
	}
	if days > 0 {
		cutoff := time.Now().UTC().AddDate(0, 0, -days).Format("2006-01-02T15:04:05.000Z")
		res, err := a.db.Exec(`DELETE FROM llm_conversations WHERE updated_at < ?`, cutoff)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, nil
}

func (a *App) pruneOldLLMConversations() int64 {
	days := a.getAssistantSettings().ConversationRetentionDays
	if days <= 0 {
		return 0
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -days).Format("2006-01-02T15:04:05.000Z")
	res, err := a.db.Exec(`DELETE FROM llm_conversations WHERE updated_at < ?`, cutoff)
	if err != nil {
		return 0
	}
	n, _ := res.RowsAffected()
	return n
}

// Maintenance 定期清理：过期登录会话、旧登录尝试记录、按策略过期/超限的 AI 会话消息。
func (a *App) Maintenance() {
	a.pruneExpiredSessions()
	attemptCutoff := time.Now().UTC().Add(-24 * time.Hour).Format("2006-01-02T15:04:05.000Z")
	_, _ = a.db.Exec(`DELETE FROM login_attempts WHERE attempted_at < ?`, attemptCutoff)
	a.pruneOldLLMConversations()
	maxMessages := a.getAssistantSettings().MaxMessagesPerConversation
	if maxMessages <= 0 {
		return
	}
	rows, err := a.db.Query(`SELECT id FROM llm_conversations`)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	_ = rows.Close()
	for _, id := range ids {
		a.pruneConversationMessages(id, maxMessages)
	}
}

func (a *App) createLLMConversation(title string, promptID *int64) (llmConversation, error) {
	now := nowIso()
	var promptTitle *string
	if promptID != nil {
		p, err := a.getPrompt(*promptID)
		if err != nil {
			return llmConversation{}, err
		}
		if p == nil {
			return llmConversation{}, notFound()
		}
		t := p.Title
		if strings.TrimSpace(t) == "" {
			t = fmt.Sprintf("提示词 #%d", p.ID)
		}
		promptTitle = &t
	}
	if strings.TrimSpace(title) == "" {
		if promptTitle != nil {
			title = "修改「" + *promptTitle + "」"
		} else {
			title = "新对话"
		}
	}
	if utf8.RuneCountInString(title) > 40 {
		title = string([]rune(title)[:40]) + "…"
	}
	c := llmConversation{ID: "c_" + randomToken(12), Title: title, CreatedAt: now, UpdatedAt: now, PromptID: promptID, PromptTitle: promptTitle}
	_, err := a.db.Exec(`INSERT INTO llm_conversations (id, title, created_at, updated_at, prompt_id) VALUES (?, ?, ?, ?, ?)`,
		c.ID, c.Title, c.CreatedAt, c.UpdatedAt, promptID)
	return c, err
}

func (a *App) deleteLLMConversation(id string) error {
	res, err := a.db.Exec(`DELETE FROM llm_conversations WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return notFound()
	}
	return nil
}

func sseWrite(w http.ResponseWriter, flusher http.Flusher, event string, data any) {
	raw, _ := json.Marshal(data)
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, string(raw))
	if flusher != nil {
		flusher.Flush()
	}
}

func sseStart(w http.ResponseWriter) (http.Flusher, bool) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	if flusher != nil {
		flusher.Flush()
	}
	return flusher, true
}

type llmStreamResult struct {
	Content   string
	ToolCalls []llmToolCall
}

func (a *App) callLLMStream(rec llmConfigRecord, messages []map[string]any, onDelta func(string), onToolCallPartial func()) (llmStreamResult, error) {
	key, err := a.decryptToken(rec.APIKeyEnc)
	if err != nil {
		return llmStreamResult{}, apiErr(500, "token_enc_key_unavailable", "模型 API Key 解密失败，请检查 <DATA_DIR>/token-enc.key 或重新配置模型。")
	}
	payload := map[string]any{
		"model":       rec.Model,
		"messages":    messages,
		"tools":       a.llmToolsPayload(),
		"tool_choice": "auto",
		"stream":      true,
		"temperature": rec.Temperature,
	}
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, llmEndpoint(rec.BaseURL), bytes.NewReader(raw))
	if err != nil {
		return llmStreamResult{}, apiErr(400, "invalid_llm_config", "模型 Base URL 不正确。")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream, application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return llmStreamResult{}, &AppError{Status: 502, Code: "llm_network", Message: "无法连接模型服务：" + err.Error()}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		return llmStreamResult{}, &AppError{Status: 502, Code: "llm_upstream", Message: llmHTTPError(resp.StatusCode, string(body))}
	}
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "application/json") {
		// Non-streaming fallback response.
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		var parsed struct {
			Choices []struct {
				Message struct {
					Content   string        `json:"content"`
					ToolCalls []llmToolCall `json:"tool_calls"`
				} `json:"message"`
			} `json:"choices"`
			Error any `json:"error"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			return llmStreamResult{}, &AppError{Status: 502, Code: "llm_upstream", Message: "模型服务返回了无法解析的响应。"}
		}
		if len(parsed.Choices) == 0 {
			return llmStreamResult{}, &AppError{Status: 502, Code: "llm_upstream", Message: "模型服务没有返回任何结果。"}
		}
		msg := parsed.Choices[0].Message
		if msg.Content != "" && onDelta != nil {
			onDelta(msg.Content)
		}
		return llmStreamResult{Content: msg.Content, ToolCalls: msg.ToolCalls}, nil
	}
	result := llmStreamResult{}
	type partialCall struct {
		id, name string
		args     strings.Builder
	}
	calls := map[int]*partialCall{}
	order := []int{}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") || !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					ToolCalls []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Type     string `json:"type"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
			Error any `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta
		if delta.Content != "" {
			result.Content += delta.Content
			if onDelta != nil {
				onDelta(delta.Content)
			}
		}
		for _, tc := range delta.ToolCalls {
			pc, ok := calls[tc.Index]
			if !ok {
				pc = &partialCall{}
				calls[tc.Index] = pc
				order = append(order, tc.Index)
			}
			if tc.ID != "" {
				pc.id = tc.ID
			}
			if tc.Function.Name != "" {
				pc.name += tc.Function.Name
			}
			if tc.Function.Arguments != "" {
				pc.args.WriteString(tc.Function.Arguments)
				if onToolCallPartial != nil {
					onToolCallPartial()
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return llmStreamResult{}, &AppError{Status: 502, Code: "llm_network", Message: "读取模型流式响应失败：" + err.Error()}
	}
	for _, idx := range order {
		pc := calls[idx]
		tc := llmToolCall{ID: pc.id, Type: "function"}
		if tc.ID == "" {
			tc.ID = "call_" + randomToken(6)
		}
		tc.Function.Name = pc.name
		tc.Function.Arguments = pc.args.String()
		result.ToolCalls = append(result.ToolCalls, tc)
	}
	return result, nil
}

func (a *App) chatMessagesPayload(convID string) ([]map[string]any, error) {
	history, err := a.loadLLMMessages(convID)
	if err != nil {
		return nil, err
	}
	settings := a.getAssistantSettings()
	system := settings.SystemPrompt
	var pid sql.NullInt64
	var ptitle sql.NullString
	if err := a.db.QueryRow(`SELECT c.prompt_id, p.title FROM llm_conversations c LEFT JOIN prompts p ON p.id = c.prompt_id WHERE c.id = ?`, convID).Scan(&pid, &ptitle); err == nil && pid.Valid {
		title := ptitle.String
		if strings.TrimSpace(title) == "" {
			title = fmt.Sprintf("提示词 #%d", pid.Int64)
		}
		bound := strings.TrimSpace(settings.BoundPromptTemplate)
		if bound != "" {
			replacer := strings.NewReplacer("{{prompt_id}}", fmt.Sprintf("%d", pid.Int64), "{{prompt_title}}", title)
			system += " " + replacer.Replace(bound)
		}
	}
	out := []map[string]any{}
	out = append(out, map[string]any{"role": "system", "content": system})
	for _, m := range history {
		item := map[string]any{"role": m.Role, "content": m.Content}
		if m.Role == "assistant" && len(m.ToolCalls) > 0 {
			item["tool_calls"] = m.ToolCalls
			if m.Content == "" {
				item["content"] = nil
			}
		}
		if m.Role == "tool" {
			item["tool_call_id"] = m.ToolCallID
			if m.Name != "" {
				item["name"] = m.Name
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func parseArgs(raw string) map[string]any {
	args := map[string]any{}
	if strings.TrimSpace(raw) == "" {
		return args
	}
	if err := json.Unmarshal([]byte(raw), &args); err != nil {
		return map[string]any{}
	}
	return args
}

// runAgentLoop streams model output, executes non-destructive tools, and pauses on destructive ones.
func (a *App) runAgentLoop(w http.ResponseWriter, flusher http.Flusher, convID string, rec llmConfigRecord, principal Principal) {
	for iteration := 0; iteration < 8; iteration++ {
		payload, err := a.chatMessagesPayload(convID)
		if err != nil {
			sseWrite(w, flusher, "error", map[string]any{"message": "读取会话失败：" + err.Error()})
			return
		}
		res, err := a.callLLMStream(rec, payload, func(delta string) {
			sseWrite(w, flusher, "delta", map[string]any{"text": delta})
		}, nil)
		if err != nil {
			appErr := asAppError(err)
			msg := err.Error()
			code := "llm_error"
			if appErr != nil {
				msg = appErr.Message
				code = appErr.Code
			}
			sseWrite(w, flusher, "error", map[string]any{"code": code, "message": msg})
			return
		}
		if res.Content != "" || len(res.ToolCalls) > 0 {
			if _, err := a.appendLLMMessage(convID, "assistant", res.Content, res.ToolCalls, "", ""); err != nil {
				sseWrite(w, flusher, "error", map[string]any{"message": "保存消息失败"})
				return
			}
		}
		if len(res.ToolCalls) == 0 {
			sseWrite(w, flusher, "done", map[string]any{"conversation_id": convID})
			return
		}
		// Execute tool calls in order. A destructive tool pauses the turn for explicit confirmation.
		paused := false
		for _, tc := range res.ToolCalls {
			tool := a.findTool(tc.Function.Name)
			if tool == nil {
				resultText := "未知工具：" + tc.Function.Name
				_, _ = a.appendLLMMessage(convID, "tool", resultText, nil, tc.ID, tc.Function.Name)
				sseWrite(w, flusher, "tool_result", map[string]any{"name": tc.Function.Name, "ok": false, "error": resultText})
				continue
			}
			args := parseArgs(tc.Function.Arguments)
			if tool.Destructive {
				actionID := "act_" + randomToken(12)
				_, err := a.db.Exec(`INSERT INTO llm_pending_actions (id, conversation_id, tool_name, arguments_json, tool_call_id, status, created_at)
					VALUES (?, ?, ?, ?, ?, 'pending', ?)`, actionID, convID, tool.Name, tc.Function.Arguments, tc.ID, nowIso())
				if err != nil {
					sseWrite(w, flusher, "error", map[string]any{"message": "创建待确认动作失败"})
					return
				}
				sseWrite(w, flusher, "confirm_required", map[string]any{
					"action_id": actionID, "tool_name": tool.Name, "title": tool.Title,
					"description": tool.Description, "arguments": args,
				})
				paused = true
				continue
			}
			sseWrite(w, flusher, "tool_start", map[string]any{"name": tool.Name, "title": tool.Title, "arguments": args})
			out, err := a.callTool(principal, tool.Name, args)
			if err != nil {
				appErr := asAppError(err)
				text := err.Error()
				if appErr != nil {
					if appErr.Message != "" {
						text = appErr.Code + ": " + appErr.Message
					} else {
						text = appErr.Code
					}
				}
				_, _ = a.appendLLMMessage(convID, "tool", text, nil, tc.ID, tool.Name)
				sseWrite(w, flusher, "tool_result", map[string]any{"name": tool.Name, "ok": false, "error": text})
				continue
			}
			raw, _ := json.Marshal(out)
			_, _ = a.appendLLMMessage(convID, "tool", string(raw), nil, tc.ID, tool.Name)
			sseWrite(w, flusher, "tool_result", map[string]any{"name": tool.Name, "ok": true, "result": out})
		}
		if paused {
			return
		}
	}
	sseWrite(w, flusher, "error", map[string]any{"message": "工具调用轮次过多，已停止。"})
}

func (a *App) handleLLMChat(w http.ResponseWriter, r *http.Request) {
	rec, err := a.getLLMConfig()
	if err != nil || rec == nil {
		writeJSONStatus(w, 400, map[string]any{"error": "llm_not_configured", "message": "尚未配置大模型，请先到「管理 → 模型配置」填写 Base URL、API Key 与模型名。"})
		return
	}
	var body struct {
		ConversationID string `json:"conversation_id"`
		Message        string `json:"message"`
		PromptID       *int64 `json:"prompt_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSONStatus(w, 400, map[string]any{"error": "invalid_body"})
		return
	}
	body.Message = strings.TrimSpace(body.Message)
	if body.Message == "" {
		writeJSONStatus(w, 400, map[string]any{"error": "invalid_body", "message": "消息不能为空"})
		return
	}
	convID := body.ConversationID
	if convID == "" {
		title := body.Message
		if body.PromptID != nil {
			if p, err := a.getPrompt(*body.PromptID); err == nil && p != nil {
				t := p.Title
				if strings.TrimSpace(t) == "" {
					t = fmt.Sprintf("提示词 #%d", p.ID)
				}
				title = t + "：" + body.Message
			}
		}
		conv, err := a.createLLMConversation(title, body.PromptID)
		if err != nil {
			appErr := asAppError(err)
			if appErr != nil && appErr.Status == 404 {
				writeJSONStatus(w, 404, map[string]any{"error": "not_found"})
				return
			}
			writeJSONStatus(w, 500, map[string]any{"error": "internal_error"})
			return
		}
		convID = conv.ID
	} else {
		var one string
		if err := a.db.QueryRow(`SELECT id FROM llm_conversations WHERE id = ?`, convID).Scan(&one); errors.Is(err, sql.ErrNoRows) {
			writeJSONStatus(w, 404, map[string]any{"error": "not_found"})
			return
		}
	}
	if _, err := a.appendLLMMessage(convID, "user", body.Message, nil, "", ""); err != nil {
		writeJSONStatus(w, 500, map[string]any{"error": "internal_error"})
		return
	}
	flusher, _ := sseStart(w)
	sseWrite(w, flusher, "meta", map[string]any{"conversation_id": convID})
	principal := PrincipalFromContext(r)
	if principal == nil {
		principal = &Principal{Kind: "session", Username: "admin", Channel: "session", Scope: "write"}
	}
	a.runAgentLoop(w, flusher, convID, *rec, *principal)
}

func (a *App) handleLLMAction(w http.ResponseWriter, r *http.Request, actionID string, approve bool) {
	rec, err := a.getLLMConfig()
	if err != nil || rec == nil {
		writeJSONStatus(w, 400, map[string]any{"error": "llm_not_configured"})
		return
	}
	var action llmPendingAction
	var resolved sql.NullString
	err = a.db.QueryRow(`SELECT id, conversation_id, tool_name, arguments_json, tool_call_id, status FROM llm_pending_actions WHERE id = ?`, actionID).
		Scan(&action.ID, &action.Conversation, &action.ToolName, &action.Arguments, &action.ToolCallID, &action.Status)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSONStatus(w, 404, map[string]any{"error": "not_found"})
		return
	}
	if err != nil {
		writeJSONStatus(w, 500, map[string]any{"error": "internal_error"})
		return
	}
	if action.Status != "pending" {
		writeJSONStatus(w, 409, map[string]any{"error": "action_resolved", "message": "该操作已经处理过。"})
		return
	}
	_ = resolved
	status := "rejected"
	if approve {
		status = "approved"
	}
	if _, err := a.db.Exec(`UPDATE llm_pending_actions SET status = ?, resolved_at = ? WHERE id = ?`, status, nowIso(), actionID); err != nil {
		writeJSONStatus(w, 500, map[string]any{"error": "internal_error"})
		return
	}
	flusher, _ := sseStart(w)
	sseWrite(w, flusher, "meta", map[string]any{"conversation_id": action.Conversation})
	principal := PrincipalFromContext(r)
	if principal == nil {
		principal = &Principal{Kind: "session", Username: "admin", Channel: "session", Scope: "write"}
	}
	resume := func() {
		var remaining int
		_ = a.db.QueryRow(`SELECT COUNT(*) FROM llm_pending_actions WHERE conversation_id = ? AND status = 'pending'`, action.Conversation).Scan(&remaining)
		if remaining > 0 {
			sseWrite(w, flusher, "waiting", map[string]any{"pending": remaining})
			return
		}
		a.runAgentLoop(w, flusher, action.Conversation, *rec, *principal)
	}
	if !approve {
		_, _ = a.appendLLMMessage(action.Conversation, "tool", "用户拒绝执行该操作。请告知用户未做任何修改。", nil, action.ToolCallID, action.ToolName)
		sseWrite(w, flusher, "tool_result", map[string]any{"name": action.ToolName, "ok": false, "rejected": true, "error": "用户拒绝执行"})
		resume()
		return
	}
	tool := a.findTool(action.ToolName)
	if tool == nil {
		msg := "未知工具：" + action.ToolName
		_, _ = a.appendLLMMessage(action.Conversation, "tool", msg, nil, action.ToolCallID, action.ToolName)
		sseWrite(w, flusher, "tool_result", map[string]any{"name": action.ToolName, "ok": false, "error": msg})
		resume()
		return
	}
	args := parseArgs(action.Arguments)
	sseWrite(w, flusher, "tool_start", map[string]any{"name": tool.Name, "title": tool.Title, "arguments": args})
	out, err := a.callTool(*principal, tool.Name, args)
	if err != nil {
		appErr := asAppError(err)
		text := err.Error()
		if appErr != nil {
			text = appErr.Code
			if appErr.Message != "" {
				text += ": " + appErr.Message
			}
		}
		_, _ = a.appendLLMMessage(action.Conversation, "tool", text, nil, action.ToolCallID, tool.Name)
		sseWrite(w, flusher, "tool_result", map[string]any{"name": tool.Name, "ok": false, "error": text})
	} else {
		raw, _ := json.Marshal(out)
		_, _ = a.appendLLMMessage(action.Conversation, "tool", string(raw), nil, action.ToolCallID, tool.Name)
		sseWrite(w, flusher, "tool_result", map[string]any{"name": tool.Name, "ok": true, "result": out})
	}
	resume()
}

var _ = strconv.Itoa

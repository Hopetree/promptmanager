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

const (
	// LLMProtocolOpenAICompatible = OpenAI Chat Completions 兼容协议（/chat/completions）。
	LLMProtocolOpenAICompatible = "openai-compatible"
	// LLMProtocolAnthropic = Anthropic Messages API（/v1/messages）。
	LLMProtocolAnthropic = "anthropic"
)

type llmConfigRecord struct {
	ID                int64
	Name              string
	Protocol          string
	BaseURL           string
	Model             string
	APIKeyEnc         string
	Temperature       float64
	TemperatureCustom bool
	ChannelID         int64
	ChannelName       string
	ChannelEnabled    bool
}

type llmChannelRecord struct {
	ID        int64
	Name      string
	Protocol  string
	BaseURL   string
	APIKeyEnc string
	Enabled   bool
	CreatedAt string
	UpdatedAt string
}

type LLMConfigView struct {
	Configured  bool    `json:"configured"`
	Protocol    string  `json:"protocol"`
	BaseURL     string  `json:"base_url"`
	Model       string  `json:"model"`
	APIKeySet   bool    `json:"api_key_set"`
	APIKeyTail  *string `json:"api_key_tail"`
	Temperature float64 `json:"temperature"`
}

type LLMModelView struct {
	ID                int64   `json:"id"`
	Name              string  `json:"name"`
	Protocol          string  `json:"protocol"`
	BaseURL           string  `json:"base_url"`
	Model             string  `json:"model"`
	APIKeySet         bool    `json:"api_key_set"`
	APIKeyTail        *string `json:"api_key_tail"`
	Temperature       float64 `json:"temperature"`
	TemperatureCustom bool    `json:"temperature_custom"`
	IsDefault         bool    `json:"is_default"`
	ChannelID         int64   `json:"channel_id"`
	ChannelName       string  `json:"channel_name"`
	ChannelEnabled    bool    `json:"channel_enabled"`
	CreatedAt         string  `json:"created_at"`
	UpdatedAt         string  `json:"updated_at"`
}

type LLMChannelView struct {
	ID         int64          `json:"id"`
	Name       string         `json:"name"`
	Protocol   string         `json:"protocol"`
	BaseURL    string         `json:"base_url"`
	APIKeySet  bool           `json:"api_key_set"`
	APIKeyTail *string        `json:"api_key_tail"`
	Enabled    bool           `json:"enabled"`
	Models     []LLMModelView `json:"models"`
	CreatedAt  string         `json:"created_at"`
	UpdatedAt  string         `json:"updated_at"`
}

const (
	defaultLLMTemperature    = 0.2
	defaultLLMTemperatureMin = 0.0
	defaultLLMTemperatureMax = 2.0
)

type llmTemperatureSettings struct {
	DefaultTemperature float64
	MinTemperature     float64
	MaxTemperature     float64
	UpdatedAt          string
}

type LLMTemperatureSettingsView struct {
	DefaultTemperature float64 `json:"default_temperature"`
	MinTemperature     float64 `json:"min_temperature"`
	MaxTemperature     float64 `json:"max_temperature"`
	UpdatedAt          string  `json:"updated_at"`
}

func (a *App) getLLMTemperatureSettings() llmTemperatureSettings {
	s := llmTemperatureSettings{
		DefaultTemperature: defaultLLMTemperature,
		MinTemperature:     defaultLLMTemperatureMin,
		MaxTemperature:     defaultLLMTemperatureMax,
	}
	var d, lo, hi float64
	var updated string
	if err := a.db.QueryRow(`SELECT default_temperature, min_temperature, max_temperature, updated_at FROM llm_temperature_settings WHERE id = 1`).
		Scan(&d, &lo, &hi, &updated); err == nil {
		if lo >= 0 && hi <= 2 && lo < hi {
			s.MinTemperature = lo
			s.MaxTemperature = hi
			s.DefaultTemperature = clampFloat(d, lo, hi)
		}
		s.UpdatedAt = updated
	}
	return s
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (a *App) llmTemperatureSettingsView() LLMTemperatureSettingsView {
	s := a.getLLMTemperatureSettings()
	return LLMTemperatureSettingsView{
		DefaultTemperature: s.DefaultTemperature,
		MinTemperature:     s.MinTemperature,
		MaxTemperature:     s.MaxTemperature,
		UpdatedAt:          s.UpdatedAt,
	}
}

func temperatureRangeMessage(s llmTemperatureSettings) string {
	return fmt.Sprintf("temperature 必须在 %g 到 %g 之间", s.MinTemperature, s.MaxTemperature)
}

func validateLLMTemperature(s llmTemperatureSettings, v float64) error {
	if v < s.MinTemperature || v > s.MaxTemperature {
		return invalidBody(map[string]any{"path": "temperature", "message": temperatureRangeMessage(s)})
	}
	return nil
}

func (a *App) saveLLMTemperatureSettings(body map[string]any) (LLMTemperatureSettingsView, error) {
	cur := a.getLLMTemperatureSettings()
	next := cur
	if v, ok := body["default_temperature"]; ok {
		f, ok := v.(float64)
		if !ok {
			return LLMTemperatureSettingsView{}, invalidBody(map[string]any{"path": "default_temperature", "message": "必须是数字"})
		}
		next.DefaultTemperature = f
	}
	if v, ok := body["min_temperature"]; ok {
		f, ok := v.(float64)
		if !ok {
			return LLMTemperatureSettingsView{}, invalidBody(map[string]any{"path": "min_temperature", "message": "必须是数字"})
		}
		next.MinTemperature = f
	}
	if v, ok := body["max_temperature"]; ok {
		f, ok := v.(float64)
		if !ok {
			return LLMTemperatureSettingsView{}, invalidBody(map[string]any{"path": "max_temperature", "message": "必须是数字"})
		}
		next.MaxTemperature = f
	}
	if next.MinTemperature < 0 || next.MinTemperature > 2 {
		return LLMTemperatureSettingsView{}, invalidBody(map[string]any{"path": "min_temperature", "message": "最小温度必须在 0 到 2 之间"})
	}
	if next.MaxTemperature < 0 || next.MaxTemperature > 2 {
		return LLMTemperatureSettingsView{}, invalidBody(map[string]any{"path": "max_temperature", "message": "最大温度必须在 0 到 2 之间"})
	}
	if next.MinTemperature >= next.MaxTemperature {
		return LLMTemperatureSettingsView{}, invalidBody(map[string]any{"path": "min_temperature", "message": "最小温度必须小于最大温度"})
	}
	if next.DefaultTemperature < next.MinTemperature || next.DefaultTemperature > next.MaxTemperature {
		return LLMTemperatureSettingsView{}, invalidBody(map[string]any{"path": "default_temperature", "message": fmt.Sprintf("默认温度必须在 %g 到 %g 之间", next.MinTemperature, next.MaxTemperature)})
	}
	now := nowIso()
	if _, err := a.db.Exec(`INSERT INTO llm_temperature_settings (id, default_temperature, min_temperature, max_temperature, updated_at)
		VALUES (1, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET default_temperature=excluded.default_temperature, min_temperature=excluded.min_temperature,
		max_temperature=excluded.max_temperature, updated_at=excluded.updated_at`,
		next.DefaultTemperature, next.MinTemperature, next.MaxTemperature, now); err != nil {
		return LLMTemperatureSettingsView{}, err
	}
	return a.llmTemperatureSettingsView(), nil
}

// effectiveLLMTemperature 返回模型实际生效的温度：单独设置时用模型温度，否则跟随全局默认，并夹在全局范围内。
func effectiveLLMTemperature(rec llmConfigRecord, s llmTemperatureSettings) float64 {
	if rec.TemperatureCustom {
		return clampFloat(rec.Temperature, s.MinTemperature, s.MaxTemperature)
	}
	return clampFloat(s.DefaultTemperature, s.MinTemperature, s.MaxTemperature)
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
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	CreatedAt    string   `json:"created_at"`
	UpdatedAt    string   `json:"updated_at"`
	PromptID     *int64   `json:"prompt_id"`
	PromptTitle  *string  `json:"prompt_title,omitempty"`
	MessageCount int      `json:"message_count"`
	ModelID      *int64   `json:"model_id,omitempty"`
	ModelName    *string  `json:"model_name,omitempty"`
	Temperature  *float64 `json:"temperature,omitempty"`
}

type llmPendingAction struct {
	ID           string
	Conversation string
	ToolName     string
	Arguments    string
	ToolCallID   string
	Status       string
}

func normalizeLLMProtocol(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "openai", "openai-compatible", "openai_compatible", "chat-completions", "chat_completions":
		return LLMProtocolOpenAICompatible, nil
	case "anthropic", "anthropic-messages", "anthropic_messages", "claude":
		return LLMProtocolAnthropic, nil
	default:
		return "", invalidBody(map[string]any{"path": "protocol", "message": "protocol 仅支持 openai-compatible 或 anthropic"})
	}
}

func (a *App) getLegacyLLMConfig() (*llmConfigRecord, error) {
	var rec llmConfigRecord
	err := a.db.QueryRow(`SELECT base_url, model, api_key_enc, temperature FROM llm_config WHERE id = 1`).
		Scan(&rec.BaseURL, &rec.Model, &rec.APIKeyEnc, &rec.Temperature)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.ID = 0
	rec.Name = rec.Model
	rec.Protocol = LLMProtocolOpenAICompatible
	rec.TemperatureCustom = true
	return &rec, nil
}

func (a *App) getLLMModelByID(id int64) (*llmConfigRecord, error) {
	var rec llmConfigRecord
	var isDefault int
	var createdAt, updatedAt string
	err := a.db.QueryRow(`SELECT m.id, m.name, COALESCE(c.protocol, m.protocol), COALESCE(c.base_url, m.base_url), m.model,
		COALESCE(c.api_key_enc, m.api_key_enc), m.temperature, m.temperature_custom, m.is_default, m.created_at, m.updated_at,
		COALESCE(m.channel_id, 0), COALESCE(c.name, ''), COALESCE(c.enabled, 1)
		FROM llm_models m LEFT JOIN llm_channels c ON c.id = m.channel_id WHERE m.id = ?`, id).
		Scan(&rec.ID, &rec.Name, &rec.Protocol, &rec.BaseURL, &rec.Model, &rec.APIKeyEnc, &rec.Temperature,
			&rec.TemperatureCustom, &isDefault, &createdAt, &updatedAt, &rec.ChannelID, &rec.ChannelName, &rec.ChannelEnabled)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.Protocol = normalizeProtocolLoose(rec.Protocol)
	return &rec, nil
}

func normalizeProtocolLoose(raw string) string {
	if p, err := normalizeLLMProtocol(raw); err == nil {
		return p
	}
	return LLMProtocolOpenAICompatible
}

func (a *App) getDefaultLLMModel() (*llmConfigRecord, error) {
	var rec llmConfigRecord
	var isDefault int
	var createdAt, updatedAt string
	err := a.db.QueryRow(`SELECT m.id, m.name, COALESCE(c.protocol, m.protocol), COALESCE(c.base_url, m.base_url), m.model,
		COALESCE(c.api_key_enc, m.api_key_enc), m.temperature, m.temperature_custom, m.is_default, m.created_at, m.updated_at,
		COALESCE(m.channel_id, 0), COALESCE(c.name, ''), COALESCE(c.enabled, 1)
		FROM llm_models m LEFT JOIN llm_channels c ON c.id = m.channel_id
		WHERE (m.channel_id IS NULL OR c.enabled = 1)
		ORDER BY m.is_default DESC, m.id ASC LIMIT 1`).
		Scan(&rec.ID, &rec.Name, &rec.Protocol, &rec.BaseURL, &rec.Model, &rec.APIKeyEnc, &rec.Temperature,
			&rec.TemperatureCustom, &isDefault, &createdAt, &updatedAt, &rec.ChannelID, &rec.ChannelName, &rec.ChannelEnabled)
	if err == nil {
		rec.Protocol = normalizeProtocolLoose(rec.Protocol)
		return &rec, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	var count int
	if err := a.db.QueryRow(`SELECT COUNT(*) FROM llm_models`).Scan(&count); err != nil {
		return nil, err
	}
	if count > 0 {
		// Models exist but every channel is disabled: do not silently fall back to legacy config.
		return nil, nil
	}
	return a.getLegacyLLMConfig()
}

// getLLMConfig returns the default model from an enabled channel (legacy single config as fallback).
func (a *App) getLLMConfig() (*llmConfigRecord, error) {
	return a.getDefaultLLMModel()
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

func keyTailFromEnc(a *App, enc string) *string {
	if enc == "" {
		return nil
	}
	if plain, err := a.decryptToken(enc); err == nil && len(plain) >= 4 {
		tail := plain[len(plain)-4:]
		return &tail
	}
	return nil
}

func (a *App) llmModelViewFromRecord(rec llmConfigRecord, settings llmTemperatureSettings, isDefault bool, createdAt, updatedAt string) LLMModelView {
	view := LLMModelView{
		ID: rec.ID, Name: rec.Name, Protocol: normalizeProtocolLoose(rec.Protocol), BaseURL: rec.BaseURL,
		Model: rec.Model, APIKeySet: rec.APIKeyEnc != "", APIKeyTail: keyTailFromEnc(a, rec.APIKeyEnc),
		Temperature: effectiveLLMTemperature(rec, settings), TemperatureCustom: rec.TemperatureCustom, IsDefault: isDefault,
		ChannelID: rec.ChannelID, ChannelName: rec.ChannelName, ChannelEnabled: rec.ChannelEnabled,
		CreatedAt: createdAt, UpdatedAt: updatedAt,
	}
	return view
}

func (a *App) llmConfigView() (LLMConfigView, error) {
	rec, err := a.getLLMConfig()
	if err != nil {
		return LLMConfigView{}, err
	}
	if rec == nil {
		return LLMConfigView{Configured: false}, nil
	}
	if rec.ID > 0 {
		rec.Temperature = effectiveLLMTemperature(*rec, a.getLLMTemperatureSettings())
	}
	view := LLMConfigView{
		Configured: true, Protocol: normalizeProtocolLoose(rec.Protocol), BaseURL: rec.BaseURL,
		Model: rec.Model, APIKeySet: rec.APIKeyEnc != "", APIKeyTail: keyTailFromEnc(a, rec.APIKeyEnc),
		Temperature: rec.Temperature,
	}
	return view, nil
}

func (a *App) listLLMModels() ([]LLMModelView, error) {
	settings := a.getLLMTemperatureSettings()
	rows, err := a.db.Query(`SELECT m.id, m.name, COALESCE(c.protocol, m.protocol), COALESCE(c.base_url, m.base_url), m.model,
		COALESCE(c.api_key_enc, m.api_key_enc), m.temperature, m.temperature_custom, m.is_default, m.created_at, m.updated_at,
		COALESCE(m.channel_id, 0), COALESCE(c.name, ''), COALESCE(c.enabled, 1)
		FROM llm_models m LEFT JOIN llm_channels c ON c.id = m.channel_id
		ORDER BY m.is_default DESC, m.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LLMModelView{}
	for rows.Next() {
		var rec llmConfigRecord
		var isDefault int
		var createdAt, updatedAt string
		if err := rows.Scan(&rec.ID, &rec.Name, &rec.Protocol, &rec.BaseURL, &rec.Model, &rec.APIKeyEnc, &rec.Temperature,
			&rec.TemperatureCustom, &isDefault, &createdAt, &updatedAt, &rec.ChannelID, &rec.ChannelName, &rec.ChannelEnabled); err != nil {
			return nil, err
		}
		rec.Protocol = normalizeProtocolLoose(rec.Protocol)
		out = append(out, a.llmModelViewFromRecord(rec, settings, isDefault != 0, createdAt, updatedAt))
	}
	return out, rows.Err()
}

func (a *App) getLLMModelView(id int64) (LLMModelView, error) {
	rec, err := a.getLLMModelByID(id)
	if err != nil {
		return LLMModelView{}, err
	}
	if rec == nil {
		return LLMModelView{}, notFound()
	}
	var isDefault int
	var createdAt, updatedAt string
	if err := a.db.QueryRow(`SELECT is_default, created_at, updated_at FROM llm_models WHERE id = ?`, id).Scan(&isDefault, &createdAt, &updatedAt); err != nil {
		return LLMModelView{}, err
	}
	return a.llmModelViewFromRecord(*rec, a.getLLMTemperatureSettings(), isDefault != 0, createdAt, updatedAt), nil
}

func channelNameFallback(name, base string) string {
	name = strings.TrimSpace(name)
	if name != "" {
		return name
	}
	if u, err := url.Parse(base); err == nil && u.Host != "" {
		return u.Host
	}
	return "模型渠道"
}

func (a *App) getLLMChannelByID(id int64) (*llmChannelRecord, error) {
	var rec llmChannelRecord
	var enabled int
	err := a.db.QueryRow(`SELECT id, name, protocol, base_url, api_key_enc, enabled, created_at, updated_at FROM llm_channels WHERE id = ?`, id).
		Scan(&rec.ID, &rec.Name, &rec.Protocol, &rec.BaseURL, &rec.APIKeyEnc, &enabled, &rec.CreatedAt, &rec.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.Protocol = normalizeProtocolLoose(rec.Protocol)
	rec.Enabled = enabled != 0
	return &rec, nil
}

func (a *App) llmChannelViewFromRecord(rec llmChannelRecord, models []LLMModelView) LLMChannelView {
	if models == nil {
		models = []LLMModelView{}
	}
	return LLMChannelView{
		ID: rec.ID, Name: rec.Name, Protocol: normalizeProtocolLoose(rec.Protocol), BaseURL: rec.BaseURL,
		APIKeySet: rec.APIKeyEnc != "", APIKeyTail: keyTailFromEnc(a, rec.APIKeyEnc),
		Enabled: rec.Enabled, Models: models, CreatedAt: rec.CreatedAt, UpdatedAt: rec.UpdatedAt,
	}
}

func (a *App) listLLMChannels() ([]LLMChannelView, error) {
	rows, err := a.db.Query(`SELECT id, name, protocol, base_url, api_key_enc, enabled, created_at, updated_at FROM llm_channels ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	channels := []llmChannelRecord{}
	for rows.Next() {
		var rec llmChannelRecord
		var enabled int
		if err := rows.Scan(&rec.ID, &rec.Name, &rec.Protocol, &rec.BaseURL, &rec.APIKeyEnc, &enabled, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
			_ = rows.Close()
			return nil, err
		}
		rec.Protocol = normalizeProtocolLoose(rec.Protocol)
		rec.Enabled = enabled != 0
		channels = append(channels, rec)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()
	models, err := a.listLLMModels()
	if err != nil {
		return nil, err
	}
	byChannel := map[int64][]LLMModelView{}
	for _, model := range models {
		if model.ChannelID > 0 {
			byChannel[model.ChannelID] = append(byChannel[model.ChannelID], model)
		}
	}
	out := make([]LLMChannelView, 0, len(channels))
	for _, rec := range channels {
		out = append(out, a.llmChannelViewFromRecord(rec, byChannel[rec.ID]))
	}
	return out, nil
}

func (a *App) saveLLMChannel(body map[string]any, editingID *int64) (LLMChannelView, error) {
	var existing *llmChannelRecord
	if editingID != nil {
		rec, err := a.getLLMChannelByID(*editingID)
		if err != nil {
			return LLMChannelView{}, err
		}
		if rec == nil {
			return LLMChannelView{}, notFound()
		}
		existing = rec
	}
	protocol := LLMProtocolOpenAICompatible
	name := ""
	base := ""
	keyEnc := ""
	enabled := true
	if existing != nil {
		protocol, name, base, keyEnc, enabled = normalizeProtocolLoose(existing.Protocol), existing.Name, existing.BaseURL, existing.APIKeyEnc, existing.Enabled
	}
	if v, ok := body["protocol"].(string); ok {
		p, err := normalizeLLMProtocol(v)
		if err != nil {
			return LLMChannelView{}, err
		}
		protocol = p
	}
	if v, ok := body["name"].(string); ok {
		name = strings.TrimSpace(v)
	}
	if v, ok := body["base_url"].(string); ok {
		base = v
	}
	if v, ok := body["enabled"].(bool); ok {
		enabled = v
	}
	var err error
	base, err = normalizeLLMBaseURL(base)
	if err != nil {
		return LLMChannelView{}, err
	}
	if utf8.RuneCountInString(name) > 80 {
		return LLMChannelView{}, invalidBody(map[string]any{"path": "name", "message": "渠道名称过长（最多 80 字）"})
	}
	if name == "" {
		name = channelNameFallback("", base)
	}
	if rawKey, ok := body["api_key"].(string); ok && strings.TrimSpace(rawKey) != "" {
		enc, err := a.encryptToken(strings.TrimSpace(rawKey))
		if err != nil {
			return LLMChannelView{}, apiErr(500, "token_enc_key_unavailable", "服务端加密密钥不可用：请确认 <DATA_DIR>/token-enc.key 可读写。")
		}
		keyEnc = enc
	}
	if keyEnc == "" {
		return LLMChannelView{}, invalidBody(map[string]any{"path": "api_key", "message": "首次配置渠道必须填写 API Key"})
	}
	now := nowIso()
	tx, err := a.db.Begin()
	if err != nil {
		return LLMChannelView{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var channelID int64
	if editingID == nil {
		res, err := tx.Exec(`INSERT INTO llm_channels (name, protocol, base_url, api_key_enc, enabled, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, name, protocol, base, keyEnc, boolToInt(enabled), now, now)
		if err != nil {
			return LLMChannelView{}, err
		}
		channelID, err = res.LastInsertId()
		if err != nil {
			return LLMChannelView{}, err
		}
	} else {
		channelID = *editingID
		if _, err := tx.Exec(`UPDATE llm_channels SET name=?, protocol=?, base_url=?, api_key_enc=?, enabled=?, updated_at=? WHERE id=?`,
			name, protocol, base, keyEnc, boolToInt(enabled), now, channelID); err != nil {
			return LLMChannelView{}, err
		}
		// Keep redundant model columns in sync for legacy compatibility queries.
		if _, err := tx.Exec(`UPDATE llm_models SET protocol=?, base_url=?, api_key_enc=?, updated_at=? WHERE channel_id=?`,
			protocol, base, keyEnc, now, channelID); err != nil {
			return LLMChannelView{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return LLMChannelView{}, err
	}
	channels, err := a.listLLMChannels()
	if err != nil {
		return LLMChannelView{}, err
	}
	for _, channel := range channels {
		if channel.ID == channelID {
			return channel, nil
		}
	}
	return LLMChannelView{}, notFound()
}

func (a *App) deleteLLMChannel(id int64) error {
	rec, err := a.getLLMChannelByID(id)
	if err != nil {
		return err
	}
	if rec == nil {
		return notFound()
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`UPDATE llm_conversations SET model_id = NULL WHERE model_id IN (SELECT id FROM llm_models WHERE channel_id = ?)`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM llm_models WHERE channel_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM llm_channels WHERE id = ?`, id); err != nil {
		return err
	}
	if err := ensureDefaultLLMModelTx(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func ensureDefaultLLMModelTx(tx *sql.Tx) error {
	var total int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM llm_models`).Scan(&total); err != nil {
		return err
	}
	if total == 0 {
		_, err := tx.Exec(`DELETE FROM llm_config WHERE id = 1`)
		return err
	}
	var defaults int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM llm_models WHERE is_default = 1`).Scan(&defaults); err != nil {
		return err
	}
	if defaults == 0 {
		if _, err := tx.Exec(`UPDATE llm_models SET is_default = 1 WHERE id = (SELECT m.id FROM llm_models m LEFT JOIN llm_channels c ON c.id = m.channel_id WHERE (m.channel_id IS NULL OR c.enabled = 1) ORDER BY m.id ASC LIMIT 1)`); err != nil {
			return err
		}
	}
	return nil
}

func ensureLLMChannelTx(tx *sql.Tx, name, protocol, base, keyEnc, now string) (int64, error) {
	var id int64
	err := tx.QueryRow(`SELECT id FROM llm_channels WHERE protocol = ? AND base_url = ? AND api_key_enc = ? ORDER BY id ASC LIMIT 1`,
		protocol, base, keyEnc).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	res, err := tx.Exec(`INSERT INTO llm_channels (name, protocol, base_url, api_key_enc, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, 1, ?, ?)`, channelNameFallback(name, base), protocol, base, keyEnc, now, now)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (a *App) saveLLMModel(body map[string]any, editingID *int64) (LLMModelView, error) {
	var existing *llmConfigRecord
	var existingDefault bool
	if editingID != nil {
		rec, err := a.getLLMModelByID(*editingID)
		if err != nil {
			return LLMModelView{}, err
		}
		if rec == nil {
			return LLMModelView{}, notFound()
		}
		existing = rec
		var isDefault int
		if err := a.db.QueryRow(`SELECT is_default FROM llm_models WHERE id = ?`, *editingID).Scan(&isDefault); err != nil {
			return LLMModelView{}, err
		}
		existingDefault = isDefault != 0
	}
	settings := a.getLLMTemperatureSettings()
	protocol := LLMProtocolOpenAICompatible
	base := ""
	model := ""
	name := ""
	temp := settings.DefaultTemperature
	tempCustom := false
	keyEnc := ""
	isDefault := false
	channelID := int64(0)
	if existing != nil {
		protocol, base, model, name, temp, tempCustom, keyEnc = normalizeProtocolLoose(existing.Protocol), existing.BaseURL, existing.Model, existing.Name, existing.Temperature, existing.TemperatureCustom, existing.APIKeyEnc
		isDefault = existingDefault
		channelID = existing.ChannelID
	}
	if v, ok := body["channel_id"]; ok && v != nil {
		if f, ok := v.(float64); ok && f == float64(int64(f)) && f >= 1 {
			channelID = int64(f)
		} else if i, ok := v.(int64); ok && i >= 1 {
			channelID = i
		} else {
			return LLMModelView{}, invalidBody(map[string]any{"path": "channel_id", "message": "channel_id 必须是正整数"})
		}
	}
	var channel *llmChannelRecord
	if channelID > 0 {
		ch, err := a.getLLMChannelByID(channelID)
		if err != nil {
			return LLMModelView{}, err
		}
		if ch == nil {
			return LLMModelView{}, invalidBody(map[string]any{"path": "channel_id", "message": "所属渠道不存在"})
		}
		channel = ch
		protocol, base, keyEnc = normalizeProtocolLoose(ch.Protocol), ch.BaseURL, ch.APIKeyEnc
	} else {
		if v, ok := body["protocol"].(string); ok {
			p, err := normalizeLLMProtocol(v)
			if err != nil {
				return LLMModelView{}, err
			}
			protocol = p
		}
		if v, ok := body["base_url"].(string); ok {
			base = v
		}
		if rawKey, ok := body["api_key"].(string); ok && strings.TrimSpace(rawKey) != "" {
			enc, err := a.encryptToken(strings.TrimSpace(rawKey))
			if err != nil {
				return LLMModelView{}, apiErr(500, "token_enc_key_unavailable", "服务端加密密钥不可用：请确认 <DATA_DIR>/token-enc.key 可读写。")
			}
			keyEnc = enc
		}
	}
	if v, ok := body["model"].(string); ok {
		model = strings.TrimSpace(v)
	}
	if v, ok := body["name"].(string); ok {
		name = strings.TrimSpace(v)
	}
	if v, ok := body["temperature"]; ok {
		if v == nil {
			tempCustom = false
		} else if f, ok := v.(float64); ok {
			if err := validateLLMTemperature(settings, f); err != nil {
				return LLMModelView{}, err
			}
			temp = f
			tempCustom = true
		} else {
			return LLMModelView{}, invalidBody(map[string]any{"path": "temperature", "message": "必须是数字或 null（跟随全局默认）"})
		}
	}
	if v, ok := body["temperature_custom"].(bool); ok {
		if v {
			if !tempCustom {
				temp = settings.DefaultTemperature
			}
			tempCustom = true
		} else {
			tempCustom = false
		}
	}
	if tempCustom {
		if err := validateLLMTemperature(settings, temp); err != nil {
			return LLMModelView{}, err
		}
	} else {
		temp = settings.DefaultTemperature
	}
	if v, ok := body["is_default"].(bool); ok {
		isDefault = v
	}
	var err error
	base, err = normalizeLLMBaseURL(base)
	if err != nil {
		return LLMModelView{}, err
	}
	if model == "" {
		return LLMModelView{}, invalidBody(map[string]any{"path": "model", "message": "模型名不能为空"})
	}
	if utf8.RuneCountInString(model) > 200 {
		return LLMModelView{}, invalidBody(map[string]any{"path": "model", "message": "模型名过长（最多 200 字）"})
	}
	if name == "" {
		name = model
	}
	if utf8.RuneCountInString(name) > 80 {
		return LLMModelView{}, invalidBody(map[string]any{"path": "name", "message": "模型名称过长（最多 80 字）"})
	}
	if keyEnc == "" {
		return LLMModelView{}, invalidBody(map[string]any{"path": "api_key", "message": "首次配置必须填写 API Key"})
	}
	now := nowIso()
	tx, err := a.db.Begin()
	if err != nil {
		return LLMModelView{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if channelID == 0 {
		// Legacy flat API: automatically create or reuse a channel matching protocol/base_url/key.
		cid, err := ensureLLMChannelTx(tx, name, protocol, base, keyEnc, now)
		if err != nil {
			return LLMModelView{}, err
		}
		channelID = cid
	}
	_ = channel
	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM llm_models`).Scan(&count); err != nil {
		return LLMModelView{}, err
	}
	if editingID == nil && count == 0 {
		isDefault = true
	}
	if isDefault {
		if _, err := tx.Exec(`UPDATE llm_models SET is_default = 0`); err != nil {
			return LLMModelView{}, err
		}
	}
	var modelID int64
	if editingID == nil {
		res, err := tx.Exec(`INSERT INTO llm_models (name, protocol, base_url, model, api_key_enc, temperature, temperature_custom, is_default, channel_id, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, name, protocol, base, model, keyEnc, temp, boolToInt(tempCustom), boolToInt(isDefault), channelID, now, now)
		if err != nil {
			return LLMModelView{}, err
		}
		modelID, err = res.LastInsertId()
		if err != nil {
			return LLMModelView{}, err
		}
	} else {
		modelID = *editingID
		if _, err := tx.Exec(`UPDATE llm_models SET name=?, protocol=?, base_url=?, model=?, api_key_enc=?, temperature=?, temperature_custom=?, is_default=?, channel_id=?, updated_at=? WHERE id=?`,
			name, protocol, base, model, keyEnc, temp, boolToInt(tempCustom), boolToInt(isDefault), channelID, now, modelID); err != nil {
			return LLMModelView{}, err
		}
	}
	if err := ensureDefaultLLMModelTx(tx); err != nil {
		return LLMModelView{}, err
	}
	if err := tx.Commit(); err != nil {
		return LLMModelView{}, err
	}
	return a.getLLMModelView(modelID)
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func (a *App) setDefaultLLMModel(id int64) (LLMModelView, error) {
	rec, err := a.getLLMModelByID(id)
	if err != nil {
		return LLMModelView{}, err
	}
	if rec == nil {
		return LLMModelView{}, notFound()
	}
	tx, err := a.db.Begin()
	if err != nil {
		return LLMModelView{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`UPDATE llm_models SET is_default = 0`); err != nil {
		return LLMModelView{}, err
	}
	if _, err := tx.Exec(`UPDATE llm_models SET is_default = 1, updated_at = ? WHERE id = ?`, nowIso(), id); err != nil {
		return LLMModelView{}, err
	}
	if err := tx.Commit(); err != nil {
		return LLMModelView{}, err
	}
	return a.getLLMModelView(id)
}

func (a *App) deleteLLMModel(id int64) error {
	rec, err := a.getLLMModelByID(id)
	if err != nil {
		return err
	}
	if rec == nil {
		return notFound()
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM llm_models WHERE id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE llm_conversations SET model_id = NULL WHERE model_id = ?`, id); err != nil {
		return err
	}
	if err := ensureDefaultLLMModelTx(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (a *App) saveLLMConfig(body map[string]any) (LLMConfigView, error) {
	existing, err := a.getLegacyLLMConfig()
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
	settings := a.getLLMTemperatureSettings()
	temp := settings.DefaultTemperature
	if existing != nil {
		temp = existing.Temperature
	}
	if v, ok := body["temperature"].(float64); ok {
		if err := validateLLMTemperature(settings, v); err != nil {
			return LLMConfigView{}, err
		}
		temp = v
	}
	protocol := LLMProtocolOpenAICompatible
	if existing != nil {
		protocol = normalizeProtocolLoose(existing.Protocol)
	}
	if v, ok := body["protocol"].(string); ok {
		p, err := normalizeLLMProtocol(v)
		if err != nil {
			return LLMConfigView{}, err
		}
		protocol = p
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
	now := nowIso()
	tx, err := a.db.Begin()
	if err != nil {
		return LLMConfigView{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`INSERT INTO llm_config (id, base_url, model, api_key_enc, temperature, updated_at)
		VALUES (1, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET base_url=excluded.base_url, model=excluded.model,
		api_key_enc=excluded.api_key_enc, temperature=excluded.temperature, updated_at=excluded.updated_at`,
		base, model, keyEnc, temp, now); err != nil {
		return LLMConfigView{}, err
	}
	// Keep the legacy single-config endpoint consistent with the default channel/model row.
	var modelID, channelID int64
	err = tx.QueryRow(`SELECT m.id, COALESCE(m.channel_id, 0) FROM llm_models m WHERE m.is_default = 1 ORDER BY m.id ASC LIMIT 1`).Scan(&modelID, &channelID)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRow(`SELECT m.id, COALESCE(m.channel_id, 0) FROM llm_models m ORDER BY m.id ASC LIMIT 1`).Scan(&modelID, &channelID)
	}
	if errors.Is(err, sql.ErrNoRows) {
		channelID, err = ensureLLMChannelTx(tx, model, protocol, base, keyEnc, now)
		if err != nil {
			return LLMConfigView{}, err
		}
		if _, err := tx.Exec(`INSERT INTO llm_models (name, protocol, base_url, model, api_key_enc, temperature, temperature_custom, is_default, channel_id, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, 1, 1, ?, ?, ?)`, model, protocol, base, model, keyEnc, temp, channelID, now, now); err != nil {
			return LLMConfigView{}, err
		}
	} else if err != nil {
		return LLMConfigView{}, err
	} else {
		if channelID == 0 {
			channelID, err = ensureLLMChannelTx(tx, model, protocol, base, keyEnc, now)
			if err != nil {
				return LLMConfigView{}, err
			}
		} else {
			if _, err := tx.Exec(`UPDATE llm_channels SET protocol=?, base_url=?, api_key_enc=?, updated_at=? WHERE id=?`,
				protocol, base, keyEnc, now, channelID); err != nil {
				return LLMConfigView{}, err
			}
		}
		if _, err := tx.Exec(`UPDATE llm_models SET protocol=?, base_url=?, model=?, api_key_enc=?, temperature=?, temperature_custom=1, is_default=1, channel_id=?, updated_at=? WHERE id=?`,
			protocol, base, model, keyEnc, temp, channelID, now, modelID); err != nil {
			return LLMConfigView{}, err
		}
		if _, err := tx.Exec(`UPDATE llm_models SET is_default = CASE WHEN id = ? THEN 1 ELSE 0 END`, modelID); err != nil {
			return LLMConfigView{}, err
		}
	}
	if err := tx.Commit(); err != nil {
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

func anthropicEndpoint(base string) string {
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(b, "/messages") {
		return b
	}
	if strings.HasSuffix(b, "/v1") {
		return b + "/messages"
	}
	return b + "/v1/messages"
}

func llmEndpointFor(protocol, base string) string {
	if normalizeProtocolLoose(protocol) == LLMProtocolAnthropic {
		return anthropicEndpoint(base)
	}
	return llmEndpoint(base)
}

func setLLMHeaders(req *http.Request, protocol, key string) {
	if normalizeProtocolLoose(protocol) == LLMProtocolAnthropic {
		req.Header.Set("x-api-key", key)
		req.Header.Set("anthropic-version", "2023-06-01")
		return
	}
	req.Header.Set("Authorization", "Bearer "+key)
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

const defaultAssistantSystemPrompt = `你是 PromptManager 的 AI 管理助手。你可以通过工具读取与管理提示词、文件夹、标签、版本和统计。先读取当前状态拿到准确 id，再执行修改；回答简洁、使用中文。字段语义非常重要：用户提示词 user_prompt 是唯一会被复制给 agent 执行的提示词，必须完整、自包含，包含角色、任务、约束、输出格式与 {{变量}} 占位（变量名与正文一致），绝不能写「按系统提示」「按 system_prompt」之类依赖其它字段的话；创建提示词时必须把所有实际执行要求都写进 user_prompt。系统不保存独立的「优化说明」字段；所有优化要求只以用户在本次对话里说的内容为准，并且每次修改都必须保证 user_prompt 自身完整自包含。notes 写用途、使用方法与示例。每次调用 prompt_create 或 prompt_update 都必须通过 change_note 用一句简短中文（不超过 30 字）说明本次创建/修改主要做了什么，便于版本历史追溯。用户指定文件夹或标签时复用已有项或先创建再关联；完成后可用 prompt_render 验证 user_prompt 的变量；变量语法必须准确掌握：普通变量写作 {{变量名}}；带默认值写作 {{变量名 | default(默认值)}}。**变量名只能由 1–64 位 Unicode 字母、数字、下划线（_）或连字符（-）组成，变量名内部绝对不能包含空格、点号、斜杠、括号或其它标点**（花括号内变量名两侧也建议不写空格）；需要多个词时请用下划线连接，例如写 {{目标_技能}}、{{数据库类型}}、{{user_name}}，不要写 {{目标 技能}}；含空格或非法字符的占位符不会被识别为变量，会原样输出且不会出现在 variables/defaults/missing 中。其它规则：只支持 default 过滤器，竖线也可转义写成 \|；默认值是字面文本，内部不再解析占位符；两端成对引号会剥掉并保留引号内空白，同时把字面 \n 转为真实换行，如 default("第一行\n第二行")；default() 是空串；{{x | upper}}、{{x | default}} 等未识别写法不是变量、按字面输出。渲染时用户提供值（包括空串）优先，未提供或非字符串才回落默认值，否则原样保留；prompt_get 返回的 variables/defaults 与 prompt_render 的 missing 都遵循这套语法；创建或修改提示词时正确使用并保留变量与默认值写法，除非用户明确要求才增删默认值。不要重复调用完全相同的查询工具。破坏性操作会由系统弹出确认，尚未得到工具结果前不要声称操作已完成。`

const defaultBoundPromptTemplate = `当前对话明确绑定到提示词 id={{prompt_id}}「{{prompt_title}}」。用户的要求默认针对这条提示词，且当前对话里用户最新提出的要求优先级最高：执行修改前先调用 prompt_get 读取它的最新内容，修改时调用 prompt_update 并传 id={{prompt_id}} 与简短的 change_note（不超过 30 字说明本次改了什么），只修改需要改动的字段并保留其它内容；除非用户明确要求新建，否则不要另建一条。修改时务必保证 user_prompt 自包含完整（角色/任务/约束/输出格式/变量都在 user_prompt 内，不引用其它字段）；如果旧 user_prompt 里写了「按系统提示」之类依赖其它字段的话，请把这些执行要求合并进 user_prompt。变量语法同样要严格保留：普通变量 {{变量名}} 或带默认值 {{变量名 | default(默认值)}}；变量名只能由 1–64 位 Unicode 字母、数字、下划线（_）或连字符（-）组成，变量名内部绝对不能包含空格、点号、斜杠、括号或其它标点（多词用下划线连接，如 {{目标_技能}}、{{数据库类型}}、{{user_name}}，不要写 {{目标 技能}}）；只支持 default 过滤器，可加引号保留空白并支持字面 \n 表示换行，竖线可写 \|；不要改成其它过滤器，也不要把默认值展开成固定文本，除非用户明确要求；如发现原有变量名含空格或非法字符，应改为下划线连接的合法变量名并同步更新正文引用；修改前可参考 prompt_get 返回的 defaults。一切以用户本次对话要求为准。`

const (
	defaultConversationRetentionDays  = 90
	defaultMaxMessagesPerConversation = 200
	defaultGeneralSuggestions         = "帮我创建一个代码审查提示词，包含 language 和 code 两个变量\n列出我最近更新过的提示词"
	defaultBoundSuggestions           = "优化这条提示词的表达，使它更清晰\n把角色、规则和输出格式补全到用户提示词\n精简用户提示词但保留关键要求"
	maxChatSuggestionLines            = 20
	maxChatSuggestionLength           = 200
)

// splitChatSuggestions 把按行存储的快捷提示词拆成数组（去空白行与首尾空白）。
func splitChatSuggestions(raw string) []string {
	out := []string{}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// parseChatSuggestions 解析快捷提示词配置：接受字符串数组或按行分隔的文本。
func parseChatSuggestions(value any, field string) ([]string, error) {
	var rawLines []string
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			line, ok := item.(string)
			if !ok {
				return nil, invalidBody(map[string]any{"path": field, "message": "快捷提示词列表只能包含字符串"})
			}
			rawLines = append(rawLines, line)
		}
	case []string:
		rawLines = typed
	case string:
		rawLines = strings.Split(strings.ReplaceAll(typed, "\r\n", "\n"), "\n")
	default:
		return nil, invalidBody(map[string]any{"path": field, "message": "快捷提示词必须是字符串数组或按行分隔的文本"})
	}
	out := []string{}
	for _, line := range rawLines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if len([]rune(trimmed)) > maxChatSuggestionLength {
			return nil, invalidBody(map[string]any{"path": field, "message": fmt.Sprintf("每条快捷提示词最多 %d 个字", maxChatSuggestionLength)})
		}
		out = append(out, trimmed)
	}
	if len(out) > maxChatSuggestionLines {
		return nil, invalidBody(map[string]any{"path": field, "message": fmt.Sprintf("快捷提示词最多保存 %d 条", maxChatSuggestionLines)})
	}
	return out, nil
}

type assistantSettings struct {
	SystemPrompt               string
	BoundPromptTemplate        string
	GeneralSuggestions         string
	BoundSuggestions           string
	ConversationRetentionDays  int
	MaxMessagesPerConversation int
	UpdatedAt                  string
}

type AssistantSettingsView struct {
	SystemPrompt                      string   `json:"system_prompt"`
	BoundPromptTemplate               string   `json:"bound_prompt_template"`
	GeneralSuggestions                []string `json:"general_suggestions"`
	BoundSuggestions                  []string `json:"bound_suggestions"`
	DefaultSystemPrompt               string   `json:"default_system_prompt"`
	DefaultBoundPromptTemplate        string   `json:"default_bound_prompt_template"`
	DefaultGeneralSuggestions         []string `json:"default_general_suggestions"`
	DefaultBoundSuggestions           []string `json:"default_bound_suggestions"`
	ConversationRetentionDays         int      `json:"conversation_retention_days"`
	MaxMessagesPerConversation        int      `json:"max_messages_per_conversation"`
	DefaultConversationRetentionDays  int      `json:"default_conversation_retention_days"`
	DefaultMaxMessagesPerConversation int      `json:"default_max_messages_per_conversation"`
	UpdatedAt                         string   `json:"updated_at"`
}

func (a *App) getAssistantSettings() assistantSettings {
	settings := assistantSettings{
		SystemPrompt:               defaultAssistantSystemPrompt,
		BoundPromptTemplate:        defaultBoundPromptTemplate,
		GeneralSuggestions:         defaultGeneralSuggestions,
		BoundSuggestions:           defaultBoundSuggestions,
		ConversationRetentionDays:  defaultConversationRetentionDays,
		MaxMessagesPerConversation: defaultMaxMessagesPerConversation,
	}
	var prompt, bound, generalSuggestions, boundSuggestions, updated string
	var retention, maxMessages int
	if err := a.db.QueryRow(`SELECT system_prompt, bound_prompt_template, general_suggestions, bound_suggestions, conversation_retention_days, max_messages_per_conversation, updated_at FROM ai_assistant_settings WHERE id = 1`).
		Scan(&prompt, &bound, &generalSuggestions, &boundSuggestions, &retention, &maxMessages, &updated); err == nil {
		if strings.TrimSpace(prompt) != "" {
			settings.SystemPrompt = prompt
		}
		settings.BoundPromptTemplate = bound
		settings.GeneralSuggestions = generalSuggestions
		settings.BoundSuggestions = boundSuggestions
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
		GeneralSuggestions:  splitChatSuggestions(s.GeneralSuggestions),
		BoundSuggestions:    splitChatSuggestions(s.BoundSuggestions),
		DefaultSystemPrompt: defaultAssistantSystemPrompt, DefaultBoundPromptTemplate: defaultBoundPromptTemplate,
		DefaultGeneralSuggestions: splitChatSuggestions(defaultGeneralSuggestions),
		DefaultBoundSuggestions:   splitChatSuggestions(defaultBoundSuggestions),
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
	generalSuggestions := cur.GeneralSuggestions
	boundSuggestions := cur.BoundSuggestions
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
	if v, ok := body["general_suggestions"]; ok {
		lines, err := parseChatSuggestions(v, "general_suggestions")
		if err != nil {
			return AssistantSettingsView{}, err
		}
		generalSuggestions = strings.Join(lines, "\n")
	}
	if v, ok := body["bound_suggestions"]; ok {
		lines, err := parseChatSuggestions(v, "bound_suggestions")
		if err != nil {
			return AssistantSettingsView{}, err
		}
		boundSuggestions = strings.Join(lines, "\n")
	}
	now := nowIso()
	_, err := a.db.Exec(`INSERT INTO ai_assistant_settings (id, system_prompt, bound_prompt_template, general_suggestions, bound_suggestions, conversation_retention_days, max_messages_per_conversation, updated_at)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET system_prompt=excluded.system_prompt,
		bound_prompt_template=excluded.bound_prompt_template,
		general_suggestions=excluded.general_suggestions,
		bound_suggestions=excluded.bound_suggestions,
		conversation_retention_days=excluded.conversation_retention_days,
		max_messages_per_conversation=excluded.max_messages_per_conversation, updated_at=excluded.updated_at`,
		systemPrompt, boundTemplate, generalSuggestions, boundSuggestions, retentionDays, maxMessages, now)
	if err != nil {
		return AssistantSettingsView{}, err
	}
	return a.assistantSettingsView(), nil
}

func (a *App) testLLM(body map[string]any) (map[string]any, error) {
	var rec *llmConfigRecord
	if rawChannel, ok := body["channel_id"].(float64); ok && rawChannel >= 1 {
		ch, err := a.getLLMChannelByID(int64(rawChannel))
		if err != nil {
			return nil, err
		}
		if ch == nil {
			return map[string]any{"ok": false, "message": "要测试的渠道不存在，请刷新后重试。"}, nil
		}
		rec = &llmConfigRecord{
			Name: ch.Name, Protocol: ch.Protocol, BaseURL: ch.BaseURL, APIKeyEnc: ch.APIKeyEnc,
			Temperature: 0.2, ChannelID: ch.ID, ChannelName: ch.Name, ChannelEnabled: ch.Enabled,
		}
	} else if rawID, ok := body["model_id"].(float64); ok && rawID >= 1 {
		found, err := a.getLLMModelByID(int64(rawID))
		if err != nil {
			return nil, err
		}
		if found == nil {
			return map[string]any{"ok": false, "message": "要测试的模型配置不存在，请刷新后重试。"}, nil
		}
		rec = found
	} else {
		found, err := a.getLLMConfig()
		if err != nil {
			return nil, err
		}
		rec = found
	}
	settings := a.getLLMTemperatureSettings()
	base, model, key, protocol := "", "", "", LLMProtocolOpenAICompatible
	temp := settings.DefaultTemperature
	if rec != nil {
		base, model, protocol = rec.BaseURL, rec.Model, normalizeProtocolLoose(rec.Protocol)
		temp = effectiveLLMTemperature(*rec, settings)
		if plain, err := a.decryptToken(rec.APIKeyEnc); err == nil {
			key = plain
		}
	}
	if v, ok := body["temperature"].(float64); ok {
		if err := validateLLMTemperature(settings, v); err != nil {
			return map[string]any{"ok": false, "message": fmt.Sprintf("温度必须在 %g 到 %g 之间。", settings.MinTemperature, settings.MaxTemperature)}, nil
		}
		temp = v
	}
	if v, ok := body["protocol"].(string); ok && strings.TrimSpace(v) != "" {
		p, err := normalizeLLMProtocol(v)
		if err != nil {
			return map[string]any{"ok": false, "message": "协议类型不正确：仅支持 OpenAI 兼容或 Anthropic Messages。"}, nil
		}
		protocol = p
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
	base, err := normalizeLLMBaseURL(base)
	if err != nil {
		return map[string]any{"ok": false, "message": "Base URL 格式不正确。"}, nil
	}
	var payload map[string]any
	if protocol == LLMProtocolAnthropic {
		payload = map[string]any{
			"model": model, "max_tokens": 8, "temperature": temp,
			"messages": []map[string]any{{"role": "user", "content": "ping"}},
		}
	} else {
		payload = map[string]any{
			"model":       model,
			"temperature": temp,
			"max_tokens":  8,
			"messages":    []map[string]any{{"role": "user", "content": "ping"}},
		}
	}
	raw, _ := json.Marshal(payload)
	start := time.Now()
	req, err := http.NewRequest(http.MethodPost, llmEndpointFor(protocol, base), bytes.NewReader(raw))
	if err != nil {
		return map[string]any{"ok": false, "message": "模型接口地址不正确。"}, nil
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	setLLMHeaders(req, protocol, key)
	client := &http.Client{Timeout: 25 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return map[string]any{"ok": false, "message": "无法连接模型服务：" + err.Error()}, nil
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	latency := time.Since(start).Milliseconds()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return map[string]any{"ok": false, "message": llmHTTPError(resp.StatusCode, string(respBody)), "latency_ms": latency, "protocol": protocol, "endpoint": llmEndpointFor(protocol, base)}, nil
	}
	return map[string]any{"ok": true, "message": "连接成功，模型已响应。", "model": model, "protocol": protocol, "endpoint": llmEndpointFor(protocol, base), "latency_ms": latency}, nil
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
		(SELECT COUNT(*) FROM llm_messages m WHERE m.conversation_id = c.id), c.model_id, lm.name, c.temperature
		FROM llm_conversations c LEFT JOIN prompts p ON p.id = c.prompt_id LEFT JOIN llm_models lm ON lm.id = c.model_id`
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
		var mid sql.NullInt64
		var mname sql.NullString
		var temp sql.NullFloat64
		if rows.Scan(&c.ID, &c.Title, &c.CreatedAt, &c.UpdatedAt, &pid, &ptitle, &c.MessageCount, &mid, &mname, &temp) == nil {
			c.PromptID = nullInt(pid)
			c.PromptTitle = nullStr(ptitle)
			c.ModelID = nullInt(mid)
			c.ModelName = nullStr(mname)
			if temp.Valid {
				v := temp.Float64
				c.Temperature = &v
			}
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
	if normalizeProtocolLoose(rec.Protocol) == LLMProtocolAnthropic {
		return a.callAnthropicStream(rec, messages, onDelta, onToolCallPartial)
	}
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

func anthropicToolsPayload(tools []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		fn, _ := t["function"].(map[string]any)
		if fn == nil {
			continue
		}
		out = append(out, map[string]any{
			"name": fn["name"], "description": fn["description"], "input_schema": fn["parameters"],
		})
	}
	return out
}

func asToolCalls(v any) []llmToolCall {
	switch calls := v.(type) {
	case []llmToolCall:
		return calls
	case []map[string]any:
		raw, _ := json.Marshal(calls)
		var out []llmToolCall
		_ = json.Unmarshal(raw, &out)
		return out
	default:
		raw, _ := json.Marshal(v)
		var out []llmToolCall
		_ = json.Unmarshal(raw, &out)
		return out
	}
}

// convertAnthropicMessages converts internal OpenAI-style message maps into Anthropic Messages API payload.
func convertAnthropicMessages(messages []map[string]any) (string, []map[string]any) {
	var systemParts []string
	out := []map[string]any{}
	appendBlocks := func(role string, blocks []map[string]any) {
		if len(blocks) == 0 {
			return
		}
		if n := len(out); n > 0 && out[n-1]["role"] == role {
			existing, _ := out[n-1]["content"].([]map[string]any)
			out[n-1]["content"] = append(existing, blocks...)
			return
		}
		out = append(out, map[string]any{"role": role, "content": blocks})
	}
	for _, m := range messages {
		role, _ := m["role"].(string)
		content, _ := m["content"].(string)
		switch role {
		case "system":
			if strings.TrimSpace(content) != "" {
				systemParts = append(systemParts, content)
			}
		case "user":
			appendBlocks("user", []map[string]any{{"type": "text", "text": content}})
		case "assistant":
			blocks := []map[string]any{}
			if strings.TrimSpace(content) != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": content})
			}
			for _, tc := range asToolCalls(m["tool_calls"]) {
				blocks = append(blocks, map[string]any{
					"type": "tool_use", "id": tc.ID, "name": tc.Function.Name, "input": parseArgs(tc.Function.Arguments),
				})
			}
			if len(blocks) == 0 {
				blocks = append(blocks, map[string]any{"type": "text", "text": ""})
			}
			appendBlocks("assistant", blocks)
		case "tool":
			callID, _ := m["tool_call_id"].(string)
			appendBlocks("user", []map[string]any{{"type": "tool_result", "tool_use_id": callID, "content": content}})
		}
	}
	return strings.Join(systemParts, "\n\n"), out
}

func (a *App) callAnthropicStream(rec llmConfigRecord, messages []map[string]any, onDelta func(string), onToolCallPartial func()) (llmStreamResult, error) {
	key, err := a.decryptToken(rec.APIKeyEnc)
	if err != nil {
		return llmStreamResult{}, apiErr(500, "token_enc_key_unavailable", "模型 API Key 解密失败，请检查 <DATA_DIR>/token-enc.key 或重新配置模型。")
	}
	system, converted := convertAnthropicMessages(messages)
	payload := map[string]any{
		"model":       rec.Model,
		"max_tokens":  4096,
		"temperature": rec.Temperature,
		"messages":    converted,
		"stream":      true,
	}
	if system != "" {
		payload["system"] = system
	}
	tools := anthropicToolsPayload(a.llmToolsPayload())
	if len(tools) > 0 {
		payload["tools"] = tools
		payload["tool_choice"] = map[string]any{"type": "auto"}
	}
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, anthropicEndpoint(rec.BaseURL), bytes.NewReader(raw))
	if err != nil {
		return llmStreamResult{}, apiErr(400, "invalid_llm_config", "模型 Base URL 不正确。")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream, application/json")
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("x-api-key", key)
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
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		var parsed struct {
			Content []struct {
				Type  string          `json:"type"`
				Text  string          `json:"text"`
				ID    string          `json:"id"`
				Name  string          `json:"name"`
				Input json.RawMessage `json:"input"`
			} `json:"content"`
			Error any `json:"error"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			return llmStreamResult{}, &AppError{Status: 502, Code: "llm_upstream", Message: "模型服务返回了无法解析的响应。"}
		}
		result := llmStreamResult{}
		for _, block := range parsed.Content {
			switch block.Type {
			case "text":
				if block.Text != "" {
					result.Content += block.Text
					if onDelta != nil {
						onDelta(block.Text)
					}
				}
			case "tool_use":
				args := strings.TrimSpace(string(block.Input))
				if args == "" || args == "null" {
					args = "{}"
				}
				tc := llmToolCall{ID: block.ID, Type: "function"}
				if tc.ID == "" {
					tc.ID = "call_" + randomToken(6)
				}
				tc.Function.Name = block.Name
				tc.Function.Arguments = args
				result.ToolCalls = append(result.ToolCalls, tc)
			}
		}
		if result.Content == "" && len(result.ToolCalls) == 0 {
			return llmStreamResult{}, &AppError{Status: 502, Code: "llm_upstream", Message: "模型服务没有返回任何结果。"}
		}
		return result, nil
	}
	result := llmStreamResult{}
	type partialBlock struct {
		kind, id, name string
		args           strings.Builder
	}
	blocks := map[int]*partialBlock{}
	order := []int{}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var event struct {
			Type    string `json:"type"`
			Index   int    `json:"index"`
			Message struct {
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"message"`
			ContentBlock struct {
				Type string `json:"type"`
				Text string `json:"text"`
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"content_block"`
			Delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				PartialJSON string `json:"partial_json"`
			} `json:"delta"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			continue
		}
		switch event.Type {
		case "content_block_start":
			pb := &partialBlock{kind: event.ContentBlock.Type, id: event.ContentBlock.ID, name: event.ContentBlock.Name}
			blocks[event.Index] = pb
			if event.ContentBlock.Type == "tool_use" {
				order = append(order, event.Index)
			}
			if event.ContentBlock.Type == "text" && event.ContentBlock.Text != "" {
				result.Content += event.ContentBlock.Text
				if onDelta != nil {
					onDelta(event.ContentBlock.Text)
				}
			}
		case "content_block_delta":
			pb, ok := blocks[event.Index]
			if !ok {
				pb = &partialBlock{}
				blocks[event.Index] = pb
			}
			if event.Delta.Type == "text_delta" && event.Delta.Text != "" {
				result.Content += event.Delta.Text
				if onDelta != nil {
					onDelta(event.Delta.Text)
				}
			}
			if event.Delta.Type == "input_json_delta" && event.Delta.PartialJSON != "" {
				pb.args.WriteString(event.Delta.PartialJSON)
				if onToolCallPartial != nil {
					onToolCallPartial()
				}
			}
		case "error":
			msg := event.Error.Message
			if msg == "" {
				msg = "模型服务返回错误"
			}
			return llmStreamResult{}, &AppError{Status: 502, Code: "llm_upstream", Message: msg}
		}
	}
	if err := scanner.Err(); err != nil {
		return llmStreamResult{}, &AppError{Status: 502, Code: "llm_network", Message: "读取模型流式响应失败：" + err.Error()}
	}
	for _, idx := range order {
		pb := blocks[idx]
		if pb == nil || pb.name == "" {
			continue
		}
		args := strings.TrimSpace(pb.args.String())
		if args == "" {
			args = "{}"
		}
		tc := llmToolCall{ID: pb.id, Type: "function"}
		if tc.ID == "" {
			tc.ID = "call_" + randomToken(6)
		}
		tc.Function.Name = pb.name
		tc.Function.Arguments = args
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
	var body struct {
		ConversationID string   `json:"conversation_id"`
		Message        string   `json:"message"`
		PromptID       *int64   `json:"prompt_id"`
		ModelID        *int64   `json:"model_id"`
		Temperature    *float64 `json:"temperature"`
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
	if body.Temperature != nil {
		settings := a.getLLMTemperatureSettings()
		if err := validateLLMTemperature(settings, *body.Temperature); err != nil {
			writeJSONStatus(w, 400, map[string]any{"error": "invalid_body", "message": temperatureRangeMessage(settings)})
			return
		}
	}
	var explicitModel *llmConfigRecord
	if body.ModelID != nil && *body.ModelID > 0 {
		found, err := a.getLLMModelByID(*body.ModelID)
		if err != nil {
			writeJSONStatus(w, 500, map[string]any{"error": "internal_error"})
			return
		}
		if found == nil {
			writeJSONStatus(w, 400, map[string]any{"error": "llm_model_not_found", "message": "选择的模型配置不存在，请刷新模型列表。"})
			return
		}
		if found.ChannelID > 0 && !found.ChannelEnabled {
			writeJSONStatus(w, 400, map[string]any{"error": "llm_channel_disabled", "message": "所选渠道已停用，请启用渠道或选择其他模型。"})
			return
		}
		explicitModel = found
	}
	convID := body.ConversationID
	var convModelID sql.NullInt64
	var convTemperature sql.NullFloat64
	if convID == "" {
		if explicitModel == nil {
			defaultRec, err := a.getLLMConfig()
			if err != nil || defaultRec == nil {
				writeJSONStatus(w, 400, map[string]any{"error": "llm_not_configured", "message": "尚未配置可用的大模型，请先到「管理 → 模型配置」添加并启用渠道。"})
				return
			}
			explicitModel = defaultRec
		}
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
		if err := a.db.QueryRow(`SELECT model_id, temperature FROM llm_conversations WHERE id = ?`, convID).Scan(&convModelID, &convTemperature); errors.Is(err, sql.ErrNoRows) {
			writeJSONStatus(w, 404, map[string]any{"error": "not_found"})
			return
		} else if err != nil {
			writeJSONStatus(w, 500, map[string]any{"error": "internal_error"})
			return
		}
	}
	rec := explicitModel
	if rec == nil && convModelID.Valid {
		found, err := a.getLLMModelByID(convModelID.Int64)
		if err == nil && found != nil && (found.ChannelID == 0 || found.ChannelEnabled) {
			rec = found
		}
	}
	if rec == nil {
		found, err := a.getLLMConfig()
		if err != nil || found == nil {
			writeJSONStatus(w, 400, map[string]any{"error": "llm_not_configured", "message": "尚未配置可用的大模型，请先到「管理 → 模型配置」添加并启用渠道。"})
			return
		}
		rec = found
	}
	temperatureSettings := a.getLLMTemperatureSettings()
	effTemp := effectiveLLMTemperature(*rec, temperatureSettings)
	if convTemperature.Valid {
		effTemp = clampFloat(convTemperature.Float64, temperatureSettings.MinTemperature, temperatureSettings.MaxTemperature)
	}
	if body.Temperature != nil {
		effTemp = *body.Temperature
	}
	effTemp = clampFloat(effTemp, temperatureSettings.MinTemperature, temperatureSettings.MaxTemperature)
	if rec.ID > 0 {
		_, _ = a.db.Exec(`UPDATE llm_conversations SET model_id = ?, temperature = ?, updated_at = ? WHERE id = ?`, rec.ID, effTemp, nowIso(), convID)
	} else {
		_, _ = a.db.Exec(`UPDATE llm_conversations SET temperature = ?, updated_at = ? WHERE id = ?`, effTemp, nowIso(), convID)
	}
	if _, err := a.appendLLMMessage(convID, "user", body.Message, nil, "", ""); err != nil {
		writeJSONStatus(w, 500, map[string]any{"error": "internal_error"})
		return
	}
	flusher, _ := sseStart(w)
	meta := map[string]any{"conversation_id": convID, "temperature": effTemp}
	if rec.ID > 0 {
		meta["model_id"] = rec.ID
		meta["model"] = rec.Model
		meta["protocol"] = normalizeProtocolLoose(rec.Protocol)
		meta["channel_id"] = rec.ChannelID
	}
	sseWrite(w, flusher, "meta", meta)
	principal := PrincipalFromContext(r)
	if principal == nil {
		principal = &Principal{Kind: "session", Username: "admin", Channel: "session", Scope: "write"}
	}
	runRec := *rec
	runRec.Temperature = effTemp
	a.runAgentLoop(w, flusher, convID, runRec, *principal)
}

func (a *App) handleLLMAction(w http.ResponseWriter, r *http.Request, actionID string, approve bool) {
	var action llmPendingAction
	var resolved sql.NullString
	err := a.db.QueryRow(`SELECT id, conversation_id, tool_name, arguments_json, tool_call_id, status FROM llm_pending_actions WHERE id = ?`, actionID).
		Scan(&action.ID, &action.Conversation, &action.ToolName, &action.Arguments, &action.ToolCallID, &action.Status)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSONStatus(w, 404, map[string]any{"error": "not_found"})
		return
	}
	if err != nil {
		writeJSONStatus(w, 500, map[string]any{"error": "internal_error"})
		return
	}
	var rec *llmConfigRecord
	var convModelID sql.NullInt64
	var convTemperature sql.NullFloat64
	if err := a.db.QueryRow(`SELECT model_id, temperature FROM llm_conversations WHERE id = ?`, action.Conversation).Scan(&convModelID, &convTemperature); err == nil && convModelID.Valid {
		if found, err := a.getLLMModelByID(convModelID.Int64); err == nil && found != nil && (found.ChannelID == 0 || found.ChannelEnabled) {
			rec = found
		}
	}
	if rec == nil {
		found, err := a.getLLMConfig()
		if err != nil || found == nil {
			writeJSONStatus(w, 400, map[string]any{"error": "llm_not_configured"})
			return
		}
		rec = found
	}
	temperatureSettings := a.getLLMTemperatureSettings()
	rec.Temperature = effectiveLLMTemperature(*rec, temperatureSettings)
	if convTemperature.Valid {
		rec.Temperature = clampFloat(convTemperature.Float64, temperatureSettings.MinTemperature, temperatureSettings.MaxTemperature)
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

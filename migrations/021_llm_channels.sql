-- 021_llm_channels.sql —— 渠道（Provider）+ 渠道下的多模型
-- 渠道保存协议 / Base URL / API Key / 启用状态；模型归属于渠道。
-- 会话记录模型与温度（对话内可调整温度）。

CREATE TABLE IF NOT EXISTS llm_channels (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  protocol TEXT NOT NULL DEFAULT 'openai-compatible',
  base_url TEXT NOT NULL,
  api_key_enc TEXT NOT NULL DEFAULT '',
  enabled INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

ALTER TABLE llm_models ADD COLUMN channel_id INTEGER;

INSERT INTO llm_channels (name, protocol, base_url, api_key_enc, enabled, created_at, updated_at)
SELECT COALESCE(NULLIF(MIN(name), ''), MIN(model)), protocol, base_url, api_key_enc, 1, MIN(created_at), MAX(updated_at)
FROM llm_models
GROUP BY protocol, base_url, api_key_enc;

UPDATE llm_models SET channel_id = (
  SELECT c.id FROM llm_channels c
  WHERE c.protocol = llm_models.protocol
    AND c.base_url = llm_models.base_url
    AND c.api_key_enc = llm_models.api_key_enc
  ORDER BY c.id LIMIT 1
) WHERE channel_id IS NULL;

ALTER TABLE llm_conversations ADD COLUMN temperature REAL;

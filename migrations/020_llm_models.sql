-- 020_llm_models.sql —— 多模型配置与显式接口协议
-- llm_models：可配置多个模型供应商/模型，每个模型显式声明 protocol（openai-compatible / anthropic）
-- llm_conversations.model_id：记录会话使用的模型（为空时回退默认模型）
-- 旧的 llm_config 单行配置保留用于兼容，迁移时自动导入为默认模型。

CREATE TABLE IF NOT EXISTS llm_models (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  protocol TEXT NOT NULL DEFAULT 'openai-compatible',
  base_url TEXT NOT NULL,
  model TEXT NOT NULL,
  api_key_enc TEXT NOT NULL DEFAULT '',
  temperature REAL NOT NULL DEFAULT 0.2,
  is_default INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_llm_models_default ON llm_models(is_default);

INSERT INTO llm_models (name, protocol, base_url, model, api_key_enc, temperature, is_default, created_at, updated_at)
SELECT model, 'openai-compatible', base_url, model, api_key_enc, temperature, 1, updated_at, updated_at
FROM llm_config
WHERE id = 1 AND NOT EXISTS (SELECT 1 FROM llm_models);

ALTER TABLE llm_conversations ADD COLUMN model_id INTEGER;

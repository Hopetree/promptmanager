-- 014_ai_conversation_management.sql —— AI 会话保留策略
-- conversation_retention_days：自动清理多少天未更新的会话；0 = 不自动清理（默认 90 天）
-- max_messages_per_conversation：单个会话最多保留的消息数（按用户轮次裁剪旧内容）；0 = 不限制（默认 200）

ALTER TABLE ai_assistant_settings ADD COLUMN conversation_retention_days INTEGER NOT NULL DEFAULT 90;
ALTER TABLE ai_assistant_settings ADD COLUMN max_messages_per_conversation INTEGER NOT NULL DEFAULT 200;

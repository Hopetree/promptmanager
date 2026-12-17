-- 009_conversation-prompt.sql —— 对话绑定提示词（针对某条提示词的修改对话）
-- llm_conversations.prompt_id：为 NULL 表示通用对话；提示词被删除时自动置 NULL（对话保留为通用历史）。

ALTER TABLE llm_conversations ADD COLUMN prompt_id INTEGER REFERENCES prompts(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_llm_conversations_prompt ON llm_conversations(prompt_id, updated_at);

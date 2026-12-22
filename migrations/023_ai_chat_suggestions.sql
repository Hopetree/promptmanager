-- 023_ai_chat_suggestions.sql —— AI 对话框空状态快捷提示词改为可配置
-- general_suggestions：通用对话（未绑定提示词）空状态的快捷提示词，每行一条
-- bound_suggestions：绑定提示词的修改对话空状态的快捷提示词，每行一条
-- 对话框仅展示配置列表的前 3 条（固定上限），空行忽略。

ALTER TABLE ai_assistant_settings ADD COLUMN general_suggestions TEXT NOT NULL DEFAULT '帮我创建一个代码审查提示词，包含 language 和 code 两个变量
列出我最近更新过的提示词';

ALTER TABLE ai_assistant_settings ADD COLUMN bound_suggestions TEXT NOT NULL DEFAULT '优化这条提示词的表达，使它更清晰
把角色、规则和输出格式补全到用户提示词
精简用户提示词但保留关键要求';

-- 011_version_change_note.sql —— 版本修改备注随版本落库（创建/更新版本时填写）
-- 字段：change_note（简短说明本次版本主要改了什么，≤200 字符）
-- 旧版本回填：v1 = 初始版本，其余 = 更新提示词（后续新建版本由调用方/AI 填写）。

ALTER TABLE prompt_versions ADD COLUMN change_note TEXT NOT NULL DEFAULT '';

UPDATE prompt_versions SET change_note = '初始版本' WHERE version_no = 1 AND change_note = '';
UPDATE prompt_versions SET change_note = '更新提示词' WHERE change_note = '';

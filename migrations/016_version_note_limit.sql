-- 013_version_note_limit.sql —— 版本修改备注收紧为「不超过 30 字」
-- 应用层校验为最多 30 字（Unicode 码点）；这里只同步默认 AI 助手提示词中的字数约定。

UPDATE ai_assistant_settings
SET system_prompt = replace(system_prompt, '（建议 ≤50 字）', '（不超过 30 字）')
WHERE id = 1 AND instr(system_prompt, '（建议 ≤50 字）') > 0;

UPDATE ai_assistant_settings
SET bound_prompt_template = replace(bound_prompt_template, '（≤50 字说明本次改了什么）', '（不超过 30 字说明本次改了什么）')
WHERE id = 1 AND instr(bound_prompt_template, '（≤50 字说明本次改了什么）') > 0;

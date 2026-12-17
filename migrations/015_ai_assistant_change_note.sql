-- 012_ai_assistant_change_note.sql —— 让平台 AI 在每次创建/修改版本时顺便填写简短的版本修改备注
-- 仅对仍包含初始文案的配置做补充，不覆盖管理员自定义的提示词内容。

UPDATE ai_assistant_settings
SET system_prompt = replace(
      system_prompt,
      'notes 写用途、使用方法与示例。',
      'notes 写用途、使用方法与示例。每次调用 prompt_create 或 prompt_update 都必须通过 change_note 用一句简短中文（建议 ≤50 字）说明本次创建/修改主要做了什么，便于版本历史追溯。'
    )
WHERE id = 1
  AND instr(system_prompt, 'change_note') = 0
  AND instr(system_prompt, 'notes 写用途、使用方法与示例。') > 0;

UPDATE ai_assistant_settings
SET bound_prompt_template = replace(
      bound_prompt_template,
      '修改时调用 prompt_update 并传 id={{prompt_id}}，',
      '修改时调用 prompt_update 并传 id={{prompt_id}} 与简短的 change_note（≤50 字说明本次改了什么），'
    )
WHERE id = 1
  AND instr(bound_prompt_template, 'change_note') = 0
  AND instr(bound_prompt_template, '修改时调用 prompt_update 并传 id={{prompt_id}}，') > 0;

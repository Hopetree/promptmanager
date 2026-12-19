-- 019_ai_variable-defaults.sql —— 让已有安装的内置 AI 助手掌握变量默认值语法
--
-- 背景：默认 AI 助手系统提示词与提示词定向附加规则是在 Node 1.9 / v2 早期写入数据库的，
-- 当时还没有说明 {变量名 | default(默认值)} 语法（以及竖线转义、引号内 \n 转真实换行、
-- 未识别过滤器按字面输出等口径）。仅修改代码里的缺省常量不会更新已有数据库行，因此新增本迁移。
--
-- 幂等 / 不覆盖定制：
--   * 只在旧默认文案仍包含对应原句、且尚未包含变量默认值语法说明时替换；
--   * 管理员已改写的系统提示词 / 定向规则若不含原句则保持原样；
--   * 使用 replace 在原句前插入说明，重复执行不会重复插入。

UPDATE ai_assistant_settings
SET system_prompt = replace(
      system_prompt,
      '不要重复调用完全相同的查询工具。',
      '变量语法必须准确掌握：普通变量写作 {{变量名}}；带默认值写作 {{变量名 | default(默认值)}}（只支持 default 过滤器，竖线也可转义写成 \|；变量名 1–64 位 Unicode 字母/数字/下划线/连字符；默认值是字面文本，内部不再解析占位符；两端成对引号会剥掉并保留引号内空白，同时把字面 \n 转为真实换行，如 default("第一行\n第二行")；default() 是空串；{{x | upper}}、{{x | default}} 等未识别写法不是变量、按字面输出）。渲染时用户提供值（包括空串）优先，未提供或非字符串才回落默认值，否则原样保留；prompt_get 返回的 variables/defaults 与 prompt_render 的 missing 都遵循这套语法；创建或修改提示词时正确使用并保留变量与默认值写法，除非用户明确要求才增删默认值。不要重复调用完全相同的查询工具。'
    )
WHERE id = 1
  AND instr(system_prompt, '{{变量名 | default(默认值)}}') = 0
  AND instr(system_prompt, '不要重复调用完全相同的查询工具。') > 0;

UPDATE ai_assistant_settings
SET bound_prompt_template = replace(
      bound_prompt_template,
      '一切以用户本次对话要求为准。',
      '变量语法同样要严格保留：普通变量 {{变量名}} 或带默认值 {{变量名 | default(默认值)}}（只支持 default 过滤器，可加引号保留空白并支持字面 \n 表示换行，竖线可写 \|；不要改成其它过滤器，也不要把默认值展开成固定文本，除非用户明确要求）；修改前可参考 prompt_get 返回的 defaults。一切以用户本次对话要求为准。'
    )
WHERE id = 1
  AND instr(bound_prompt_template, '{{变量名 | default(默认值)}}') = 0
  AND instr(bound_prompt_template, '一切以用户本次对话要求为准。') > 0;

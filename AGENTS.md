# AGENTS.md — Go 重构版工作指南

## 架构

- **后端**：Go 1.26 单二进制（`cmd/promptmanager` + `internal/app`），标准库 `net/http` 路由，SQLite 使用 `modernc.org/sqlite`（纯 Go，WAL + FTS5 trigram）。
- **前端**：React 19 + antd 6 + Vite，源码 `web/`；构建产物 `dist/web` 通过 `scripts/sync-web.mjs` 复制到 `internal/webdist/files` 并用 `go:embed` 内嵌。
- **数据库**：`migrations/*.sql` 内嵌（`go:embed`），`schema_migrations` 记录版本；当前 schema v24：001–007 原始结构；008–010 为兼容 Node 1.8/1.9 线的迁移（008 变量记忆列、009 FTS WHEN 触发器、010 schema_migrations.checksum）；011–018 为 v2 自有迁移（AI 配置/对话/助手设置/版本备注/会话保留策略/移除使用统计）；019 更新内置 AI 助手默认文案以掌握变量默认值语法；020 增加多模型配置表 `llm_models`；021 增加渠道表 `llm_channels`（协议 / Base URL / API Key / enabled）与 `llm_models.channel_id`、会话温度 `llm_conversations.temperature`；022 增加全局温度设置表 `llm_temperature_settings`（默认温度与允许范围）与 `llm_models.temperature_custom`（是否单独设置温度）；023 为 `ai_assistant_settings` 增加可配置的对话框快捷提示词 `general_suggestions` / `bound_suggestions`；024 更新内置 AI 助手默认文案，明确变量名不能包含空格等命名规则（不覆盖管理员自定义文案）。已应用的 001–024 迁移不要修改；新增迁移从 025_ 开始。
- **迁移编号兼容**：v2.0.0 曾把自有迁移编号为 008–015，与 Node 1.8/1.9 冲突。`internal/app/migrate()` 会识别旧 v2 名称行（`legacyV2MigrationMap`）并自动映射到 011–018；若旧行占用了 8–10 且物理上已有 Node 结构（remember_variables / FTS WHEN / checksum），会补记对应的 Node 迁移行；不要手工修改 `schema_migrations`。
- **单一能力层**：`internal/app/mcp.go` 的 `tools()` 注册表同时服务 MCP（HTTP + stdio）和 LLM 对话；新增能力只改注册表，MCP 清单页面会自动显示。
- **管理后台**：`web/src/components/AdminView.tsx`（`/admin` 独立页面 + 左侧菜单），面板在 `AdminPanels.tsx` / `ChatPanel.tsx`。
- **提示词定向对话**：`ChatPanel` 支持 `promptId/promptTitle`；`POST /api/llm/chat` 新会话可带 `prompt_id`，后端把提示词 id 注入 system prompt；`GET /api/llm/conversations?prompt_id=N` 按提示词筛选；`GET .../messages` 返回 `pending_actions` 以恢复待确认卡片。
- **字段语义**：`user_prompt` 是唯一会被复制给 Agent 执行的完整自包含提示词，也是变量提取与渲染的唯一来源。`system_prompt` 已彻底弃用（仅保留数据库旧列兼容，不展示、不进 API/工具、不复制、不渲染、不作为优化约束，提示词更新时自动清空）；优化要求只以用户在定向对话里当次说的内容为准。
- **渠道 / 多模型与温度**：`llm_channels` 保存渠道级 `protocol`（`openai-compatible` 走 `/chat/completions`，`anthropic` 走 `/v1/messages`）、`base_url`、加密 `api_key` 与 `enabled` 启用状态；`llm_models.channel_id` 归属渠道并保留模型级 `temperature` / `temperature_custom` / `is_default`。`llm_temperature_settings` 统一保存 `default_temperature`、`min_temperature`、`max_temperature`：模型 `temperature_custom=0` 时跟随全局默认，单独设置时受范围约束，聊天与测试连接均按生效温度并校验范围。接口：`GET/PUT /api/llm/temperature-settings`；`GET/POST /api/llm/channels`、`PUT/DELETE /api/llm/channels/{id}`、`POST /api/llm/channels/{id}/test`；`GET/POST /api/llm/models`、`PUT/DELETE /api/llm/models/{id}`、`POST /api/llm/models/{id}/default`、`POST /api/llm/models/{id}/test`；旧 `/api/llm/config` 保留并镜像默认模型。AI 对话只接受已启用渠道的模型，(可传 `model_id` 与 `temperature`，温度须在全局范围内并按会话保存到 `llm_conversations.temperature`，读取时夹到当前范围，继续执行待确认动作时沿用)；停用渠道的模型在对话框隐藏且后端拒绝调用。API Key 只加密存储、读取只返回尾 4 位。
- **AI 助手系统提示词**：全局系统提示词与提示词定向对话附加规则存放在 `ai_assistant_settings`（迁移 013，019 更新默认文案），通过 `GET/PUT /api/llm/assistant-settings` 与管理后台「模型配置」管理；定向模板支持 `{{prompt_id}}` / `{{prompt_title}}` 占位符；默认文案与 MCP `prompt_get` / `prompt_render` / `prompt_create` / `prompt_update` 工具说明都包含变量默认值语法（`{{变量名 | default(默认值)}}`、`\|`、引号内 `\n`、只支持 `default`、未知过滤器按字面）；不要再把运行时系统提示词写死在代码里（代码中的常量仅作缺省与恢复默认）。
- **变量语法**：`{{变量名}}` 与 `{{变量名 | default(默认值)}}`（竖线可转义为 `\|`；两端成对引号内原样保留空白并把字面 `\n` 转为真实换行）；`GET /api/prompts/:id/variables` 返回 `variables` 与 `defaults`，`POST .../render` 未填回落默认值、显式空串渲染成空；变量值 CRLF/CR 统一归一为 LF；前端 `web/src/pure.ts` 与服务端 `internal/app/variables.go` 语义保持一致。`Prompt` 的 `remember_variables` 开关默认真（服务端字段），变量值本身仍只存浏览器 localStorage `pm-vars:<id>`；关闭时删除本地记忆、弹窗不预填。
- **版本生成规则（FR-129）**：只有内容字段（`title` / `user_prompt` / `notes`；`system_prompt` 已弃用不参与）真的变化时才 `version_no + 1`、写版本快照并更新 `updated_at`；收藏/移动/标签/变量记忆开关/排序不产生版本；回滚内容与当前一致时不产生新版本。`prompt_versions.change_note`（迁移 014/015/016，最多 30 字）随版本持久化，创建/更新必填口径仅针对会生成新版本的更新；回滚自动生成简短备注；导出/导入随版本保留。
- **变量记忆与填值**：填值弹窗与编辑器变量面板均为多行 TextArea；有默认值的变量可留空并显示「可留空」；填值弹窗「清空」清表单并删本地记忆；编辑器保存关闭记忆时也删本地残留。
- **复制源码 / Markdown**：详情正文工具行与编辑器字段旁「复制源码」零请求复制模板原文（保留变量）；Markdown 预览使用 Chroma 输出 `hljs-*` 类名 + `web/src/styles/markdown.css` 主题变量（`--pm-code-*`），代码高亮跟随应用明暗主题。
- **单条导出 .md**：`web/src/export-md.ts` 用 Blob 下载（零新增后端接口、无迁移）。无变量直接导出 `user_prompt`；含变量的提示词复用填值弹窗（`VarsDialog` `mode="export"`），确认后走 `/render` 下载渲染结果，并可选择导出保留 `{{变量}}` 的原始模板；文件名由 `pure.ts` 的 `exportMarkdownFileName` 清洗（非法路径字符/空标题/超长/Windows 保留名）。入口在详情底部操作条（`pm-detail-export`）、表格/卡片行（`pm-export-<id>`），分栏右栏复用详情组件。
- **列表文件夹计数**：`GET /api/prompts?include=folder_counts` 单请求返回 `folder_counts`（含后代子文件夹计数），前端不再对每个文件夹发 N+1 请求。
- **前端稳健性**：未保存离开保护（`useUnsavedGuard` + `UnsavedDialog`，覆盖返回/面包屑/列表切换/新建/登出/管理跳转/Ctrl+K/`/`/Esc 与 `beforeunload`，确认弹窗打开时其他快捷键不插队）；编辑器只在切换条目时重填表单；请求竞态「最后一次发出者赢」；401 由 `web/src/session.ts` 单点通知退出；错误文案优先服务端 message/details。
- **已移除使用统计**：`usage_events` 表已删除，`api_tokens.last_used_at` 已删除；不再记录/返回提示词取用次数或最近使用时间，不提供使用统计菜单/接口/MCP 工具；复制、渲染、详情查看与 MCP 调用都不写统计副作用。
- **会话管理**：管理后台「AI 会话管理」(`web/src/components/AdminConversations.tsx`) 全局列出 `llm_conversations`（含 message_count / 绑定提示词），支持按最后更新时间用 RangePicker 自定义日期范围筛选（位于列表标题栏），支持单个/批量删除、清理空会话、按天清理；`ai_assistant_settings.conversation_retention_days`（默认 90，0=不限）与 `max_messages_per_conversation`（默认 200，0=不限）由 `GET/PUT /api/llm/assistant-settings` 管理；`cmd/promptmanager serve` 启动时及每小时执行 `App.Maintenance()`，清理过期登录会话、旧 `login_attempts`、过期 AI 会话并按用户轮次边界裁剪超长会话消息（存在待确认动作时跳过裁剪）。
- **认证与加密**：`pm_sid` 会话 cookie、Bearer API Token（read/write scope）、Argon2id、AES-256-GCM 均与旧 1.x 数据格式兼容。
- **安全与兼容约束**：`PUBLIC_ORIGIN` 只接受 `https://host[:port]`（内网 HTTP 留空），cookie Secure/HSTS 同一判据；`/api/*` 响应带 `Cache-Control: no-store` 及安全响应头；`pm.db`/`-wal`/`-shm` 与密钥/快照统一 0600；迁移启动时校验已应用文件的文件名与 checksum（被改动/改名/删除时报错，不静默分叉），导入与 HTTP 写路径使用同一套字段长度/数量/版本号唯一校验；同步 HTTP 客户端禁用重定向并限制响应体；导出/导入保留 `remember_variables` 与 `sort_order`，老文件缺省为默认记住 / 0。

## 常用命令

```bash
npm ci
npm run build:web        # vite build + 同步到 internal/webdist/files
npm run dev:web          # 本地前端开发（/api /mcp /healthz 代理到 127.0.0.1:8767）
npm run typecheck:web
go test ./...            # 单元 + 集成测试（不需要外网）
npm run vet              # go vet ./...
npm run build:server     # go build -o dist/promptmanager
DATA_DIR=$(mktemp -d) PORT=8766 ./dist/promptmanager serve
```

## 约定

- 所有 `/api/*`（除 `/api/login`）需认证；`/api/tokens*`、`/api/sync*`、`/api/llm*`、`/api/mcp*` 仅浏览器会话可用（Bearer 返回 `403 session_required`）。
- 资源写操作需要 `write` scope 令牌；只读令牌可读/渲染/复制。
- 破坏性 MCP 工具（`destructiveHint: true`）在 AI 对话中必须经过 `/api/llm/actions/:id/approve|reject` 确认。
- 不要记录/返回 API Key、Token 或口令明文（令牌 reveal 与用户主动复制除外）；密钥只从 env `TOKEN_ENC_KEY` 或 `<DATA_DIR>/token-enc.key` 读取。
- 不要破坏已有 SQLite 兼容性；新增表/列使用新编号迁移并保证幂等。
- 生成的 `internal/webdist/files/*` 不入库（保留 `.keep` 占位）；发布前执行 `npm run build:web`。

## 版本与 tag 管理

本项目版本号、git tag 与发版流程的唯一标准来源是 [`VERSIONING.md`](VERSIONING.md)。执行版本判定、发版、打 tag 前必须先读取该文件并按其执行，不再重复向用户索要规则；正式版 tag 为 `vX.Y.Z`，预发布仅允许 `vX.Y.Z-beta.N`，所有版本号声明位置必须与 tag 同步，历史 tag 不重写。

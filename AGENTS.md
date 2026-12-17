# AGENTS.md — Go 重构版工作指南

## 架构

- **后端**：Go 1.26 单二进制（`cmd/promptmanager` + `internal/app`），标准库 `net/http` 路由，SQLite 使用 `modernc.org/sqlite`（纯 Go，WAL + FTS5 trigram）。
- **前端**：React 19 + antd 6 + Vite，源码 `web/`；构建产物 `dist/web` 通过 `scripts/sync-web.mjs` 复制到 `internal/webdist/files` 并用 `go:embed` 内嵌。
- **数据库**：`migrations/*.sql` 内嵌（`go:embed`），`schema_migrations` 记录版本；当前 schema v18：001–007 原始结构；008–010 为兼容 Node 1.8/1.9 线的迁移（008 变量记忆列、009 FTS WHEN 触发器、010 schema_migrations.checksum）；011–018 为 v2 自有迁移（AI 配置/对话/助手设置/版本备注/会话保留策略/移除使用统计）。已应用的 001–018 迁移不要修改；新增迁移从 019_ 开始。
- **迁移编号兼容**：v2.0.0 曾把自有迁移编号为 008–015，与 Node 1.8/1.9 冲突。`internal/app/migrate()` 会识别旧 v2 名称行（`legacyV2MigrationMap`）并自动映射到 011–018；若旧行占用了 8–10 且物理上已有 Node 结构（remember_variables / FTS WHEN / checksum），会补记对应的 Node 迁移行；不要手工修改 `schema_migrations`。
- **单一能力层**：`internal/app/mcp.go` 的 `tools()` 注册表同时服务 MCP（HTTP + stdio）和 LLM 对话；新增能力只改注册表，MCP 清单页面会自动显示。
- **管理后台**：`web/src/components/AdminView.tsx`（`/admin` 独立页面 + 左侧菜单），面板在 `AdminPanels.tsx` / `ChatPanel.tsx`。
- **提示词定向对话**：`ChatPanel` 支持 `promptId/promptTitle`；`POST /api/llm/chat` 新会话可带 `prompt_id`，后端把提示词 id 注入 system prompt；`GET /api/llm/conversations?prompt_id=N` 按提示词筛选；`GET .../messages` 返回 `pending_actions` 以恢复待确认卡片。
- **字段语义**：`user_prompt` 是唯一会被复制给 Agent 执行的完整自包含提示词，也是变量提取与渲染的唯一来源。`system_prompt` 已彻底弃用（仅保留数据库旧列兼容，不展示、不进 API/工具、不复制、不渲染、不作为优化约束，提示词更新时自动清空）；优化要求只以用户在定向对话里当次说的内容为准。
- **AI 助手系统提示词**：全局系统提示词与提示词定向对话附加规则存放在 `ai_assistant_settings`（迁移 010），通过 `GET/PUT /api/llm/assistant-settings` 与管理后台「模型配置」管理；定向模板支持 `{{prompt_id}}` / `{{prompt_title}}` 占位符；不要再把运行时系统提示词写死在代码里（代码中的常量仅作缺省与恢复默认）。
- **版本修改备注**：`prompt_versions.change_note`（迁移 011，最多 30 字，迁移 013 同步默认 AI 提示词约定）随版本持久化；创建/更新提示词的 `change_note` 字段写入新版本，回滚/批量操作自动生成简短备注；版本列表、diff 对比、详情均显示该备注；导出/导入随版本保留。
- **已移除使用统计**：`usage_events` 表已删除，`api_tokens.last_used_at` 已删除；不再记录/返回提示词取用次数或最近使用时间，不提供使用统计菜单/接口/MCP 工具；复制、渲染、详情查看与 MCP 调用都不写统计副作用。
- **会话管理**：管理后台「AI 会话管理」(`web/src/components/AdminConversations.tsx`) 全局列出 `llm_conversations`（含 message_count / 绑定提示词），支持按最后更新时间用 RangePicker 自定义日期范围筛选（位于列表标题栏），支持单个/批量删除、清理空会话、按天清理；`ai_assistant_settings.conversation_retention_days`（默认 90，0=不限）与 `max_messages_per_conversation`（默认 200，0=不限）由 `GET/PUT /api/llm/assistant-settings` 管理；`cmd/promptmanager serve` 启动时及每小时执行 `App.Maintenance()`，清理过期登录会话、旧 `login_attempts`、过期 AI 会话并按用户轮次边界裁剪超长会话消息（存在待确认动作时跳过裁剪）。
- **认证与加密**：`pm_sid` 会话 cookie、Bearer API Token（read/write scope）、Argon2id、AES-256-GCM 均与旧 1.x 数据格式兼容。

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

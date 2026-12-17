# 更新日志（CHANGELOG）

> 采用 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/) 结构，版本遵循语义化版本。历史 1.x 版本记录保留在 git 历史中。

## [2.0.1] — 2026-12-17

**迁移兼容修复版**：修复 v2.0.0 与 Node 1.8/1.9 生产库的迁移编号冲突，支持直接升级现有生产库及已手工绕过的库。

### 修复内容

- **迁移编号冲突修复**：将 v2 自有迁移从 `008–015` 后移到 `011–018`；将 Node 1.8/1.9 的 `008_remember-variables.sql`、`009_fts-update-when.sql`、`010_migration-checksums.sql` 纳入仓库，保证 schema 编号与 Node 1.9 生产库一致。
- **自动兼容旧状态**：迁移器新增 `legacyV2MigrationMap` 与物理结构探测——遇到旧 v2.0.0 版本行（008–015 旧文件名）时自动重映射到 011–018；若旧编号占用了 Node 的 8–10 且库中已有 `prompts.remember_variables`、带 `WHEN` 的 `prompts_fts_au` 触发器或 `schema_migrations.checksum`，自动补记对应 Node 迁移，避免重复 `ADD COLUMN`。
- **覆盖场景**：空库、仅到 007 的老库、Node v1.9 的 v10 生产库、旧 v2.0.0 部分失败库（旧 011 已提交/012 失败）、已手工绕过的 v2.0.0 库（版本表 8–15 为旧 v2 名称）均可自动迁移到 schema v18，无需人工修改数据库。
- **测试**：新增迁移兼容测试覆盖空库幂等、v7 老库、Node v1.9 库、部分失败状态、手工绕过（含 Node 物理遗留 / 无 Node 物理遗留）六类场景。

## [2.0.0] — 2026-12-17

**架构重构版**：后端由 Node/TypeScript 全面改写为 Go 1.26 单二进制，前端构建产物内嵌，容器只运行 Go 进程；新增独立管理后台、完整 MCP 工具面、大模型对话式管理，并按实际使用反馈持续迭代。

### 核心改造

- **Go 单二进制后端**：`cmd/promptmanager` + `internal/app`，标准库 `net/http`；SQLite 使用纯 Go 驱动（WAL + FTS5 trigram）；内嵌 `migrations/*.sql`；最终镜像为 `distroless/static` 非 root，无 Node / shell。
- **数据兼容**：沿用旧 SQLite 结构、`pm_sid` 会话、Argon2id 口令哈希、AES-256-GCM Token/GitHub 令牌密文与 `token-enc.key` 格式；旧数据库启动时自动迁移到 schema v18。
- **独立管理后台 `/admin`**：左侧菜单包含管理概览、AI 助手、AI 会话管理、模型配置、MCP 接入、API 令牌、数据与同步、系统信息。
- **完整 MCP**：统一工具注册表提供 20 个工具（7 只读 + 13 写入，含危险操作标记）；支持无状态 Streamable HTTP `POST /mcp` 与 `promptmanager mcp` stdio；按令牌 `read`/`write` scope 鉴权；后台提供实时工具清单、参数 schema 与接入配置。
- **大模型能力**：单一 OpenAI 兼容模型配置（Base URL / API Key 加密 / 模型 / Temperature / 测试连接）；流式对话、历史会话、工具调用过程可视化、破坏性操作确认与恢复、多待确认动作等待。
- **提示词定向对话**：详情 / 卡片 / 表格 / 编辑器提供「AI 修改」入口，对话绑定具体提示词并注入上下文；每提示词可维护多个会话并切换。
- **提示词字段语义修正**：`user_prompt` 为唯一复制执行、变量提取与渲染的完整自包含内容；`system_prompt` 彻底弃用（仅保留旧数据库列兼容，不展示、不进 API/工具、不复制/渲染，更新时自动清空）。
- **AI 助手系统提示词可配置**：全局系统提示词与定向对话附加规则存入 `ai_assistant_settings`，后台「模型配置」可编辑并恢复默认；定向模板支持 `{{prompt_id}}` / `{{prompt_title}}` 占位符。
- **版本修改备注**：`prompt_versions.change_note` 随版本落库（最多 30 字）；保存时填写，表格 / 对比 / 详情展示；回滚、批量操作与 AI 修改自动生成简短备注；导出/导入保留；移除仅 localStorage 的旧「变更备注」。
- **AI 会话管理**：后台全局会话列表（标题 / 关联提示词 / 消息数 / 时间），按最后更新时间的日期范围选择器筛选（内部带今天 / 近 7 天 / 近 30 天 / 近 90 天快捷预设）；单个/批量删除、清理空会话/过期会话；可配置会话保留天数（默认 90）与单会话最大消息数（默认 200）。
- **会话自动清理**：服务启动及每小时清理过期登录会话、旧登录尝试记录、过期 AI 会话，并按用户轮次边界裁剪超长会话消息（存在待确认动作时跳过裁剪）。
- **移除使用统计**：删除统计页面/菜单、`GET /api/usage/summary`、MCP `usage_summary` 工具、提示词取用次数/最近使用字段、令牌最近使用字段与所有埋点；`015_remove_usage_stats.sql` 删除 `usage_events` 表与 `api_tokens.last_used_at` 列。
- **移除未使用的 `media/` 目录**：目前没有附件/媒体上传功能，数据目录只保留 `pm.db*`、`token-enc.key` 与恢复快照；新实例不再创建空 `media/` 目录，界面与部署文档同步移除提及。
- **Markdown 渲染轻量化验证**：保留 `goldmark + bluemonday` 纯 Go 管线（无 Node/jsdom），增加 200,000 字符上限与可复用缓冲池，补充安全与基准测试。
- **CLI**：`promptmanager serve|migrate|healthcheck|user|token|export|get|render|mcp|version`。

### 迁移文件

v2 自有迁移（2.0.1 后编号）：`011_ai.sql`、`012_conversation-prompt.sql`、`013_ai_assistant_settings.sql`、`014_version_change_note.sql`、`015_ai_assistant_change_note.sql`、`016_version_note_limit.sql`、`017_ai_conversation_management.sql`、`018_remove_usage_stats.sql`（另含 Node 兼容迁移 `008_remember-variables.sql`、`009_fts-update-when.sql`、`010_migration-checksums.sql`）。

### 工程清理

- 前端构建保持 React 19 + antd 6 + Vite；构建产物经 `scripts/sync-web.mjs` 同步到 `internal/webdist/files` 并 embed；Vite 开发代理到本机 Go 服务。
- 删除旧 Node 后端源码、旧验收脚本与历史过程文档；README / AGENTS / deploy 模板按 Go 2.x 现状整理。
- 包管理与 CI 切换为 Go 1.26 + 前端构建/类型检查 + `go test ./...`。

# 更新日志（CHANGELOG）

> 采用 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/) 结构，版本遵循语义化版本。历史 1.x 版本记录保留在 git 历史中。

## [2.3.0] — 2026-12-22

**新增渠道 / 多模型与全局温度配置，完善 AI 助手；全局界面更新为 Lumen 风格并改名为 PromptM。**

### 新增

- **渠道与多模型配置**：新增渠道表 `llm_channels`（接口协议 OpenAI 兼容 / Anthropic、Base URL、加密 API Key、启用状态）与模型表 `llm_models`（归属渠道、默认模型、单独温度开关与温度值）；提供渠道/模型增删改查、测试连接与默认模型切换接口。AI 对话只显示已启用渠道的模型，停用渠道的模型在对话框隐藏且后端拒绝调用；API Key 仅加密存储并只返回尾 4 位。
- **全局温度设置**：新增 `llm_temperature_settings` 保存默认温度与允许范围；模型未单独设置温度时跟随全局默认，单独设置时受允许范围约束；会话温度持久化到 `llm_conversations.temperature`（`GET/PUT /api/llm/temperature-settings`）。
- **数据库迁移 020–022**（schema v22）：`020_llm_models.sql`、`021_llm_channels.sql`、`022_llm_temperature_settings.sql`。
- **AI 助手对话体验**：历史会话筛选、工具调用卡片展开、待确认动作恢复、默认模型切换后新对话同步；全局系统提示词与提示词定向对话规则可在后台管理（支持 `{{prompt_id}}` / `{{prompt_title}}` 占位符）。
- **界面 Lumen 改版与 PromptM 品牌**：全站名称统一为 PromptM；工作台三视图、卡片三列布局、列表工具栏、详情只读全屏预览、变量填值弹窗、编辑/新建页表单式分类与标签选择、AI 助手抽屉、管理后台统一更新为 Lumen 视觉与响应式布局；分栏/卡片/表格工具栏恢复老版单行布局以提升空间利用率。

### 修复与增强

- 列表工具栏恢复为老版本单行结构（搜索、排序、分栏/表格/卡片切换、收藏置顶/只看收藏开关），移除多余视图标题说明；卡片视图桌面端三列展示，底部元信息与操作按钮单行对齐。
- 编辑/新建页文件夹与标签改为带标签的标准表单选择：标签支持显示计数、选择已有标签、回车新建、单个移除；收藏与记住变量值开关前置并与表单同步。
- 修复保存提示词元数据（文件夹/标签等）后状态显示与面包屑同步、保存元数据不产生新版本；修复渠道/模型配置测试连接、移动端后台布局溢出与后台卡片头部溢出等问题。
- 修复 `library_counts` 返回全库计数供侧栏展示；MCP 工具清单搜索框、复制按钮热区与可访问标签优化。

## [2.2.6] — 2026-12-21

**修复保存提示词卡死与 WAL 丢失风险，并补充结构化日志与宿主机日志落盘。**

### 修复

- **保存带文件夹的提示词死锁**：`updatePrompt` 在事务中调用复用 `a.db` 的 `folderExists`，而 SQLite 连接池上限为 1，导致带 `folder_id` 的更新占住唯一连接后等待自身，整个服务所有数据库操作阻塞。改为事务内查询 `folderExistsTx`。
- **CLI 关闭连接导致运行中服务 WAL/SHM 被删除**：`export`、`migrate`、`token`、`user` 等短命进程打开并关闭第二个连接时，SQLite 默认 checkpoint 并 unlink `pm.db-wal` / `pm.db-shm`，运行中的服务继续写入已删除 inode，重启后丢失数据。现为所有连接启用 `SQLITE_FCNTL_PERSIST_WAL`，保持 WAL/SHM 文件不被删除。

### 新增与改进

- **结构化日志**：使用 `log/slog` 记录启动信息（版本、schema、数据目录、日志文件、PID）；写请求记录 `request started`，API/MCP 请求完成记录状态码、耗时、字节数、渠道与用户；超过 1 秒记录 `slow request`（Warn），5xx 记录 `request failed` / `handler error`（含内部错误信息，客户端响应仍不泄露内部细节）；`/healthz` 正常不记录。
- **可选日志文件（`LOG_FILE`）**：设置后日志同时写入 stderr 与指定文件（0600），按 10MB 轮转保留 5 个历史文件。Docker 部署模板增加 `/var/log/promptmanager/app:/var/log/promptmanager` 挂载与 `LOG_FILE=/var/log/promptmanager/promptmanager.log`，生产日志落到宿主机目录，容器重建也不丢失。
- 无数据库迁移，schema 保持 v19。

## [2.2.5] — 2026-12-19

**版本管理规范落地 + 模型配置温度提示校准。**

### 文档与修复

- **版本与 tag 管理规范**：新增 `VERSIONING.md` 作为版本号、git tag 与发版流程的唯一标准来源，并在 `AGENTS.md`、`README.md` 追加引用小节；历史 tag 不重写，预发布仅使用 `vX.Y.Z-beta.N`。
- **Temperature 提示更新**：管理后台「模型配置」的温度参考改为「通用对话 / 提示词生成常用 0.5–0.8（0.7 较均衡），数值越高越发散；工具调用、结构化输出需要更稳定时建议调低（如 0.2–0.4）」；默认值仍为 `0.2`。
- 无数据库迁移，schema 保持 v19。

## [2.2.4] — 2026-12-19

**修复内置 AI 对话布局：提示区占用过高导致输入框不在首屏、输入框单行过矮。**

### 修复

- **全屏自适应布局**：`ChatPanel` 改为填满父容器（`flex: 1 1 auto; min-height: 0`），不再使用会超出视口的固定高度/近似 `calc(100vh - Npx)`；工作区 AI 抽屉（通用 / 提示词定向修改）与 `/admin#ai` 页面均让卡片随视口剩余高度收缩，消息区自身滚动，输入区固定可见。
- **压缩顶部提示占位**：提示词定向提示改为单行紧凑条（说明收进悬停 tooltip），未配置模型提示改为单行告警，会话工具栏使用小尺寸控件并去掉重复标题展示；空会话引导去掉大块垂直居中 Empty，改用紧凑顶部提示。
- **输入框至少 3 行**：聊天输入 TextArea 的 `autoSize.minRows` 由 1 调整为 3（`maxRows: 10`），任何位置打开都能看到至少 3 行输入高度。
- **管理后台 AI 页**：外层布局在 AI 分区使用 `100dvh` 弹性高度，标题栏与内容自适应，首屏不再出现页面滚动或输入框被挤出视口。

## [2.2.3] — 2026-12-19

**让内置 AI 对话掌握变量默认值语法**（schema v19，新增迁移 019）。

### 修复 / 增强

- **默认系统提示词与定向对话规则**：补充 `{{变量名}}`、`{{变量名 | default(默认值)}}` 语法说明（只支持 `default`、竖线可转义 `\|`、原名 1–64 位 Unicode 字母/数字/_/-、默认值为字面文本且引号内保留空白并把字面 `\n` 转真实换行、`default()` 为空串、未知过滤器按字面输出）、显式值（含空串）优先与回落规则、`prompt_get` 的 `variables/defaults` 与 `prompt_render` 的 `missing` 语义，并要求创建/修改提示词时正确保留原有变量与默认值写法。
- **工具描述同步**：`prompt_get` / `prompt_render` / `prompt_create` / `prompt_update` 的 MCP 工具说明与管理后台工具清单、LLM 工具定义统一补充默认值语法与字段语义，即使管理员自定义了系统提示词也能从工具说明获得口径。
- **迁移 019**：把仍为旧默认文案的 `ai_assistant_settings` 系统提示词与定向规则更新为新版；通过原句标记匹配，管理员已自定义的文案不覆盖，重复执行幂等。
- **管理后台提示**：模型配置页说明默认系统提示词已包含变量默认值语法。

## [2.2.2] — 2026-12-19

**排查并修复同类状态/残留 ID/404 问题**。

### 修复

- **草稿 id 防护（防再发 `/api/prompts/0/*`）**：编辑器面板对草稿/无效 id 一律传 `null`，`VariablePanel` 与 `VersionPanel` 自身也把 `id < 1` 视为未保存（不请求 `/variables`、`/versions`、`/diff`、`/rollback`）；编辑器保存/删除前校验 `!isNew && prompt.id >= 1`；复制/导出/填值确认对 `id < 1` 给提示并中止。
- **删除后清理引用**：单条删除（详情/分栏/表格）现在同步清空 `selected` / `detail` / `editing`；批量删除命中正在编辑的条目时调用 `closeEditor()`（避免停在空编辑器视图）。
- **已被删除的提示词不再反复 404**：打开编辑器/详情、分栏或详情回滚后的刷新、单条删除遇到 404 时给「提示词已不存在，已刷新列表」提示并清掉/刷新列表与面板，而不是保留陈旧条目让每次点击继续 404。
- **异步请求竞态**：VersionPanel 的版本列表/diff 请求加序号与旧请求作废（切换提示词/刷新后旧 diff 不回写，切换时重置 from/to/diff 状态）；VariablePanel 的变量读取与渲染加「最后一次请求生效」并在读取失败时显示真实错误态（不再误显示「没有变量」）；AI 数据变更后刷新 `selected` / `detail` 也加序号保护。
- 无迁移、无接口变更。

## [2.2.1] — 2026-12-18

**修复新建提示词成功但界面报 404**。

### 修复

- 新建提示词保存成功后，外层状态提前用变更合并函数（按 id 匹配）更新，草稿 `id=0` 未被服务端返回的新 prompt 替换；导致 `isNew=false` 后右侧变量 / 版本面板请求 `/api/prompts/0/*` 返回 404（数据库实际已创建成功）。现在保存回调显式把编辑器状态切换到服务端返回的新 prompt，再合并列表/详情与刷新；右侧面板立即使用真实 id，不再请求 `0`。

## [2.2.0] — 2026-12-18

**新增单条提示词导出 Markdown 文件**。

### 新增

- **提示词导出 `.md`**：详情页底部操作条、分栏右栏、表格行、卡片新增导出入口；导出内容就是提示词正文本身（Markdown 文本，文件名由标题清洗得到，空标题回退为 `提示词-<id>.md`，过滤非法路径字符/保留名并限制长度）。
  - **无变量提示词**：点击直接下载 `user_prompt` 原文（零网络请求）。
  - **含变量提示词**：点击先打开填值弹窗；确认后调用既有 `/render` 下载渲染后的 `.md`；弹窗内另提供「导出原始模板（保留变量）」可直接下载带 `{{变量}}` 的模板原文。
  - 空正文不生成空文件并提示；复用统一的复制/导出按钮状态与 401 处理。
- 无数据库迁移、无新增后端接口、无新增依赖。

## [2.1.0] — 2026-12-17

**v1.6–v1.9 能力对齐版**：补齐 Go 2.x 重构基线停留在 v1.5.0 所缺失的 Node 1.6–1.9 功能与修复，保证从 Node 1.9 / v2.0.x 升级及导出导入不丢数据。

### 新增与恢复

- **变量默认值与多行输入**：支持 `{{ 名字 | default(默认值) }}`（含 `\|` 转义、两端引号剥除、引号内空白保留与字面 `\n` 转真实换行）；`GET .../variables` 新增 `defaults`，`POST .../render` 只在未提供时回落默认值，显式空串渲染成空；变量值输入改为多行 TextArea，渲染前将值内 CRLF/CR 归一为 LF（前后端规则一致）。
- **变量记忆可控**：恢复 `remember_variables` 字段（默认记住）到 Prompt API、MCP 工具、导出/导入与前端；填值弹窗新增勾选框，编辑器新增开关；取消勾选即时删本地 `pm-vars:<id>` 且不再预填；弹窗新增一键「清空」（清表单并删记忆）。
- **复制源码**：详情正文工具行与编辑器字段旁新增「复制源码」，零网络、零记账，保留模板原文与 `{{变量}}`。
- **Markdown 排版与主题化高亮**：恢复 `web/src/styles/markdown.css` 全文排版层与 `--pm-code-*` 主题变量；Go 服务端恢复代码高亮（Chroma 输出 `hljs-*` 类名，净化后保留 class），亮/暗主题下代码块与 token 颜色跟随应用主题。
- **列表文件夹计数**：`GET /api/prompts?include=folder_counts` 单请求返回含后代的文件夹计数，前端移除 N+1 请求；计数失败返回 `null` 不阻塞列表。
- **前端稳健性**：恢复未保存编辑离开保护（切换/关闭/返回详情/列表切换/新建/登出/管理跳转/Ctrl+K/`/`/Esc，以及 beforeunload）、编辑器仅切换条目时重填表单、加载竞态最后一次请求获胜、401 单点跳回登录页、错误信息优先展示服务端 message/details；令牌面板只补取缺失的明文缓存。
- **导入/导出**：`remember_variables`（缺省 true）与 `sort_order`（缺省 0）随导出导入往返保留；导入校验字段长度、标签数量/长度、重复 `version_no`、必填 title/user_prompt 等，失败在写入前拒绝且不改动现有数据。

### 修复

- **版本生成规则（FR-129）**：仅标题 / 用户提示词 / 备注真的变化才生成新版本并更新 `updated_at`；收藏、移动、标签、变量记忆开关、批量操作、拖拽排序不产生版本；回滚到与当前相同内容不产生版本，回滚读-算-写放在同一事务。
- **安全与数据完整性**：`PUBLIC_ORIGIN` 只接受 `https://`；`/api/*` 统一 `Cache-Control: no-store`（保留安全响应头与 HTTPS HSTS）；`pm.db` / `-wal` / `-shm` 权限自动收紧到 0600；迁移启动时校验已应用迁移文件名与 checksum（改动/改名/删除明确报错，旧库 checksum 首次补记）；同步 HTTP 客户端禁用重定向并限制响应体；字段上限在 HTTP 写路径与导入路径统一；CLI `export` 与恢复快照保持 0600。

### 测试

- 新增变量语法/默认值/CRLF/API 渲染、`remember_variables` 与 FR-129 版本规则/回滚、导出导入字段与校验、`folder_counts` 与安全响应头、`PUBLIC_ORIGIN`/数据库 0600、迁移 checksum 篡改/改名/删除检测、Node 1.9 数据升级保留等测试。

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

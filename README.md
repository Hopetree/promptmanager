# PromptManager 2.2

**轻量、自托管、数据自持的 Prompt 管理器。** Go 单二进制 + SQLite + React/antd 前端，一个进程、一个端口、一个数据库文件；内置完整 MCP 工具面与基于大模型的对话式管理。

- **部署零依赖**：Docker 最终镜像为 distroless 静态镜像，容器里只有一个 Go 进程（无 Node、无 shell）。
- **数据兼容**：沿用 SQLite（WAL、FTS5 trigram），启动时自动执行内嵌迁移到 v20 并校验已应用迁移的 checksum；原 1.x 的 `pm.db`、账号口令、API Token、同步配置、提示词/版本/变量记忆设置/自定义排序可直接继续使用。数据库与 WAL/SHM 文件权限自动收紧为 0600。
- **前端**：React 19 + antd 6 + Vite，构建产物内嵌进 Go 二进制。
- **字段语义**：`user_prompt` 是唯一复制给 Agent 执行的完整自包含内容，也是变量提取/渲染的唯一来源；优化要求只以定向对话中用户当次说的内容为准。旧版 `system_prompt` 已彻底弃用（仅保留数据库旧列兼容，不展示、不进 API/工具、不参与复制/渲染）。
- **不记录使用统计**：没有取用次数/通道统计/最近使用时间；查看、渲染、复制、MCP 调用均不写统计记录。
- **MCP**：Streamable HTTP（`POST /mcp`）与 stdio（`promptmanager mcp`）共用一套工具注册表；管理后台提供实时工具清单与接入配置。

## 快速开始

### Docker（推荐）

```bash
docker compose up -d --build
# 或者直接：
docker build -t promptmanager:2.3.0 .
sudo mkdir -p /var/log/promptmanager/app && sudo chown -R 65532:65532 /var/log/promptmanager/app
docker run -d --name promptmanager -p 8767:8767 \
  -v "$PWD/data:/data" -v /var/log/promptmanager/app:/var/log/promptmanager \
  -e LOG_FILE=/var/log/promptmanager/promptmanager.log promptmanager:2.3.0

# 首次设置管理员口令（从 stdin 读取，不进入环境变量、不进镜像）
printf '%s\n' '你的强口令' | docker exec -i promptmanager /app/promptmanager user set-password --username admin

curl -s http://127.0.0.1:8767/healthz   # {"status":"ok","version":"2.3.0"}
```

> 容器内以 nonroot（uid 65532）运行；使用宿主目录挂载时请确保目录属主可写：`sudo chown -R 65532:65532 ./data`。日志同时输出到 stderr 与 `LOG_FILE`（按 10MB 轮转保留 5 个文件），生产环境将 `/var/log/promptmanager/app` 挂载到宿主机即可避免容器重建后日志丢失。

### 从源码运行

需要 **Go ≥ 1.26**、**Node ≥ 20.19**（仅用于构建前端）。

```bash
npm ci
npm run build          # Vite 构建并同步到 internal/webdist/files，然后 go build -> dist/promptmanager
printf '%s\n' '你的强口令' | ./dist/promptmanager user set-password --username admin
DATA_DIR=./data PORT=8767 ./dist/promptmanager serve
```

开发前端时运行 `npm run dev:web`，Vite 会把 `/api`、`/mcp`、`/healthz` 代理到本机 Go 服务（默认 `http://127.0.0.1:8767`，可用 `PM_DEV_API_TARGET` 覆盖）。

## 功能概览

### 主工作区 `/`

- 三种视图：分栏 / 表格 / 卡片；拖拽排序、批量收藏/移动/删除
- 中文全文检索（FTS5 trigram + 两字词 LIKE 兜底）
- 提示词编辑、Markdown 预览（主题化排版与代码高亮）、模板变量 `{{变量名}}` / 默认值 `{{变量名 | default(默认值)}}`（引号内支持字面 `\n`）与多行变量值渲染复制（Windows CRLF 自动归一为 LF）
- 每个提示词可设置「记住变量值」开关（默认记住；关闭时删除本地 `localStorage` 记忆并停止自动填充）；填值弹窗支持一键清空
- 「复制源码」入口（详情正文工具行 / 编辑器字段旁）：零请求复制模板原文，保留 `{{变量}}`
- **导出 .md 文件**：详情 / 分栏 / 表格 / 卡片均提供导出按钮。无变量直接下载 `user_prompt` 原文；含变量先打开填值弹窗，确认后渲染并下载 `.md`，弹窗内也可「导出原始模板（保留变量）」。文件内容即提示词正文，文件名由标题清洗生成
- 只有内容字段（标题 / 用户提示词 / 备注）真的变化才生成新版本并更新 `updated_at`；收藏、移动、标签、变量记忆开关、拖拽排序不产生新版本
- 保存时填写版本修改备注（最多 30 字，随版本保存，在版本表格 / 对比 / 详情中展示；仅内容变化生成新版本时必填）
- 版本历史（最多保留最近 10 版）、版本差异与一键回滚（内容与当前一致时回滚不产生新版本）
- 导出/导入保留 `remember_variables` 与提示词 `sort_order`，并校验字段长度、重复版本号等；列表接口 `include=folder_counts` 单请求返回全部文件夹计数
- 文件夹树、标签、收藏
- 顶栏 `AI 助手` 打开对话抽屉；`管理` 进入独立管理后台

### 独立管理后台 `/admin`

| 菜单 | 内容 |
| --- | --- |
| 管理概览 | 提示词 / 文件夹 / 标签 / 令牌 / MCP 工具 / 模型状态与快捷入口 |
| AI 助手 | 对话式管理提示词、文件夹、标签、版本；工具调用过程默认折叠；破坏性操作确认/拒绝 |
| AI 会话管理 | 全局查看会话（标题 / 关联提示词 / 消息数 / 时间），按最后更新时间用日期范围选择器筛选（内置今天 / 近 7 天 / 近 30 天 / 近 90 天快捷预设）；单个/批量删除、清理空会话与过期会话；配置自动保留天数与单会话最大消息数 |
| 模型配置 | 渠道 + 模型管理（渠道保存协议 OpenAI 兼容 / Anthropic Messages、Base URL、API Key、启用/停用；渠道下配置多个模型并设为默认、测试连接）；编辑 AI 助手全局系统提示词与提示词定向对话附加规则（支持 `{{prompt_id}}` / `{{prompt_title}}`，可恢复默认） |
| MCP 接入 | 端点、认证方式、HTTP / stdio 客户端配置、完整工具清单与参数 schema |
| API 令牌 | 创建只读/读写令牌、复制明文、切换权限、撤销、永久删除 |
| 数据与同步 | 导入/导出全量 JSON；手动推/拉到 GitHub 私有仓库 |
| 系统信息 | 版本与运行形态、修改密码、登出、命令行维护示例 |

服务启动时及之后每小时自动清理：过期登录会话、旧登录尝试记录、超过保留天数未更新的 AI 会话；单会话消息超过上限时按用户轮次边界裁剪旧消息（存在待确认动作时跳过裁剪）。

### MCP

- HTTP 端点：`POST http://<host>:8767/mcp`（无状态 Streamable HTTP，`Authorization: Bearer <API Token>`）
- stdio：`PM_API_URL=http://127.0.0.1:8767 PM_API_TOKEN=pm_... promptmanager mcp`
- 工具面（共 20 个）：
  - 只读（7）：`prompt_search` `prompt_get` `prompt_render` `prompt_versions` `prompt_version_diff` `folder_list` `tag_list`
  - 写入（13）：`prompt_create` `prompt_update` `prompt_delete` `prompt_bulk` `prompt_reorder` `prompt_version_rollback` `folder_create` `folder_update` `folder_delete` `folder_reorder` `tag_create` `tag_rename` `tag_delete`
- 只读令牌只能调用只读工具；写入需 `write` 令牌。令牌、同步配置、模型配置、改密码与账号管理不暴露给 MCP / LLM。

### 对话式管理

- 在「模型配置」中按**渠道 + 模型**管理：
  - **渠道**保存接口协议、Base URL、API Key 与启用状态，可随时停用/启用；
  - **OpenAI 兼容（Chat Completions）**：`/chat/completions`，支持流式与 Function Calling，适用于 OpenAI / DeepSeek / 通义千问 / Moonshot / 智谱 / Ollama / OpenRouter 等；
  - **Anthropic Messages**：`/v1/messages`，支持流式与工具调用，适用于 Claude 官方 API 及兼容服务；
  - 每个渠道下可配置多个模型，每个模型可设置名称、模型 ID，并选择跟随全局默认温度或单独设置温度（受全局温度范围约束），可设为默认；页面顶部可统一配置默认温度与允许的温度范围；AI 助手对话框输入框下方仅列出已启用渠道及其模型，并可在对话中随时调整温度（受全局范围约束）；
  - 停用渠道后，其下模型不会出现在对话框的模型选择中。
- 在提示词详情、卡片、表格行或编辑器中点击「AI 修改」，直接进入绑定该提示词的对话；对话按提示词隔离，可创建多个会话并切换。
- 工具调用步骤默认折叠，点击卡片查看调用参数与执行结果；长参数/长文本自动换行且卡片内部滚动；破坏性操作（删除、回滚等）刷新后仍保留确认卡片；多个待确认操作全部处理完才继续模型回合；AI 修改后主工作区自动刷新。
- API Key 使用 AES-256-GCM 加密存储（与 API Token / GitHub Token 共用 `<DATA_DIR>/token-enc.key`），接口只返回“已设置 + 尾 4 位”。
- 会话与消息保存在 SQLite；AI 助手系统提示词与保留策略可在管理后台调整。
- 内置 AI 助手默认系统提示词、定向对话附加规则与工具描述均包含变量语法说明（`{{变量名}}`、`{{变量名 | default(默认值)}}`、`\|` 转义竖线、引号内 `\n` 换行、只支持 `default` 过滤器、未知过滤器按字面保留）；迁移 019 会自动更新仍为旧默认文案的 AI 配置，不覆盖管理员自定义内容。

## 环境变量

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `HOST` | `0.0.0.0` | 监听地址 |
| `PORT` | `8767` | 监听端口 |
| `DATA_DIR` | `./data`（容器 `/data`） | SQLite `pm.db`、`token-enc.key` 与恢复快照目录 |
| `SESSION_TTL_HOURS` | `720` | 登录会话有效期 |
| `LOGIN_MAX_FAILURES` | `5` | 登录失败阈值 |
| `LOGIN_WINDOW_SECONDS` | `60` | 登录失败统计窗口 |
| `CORS_ORIGINS` | 空 | 精确 origin 白名单，逗号分隔；禁止 `*` |
| `TRUST_PROXY` | `false` | 有反向代理时设 `1`，来源 IP 取 `X-Forwarded-For` |
| `PUBLIC_ORIGIN` | 空 | 对外 HTTPS origin（只接受 `https://host[:port]`，如 `https://pm.example.com`）；设置后 cookie 加 `Secure` 并下发 HSTS，也作为 MCP 端点/同步实例默认来源。内网 HTTP 访问请留空 |
| `TOKEN_ENC_KEY` | 空 | 可选，64 位 hex 的 32 字节加密密钥；缺省自动生成 `<DATA_DIR>/token-enc.key`（0600） |
| `LOG_FILE` | 空 | 可选日志文件路径；设置后结构化日志同时写入 stderr 与文件（0600，按 10MB 轮转保留 5 个历史文件） |
| `SYNC_GITHUB_API_BASE` | `https://api.github.com` | 远程同步 GitHub API 基地址（测试可注入） |

## CLI 子命令

```text
promptmanager [serve]                          启动 HTTP 服务
promptmanager migrate                          执行数据库迁移
promptmanager healthcheck                      健康检查（容器 HEALTHCHECK）
promptmanager user set-password --username admin  从 stdin 读取口令
promptmanager token list|create|revoke|reveal|set-scope
promptmanager export --out backup.json
promptmanager get <id> | render <id> [--values '{...}']   # 使用 PM_API_TOKEN
promptmanager mcp                              MCP stdio 桥接
promptmanager version
```

## 从 1.x 升级

1. 备份 `DATA_DIR/pm.db`（建议连同 `-wal` / `-shm` 或先导出 JSON）。
2. 停旧服务，使用新 Go 镜像/二进制指向同一 `DATA_DIR` 启动；启动时自动迁移到 schema v19：兼容 Node 1.8/1.9 线的 008–010（变量记忆列、FTS WHEN 触发器、schema_migrations.checksum），v2 新迁移固定为 011–019；旧 v2.0.0 曾使用的 008–015 旧编号会被自动识别并重映射到 011–018（不需要手工改库）。
3. 原有管理员用户名口令、会话、API Token（含 `token_enc` 密文）、文件夹/标签/提示词/版本、同步配置保持不变；`system_prompt` 旧列仅兼容保留、不再使用并在下次更新时清空。
4. 旧 `node bin/pm.mjs ...` 命令替换为 `promptmanager ...`；旧 Node 服务不再需要。

> **v2.0.1 迁移修复说明**：v2.0.0 曾将自身 8 条迁移从 008 编号，与 Node 1.8/1.9 线的 008–010 冲突。v2.0.1 起迁移文件后移为 011–018，并包含 Node 008–010 兼容迁移；升级时会自动处理 v1.9 库、v7 老库、空库以及已手工绕过 v2.0.0 的库，无需人工修改 `schema_migrations`。

## 构建与测试

```bash
npm ci
npm run build:web      # Vite 构建并复制到 internal/webdist/files
npm run typecheck:web  # 前端 TypeScript 检查
npm run vet            # go vet ./...
npm test               # go test ./... + 前端类型检查
npm run build:server   # 生成 dist/promptmanager
```

- CI：`.github/workflows/ci.yml`
- 容器构建：`Dockerfile`；部署模板与说明见 `deploy/`
- 开发与维护约定：`AGENTS.md`

## 版本与 tag 管理

版本号、git tag 与发版流程的唯一标准来源是 [`VERSIONING.md`](VERSIONING.md)。正式版 tag 为 `vX.Y.Z`，预发布仅允许 `vX.Y.Z-beta.N`；发版前必须按该文件同步全部版本号声明位置（`package.json`、`package-lock.json`、`internal/app/util.go`、`README.md`、`deploy/README.md`、`docker-compose.yml`、`CHANGELOG.md`），并完成检查、提交、附注 tag 与推送流程；历史 tag 不重写。

## 许可

MIT

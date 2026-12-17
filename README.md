# PromptManager 2.0

**轻量、自托管、数据自持的 Prompt 管理器。** Go 单二进制 + SQLite + React/antd 前端，一个进程、一个端口、一个数据库文件；内置完整 MCP 工具面与基于大模型的对话式管理。

- **部署零依赖**：Docker 最终镜像为 distroless 静态镜像，容器里只有一个 Go 进程（无 Node、无 shell）。
- **数据兼容**：沿用原 SQLite 结构（WAL、FTS5 trigram），启动时自动执行内嵌迁移；原 1.x 的 `pm.db`、账号口令、API 令牌与 GitHub 同步配置可直接继续使用。
- **前端**：React 19 + antd 6 + Vite（构建产物内嵌进 Go 二进制）。
- **大模型**：配置任意 OpenAI 兼容接口，在「AI 助手」中通过对话创建、更新、移动、打标签、回滚提示词；删除/回滚等破坏性操作需二次确认。
- **不记录使用统计**：没有取用次数/通道统计/最近使用时间，复制、渲染、查看、MCP 调用不写统计记录，提示词列表与详情不有使用统计数据。
- **字段语义**：`user_prompt` 是唯一复制给 Agent 执行的完整自包含内容，也是变量提取/渲染的唯一来源；优化要求只以定向对话中用户当次说的内容为准；旧版 `system_prompt` 已彻底弃用（仅保留数据库旧列兼容，不展示、不进 API、不参与复制/渲染/优化）。
- **MCP**：Streamable HTTP（`POST /mcp`）与 stdio（`promptmanager mcp`）共用一套工具注册表；管理后台提供可视化 MCP 功能清单与接入配置。

## 快速开始

### Docker（推荐）

```bash
docker compose up -d --build
# 或者直接：
docker build -t promptmanager:2.0.0 .
docker run -d --name promptmanager -p 8767:8767 -v "$PWD/data:/data" promptmanager:2.0.0

# 首次设置管理员口令（从 stdin 读取，不进入环境变量、不进镜像）
printf '%s\n' '你的强口令' | docker exec -i promptmanager /app/promptmanager user set-password --username admin

curl -s http://127.0.0.1:8767/healthz   # {"status":"ok","version":"2.0.0"}
```

> 容器内以 nonroot（uid 65532）运行；使用宿主目录挂载时请确保目录属主可写：`sudo chown -R 65532:65532 ./data`。

### 从源码运行

需要 **Go ≥ 1.26**、**Node ≥ 20.19**（仅用于构建前端）。

```bash
npm ci
npm run build          # 构建前端并同步到 Go embed 目录，然后 go build -> dist/promptmanager
printf '%s\n' '你的强口令' | ./dist/promptmanager user set-password --username admin
DATA_DIR=./data PORT=8767 ./dist/promptmanager serve
```

开发前端时可运行 `npm run dev:web`；Go 服务使用 `./dist/promptmanager serve`。

## 功能概览

### 主工作区 `/`

- 三种视图：分栏 / 表格 / 卡片；拖拽排序、批量收藏/移动/删除
- 中文全文检索（FTS5 trigram + 两字词 LIKE 兜底）
- 提示词编辑、Markdown 预览、模板变量 `{{变量名}}` 与渲染复制
- 每次保存生成新版本时可填写一句简短的「版本修改备注」（最多 30 字），随版本历史保存，在版本表格 / 对比 / 详情中展示
- 版本历史（最多保留最近 10 版）、版本差异与一键回滚
- 文件夹树、标签、收藏
- 顶栏 `AI 助手` 打开对话抽屉；`管理` 进入独立管理后台

### 独立管理后台 `/admin`

左侧菜单统一管理全部后台能力：

| 菜单 | 内容 |
| --- | --- |
| 管理概览 | 提示词 / 文件夹 / 标签 / 令牌 / MCP 工具 / 模型状态与快捷入口 |
| AI 助手 | 对话式管理提示词、文件夹、标签、版本；工具调用过程可视化；破坏性操作确认/拒绝 |
| AI 会话管理 | 全局查看会话标题/关联提示词/消息数/时间；支持按最后更新时间筛选（今天 / 近 7 天 / 近 30 天 / 近 90 天 / 自定义日期范围）与快捷选择；单个或批量删除；清理空会话与过期会话；配置自动保留天数与单会话最大消息数 |
| 模型配置 | Base URL、API Key、模型名、Temperature；保存加密、测试连接；内置 OpenAI/DeepSeek/通义千问/Ollama 预设；并可在页面编辑 **AI 助手全局系统提示词** 与 **提示词定向对话附加规则**（支持 `{{prompt_id}}` / `{{prompt_title}}`，可恢复默认） |

> 服务启动及每小时自动清理：过期登录会话、旧登录尝试记录、超过保留天数未更新的 AI 会话；单会话消息超过上限时按用户轮次边界裁剪旧消息；待确认动作未处理完的会话暂不裁剪消息。
| MCP 接入 | 端点、认证方式、HTTP / stdio 客户端配置、完整工具清单（只读/写入/破坏性、参数 schema） |
| API 令牌 | 创建只读/读写令牌、复制明文、切换权限、撤销、永久删除 |
| 数据与同步 | 导入/导出全量 JSON；手动推/拉到 GitHub 私有仓库 |
| 系统信息 | 版本与运行形态、修改密码、登出、命令行维护示例 |

### MCP

- HTTP 端点：`POST http://<host>:8767/mcp`（无状态 Streamable HTTP，`Authorization: Bearer <API Token>`）
- stdio：`PM_API_URL=http://127.0.0.1:8767 PM_API_TOKEN=pm_... promptmanager mcp`
- 工具面（共 20 个）：
  - 只读：`prompt_search` `prompt_get` `prompt_render` `prompt_versions` `prompt_version_diff` `folder_list` `tag_list`
  - 写入：`prompt_create` `prompt_update` `prompt_delete` `prompt_bulk` `prompt_reorder` `prompt_version_rollback` `folder_create` `folder_update` `folder_delete` `folder_reorder` `tag_create` `tag_rename` `tag_delete`
- 只读令牌只能调用只读工具；写入需 `write` 令牌。令牌、同步配置、模型配置、改密码与账号管理不暴露给 MCP / LLM。

### 对话式管理

- 在「模型配置」保存任意 OpenAI 兼容服务（`/chat/completions`，支持流式与 Function Calling）。
- **针对提示词直接对话**：在详情面板、卡片、表格行或编辑器中点击「AI 修改」，直接进入绑定该提示词的对话——无需再告诉模型要改哪一条；AI 会把所有执行要求维护在用户提示词中，优化要求只以对话中用户当前的指令为准，旧版 `system_prompt` 字段彻底弃用：不展示、不进 API/工具、不参与复制/变量/渲染，旧值会在下次编辑该提示词时自动清空；对话记录按提示词隔离，可创建多个会话并随时切换。
- 对话过程：工具调用步骤默认折叠，点击卡片展开可查看调用参数与执行结果；长参数/长文本自动换行且卡片内部滚动，不撑破消息区；破坏性操作（删除、回滚等）在刷新页面后仍保留确认卡片；多个待确认操作会全部处理完才继续调用模型；AI 修改提示词/标签/文件夹后主工作区自动刷新。
- 示例：
  - “新建一个代码审查提示词，包含 language 和 code 两个变量”
  - “给标题包含「测试」的提示词加上 demo 标签，并移到测试文件夹”
  - “把刚才那条提示词备注改成‘已评审’”
  - “删除刚才创建的测试提示词” → 模型提出动作，界面出现确认卡片，点击确认后才执行。
- API Key 使用 AES-256-GCM 加密存储（与 API Token / GitHub Token 共用 `<DATA_DIR>/token-enc.key`），接口只返回“已设置 + 尾 4 位”。
- 会话与消息保存在 SQLite，支持历史会话切换、新建、删除。

## 环境变量

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `HOST` | `0.0.0.0` | 监听地址 |
| `PORT` | `8767` | 监听端口 |
| `DATA_DIR` | `./data`（容器 `/data`） | SQLite `pm.db`、`media/`、密钥文件与恢复快照目录 |
| `SESSION_TTL_HOURS` | `720` | 会话有效期 |
| `LOGIN_MAX_FAILURES` | `5` | 登录失败阈值 |
| `LOGIN_WINDOW_SECONDS` | `60` | 失败统计窗口 |
| `CORS_ORIGINS` | 空 | 精确 origin 白名单，逗号分隔；禁止 `*` |
| `TRUST_PROXY` | `false` | 有反向代理时设 `1`，来源 IP 取 `X-Forwarded-For` |
| `PUBLIC_ORIGIN` | 空 | 对外 origin（如 `https://pm.example.com`）；设置后 cookie 加 `Secure`，并作为 MCP 端点/同步实例默认来源 |
| `TOKEN_ENC_KEY` | 空 | 可选，64 位 hex 的 32 字节加密密钥；缺省自动生成 `<DATA_DIR>/token-enc.key`（0600） |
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
2. 停旧服务，使用新 Go 镜像/二进制指向同一 `DATA_DIR` 启动；服务启动时自动迁移到 schema v15（新增 `llm_*`、对话绑定提示词 `prompt_id`、`ai_assistant_settings` 系统提示词与保留策略配置、随版本保存的 `change_note` 版本修改备注；v15 移除使用统计表与令牌最近使用时间字段）。
3. 原有管理员用户名口令、会话、API Token（含 `token_enc` 密文）、文件夹/标签/提示词/版本、同步配置保持不变。
4. 旧 `node bin/pm.mjs ...` 命令替换为 `promptmanager ...`；旧 Node 服务不再需要。

## 构建与测试

```bash
npm ci
npm run build:web      # Vite 构建并复制到 internal/webdist/files
npm run typecheck:web  # 前端 TypeScript 检查
go test ./...          # Go 单元/集成测试（含 Node 兼容夹具、MCP、LLM 假服务端到端）
go vet ./...
npm run build:server   # 生成 dist/promptmanager
```

CI 配置见 `.github/workflows/ci.yml`；容器构建见 `Dockerfile` 与 `deploy/`。

## 许可

MIT

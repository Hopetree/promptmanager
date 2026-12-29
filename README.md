# PromptM (PromptManager)

**轻量、自托管、数据自持的 AI 提示词管理平台。** 一个 Go 进程 + 一个 SQLite 文件，管理你的提示词库，用内置 AI 助手对话式优化提示词，并通过 MCP 让任何 Agent 直接取用。

[![CI](https://github.com/Hopetree/promptmanager/actions/workflows/ci.yml/badge.svg)](https://github.com/Hopetree/promptmanager/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](go.mod)
[![Docker Hub](https://img.shields.io/docker/v/hopetree/promptmanager?label=docker%20hub&logo=docker&logoColor=white)](https://hub.docker.com/r/hopetree/promptmanager)
[![Docker Pulls](https://img.shields.io/docker/pulls/hopetree/promptmanager)](https://hub.docker.com/r/hopetree/promptmanager)
[![License](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

![工作台](docs/screenshots/workspace.png)

## 核心优势

- **AI 助手，对话式优化提示词**：直接针对某条提示词对话修改，支持 OpenAI 兼容与 Anthropic Messages 渠道、流式输出、工具调用与破坏性操作人工确认，AI 回复原生渲染 Markdown（代码高亮、表格自适应、横向滚动）。修改提示词时遵循版本规则并自动生成新版本。
- **MCP 原生接入，让 Agent 用上你的提示词库**：同一套工具注册表同时提供 Streamable HTTP（`POST /mcp`）与 stdio，共 20 个工具（7 个只读 / 13 个写入）。支持只读与读写 API Token 分权，删除、回滚等破坏性操作在 AI 对话中必须确认。
- **面向 Prompt 工程**：`{{变量名}}` 与 `{{变量名 | default(默认值)}}`、变量实时预览与缺失校验、记住变量值、Markdown 预览、版本快照 / 差异 / 回滚、修改备注、单条 `.md` 导出、中英文全文检索、文件夹 / 标签 / 收藏 / 拖拽排序。`user_prompt` 是唯一会被复制执行的内容，避免“多份提示词不同步”。
- **轻量、可自托管、数据自持**：Go 单二进制内嵌前端，运行只需一个进程和 SQLite（WAL + FTS5）；Docker 最终镜像为 distroless（无 Node、无 shell），数据、密钥、日志全部留在你自己的服务器。启动自动执行带 checksum 校验的数据库迁移，兼容 1.x 的 `pm.db`。
- **不收集使用统计**：没有取用次数、渠道统计或最近使用时间，查看、渲染、复制、MCP 调用均不写统计记录。

## 界面预览

| 提示词编辑 | 卡片视图 |
| --- | --- |
| ![提示词编辑](docs/screenshots/editor.png) | ![卡片视图](docs/screenshots/cards.png) |
| **变量填值与实时预览** | **AI 助手** |
| ![变量填值与实时预览](docs/screenshots/variables.png) | ![AI 助手](docs/screenshots/ai-assistant.png) |
| **MCP 接入与管理** | **模型与渠道配置** |
| ![MCP 接入](docs/screenshots/mcp.png) | ![模型配置](docs/screenshots/model-config.png) |

## 快速开始

### 容器部署（推荐）

```bash
docker pull hopetree/promptmanager:latest

sudo mkdir -p /data/promptmanager /var/log/promptmanager/app
sudo chown -R 65532:65532 /data/promptmanager /var/log/promptmanager/app

docker run -d --name promptmanager --restart unless-stopped \
  -p 8767:8767 \
  -v /data/promptmanager:/data \
  -v /var/log/promptmanager/app:/var/log/promptmanager \
  -e LOG_FILE=/var/log/promptmanager/promptmanager.log \
  hopetree/promptmanager:latest

# 首次设置管理员口令（只从 stdin 进库，不进环境变量、不进镜像）
printf '%s\n' '你的强口令' | docker exec -i promptmanager /app/promptmanager user set-password --username admin

curl -s http://127.0.0.1:8767/healthz   # {"status":"ok","version":"2.6.0"}
```

打开 `http://127.0.0.1:8767` 即可使用。`latest` 跟随最新正式发布版本，如需固定版本可改用对应版本 tag。数据与日志挂载在宿主机 `/data/promptmanager`、`/var/log/promptmanager/app`（容器内以 uid `65532` 运行，挂载目录需归属该用户）。使用 Compose 时只需把服务镜像设为 `image: hopetree/promptmanager:latest`，环境变量与挂载参数可参考仓库中的 `docker-compose.yml`。

### 从源码运行

需要 **Go ≥ 1.26**、**Node ≥ 20.19**（仅构建前端时需要）。

```bash
npm ci
npm run build
printf '%s\n' '你的强口令' | ./dist/promptmanager user set-password --username admin
DATA_DIR=./data PORT=8767 ./dist/promptmanager serve
```

前端开发时运行 `npm run dev:web`，`/api`、`/mcp`、`/healthz` 会代理到 `http://127.0.0.1:8767`（可用 `PM_DEV_API_TARGET` 覆盖）。

## 主要功能

- **工作台**：分栏 / 表格 / 卡片三种视图，文件夹树、标签、收藏、拖拽排序、批量收藏 / 移动 / 删除；中文友好的 SQLite FTS5 全文检索（trigram + 两字词 LIKE 兜底）。
- **变量与渲染**：`{{变量名}}` 与 `{{变量名 | default(默认值)}}`；变量名仅允许 1–64 位 Unicode 字母、数字、下划线 `_` 或连字符 `-`，不能包含空格（多词用下划线，如 `{{目标_技能}}`）。默认值支持成对引号保留空白与字面 `\n` 转义；支持「记住变量值」开关、一键清空、显式空串渲染为空、缺失变量提示。
- **版本管理**：只有标题 / 用户提示词 / 备注内容变化才生成新版本（最多保留最近 10 版），保存时填写修改备注；支持大弹窗左右对照 diff（长文本自动换行与弹窗内滚动）与一键回滚，收藏 / 移动 / 标签等操作不产生版本。详情与编辑器均提供「复制源码」（保留变量）和按变量渲染的 `.md` 导出。
- **AI 助手**：按「渠道 + 模型」配置（OpenAI 兼容 `/chat/completions`、Anthropic `/v1/messages`），支持全局温度与模型独立温度、连接测试、启用 / 停用；可在提示词详情或编辑器中绑定提示词开启专属对话，多会话切换；工具调用卡片默认折叠，待确认操作刷新后仍保留；系统提示词、定向对话附加规则与快捷提示词可在后台配置。API Key 使用 AES-256-GCM 加密存储，只回显尾 4 位。
- **MCP**：`POST /mcp`（Streamable HTTP）与 `promptmanager mcp`（stdio）共用工具注册表；管理后台「MCP 接入」展示端点、客户端配置与实时工具清单，支持只读 / 读写令牌权限隔离。
- **管理后台**：概览、AI 助手、AI 会话管理（日期筛选、批量删除、保留天数与消息上限）、模型配置、MCP 接入、API 令牌、数据导入导出与 GitHub 私有仓库同步、系统信息。
- **安全与运维**：Argon2id 口令哈希、会话 cookie、登录限流、`PUBLIC_ORIGIN` 控制 Secure cookie / HSTS、`/api/*` 安全响应头、`pm.db` 及密钥文件权限 `0600`、启动自动迁移并校验 checksum。

### MCP 接入示例

```json
{
  "mcpServers": {
    "promptmanager": {
      "type": "http",
      "url": "http://127.0.0.1:8767/mcp",
      "headers": { "Authorization": "Bearer <API Token>" }
    }
  }
}
```

```bash
# stdio 桥接
PM_API_URL=http://127.0.0.1:8767 PM_API_TOKEN=pm_xxx promptmanager mcp
```

只读令牌仅能调用 `prompt_search`、`prompt_get`、`prompt_render`、`prompt_versions`、`prompt_version_diff`、`folder_list`、`tag_list`；创建、修改、删除、回滚等写入工具需要写权限令牌。令牌、同步配置、模型配置与账号管理不暴露给 MCP / LLM。

## 配置

常用环境变量（完整说明见 [`deploy/promptmanager.env.example`](deploy/promptmanager.env.example)）：

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `HOST` / `PORT` | `0.0.0.0` / `8767` | 监听地址与端口 |
| `DATA_DIR` | `./data`（容器 `/data`） | `pm.db`、`token-enc.key` 与恢复快照目录 |
| `PUBLIC_ORIGIN` | 空 | 对外 HTTPS 地址（如 `https://pm.example.com`）；设置后 cookie 加 `Secure` 并下发 HSTS，内网 HTTP 访问请留空 |
| `TRUST_PROXY` | 空 | 经反向代理部署时设为 `1`，来源 IP 取 `X-Forwarded-For` |
| `CORS_ORIGINS` | 空 | 逗号分隔的精确 origin 白名单，禁止 `*` |
| `SESSION_TTL_HOURS` | `720` | 登录会话有效期 |
| `LOGIN_MAX_FAILURES` / `LOGIN_WINDOW_SECONDS` | `5` / `60` | 登录失败限流阈值与窗口 |
| `TOKEN_ENC_KEY` | 自动生成 | 64 位 hex 的 32 字节加密密钥，缺省写入 `<DATA_DIR>/token-enc.key` |
| `LOG_FILE` | 空 | 日志文件路径；设置后同时写 stderr 与文件（10MB 轮转保留 5 个） |

## CLI

```text
promptmanager [serve]                               启动 HTTP 服务
promptmanager migrate                               执行数据库迁移
promptmanager healthcheck                           健康检查（容器 HEALTHCHECK）
promptmanager user set-password --username admin    从 stdin 读取口令
promptmanager token list|create|revoke|reveal|set-scope
promptmanager export --out backup.json
promptmanager get <id> | render <id> [--values '{...}']
promptmanager mcp                                   MCP stdio 桥接
promptmanager version
```

## 开发与部署

```bash
npm ci
npm test               # go test ./... + 前端 TypeScript 检查
npm run vet            # go vet ./...
npm run build:web      # Vite 构建并同步到 internal/webdist/files
npm run build:server   # 生成 dist/promptmanager
```

- 容器构建：`Dockerfile`（本地构建镜像标签 `promptmanager:2.6.0`）；systemd / 反向代理等部署模板见 [`deploy/`](deploy/README.md)
- 开发约定与架构说明：[`AGENTS.md`](AGENTS.md)
- 版本、tag 与发版流程：[`VERSIONING.md`](VERSIONING.md)；变更记录：[`CHANGELOG.md`](CHANGELOG.md)

### 升级与数据兼容

升级前备份 `DATA_DIR/pm.db`（建议连同 `-wal` / `-shm` 或先导出 JSON）。新版本启动时会自动迁移到最新 schema 并校验已应用迁移的 checksum；1.x 的 `pm.db`、账号口令、API Token、提示词 / 版本 / 文件夹 / 标签 / 同步配置可继续使用。`system_prompt` 旧列仅作兼容保留，不再展示或参与执行。

## 许可

[MIT](LICENSE)

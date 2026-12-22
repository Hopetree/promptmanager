# 版本与 tag 管理规范（VERSIONING）

> 本文件是本项目**版本号、git tag 与发版流程的唯一标准来源**。
> 后续所有会话、所有 agent 在执行版本判定、发版、打 tag 前必须先读本文件并按其执行，不再重复向用户索要规则。

## 1. tag 命名格式（强制）

1. **正式版**：`vX.Y.Z`，例如 `v1.4.2`、`v2.2.4`。
2. **非正式版**：`vX.Y.Z-beta.N`，例如 `v1.4.2-beta.1`（`Z` 与 `beta` 之间是连字符 `-`，`beta` 与 `N` 之间是点号 `.`）。
3. 固定规则：
   - 小写 `v` 开头，紧跟 `X.Y.Z` 三段非负整数；不得写成 `1.4.2`、`v1.4`、`V1.4.2`、`release-1.4.2`。
   - 非正式版只允许 `-beta.N` 后缀；不得出现 `vX.Y.Z.beta.N`（点号连接）、`vX.Y.Z-betaN`、`vX.Y.Z-beta1`、`-rc.1`、`.alpha.1`、`.dev`、`-SNAPSHOT`、`final` 等其它形式（用户明确要求扩展时才例外，并在输出中注明）。
   - `N` 从 1 开始；同一 `X.Y.Z` 下每次预发布递增 1（`-beta.1` → `-beta.2`）。
   - 一旦发布正式版 `vX.Y.Z`，该 `X.Y.Z` 的 beta 序列即结束，后续改动必须递增版本号，不得再出现该版本的 `-beta.N+1`。
   - 不使用 `latest`、`stable`、`vX.Y.Z.new`、`vX.Y.Z-old` 等无意义命名；不得出现四段数字（如 `v1.4.2.1`）作为正式版。
   - 同一版本不得存在同义 tag（如 `v1.4.2.beta.1`、`v1.4.2-rc.1`）。
   - 打标一律使用 annotated tag：`git tag -a <tag> -m "<一句话说明本次发布内容>"`。

## 2. 改哪一位数字（强制判定顺序）

| 改动类型 | 动作 | 示例 |
| --- | --- | --- |
| 大型改动：架构重构、模块拆分或合并、不兼容的 API/协议/数据格式变更、整体重写、地基性技术选型更换 | X + 1，Y 与 Z 归零 | `v1.4.2` → `v2.0.0` |
| 涉及数据库改动：表结构、字段、索引、约束、migration、数据回填或清洗脚本 | Y + 1，Z 归零 | `v1.4.2` → `v1.5.0` |
| 新增功能（即使同时含数据库改动也成立） | Y + 1，Z 归零 | `v1.4.2` → `v1.5.0` |
| 小改动：bug 修复、文案/样式微调、配置调整、日志与埋点补充、依赖小版本升级、测试补充 | Z + 1 | `v1.4.2` → `v1.4.3` |

判定细则：

1. 一次改动同时命中多类时，取影响面最大的一类（X 优先于 Y，Y 优先于 Z）；给出更低版本号即为错误。
2. 四类都不命中时（如仅改注释、仅内部格式整理），按最小改动取 Z + 1，并在判定依据注明「仅文档/格式类改动，按最小改动处理」；若改动尚未合入或无需发布，明确写「本次无需新 tag」并说明原因。
3. 升到新的 X 或 Y 时，必须显式说明被归零的位（如 `v1.4.2` → `v2.0.0`，Y、Z 归零）。
4. 非正式版：先按上表算出目标 `X.Y.Z`，再追加 `-beta.N`；`N` = 仓库中该 `X.Y.Z` 下已存在的最大 beta 序号 + 1，不存在则为 1。若环境无法读取仓库 tag，如实说明并请用户提供已有 tag，不得凭空假定序号。
5. 不得因为「觉得版本号太大」而降级，也不得跳号。

## 3. tag 与版本号必须一致

1. 正式版 `vX.Y.Z` ↔ 版本声明值 `X.Y.Z`；非正式版 `vX.Y.Z-beta.N` ↔ 版本声明值 `X.Y.Z-beta.N`（版本号不带 `v`，按本项目既有惯例；tag 名称带 `v`；不得写成 `X.Y.Z.beta.N`）。
2. 每次发版前必须检查并同步以下**全部**版本号声明位置，不得只改一处：
   - `package.json` → `version` 字段
   - `package-lock.json` → 根 `version` 与 `packages[""].version`
   - `internal/app/util.go` → `const Version`（`/healthz` 与 CLI `version` 的运行时版本来源）
   - `README.md` → Docker 构建/运行镜像 tag（`promptmanager:<version>`）与 `/healthz` 示例版本
   - `deploy/README.md` → 容器构建/运行镜像 tag
   - `docker-compose.yml` → `image: promptmanager:<version>`
   - `CHANGELOG.md` → 最新发布标题 `## [<version>] — YYYY-MM-DD`（预发布为 `## [X.Y.Z-beta.N] — YYYY-MM-DD`）
   - 以后新增的任何版本声明位置（如 Helm chart、其它部署清单、发布文档等）也必须纳入同步并更新本节清单
3. tag 指向的提交中所有版本号声明必须已是目标版本；`/healthz` 返回的 `version` 必须等于 tag 去掉前缀 `v` 的字符串。
4. 发现代码版本号与现有 tag 不一致时，不得沉默：必须在输出中列出差异并按目标版本同步；**历史 tag 一律不重写、不删除、不移动，只报告**。
5. 导出文件中的 `schema_version`（当前为 `1`，定义见 `web/src/pure.ts` 与 Go 导入校验）和数据库迁移版本（`migrations/` + `schema_migrations`）**不是项目发版版本号**：
   - 导出格式只有发生不兼容变化时才调整 `schema_version`，并必须在 `CHANGELOG` 标注破坏性变更；
   - 数据库新增 migration 属于「涉及数据库改动」，按第 2 节通常应升 Y（若同时是新增功能也升 Y；大型重构按 X）；
   - 项目版本升级不自动修改 `schema_version` 或数据库 schema 版本。

## 4. 发布与打标推送步骤（固定顺序）

1. 判定版本号：读取最新 tag、现有 beta 序列与全部版本声明位置，按第 2 节判定 `X.Y.Z`（或 `X.Y.Z-beta.N`）。
2. 同步修改第 3 节列出的全部版本号声明文件。
3. 更新 `CHANGELOG.md`，记录本次版本段落与改动摘要。
4. 运行项目质量检查：`npm test`（Go 测试 + 前端类型检查）、`npm run vet`，必要时执行 `npm run build` 与端到端验证；全部通过后才能打 tag。
5. 提交代码（提交中必须已包含新版本号）：
   ```bash
   git add -A
   git commit -m "<type>: <说明> (<version>)"
   ```
6. 打 annotated tag：
   ```bash
   git tag -a vX.Y.Z -m "<一句话说明本次发布内容>"
   # 或预发布：git tag -a vX.Y.Z-beta.N -m "<一句话说明本次发布内容>"
   ```
7. 推送：先推提交，再推 tag（本项目 `origin` 配置了 GitHub 与内网 Gitea 两个 `pushurl`，一次 push 同步两个远端）：
   ```bash
   git push origin main
   git push origin vX.Y.Z
   ```
8. 发布后复核：`git ls-remote --tags origin <tag>`、`git status --short`，以及部署后 `curl -s /healthz` 返回的 `version` 与目标版本逐字一致。

## 5. 禁止事项

- 禁止给出不符合 `vX.Y.Z` 或 `vX.Y.Z-beta.N` 的 tag 名，尤其禁止已废弃的 `vX.Y.Z.beta.N` 点号写法。
- 禁止让项目版本号与 tag 不一致；禁止只打 tag 不更新版本号声明文件，或只改一处版本号。
- 禁止修改、删除、移动、重打、强推历史 tag；禁止使用 `git tag -f`、`git push --force`。
- 禁止在改动类型或是否正式版不明确时猜版本号；可先从仓库读取项目路径与当前版本，仍不明确时询问用户。
- 禁止为「好看」而降低版本号或跳号。
- 禁止在未获用户确认前擅自改版本号、打 tag 或推送远端。
- 禁止只写「按规范执行」而不写具体命中哪一类改动、哪一位数字变化。

## 6. 规范变更流程

- 只有用户明确要求时才修改本规范（例如调整后缀写法、判定口径）。
- 变更前先说明影响范围（历史 tag 如何对待、已有版本号声明是否需改），并同步更新本文件及 `AGENTS.md` / `README.md` 中的引用说明。
- 历史 tag 不因规范变更而重写，只报告不合规项与今后的合规映射建议。
- 历史 Node 分支（v1.9.0 时代的 `docs/versioning.md`）曾允许 `-alpha` / `-rc` 等预发布后缀，该旧文档不在当前 `main` 工作区且与本规范冲突；自本规范生效起，统一以本文件为准，旧口径不再适用。

## 7. 当前仓库状态（记录基线，发版时以实际仓库为准）

- 当前最新 tag：`v2.5.2-beta.1`；已有 35 个 tag 均符合 `vX.Y.Z` 或 `vX.Y.Z-beta.N` 格式。
- 当前版本声明值：`2.5.2-beta.1`（`package.json`、`package-lock.json` 根条目、`internal/app/util.go`、`README.md`、`deploy/README.md`、`docker-compose.yml`、`CHANGELOG.md` 已一致）。
- 当前数据库 migration 最新版本：`024`（schema v24）。

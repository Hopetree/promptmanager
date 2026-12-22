/** 服务端契约类型（BRIEF §6.1 / §6.4；字段名固定，改了就会和 AC 对不上）。 */

export interface Prompt {
  id: number;
  title: string;
  user_prompt: string;
  notes: string;
  folder_id: number | null;
  tags: string[];
  favorite: boolean;
  remember_variables: boolean;
  created_at: string;
  updated_at: string;
  version_no: number;
}

export interface PromptListResponse {
  total: number;
  limit: number;
  offset: number;
  items: Prompt[];
  /** FR-141：只有请求 `include=folder_counts` 才存在；计数失败时是 null */
  folder_counts?: Record<string, number> | null;
  /** 全库统计（不随搜索/筛选变化）：用于侧栏计数，避免与当前列表结果口径混淆 */
  library_counts?: { prompts: number; favorites: number } | null;
}

/** POST/PUT 的可写字段（BRIEF §6.1） */
export interface PromptWritable {
  title?: string;
  user_prompt?: string;
  notes?: string;
  folder_id?: number | null;
  tags?: string[];
  favorite?: boolean;
  remember_variables?: boolean;
  /** 版本修改备注：随本次保存生成的新版本一起保存 */
  change_note?: string;
}

export interface Folder {
  id: number;
  name: string;
  parent_id: number | null;
  sort_order: number;
}

export interface Tag {
  id: number;
  name: string;
  count: number;
}

export interface VersionSummary {
  version_no: number;
  created_at: string;
  title: string;
  change_note: string;
}

export interface RenderResult {
  user_prompt: string;
  missing: string[];
}

/**
 * 列表筛选（界面本地状态；映射到 `GET /api/prompts` 的查询参数）。
 * v17 取消「管理页」后，筛选是唯一页面的状态，因此类型上移到契约旁边的共享层。
 */
export interface PromptListFilters {
  q: string;
  folderId: number | null;
  tag: string | null;
  favorite: boolean;
  /** FR-70 / D-28：updated（最近更新）/ custom（自定义顺序） */
  sort: 'updated' | 'custom';
  page: number;
  pageSize: number;
}


export interface TokenSummary {
  id: number;
  name: string;
  created_at: string;
  revoked_at: string | null;
  /** FR-94：明文是否还能再查看（= 库里存了密文）。存量 token 为 false（不可恢复，建议撤销后重建）。 */
  revealable: boolean;
  /** FR-103：令牌权限 —— `read` 只读（检索/查看/渲染）、`write` 读写（还能改资源）。 */
  scope: 'read' | 'write';
}

/** 创建 token 的响应：**明文只在这一个响应里出现一次**（BRIEF §5）。 */
export interface CreatedToken extends TokenSummary {
  token: string;
}

export interface ImportResult {
  mode: 'replace' | 'merge';
  imported: { folders: number; tags: number; prompts: number };
}

export interface ExportFile {
  app: string;
  schema_version: number;
  exported_at: string;
  folders: unknown[];
  tags: unknown[];
  prompts: unknown[];
}

// ───────────────────────── FR-125 远程数据同步（阶段 59） ─────────────────────────

/** `GET/PUT /api/sync/config` 的响应：**只回脱敏形状**，绝不含 token 明文。 */
export interface SyncConfigView {
  configured: boolean;
  repo: string;
  instance: string;
  path: string;
  branch: string;
  /** 库里是否已存令牌（密文）。 */
  token_set: boolean;
  /** 令牌尾 4 位（只用于让用户确认"是不是这把"）。 */
  token_tail: string | null;
}

/** `PUT /api/sync/config` 的请求体：`token` 省略 = 沿用库里已有的。 */
export interface SyncConfigInput {
  repo: string;
  instance: string;
  path: string;
  token?: string;
  branch?: string;
}

/** `POST /api/sync/test` 的结果：`stage` 是机器可读的区分度，`message` 是中文可执行提示。 */
export interface SyncTestResult {
  ok: boolean;
  stage: 'ok' | 'unauthorized' | 'forbidden' | 'not_found' | 'no_file' | 'rate_limited' | 'network' | 'upstream';
  message: string;
  repo: string;
  path: string;
  branch: string;
  file_exists: boolean | null;
  file_sha: string | null;
  can_push: boolean | null;
  default_branch: string | null;
}

/** `POST /api/sync/push` 的结果（`dry_run: true` 时 `commit_sha` 为 null）。 */
export interface SyncPushResult {
  dry_run: boolean;
  repo: string;
  path: string;
  branch: string;
  prompts: number;
  folders: number;
  tags: number;
  bytes: number;
  exists: boolean;
  action: 'create' | 'overwrite';
  current_sha: string | null;
  remote_sha: string | null;
  commit_sha: string | null;
  attempts: number;
  exported_at: string;
}

/** `POST /api/sync/pull` 的结果。 */
export interface SyncPullResult {
  mode: 'merge' | 'replace';
  imported: { folders: number; tags: number; prompts: number };
  remote_sha: string;
  /** `replace` 前自动写的本地快照文件名（`merge` 时为 null）。 */
  snapshot: string | null;
  snapshot_kept: number;
}

// ───────────────────────── Go 重构新增：MCP 清单 / 大模型配置与对话 ─────────────────────────

export interface MCPToolInfo {
  name: string;
  title: string;
  description: string;
  group: string;
  scope: 'read' | 'write';
  destructive: boolean;
  input_schema: Record<string, unknown>;
}

export interface MCPInventory {
  endpoint: string;
  auth: string;
  transports: Array<Record<string, unknown>>;
  tools: MCPToolInfo[];
  counts: { total: number; read: number; write: number; destructive: number };
}

export type LLMProtocol = 'openai-compatible' | 'anthropic';

export interface LLMConfigView {
  configured: boolean;
  protocol?: LLMProtocol;
  base_url: string;
  model: string;
  api_key_set: boolean;
  api_key_tail: string | null;
  temperature: number;
}

/** 渠道：保存协议 / Base URL / API Key / 启用状态；一个渠道下可以配置多个模型。 */
export interface LLMChannelView {
  id: number;
  name: string;
  protocol: LLMProtocol;
  base_url: string;
  api_key_set: boolean;
  api_key_tail: string | null;
  enabled: boolean;
  models: LLMModelView[];
  created_at: string;
  updated_at: string;
}

export interface LLMChannelInput {
  name?: string;
  protocol: LLMProtocol;
  base_url: string;
  api_key?: string;
  enabled?: boolean;
}

/** 模型配置项（GET /api/llm/models）。API Key 永不回显，只返回是否已设置与尾 4 位。 */
export interface LLMModelView {
  id: number;
  name: string;
  protocol: LLMProtocol;
  base_url: string;
  model: string;
  api_key_set: boolean;
  api_key_tail: string | null;
  temperature: number;
  /** true 表示该模型单独设置温度；false 时跟随全局默认温度 */
  temperature_custom: boolean;
  is_default: boolean;
  channel_id: number;
  channel_name: string;
  channel_enabled: boolean;
  created_at: string;
  updated_at: string;
}

export interface LLMTemperatureSettingsView {
  default_temperature: number;
  min_temperature: number;
  max_temperature: number;
  updated_at: string;
}

export interface LLMModelInput {
  name?: string;
  protocol?: LLMProtocol;
  base_url?: string;
  model: string;
  api_key?: string;
  /** number = 单独设置温度；null = 跟随全局默认温度；省略 = 保持不变 */
  temperature?: number | null;
  temperature_custom?: boolean;
  is_default?: boolean;
  channel_id?: number;
}

export interface LLMTestResult {
  ok: boolean;
  message: string;
  model?: string;
  protocol?: LLMProtocol;
  endpoint?: string;
  latency_ms?: number;
}

export interface LLMConversation {
  id: string;
  title: string;
  created_at: string;
  updated_at: string;
  /** 绑定的提示词 id（NULL / 缺省 = 通用对话） */
  prompt_id?: number | null;
  prompt_title?: string | null;
  message_count?: number;
  model_id?: number | null;
  model_name?: string | null;
  temperature?: number | null;
}

export interface PendingLLMAction {
  action_id: string;
  tool_name: string;
  title: string;
  description: string;
  arguments: unknown;
  tool_call_id?: string;
  created_at?: string;
}

export interface LLMMessage {
  id?: number;
  role: 'user' | 'assistant' | 'tool' | 'system';
  content: string;
  tool_calls?: unknown;
  tool_call_id?: string;
  name?: string;
  created_at?: string;
}

export interface AssistantSettingsView {
  system_prompt: string;
  bound_prompt_template: string;
  general_suggestions: string[];
  bound_suggestions: string[];
  default_system_prompt: string;
  default_bound_prompt_template: string;
  default_general_suggestions: string[];
  default_bound_suggestions: string[];
  conversation_retention_days: number;
  max_messages_per_conversation: number;
  default_conversation_retention_days: number;
  default_max_messages_per_conversation: number;
  updated_at: string;
}

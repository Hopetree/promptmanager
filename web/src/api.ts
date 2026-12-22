/**
 * 同源 HTTP 客户端：浏览器只用 cookie 会话（`pm_sid`，HttpOnly），没有 Bearer token 的场景。
 * 一律 `credentials: 'same-origin'`（默认值，这里显式写出以表明意图）；不自建 HTTP 层、不做重试/加解密。
 */
import { buildPromptListQuery, type PromptListQueryParams } from './pure';
import { notifySessionExpired } from './session';
import type {
  CreatedToken,
  ExportFile,
  Folder,
  AssistantSettingsView,
  LLMChannelInput,
  LLMChannelView,
  LLMConfigView,
  LLMConversation,
  LLMMessage,
  LLMModelInput,
  LLMModelView,
  LLMProtocol,
  LLMTemperatureSettingsView,
  LLMTestResult,
  MCPInventory,
  PendingLLMAction,
  ImportResult,
  Prompt,
  PromptListResponse,
  PromptWritable,
  RenderResult,
  SyncConfigInput,
  SyncConfigView,
  SyncPullResult,
  SyncPushResult,
  SyncTestResult,
  Tag,
  TokenSummary,
  VersionSummary,
} from './types';

export class ApiError extends Error {
  readonly status: number;
  readonly code: string | undefined;
  /** 服务端 400 响应里的 `details`（如 `invalid_import` 的逐条原因） */
  readonly details: unknown;
  /** 服务端 400 响应里的 `message`（如 `invalid_password` 的规则说明，FR-67） */
  readonly serverMessage: string | undefined;

  constructor(status: number, code: string | undefined, message: string, details?: unknown, serverMessage?: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.details = details;
    this.serverMessage = serverMessage;
  }
}

interface ErrorBody {
  error?: unknown;
  details?: unknown;
  message?: unknown;
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const response = await fetch(path, {
    method,
    credentials: 'same-origin',
    headers: {
      accept: 'application/json',
      ...(body === undefined ? {} : { 'content-type': 'application/json' }),
    },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  });

  const text = await response.text();
  let json: unknown;
  try {
    json = text === '' ? undefined : JSON.parse(text);
  } catch {
    json = undefined;
  }

  if (!response.ok) {
    // Single point for expired-session handling (callers still format their own message).
    if (response.status === 401) notifySessionExpired();
    const errorBody = (json ?? {}) as ErrorBody;
    const code = typeof errorBody.error === 'string' ? errorBody.error : undefined;
    throw new ApiError(
      response.status,
      code,
      `HTTP ${String(response.status)}${code === undefined ? '' : ` ${code}`}`,
      errorBody.details,
      typeof errorBody.message === 'string' ? errorBody.message : undefined,
    );
  }
  return json as T;
}

export const api = {
  /** 会话探测：未登录返回 null（不是异常）。 */
  async me(): Promise<{ username: string } | null> {
    try {
      return await request<{ username: string }>('GET', '/api/me');
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) return null;
      throw error;
    }
  },

  login: (username: string, password: string) =>
    request<{ ok: true; username: string }>('POST', '/api/login', { username, password }),

  logout: () => request<void>('POST', '/api/logout'),

  /** FR-67：界面改口令。成功 204；当前密码错是 400 `invalid_old_password`（**不是 401**，不会被当会话失效）。 */
  changePassword: (oldPassword: string, newPassword: string) =>
    request<void>('POST', '/api/password', { old_password: oldPassword, new_password: newPassword }),

  listPrompts: (params: PromptListQueryParams) =>
    request<PromptListResponse>('GET', `/api/prompts${buildPromptListQuery(params)}`),

  getPrompt: (id: number) => request<Prompt>('GET', `/api/prompts/${String(id)}`),

  createPrompt: (input: PromptWritable) => request<Prompt>('POST', '/api/prompts', input),

  updatePrompt: (id: number, input: PromptWritable) => request<Prompt>('PUT', `/api/prompts/${String(id)}`, input),

  deletePrompt: (id: number) => request<void>('DELETE', `/api/prompts/${String(id)}`),

  /** FR-70：按拖拽结果落库（当前视图内的完整新顺序）；服务端校验非法 id → 400，幂等。 */
  reorderPrompts: (ids: number[]) => request<void>('PATCH', '/api/prompts/order', { ids }),

  /**
   * FR-77 ⑥：表格多选后的**批量动作**（一次调用只发 1 个请求；服务端整批一个事务）。
   * `folder_id` 只在 `action === 'move'` 时传（`null` = 移回「未归类」）。
   */
  bulkPrompts: (action: 'favorite' | 'move' | 'delete', ids: number[], folderId?: number | null) =>
    request<{ action: string; affected: number }>('POST', '/api/prompts/bulk', {
      action,
      ids,
      ...(folderId === undefined ? {} : { folder_id: folderId }),
    }),

  versions: (id: number) => request<{ items: VersionSummary[] }>('GET', `/api/prompts/${String(id)}/versions`),

  diff: (id: number, from: number, to: number) =>
    request<{ diff: string }>('GET', `/api/prompts/${String(id)}/diff?from=${String(from)}&to=${String(to)}`),

  rollback: (id: number, versionNo: number) =>
    request<Prompt>('POST', `/api/prompts/${String(id)}/versions/${String(versionNo)}/rollback`),

  variables: (id: number) =>
    request<{ variables: string[]; defaults: Record<string, string> }>('GET', `/api/prompts/${String(id)}/variables`),

  render: (id: number, values: Record<string, string>) =>
    request<RenderResult>('POST', `/api/prompts/${String(id)}/render`, { values }),



  renderMarkdown: (markdown: string) => request<{ html: string }>('POST', '/api/render/markdown', { markdown }),

  folders: () => request<{ items: Folder[] }>('GET', '/api/folders'),

  createFolder: (name: string, parentId: number | null) =>
    request<Folder>('POST', '/api/folders', { name, parent_id: parentId }),

  renameFolder: (id: number, name: string) => request<Folder>('PUT', `/api/folders/${String(id)}`, { name }),

  deleteFolder: (id: number) => request<void>('DELETE', `/api/folders/${String(id)}`),

  /** FR-70：同一父级下的文件夹重排（跨父级会被服务端拒成 400）。 */
  reorderFolders: (parentId: number | null, ids: number[]) =>
    request<void>('PATCH', '/api/folders/order', { parent_id: parentId, ids }),

  tags: () => request<{ items: Tag[] }>('GET', '/api/tags'),

  createTag: (name: string) => request<Tag>('POST', '/api/tags', { name }),

  renameTag: (id: number, name: string) => request<Tag>('PUT', `/api/tags/${String(id)}`, { name }),

  deleteTag: (id: number) => request<void>('DELETE', `/api/tags/${String(id)}`),

  exportAll: () => request<ExportFile>('GET', '/api/export'),

  importAll: (mode: 'replace' | 'merge', data: unknown) => request<ImportResult>('POST', '/api/import', { mode, data }),


  tokens: () => request<{ items: TokenSummary[] }>('GET', '/api/tokens'),

  /** FR-103：新建令牌可指定权限；**不传 = 只读**（服务端缺省）。 */
  createToken: (name: string, scope?: 'read' | 'write') =>
    request<CreatedToken>('POST', '/api/tokens', scope === undefined ? { name } : { name, scope }),

  revokeToken: (id: number) => request<void>('DELETE', `/api/tokens/${String(id)}`),
  /**
   * FR-105：**改已有令牌的权限**（只读 ↔ 读写）。**立即生效**（服务端每个请求都查库、不缓存）。
   * 返回该行最新的摘要 —— 界面用它**只更新那一行**（不发整表刷新、不重载页面）。
   */
  setTokenScope: (id: number, scope: 'read' | 'write') =>
    request<TokenSummary>('PATCH', `/api/tokens/${String(id)}`, { scope }),
  /** FR-94：查看 token 明文（**只允许会话 cookie**；Bearer 调会被 403）。 */
  revealToken: (id: number) => request<{ token: string }>('POST', `/api/tokens/${String(id)}/reveal`),
  /** FR-96：**硬删除**已撤销的 token（未撤销 → 409；真删行、审计一并消失）。 */
  deleteTokenPermanently: (id: number) => request<void>('DELETE', `/api/tokens/${String(id)}/permanent`),

  // ───────────────────── FR-125 远程数据同步（阶段 59，仅会话可用） ─────────────────────

  /** 读同步配置：**只回脱敏形状**（`token_set` + 尾 4 位），永远拿不到明文。 */
  syncConfig: () => request<SyncConfigView>('GET', '/api/sync/config'),

  /** 写同步配置：`token` 省略 = 沿用库里已有的密文（界面看不到明文，改分支不必重粘）。 */
  putSyncConfig: (input: SyncConfigInput) => request<SyncConfigView>('PUT', '/api/sync/config', input),

  /** 测试连接：区分 token 无效 / 无权限 / 仓库或路径不存在 / 云端还没有文件。 */
  syncTest: () => request<SyncTestResult>('POST', '/api/sync/test'),

  /**
   * 上传全量快照。`dryRun: true`（界面一律先走这步）= **只读远端**，返回条数 / 目录数 /
   * 解析后的完整目标路径 / 新建还是覆盖，供界面弹二次确认；真正推送才传 `false`。
   */
  syncPush: (dryRun: boolean) => request<SyncPushResult>('POST', '/api/sync/push', { dry_run: dryRun }),

  /** 从云端恢复：`replace` 必须带 `confirm: true`，且服务端会先自动写本地快照。 */
  syncPull: (mode: 'merge' | 'replace', confirm: boolean) =>
    request<SyncPullResult>('POST', '/api/sync/pull', { mode, confirm }),

  // ───────────────────── Go 重构：MCP 清单 / 大模型配置与对话 ─────────────────────

  mcpInventory: () => request<MCPInventory>('GET', '/api/mcp/inventory'),

  llmConfig: () => request<LLMConfigView>('GET', '/api/llm/config'),
  llmChannels: () => request<{ items: LLMChannelView[] }>('GET', '/api/llm/channels'),
  createLLMChannel: (input: LLMChannelInput) => request<LLMChannelView>('POST', '/api/llm/channels', input),
  updateLLMChannel: (id: number, input: Partial<LLMChannelInput>) =>
    request<LLMChannelView>('PUT', `/api/llm/channels/${String(id)}`, input),
  deleteLLMChannel: (id: number) => request<void>('DELETE', `/api/llm/channels/${String(id)}`),
  llmModels: () => request<{ items: LLMModelView[]; default_id: number | null }>('GET', '/api/llm/models'),
  createLLMModel: (input: LLMModelInput) => request<LLMModelView>('POST', '/api/llm/models', input),
  updateLLMModel: (id: number, input: Partial<LLMModelInput>) =>
    request<LLMModelView>('PUT', `/api/llm/models/${String(id)}`, input),
  deleteLLMModel: (id: number) => request<void>('DELETE', `/api/llm/models/${String(id)}`),
  setDefaultLLMModel: (id: number) =>
    request<LLMModelView>('POST', `/api/llm/models/${String(id)}/default`, {}),
  testLLMModel: (id: number, override?: Partial<LLMModelInput>) =>
    request<LLMTestResult>('POST', `/api/llm/models/${String(id)}/test`, override ?? {}),
  testLLMChannel: (id: number, override?: { model?: string; temperature?: number }) =>
    request<LLMTestResult>('POST', `/api/llm/channels/${String(id)}/test`, override ?? {}),
  llmTemperatureSettings: () =>
    request<LLMTemperatureSettingsView>('GET', '/api/llm/temperature-settings'),
  saveLLMTemperatureSettings: (input: {
    default_temperature?: number;
    min_temperature?: number;
    max_temperature?: number;
  }) => request<LLMTemperatureSettingsView>('PUT', '/api/llm/temperature-settings', input),
  assistantSettings: () => request<AssistantSettingsView>('GET', '/api/llm/assistant-settings'),
  saveAssistantSettings: (input: {
    system_prompt?: string;
    bound_prompt_template?: string;
    general_suggestions?: string[];
    bound_suggestions?: string[];
    conversation_retention_days?: number;
    max_messages_per_conversation?: number;
  }) => request<AssistantSettingsView>('PUT', '/api/llm/assistant-settings', input),
  saveLLMConfig: (input: { base_url?: string; model?: string; api_key?: string; temperature?: number; protocol?: LLMProtocol }) =>
    request<LLMConfigView>('PUT', '/api/llm/config', input),
  testLLM: (input: {
    base_url?: string;
    model?: string;
    api_key?: string;
    temperature?: number;
    protocol?: LLMProtocol;
    model_id?: number;
  }) => request<LLMTestResult>('POST', '/api/llm/test', input),
  llmConversations: (promptId?: number) =>
    request<{ items: LLMConversation[] }>(
      'GET',
      promptId === undefined ? '/api/llm/conversations' : `/api/llm/conversations?prompt_id=${String(promptId)}`,
    ),
  createLLMConversation: (title?: string, promptId?: number) =>
    request<LLMConversation>('POST', '/api/llm/conversations', {
      ...(title === undefined ? {} : { title }),
      ...(promptId === undefined ? {} : { prompt_id: promptId }),
    }),
  llmMessages: (id: string) =>
    request<{ items: LLMMessage[]; pending_actions?: PendingLLMAction[] }>(
      'GET',
      `/api/llm/conversations/${encodeURIComponent(id)}/messages`,
    ),
  deleteLLMConversation: (id: string) =>
    request<void>('DELETE', `/api/llm/conversations/${encodeURIComponent(id)}`),
  bulkDeleteConversations: (ids: string[]) =>
    request<{ deleted: number }>('POST', '/api/llm/conversations/bulk-delete', { ids }),
  cleanupConversations: (input: { older_than_days?: number; empty_only?: boolean }) =>
    request<{ deleted: number }>('POST', '/api/llm/conversations/cleanup', input),
  healthz: async (): Promise<{ status: string; version: string }> => {
    const response = await fetch('/healthz', { credentials: 'same-origin' });
    if (!response.ok) throw new ApiError(response.status, 'healthz_failed', `HTTP ${String(response.status)}`);
    return (await response.json()) as { status: string; version: string };
  },
};

/**
 * 读取 SSE 流并逐事件回调（用于 AI 对话与待确认动作）。
 * 只认同源 POST；非 2xx 会解析 JSON 错误体并抛出 ApiError。
 */
export async function streamSSE(
  path: string,
  body: unknown,
  onEvent: (event: string, data: unknown) => void,
  signal?: AbortSignal,
): Promise<void> {
  const response = await fetch(path, {
    method: 'POST',
    credentials: 'same-origin',
    headers: { accept: 'text/event-stream', 'content-type': 'application/json' },
    body: JSON.stringify(body),
    ...(signal === undefined ? {} : { signal }),
  });
  if (!response.ok) {
    if (response.status === 401) notifySessionExpired();
    const text = await response.text();
    let json: unknown;
    try {
      json = text === '' ? undefined : JSON.parse(text);
    } catch {
      json = undefined;
    }
    const errorBody = (json ?? {}) as { error?: unknown; message?: unknown; details?: unknown };
    throw new ApiError(
      response.status,
      typeof errorBody.error === 'string' ? errorBody.error : undefined,
      `HTTP ${String(response.status)}${typeof errorBody.error === 'string' ? ` ${errorBody.error}` : ''}`,
      errorBody.details,
      typeof errorBody.message === 'string' ? errorBody.message : undefined,
    );
  }
  if (response.body === null) throw new Error('浏览器不支持流式响应');
  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  const dispatch = (block: string): void => {
    const lines = block.replaceAll('\r\n', '\n').split('\n');
    let event = 'message';
    const dataLines: string[] = [];
    for (const line of lines) {
      if (line.startsWith('event:')) event = line.slice(6).trim();
      else if (line.startsWith('data:')) dataLines.push(line.slice(5).trimStart());
    }
    if (dataLines.length === 0) return;
    const raw = dataLines.join('\n');
    let data: unknown = raw;
    try {
      data = JSON.parse(raw);
    } catch {
      /* 不是 JSON 就传原始字符串 */
    }
    onEvent(event, data);
  };
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    let idx = buffer.indexOf('\n\n');
    while (idx >= 0) {
      dispatch(buffer.slice(0, idx));
      buffer = buffer.slice(idx + 2);
      idx = buffer.indexOf('\n\n');
    }
  }
  buffer += decoder.decode();
  if (buffer.trim() !== '') dispatch(buffer);
}

function detailsText(details: unknown): string | null {
  if (!Array.isArray(details)) return null;
  const parts: string[] = [];
  for (const item of details) {
    if (typeof item === 'string') {
      if (item !== '') parts.push(item);
      continue;
    }
    if (item !== null && typeof item === 'object') {
      const record = item as { path?: unknown; message?: unknown };
      const message = typeof record.message === 'string' ? record.message : '';
      if (message === '') continue;
      const where = typeof record.path === 'string' && record.path !== '' ? record.path : '';
      parts.push(where === '' ? message : `${where}：${message}`);
    }
  }
  return parts.length === 0 ? null : parts.join('；');
}

/**
 * 统一的用户可读错误文案：服务端 message → 已知错误码 → 字段级 details → 兜底 message。
 * 会话失效的 401 单点通知在 request() 中完成（见 session.ts）。
 */
export function describeError(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.serverMessage !== undefined && error.serverMessage !== '') return error.serverMessage;
    if (error.code === 'rate_limited') return '尝试过于频繁，请稍后再试（登录失败次数超过阈值）';
    if (error.code === 'invalid_credentials') return '用户名或密码不正确';
    if (error.code === 'unauthorized') return '会话已失效，请重新登录';
    if (error.code === 'folder_not_empty') return '文件夹下还有子文件夹或 prompt，不能删除';
    const details = detailsText(error.details);
    if (details !== null) return details;
    return error.message;
  }
  return error instanceof Error ? error.message : String(error);
}

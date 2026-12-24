import {
  CheckOutlined,
  CloseOutlined,
  DeleteOutlined,
  LoadingOutlined,
  PlusOutlined,
  RightOutlined,
  RobotOutlined,
  SendOutlined,
  SettingOutlined,
  SlidersOutlined,
} from '@ant-design/icons';
import {
  Alert,
  App as AntdApp,
  Button,
  Card,
  Flex,
  Input,
  Popconfirm,
  Popover,
  Select,
  Slider,
  Space,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import type { CSSProperties } from 'react';
import { useCallback, useEffect, useRef, useState } from 'react';
import { api, ApiError, describeError, streamSSE } from '../api';
import '../styles/markdown.css';
import type {
  LLMConversation,
  LLMMessage,
  LLMModelView,
  LLMTemperatureSettingsView,
  PendingLLMAction,
} from '../types';

interface ChatItem {
  key: string;
  kind: 'user' | 'assistant' | 'tool' | 'confirm';
  text: string;
  closed?: boolean;
  toolName?: string;
  toolTitle?: string;
  toolArgs?: unknown;
  toolResult?: unknown;
  ok?: boolean;
  running?: boolean;
  actionId?: string;
  actionStatus?: 'pending' | 'approved' | 'rejected';
  description?: string;
}

interface ChatPanelProps {
  onUnauthorized: () => void;
  onOpenModelConfig?: () => void;
  /** 提示词、文件夹、标签等数据被 AI 工具修改后通知外层刷新 */
  onDataChanged?: () => void;
  /** 绑定的提示词 id（从某条提示词直接进入修改对话时传入） */
  promptId?: number;
  promptTitle?: string;
  /** 聊天区域高度（例如 'calc(100vh - 220px)'） */
  height?: number | string;
  /** 抽屉模式下传入关闭回调，在聊天头部渲染关闭按钮 */
  onClose?: () => void;
}

const MAX_CHAT_SUGGESTIONS = 5;
const DEFAULT_GENERAL_SUGGESTIONS = [
  '帮我创建一个代码审查提示词，包含 language 和 code 两个变量',
  '列出我最近更新过的提示词',
];
const DEFAULT_BOUND_SUGGESTIONS = [
  '优化这条提示词的表达，使它更清晰',
  '把角色、规则和输出格式补全到用户提示词',
  '精简用户提示词但保留关键要求',
];

type TempTone = 'cold' | 'cool' | 'mild' | 'warm' | 'hot' | 'over';

/**
 * 温度数值对应的色调：与温度说明中的推荐区间一致，
 * 超出 0.0–1.0 推荐范围（含无效值）单独使用 over 色。
 */
function temperatureTone(value: number): TempTone {
  if (!Number.isFinite(value) || value < 0 || value > 1) return 'over';
  if (value <= 0.2) return 'cold';
  if (value <= 0.4) return 'cool';
  if (value <= 0.6) return 'mild';
  if (value <= 0.8) return 'warm';
  return 'hot';
}

const CODE_BLOCK_STYLE: CSSProperties = {
  margin: 0,
  padding: 8,
  background: 'rgba(127,127,127,0.08)',
  borderRadius: 6,
  fontSize: 11,
  lineHeight: 1.55,
  whiteSpace: 'pre-wrap',
  wordBreak: 'break-word',
  overflowWrap: 'anywhere',
  maxHeight: 220,
  overflowY: 'auto',
  overflowX: 'hidden',
  maxWidth: '100%',
  boxSizing: 'border-box',
};

/**
 * AI 回复 Markdown 渲染：复用服务端 /api/render/markdown（净化 + 代码高亮），
 * 流式输出时保留上一版 HTML，避免闪烁；首次返回前退化为纯文本。
 */
function ChatMarkdown({ text, streaming }: { text: string; streaming: boolean }) {
  const [html, setHtml] = useState('');
  useEffect(() => {
    if (text.trim() === '') {
      setHtml('');
      return;
    }
    let alive = true;
    const timer = window.setTimeout(
      () => {
        void api
          .renderMarkdown(text)
          .then((response) => {
            if (alive) setHtml(response.html);
          })
          .catch(() => {
            if (alive) setHtml('');
          });
      },
      streaming ? 260 : 0,
    );
    return () => {
      alive = false;
      window.clearTimeout(timer);
    };
  }, [text, streaming]);
  if (html === '') {
    return <div className="pm-chat-ai-text">{text}</div>;
  }
  return (
    <div
      className="pm-chat-ai-text pm-chat-ai-markdown pm-markdown"
      data-testid="pm-chat-markdown"
      dangerouslySetInnerHTML={{ __html: html }}
    />
  );
}

const READ_ONLY_TOOLS = new Set([
  'prompt_search',
  'prompt_get',
  'prompt_render',
  'prompt_versions',
  'prompt_version_diff',
  'folder_list',
  'tag_list',
]);

const TOOL_TITLES: Record<string, string> = {
  prompt_search: '搜索提示词',
  prompt_get: '读取提示词',
  prompt_render: '渲染提示词',
  prompt_versions: '查看版本历史',
  prompt_version_diff: '对比版本差异',
  prompt_version_rollback: '回滚版本',
  prompt_create: '新建提示词',
  prompt_update: '更新提示词',
  prompt_delete: '删除提示词',
  prompt_bulk: '批量操作提示词',
  prompt_reorder: '重排提示词',
  folder_list: '列出文件夹',
  folder_create: '新建文件夹',
  folder_update: '更新文件夹',
  folder_delete: '删除文件夹',
  folder_reorder: '重排文件夹',
  tag_list: '列出标签',
  tag_create: '新建标签',
  tag_rename: '重命名标签',
  tag_delete: '删除标签',
};

function pretty(value: unknown): string {
  try {
    return JSON.stringify(value, null, 2);
  } catch {
    return String(value);
  }
}

function asRecord(value: unknown): Record<string, unknown> {
  return typeof value === 'object' && value !== null ? (value as Record<string, unknown>) : {};
}

function tryParseJson(raw: string): unknown {
  try {
    return JSON.parse(raw);
  } catch {
    return raw;
  }
}

function parseToolArgs(raw: unknown): unknown {
  if (typeof raw === 'string') return tryParseJson(raw);
  return raw;
}

function historyFromMessages(messages: LLMMessage[], pending: PendingLLMAction[], nextKey: () => string): ChatItem[] {
  const items: ChatItem[] = [];
  const calls = new Map<string, { name: string; args: unknown }>();
  for (const message of messages) {
    if (message.role === 'user' && message.content.trim() !== '') {
      items.push({ key: nextKey(), kind: 'user', text: message.content });
    } else if (message.role === 'assistant') {
      if (message.content.trim() !== '') {
        items.push({ key: nextKey(), kind: 'assistant', text: message.content, closed: true });
      }
      if (Array.isArray(message.tool_calls)) {
        for (const rawCall of message.tool_calls) {
          const call = asRecord(rawCall);
          const fn = asRecord(call['function']);
          const id = typeof call['id'] === 'string' ? call['id'] : '';
          const name = typeof fn['name'] === 'string' ? fn['name'] : 'tool';
          if (id !== '') calls.set(id, { name, args: parseToolArgs(fn['arguments']) });
        }
      }
    } else if (message.role === 'tool') {
      const call = calls.get(message.tool_call_id ?? '');
      const name = message.name !== undefined && message.name !== '' ? message.name : (call?.name ?? 'tool');
      const parsed = tryParseJson(message.content);
      const ok = typeof parsed !== 'string';
      items.push({
        key: nextKey(),
        kind: 'tool',
        text: '',
        toolName: name,
        toolArgs: call?.args,
        toolResult: parsed,
        running: false,
        ok,
      });
    }
  }
  for (const action of pending) {
    items.push({
      key: nextKey(),
      kind: 'confirm',
      text: '',
      actionId: action.action_id,
      toolName: action.tool_name,
      toolTitle: action.title,
      description: action.description,
      toolArgs: action.arguments,
      actionStatus: 'pending',
    });
  }
  return items;
}

export default function ChatPanel({
  onUnauthorized,
  onOpenModelConfig,
  onDataChanged,
  promptId,
  promptTitle,
  height,
  onClose,
}: ChatPanelProps) {
  const { message } = AntdApp.useApp();
  const keyRef = useRef(0);
  const nextKey = useCallback((): string => {
    keyRef.current += 1;
    return `k${String(keyRef.current)}`;
  }, []);
  const [conversations, setConversations] = useState<LLMConversation[]>([]);
  const [currentId, setCurrentId] = useState<string | null>(null);
  const [items, setItems] = useState<ChatItem[]>([]);
  const [input, setInput] = useState('');
  const [streaming, setStreaming] = useState(false);
  const [loadingHistory, setLoadingHistory] = useState(false);
  const [configOk, setConfigOk] = useState<boolean | null>(null);
  const [models, setModels] = useState<LLMModelView[]>([]);
  const [defaultModelId, setDefaultModelId] = useState<number | null>(null);
  const [selectedModelId, setSelectedModelId] = useState<number | null>(null);
  const [generalSuggestions, setGeneralSuggestions] = useState<string[]>(DEFAULT_GENERAL_SUGGESTIONS);
  const [boundSuggestions, setBoundSuggestions] = useState<string[]>(DEFAULT_BOUND_SUGGESTIONS);
  const [temperature, setTemperature] = useState(0.2);
  const [tempSettings, setTempSettings] = useState<LLMTemperatureSettingsView>({
    default_temperature: 0.2,
    min_temperature: 0,
    max_temperature: 2,
    updated_at: '',
  });
  const [error, setError] = useState<string | null>(null);
  const [expandedTools, setExpandedTools] = useState<Set<string>>(new Set());
  const bottomRef = useRef<HTMLDivElement | null>(null);
  const dataChangedRef = useRef(onDataChanged);
  dataChangedRef.current = onDataChanged;

  const toggleTool = useCallback((key: string): void => {
    setExpandedTools((prev) => {
      const next = new Set(prev);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  }, []);

  const handleError = useCallback(
    (caught: unknown): void => {
      if (caught instanceof ApiError && caught.status === 401) {
        onUnauthorized();
        return;
      }
      const text = describeError(caught);
      setError(text);
      message.error(text);
    },
    [message, onUnauthorized],
  );

  const loadConversation = useCallback(
    async (id: string): Promise<void> => {
      setCurrentId(id);
      setExpandedTools(new Set());
      setLoadingHistory(true);
      setError(null);
      try {
        const result = await api.llmMessages(id);
        setItems(historyFromMessages(result.items, result.pending_actions ?? [], nextKey));
      } catch (caught) {
        handleError(caught);
      } finally {
        setLoadingHistory(false);
      }
    },
    [handleError, nextKey],
  );

  const refreshConversations = useCallback(async (): Promise<LLMConversation[]> => {
    try {
      const result = await api.llmConversations(promptId);
      setConversations(result.items);
      return result.items;
    } catch (caught) {
      handleError(caught);
      return [];
    }
  }, [handleError, promptId]);

  useEffect(() => {
    void (async () => {
      try {
        const [result, tempView, assistantView] = await Promise.all([
          api.llmModels(),
          api.llmTemperatureSettings(),
          api.assistantSettings().catch(() => null),
        ]);
        if (assistantView !== null) {
          setGeneralSuggestions(assistantView.general_suggestions);
          setBoundSuggestions(assistantView.bound_suggestions);
        }
        setTempSettings(tempView);
        const clampTemp = (v: number): number =>
          Math.min(tempView.max_temperature, Math.max(tempView.min_temperature, v));
        setTemperature((prev) => clampTemp(prev));
        const enabledModels = result.items.filter((item) => item.channel_enabled);
        setModels(enabledModels);
        const fallback = enabledModels.find((item) => item.id === result.default_id)?.id
          ?? enabledModels.find((item) => item.is_default)?.id
          ?? enabledModels[0]?.id
          ?? null;
        setDefaultModelId(fallback);
        setSelectedModelId((prev) => (prev !== null && enabledModels.some((m) => m.id === prev) ? prev : fallback));
        const fallbackModel = enabledModels.find((item) => item.id === fallback);
        if (fallbackModel !== undefined) setTemperature(clampTemp(fallbackModel.temperature));
        setConfigOk(enabledModels.length > 0);
      } catch (caught) {
        if (caught instanceof ApiError && caught.status === 401) onUnauthorized();
        setConfigOk(false);
      }
    })();
  }, [onUnauthorized]);

  // Load conversations (scoped to prompt when promptId is provided); open the latest one automatically.
  useEffect(() => {
    let alive = true;
    setCurrentId(null);
    setItems([]);
    setExpandedTools(new Set());
    setError(null);
    void (async () => {
      try {
        const result = await api.llmConversations(promptId);
        if (!alive) return;
        setConversations(result.items);
        const latest = result.items[0];
        if (promptId !== undefined && latest !== undefined) {
          // 仅「绑定提示词的对话」会自动打开最新会话；通用对话默认停留在新对话状态，
          // 因此不能把上一条会话的模型/温度带进新对话（应使用当前配置的默认模型）。
          if (latest.model_id != null) {
            setSelectedModelId(latest.model_id);
            if (typeof latest.temperature === 'number') {
              setTemperature((prev) =>
                Math.min(tempSettings.max_temperature, Math.max(tempSettings.min_temperature, latest.temperature as number)),
              );
            }
          }
          await loadConversation(latest.id);
        }
      } catch (caught) {
        if (alive) handleError(caught);
      }
    })();
    return () => {
      alive = false;
    };
  }, [promptId, handleError, loadConversation]);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: 'smooth', block: 'end' });
  }, [items]);

  const startNew = (): void => {
    if (streaming) return;
    setCurrentId(null);
    setItems([]);
    setExpandedTools(new Set());
    setError(null);
    // 新对话始终回到当前配置的默认模型（而非沿用上一条会话/上一次手动选择的模型）
    const targetId =
      defaultModelId ?? models.find((model) => model.is_default)?.id ?? models[0]?.id ?? null;
    setSelectedModelId(targetId);
    const targetModel = models.find((model) => model.id === targetId);
    if (targetModel !== undefined) {
      setTemperature(
        Math.min(tempSettings.max_temperature, Math.max(tempSettings.min_temperature, targetModel.temperature)),
      );
    }
  };

  const applyEvent = useCallback(
    (event: string, data: unknown): void => {
      const body = asRecord(data);
      if (event === 'meta' && typeof body['conversation_id'] === 'string') {
        setCurrentId(body['conversation_id']);
        if (typeof body['model_id'] === 'number') setSelectedModelId(body['model_id']);
      } else if (event === 'delta' && typeof body['text'] === 'string') {
        const text = body['text'];
        const key = nextKey();
        setItems((prev) => {
          const next = [...prev];
          const last = next[next.length - 1];
          if (last === undefined || last.kind !== 'assistant' || last.closed === true) {
            next.push({ key, kind: 'assistant', text, closed: false });
          } else {
            next[next.length - 1] = { ...last, text: last.text + text };
          }
          return next;
        });
      } else if (event === 'tool_start') {
        const key = nextKey();
        setItems((prev) => {
          const next = prev.map((item) =>
            item.kind === 'assistant' && item.closed !== true ? { ...item, closed: true } : item,
          );
          next.push({
            key,
            kind: 'tool',
            text: '',
            toolName: typeof body['name'] === 'string' ? body['name'] : 'tool',
            toolTitle: typeof body['title'] === 'string' ? body['title'] : undefined,
            toolArgs: body['arguments'],
            running: true,
          });
          return next;
        });
      } else if (event === 'tool_result') {
        if (body['rejected'] === true) return;
        const name = typeof body['name'] === 'string' ? body['name'] : '';
        const ok = body['ok'] === true;
        const key = nextKey();
        setItems((prev) => {
          const next = [...prev];
          for (let i = next.length - 1; i >= 0; i -= 1) {
            const item = next[i];
            if (item !== undefined && item.kind === 'tool' && item.running === true && item.toolName === name) {
              next[i] = {
                ...item,
                running: false,
                ok,
                toolResult: ok ? body['result'] : body['error'],
              };
              return next;
            }
          }
          next.push({
            key,
            kind: 'tool',
            text: '',
            toolName: name || 'tool',
            running: false,
            ok,
            toolResult: ok ? body['result'] : body['error'],
          });
          return next;
        });
        if (ok && name !== '' && !READ_ONLY_TOOLS.has(name)) {
          dataChangedRef.current?.();
        }
      } else if (event === 'confirm_required') {
        const key = nextKey();
        setItems((prev) => {
          const next = prev.map((item) =>
            item.kind === 'assistant' && item.closed !== true ? { ...item, closed: true } : item,
          );
          next.push({
            key,
            kind: 'confirm',
            text: '',
            actionId: typeof body['action_id'] === 'string' ? body['action_id'] : '',
            toolName: typeof body['tool_name'] === 'string' ? body['tool_name'] : 'tool',
            toolTitle: typeof body['title'] === 'string' ? body['title'] : undefined,
            description: typeof body['description'] === 'string' ? body['description'] : undefined,
            toolArgs: body['arguments'],
            actionStatus: 'pending',
          });
          return next;
        });
      } else if (event === 'error') {
        const msg = typeof body['message'] === 'string' ? body['message'] : '模型调用失败';
        setError(msg);
        const key = nextKey();
        setItems((prev) =>
          prev.map((item) => {
            if (item.kind === 'assistant' && item.closed !== true) {
              return { ...item, closed: true, text: item.text === '' ? '（生成失败，请查看下方错误信息）' : item.text };
            }
            return item;
          }),
        );
        void key;
      } else if (event === 'waiting') {
        // 还有其它待确认动作，后端暂不继续调用模型
      }
    },
    [nextKey],
  );

  const send = async (overrideText?: string): Promise<void> => {
    const text = (overrideText ?? input).trim();
    if (text === '' || streaming) return;
    setInput('');
    setError(null);
    const userKey = nextKey();
    const assistantKey = nextKey();
    setItems((prev) => [
      ...prev,
      { key: userKey, kind: 'user', text },
      { key: assistantKey, kind: 'assistant', text: '', closed: false },
    ]);
    setStreaming(true);
    try {
      await streamSSE(
        '/api/llm/chat',
        {
          ...(currentId === null ? { ...(promptId === undefined ? {} : { prompt_id: promptId }) } : { conversation_id: currentId }),
          ...(selectedModelId === null ? {} : { model_id: selectedModelId }),
          temperature,
          message: text,
        },
        applyEvent,
      );
    } catch (caught) {
      if (caught instanceof ApiError && caught.status === 401) {
        onUnauthorized();
        return;
      }
      handleError(caught);
    } finally {
      setStreaming(false);
      await refreshConversations();
    }
  };

  const resolveAction = async (item: ChatItem, approve: boolean): Promise<void> => {
    if (item.actionId === undefined || item.actionId === '' || streaming) return;
    setError(null);
    setItems((prev) =>
      prev.map((entry) =>
        entry.key === item.key ? { ...entry, actionStatus: approve ? 'approved' : 'rejected' } : entry,
      ),
    );
    setStreaming(true);
    try {
      await streamSSE(`/api/llm/actions/${encodeURIComponent(item.actionId)}/${approve ? 'approve' : 'reject'}`, {}, applyEvent);
    } catch (caught) {
      handleError(caught);
    } finally {
      setStreaming(false);
      await refreshConversations();
    }
  };

  const removeCurrent = async (): Promise<void> => {
    if (currentId === null) return;
    try {
      await api.deleteLLMConversation(currentId);
      message.success('已删除会话');
      setCurrentId(null);
      setItems([]);
      await refreshConversations();
    } catch (caught) {
      handleError(caught);
    }
  };

  const configuredSuggestions = promptId === undefined ? generalSuggestions : boundSuggestions;
  const tempTone = temperatureTone(temperature);
  const suggestions = configuredSuggestions
    .map((item) => item.trim())
    .filter((item) => item !== '')
    .slice(0, MAX_CHAT_SUGGESTIONS);

  const fillHeight = height === undefined;
  const currentModel =
    models.find((model) => model.id === selectedModelId) ??
    models.find((model) => model.id === defaultModelId) ??
    models.find((model) => model.is_default) ??
    models[0] ??
    null;
  const toolCount = items.filter((item) => item.kind === 'tool').length;
  const connectionText =
    configOk === false
      ? '未配置可用模型'
      : configOk === null
        ? '正在检查连接…'
        : `${currentModel?.model ?? currentModel?.name ?? '模型'} · 已连接`;
  const groupedModelOptions = (() => {
    const groups = new Map<number, { label: string; options: Array<{ value: number; label: string }> }>();
    for (const model of models) {
      const key = model.channel_id;
      if (!groups.has(key)) {
        groups.set(key, { label: model.channel_name || '默认渠道', options: [] });
      }
      groups.get(key)?.options.push({
        value: model.id,
        label: `${model.name}${model.is_default ? ' · 默认' : ''}`,
      });
    }
    return [...groups.values()];
  })();
  const selectModel = (value: number): void => {
    setSelectedModelId(value);
    const next = models.find((model) => model.id === value);
    if (next !== undefined) {
      setTemperature(
        Math.min(tempSettings.max_temperature, Math.max(tempSettings.min_temperature, next.temperature)),
      );
    }
  };

  return (
    <Flex
      vertical
      className="pm-chat-root"
      data-testid="pm-chat-card"
      style={{
        width: '100%',
        minWidth: 0,
        maxWidth: '100%',
        minHeight: 0,
        ...(fillHeight ? { flex: '1 1 auto' } : { height }),
      }}
    >
      <div className="pm-chat-head">
        <div className="pm-chat-head-top">
          <div className="pm-chat-title-wrap">
            <div className="pm-chat-ai-logo">
              <RobotOutlined />
            </div>
            <div style={{ minWidth: 0 }}>
              <div className="pm-chat-head-title">AI 助手</div>
              <div className="pm-chat-head-sub">
                <span className={`pm-chat-status-dot ${configOk === false ? 'is-offline' : ''}`} />
                <span className="pm-chat-head-sub-text">{connectionText}</span>
              </div>
            </div>
          </div>
          <div className="pm-chat-head-actions">
            {onClose !== undefined && (
              <button type="button" className="pm-chat-close" onClick={onClose} aria-label="关闭 AI 助手">
                <CloseOutlined />
              </button>
            )}
          </div>
        </div>

        <div className="pm-chat-pills">
          <span className="pm-chat-pill pm-chat-pill-prompt" title="当前对话范围">
            <RobotOutlined />
            {promptId === undefined ? (
              '通用对话'
            ) : (
              <>
                {promptTitle === undefined || promptTitle === '' ? '(无标题)' : promptTitle}
                <span className="pm-chat-pill-id">#{promptId}</span>
              </>
            )}
          </span>
          {toolCount > 0 && <span className="pm-chat-pill">{toolCount} 次工具调用</span>}
        </div>

        {(conversations.length > 0 || currentId !== null) && (
        <div className="pm-chat-sessions-row">
          <div className="pm-chat-sessions">
            {conversations.map((conversation) => (
              <button
                key={conversation.id}
                type="button"
                className={`pm-session-chip ${conversation.id === currentId ? 'is-active' : ''}`}
                disabled={streaming}
                title={conversation.title}
                onClick={() => {
                  const nextModelId =
                    conversation.model_id != null && models.some((model) => model.id === conversation.model_id)
                      ? conversation.model_id
                      : (defaultModelId ?? selectedModelId);
                  if (nextModelId !== null && nextModelId !== selectedModelId) {
                    setSelectedModelId(nextModelId);
                  }
                  if (typeof conversation.temperature === 'number') {
                    const saved = conversation.temperature;
                    setTemperature(
                      Math.min(tempSettings.max_temperature, Math.max(tempSettings.min_temperature, saved)),
                    );
                  } else {
                    const nextModel = models.find((model) => model.id === nextModelId);
                    if (nextModel !== undefined) setTemperature(nextModel.temperature);
                  }
                  void loadConversation(conversation.id);
                }}
              >
                {conversation.title}
              </button>
            ))}
          </div>
          <div className="pm-chat-session-actions">
            {currentId !== null && (
              <button
                type="button"
                className="pm-session-new"
                onClick={startNew}
                disabled={streaming}
              >
                <PlusOutlined /> 新对话
              </button>
            )}
            {currentId !== null && (
              <Popconfirm
                title="删除当前会话？"
                description="该会话的消息记录会被删除，不影响已创建/修改的提示词。"
                onConfirm={() => void removeCurrent()}
                disabled={currentId === null || streaming}
              >
                <button
                  type="button"
                  className="pm-chat-delete-btn"
                  disabled={streaming}
                  aria-label="删除当前会话"
                  title="删除当前会话"
                >
                  <DeleteOutlined />
                </button>
              </Popconfirm>
            )}
          </div>
        </div>
        )}
      </div>

      {configOk === false && (
        <div className="pm-chat-alerts">
          <Alert
            type="warning"
            showIcon
            message="尚未配置可用模型：请先到「管理 → 模型配置」创建并启用渠道，再在渠道下添加模型。"
            action={
              onOpenModelConfig === undefined ? undefined : (
                <Button size="small" icon={<SettingOutlined />} onClick={onOpenModelConfig}>
                  去配置
                </Button>
              )
            }
          />
        </div>
      )}

      <div data-testid="pm-chat-scroll" className="pm-chat-messages">
        {loadingHistory ? (
          <Flex align="center" justify="center" style={{ height: '100%' }}>
            <Space>
              <LoadingOutlined />
              正在加载会话…
            </Space>
          </Flex>
        ) : items.length === 0 ? (
          <Flex vertical align="center" gap={10} style={{ padding: '10px 8px' }} className="pm-chat-empty">
            <div className="pm-chat-empty-icon">
              <RobotOutlined />
            </div>
            <Typography.Text strong style={{ fontSize: 14 }}>
              {promptId === undefined ? '用自然语言管理提示词' : '直接描述你想怎么修改这条提示词'}
            </Typography.Text>
            <Typography.Text type="secondary" style={{ fontSize: 12, textAlign: 'center' }}>
              {promptId === undefined
                ? suggestions.length > 0
                  ? '描述你想创建或修改的提示词，也可以点击下方快捷提示词开始'
                  : '描述你想创建或修改的提示词'
                : '无需说明是哪一条：当前对话已绑定到这条提示词，直接说修改要求即可。'}
            </Typography.Text>
            {suggestions.length > 0 && (
              <Flex gap={6} wrap justify="center" className="pm-suggestion-chips">
                {suggestions.map((text) => (
                  <Button
                    key={text}
                    size="small"
                    className="pm-suggestion-chip"
                    data-testid="pm-suggestion-chip"
                    onClick={() => setInput(text)}
                  >
                    {text}
                  </Button>
                ))}
              </Flex>
            )}
          </Flex>
        ) : (
          <Flex vertical gap={14} style={{ minWidth: 0, maxWidth: '100%' }}>
            {items.map((item, index) => {
              const previousKind = index > 0 ? items[index - 1]?.kind : undefined;
              if (item.kind === 'user') {
                return (
                  <Flex key={item.key} justify="flex-end">
                    <div className="pm-chat-bubble-user">{item.text}</div>
                  </Flex>
                );
              }
              if (item.kind === 'assistant') {
                const thinking = item.text === '' && item.closed !== true && streaming;
                return (
                  <div key={item.key} className="pm-chat-ai-block">
                    <div className="pm-msg-label">
                      <span className="pm-msg-dot" />
                      AI ASSISTANT
                      {item.closed !== true && streaming && <LoadingOutlined style={{ fontSize: 10 }} />}
                    </div>
                    {thinking ? (
                      <div className="pm-chat-thinking">思考中…</div>
                    ) : (
                      <ChatMarkdown text={item.text} streaming={item.closed !== true && streaming} />
                    )}
                  </div>
                );
              }
              if (item.kind === 'tool') {
                const open = expandedTools.has(item.key);
                const argsObj = asRecord(item.toolArgs);
                const target = argsObj['id'];
                const targetText =
                  typeof target === 'number' || typeof target === 'string' ? ` #${String(target)}` : '';
                const showLabel = previousKind !== 'tool';
                return (
                  <div key={item.key} className="pm-chat-tool-block">
                    {showLabel && (
                      <div className="pm-msg-label">
                        <span className={`pm-msg-dot ${previousKind === 'assistant' ? 'is-tool' : ''}`} />
                        {previousKind === 'assistant' ? '工具记录' : 'AI ASSISTANT'}
                      </div>
                    )}
                    <div
                      className={`pm-chat-tool-card ${open ? 'is-open' : ''}`}
                      role="button"
                      tabIndex={0}
                      aria-expanded={open}
                      onClick={() => toggleTool(item.key)}
                      onKeyDown={(event) => {
                        if (event.key === 'Enter' || event.key === ' ') {
                          event.preventDefault();
                          toggleTool(item.key);
                        }
                      }}
                    >
                      <div className="pm-tool-head">
                        <RightOutlined className="pm-tool-chevron" />
                        <span className="pm-tool-name pm-mono">{item.toolName ?? 'tool'}</span>
                        <span className="pm-tool-sep">·</span>
                        <span className="pm-tool-title">
                          {(item.toolTitle ?? TOOL_TITLES[item.toolName ?? '']) || '工具调用'}
                          {targetText}
                        </span>
                        <span
                          className={`pm-tool-status ${
                            item.running === true ? 'is-running' : item.ok === true ? 'is-ok' : 'is-fail'
                          }`}
                        >
                          {item.running === true ? (
                            <>
                              <LoadingOutlined /> 执行中
                            </>
                          ) : item.ok === true ? (
                            '完成'
                          ) : (
                            '失败'
                          )}
                        </span>
                      </div>
                      {open && (
                        <div className="pm-tool-body">
                          {item.toolArgs !== undefined && (
                            <div style={{ minWidth: 0 }}>
                              <Typography.Text type="secondary" style={{ fontSize: 11 }}>
                                调用参数
                              </Typography.Text>
                              <pre className="pm-mono" style={CODE_BLOCK_STYLE}>
                                {pretty(item.toolArgs)}
                              </pre>
                            </div>
                          )}
                          {item.running !== true && item.toolResult !== undefined && (
                            <div style={{ minWidth: 0 }}>
                              <Typography.Text type="secondary" style={{ fontSize: 11 }}>
                                执行结果
                              </Typography.Text>
                              <pre className="pm-mono" style={CODE_BLOCK_STYLE}>
                                {pretty(item.toolResult)}
                              </pre>
                            </div>
                          )}
                          {item.running === true && (
                            <Typography.Text type="secondary" style={{ fontSize: 11 }}>
                              正在执行，请稍候…
                            </Typography.Text>
                          )}
                        </div>
                      )}
                    </div>
                  </div>
                );
              }
              const argsObj = asRecord(item.toolArgs);
              const target = argsObj['id'];
              const targetText =
                typeof target === 'number' || typeof target === 'string' ? ` #${String(target)}` : '';
              return (
                <div key={item.key} className={`pm-chat-confirm-card status-${item.actionStatus ?? 'pending'}`}>
                  <div className="pm-confirm-top">
                    <div className="pm-confirm-title">
                      <span className="pm-confirm-icon">⚠</span>
                      {item.actionStatus === 'approved'
                        ? '已确认执行'
                        : item.actionStatus === 'rejected'
                          ? '已拒绝操作'
                          : '等待确认'}{' '}
                      · <span className="pm-mono">{item.toolName}</span>
                      {targetText}
                    </div>
                    {item.actionStatus === 'approved' && <span className="pm-confirm-badge is-ok">已确认</span>}
                    {item.actionStatus === 'rejected' && <span className="pm-confirm-badge">已拒绝</span>}
                  </div>
                  <div className="pm-confirm-desc">
                    {item.description === undefined || item.description === ''
                      ? '该操作具有破坏性，需要你的确认后才会执行。'
                      : item.description}
                  </div>
                  {item.actionStatus === 'pending' && (
                    <div className="pm-confirm-actions">
                      <Button
                        type="primary"
                        size="small"
                        className="pm-confirm-ok"
                        disabled={streaming}
                        onClick={() => void resolveAction(item, true)}
                      >
                        确认执行
                      </Button>
                      <Button
                        size="small"
                        className="pm-confirm-no"
                        disabled={streaming}
                        onClick={() => void resolveAction(item, false)}
                      >
                        拒绝
                      </Button>
                    </div>
                  )}
                  <details className="pm-confirm-args">
                    <summary>查看调用参数</summary>
                    <pre className="pm-mono" style={{ ...CODE_BLOCK_STYLE, maxHeight: 160 }}>
                      {pretty(item.toolArgs)}
                    </pre>
                  </details>
                </div>
              );
            })}
            <div ref={bottomRef} />
          </Flex>
        )}
      </div>

      <div className="pm-chat-composer">
        {error !== null && (
          <Alert type="error" message={error} showIcon style={{ marginBottom: 8 }} closable onClose={() => setError(null)} />
        )}
        <div className="pm-chat-composer-box">
          <Input.TextArea
            value={input}
            onChange={(event) => setInput(event.target.value)}
            placeholder="继续描述你想怎么改…"
            autoSize={{ minRows: 2, maxRows: 8 }}
            disabled={streaming}
            onPressEnter={(event) => {
              if (!event.shiftKey) {
                event.preventDefault();
                void send();
              }
            }}
          />
          <div className="pm-chat-composer-bar">
            <div className="pm-chat-composer-controls">
              {groupedModelOptions.length > 0 && (
                <Select
                  size="small"
                  aria-label="渠道与模型"
                  className="pm-composer-model-select"
                  popupMatchSelectWidth={300}
                  value={selectedModelId ?? undefined}
                  disabled={streaming || models.length === 0}
                  options={groupedModelOptions}
                  onChange={(value: number) => selectModel(Number(value))}
                />
              )}
              <Popover
                trigger="click"
                placement="topLeft"
                content={
                  <div className="pm-temp-popover">
                    <div className="pm-temp-popover-head">
                      <span>温度 Temperature</span>
                      <b className={`pm-mono pm-temp-tone is-${tempTone}`}>{temperature.toFixed(1)}</b>
                    </div>
                    <Slider
                      min={tempSettings.min_temperature}
                      max={tempSettings.max_temperature}
                      step={0.1}
                      value={temperature}
                      onChange={(value: number) => setTemperature(Number(value))}
                    />
                    <div className="pm-temp-scale">
                      <span>{tempSettings.min_temperature.toFixed(1)} 稳定</span>
                      <span>{((tempSettings.min_temperature + tempSettings.max_temperature) / 2).toFixed(1)} 均衡</span>
                      <span>{tempSettings.max_temperature.toFixed(1)} 发散</span>
                    </div>
                    <div className="pm-temp-note">
                      <div className="pm-temp-tips">
                        <div className="pm-temp-tip pm-temp-tone is-cold">平台调整（文件夹/标签/排序/回滚）：0.0–0.2，最稳</div>
                        <div className="pm-temp-tip pm-temp-tone is-cool">检索读取（搜索/详情/版本对比）：0.2–0.4，稳定</div>
                        <div className="pm-temp-tip pm-temp-tone is-mild">修改提示词（定向优化/改写）：0.5–0.7，均衡</div>
                        <div className="pm-temp-tip pm-temp-tone is-warm">通用对话（问答/方案讨论）：0.6–0.8，自然</div>
                        <div className="pm-temp-tip pm-temp-tone is-hot">新建提示词（生成/扩写/创意）：0.8–1.0，发散</div>
                      </div>
                      <div className="pm-temp-session">仅作用于当前会话，发送消息时生效</div>
                    </div>
                  </div>
                }
              >
                <button
                  type="button"
                  className={`pm-temp-pill pm-temp-tone is-${tempTone}`}
                  title={tempTone === 'over' ? '调整温度（超出推荐范围 0.0–1.0）' : '调整温度'}
                >
                  <SlidersOutlined />
                  <span>温度 {temperature.toFixed(1)}</span>
                </button>
              </Popover>
            </div>
            <Button
              type="primary"
              className="pm-chat-send"
              icon={<SendOutlined />}
              loading={streaming}
              onClick={() => void send()}
              disabled={input.trim() === ''}
              aria-label="发送"
            />
          </div>
        </div>
        <div className="pm-chat-composer-hint">
          <span>Enter 发送 · Shift + Enter 换行</span>
          <span>破坏性操作需确认</span>
        </div>
      </div>
    </Flex>
  );
}

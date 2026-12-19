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
  ToolOutlined,
} from '@ant-design/icons';
import {
  Alert,
  App as AntdApp,
  Button,
  Card,
  Flex,
  Input,
  Popconfirm,
  Select,
  Space,
  Tag,
  Typography,
} from 'antd';
import type { CSSProperties } from 'react';
import { useCallback, useEffect, useRef, useState } from 'react';
import { api, ApiError, describeError, streamSSE } from '../api';
import type { LLMConversation, LLMMessage, PendingLLMAction } from '../types';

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

const READ_ONLY_TOOLS = new Set([
  'prompt_search',
  'prompt_get',
  'prompt_render',
  'prompt_versions',
  'prompt_version_diff',
  'folder_list',
  'tag_list',
]);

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
        const config = await api.llmConfig();
        setConfigOk(config.configured);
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
  };

  const applyEvent = useCallback(
    (event: string, data: unknown): void => {
      const body = asRecord(data);
      if (event === 'meta' && typeof body['conversation_id'] === 'string') {
        setCurrentId(body['conversation_id']);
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

  const suggestions =
    promptId === undefined
      ? ['帮我创建一个代码审查提示词，包含 language 和 code 两个变量', '列出我最近更新过的提示词']
      : ['优化这条提示词的表达，使它更清晰', '把角色、规则和输出格式补全到用户提示词', '精简用户提示词但保留关键要求', '给这条提示词添加合适的标签'];

  const fillHeight = height === undefined;

  return (
    <Flex
      vertical
      gap={8}
      style={{
        width: '100%',
        minWidth: 0,
        maxWidth: '100%',
        minHeight: 0,
        ...(fillHeight ? { flex: '1 1 auto' } : {}),
      }}
    >
      {promptId !== undefined && (
        <div
          title="对话只绑定并列出这条提示词的历史；AI 会先读取最新内容，再按你的要求修改，其它内容保持不变。"
          style={{ flexShrink: 0 }}
        >
          <Alert
            type="info"
            showIcon
            icon={<RobotOutlined />}
            style={{ padding: '5px 10px' }}
            message={
              <Space size={6} wrap style={{ fontSize: 12 }}>
                <span>针对提示词</span>
                <Tag color="blue" style={{ marginInlineEnd: 0 }}>
                  #{promptId}
                </Tag>
                <Typography.Text strong style={{ fontSize: 12 }}>
                  {promptTitle === undefined || promptTitle === '' ? '(无标题)' : promptTitle}
                </Typography.Text>
                <span>修改对话</span>
              </Space>
            }
          />
        </div>
      )}

      {configOk === false && (
        <Alert
          type="warning"
          showIcon
          style={{ flexShrink: 0, padding: '5px 10px' }}
          message="尚未配置大模型：请先到「管理 → 模型配置」填写 Base URL、API Key 与模型名。"
          action={
            onOpenModelConfig === undefined ? undefined : (
              <Button size="small" icon={<SettingOutlined />} onClick={onOpenModelConfig}>
                去配置
              </Button>
            )
          }
        />
      )}

      <Flex gap={6} wrap={false} align="center" style={{ flexShrink: 0 }}>
        <Select
          size="small"
          style={{ minWidth: 120, flex: '1 1 140px' }}
          value={currentId ?? ''}
          placeholder={promptId === undefined ? '选择历史会话' : '选择这条提示词的会话'}
          disabled={streaming}
          options={[
            ...(currentId === null ? [{ value: '', label: promptId === undefined ? '新对话' : '新对话（针对这条提示词）' }] : []),
            ...conversations.map((c) => ({ value: c.id, label: c.title })),
          ]}
          onChange={(value: string) => {
            if (value === '') startNew();
            else void loadConversation(value);
          }}
        />
        <Button size="small" icon={<PlusOutlined />} onClick={startNew} disabled={streaming || currentId === null}>
          新对话
        </Button>
        <Popconfirm
          title="删除当前会话？"
          description="该会话的消息记录会被删除，不影响已创建/修改的提示词。"
          onConfirm={() => void removeCurrent()}
          disabled={currentId === null || streaming}
        >
          <Button size="small" icon={<DeleteOutlined />} danger disabled={currentId === null || streaming}>
            删除
          </Button>
        </Popconfirm>
      </Flex>

      <Card
        size="small"
        data-testid="pm-chat-card"
        styles={{
          body: {
            padding: 0,
            display: 'flex',
            flexDirection: 'column',
            flex: '1 1 auto',
            minHeight: 0,
            minWidth: 0,
            overflow: 'hidden',
          },
        }}
        style={{
          ...(fillHeight ? { flex: '1 1 auto' } : { height }),
          minHeight: 0,
          maxWidth: '100%',
          minWidth: 0,
          display: 'flex',
          flexDirection: 'column',
          overflow: 'hidden',
        }}
      >
        <div
          data-testid="pm-chat-scroll"
          style={{ flex: 1, minHeight: 0, minWidth: 0, overflowY: 'auto', overflowX: 'hidden', padding: 16 }}
        >
          {loadingHistory ? (
            <Flex align="center" justify="center" style={{ height: '100%' }}>
              <Space>
                <LoadingOutlined />
                正在加载会话…
              </Space>
            </Flex>
          ) : items.length === 0 ? (
            <Flex vertical align="center" gap={8} style={{ padding: '10px 8px' }}>
              <RobotOutlined style={{ fontSize: 28, opacity: 0.6 }} />
              <Typography.Text strong style={{ fontSize: 13 }}>
                {promptId === undefined ? '用自然语言管理提示词' : '直接描述你想怎么修改这条提示词'}
              </Typography.Text>
              <Typography.Text type="secondary" style={{ fontSize: 12, textAlign: 'center' }}>
                {promptId === undefined
                  ? '例如：「帮我新建一个代码审查提示词，包含语言和代码两个变量」'
                  : '无需说明是哪一条：当前对话已绑定到这条提示词，直接说修改要求即可。'}
              </Typography.Text>
              <Flex gap={6} wrap justify="center">
                {suggestions.map((text) => (
                  <Button key={text} size="small" onClick={() => setInput(text)}>
                    {text}
                  </Button>
                ))}
              </Flex>
            </Flex>
          ) : (
            <Flex vertical gap={12} style={{ minWidth: 0, maxWidth: '100%' }}>
              {items.map((item) => {
                if (item.kind === 'user') {
                  return (
                    <Flex key={item.key} justify="flex-end">
                      <div
                        style={{
                          maxWidth: '85%',
                          minWidth: 0,
                          boxSizing: 'border-box',
                          padding: '8px 12px',
                          borderRadius: 12,
                          background: 'var(--pm-accent, #1677ff)',
                          color: '#fff',
                          whiteSpace: 'pre-wrap',
                          wordBreak: 'break-word',
                          overflowWrap: 'anywhere',
                        }}
                      >
                        {item.text}
                      </div>
                    </Flex>
                  );
                }
                if (item.kind === 'assistant') {
                  return (
                    <Flex key={item.key} justify="flex-start">
                      <div
                        style={{
                          maxWidth: '92%',
                          minWidth: 0,
                          boxSizing: 'border-box',
                          padding: '8px 12px',
                          borderRadius: 12,
                          background: 'rgba(127,127,127,0.08)',
                          whiteSpace: 'pre-wrap',
                          wordBreak: 'break-word',
                          overflowWrap: 'anywhere',
                          lineHeight: 1.65,
                        }}
                      >
                        <Flex align="center" gap={6} style={{ marginBottom: item.text === '' ? 0 : 4 }}>
                          <RobotOutlined />
                          <Typography.Text strong style={{ fontSize: 12 }}>
                            AI 助手
                          </Typography.Text>
                          {item.closed !== true && streaming && <LoadingOutlined style={{ fontSize: 11 }} />}
                        </Flex>
                        {item.text === '' && item.closed !== true && streaming ? '思考中…' : item.text}
                      </div>
                    </Flex>
                  );
                }
                if (item.kind === 'tool') {
                  const open = expandedTools.has(item.key);
                  return (
                    <Card
                      key={item.key}
                      size="small"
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
                      className="pm-chat-tool-card"
                      style={{
                        width: '100%',
                        maxWidth: '100%',
                        minWidth: 0,
                        overflow: 'hidden',
                        cursor: 'pointer',
                      }}
                      styles={{
                        header: { padding: '6px 10px', minWidth: 0, overflow: 'hidden' },
                        body: {
                          display: open ? 'block' : 'none',
                          padding: 10,
                          minWidth: 0,
                          maxWidth: '100%',
                          overflow: 'hidden',
                          boxSizing: 'border-box',
                        },
                      }}
                      title={
                        <Flex align="center" gap={6} style={{ minWidth: 0, overflow: 'hidden' }}>
                          <ToolOutlined style={{ flex: '0 0 auto' }} />
                          <Typography.Text ellipsis style={{ fontSize: 12, minWidth: 0 }}>
                            {item.toolTitle === undefined ? '工具调用' : item.toolTitle} ·{' '}
                            <span className="pm-mono">{item.toolName ?? ''}</span>
                          </Typography.Text>
                        </Flex>
                      }
                      extra={
                        <Space size={4} style={{ flex: '0 0 auto' }}>
                          {item.running === true ? (
                            <Tag icon={<LoadingOutlined />} color="processing" style={{ marginInlineEnd: 0 }}>
                              执行中
                            </Tag>
                          ) : item.ok === true ? (
                            <Tag icon={<CheckOutlined />} color="green" style={{ marginInlineEnd: 0 }}>
                              成功
                            </Tag>
                          ) : (
                            <Tag icon={<CloseOutlined />} color="red" style={{ marginInlineEnd: 0 }}>
                              失败
                            </Tag>
                          )}
                          <RightOutlined
                            aria-label={open ? '收起步骤' : '展开步骤'}
                            style={{
                              fontSize: 11,
                              color: 'rgba(127,127,127,0.8)',
                              transform: open ? 'rotate(90deg)' : 'none',
                              transition: 'transform 0.2s ease',
                            }}
                          />
                        </Space>
                      }
                    >
                      {open && (
                        <Flex vertical gap={8} style={{ minWidth: 0, maxWidth: '100%' }}>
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
                        </Flex>
                      )}
                    </Card>
                  );
                }
                return (
                  <Card
                    key={item.key}
                    size="small"
                    style={{ borderColor: '#d48806', width: '100%', maxWidth: '100%', minWidth: 0, overflow: 'hidden' }}
                    styles={{ header: { minWidth: 0, overflow: 'hidden' }, body: { minWidth: 0, overflow: 'hidden' } }}
                    title={
                      <Space size={6}>
                        <Typography.Text strong style={{ fontSize: 12 }}>
                          需要确认：{item.toolTitle ?? item.toolName}
                        </Typography.Text>
                        {item.actionStatus === 'approved' && <Tag color="green">已确认</Tag>}
                        {item.actionStatus === 'rejected' && <Tag>已拒绝</Tag>}
                        {item.actionStatus === 'pending' && <Tag color="gold">等待确认</Tag>}
                      </Space>
                    }
                  >
                    <Space direction="vertical" size={8} style={{ width: '100%' }}>
                      <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                        {item.description === undefined || item.description === ''
                          ? '该操作具有破坏性，需要你的确认后才会执行。'
                          : item.description}
                      </Typography.Text>
                      <pre className="pm-mono" style={{ ...CODE_BLOCK_STYLE, maxHeight: 160 }}>
                        {pretty(item.toolArgs)}
                      </pre>
                      {item.actionStatus === 'pending' && (
                        <Space>
                          <Button
                            type="primary"
                            danger
                            size="small"
                            disabled={streaming}
                            onClick={() => void resolveAction(item, true)}
                          >
                            确认执行
                          </Button>
                          <Button size="small" disabled={streaming} onClick={() => void resolveAction(item, false)}>
                            拒绝
                          </Button>
                        </Space>
                      )}
                    </Space>
                  </Card>
                );
              })}
              <div ref={bottomRef} />
            </Flex>
          )}
        </div>
        <div style={{ flexShrink: 0, minWidth: 0, borderTop: '1px solid rgba(127,127,127,0.18)', padding: 10 }}>
          {error !== null && (
            <Alert type="error" message={error} showIcon style={{ marginBottom: 8 }} closable onClose={() => setError(null)} />
          )}
          <Flex gap={8} align="flex-end">
            <Input.TextArea
              value={input}
              onChange={(event) => setInput(event.target.value)}
              placeholder={
                promptId === undefined
                  ? '描述你想对提示词/文件夹/标签做什么…（Enter 发送，Shift+Enter 换行）'
                  : '直接说想怎么改这条提示词…（Enter 发送，Shift+Enter 换行）'
              }
              autoSize={{ minRows: 3, maxRows: 10 }}
              disabled={streaming}
              onPressEnter={(event) => {
                if (!event.shiftKey) {
                  event.preventDefault();
                  void send();
                }
              }}
            />
            <Button type="primary" icon={<SendOutlined />} loading={streaming} onClick={() => void send()} disabled={input.trim() === ''}>
              发送
            </Button>
          </Flex>
        </div>
      </Card>
    </Flex>
  );
}

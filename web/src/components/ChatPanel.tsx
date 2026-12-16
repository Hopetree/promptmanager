import {
  CheckOutlined,
  CloseOutlined,
  DeleteOutlined,
  LoadingOutlined,
  PlusOutlined,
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
  Empty,
  Flex,
  Input,
  Popconfirm,
  Select,
  Space,
  Tag,
  Typography,
} from 'antd';
import { useCallback, useEffect, useRef, useState } from 'react';
import { api, ApiError, describeError, streamSSE } from '../api';
import type { LLMConversation, LLMMessage } from '../types';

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
  /** 聊天区域高度（例如 'calc(100vh - 220px)'） */
  height?: number | string;
}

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

export default function ChatPanel({ onUnauthorized, onOpenModelConfig, height = 560 }: ChatPanelProps) {
  const { message } = AntdApp.useApp();
  const keyRef = useRef(0);
  const nextKey = (): string => {
    keyRef.current += 1;
    return `k${String(keyRef.current)}`;
  };
  const [conversations, setConversations] = useState<LLMConversation[]>([]);
  const [currentId, setCurrentId] = useState<string | null>(null);
  const [items, setItems] = useState<ChatItem[]>([]);
  const [input, setInput] = useState('');
  const [streaming, setStreaming] = useState(false);
  const [loadingHistory, setLoadingHistory] = useState(false);
  const [configOk, setConfigOk] = useState<boolean | null>(null);
  const [error, setError] = useState<string | null>(null);
  const bottomRef = useRef<HTMLDivElement | null>(null);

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

  const refreshConversations = useCallback(async (): Promise<void> => {
    try {
      const result = await api.llmConversations();
      setConversations(result.items);
    } catch (caught) {
      handleError(caught);
    }
  }, [handleError]);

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
    void refreshConversations();
  }, [onUnauthorized, refreshConversations]);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: 'smooth', block: 'end' });
  }, [items]);

  const loadConversation = useCallback(
    async (id: string): Promise<void> => {
      setCurrentId(id);
      setLoadingHistory(true);
      setError(null);
      try {
        const result = await api.llmMessages(id);
        const next: ChatItem[] = [];
        for (const item of result.items as LLMMessage[]) {
          if (item.role === 'user' && item.content !== '') {
            next.push({ key: nextKey(), kind: 'user', text: item.content });
          } else if (item.role === 'assistant' && item.content !== '') {
            next.push({ key: nextKey(), kind: 'assistant', text: item.content, closed: true });
          }
        }
        setItems(next);
      } catch (caught) {
        handleError(caught);
      } finally {
        setLoadingHistory(false);
      }
    },
    [handleError],
  );

  const startNew = (): void => {
    setCurrentId(null);
    setItems([]);
    setError(null);
  };

  const applyEvent = useCallback((event: string, data: unknown): void => {
    const body = asRecord(data);
    if (event === 'meta' && typeof body['conversation_id'] === 'string') {
      setCurrentId(body['conversation_id']);
    } else if (event === 'delta' && typeof body['text'] === 'string') {
      const text = body['text'];
      setItems((prev) => {
        const next = [...prev];
        const last = next[next.length - 1];
        if (last === undefined || last.kind !== 'assistant' || last.closed === true) {
          next.push({ key: nextKey(), kind: 'assistant', text, closed: false });
        } else {
          next[next.length - 1] = { ...last, text: last.text + text };
        }
        return next;
      });
    } else if (event === 'tool_start') {
      setItems((prev) => {
        const next = prev.map((item) =>
          item.kind === 'assistant' && item.closed !== true ? { ...item, closed: true } : item,
        );
        next.push({
          key: nextKey(),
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
      setItems((prev) => {
        const name = typeof body['name'] === 'string' ? body['name'] : '';
        const next = [...prev];
        for (let i = next.length - 1; i >= 0; i -= 1) {
          const item = next[i];
          if (item !== undefined && item.kind === 'tool' && item.running === true && item.toolName === name) {
            next[i] = {
              ...item,
              running: false,
              ok: body['ok'] === true,
              toolResult: body['ok'] === true ? body['result'] : body['error'],
            };
            return next;
          }
        }
        next.push({
          key: nextKey(),
          kind: 'tool',
          text: '',
          toolName: name || 'tool',
          running: false,
          ok: body['ok'] === true,
          toolResult: body['ok'] === true ? body['result'] : body['error'],
        });
        return next;
      });
    } else if (event === 'confirm_required') {
      setItems((prev) => {
        const next = prev.map((item) =>
          item.kind === 'assistant' && item.closed !== true ? { ...item, closed: true } : item,
        );
        next.push({
          key: nextKey(),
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
    }
  }, []);

  const send = async (): Promise<void> => {
    const text = input.trim();
    if (text === '' || streaming) return;
    setInput('');
    setError(null);
    setItems((prev) => [
      ...prev,
      { key: nextKey(), kind: 'user', text },
      { key: nextKey(), kind: 'assistant', text: '', closed: false },
    ]);
    setStreaming(true);
    try {
      await streamSSE('/api/llm/chat', { ...(currentId === null ? {} : { conversation_id: currentId }), message: text }, applyEvent);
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
      window.setTimeout(() => {
        void refreshConversations();
      }, 300);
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

  const titleOf = (id: string): string => conversations.find((item) => item.id === id)?.title ?? id;

  return (
    <Flex vertical gap={12} style={{ width: '100%' }}>
      {configOk === false && (
        <Alert
          type="warning"
          showIcon
          message="尚未配置大模型"
          description="请先到「管理 → 模型配置」填写 Base URL、API Key 与模型名，然后即可通过对话创建、更新和管理提示词。"
          action={
            onOpenModelConfig === undefined ? undefined : (
              <Button size="small" icon={<SettingOutlined />} onClick={onOpenModelConfig}>
                去配置
              </Button>
            )
          }
        />
      )}

      <Flex gap={8} wrap align="center">
        <Select
          style={{ minWidth: 220, flex: '1 1 220px' }}
          value={currentId ?? ''}
          placeholder="选择历史会话"
          options={[
            ...(currentId === null ? [{ value: '', label: '新对话' }] : []),
            ...conversations.map((c) => ({ value: c.id, label: c.title })),
          ]}
          onChange={(value: string) => {
            if (value === '') startNew();
            else void loadConversation(value);
          }}
        />
        <Button icon={<PlusOutlined />} onClick={startNew} disabled={streaming}>
          新对话
        </Button>
        <Popconfirm title="删除当前会话？" onConfirm={() => void removeCurrent()} disabled={currentId === null}>
          <Button icon={<DeleteOutlined />} danger disabled={currentId === null || streaming}>
            删除会话
          </Button>
        </Popconfirm>
        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          {currentId === null ? '' : titleOf(currentId)}
        </Typography.Text>
      </Flex>

      <Card
        size="small"
        styles={{ body: { padding: 0 } }}
        style={{ height, display: 'flex', flexDirection: 'column' }}
      >
        <div style={{ flex: 1, overflowY: 'auto', padding: 16 }}>
          {loadingHistory ? (
            <Flex align="center" justify="center" style={{ height: '100%' }}>
              <Space>
                <LoadingOutlined />
                正在加载会话…
              </Space>
            </Flex>
          ) : items.length === 0 ? (
            <Empty
              image={<RobotOutlined style={{ fontSize: 40, opacity: 0.6 }} />}
              description={
                <Space direction="vertical" size={4}>
                  <Typography.Text>用自然语言管理提示词</Typography.Text>
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    例如：「帮我新建一个代码审查提示词，包含语言和代码两个变量」「把标题为测试提示词的条目加上标签 demo」
                  </Typography.Text>
                </Space>
              }
            />
          ) : (
            <Flex vertical gap={12}>
              {items.map((item) => {
                if (item.kind === 'user') {
                  return (
                    <Flex key={item.key} justify="flex-end">
                      <div
                        style={{
                          maxWidth: '85%',
                          padding: '8px 12px',
                          borderRadius: 12,
                          background: 'var(--pm-accent, #1677ff)',
                          color: '#fff',
                          whiteSpace: 'pre-wrap',
                          wordBreak: 'break-word',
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
                          padding: '8px 12px',
                          borderRadius: 12,
                          background: 'rgba(127,127,127,0.08)',
                          whiteSpace: 'pre-wrap',
                          wordBreak: 'break-word',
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
                  return (
                    <Card
                      key={item.key}
                      size="small"
                      styles={{ body: { padding: 10 } }}
                      title={
                        <Space size={6}>
                          <ToolOutlined />
                          <Typography.Text style={{ fontSize: 12 }}>
                            {item.toolTitle ?? '工具调用'} · <span className="pm-mono">{item.toolName ?? ''}</span>
                          </Typography.Text>
                        </Space>
                      }
                      extra={
                        item.running === true ? (
                          <Tag icon={<LoadingOutlined />} color="processing">
                            执行中
                          </Tag>
                        ) : item.ok === true ? (
                          <Tag icon={<CheckOutlined />} color="green">
                            成功
                          </Tag>
                        ) : (
                          <Tag icon={<CloseOutlined />} color="red">
                            失败
                          </Tag>
                        )
                      }
                    >
                      {item.toolArgs !== undefined && (
                        <pre className="pm-mono" style={{ margin: 0, fontSize: 11, maxHeight: 120, overflow: 'auto' }}>
                          {pretty(item.toolArgs)}
                        </pre>
                      )}
                      {item.running !== true && item.toolResult !== undefined && (
                        <pre
                          className="pm-mono"
                          style={{ margin: '8px 0 0', fontSize: 11, maxHeight: 200, overflow: 'auto' }}
                        >
                          {pretty(item.toolResult)}
                        </pre>
                      )}
                    </Card>
                  );
                }
                return (
                  <Card
                    key={item.key}
                    size="small"
                    style={{ borderColor: '#d48806' }}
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
                        {item.description ?? '该操作具有破坏性，需要你的确认后才会执行。'}
                      </Typography.Text>
                      <pre className="pm-mono" style={{ margin: 0, fontSize: 11, maxHeight: 140, overflow: 'auto' }}>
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
        <div style={{ borderTop: '1px solid rgba(127,127,127,0.18)', padding: 10 }}>
          {error !== null && (
            <Alert type="error" message={error} showIcon style={{ marginBottom: 8 }} closable onClose={() => setError(null)} />
          )}
          <Flex gap={8} align="flex-end">
            <Input.TextArea
              value={input}
              onChange={(event) => setInput(event.target.value)}
              placeholder="描述你想对提示词/文件夹/标签做什么…（Enter 发送，Shift+Enter 换行）"
              autoSize={{ minRows: 1, maxRows: 5 }}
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

import { DeleteOutlined, ReloadOutlined, SearchOutlined } from '@ant-design/icons';
import {
  Alert,
  App as AntdApp,
  Button,
  Card,
  DatePicker,
  Flex,
  Form,
  Input,
  InputNumber,
  Popconfirm,
  Segmented,
  Space,
  Statistic,
  Table,
  Tag,
  Typography,
} from 'antd';
import type { TableProps } from 'antd';
import dayjs, { type Dayjs } from 'dayjs';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { api, ApiError, describeError } from '../api';
import { formatDateTime } from '../pure';
import type { LLMConversation } from '../types';
import { EmptyState } from './States';

interface ConversationManagementPanelProps {
  onUnauthorized: () => void;
}

interface PolicyForm {
  conversation_retention_days: number;
  max_messages_per_conversation: number;
}

type TimePreset = 'all' | 'today' | '7d' | '30d' | '90d' | 'custom';

const TIME_PRESET_OPTIONS: Array<{ label: string; value: TimePreset }> = [
  { label: '全部', value: 'all' },
  { label: '今天', value: 'today' },
  { label: '近 7 天', value: '7d' },
  { label: '近 30 天', value: '30d' },
  { label: '近 90 天', value: '90d' },
];

function timeStartOfPreset(preset: TimePreset): Dayjs | null {
  const today = dayjs().startOf('day');
  switch (preset) {
    case 'today':
      return today;
    case '7d':
      return today.subtract(6, 'day');
    case '30d':
      return today.subtract(29, 'day');
    case '90d':
      return today.subtract(89, 'day');
    default:
      return null;
  }
}

/**
 * AI 会话管理：全局查看/清理 llm_conversations，并配置自动保留策略。
 * 登录会话的过期清理由服务端 Maintenance 定时完成（启动时也会执行一次）。
 */
export default function ConversationManagementPanel({ onUnauthorized }: ConversationManagementPanelProps) {
  const { message, modal } = AntdApp.useApp();
  const [conversations, setConversations] = useState<LLMConversation[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [keyword, setKeyword] = useState('');
  const [timePreset, setTimePreset] = useState<TimePreset>('all');
  const [customRange, setCustomRange] = useState<[Dayjs, Dayjs] | null>(null);
  const [selectedKeys, setSelectedKeys] = useState<string[]>([]);
  const [savedRetentionDays, setSavedRetentionDays] = useState(90);
  const [savedMaxMessages, setSavedMaxMessages] = useState(200);
  const [savingPolicy, setSavingPolicy] = useState(false);
  const [form] = Form.useForm<PolicyForm>();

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

  const applySettings = useCallback(
    (settings: {
      conversation_retention_days: number;
      max_messages_per_conversation: number;
    }): void => {
      setSavedRetentionDays(settings.conversation_retention_days);
      setSavedMaxMessages(settings.max_messages_per_conversation);
      form.setFieldsValue({
        conversation_retention_days: settings.conversation_retention_days,
        max_messages_per_conversation: settings.max_messages_per_conversation,
      });
    },
    [form],
  );

  const load = useCallback(async (): Promise<void> => {
    setLoading(true);
    try {
      const [list, settings] = await Promise.all([api.llmConversations(), api.assistantSettings()]);
      setConversations(list.items);
      applySettings(settings);
      setSelectedKeys((prev) => prev.filter((id) => list.items.some((item) => item.id === id)));
      setError(null);
    } catch (caught) {
      handleError(caught);
    } finally {
      setLoading(false);
    }
  }, [applySettings, handleError]);

  useEffect(() => {
    void load();
  }, [load]);

  const savePolicy = async (): Promise<void> => {
    setSavingPolicy(true);
    try {
      const values = await form.validateFields();
      const view = await api.saveAssistantSettings({
        conversation_retention_days: values.conversation_retention_days,
        max_messages_per_conversation: values.max_messages_per_conversation,
      });
      applySettings(view);
      message.success('会话保留策略已保存');
    } catch (caught) {
      if (caught instanceof Error && 'errorFields' in caught) return;
      handleError(caught);
    } finally {
      setSavingPolicy(false);
    }
  };

  const removeOne = async (id: string): Promise<void> => {
    try {
      await api.deleteLLMConversation(id);
      message.success('会话已删除');
      setSelectedKeys((prev) => prev.filter((key) => key !== id));
      await load();
    } catch (caught) {
      handleError(caught);
    }
  };

  const removeSelected = async (): Promise<void> => {
    if (selectedKeys.length === 0) return;
    try {
      const result = await api.bulkDeleteConversations(selectedKeys);
      message.success(`已删除 ${String(result.deleted)} 个会话`);
      setSelectedKeys([]);
      await load();
    } catch (caught) {
      handleError(caught);
    }
  };

  const cleanupEmpty = (): void => {
    modal.confirm({
      title: '清理所有空会话？',
      content: '没有任何消息的会话会被删除，不可恢复。',
      okText: '清理空会话',
      cancelText: '取消',
      onOk: async () => {
        try {
          const result = await api.cleanupConversations({ empty_only: true });
          message.success(`已清理 ${String(result.deleted)} 个空会话`);
          await load();
        } catch (caught) {
          handleError(caught);
        }
      },
    });
  };

  const cleanupExpired = (): void => {
    if (savedRetentionDays <= 0) return;
    modal.confirm({
      title: `清理超过 ${String(savedRetentionDays)} 天未更新的会话？`,
      content: '这些会话及其消息记录会被删除，不可恢复。',
      okText: '清理过期会话',
      okButtonProps: { danger: true },
      cancelText: '取消',
      onOk: async () => {
        try {
          const result = await api.cleanupConversations({ older_than_days: savedRetentionDays });
          message.success(`已清理 ${String(result.deleted)} 个过期会话`);
          await load();
        } catch (caught) {
          handleError(caught);
        }
      },
    });
  };

  const filtered = useMemo(() => {
    const lower = keyword.trim().toLowerCase();
    let start: Dayjs | null = null;
    let end: Dayjs | null = null;
    if (timePreset === 'custom' && customRange !== null) {
      start = customRange[0].startOf('day');
      end = customRange[1].endOf('day');
    } else if (timePreset !== 'all' && timePreset !== 'custom') {
      start = timeStartOfPreset(timePreset);
      end = dayjs().endOf('day');
    }
    return conversations.filter((item) => {
      if (lower !== '') {
        const matched =
          item.title.toLowerCase().includes(lower) ||
          item.id.toLowerCase().includes(lower) ||
          (item.prompt_title ?? '').toLowerCase().includes(lower);
        if (!matched) return false;
      }
      if (start !== null || end !== null) {
        const updated = dayjs(item.updated_at);
        if (start !== null && updated.isBefore(start)) return false;
        if (end !== null && updated.isAfter(end)) return false;
      }
      return true;
    });
  }, [conversations, customRange, keyword, timePreset]);

  const totalMessages = useMemo(
    () => conversations.reduce((sum, item) => sum + (item.message_count ?? 0), 0),
    [conversations],
  );
  const emptyCount = useMemo(
    () => conversations.filter((item) => (item.message_count ?? 0) === 0).length,
    [conversations],
  );

  const columns: TableProps<LLMConversation>['columns'] = [
    {
      title: '会话标题',
      dataIndex: 'title',
      key: 'title',
      ellipsis: true,
      render: (title: string, item) => (
        <Flex vertical gap={2} style={{ minWidth: 0 }}>
          <Typography.Text strong ellipsis={{ tooltip: title }}>
            {title}
          </Typography.Text>
          <Typography.Text type="secondary" className="pm-mono" style={{ fontSize: 11 }}>
            {item.id}
          </Typography.Text>
        </Flex>
      ),
    },
    {
      title: '关联提示词',
      key: 'prompt',
      width: 190,
      render: (_value, item) =>
        item.prompt_id === null || item.prompt_id === undefined ? (
          <Tag>通用</Tag>
        ) : (
          <Tag color="blue">
            #{item.prompt_id} {item.prompt_title ?? '（已删除）'}
          </Tag>
        ),
    },
    {
      title: '消息数',
      dataIndex: 'message_count',
      key: 'message_count',
      width: 86,
      render: (value: number | undefined) => <span className="pm-mono">{value ?? 0}</span>,
    },
    {
      title: '最后更新',
      dataIndex: 'updated_at',
      key: 'updated_at',
      width: 140,
      render: (value: string) => (
        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          {formatDateTime(value)}
        </Typography.Text>
      ),
    },
    {
      title: '创建时间',
      dataIndex: 'created_at',
      key: 'created_at',
      width: 140,
      render: (value: string) => (
        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          {formatDateTime(value)}
        </Typography.Text>
      ),
    },
    {
      title: '操作',
      key: 'action',
      width: 84,
      render: (_value, item) => (
        <Popconfirm
          title="删除这个会话？"
          description="消息记录一并删除，不可恢复；不会影响已创建/修改的提示词。"
          okText="删除"
          okButtonProps={{ danger: true }}
          onConfirm={() => void removeOne(item.id)}
        >
          <Button type="link" size="small" danger icon={<DeleteOutlined />} style={{ padding: 0 }}>
            删除
          </Button>
        </Popconfirm>
      ),
    },
  ];

  return (
    <Flex vertical gap={16}>
      <Alert
        type="info"
        showIcon
        message="会话会自动清理，也可在这里全局管理"
        description={`服务启动时及每小时会按策略清理：超过 ${String(savedRetentionDays)} 天未更新的会话自动删除（0 表示不按时间清理）；单会话超过 ${String(savedMaxMessages)} 条消息时从最旧轮次裁剪（0 表示不限制）。`}
      />

      <Card size="small" title="自动保留策略">
        <Form<PolicyForm> form={form} layout="inline" style={{ rowGap: 12 }}>
          <Form.Item
            label="会话保留天数"
            name="conversation_retention_days"
            rules={[{ required: true, message: '请填写保留天数' }]}
            extra="0 = 不自动清理"
          >
            <InputNumber min={0} max={3650} precision={0} addonAfter="天" style={{ width: 160 }} />
          </Form.Item>
          <Form.Item
            label="单会话最大消息数"
            name="max_messages_per_conversation"
            rules={[{ required: true, message: '请填写最大消息数' }]}
            extra="0 = 不限制，建议 200"
          >
            <InputNumber min={0} max={2000} precision={0} style={{ width: 170 }} />
          </Form.Item>
          <Form.Item>
            <Button type="primary" loading={savingPolicy} onClick={() => void savePolicy()}>
              保存保留策略
            </Button>
          </Form.Item>
        </Form>
      </Card>

      <Flex wrap gap={12}>
        <Card size="small" style={{ minWidth: 150, flex: '1 1 150px' }}>
          <Statistic title="会话总数" value={conversations.length} />
        </Card>
        <Card size="small" style={{ minWidth: 150, flex: '1 1 150px' }}>
          <Statistic title="消息总数" value={totalMessages} />
        </Card>
        <Card size="small" style={{ minWidth: 150, flex: '1 1 150px' }}>
          <Statistic title="空会话" value={emptyCount} />
        </Card>
      </Flex>

      <Card
        size="small"
        title={`会话列表（${String(filtered.length)}）`}
        extra={
          <Space wrap>
            <Input
              allowClear
              prefix={<SearchOutlined />}
              placeholder="搜索标题 / ID / 提示词"
              style={{ width: 210 }}
              value={keyword}
              onChange={(event) => setKeyword(event.target.value)}
            />
            <Button icon={<ReloadOutlined />} loading={loading} onClick={() => void load()}>
              刷新
            </Button>
            <Button onClick={cleanupEmpty}>清理空会话</Button>
            <Button danger disabled={savedRetentionDays <= 0} onClick={cleanupExpired}>
              清理过期会话
            </Button>
          </Space>
        }
      >
        <Flex gap={8} wrap align="center" style={{ marginBottom: 12 }}>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            最后更新：
          </Typography.Text>
          <Segmented<TimePreset>
            value={timePreset === 'custom' ? ('' as TimePreset) : timePreset}
            options={TIME_PRESET_OPTIONS}
            onChange={(value) => {
              setTimePreset(value);
              setCustomRange(null);
            }}
            data-testid="pm-conv-time-preset"
          />
          <DatePicker.RangePicker
            value={customRange}
            allowClear
            placeholder={['自定义开始日期', '自定义结束日期']}
            onChange={(values) => {
              if (values !== null && values[0] !== null && values[1] !== null) {
                setCustomRange([values[0], values[1]]);
                setTimePreset('custom');
              } else {
                setCustomRange(null);
                setTimePreset('all');
              }
            }}
            presets={[
              { label: '今天', value: [dayjs().startOf('day'), dayjs().endOf('day')] },
              { label: '近 7 天', value: [dayjs().subtract(6, 'day').startOf('day'), dayjs().endOf('day')] },
              { label: '近 30 天', value: [dayjs().subtract(29, 'day').startOf('day'), dayjs().endOf('day')] },
              { label: '近 90 天', value: [dayjs().subtract(89, 'day').startOf('day'), dayjs().endOf('day')] },
            ]}
            data-testid="pm-conv-time-range"
          />
          {(timePreset !== 'all' || keyword.trim() !== '') && (
            <Typography.Text type="secondary" style={{ fontSize: 12 }} data-testid="pm-conv-filter-count">
              筛选结果 {filtered.length} / 共 {conversations.length}
            </Typography.Text>
          )}
        </Flex>
        {error !== null && <Alert type="error" showIcon message={error} style={{ marginBottom: 12 }} />}
        {selectedKeys.length > 0 && (
          <Flex align="center" gap={8} style={{ marginBottom: 12 }}>
            <Typography.Text type="secondary">已选 {selectedKeys.length} 个会话</Typography.Text>
            <Popconfirm
              title={`批量删除 ${String(selectedKeys.length)} 个会话？`}
              description="消息记录一并删除，不可恢复。"
              okText="批量删除"
              okButtonProps={{ danger: true }}
              onConfirm={() => void removeSelected()}
            >
              <Button size="small" danger icon={<DeleteOutlined />}>
                批量删除
              </Button>
            </Popconfirm>
            <Button size="small" type="text" onClick={() => setSelectedKeys([])}>
              取消选择
            </Button>
          </Flex>
        )}
        <Table<LLMConversation>
          rowKey="id"
          size="small"
          loading={loading}
          columns={columns}
          dataSource={filtered}
          pagination={false}
          scroll={{ x: 860 }}
          rowSelection={{
            selectedRowKeys: selectedKeys,
            onChange: (keys) => setSelectedKeys(keys.map(String)),
          }}
          locale={{
            emptyText:
              conversations.length === 0 ? (
                <EmptyState title="还没有 AI 会话" hint="在 AI 助手中发起一次对话后，这里会显示会话记录" />
              ) : (
                <EmptyState title="没有符合条件的会话" hint="尝试切换时间范围或清空搜索关键词" />
              ),
          }}
        />
      </Card>
    </Flex>
  );
}

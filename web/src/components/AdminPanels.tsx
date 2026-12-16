import {
  ApiOutlined,
  BarChartOutlined,
  DatabaseOutlined,
  KeyOutlined,
  ReloadOutlined,
  RobotOutlined,
  SettingOutlined,
  SwapOutlined,
} from '@ant-design/icons';
import {
  Alert,
  App as AntdApp,
  Button,
  Card,
  Descriptions,
  Flex,
  Form,
  Input,
  InputNumber,
  List,
  Segmented,
  Select,
  Space,
  Spin,
  Statistic,
  Table,
  Tag,
  Typography,
} from 'antd';
import type { TableProps } from 'antd';
import { Suspense, useCallback, useEffect, useMemo, useState } from 'react';
import { api, ApiError, describeError } from '../api';
import { writeClipboard } from '../clipboard';
import { formatDateTime, maskToken, truncateTokenName } from '../pure';
import type {
  AssistantSettingsView,
  LLMConfigView,
  MCPInventory,
  MCPToolInfo,
  Prompt,
  Tag as TagType,
  TokenSummary,
  UsageSummary,
} from '../types';
import { LazyImportExportModal, LazyPasswordModal, LazySyncModal } from '../lazy';
import { EmptyState, ErrorState, LoadingState } from './States';

function handleAuth(error: unknown, onUnauthorized: () => void, message: (text: string) => void): void {
  if (error instanceof ApiError && error.status === 401) {
    onUnauthorized();
    return;
  }
  message(describeError(error));
}

// ───────────────────────── Overview ─────────────────────────

interface OverviewProps {
  onNavigate: (section: string) => void;
  onUnauthorized: () => void;
}

export function OverviewPanel({ onNavigate, onUnauthorized }: OverviewProps) {
  const { message } = AntdApp.useApp();
  const [loading, setLoading] = useState(true);
  const [counts, setCounts] = useState({ prompts: 0, folders: 0, tags: 0, tokens: 0, mcp: 0 });
  const [model, setModel] = useState<LLMConfigView | null>(null);
  const [recent, setRecent] = useState<Prompt[]>([]);

  const load = useCallback(async (): Promise<void> => {
    setLoading(true);
    try {
      const [prompts, folders, tags, tokens, mcp, llm] = await Promise.all([
        api.listPrompts({ limit: 5, sort: 'updated' }),
        api.folders(),
        api.tags(),
        api.tokens(),
        api.mcpInventory(),
        api.llmConfig(),
      ]);
      setCounts({
        prompts: prompts.total,
        folders: folders.items.length,
        tags: tags.items.length,
        tokens: tokens.items.length,
        mcp: mcp.counts.total,
      });
      setRecent(prompts.items);
      setModel(llm);
    } catch (error) {
      handleAuth(error, onUnauthorized, (text) => void message.error(text));
    } finally {
      setLoading(false);
    }
  }, [message, onUnauthorized]);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <Flex vertical gap={16}>
      <Flex wrap gap={12}>
        <Card size="small" style={{ minWidth: 150, flex: '1 1 150px' }}>
          <Statistic title="提示词" value={counts.prompts} />
        </Card>
        <Card size="small" style={{ minWidth: 150, flex: '1 1 150px' }}>
          <Statistic title="文件夹" value={counts.folders} />
        </Card>
        <Card size="small" style={{ minWidth: 150, flex: '1 1 150px' }}>
          <Statistic title="标签" value={counts.tags} />
        </Card>
        <Card size="small" style={{ minWidth: 150, flex: '1 1 150px' }}>
          <Statistic title="API 令牌" value={counts.tokens} />
        </Card>
        <Card size="small" style={{ minWidth: 150, flex: '1 1 150px' }}>
          <Statistic title="MCP 工具" value={counts.mcp} suffix="个" />
        </Card>
        <Card size="small" style={{ minWidth: 180, flex: '1 1 180px' }}>
          <Statistic
            title="大模型"
            value={model !== null && model.configured ? '已配置' : '未配置'}
            valueStyle={{ fontSize: 20 }}
          />
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {model !== null && model.configured ? model.model : '点击右侧「模型配置」'}
          </Typography.Text>
        </Card>
      </Flex>

      <Card
        size="small"
        title="快捷入口"
        extra={<Button size="small" icon={<ReloadOutlined />} onClick={() => void load()} loading={loading} />}
      >
        <Flex wrap gap={8}>
          <Button icon={<RobotOutlined />} type="primary" onClick={() => onNavigate('ai')}>
            AI 助手对话管理
          </Button>
          <Button icon={<SettingOutlined />} onClick={() => onNavigate('model')}>
            模型配置
          </Button>
          <Button icon={<ApiOutlined />} onClick={() => onNavigate('mcp')}>
            MCP 接入与功能清单
          </Button>
          <Button icon={<KeyOutlined />} onClick={() => onNavigate('tokens')}>
            API 令牌
          </Button>
          <Button icon={<BarChartOutlined />} onClick={() => onNavigate('usage')}>
            使用统计
          </Button>
          <Button icon={<DatabaseOutlined />} onClick={() => onNavigate('data')}>
            数据与同步
          </Button>
        </Flex>
      </Card>

      <Card size="small" title="最近更新">
        {loading ? (
          <LoadingState rows={4} label="正在加载概览…" />
        ) : (
          <List
            size="small"
            dataSource={recent}
            locale={{ emptyText: <EmptyState title="还没有提示词" hint="回到工作台点击「新建」创建第一条提示词" /> }}
            renderItem={(prompt) => (
              <List.Item>
                <Flex vertical gap={2} style={{ minWidth: 0 }}>
                  <Typography.Text strong>{prompt.title === '' ? '(无标题)' : prompt.title}</Typography.Text>
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    v{prompt.version_no} · 更新于 {formatDateTime(prompt.updated_at)}
                  </Typography.Text>
                </Flex>
              </List.Item>
            )}
          />
        )}
      </Card>
    </Flex>
  );
}

// ───────────────────────── MCP 接入 ─────────────────────────

export function MCPPanel({ onUnauthorized }: { onUnauthorized: () => void }) {
  const { message } = AntdApp.useApp();
  const [inventory, setInventory] = useState<MCPInventory | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [filter, setFilter] = useState<'all' | 'read' | 'write'>('all');
  const [keyword, setKeyword] = useState('');

  const load = useCallback(async (): Promise<void> => {
    setLoading(true);
    try {
      setInventory(await api.mcpInventory());
      setError(null);
    } catch (caught) {
      if (caught instanceof ApiError && caught.status === 401) {
        onUnauthorized();
        return;
      }
      setError(describeError(caught));
    } finally {
      setLoading(false);
    }
  }, [onUnauthorized]);

  useEffect(() => {
    void load();
  }, [load]);

  const copy = async (text: string, label: string): Promise<void> => {
    const ok = await writeClipboard(text);
    if (ok) message.success(`已复制 ${label}`);
    else message.error('复制失败，请手动选择文本复制');
  };

  const filtered = useMemo(() => {
    const tools = inventory?.tools ?? [];
    const lower = keyword.trim().toLowerCase();
    return tools.filter((tool) => {
      if (filter !== 'all' && tool.scope !== filter) return false;
      if (lower === '') return true;
      return (
        tool.name.toLowerCase().includes(lower) ||
        tool.title.toLowerCase().includes(lower) ||
        tool.group.toLowerCase().includes(lower) ||
        tool.description.toLowerCase().includes(lower)
      );
    });
  }, [filter, inventory, keyword]);

  const columns: TableProps<MCPToolInfo>['columns'] = [
    {
      title: '工具名称',
      dataIndex: 'name',
      key: 'name',
      width: 210,
      render: (name: string, tool) => (
        <Space direction="vertical" size={0}>
          <Typography.Text strong className="pm-mono" style={{ fontSize: 12 }}>
            {name}
          </Typography.Text>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {tool.title}
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: '分组',
      dataIndex: 'group',
      key: 'group',
      width: 90,
      render: (group: string) => <Tag>{group}</Tag>,
    },
    {
      title: '权限',
      dataIndex: 'scope',
      key: 'scope',
      width: 90,
      render: (scope: string) =>
        scope === 'write' ? <Tag color="gold">write</Tag> : <Tag color="green">read</Tag>,
    },
    {
      title: '破坏性',
      dataIndex: 'destructive',
      key: 'destructive',
      width: 90,
      render: (destructive: boolean) => (destructive ? <Tag color="red">需确认</Tag> : <Tag>否</Tag>),
    },
    {
      title: '说明',
      dataIndex: 'description',
      key: 'description',
      render: (description: string) => <Typography.Text style={{ fontSize: 13 }}>{description}</Typography.Text>,
    },
  ];

  if (loading && inventory === null) return <LoadingState rows={8} label="正在加载 MCP 工具清单…" />;
  if (error !== null) return <ErrorState message={error} onRetry={() => void load()} />;
  if (inventory === null) return null;

  const httpSnippet = JSON.stringify(
    {
      mcpServers: {
        promptmanager: {
          type: 'http',
          url: inventory.endpoint,
          headers: { Authorization: 'Bearer <API Token>' },
        },
      },
    },
    null,
    2,
  );
  const stdioSnippet = JSON.stringify(
    {
      mcpServers: {
        promptmanager: {
          command: 'promptmanager',
          args: ['mcp'],
          env: { PM_API_URL: inventory.endpoint.replace(/\/mcp$/, ''), PM_API_TOKEN: '<API Token>' },
        },
      },
    },
    null,
    2,
  );

  return (
    <Flex vertical gap={16}>
      <Alert
        type="info"
        showIcon
        message={`MCP 已开放 ${String(inventory.counts.total)} 个工具：只读 ${String(inventory.counts.read)} 个 · 写入 ${String(inventory.counts.write)} 个 · 需确认的破坏性工具 ${String(inventory.counts.destructive)} 个`}
        description="端点无状态、Bearer-only；只读令牌只能调用 read 工具，写入需要 write 令牌。令牌、同步、模型配置与账号管理不暴露给 MCP。"
      />

      <Flex gap={12} wrap>
        <Card
          size="small"
          style={{ flex: '1 1 360px' }}
          title="Streamable HTTP 接入"
          extra={<Button size="small" onClick={() => void copy(inventory.endpoint, '端点地址')}>复制端点</Button>}
        >
          <Space direction="vertical" size={6} style={{ width: '100%' }}>
            <Typography.Text>
              端点：<Typography.Text code copyable>{inventory.endpoint}</Typography.Text>
            </Typography.Text>
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              认证：{inventory.auth}
            </Typography.Text>
            <pre className="pm-mono" style={{ margin: 0, padding: 10, background: 'rgba(127,127,127,0.08)', borderRadius: 8, fontSize: 12, overflowX: 'auto' }}>
              {httpSnippet}
            </pre>
            <Button size="small" onClick={() => void copy(httpSnippet, 'HTTP 配置')}>
              复制 HTTP 配置
            </Button>
          </Space>
        </Card>
        <Card
          size="small"
          style={{ flex: '1 1 360px' }}
          title="本地 stdio 接入"
          extra={<Button size="small" onClick={() => void copy(stdioSnippet, 'stdio 配置')}>复制配置</Button>}
        >
          <Space direction="vertical" size={6} style={{ width: '100%' }}>
            <Typography.Text>
              命令：<Typography.Text code copyable>promptmanager mcp</Typography.Text>
            </Typography.Text>
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              通过 PM_API_URL 与 PM_API_TOKEN 调用本服务 /mcp，stdout 只输出 JSON-RPC。
            </Typography.Text>
            <pre className="pm-mono" style={{ margin: 0, padding: 10, background: 'rgba(127,127,127,0.08)', borderRadius: 8, fontSize: 12, overflowX: 'auto' }}>
              {stdioSnippet}
            </pre>
            <Button size="small" onClick={() => void copy('promptmanager mcp', 'stdio 命令')}>
              复制命令
            </Button>
          </Space>
        </Card>
      </Flex>

      <Card
        size="small"
        title="MCP 功能清单"
        extra={
          <Space wrap>
            <Input.Search
              allowClear
              placeholder="搜索工具名 / 说明"
              style={{ width: 200 }}
              value={keyword}
              onChange={(event) => setKeyword(event.target.value)}
            />
            <Segmented
              value={filter}
              options={[
                { value: 'all', label: `全部 ${String(inventory.counts.total)}` },
                { value: 'read', label: `只读 ${String(inventory.counts.read)}` },
                { value: 'write', label: `写入 ${String(inventory.counts.write)}` },
              ]}
              onChange={(value) => setFilter(value as 'all' | 'read' | 'write')}
            />
            <Button icon={<ReloadOutlined />} onClick={() => void load()} loading={loading} />
          </Space>
        }
      >
        <Table
          rowKey="name"
          size="small"
          columns={columns}
          dataSource={filtered}
          pagination={false}
          scroll={{ x: 760 }}
          expandable={{
            expandedRowRender: (tool) => (
              <pre className="pm-mono" style={{ margin: 0, fontSize: 12, maxHeight: 320, overflow: 'auto' }}>
                {JSON.stringify(tool.input_schema, null, 2)}
              </pre>
            ),
          }}
          locale={{ emptyText: <EmptyState title="没有匹配的工具" hint="调整筛选条件或搜索关键词" /> }}
        />
      </Card>
    </Flex>
  );
}

// ───────────────────────── 模型配置 ─────────────────────────

interface ModelPanelProps {
  onUnauthorized: () => void;
  onOpenAI: () => void;
}

interface ModelForm {
  base_url: string;
  model: string;
  api_key?: string;
  temperature: number;
}

interface AssistantPromptForm {
  system_prompt: string;
  bound_prompt_template: string;
}

const PRESETS = [
  { label: 'OpenAI', base: 'https://api.openai.com/v1' },
  { label: 'DeepSeek', base: 'https://api.deepseek.com/v1' },
  { label: '通义千问', base: 'https://dashscope.aliyuncs.com/compatible-mode/v1' },
  { label: 'Ollama 本地', base: 'http://127.0.0.1:11434/v1' },
];

export function ModelPanel({ onUnauthorized, onOpenAI }: ModelPanelProps) {
  const { message } = AntdApp.useApp();
  const [form] = Form.useForm<ModelForm>();
  const [config, setConfig] = useState<LLMConfigView | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<{ ok: boolean; message: string; latency_ms?: number } | null>(null);
  const [assistantForm] = Form.useForm<AssistantPromptForm>();
  const [assistantSettings, setAssistantSettings] = useState<AssistantSettingsView | null>(null);
  const [savingAssistant, setSavingAssistant] = useState(false);

  const applyAssistant = useCallback(
    (view: AssistantSettingsView): void => {
      setAssistantSettings(view);
      assistantForm.setFieldsValue({
        system_prompt: view.system_prompt,
        bound_prompt_template: view.bound_prompt_template,
      });
    },
    [assistantForm],
  );

  const applyConfig = useCallback(
    (view: LLMConfigView): void => {
      setConfig(view);
      form.setFieldsValue({
        base_url: view.base_url,
        model: view.model,
        api_key: '',
        temperature: view.temperature,
      });
    },
    [form],
  );

  const load = useCallback(async (): Promise<void> => {
    setLoading(true);
    try {
      const [configView, assistantView] = await Promise.all([api.llmConfig(), api.assistantSettings()]);
      applyConfig(configView);
      applyAssistant(assistantView);
    } catch (caught) {
      handleAuth(caught, onUnauthorized, (text) => void message.error(text));
    } finally {
      setLoading(false);
    }
  }, [applyAssistant, applyConfig, message, onUnauthorized]);

  const saveAssistant = async (): Promise<void> => {
    setSavingAssistant(true);
    try {
      const values = await assistantForm.validateFields();
      const view = await api.saveAssistantSettings({
        system_prompt: values.system_prompt,
        bound_prompt_template: values.bound_prompt_template,
      });
      applyAssistant(view);
      message.success('AI 助手系统提示词已保存（立即生效）');
    } catch (caught) {
      if (caught instanceof ApiError && caught.status === 401) {
        onUnauthorized();
        return;
      }
      if (caught instanceof Error && 'errorFields' in caught) return;
      void message.error(describeError(caught));
    } finally {
      setSavingAssistant(false);
    }
  };

  const resetAssistantDefaults = (): void => {
    if (assistantSettings === null) return;
    assistantForm.setFieldsValue({
      system_prompt: assistantSettings.default_system_prompt,
      bound_prompt_template: assistantSettings.default_bound_prompt_template,
    });
    message.info('已填入默认内容，点击「保存系统提示词」后生效');
  };

  useEffect(() => {
    void load();
  }, [load]);

  const save = async (): Promise<void> => {
    setSaving(true);
    setTestResult(null);
    try {
      const values = await form.validateFields();
      const view = await api.saveLLMConfig({
        base_url: values.base_url,
        model: values.model,
        temperature: values.temperature,
        ...(values.api_key === undefined || values.api_key.trim() === '' ? {} : { api_key: values.api_key }),
      });
      applyConfig(view);
      message.success('模型配置已保存');
    } catch (caught) {
      if (caught instanceof ApiError && caught.status === 401) {
        onUnauthorized();
        return;
      }
      if (caught instanceof Error && 'errorFields' in caught) return;
      void message.error(describeError(caught));
    } finally {
      setSaving(false);
    }
  };

  const test = async (): Promise<void> => {
    setTesting(true);
    setTestResult(null);
    try {
      const values = await form.validateFields();
      const result = await api.testLLM({
        base_url: values.base_url,
        model: values.model,
        temperature: values.temperature,
        ...(values.api_key === undefined || values.api_key.trim() === '' ? {} : { api_key: values.api_key }),
      });
      setTestResult(result);
    } catch (caught) {
      if (caught instanceof ApiError && caught.status === 401) {
        onUnauthorized();
        return;
      }
      void message.error(describeError(caught));
    } finally {
      setTesting(false);
    }
  };

  if (loading && config === null) return <LoadingState rows={5} label="正在加载模型配置…" />;

  return (
    <Flex vertical gap={16}>
      <Alert
        type={config?.configured === true ? 'success' : 'warning'}
        showIcon
        message={config?.configured === true ? `当前模型：${config.model}` : '平台尚未配置大模型'}
        description={
          config?.configured === true
            ? `Base URL：${config.base_url}${config.api_key_tail === null ? '' : ` · API Key 尾号 ${config.api_key_tail}`}。API Key 使用 AES-256-GCM 加密存储，读取接口只返回脱敏信息。`
            : '配置一个 OpenAI 兼容接口后，即可在「AI 助手」中通过对话创建与修改提示词、文件夹、标签和版本。'
        }
        action={
          <Button size="small" type="primary" icon={<RobotOutlined />} onClick={onOpenAI}>
            去 AI 对话
          </Button>
        }
      />

      <Card size="small" title="模型配置（单一配置 · OpenAI 兼容接口）">
        <Form<ModelForm>
          form={form}
          layout="vertical"
          initialValues={{ base_url: '', model: '', api_key: '', temperature: 0.2 }}
          onFinish={() => void save()}
        >
          <Form.Item label="Base URL" name="base_url" rules={[{ required: true, message: '请填写 Base URL' }]}>
            <Input placeholder="例如 https://api.deepseek.com/v1 或 http://127.0.0.1:11434/v1" />
          </Form.Item>
          <Flex gap={8} wrap style={{ marginTop: -8, marginBottom: 16 }}>
            {PRESETS.map((preset) => (
              <Button
                key={preset.label}
                size="small"
                onClick={() => {
                  form.setFieldValue('base_url', preset.base);
                }}
              >
                {preset.label}
              </Button>
            ))}
          </Flex>
          <Form.Item
            label="API Key"
            name="api_key"
            rules={[
              {
                validator: async (_rule, value: unknown) => {
                  if (config?.configured === true) return;
                  if (typeof value !== 'string' || value.trim() === '') {
                    throw new Error('首次配置必须填写 API Key');
                  }
                  return;
                },
              },
            ]}
            extra={
              config?.configured === true && config.api_key_set
                ? `已设置（尾号 ${config.api_key_tail ?? '****'}）；留空表示保持不变。`
                : 'API Key 只保存在服务端并加密存储，不会回显明文。Ollama 等本地服务可填任意占位值。'
            }
          >
            <Input.Password
              placeholder={config?.configured === true ? '留空保持不变' : '请输入 API Key'}
              autoComplete="new-password"
            />
          </Form.Item>
          <Form.Item label="模型名" name="model" rules={[{ required: true, message: '请填写模型名' }]}>
            <Input placeholder="例如 deepseek-chat / qwen-plus / gpt-4o-mini / qwen2.5:7b" />
          </Form.Item>
          <Form.Item label="Temperature" name="temperature" extra="建议 0.1 - 0.4，数值越高回答越发散。">
            <InputNumber min={0} max={2} step={0.1} style={{ width: 180 }} />
          </Form.Item>
          <Space wrap>
            <Button type="primary" htmlType="submit" loading={saving}>
              保存配置
            </Button>
            <Button
              icon={<SwapOutlined />}
              loading={testing}
              onClick={() => {
                void test();
              }}
            >
              测试连接
            </Button>
          </Space>
        </Form>
        {testResult !== null && (
          <Alert
            style={{ marginTop: 16 }}
            type={testResult.ok ? 'success' : 'error'}
            showIcon
            message={testResult.ok ? '连接成功' : '连接失败'}
            description={
              testResult.ok && testResult.latency_ms !== undefined
                ? `${testResult.message}（耗时 ${String(testResult.latency_ms)} ms）`
                : testResult.message
            }
          />
        )}
      </Card>

      <Card
        size="small"
        title="AI 助手系统提示词（数据库配置 · 保存后立即生效）"
        extra={
          <Space wrap>
            <Button size="small" onClick={resetAssistantDefaults} disabled={assistantSettings === null}>
              恢复默认
            </Button>
            <Button size="small" type="primary" loading={savingAssistant} onClick={() => void saveAssistant()}>
              保存系统提示词
            </Button>
          </Space>
        }
      >
        <Form<AssistantPromptForm> form={assistantForm} layout="vertical">
          <Form.Item
            label="全局系统提示词"
            name="system_prompt"
            rules={[{ required: true, whitespace: true, message: '全局系统提示词不能为空' }]}
            extra="所有 AI 对话都会附加这段说明，用于设定助手角色、字段语义（user_prompt 必须完整自包含）和工具使用规则。"
          >
            <Input.TextArea rows={8} placeholder="输入 AI 管理助手的全局系统提示词" />
          </Form.Item>
          <Form.Item
            label="提示词定向对话附加规则"
            name="bound_prompt_template"
            extra="仅在绑定某条提示词的对话中追加；支持 {{prompt_id}} 与 {{prompt_title}} 占位符。"
          >
            <Input.TextArea rows={5} placeholder="输入针对单条提示词修改时的附加规则" />
          </Form.Item>
        </Form>
        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          提示词保存在服务端数据库中，不再写死在程序代码里；修改保存后对后续对话立即生效，已有历史消息不会改写。
        </Typography.Text>
      </Card>
    </Flex>
  );
}

// ───────────────────────── API 令牌 ─────────────────────────

export function TokensPanel({ onUnauthorized }: { onUnauthorized: () => void }) {
  const { message } = AntdApp.useApp();
  const [tokens, setTokens] = useState<TokenSummary[]>([]);
  const [plaintexts, setPlaintexts] = useState<Map<number, string>>(new Map());
  const [loading, setLoading] = useState(false);
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState('');
  const [scope, setScope] = useState<'read' | 'write'>('read');

  const load = useCallback(async (): Promise<void> => {
    setLoading(true);
    try {
      const result = await api.tokens();
      setTokens(result.items);
      const next = new Map<number, string>();
      await Promise.all(
        result.items
          .filter((token) => token.revealable)
          .map(async (token) => {
            try {
              const revealed = await api.revealToken(token.id);
              next.set(token.id, revealed.token);
            } catch {
              /* 单条预取失败不影响列表 */
            }
          }),
      );
      setPlaintexts(next);
    } catch (caught) {
      handleAuth(caught, onUnauthorized, (text) => void message.error(text));
    } finally {
      setLoading(false);
    }
  }, [message, onUnauthorized]);

  useEffect(() => {
    void load();
  }, [load]);

  const create = async (): Promise<void> => {
    if (name.trim() === '') {
      void message.warning('请填写令牌名称');
      return;
    }
    setCreating(true);
    try {
      const created = await api.createToken(name.trim(), scope);
      message.success(`已创建令牌「${created.name}」（权限：${created.scope === 'write' ? '读写' : '只读'}）`);
      setName('');
      await load();
    } catch (caught) {
      handleAuth(caught, onUnauthorized, (text) => void message.error(text));
    } finally {
      setCreating(false);
    }
  };

  const copy = async (token: TokenSummary): Promise<void> => {
    const plain = plaintexts.get(token.id);
    if (plain === undefined) {
      void message.error('该令牌没有可查看的密文，请撤销后重建');
      return;
    }
    const ok = await writeClipboard(plain);
    if (ok) message.success('令牌已复制');
    else message.error('复制失败，请检查浏览器剪贴板权限');
  };

  const changeScope = async (token: TokenSummary, nextScope: 'read' | 'write'): Promise<void> => {
    try {
      const updated = await api.setTokenScope(token.id, nextScope);
      setTokens((prev) => prev.map((item) => (item.id === token.id ? { ...item, scope: updated.scope } : item)));
      message.success(`已改为${updated.scope === 'write' ? '读写' : '只读'}（立即生效）`);
    } catch (caught) {
      handleAuth(caught, onUnauthorized, (text) => void message.error(text));
    }
  };

  const revoke = async (token: TokenSummary): Promise<void> => {
    try {
      await api.revokeToken(token.id);
      message.success('已撤销（立即失效）');
      await load();
    } catch (caught) {
      handleAuth(caught, onUnauthorized, (text) => void message.error(text));
    }
  };

  const remove = async (token: TokenSummary): Promise<void> => {
    try {
      await api.deleteTokenPermanently(token.id);
      message.success('已永久删除');
      await load();
    } catch (caught) {
      handleAuth(caught, onUnauthorized, (text) => void message.error(text));
    }
  };

  const columns: TableProps<TokenSummary>['columns'] = [
    {
      title: '名称',
      dataIndex: 'name',
      key: 'name',
      width: 130,
      ellipsis: true,
      render: (value: string) => <span title={value}>{truncateTokenName(value)}</span>,
    },
    {
      title: 'Token',
      key: 'token',
      width: 170,
      render: (_value, token) => {
        const plain = plaintexts.get(token.id);
        return (
          <Space size={6}>
            <Typography.Text className="pm-mono" style={{ fontSize: 12, whiteSpace: 'nowrap' }}>
              {plain === undefined ? '—' : maskToken(plain)}
            </Typography.Text>
            {plain === undefined ? null : (
              <Button type="link" size="small" style={{ padding: 0 }} onClick={() => void copy(token)}>
                复制
              </Button>
            )}
          </Space>
        );
      },
    },
    {
      title: '权限 / 状态',
      key: 'state',
      width: 170,
      render: (_value, token) =>
        token.revoked_at !== null ? (
          <Tag>已撤销 · {token.scope === 'write' ? '读写' : '只读'}</Tag>
        ) : (
          <Space size={6}>
            <Tag color={token.scope === 'write' ? 'gold' : 'green'}>有效</Tag>
            <Select
              size="small"
              value={token.scope}
              style={{ width: 78 }}
              options={[
                { value: 'read', label: '只读' },
                { value: 'write', label: '读写' },
              ]}
              onChange={(value: 'read' | 'write') => void changeScope(token, value)}
            />
          </Space>
        ),
    },
    {
      title: '创建时间',
      dataIndex: 'created_at',
      key: 'created_at',
      width: 130,
      render: (value: string) => (
        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          {formatDateTime(value)}
        </Typography.Text>
      ),
    },
    {
      title: '最近使用',
      dataIndex: 'last_used_at',
      key: 'last_used_at',
      width: 130,
      render: (value: string | null) => (
        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          {formatDateTime(value)}
        </Typography.Text>
      ),
    },
    {
      title: '操作',
      key: 'action',
      width: 90,
      render: (_value, token) =>
        token.revoked_at === null ? (
          <Button
            type="link"
            size="small"
            danger
            style={{ padding: 0 }}
            onClick={() => {
              void revoke(token);
            }}
          >
            撤销
          </Button>
        ) : (
          <Button
            type="link"
            size="small"
            danger
            style={{ padding: 0 }}
            onClick={() => {
              void remove(token);
            }}
          >
            永久删除
          </Button>
        ),
    },
  ];

  return (
    <Flex vertical gap={16}>
      <Alert
        type="info"
        showIcon
        message="令牌用于 CLI 与 MCP 接入"
        description="只读令牌可以检索、查看、渲染；读写令牌还可以创建、修改、删除资源。令牌管理仅浏览器会话可用，明文只在服务端加密保存并在这里按需复制。"
      />
      <Card size="small" title="新建 API 令牌">
        <Flex gap={8} wrap align="center">
          <Input
            placeholder="令牌名称，例如：MCP 客户端 / 脚本"
            value={name}
            style={{ width: 240 }}
            maxLength={100}
            onChange={(event) => setName(event.target.value)}
            onPressEnter={() => void create()}
          />
          <Select
            value={scope}
            style={{ width: 130 }}
            options={[
              { value: 'read', label: '只读（默认）' },
              { value: 'write', label: '读写' },
            ]}
            onChange={(value: 'read' | 'write') => setScope(value)}
          />
          <Button type="primary" loading={creating} onClick={() => void create()}>
            创建令牌
          </Button>
        </Flex>
      </Card>
      <Card
        size="small"
        title={`令牌列表（${String(tokens.length)}）`}
        extra={<Button size="small" icon={<ReloadOutlined />} loading={loading} onClick={() => void load()} />}
      >
        <Spin spinning={loading}>
          <Table
            rowKey="id"
            size="small"
            columns={columns}
            dataSource={tokens}
            pagination={false}
            scroll={{ x: 820 }}
            locale={{ emptyText: <EmptyState title="还没有令牌" hint="创建一个给 CLI、MCP 或脚本使用" /> }}
          />
        </Spin>
      </Card>
    </Flex>
  );
}

// ───────────────────────── 使用统计 ─────────────────────────

export function UsagePanel({ onUnauthorized }: { onUnauthorized: () => void }) {
  const { message } = AntdApp.useApp();
  const [days, setDays] = useState(30);
  const [summary, setSummary] = useState<UsageSummary | null>(null);
  const [loading, setLoading] = useState(false);

  const load = useCallback(async (): Promise<void> => {
    setLoading(true);
    try {
      setSummary(await api.usageSummary(days));
    } catch (caught) {
      handleAuth(caught, onUnauthorized, (text) => void message.error(text));
    } finally {
      setLoading(false);
    }
  }, [days, message, onUnauthorized]);

  useEffect(() => {
    void load();
  }, [load]);

  const columns: TableProps<UsageSummary['top'][number]>['columns'] = [
    { title: '提示词', dataIndex: 'title', key: 'title', ellipsis: true },
    {
      title: '取用次数',
      dataIndex: 'count',
      key: 'count',
      width: 110,
      render: (value: number) => <Tag color="blue">{value}</Tag>,
    },
    {
      title: '最近取用',
      dataIndex: 'last_used_at',
      key: 'last_used_at',
      width: 170,
      render: (value: string | null) => (
        <Typography.Text type="secondary">{formatDateTime(value)}</Typography.Text>
      ),
    },
  ];

  return (
    <Flex vertical gap={16}>
      <Alert
        type="info"
        showIcon
        message="统计口径"
        description='只记「取用」（复制 / 渲染 / MCP 取用）；打开详情、列表与搜索都不计入。写使用记录不产生版本、不改更新时间。'
      />
      <Card
        size="small"
        extra={
          <Space>
            <Select
              value={days}
              style={{ width: 110 }}
              options={[
                { value: 7, label: '近 7 天' },
                { value: 30, label: '近 30 天' },
                { value: 90, label: '近 90 天' },
              ]}
              onChange={(value: number) => setDays(value)}
            />
            <Button size="small" icon={<ReloadOutlined />} loading={loading} onClick={() => void load()} />
          </Space>
        }
      >
        <Spin spinning={loading}>
          {summary === null ? (
            <LoadingState rows={3} label="正在汇总取用记录…" />
          ) : (
            <Space direction="vertical" size={16} style={{ width: '100%' }}>
              <Flex gap={24} wrap>
                <Statistic title={`近 ${String(summary.days)} 天取用总次数`} value={summary.total} />
                <Statistic title="浏览器会话" value={summary.by_channel.session} />
                <Statistic title="API Token" value={summary.by_channel.token} />
                <Statistic title="MCP" value={summary.by_channel.mcp} />
              </Flex>
              <Table
                rowKey="prompt_id"
                size="small"
                columns={columns}
                dataSource={summary.top}
                pagination={false}
                locale={{
                  emptyText: (
                    <EmptyState
                      title="窗口内没有取用记录"
                      hint="复制提示词 / 渲染 / MCP 取用都会计入；打开详情只留痕、不计入"
                    />
                  ),
                }}
              />
            </Space>
          )}
        </Spin>
      </Card>
    </Flex>
  );
}

// ───────────────────────── 数据与同步 ─────────────────────────

export function DataPanel() {
  const { message } = AntdApp.useApp();
  const [importOpen, setImportOpen] = useState(false);
  const [syncOpen, setSyncOpen] = useState(false);
  return (
    <Flex vertical gap={16}>
      <Alert
        type="warning"
        showIcon
        message="备份与恢复"
        description="导入的 replace 模式会清空现有数据并重建，操作前建议先导出 JSON 留底。远程同步为手动触发，不会自动出网或定时上传。"
      />
      <Flex gap={12} wrap>
        <Card size="small" title="导入 / 导出" style={{ flex: '1 1 340px' }}>
          <Space direction="vertical" size={10}>
            <Typography.Text type="secondary">
              导出全量 JSON（含版本历史），或导入之前导出的 JSON；replace 清空重建，merge 追加新增。
            </Typography.Text>
            <Button type="primary" icon={<DatabaseOutlined />} onClick={() => setImportOpen(true)}>
              打开导入 / 导出
            </Button>
          </Space>
        </Card>
        <Card size="small" title="远程数据同步（GitHub）" style={{ flex: '1 1 340px' }}>
          <Space direction="vertical" size={10}>
            <Typography.Text type="secondary">
              把全量快照手动推到自己的 GitHub 私有仓库，或从云端恢复；令牌加密存储，上传前先 dry-run 二次确认。
            </Typography.Text>
            <Button icon={<SwapOutlined />} onClick={() => setSyncOpen(true)}>
              打开远程同步
            </Button>
          </Space>
        </Card>
      </Flex>
      {importOpen && (
        <Suspense fallback={null}>
          <LazyImportExportModal open onClose={() => setImportOpen(false)} onImported={() => message.success('导入完成')} />
        </Suspense>
      )}
      {syncOpen && (
        <Suspense fallback={null}>
          <LazySyncModal open onClose={() => setSyncOpen(false)} onPulled={() => message.success('已从云端恢复')} />
        </Suspense>
      )}
    </Flex>
  );
}

// ───────────────────────── 系统信息 ─────────────────────────

interface SystemPanelProps {
  onSignedOut: () => void;
}

export function SystemPanel({ onSignedOut }: SystemPanelProps) {
  const [passwordOpen, setPasswordOpen] = useState(false);
  const [health, setHealth] = useState<{ status: string; version: string } | null>(null);
  useEffect(() => {
    void api
      .healthz()
      .then(setHealth)
      .catch(() => undefined);
  }, []);
  return (
    <Flex vertical gap={16}>
      <Card size="small" title="系统信息">
        <Descriptions
          column={1}
          bordered
          size="small"
          items={[
            { key: 'version', label: '版本', children: health?.version ?? '…' },
            { key: 'status', label: '服务状态', children: health?.status === 'ok' ? <Tag color="green">运行中</Tag> : '…' },
            { key: 'arch', label: '运行形态', children: 'Go 单二进制 + 内嵌前端静态资源（容器内仅一个 Go 进程）' },
            { key: 'db', label: '数据存储', children: 'SQLite（WAL 模式，DATA_DIR/pm.db）+ media/' },
            { key: 'mcp', label: 'MCP', children: 'Streamable HTTP POST /mcp + stdio（promptmanager mcp）' },
          ]}
        />
      </Card>
      <Card size="small" title="账号与安全">
        <Space wrap>
          <Button onClick={() => setPasswordOpen(true)}>修改密码</Button>
          <Button danger onClick={onSignedOut}>
            退出登录
          </Button>
        </Space>
        <Typography.Paragraph type="secondary" style={{ marginTop: 12, marginBottom: 0 }}>
          修改密码会保留当前会话并吊销其它设备的会话；口令只以 Argon2id 哈希保存。
        </Typography.Paragraph>
      </Card>
      <Card size="small" title="命令行维护">
        <pre className="pm-mono" style={{ margin: 0, fontSize: 12, overflowX: 'auto' }}>
          {`promptmanager user set-password --username admin   # 从 stdin 读取新口令
promptmanager token create --name mcp --scope write
promptmanager token reveal <id>
promptmanager export --out backup.json
promptmanager migrate
promptmanager mcp                                   # stdio MCP 桥接`}
        </pre>
      </Card>
      {passwordOpen && (
        <Suspense fallback={null}>
          <LazyPasswordModal open onClose={() => setPasswordOpen(false)} />
        </Suspense>
      )}
    </Flex>
  );
}

export function PanelSpinner() {
  return (
    <Flex align="center" justify="center" style={{ minHeight: 240 }}>
      <Spin size="large" />
    </Flex>
  );
}

import {
  ApiOutlined,
  AppstoreOutlined,
  DatabaseOutlined,
  FolderOutlined,
  KeyOutlined,
  ReloadOutlined,
  RobotOutlined,
  SearchOutlined,
  SettingOutlined,
  SwapOutlined,
  TagsOutlined,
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
import { Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { api, ApiError, describeError } from '../api';
import { writeClipboard } from '../clipboard';
import { formatDateTime, maskToken, truncateTokenName } from '../pure';
import type {
  AssistantSettingsView,
  LLMConfigView,
  LLMModelView,
  MCPInventory,
  MCPToolInfo,
  Prompt,
  Tag as TagType,
  TokenSummary,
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
  const [models, setModels] = useState<LLMModelView[]>([]);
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
        api.llmModels(),
      ]);
      setCounts({
        prompts: prompts.total,
        folders: folders.items.length,
        tags: tags.items.length,
        tokens: tokens.items.length,
        mcp: mcp.counts.total,
      });
      setRecent(prompts.items);
      setModels(llm.items);
    } catch (error) {
      handleAuth(error, onUnauthorized, (text) => void message.error(text));
    } finally {
      setLoading(false);
    }
  }, [message, onUnauthorized]);

  useEffect(() => {
    void load();
  }, [load]);

  const defaultModel = models.find((item) => item.is_default) ?? models[0] ?? null;
  const stats = [
    { key: 'prompts', label: '提示词', value: String(counts.prompts), hint: '已沉淀', tone: 'indigo', icon: <AppstoreOutlined /> },
    { key: 'folders', label: '文件夹', value: String(counts.folders), hint: '分类目录', tone: 'coral', icon: <FolderOutlined /> },
    { key: 'tags', label: '标签', value: String(counts.tags), hint: '灵活检索', tone: 'mint', icon: <TagsOutlined /> },
    { key: 'tokens', label: 'API 令牌', value: String(counts.tokens), hint: 'MCP / CLI', tone: 'amber', icon: <KeyOutlined /> },
    { key: 'mcp', label: 'MCP 工具', value: `${String(counts.mcp)} 个`, hint: '读写能力', tone: 'violet', icon: <ApiOutlined /> },
    {
      key: 'models',
      label: '大模型',
      value: models.length > 0 ? `${String(models.length)} 个` : '未配置',
      hint: defaultModel === null ? '点击右侧「模型配置」' : `默认：${defaultModel.name}`,
      tone: 'rose',
      icon: <RobotOutlined />,
    },
  ];

  return (
    <Flex vertical gap={16} className="pm-overview-stack">
      <div className="pm-stat-grid">
        {stats.map((stat) => (
          <div key={stat.key} className={`pm-stat-card tone-${stat.tone}`}>
            <div className="pm-stat-icon">{stat.icon}</div>
            <div className="pm-stat-body">
              <div className="pm-stat-label">{stat.label}</div>
              <div className="pm-stat-value">{stat.value}</div>
              <div className="pm-stat-hint">{stat.hint}</div>
            </div>
          </div>
        ))}
      </div>

      <Card
        size="small"
        className="pm-quick-card"
        title="快捷入口"
        extra={<Button size="small" icon={<ReloadOutlined />} onClick={() => void load()} loading={loading} aria-label="刷新" title="刷新" />}
      >
        <Flex wrap gap={8} className="pm-quick-links">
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
          <Button icon={<DatabaseOutlined />} onClick={() => onNavigate('data')}>
            数据与同步
          </Button>
        </Flex>
      </Card>

      <Card size="small" title="最近更新" className="pm-recent-card">
        {loading ? (
          <LoadingState rows={4} label="正在加载概览…" />
        ) : (
          <List
            size="small"
            dataSource={recent}
            locale={{ emptyText: <EmptyState title="还没有提示词" hint="回到工作台点击「新建」创建第一条提示词" /> }}
            renderItem={(prompt, index) => (
              <List.Item className="pm-recent-item">
                <span className="pm-recent-dot" data-tone={String(index % 5)} />
                <Flex vertical gap={2} style={{ minWidth: 0, flex: 1 }}>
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
            <Input
              allowClear
              prefix={<SearchOutlined />}
              placeholder="搜索工具名 / 说明"
              style={{ width: 220 }}
              value={keyword}
              onChange={(event) => setKeyword(event.target.value)}
            />
            <Segmented
              value={filter}
              options={[
                { value: 'all', label: '全部' },
                { value: 'read', label: '只读' },
                { value: 'write', label: '写入' },
              ]}
              onChange={(value) => setFilter(value as 'all' | 'read' | 'write')}
            />
            <Button icon={<ReloadOutlined />} onClick={() => void load()} loading={loading} aria-label="刷新 MCP 清单" title="刷新 MCP 清单" />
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

// ───────────────────────── API 令牌 ─────────────────────────

export function TokensPanel({ onUnauthorized }: { onUnauthorized: () => void }) {
  const { message } = AntdApp.useApp();
  const [tokens, setTokens] = useState<TokenSummary[]>([]);
  const [plaintexts, setPlaintexts] = useState<Map<number, string>>(new Map());
  const [loading, setLoading] = useState(false);
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState('');
  const [scope, setScope] = useState<'read' | 'write'>('read');
  // FR-142: keep plaintexts in memory only and only reveal rows missing from the cache.
  const plaintextsRef = useRef<Map<number, string>>(new Map());

  const load = useCallback(async (): Promise<void> => {
    setLoading(true);
    try {
      const result = await api.tokens();
      setTokens(result.items);
      const cache = plaintextsRef.current;
      const validIds = new Set(result.items.map((token) => token.id));
      for (const key of [...cache.keys()]) {
        if (!validIds.has(key)) cache.delete(key);
      }
      await Promise.all(
        result.items
          .filter((token) => token.revealable && !cache.has(token.id))
          .map(async (token) => {
            try {
              const revealed = await api.revealToken(token.id);
              cache.set(token.id, revealed.token);
            } catch {
              /* 单条预取失败不影响列表 */
            }
          }),
      );
      setPlaintexts(new Map(cache));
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
              style={{ width: 88 }}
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
        extra={<Button size="small" icon={<ReloadOutlined />} loading={loading} onClick={() => void load()} aria-label="刷新" title="刷新" />}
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
            {
              key: 'repo',
              label: '开源项目',
              children: (
                <Space size={12} wrap>
                  <Typography.Link
                    href="https://github.com/Hopetree/promptmanager"
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    https://github.com/Hopetree/promptmanager
                  </Typography.Link>
                  <Typography.Link
                    href="https://github.com/Hopetree/promptmanager/issues"
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    问题反馈
                  </Typography.Link>
                  <Typography.Link
                    href="https://github.com/Hopetree/promptmanager/blob/main/CHANGELOG.md"
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    更新日志
                  </Typography.Link>
                </Space>
              ),
            },
            { key: 'arch', label: '运行形态', children: 'Go 单二进制 + 内嵌前端静态资源（容器内仅一个 Go 进程）' },
            { key: 'db', label: '数据存储', children: 'SQLite（WAL 模式，DATA_DIR/pm.db）' },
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

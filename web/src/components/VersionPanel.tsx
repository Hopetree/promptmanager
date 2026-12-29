import { HistoryOutlined, ReloadOutlined } from '@ant-design/icons';
import {
  App as AntdApp,
  Alert,
  Button,
  Empty,
  Flex,
  Modal,
  Popconfirm,
  Segmented,
  Select,
  Space,
  Spin,
  Table,
  Tag,
  Typography,
  theme,
} from 'antd';
import type { TableProps } from 'antd';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { api, ApiError, describeError } from '../api';
import { buildSideBySideDiff, formatDateTime } from '../pure';
import type { VersionSummary } from '../types';
import DiffView from './DiffView';
import SideBySideDiff from './SideBySideDiff';
import { EmptyState, LoadingState } from './States';

interface VersionPanelProps {
  /** null = 这条还没保存（新建草稿，FR-45）→ 不请求服务端，显示占位 */
  promptId: number | null;
  /** 变化即重新拉版本列表（保存 / 回滚之后由编辑器 +1） */
  refreshKey: number;
  /** 回滚会生成新版本 → 通知外层刷新列表与编辑器内容 */
  onRollbackDone: () => void;
  onUnauthorized: () => void;
  /** 外层请求直接打开 diff 对比弹窗（例如详情页右上角版本按钮） */
  openDiffRequested?: boolean;
  /** 请求已处理（调用方把 openDiffRequested 复位，避免重复触发） */
  onOpenDiffHandled?: () => void;
}

type VersionView = 'table' | 'compare' | 'detail';

/**
 * 版本历史（FR-7 + FR-41e 第 6 条）：**表格 / 对比版本 / 详情** 三个视图 + 可选**变更备注**。
 * 保留原有能力：版本列表、两版本 unified diff、回滚（生成新版本；FR-86 起最多保留最近 10 个版本）。
 * 视图切换用 antd `Segmented`（不是 `Tabs`——AC-31 ⑥ 要求编辑器面 `.ant-tabs-tab` = 0）。
 */
export default function VersionPanel({
  promptId,
  refreshKey,
  onRollbackDone,
  onUnauthorized,
  openDiffRequested = false,
  onOpenDiffHandled,
}: VersionPanelProps) {
  const { message } = AntdApp.useApp();
  const { token } = theme.useToken();
  const [versions, setVersions] = useState<VersionSummary[]>([]);
  const [loading, setLoading] = useState(false);
  // 默认展示版本列表；差异可通过对比标签页或标题栏版本按钮直接打开弹窗查看
  const [view, setView] = useState<VersionView>('table');
  const [from, setFrom] = useState<number | null>(null);
  const [to, setTo] = useState<number | null>(null);
  const [diff, setDiff] = useState('');
  const [diffLoading, setDiffLoading] = useState(false);
  const [detailNo, setDetailNo] = useState<number | null>(null);
  const [diffModal, setDiffModal] = useState<{
    from: number;
    to: number;
    loading: boolean;
    diff: string;
    error: string | null;
  } | null>(null);
  const diffSeqRef = useRef(0);
  const diffModalSeqRef = useRef(0);
  const validPromptId = promptId !== null && promptId > 0 ? promptId : null;

  const loadDiff = useCallback(
    async (fromValue: number | null, toValue: number | null) => {
      if (fromValue === null || toValue === null || validPromptId === null) return;
      const seq = ++diffSeqRef.current;
      setDiffLoading(true);
      try {
        const result = await api.diff(validPromptId, fromValue, toValue);
        if (seq !== diffSeqRef.current) return;
        setDiff(result.diff);
      } catch (error) {
        if (seq !== diffSeqRef.current) return;
        if (error instanceof ApiError && error.status === 401) {
          onUnauthorized();
          return;
        }
        message.error(describeError(error));
      } finally {
        if (seq === diffSeqRef.current) setDiffLoading(false);
      }
    },
    [message, onUnauthorized, validPromptId],
  );

  const loadModalDiff = useCallback(
    async (fromValue: number, toValue: number): Promise<void> => {
      if (validPromptId === null) return;
      const seq = ++diffModalSeqRef.current;
      setDiffModal({ from: fromValue, to: toValue, loading: true, diff: '', error: null });
      try {
        const result = await api.diff(validPromptId, fromValue, toValue);
        if (seq !== diffModalSeqRef.current) return;
        setDiffModal({ from: fromValue, to: toValue, loading: false, diff: result.diff, error: null });
        setDiff(result.diff);
      } catch (error) {
        if (seq !== diffModalSeqRef.current) return;
        if (error instanceof ApiError && error.status === 401) {
          setDiffModal(null);
          onUnauthorized();
          return;
        }
        setDiffModal({
          from: fromValue,
          to: toValue,
          loading: false,
          diff: '',
          error: describeError(error),
        });
      }
    },
    [onUnauthorized, validPromptId],
  );

  const closeDiffModal = useCallback((): void => {
    diffModalSeqRef.current += 1;
    setDiffModal(null);
  }, []);

  const modalRows = useMemo(() => (diffModal === null ? [] : buildSideBySideDiff(diffModal.diff)), [diffModal]);

  useEffect(() => {
    if (!openDiffRequested) return;
    if (loading) return;
    if (validPromptId === null || versions.length === 0) {
      onOpenDiffHandled?.();
      return;
    }
    const newest = versions[versions.length - 1]?.version_no;
    if (newest === undefined) {
      onOpenDiffHandled?.();
      return;
    }
    const previous = versions[Math.max(0, versions.length - 2)]?.version_no ?? newest;
    onOpenDiffHandled?.();
    setFrom(previous);
    setTo(newest);
    setDetailNo(newest);
    void loadModalDiff(previous, newest);
  }, [loadModalDiff, onOpenDiffHandled, openDiffRequested, loading, validPromptId, versions]);

  useEffect(() => {
    // 切换提示词 / 刷新时作废旧 diff 请求，避免旧响应回写新面板。
    diffSeqRef.current += 1;
    diffModalSeqRef.current += 1;
    setDiff('');
    setDiffLoading(false);
    setDiffModal(null);
    if (validPromptId === null) {
      setVersions([]);
      setLoading(false);
      setFrom(null);
      setTo(null);
      setDetailNo(null);
      return;
    }
    let alive = true;
    setLoading(true);
    void (async () => {
      try {
        const result = await api.versions(validPromptId);
        if (!alive) return;
        setVersions(result.items);
        /**
         * FR-110：默认对比 pair = **倒数第二个版本 ↔ 最新版本**（"这次比上次改了什么"）。
         *
         * ⚠️ 别再用"数组两端"来取（旧代码是 `items[0]` ↔ `items[n-1]`）：接口是**按 version_no 升序**返回的
         * （见 `src/db/prompt-versions.ts` 的 `selectVersions`，`.orderBy('version_no', 'asc')`）
         * ⇒ `items[0]` 是**最早**版本，于是默认 diff 头部成了 `--- v1` / `+++ v3`（用户看到的就是"最早 vs 最新"）。
         * 这里显式取 `length - 2`（= 上一版）作为 from；**只有 1 个版本时** `Math.max(0, -1) = 0`
         * ⇒ 退化成 **v1 ↔ v1**（diff 为空，不报错、不空白），符合 FR-110 ②。
         */
        const newest = result.items[result.items.length - 1]?.version_no ?? null;
        const previous = result.items[Math.max(0, result.items.length - 2)]?.version_no ?? null;
        setFrom(previous);
        setTo(newest);
        setDetailNo(newest);
        if (previous !== null && newest !== null) await loadDiff(previous, newest);
      } catch (error) {
        if (!alive) return;
        if (error instanceof ApiError && error.status === 401) {
          onUnauthorized();
          return;
        }
        message.error(describeError(error));
      } finally {
        if (alive) setLoading(false);
      }
    })();
    return () => {
      alive = false;
      diffSeqRef.current += 1;
      diffModalSeqRef.current += 1;
    };
  }, [loadDiff, message, onUnauthorized, refreshKey, validPromptId]);

  const rollback = async (versionNo: number): Promise<void> => {
    if (validPromptId === null) return;
    try {
      const latestVersionNo = versions[versions.length - 1]?.version_no ?? 0;
      const updated = await api.rollback(validPromptId, versionNo);
      if (updated.version_no > latestVersionNo) {
        message.success(`已回滚到 v${String(versionNo)}（已生成新版本）`);
      } else {
        message.info(`当前内容已是 v${String(versionNo)}，无需生成新版本`);
      }
      onRollbackDone();
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) {
        onUnauthorized();
        return;
      }
      message.error(describeError(error));
    }
  };

  const versionOptions = versions.map((version) => ({
    value: version.version_no,
    label: `v${String(version.version_no)}`,
  }));

  const columns: TableProps<VersionSummary>['columns'] = [
    {
      title: '版本',
      dataIndex: 'version_no',
      key: 'version_no',
      width: 74,
      render: (value: number) => <Tag color="blue">v{value}</Tag>,
    },
    {
      title: '标题',
      dataIndex: 'title',
      key: 'title',
      ellipsis: true,
    },
    {
      title: '修改备注',
      dataIndex: 'change_note',
      key: 'change_note',
      width: 240,
      ellipsis: true,
      render: (value: string, version) => (
        <Typography.Text
          title={value}
          data-testid={`pm-version-change-note-${String(version.version_no)}`}
          style={{ fontSize: 12 }}
        >
          {value === '' ? '—' : value}
        </Typography.Text>
      ),
    },
    {
      title: '创建时间',
      dataIndex: 'created_at',
      key: 'created_at',
      width: 150,
      render: (value: string) => (
        <Typography.Text className="pm-mono" style={{ color: token.colorTextTertiary }}>
          {formatDateTime(value)}
        </Typography.Text>
      ),
    },
    {
      title: '操作',
      key: 'action',
      width: 160,
      render: (_value, version) => (
        <Space size={4}>
          <Button
            type="link"
            size="small"
            onClick={() => {
              setDetailNo(version.version_no);
              setView('detail');
            }}
            data-testid={`pm-vdetail-${String(version.version_no)}`}
          >
            详情
          </Button>
          <Popconfirm
            title={`回滚到 v${String(version.version_no)}？`}
            description="会生成一个新版本；最多保留最近 10 个版本。"
            onConfirm={() => void rollback(version.version_no)}
          >
            <Button
              type="link"
              size="small"
              icon={<HistoryOutlined />}
              data-testid={`rollback-${String(version.version_no)}`}
            >
              回滚
            </Button>
          </Popconfirm>
        </Space>
      ),
    },
  ];

  if (loading) return <LoadingState rows={4} label="正在读取版本历史…" />;
  if (versions.length === 0) return <EmptyState title="暂无版本" hint="保存一次内容就会产生 v1" />;

  const detailVersion = versions.find((version) => version.version_no === detailNo) ?? null;
  const previous =
    detailNo === null ? null : (versions.find((version) => version.version_no === detailNo - 1)?.version_no ?? null);
  const newestFirst = [...versions].reverse();

  return (
    <>
      <Space direction="vertical" size={10} style={{ width: '100%' }}>
        <Flex align="center" gap={8} wrap>
        <Segmented
          size="small"
          value={view}
          onChange={(value) => setView(value as VersionView)}
          options={[
            { value: 'table', label: '列表' },
            { value: 'compare', label: '对比' },
            { value: 'detail', label: '详情' },
          ]}
          data-testid="pm-version-views"
        />
        <Typography.Text style={{ fontSize: 11, color: token.colorTextTertiary }}>
          共 <span className="pm-mono">{versions.length}</span> 个版本
        </Typography.Text>
      </Flex>

      {view === 'table' && (
        <div className="pm-version-list">
          {newestFirst.map((version, index) => (
            <div
              key={version.version_no}
              className={index === 0 ? 'pm-version-row is-current' : 'pm-version-row'}
            >
              <span className="pm-version-no pm-mono">v{version.version_no}</span>
              <div className="pm-version-info">
                <span className="pm-version-note" data-testid={`pm-version-change-note-${String(version.version_no)}`}>
                  {version.change_note === '' ? '—' : version.change_note}
                </span>
                <span className="pm-version-meta">
                  {version.title === '' ? '(无标题)' : version.title} · {formatDateTime(version.created_at)}
                </span>
              </div>
              <div className="pm-version-actions">
                {index === 0 ? (
                  <span className="pm-version-current">当前版本</span>
                ) : (
                  <>
                    <button
                      type="button"
                      className="pm-version-btn"
                      data-testid={`pm-vdetail-${String(version.version_no)}`}
                      onClick={() => {
                        const prev = versions.find((item) => item.version_no === version.version_no - 1)?.version_no ?? null;
                        setDetailNo(version.version_no);
                        setFrom(prev);
                        setTo(version.version_no);
                        setView('detail');
                        if (prev === null) setDiff('');
                        else void loadDiff(prev, version.version_no);
                      }}
                    >
                      详情
                    </button>
                    <Popconfirm
                      title={`回滚到 v${String(version.version_no)}？`}
                      description="会生成一个新版本；最多保留最近 10 个版本。"
                      onConfirm={() => void rollback(version.version_no)}
                    >
                      <button
                        type="button"
                        className="pm-version-btn"
                        data-testid={`rollback-${String(version.version_no)}`}
                      >
                        回滚
                      </button>
                    </Popconfirm>
                  </>
                )}
              </div>
            </div>
          ))}
        </div>
      )}

      {view === 'compare' && (
        <>
          <Flex gap={8} wrap align="center">
            <Typography.Text type="secondary" style={{ fontSize: 11.5 }}>对比</Typography.Text>
            <Select
              size="small"
              style={{ width: 88 }}
              value={from ?? undefined}
              options={versionOptions}
              onChange={(value: number) => setFrom(value)}
            />
            <Typography.Text type="secondary">→</Typography.Text>
            <Select
              size="small"
              style={{ width: 88 }}
              value={to ?? undefined}
              options={versionOptions}
              onChange={(value: number) => setTo(value)}
            />
            <Button
              size="small"
              icon={<ReloadOutlined />}
              loading={diffLoading}
              disabled={from === null || to === null}
              data-testid="pm-version-view-diff"
              onClick={() => {
                if (from === null || to === null) return;
                void loadModalDiff(from, to);
              }}
            >
              查看 diff
            </Button>
          </Flex>
          {from !== null && to !== null && (
            <Typography.Text type="secondary" style={{ fontSize: 11.5 }}>
              v{from}：{versions.find((version) => version.version_no === from)?.change_note || '—'} ｜ v{to}：
              {versions.find((version) => version.version_no === to)?.change_note || '—'}
            </Typography.Text>
          )}
          <DiffView diff={diff} />
        </>
      )}

      {view === 'detail' && (
        <>
          <Flex gap={8} wrap align="center">
            <Typography.Text type="secondary" style={{ fontSize: 11.5 }}>版本</Typography.Text>
            <Select
              size="small"
              style={{ width: 92 }}
              value={detailNo ?? undefined}
              options={versionOptions}
              onChange={(value: number) => {
                setDetailNo(value);
                const prev = versions.find((item) => item.version_no === value - 1)?.version_no ?? null;
                setFrom(prev);
                setTo(value);
                if (prev === null) setDiff('');
                else void loadDiff(prev, value);
              }}
            />
            <Button
              size="small"
              disabled={previous === null}
              data-testid="pm-vdetail-compare-prev"
              onClick={() => {
                setFrom(previous);
                setTo(detailNo);
                setView('compare');
                void loadDiff(previous, detailNo);
              }}
            >
              与上一版对比
            </Button>
            {detailNo !== null && (
              <Popconfirm
                title={`回滚到 v${String(detailNo)}？`}
                description="会生成一个新版本；最多保留最近 10 个版本。"
                onConfirm={() => void rollback(detailNo)}
              >
                <Button size="small" danger icon={<HistoryOutlined />}>
                  回滚到此版本
                </Button>
              </Popconfirm>
            )}
          </Flex>

          {detailVersion === null ? (
            <Empty description="选一个版本" />
          ) : (
            <>
              <Flex vertical gap={3} style={{ fontSize: 12 }}>
                <Typography.Text>
                  <Tag color="blue">v{detailVersion.version_no}</Tag>
                  {detailVersion.title}
                </Typography.Text>
                <Typography.Text className="pm-mono" style={{ color: token.colorTextTertiary, fontSize: 10.5 }}>
                  创建于 {formatDateTime(detailVersion.created_at)}
                </Typography.Text>
                <Typography.Text type="secondary" style={{ fontSize: 11.5 }}>
                  {previous === null
                    ? '这是首版，没有更早的版本可比。'
                    : `下面是与上一版 v${String(previous)} 的差异。`}
                </Typography.Text>
              </Flex>

              <Typography.Text style={{ fontSize: 12 }} data-testid="pm-version-detail-change-note">
                <Typography.Text strong>版本修改备注：</Typography.Text>
                {detailVersion.change_note === '' ? '（无）' : detailVersion.change_note}
              </Typography.Text>

              {previous === null ? null : (
                <Button
                  size="small"
                  icon={<ReloadOutlined />}
                  loading={diffLoading}
                  onClick={() => void loadDiff(previous, detailNo)}
                >
                  载入与上一版的 diff
                </Button>
              )}
              <DiffView diff={previous === null ? '' : diff} />
            </>
          )}
        </>
      )}
      </Space>

      {diffModal !== null && (
        <Modal
          open
          onCancel={closeDiffModal}
          footer={null}
          width="min(1440px, 94vw)"
          style={{ top: 20 }}
          rootClassName="pm-diff-modal"
          title={
            <Flex align="center" gap={8} wrap>
              <span>版本对比</span>
              <Tag color="blue" style={{ marginInlineEnd: 0 }}>
                v{diffModal.from}
              </Tag>
              <span style={{ color: token.colorTextTertiary }}>→</span>
              <Tag color="green" style={{ marginInlineEnd: 0 }}>
                v{diffModal.to}
              </Tag>
            </Flex>
          }
          styles={{
            body: {
              padding: 0,
              height: 'calc(100vh - 180px)',
              minHeight: 280,
              display: 'flex',
              flexDirection: 'column',
            },
          }}
        >
          {diffModal.loading ? (
            <div className="pm-diff-modal-loading" data-testid="pm-diff-modal-loading">
              <Spin tip="正在加载完整差异…" />
            </div>
          ) : diffModal.error !== null ? (
            <Alert
              type="error"
              showIcon
              message="差异加载失败"
              description={diffModal.error}
              action={
                <Button size="small" onClick={() => void loadModalDiff(diffModal.from, diffModal.to)}>
                  重试
                </Button>
              }
            />
          ) : (
            <SideBySideDiff
              rows={modalRows}
              fromNo={diffModal.from}
              toNo={diffModal.to}
              fromVersion={versions.find((version) => version.version_no === diffModal.from) ?? null}
              toVersion={versions.find((version) => version.version_no === diffModal.to) ?? null}
            />
          )}
        </Modal>
      )}
    </>
  );
}

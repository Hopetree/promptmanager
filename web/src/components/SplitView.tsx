import { InboxOutlined, PlusOutlined } from '@ant-design/icons';
import { Button, Card, Flex, Typography, theme } from 'antd';
import { extractVariablesLocal, folderNameOf, formatListDateTime } from '../pure';
import type { Folder, Prompt, PromptListResponse, Tag } from '../types';
import FavoriteStar from './FavoriteStar';
import { PromptDetailPanel, type PromptMetaPatch } from './PromptDetail';
import SortableList from './SortableList';
import { EmptyState, ErrorState, LoadingState } from './States';

interface SplitViewProps {
  data: PromptListResponse | null;
  loading: boolean;
  error: string | null;
  onRetry: () => void;
  folders: Folder[];
  /** FR-78：添加标签时可选的已有标签 */
  tags: Tag[];
  isMobile: boolean;
  /** FR-59：列表"一条都没有"时显示品牌图形（72） */
  emptyWithBrandIcon: boolean;
  /**
   * FR-120：空态文案**由 UseView 统一下发**（只有那里知道是「库真的为空」还是「被搜索/筛选滤空」），
   * 分栏视图不自己判断 —— 两处视图共用同一份文案，避免口径漂移。
   */
  emptyTitle: string;
  emptyHint: string;
  /** 当前右栏选中的条目（null = 空态） */
  selected: Prompt | null;
  onSelect: (prompt: Prompt) => void;
  busy: boolean;
  onCopy: (prompt: Prompt) => void;
  onExport: (prompt: Prompt) => void;
  onDelete: (prompt: Prompt) => void;
  onEdit: (prompt: Prompt) => void;
  /** 直接进入针对这条提示词的 AI 修改对话 */
  onAiEdit: (prompt: Prompt) => void;
  /** 右栏详情面的「去编辑」：来源是**详情**（FR-55 返回详情） */
  onEditDetail: (prompt: Prompt) => void;
  onReload: (prompt: Prompt) => void;
  onUnauthorized: () => void;
  onToggleFavorite: (prompt: Prompt) => void;
  /** FR-78：详情面内联改文件夹 / 标签 → 由外层落库 */
  onMetaChange: (prompt: Prompt, patch: PromptMetaPatch) => void;
  /** FR-70：中栏条目拖拽结束 → 给出当前列表完整新顺序（服务端落库由 Workspace 负责） */
  onReorder: (ids: number[]) => void;
  /** 列表工具栏（搜索 / 排序 / 视图切换 / 收藏开关）由外层传入并渲染在列表卡片内 */
  toolbar?: React.ReactNode;
  /** 新建提示词 */
  onCreate?: () => void;
  /** 列表底部（分页） */
  listFooter?: React.ReactNode;
}

/**
 * 分栏视图（FR-46 / AC-44 / D-22，PromptHub 式三栏的"中 + 右"）：
 * - **中栏** `pm-split-list`：每条 `pm-split-item` = **标题（单行截断）+ 备注（固定两行）**
 *   + 收藏星标 + 拖拽手柄（FR-71 精简：不再显示正文摘要与 v/取用/更新于/文件夹/变量 等元信息）；
 *   **单击即切换右栏**，当前项有明确选中态（底色 + 左侧色条，不只靠 hover）；条目可**同层级拖拽排序**（FR-70）。
 * - **右栏** = **原样复用**详情面（`PromptDetailPanel`，即 `pm-detail` 及其全部子 testid）；
 *   未选中时给一句空态提示，不留白板；
 * - **移动端（<768px）单栏降级**：只渲染中栏列表，点条目光标由外层打开详情抽屉。
 *
 * 左栏仍由外层（Workspace）用现有只读筛选栏（`pm-sidebar`）提供。
 */
export default function SplitView({
  data,
  loading,
  error,
  onRetry,
  folders,
  tags,
  isMobile,
  emptyWithBrandIcon,
  emptyTitle,
  emptyHint,
  selected,
  onSelect,
  busy,
  onCopy,
  onExport,
  onDelete,
  onEdit,
  onAiEdit,
  onEditDetail,
  onReload,
  onUnauthorized,
  onToggleFavorite,
  onMetaChange,
  onReorder,
  toolbar,
  onCreate,
  listFooter,
}: SplitViewProps) {
  const { token } = theme.useToken();
  const items = data?.items ?? [];

  const list = ((): React.ReactNode => {
    if (error !== null) return <ErrorState message={error} onRetry={onRetry} />;
    if (loading && data === null) return <LoadingState rows={6} label="正在读取 prompt…" />;
    if (items.length === 0) {
      return <EmptyState title={emptyTitle} hint={emptyHint} withBrandIcon={emptyWithBrandIcon} />;
    }
    return (
      <div data-testid="pm-split-list">
      <SortableList
        items={items}
        getId={(prompt) => prompt.id}
        onReorder={onReorder}
        handleTestIdPrefix="pm-drag-split"
        strategy="list"
        renderItem={(prompt, { handle, dragging, setNodeRef, style, rootListeners }) => {
          const active = selected !== null && selected.id === prompt.id;
          const noteText = prompt.notes.trim();
          const preview = noteText === '' ? '（暂无备注）' : noteText;
          return (
            <div
              // FR-75 ③：条目本体可拖（手柄保留，供键盘与视觉提示）
              {...(rootListeners as React.HTMLAttributes<HTMLDivElement>)}
              ref={setNodeRef}
              style={{ ...style, marginBottom: 2, cursor: dragging ? 'grabbing' : 'grab' }}
              data-testid="pm-split-item"
              data-selected={active ? 'true' : 'false'}
              data-dragging={dragging ? 'true' : 'false'}
              className={active ? 'pm-split-item pm-split-item-active' : 'pm-split-item'}
              onClick={() => onSelect(prompt)}
              onDoubleClick={() => onSelect(prompt)}
            >
              {/* FR-71：条目显示标题（单行截断）+ 备注（最多两行，超出省略） */}
              <Flex align="center" gap={4}>
                <FavoriteStar prompt={prompt} testid={`pm-fav-split-${String(prompt.id)}`} onToggle={onToggleFavorite} />
                <Typography.Text strong ellipsis style={{ fontSize: 13, minWidth: 0 }}>
                  {prompt.title === '' ? '(无标题)' : prompt.title}
                </Typography.Text>
                <span style={{ marginLeft: 'auto', flex: '0 0 auto' }}>{handle}</span>
              </Flex>
              <div className="pm-split-notes" title={noteText === '' ? undefined : noteText}>
                {preview}
              </div>
              <div className="pm-split-meta">
                <span
                  className="pm-split-folder-dot"
                  style={{
                    background: ['#5B5BD6', '#FF7A59', '#1FC8A0', '#F5A524', '#8B5CF6', '#2B7FD4'][(Math.max(1, prompt.folder_id ?? 1) - 1) % 6],
                  }}
                />
                <span>{folderNameOf(folders, prompt.folder_id)}</span>
                <span className="pm-mono pm-split-vtag">v{prompt.version_no}</span>
                <span className="pm-split-vars">变量 {extractVariablesLocal(prompt.user_prompt).length}</span>
                <span>{formatListDateTime(prompt.updated_at)}</span>
              </div>
            </div>
          );
        }}
      />
      </div>
    );
  })();

  return (
    <Flex gap={14} align="stretch" className="pm-split" data-testid="pm-view-split">
      <Card
        size="small"
        className="pm-split-list pm-card-surface"
        styles={{ body: { padding: 14 } }}
        /* FR-71：桌面中栏宽度 -8%（三档 clamp 各缩小 8%：实测 366px @1600 → 337px，比值 0.92）。
           FR-90：**移动端必须撑满可用宽度** —— 原来的 clamp 与断点无关，390 宽时 `31.3%` ≈ 112px 会被
           clamp 下限抬到 276px，而可用宽度是 358px（390 − 2×16 内边距）⇒ 右侧白空 82px。
           移动端改 `flex: 1 1 100%`（单栏降级时右栏不渲染，中栏独占整行）。 */
        style={{ flex: isMobile ? '1 1 100%' : '0 0 clamp(292px, 30%, 356px)', minWidth: 0 }}
      >
        <div className="pm-list-card-head">
          <div>
            <div className="pm-list-card-eyebrow">LIBRARY / 提示词库</div>
            <h2 className="pm-list-card-title">
              全部提示词 <span>{data?.total ?? 0} 条</span>
            </h2>
          </div>
          {onCreate !== undefined && (
            <Button
              type="primary"
              icon={<PlusOutlined />}
              onClick={onCreate}
              data-testid="header-new"
              className="pm-card-new-btn"
            >
              新建
            </Button>
          )}
        </div>
        {toolbar !== undefined && <div className="pm-list-card-toolbar">{toolbar}</div>}
        {list}
        {listFooter !== undefined && <div className="pm-split-list-footer">{listFooter}</div>}
      </Card>

      {!isMobile && (
        <Card
          size="small"
          className="pm-split-detail pm-card-surface"
          styles={{ body: { padding: '22px 28px 0' } }}
          style={{ flex: '1 1 auto', minWidth: 0 }}
        >
          {selected === null ? (
            <Flex
              vertical
              align="center"
              justify="center"
              gap={6}
              style={{ padding: '48px 16px', color: token.colorTextTertiary }}
            >
              <InboxOutlined style={{ fontSize: 24, color: token.colorTextQuaternary }} />
              <Typography.Text style={{ fontSize: 13, color: token.colorTextSecondary }}>
                从左侧选一条 prompt
              </Typography.Text>
              <Typography.Text style={{ fontSize: 12, color: token.colorTextTertiary }}>
                右侧会显示它的正文、变量填值与版本历史
              </Typography.Text>
            </Flex>
          ) : (
            <PromptDetailPanel
              key={selected.id}
              prompt={selected}
              busy={busy}
              onCopy={onCopy}
              onExport={onExport}
              onDelete={onDelete}
              onEdit={onEditDetail}
              onAiEdit={onAiEdit}
              onReload={onReload}
              onUnauthorized={onUnauthorized}
              onToggleFavorite={onToggleFavorite}
              folders={folders}
              tags={tags}
              onMetaChange={onMetaChange}
            />
          )}
        </Card>
      )}
    </Flex>
  );
}

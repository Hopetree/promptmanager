import {
  CloseOutlined,
  CompressOutlined,
  CopyOutlined,
  DeleteOutlined,
  DownloadOutlined,
  EditOutlined,
  ExpandOutlined,
  FolderOutlined,
  HistoryOutlined,
  RobotOutlined,
} from '@ant-design/icons';
import { App as AntdApp, Button, Drawer, Flex, Modal, Popconfirm, Segmented, Select, Tag, Tooltip, TreeSelect, Typography, theme } from 'antd';
import { Suspense, useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { buildFolderTree, extractVariablesLocal, formatDateTime, hasVariables } from '../pure';
import type { Folder, Prompt, Tag as PromptTag } from '../types';
import { LazyMarkdownPreview, LazyVersionPanel } from '../lazy';
import { writeClipboard } from '../clipboard';
import FavoriteStar from './FavoriteStar';
import LazyFallback from './LazyFallback';

/** FR-78：详情页内联可改的元信息（folder_id / tags —— 与编辑器同一批字段、同一个 PUT 落库）。 */
export interface PromptMetaPatch {
  folder_id?: number | null;
  tags?: string[];
}

export interface PromptDetailPanelProps {
  prompt: Prompt;
  busy: boolean;
  /** 复制提示词（含变量时由调用方弹填值对话框） */
  onCopy: (prompt: Prompt) => void;
  /** 导出 .md（含变量时由调用方弹填值对话框；无变量直接下载原文） */
  onExport: (prompt: Prompt) => void;
  /** 删除（危险色 + 二次确认；testid 用 pm-detail-delete，**不以 pm-delete- 开头**） */
  onDelete: (prompt: Prompt) => void;
  /** 去编辑（打开编辑器改这一条） */
  onEdit: (prompt: Prompt) => void;
  /** 直接进入针对这条提示词的 AI 修改对话 */
  onAiEdit: (prompt: Prompt) => void;
  /** 回滚后重新取这条 prompt（保持详情打开、内容刷新） */
  onReload: (prompt: Prompt) => void;
  onUnauthorized: () => void;
  /** FR-57：详情栏标题行也能一键收藏 */
  onToggleFavorite: (prompt: Prompt) => void;
  /** FR-78：文件夹下拉的选项（全部文件夹树 + 「未归类」） */
  folders: Folder[];
  /** FR-78：添加标签时可选的已有标签 */
  tags: PromptTag[];
  /** FR-78：改文件夹 / 增删标签 → 由外层落库（PUT /api/prompts/:id）并给反馈 */
  onMetaChange: (prompt: Prompt, patch: PromptMetaPatch) => void;
  /** 移动端隐藏全屏按钮（抽屉本身就是全屏） */
  isMobile?: boolean;
}


/**
 * 详情面内容（FR-41b ② / FR-41e ①②③ / FR-46 / AC-33c、AC-36、AC-46）：
 * - 标题 + **标题下备注行（FR-69）** + **元信息行（FR-78：文件夹下拉可改 + 标签胶囊可增删）**；
 * - 正文区：字段切换（**FR-79：只剩 用户提示词 / 系统提示词 两个页签**）+ **渲染预览 / 源码** 双模式 + 全屏；
 * - 版本历史（含 diff / 回滚）同屏；**FR-80：不再渲染变量区块**（能力保留在编辑器与 VarsDialog）；
 * - **底部固定操作条**（`pm-detail-actions`）：复制提示词（主按钮）· 版本历史 · 删除（危险色 + 二次确认）。
 *
 * **同一个组件**既被 `PromptDetail`（桌面模态 / 移动抽屉）包一层使用，也被分栏视图直接放进右栏
 * （FR-46 / D-22：右栏原样复用详情面）。
 */
export function PromptDetailPanel({
  prompt,
  busy,
  onCopy,
  onExport,
  onDelete,
  onEdit,
  onAiEdit,
  onReload,
  onUnauthorized,
  onToggleFavorite,
  folders,
  tags,
  onMetaChange,
  isMobile = false,
}: PromptDetailPanelProps) {
  const { token } = theme.useToken();
  const { message } = AntdApp.useApp();
  const [sourceMode, setSourceMode] = useState(false);
  const [fullscreen, setFullscreen] = useState(false);
  const [openDiffRequested, setOpenDiffRequested] = useState(false);

  // 全屏预览时锁住页面滚动，并支持 Esc 退出；退出/卸载时恢复
  useEffect(() => {
    if (!fullscreen) return;
    const previous = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    const onKeyDown = (event: KeyboardEvent): void => {
      if (event.key === 'Escape') {
        event.preventDefault();
        event.stopPropagation();
        setFullscreen(false);
      }
    };
    window.addEventListener('keydown', onKeyDown, true);
    return () => {
      document.body.style.overflow = previous;
      window.removeEventListener('keydown', onKeyDown, true);
    };
  }, [fullscreen]);

  const fieldText = prompt.user_prompt;

  /** FR-165: copy raw template source locally (zero network, variables kept verbatim). */
  const copySource = async (): Promise<void> => {
    const ok = await writeClipboard(fieldText);
    if (ok) message.success('已复制源码');
    else message.warning('浏览器拒绝了剪贴板访问，请手动选中复制');
  };

  /** FR-78：文件夹下拉的选项 —— 「未归类」(value 0) + 全部文件夹树（同编辑器用的 buildFolderTree）。 */
  const folderTreeData = [{ value: 0, title: '未归类', key: 0, children: [] }, ...buildFolderTree(folders)];

  const folderName =
    prompt.folder_id === null ? '未归类' : (folders.find((folder) => folder.id === prompt.folder_id)?.name ?? '未归类');
  const variableCount = extractVariablesLocal(prompt.user_prompt).length;

  if (fullscreen) {
    // 全屏仅做只读预览：标题 + 渲染后的正文，不渲染任何操作/元信息/版本模块
    return createPortal(
      <div
        className="pm-preview-fullscreen"
        data-testid="pm-preview-fullscreen"
        role="dialog"
        aria-modal="true"
        aria-label="全屏预览"
      >
        <button
          type="button"
          className="pm-preview-close"
          onClick={() => setFullscreen(false)}
          aria-label="退出全屏"
          title="退出全屏（Esc）"
          data-testid="pm-detail-fullscreen"
        >
          <CloseOutlined />
        </button>
        <div className="pm-preview-sheet">
          <Typography.Title level={1} className="pm-preview-title">
            {prompt.title === '' ? '(无标题)' : prompt.title}
          </Typography.Title>
          <div className="pm-preview-content">
            <Suspense fallback={<LazyFallback label="正在加载预览…" />}>
              <LazyMarkdownPreview fields={[{ key: 'user_prompt', label: '用户提示词', text: fieldText }]} />
            </Suspense>
          </div>
        </div>
      </div>,
      document.body,
    );
  }

  const panel = (
    <Flex
      vertical
      gap={14}
      data-testid="pm-detail"
      className="pm-detail-panel"
    >
      <div className="pm-detail-scroll">
      <div className="pm-detail-topline">
        <div className="pm-detail-crumb">
          提示词库 <span>/</span> <b>{folderName}</b>
        </div>
        <span className="pm-detail-version-pill pm-mono">
          v{prompt.version_no} · 更新于 {formatDateTime(prompt.updated_at)}
        </span>
      </div>

      <div data-testid="pm-detail-head" className="pm-detail-head">
        <div className="pm-detail-title-row">
          <Typography.Title level={4} data-testid="pm-detail-title" className="pm-detail-title" style={{ margin: 0 }}>
            {prompt.title === '' ? '(无标题)' : prompt.title}
          </Typography.Title>
          <div className="pm-detail-extra-actions">
            <FavoriteStar prompt={prompt} testid={`pm-fav-detail-${String(prompt.id)}`} onToggle={onToggleFavorite} />
            <Tooltip title="版本对比">
              <Button
                type="text"
                size="small"
                className="pm-detail-icon-btn"
                icon={<HistoryOutlined />}
                aria-label="版本对比"
                data-testid="pm-detail-version-jump"
                onClick={() => setOpenDiffRequested(true)}
              />
            </Tooltip>
          </div>
        </div>

        {prompt.notes.trim() !== '' && (
          <Typography.Paragraph
            data-testid="pm-detail-notes"
            title={prompt.notes}
            className="pm-detail-notes"
            style={{ color: token.colorTextSecondary }}
          >
            {prompt.notes}
          </Typography.Paragraph>
        )}
      </div>

      <Flex
        data-testid="pm-detail-meta"
        className="pm-detail-meta"
        align="center"
        gap={6}
        wrap
        style={{ fontSize: 12, color: token.colorTextSecondary, minWidth: 0 }}
      >
        <span className="pm-detail-folder-wrap">
          <TreeSelect
            data-testid="pm-detail-folder"
            aria-label="文件夹"
            size="small"
            variant="borderless"
            prefix={<FolderOutlined />}
            value={prompt.folder_id ?? 0}
            onChange={(value) => onMetaChange(prompt, { folder_id: Number(value) === 0 ? null : Number(value) })}
            treeData={folderTreeData}
            treeDefaultExpandAll
            showSearch
            treeNodeFilterProp="title"
            popupMatchSelectWidth={220}
            className="pm-detail-folder-select"
          />
        </span>
        <Flex align="center" gap={5} wrap style={{ minWidth: 0, flex: '1 1 auto' }}>
          {prompt.tags.map((tag) => (
            <Tag
              key={tag}
              data-testid="pm-detail-tag"
              className="pm-tag-chip pm-detail-tag"
              closable
              closeIcon={<CloseOutlined data-testid="pm-detail-tag-remove" />}
              onClose={(event) => {
                event.preventDefault();
                onMetaChange(prompt, { tags: prompt.tags.filter((item) => item !== tag) });
              }}
            >
              #{tag}
            </Tag>
          ))}
          <Select
            data-testid="pm-detail-tag-add"
            aria-label="添加标签"
            size="small"
            variant="borderless"
            mode="tags"
            value={[]}
            placeholder="+ 添加标签"
            suffixIcon={null}
            className="pm-detail-tag-add"
            style={{ minWidth: 92, flex: '0 0 auto' }}
            options={tags.map((tag) => ({ value: tag.name, label: `#${tag.name}` }))}
            onChange={(values: string[]) => {
              const next = [...prompt.tags];
              for (const value of values) if (!next.includes(value)) next.push(value);
              if (next.length !== prompt.tags.length) onMetaChange(prompt, { tags: next });
            }}
          />
        </Flex>
      </Flex>

      <div>
        <Flex data-testid="pm-detail-fields" className="pm-detail-toolbar" align="center" gap={8} wrap>
          <Segmented
            size="small"
            value={sourceMode ? 'source' : 'render'}
            onChange={(value) => setSourceMode(value === 'source')}
            options={[
              { value: 'render', label: '预览' },
              { value: 'source', label: '源码' },
            ]}
          />
          {!isMobile && (
            <Button
              size="small"
              type="text"
              icon={fullscreen ? <CompressOutlined /> : <ExpandOutlined />}
              onClick={() => setFullscreen((value) => !value)}
              data-testid="pm-detail-fullscreen"
            >
              {fullscreen ? '退出全屏' : '全屏展开'}
            </Button>
          )}
          <Button
            size="small"
            type="text"
            icon={<CopyOutlined />}
            onClick={() => void copySource()}
            data-testid="pm-detail-copy-source"
          >
            复制源码
          </Button>
          <span className="pm-detail-var-count">
            {variableCount} 个变量 · {prompt.user_prompt.length} 字
          </span>
        </Flex>

        <div data-testid="pm-detail-body" className="pm-detail-body-surface">
          {sourceMode ? (
            <pre
              className="pm-mono pm-detail-source-pre"
              data-testid="pm-detail-text"
              style={{
                margin: 0,
                maxHeight: fullscreen ? '52vh' : 280,
                overflow: 'auto',
                whiteSpace: 'pre-wrap',
                wordBreak: 'break-word',
              }}
            >
              {fieldText === '' ? '（这个字段是空的）' : fieldText}
            </pre>
          ) : (
            <Suspense fallback={<LazyFallback label="正在加载预览…" />}>
              <LazyMarkdownPreview fields={[{ key: 'user_prompt', label: '用户提示词', text: fieldText }]} />
            </Suspense>
          )}
        </div>
      </div>

      <div className="pm-detail-versions">
        <div className="pm-versions-head">
          <h4>版本历史</h4>
          <span>保留最近 10 个版本</span>
        </div>
        <Suspense fallback={<LazyFallback label="正在加载版本…" />}>
          <LazyVersionPanel
            promptId={prompt.id}
            refreshKey={prompt.version_no}
            onRollbackDone={() => onReload(prompt)}
            onUnauthorized={onUnauthorized}
            openDiffRequested={openDiffRequested}
            onOpenDiffHandled={() => setOpenDiffRequested(false)}
          />
        </Suspense>
      </div>
      </div>

      <Flex data-testid="pm-detail-actions" className="pm-detail-actions" align="center" gap={8} wrap>
        <Button
          type="primary"
          icon={<CopyOutlined />}
          loading={busy}
          onClick={() => onCopy(prompt)}
          data-testid="pm-detail-copy"
        >
          复制提示词
        </Button>
        <Button icon={<RobotOutlined />} onClick={() => onAiEdit(prompt)} data-testid="pm-detail-ai" className="pm-btn-outline">
          AI 修改
        </Button>
        <Button icon={<EditOutlined />} onClick={() => onEdit(prompt)} data-testid="pm-detail-edit" className="pm-btn-outline">
          去编辑
        </Button>
        <span className="pm-actions-spacer" />
        <Tooltip
          title={
            hasVariables(prompt.user_prompt)
              ? '含变量：先填写变量再导出渲染后的 .md；弹窗内也可导出原始模板'
              : '导出为 Markdown 文件（正文原文）'
          }
        >
          <Button type="text" icon={<DownloadOutlined />} onClick={() => onExport(prompt)} data-testid="pm-detail-export">
            {hasVariables(prompt.user_prompt) ? '填值 / 导出 .md' : '导出 .md'}
          </Button>
        </Tooltip>
        <Popconfirm
          title="删除这条 prompt？"
          description="删除后版本历史一并移除，不可恢复。"
          okText="删除"
          cancelText="取消"
          onConfirm={() => onDelete(prompt)}
        >
          <Button type="text" danger icon={<DeleteOutlined />} data-testid="pm-detail-delete">
            删除
          </Button>
        </Popconfirm>
      </Flex>
    </Flex>
  );

  return panel;
}

interface PromptDetailProps extends Omit<PromptDetailPanelProps, 'prompt' | 'isMobile'> {
  /** 要展示的条目；null = 关闭 */
  prompt: Prompt | null;
  isMobile: boolean;
  onClose: () => void;
}

/**
 * 详情弹层（桌面 = 模态，移动 = 全屏抽屉，FR-41d）。
 * 内容全部来自 `PromptDetailPanel`，与分栏视图的右栏是**同一个组件**（D-22）。
 */
export default function PromptDetail({
  prompt,
  isMobile,
  busy,
  onClose,
  onCopy,
  onExport,
  onDelete,
  onEdit,
  onAiEdit,
  onReload,
  onUnauthorized,
  onToggleFavorite,
  folders,
  tags,
  onMetaChange,
}: PromptDetailProps) {
  if (prompt === null) return null;

  const panel = (
    <PromptDetailPanel
      key={prompt.id}
      prompt={prompt}
      busy={busy}
      isMobile={isMobile}
      onCopy={onCopy}
      onExport={onExport}
      onDelete={onDelete}
      onEdit={onEdit}
      onAiEdit={onAiEdit}
      onReload={onReload}
      onUnauthorized={onUnauthorized}
      onToggleFavorite={onToggleFavorite}
      folders={folders}
      tags={tags}
      onMetaChange={onMetaChange}
    />
  );

  if (isMobile) {
    return (
      <Drawer
        open
        placement="right"
        width="100%"
        onClose={onClose}
        title="详情"
        styles={{ body: { padding: 12, overflow: 'hidden', display: 'flex', flexDirection: 'column' } }}
      >
        {panel}
      </Drawer>
    );
  }

  return (
    <Modal
      open
      onCancel={onClose}
      footer={null}
      width={920}
      styles={{
        body: {
          padding: '18px 24px 16px',
          maxHeight: '72vh',
          overflow: 'hidden',
          display: 'flex',
          flexDirection: 'column',
        },
      }}
      title={`${prompt.title === '' ? '(无标题)' : prompt.title} · 详情`}
    >
      {panel}
    </Modal>
  );
}

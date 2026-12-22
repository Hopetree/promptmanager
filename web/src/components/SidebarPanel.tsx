import { Flex } from 'antd';
import { InboxOutlined, StarFilled } from '@ant-design/icons';
import { useEffect, useState } from 'react';
import { api } from '../api';
import type { Folder, Tag as PromptTag } from '../types';
import FolderPanel from './FolderPanel';
import TagPanel from './TagPanel';

interface SidebarPanelProps {
  folders: Folder[];
  /** 每个文件夹自身的条目数（含子文件夹的合计在 FolderPanel 内求和） */
  folderCounts: Record<number, number>;
  tags: PromptTag[];
  selectedFolderId: number | null;
  selectedTag: string | null;
  onSelectFolder: (id: number | null) => void;
  onSelectTag: (name: string | null) => void;
  onChanged: () => void;
  onUnauthorized: () => void;
  /** FR-70：同一父级下的文件夹拖拽重排 */
  onReorderFolders: (parentId: number | null, ids: number[]) => void;
  favoriteOnly?: boolean;
  favoriteCount?: number;
  onToggleFavorite?: () => void;
}

/**
 * 左侧栏（Lumen）：工作区简介 + 我的收藏入口 + 文件夹 + 标签胶囊云 + 底部状态与快捷键。
 * 文件夹 = 筛选 + 就地增删改；标签 = 胶囊云筛选；侧栏锚点仍是 `pm-sidebar`。
 */
export default function SidebarPanel({
  folders,
  folderCounts,
  tags,
  selectedFolderId,
  selectedTag,
  onSelectFolder,
  onSelectTag,
  onChanged,
  onUnauthorized,
  onReorderFolders,
  favoriteOnly = false,
  favoriteCount = 0,
  onToggleFavorite,
}: SidebarPanelProps) {
  const [version, setVersion] = useState<string | null>(null);

  useEffect(() => {
    let alive = true;
    void api
      .healthz()
      .then((result) => {
        if (alive && result.version !== '') setVersion(result.version);
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, []);

  return (
    <Flex data-testid="pm-sidebar" vertical gap={12}>
      <div className="pm-sidebar-intro">
        <div className="pm-sidebar-intro-icon">
          <InboxOutlined />
        </div>
        <div>
          <div className="pm-sidebar-intro-title">我的提示词库</div>
          <div className="pm-sidebar-intro-sub">{folders.length} 个文件夹</div>
        </div>
      </div>
      {onToggleFavorite !== undefined && (
        <button
          type="button"
          className={`pm-side-fav ${favoriteOnly ? 'is-active' : ''}`}
          onClick={onToggleFavorite}
          aria-pressed={favoriteOnly}
        >
          <StarFilled />
          <span>我的收藏</span>
          <span className="pm-side-fav-count">{favoriteCount}</span>
        </button>
      )}
      <FolderPanel
        folders={folders}
        counts={folderCounts}
        selected={selectedFolderId}
        onSelect={onSelectFolder}
        onChanged={onChanged}
        onUnauthorized={onUnauthorized}
        onReorder={onReorderFolders}
      />
      <TagPanel tags={tags} selected={selectedTag} onSelect={onSelectTag} />
      <div className="pm-sidebar-foot">
        <span className="pm-online pm-version" title="当前版本">
          版本 {version === null ? '…' : `v${version}`}
        </span>
        <div className="pm-sidebar-shortcut">
          快捷键：<kbd>/</kbd> 搜索 · <kbd>↑↓</kbd> 切换 · <kbd>↵</kbd> 复制
        </div>
      </div>
    </Flex>
  );
}

import { App as AntdApp, Button, Card, Drawer, Flex, Grid, Input, Layout, List, Typography, theme } from 'antd';
import { ArrowLeftOutlined, SearchOutlined, StarFilled, StarOutlined } from '@ant-design/icons';
import type { CSSProperties } from 'react';
import { Suspense, useCallback, useEffect, useMemo, useState } from 'react';
import { api, ApiError, describeError } from '../api';
import { defaultViewMode, formatListDateTime, orderPrompts } from '../pure';
import type { Folder, Prompt, PromptListFilters, PromptListResponse, Tag } from '../types';
import type { ThemeMode } from '../theme-mode';
import { LazyChatPanel, LazyPromptEditor, LazyVarsDialog } from '../lazy';
import AppHeader from './AppHeader';
import LazyFallback from './LazyFallback';
import PromptDetail, { type PromptMetaPatch } from './PromptDetail';
import SidebarPanel from './SidebarPanel';
import UseView, { type UseSort, type UseViewMode } from './UseView';
import { usePromptCopy } from '../use-copy';
import { useLatestRequests } from '../use-latest-requests';
import { useUnsavedGuard } from '../use-unsaved-guard';
import UnsavedDialog from './UnsavedDialog';

interface WorkspaceProps {
  themeMode: ThemeMode;
  onCycleTheme: () => void;
  onSignedOut: () => void;
  /** 打开独立管理后台（`/admin`） */
  onOpenAdmin: () => void;
  username?: string;
}

const PAGE_SIZE = 20;

/** 新建时的**内存草稿**（FR-45）：`id=0` 表示还没入库；点「保存」才 POST 创建。 */
const EMPTY_DRAFT: Prompt = {
  id: 0,
  title: '',
  user_prompt: '',
  notes: '',
  folder_id: null,
  tags: [],
  favorite: false,
  remember_variables: true,
  created_at: '',
  updated_at: '',
  version_no: 0,
};

/** 本地偏好（视图/排序/收藏置顶都记住；不新增接口）。v17（FR-43）起界面只有一套，没有模式开关。 */
function readPref<T extends string>(key: string, fallback: T, allowed: readonly T[]): T {
  try {
    const raw = window.localStorage.getItem(key);
    return raw !== null && (allowed as readonly string[]).includes(raw) ? (raw as T) : fallback;
  } catch {
    return fallback;
  }
}
function readBoolPref(key: string, fallback: boolean): boolean {
  try {
    const raw = window.localStorage.getItem(key);
    return raw === null ? fallback : raw === '1';
  } catch {
    return fallback;
  }
}
function writePref(key: string, value: string): void {
  try {
    window.localStorage.setItem(key, value);
  } catch {
    /* 隐私模式下写不进就算了 */
  }
}

/**
 * 工作区（FR-43 / D-21 / FR-46 / FR-48）：**只有一个主界面**——使用优先的三档视图（分栏 / 表格 / 卡片）。
 * 管理动作（编辑 / 删除）落在表格行内与分栏右栏的详情面里（D-22），编辑页自身也有删除；
 * 管理类内容在独立管理后台（`/admin`），主工作区只保留使用相关操作。
 * 编辑器为三栏常驻（左列表 / 中表单 / 右预览·变量·版本，FR-56 顺序）。
 */
export default function Workspace({ themeMode, onCycleTheme, onSignedOut, onOpenAdmin, username }: WorkspaceProps) {
  const { message } = AntdApp.useApp();
  const { token } = theme.useToken();
  const screens = Grid.useBreakpoint();
  const isMobile = screens.md === undefined ? window.innerWidth < 768 : !screens.md;
  // 768–1200px：保留「中栏 + 右栏」，左栏收成抽屉（FR-46）；≥1200 三栏同屏
  const isNarrow = !isMobile && (screens.xl === undefined ? window.innerWidth < 1200 : !screens.xl);
  const req = useLatestRequests();
  const {
    asking: discardOpen,
    reportDirty,
    requestLeave,
    keepEditing,
    discardChanges,
    reset: resetGuard,
  } = useUnsavedGuard();

  const [view, setView] = useState<'list' | 'editor'>('list');
  const [useSort, setUseSort] = useState<UseSort>(() =>
    // FR-70：'custom'（自定义排序）也必须能被记住 —— 否则刷新后会回退成 updated、拖拽结果看起来丢失
    readPref<UseSort>('pm-use-sort', 'updated', ['updated', 'title', 'custom']),
  );
  // v19（FR-46）：默认 = 分栏；档位 split/table/card（旧值 `list` 自然回退到 split）。
  // FR-92 ② / D-34 ②：**移动端首次进入默认卡片**（桌面仍分栏）；已有本地偏好一律不覆盖（readPref 先读存储）。
  const [viewMode, setViewMode] = useState<UseViewMode>(() =>
    readPref<UseViewMode>('pm-view-mode', defaultViewMode(isMobile), ['split', 'table', 'card']),
  );
  const [pinFavorites, setPinFavorites] = useState(() => readBoolPref('pm-pin-favorites', true));
  const [activeIndex, setActiveIndex] = useState(0);
  const [filters, setFilters] = useState<PromptListFilters>({
    q: '',
    folderId: null,
    tag: null,
    favorite: false,
    sort: readPref<PromptListFilters['sort']>('pm-use-sort', 'updated', ['updated', 'custom']),
    page: 1,
    pageSize: PAGE_SIZE,
  });
  const [data, setData] = useState<PromptListResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [listError, setListError] = useState<string | null>(null);
  const [folders, setFolders] = useState<Folder[]>([]);
  const [tags, setTags] = useState<Tag[]>([]);
  const [folderCounts, setFolderCounts] = useState<Record<number, number>>({});
  const [refreshKey, setRefreshKey] = useState(0);

  const [editing, setEditing] = useState<Prompt | null>(null);
  /** true = 编辑器里是**未保存草稿**（FR-45） */
  const [isNew, setIsNew] = useState(false);
  /** 进入编辑态的来源（FR-55：详情 → 返回详情；列表 / 新建 → 返回列表） */
  const [editorOrigin, setEditorOrigin] = useState<'detail' | 'list' | 'new'>('list');
  /** 分栏视图右栏当前选中（FR-46；桌面端内联显示） */
  const [selected, setSelected] = useState<Prompt | null>(null);
  /** 详情弹层（卡片/表格双击、移动端点条目） */
  const [detail, setDetail] = useState<Prompt | null>(null);
  const [editorOpen, setEditorOpen] = useState(false);
  /** FR-62：编辑器全屏（状态放在这里，Esc 与外壳隐藏才能统一处理） */
  const [siderOpen, setSiderOpen] = useState(false);
  /** AI 助手对话抽屉：aiPrompt 非空 = 针对该提示词的修改对话 */
  const [aiOpen, setAiOpen] = useState(false);
  const [aiPrompt, setAiPrompt] = useState<Prompt | null>(null);

  const openAIGeneral = useCallback((): void => {
    setAiPrompt(null);
    setAiOpen(true);
  }, []);

  const openAIForPrompt = useCallback((prompt: Prompt): void => {
    setAiPrompt(prompt);
    setAiOpen(true);
  }, []);

  const handleUnauthorized = useCallback((): void => {
    message.warning('会话已失效，请重新登录');
    onSignedOut();
  }, [message, onSignedOut]);

  const copier = usePromptCopy(handleUnauthorized);

  const notify = useCallback(
    (error: unknown): void => {
      if (error instanceof ApiError && error.status === 401) {
        handleUnauthorized();
        return;
      }
      message.error(describeError(error));
    },
    [handleUnauthorized, message],
  );

  const loadList = useCallback(async (): Promise<void> => {
    const seq = req.begin('list');
    setLoading(true);
    try {
      const result = await api.listPrompts({
        q: filters.q,
        folderId: filters.folderId,
        tag: filters.tag ?? undefined,
        favorite: filters.favorite ? true : undefined,
        sort: filters.sort,
        limit: filters.pageSize,
        offset: (filters.page - 1) * filters.pageSize,
        includeFolderCounts: true,
      });
      if (!req.isLatest('list', seq)) return;
      setData(result);
      const freshById = new Map(result.items.map((item) => [item.id, item]));
      setSelected((prev) => (prev === null ? prev : freshById.get(prev.id) ?? prev));
      setDetail((prev) => (prev === null ? prev : freshById.get(prev.id) ?? prev));
      if (result.folder_counts != null) {
        setFolderCounts(
          Object.fromEntries(Object.entries(result.folder_counts).map(([id, n]) => [Number(id), n])),
        );
      }
      setListError(null);
    } catch (error) {
      if (!req.isLatest('list', seq)) return;
      if (error instanceof ApiError && error.status === 401) {
        handleUnauthorized();
        return;
      }
      setListError(describeError(error));
    } finally {
      if (req.isLatest('list', seq)) setLoading(false);
    }
  }, [filters, handleUnauthorized, req]);

  const loadFolders = useCallback(async (): Promise<void> => {
    try {
      setFolders((await api.folders()).items);
    } catch (error) {
      notify(error);
    }
  }, [notify]);

  const loadTags = useCallback(async (): Promise<void> => {
    try {
      setTags((await api.tags()).items);
    } catch (error) {
      notify(error);
    }
  }, [notify]);

  useEffect(() => {
    void loadList();
  }, [loadList, refreshKey]);

  useEffect(() => {
    void loadFolders();
    void loadTags();
  }, [loadFolders, loadTags, refreshKey]);

  useEffect(() => {
    if (filters.folderId !== null && folders.length > 0 && !folders.some((folder) => folder.id === filters.folderId)) {
      setFilters((prev) => ({ ...prev, folderId: null, page: 1 }));
    }
    if (filters.tag !== null && tags.length > 0 && !tags.some((tag) => tag.name === filters.tag)) {
      setFilters((prev) => ({ ...prev, tag: null, page: 1 }));
    }
  }, [folders, tags, filters.folderId, filters.tag]);

  const applyFilters = useCallback((patch: Partial<PromptListFilters>): void => {
    setFilters((prev) => ({ ...prev, ...patch, page: patch.page ?? 1 }));
  }, []);

  const refresh = useCallback((): void => {
    setRefreshKey((key) => key + 1);
  }, []);

  /** AI 工具修改了库内资源：刷新列表/筛选，并同步当前打开的详情与分栏右栏。 */
  const handleAiDataChanged = useCallback((): void => {
    refresh();
    const reload = (channel: string, current: Prompt | null, apply: (next: Prompt | null) => void): void => {
      if (current === null || current.id < 1) return;
      const seq = req.begin(channel);
      void (async () => {
        try {
          const fresh = await api.getPrompt(current.id);
          if (req.isLatest(channel, seq)) apply(fresh);
        } catch (error) {
          if (!req.isLatest(channel, seq)) return;
          if (error instanceof ApiError && error.status === 404) apply(null);
        }
      })();
    };
    reload('ai-selected', selected, setSelected);
    reload('ai-detail', detail, setDetail);
  }, [detail, refresh, req, selected]);

  useEffect(() => writePref('pm-use-sort', useSort), [useSort]);
  useEffect(() => writePref('pm-view-mode', viewMode), [viewMode]);
  useEffect(() => writePref('pm-pin-favorites', pinFavorites ? '1' : '0'), [pinFavorites]);

  /**
   * FR-70 / D-28：拖拽排序落库（FR-74 ②：**乐观更新** —— 本地立即生效、后端静默提交、失败回滚）。
   * - 顺序 = `ids`（当前视图的完整新顺序）→ `PATCH /api/prompts/order`；
   * - 先本地重排 `data.items`（**不重新请求** ⇒ 无 loading 骨架、无整表重绘闪烁），再后台 PATCH；
   *   失败 → 回滚到拖动前的数据 + 提示（绝不静默）；
   * - 若当前不是「自定义」档 → 切档并给**一次**轻提示（BRIEF 允许的"已切换为自定义排序"）；
   * - 同时关掉「收藏置顶」：拖拽是显式指定顺序，否则刷新后收藏会重新置顶、看起来"没生效"。
   */
  const reorderPrompts = useCallback(
    async (ids: number[]): Promise<void> => {
      const snapshot = data;
      const byId = new Map((snapshot?.items ?? []).map((prompt) => [prompt.id, prompt]));
      const reordered = ids.map((id) => byId.get(id)).filter((prompt): prompt is Prompt => prompt !== undefined);
      // 乐观更新：当前页所有条目都在 ids 里时才本地重排（否则顺序不完整，交给服务端回包）
      if (snapshot !== null && reordered.length === ids.length && reordered.length === snapshot.items.length) {
        setData({ ...snapshot, items: reordered });
      }
      if (pinFavorites) setPinFavorites(false);
      if (useSort !== 'custom') {
        setUseSort('custom');
        applyFilters({ sort: 'custom' });
        message.info('已切换为自定义排序');
      }
      try {
        await api.reorderPrompts(ids);
      } catch (error) {
        if (snapshot !== null) setData(snapshot); // 回滚
        notify(error);
      }
    },
    [applyFilters, data, message, notify, pinFavorites, useSort],
  );

  /** FR-70：同一父级下的文件夹重排（跨父级由服务端拒成 400）。 */
  const reorderFolders = useCallback(
    async (parentId: number | null, ids: number[]): Promise<void> => {
      try {
        await api.reorderFolders(parentId, ids);
        setFolders((await api.folders()).items);
      } catch (error) {
        notify(error);
      }
    },
    [notify],
  );

  const changeSort = useCallback(
    (next: UseSort): void => {
      setUseSort(next);
      // 接口只支持 updated / recent_used；`title` 是"当前页内"的客户端排序
      applyFilters({ sort: next === 'title' ? 'updated' : next });
    },
    [applyFilters],
  );

  const focusSearch = useCallback((): void => {
    const element = document.querySelector<HTMLElement>(
      '[data-testid="pm-search-input"] input, [data-testid="pm-search-input"]',
    );
    element?.focus();
  }, []);

  /** FR-62：顶栏实际高度（编辑器浮层从这里往下铺；不写死 64px，跟随窗口/字号变化） */
  const [headerHeight, setHeaderHeight] = useState(64);
  useEffect(() => {
    const header = document.querySelector<HTMLElement>('.pm-shell-header');
    if (header === null) return undefined;
    const update = (): void => {
      const rect = header.getBoundingClientRect();
      setHeaderHeight(Math.max(56, Math.round(rect.bottom)));
    };
    update();
    const observer = new ResizeObserver(update);
    observer.observe(header);
    return () => observer.disconnect();
  }, []);

  const closeEditor = useCallback((): void => {
    // 草稿直接丢弃：**不碰服务端**（FR-45）
    setIsNew(false);
    setEditing(null);
    setEditorOpen(false);
    resetGuard();
    setView('list');
  }, [resetGuard]);

  const openEditor = useCallback(
    async (id: number, origin: 'detail' | 'list' = 'list'): Promise<void> => {
      const seq = req.begin('editor');
      try {
        // 走 GET /api/prompts/:id：拿到最新内容
        const prompt = await api.getPrompt(id);
        if (!req.isLatest('editor', seq)) return;
        setEditing(prompt);
        setIsNew(false);
        setEditorOrigin(origin);
        if (isMobile) setEditorOpen(true);
        else setView('editor');
      } catch (error) {
        if (!req.isLatest('editor', seq)) return;
        if (error instanceof ApiError && error.status === 404) {
          message.warning('这条提示词已不存在，已刷新列表');
          refresh();
          return;
        }
        notify(error);
      }
    },
    [isMobile, message, notify, refresh, req],
  );

  /** FR-55：从编辑器回到"详情"（分栏右栏 / 详情弹层），而不是回列表。 */
  const backToDetail = useCallback((): void => {
    const target = editing;
    setEditorOpen(false);
    resetGuard();
    setView('list');
    if (target === null || target.id === 0) return;
    if (isMobile) setDetail(target);
    else setSelected(target);
  }, [editing, isMobile, resetGuard]);

  const openDetail = useCallback(
    async (prompt: Prompt): Promise<void> => {
      const seq = req.begin('detail');
      try {
        const fresh = await api.getPrompt(prompt.id);
        if (!req.isLatest('detail', seq)) return;
        if (!isMobile && viewMode === 'split') setSelected(fresh);
        else setDetail(fresh);
      } catch (error) {
        if (!req.isLatest('detail', seq)) return;
        if (error instanceof ApiError && error.status === 404) {
          message.warning('这条提示词已不存在，已刷新列表');
          refresh();
          return;
        }
        notify(error);
      }
    },
    [isMobile, message, notify, refresh, req, viewMode],
  );

  /** FR-51：点 logo = 回主页 —— 视图回分栏、清搜索与全部筛选、取消选中、回到列表顶部。 */
  const goHome = useCallback((): void => {
    setViewMode('split');
    setFilters({ q: '', folderId: null, tag: null, favorite: false, sort: 'updated', page: 1, pageSize: PAGE_SIZE });
    setSelected(null);
    setDetail(null);
    setIsNew(false);
    setEditing(null);
    setEditorOpen(false);
    resetGuard();
    setView('list');
    window.scrollTo({ top: 0, behavior: 'auto' });
    document.querySelector<HTMLElement>('.pm-split-list')?.scrollTo({ top: 0 });
  }, [resetGuard]);

  /** 把服务端回包同步到列表与所有打开的视图（单一数据源派生）。 */
  const applyPromptUpdate = useCallback((updated: Prompt): void => {
    setData((prev) =>
      prev === null
        ? prev
        : { ...prev, items: prev.items.map((item) => (item.id === updated.id ? updated : item)) },
    );
    const merge = (prev: Prompt | null): Prompt | null =>
      prev !== null && prev.id === updated.id ? updated : prev;
    setSelected(merge);
    setDetail(merge);
    setEditing(merge);
  }, []);

  /** FR-57：一键收藏 / 取消收藏（FR-129：只改元数据，不生成新版本、不动 updated_at）。 */
  const toggleFavorite = useCallback(
    async (prompt: Prompt): Promise<void> => {
      const next = !prompt.favorite;
      try {
        const updated = await api.updatePrompt(prompt.id, { favorite: next });
        message.success(next ? '已收藏' : '已取消收藏');
        applyPromptUpdate(updated);
      } catch (error) {
        notify(error);
      }
    },
    [applyPromptUpdate, message, notify],
  );

  /** FR-127：填值弹窗里的「记住变量值」开关 → 写服务端字段并同步本地视图。 */
  const setRememberVariables = useCallback(
    async (prompt: Prompt, remember: boolean): Promise<void> => {
      try {
        const updated = await api.updatePrompt(prompt.id, { remember_variables: remember });
        applyPromptUpdate(updated);
      } catch (error) {
        notify(error);
      }
    },
    [applyPromptUpdate, notify],
  );

  /**
   * FR-78：详情页内联改「文件夹 / 标签」—— 复用既有 `PUT /api/prompts/:id`（与编辑器**同源**），
   * 成功后同步所有本地视图（列表 / 分栏右栏 / 详情弹层 / 编辑器）并刷新侧栏计数。
   */
  const patchPromptMeta = useCallback(
    async (prompt: Prompt, patch: PromptMetaPatch): Promise<void> => {
      try {
        const updated = await api.updatePrompt(prompt.id, patch);
        message.success(patch.folder_id !== undefined ? '已更新文件夹' : '已更新标签');
        applyPromptUpdate(updated);
        refresh();
      } catch (error) {
        notify(error);
      }
    },
    [applyPromptUpdate, message, notify, refresh],
  );

  /**
   * FR-77：表格批量动作（**一次操作只发 1 个请求** → `POST /api/prompts/bulk`，服务端整批一个事务）。
   * 返回是否成功，供 UseView 决定是否清空选中（失败保留选中以便重试）。
   */
  const bulkAction = useCallback(
    async (action: 'favorite' | 'move' | 'delete', ids: number[], folderId?: number | null): Promise<boolean> => {
      try {
        const result = await api.bulkPrompts(action, ids, folderId);
        const label =
          action === 'favorite'
            ? `已收藏 ${String(result.affected)} 条`
            : action === 'move'
              ? `已移动 ${String(result.affected)} 条`
              : `已删除 ${String(result.affected)} 条`;
        message.success(label);
        if (action === 'delete') {
          // 被删条目若正被详情 / 编辑器持有，清掉，避免继续指向已不存在的记录
          if (editing !== null && ids.includes(editing.id)) closeEditor();
          const drop = (prev: Prompt | null): Prompt | null => (prev !== null && ids.includes(prev.id) ? null : prev);
          setSelected(drop);
          setDetail(drop);
        }
        refresh();
        return true;
      } catch (error) {
        notify(error);
        return false;
      }
    },
    [closeEditor, editing, message, notify, refresh],
  );

  /** 分栏中栏的展示顺序（与 UseView 共用 orderPrompts，保证"第一条"一致）。 */
  const orderedItems = useMemo(
    () => orderPrompts(data?.items ?? [], useSort, pinFavorites),
    [data, useSort, pinFavorites],
  );

  /** 分栏默认选中第一条（不额外发请求 → 不记取用；用户点选才走 openDetail 记取用）。 */
  useEffect(() => {
    if (isMobile || viewMode !== 'split') return;
    if (orderedItems.length === 0) {
      setSelected(null);
      return;
    }
    if (selected === null || !orderedItems.some((prompt) => prompt.id === selected.id)) {
      setSelected(orderedItems[0] ?? null);
    }
  }, [isMobile, orderedItems, selected, viewMode]);

  /**
   * `＋新建`：只把**内存草稿**放进编辑器（FR-45）。
   * ⚠️ 这里**不得**调用 `api.createPrompt`——未点「保存」不能有任何服务端记录。
   */
  const createPrompt = useCallback((): void => {
    setEditing({ ...EMPTY_DRAFT });
    setIsNew(true);
    setEditorOrigin('new');
    if (isMobile) setEditorOpen(true);
    else setView('editor');
  }, [isMobile]);

  const removePrompt = useCallback(
    async (prompt: Prompt): Promise<void> => {
      const clearReferences = (): void => {
        if (editing?.id === prompt.id) closeEditor();
        setSelected((prev) => (prev !== null && prev.id === prompt.id ? null : prev));
        setDetail((prev) => (prev !== null && prev.id === prompt.id ? null : prev));
      };
      try {
        await api.deletePrompt(prompt.id);
        message.success('已删除');
        clearReferences();
        refresh();
      } catch (error) {
        if (error instanceof ApiError && error.status === 404) {
          message.warning('这条提示词已不存在，已刷新列表');
          clearReferences();
          refresh();
          return;
        }
        notify(error);
      }
    },
    [closeEditor, editing?.id, message, notify, refresh],
  );

  const logout = useCallback((): void => {
    void (async () => {
      try {
        await api.logout();
      } catch {
        // 登出失败也要回登录页（本地状态优先）
      }
      onSignedOut();
    })();
  }, [onSignedOut]);

  const overlayOpen = copier.varsPrompt !== null || aiOpen;

  // 快捷键：/ 聚焦搜索 · Ctrl/Cmd+K 聚焦 · Esc 关详情/离开编辑器 · ↑↓ 选择 · Enter 复制。
  // 离开编辑器统一走 requestLeave（未保存闸门）；光标与界面显示同源（分栏跟 selected）。
  useEffect(() => {
    const leaveEditorThen = (action: () => void): void => {
      if (view === 'editor' || editorOpen) {
        requestLeave(action);
        return;
      }
      action();
    };
    const focusList = (): void => {
      setView('list');
      window.setTimeout(focusSearch, 60);
    };
    const onKeyDown = (event: KeyboardEvent): void => {
      const target = event.target as HTMLElement | null;
      const typing =
        target !== null &&
        (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable === true);
      // 输入控件里的按键一律交还控件（含 Esc）；确认弹窗开着时也不插队。
      if (typing) return;
      if (discardOpen) return;

      if (event.key === 'Escape') {
        if (detail !== null) {
          setDetail(null);
          return;
        }
        if (overlayOpen) return;
        if (view === 'editor' || editorOpen) requestLeave(closeEditor);
        return;
      }
      if ((event.ctrlKey || event.metaKey) && (event.key === 'k' || event.key === 'K')) {
        event.preventDefault();
        leaveEditorThen(focusList);
        return;
      }
      if (event.key === '/') {
        event.preventDefault();
        leaveEditorThen(focusList);
        return;
      }
      if (view !== 'list') return;
      const list = orderedItems;
      if (list.length === 0) return;
      const splitMode = viewMode === 'split' && !isMobile;
      const currentIndex = (() => {
        if (splitMode && selected !== null) {
          const idx = list.findIndex((prompt) => prompt.id === selected.id);
          if (idx >= 0) return idx;
        }
        return Math.min(Math.max(activeIndex, 0), list.length - 1);
      })();
      const moveTo = (next: number): void => {
        setActiveIndex(next);
        if (splitMode) {
          const prompt = list[next];
          if (prompt !== undefined) setSelected(prompt);
        }
      };
      if (event.key === 'ArrowDown') {
        event.preventDefault();
        moveTo(Math.min(currentIndex + 1, list.length - 1));
      } else if (event.key === 'ArrowUp') {
        event.preventDefault();
        moveTo(Math.max(currentIndex - 1, 0));
      } else if (event.key === 'Enter') {
        const targetPrompt = splitMode ? (selected ?? list[currentIndex]) : list[currentIndex];
        if (targetPrompt !== undefined) void copier.copyPrompt(targetPrompt);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [
    activeIndex,
    closeEditor,
    copier,
    detail,
    discardOpen,
    editorOpen,
    focusSearch,
    isMobile,
    orderedItems,
    overlayOpen,
    requestLeave,
    selected,
    view,
    viewMode,
  ]);

  const folderName = (id: number | null): string => {
    if (id === null) return '未归类';
    return folders.find((folder) => folder.id === id)?.name ?? '未归类';
  };

  /** 编辑器左栏：可搜索的 prompt 列表（FR-40b「左（列表）」）。 */
  const editorList = (
    <Card
      size="small"
      title={
        <Flex align="center" gap={6}>
          <Button
            type="text"
            size="small"
            icon={<ArrowLeftOutlined />}
            onClick={() => requestLeave(closeEditor)}
            aria-label="返回列表"
          />
          <Typography.Text style={{ fontSize: 12, fontWeight: 600 }}>提示词列表</Typography.Text>
        </Flex>
      }
      styles={{ body: { padding: 8 } }}
    >
      <Input
        size="small"
        allowClear
        defaultValue={filters.q}
        prefix={<SearchOutlined />}
        placeholder="搜索提示词…"
        style={{ marginBottom: 8 }}
        onPressEnter={(event) => applyFilters({ q: event.currentTarget.value })}
        onChange={(event) => {
          if (event.target.value === '') applyFilters({ q: '' });
        }}
      />
      <List
        size="small"
        dataSource={data?.items ?? []}
        locale={{ emptyText: '没有匹配的 prompt' }}
        renderItem={(prompt) => (
          <List.Item
            onClick={() => {
              if (prompt.id === editing?.id && !isNew) return;
              requestLeave(() => void openEditor(prompt.id));
            }}
            className={
              prompt.id === editing?.id && !isNew ? 'pm-editor-list-item is-active' : 'pm-editor-list-item'
            }
            style={{
              cursor: 'pointer',
              padding: '8px 6px',
              borderRadius: 10,
            }}
          >
            <Flex vertical gap={2} style={{ width: '100%', minWidth: 0 }}>
              <Flex align="center" gap={6}>
                {prompt.favorite ? (
                  <StarFilled style={{ color: token.colorPrimary, fontSize: 11 }} />
                ) : (
                  <StarOutlined style={{ color: token.colorTextQuaternary, fontSize: 11 }} />
                )}
                <Typography.Text ellipsis style={{ fontSize: 12.5 }}>
                  {prompt.title === '' ? '(无标题)' : prompt.title}
                </Typography.Text>
              </Flex>
              <Flex gap={8} style={{ fontSize: 11, color: token.colorTextTertiary }}>
                <span>{folderName(prompt.folder_id)}</span>
                <span className="pm-mono">v{prompt.version_no}</span>
                <span className="pm-mono">{formatListDateTime(prompt.updated_at)}</span>
              </Flex>
            </Flex>
          </List.Item>
        )}
      />
    </Card>
  );

  const sidebar = () => (
    <SidebarPanel
      folders={folders}
      folderCounts={folderCounts}
      tags={tags}
      selectedFolderId={filters.folderId}
      selectedTag={filters.tag}
      onSelectFolder={(id) => applyFilters({ folderId: id })}
      onSelectTag={(name) => applyFilters({ tag: name })}
      onChanged={refresh}
      onUnauthorized={handleUnauthorized}
      onReorderFolders={(parentId, ids) => void reorderFolders(parentId, ids)}
      favoriteOnly={filters.favorite}
      favoriteCount={data?.library_counts?.favorites ?? 0}
      onToggleFavorite={() => applyFilters({ favorite: !filters.favorite })}
    />
  );

  const editorNode =
    editing === null ? (
      <Card>
        <Typography.Text>没有选中的 prompt。</Typography.Text>
      </Card>
    ) : (
      <Suspense fallback={<LazyFallback label="正在加载编辑器…" />}>
        <LazyPromptEditor
          prompt={editing}
          isNew={isNew}
          origin={editorOrigin}
          onToggleFavorite={(prompt) => void toggleFavorite(prompt)}
          folders={folders}
          tags={tags}
          isMobile={isMobile}
          left={isMobile ? undefined : editorList}
          onClose={() => requestLeave(closeEditor)}
          onBackToDetail={() => requestLeave(backToDetail)}
          onDirtyChange={reportDirty}
          onSaved={(prompt) => {
            setIsNew(false);
            // 新建草稿的 id 是 0：applyPromptUpdate 按 id 合并不会替换草稿，
            // 必须显式把 editing 切到服务端返回的新 prompt，否则右侧变量/版本面板会请求 /api/prompts/0/* 报 404。
            setEditing(prompt);
            applyPromptUpdate(prompt);
            refresh();
          }}
          onDeleted={() => {
            closeEditor();
            refresh();
          }}
          onCopyText={(text, label) => void copier.copyText(text, label)}
          onAiEdit={openAIForPrompt}
          onUnauthorized={handleUnauthorized}
        />
      </Suspense>
    );

  return (
    <Layout className="pm-workspace-shell" style={{ minHeight: '100vh', background: 'transparent' }}>
      <AppHeader
        themeMode={themeMode}
        onCycleTheme={onCycleTheme}
        isMobile={isMobile}
        showFilters={isMobile || isNarrow}
        onOpenFilters={() => setSiderOpen(true)}
        onOpenAdmin={() => requestLeave(onOpenAdmin)}
        onOpenAI={openAIGeneral}
        onLogout={() => requestLeave(logout)}
        onGoHome={() => requestLeave(goHome)}
        username={username}
      />

      {/*
        列表壳**始终挂载**（不再因进入编辑器而卸载）：编辑器是覆盖其上的浮层，
        这样全屏时 `pm-sidebar` / `pm-split-list` 仍在 DOM 里，可由 CSS 隐藏 ⇒ `offsetParent === null`（AC-62 ②）；
        退出全屏后三者自然恢复（AC-62 ④）。
      */}
      <Layout hasSider={!isMobile && !isNarrow} className="pm-workspace-body" style={{ background: 'transparent' }}>
        {!isMobile && !isNarrow && (
          <Layout.Sider width={228} className="pm-workspace-sider" style={{ background: 'transparent', padding: 0 }}>
            <div className="pm-sidebar-sticky">
              <SidebarPanel
                folders={folders}
                folderCounts={folderCounts}
                tags={tags}
                selectedFolderId={filters.folderId}
                selectedTag={filters.tag}
                onSelectFolder={(id) => applyFilters({ folderId: id })}
                onSelectTag={(name) => applyFilters({ tag: name })}
                onChanged={refresh}
                onUnauthorized={handleUnauthorized}
                onReorderFolders={(parentId, ids) => void reorderFolders(parentId, ids)}
                favoriteOnly={filters.favorite}
                favoriteCount={data?.library_counts?.favorites ?? 0}
                onToggleFavorite={() => applyFilters({ favorite: !filters.favorite })}
              />
            </div>
          </Layout.Sider>
        )}
        <Layout.Content className="pm-workspace-content" aria-label="拿来就用">
          <UseView
            onCreate={() => requestLeave(createPrompt)}
            data={data}
            loading={loading}
            error={listError}
            onRetry={() => void loadList()}
            filters={filters}
            onFiltersChange={applyFilters}
            sort={useSort}
            onSortChange={changeSort}
            viewMode={viewMode}
            onViewModeChange={setViewMode}
            pinFavorites={pinFavorites}
            onPinFavoritesChange={setPinFavorites}
            folders={folders}
            tags={tags}
            isMobile={isMobile}
            busyId={copier.busyId}
            activeIndex={activeIndex}
            onActiveIndexChange={setActiveIndex}
            onCopy={(prompt) => void copier.copyPrompt(prompt)}
            onExport={(prompt) => copier.exportPrompt(prompt)}
            onOpenDetail={(prompt) => void openDetail(prompt)}
            onEdit={(prompt) => void openEditor(prompt.id, 'list')}
            onEditDetail={(prompt) => void openEditor(prompt.id, 'detail')}
            onAiEdit={openAIForPrompt}
            onDelete={(prompt) => void removePrompt(prompt)}
            onToggleFavorite={(prompt) => void toggleFavorite(prompt)}
            onMetaChange={(prompt, patch) => void patchPromptMeta(prompt, patch)}
            onBulk={bulkAction}
            onReorder={(ids) => void reorderPrompts(ids)}
            selected={selected}
            onSelect={(prompt) => void openDetail(prompt)}
            onReload={(prompt) => {
              const seq = req.begin('reload-selected');
              void (async () => {
                try {
                  const fresh = await api.getPrompt(prompt.id);
                  if (!req.isLatest('reload-selected', seq)) return;
                  setSelected(fresh);
                } catch (error) {
                  if (!req.isLatest('reload-selected', seq)) return;
                  if (error instanceof ApiError && error.status === 404) {
                    setSelected(null);
                    message.warning('这条提示词已不存在，已刷新列表');
                  } else {
                    notify(error);
                  }
                }
                refresh();
              })();
            }}
            onUnauthorized={handleUnauthorized}
          />
        </Layout.Content>
      </Layout>

      {view === 'editor' && !isMobile && (
        <div
          className="pm-editor-overlay"
          data-testid="pm-editor-overlay"
          style={{ '--pm-overlay-top': `${String(headerHeight)}px` } as CSSProperties}
        >
          {editorNode}
        </div>
      )}

      {isMobile && (
        <Drawer
          rootClassName="pm-drawer"
          open={editorOpen}
          placement="right"
          width="100%"
          onClose={() => requestLeave(closeEditor)}
          styles={{ body: { padding: 12 } }}
          title={isNew ? '新建 prompt' : '编辑'}
        >
          {editorNode}
        </Drawer>
      )}

      <Drawer
        open={siderOpen}
        onClose={() => setSiderOpen(false)}
        placement="left"
        width={300}
        title="筛选"
        rootClassName="pm-drawer"
        styles={{ body: { padding: 12, background: 'transparent' } }}
      >
        {sidebar()}
      </Drawer>


      {/* AI 助手对话抽屉（通用 / 针对某条提示词的修改对话） */}
      <Drawer
        rootClassName="pm-drawer pm-ai-drawer"
        open={aiOpen}
        onClose={() => setAiOpen(false)}
        placement="right"
        width={isMobile ? '100%' : aiPrompt === null ? 560 : 620}
        title={
          aiPrompt === null
            ? 'AI 助手'
            : `AI 修改 · ${aiPrompt.title === '' ? '(无标题)' : aiPrompt.title}`
        }
        destroyOnHidden
        styles={{
          header: { display: 'none' },
          body: {
            padding: 0,
            display: 'flex',
            flexDirection: 'column',
            flex: '1 1 auto',
            minHeight: 0,
            overflow: 'hidden',
            background: 'var(--pm-surface-1)',
          },
        }}
      >
        {aiOpen && (
          <Suspense fallback={<LazyFallback label="正在加载 AI 助手…" />}>
            <LazyChatPanel
              key={aiPrompt === null ? 'general' : `prompt-${String(aiPrompt.id)}`}
              onUnauthorized={handleUnauthorized}
              onDataChanged={handleAiDataChanged}
              onOpenModelConfig={() => {
                setAiOpen(false);
                requestLeave(onOpenAdmin);
              }}
              onClose={() => setAiOpen(false)}
              {...(aiPrompt === null
                ? {}
                : { promptId: aiPrompt.id, promptTitle: aiPrompt.title })}
            />
          </Suspense>
        )}
      </Drawer>
      <PromptDetail
        prompt={detail}
        isMobile={isMobile}
        busy={copier.busyId !== null}
        onClose={() => setDetail(null)}
        onCopy={(prompt) => void copier.copyPrompt(prompt)}
        onExport={(prompt) => copier.exportPrompt(prompt)}
        onDelete={(prompt) => {
          setDetail(null);
          void removePrompt(prompt);
        }}
        onEdit={(prompt) => {
          setDetail(null);
          void openEditor(prompt.id, 'detail');
        }}
        onAiEdit={(prompt) => {
          setDetail(null);
          openAIForPrompt(prompt);
        }}
        onToggleFavorite={(prompt) => void toggleFavorite(prompt)}
        folders={folders}
        tags={tags}
        onMetaChange={(prompt, patch) => void patchPromptMeta(prompt, patch)}
        onReload={(prompt) => {
          const seq = req.begin('reload-detail');
          void (async () => {
            try {
              const fresh = await api.getPrompt(prompt.id);
              if (!req.isLatest('reload-detail', seq)) return;
              setDetail(fresh);
            } catch (error) {
              if (!req.isLatest('reload-detail', seq)) return;
              if (error instanceof ApiError && error.status === 404) {
                setDetail(null);
                message.warning('这条提示词已不存在，已刷新列表');
              } else {
                notify(error);
              }
            }
            refresh();
          })();
        }}
        onUnauthorized={handleUnauthorized}
      />
      {copier.varsPrompt !== null && (
        <Suspense fallback={null}>
          <LazyVarsDialog
            prompt={copier.varsPrompt}
            busy={copier.busyId !== null}
            mode={copier.varsIntent ?? 'copy'}
            onCancel={copier.closeVars}
            onConfirm={(prompt, values) => void copier.confirmVars(prompt, values)}
            onExportWithValues={(prompt, values) => void copier.exportVars(prompt, values)}
            onRememberChange={(prompt, remember) => void setRememberVariables(prompt, remember)}
            onExportSource={() => {
              const target = copier.varsPrompt;
              if (target !== null) copier.exportSource(target);
              copier.closeVars();
            }}
          />
        </Suspense>
      )}
      <UnsavedDialog open={discardOpen} onKeep={keepEditing} onDiscard={discardChanges} />
    </Layout>
  );
}

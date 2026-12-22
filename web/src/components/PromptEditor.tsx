import {
  ArrowLeftOutlined,
  CopyOutlined,
  DeleteOutlined,
  FolderOutlined,
  RobotOutlined,
  SaveOutlined,
} from '@ant-design/icons';
import {
  App as AntdApp,
  Breadcrumb,
  Button,
  Space as AntdSpace,
  Card,
  Flex,
  Form,
  Input,
  Popconfirm,
  Select,
  Space,
  Switch,
  TreeSelect,
  Typography,
  theme,
} from 'antd';
import type { ReactNode } from 'react';
import { Suspense, useCallback, useEffect, useRef, useState } from 'react';
import { api, ApiError, describeError } from '../api';
import { buildFolderTree, extractVariablesLocal, formatDateTime, removeRememberedVars } from '../pure';
import type { Folder, Prompt, PromptWritable, Tag as PromptTag } from '../types';
import { LazyMarkdownPreview, LazyVariablePanel, LazyVersionPanel } from '../lazy';
import FavoriteStar from './FavoriteStar';
import LazyFallback from './LazyFallback';

interface PromptEditorProps {
  prompt: Prompt;
  /** true = **内存草稿**（FR-45）：未点「保存」前不得在服务端入库；保存时走 POST 创建 */
  isNew: boolean;
  /** 进入编辑态的来源（FR-55）：详情 → 返回详情；列表 / 新建 → 返回列表 */
  origin: 'detail' | 'list' | 'new';
  /** FR-57：编辑器里也能一键收藏 */
  onToggleFavorite: (prompt: Prompt) => void;
  folders: Folder[];
  tags: PromptTag[];
  isMobile: boolean;
  /** 三栏布局的"左（列表）"——桌面端由 Workspace 传入；手机端为 undefined（抽屉里单列） */
  left?: ReactNode;
  onClose: () => void;
  /** FR-55：返回详情（从详情进来的场景） */
  onBackToDetail: () => void;
  onSaved: (prompt: Prompt) => void;
  onDeleted: (id: number) => void;
  /** 复制一段文本（编辑器内直接复制，不必先打开变量面板） */
  onCopyText: (text: string, label: string) => void;
  /** 直接进入针对这条提示词的 AI 修改对话 */
  onAiEdit?: (prompt: Prompt) => void;
  onUnauthorized: () => void;
  /** 上报是否有未保存修改，供 outer 的离开确认与 beforeunload 使用 */
  onDirtyChange?: (dirty: boolean) => void;
}

interface EditorForm {
  title: string;
  change_note: string;
  user_prompt: string;
  notes: string;
  folder_id: number | null;
  tags: string[];
  favorite: boolean;
  remember_variables: boolean;
}

function serializeForm(values: Partial<EditorForm> | undefined): string {
  return JSON.stringify({
    title: values?.title ?? '',
    user_prompt: values?.user_prompt ?? '',
    notes: values?.notes ?? '',
    folder_id: values?.folder_id ?? null,
    tags: [...(values?.tags ?? [])].sort(),
    favorite: values?.favorite ?? false,
    remember_variables: values?.remember_variables ?? true,
  });
}

/**
 * 编辑器（FR-40b 第 1 条）：**三栏常驻** —— 左（列表）· 中（编辑主体）· 右（版本历史 / 变量填值 / Markdown 预览**同屏**）。
 * 这三块**不再由标签页承载**（AC-31 ⑥ 要求详情面 `.ant-tabs-tab` = 0）。
 * 三个面板的锚点是 `pm-panel-versions` / `pm-panel-variables` / `pm-panel-markdown`（AC-31 ④⑤）。
 */
export default function PromptEditor({
  prompt,
  isNew,
  origin,
  onToggleFavorite,
  folders,
  tags,
  isMobile,
  left,
  onClose,
  onBackToDetail,
  onSaved,
  onDeleted,
  onCopyText,
  onAiEdit,
  onUnauthorized,
  onDirtyChange,
}: PromptEditorProps) {
  const { message } = AntdApp.useApp();
  const { token } = theme.useToken();
  const [form] = Form.useForm<EditorForm>();
  const [submitting, setSubmitting] = useState(false);
  const [versionRefreshKey, setVersionRefreshKey] = useState(0);
  const [dirty, setDirty] = useState(false);
  const cleanRef = useRef('');
  const cleanContentRef = useRef({ title: '', user_prompt: '', notes: '' });
  const onDirtyChangeRef = useRef(onDirtyChange);
  useEffect(() => {
    onDirtyChangeRef.current = onDirtyChange;
  }, [onDirtyChange]);

  const markClean = useCallback((values: Partial<EditorForm>): void => {
    cleanRef.current = serializeForm(values);
    cleanContentRef.current = {
      title: values.title ?? '',
      user_prompt: values.user_prompt ?? '',
      notes: values.notes ?? '',
    };
    setDirty(false);
    onDirtyChangeRef.current?.(false);
  }, []);

  const fill = useCallback(
    (source: Prompt) => {
      const values: EditorForm = {
        title: source.title,
        change_note: '',
        user_prompt: source.user_prompt,
        notes: source.notes,
        folder_id: source.folder_id,
        tags: source.tags,
        favorite: source.favorite,
        remember_variables: source.remember_variables ?? true,
      };
      form.setFieldsValue(values);
      markClean(values);
    },
    [form, markClean],
  );

  // FR-136: only refill when switching to another prompt (same id keeps unsaved edits).
  const lastFilled = useRef<Prompt | null>(null);
  useEffect(() => {
    const previous = lastFilled.current;
    const sameExistingPrompt = previous !== null && !isNew && previous.id === prompt.id;
    const sameDraft = previous !== null && isNew && previous === prompt;
    if (sameExistingPrompt || sameDraft) return;
    lastFilled.current = prompt;
    fill(prompt);
  }, [fill, isNew, prompt]);

  /** 回滚后重新取服务端内容（回滚不改 prompt.id，所以要显式重取）。 */
  const reloadFromServer = useCallback(async (): Promise<void> => {
    try {
      const fresh = await api.getPrompt(prompt.id);
      fill(fresh);
      onSaved(fresh);
      setVersionRefreshKey((key) => key + 1);
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) {
        onUnauthorized();
        return;
      }
      message.error(describeError(error));
    }
  }, [fill, message, onSaved, onUnauthorized, prompt.id]);

  const save = async (): Promise<void> => {
    // FR-45：新建是"内存草稿 → 点保存才创建"；这里才第一次碰服务端
    if (!isNew && prompt.id < 1) {
      message.error('提示词状态异常（缺少有效 ID），请刷新页面后重试');
      return;
    }

    let values: EditorForm;
    try {
      values = await form.validateFields();
    } catch {
      return;
    }
    const contentChanged =
      !isNew &&
      (values.title !== cleanContentRef.current.title ||
        (values.user_prompt ?? '') !== cleanContentRef.current.user_prompt ||
        (values.notes ?? '') !== cleanContentRef.current.notes);
    if (!isNew && contentChanged && (values.change_note ?? '').trim() === '') {
      form.setFields([{ name: 'change_note', errors: ['请用一句话说明本次主要改了什么'] }]);
      return;
    }
    const payload: PromptWritable = {
      title: values.title ?? '',
      change_note: values.change_note?.trim() ?? '',
      user_prompt: values.user_prompt ?? '',
      notes: values.notes ?? '',
      folder_id: normalizedFolderId(values.folder_id),
      tags: values.tags ?? [],
      favorite: values.favorite ?? false,
      remember_variables: values.remember_variables ?? true,
    };
    setSubmitting(true);
    try {
      const updated = isNew ? await api.createPrompt(payload) : await api.updatePrompt(prompt.id, payload);
      // FR-143: turning memory off from the editor also removes local pm-vars:<id>.
      if (payload.remember_variables === false) removeRememberedVars(updated.id);
      form.setFieldsValue({ change_note: '' });
      markClean(values);
      onSaved(updated);
      setVersionRefreshKey((key) => key + 1);
      message.success(`已保存（v${String(updated.version_no)}）`);
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) {
        onUnauthorized();
        return;
      }
      message.error(describeError(error));
    } finally {
      setSubmitting(false);
    }
  };

  const remove = async (): Promise<void> => {
    if (isNew || prompt.id < 1) return;
    try {
      await api.deletePrompt(prompt.id);
      message.success('已删除');
      onDeleted(prompt.id);
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) {
        onUnauthorized();
        return;
      }
      message.error(describeError(error));
    }
  };

  const userPrompt = Form.useWatch('user_prompt', form) ?? '';
  // 草稿（id=0）一律按"未保存"处理，避免任何子面板把 0 当作真实 id 发请求。
  const panelPromptId = isNew || prompt.id < 1 ? null : prompt.id;

  const variableCount = extractVariablesLocal(userPrompt).length;
  const watchedFolderId = Form.useWatch('folder_id', form);
  const editorFolderName = watchedFolderId === 0 || watchedFolderId === undefined
    ? '未归类'
    : (folders.find((folder) => folder.id === watchedFolderId)?.name ?? '未归类');
  const displayTitle = isNew ? '新建 prompt' : prompt.title === '' ? '(无标题)' : prompt.title;
  const folderTreeData = [
    { value: 0, title: '未归类', key: 0, children: [] },
    ...buildFolderTree(folders),
  ];
  const normalizedFolderId = (value: number | null | undefined): number | null =>
    value === null || value === undefined || value <= 0 ? null : value;

  const formColumn = (
    <Card className="pm-editor-manuscript-card" styles={{ body: { padding: '24px 28px 22px' } }}>
      <Form<EditorForm>
        form={form}
        layout="vertical"
        requiredMark={false}
        onValuesChange={(_changed, allValues) => {
          const next = serializeForm(allValues) !== cleanRef.current;
          setDirty(next);
          onDirtyChangeRef.current?.(next);
        }}
      >
        <Form.Item name="title" style={{ marginBottom: 4 }}>
          <Input
            className="pm-editor-title-input"
            placeholder="例如：代码评审助手"
            data-testid="editor-title"
            variant="borderless"
          />
        </Form.Item>
        <div className="pm-editor-notes-field">
          <label className="pm-editor-notes-label" htmlFor="pm-editor-notes-input">
            <span>备注</span>
            <small>显示在列表卡片摘要中</small>
          </label>
          <Form.Item name="notes" style={{ marginBottom: 0 }}>
            <Input.TextArea
              id="pm-editor-notes-input"
              data-testid="editor-notes"
              className="pm-editor-notes-input"
              autoSize={{ minRows: 1, maxRows: 4 }}
              placeholder="填写这条提示词的用途、场景或注意事项，例如：从用户价值、范围边界、验收标准与风险四个维度评审 PRD"
            />
          </Form.Item>
        </div>

        <div className="pm-editor-meta-grid">
          <Form.Item name="folder_id" label="文件夹" className="pm-editor-meta-field">
            <TreeSelect
              allowClear
              placeholder="未归类"
              treeData={folderTreeData}
              treeDefaultExpandAll
              popupMatchSelectWidth={220}
              className="pm-editor-folder-select"
              aria-label="文件夹"
              data-testid="editor-folder"
            />
          </Form.Item>
          <Form.Item name="tags" label="标签" className="pm-editor-meta-field">
            <Select
              mode="tags"
              placeholder="输入标签后回车"
              aria-label="标签"
              className="pm-editor-tags-select"
              popupMatchSelectWidth={280}
              optionFilterProp="value"
              options={tags.map((tag) => ({ value: tag.name, label: `${tag.name}（${String(tag.count)}）` }))}
              data-testid="editor-tags"
            />
          </Form.Item>
        </div>

        <div className="pm-editor-switches-row">
          <Form.Item
            name="favorite"
            label="收藏（置顶到列表）"
            valuePropName="checked"
            className="pm-editor-meta-field"
          >
            <Switch data-testid="editor-favorite" checkedChildren="已收藏" unCheckedChildren="未收藏" aria-label="收藏" />
          </Form.Item>
          <Form.Item
            name="remember_variables"
            label="记住变量值（下次自动填充）"
            valuePropName="checked"
            className="pm-editor-meta-field"
          >
            <Switch
              data-testid="editor-remember-variables"
              checkedChildren="记住"
              unCheckedChildren="不记住"
              aria-label="记住变量值"
            />
          </Form.Item>
        </div>

        <div className="pm-editor-field-head">
          <span>USER PROMPT · 模板正文</span>
          <span>{variableCount} 个变量 · {userPrompt.length} 字</span>
        </div>
        <Form.Item name="user_prompt" style={{ marginBottom: 0 }}>
          <Input.TextArea
            className="pm-editor-prompt-textarea"
            placeholder="完整、自包含的提示词：角色、任务、约束、输出格式都写在这里；变量用 {{变量名}}"
            data-testid="editor-user-prompt"
            style={{ minHeight: 310 }}
          />
        </Form.Item>
        <div className="pm-editor-tools-row">
          <span>CRLF 自动归一为 LF</span>
          <Button
            type="text"
            size="small"
            icon={<CopyOutlined />}
            className="pm-editor-copy-btn"
            data-testid="editor-copy-user"
            onClick={() => onCopyText(String(form.getFieldValue('user_prompt') ?? ''), '用户提示词源码')}
          >
            复制源码
          </Button>
        </div>

        <div className="pm-editor-change-note">
          <label htmlFor="pm-editor-change-note-input">版本备注（内容变化时必填，最多 30 字）</label>
          <Form.Item
            name="change_note"
            style={{ marginBottom: 0 }}
            rules={[{ max: 30, message: '请简短说明，不超过 30 字' }]}
          >
            <Input
              id="pm-editor-change-note-input"
              maxLength={30}
              showCount
              placeholder={isNew ? '留空自动记为「初始版本」，也可填写用途' : '例如：补充安全审查维度'}
              data-testid="editor-change-note"
              variant="borderless"
            />
          </Form.Item>
          <div className="pm-editor-change-hint">只有标题 / 用户提示词 / 备注真的变化时才生成新版本并需要填写备注</div>
        </div>

        <div className="pm-editor-save-bar">
          <Button type="primary" icon={<SaveOutlined />} loading={submitting} onClick={() => void save()} className="pm-editor-save-main">
            保存并生成新版本
          </Button>
          <span className="pm-editor-save-note">仅标题 / 正文 / 备注变化时生成新版本</span>
        </div>
      </Form>
    </Card>
  );

  return (
    <div
      data-testid="pm-editor"
      className={isMobile ? undefined : 'pm-editor-grid'}
    >
      <div className="pm-editor-subbar">
        <button
          type="button"
          className="pm-editor-back"
          onClick={origin === 'detail' ? onBackToDetail : onClose}
          data-testid="editor-back"
        >
          <ArrowLeftOutlined />
          {origin === 'detail' ? '返回详情' : '返回'}
        </button>
        <div className="pm-editor-crumbs">
          <span>提示词库</span>
          <span className="pm-editor-crumb-sep">/</span>
          <span>{editorFolderName}</span>
          <span className="pm-editor-crumb-sep">/</span>
          <b>{displayTitle}</b>
        </div>
        {isNew ? (
          <span className="pm-editor-status is-draft" data-testid="editor-draft-badge">
            未保存草稿
          </span>
        ) : dirty ? (
          <span className="pm-editor-status is-dirty" data-testid="editor-dirty-badge">
            未保存的更改
          </span>
        ) : null}
        <span style={{ flex: 1 }} />
        {!isNew && onAiEdit !== undefined && (
          <Button
            size="small"
            icon={<RobotOutlined />}
            className="pm-editor-subbar-btn"
            onClick={() =>
              onAiEdit({
                ...prompt,
                ...form.getFieldsValue(),
                folder_id: normalizedFolderId(form.getFieldValue('folder_id')),
              })
            }
            data-testid="editor-ai"
          >
            AI 修改
          </Button>
        )}
        {!isNew && (
          <Popconfirm title="删除这条 prompt？" description="版本历史一并移除，不可恢复。" onConfirm={() => void remove()}>
            <Button danger size="small" type="text" icon={<DeleteOutlined />} data-testid="editor-delete" className="pm-editor-subbar-btn">
              删除
            </Button>
          </Popconfirm>
        )}
        <Button
          type="primary"
          size="small"
          icon={<SaveOutlined />}
          loading={submitting}
          onClick={() => void save()}
          data-testid="editor-save"
          className="pm-editor-save-top"
        >
          保存新版本
        </Button>
      </div>

      {!isMobile && left !== undefined && (
        <div data-testid="editor-list" className="pm-editor-col">
          {left}
        </div>
      )}

      <Flex
        vertical
        gap={12}
        data-testid="editor-main"
        className={isMobile ? undefined : 'pm-editor-col'}
        style={{ minWidth: 0 }}
      >
        <div className="pm-editor-scroll">{formColumn}</div>
      </Flex>

      <Flex
        vertical
        gap={12}
        data-testid="editor-side"
        className={isMobile ? undefined : 'pm-editor-col'}
        style={{ minWidth: 0 }}
      >
          <div data-testid="pm-panel-markdown">
            <Card
              size="small"
              className="pm-editor-side-card"
              title={<span className="pm-editor-side-title"><i className="pm-editor-side-dot is-violet" />Markdown 预览</span>}
              extra={<span className="pm-editor-side-extra">实时</span>}
              styles={{ body: { padding: 12 } }}
            >
              <Suspense fallback={<LazyFallback label="正在加载预览…" />}>
                <LazyMarkdownPreview fields={[{ key: 'user_prompt', label: '用户提示词', text: userPrompt }]} />
              </Suspense>
            </Card>
          </div>
          <div data-testid="pm-panel-variables">
            <Card
              size="small"
              className="pm-editor-side-card"
              title={<span className="pm-editor-side-title"><i className="pm-editor-side-dot is-mint" />模板变量</span>}
              extra={<span className="pm-editor-side-extra">{variableCount} 个</span>}
              styles={{ body: { padding: 12 } }}
            >
              <Suspense fallback={<LazyFallback label="正在加载变量…" />}>
                <LazyVariablePanel promptId={panelPromptId} onUnauthorized={onUnauthorized} />
              </Suspense>
            </Card>
          </div>
          <div data-testid="pm-panel-versions">
            <Card
              size="small"
              className="pm-editor-side-card"
              title={<span className="pm-editor-side-title"><i className="pm-editor-side-dot is-amber" />版本历史</span>}
              extra={<span className="pm-editor-side-extra">保留 10 版</span>}
              styles={{ body: { padding: 12 } }}
            >
              <Suspense fallback={<LazyFallback label="正在加载版本…" />}>
                <LazyVersionPanel
                  promptId={panelPromptId}
                  refreshKey={versionRefreshKey}
                  onRollbackDone={() => void reloadFromServer()}
                  onUnauthorized={onUnauthorized}
                />
              </Suspense>
            </Card>
          </div>
        </Flex>
    </div>
  );
}

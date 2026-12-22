import { App as AntdApp } from 'antd';
import { useCallback, useState } from 'react';
import { api, ApiError, describeError } from './api';
import { writeClipboard } from './clipboard';
import { downloadMarkdownText } from './export-md';
import { exportMarkdownFileName, hasVariables } from './pure';
import type { Prompt } from './types';

/**
 * 写剪贴板（FR-65）：实现放在 `./clipboard`（纯 DOM、可被 node:test 直接单测），
 * 这里**再导出**给所有调用方 —— 全站只允许一个实现，避免再有入口绕过内网 HTTP 的兜底。
 */
export { writeClipboard };

export type PromptVarsAction = 'copy' | 'export';

interface VarsTarget {
  prompt: Prompt;
  action: PromptVarsAction;
}

export interface PromptCopier {
  copyText: (text: string, label?: string) => Promise<boolean>;
  /** FR-165: copy raw template source locally (zero network) */
  copySource: (text: string, label?: string) => Promise<boolean>;
  copyPrompt: (prompt: Prompt) => Promise<void>;
  /**
   * 导出 .md：
   * - 无变量 → 直接下载 `user_prompt` 原文（零请求）；
   * - 有变量 → 打开填值弹窗；确认后走 `/render` 下载渲染结果，弹窗内也可导出原始模板。
   */
  exportPrompt: (prompt: Prompt) => void;
  /** 导出原始模板（保留 {{变量}}）为 .md（零请求） */
  exportSource: (prompt: Prompt) => void;
  /** 填值弹窗确认：按当前意图复制渲染结果或导出渲染后的 .md */
  confirmVars: (prompt: Prompt, values: Record<string, string>) => Promise<void>;
  /** 填值弹窗内直接导出渲染后的 .md（不受当前意图影响） */
  exportVars: (prompt: Prompt, values: Record<string, string>) => Promise<void>;
  varsPrompt: Prompt | null;
  varsIntent: PromptVarsAction | null;
  closeVars: () => void;
  busyId: number | null;
}

/**
 * 「复制 / 导出」的共用逻辑：
 * - 无变量：直接复制或导出已加载的 `prompt.user_prompt`（零请求、不写统计）；
 * - 含变量：打开同一个填值弹窗，确认时走 `POST /api/prompts/:id/render`，再复制或下载渲染结果。
 *
 * 导出文件内容就是提示词正文本身（不额外加标题/元信息），文件名由标题清洗得到。
 */
export function usePromptCopy(onUnauthorized: () => void): PromptCopier {
  const { message } = AntdApp.useApp();
  const [varsTarget, setVarsTarget] = useState<VarsTarget | null>(null);
  const [busyId, setBusyId] = useState<number | null>(null);

  const handleError = useCallback(
    (error: unknown): void => {
      if (error instanceof ApiError && error.status === 401) {
        onUnauthorized();
        return;
      }
      message.error(describeError(error));
    },
    [message, onUnauthorized],
  );

  const copyText = useCallback(
    async (text: string, label = '提示词'): Promise<boolean> => {
      const ok = await writeClipboard(text);
      if (ok) message.success(`已复制${label}`);
      else message.warning('浏览器拒绝了剪贴板访问，请手动选中复制');
      return ok;
    },
    [message],
  );

  const copySource = useCallback(
    async (text: string, label = '源码'): Promise<boolean> => copyText(text, label),
    [copyText],
  );

  const downloadPrompt = useCallback(
    (prompt: Prompt, text: string): boolean => {
      if (text === '') {
        message.warning('提示词正文为空，未导出');
        return false;
      }
      const fileName = exportMarkdownFileName(prompt.title, prompt.id);
      downloadMarkdownText(fileName, text);
      message.success(`已导出 ${fileName}`);
      return true;
    },
    [message],
  );

  const copyPrompt = useCallback(
    async (prompt: Prompt): Promise<void> => {
      if (prompt.id < 1) {
        message.warning('提示词尚未保存，无法复制');
        return;
      }
      if (hasVariables(prompt.user_prompt)) {
        setVarsTarget({ prompt, action: 'copy' });
        return;
      }
      setBusyId(prompt.id);
      try {
        await copyText(prompt.user_prompt, '提示词');
      } catch (error) {
        handleError(error);
      } finally {
        setBusyId(null);
      }
    },
    [copyText, handleError, message],
  );

  const exportPrompt = useCallback(
    (prompt: Prompt): void => {
      if (prompt.id < 1) {
        message.warning('提示词尚未保存，无法导出');
        return;
      }
      if (hasVariables(prompt.user_prompt)) {
        setVarsTarget({ prompt, action: 'export' });
        return;
      }
      downloadPrompt(prompt, prompt.user_prompt);
    },
    [downloadPrompt, message],
  );

  const exportSource = useCallback(
    (prompt: Prompt): void => {
      downloadPrompt(prompt, prompt.user_prompt);
    },
    [downloadPrompt],
  );

  const runVars = useCallback(
    async (prompt: Prompt, values: Record<string, string>, action: PromptVarsAction): Promise<void> => {
      if (prompt.id < 1) {
        message.warning('提示词尚未保存，无法执行操作');
        setVarsTarget(null);
        return;
      }
      setBusyId(prompt.id);
      try {
        const rendered = await api.render(prompt.id, values);
        if (action === 'export') {
          if (downloadPrompt(prompt, rendered.user_prompt)) setVarsTarget(null);
        } else {
          await copyText(rendered.user_prompt, '渲染结果');
          setVarsTarget(null);
        }
      } catch (error) {
        handleError(error);
      } finally {
        setBusyId(null);
      }
    },
    [copyText, downloadPrompt, handleError, message],
  );

  const confirmVars = useCallback(
    async (prompt: Prompt, values: Record<string, string>): Promise<void> => {
      await runVars(prompt, values, varsTarget?.action ?? 'copy');
    },
    [runVars, varsTarget],
  );

  const exportVars = useCallback(
    async (prompt: Prompt, values: Record<string, string>): Promise<void> => {
      await runVars(prompt, values, 'export');
    },
    [runVars],
  );

  return {
    copyText,
    copySource,
    copyPrompt,
    exportPrompt,
    exportSource,
    confirmVars,
    exportVars,
    varsPrompt: varsTarget?.prompt ?? null,
    varsIntent: varsTarget?.action ?? null,
    closeVars: () => setVarsTarget(null),
    busyId,
  };
}

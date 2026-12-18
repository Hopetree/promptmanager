/**
 * Browser download helper for per-prompt Markdown export.
 * File contents are exactly the prompt text (raw template or rendered result).
 */
export function downloadMarkdownText(fileName: string, text: string): void {
  const blob = new Blob([text], { type: 'text/markdown;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = fileName;
  anchor.style.display = 'none';
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  // 延迟释放，兼容部分浏览器下载开始后才读取 blob 的行为。
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

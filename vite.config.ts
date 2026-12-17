import { fileURLToPath } from 'node:url';
import react from '@vitejs/plugin-react';
import { defineConfig } from 'vite';

/** 只匹配 node_modules 下的路径（分包分组用；Linux 与 Windows 的分隔符都认） */
const inNodeModules = (pattern: string): RegExp => new RegExp(`node_modules[\\\\/]${pattern}`);

/** 懒加载组件清单，与 web/src/lazy.ts 对应；独占依赖一起放进 app-lazy 块。 */
const LAZY_COMPONENTS =
  /web[\\/]src[\\/]components[\\/](PromptEditor|MarkdownPreview|VersionPanel|VariablePanel|ImportExportModal|PasswordModal|SyncModal|VarsDialog|ChatPanel)[\\/.]/;

const GO_API_TARGET = process.env.PM_DEV_API_TARGET ?? 'http://127.0.0.1:8767';

/**
 * 前端构建：源码在 web/，产物落到 dist/web，再由 scripts/sync-web.mjs 复制到 Go embed 目录。
 * 组件库（antd / @ant-design/icons）本地打包，不使用 CDN。
 * 开发时 `npm run dev:web` 会把 /api、/mcp、/healthz 代理到本机 Go 服务（默认 8767）。
 */
export default defineConfig({
  root: fileURLToPath(new URL('./web', import.meta.url)),
  base: '/',
  plugins: [react()],
  server: {
    proxy: {
      '/api': { target: GO_API_TARGET, changeOrigin: false },
      '/mcp': { target: GO_API_TARGET, changeOrigin: false },
      '/healthz': { target: GO_API_TARGET, changeOrigin: false },
    },
  },
  build: {
    outDir: fileURLToPath(new URL('./dist/web', import.meta.url)),
    emptyOutDir: true,
    sourcemap: false,
    // 全站只有一套自定义 CSS（app.css + markdown.css）：合并成一个文件，省一次请求
    cssCodeSplit: false,
    rollupOptions: {
      output: {
        codeSplitting: {
          groups: [
            // React 运行时 + antd 样式引擎运行时
            { name: 'vendor-react', test: inNodeModules('(react|react-dom|scheduler)[\\\\/]|@ant-design[\\\\/]') },
            // antd 底层组件依赖（rc-* / @rc-component）与图标
            { name: 'vendor-rc', test: inNodeModules('(@rc-component|rc-)[^\\\\/]*[\\\\/]|@ant-design[\\\\/]icons[\\\\/]'), tags: ['$initial'] },
            // antd 组件本体
            { name: 'vendor-antd', test: inNodeModules('antd[\\\\/]'), tags: ['$initial'] },
            // 其余第三方
            { name: 'vendor-misc', test: inNodeModules(''), tags: ['$initial'] },
            // 懒加载组件代码
            { name: 'app-lazy', test: LAZY_COMPONENTS },
          ],
        },
      },
    },
  },
});

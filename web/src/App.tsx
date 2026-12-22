import { App as AntdApp, ConfigProvider, Flex, Spin, Typography, theme } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import { useCallback, useEffect, useState } from 'react';
import { api } from './api';
import AdminView from './components/AdminView';
import LoginPage from './components/LoginPage';
import Workspace from './components/Workspace';
import './styles/app.css';
import { buildTheme, cssVars } from './theme';
import {
  cleanupLegacyKeys,
  colorSchemeFor,
  nextThemeMode,
  readThemeMode,
  resolveDark,
  type ThemeMode,
  writeThemeMode,
} from './theme-mode';
import { usePrefersDark } from './use-prefers-dark';
import { setSessionExpiredHandler } from './session';

type AppRoute = 'workspace' | 'admin';

function routeFromLocation(): AppRoute {
  return window.location.pathname === '/admin' || window.location.pathname.startsWith('/admin/')
    ? 'admin'
    : 'workspace';
}

/**
 * 应用外壳：登录态 + 主题（亮 / 暗 / 跟随系统）+ 两级页面：
 * - `/` 主工作区（分栏 / 表格 / 卡片、编辑器、详情）；
 * - `/admin` 独立管理后台（左侧菜单：概览 / AI 助手 / AI 会话管理 / 模型配置 / MCP 接入 / API 令牌 / 数据与同步 / 系统信息）。
 */
export default function App() {
  const prefersDark = usePrefersDark();
  const [themeMode, setThemeMode] = useState<ThemeMode>(() => readThemeMode(window.localStorage));
  const [username, setUsername] = useState<string | null>(null);
  const [booting, setBooting] = useState(true);
  const [route, setRoute] = useState<AppRoute>(() => routeFromLocation());

  useEffect(() => {
    cleanupLegacyKeys(window.localStorage);
    const onPop = (): void => setRoute(routeFromLocation());
    window.addEventListener('popstate', onPop);
    return () => window.removeEventListener('popstate', onPop);
  }, []);

  const navigate = useCallback((next: AppRoute): void => {
    const target = next === 'admin' ? '/admin' : '/';
    if (window.location.pathname !== target) window.history.pushState(null, '', target);
    setRoute(next);
  }, []);

  const cycleTheme = useCallback((): void => {
    setThemeMode((current) => {
      const next = nextThemeMode(current);
      writeThemeMode(window.localStorage, next);
      return next;
    });
  }, []);

  const resolvedDark = resolveDark(themeMode, prefersDark);

  useEffect(() => {
    let alive = true;
    void (async () => {
      try {
        const me = await api.me();
        if (alive) setUsername(me === null ? null : me.username);
      } catch {
        if (alive) setUsername(null);
      } finally {
        if (alive) setBooting(false);
      }
    })();
    return () => {
      alive = false;
    };
  }, []);

  const signedOut = useCallback((): void => {
    setUsername(null);
    if (window.location.pathname !== '/') window.history.replaceState(null, '', '/');
    setRoute('workspace');
  }, []);

  useEffect(() => setSessionExpiredHandler(signedOut), [signedOut]);

  return (
    <ConfigProvider locale={zhCN} theme={buildTheme(resolvedDark)}>
      <AntdApp>
        <ThemeBridge prefersDark={resolvedDark} mode={themeMode} />
        {booting ? (
          <Flex align="center" justify="center" vertical gap={8} style={{ minHeight: '100vh' }}>
            <Spin size="large" />
            <Typography.Text style={{ fontSize: 12 }} type="secondary">
              正在检查会话…
            </Typography.Text>
          </Flex>
        ) : username === null ? (
          <LoginPage
            onSuccess={(name) => {
              setUsername(name);
              setRoute(routeFromLocation());
            }}
          />
        ) : route === 'admin' ? (
          <AdminView
            themeMode={themeMode}
            onCycleTheme={cycleTheme}
            onSignedOut={signedOut}
            onBack={() => navigate('workspace')}
          />
        ) : (
          <Workspace
            themeMode={themeMode}
            onCycleTheme={cycleTheme}
            onSignedOut={signedOut}
            onOpenAdmin={() => navigate('admin')}
            username={username ?? ''}
          />
        )}
      </AntdApp>
    </ConfigProvider>
  );
}

function ThemeBridge({ prefersDark, mode }: { prefersDark: boolean; mode: ThemeMode }) {
  const { token } = theme.useToken();

  useEffect(() => {
    const root = document.documentElement;
    for (const [name, value] of Object.entries(cssVars(prefersDark))) {
      root.style.setProperty(name, value);
    }
    root.dataset['pmTheme'] = prefersDark ? 'dark' : 'light';
    root.dataset['pmThemeMode'] = mode;
    root.dataset['theme'] = prefersDark ? 'dark' : 'light';
    root.style.colorScheme = colorSchemeFor(mode);
    document.body.style.margin = '0';
    document.body.style.fontFamily = token.fontFamily;
    document.body.style.backgroundColor = token.colorBgLayout;
    document.body.style.color = token.colorText;
  }, [prefersDark, mode, token]);

  return null;
}

import {
  DesktopOutlined,
  LogoutOutlined,
  MenuOutlined,
  MoonOutlined,
  SettingOutlined,
  SunOutlined,
} from '@ant-design/icons';
import { Button, Flex, Layout, Typography } from 'antd';
import { themeToggleTitle, type ThemeMode } from '../theme-mode';

interface AppHeaderProps {
  themeMode: ThemeMode;
  onCycleTheme: () => void;
  isMobile: boolean;
  showFilters: boolean;
  onOpenFilters: () => void;
  /** 打开独立管理后台（模型配置 / MCP 接入 / 令牌 / 数据与同步 / AI 对话） */
  onOpenAdmin: () => void;
  /** 打开 AI 助手对话抽屉 */
  onOpenAI: () => void;
  onLogout: () => void;
  onGoHome: () => void;
  username?: string;
}

/**
 * 顶栏（Lumen）：悬浮玻璃胶囊 —— 品牌 + Studio 标签 + 主导航胶囊 + 右侧快捷动作。
 * 管理类内容全部迁入独立的管理后台，主工作区只保留使用相关操作。
 */
export default function AppHeader({
  themeMode,
  onCycleTheme,
  isMobile,
  showFilters,
  onOpenFilters,
  onOpenAdmin,
  onOpenAI,
  onLogout,
  onGoHome,
  username,
}: AppHeaderProps) {
  const themeIcon =
    themeMode === 'light' ? <SunOutlined /> : themeMode === 'dark' ? <MoonOutlined /> : <DesktopOutlined />;
  const initial = (username?.trim()?.[0] ?? 'H').toUpperCase();

  return (
    <Layout.Header
      data-testid="pm-topnav"
      className="pm-shell-header"
      style={{
        height: 56,
        lineHeight: 1.4,
        paddingInline: isMobile ? 10 : 16,
        background: 'transparent',
        borderBottom: 'none',
      }}
    >
      <Flex align="center" justify="space-between" gap={12} className="pm-topbar-inner">
        <Flex align="center" gap={6} style={{ minWidth: 0 }}>
          {showFilters && (
            <Button
              type="text"
              className="pm-nav-icon-btn"
              icon={<MenuOutlined />}
              onClick={onOpenFilters}
              aria-label="筛选"
            />
          )}
          <span
            className="pm-brand"
            role="button"
            tabIndex={0}
            aria-label="回到首页"
            onClick={onGoHome}
            onKeyDown={(event) => {
              if (event.key === 'Enter' || event.key === ' ') {
                event.preventDefault();
                onGoHome();
              }
            }}
          >
            <img
              src="/promptmanager-icon.svg"
              width={28}
              height={28}
              alt=""
              className="pm-brand-mark"
              data-testid="pm-brand-mark"
            />
            {!isMobile && (
              <Typography.Text strong className="pm-brand-text" data-testid="pm-brand-text">
                PromptM
              </Typography.Text>
            )}
          </span>
        </Flex>

        <Flex align="center" gap={5}>
          {/* Lumen 顶栏右侧快捷菜单：AI 助手胶囊 + 管理 + 主题 + 头像 + 登出 */}
          <button
            type="button"
            className="pm-tb-pill is-ai"
            data-testid="header-ai"
            onClick={onOpenAI}
            aria-label="AI 助手"
          >
            <svg className="pm-tb-spark" viewBox="0 0 24 24" aria-hidden="true">
              <path d="m12 3 1.8 5.2L19 10l-5.2 1.8L12 17l-1.8-5.2L5 10l5.2-1.8L12 3z" />
              <path d="m19 15 .9 2.1L22 18l-2.1.9L19 21l-.9-2.1L16 18l2.1-.9L19 15z" />
            </svg>
            {!isMobile && <span>AI 助手</span>}
          </button>
          <button
            type="button"
            className="pm-tb-pill"
            data-testid="header-admin"
            onClick={onOpenAdmin}
            aria-label="管理后台"
          >
            <SettingOutlined />
            {!isMobile && <span>管理</span>}
          </button>
          <Button
            type="text"
            icon={themeIcon}
            onClick={onCycleTheme}
            data-testid="pm-theme-toggle"
            title={themeToggleTitle(themeMode)}
            aria-label={themeToggleTitle(themeMode)}
            className="pm-nav-icon-btn"
          />
          <span className="pm-avatar" title={username ?? '当前用户'} aria-label="当前用户">
            {initial}
          </span>
          <Button
            type="text"
            icon={<LogoutOutlined />}
            onClick={onLogout}
            data-testid="header-logout"
            aria-label="登出"
            title="登出"
            className="pm-nav-icon-btn"
          />
        </Flex>
      </Flex>
    </Layout.Header>
  );
}

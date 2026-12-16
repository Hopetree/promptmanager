import {
  DesktopOutlined,
  LogoutOutlined,
  MenuOutlined,
  MoonOutlined,
  PlusOutlined,
  RobotOutlined,
  SettingOutlined,
  SunOutlined,
} from '@ant-design/icons';
import { Button, Flex, Layout, Space, Typography, theme } from 'antd';
import { themeToggleTitle, type ThemeMode } from '../theme-mode';

interface AppHeaderProps {
  themeMode: ThemeMode;
  onCycleTheme: () => void;
  isMobile: boolean;
  showFilters: boolean;
  onOpenFilters: () => void;
  onCreate: () => void;
  /** 打开独立管理后台（模型配置 / MCP 接入 / 令牌 / 统计 / 数据与同步 / AI 对话） */
  onOpenAdmin: () => void;
  /** 打开 AI 助手对话抽屉 */
  onOpenAI: () => void;
  onLogout: () => void;
  onGoHome: () => void;
}

/**
 * 顶栏：品牌 · 筛选（窄屏/移动端）· 新建 · AI 助手 · 管理 · 主题 · 登出。
 * 管理类内容全部迁入独立的管理后台（左侧菜单），主工作区只保留使用相关操作。
 */
export default function AppHeader({
  themeMode,
  onCycleTheme,
  isMobile,
  showFilters,
  onOpenFilters,
  onCreate,
  onOpenAdmin,
  onOpenAI,
  onLogout,
  onGoHome,
}: AppHeaderProps) {
  const { token } = theme.useToken();
  const themeIcon =
    themeMode === 'light' ? <SunOutlined /> : themeMode === 'dark' ? <MoonOutlined /> : <DesktopOutlined />;

  return (
    <Layout.Header
      data-testid="pm-topnav"
      className="pm-shell-header"
      style={{
        background: token.colorBgContainer,
        borderBottom: `1px solid ${token.colorBorderSecondary}`,
        display: 'flex',
        alignItems: 'center',
        paddingInline: isMobile ? 8 : 16,
      }}
    >
      <Flex align="center" justify="space-between" gap={12} style={{ width: '100%', lineHeight: 1.4 }}>
        <Flex align="center" gap={10} style={{ minWidth: 0 }}>
          {showFilters && <Button type="text" icon={<MenuOutlined />} onClick={onOpenFilters} aria-label="筛选" />}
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
              width={26}
              height={26}
              alt=""
              className="pm-brand-mark"
              data-testid="pm-brand-mark"
            />
            {!isMobile && (
              <Typography.Text
                strong
                style={{ fontSize: 16, letterSpacing: '-0.01em', whiteSpace: 'nowrap' }}
                data-testid="pm-brand-text"
              >
                PromptM
              </Typography.Text>
            )}
          </span>
        </Flex>

        <Space size={4} align="center">
          <Button
            type="primary"
            icon={<PlusOutlined />}
            onClick={onCreate}
            data-testid="header-new"
            aria-label="新建"
          >
            {isMobile ? null : '新建'}
          </Button>
          <Button
            type="text"
            icon={<RobotOutlined />}
            onClick={onOpenAI}
            data-testid="header-ai"
            aria-label="AI 助手"
          >
            {isMobile ? null : 'AI 助手'}
          </Button>
          <Button
            type="text"
            icon={<SettingOutlined />}
            onClick={onOpenAdmin}
            data-testid="header-admin"
            aria-label="管理"
          >
            {isMobile ? null : '管理'}
          </Button>
          <Button
            type="text"
            icon={themeIcon}
            onClick={onCycleTheme}
            data-testid="pm-theme-toggle"
            title={themeToggleTitle(themeMode)}
            aria-label={themeToggleTitle(themeMode)}
          />
          <Button type="text" icon={<LogoutOutlined />} onClick={onLogout} data-testid="header-logout" aria-label="登出">
            {isMobile ? null : '登出'}
          </Button>
        </Space>
      </Flex>
    </Layout.Header>
  );
}

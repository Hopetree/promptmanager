import {
  ApiOutlined,
  AppstoreOutlined,
  ArrowLeftOutlined,
  DatabaseOutlined,
  DesktopOutlined,
  KeyOutlined,
  LogoutOutlined,
  MessageOutlined,
  MenuOutlined,
  MoonOutlined,
  RobotOutlined,
  SettingOutlined,
  SunOutlined,
  ToolOutlined,
} from '@ant-design/icons';
import { App as AntdApp, Button, Drawer, Flex, Grid, Layout, Menu, Space, Typography, theme } from 'antd';
import type { MenuProps } from 'antd';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { api } from '../api';
import { themeToggleTitle, type ThemeMode } from '../theme-mode';
import {
  DataPanel,
  MCPPanel,
  ModelPanel,
  OverviewPanel,
  SystemPanel,
  TokensPanel,
} from './AdminPanels';
import ConversationManagementPanel from './AdminConversations';
import ChatPanel from './ChatPanel';

interface AdminViewProps {
  themeMode: ThemeMode;
  onCycleTheme: () => void;
  onSignedOut: () => void;
  onBack: () => void;
}

type SectionKey = 'overview' | 'ai' | 'conversations' | 'model' | 'mcp' | 'tokens' | 'data' | 'system';

const SECTION_META: Record<SectionKey, { title: string; subtitle: string }> = {
  overview: { title: '管理概览', subtitle: '平台资源、MCP 与大模型能力一览' },
  ai: { title: 'AI 助手', subtitle: '通过对话创建、更新和管理提示词 / 文件夹 / 标签 / 版本；破坏性操作会二次确认' },
  conversations: { title: 'AI 会话管理', subtitle: '全局查看与清理 AI 对话会话，并配置自动保留策略' },
  model: { title: '模型配置', subtitle: '配置 OpenAI 兼容的大模型接口，供 AI 助手调用' },
  mcp: { title: 'MCP 接入', subtitle: '查看完整 MCP 功能清单、权限要求与客户端接入配置' },
  tokens: { title: 'API 令牌', subtitle: '为脚本、CLI 与 MCP 客户端创建只读或读写令牌' },
  data: { title: '数据与同步', subtitle: '导入导出全量备份，或手动同步到 GitHub 私有仓库' },
  system: { title: '系统信息', subtitle: '运行状态、账号安全与命令行维护' },
};

export default function AdminView({ themeMode, onCycleTheme, onSignedOut, onBack }: AdminViewProps) {
  const { message } = AntdApp.useApp();
  const { token } = theme.useToken();
  const screens = Grid.useBreakpoint();
  const isMobile = screens.md === undefined ? window.innerWidth < 768 : !screens.md;
  const [section, setSection] = useState<SectionKey>(() => {
    const hash = window.location.hash.replace(/^#/, '');
    const allowed: SectionKey[] = ['overview', 'ai', 'conversations', 'model', 'mcp', 'tokens', 'data', 'system'];
    return (allowed as string[]).includes(hash) ? (hash as SectionKey) : 'overview';
  });
  const [menuOpen, setMenuOpen] = useState(false);

  useEffect(() => {
    const onHash = (): void => {
      const hash = window.location.hash.replace(/^#/, '');
      const allowed: SectionKey[] = ['overview', 'ai', 'conversations', 'model', 'mcp', 'tokens', 'data', 'system'];
      if ((allowed as string[]).includes(hash)) setSection(hash as SectionKey);
    };
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);

  const handleUnauthorized = useCallback((): void => {
    message.warning('会话已失效，请重新登录');
    onSignedOut();
  }, [message, onSignedOut]);

  const navigate = useCallback((next: string): void => {
    setSection(next as SectionKey);
    window.history.replaceState(null, '', `/admin#${next}`);
    setMenuOpen(false);
  }, []);

  const logout = useCallback((): void => {
    void (async () => {
      try {
        await api.logout();
      } catch {
        /* 登出失败也回登录页 */
      }
      onSignedOut();
    })();
  }, [onSignedOut]);

  const items: MenuProps['items'] = useMemo(
    () => [
      { key: 'overview', icon: <AppstoreOutlined />, label: '管理概览' },
      { key: 'ai', icon: <RobotOutlined />, label: 'AI 助手' },
      { key: 'conversations', icon: <MessageOutlined />, label: 'AI 会话管理' },
      { key: 'model', icon: <SettingOutlined />, label: '模型配置' },
      { key: 'mcp', icon: <ApiOutlined />, label: 'MCP 接入' },
      { key: 'tokens', icon: <KeyOutlined />, label: 'API 令牌' },
      { key: 'data', icon: <DatabaseOutlined />, label: '数据与同步' },
      { type: 'divider' },
      { key: 'system', icon: <ToolOutlined />, label: '系统信息' },
    ],
    [],
  );

  const menu = (
    <Menu
      mode="inline"
      selectedKeys={[section]}
      items={items}
      onClick={({ key }) => navigate(key)}
      style={{ borderInlineEnd: 'none', background: 'transparent' }}
    />
  );

  const themeIcon =
    themeMode === 'light' ? <SunOutlined /> : themeMode === 'dark' ? <MoonOutlined /> : <DesktopOutlined />;

  const meta = SECTION_META[section];
  const isAiSection = section === 'ai';

  return (
    <Layout
      style={
        isAiSection
          ? { height: '100dvh', minHeight: '100dvh', overflow: 'hidden' }
          : { minHeight: '100vh' }
      }
    >
      <Layout.Header
        className="pm-shell-header"
        style={{
          background: token.colorBgContainer,
          borderBottom: `1px solid ${token.colorBorderSecondary}`,
          display: 'flex',
          alignItems: 'center',
          paddingInline: isMobile ? 8 : 16,
          position: 'sticky',
          top: 0,
          zIndex: 20,
          flex: '0 0 auto',
        }}
      >
        <Flex align="center" justify="space-between" gap={8} style={{ width: '100%', lineHeight: 1.4 }}>
          <Flex align="center" gap={8} style={{ minWidth: 0 }}>
            {isMobile && (
              <Button type="text" icon={<MenuOutlined />} onClick={() => setMenuOpen(true)} aria-label="打开菜单" />
            )}
            <img src="/promptmanager-icon.svg" width={26} height={26} alt="" className="pm-brand-mark" />
            <Typography.Text strong style={{ fontSize: 16, whiteSpace: 'nowrap' }}>
              管理后台
            </Typography.Text>
          </Flex>
          <Space size={4}>
            <Button icon={<ArrowLeftOutlined />} onClick={onBack} data-testid="header-admin-back">
              {isMobile ? null : '返回工作台'}
            </Button>
            <Button
              type="text"
              icon={themeIcon}
              onClick={onCycleTheme}
              title={themeToggleTitle(themeMode)}
              aria-label={themeToggleTitle(themeMode)}
            />
            <Button type="text" icon={<LogoutOutlined />} onClick={logout} data-testid="header-admin-logout">
              {isMobile ? null : '登出'}
            </Button>
          </Space>
        </Flex>
      </Layout.Header>

      <Layout
        style={{
          background: 'transparent',
          ...(isAiSection ? { flex: '1 1 auto', minHeight: 0, overflow: 'hidden' } : {}),
        }}
      >
        {!isMobile && (
          <Layout.Sider
            width={224}
            style={{
              background: token.colorBgContainer,
              borderInlineEnd: `1px solid ${token.colorBorderSecondary}`,
              paddingTop: 12,
              position: 'sticky',
              top: 64,
              height: 'calc(100vh - 64px)',
              flex: '0 0 auto',
            }}
          >
            {menu}
          </Layout.Sider>
        )}
        <Layout.Content
          style={{
            padding: isMobile ? 12 : 24,
            minWidth: 0,
            ...(isAiSection
              ? { display: 'flex', flexDirection: 'column', minHeight: 0, overflow: 'hidden' }
              : {}),
          }}
        >
          <Flex
            vertical
            gap={16}
            style={{
              maxWidth: 1360,
              margin: '0 auto',
              ...(isAiSection ? { width: '100%', flex: '1 1 auto', minHeight: 0 } : {}),
            }}
          >
            <Flex vertical gap={2} style={{ flexShrink: 0 }}>
              <Typography.Title level={4} style={{ margin: 0 }}>
                {meta.title}
              </Typography.Title>
              <Typography.Text type="secondary" style={{ fontSize: 13 }}>
                {meta.subtitle}
              </Typography.Text>
            </Flex>

            {section === 'overview' && <OverviewPanel onNavigate={navigate} onUnauthorized={handleUnauthorized} />}
            {section === 'ai' && (
              <ChatPanel
                onUnauthorized={handleUnauthorized}
                onOpenModelConfig={() => navigate('model')}
              />
            )}
            {section === 'conversations' && <ConversationManagementPanel onUnauthorized={handleUnauthorized} />}
            {section === 'model' && <ModelPanel onUnauthorized={handleUnauthorized} onOpenAI={() => navigate('ai')} />}
            {section === 'mcp' && <MCPPanel onUnauthorized={handleUnauthorized} />}
            {section === 'tokens' && <TokensPanel onUnauthorized={handleUnauthorized} />}
            {section === 'data' && <DataPanel />}
            {section === 'system' && <SystemPanel onSignedOut={onSignedOut} />}
          </Flex>
        </Layout.Content>
      </Layout>

      {isMobile && (
        <Drawer
          open={menuOpen}
          onClose={() => setMenuOpen(false)}
          placement="left"
          width={260}
          title="管理菜单"
          styles={{ body: { padding: 8 } }}
        >
          {menu}
        </Drawer>
      )}
    </Layout>
  );
}

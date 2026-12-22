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
import { App as AntdApp, Button, Drawer, Flex, Grid, Layout, Menu, Space, Typography } from 'antd';
import type { MenuProps } from 'antd';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { api } from '../api';
import { themeToggleTitle, type ThemeMode } from '../theme-mode';
import {
  DataPanel,
  MCPPanel,
  OverviewPanel,
  SystemPanel,
  TokensPanel,
} from './AdminPanels';
import ConversationManagementPanel from './AdminConversations';
import ChatPanel from './ChatPanel';
import { ModelPanel } from './ModelPanel';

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
  model: { title: '模型配置', subtitle: '统一配置默认温度与允许范围，按渠道管理接口协议、启用状态与模型；对话内可切换已启用渠道的模型并调整温度' },
  mcp: { title: 'MCP 接入', subtitle: '查看完整 MCP 功能清单、权限要求与客户端接入配置' },
  tokens: { title: 'API 令牌', subtitle: '为脚本、CLI 与 MCP 客户端创建只读或读写令牌' },
  data: { title: '数据与同步', subtitle: '导入导出全量备份，或手动同步到 GitHub 私有仓库' },
  system: { title: '系统信息', subtitle: '运行状态、账号安全与命令行维护' },
};

export default function AdminView({ themeMode, onCycleTheme, onSignedOut, onBack }: AdminViewProps) {
  const { message } = AntdApp.useApp();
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
      className="pm-admin-shell"
      style={
        isAiSection
          ? { height: '100dvh', minHeight: '100dvh', overflow: 'hidden', background: 'transparent' }
          : { minHeight: '100vh', background: 'transparent' }
      }
    >
      <Layout.Header className="pm-shell-header pm-admin-header" style={{ height: 56, lineHeight: 1.4, paddingInline: isMobile ? 10 : 18, background: 'transparent', borderBottom: 'none', position: 'sticky', top: 0, zIndex: 20, flex: '0 0 auto' }}>
        <Flex align="center" justify="space-between" gap={8} className="pm-admin-header-inner">
          <Flex align="center" gap={8} style={{ minWidth: 0 }}>
            {isMobile && (
              <Button type="text" className="pm-nav-icon-btn" icon={<MenuOutlined />} onClick={() => setMenuOpen(true)} aria-label="打开菜单" />
            )}
            <span className="pm-brand" role="button" tabIndex={0} onClick={onBack}>
              <img src="/promptmanager-icon.svg" width={30} height={30} alt="" className="pm-brand-mark" />
              <Typography.Text strong className="pm-brand-text">
                PromptM
              </Typography.Text>
            </span>
            <span className="pm-admin-brand-tag">管理后台</span>
          </Flex>
          <Space size={6}>
            <Button
              icon={<ArrowLeftOutlined />}
              onClick={onBack}
              data-testid="header-admin-back"
              className="pm-admin-back-btn"
              aria-label="返回工作台"
              title="返回工作台"
            >
              {isMobile ? null : '返回工作台'}
            </Button>
            <Button
              type="text"
              className="pm-nav-icon-btn"
              icon={themeIcon}
              onClick={onCycleTheme}
              title={themeToggleTitle(themeMode)}
              aria-label={themeToggleTitle(themeMode)}
            />
            <Button
              type="text"
              icon={<LogoutOutlined />}
              onClick={logout}
              data-testid="header-admin-logout"
              className="pm-nav-icon-btn"
              aria-label="登出"
              title="登出"
            >
              {isMobile ? null : '登出'}
            </Button>
          </Space>
        </Flex>
      </Layout.Header>

      <Layout
        className={isAiSection ? 'pm-admin-body pm-admin-body-ai' : 'pm-admin-body'}
        style={{
          background: 'transparent',
          ...(isAiSection ? { flex: '1 1 auto', minHeight: 0, overflow: 'hidden' } : {}),
        }}
      >
        {!isMobile && (
          <Layout.Sider
            width={224}
            className="pm-admin-sider"
            style={{
              background: 'transparent',
              flex: '0 0 auto',
            }}
          >
            <div className="pm-admin-menu-card">
              <div className="pm-admin-menu-title">工作台导航</div>
              {menu}
            </div>
          </Layout.Sider>
        )}
        <Layout.Content
          className="pm-admin-content"
          style={{
            padding: 0,
            minWidth: 0,
            ...(isAiSection
              ? { display: 'flex', flexDirection: 'column', minHeight: 0, overflow: 'hidden' }
              : {}),
          }}
        >
          <div
            className="pm-admin-content-inner"
            style={
              isAiSection
                ? { display: 'flex', flexDirection: 'column', flex: '1 1 auto', minHeight: 0, gap: 14 }
                : undefined
            }
          >
            <div className="pm-admin-page-head" style={{ flexShrink: 0 }}>
              <div>
                <div className="pm-admin-eyebrow">ADMIN CONSOLE</div>
                <Typography.Title level={4} className="pm-admin-page-title">
                  {meta.title}
                </Typography.Title>
                <Typography.Text className="pm-admin-page-subtitle">{meta.subtitle}</Typography.Text>
              </div>
            </div>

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
          </div>
        </Layout.Content>
      </Layout>

      {isMobile && (
        <Drawer
          rootClassName="pm-drawer"
          open={menuOpen}
          onClose={() => setMenuOpen(false)}
          placement="left"
          width={260}
          title="管理菜单"
          styles={{ body: { padding: 8, background: 'transparent' } }}
        >
          {menu}
        </Drawer>
      )}
    </Layout>
  );
}

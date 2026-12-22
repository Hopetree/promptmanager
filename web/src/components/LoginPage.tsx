import { Alert, App as AntdApp, Button, Flex, Form, Input, Typography } from 'antd';
import { useEffect, useState } from 'react';
import { api, describeError } from '../api';

interface LoginPageProps {
  onSuccess: (username: string) => void;
}

interface LoginForm {
  username: string;
  password: string;
}

/**
 * 登录页（Lumen）：极光淡彩背景 + 居中玻璃卡片。
 * 表单不得有任何初始值或默认账号名提示；版本号来自 /healthz，失败时显示 PromptM。
 */
export default function LoginPage({ onSuccess }: LoginPageProps) {
  const { message } = AntdApp.useApp();
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [version, setVersion] = useState<string | null>(null);

  useEffect(() => {
    let alive = true;
    void api
      .healthz()
      .then((result) => {
        if (alive && result.version !== '') setVersion(result.version);
      })
      .catch(() => {
        /* 版本信息只是装饰，失败不影响登录 */
      });
    return () => {
      alive = false;
    };
  }, []);

  const submit = async (values: LoginForm): Promise<void> => {
    setSubmitting(true);
    setError(null);
    try {
      const result = await api.login(values.username, values.password);
      message.success(`欢迎回来，${result.username}`);
      onSuccess(result.username);
    } catch (caught) {
      setError(describeError(caught));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Flex className="pm-login-page" vertical align="center" justify="center" data-testid="pm-login">
      <div className="pm-login-aurora" aria-hidden="true">
        <i />
        <i />
        <i />
      </div>
      <div className="pm-login-card">
        <div className="pm-login-logo-wrap">
          <img
            src="/promptmanager-icon.svg"
            width={46}
            height={46}
            alt=""
            aria-hidden="true"
            className="pm-brand-art pm-login-logo"
            data-testid="pm-brand-art-login"
          />
        </div>
        <Typography.Title level={1} className="pm-login-title">
          PromptM
        </Typography.Title>
        <p className="pm-login-tagline">
          轻量、自托管、数据自持的 Prompt 管理器。
          <br />
          一个进程，一个数据库文件，你的提示词资产只属于你。
        </p>

        {error !== null && <Alert type="error" showIcon message={error} className="pm-login-error" />}

        <Form<LoginForm> layout="vertical" requiredMark={false} onFinish={(values) => void submit(values)} className="pm-login-form">
          <Form.Item name="username" label="用户名" rules={[{ required: true, message: '请输入用户名' }]}>
            <Input placeholder="请输入用户名" autoComplete="username" size="large" />
          </Form.Item>
          <Form.Item name="password" label="口令" rules={[{ required: true, message: '请输入口令' }]}>
            <Input.Password placeholder="请输入口令" autoComplete="current-password" size="large" />
          </Form.Item>
          <Form.Item className="pm-login-submit-item">
            <Button
              type="primary"
              htmlType="submit"
              size="large"
              block
              loading={submitting}
              className="pm-login-submit"
              aria-label="登录"
            >
              进入工作台 →
            </Button>
          </Form.Item>
        </Form>

        <div className="pm-login-foot">
          <span>
            <span className="pm-online-dot" />
            自托管 · MCP 就绪
          </span>
          <span>{version === null ? 'PromptM' : `v${version} · MIT`}</span>
        </div>
      </div>
    </Flex>
  );
}

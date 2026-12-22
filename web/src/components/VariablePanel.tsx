import { CopyOutlined, ThunderboltOutlined } from '@ant-design/icons';
import { App as AntdApp, Alert, Button, Card, Flex, Form, Input, Space, Tag } from 'antd';
import { useEffect, useState } from 'react';
import { api, ApiError, describeError } from '../api';
import { useLatestRequests } from '../use-latest-requests';
import { writeClipboard } from '../use-copy';
import type { RenderResult } from '../types';
import { ErrorState, LoadingState } from './States';

interface VariablePanelProps {
  /** null（或无效 id）= 这条还没保存（新建草稿）→ 不请求服务端，显示占位 */
  promptId: number | null;
  onUnauthorized: () => void;
}

/** 变量填值面板：`/variables` 取变量与默认值 → 填值 → `/render` 出成品 → 一键复制。 */
export default function VariablePanel({ promptId, onUnauthorized }: VariablePanelProps) {
  const { message } = AntdApp.useApp();
  const req = useLatestRequests();
  const validPromptId = promptId !== null && promptId > 0 ? promptId : null;
  const [variables, setVariables] = useState<string[] | null>(null);
  const [defaults, setDefaults] = useState<Record<string, string>>({});
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [rendering, setRendering] = useState(false);
  const [result, setResult] = useState<RenderResult | null>(null);
  const [form] = Form.useForm<Record<string, string>>();

  useEffect(() => {
    req.begin('render');
    setRendering(false);
    setResult(null);
    if (validPromptId === null) {
      req.begin('variables');
      setVariables([]);
      setDefaults({});
      setLoading(false);
      setLoadError(null);
      return;
    }
    const seq = req.begin('variables');
    setLoading(true);
    setLoadError(null);
    form.resetFields();
    void (async () => {
      try {
        const response = await api.variables(validPromptId);
        if (!req.isLatest('variables', seq)) return;
        setVariables(response.variables);
        setDefaults(response.defaults ?? {});
      } catch (error) {
        if (!req.isLatest('variables', seq)) return;
        if (error instanceof ApiError && error.status === 401) {
          onUnauthorized();
          return;
        }
        const text = describeError(error);
        setLoadError(text);
        message.error(text);
        setVariables(null);
      } finally {
        if (req.isLatest('variables', seq)) setLoading(false);
      }
    })();
  }, [form, message, onUnauthorized, req, validPromptId]);

  const render = async (): Promise<void> => {
    if (validPromptId === null) return;
    const seq = req.begin('render');
    const values = form.getFieldsValue();
    setRendering(true);
    try {
      // 只提交非空值：空串会被当成"未提供"，服务端回落默认值或原样保留并列入 missing
      const filled: Record<string, string> = {};
      for (const [key, value] of Object.entries(values)) {
        if (typeof value === 'string' && value !== '') filled[key] = value;
      }
      const response = await api.render(validPromptId, filled);
      if (!req.isLatest('render', seq)) return;
      setResult(response);
    } catch (error) {
      if (!req.isLatest('render', seq)) return;
      if (error instanceof ApiError && error.status === 401) {
        onUnauthorized();
        return;
      }
      message.error(describeError(error));
    } finally {
      if (req.isLatest('render', seq)) setRendering(false);
    }
  };

  const copy = async (text: string, label: string): Promise<void> => {
    const ok = await writeClipboard(text);
    if (ok) message.success(`已复制${label}`);
    else message.warning('浏览器拒绝了剪贴板访问，请手动选中复制');
  };

  if (loading) {
    return <LoadingState rows={3} label="正在提取变量…" />;
  }

  if (validPromptId === null) {
    return <Alert type="info" showIcon message="保存后可以在这里填变量并渲染。" />;
  }

  if (variables === null) {
    return <ErrorState message={loadError === null ? '变量读取失败' : `变量读取失败：${loadError}`} />;
  }

  if (variables.length === 0) {
    return <Alert type="info" showIcon message="这条 prompt 没有 {{变量}}，可直接使用。" />;
  }

  const missing = result?.missing ?? [];

  return (
    <Space direction="vertical" size={12} style={{ width: '100%' }}>
      <div className="pm-var-panel-hint">填好变量后点击「渲染」，留空的变量会保留占位符</div>
      <Form form={form} layout="vertical" onFinish={() => void render()} className="pm-var-panel-form">
        {variables.map((name) => (
          <Form.Item
            key={name}
            name={name}
            label={defaults[name] !== undefined ? `${name}（可留空）` : name}
            style={{ marginBottom: 8 }}
          >
            <Input.TextArea
              autoSize={{ minRows: 1, maxRows: 10 }}
              placeholder={defaults[name] !== undefined ? `留空则用默认值：${defaults[name]}` : `{{${name}}} 的值`}
              data-testid={`var-${name}`}
            />
          </Form.Item>
        ))}
        <Flex gap={8} wrap>
          <Button type="primary" size="small" icon={<ThunderboltOutlined />} htmlType="submit" loading={rendering} data-testid="render-submit">
            渲染
          </Button>
          <Button
            size="small"
            onClick={() => {
              form.resetFields();
              setResult(null);
            }}
          >
            清空填值
          </Button>
        </Flex>
      </Form>

      {result !== null && (
        <>
          {missing.length > 0 && (
            <Alert
              type="warning"
              showIcon
              message={
                <Space size={4} wrap>
                  未提供值的变量会原样保留：
                  {missing.map((name) => (
                    <Tag key={name} color="orange">
                      {name}
                    </Tag>
                  ))}
                </Space>
              }
            />
          )}

          <Card
            size="small"
            title="渲染结果 · 用户提示词"
            extra={
              <Button size="small" icon={<CopyOutlined />} onClick={() => void copy(result.user_prompt, '用户提示词')} data-testid="copy-user">
                复制
              </Button>
            }
          >
            <Input.TextArea
              value={result.user_prompt}
              readOnly
              autoSize={{ minRows: 2, maxRows: 14 }}
              placeholder="（空）"
              style={{ fontFamily: 'monospace' }}
            />
          </Card>
        </>
      )}
    </Space>
  );
}

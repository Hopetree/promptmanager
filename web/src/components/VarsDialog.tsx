import { CopyOutlined, DownloadOutlined, ThunderboltOutlined } from '@ant-design/icons';
import { Alert, Button, Checkbox, Flex, Form, Input, Modal, Space, Spin, Tag, Typography, theme } from 'antd';
import { useCallback, useEffect, useRef, useState } from 'react';
import { api, describeError } from '../api';
import {
  filledValues,
  hasAnyFilled,
  missingVariables,
  previewRender,
  readRememberedVars,
  removeRememberedVars,
  varsDialogTitle,
  varsFormValues,
  writeRememberedVars,
} from '../pure';
import type { Prompt } from '../types';

interface VarsDialogProps {
  /** 待填值的条目；null = 对话框关闭 */
  prompt: Prompt | null;
  busy: boolean;
  onCancel: () => void;
  /** 点「复制结果」：由调用方走服务端 /render 并写剪贴板 */
  onConfirm: (prompt: Prompt, values: Record<string, string>) => void;
  /** 兼容旧调用：复制弹窗不再提供导出按钮，导出使用 mode="export" 弹窗 */
  onExportWithValues?: (prompt: Prompt, values: Record<string, string>) => void;
  /** 取消/勾选「记住变量值」⇒ 调用方 PUT 服务端字段并同步本地视图 */
  onRememberChange?: (prompt: Prompt, remember: boolean) => void;
  /** copy = 填值后复制；export = 填值后下载 .md */
  mode?: 'copy' | 'export';
  /** export 模式：跳过填值，直接导出保留 {{变量}} 的原始模板 */
  onExportSource?: () => void;
}

/** 填变量对话框：变量值支持多行代码片段、默认值、CRLF 归一（由统一语法实现）。 */
export default function VarsDialog({
  prompt,
  busy,
  onCancel,
  onConfirm,
  onRememberChange,
  mode = 'copy',
  onExportSource,
}: VarsDialogProps) {
  const { token } = theme.useToken();
  const [form] = Form.useForm<Record<string, string>>();
  const [variables, setVariables] = useState<string[] | null>(null);
  const [defaults, setDefaults] = useState<Record<string, string>>({});
  const [error, setError] = useState<string | null>(null);
  const [values, setValues] = useState<Record<string, string>>({});
  const [remember, setRemember] = useState(true);
  const loadingIdRef = useRef<number | null>(null);
  const loadedIdRef = useRef<number | null>(null);

  const load = useCallback(
    async (target: Prompt): Promise<void> => {
      loadingIdRef.current = target.id;
      setVariables(null);
      setDefaults({});
      setError(null);
      const wantsMemory = target.remember_variables ?? true;
      setRemember(wantsMemory);
      try {
        const response = await api.variables(target.id);
        if (loadingIdRef.current !== target.id) return;
        // 不记住就绝不预填（读都不读）
        const remembered = wantsMemory ? readRememberedVars(target.id) : {};
        const initial = filledValues(response.variables, remembered);
        setVariables(response.variables);
        setDefaults(response.defaults ?? {});
        setValues(initial);
        form.setFieldsValue(varsFormValues(response.variables, initial));
      } catch (caught) {
        if (loadingIdRef.current === target.id) setError(describeError(caught));
      }
    },
    [form],
  );

  // 只在换了一条 prompt 时加载；同一条的属性更新（收藏/记住开关）不得重置用户已填值。
  useEffect(() => {
    if (prompt === null) {
      loadedIdRef.current = null;
      loadingIdRef.current = null;
      return;
    }
    if (loadedIdRef.current === prompt.id) return;
    loadedIdRef.current = prompt.id;
    void load(prompt);
  }, [load, prompt]);

  if (prompt === null) return null;

  const preview = previewRender(prompt.user_prompt, values);
  const missing = missingVariables(variables ?? [], values, defaults);

  const toggleRemember = (next: boolean): void => {
    setRemember(next);
    if (!next) removeRememberedVars(prompt.id);
    onRememberChange?.(prompt, next);
  };

  const confirm = (): void => {
    if (remember) writeRememberedVars(prompt.id, values);
    else removeRememberedVars(prompt.id);
    onConfirm(prompt, values);
  };

  const clear = (): void => {
    form.resetFields();
    setValues({});
    removeRememberedVars(prompt.id);
  };

  return (
    <Modal
      open
      onCancel={onCancel}
      width={760}
      title={varsDialogTitle(remember, mode)}
      styles={{ body: { paddingTop: 8, minHeight: 360, maxHeight: 'calc(100vh - 240px)', overflowY: 'auto' } }}
      footer={
        <Flex justify="space-between" align="center" gap={8} wrap>
          <Typography.Text
            style={{
              fontSize: 12,
              flex: '1 1 200px',
              color: missing.length === 0 ? token.colorTextTertiary : token.colorWarning,
            }}
          >
            <span data-testid="pm-vars-missing">
              {missing.length === 0
                ? mode === 'export'
                  ? '未填 0 个 · 已填全，可直接导出'
                  : '未填 0 个 · 已填全，可直接复制'
                : mode === 'export'
                  ? `未填 ${String(missing.length)} 个（预览与导出文件里保留原样占位符）`
                  : `未填 ${String(missing.length)} 个（预览与复制结果里保留原样占位符）`}
            </span>
          </Typography.Text>
          <Space style={{ marginInlineStart: 'auto' }}>
            <Button onClick={clear} disabled={!hasAnyFilled(values)} data-testid="pm-vars-clear">
              清空
            </Button>
            <Button onClick={onCancel}>取消</Button>
            <Button
              type="primary"
              icon={mode === 'export' ? <DownloadOutlined /> : <CopyOutlined />}
              loading={busy}
              onClick={confirm}
              data-testid="pm-vars-confirm"
            >
              {mode === 'export' ? '导出 .md' : '复制结果'}
            </Button>
          </Space>
        </Flex>
      }
    >
      <Flex vertical gap={12} data-testid="pm-vars-dialog">
        <Typography.Text style={{ fontSize: 12, color: token.colorTextTertiary }}>
          {prompt.title === '' ? '(无标题)' : prompt.title} · <span className="pm-mono">#{String(prompt.id)}</span>
        </Typography.Text>

        <Flex align="center" justify="space-between" gap={8} wrap>
          <Checkbox
            checked={remember}
            disabled={variables === null}
            onChange={(event) => toggleRemember(event.target.checked)}
            data-testid="pm-vars-remember"
          >
            记住这些变量值（下次自动填充）
          </Checkbox>
          {mode === 'export' && onExportSource !== undefined && (
            <Button
              type="link"
              size="small"
              icon={<DownloadOutlined />}
              onClick={onExportSource}
              data-testid="pm-vars-export-source"
              style={{ padding: 0, height: 'auto' }}
            >
              导出原始模板（保留变量）
            </Button>
          )}
        </Flex>

        {error !== null && <Alert type="error" showIcon message={error} />}

        {variables === null && error === null && (
          <Flex align="center" justify="center" style={{ padding: 24 }}>
            <Spin tip="正在读取变量…">
              <div style={{ width: 120, height: 40 }} />
            </Spin>
          </Flex>
        )}

        {variables !== null && (
          <>
            {variables.length === 0 && <Alert type="info" showIcon message="这条 prompt 没有变量，可直接复制结果。" />}
            <Form
              form={form}
              layout="vertical"
              onValuesChange={(_changed, all) => {
                setValues(filledValues(variables, all as Record<string, unknown>));
              }}
            >
              <Flex gap={12} wrap>
                {variables.map((name) => (
                  <Form.Item
                    key={name}
                    name={name}
                    label={defaults[name] !== undefined ? `${name}（可留空）` : name}
                    style={{ flex: '1 1 240px', minWidth: 200, marginBottom: 8 }}
                  >
                    <Input.TextArea
                      autoSize={{ minRows: 1, maxRows: 10 }}
                      placeholder={defaults[name] !== undefined ? `留空则用默认值：${defaults[name]}` : `{{${name}}} 的值`}
                      data-testid={`pm-var-input-${name}`}
                    />
                  </Form.Item>
                ))}
              </Flex>
            </Form>

            <div>
              <Flex align="center" gap={8} style={{ marginBottom: 6 }}>
                <ThunderboltOutlined style={{ color: token.colorPrimary }} />
                <Typography.Text style={{ fontSize: 12, fontWeight: 600 }}>实时预览</Typography.Text>
                {missing.length === 0 ? (
                  <Tag color="green" style={{ marginInlineStart: 'auto' }}>
                    变量已全部替换
                  </Tag>
                ) : (
                  <Tag color="orange" style={{ marginInlineStart: 'auto' }}>
                    {missing.join(' / ')} 未填
                  </Tag>
                )}
              </Flex>
              <div
                data-testid="pm-vars-preview"
                className="pm-mono"
                style={{
                  maxHeight: 280,
                  overflowY: 'auto',
                  whiteSpace: 'pre-wrap',
                  wordBreak: 'break-word',
                  padding: 12,
                  borderRadius: token.borderRadius,
                  border: `1px solid ${token.colorBorderSecondary}`,
                  background: token.colorFillQuaternary,
                  fontSize: 12,
                }}
              >
                {preview}
              </div>
            </div>
          </>
        )}
      </Flex>
    </Modal>
  );
}

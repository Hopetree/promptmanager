import {
  ApiOutlined,
  CheckCircleOutlined,
  DeleteOutlined,
  EditOutlined,
  PlusOutlined,
  RobotOutlined,
  StarFilled,
  StarOutlined,
  SwapOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import {
  Alert,
  App as AntdApp,
  Button,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  Space,
  Switch,
  Tooltip,
  Typography,
} from 'antd';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { api, ApiError, describeError } from '../api';
import type {
  AssistantSettingsView,
  LLMChannelInput,
  LLMChannelView,
  LLMModelView,
  LLMProtocol,
  LLMTemperatureSettingsView,
  LLMTestResult,
} from '../types';
import { LoadingState } from './States';

interface ModelPanelProps {
  onUnauthorized: () => void;
  onOpenAI: () => void;
}

interface ChannelForm {
  name?: string;
  protocol: LLMProtocol;
  base_url: string;
  api_key?: string;
  enabled: boolean;
}

interface ModelForm {
  name?: string;
  model: string;
  temperature: number;
  temperature_custom: boolean;
  is_default: boolean;
}

interface TemperatureForm {
  default_temperature: number;
  min_temperature: number;
  max_temperature: number;
}

interface AssistantPromptForm {
  system_prompt: string;
  bound_prompt_template: string;
  general_suggestions: string;
  bound_suggestions: string;
}

interface ProtocolMeta {
  label: string;
  short: string;
  description: string;
  modelHint: string;
}

export const PROTOCOL_META: Record<LLMProtocol, ProtocolMeta> = {
  'openai-compatible': {
    label: 'OpenAI 兼容 · Chat Completions',
    short: 'OpenAI 兼容',
    description: '适用于 OpenAI、DeepSeek、通义千问、Moonshot、智谱、Ollama、OpenRouter 等兼容 /chat/completions 的服务。',
    modelHint: '例如 deepseek-chat / gpt-4o-mini / qwen-plus / qwen2.5:7b',
  },
  anthropic: {
    label: 'Anthropic Messages',
    short: 'Anthropic',
    description: '适用于 Claude 官方 API 及兼容 /v1/messages 协议的服务，使用 x-api-key 与 anthropic-version 请求头。',
    modelHint: '例如 claude-sonnet-4-5 / claude-opus-4-1',
  },
};

interface Preset {
  label: string;
  protocol: LLMProtocol;
  base: string;
}

const PRESETS: Preset[] = [
  { label: 'OpenAI', protocol: 'openai-compatible', base: 'https://api.openai.com/v1' },
  { label: 'DeepSeek', protocol: 'openai-compatible', base: 'https://api.deepseek.com/v1' },
  { label: '通义千问', protocol: 'openai-compatible', base: 'https://dashscope.aliyuncs.com/compatible-mode/v1' },
  { label: 'Moonshot', protocol: 'openai-compatible', base: 'https://api.moonshot.cn/v1' },
  { label: '智谱 GLM', protocol: 'openai-compatible', base: 'https://open.bigmodel.cn/api/paas/v4' },
  { label: 'Ollama 本地', protocol: 'openai-compatible', base: 'http://127.0.0.1:11434/v1' },
  { label: 'OpenRouter', protocol: 'openai-compatible', base: 'https://openrouter.ai/api/v1' },
  { label: 'Anthropic', protocol: 'anthropic', base: 'https://api.anthropic.com' },
];

function endpointPreview(protocol: LLMProtocol, rawBase: string): string {
  const base = rawBase.trim().replace(/\/+$/, '');
  if (protocol === 'anthropic') {
    if (base === '') return 'https://api.anthropic.com/v1/messages';
    if (base.endsWith('/messages')) return base;
    if (base.endsWith('/v1')) return `${base}/messages`;
    return `${base}/v1/messages`;
  }
  if (base === '') return 'https://api.example.com/v1/chat/completions';
  if (base.endsWith('/chat/completions')) return base;
  return `${base}/chat/completions`;
}

function channelKeyLabel(channel: LLMChannelView): string {
  if (!channel.api_key_set) return '未设置 API Key';
  return `API Key 尾号 ${channel.api_key_tail ?? '****'}`;
}

export function ModelPanel({ onUnauthorized, onOpenAI }: ModelPanelProps) {
  const { message } = AntdApp.useApp();
  const [channels, setChannels] = useState<LLMChannelView[]>([]);
  const [loading, setLoading] = useState(true);
  const [enabledBusyId, setEnabledBusyId] = useState<number | null>(null);
  const [testingId, setTestingId] = useState<number | null>(null);
  const [cardTestResults, setCardTestResults] = useState<Record<number, LLMTestResult>>({});

  const [channelForm] = Form.useForm<ChannelForm>();
  const [channelModalOpen, setChannelModalOpen] = useState(false);
  const [editingChannel, setEditingChannel] = useState<LLMChannelView | null>(null);
  const [savingChannel, setSavingChannel] = useState(false);

  const [modelForm] = Form.useForm<ModelForm>();
  const [modelModalOpen, setModelModalOpen] = useState(false);
  const [modelChannel, setModelChannel] = useState<LLMChannelView | null>(null);
  const [editingModel, setEditingModel] = useState<LLMModelView | null>(null);
  const [savingModel, setSavingModel] = useState(false);
  const [testingModel, setTestingModel] = useState(false);
  const [modelTestResult, setModelTestResult] = useState<LLMTestResult | null>(null);

  const [assistantForm] = Form.useForm<AssistantPromptForm>();
  const [assistantSettings, setAssistantSettings] = useState<AssistantSettingsView | null>(null);
  const [savingAssistant, setSavingAssistant] = useState(false);

  const [tempForm] = Form.useForm<TemperatureForm>();
  const [tempSettings, setTempSettings] = useState<LLMTemperatureSettingsView>({
    default_temperature: 0.2,
    min_temperature: 0,
    max_temperature: 2,
    updated_at: '',
  });
  const [savingTemp, setSavingTemp] = useState(false);

  const watchedChannelProtocol = Form.useWatch('protocol', channelForm) ?? 'openai-compatible';
  const watchedChannelBase = Form.useWatch('base_url', channelForm) ?? '';
  const watchedModelCustom = Form.useWatch('temperature_custom', modelForm) ?? false;

  const handleError = useCallback(
    (caught: unknown): void => {
      if (caught instanceof ApiError && caught.status === 401) {
        onUnauthorized();
        return;
      }
      void message.error(describeError(caught));
    },
    [message, onUnauthorized],
  );

  const applyAssistant = useCallback(
    (view: AssistantSettingsView): void => {
      setAssistantSettings(view);
      assistantForm.setFieldsValue({
        system_prompt: view.system_prompt,
        bound_prompt_template: view.bound_prompt_template,
        general_suggestions: view.general_suggestions.join('\n'),
        bound_suggestions: view.bound_suggestions.join('\n'),
      });
    },
    [assistantForm],
  );

  const loadChannels = useCallback(async (): Promise<void> => {
    const result = await api.llmChannels();
    setChannels(result.items);
  }, []);

  const applyTemperature = useCallback(
    (view: LLMTemperatureSettingsView): void => {
      setTempSettings(view);
      tempForm.setFieldsValue({
        default_temperature: view.default_temperature,
        min_temperature: view.min_temperature,
        max_temperature: view.max_temperature,
      });
    },
    [tempForm],
  );

  const load = useCallback(async (): Promise<void> => {
    setLoading(true);
    try {
      const [, assistantView, temperatureView] = await Promise.all([
        loadChannels(),
        api.assistantSettings(),
        api.llmTemperatureSettings(),
      ]);
      applyAssistant(assistantView);
      applyTemperature(temperatureView);
    } catch (caught) {
      handleError(caught);
    } finally {
      setLoading(false);
    }
  }, [applyAssistant, applyTemperature, handleError, loadChannels]);

  useEffect(() => {
    void load();
  }, [load]);

  const allModels = useMemo(() => channels.flatMap((channel) => channel.models), [channels]);
  const enabledModels = useMemo(
    () => allModels.filter((model) => model.channel_enabled),
    [allModels],
  );
  const defaultModel = useMemo(
    () => enabledModels.find((model) => model.is_default) ?? enabledModels[0] ?? null,
    [enabledModels],
  );
  const enabledChannelCount = channels.filter((channel) => channel.enabled).length;

  const openCreateChannel = (): void => {
    setEditingChannel(null);
    channelForm.setFieldsValue({
      name: '',
      protocol: 'openai-compatible',
      base_url: '',
      api_key: '',
      enabled: true,
    });
    setChannelModalOpen(true);
  };

  const openEditChannel = (channel: LLMChannelView): void => {
    setEditingChannel(channel);
    channelForm.setFieldsValue({
      name: channel.name,
      protocol: channel.protocol,
      base_url: channel.base_url,
      api_key: '',
      enabled: channel.enabled,
    });
    setChannelModalOpen(true);
  };

  const saveChannel = async (): Promise<void> => {
    setSavingChannel(true);
    try {
      const values = await channelForm.validateFields();
      const payload: LLMChannelInput = {
        name: values.name?.trim() ?? '',
        protocol: values.protocol,
        base_url: values.base_url.trim(),
        enabled: values.enabled,
        ...(values.api_key !== undefined && values.api_key.trim() !== ''
          ? { api_key: values.api_key.trim() }
          : {}),
      };
      if (editingChannel === null) {
        await api.createLLMChannel({ ...payload, api_key: values.api_key?.trim() ?? '' });
        void message.success('渠道已创建，接下来可以在渠道下添加模型');
      } else {
        await api.updateLLMChannel(editingChannel.id, payload);
        void message.success('渠道配置已更新');
      }
      setChannelModalOpen(false);
      setEditingChannel(null);
      await loadChannels();
    } catch (caught) {
      if (caught instanceof Error && 'errorFields' in caught) return;
      handleError(caught);
    } finally {
      setSavingChannel(false);
    }
  };

  const toggleChannelEnabled = async (channel: LLMChannelView, enabled: boolean): Promise<void> => {
    setEnabledBusyId(channel.id);
    try {
      await api.updateLLMChannel(channel.id, { enabled });
      void message.success(enabled ? `已启用渠道「${channel.name}」` : `已停用渠道「${channel.name}」`);
      await loadChannels();
    } catch (caught) {
      handleError(caught);
    } finally {
      setEnabledBusyId(null);
    }
  };

  const removeChannel = async (channel: LLMChannelView): Promise<void> => {
    try {
      await api.deleteLLMChannel(channel.id);
      void message.success(`已删除渠道「${channel.name}」`);
      await loadChannels();
    } catch (caught) {
      handleError(caught);
    }
  };

  const openCreateModel = (channel: LLMChannelView): void => {
    setModelChannel(channel);
    setEditingModel(null);
    setModelTestResult(null);
    modelForm.setFieldsValue({
      name: '',
      model: '',
      temperature: tempSettings.default_temperature,
      temperature_custom: false,
      is_default: allModels.length === 0,
    });
    setModelModalOpen(true);
  };

  const openEditModel = (channel: LLMChannelView, model: LLMModelView): void => {
    setModelChannel(channel);
    setEditingModel(model);
    setModelTestResult(null);
    modelForm.setFieldsValue({
      name: model.name,
      model: model.model,
      temperature: model.temperature,
      temperature_custom: model.temperature_custom,
      is_default: model.is_default,
    });
    setModelModalOpen(true);
  };

  const closeModelModal = (): void => {
    if (savingModel || testingModel) return;
    setModelModalOpen(false);
    setEditingModel(null);
    setModelChannel(null);
    setModelTestResult(null);
  };

  const saveModel = async (): Promise<void> => {
    if (modelChannel === null) return;
    setSavingModel(true);
    try {
      const values = await modelForm.validateFields();
      const customTemp = values.temperature_custom === true;
      if (
        customTemp &&
        (typeof values.temperature !== 'number' ||
          values.temperature < tempSettings.min_temperature ||
          values.temperature > tempSettings.max_temperature)
      ) {
        void message.error(
          `单独设置的温度必须在 ${String(tempSettings.min_temperature)} 到 ${String(tempSettings.max_temperature)} 之间`,
        );
        return;
      }
      const base = {
        name: values.name?.trim() ?? '',
        model: values.model.trim(),
        temperature: customTemp ? values.temperature : null,
        temperature_custom: customTemp,
        is_default: values.is_default,
      };
      if (editingModel === null) {
        await api.createLLMModel({ ...base, channel_id: modelChannel.id });
        void message.success(`模型已添加到「${modelChannel.name}」`);
      } else {
        await api.updateLLMModel(editingModel.id, base);
        void message.success('模型配置已更新');
      }
      setModelModalOpen(false);
      setEditingModel(null);
      setModelChannel(null);
      setModelTestResult(null);
      await loadChannels();
    } catch (caught) {
      if (caught instanceof Error && 'errorFields' in caught) return;
      handleError(caught);
    } finally {
      setSavingModel(false);
    }
  };

  const testModelForm = async (): Promise<void> => {
    if (modelChannel === null) return;
    setTestingModel(true);
    setModelTestResult(null);
    try {
      const values = await modelForm.validateFields();
      const testTemp = values.temperature_custom === true ? values.temperature : tempSettings.default_temperature;
      const result =
        editingModel === null
          ? await api.testLLMChannel(modelChannel.id, {
              model: values.model.trim(),
              temperature: testTemp,
            })
          : await api.testLLMModel(editingModel.id, {
              model: values.model.trim(),
              temperature: testTemp,
            });
      setModelTestResult(result);
    } catch (caught) {
      if (caught instanceof Error && 'errorFields' in caught) return;
      handleError(caught);
    } finally {
      setTestingModel(false);
    }
  };

  const testSavedModel = async (model: LLMModelView): Promise<void> => {
    setTestingId(model.id);
    try {
      const result = await api.testLLMModel(model.id);
      setCardTestResults((prev) => ({ ...prev, [model.id]: result }));
      if (result.ok) {
        void message.success(`${model.name} 连接成功${result.latency_ms === undefined ? '' : ` · ${String(result.latency_ms)} ms`}`);
      } else {
        void message.error(`${model.name} 连接失败：${result.message}`);
      }
    } catch (caught) {
      handleError(caught);
    } finally {
      setTestingId(null);
    }
  };

  const setDefaultModel = async (model: LLMModelView): Promise<void> => {
    try {
      await api.setDefaultLLMModel(model.id);
      void message.success(`已将「${model.name}」设为默认模型`);
      await loadChannels();
    } catch (caught) {
      handleError(caught);
    }
  };

  const removeModel = async (model: LLMModelView): Promise<void> => {
    try {
      await api.deleteLLMModel(model.id);
      void message.success(`已删除模型「${model.name}」`);
      await loadChannels();
    } catch (caught) {
      handleError(caught);
    }
  };

  const saveTemperature = async (): Promise<void> => {
    setSavingTemp(true);
    try {
      const values = await tempForm.validateFields();
      if (values.min_temperature >= values.max_temperature) {
        void message.error('最小温度必须小于最大温度');
        return;
      }
      if (
        values.default_temperature < values.min_temperature ||
        values.default_temperature > values.max_temperature
      ) {
        void message.error(
          `默认温度必须在 ${String(values.min_temperature)} 到 ${String(values.max_temperature)} 之间`,
        );
        return;
      }
      const view = await api.saveLLMTemperatureSettings({
        default_temperature: values.default_temperature,
        min_temperature: values.min_temperature,
        max_temperature: values.max_temperature,
      });
      applyTemperature(view);
      await loadChannels();
      void message.success('全局温度设置已保存（立即生效）');
    } catch (caught) {
      if (caught instanceof Error && 'errorFields' in caught) return;
      handleError(caught);
    } finally {
      setSavingTemp(false);
    }
  };

  const saveAssistant = async (): Promise<void> => {
    setSavingAssistant(true);
    try {
      const values = await assistantForm.validateFields();
      const splitLines = (raw: string): string[] =>
        raw
          .split(/\r?\n/)
          .map((line) => line.trim())
          .filter((line) => line !== '');
      const view = await api.saveAssistantSettings({
        system_prompt: values.system_prompt,
        bound_prompt_template: values.bound_prompt_template,
        general_suggestions: splitLines(values.general_suggestions),
        bound_suggestions: splitLines(values.bound_suggestions),
      });
      applyAssistant(view);
      void message.success('AI 助手设置已保存（立即生效）');
    } catch (caught) {
      if (caught instanceof Error && 'errorFields' in caught) return;
      handleError(caught);
    } finally {
      setSavingAssistant(false);
    }
  };

  const resetAssistantDefaults = (): void => {
    if (assistantSettings === null) return;
    assistantForm.setFieldsValue({
      system_prompt: assistantSettings.default_system_prompt,
      bound_prompt_template: assistantSettings.default_bound_prompt_template,
      general_suggestions: assistantSettings.default_general_suggestions.join('\n'),
      bound_suggestions: assistantSettings.default_bound_suggestions.join('\n'),
    });
    void message.info('已填入默认内容，点击「保存助手设置」后生效');
  };

  if (loading && channels.length === 0 && assistantSettings === null) {
    return <LoadingState rows={5} label="正在加载模型配置…" />;
  }

  const channelProtocol = (watchedChannelProtocol === 'anthropic' ? 'anthropic' : 'openai-compatible') as LLMProtocol;

  return (
    <div className="pm-admin-stack">
      <div className={`pm-model-hero ${defaultModel === null ? 'is-empty' : ''}`}>
        <div className="pm-model-hero-main">
          <div className="pm-model-hero-icon">
            <RobotOutlined />
          </div>
          <div style={{ minWidth: 0 }}>
            <div className="pm-model-hero-eyebrow">AI 助手当前默认模型</div>
            {defaultModel === null ? (
              <div className="pm-model-hero-title">还没有可用的模型</div>
            ) : (
              <div className="pm-model-hero-title">
                {defaultModel.name}
                <span className={`pm-protocol-badge ${defaultModel.protocol}`}>
                  {PROTOCOL_META[defaultModel.protocol]?.short ?? defaultModel.protocol}
                </span>
                {defaultModel.channel_name !== '' && defaultModel.channel_name !== defaultModel.name && (
                  <span className="pm-channel-hero-tag">{defaultModel.channel_name}</span>
                )}
              </div>
            )}
            <div className="pm-model-hero-desc">
              {defaultModel === null
                ? '先创建一个渠道（OpenAI 兼容或 Anthropic），再在渠道下添加模型；停用的渠道不会出现在 AI 对话框的模型选择中。'
                : `${defaultModel.model} · ${defaultModel.base_url} · 已启用 ${String(enabledChannelCount)} 个渠道`}
            </div>
          </div>
        </div>
        <div className="pm-model-hero-actions">
          <Button type="primary" icon={<RobotOutlined />} onClick={onOpenAI}>
            去 AI 对话
          </Button>
        </div>
      </div>

      <div className="pm-section-card pm-temp-settings-card">
        <div className="pm-section-head">
          <div>
            <div className="pm-section-eyebrow">Temperature Defaults</div>
            <h3 className="pm-section-title">全局温度设置</h3>
            <p className="pm-section-desc">
              先统一设置默认温度与允许的温度范围；模型未单独设置温度时跟随默认温度，单独设置时受该范围约束。
              AI 对话框的温度滑杆也使用这个范围，并可按会话临时调整。
            </p>
          </div>
          <Button type="primary" loading={savingTemp} onClick={() => void saveTemperature()}>
            保存温度设置
          </Button>
        </div>
        <Form<TemperatureForm> form={tempForm} layout="vertical" requiredMark={false} className="pm-temp-form">
          <div className="pm-temp-form-grid">
            <Form.Item
              label="默认温度"
              name="default_temperature"
              rules={[
                { required: true, message: '请填写默认温度' },
                {
                  validator: async (_rule, value: unknown) => {
                    if (typeof value !== 'number') return;
                    if (value < 0 || value > 2) throw new Error('默认温度必须在 0 到 2 之间');
                    return;
                  },
                },
              ]}
              extra={`未单独设置温度的模型使用此默认值（当前 ${String(tempSettings.default_temperature)}）。`}
            >
              <InputNumber min={0} max={2} step={0.1} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item
              label="最小温度"
              name="min_temperature"
              rules={[
                { required: true, message: '请填写最小温度' },
                {
                  validator: async (_rule, value: unknown) => {
                    if (typeof value !== 'number') return;
                    if (value < 0 || value > 2) throw new Error('最小温度必须在 0 到 2 之间');
                    const max = tempForm.getFieldValue('max_temperature');
                    if (typeof max === 'number' && value >= max) throw new Error('最小温度必须小于最大温度');
                    return;
                  },
                },
              ]}
              extra="滑杆与模型温度可设置的下限。"
            >
              <InputNumber min={0} max={2} step={0.1} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item
              label="最大温度"
              name="max_temperature"
              rules={[
                { required: true, message: '请填写最大温度' },
                {
                  validator: async (_rule, value: unknown) => {
                    if (typeof value !== 'number') return;
                    if (value < 0 || value > 2) throw new Error('最大温度必须在 0 到 2 之间');
                    const min = tempForm.getFieldValue('min_temperature');
                    if (typeof min === 'number' && value <= min) throw new Error('最大温度必须大于最小温度');
                    return;
                  },
                },
              ]}
              extra="滑杆与模型温度可设置的上限。"
            >
              <InputNumber min={0} max={2} step={0.1} style={{ width: '100%' }} />
            </Form.Item>
          </div>
          <div className="pm-temp-form-preview">
            <span>默认温度：<b className="pm-mono">{tempSettings.default_temperature.toFixed(1)}</b></span>
            <span>允许范围：<b className="pm-mono">{tempSettings.min_temperature.toFixed(1)} – {tempSettings.max_temperature.toFixed(1)}</b></span>
          </div>
        </Form>
      </div>

      <div className="pm-section-card">
        <div className="pm-section-head">
          <div>
            <div className="pm-section-eyebrow">Channels &amp; Models</div>
            <h3 className="pm-section-title">模型渠道</h3>
            <p className="pm-section-desc">
              渠道保存接口协议、Base URL 与 API Key，并支持启用 / 停用；一个渠道下可配置多个模型，
              每个模型可单独设置温度或跟随上方全局默认值。AI 对话框只显示已启用渠道及其下的模型，温度可在输入框下方随时调整。
            </p>
          </div>
          <Button type="primary" icon={<PlusOutlined />} onClick={openCreateChannel}>
            新建渠道
          </Button>
        </div>

        {channels.length === 0 ? (
          <div className="pm-empty-card">
            <div className="pm-empty-icon"><ApiOutlined /></div>
            <div className="pm-empty-title">还没有渠道配置</div>
            <div className="pm-empty-desc">支持 OpenAI 兼容接口（Chat Completions）与 Anthropic Messages 协议。</div>
            <Button type="primary" icon={<PlusOutlined />} onClick={openCreateChannel}>
              创建第一个渠道
            </Button>
          </div>
        ) : (
          <div className="pm-channel-list">
            {channels.map((channel) => {
              const meta = PROTOCOL_META[channel.protocol] ?? PROTOCOL_META['openai-compatible'];
              return (
                <div
                  key={channel.id}
                  className={`pm-channel-card protocol-${channel.protocol} ${channel.enabled ? '' : 'is-disabled'}`}
                >
                  <div className="pm-channel-head">
                    <div style={{ minWidth: 0 }}>
                      <div className="pm-channel-title-row">
                        <span className="pm-channel-name">{channel.name}</span>
                        <span className={`pm-protocol-badge ${channel.protocol}`}>{meta.short}</span>
                        <span className={`pm-channel-status ${channel.enabled ? 'is-on' : 'is-off'}`}>
                          {channel.enabled ? '已启用' : '已停用'}
                        </span>
                      </div>
                      <div className="pm-channel-meta">
                        <span className="pm-mono">{channel.base_url}</span>
                        <span>· {channelKeyLabel(channel)}</span>
                        <span>· {channel.models.length} 个模型</span>
                      </div>
                    </div>
                    <div className="pm-channel-actions">
                      <Tooltip title={channel.enabled ? '停用后，对话框不再显示该渠道及其模型' : '启用后，对话框可显示该渠道及其模型'}>
                        <span className="pm-channel-switch">
                          <Switch
                            size="small"
                            checked={channel.enabled}
                            loading={enabledBusyId === channel.id}
                            onChange={(checked) => void toggleChannelEnabled(channel, checked)}
                            data-testid={`channel-enabled-${String(channel.id)}`}
                            aria-label={`${channel.enabled ? '停用' : '启用'}渠道 ${channel.name}`}
                          />
                          <span>{channel.enabled ? '启用' : '停用'}</span>
                        </span>
                      </Tooltip>
                      <Tooltip title="编辑渠道">
                        <Button
                          type="text"
                          size="small"
                          icon={<EditOutlined />}
                          onClick={() => openEditChannel(channel)}
                          aria-label="编辑渠道"
                        />
                      </Tooltip>
                      <Popconfirm
                        title={`删除渠道「${channel.name}」？`}
                        description="渠道下的模型会一并删除，使用这些模型的会话将回退到默认模型。"
                        okText="删除"
                        cancelText="取消"
                        onConfirm={() => void removeChannel(channel)}
                      >
                        <Tooltip title="删除渠道">
                          <Button type="text" size="small" danger icon={<DeleteOutlined />} aria-label="删除渠道" />
                        </Tooltip>
                      </Popconfirm>
                    </div>
                  </div>

                  <div className="pm-channel-endpoint">
                    请求端点 <code>{endpointPreview(channel.protocol, channel.base_url)}</code>
                  </div>

                  <div className="pm-channel-models">
                    {channel.models.length === 0 ? (
                      <div className="pm-channel-empty">该渠道下还没有模型，点击下方「添加模型」开始配置。</div>
                    ) : (
                      channel.models.map((model) => {
                        const testResult = cardTestResults[model.id];
                        return (
                          <div
                            key={model.id}
                            className={`pm-channel-model-row ${model.is_default ? 'is-default' : ''}`}
                          >
                            <div className="pm-model-row-main">
                              <button
                                type="button"
                                className={`pm-model-star ${model.is_default ? 'is-active' : ''}`}
                                title={model.is_default ? '当前默认模型' : '设为默认模型'}
                                aria-label={model.is_default ? '当前默认模型' : '设为默认模型'}
                                disabled={model.is_default}
                                onClick={() => void setDefaultModel(model)}
                              >
                                {model.is_default ? <StarFilled /> : <StarOutlined />}
                              </button>
                              <div style={{ minWidth: 0 }}>
                                <div className="pm-model-row-name">
                                  {model.name}
                                  {model.is_default && (
                                    <span className="pm-default-badge"><StarFilled /> 默认</span>
                                  )}
                                </div>
                                <div className="pm-model-row-sub">
                                  <span className="pm-mono">{model.model}</span>
                                  <span>温度 {model.temperature}</span>
                                  <span className={`pm-temp-source ${model.temperature_custom ? 'is-custom' : ''}`}>
                                    {model.temperature_custom ? '单独设置' : '跟随默认'}
                                  </span>
                                </div>
                              </div>
                            </div>
                            <div className="pm-model-row-actions">
                              {testResult !== undefined && (
                                <span className={`pm-model-test-pill ${testResult.ok ? 'ok' : 'fail'}`} title={testResult.message}>
                                  {testResult.ok ? <CheckCircleOutlined /> : <ThunderboltOutlined />}
                                  {testResult.ok
                                    ? `成功${testResult.latency_ms === undefined ? '' : ` ${String(testResult.latency_ms)}ms`}`
                                    : '失败'}
                                </span>
                              )}
                              <Button
                                size="small"
                                icon={<SwapOutlined />}
                                loading={testingId === model.id}
                                onClick={() => void testSavedModel(model)}
                              >
                                测试
                              </Button>
                              <Button
                                size="small"
                                icon={<EditOutlined />}
                                onClick={() => openEditModel(channel, model)}
                              >
                                编辑
                              </Button>
                              <Popconfirm
                                title={`删除模型「${model.name}」？`}
                                description={model.is_default ? '这是默认模型，删除后会自动将其它可用模型设为默认。' : '删除后使用该模型的会话会回退到默认模型。'}
                                okText="删除"
                                cancelText="取消"
                                onConfirm={() => void removeModel(model)}
                              >
                                <Tooltip title="删除模型">
                                  <Button size="small" type="text" danger icon={<DeleteOutlined />} aria-label="删除模型" />
                                </Tooltip>
                              </Popconfirm>
                            </div>
                          </div>
                        );
                      })
                    )}
                  </div>

                  <div className="pm-channel-foot">
                    <Button
                      size="small"
                      icon={<PlusOutlined />}
                      onClick={() => openCreateModel(channel)}
                      className="pm-add-model-btn"
                    >
                      添加模型
                    </Button>
                    {!channel.enabled && (
                      <span className="pm-channel-disabled-note">渠道已停用：对话框不会显示该渠道及其模型</span>
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>

      <div className="pm-section-card">
        <div className="pm-section-head">
          <div>
            <div className="pm-section-eyebrow">Assistant Behavior</div>
            <h3 className="pm-section-title">AI 助手设置</h3>
            <p className="pm-section-desc">
              保存到服务端数据库后立即生效；用于设定助手角色、字段语义、工具使用规则与对话快捷提示词，不会覆盖管理员自定义内容。
            </p>
          </div>
          <Space wrap>
            <Button size="small" onClick={resetAssistantDefaults} disabled={assistantSettings === null}>
              恢复默认
            </Button>
            <Button size="small" type="primary" loading={savingAssistant} onClick={() => void saveAssistant()}>
              保存助手设置
            </Button>
          </Space>
        </div>
        <Form<AssistantPromptForm> form={assistantForm} layout="vertical">
          <Form.Item
            label="全局系统提示词"
            name="system_prompt"
            rules={[{ required: true, whitespace: true, message: '全局系统提示词不能为空' }]}
            extra="所有 AI 对话都会附加这段说明；默认文案已包含变量命名规则（变量名不能含空格，多词用下划线）与默认值语法 {{变量名 | default(默认值)}} 说明。"
          >
            <Input.TextArea rows={8} placeholder="输入 AI 管理助手的全局系统提示词" />
          </Form.Item>
          <Form.Item
            label="提示词定向对话附加规则"
            name="bound_prompt_template"
            extra="仅在绑定某条提示词的对话中追加；支持 {{prompt_id}} 与 {{prompt_title}} 占位符。"
          >
            <Input.TextArea rows={5} placeholder="输入针对单条提示词修改时的附加规则" />
          </Form.Item>
          <div className="pm-form-two-col">
            <Form.Item
              label="通用对话快捷提示词"
              name="general_suggestions"
              extra="每行一条；直接对话空状态最多显示前 5 条，超出自动隐藏。"
            >
              <Input.TextArea rows={3} placeholder="输入通用对话空状态显示的快捷提示词" />
            </Form.Item>
            <Form.Item
              label="修改提示词快捷提示词"
              name="bound_suggestions"
              extra="每行一条；绑定提示词的修改对话空状态最多显示前 5 条，超出自动隐藏。"
            >
              <Input.TextArea rows={3} placeholder="输入修改提示词空状态显示的快捷提示词" />
            </Form.Item>
          </div>
        </Form>
        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          设置保存在服务端数据库中；修改保存后对后续对话立即生效，已有历史消息不会改写。快捷提示词对话框仅展示前 5 条。
        </Typography.Text>
      </div>

      <Modal
        open={channelModalOpen}
        onCancel={() => {
          if (savingChannel) return;
          setChannelModalOpen(false);
          setEditingChannel(null);
        }}
        width={620}
        centered
        forceRender
        title={<div className="pm-modal-title">{editingChannel === null ? '新建渠道' : `编辑渠道 · ${editingChannel.name}`}</div>}
        footer={
          <div className="pm-modal-footer">
            <Button onClick={() => setChannelModalOpen(false)} disabled={savingChannel}>取消</Button>
            <span style={{ flex: 1 }} />
            <Button type="primary" loading={savingChannel} onClick={() => void saveChannel()}>
              {editingChannel === null ? '保存渠道' : '保存修改'}
            </Button>
          </div>
        }
      >
        <Form<ChannelForm> form={channelForm} layout="vertical" requiredMark={false}>
          <Form.Item label="渠道名称" name="name" extra="用于在模型选择与后台管理里识别渠道，留空时使用 Base URL 域名。">
            <Input placeholder="例如：DeepSeek / Claude 官方 / 公司代理" maxLength={80} />
          </Form.Item>
          <Form.Item
            label="接口协议"
            name="protocol"
            rules={[{ required: true, message: '请选择接口协议' }]}
            extra={PROTOCOL_META[channelProtocol].description}
          >
            <Select
              options={(Object.keys(PROTOCOL_META) as LLMProtocol[]).map((key) => ({
                value: key,
                label: PROTOCOL_META[key].label,
              }))}
            />
          </Form.Item>
          <Form.Item
            label="Base URL"
            name="base_url"
            rules={[{ required: true, whitespace: true, message: '请填写 Base URL' }]}
            extra={
              <span>
                请求端点将自动拼接为：<code className="pm-inline-endpoint">{endpointPreview(channelProtocol, watchedChannelBase)}</code>
              </span>
            }
          >
            <Input
              placeholder={
                channelProtocol === 'anthropic'
                  ? 'https://api.anthropic.com'
                  : '例如 https://api.deepseek.com/v1 或 http://127.0.0.1:11434/v1'
              }
            />
          </Form.Item>
          <div className="pm-preset-row">
            <span className="pm-preset-label">常用预设</span>
            <Space size={6} wrap>
              {PRESETS.map((preset) => (
                <Button
                  key={preset.label}
                  size="small"
                  onClick={() => {
                    channelForm.setFieldsValue({ protocol: preset.protocol, base_url: preset.base });
                  }}
                >
                  {preset.label}
                </Button>
              ))}
            </Space>
          </div>
          <Form.Item
            label="API Key"
            name="api_key"
            rules={[
              {
                validator: async (_rule, value: unknown) => {
                  if (editingChannel !== null) return;
                  if (typeof value !== 'string' || value.trim() === '') {
                    throw new Error('首次配置渠道必须填写 API Key');
                  }
                  return;
                },
              },
            ]}
            extra={
              editingChannel !== null
                ? `当前已设置（${channelKeyLabel(editingChannel)}）；留空表示保持不变。API Key 使用 AES-256-GCM 加密存储，不会回显明文。`
                : 'API Key 只保存在服务端并加密存储，不会回显明文。Ollama 等本地服务可填任意占位值。'
            }
          >
            <Input.Password
              placeholder={editingChannel === null ? '请输入 API Key' : '留空保持不变'}
              autoComplete="new-password"
            />
          </Form.Item>
          <Form.Item
            label="启用渠道"
            name="enabled"
            valuePropName="checked"
            extra="停用后，AI 助手对话框的模型选择中不会显示该渠道及其模型；后台仍可继续管理配置。"
          >
            <Switch checkedChildren="启用" unCheckedChildren="停用" />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        open={modelModalOpen}
        onCancel={closeModelModal}
        width={600}
        centered
        forceRender
        maskClosable={!savingModel && !testingModel}
        title={
          <div className="pm-modal-title">
            {editingModel === null ? '添加模型' : `编辑模型 · ${editingModel.name}`}
          </div>
        }
        footer={
          <div className="pm-modal-footer">
            <Button onClick={closeModelModal} disabled={savingModel || testingModel}>取消</Button>
            <span style={{ flex: 1 }} />
            <Button icon={<SwapOutlined />} loading={testingModel} onClick={() => void testModelForm()}>
              测试连接
            </Button>
            <Button type="primary" loading={savingModel} onClick={() => void saveModel()}>
              {editingModel === null ? '保存模型' : '保存修改'}
            </Button>
          </div>
        }
      >
        {modelChannel !== null && (
          <div className={`pm-model-channel-banner protocol-${modelChannel.protocol}`}>
            <div className="pm-model-channel-banner-main">
              <span className={`pm-protocol-badge ${modelChannel.protocol}`}>
                {PROTOCOL_META[modelChannel.protocol]?.short ?? modelChannel.protocol}
              </span>
              <b>{modelChannel.name}</b>
            </div>
            <div className="pm-model-channel-banner-meta">
              <code>{endpointPreview(modelChannel.protocol, modelChannel.base_url)}</code>
              <span>{channelKeyLabel(modelChannel)}</span>
            </div>
          </div>
        )}
        <Form<ModelForm> form={modelForm} layout="vertical" requiredMark={false} onValuesChange={() => setModelTestResult(null)}>
          <Form.Item label="显示名称" name="name" extra="用于在模型选择中展示，留空时使用模型 ID。">
            <Input placeholder="例如：DeepSeek Chat / Claude Sonnet" maxLength={80} />
          </Form.Item>
          <Form.Item
            label="模型 ID"
            name="model"
            rules={[{ required: true, whitespace: true, message: '请填写模型 ID' }]}
          >
            <Input placeholder={PROTOCOL_META[modelChannel?.protocol ?? 'openai-compatible'].modelHint} />
          </Form.Item>
          <div className="pm-form-two-col">
            <Form.Item
              label="设为默认模型"
              name="is_default"
              valuePropName="checked"
              extra="AI 助手默认使用此模型；新对话也可在输入框下方切换渠道与模型。"
            >
              <Switch checkedChildren="默认" unCheckedChildren="普通" />
            </Form.Item>
            <Form.Item
              label="单独设置温度"
              name="temperature_custom"
              valuePropName="checked"
              extra={`关闭时跟随全局默认温度 ${String(tempSettings.default_temperature)}；开启后受全局范围 ${String(tempSettings.min_temperature)}–${String(tempSettings.max_temperature)} 约束。`}
            >
              <Switch checkedChildren="单独设置" unCheckedChildren="跟随默认" />
            </Form.Item>
          </div>
          <Form.Item
            label="模型温度"
            name="temperature"
            extra={
              watchedModelCustom
                ? `范围 ${String(tempSettings.min_temperature)}–${String(tempSettings.max_temperature)}，可在对话中按会话调整。`
                : `当前跟随全局默认温度 ${String(tempSettings.default_temperature)}；打开上方开关后可单独配置。`
            }
          >
            <InputNumber
              min={tempSettings.min_temperature}
              max={tempSettings.max_temperature}
              step={0.1}
              disabled={!watchedModelCustom}
              style={{ width: '100%' }}
            />
          </Form.Item>
        </Form>
        {modelTestResult !== null && (
          <Alert
            style={{ marginTop: 4 }}
            type={modelTestResult.ok ? 'success' : 'error'}
            showIcon
            message={modelTestResult.ok ? '连接成功' : '连接失败'}
            description={
              modelTestResult.ok
                ? `${modelTestResult.message}${modelTestResult.latency_ms === undefined ? '' : `（耗时 ${String(modelTestResult.latency_ms)} ms）`}${modelTestResult.endpoint === undefined ? '' : ` · ${modelTestResult.endpoint}`}`
                : modelTestResult.message
            }
          />
        )}
      </Modal>
    </div>
  );
}

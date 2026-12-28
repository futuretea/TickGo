import { useEffect, useId, useState, type FormEvent } from "react";
import type {
  ConfigView,
  ConnectionTestInput,
  ConnectionTestResult,
  ListModelsInput,
  ModelInfo,
  ProviderPreset,
  SaveConfigInput,
} from "../../generated/mygo";
import { checkInsecureRemoteHTTP } from "../../lib/format";

interface PresetMeta {
  id: ProviderPreset;
  label: string;
  baseUrl: string;
  model: string;
  keyHint: string;
}

const PRESETS: PresetMeta[] = [
  { id: "ollama", label: "Ollama (本地)", baseUrl: "http://127.0.0.1:11434/v1", model: "qwen3:8b", keyHint: "本地 Ollama 通常无需填写，可留空" },
  { id: "deepseek", label: "DeepSeek", baseUrl: "https://api.deepseek.com", model: "deepseek-flash", keyHint: "输入 DeepSeek API Key（仅存系统钥匙串）" },
  { id: "openai", label: "OpenAI", baseUrl: "https://api.openai.com/v1", model: "gpt-6.2-sol", keyHint: "输入 OpenAI API Key（支持 Responses API）" },
  { id: "anthropic", label: "Anthropic", baseUrl: "https://api.anthropic.com", model: "claude-sonnet-5-6", keyHint: "输入 Anthropic API Key（原生 Messages API）" },
  { id: "google", label: "Google Gemini", baseUrl: "https://generativelanguage.googleapis.com", model: "gemini-3.8-flash", keyHint: "输入 Google AI Studio API Key（原生 Gemini API）" },
  { id: "openrouter", label: "OpenRouter", baseUrl: "https://openrouter.ai/api/v1", model: "deepseek/deepseek-flash", keyHint: "输入 OpenRouter API Key（聚合多厂商模型）" },
  { id: "custom", label: "自定义", baseUrl: "", model: "", keyHint: "如 OpenAI 兼容网关需要鉴权请输入 Bearer Key" },
];

const INPUT_CLS = "tg-input min-h-10 w-full rounded-xl px-3 py-2 text-sm";

export interface AISettingsTabProps {
  config: ConfigView;
  busy: boolean;
  testing?: boolean;
  fetchingModels?: boolean;
  onSave: (input: SaveConfigInput) => Promise<boolean>;
  onTest: (input: ConnectionTestInput) => Promise<ConnectionTestResult | null>;
  onListModels: (input: ListModelsInput) => Promise<ModelInfo[] | null>;
  onCancelTest?: () => void;
}

function presetById(id: ProviderPreset): PresetMeta {
  return PRESETS.find((p) => p.id === id) ?? PRESETS[0];
}

function urlOrigin(raw: string): string {
  try {
    const u = new URL(raw.trim());
    return `${u.protocol.toLowerCase()}//${u.host.toLowerCase()}`;
  } catch {
    return "";
  }
}

function EnableToggleCard({ enabled, onChange }: { enabled: boolean; onChange: (v: boolean) => void }) {
  const enableId = useId();
  const enableHelpId = useId();
  return (
    <div className="flex min-h-11 items-center justify-between gap-3 rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] px-3.5 py-2.5">
      <div className="min-w-0">
        <label htmlFor={enableId} className="block cursor-pointer text-sm font-medium text-[var(--text-primary)]">
          启用 AI 副驾驶
        </label>
        <p id={enableHelpId} className="text-xs text-[var(--text-tertiary)]">
          默认关闭；仅在你主动点击生成时经原生 AI SDK 请求所选模型，写入前必经预览确认。
        </p>
      </div>
      <input
        id={enableId}
        type="checkbox"
        aria-describedby={enableHelpId}
        checked={enabled}
        onChange={(e) => onChange(e.target.checked)}
        className="h-5 w-5 shrink-0 cursor-pointer accent-[var(--accent)]"
      />
    </div>
  );
}

function PresetSelector({
  preset,
  disabled,
  onSelect,
}: {
  preset: ProviderPreset;
  disabled: boolean;
  onSelect: (p: ProviderPreset) => void;
}) {
  return (
    <div className="space-y-1.5">
      <span className="block text-xs font-medium text-[var(--text-secondary)]">模型服务预设</span>
      <div className="flex flex-wrap gap-1.5">
        {PRESETS.map((item) => {
          const active = preset === item.id;
          return (
            <button
              key={item.id}
              type="button"
              disabled={disabled}
              aria-pressed={active}
              onClick={() => onSelect(item.id)}
              className={`min-h-10 rounded-xl border px-3 py-2 text-xs font-medium transition-colors ${
                active
                  ? "border-[var(--accent-border)] bg-[var(--accent-soft)] text-[var(--accent-text)]"
                  : "border-[var(--border-default)] bg-[var(--bg-surface)] text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]"
              }`}
            >
              {item.label}
            </button>
          );
        })}
      </div>
    </div>
  );
}

function BaseURLField({
  preset,
  baseUrl,
  onChange,
}: {
  preset: ProviderPreset;
  baseUrl: string;
  onChange: (v: string) => void;
}) {
  const urlId = useId();
  const meta = presetById(preset);
  const insecure = checkInsecureRemoteHTTP(baseUrl);
  return (
    <div className="space-y-1.5">
      <label htmlFor={urlId} className="block text-xs font-medium text-[var(--text-secondary)]">
        接口 Base URL
      </label>
      <input
        id={urlId}
        type="url"
        spellCheck={false}
        required
        value={baseUrl}
        onChange={(e) => onChange(e.target.value)}
        placeholder={meta.baseUrl || "https://your-endpoint.example/v1"}
        className={`${INPUT_CLS} font-mono text-[13px]`}
      />
      {insecure && (
        <p role="status" aria-live="polite" className="text-xs font-medium text-[var(--status-warning-text)]">
          警告：非本机地址使用明文 <span translate="no">HTTP</span>，强烈建议改用 <span translate="no">HTTPS</span>。
        </p>
      )}
    </div>
  );
}

function ModelPickerField({
  preset,
  model,
  canFetch,
  fetchingModels,
  discoveredModels,
  modelsEmpty,
  onChange,
  onFetch,
}: {
  preset: ProviderPreset;
  model: string;
  canFetch: boolean;
  fetchingModels?: boolean;
  discoveredModels: ModelInfo[];
  modelsEmpty: boolean;
  onChange: (v: string) => void;
  onFetch: () => void;
}) {
  const modelId = useId();
  const discoveredId = useId();
  const meta = presetById(preset);
  return (
    <div className="space-y-1.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <label htmlFor={modelId} className="text-xs font-medium text-[var(--text-secondary)]">
          模型名称
        </label>
        {discoveredModels.length > 0 && (
          <span className="text-[11px] text-[var(--text-tertiary)] tabular-nums">
            已拉取 {discoveredModels.length} 个可用模型
          </span>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <input
          id={modelId}
          type="text"
          spellCheck={false}
          required
          value={model}
          onChange={(e) => onChange(e.target.value)}
          placeholder={meta.model || "点击「拉取模型」获取列表或手动输入模型 ID"}
          className={`${INPUT_CLS} min-w-0 flex-1 font-mono text-[13px]`}
        />
        <button
          type="button"
          disabled={!canFetch}
          onClick={onFetch}
          className="tg-btn-secondary min-h-10 shrink-0 rounded-xl px-3 text-xs font-medium disabled:opacity-50"
        >
          {fetchingModels ? "拉取中…" : "拉取模型"}
        </button>
      </div>
      {modelsEmpty && (
        <p role="status" aria-live="polite" className="text-xs text-[var(--text-tertiary)]">
          未发现可用模型，请先在服务端拉取或直接手动输入模型 ID。
        </p>
      )}
      {discoveredModels.length > 0 && (
        <select
          id={discoveredId}
          aria-label="选择已拉取模型"
          value={discoveredModels.some((m) => m.id === model) ? model : ""}
          onChange={(e) => { if (e.target.value) onChange(e.target.value); }}
          className={`${INPUT_CLS} font-mono text-[12.5px]`}
        >
          <option value="">从已拉取的 {discoveredModels.length} 个模型中选择…</option>
          {discoveredModels.map((m) => (
            <option key={m.id} value={m.id}>
              {m.name && m.name !== m.id ? `${m.id} (${m.name})` : m.id}
            </option>
          ))}
        </select>
      )}
    </div>
  );
}

function ApiKeyField({
  preset,
  apiKey,
  hasSavedKey,
  busy,
  onApiKeyChange,
  onClearKey,
}: {
  preset: ProviderPreset;
  apiKey: string;
  hasSavedKey: boolean;
  busy: boolean;
  onApiKeyChange: (v: string) => void;
  onClearKey: () => void;
}) {
  const keyId = useId();
  const meta = presetById(preset);
  return (
    <div className="space-y-1.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <label htmlFor={keyId} className="text-xs font-medium text-[var(--text-secondary)]">
          {preset === "ollama" ? "API Key（本地 Ollama 通常可留空）" : "API Key"}
        </label>
        {hasSavedKey && (
          <span className="rounded-md bg-[var(--status-success-soft)] px-2 py-0.5 text-[11px] font-medium text-[var(--status-success-text)]">
            已保存在系统钥匙串
          </span>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <input
          id={keyId}
          type="password"
          autoComplete="off"
          spellCheck={false}
          value={apiKey}
          onChange={(e) => onApiKeyChange(e.target.value)}
          placeholder={hasSavedKey ? "留空则保留当前已存密钥，输入新值可覆盖" : meta.keyHint}
          className={`${INPUT_CLS} min-w-0 flex-1 font-mono text-[13px]`}
        />
        {hasSavedKey && (
          <button
            type="button"
            disabled={busy}
            onClick={onClearKey}
            className="tg-btn-secondary min-h-10 shrink-0 rounded-xl px-3 text-xs font-medium disabled:opacity-50"
          >
            清除已存密钥
          </button>
        )}
      </div>
    </div>
  );
}

function SettingsFooterActions({
  busy,
  testing,
  fetchingModels,
  canTest,
  onTest,
  onCancelTest,
}: {
  busy: boolean;
  testing?: boolean;
  fetchingModels?: boolean;
  canTest: boolean;
  onTest: () => void;
  onCancelTest?: () => void;
}) {
  return (
    <>
      <div className="flex flex-wrap items-center justify-end gap-2 pt-1">
        {(testing || fetchingModels) && onCancelTest && (
          <button type="button" onClick={onCancelTest} className="tg-btn-secondary min-h-10 rounded-xl px-3.5 text-xs font-medium">
            取消请求
          </button>
        )}
        <button
          type="button"
          disabled={busy || !canTest}
          onClick={onTest}
          className="tg-btn-secondary min-h-10 rounded-xl px-4 text-xs font-medium disabled:opacity-50"
        >
          {testing ? "测试中…" : "测试连接"}
        </button>
        <button type="submit" disabled={busy} className="tg-btn-primary min-h-10 rounded-xl px-4 text-xs font-semibold disabled:opacity-50">
          保存配置
        </button>
      </div>
      <p className="text-xs leading-relaxed text-[var(--text-tertiary)]">
        API Key 按预设与站点域名隔离存入本机系统钥匙串，不会写入本地数据库、同步记录或回传界面。
      </p>
    </>
  );
}

function useSettingsForm({
  config,
  onSave,
  onTest,
  onListModels,
}: Pick<AISettingsTabProps, "config" | "onSave" | "onTest" | "onListModels">) {
  const [enabled, setEnabled] = useState(config.enabled);
  const [preset, setPreset] = useState<ProviderPreset>(config.preset);
  const [baseUrl, setBaseUrl] = useState(config.baseUrl);
  const [model, setModel] = useState(config.model);
  const [apiKey, setApiKey] = useState("");
  const [discoveredModels, setDiscoveredModels] = useState<ModelInfo[]>([]);
  const [modelsEmpty, setModelsEmpty] = useState(false);
  const [testResult, setTestResult] = useState<ConnectionTestResult | null>(null);

  useEffect(() => {
    setEnabled(config.enabled);
    setPreset(config.preset);
    setBaseUrl(config.baseUrl);
    setModel(config.model);
  }, [config.enabled, config.preset, config.baseUrl, config.model]);

  const selectPreset = (next: ProviderPreset) => {
    if (next !== preset) {
      setApiKey("");
      setDiscoveredModels([]);
      setModelsEmpty(false);
    }
    setPreset(next);
    setTestResult(null);
    const useSaved = next === config.preset;
    const meta = presetById(next);
    setBaseUrl(useSaved ? config.baseUrl : meta.baseUrl);
    setModel(useSaved ? config.model : meta.model);
  };

  const updateBaseUrl = (next: string) => {
    setBaseUrl(next);
    setDiscoveredModels([]);
    setModelsEmpty(false);
    setTestResult(null);
  };

  const save = async (clearApiKey: boolean) => {
    setTestResult(null);
    const ok = await onSave({
      enabled,
      preset,
      baseUrl: baseUrl.trim(),
      model: model.trim(),
      apiKey: clearApiKey ? undefined : apiKey.trim() || undefined,
      clearApiKey: clearApiKey || undefined,
    });
    if (ok) setApiKey("");
  };

  const testConn = async () => {
    setTestResult(await onTest({ preset, baseUrl: baseUrl.trim(), model: model.trim(), apiKey: apiKey.trim() || undefined }));
  };

  const fetchModels = async () => {
    setModelsEmpty(false);
    const list = await onListModels({ preset, baseUrl: baseUrl.trim(), apiKey: apiKey.trim() || undefined });
    if (list) {
      setDiscoveredModels(list);
      setModelsEmpty(list.length === 0);
    }
  };

  return {
    enabled, setEnabled, preset, selectPreset, baseUrl, updateBaseUrl, model, setModel,
    apiKey, setApiKey, discoveredModels, modelsEmpty, testResult, save, testConn, fetchModels,
  };
}

export function AISettingsTab({
  config,
  busy,
  testing,
  fetchingModels,
  onSave,
  onTest,
  onListModels,
  onCancelTest,
}: AISettingsTabProps) {
  const form = useSettingsForm({ config, onSave, onTest, onListModels });
  const sameSavedOrigin =
    config.hasApiKey &&
    form.preset === config.preset &&
    urlOrigin(form.baseUrl) !== "" &&
    urlOrigin(form.baseUrl) === urlOrigin(config.baseUrl);

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    void form.save(false);
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-4">
      {config.keychainWarning && (
        <div role="status" aria-live="polite" className="rounded-xl border border-amber-500/30 bg-[var(--status-warning-soft)] p-3 text-xs leading-relaxed text-[var(--status-warning-text)] break-words">
          {config.keychainWarning}
        </div>
      )}
      <EnableToggleCard enabled={form.enabled} onChange={form.setEnabled} />
      <PresetSelector preset={form.preset} disabled={busy} onSelect={form.selectPreset} />
      <BaseURLField preset={form.preset} baseUrl={form.baseUrl} onChange={form.updateBaseUrl} />
      <ModelPickerField
        preset={form.preset}
        model={form.model}
        canFetch={!busy && Boolean(form.baseUrl.trim())}
        fetchingModels={fetchingModels}
        discoveredModels={form.discoveredModels}
        modelsEmpty={form.modelsEmpty}
        onChange={form.setModel}
        onFetch={() => void form.fetchModels()}
      />
      <ApiKeyField
        preset={form.preset}
        apiKey={form.apiKey}
        hasSavedKey={sameSavedOrigin}
        busy={busy}
        onApiKeyChange={form.setApiKey}
        onClearKey={() => void form.save(true)}
      />
      {form.testResult && (
        <div role="status" aria-live="polite" className="rounded-xl border border-emerald-500/30 bg-[var(--status-success-soft)] px-3 py-2 text-xs text-[var(--status-success-text)] tabular-nums">
          连接成功：{form.testResult.model}（{form.testResult.latencyMs} ms）
        </div>
      )}
      <SettingsFooterActions
        busy={busy}
        testing={testing}
        fetchingModels={fetchingModels}
        canTest={Boolean(form.baseUrl.trim() && form.model.trim())}
        onTest={() => void form.testConn()}
        onCancelTest={onCancelTest}
      />
    </form>
  );
}

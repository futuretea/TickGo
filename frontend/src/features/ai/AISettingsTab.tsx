import { useEffect, useId, useRef, useState, type FormEvent } from "react";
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
import { PRESETS, presetById, urlOrigin } from "./aiDisplay";

const INPUT_CLS = "tg-input min-h-10 w-full rounded-xl px-3 py-2 text-sm disabled:opacity-60";

export interface AISettingsTabProps {
  config: ConfigView;
  busy: boolean;
  saving?: boolean;
  testing?: boolean;
  fetchingModels?: boolean;
  onSave: (input: SaveConfigInput) => Promise<boolean>;
  onTest: (input: ConnectionTestInput) => Promise<ConnectionTestResult | null>;
  onListModels: (input: ListModelsInput) => Promise<ModelInfo[] | null>;
  onCancelTest?: () => void;
}

function EnableToggleCard({
  enabled,
  disabled,
  onChange,
}: {
  enabled: boolean;
  disabled: boolean;
  onChange: (v: boolean) => void;
}) {
  const enableId = useId();
  const enableHelpId = useId();
  return (
    <label
      htmlFor={enableId}
      className={`flex min-h-12 cursor-pointer items-center justify-between gap-3 rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] px-3.5 py-2.5 transition-colors hover:border-[var(--border-strong)] ${
        disabled ? "opacity-60" : ""
      }`}
    >
      <span className="min-w-0">
        <span className="block text-sm font-medium text-[var(--text-primary)]">启用 AI 助手</span>
        <span id={enableHelpId} className="block text-xs text-[var(--text-tertiary)]">
          默认关闭；仅在你主动点击生成时请求所选模型，写入前必经预览确认。
        </span>
      </span>
      <input
        id={enableId}
        name="aiEnabled"
        type="checkbox"
        disabled={disabled}
        aria-describedby={enableHelpId}
        checked={enabled}
        onChange={(e) => onChange(e.target.checked)}
        className="h-5 w-5 shrink-0 cursor-pointer accent-[var(--accent)]"
      />
    </label>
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
  const labelId = useId();
  return (
    <div className="space-y-1.5" role="group" aria-labelledby={labelId}>
      <span id={labelId} className="block text-xs font-medium text-[var(--text-secondary)]">
        模型服务预设
      </span>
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
              className={`min-h-10 rounded-xl border px-3 py-2 text-xs font-medium transition-colors disabled:opacity-50 ${
                active
                  ? "border-[var(--accent-border)] bg-[var(--accent-soft)] text-[var(--accent-text)]"
                  : "border-[var(--border-default)] bg-[var(--bg-surface)] text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]"
              }`}
            >
              <span translate={item.id === "custom" ? undefined : "no"}>{item.label}</span>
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
  disabled,
  onChange,
}: {
  preset: ProviderPreset;
  baseUrl: string;
  disabled: boolean;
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
        name="aiBaseUrl"
        type="url"
        autoComplete="off"
        spellCheck={false}
        required
        disabled={disabled}
        value={baseUrl}
        onChange={(e) => onChange(e.target.value)}
        placeholder={meta.baseUrl ? `${meta.baseUrl}…` : "https://your-endpoint.example/v1…"}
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

function DiscoveredModelSelect({
  model,
  disabled,
  models,
  onChange,
}: {
  model: string;
  disabled: boolean;
  models: ModelInfo[];
  onChange: (v: string) => void;
}) {
  const discoveredId = useId();
  return (
    <div className="space-y-1">
      <label htmlFor={discoveredId} className="block text-[11px] text-[var(--text-tertiary)]">
        选择已拉取模型
      </label>
      <select
        id={discoveredId}
        name="aiDiscoveredModel"
        disabled={disabled}
        value={models.some((m) => m.id === model) ? model : ""}
        onChange={(e) => { if (e.target.value) onChange(e.target.value); }}
        className={`${INPUT_CLS} font-mono text-[12.5px]`}
      >
        <option value="">选择模型以填入上方输入框…</option>
        {models.map((m) => (
          <option key={m.id} value={m.id}>
            {m.name && m.name !== m.id ? `${m.id} (${m.name})` : m.id}
          </option>
        ))}
      </select>
    </div>
  );
}

function ModelPickerField({
  preset,
  model,
  disabled,
  canFetch,
  fetchingModels,
  discoveredModels,
  modelsEmpty,
  onChange,
  onFetch,
}: {
  preset: ProviderPreset;
  model: string;
  disabled: boolean;
  canFetch: boolean;
  fetchingModels?: boolean;
  discoveredModels: ModelInfo[];
  modelsEmpty: boolean;
  onChange: (v: string) => void;
  onFetch: () => void;
}) {
  const modelId = useId();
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
          name="aiModel"
          type="text"
          autoComplete="off"
          spellCheck={false}
          required
          disabled={disabled}
          value={model}
          onChange={(e) => onChange(e.target.value)}
          placeholder={meta.model ? `${meta.model}…` : "点击「拉取模型」或手动输入模型 ID…"}
          className={`${INPUT_CLS} min-w-0 flex-1 font-mono text-[13px]`}
        />
        <button type="button" disabled={!canFetch} onClick={onFetch} className="tg-btn-secondary min-h-10 shrink-0 rounded-xl px-3 text-xs font-medium disabled:opacity-50">
          {fetchingModels ? "拉取中…" : "拉取模型"}
        </button>
      </div>
      {modelsEmpty && (
        <p role="status" aria-live="polite" className="text-xs text-[var(--text-tertiary)]">
          未发现可用模型，请先在服务端拉取或直接手动输入模型 ID。
        </p>
      )}
      {discoveredModels.length > 0 && (
        <DiscoveredModelSelect model={model} disabled={disabled} models={discoveredModels} onChange={onChange} />
      )}
    </div>
  );
}

function ClearKeyConfirmBanner({
  busy,
  onConfirm,
  onCancel,
}: {
  busy: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  return (
    <div
      role="alert"
      className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--status-danger-border)] bg-[var(--status-danger-soft)] px-3 py-2 text-xs text-[var(--status-danger-text)]"
    >
      <span>确认从系统钥匙串永久删除该预设的 API Key？</span>
      <div className="flex items-center gap-1.5">
        <button type="button" disabled={busy} onClick={onCancel} className="tg-btn-secondary min-h-10 rounded-lg px-2.5 text-xs font-medium disabled:opacity-50">
          取消
        </button>
        <button type="button" disabled={busy} onClick={onConfirm} className="min-h-10 rounded-lg bg-[var(--status-danger)] px-3 text-xs font-semibold text-white transition-colors hover:bg-[var(--status-danger-hover)] disabled:opacity-50">
          确认清除密钥
        </button>
      </div>
    </div>
  );
}

function ApiKeyField({
  preset,
  apiKey,
  hasSavedKey,
  busy,
  confirmingClear,
  onApiKeyChange,
  onRequestClear,
  onConfirmClear,
  onCancelClear,
}: {
  preset: ProviderPreset;
  apiKey: string;
  hasSavedKey: boolean;
  busy: boolean;
  confirmingClear: boolean;
  onApiKeyChange: (v: string) => void;
  onRequestClear: () => void;
  onConfirmClear: () => void;
  onCancelClear: () => void;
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
          name="aiApiKey"
          type="password"
          autoComplete="new-password"
          spellCheck={false}
          disabled={busy}
          value={apiKey}
          onChange={(e) => onApiKeyChange(e.target.value)}
          placeholder={hasSavedKey ? "留空则保留当前已存密钥，输入新值可覆盖…" : meta.keyHint}
          className={`${INPUT_CLS} min-w-0 flex-1 font-mono text-[13px]`}
        />
        {hasSavedKey && !confirmingClear && (
          <button type="button" disabled={busy} onClick={onRequestClear} className="tg-btn-secondary min-h-10 shrink-0 rounded-xl px-3 text-xs font-medium disabled:opacity-50">
            清除已存密钥
          </button>
        )}
      </div>
      {hasSavedKey && confirmingClear && (
        <ClearKeyConfirmBanner busy={busy} onConfirm={onConfirmClear} onCancel={onCancelClear} />
      )}
    </div>
  );
}

function SettingsFooterActions({
  busy,
  saving,
  testing,
  fetchingModels,
  canTest,
  isDirty,
  showSaveAndEnable,
  onTest,
  onSaveAndEnable,
  onCancelTest,
}: {
  busy: boolean;
  saving?: boolean;
  testing?: boolean;
  fetchingModels?: boolean;
  canTest: boolean;
  isDirty: boolean;
  showSaveAndEnable: boolean;
  onTest: () => void;
  onSaveAndEnable: () => void;
  onCancelTest?: () => void;
}) {
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
        <span className="text-xs font-medium text-[var(--status-warning-text)]">
          {isDirty ? "有未保存的设置更改" : ""}
        </span>
        <div className="flex flex-wrap items-center justify-end gap-2">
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
          {showSaveAndEnable ? (
            <>
              <button
                type="submit"
                disabled={busy}
                className="tg-btn-secondary min-h-10 rounded-xl px-3.5 text-xs font-medium disabled:opacity-50"
              >
                {saving ? "保存中…" : "保存配置"}
              </button>
              <button
                type="button"
                disabled={busy || !canTest}
                onClick={onSaveAndEnable}
                className="tg-btn-primary min-h-10 rounded-xl px-4 text-xs font-semibold disabled:opacity-50"
              >
                {saving ? "保存中…" : "保存并启用"}
              </button>
            </>
          ) : (
            <button
              type="submit"
              disabled={busy}
              className="tg-btn-primary min-h-10 rounded-xl px-4 text-xs font-semibold disabled:opacity-50"
            >
              {saving ? "保存中…" : "保存配置"}
            </button>
          )}
        </div>
      </div>
      <p className="text-xs leading-relaxed text-[var(--text-tertiary)]">
        <span translate="no">API Key</span> 按预设与站点域名隔离存入本机系统钥匙串，不会写入本地数据库、同步记录或回传界面。
      </p>
    </>
  );
}

function isSettingsDraftDirty(
  draft: { enabled: boolean; preset: ProviderPreset; baseUrl: string; model: string; apiKey: string },
  config: ConfigView
): boolean {
  return (
    draft.enabled !== config.enabled ||
    draft.preset !== config.preset ||
    draft.baseUrl.trim() !== config.baseUrl ||
    draft.model.trim() !== config.model ||
    draft.apiKey.trim() !== ""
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
  const [confirmingClear, setConfirmingClear] = useState(false);
  const versionRef = useRef(0);

  useEffect(() => {
    setEnabled(config.enabled);
    setPreset(config.preset);
    setBaseUrl(config.baseUrl);
    setModel(config.model);
    setConfirmingClear(false);
  }, [config.enabled, config.preset, config.baseUrl, config.model]);

  const bump = () => { versionRef.current += 1; setTestResult(null); setConfirmingClear(false); };

  const selectPreset = (next: ProviderPreset) => {
    bump();
    if (next !== preset) { setApiKey(""); setDiscoveredModels([]); setModelsEmpty(false); }
    setPreset(next);
    const meta = presetById(next);
    const useSaved = next === config.preset;
    setBaseUrl(useSaved ? config.baseUrl : meta.baseUrl);
    setModel(useSaved ? config.model : meta.model);
  };

  const updateBaseUrl = (next: string) => { bump(); setBaseUrl(next); setDiscoveredModels([]); setModelsEmpty(false); };
  const updateModel = (next: string) => { bump(); setModel(next); };
  const updateApiKey = (next: string) => { bump(); setApiKey(next); };

  const save = async (overrideEnabled?: boolean) => {
    setTestResult(null);
    const nextEnabled = overrideEnabled ?? enabled;
    const ok = await onSave({ enabled: nextEnabled, preset, baseUrl: baseUrl.trim(), model: model.trim(), apiKey: apiKey.trim() || undefined });
    if (ok) { setEnabled(nextEnabled); setApiKey(""); }
  };

  const clearSavedKey = async () => {
    setConfirmingClear(false);
    setTestResult(null);
    await onSave({ enabled: config.enabled, preset: config.preset, baseUrl: config.baseUrl, model: config.model, clearApiKey: true });
  };

  const testConn = async () => {
    const v = versionRef.current;
    const res = await onTest({ preset, baseUrl: baseUrl.trim(), model: model.trim(), apiKey: apiKey.trim() || undefined });
    if (v === versionRef.current) setTestResult(res);
  };

  const fetchModels = async () => {
    const v = versionRef.current;
    setModelsEmpty(false);
    const list = await onListModels({ preset, baseUrl: baseUrl.trim(), apiKey: apiKey.trim() || undefined });
    if (v === versionRef.current && list) { setDiscoveredModels(list); setModelsEmpty(list.length === 0); }
  };

  const isDirty = isSettingsDraftDirty({ enabled, preset, baseUrl, model, apiKey }, config);
  return {
    enabled, setEnabled, preset, selectPreset, baseUrl, updateBaseUrl, model, updateModel,
    apiKey, updateApiKey, discoveredModels, modelsEmpty, testResult, confirmingClear,
    setConfirmingClear, isDirty, save, clearSavedKey, testConn, fetchModels,
  };
}

export function AISettingsTab({
  config,
  busy,
  saving,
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
    void form.save();
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-4">
      {config.keychainWarning && (
        <div role="status" aria-live="polite" className="rounded-xl border border-amber-500/30 bg-[var(--status-warning-soft)] p-3 text-xs leading-relaxed text-[var(--status-warning-text)] break-words">
          {config.keychainWarning}
        </div>
      )}
      <EnableToggleCard enabled={form.enabled} disabled={busy} onChange={form.setEnabled} />
      <PresetSelector preset={form.preset} disabled={busy} onSelect={form.selectPreset} />
      <BaseURLField preset={form.preset} baseUrl={form.baseUrl} disabled={busy} onChange={form.updateBaseUrl} />
      <ModelPickerField
        preset={form.preset}
        model={form.model}
        disabled={busy}
        canFetch={!busy && Boolean(form.baseUrl.trim())}
        fetchingModels={fetchingModels}
        discoveredModels={form.discoveredModels}
        modelsEmpty={form.modelsEmpty}
        onChange={form.updateModel}
        onFetch={() => void form.fetchModels()}
      />
      <ApiKeyField
        preset={form.preset}
        apiKey={form.apiKey}
        hasSavedKey={sameSavedOrigin}
        busy={busy}
        confirmingClear={form.confirmingClear}
        onApiKeyChange={form.updateApiKey}
        onRequestClear={() => form.setConfirmingClear(true)}
        onConfirmClear={() => void form.clearSavedKey()}
        onCancelClear={() => form.setConfirmingClear(false)}
      />
      {form.testResult && (
        <div role="status" aria-live="polite" className="rounded-xl border border-emerald-500/30 bg-[var(--status-success-soft)] px-3 py-2 text-xs text-[var(--status-success-text)] tabular-nums">
          连接成功：<span translate="no">{form.testResult.model}</span>（{form.testResult.latencyMs} ms）
        </div>
      )}
      <SettingsFooterActions
        busy={busy}
        saving={saving}
        testing={testing}
        fetchingModels={fetchingModels}
        canTest={Boolean(form.baseUrl.trim() && form.model.trim())}
        isDirty={form.isDirty}
        showSaveAndEnable={!config.enabled && !form.enabled}
        onTest={() => void form.testConn()}
        onSaveAndEnable={() => void form.save(true)}
        onCancelTest={onCancelTest}
      />
    </form>
  );
}

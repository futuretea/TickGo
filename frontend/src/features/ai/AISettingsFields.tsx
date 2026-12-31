import { useId } from "react";
import type { ModelInfo, ProviderPreset } from "../../generated/mygo";
import { checkInsecureRemoteHTTP } from "../../lib/url";
import { PRESETS, presetById } from "./aiDisplay";

const MONO_INPUT_CLS = "tg-input min-h-10 w-full rounded-xl px-3 py-2 font-mono text-xs disabled:opacity-60";

export function EnableToggleCard({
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

function presetPreconditionCopy(preset: ProviderPreset): string {
  if (preset === "ollama") {
    return "以下为本机 Ollama 常用默认参数，需先在本机安装并启动 Ollama 服务，可先点「获取模型列表」或「测试连接」验证。";
  }
  if (preset === "custom") {
    return "支持 OpenAI 兼容协议（/v1/chat/completions）端点，按服务端要求填写地址、模型与密钥。";
  }
  return "需填写对应服务商的自有 API Key；保存并启用前不会主动联网。";
}

export function PresetSelector({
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
              className={`tg-pressable min-h-10 rounded-xl border px-3 py-2 text-xs font-medium disabled:opacity-50 ${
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
      <p className="text-[11px] leading-relaxed text-[var(--text-tertiary)]">{presetPreconditionCopy(preset)}</p>
    </div>
  );
}

export function BaseURLField({
  preset,
  baseUrl,
  isDefaultValue,
  disabled,
  onChange,
}: {
  preset: ProviderPreset;
  baseUrl: string;
  isDefaultValue?: boolean;
  disabled: boolean;
  onChange: (v: string) => void;
}) {
  const urlId = useId();
  const meta = presetById(preset);
  const insecure = checkInsecureRemoteHTTP(baseUrl);
  return (
    <div className="space-y-1.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <label htmlFor={urlId} className="text-xs font-medium text-[var(--text-secondary)]">
          接口 Base URL
        </label>
        {isDefaultValue && (
          <span className="rounded-md bg-[var(--bg-surface-muted)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--text-tertiary)]">
            默认预设值
          </span>
        )}
      </div>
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
        className={MONO_INPUT_CLS}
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
    <div className="tg-panel-enter space-y-1">
      <label htmlFor={discoveredId} className="block text-[11px] text-[var(--text-tertiary)]">
        选择已获取模型
      </label>
      <select
        id={discoveredId}
        name="aiDiscoveredModel"
        disabled={disabled}
        value={models.some((m) => m.id === model) ? model : ""}
        onChange={(e) => { if (e.target.value) onChange(e.target.value); }}
        className={MONO_INPUT_CLS}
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

export function ModelPickerField({
  preset,
  model,
  isDefaultValue,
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
  isDefaultValue?: boolean;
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
        <div className="flex items-center gap-1.5">
          {isDefaultValue && (
            <span className="rounded-md bg-[var(--bg-surface-muted)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--text-tertiary)]">
              默认预设值
            </span>
          )}
          {discoveredModels.length > 0 && (
            <span className="text-[11px] text-[var(--text-tertiary)] tabular-nums">
              已获取 {discoveredModels.length} 个可用模型
            </span>
          )}
        </div>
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
          placeholder={meta.model ? `${meta.model}…` : "点击「获取模型列表」或手动输入模型 ID…"}
          className={`${MONO_INPUT_CLS} min-w-0 flex-1`}
        />
        <button type="button" disabled={!canFetch} onClick={onFetch} className="tg-btn-secondary min-h-10 shrink-0 rounded-xl px-3 text-xs font-medium disabled:opacity-50">
          {fetchingModels ? "获取列表中…" : "获取模型列表"}
        </button>
      </div>
      {modelsEmpty && (
        <p role="status" aria-live="polite" className="text-xs text-[var(--text-tertiary)]">
          未发现可用模型，请确认服务已启动或直接手动输入模型 ID。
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
      className="tg-panel-enter flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--status-danger-border)] bg-[var(--status-danger-soft)] px-3 py-2 text-xs text-[var(--status-danger-text)]"
    >
      <span>确认从本机系统钥匙串永久删除该预设的 API Key？</span>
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

export function ApiKeyField({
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
            已保存在本机系统钥匙串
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
          className={`${MONO_INPUT_CLS} min-w-0 flex-1`}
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

export function SettingsFooterActions({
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

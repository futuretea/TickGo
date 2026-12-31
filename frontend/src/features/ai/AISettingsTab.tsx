import { useEffect, useRef, useState, type FormEvent } from "react";
import type {
  ConfigView,
  ConnectionTestInput,
  ConnectionTestResult,
  ListModelsInput,
  ModelInfo,
  ProviderPreset,
  SaveConfigInput,
} from "../../generated/mygo";
import { presetById, urlOrigin } from "./aiDisplay";
import {
  ApiKeyField,
  BaseURLField,
  EnableToggleCard,
  ModelPickerField,
  PresetSelector,
  SettingsFooterActions,
} from "./AISettingsFields";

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

function resolveSettingsFieldMeta(
  preset: ProviderPreset,
  baseUrl: string,
  model: string,
  config: ConfigView
) {
  const meta = presetById(preset);
  const unsaved = preset !== config.preset || (!config.enabled && !config.hasApiKey);
  const sameSavedOrigin =
    config.hasApiKey &&
    preset === config.preset &&
    urlOrigin(baseUrl) !== "" &&
    urlOrigin(baseUrl) === urlOrigin(config.baseUrl);
  return {
    isDefaultBaseUrl: Boolean(unsaved && meta.baseUrl && baseUrl === meta.baseUrl),
    isDefaultModel: Boolean(unsaved && meta.model && model === meta.model),
    sameSavedOrigin,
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
  const fieldMeta = resolveSettingsFieldMeta(form.preset, form.baseUrl, form.model, config);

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
      <BaseURLField
        preset={form.preset}
        baseUrl={form.baseUrl}
        isDefaultValue={fieldMeta.isDefaultBaseUrl}
        disabled={busy}
        onChange={form.updateBaseUrl}
      />
      <ModelPickerField
        preset={form.preset}
        model={form.model}
        isDefaultValue={fieldMeta.isDefaultModel}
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
        hasSavedKey={fieldMeta.sameSavedOrigin}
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

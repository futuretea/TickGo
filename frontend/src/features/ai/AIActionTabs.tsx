import { useId, useState, type FormEvent, type KeyboardEvent, type RefObject } from "react";
import type { List, TaskView } from "../../generated/mygo";
import { isIMEComposing, preventIMEFormSubmit } from "../../lib/keyboard";
import { summarizeScheduleScope } from "./aiDisplay";
import { AppliedFocusReadyCard } from "./AIProposalPreview";
import { BreakdownTaskPicker, EmptyBreakdownCard, resolveBreakdownChoices } from "./BreakdownTaskPicker";
import type { AppliedFocusReady } from "./aiClient";

export const AI_INPUT_CLS = "tg-input min-h-10 w-full rounded-xl px-3 py-2 text-xs sm:text-sm";

export function ActionButtons({
  submitLabel,
  shortcutHint,
  generating,
  busy,
  disabled,
  onCancel,
}: {
  submitLabel: string;
  shortcutHint?: string;
  generating: boolean;
  busy: boolean;
  disabled: boolean;
  onCancel: () => void;
}) {
  return (
    <div className="flex flex-wrap items-center justify-end gap-2">
      {generating && (
        <button
          type="button"
          onClick={onCancel}
          className="tg-btn-secondary min-h-10 rounded-xl px-3.5 text-xs font-medium"
        >
          取消生成
        </button>
      )}
      <button
        type="submit"
        disabled={disabled || busy}
        className="tg-btn-primary inline-flex min-h-10 items-center gap-1.5 rounded-xl px-4 text-xs font-semibold disabled:opacity-50"
      >
        <span>{generating ? "生成中…" : submitLabel}</span>
        {shortcutHint && !generating && (
          <kbd className="hidden rounded bg-black/20 px-1 py-0.5 font-mono text-[11px] leading-none font-medium text-white sm:inline">
            {shortcutHint}
          </kbd>
        )}
      </button>
    </div>
  );
}

export function DisabledOnboarding({
  ctaRef,
  onOpenSettings,
  onOpenAgents,
}: {
  ctaRef?: RefObject<HTMLButtonElement | null>;
  onOpenSettings: () => void;
  onOpenAgents?: () => void;
}) {
  return (
    <div className="space-y-3 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-5 text-center">
      <h3 className="text-sm font-semibold text-[var(--text-primary)]">AI 助手未开启</h3>
      <p className="mx-auto max-w-sm text-xs leading-relaxed text-[var(--text-secondary)]">
        默认关闭，不主动联网也不会静默改写任务。配置本地 <span translate="no">Ollama</span> 或自有{" "}
        <span translate="no">API Key</span> 即可使用整理录入、对照日历排期、任务拆解与周期复盘。
      </p>
      <div className="flex flex-wrap items-center justify-center gap-2 pt-1">
        <button
          ref={ctaRef}
          type="button"
          onClick={onOpenSettings}
          className="tg-btn-primary min-h-10 rounded-xl px-4 text-xs font-semibold"
        >
          配置 AI 模型
        </button>
        {onOpenAgents && (
          <button
            type="button"
            onClick={onOpenAgents}
            className="tg-btn-secondary min-h-10 rounded-xl px-4 text-xs font-medium"
          >
            接入外部 Agent（CLI / MCP）
          </button>
        )}
      </div>
      <p className="text-[11px] text-[var(--text-tertiary)]">
        普通单机用户可随时关闭此栏，不影响任何待办功能。
      </p>
    </div>
  );
}

export interface CaptureTabProps {
  rawText: string;
  listId: string;
  lists: List[];
  generating: boolean;
  busy: boolean;
  inputRef?: RefObject<HTMLTextAreaElement | null>;
  onRawTextChange: (v: string) => void;
  onListIdChange: (v: string) => void;
  onGenerate: () => void;
  onCancel: () => void;
}

export function CaptureTab(props: CaptureTabProps) {
  const textId = useId();
  const listSelectId = useId();
  const canSubmit = Boolean(props.rawText.trim()) && !props.busy;

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (canSubmit) props.onGenerate();
  };

  const handleKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if ((e.metaKey || e.ctrlKey) && e.key === "Enter" && !isIMEComposing(e)) {
      e.preventDefault();
      if (canSubmit) props.onGenerate();
    }
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-3">
      <div className="space-y-1.5">
        <label htmlFor={textId} className="block text-xs font-medium text-[var(--text-secondary)]">
          粘贴想法、会议纪要或零散待办
        </label>
        <textarea
          ref={props.inputRef}
          id={textId}
          name="captureRawText"
          autoComplete="off"
          rows={4}
          value={props.rawText}
          onChange={(e) => props.onRawTextChange(e.target.value)}
          onKeyDown={handleKeyDown}
          placeholder="例如：周五前完成季度方案初稿，明天上午确认预算排期，顺便预约牙医…"
          className="tg-input min-h-[96px] w-full resize-y rounded-xl p-3 text-sm leading-relaxed"
        />
        <p className="text-[11px] text-[var(--text-tertiary)]">
          点击「提取任务」将先生成可勾选预览，确认前不会改动数据；应用后支持按批次撤销。
        </p>
      </div>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <select
          id={listSelectId}
          aria-label="默认归属清单"
          name="captureListId"
          value={props.listId}
          onChange={(e) => props.onListIdChange(e.target.value)}
          className="tg-input min-h-10 min-w-[140px] flex-1 rounded-xl px-2.5 py-1.5 text-xs"
        >
          <option value="">自动归类或入收集箱</option>
          {props.lists.map((l) => (
            <option key={l.id} value={l.id}>
              清单：{l.name}
            </option>
          ))}
        </select>
        <ActionButtons
          submitLabel="提取任务"
          shortcutHint="⌘↵"
          generating={props.generating}
          busy={props.busy}
          disabled={!props.rawText.trim()}
          onCancel={props.onCancel}
        />
      </div>
    </form>
  );
}

export interface ScheduleTabProps {
  horizonDays: number;
  listId: string;
  goal: string;
  lists: List[];
  tasks: TaskView[];
  generating: boolean;
  busy: boolean;
  inputRef?: RefObject<HTMLInputElement | null>;
  onHorizonChange: (days: number) => void;
  onListIdChange: (v: string) => void;
  onGoalChange: (v: string) => void;
  onGenerate: () => void;
  onCancel: () => void;
}

function ScheduleScopeFooter({
  summary,
  generating,
  busy,
  onCancel,
}: {
  summary: ReturnType<typeof summarizeScheduleScope>;
  generating: boolean;
  busy: boolean;
  onCancel: () => void;
}) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <p className="text-xs text-[var(--text-secondary)] tabular-nums">
        {summary.total === 0
          ? "当前范围内暂无未完成任务。"
          : `共 ${summary.total} 项待办（${summary.overdue} 项逾期 · ${summary.unscheduled} 项未排期）`}
      </p>
      <ActionButtons
        submitLabel="生成排期"
        generating={generating}
        busy={busy}
        disabled={summary.total === 0}
        onCancel={onCancel}
      />
    </div>
  );
}

export function ScheduleTab(props: ScheduleTabProps) {
  const horizonId = useId();
  const listSelectId = useId();
  const goalId = useId();
  const summary = summarizeScheduleScope(props.tasks, props.listId);
  const canSubmit = summary.total > 0 && !props.busy;

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (canSubmit) props.onGenerate();
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-3">
      <div className="grid grid-cols-2 gap-2">
        <div className="space-y-1">
          <label htmlFor={horizonId} className="block text-[11px] font-medium text-[var(--text-secondary)]">
            排期范围
          </label>
          <select id={horizonId} name="scheduleHorizon" value={props.horizonDays} onChange={(e) => props.onHorizonChange(Number(e.target.value))} className="tg-input min-h-10 w-full rounded-xl px-2.5 py-1.5 text-xs">
            <option value={3}>未来 3 天</option>
            <option value={7}>未来 7 天</option>
            <option value={14}>未来 14 天</option>
          </select>
        </div>
        <div className="space-y-1">
          <label htmlFor={listSelectId} className="block text-[11px] font-medium text-[var(--text-secondary)]">
            限定清单
          </label>
          <select id={listSelectId} name="scheduleListId" value={props.listId} onChange={(e) => props.onListIdChange(e.target.value)} className="tg-input min-h-10 w-full rounded-xl px-2.5 py-1.5 text-xs">
            <option value="">全部未完成任务</option>
            {props.lists.map((l) => <option key={l.id} value={l.id}>{l.name}</option>)}
          </select>
        </div>
      </div>
      <div className="space-y-1">
        <label htmlFor={goalId} className="block text-[11px] font-medium text-[var(--text-secondary)]">
          排期偏好（可选）
        </label>
        <input
          ref={props.inputRef}
          id={goalId}
          name="scheduleGoal"
          type="text"
          autoComplete="off"
          value={props.goal}
          onChange={(e) => props.onGoalChange(e.target.value)}
          onKeyDown={preventIMEFormSubmit}
          placeholder="例如：先清逾期项，上午排深度工作，每天不超过 3 项高优…"
          className={AI_INPUT_CLS}
        />
      </div>
      <ScheduleScopeFooter summary={summary} generating={props.generating} busy={props.busy} onCancel={props.onCancel} />
    </form>
  );
}

export interface BreakdownTabProps {
  taskId: string;
  extraContext: string;
  tasks: TaskView[];
  fallbackTask?: { id: string; title: string } | null;
  appliedFocusReady?: AppliedFocusReady | null;
  generating: boolean;
  busy: boolean;
  selectRef?: RefObject<HTMLInputElement | null>;
  onTaskIdChange: (id: string) => void;
  onExtraContextChange: (v: string) => void;
  onGenerate: () => void;
  onCancel: () => void;
  onGoCapture?: () => void;
  onStartFocus?: (taskId: string, minutes: number) => void | Promise<void>;
  onDismissFocusReady?: () => void;
}

function useResetPickingOnTaskChange(
  taskId: string,
  setPicking: (v: boolean) => void,
  setQuery: (v: string) => void
) {
  const [prevTaskId, setPrevTaskId] = useState(taskId);
  if (prevTaskId !== taskId) {
    setPrevTaskId(taskId);
    setPicking(false);
    setQuery("");
  }
}

export function BreakdownTab(props: BreakdownTabProps) {
  const contextId = useId();
  const choices = resolveBreakdownChoices(props.tasks, props.fallbackTask);
  const selectedTask = choices.find((c) => c.id === props.taskId) ?? null;
  const [picking, setPicking] = useState(false);
  const [query, setQuery] = useState("");
  useResetPickingOnTaskChange(props.taskId, setPicking, setQuery);
  const isPicking = picking || !selectedTask;
  const canSubmit = Boolean(props.taskId) && !isPicking && !props.busy;

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (canSubmit) props.onGenerate();
  };

  return (
    <div className="space-y-3">
      {choices.length === 0 ? (
        <EmptyBreakdownCard onGoCapture={props.onGoCapture} />
      ) : (
        <form onSubmit={handleSubmit} className="space-y-3">
          <BreakdownTaskPicker
            choices={choices}
            selectedTask={selectedTask}
            picking={isPicking}
            query={query}
            busy={props.busy}
            searchRef={isPicking ? props.selectRef : undefined}
            onQueryChange={setQuery}
            onStartPicking={() => { setPicking(true); setQuery(""); }}
            onCancelPicking={() => { setPicking(false); setQuery(""); }}
            onSelectTask={(id) => { props.onTaskIdChange(id); setPicking(false); setQuery(""); }}
          />
          <div className="space-y-1">
            <label htmlFor={contextId} className="block text-[11px] font-medium text-[var(--text-secondary)]">
              拆解方向或背景（可选）
            </label>
            <input
              ref={!isPicking ? props.selectRef : undefined}
              id={contextId}
              name="breakdownContext"
              type="text"
              autoComplete="off"
              value={props.extraContext}
              onChange={(e) => props.onExtraContextChange(e.target.value)}
              onKeyDown={preventIMEFormSubmit}
              placeholder="例如：按 25 分钟番茄拆成可执行步骤…"
              className={AI_INPUT_CLS}
            />
            <p className="text-[11px] text-[var(--text-tertiary)]">
              生成后将先预览确认，应用时追加为新子任务（不会覆盖已有子任务），支持批次撤销。
            </p>
          </div>
          <ActionButtons submitLabel="生成步骤" generating={props.generating} busy={props.busy} disabled={!props.taskId || isPicking} onCancel={props.onCancel} />
        </form>
      )}
      {props.appliedFocusReady && props.onDismissFocusReady && (
        <AppliedFocusReadyCard ready={props.appliedFocusReady} busy={props.busy} onStartFocus={props.onStartFocus} onDismiss={props.onDismissFocusReady} />
      )}
    </div>
  );
}

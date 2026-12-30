import { useId, useMemo, useState, type FormEvent, type KeyboardEvent, type RefObject } from "react";
import type { List, TaskView } from "../../generated/mygo";
import { SearchIcon } from "../../components/Icons";
import { isIMEComposing, preventIMEFormSubmit } from "../../lib/keyboard";
import { summarizeScheduleScope, truncateLabel } from "./aiDisplay";
import { AppliedFocusReadyCard } from "./AIProposalPreview";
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
          placeholder="例如：周五前补完接口文档，明天上午找后端确认迁移窗口，顺便预约牙医…"
          className="tg-input min-h-[96px] w-full resize-y rounded-xl p-3 text-sm leading-relaxed"
        />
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

function resolveBreakdownChoices(
  tasks: TaskView[],
  fallbackTask?: { id: string; title: string } | null
): Array<{ id: string; title: string }> {
  const openTasks = tasks.filter((t) => t.status === "todo");
  const out = openTasks.map((t) => ({ id: t.id, title: t.title }));
  if (!fallbackTask) return out;
  const matched = tasks.find((t) => t.id === fallbackTask.id);
  const eligible = !matched || matched.status === "todo";
  if (eligible && !out.some((item) => item.id === fallbackTask.id)) {
    return [fallbackTask, ...out];
  }
  return out;
}

function EmptyBreakdownCard({ onGoCapture }: { onGoCapture?: () => void }) {
  return (
    <div className="space-y-2.5 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-4 text-center text-xs">
      <p className="font-medium text-[var(--text-primary)]">暂无可拆解的未完成任务</p>
      <p className="text-[var(--text-secondary)]">
        先通过「整理录入」或任务列表创建待办，即可在这里拆解子步骤并获取番茄专注建议。
      </p>
      {onGoCapture && (
        <button type="button" onClick={onGoCapture} className="tg-btn-secondary min-h-10 rounded-xl px-3.5 text-xs font-medium">
          前往整理录入
        </button>
      )}
    </div>
  );
}

function LockedBreakdownCard({
  task,
  canSwitch,
  busy,
  onStartPicking,
}: {
  task: { id: string; title: string };
  canSwitch: boolean;
  busy: boolean;
  onStartPicking: () => void;
}) {
  return (
    <div className="flex items-center justify-between gap-2 rounded-xl border border-[var(--accent-border)] bg-[var(--accent-soft)]/50 px-3 py-2.5">
      <div className="min-w-0 flex-1">
        <div className="text-[11px] font-medium text-[var(--accent-text)]">当前拆解目标</div>
        <div className="truncate text-xs font-semibold text-[var(--text-primary)]" title={task.title}>
          {task.title}
        </div>
      </div>
      {canSwitch && (
        <button
          type="button"
          disabled={busy}
          onClick={onStartPicking}
          className="tg-btn-secondary min-h-9 shrink-0 rounded-lg px-2.5 text-xs font-medium disabled:opacity-50"
        >
          更换任务
        </button>
      )}
    </div>
  );
}

function BreakdownChoiceList({
  items,
  selectedId,
  busy,
  onSelect,
}: {
  items: Array<{ id: string; title: string }>;
  selectedId?: string;
  busy: boolean;
  onSelect: (id: string) => void;
}) {
  if (items.length === 0) {
    return <p className="px-1 py-2 text-center text-xs text-[var(--text-tertiary)]">没有匹配的未完成任务</p>;
  }
  return (
    <div role="listbox" aria-label="可选拆解任务" className="max-h-40 space-y-1 overflow-y-auto">
      {items.map((item) => {
        const active = selectedId === item.id;
        return (
          <button
            key={item.id}
            type="button"
            role="option"
            aria-selected={active}
            disabled={busy}
            onClick={() => onSelect(item.id)}
            className={`flex min-h-9 w-full items-center justify-between rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors ${
              active
                ? "bg-[var(--accent-soft)] font-medium text-[var(--accent-text)]"
                : "text-[var(--text-primary)] hover:bg-[var(--bg-hover)]"
            }`}
          >
            <span className="truncate">{truncateLabel(item.title, 48)}</span>
          </button>
        );
      })}
    </div>
  );
}

function BreakdownSearchRow({
  query,
  busy,
  canCancel,
  searchRef,
  onQueryChange,
  onCancel,
}: {
  query: string;
  busy: boolean;
  canCancel: boolean;
  searchRef?: RefObject<HTMLInputElement | null>;
  onQueryChange: (v: string) => void;
  onCancel: () => void;
}) {
  const handleKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter") {
      e.preventDefault();
      return;
    }
    if (e.key === "Escape" && canCancel && !isIMEComposing(e)) {
      e.preventDefault();
      e.stopPropagation();
      onCancel();
    }
  };
  return (
    <div className="flex items-center gap-1.5">
      <div className="relative min-w-0 flex-1">
        <SearchIcon className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-[var(--text-tertiary)]" />
        <input
          ref={searchRef}
          type="search"
          aria-label="搜索要拆解的任务"
          value={query}
          disabled={busy}
          onChange={(e) => onQueryChange(e.target.value)}
          onKeyDown={handleKeyDown}
          placeholder="搜索未完成任务标题…"
          className="tg-input min-h-9 w-full rounded-lg py-1.5 pr-3 pl-8 text-xs"
        />
      </div>
      {canCancel && (
        <button
          type="button"
          disabled={busy}
          onClick={onCancel}
          className="tg-btn-secondary min-h-9 shrink-0 rounded-lg px-2.5 text-xs font-medium disabled:opacity-50"
        >
          取消
        </button>
      )}
    </div>
  );
}

function BreakdownTaskPicker({
  choices,
  selectedTask,
  picking,
  query,
  busy,
  searchRef,
  onQueryChange,
  onStartPicking,
  onCancelPicking,
  onSelectTask,
}: {
  choices: Array<{ id: string; title: string }>;
  selectedTask: { id: string; title: string } | null;
  picking: boolean;
  query: string;
  busy: boolean;
  searchRef?: RefObject<HTMLInputElement | null>;
  onQueryChange: (v: string) => void;
  onStartPicking: () => void;
  onCancelPicking: () => void;
  onSelectTask: (id: string) => void;
}) {
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return choices.slice(0, 8);
    return choices.filter((item) => item.title.toLowerCase().includes(q)).slice(0, 8);
  }, [choices, query]);

  if (selectedTask && !picking) {
    return (
      <LockedBreakdownCard
        task={selectedTask}
        canSwitch={choices.length > 1}
        busy={busy}
        onStartPicking={onStartPicking}
      />
    );
  }

  return (
    <div className="space-y-2 rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-2.5">
      <BreakdownSearchRow
        query={query}
        busy={busy}
        canCancel={Boolean(selectedTask)}
        searchRef={searchRef}
        onQueryChange={onQueryChange}
        onCancel={onCancelPicking}
      />
      <BreakdownChoiceList items={filtered} selectedId={selectedTask?.id} busy={busy} onSelect={onSelectTask} />
    </div>
  );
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

import { useMemo, type KeyboardEvent, type RefObject } from "react";
import type { Priority } from "../generated/mygo";
import { isIMEComposing } from "../lib/keyboard";
import { PRIORITY_DOT } from "../lib/quickaddPreview";
import { SearchIcon } from "./Icons";

export interface SearchableTaskOption {
  id: string;
  title: string;
  priority?: Priority;
  subtaskCount?: number;
  isToday?: boolean;
  isOverdue?: boolean;
}

export interface SearchableTaskPickerProps {
  options: SearchableTaskOption[];
  selectedId?: string | null;
  query: string;
  disabled?: boolean;
  allowNone?: boolean;
  noneLabel?: string;
  canCancel?: boolean;
  sortTodayFirst?: boolean;
  maxVisible?: number;
  searchPlaceholder?: string;
  searchAriaLabel?: string;
  listboxAriaLabel?: string;
  emptyMessage?: string;
  searchRef?: RefObject<HTMLInputElement | null>;
  onQueryChange: (v: string) => void;
  onSelect: (id: string) => void;
  onSelectNone?: () => void;
  onCancel?: () => void;
}

function truncateText(text: string, maxLen: number): string {
  const chars = [...text];
  return chars.length <= maxLen ? text : `${chars.slice(0, maxLen).join("")}…`;
}

function rankOption(opt: SearchableTaskOption): number {
  if (opt.isToday) return 0;
  if (opt.isOverdue) return 1;
  return 2;
}

function TaskOptionRow({
  item,
  active,
  disabled,
  onSelect,
}: {
  item: SearchableTaskOption;
  active: boolean;
  disabled: boolean;
  onSelect: (id: string) => void;
}) {
  const dotCls = PRIORITY_DOT[item.priority ?? 0] ?? PRIORITY_DOT[0];
  return (
    <button
      type="button"
      role="option"
      aria-selected={active}
      disabled={disabled}
      onClick={() => onSelect(item.id)}
      className={`flex min-h-10 w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors ${
        active
          ? "bg-[var(--accent-soft)] font-medium text-[var(--accent-text)]"
          : "text-[var(--text-primary)] hover:bg-[var(--bg-hover)]"
      }`}
    >
      <span className="flex min-w-0 items-center gap-2">
        <span aria-hidden="true" className={`h-2 w-2 shrink-0 rounded-full ${dotCls}`} />
        <span className="truncate">{truncateText(item.title, 44)}</span>
      </span>
      <span className="flex shrink-0 items-center gap-1">
        {item.isToday && (
          <span className="rounded bg-[var(--accent-soft)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--accent-text)]">
            今天
          </span>
        )}
        {!item.isToday && item.isOverdue && (
          <span className="rounded bg-[var(--status-danger-soft)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--status-danger-text)]">
            已过期
          </span>
        )}
        {Boolean(item.subtaskCount && item.subtaskCount > 0) && (
          <span className="rounded bg-[var(--bg-surface-muted)] px-1.5 py-0.5 text-[10px] tabular-nums text-[var(--text-tertiary)]">
            已有 {item.subtaskCount} 条子任务
          </span>
        )}
      </span>
    </button>
  );
}

function PickerSearchRow({
  query,
  disabled,
  canCancel,
  searchPlaceholder,
  searchAriaLabel,
  searchRef,
  onQueryChange,
  onCancel,
}: {
  query: string;
  disabled: boolean;
  canCancel: boolean;
  searchPlaceholder: string;
  searchAriaLabel: string;
  searchRef?: RefObject<HTMLInputElement | null>;
  onQueryChange: (v: string) => void;
  onCancel?: () => void;
}) {
  const handleKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter") {
      e.preventDefault();
      return;
    }
    if (e.key === "Escape" && canCancel && onCancel && !isIMEComposing(e)) {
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
          aria-label={searchAriaLabel}
          value={query}
          disabled={disabled}
          onChange={(e) => onQueryChange(e.target.value)}
          onKeyDown={handleKeyDown}
          placeholder={searchPlaceholder}
          className="tg-input min-h-10 w-full rounded-lg py-1.5 pr-3 pl-8 text-xs"
        />
      </div>
      {canCancel && onCancel && (
        <button
          type="button"
          disabled={disabled}
          onClick={onCancel}
          className="tg-btn-secondary min-h-10 shrink-0 rounded-lg px-2.5 text-xs font-medium disabled:opacity-50"
        >
          取消
        </button>
      )}
    </div>
  );
}

export function SearchableTaskPicker({
  options,
  selectedId,
  query,
  disabled = false,
  allowNone = false,
  noneLabel = "自由专注（不关联任务）",
  canCancel = false,
  sortTodayFirst = false,
  maxVisible = 20,
  searchPlaceholder = "搜索未完成任务标题…",
  searchAriaLabel = "搜索任务",
  listboxAriaLabel = "可选任务",
  emptyMessage = "没有匹配的未完成任务",
  searchRef,
  onQueryChange,
  onSelect,
  onSelectNone,
  onCancel,
}: SearchableTaskPickerProps) {
  const filtered = useMemo(() => {
    const ordered = sortTodayFirst
      ? [...options].sort((a, b) => rankOption(a) - rankOption(b) || (b.priority ?? 0) - (a.priority ?? 0))
      : options;
    const q = query.trim().toLowerCase();
    const matched = q ? ordered.filter((item) => item.title.toLowerCase().includes(q)) : ordered;
    return matched.slice(0, maxVisible);
  }, [options, query, sortTodayFirst, maxVisible]);

  return (
    <div className="space-y-2">
      <PickerSearchRow
        query={query}
        disabled={disabled}
        canCancel={canCancel}
        searchPlaceholder={searchPlaceholder}
        searchAriaLabel={searchAriaLabel}
        searchRef={searchRef}
        onQueryChange={onQueryChange}
        onCancel={onCancel}
      />

      <div role="listbox" aria-label={listboxAriaLabel} className="max-h-48 space-y-1 overflow-y-auto">
        {allowNone && onSelectNone && !query.trim() && (
          <button
            type="button"
            role="option"
            aria-selected={!selectedId}
            disabled={disabled}
            onClick={onSelectNone}
            className={`flex min-h-10 w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors ${
              !selectedId
                ? "bg-[var(--accent-soft)] font-medium text-[var(--accent-text)]"
                : "text-[var(--text-secondary)] hover:bg-[var(--bg-hover)]"
            }`}
          >
            <span className="truncate">{noneLabel}</span>
          </button>
        )}

        {filtered.length === 0 ? (
          <p className="px-1 py-2 text-center text-xs text-[var(--text-tertiary)]">{emptyMessage}</p>
        ) : (
          filtered.map((item) => (
            <TaskOptionRow
              key={item.id}
              item={item}
              active={selectedId === item.id}
              disabled={disabled}
              onSelect={onSelect}
            />
          ))
        )}
      </div>
    </div>
  );
}

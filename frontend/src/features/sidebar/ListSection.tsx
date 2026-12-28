import { useState, type FormEvent } from "react";
import type { List, SidebarCounts } from "../../generated/mygo";
import { PencilIcon, PlusIcon, TrashIcon } from "../../components/Icons";
import { preventIMEFormSubmit } from "../../lib/keyboard";
import { LIST_COLORS } from "../../lib/taskMeta";

interface ListSectionProps {
  lists: List[];
  counts: SidebarCounts | null;
  activeListId?: string;
  onSelectList: (id: string) => void;
  onCreateList: (name: string, color: string) => Promise<boolean>;
  onUpdateList: (id: string, name: string, color: string) => Promise<boolean>;
  onRequestDeleteList: (id: string, name: string, count: number) => void;
}

function ColorSwatchRow({ selected, onSelect }: { selected: string; onSelect: (c: string) => void }) {
  return (
    <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="选择清单颜色">
      {LIST_COLORS.map((c) => (
        <button
          key={c.value}
          type="button"
          onClick={() => onSelect(c.value)}
          aria-label={`颜色：${c.name}`}
          aria-pressed={selected === c.value}
          className={`flex h-10 w-10 items-center justify-center rounded-full transition-transform duration-[var(--duration-fast)] ease-[var(--ease-spring)] active:scale-90 md:h-7 md:w-7 ${
            selected === c.value
              ? "scale-110 ring-2 ring-[var(--accent)] ring-offset-1 ring-offset-[var(--bg-surface)]"
              : "hover:scale-105"
          }`}
        >
          <span aria-hidden="true" className="h-4.5 w-4.5 rounded-full" style={{ backgroundColor: c.value }} />
        </button>
      ))}
    </div>
  );
}

function ListForm({
  inputName,
  ariaLabel,
  placeholder,
  submitLabel,
  name,
  color,
  submitting,
  onNameChange,
  onColorChange,
  onCancel,
  onSubmit,
}: {
  inputName: string;
  ariaLabel: string;
  placeholder: string;
  submitLabel: string;
  name: string;
  color: string;
  submitting: boolean;
  onNameChange: (v: string) => void;
  onColorChange: (v: string) => void;
  onCancel: () => void;
  onSubmit: (e: FormEvent) => void;
}) {
  return (
    <form onSubmit={onSubmit} className="tg-panel-enter mb-2 space-y-2.5 rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-2.5 shadow-[var(--shadow-card)]">
      <input
        type="text"
        name={inputName}
        autoComplete="off"
        aria-label={ariaLabel}
        value={name}
        onChange={(e) => onNameChange(e.target.value)}
        onKeyDown={preventIMEFormSubmit}
        placeholder={placeholder}
        className="tg-input min-h-10 w-full rounded-lg px-2.5 py-1.5 text-sm md:min-h-8"
      />
      <ColorSwatchRow selected={color} onSelect={onColorChange} />
      <div className="flex justify-end gap-1.5">
        <button type="button" onClick={onCancel} className="tg-btn-ghost min-h-10 rounded-lg px-3 py-1 text-xs font-medium md:min-h-8 md:px-2.5">
          取消
        </button>
        <button type="submit" disabled={submitting || !name.trim()} className="tg-btn-primary min-h-10 rounded-lg px-3.5 py-1 text-xs font-medium disabled:opacity-50 md:min-h-8 md:px-3">
          {submitting ? "保存中…" : submitLabel}
        </button>
      </div>
    </form>
  );
}

function ListRow({
  list,
  count,
  active,
  onSelect,
  onEdit,
  onDelete,
}: {
  list: List;
  count: number;
  active: boolean;
  onSelect: () => void;
  onEdit: () => void;
  onDelete: () => void;
}) {
  return (
    <div className="group relative flex items-center gap-0.5">
      <button
        type="button"
        onClick={onSelect}
        aria-current={active ? "page" : undefined}
        className={`relative flex min-h-10 min-w-0 flex-1 items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-[13.5px] transition-[background-color,color,scale] duration-[var(--duration-fast)] ease-[var(--ease-standard)] active:scale-[0.985] ${
          active
            ? "bg-[var(--accent-soft)] font-medium text-[var(--accent-text)]"
            : "text-[var(--text-primary)] hover:bg-[var(--bg-hover)] active:bg-[var(--bg-active)]"
        }`}
      >
        <span
          aria-hidden="true"
          className={`pointer-events-none absolute top-2 bottom-2 left-0 w-[2.5px] rounded-full bg-[var(--accent)] transition-[opacity,scale] duration-[var(--duration-fast)] ease-[var(--ease-decelerate)] ${
            active ? "scale-y-100 opacity-100" : "scale-y-50 opacity-0"
          }`}
        />
        <span aria-hidden="true" className="h-2.5 w-2.5 shrink-0 rounded-full" style={{ backgroundColor: list.color || LIST_COLORS[0].value }} />
        <span className="min-w-0 flex-1 truncate text-left">{list.name}</span>
        {count > 0 && (
          <span className={`shrink-0 text-xs tabular-nums transition-opacity md:group-hover:opacity-0 md:group-focus-within:opacity-0 ${active ? "text-[var(--accent-text)]" : "text-[var(--text-tertiary)]"}`}>
            {count}
          </span>
        )}
      </button>
      <div className="flex shrink-0 items-center gap-0.5 rounded-lg md:pointer-events-none md:absolute md:right-0.5 md:bg-[var(--bg-sidebar)] md:opacity-0 md:transition-opacity md:group-hover:pointer-events-auto md:group-hover:opacity-100 md:group-focus-within:pointer-events-auto md:group-focus-within:opacity-100">
        <button type="button" onClick={onEdit} aria-label={`编辑清单 ${list.name}`} title="编辑清单" className="tg-btn-ghost flex h-10 w-10 items-center justify-center rounded-md md:h-9 md:w-9">
          <PencilIcon className="h-3.5 w-3.5" />
        </button>
        <button type="button" onClick={onDelete} aria-label={`删除清单 ${list.name}`} title="删除清单（任务将回到收集箱）" className="flex h-10 w-10 items-center justify-center rounded-md text-[var(--text-secondary)] transition-colors hover:bg-[var(--status-danger-soft)] hover:text-[var(--status-danger-text)] md:h-9 md:w-9">
          <TrashIcon className="h-3.5 w-3.5" />
        </button>
      </div>
    </div>
  );
}

export function ListSection({ lists, counts, activeListId, onSelectList, onCreateList, onUpdateList, onRequestDeleteList }: ListSectionProps) {
  const [adding, setAdding] = useState(false);
  const [newName, setNewName] = useState("");
  const [newColor, setNewColor] = useState(LIST_COLORS[0].value);
  const [editing, setEditing] = useState<{ id: string; name: string; color: string } | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const runSave = async (fn: () => Promise<void>) => {
    if (submitting) return;
    setSubmitting(true);
    try {
      await fn();
    } finally {
      setSubmitting(false);
    }
  };

  const handleCreate = (e: FormEvent) => {
    e.preventDefault();
    const trimmed = newName.trim();
    if (!trimmed) return;
    void runSave(async () => {
      if (await onCreateList(trimmed, newColor)) {
        setNewName("");
        setAdding(false);
      }
    });
  };

  const handleUpdate = (e: FormEvent) => {
    e.preventDefault();
    if (!editing || !editing.name.trim()) return;
    const { id, name, color } = editing;
    void runSave(async () => {
      if (await onUpdateList(id, name.trim(), color)) setEditing(null);
    });
  };

  return (
    <section aria-label="自定义清单">
      <div className="mb-1 flex items-center justify-between px-2">
        <span className="text-[11px] font-semibold tracking-wider text-[var(--text-tertiary)] uppercase">清单</span>
        <button type="button" onClick={() => setAdding((v) => !v)} aria-label="新建清单" aria-expanded={adding} title="新建清单" className="tg-btn-ghost flex h-10 w-10 items-center justify-center rounded-md md:h-8 md:w-8">
          <PlusIcon className={`h-4 w-4 transition-transform duration-[var(--duration-fast)] ease-[var(--ease-decelerate)] ${adding ? "rotate-45" : ""}`} />
        </button>
      </div>
      {adding && (
        <ListForm inputName="newListName" ariaLabel="新清单名称" placeholder="清单名称…" submitLabel="创建" name={newName} color={newColor} submitting={submitting} onNameChange={setNewName} onColorChange={setNewColor} onCancel={() => setAdding(false)} onSubmit={handleCreate} />
      )}
      <div className="space-y-0.5">
        {lists.map((list) => {
          const cnt = counts?.byList?.[list.id] ?? 0;
          if (editing?.id === list.id) {
            return <ListForm key={list.id} inputName="editListName" ariaLabel="编辑清单名称" placeholder="清单名称…" submitLabel="保存" name={editing.name} color={editing.color} submitting={submitting} onNameChange={(n) => setEditing({ ...editing, name: n })} onColorChange={(c) => setEditing({ ...editing, color: c })} onCancel={() => setEditing(null)} onSubmit={handleUpdate} />;
          }
          return <ListRow key={list.id} list={list} count={cnt} active={activeListId === list.id} onSelect={() => onSelectList(list.id)} onEdit={() => setEditing({ id: list.id, name: list.name, color: list.color || LIST_COLORS[0].value })} onDelete={() => onRequestDeleteList(list.id, list.name, cnt)} />;
        })}
      </div>
    </section>
  );
}

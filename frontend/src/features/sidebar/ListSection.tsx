import { useState, type FormEvent } from "react";
import type { List, SidebarCounts } from "../../generated/mygo";
import { PencilIcon, PlusIcon, TrashIcon } from "../../components/Icons";
import { LIST_COLORS } from "../../lib/format";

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
          className={`flex h-7 w-7 items-center justify-center rounded-full transition-transform ${
            selected === c.value
              ? "ring-2 ring-indigo-600 ring-offset-1 dark:ring-indigo-400 dark:ring-offset-slate-950"
              : "hover:scale-105"
          }`}
        >
          <span aria-hidden="true" className="h-5 w-5 rounded-full" style={{ backgroundColor: c.value }} />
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
    <form onSubmit={onSubmit} className="mb-2 space-y-2 rounded-lg border border-indigo-300 bg-white p-2.5 dark:border-indigo-700 dark:bg-slate-950">
      <input
        type="text"
        name={inputName}
        autoComplete="off"
        aria-label={ariaLabel}
        value={name}
        onChange={(e) => onNameChange(e.target.value)}
        placeholder={placeholder}
        className="w-full rounded-md border border-slate-200 bg-white px-2.5 py-1.5 text-sm text-slate-900 focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
      />
      <ColorSwatchRow selected={color} onSelect={onColorChange} />
      <div className="flex justify-end gap-1.5">
        <button type="button" onClick={onCancel} className="min-h-8 rounded-md px-2.5 py-1 text-xs font-medium text-slate-600 transition-colors hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800">
          取消
        </button>
        <button type="submit" disabled={submitting || !name.trim()} className="min-h-8 rounded-md bg-indigo-600 px-3 py-1 text-xs font-medium text-white transition-colors hover:bg-indigo-700 active:bg-indigo-800 disabled:opacity-50">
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
    <div className="group flex items-center gap-1">
      <button
        type="button"
        onClick={onSelect}
        aria-current={active ? "page" : undefined}
        className={`flex min-h-10 min-w-0 flex-1 items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-sm transition-colors ${
          active
            ? "bg-indigo-600/12 font-medium text-indigo-700 dark:bg-indigo-500/20 dark:text-indigo-300"
            : "text-slate-700 hover:bg-slate-200/70 active:bg-slate-200 dark:text-slate-200 dark:hover:bg-slate-800/80"
        }`}
      >
        <span aria-hidden="true" className="h-2.5 w-2.5 shrink-0 rounded-full" style={{ backgroundColor: list.color || LIST_COLORS[0].value }} />
        <span className="min-w-0 flex-1 truncate text-left">{list.name}</span>
        {count > 0 && <span className="shrink-0 text-xs tabular-nums text-slate-600 dark:text-slate-400">{count}</span>}
      </button>
      <div className="flex shrink-0 items-center gap-0.5 md:opacity-0 md:transition-opacity md:group-hover:opacity-100 md:group-focus-within:opacity-100">
        <button type="button" onClick={onEdit} aria-label={`编辑清单 ${list.name}`} title="编辑清单" className="flex h-9 w-9 items-center justify-center rounded-md text-slate-600 transition-colors hover:bg-slate-200 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-100">
          <PencilIcon className="h-3.5 w-3.5" />
        </button>
        <button type="button" onClick={onDelete} aria-label={`删除清单 ${list.name}`} title="删除清单（任务将回到收集箱）" className="flex h-9 w-9 items-center justify-center rounded-md text-slate-600 transition-colors hover:bg-rose-100 hover:text-rose-700 dark:text-slate-400 dark:hover:bg-rose-950/60 dark:hover:text-rose-300">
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
        <span className="text-xs font-semibold tracking-wider text-slate-600 uppercase dark:text-slate-400">清单</span>
        <button type="button" onClick={() => setAdding((v) => !v)} aria-label="新建清单" aria-expanded={adding} title="新建清单" className="flex h-8 w-8 items-center justify-center rounded-md text-slate-600 transition-colors hover:bg-slate-200 hover:text-slate-900 active:bg-slate-300 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-100">
          <PlusIcon className="h-4 w-4" />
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

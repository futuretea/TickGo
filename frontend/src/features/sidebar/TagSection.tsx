import { useState, type FormEvent } from "react";
import type { SidebarCounts, Tag } from "../../generated/mygo";
import { PencilIcon, PlusIcon, TrashIcon } from "../../components/Icons";

interface TagSectionProps {
  tags: Tag[];
  counts: SidebarCounts | null;
  activeTagId?: string;
  onSelectTag: (id: string) => void;
  onCreateTag: (name: string) => Promise<Tag | undefined>;
  onUpdateTag: (id: string, name: string) => Promise<boolean>;
  onRequestDeleteTag: (id: string, name: string, count: number) => void;
}

function TagEditForm({
  value,
  submitting,
  onChange,
  onCancel,
  onSubmit,
}: {
  value: string;
  submitting: boolean;
  onChange: (v: string) => void;
  onCancel: () => void;
  onSubmit: (e: FormEvent) => void;
}) {
  return (
    <form onSubmit={onSubmit} className="flex items-center gap-1.5 px-1 py-1">
      <input
        type="text"
        name="editTagName"
        autoComplete="off"
        aria-label="编辑标签名称"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        className="min-w-0 flex-1 rounded-md border border-indigo-400 bg-white px-2 py-1 text-xs text-slate-900 focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-indigo-600 dark:bg-slate-950 dark:text-slate-100"
      />
      <button type="submit" disabled={submitting || !value.trim()} className="min-h-8 shrink-0 rounded-md bg-indigo-600 px-2.5 text-xs font-medium text-white hover:bg-indigo-700 disabled:opacity-50">
        保存
      </button>
      <button type="button" onClick={onCancel} className="min-h-8 shrink-0 rounded-md px-2 text-xs text-slate-600 hover:bg-slate-200 dark:text-slate-300 dark:hover:bg-slate-800">
        取消
      </button>
    </form>
  );
}

function TagRow({
  tag,
  count,
  active,
  onSelect,
  onEdit,
  onDelete,
}: {
  tag: Tag;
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
        className={`flex min-h-9 min-w-0 flex-1 items-center gap-2 rounded-lg px-2.5 py-1 text-sm transition-colors ${
          active
            ? "bg-indigo-600 font-medium text-white"
            : "text-slate-700 hover:bg-slate-200/70 active:bg-slate-200 dark:text-slate-200 dark:hover:bg-slate-800/80"
        }`}
      >
        <span className="min-w-0 flex-1 truncate text-left">#{tag.name}</span>
        {count > 0 && (
          <span className={`shrink-0 text-xs tabular-nums ${active ? "text-indigo-100" : "text-slate-600 dark:text-slate-400"}`}>
            {count}
          </span>
        )}
      </button>
      <div className="flex shrink-0 items-center gap-0.5 md:opacity-0 md:transition-opacity md:group-hover:opacity-100 md:group-focus-within:opacity-100">
        <button type="button" onClick={onEdit} aria-label={`编辑标签 ${tag.name}`} title="重命名标签" className="flex h-9 w-9 items-center justify-center rounded-md text-slate-600 transition-colors hover:bg-slate-200 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-100">
          <PencilIcon className="h-3.5 w-3.5" />
        </button>
        <button type="button" onClick={onDelete} aria-label={`删除标签 ${tag.name}`} title="删除标签" className="flex h-9 w-9 items-center justify-center rounded-md text-slate-600 transition-colors hover:bg-rose-100 hover:text-rose-700 dark:text-slate-400 dark:hover:bg-rose-950/60 dark:hover:text-rose-300">
          <TrashIcon className="h-3.5 w-3.5" />
        </button>
      </div>
    </div>
  );
}

export function TagSection({ tags, counts, activeTagId, onSelectTag, onCreateTag, onUpdateTag, onRequestDeleteTag }: TagSectionProps) {
  const [adding, setAdding] = useState(false);
  const [newName, setNewName] = useState("");
  const [editing, setEditing] = useState<{ id: string; name: string } | null>(null);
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
      if (await onCreateTag(trimmed)) {
        setNewName("");
        setAdding(false);
      }
    });
  };

  const handleUpdate = (e: FormEvent) => {
    e.preventDefault();
    if (!editing || !editing.name.trim()) return;
    const { id, name } = editing;
    void runSave(async () => {
      if (await onUpdateTag(id, name.trim())) setEditing(null);
    });
  };

  return (
    <section aria-label="标签">
      <div className="mb-1 flex items-center justify-between px-2">
        <span className="text-xs font-semibold tracking-wider text-slate-600 uppercase dark:text-slate-400">标签</span>
        <button type="button" onClick={() => setAdding((v) => !v)} aria-label="新建标签" aria-expanded={adding} title="新建标签" className="flex h-8 w-8 items-center justify-center rounded-md text-slate-600 transition-colors hover:bg-slate-200 hover:text-slate-900 active:bg-slate-300 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-100">
          <PlusIcon className="h-4 w-4" />
        </button>
      </div>
      {adding && (
        <form onSubmit={handleCreate} className="mb-2 flex items-center gap-1.5 px-1">
          <input type="text" name="newTagName" autoComplete="off" aria-label="新标签名称" value={newName} onChange={(e) => setNewName(e.target.value)} placeholder="标签名…" className="min-w-0 flex-1 rounded-md border border-slate-200 bg-white px-2.5 py-1.5 text-sm text-slate-900 focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100" />
          <button type="submit" disabled={submitting || !newName.trim()} className="min-h-9 shrink-0 rounded-md bg-indigo-600 px-3 py-1 text-xs font-medium text-white transition-colors hover:bg-indigo-700 active:bg-indigo-800 disabled:opacity-50">
            添加
          </button>
        </form>
      )}
      <div className="space-y-0.5">
        {tags.map((tag) => {
          const cnt = counts?.byTag?.[tag.id] ?? 0;
          if (editing?.id === tag.id) {
            return <TagEditForm key={tag.id} value={editing.name} submitting={submitting} onChange={(n) => setEditing({ ...editing, name: n })} onCancel={() => setEditing(null)} onSubmit={handleUpdate} />;
          }
          return <TagRow key={tag.id} tag={tag} count={cnt} active={activeTagId === tag.id} onSelect={() => onSelectTag(tag.id)} onEdit={() => setEditing({ id: tag.id, name: tag.name })} onDelete={() => onRequestDeleteTag(tag.id, tag.name, cnt)} />;
        })}
      </div>
    </section>
  );
}

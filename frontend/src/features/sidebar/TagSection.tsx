import { useState, type FormEvent } from "react";
import type { SidebarCounts, Tag } from "../../generated/mygo";
import { PencilIcon, PlusIcon, TrashIcon } from "../../components/Icons";
import { preventIMEFormSubmit } from "../../lib/keyboard";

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
    <form onSubmit={onSubmit} className="tg-panel-enter flex items-center gap-1.5 px-1 py-1">
      <input
        type="text"
        name="editTagName"
        autoComplete="off"
        aria-label="编辑标签名称"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={preventIMEFormSubmit}
        className="tg-input min-h-10 min-w-0 flex-1 rounded-lg px-2.5 py-1 text-xs md:min-h-8"
      />
      <button type="submit" disabled={submitting || !value.trim()} className="tg-btn-primary min-h-10 shrink-0 rounded-lg px-3 text-xs font-medium disabled:opacity-50 md:min-h-8 md:px-2.5">
        保存
      </button>
      <button type="button" onClick={onCancel} className="tg-btn-ghost min-h-10 shrink-0 rounded-lg px-2.5 text-xs md:min-h-8 md:px-2">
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
    <div className="group relative flex items-center gap-0.5">
      <button
        type="button"
        onClick={onSelect}
        aria-current={active ? "page" : undefined}
        className={`relative flex min-h-10 min-w-0 flex-1 items-center gap-2 rounded-lg px-2.5 py-1 text-[13.5px] transition-[background-color,color,scale] duration-[var(--duration-fast)] ease-[var(--ease-standard)] active:scale-[0.985] md:min-h-9 ${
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
        <span className="min-w-0 flex-1 truncate text-left">
          <span className="mr-0.5 text-[var(--text-tertiary)]">#</span>
          {tag.name}
        </span>
        {count > 0 && (
          <span className={`shrink-0 text-xs tabular-nums transition-opacity md:group-hover:opacity-0 md:group-focus-within:opacity-0 ${active ? "text-[var(--accent-text)]" : "text-[var(--text-tertiary)]"}`}>
            {count}
          </span>
        )}
      </button>
      <div className="flex shrink-0 items-center gap-0.5 rounded-lg md:pointer-events-none md:absolute md:right-0.5 md:bg-[var(--bg-sidebar)] md:opacity-0 md:transition-opacity md:group-hover:pointer-events-auto md:group-hover:opacity-100 md:group-focus-within:pointer-events-auto md:group-focus-within:opacity-100">
        <button type="button" onClick={onEdit} aria-label={`编辑标签 ${tag.name}`} title="重命名标签" className="tg-btn-ghost flex h-10 w-10 items-center justify-center rounded-md md:h-9 md:w-9">
          <PencilIcon className="h-3.5 w-3.5" />
        </button>
        <button type="button" onClick={onDelete} aria-label={`删除标签 ${tag.name}`} title="删除标签" className="flex h-10 w-10 items-center justify-center rounded-md text-[var(--text-secondary)] transition-colors hover:bg-[var(--status-danger-soft)] hover:text-[var(--status-danger-text)] md:h-9 md:w-9">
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
        <span className="text-[11px] font-semibold tracking-wider text-[var(--text-tertiary)] uppercase">标签</span>
        <button type="button" onClick={() => setAdding((v) => !v)} aria-label="新建标签" aria-expanded={adding} title="新建标签" className="tg-btn-ghost flex h-10 w-10 items-center justify-center rounded-md md:h-8 md:w-8">
          <PlusIcon className={`h-4 w-4 transition-transform duration-[var(--duration-fast)] ease-[var(--ease-decelerate)] ${adding ? "rotate-45" : ""}`} />
        </button>
      </div>
      {adding && (
        <form onSubmit={handleCreate} className="tg-panel-enter mb-2 flex items-center gap-1.5 px-1">
          <input type="text" name="newTagName" autoComplete="off" aria-label="新标签名称" value={newName} onChange={(e) => setNewName(e.target.value)} onKeyDown={preventIMEFormSubmit} placeholder="标签名…" className="tg-input min-h-10 min-w-0 flex-1 rounded-lg px-2.5 py-1.5 text-sm md:min-h-9" />
          <button type="submit" disabled={submitting || !newName.trim()} className="tg-btn-primary min-h-10 shrink-0 rounded-lg px-3 py-1 text-xs font-medium disabled:opacity-50 md:min-h-9">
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

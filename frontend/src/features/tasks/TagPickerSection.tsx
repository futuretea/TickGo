import { useState, type FormEvent } from "react";
import type { Tag } from "../../generated/mygo";
import { preventIMEFormSubmit } from "../../lib/keyboard";

interface TagPickerSectionProps {
  taskId: string;
  tags: Tag[];
  assignedTagIds: string[];
  onSetTags: (taskId: string, tagIds: string[]) => Promise<void>;
  onCreateTag: (name: string) => Promise<Tag | undefined>;
}

function TagChips({
  tags,
  assignedTagIds,
  onToggle,
}: {
  tags: Tag[];
  assignedTagIds: string[];
  onToggle: (id: string) => void;
}) {
  if (tags.length === 0) {
    return (
      <span className="text-xs text-[var(--text-tertiary)]">
        暂无标签，点击右上角「+ 新建标签」可直接添加
      </span>
    );
  }
  return (
    <div className="flex flex-wrap gap-1.5">
      {tags.map((tag) => {
        const assigned = assignedTagIds.includes(tag.id);
        return (
          <button
            key={tag.id}
            type="button"
            aria-pressed={assigned}
            onClick={() => onToggle(tag.id)}
            className={`tg-pressable min-h-10 max-w-full truncate rounded-lg border px-2.5 py-1 text-xs font-medium lg:min-h-8 ${
              assigned
                ? "border-[var(--accent-border)] bg-[var(--accent-soft)] text-[var(--accent-text)] hover:bg-[var(--accent-soft-hover)]"
                : "border-[var(--border-subtle)] bg-[var(--bg-surface-muted)] text-[var(--text-secondary)] hover:border-[var(--border-default)] hover:text-[var(--text-primary)]"
            }`}
          >
            #{tag.name}
          </button>
        );
      })}
    </div>
  );
}

export function TagPickerSection({
  taskId,
  tags,
  assignedTagIds,
  onSetTags,
  onCreateTag,
}: TagPickerSectionProps) {
  const [adding, setAdding] = useState(false);
  const [draftTag, setDraftTag] = useState("");
  const [submitting, setSubmitting] = useState(false);

  const toggleTag = (tagId: string) => {
    const next = assignedTagIds.includes(tagId)
      ? assignedTagIds.filter((id) => id !== tagId)
      : [...assignedTagIds, tagId];
    void onSetTags(taskId, next);
  };

  const handleCreateInline = async (e: FormEvent) => {
    e.preventDefault();
    const trimmed = draftTag.trim();
    if (!trimmed || submitting) return;
    setSubmitting(true);
    try {
      const created = await onCreateTag(trimmed);
      if (created) {
        const nextIds = assignedTagIds.includes(created.id) ? assignedTagIds : [...assignedTagIds, created.id];
        await onSetTags(taskId, nextIds);
        setDraftTag("");
        setAdding(false);
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between">
        <span className="text-[11px] font-medium text-[var(--text-secondary)]">标签</span>
        <button
          type="button"
          onClick={() => setAdding((v) => !v)}
          aria-expanded={adding}
          className="min-h-10 rounded-md px-2.5 text-xs font-medium text-[var(--accent-text)] transition-colors hover:bg-[var(--accent-soft)] lg:min-h-8 lg:px-2"
        >
          {adding ? "收起" : "+ 新建标签"}
        </button>
      </div>

      {adding && (
        <form onSubmit={handleCreateInline} className="tg-panel-enter flex items-center gap-1.5">
          <input
            type="text"
            name="inlineNewTag"
            autoComplete="off"
            aria-label="新建并关联标签"
            value={draftTag}
            onChange={(e) => setDraftTag(e.target.value)}
            onKeyDown={preventIMEFormSubmit}
            placeholder="输入标签名回车新建…"
            className="tg-input min-h-10 min-w-0 flex-1 rounded-lg px-2.5 py-1 text-xs lg:min-h-9"
          />
          <button type="submit" disabled={submitting || !draftTag.trim()} className="tg-btn-primary min-h-10 shrink-0 rounded-lg px-3 text-xs font-medium disabled:opacity-50 lg:min-h-9">
            添加
          </button>
        </form>
      )}

      <TagChips tags={tags} assignedTagIds={assignedTagIds} onToggle={toggleTag} />
    </div>
  );
}

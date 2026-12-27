import { useState, type FormEvent } from "react";
import type { Tag } from "../../generated/mygo";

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
      <span className="text-xs text-slate-600 dark:text-slate-400">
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
            className={`min-h-8 max-w-full truncate rounded-full px-2.5 py-1 text-xs font-medium transition-colors ${
              assigned
                ? "bg-indigo-600 text-white hover:bg-indigo-700"
                : "bg-slate-100 text-slate-700 hover:bg-slate-200 dark:bg-slate-800 dark:text-slate-300 dark:hover:bg-slate-700"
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
        <span className="text-xs font-medium text-slate-600 dark:text-slate-400">标签</span>
        <button type="button" onClick={() => setAdding((v) => !v)} className="min-h-8 rounded-md px-2 text-xs font-medium text-indigo-700 transition-colors hover:bg-indigo-50 dark:text-indigo-300 dark:hover:bg-indigo-950/60">
          {adding ? "收起" : "+ 新建标签"}
        </button>
      </div>

      {adding && (
        <form onSubmit={handleCreateInline} className="flex items-center gap-1.5">
          <input type="text" name="inlineNewTag" autoComplete="off" aria-label="新建并关联标签" value={draftTag} onChange={(e) => setDraftTag(e.target.value)} placeholder="输入标签名回车新建…" className="min-h-9 min-w-0 flex-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs text-slate-900 placeholder:text-slate-500 focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100 dark:placeholder:text-slate-400" />
          <button type="submit" disabled={submitting || !draftTag.trim()} className="min-h-9 shrink-0 rounded-lg bg-indigo-600 px-3 text-xs font-medium text-white transition-colors hover:bg-indigo-700 disabled:opacity-50">
            添加
          </button>
        </form>
      )}

      <TagChips tags={tags} assignedTagIds={assignedTagIds} onToggle={toggleTag} />
    </div>
  );
}

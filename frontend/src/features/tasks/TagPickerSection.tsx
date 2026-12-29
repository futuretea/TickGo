import { useEffect, useRef, useState, type FormEvent } from "react";
import type { Tag } from "../../generated/mygo";
import { preventIMEFormSubmit } from "../../lib/keyboard";

interface TagPickerSectionProps {
  taskId: string;
  tags: Tag[];
  assignedTagIds: string[];
  onSetTags: (taskId: string, tagIds: string[]) => Promise<boolean>;
  onCreateTag: (name: string) => Promise<Tag | undefined>;
}

interface TagWaiter {
  targetRev: number;
  resolve: (ok: boolean) => void;
}

interface TagQueueState {
  taskId: string;
  onSetTags: (taskId: string, tagIds: string[]) => Promise<boolean>;
  assignedTagIds: string[];
  assignedKey: string;
  lastAppliedPropKey: string;
  lastConfirmedIds: string[];
  desiredIds: string[];
  sentKeys: Set<string>;
  rev: number;
  inFlight: boolean;
  mounted: boolean;
  waiters: TagWaiter[];
  setDisplayedIds: (ids: string[]) => void;
}

function canonicalTagKey(ids: string[]): string {
  return [...new Set(ids)].sort().join("\0");
}

function resolveTagWaiters(waiters: TagWaiter[], maxRev: number, ok: boolean) {
  let writeIdx = 0;
  for (let i = 0; i < waiters.length; i += 1) {
    const w = waiters[i];
    if (w.targetRev <= maxRev) {
      w.resolve(ok);
    } else {
      waiters[writeIdx] = w;
      writeIdx += 1;
    }
  }
  waiters.length = writeIdx;
}

function syncTagStateFromFallback(q: TagQueueState, next: string[]) {
  q.lastAppliedPropKey = q.assignedKey;
  q.lastConfirmedIds = next;
  q.desiredIds = next;
  q.sentKeys.clear();
  if (q.mounted) q.setDisplayedIds(next);
}

function hasUnappliedExternalProp(q: TagQueueState): boolean {
  return q.assignedKey !== q.lastAppliedPropKey && !q.sentKeys.has(q.assignedKey);
}

async function flushTagQueue(q: TagQueueState): Promise<void> {
  if (q.inFlight) return;
  q.inFlight = true;
  q.sentKeys.add(canonicalTagKey(q.lastConfirmedIds));
  try {
    while (true) {
      const sentRev = q.rev;
      const snapshot = [...q.desiredIds];
      const snapshotKey = canonicalTagKey(snapshot);
      if (snapshotKey === canonicalTagKey(q.lastConfirmedIds)) {
        resolveTagWaiters(q.waiters, sentRev, true);
        if (hasUnappliedExternalProp(q)) syncTagStateFromFallback(q, [...q.assignedTagIds]);
        break;
      }
      q.sentKeys.add(snapshotKey);
      let ok = false;
      try {
        ok = await q.onSetTags(q.taskId, snapshot);
      } catch {
        ok = false;
      }
      if (ok) {
        q.lastConfirmedIds = snapshot;
        if (q.assignedKey === snapshotKey) q.lastAppliedPropKey = snapshotKey;
        resolveTagWaiters(q.waiters, sentRev, true);
        if (q.rev === sentRev) break;
        continue;
      }
      resolveTagWaiters(q.waiters, sentRev, false);
      if (q.rev > sentRev) continue;
      const fallback = hasUnappliedExternalProp(q) ? [...q.assignedTagIds] : [...q.lastConfirmedIds];
      syncTagStateFromFallback(q, fallback);
      break;
    }
  } finally {
    q.inFlight = false;
  }
}

function useSerializedTaskTags(
  taskId: string,
  assignedTagIds: string[],
  onSetTags: (taskId: string, tagIds: string[]) => Promise<boolean>
) {
  const assignedKey = canonicalTagKey(assignedTagIds);
  const [displayedTagIds, setDisplayedTagIds] = useState<string[]>(() => [...assignedTagIds]);
  const queueRef = useRef<TagQueueState | null>(null);
  if (!queueRef.current) {
    queueRef.current = {
      taskId,
      onSetTags,
      assignedTagIds: [...assignedTagIds],
      assignedKey,
      lastAppliedPropKey: assignedKey,
      lastConfirmedIds: [...assignedTagIds],
      desiredIds: [...assignedTagIds],
      sentKeys: new Set(),
      rev: 0,
      inFlight: false,
      mounted: true,
      waiters: [],
      setDisplayedIds: setDisplayedTagIds,
    };
  }
  const q = queueRef.current;
  q.taskId = taskId;
  q.onSetTags = onSetTags;
  q.assignedTagIds = assignedTagIds;
  q.assignedKey = assignedKey;
  q.setDisplayedIds = setDisplayedTagIds;

  useEffect(() => {
    q.mounted = true;
    return () => {
      q.mounted = false;
    };
  }, [q]);

  useEffect(() => {
    if (q.inFlight) return;
    syncTagStateFromFallback(q, [...q.assignedTagIds]);
  }, [assignedKey, q]);

  const enqueueDesired = (next: string[]): Promise<boolean> => {
    const targetRev = ++q.rev;
    q.desiredIds = next;
    if (q.mounted) setDisplayedTagIds(next);
    return new Promise<boolean>((resolve) => {
      q.waiters.push({ targetRev, resolve });
      void flushTagQueue(q);
    });
  };

  const toggleTag = (tagId: string) => {
    const cur = q.desiredIds;
    const next = cur.includes(tagId) ? cur.filter((id) => id !== tagId) : [...cur, tagId];
    void enqueueDesired(next);
  };

  const ensureTagAssigned = (tagId: string): Promise<boolean> => {
    if (q.desiredIds.includes(tagId)) {
      if (!q.inFlight && canonicalTagKey(q.desiredIds) === canonicalTagKey(q.lastConfirmedIds)) {
        return Promise.resolve(true);
      }
      return new Promise<boolean>((resolve) => {
        q.waiters.push({ targetRev: q.rev, resolve });
        void flushTagQueue(q);
      });
    }
    return enqueueDesired([...q.desiredIds, tagId]);
  };

  return { displayedTagIds, toggleTag, ensureTagAssigned };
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

function InlineTagCreateForm({
  value,
  submitting,
  onChange,
  onSubmit,
}: {
  value: string;
  submitting: boolean;
  onChange: (v: string) => void;
  onSubmit: (e: FormEvent) => void;
}) {
  return (
    <form onSubmit={onSubmit} className="tg-panel-enter flex items-center gap-1.5">
      <input
        type="text"
        name="inlineNewTag"
        autoComplete="off"
        aria-label="新建并关联标签"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={preventIMEFormSubmit}
        placeholder="输入标签名回车新建…"
        className="tg-input min-h-10 min-w-0 flex-1 rounded-lg px-2.5 py-1 text-xs lg:min-h-9"
      />
      <button type="submit" disabled={submitting || !value.trim()} className="tg-btn-primary min-h-10 shrink-0 rounded-lg px-3 text-xs font-medium disabled:opacity-50 lg:min-h-9">
        添加
      </button>
    </form>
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
  const [draftTag, setDraftTagState] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const creatingRef = useRef(false);
  const draftTagRef = useRef("");
  const mountedRef = useRef(true);
  const { displayedTagIds, toggleTag, ensureTagAssigned } = useSerializedTaskTags(taskId, assignedTagIds, onSetTags);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const setDraftTag = (value: string) => {
    draftTagRef.current = value;
    setDraftTagState(value);
  };

  const handleCreateInline = async (e: FormEvent) => {
    e.preventDefault();
    const trimmed = draftTagRef.current.trim();
    if (!trimmed || creatingRef.current) return;
    creatingRef.current = true;
    setSubmitting(true);
    try {
      const created = await onCreateTag(trimmed);
      if (created && (await ensureTagAssigned(created.id)) && mountedRef.current && draftTagRef.current.trim() === trimmed) {
        setDraftTag("");
        setAdding(false);
      }
    } finally {
      creatingRef.current = false;
      if (mountedRef.current) setSubmitting(false);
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
        <InlineTagCreateForm value={draftTag} submitting={submitting} onChange={setDraftTag} onSubmit={handleCreateInline} />
      )}

      <TagChips tags={tags} assignedTagIds={displayedTagIds} onToggle={toggleTag} />
    </div>
  );
}

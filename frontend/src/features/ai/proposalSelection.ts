import type { ActionBatchInput, ActionOp, AIProposal } from "../../generated/mygo";

export interface ProposalDependencyGraph {
  /** Direct prerequisite op indices that op i references via @ref. */
  parents: Map<number, number[]>;
  /** Direct dependent op indices that reference op i's ref. */
  children: Map<number, number[]>;
}

function refTarget(raw?: string): string | null {
  if (!raw) return null;
  const trimmed = raw.trim();
  if (!trimmed.startsWith("@") || trimmed.length < 2) return null;
  return trimmed.slice(1);
}

/**
 * Builds the @ref dependency graph across ops in an AIProposal plan.
 * Any op referencing @<ref> in taskId, listId, or subtaskId depends on the op declaring ref=<ref>.
 */
export function buildProposalDependencyGraph(ops: ActionOp[]): ProposalDependencyGraph {
  const refToIndex = new Map<string, number>();
  ops.forEach((op, idx) => {
    const key = op.ref?.trim();
    if (key) refToIndex.set(key, idx);
  });

  const parents = new Map<number, number[]>();
  const children = new Map<number, number[]>();
  ops.forEach((op, idx) => {
    const refs = [refTarget(op.listId), refTarget(op.taskId), refTarget(op.subtaskId)];
    const directParents: number[] = [];
    for (const r of refs) {
      if (!r) continue;
      const pIdx = refToIndex.get(r);
      if (pIdx !== undefined && pIdx !== idx && !directParents.includes(pIdx)) {
        directParents.push(pIdx);
        const list = children.get(pIdx) ?? [];
        list.push(idx);
        children.set(pIdx, list);
      }
    }
    if (directParents.length > 0) parents.set(idx, directParents);
  });

  return { parents, children };
}

export function createInitialSelection(proposal: AIProposal): Set<number> {
  return new Set(proposal.items.map((item) => item.index));
}

function collectTransitive(start: number, edges: Map<number, number[]>): number[] {
  const out: number[] = [];
  const seen = new Set<number>([start]);
  const stack = [...(edges.get(start) ?? [])];
  while (stack.length > 0) {
    const cur = stack.pop()!;
    if (seen.has(cur)) continue;
    seen.add(cur);
    out.push(cur);
    for (const next of edges.get(cur) ?? []) {
      if (!seen.has(next)) stack.push(next);
    }
  }
  return out;
}

/**
 * Toggles one item index while preserving @ref integrity:
 * - Unchecking an op cascades uncheck to all ops that depend on its @ref.
 * - Checking an op cascades check to all prerequisite @ref ops it references.
 */
export function toggleProposalIndex(
  ops: ActionOp[],
  current: ReadonlySet<number>,
  index: number
): Set<number> {
  const graph = buildProposalDependencyGraph(ops);
  const next = new Set(current);
  if (next.has(index)) {
    next.delete(index);
    for (const dep of collectTransitive(index, graph.children)) {
      next.delete(dep);
    }
  } else {
    next.add(index);
    for (const prereq of collectTransitive(index, graph.parents)) {
      next.add(prereq);
    }
  }
  return next;
}

/**
 * Produces a filtered ActionBatchInput preserving original op order and valid @ref bindings.
 * Returns null if no ops are selected.
 */
export function buildFilteredPlan(
  plan: ActionBatchInput,
  selected: ReadonlySet<number>
): ActionBatchInput | null {
  const filteredOps = plan.ops.filter((_, idx) => selected.has(idx));
  if (filteredOps.length === 0) return null;
  return {
    ...plan,
    ops: filteredOps,
  };
}

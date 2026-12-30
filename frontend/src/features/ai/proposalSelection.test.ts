import { describe, expect, test } from "bun:test";
import type { ActionBatchInput, ActionOp } from "../../generated/mygo";
import {
  buildFilteredPlan,
  buildProposalDependencyGraph,
  toggleProposalIndex,
} from "./proposalSelection";

const sampleOps: ActionOp[] = [
  { op: "create_list", ref: "l1", name: "发版清单" },
  { op: "create_task", ref: "t1", title: "发布 v0.2", listId: "@l1" },
  { op: "add_subtasks", taskId: "@t1", titles: ["回归测试", "写说明"] },
  { op: "quick_add", rawText: "买咖啡" },
];

describe("proposalSelection @ref dependency handling", () => {
  test("unchecking a parent cascades to transitive dependents while keeping unrelated ops", () => {
    const graph = buildProposalDependencyGraph(sampleOps);
    expect(graph.parents.get(1)).toEqual([0]);
    expect(graph.parents.get(2)).toEqual([1]);

    const all = new Set([0, 1, 2, 3]);
    const afterUncheckList = toggleProposalIndex(sampleOps, all, 0);
    expect([...afterUncheckList]).toEqual([3]);

    const afterUncheckTask = toggleProposalIndex(sampleOps, all, 1);
    expect([...afterUncheckTask].sort()).toEqual([0, 3]);
  });

  test("re-checking a dependent op automatically re-checks its prerequisite chain", () => {
    const onlyUnrelated = new Set([3]);
    const afterCheckSubtask = toggleProposalIndex(sampleOps, onlyUnrelated, 2);
    expect([...afterCheckSubtask].sort()).toEqual([0, 1, 2, 3]);
  });

  test("buildFilteredPlan preserves op order and returns null when empty", () => {
    const plan: ActionBatchInput = { summary: "整理录入", ops: sampleOps };
    const filtered = buildFilteredPlan(plan, new Set([0, 3]));
    expect(filtered?.ops.map((o) => o.op)).toEqual(["create_list", "quick_add"]);
    expect(buildFilteredPlan(plan, new Set())).toBeNull();
  });
});

import { readFileSync } from "node:fs";

import { createInstance } from "i18next";
import { describe, expect, it } from "vitest";

import { resources } from "@/i18n/resources/all";
import type { WorkflowNodeRun, WorkflowRun, WorkflowRunDetail } from "@/lib/api";

import {
  canRetryRun,
  failureSettings,
  runFailureAdvice,
  runFailureReason,
  runStepName,
  splitFailedSteps,
  stepServerMessage,
} from "./runFailure";

const i18n = createInstance();
await i18n.init({ lng: "zh-Hans", fallbackLng: "en", resources });
const { t } = i18n;

const run = (overrides: Partial<WorkflowRun>) => ({ workflowCode: "remote_work_fetch", ...overrides }) as WorkflowRun;
const step = (overrides: Partial<WorkflowNodeRun>) =>
  ({ id: 1, position: 1, status: "succeeded", errorMessage: "", ...overrides }) as WorkflowNodeRun;

describe("run failure reasons", () => {
  // A code without a reason would read as a failure of unknown cause.
  it("explain every code the server records", () => {
    const source = readFileSync(new URL("../../../../backend/internal/workflow/failure.go", import.meta.url), "utf8");
    const codes = [...source.matchAll(/FailureCode = "([a-z_]+)"/gu)].map((match) => match[1]);
    expect(codes).toContain("source_unreachable");
    for (const failureCode of codes) {
      expect(runFailureReason(run({ failureCode }), t), failureCode).not.toBe("");
      expect(runFailureAdvice(run({ failureCode }), t), failureCode).not.toBe("");
    }
  });

  it("stay empty for a run without a code and for a code of a newer server", () => {
    expect(runFailureReason(run({ failureCode: "" }), t)).toBe("");
    expect(runFailureReason(run({ failureCode: "example_new_code" }), t)).toBe("");
  });

  it("lead to the settings that hold the cause, and to none when it may be either of two", () => {
    const settings = (workflowCode: string) => failureSettings({ failureCode: "source_unreachable", workflowCode });
    expect(settings("remote_work_fetch")).toBe("sources");
    expect(settings("dlsite_popular_collection")).toBe("proxy");
    expect(settings("creator_subscription_refresh")).toBeNull();
  });
});

describe("retrying a run", () => {
  const details = (overrides: Partial<WorkflowRunDetail>) =>
    ({
      ...run({ status: "failed", pendingCandidates: 0 }),
      nodeRuns: [],
      canManage: true,
      ...overrides,
    }) as WorkflowRunDetail;

  it("is up to the server when it says whether the viewer can", () => {
    expect(canRetryRun(details({ canRetry: true, workflowCode: "database_backup" }))).toBe(true);
    expect(canRetryRun(details({ canRetry: false }))).toBe(false);
  });

  it("stays in the details of a run from a server before API level 2", () => {
    expect(canRetryRun(details({}))).toBe(true);
    expect(canRetryRun(details({ workflowCode: "metadata_sync" }))).toBe(true);
    expect(canRetryRun(details({ status: "partial", pendingCandidates: 1 }))).toBe(true);
    expect(canRetryRun(details({ status: "partial" }))).toBe(false);
    expect(canRetryRun(details({ status: "succeeded" }))).toBe(false);
    expect(canRetryRun(details({ workflowCode: "database_backup" }))).toBe(false);
    expect(canRetryRun(details({ canManage: false }))).toBe(false);
    // A list does not say whether the viewer may manage the run.
    expect(canRetryRun(run({ status: "failed" }))).toBe(false);
  });
});

describe("run steps", () => {
  it("translate the steps of built-in workflows only", () => {
    const node = { nodeId: "tree", nodeType: "fetch_remote_tree", displayName: "Fetch remote tree" };
    expect(runStepName("remote_work_fetch", node, t)).toBe("读取远程文件夹");
    expect(runStepName("example_custom", { ...node, displayName: "Example step" }, t)).toBe("Example step");
    expect(runStepName("remote_work_fetch", { ...node, nodeType: "example_new_type" }, t)).toBe("Fetch remote tree");
  });

  it("separate the steps that did not succeed", () => {
    const steps = [step({ id: 3, position: 3, status: "failed" }), step({ id: 1 }), step({ id: 2, status: "partial" })];
    const { failed, others } = splitFailedSteps(steps);
    expect(failed.map((node) => node.id)).toEqual([2, 3]);
    expect(others.map((node) => node.id)).toEqual([1]);
  });

  // The server records the error of a stopped run on the steps it did not reach too.
  it("count the step that a run stopped at, not the ones after it", () => {
    const errorMessage = "Example error";
    const steps = [1, 2, 3].map((id) => step({ id, position: id, status: "failed", errorMessage }));
    expect(splitFailedSteps(steps).failed.map((node) => node.id)).toEqual([1]);
  });

  it("neither count a skipped step nor repeat what a step's status says", () => {
    const failed = step({ id: 1, status: "failed", errorMessage: "Example error" });
    const skipped = step({ id: 2, position: 2, status: "skipped", errorMessage: "Example not executed" });
    expect(splitFailedSteps([failed, skipped]).failed.map((node) => node.id)).toEqual([1]);
    expect(stepServerMessage(failed)).toBe("Example error");
    expect(stepServerMessage(skipped)).toBe("");
    expect(stepServerMessage(step({ status: "cancelled", errorMessage: "cancelled manually" }))).toBe("");
  });
});

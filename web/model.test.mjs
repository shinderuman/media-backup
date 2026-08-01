import test from "node:test";
import assert from "node:assert/strict";
import { formatBytes, formatDuration, resultSummary, statusLabels } from "./model.mjs";

test("formatBytes", () => {
  assert.equal(formatBytes(1024), "1.00 KiB");
  assert.equal(formatBytes(1048576, true), "1.00 MiB/s");
  assert.equal(formatBytes(0), "0 B");
});

test("formatDuration", () => {
  assert.equal(formatDuration(65), "1m 5s");
  assert.equal(formatDuration(3600), "1h 0m");
});

test("resultSummary", () => {
  const jobs = [{ status: "success" }, { status: "failed" }, { status: "skipped" }];
  assert.equal(resultSummary({ status: "failed", jobs }), "1件失敗 / 1件成功");
  assert.equal(statusLabels.failed, "失敗");
});

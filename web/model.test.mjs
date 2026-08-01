import test from "node:test";
import assert from "node:assert/strict";
import { canStopJob, controlsForSnapshot, formatBytes, formatDuration, resultSummary, statusLabels } from "./model.mjs";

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

test("controls follow the authoritative running flag", () => {
	assert.deepEqual(controlsForSnapshot({ running: true }), { canStart: false, canStopAll: true, canChangeSettings: false });
	assert.deepEqual(controlsForSnapshot({ running: false, current: { status: "success" } }), { canStart: true, canStopAll: false, canChangeSettings: true });
});

test("only active queued or running jobs can be stopped", () => {
	assert.equal(canStopJob({ running: true }, { status: "queued" }), true);
	assert.equal(canStopJob({ running: true }, { status: "running" }), true);
	assert.equal(canStopJob({ running: true }, { status: "success" }), false);
	assert.equal(canStopJob({ running: false }, { status: "running" }), false);
});

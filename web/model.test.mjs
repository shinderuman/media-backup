import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { canStopJob, categorySelectionState, controlsForSnapshot, createElapsedTicker, elapsedSeconds, elapsedTickMilliseconds, formatBytes, formatDuration, metricDisplay, resultSummary, selectionSummary, statusLabels } from "./model.mjs";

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
  assert.deepEqual(controlsForSnapshot({ running: true }), { canStart: false, canStopAll: true, canChangeSettings: false, canChangeSelection: false });
  assert.deepEqual(controlsForSnapshot({ running: false, current: { status: "success" } }), { canStart: true, canStopAll: false, canChangeSettings: true, canChangeSelection: true });
});

test("category selection reports full, partial, and empty states", () => {
  const jobs = [
    { id: "music-a", category: "music" },
    { id: "music-b", category: "music" },
    { id: "movie-a", category: "movie" },
  ];
  assert.deepEqual(categorySelectionState(jobs, ["music-a", "music-b"], "music"), { checked: true, indeterminate: false, selected: 2, total: 2 });
  assert.deepEqual(categorySelectionState(jobs, ["music-a"], "music"), { checked: false, indeterminate: true, selected: 1, total: 2 });
  assert.deepEqual(categorySelectionState(jobs, [], "music"), { checked: false, indeterminate: false, selected: 0, total: 2 });
  assert.equal(selectionSummary(jobs, ["music-a", "movie-a"]), "Music 1/2 / Movie 1/1（2ジョブ）");
});

test("only active queued or running jobs can be stopped", () => {
	assert.equal(canStopJob({ running: true }, { status: "queued" }), true);
	assert.equal(canStopJob({ running: true }, { status: "running" }), true);
	assert.equal(canStopJob({ running: true }, { status: "success" }), false);
	assert.equal(canStopJob({ running: false }, { status: "running" }), false);
});

test("elapsed advances one second per tick from started_at", () => {
  const started = "2026-08-23T10:00:00Z";
  const base = Date.parse(started);
  assert.equal(elapsedSeconds({ started_at: started }, base), 0);
  assert.equal(elapsedSeconds({ started_at: started }, base + 999), 0);
  assert.equal(elapsedSeconds({ started_at: started }, base + 1000), 1);
  assert.equal(elapsedSeconds({ started_at: started }, base + 5 * elapsedTickMilliseconds), 5);
});

test("elapsed stays fixed once finished_at is set", () => {
  const job = { started_at: "2026-08-23T10:00:00Z", finished_at: "2026-08-23T10:02:30Z", status: "success" };
  assert.equal(elapsedSeconds(job, Date.parse("2026-08-23T10:02:30Z")), 150);
  assert.equal(elapsedSeconds(job, Date.parse("2026-08-23T10:03:30Z")), 150);
});

test("elapsed falls back to the snapshot counter before started_at exists", () => {
  assert.equal(elapsedSeconds({ elapsed_seconds: 7 }, Date.now()), 7);
  assert.equal(elapsedSeconds({}, Date.now()), 0);
  assert.equal(elapsedSeconds(null, Date.now()), 0);
});

const goZeroTime = "0001-01-01T00:00:00Z";

test("active records reporting the serialized Go zero finished_at keep advancing", () => {
  const started = "2026-08-23T10:00:00Z";
  const base = Date.parse(started);
  const run = { status: "running", started_at: started, finished_at: goZeroTime };
  const job = { status: "running", started_at: started, finished_at: goZeroTime, elapsed_seconds: 0 };
  for (const record of [run, job]) {
    assert.equal(elapsedSeconds(record, base), 0);
    assert.equal(elapsedSeconds(record, base + 1000), 1);
    assert.equal(elapsedSeconds(record, base + 2 * elapsedTickMilliseconds), 2);
  }
});

test("an active finished_at before started_at is treated as unfinished", () => {
  const started = "2026-08-23T10:00:00Z";
  const job = { status: "running", started_at: started, finished_at: "2026-08-23T09:59:58Z" };
  assert.equal(elapsedSeconds(job, Date.parse(started) + 1000), 1);
  assert.equal(elapsedSeconds(job, Date.parse(started) + 3 * elapsedTickMilliseconds), 3);
});

test("terminal records with a valid finished_at stay fixed even as now advances", () => {
  const started = "2026-08-23T10:00:00Z";
  for (const status of ["success", "failed", "stopped"]) {
    const job = { status, started_at: started, finished_at: "2026-08-23T10:02:30Z" };
    assert.equal(elapsedSeconds(job, Date.parse("2026-08-23T10:02:30Z")), 150);
    assert.equal(elapsedSeconds(job, Date.parse("2026-08-23T11:00:00Z")), 150);
  }
});

test("terminal records with an unfinished finished_at fall back to elapsed_seconds without advancing", () => {
  const started = "2026-08-23T10:00:00Z";
  for (const status of ["success", "failed", "stopped"]) {
    const zeroFinish = { status, started_at: started, finished_at: goZeroTime, elapsed_seconds: 63 };
    assert.equal(elapsedSeconds(zeroFinish, Date.parse(started)), 63);
    assert.equal(elapsedSeconds(zeroFinish, Date.parse(started) + 3600 * 1000), 63);
    const beforeStart = { status, started_at: started, finished_at: "2026-08-23T09:59:00Z", elapsed_seconds: 12 };
    assert.equal(elapsedSeconds(beforeStart, Date.parse(started) + 3600 * 1000), 12);
    const invalid = { status, started_at: started, finished_at: "not a timestamp", elapsed_seconds: 45 };
    assert.equal(elapsedSeconds(invalid, Date.now()), 45);
  }
});

test("not-yet-started records never derive elapsed from the Go zero started_at", () => {
  assert.equal(elapsedSeconds({ status: "queued", started_at: goZeroTime, finished_at: goZeroTime, elapsed_seconds: 0 }, Date.now()), 0);
  assert.equal(elapsedSeconds({ status: "skipped", started_at: goZeroTime, finished_at: goZeroTime, elapsed_seconds: 0 }, Date.now()), 0);
  assert.equal(elapsedSeconds({ status: "skipped", started_at: "not a timestamp", finished_at: goZeroTime }, Date.now()), 0);
  assert.equal(elapsedSeconds({ status: "skipped", started_at: goZeroTime, finished_at: goZeroTime, elapsed_seconds: -5 }, Date.now()), 0);
});

const transferringJob = { id: "music-nas", status: "running", transferred_bytes: 1048576, total_bytes: 10485760, speed_bytes_per_second: 262144, eta_seconds: 36 };

test("identical transferred bytes keep the displayed transfer, speed, and eta", () => {
  const run = { id: "run-1" };
  const first = metricDisplay(null, run, transferringJob);
  const sameBytes = { ...transferringJob, total_bytes: 20971520, speed_bytes_per_second: 999999, eta_seconds: 2 };
  const second = metricDisplay(first.cache, run, sameBytes);
  assert.equal(second.transfer, first.transfer);
  assert.equal(second.speed, first.speed);
  assert.equal(second.eta, first.eta);
  assert.equal(second.cache, first.cache);
});

test("increased transferred bytes refresh transfer, speed, and eta together", () => {
  const run = { id: "run-1" };
  const first = metricDisplay(null, run, transferringJob);
  const grown = { ...transferringJob, transferred_bytes: 5242880, total_bytes: 10485760, speed_bytes_per_second: 524288, eta_seconds: 10 };
  const second = metricDisplay(first.cache, run, grown);
  assert.equal(second.transfer, "5.00 MiB / 10.0 MiB");
  assert.equal(second.speed, "512 KiB/s");
  assert.equal(second.eta, "10s");
  assert.deepEqual({ transfer: second.cache.transfer, speed: second.cache.speed, eta: second.cache.eta }, { transfer: second.transfer, speed: second.speed, eta: second.eta });
});

test("cache does not leak across run, job, counter, terminal, and idle boundaries", () => {
  const run = { id: "run-1" };
  const first = metricDisplay(null, run, transferringJob);
  const values = (display) => ({ transfer: display.transfer, speed: display.speed, eta: display.eta });

  const otherRun = metricDisplay(first.cache, { id: "run-2" }, transferringJob);
  assert.equal(otherRun.cache.run, "run-2");
  assert.deepEqual(values(otherRun), values(metricDisplay(null, { id: "run-2" }, transferringJob)));

  const otherJob = metricDisplay(first.cache, run, { ...transferringJob, id: "movie-s3", transferred_bytes: 2097152 });
  assert.equal(otherJob.cache.job, "movie-s3");
  assert.equal(otherJob.transfer, "2.00 MiB / 10.0 MiB");

  const reset = metricDisplay(first.cache, run, { ...transferringJob, transferred_bytes: 0, total_bytes: 0, speed_bytes_per_second: 0, eta_seconds: 0 });
  assert.deepEqual(values(reset), { transfer: "0 B", speed: "0 B/s", eta: "—" });
  assert.equal(reset.cache.transferred, 0);

  for (const status of ["success", "failed", "stopped", "skipped"]) {
    const terminal = metricDisplay(first.cache, run, { ...transferringJob, status });
    assert.equal(terminal.cache, null);
    assert.deepEqual(values(terminal), values(metricDisplay(null, run, { ...transferringJob, status })));
  }

  const idle = metricDisplay(first.cache, null, { id: "music-nas", status: "idle", transferred_bytes: 0, total_bytes: 0, speed_bytes_per_second: 0, eta_seconds: 0 });
  assert.deepEqual(values(idle), { transfer: "0 B", speed: "0 B/s", eta: "—" });
  assert.equal(idle.cache.run, null);
});

test("elapsed ticker registers one interval at the elapsed cadence", () => {
  const scheduled = [];
  const start = createElapsedTicker(() => {}, (tick, milliseconds) => {
    scheduled.push({ tick, milliseconds });
    return scheduled.length;
  });
  assert.equal(start(), 1);
  assert.equal(start(), 1);
  assert.equal(start(), 1);
  assert.equal(scheduled.length, 1);
  assert.equal(typeof scheduled[0].tick, "function");
  assert.equal(scheduled[0].milliseconds, 1000);
});

test("job metric markup and label styling keep the four rows aligned", () => {
  const page = readFileSync(new URL("./index.html", import.meta.url), "utf8");
  const metricsHTML = page.match(/<dl class="job-metrics">([\s\S]*?)<\/dl>/)[1];
  const cells = [...metricsHTML.matchAll(/<div><dt>([^<]*)<\/dt><dd class="(metric-[a-z]+)"><\/dd><\/div>/g)];
  assert.deepEqual(cells.map((cell) => [cell[1], cell[2]]), [
    ["転送量", "metric-transfer"],
    ["速度", "metric-speed"],
    ["ETA", "metric-eta"],
    ["経過", "metric-elapsed"],
  ]);

  const styles = readFileSync(new URL("./styles.css", import.meta.url), "utf8");
  const labelRule = styles.match(/\.job-metrics dt \{([^}]*)\}/)[1];
  assert.match(labelRule, /line-height: [\d.]+;/);
  const valueRule = styles.match(/\.job-metrics dd \{([^}]*)\}/)[1];
  assert.match(valueRule, /white-space: nowrap;/);
  assert.match(valueRule, /text-overflow: ellipsis;/);
});

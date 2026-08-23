export const statusLabels = {
  idle: "未実行",
  queued: "待機中",
  running: "実行中",
  success: "成功",
  failed: "失敗",
  stopped: "停止",
  skipped: "対象外",
};

export function formatBytes(value, perSecond = false) {
  if (!Number.isFinite(value) || value <= 0) return perSecond ? "0 B/s" : "0 B";
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let current = value;
  let index = 0;
  while (current >= 1024 && index < units.length - 1) {
    current /= 1024;
    index += 1;
  }
  const digits = current >= 100 || index === 0 ? 0 : current >= 10 ? 1 : 2;
  return `${current.toFixed(digits)} ${units[index]}${perSecond ? "/s" : ""}`;
}

export function formatDuration(seconds) {
  if (!Number.isFinite(seconds) || seconds < 0) return "—";
  const total = Math.floor(seconds);
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const remainder = total % 60;
  if (hours > 0) return `${hours}h ${minutes}m`;
  if (minutes > 0) return `${minutes}m ${remainder}s`;
  return `${remainder}s`;
}

export const elapsedTickMilliseconds = 1000;

const terminalJobStatuses = new Set(["success", "failed", "stopped", "skipped"]);

// The API serializes unset time.Time fields as the Go zero time instead of omitting them.
const goZeroTimeMilliseconds = Date.parse("0001-01-01T00:00:00Z");

const parseTimestamp = (value) => {
  const parsed = value ? Date.parse(value) : NaN;
  return Number.isFinite(parsed) && parsed > goZeroTimeMilliseconds ? parsed : null;
};

const snapshotElapsed = (record) => {
  const seconds = record?.elapsed_seconds;
  return Number.isFinite(seconds) && seconds > 0 ? seconds : 0;
};

export function elapsedSeconds(record, now = Date.now()) {
  const started = parseTimestamp(record?.started_at);
  if (started === null) return snapshotElapsed(record);
  const finished = parseTimestamp(record?.finished_at);
  if (finished !== null && finished >= started) return Math.max(0, Math.floor((finished - started) / 1000));
  if (terminalJobStatuses.has(record.status)) return snapshotElapsed(record);
  return Math.max(0, Math.floor((now - started) / 1000));
}

export function metricDisplay(cached, run, job) {
  const runID = run?.id ?? null;
  const reusable = cached
    && cached.run === runID
    && cached.job === job.id
    && !terminalJobStatuses.has(job.status)
    && job.transferred_bytes === cached.transferred;
  if (reusable) return { transfer: cached.transfer, speed: cached.speed, eta: cached.eta, cache: cached };
  const display = {
    transfer: job.total_bytes ? `${formatBytes(job.transferred_bytes)} / ${formatBytes(job.total_bytes)}` : formatBytes(job.transferred_bytes),
    speed: formatBytes(job.speed_bytes_per_second, true),
    eta: job.eta_seconds ? formatDuration(job.eta_seconds) : "—",
  };
  const cache = terminalJobStatuses.has(job.status)
    ? null
    : { run: runID, job: job.id, transferred: job.transferred_bytes, ...display };
  return { ...display, cache };
}

export function createElapsedTicker(tick, setIntervalFn = setInterval) {
  let timer = null;
  return () => {
    if (timer !== null) return timer;
    timer = setIntervalFn(tick, elapsedTickMilliseconds);
    return timer;
  };
}

export function resultSummary(run) {
  if (!run) return "—";
  const selected = run.jobs.filter((job) => job.status !== "skipped");
  const success = selected.filter((job) => job.status === "success").length;
  const failed = selected.filter((job) => job.status === "failed").length;
  const stopped = selected.filter((job) => job.status === "stopped").length;
  if (run.status === "running") return `${selected.filter((job) => job.status === "running").length}/${selected.length} 実行中`;
  if (failed) return `${failed}件失敗 / ${success}件成功`;
  if (stopped) return `${stopped}件停止 / ${success}件成功`;
  return `${success}件成功`;
}

export function controlsForSnapshot(snapshot) {
  const running = snapshot?.running === true;
  return { canStart: !running, canStopAll: running, canChangeSettings: !running, canChangeSelection: !running };
}

export function canStopJob(snapshot, job) {
  return snapshot?.running === true && (job?.status === "queued" || job?.status === "running");
}

export function categorySelectionState(jobs, selectedIDs, category) {
  const selected = new Set(selectedIDs);
  const categoryJobs = jobs.filter((job) => job.category === category);
  const selectedCount = categoryJobs.filter((job) => selected.has(job.id)).length;
  return {
    checked: categoryJobs.length > 0 && selectedCount === categoryJobs.length,
    indeterminate: selectedCount > 0 && selectedCount < categoryJobs.length,
    selected: selectedCount,
    total: categoryJobs.length,
  };
}

export function selectionSummary(jobs, selectedIDs) {
  const selected = new Set(selectedIDs);
  const labels = { music: "Music", movie: "Movie" };
  const parts = ["music", "movie"].map((category) => {
    const state = categorySelectionState(jobs, selected, category);
    return `${labels[category]} ${state.selected}/${state.total}`;
  });
  return `${parts.join(" / ")}（${selected.size}ジョブ）`;
}

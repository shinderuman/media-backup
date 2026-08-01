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

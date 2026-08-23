import { canStopJob, categorySelectionState, controlsForSnapshot, createElapsedTicker, elapsedSeconds, formatBytes, formatDuration, metricDisplay, resultSummary, selectionSummary, statusLabels } from "./model.mjs";

const fallbackJobs = [
  { id: "unknown-backup", name: "Unknown Album → Backup", category: "movie", destination: "Backup / Unknown Album" },
  { id: "unknown-nas", name: "Unknown Album → NAS", category: "movie", destination: "NAS / Unknown Album" },
  { id: "unknown-s3", name: "Unknown Album → S3", category: "movie", destination: "S3 remote" },
  { id: "music-backup", name: "Music → Backup", category: "music", destination: "Backup / Music" },
  { id: "music-nas", name: "Music → NAS", category: "music", destination: "NAS / Music / mirror + conflicts" },
  { id: "music-s3", name: "Music → S3", category: "music", destination: "S3 remote" },
].map((job) => ({ ...job, status: "idle", progress: 0, transferred_bytes: 0, total_bytes: 0, speed_bytes_per_second: 0, eta_seconds: 0, elapsed_seconds: 0 }));

const elements = {
  connection: document.querySelector("#connection-state"),
  jobs: document.querySelector("#jobs-grid"),
  template: document.querySelector("#job-card-template"),
  music: document.querySelector("#category-music"),
  movie: document.querySelector("#category-movie"),
  warning: document.querySelector("#mode-warning"),
  review: document.querySelector("#review-button"),
  stop: document.querySelector("#stop-button"),
  actionError: document.querySelector("#action-error"),
  confirmDialog: document.querySelector("#confirm-dialog"),
  confirmContent: document.querySelector("#confirm-content"),
  start: document.querySelector("#start-button"),
  jobDialog: document.querySelector("#job-dialog"),
  jobModalCategory: document.querySelector("#job-modal-category"),
  jobModalTitle: document.querySelector("#job-modal-title"),
  jobModalMetrics: document.querySelector("#job-modal-metrics"),
  jobLog: document.querySelector("#job-log"),
  refreshLog: document.querySelector("#refresh-log"),
  stopJob: document.querySelector("#stop-job-button"),
  settingsButton: document.querySelector("#settings-button"),
  settingsDialog: document.querySelector("#settings-dialog"),
  settingsForm: document.querySelector("#settings-form"),
  settingsError: document.querySelector("#settings-error"),
  history: document.querySelector("#history-list"),
  overallElapsed: document.querySelector("#overall-elapsed"),
};

let snapshot = { ready: false, running: false, current: null, history: [] };
const selectedJobIDs = new Set(fallbackJobs.map((job) => job.id));
let metricCache = new Map();
const startElapsedTicker = createElapsedTicker(updateElapsedDisplays);
let activeLog = null;
let activeJob = null;
let logTimer = null;

async function api(path, options = {}) {
  const response = await fetch(`./api${path}`, {
    ...options,
    headers: { "Content-Type": "application/json", ...(options.headers || {}) },
  });
  const contentType = response.headers.get("content-type") || "";
  const body = contentType.includes("application/json") ? await response.json() : await response.text();
  if (!response.ok) throw new Error(body?.error?.message || body || `HTTP ${response.status}`);
  return body;
}

function selectedMode() {
  return document.querySelector('input[name="run-mode"]:checked').value;
}

function selectedJobs() {
  return fallbackJobs.filter((job) => selectedJobIDs.has(job.id));
}

function updateSnapshot(next) {
  snapshot = next;
  if (snapshot.running && snapshot.current) {
    const activeIDs = snapshot.current.job_ids?.length
      ? snapshot.current.job_ids
      : snapshot.current.jobs.filter((job) => job.status !== "skipped").map((job) => job.id);
    selectedJobIDs.clear();
    for (const id of activeIDs) selectedJobIDs.add(id);
  }
}

function syncCategoryControls(controls) {
  for (const [input, category] of [[elements.music, "music"], [elements.movie, "movie"]]) {
    const state = categorySelectionState(fallbackJobs, selectedJobIDs, category);
    input.checked = state.checked;
    input.indeterminate = state.indeterminate;
    input.disabled = !controls.canChangeSelection;
    input.nextElementSibling.textContent = `${input.dataset.label} ${state.selected}/${state.total}`;
  }
}

function setCategorySelection(category, enabled) {
  for (const job of fallbackJobs) {
    if (job.category !== category) continue;
    if (enabled) selectedJobIDs.add(job.id);
    else selectedJobIDs.delete(job.id);
  }
  render();
}

function toggleJobSelection(id) {
  if (snapshot.running) return;
  if (selectedJobIDs.has(id)) selectedJobIDs.delete(id);
  else selectedJobIDs.add(id);
  render();
}

function updateModeWarning() {
  const sync = selectedMode() === "sync";
  elements.warning.dataset.mode = sync ? "sync" : "dry-run";
  elements.warning.querySelector("strong").textContent = sync ? "通常同期" : "Dry run";
  elements.warning.querySelector("span").textContent = sync
    ? "完全ミラーです。同期先の削除・上書きが発生し、S3利用料金がかかる場合があります。"
    : "変更予定だけを確認します。ファイルは変更しません。";
}

function render() {
  const run = snapshot.current;
  const jobs = run?.jobs || fallbackJobs;
  const controls = controlsForSnapshot(snapshot);
  syncCategoryControls(controls);
  document.querySelectorAll('input[name="run-mode"]').forEach((input) => { input.disabled = !controls.canChangeSelection; });
  elements.jobs.replaceChildren();
  const nextMetricCache = new Map();
  for (const job of jobs) {
    const card = elements.template.content.firstElementChild.cloneNode(true);
    card.dataset.status = job.status;
    card.querySelector(".job-category").textContent = job.category === "music" ? "MUSIC" : "MOVIE";
    card.querySelector(".status-badge").textContent = statusLabels[job.status] || job.status;
    card.querySelector(".job-name").textContent = job.name;
    card.querySelector(".job-destination").textContent = job.destination;
    const progress = Math.max(0, Math.min(100, job.progress || 0));
    card.querySelector(".progress-fill").style.width = `${progress}%`;
    card.querySelector(".job-percent").textContent = `${progress.toFixed(progress % 1 ? 1 : 0)}%`;
    const metrics = metricDisplay(metricCache.get(job.id), run, job);
    if (metrics.cache) nextMetricCache.set(job.id, metrics.cache);
    card.querySelector(".metric-transfer").textContent = metrics.transfer;
    card.querySelector(".metric-speed").textContent = metrics.speed;
    card.querySelector(".metric-eta").textContent = metrics.eta;
    const error = card.querySelector(".job-error");
    error.textContent = job.error || "";
    error.hidden = !job.error;
    card.querySelector(".job-open").addEventListener("click", () => openJob(job, run));
    const stopButton = card.querySelector(".job-stop");
    stopButton.hidden = !canStopJob(snapshot, job);
    stopButton.addEventListener("click", () => stopJob(run, job));
    const selectionButton = card.querySelector(".job-selection");
    const selected = selectedJobIDs.has(job.id);
    selectionButton.setAttribute("aria-checked", String(selected));
    selectionButton.setAttribute("aria-label", selected ? `${job.name}を同期対象から外す` : `${job.name}を同期対象にする`);
    selectionButton.querySelector(".job-selection-label").textContent = selected ? "同期対象" : "対象外";
    selectionButton.disabled = !controls.canChangeSelection;
    selectionButton.addEventListener("click", () => toggleJobSelection(job.id));
    elements.jobs.append(card);
  }
  metricCache = nextMetricCache;

  const overallStatus = document.querySelector("#overall-status");
  overallStatus.textContent = run ? statusLabels[run.status] || run.status : "未実行";
  overallStatus.dataset.status = run?.status || "idle";
  document.querySelector("#overall-mode").textContent = run ? (run.mode === "dry-run" ? "Dry run" : "通常同期") : "—";
  document.querySelector("#overall-started").textContent = run ? new Date(run.started_at).toLocaleString("ja-JP") : "—";
  document.querySelector("#overall-result").textContent = resultSummary(run);
  updateElapsedDisplays();

  elements.stop.disabled = !controls.canStopAll;
  elements.review.disabled = !controls.canStart || selectedJobIDs.size === 0;
  elements.settingsButton.disabled = !controls.canChangeSettings;
  updateActiveJobControl();
  renderHistory();
}

function updateElapsedDisplays() {
  const run = snapshot.current;
  const jobs = run?.jobs || fallbackJobs;
  const cards = elements.jobs.children;
  for (const [index, job] of jobs.entries()) {
    const cell = cards[index]?.querySelector(".metric-elapsed");
    if (cell) cell.textContent = formatDuration(elapsedSeconds(job));
  }
  elements.overallElapsed.textContent = run ? formatDuration(elapsedSeconds(run)) : "—";
}

function renderHistory() {
  elements.history.replaceChildren();
  if (!snapshot.history?.length) {
    const empty = document.createElement("p");
    empty.className = "empty";
    empty.textContent = "履歴はありません。";
    elements.history.append(empty);
    return;
  }
  for (const run of snapshot.history.slice(0, 10)) {
    const item = document.createElement("button");
    item.type = "button";
    item.className = "history-item";
    item.dataset.status = run.status;
    const title = document.createElement("strong");
    title.textContent = `${new Date(run.started_at).toLocaleString("ja-JP")} · ${run.mode === "dry-run" ? "Dry run" : "通常同期"}`;
    const detail = document.createElement("span");
    detail.textContent = `${statusLabels[run.status] || run.status} · ${resultSummary(run)}`;
    item.append(title, detail);
    item.addEventListener("click", () => {
      if (snapshot.running) return;
      snapshot.current = run;
      render();
    }, { once: true });
    elements.history.append(item);
  }
}

function openReview() {
  elements.actionError.textContent = "";
  const jobs = selectedJobs();
  if (!jobs.length) {
    elements.actionError.textContent = "同期するジョブを1つ以上選択してください。";
    return;
  }
  const sync = selectedMode() === "sync";
  elements.confirmContent.replaceChildren();
  const summary = document.createElement("p");
  summary.textContent = `対象: ${selectionSummary(fallbackJobs, selectedJobIDs)}`;
  const jobList = document.createElement("ul");
  jobList.className = "confirm-jobs";
  for (const job of jobs) {
    const item = document.createElement("li");
    item.textContent = job.name;
    jobList.append(item);
  }
  const warning = document.createElement("div");
  warning.className = `confirm-warning ${sync ? "is-sync" : ""}`;
  const strong = document.createElement("strong");
  strong.textContent = sync ? "通常同期を開始します" : "Dry runを開始します";
  const detail = document.createElement("p");
  detail.textContent = sync
    ? "rclone sync --size-only の完全ミラーです。同期先のファイル削除・上書きが伝播します。"
    : "削除・上書きを含む変更予定だけを確認し、保存先は変更しません。";
  warning.append(strong, detail);
  elements.confirmContent.append(summary, jobList, warning);
  elements.start.className = `button ${sync ? "button-danger" : "button-primary"}`;
  elements.start.textContent = sync ? "通常同期を開始" : "Dry runを開始";
  elements.confirmDialog.showModal();
}

async function startRun() {
  elements.start.disabled = true;
  try {
    updateSnapshot(await api("/runs", { method: "POST", body: JSON.stringify({ jobs: selectedJobs().map((job) => job.id), mode: selectedMode() }) }));
    elements.confirmDialog.close();
    render();
  } catch (error) {
    elements.confirmContent.querySelector(".confirm-warning p").textContent = error.message;
  } finally {
    elements.start.disabled = false;
  }
}

async function stopRun() {
  if (!window.confirm("実行中のすべてのrcloneジョブへ停止要求を送ります。停止済みの部分状態は同期先に残ります。続行しますか？")) return;
  elements.stop.disabled = true;
  try {
    updateSnapshot(await api("/runs/stop", { method: "POST" }));
    render();
  } catch (error) {
    elements.actionError.textContent = error.message;
  }
}

async function stopJob(run, job) {
  if (!run || !canStopJob(snapshot, job)) return;
  if (!window.confirm(`「${job.name}」だけを停止します。ほかのジョブは継続します。続行しますか？`)) return;
  elements.actionError.textContent = "";
  try {
    updateSnapshot(await api(`/runs/${encodeURIComponent(run.id)}/jobs/${encodeURIComponent(job.id)}/stop`, { method: "POST" }));
    render();
  } catch (error) {
    await refreshStatus();
    const currentJob = snapshot.current?.id === run.id
      ? snapshot.current.jobs.find((candidate) => candidate.id === job.id)
      : null;
    if (canStopJob(snapshot, currentJob)) elements.actionError.textContent = error.message;
  }
}

function openJob(job, run) {
  elements.jobModalCategory.textContent = `${job.category === "music" ? "MUSIC" : "MOVIE"} · ${statusLabels[job.status] || job.status}`;
  elements.jobModalTitle.textContent = job.name;
  elements.jobModalMetrics.textContent = `${job.progress || 0}% · ${formatBytes(job.transferred_bytes)} · ${formatBytes(job.speed_bytes_per_second, true)} · 経過 ${formatDuration(job.elapsed_seconds || 0)}`;
  activeLog = run && job.log_available ? { run: run.id, job: job.id } : null;
  activeJob = run ? { run: run.id, job: job.id } : null;
  updateActiveJobControl();
  elements.jobLog.textContent = activeLog ? "ログを読み込み中…" : "ログはまだありません。";
  elements.jobDialog.showModal();
  refreshLog();
  clearInterval(logTimer);
  if (job.status === "running") logTimer = setInterval(refreshLog, 1000);
}

function updateActiveJobControl() {
  const currentJob = activeJob && snapshot.current?.id === activeJob.run
    ? snapshot.current.jobs.find((job) => job.id === activeJob.job)
    : null;
  elements.stopJob.hidden = !canStopJob(snapshot, currentJob);
}

async function stopActiveJob() {
  if (!activeJob || snapshot.current?.id !== activeJob.run) return;
  const job = snapshot.current.jobs.find((candidate) => candidate.id === activeJob.job);
  if (job) await stopJob(snapshot.current, job);
}

async function refreshLog() {
  if (!activeLog) return;
  try {
    const contents = await api(`/runs/${encodeURIComponent(activeLog.run)}/jobs/${encodeURIComponent(activeLog.job)}/log`, { headers: { Accept: "text/plain" } });
    elements.jobLog.textContent = contents || "ログ出力はまだありません。";
    elements.jobLog.scrollTop = elements.jobLog.scrollHeight;
  } catch (error) {
    elements.jobLog.textContent = error.message;
  }
}

async function openSettings() {
  elements.settingsError.textContent = "";
  try {
    const settings = await api("/settings");
    for (const [name, value] of Object.entries(settings)) {
      const input = elements.settingsForm.elements.namedItem(name);
      if (input) input.value = value;
    }
    elements.settingsDialog.showModal();
  } catch (error) {
    elements.actionError.textContent = error.message;
  }
}

async function saveSettings(event) {
  event.preventDefault();
  const data = Object.fromEntries(new FormData(elements.settingsForm));
  try {
    await api("/settings", { method: "PUT", body: JSON.stringify(data) });
    elements.settingsDialog.close();
  } catch (error) {
    elements.settingsError.textContent = error.message;
  }
}

function connectEvents() {
  const source = new EventSource("./api/events");
  source.onopen = refreshStatus;
  source.addEventListener("snapshot", (event) => {
    updateSnapshot(JSON.parse(event.data));
    elements.connection.textContent = "接続済み";
    elements.connection.dataset.state = "connected";
    render();
  });
  source.onerror = () => {
    elements.connection.textContent = "再接続中";
    elements.connection.dataset.state = "connecting";
  };
}

async function refreshStatus() {
  try {
    updateSnapshot(await api("/status", { cache: "no-store" }));
    elements.connection.textContent = "接続済み";
    elements.connection.dataset.state = "connected";
    render();
  } catch {
    elements.connection.textContent = "再接続中";
    elements.connection.dataset.state = "connecting";
  }
}

document.querySelectorAll('input[name="run-mode"]').forEach((input) => input.addEventListener("change", updateModeWarning));
elements.music.addEventListener("change", () => setCategorySelection("music", elements.music.checked));
elements.movie.addEventListener("change", () => setCategorySelection("movie", elements.movie.checked));
elements.review.addEventListener("click", openReview);
elements.start.addEventListener("click", startRun);
elements.stop.addEventListener("click", stopRun);
elements.settingsButton.addEventListener("click", openSettings);
elements.settingsForm.addEventListener("submit", saveSettings);
elements.refreshLog.addEventListener("click", refreshLog);
elements.stopJob.addEventListener("click", stopActiveJob);
elements.jobDialog.addEventListener("close", () => { clearInterval(logTimer); activeLog = null; activeJob = null; });

updateModeWarning();
render();
refreshStatus();
connectEvents();
setInterval(refreshStatus, 5000);
startElapsedTicker();

package runmanager

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"media-backup/internal/backup"
	"media-backup/internal/config"
	"media-backup/internal/process"
)

type Status string

const (
	StatusIdle    Status = "idle"
	StatusQueued  Status = "queued"
	StatusRunning Status = "running"
	StatusSuccess Status = "success"
	StatusFailed  Status = "failed"
	StatusStopped Status = "stopped"
	StatusSkipped Status = "skipped"
)

type StartRequest struct {
	Jobs []string `json:"jobs"`
	Mode string   `json:"mode"`
}

type JobState struct {
	backup.Job
	Status          Status    `json:"status"`
	Progress        float64   `json:"progress"`
	Transferred     int64     `json:"transferred_bytes"`
	Total           int64     `json:"total_bytes"`
	Speed           float64   `json:"speed_bytes_per_second"`
	ETASeconds      int64     `json:"eta_seconds"`
	ElapsedSeconds  int64     `json:"elapsed_seconds"`
	StartedAt       time.Time `json:"started_at,omitempty"`
	FinishedAt      time.Time `json:"finished_at,omitempty"`
	Error           string    `json:"error,omitempty"`
	LogAvailable    bool      `json:"log_available"`
	internalLogPath string
}

type Run struct {
	ID         string     `json:"id"`
	Mode       string     `json:"mode"`
	JobIDs     []string   `json:"job_ids,omitempty"`
	Categories []string   `json:"categories"`
	Status     Status     `json:"status"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt time.Time  `json:"finished_at,omitempty"`
	Jobs       []JobState `json:"jobs"`
}

type Snapshot struct {
	Ready   bool  `json:"ready"`
	Running bool  `json:"running"`
	Current *Run  `json:"current,omitempty"`
	History []Run `json:"history"`
}

type JobRunner interface {
	Run(context.Context, config.Settings, string, bool, io.Writer, func(backup.Progress)) error
}

type Manager struct {
	settings func() (config.Settings, error)
	runner   JobRunner
	logs     string
	history  HistoryStore
	now      func() time.Time
	sequence atomic.Uint64

	mu         sync.Mutex
	current    *Run
	runs       []Run
	cancel     context.CancelFunc
	done       chan struct{}
	jobCancels map[string]context.CancelFunc
	jobDone    map[string]chan struct{}
	changed    chan struct{}
}

func New(settings func() (config.Settings, error), runner JobRunner, logs string, history HistoryStore) (*Manager, error) {
	if settings == nil || runner == nil || logs == "" || history.Path == "" {
		return nil, errors.New("settings, runner, logs, and history are required")
	}
	runs, err := history.Load()
	if err != nil {
		return nil, err
	}
	return &Manager{settings: settings, runner: runner, logs: logs, history: history, runs: runs, now: time.Now, changed: make(chan struct{})}, nil
}

func (manager *Manager) Start(request StartRequest) error {
	if request.Mode != "dry-run" && request.Mode != "sync" {
		return fmt.Errorf("mode must be dry-run or sync")
	}
	settings, err := manager.settings()
	if err != nil {
		return err
	}
	selected, err := backup.SelectedJobs(settings, request.Jobs)
	if err != nil {
		return err
	}
	selectedIDs := map[string]bool{}
	selectedCategories := make([]string, 0, 2)
	categorySeen := map[string]bool{}
	for _, job := range selected {
		selectedIDs[job.ID] = true
		if !categorySeen[job.Category] {
			selectedCategories = append(selectedCategories, job.Category)
			categorySeen[job.Category] = true
		}
	}
	now := manager.now()
	runID := fmt.Sprintf("%s-%03d", now.UTC().Format("20060102T150405.000000000Z"), manager.sequence.Add(1))
	jobs := make([]JobState, 0, 6)
	for _, job := range backup.Jobs(settings) {
		status := StatusSkipped
		if selectedIDs[job.ID] {
			status = StatusQueued
		}
		jobs = append(jobs, JobState{Job: job, Status: status})
	}

	manager.mu.Lock()
	if manager.current != nil && manager.current.Status == StatusRunning {
		manager.mu.Unlock()
		return errors.New("a backup run is already active")
	}
	ctx, cancel := context.WithCancel(context.Background())
	jobContexts := make(map[string]context.Context, len(selected))
	jobCancels := make(map[string]context.CancelFunc, len(selected))
	jobDone := make(map[string]chan struct{}, len(selected))
	for _, job := range selected {
		jobCtx, jobCancel := context.WithCancel(ctx)
		jobContexts[job.ID] = jobCtx
		jobCancels[job.ID] = jobCancel
		jobDone[job.ID] = make(chan struct{})
	}
	manager.current = &Run{ID: runID, Mode: request.Mode, JobIDs: append([]string(nil), request.Jobs...), Categories: selectedCategories, Status: StatusRunning, StartedAt: now, Jobs: jobs}
	manager.cancel = cancel
	manager.done = make(chan struct{})
	manager.jobCancels = jobCancels
	manager.jobDone = jobDone
	done := manager.done
	manager.notifyLocked()
	manager.mu.Unlock()

	go manager.run(settings, selected, request.Mode == "dry-run", done, jobContexts, jobDone)
	return nil
}

func (manager *Manager) run(settings config.Settings, selected []backup.Job, dryRun bool, done chan struct{}, jobContexts map[string]context.Context, jobDone map[string]chan struct{}) {
	var group sync.WaitGroup
	for _, job := range selected {
		job := job
		group.Add(1)
		go func() {
			defer group.Done()
			defer close(jobDone[job.ID])
			manager.runJob(jobContexts[job.ID], settings, job, dryRun)
		}()
	}
	group.Wait()

	manager.mu.Lock()
	now := manager.now()
	manager.current.FinishedAt = now
	manager.current.Status = StatusSuccess
	for _, job := range manager.current.Jobs {
		if job.Status == StatusFailed {
			manager.current.Status = StatusFailed
			break
		}
		if job.Status == StatusStopped && manager.current.Status != StatusFailed {
			manager.current.Status = StatusStopped
		}
	}
	finished := cloneRun(*manager.current, now)
	manager.runs = append([]Run{finished}, manager.runs...)
	if len(manager.runs) > 50 {
		manager.runs = manager.runs[:50]
	}
	manager.cancel = nil
	manager.jobCancels = nil
	manager.jobDone = nil
	runs := append([]Run(nil), manager.runs...)
	_ = manager.history.Save(runs)
	close(done)
	manager.notifyLocked()
	manager.mu.Unlock()
}

func (manager *Manager) runJob(ctx context.Context, settings config.Settings, job backup.Job, dryRun bool) {
	logDirectory := filepath.Join(manager.logs, "runs", manager.currentID())
	if err := os.MkdirAll(logDirectory, 0o700); err != nil {
		manager.finishJob(job.ID, err, false)
		return
	}
	logPath := filepath.Join(logDirectory, job.ID+".log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		manager.finishJob(job.ID, err, false)
		return
	}
	defer logFile.Close()

	manager.updateJob(job.ID, func(state *JobState) {
		state.Status = StatusRunning
		state.StartedAt = manager.now()
		state.LogAvailable = true
		state.internalLogPath = logPath
	})
	fmt.Fprintf(logFile, "Media Backup — %s\nMode: %s\nStarted: %s\nDestination: %s\n\n", job.Name, map[bool]string{true: "dry-run", false: "sync"}[dryRun], manager.now().Format(time.RFC3339), job.Destination)
	err = manager.runner.Run(ctx, settings, job.ID, dryRun, logFile, func(progress backup.Progress) {
		manager.updateJob(job.ID, func(state *JobState) {
			state.Progress = progress.Percent
			state.Transferred = progress.TransferredBytes
			state.Total = progress.TotalBytes
			state.Speed = progress.SpeedBytes
			state.ETASeconds = progress.ETASeconds
		})
	})
	stopped := errors.Is(ctx.Err(), context.Canceled) || process.IsCanceled(err)
	if err != nil {
		fmt.Fprintf(logFile, "\nFAILED: %v\n", err)
	} else {
		fmt.Fprintln(logFile, "\nCOMPLETE")
	}
	manager.finishJob(job.ID, err, stopped)
}

func (manager *Manager) finishJob(id string, err error, stopped bool) {
	manager.updateJob(id, func(state *JobState) {
		state.FinishedAt = manager.now()
		state.Speed = 0
		state.ETASeconds = 0
		switch {
		case stopped:
			state.Status = StatusStopped
			state.Error = "stopped by request"
		case err != nil:
			state.Status = StatusFailed
			state.Error = err.Error()
		default:
			state.Status = StatusSuccess
			state.Progress = 100
		}
	})
}

func (manager *Manager) Stop(ctx context.Context) error {
	manager.mu.Lock()
	if manager.current == nil || manager.current.Status != StatusRunning || manager.cancel == nil {
		manager.mu.Unlock()
		return errors.New("no backup run is active")
	}
	cancel := manager.cancel
	done := manager.done
	manager.mu.Unlock()
	cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (manager *Manager) StopJob(ctx context.Context, runID, jobID string) error {
	manager.mu.Lock()
	if manager.current == nil || manager.current.Status != StatusRunning || manager.current.ID != runID {
		manager.mu.Unlock()
		return errors.New("requested backup run is not active")
	}
	var status Status
	found := false
	for _, job := range manager.current.Jobs {
		if job.ID == jobID {
			status = job.Status
			found = true
			break
		}
	}
	cancel, cancelFound := manager.jobCancels[jobID]
	done, doneFound := manager.jobDone[jobID]
	if !found || !cancelFound || !doneFound || (status != StatusQueued && status != StatusRunning) {
		manager.mu.Unlock()
		return errors.New("requested job is not active")
	}
	manager.mu.Unlock()

	cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (manager *Manager) Shutdown(ctx context.Context) error {
	manager.mu.Lock()
	running := manager.current != nil && manager.current.Status == StatusRunning
	manager.mu.Unlock()
	if !running {
		return nil
	}
	return manager.Stop(ctx)
}

func (manager *Manager) Snapshot() Snapshot {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	now := manager.now()
	result := Snapshot{Ready: true, History: cloneRuns(manager.runs, now)}
	if manager.current != nil {
		current := cloneRun(*manager.current, now)
		result.Current = &current
		result.Running = current.Status == StatusRunning
	}
	return result
}

func (manager *Manager) Log(runID, jobID string) ([]byte, error) {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	find := func(run *Run) string {
		if run == nil || run.ID != runID {
			return ""
		}
		for _, job := range run.Jobs {
			if job.ID == jobID {
				if job.internalLogPath != "" {
					return job.internalLogPath
				}
				if job.LogAvailable {
					return filepath.Join(manager.logs, "runs", run.ID, job.ID+".log")
				}
				return ""
			}
		}
		return ""
	}
	path := find(manager.current)
	if path == "" {
		for index := range manager.runs {
			if candidate := find(&manager.runs[index]); candidate != "" {
				path = candidate
				break
			}
		}
	}
	if path == "" {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(path)
}

func (manager *Manager) Changes() <-chan struct{} {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	return manager.changed
}

func (manager *Manager) Running() bool {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	return manager.current != nil && manager.current.Status == StatusRunning
}

func (manager *Manager) currentID() string {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	return manager.current.ID
}

func (manager *Manager) updateJob(id string, update func(*JobState)) {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	for index := range manager.current.Jobs {
		if manager.current.Jobs[index].ID == id {
			update(&manager.current.Jobs[index])
			manager.notifyLocked()
			return
		}
	}
}

func (manager *Manager) notifyLocked() {
	close(manager.changed)
	manager.changed = make(chan struct{})
}

func cloneRuns(runs []Run, now time.Time) []Run {
	result := make([]Run, len(runs))
	for index, run := range runs {
		result[index] = cloneRun(run, now)
	}
	return result
}

func cloneRun(run Run, now time.Time) Run {
	result := run
	result.JobIDs = append([]string(nil), run.JobIDs...)
	result.Categories = append([]string(nil), run.Categories...)
	result.Jobs = append([]JobState(nil), run.Jobs...)
	for index := range result.Jobs {
		job := &result.Jobs[index]
		end := job.FinishedAt
		if end.IsZero() {
			end = now
		}
		if !job.StartedAt.IsZero() {
			job.ElapsedSeconds = int64(end.Sub(job.StartedAt).Seconds())
		}
	}
	return result
}

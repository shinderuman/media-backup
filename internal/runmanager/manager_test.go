package runmanager

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"media-backup/internal/backup"
	"media-backup/internal/config"
)

type fakeRunner struct {
	mu      sync.Mutex
	started []string
	release chan struct{}
	err     error
}

func (runner *fakeRunner) Run(ctx context.Context, _ config.Settings, id string, _ bool, output io.Writer, update func(backup.Progress)) error {
	runner.mu.Lock()
	runner.started = append(runner.started, id)
	runner.mu.Unlock()
	_, _ = io.WriteString(output, "log\n")
	update(backup.Progress{Percent: 50, TransferredBytes: 5, TotalBytes: 10, SpeedBytes: 2, ETASeconds: 3})
	select {
	case <-runner.release:
		return runner.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func managerSettings() config.Settings {
	return config.Settings{UnknownAlbum: "/unknown", Music: "/music", Backup: "/backup", NAS: "/nas", S3Unknown: "s3:unknown", S3Music: "s3:music", StorageClass: "DEEP_ARCHIVE"}
}

func newTestManager(t *testing.T, runner *fakeRunner) *Manager {
	t.Helper()
	root := t.TempDir()
	manager, err := New(func() (config.Settings, error) { return managerSettings(), nil }, runner, filepath.Join(root, "logs"), HistoryStore{Path: filepath.Join(root, "history.json")})
	if err != nil {
		t.Fatal(err)
	}
	return manager
}

func waitFor(t *testing.T, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestManagerRunAndHistory(t *testing.T) {
	runner := &fakeRunner{release: make(chan struct{})}
	manager := newTestManager(t, runner)
	if err := manager.Start(StartRequest{Jobs: []string{"music-backup", "music-nas", "music-s3"}, Mode: "dry-run"}); err != nil {
		t.Fatal(err)
	}
	if err := manager.Start(StartRequest{Jobs: []string{"unknown-backup"}, Mode: "sync"}); err == nil {
		t.Fatal("duplicate run accepted")
	}
	waitFor(t, func() bool {
		runner.mu.Lock()
		defer runner.mu.Unlock()
		return len(runner.started) == 3
	})
	running := 0
	for _, job := range manager.Snapshot().Current.Jobs {
		if job.Status != StatusRunning {
			continue
		}
		running++
		if job.Progress != 50 || job.Transferred != 5 || job.Speed != 2 || job.ETASeconds != 3 {
			t.Fatalf("job %q propagated metrics = %#v", job.ID, job)
		}
	}
	if running != 3 {
		t.Fatalf("running jobs = %d", running)
	}
	close(runner.release)
	waitFor(t, func() bool { return !manager.Snapshot().Running })
	snapshot := manager.Snapshot()
	if snapshot.Current.Status != StatusSuccess || len(snapshot.History) != 1 {
		t.Fatalf("snapshot = %#v", snapshot)
	}
	if len(snapshot.Current.JobIDs) != 3 || len(snapshot.Current.Categories) != 1 || snapshot.Current.Categories[0] != backup.CategoryMusic {
		t.Fatalf("run selection = jobs %#v categories %#v", snapshot.Current.JobIDs, snapshot.Current.Categories)
	}
	selected := 0
	for _, job := range snapshot.Current.Jobs {
		if job.Status == StatusSuccess {
			selected++
		}
	}
	if selected != 3 {
		t.Fatalf("successful jobs = %d", selected)
	}
	contents, err := manager.Log(snapshot.Current.ID, "music-backup")
	if err != nil || string(contents) == "" {
		t.Fatalf("Log() = %q, %v", contents, err)
	}
}

func TestManagerRunsOnlySelectedJobsAcrossCategories(t *testing.T) {
	runner := &fakeRunner{release: make(chan struct{})}
	manager := newTestManager(t, runner)
	if err := manager.Start(StartRequest{Jobs: []string{"unknown-nas", "music-s3"}, Mode: "dry-run"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		runner.mu.Lock()
		defer runner.mu.Unlock()
		return len(runner.started) == 2
	})
	runner.mu.Lock()
	started := append([]string(nil), runner.started...)
	runner.mu.Unlock()
	if !slices.Contains(started, "unknown-nas") || !slices.Contains(started, "music-s3") {
		t.Fatalf("started jobs = %#v", started)
	}
	close(runner.release)
	waitFor(t, func() bool { return !manager.Snapshot().Running })
	snapshot := manager.Snapshot()
	success, skipped := 0, 0
	for _, job := range snapshot.Current.Jobs {
		switch job.Status {
		case StatusSuccess:
			success++
		case StatusSkipped:
			skipped++
		}
	}
	if success != 2 || skipped != 4 || len(snapshot.Current.Categories) != 2 {
		t.Fatalf("selection result = success %d skipped %d categories %#v", success, skipped, snapshot.Current.Categories)
	}
}

func TestManagerStop(t *testing.T) {
	runner := &fakeRunner{release: make(chan struct{})}
	manager := newTestManager(t, runner)
	if err := manager.Start(StartRequest{Jobs: []string{"unknown-backup", "unknown-nas", "unknown-s3"}, Mode: "sync"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		runner.mu.Lock()
		defer runner.mu.Unlock()
		return len(runner.started) == 3
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := manager.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if manager.Snapshot().Current.Status != StatusStopped {
		t.Fatalf("status = %q", manager.Snapshot().Current.Status)
	}
	if err := manager.Stop(ctx); err == nil {
		t.Fatal("inactive stop accepted")
	}
}

func TestManagerStopJob(t *testing.T) {
	runner := &fakeRunner{release: make(chan struct{})}
	manager := newTestManager(t, runner)
	if err := manager.Start(StartRequest{Jobs: []string{"unknown-backup", "unknown-nas", "unknown-s3"}, Mode: "sync"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		runner.mu.Lock()
		defer runner.mu.Unlock()
		return len(runner.started) == 3
	})
	runID := manager.Snapshot().Current.ID
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := manager.StopJob(ctx, runID, "unknown-nas"); err != nil {
		t.Fatal(err)
	}
	snapshot := manager.Snapshot()
	if !snapshot.Running {
		t.Fatal("run ended after stopping only one job")
	}
	for _, job := range snapshot.Current.Jobs {
		if job.ID == "unknown-nas" && job.Status != StatusStopped {
			t.Fatalf("stopped job status = %q", job.Status)
		}
		if job.ID != "unknown-nas" && job.Category == backup.CategoryMovie && job.Status != StatusRunning {
			t.Fatalf("other job %q status = %q", job.ID, job.Status)
		}
	}
	if err := manager.StopJob(ctx, runID, "unknown-nas"); err == nil {
		t.Fatal("completed job stop accepted")
	}
	if err := manager.StopJob(ctx, "old-run", "unknown-backup"); err == nil {
		t.Fatal("stale run stop accepted")
	}
	close(runner.release)
	waitFor(t, func() bool { return !manager.Snapshot().Running })
	if manager.Snapshot().Current.Status != StatusStopped {
		t.Fatalf("run status = %q", manager.Snapshot().Current.Status)
	}
}

func TestManagerShutdown(t *testing.T) {
	runner := &fakeRunner{release: make(chan struct{})}
	manager := newTestManager(t, runner)
	if err := manager.Shutdown(context.Background()); err != nil {
		t.Fatalf("idle Shutdown() = %v", err)
	}
	if err := manager.Start(StartRequest{Jobs: []string{"music-backup"}, Mode: "dry-run"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return manager.Running() })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := manager.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if manager.Snapshot().Current.Status != StatusStopped {
		t.Fatalf("status = %q", manager.Snapshot().Current.Status)
	}
	select {
	case <-manager.Changes():
	default:
	}
}

func TestManagerValidationAndFailures(t *testing.T) {
	if _, err := New(nil, nil, "", HistoryStore{}); err == nil {
		t.Fatal("invalid New accepted")
	}
	runner := &fakeRunner{release: make(chan struct{}), err: errors.New("failed")}
	manager := newTestManager(t, runner)
	if err := manager.Start(StartRequest{Jobs: []string{"music-backup"}, Mode: "bad"}); err == nil {
		t.Fatal("invalid mode accepted")
	}
	if err := manager.Start(StartRequest{Mode: "sync"}); err == nil {
		t.Fatal("empty job selection accepted")
	}
	if _, err := manager.Log("bad", "bad"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Log() error = %v", err)
	}
	if err := manager.Start(StartRequest{Jobs: []string{"music-backup"}, Mode: "sync"}); err != nil {
		t.Fatal(err)
	}
	close(runner.release)
	waitFor(t, func() bool { return !manager.Snapshot().Running })
	if manager.Snapshot().Current.Status != StatusFailed {
		t.Fatalf("status = %q", manager.Snapshot().Current.Status)
	}
}

func TestHistoryStore(t *testing.T) {
	store := HistoryStore{Path: filepath.Join(t.TempDir(), "data", "history.json")}
	if runs, err := store.Load(); err != nil || len(runs) != 0 {
		t.Fatalf("Load() = %#v, %v", runs, err)
	}
	runs := []Run{{ID: "one", Status: StatusSuccess}}
	if err := store.Save(runs); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load()
	if err != nil || len(got) != 1 || got[0].ID != "one" {
		t.Fatalf("Load() = %#v, %v", got, err)
	}
}

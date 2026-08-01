package webapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"media-backup/internal/config"
	"media-backup/internal/runmanager"
)

type fakeRuns struct {
	mu         sync.Mutex
	snapshot   runmanager.Snapshot
	request    runmanager.StartRequest
	startErr   error
	stopErr    error
	stopJobErr error
	stoppedRun string
	stoppedJob string
	changed    chan struct{}
}

func (runs *fakeRuns) Start(request runmanager.StartRequest) error {
	runs.request = request
	return runs.startErr
}
func (runs *fakeRuns) Stop(context.Context) error { return runs.stopErr }
func (runs *fakeRuns) StopJob(_ context.Context, run, job string) error {
	runs.stoppedRun = run
	runs.stoppedJob = job
	return runs.stopJobErr
}
func (runs *fakeRuns) Snapshot() runmanager.Snapshot { return runs.snapshot }
func (runs *fakeRuns) Running() bool                 { return runs.snapshot.Running }
func (runs *fakeRuns) Changes() <-chan struct{}      { return runs.changed }
func (runs *fakeRuns) Log(run, job string) ([]byte, error) {
	if run == "run-1" && job == "job-1" {
		return []byte("job log"), nil
	}
	return nil, os.ErrNotExist
}

type fakeSettings struct{ value config.Settings }

func (settings *fakeSettings) Get() config.Settings { return settings.value }
func (settings *fakeSettings) Update(value config.Settings) error {
	if err := value.Validate(); err != nil {
		return err
	}
	settings.value = value
	return nil
}

func testHandler(t *testing.T) (http.Handler, *fakeRuns, *fakeSettings) {
	t.Helper()
	runs := &fakeRuns{snapshot: runmanager.Snapshot{Ready: true, History: []runmanager.Run{}}, changed: make(chan struct{})}
	settings := &fakeSettings{value: config.Settings{UnknownAlbum: "/unknown", Music: "/music", Backup: "/backup", NAS: "/nas", S3Unknown: "s3:unknown", S3Music: "s3:music", StorageClass: "DEEP_ARCHIVE"}}
	server, err := New(Config{Socket: "/tmp/media-backup-test.sock", Runs: runs, Settings: settings})
	if err != nil {
		t.Fatal(err)
	}
	return server.Handler(), runs, settings
}

func request(t *testing.T, handler http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		contents, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(contents)
	}
	req := httptest.NewRequest(method, path, reader)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func TestStatusAndControls(t *testing.T) {
	handler, runs, _ := testHandler(t)
	response := request(t, handler, http.MethodGet, "/api/status", nil)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"ready":true`) {
		t.Fatalf("status = %d %s", response.Code, response.Body.String())
	}
	response = request(t, handler, http.MethodPost, "/api/runs", runmanager.StartRequest{Jobs: []string{"music-nas"}, Mode: "dry-run"})
	if response.Code != http.StatusAccepted || runs.request.Mode != "dry-run" || len(runs.request.Jobs) != 1 || runs.request.Jobs[0] != "music-nas" {
		t.Fatalf("start = %d %#v", response.Code, runs.request)
	}
	response = request(t, handler, http.MethodPost, "/api/runs/stop", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("stop = %d %s", response.Code, response.Body.String())
	}
	response = request(t, handler, http.MethodPost, "/api/runs/run-1/jobs/job-1/stop", nil)
	if response.Code != http.StatusOK || runs.stoppedRun != "run-1" || runs.stoppedJob != "job-1" {
		t.Fatalf("stop job = %d %s (%q, %q)", response.Code, response.Body.String(), runs.stoppedRun, runs.stoppedJob)
	}
}

func TestStructuredErrors(t *testing.T) {
	handler, runs, _ := testHandler(t)
	runs.startErr = errors.New("active")
	runs.snapshot.Running = true
	response := request(t, handler, http.MethodPost, "/api/runs", map[string]any{"mode": "dry-run", "jobs": []string{"music-nas"}})
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "start_failed") {
		t.Fatalf("start = %d %s", response.Code, response.Body.String())
	}
	response = request(t, handler, http.MethodPost, "/api/runs", map[string]any{"mode": "dry-run", "unknown": true})
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid = %d", response.Code)
	}
	runs.stopJobErr = errors.New("inactive")
	response = request(t, handler, http.MethodPost, "/api/runs/run-1/jobs/job-1/stop", nil)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "stop_job_failed") {
		t.Fatalf("stop job = %d %s", response.Code, response.Body.String())
	}
}

func TestSettingsAndLog(t *testing.T) {
	handler, _, settings := testHandler(t)
	response := request(t, handler, http.MethodGet, "/api/settings", nil)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "DEEP_ARCHIVE") {
		t.Fatalf("settings = %d %s", response.Code, response.Body.String())
	}
	updated := settings.value
	updated.StorageClass = "STANDARD"
	response = request(t, handler, http.MethodPut, "/api/settings", updated)
	if response.Code != http.StatusOK || settings.value.StorageClass != "STANDARD" {
		t.Fatalf("update = %d %#v", response.Code, settings.value)
	}
	response = request(t, handler, http.MethodGet, "/api/runs/run-1/jobs/job-1/log", nil)
	if response.Code != http.StatusOK || response.Body.String() != "job log" {
		t.Fatalf("log = %d %q", response.Code, response.Body.String())
	}
	response = request(t, handler, http.MethodGet, "/api/runs/missing/jobs/missing/log", nil)
	if response.Code != http.StatusNotFound {
		t.Fatalf("missing log = %d", response.Code)
	}
	updated.Music = ""
	response = request(t, handler, http.MethodPut, "/api/settings", updated)
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid settings = %d", response.Code)
	}
}

func TestEventsInitialSnapshot(t *testing.T) {
	handler, _, _ := testHandler(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "/api/events", nil).WithContext(ctx)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if !strings.Contains(response.Body.String(), "event: snapshot") {
		t.Fatalf("events = %q", response.Body.String())
	}
}

func TestNewValidation(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Fatal("invalid config accepted")
	}
}

func TestServeLifecycle(t *testing.T) {
	runs := &fakeRuns{snapshot: runmanager.Snapshot{Ready: true}, changed: make(chan struct{})}
	settings := &fakeSettings{value: config.Settings{UnknownAlbum: "/unknown", Music: "/music", Backup: "/backup", NAS: "/nas", S3Unknown: "s3:unknown", S3Music: "s3:music", StorageClass: "DEEP_ARCHIVE"}}
	temporary, err := os.MkdirTemp("/private/tmp", "mb-api-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(temporary)
	socket := filepath.Join(temporary, "backend.sock")
	server, err := New(Config{Socket: socket, Runs: runs, Settings: settings})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx) }()
	for attempts := 0; attempts < 100; attempts++ {
		if _, err := os.Stat(socket); err == nil {
			break
		}
		select {
		case serveErr := <-done:
			if errors.Is(serveErr, syscall.EPERM) {
				t.Skipf("Unix socket binding is not permitted in this sandbox: %v", serveErr)
			}
			t.Fatalf("Serve() exited before readiness: %v", serveErr)
		default:
		}
		if attempts == 99 {
			t.Fatal("socket was not created")
		}
		time.Sleep(time.Millisecond)
	}
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}}
	response, err := client.Get("http://unix/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	line, err := bufio.NewReader(response.Body).ReadString('\n')
	if err != nil || line != "event: snapshot\n" {
		t.Fatalf("first SSE line = %q, %v", line, err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

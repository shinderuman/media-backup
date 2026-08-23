package backup

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"media-backup/internal/config"
	"media-backup/internal/process"
)

type recordingExecutor struct {
	invocations []process.Invocation
	err         error
}

func (executor *recordingExecutor) Run(_ context.Context, invocation process.Invocation, output io.Writer) error {
	executor.invocations = append(executor.invocations, invocation)
	if output != nil {
		_, _ = io.WriteString(output, "2026/08/23 02:45:44 NOTICE:    20.027 MiB / 60 MiB, 33%, 10.027 MiB/s, ETA 3s\n")
	}
	return executor.err
}

type clonefileExecutor struct {
	invocations []process.Invocation
	lines       []string
	interval    time.Duration
	current     time.Time
}

func (executor *clonefileExecutor) Run(_ context.Context, invocation process.Invocation, output io.Writer) error {
	executor.invocations = append(executor.invocations, invocation)
	if output == nil {
		return nil
	}
	for _, line := range executor.lines {
		_, _ = io.WriteString(output, line)
		executor.current = executor.current.Add(executor.interval)
	}
	return nil
}

func (executor *clonefileExecutor) clock() time.Time { return executor.current }

func TestRunnerJobs(t *testing.T) {
	settings := testSettings()
	for _, id := range []string{"unknown-backup", "unknown-nas", "unknown-s3", "music-backup", "music-s3"} {
		executor := &recordingExecutor{}
		var log bytes.Buffer
		var updates []Progress
		update := func(progress Progress) {
			updates = append(updates, progress)
		}
		if err := (Runner{Executor: executor}).Run(context.Background(), settings, id, true, &log, update); err != nil {
			t.Fatalf("Run(%s) = %v", id, err)
		}
		if len(executor.invocations) != 1 || !slices.Contains(executor.invocations[0].Args, "--dry-run") {
			t.Fatalf("Run(%s) invocations = %#v", id, executor.invocations)
		}
		if len(updates) != 1 || updates[0].Percent != 33 || updates[0].TotalBytes != 62914560 {
			t.Fatalf("Run(%s) updates = %#v", id, updates)
		}
	}
	if err := (Runner{Executor: &recordingExecutor{}}).Run(context.Background(), settings, "bad", false, io.Discard, nil); err == nil {
		t.Fatal("unknown job accepted")
	}
}

func TestRunnerDerivesSpeedAndETAForClonefileProgress(t *testing.T) {
	executor := &clonefileExecutor{
		lines: []string{
			"2026/08/23 02:45:43 NOTICE:    10 MiB / 60 MiB, 16%, 0 B/s, ETA -\n",
			"2026/08/23 02:45:45 NOTICE:    30 MiB / 60 MiB, 50%, 0 B/s, ETA -\n",
			"2026/08/23 02:45:46 NOTICE:    30 MiB / 60 MiB, 50%, 0 B/s, ETA -\n",
			"2026/08/23 02:45:53 NOTICE:    50 MiB / 60 MiB, 83%, 0 B/s, ETA -\n",
		},
		interval: 2 * time.Second,
		current:  time.Unix(0, 0),
	}
	var updates []Progress
	update := func(progress Progress) {
		updates = append(updates, progress)
	}
	if err := (Runner{Executor: executor, Now: executor.clock}).Run(context.Background(), testSettings(), "music-backup", true, io.Discard, update); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	want := []Progress{
		{Percent: 16, TransferredBytes: 10485760, TotalBytes: 62914560},
		{Percent: 50, TransferredBytes: 31457280, TotalBytes: 62914560, SpeedBytes: 10485760, ETASeconds: 3},
		{Percent: 50, TransferredBytes: 31457280, TotalBytes: 62914560, SpeedBytes: 10485760, ETASeconds: 3},
		{Percent: 83, TransferredBytes: 52428800, TotalBytes: 62914560, SpeedBytes: float64(40<<20) / 6, ETASeconds: 1},
	}
	if len(updates) != len(want) {
		t.Fatalf("updates = %#v", updates)
	}
	for index := range want {
		if updates[index] != want[index] {
			t.Fatalf("updates[%d] = %#v, want %#v", index, updates[index], want[index])
		}
	}
}

func TestRunnerMusicNASDryRun(t *testing.T) {
	root := t.TempDir()
	settings := config.Settings{UnknownAlbum: "/unknown", Music: filepath.Join(root, "Music"), Backup: "/backup", NAS: filepath.Join(root, "NAS"), S3Unknown: "s3:unknown", S3Music: "s3:music", StorageClass: "DEEP_ARCHIVE"}
	for _, name := range []string{"ABC", "Other"} {
		if err := os.MkdirAll(filepath.Join(settings.Music, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	executor := &recordingExecutor{}
	var log bytes.Buffer
	if err := (Runner{Executor: executor}).Run(context.Background(), settings, "music-nas", true, &log, nil); err != nil {
		t.Fatal(err)
	}
	if len(executor.invocations) != 1 {
		t.Fatalf("invocations = %#v", executor.invocations)
	}
	if _, err := os.Stat(filepath.Join(settings.NAS, "Music", MapFileName)); !os.IsNotExist(err) {
		t.Fatalf("dry-run wrote case map: %v", err)
	}
}

func TestRunnerMusicNASWritesMapAndPurgesStaleConflict(t *testing.T) {
	root := t.TempDir()
	settings := config.Settings{UnknownAlbum: "/unknown", Music: filepath.Join(root, "Music"), Backup: "/backup", NAS: filepath.Join(root, "NAS"), S3Unknown: "s3:unknown", S3Music: "s3:music", StorageClass: "DEEP_ARCHIVE"}
	if err := os.MkdirAll(filepath.Join(settings.Music, "Artist"), 0o755); err != nil {
		t.Fatal(err)
	}
	mapPath := filepath.Join(settings.NAS, "Music", MapFileName)
	if err := WriteCaseMap(mapPath, []CaseMapEntry{{Source: "Old", Stored: "conflicts/old"}}); err != nil {
		t.Fatal(err)
	}
	executor := &recordingExecutor{}
	if err := (Runner{Executor: executor}).Run(context.Background(), settings, "music-nas", false, io.Discard, nil); err != nil {
		t.Fatal(err)
	}
	if len(executor.invocations) != 2 || executor.invocations[1].Args[0] != "purge" {
		t.Fatalf("invocations = %#v", executor.invocations)
	}
	result, err := ReadCaseMap(mapPath)
	if err != nil || len(result.Entries) != 0 {
		t.Fatalf("case map = %#v, %v", result, err)
	}
}

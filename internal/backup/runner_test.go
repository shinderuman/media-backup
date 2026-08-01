package backup

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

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
		_, _ = io.WriteString(output, "Transferred: 1 MiB / 2 MiB, 50%, 1 MiB/s, ETA 1s\n")
	}
	return executor.err
}

func TestRunnerJobs(t *testing.T) {
	settings := testSettings()
	for _, id := range []string{"unknown-backup", "unknown-nas", "unknown-s3", "music-backup", "music-s3"} {
		executor := &recordingExecutor{}
		var log bytes.Buffer
		if err := (Runner{Executor: executor}).Run(context.Background(), settings, id, true, &log, nil); err != nil {
			t.Fatalf("Run(%s) = %v", id, err)
		}
		if len(executor.invocations) != 1 || !slices.Contains(executor.invocations[0].Args, "--dry-run") {
			t.Fatalf("Run(%s) invocations = %#v", id, executor.invocations)
		}
	}
	if err := (Runner{Executor: &recordingExecutor{}}).Run(context.Background(), settings, "bad", false, io.Discard, nil); err == nil {
		t.Fatal("unknown job accepted")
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

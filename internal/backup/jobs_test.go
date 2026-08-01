package backup

import (
	"slices"
	"testing"

	"media-backup/internal/config"
)

func testSettings() config.Settings {
	return config.Settings{UnknownAlbum: "/unknown", Music: "/music", Backup: "/backup", NAS: "/nas", S3Unknown: "s3:unknown", S3Music: "s3:music", StorageClass: "DEEP_ARCHIVE"}
}

func TestJobsAndSelection(t *testing.T) {
	if got := len(Jobs(testSettings())); got != 6 {
		t.Fatalf("Jobs() count = %d", got)
	}
	selected, err := SelectedJobs(testSettings(), []string{"music-nas"})
	if err != nil || len(selected) != 1 || selected[0].ID != "music-nas" {
		t.Fatalf("SelectedJobs() = %#v, %v", selected, err)
	}
	selected, err = SelectedJobs(testSettings(), []string{"music-s3", "unknown-backup"})
	if err != nil || len(selected) != 2 || selected[0].ID != "unknown-backup" || selected[1].ID != "music-s3" {
		t.Fatalf("canonical SelectedJobs() = %#v, %v", selected, err)
	}
	if _, err := SelectedJobs(testSettings(), nil); err == nil {
		t.Fatal("empty jobs accepted")
	}
	if _, err := SelectedJobs(testSettings(), []string{"other"}); err == nil {
		t.Fatal("unknown job accepted")
	}
	if _, err := SelectedJobs(testSettings(), []string{"music-nas", "music-nas"}); err == nil {
		t.Fatal("duplicate job accepted")
	}
}

func TestSyncInvocationPreservesRequiredFlags(t *testing.T) {
	invocation := SyncInvocation("source", "remote:path", true, true, []string{"/ABC/**"}, "DEEP_ARCHIVE")
	for _, flag := range []string{"sync", "--size-only", "--local-case-sensitive", "--dry-run", "--s3-storage-class", "DEEP_ARCHIVE", "--exclude", ".DS_Store", ".tmp.driveupload/", "/ABC/**", "source", "remote:path"} {
		if !slices.Contains(invocation.Args, flag) {
			t.Errorf("args missing %q: %v", flag, invocation.Args)
		}
	}
}

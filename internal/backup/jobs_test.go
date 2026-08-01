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
	selected, err := SelectedJobs(testSettings(), []string{CategoryMusic})
	if err != nil || len(selected) != 3 {
		t.Fatalf("SelectedJobs() = %#v, %v", selected, err)
	}
	for _, job := range selected {
		if job.Category != CategoryMusic {
			t.Fatalf("selected job = %#v", job)
		}
	}
	if _, err := SelectedJobs(testSettings(), nil); err == nil {
		t.Fatal("empty categories accepted")
	}
	if _, err := SelectedJobs(testSettings(), []string{"other"}); err == nil {
		t.Fatal("unknown category accepted")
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

package backup

import (
	"fmt"
	"path/filepath"

	"media-backup/internal/config"
	"media-backup/internal/process"
)

const (
	CategoryMusic = "music"
	CategoryMovie = "movie"
)

type Job struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Category    string `json:"category"`
	Destination string `json:"destination"`
}

func Jobs(settings config.Settings) []Job {
	return []Job{
		{ID: "unknown-backup", Name: "Unknown Album → Backup", Category: CategoryMovie, Destination: filepath.Join(settings.Backup, "Unknown Album")},
		{ID: "unknown-nas", Name: "Unknown Album → NAS", Category: CategoryMovie, Destination: filepath.Join(settings.NAS, "Unknown Album")},
		{ID: "unknown-s3", Name: "Unknown Album → S3", Category: CategoryMovie, Destination: settings.S3Unknown},
		{ID: "music-backup", Name: "Music → Backup", Category: CategoryMusic, Destination: filepath.Join(settings.Backup, "Music")},
		{ID: "music-nas", Name: "Music → NAS", Category: CategoryMusic, Destination: filepath.Join(settings.NAS, "Music")},
		{ID: "music-s3", Name: "Music → S3", Category: CategoryMusic, Destination: settings.S3Music},
	}
}

func SelectedJobs(settings config.Settings, ids []string) ([]Job, error) {
	if len(ids) == 0 {
		return nil, fmt.Errorf("at least one job is required")
	}
	jobs := Jobs(settings)
	known := make(map[string]bool, len(jobs))
	for _, job := range jobs {
		known[job.ID] = true
	}
	selectedIDs := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !known[id] {
			return nil, fmt.Errorf("unsupported job %q", id)
		}
		if selectedIDs[id] {
			return nil, fmt.Errorf("duplicate job %q", id)
		}
		selectedIDs[id] = true
	}
	selected := make([]Job, 0, len(ids))
	for _, job := range jobs {
		if selectedIDs[job.ID] {
			selected = append(selected, job)
		}
	}
	return selected, nil
}

func SyncInvocation(source, destination string, caseSensitive, dryRun bool, excludes []string, storageClass string) process.Invocation {
	args := []string{
		"sync",
		"--size-only",
		"--exclude", ".DS_Store",
		"--exclude", ".tmp.driveupload/",
		"--stats", "1s",
		"--stats-one-line",
		"--stats-log-level", "NOTICE",
		"--stats-unit", "bytes",
		"--log-level", "INFO",
	}
	if caseSensitive {
		args = append(args, "--local-case-sensitive")
	}
	for _, pattern := range excludes {
		args = append(args, "--exclude", pattern)
	}
	if storageClass != "" {
		args = append(args, "--s3-storage-class", storageClass)
	}
	if dryRun {
		args = append(args, "--dry-run")
	}
	args = append(args, source, destination)
	return process.Invocation{Executable: "rclone", Args: args}
}

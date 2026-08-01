package backup

import (
	"fmt"
	"path/filepath"
	"slices"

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

func SelectedJobs(settings config.Settings, categories []string) ([]Job, error) {
	if len(categories) == 0 {
		return nil, fmt.Errorf("at least one category is required")
	}
	for _, category := range categories {
		if category != CategoryMusic && category != CategoryMovie {
			return nil, fmt.Errorf("unsupported category %q", category)
		}
	}
	var selected []Job
	for _, job := range Jobs(settings) {
		if slices.Contains(categories, job.Category) {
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

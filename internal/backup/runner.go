package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"media-backup/internal/config"
	"media-backup/internal/process"
)

type Runner struct {
	Executor process.Executor
	Now      func() time.Time
}

func (runner Runner) Run(ctx context.Context, settings config.Settings, jobID string, dryRun bool, log io.Writer, update func(Progress)) error {
	if runner.Executor == nil {
		return errors.New("executor is required")
	}
	progressLog := ProgressWriter(log, update, runner.clock())
	run := func(invocation process.Invocation) error {
		fmt.Fprintf(log, "$ rclone %s\n", formatArgs(invocation.Args))
		return runner.Executor.Run(ctx, invocation, progressLog)
	}

	switch jobID {
	case "unknown-backup":
		return run(SyncInvocation(settings.UnknownAlbum, filepath.Join(settings.Backup, "Unknown Album"), true, dryRun, nil, ""))
	case "unknown-nas":
		return run(SyncInvocation(settings.UnknownAlbum, filepath.Join(settings.NAS, "Unknown Album"), false, dryRun, nil, ""))
	case "unknown-s3":
		return run(SyncInvocation(settings.UnknownAlbum, settings.S3Unknown, true, dryRun, nil, settings.StorageClass))
	case "music-backup":
		return run(SyncInvocation(settings.Music, filepath.Join(settings.Backup, "Music"), true, dryRun, nil, ""))
	case "music-s3":
		return run(SyncInvocation(settings.Music, settings.S3Music, true, dryRun, nil, settings.StorageClass))
	case "music-nas":
		return runner.runMusicNAS(ctx, settings, dryRun, log, update, run)
	default:
		return fmt.Errorf("unknown job %q", jobID)
	}
}

func (runner Runner) runMusicNAS(
	ctx context.Context,
	settings config.Settings,
	dryRun bool,
	log io.Writer,
	update func(Progress),
	run func(process.Invocation) error,
) error {
	entries, err := BuildCaseMap(settings.Music)
	if err != nil {
		return err
	}
	nasMusic := filepath.Join(settings.NAS, "Music")
	excludes := make([]string, 0, len(entries))
	for _, entry := range entries {
		excludes = append(excludes, "/"+entry.Source+"/**")
	}
	if err := run(SyncInvocation(settings.Music, filepath.Join(nasMusic, "mirror"), false, dryRun, excludes, "")); err != nil {
		return err
	}
	for _, entry := range entries {
		if err := run(SyncInvocation(
			filepath.Join(settings.Music, filepath.FromSlash(entry.Source)),
			filepath.Join(nasMusic, filepath.FromSlash(entry.Stored)),
			false,
			dryRun,
			nil,
			"",
		)); err != nil {
			return err
		}
	}

	mapPath := filepath.Join(nasMusic, MapFileName)
	previous, err := PreviousCaseMap(mapPath)
	if err != nil {
		return err
	}
	for _, stale := range StaleEntries(previous.Entries, entries) {
		path := filepath.Join(nasMusic, filepath.FromSlash(stale.Stored))
		if dryRun {
			fmt.Fprintf(log, "dry-run: would purge stale conflict %s\n", path)
			continue
		}
		if err := runner.Executor.Run(ctx, process.Invocation{Executable: "rclone", Args: []string{"purge", "--progress", path}}, log); err != nil {
			return err
		}
	}
	if dryRun {
		fmt.Fprintf(log, "dry-run: would write %s\n", mapPath)
		return nil
	}
	if update != nil {
		update(Progress{Percent: 100})
	}
	return WriteCaseMap(mapPath, entries)
}

func (runner Runner) clock() func() time.Time {
	if runner.Now != nil {
		return runner.Now
	}
	return time.Now
}

func formatArgs(args []string) string {
	result := ""
	for index, arg := range args {
		if index > 0 {
			result += " "
		}
		result += fmt.Sprintf("%q", arg)
	}
	return result
}

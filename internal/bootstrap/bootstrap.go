package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"media-backup/internal/app"
	"media-backup/internal/backup"
	"media-backup/internal/config"
	"media-backup/internal/process"
	"media-backup/internal/runmanager"
	"media-backup/internal/webapi"
)

func Run(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("unexpected arguments: %v", args)
	}
	socket := os.Getenv("LOCAL_WEB_SOCKET")
	if socket == "" {
		return errors.New("LOCAL_WEB_SOCKET is required; launch Media Backup through Local Web App Server")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	store := config.Store{Path: config.DefaultPath(home)}
	var manager *runmanager.Manager
	settings, err := app.NewSettingsService(store, func() bool { return manager != nil && manager.Running() })
	if err != nil {
		return err
	}
	manager, err = runmanager.New(
		func() (config.Settings, error) { return settings.Get(), nil },
		backup.Runner{Executor: process.OSExecutor{}},
		config.LogDirectory(home),
		runmanager.HistoryStore{Path: filepath.Join(config.DataDirectory(home), "history.json")},
	)
	if err != nil {
		return err
	}
	server, err := webapi.New(webapi.Config{Socket: socket, Runs: manager, Settings: settings, Logger: slog.Default()})
	if err != nil {
		return err
	}
	served := make(chan error, 1)
	go func() { served <- server.Serve(ctx) }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
		shutdownContext, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		managerErr := manager.Shutdown(shutdownContext)
		serverErr := <-served
		return errors.Join(managerErr, serverErr)
	}
}

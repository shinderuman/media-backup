package runmanager

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const historyVersion = 1

type historyFile struct {
	Version int   `json:"version"`
	Runs    []Run `json:"runs"`
}

type HistoryStore struct {
	Path string
}

func (store HistoryStore) Load() ([]Run, error) {
	contents, err := os.ReadFile(store.Path)
	if errors.Is(err, os.ErrNotExist) {
		return []Run{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read history: %w", err)
	}
	var file historyFile
	if err := json.Unmarshal(contents, &file); err != nil {
		return nil, fmt.Errorf("decode history: %w", err)
	}
	if file.Version != historyVersion {
		return nil, fmt.Errorf("unsupported history version %d", file.Version)
	}
	if file.Runs == nil {
		file.Runs = []Run{}
	}
	return file.Runs, nil
}

func (store HistoryStore) Save(runs []Run) error {
	if len(runs) > 50 {
		runs = runs[:50]
	}
	contents, err := json.MarshalIndent(historyFile{Version: historyVersion, Runs: runs}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(store.Path), 0o700); err != nil {
		return fmt.Errorf("create history directory: %w", err)
	}
	temporary := store.Path + ".tmp"
	if err := os.WriteFile(temporary, append(contents, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(temporary, store.Path)
}

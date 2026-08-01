package app

import (
	"errors"
	"sync"

	"media-backup/internal/config"
)

type SettingsService struct {
	store   config.Store
	running func() bool

	mu      sync.RWMutex
	current config.Settings
}

func NewSettingsService(store config.Store, running func() bool) (*SettingsService, error) {
	settings, err := store.Load()
	if err != nil {
		return nil, err
	}
	return &SettingsService{store: store, running: running, current: settings}, nil
}

func (service *SettingsService) Get() config.Settings {
	service.mu.RLock()
	defer service.mu.RUnlock()
	return service.current
}

func (service *SettingsService) Update(settings config.Settings) error {
	if service.running != nil && service.running() {
		return errors.New("settings cannot be changed while a backup is running")
	}
	if err := settings.Validate(); err != nil {
		return err
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	if err := service.store.Save(settings); err != nil {
		return err
	}
	service.current = settings
	return nil
}

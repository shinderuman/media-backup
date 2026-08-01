package app

import (
	"path/filepath"
	"testing"

	"media-backup/internal/config"
)

func TestSettingsService(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	store := config.Store{Path: path}
	initial := config.Settings{UnknownAlbum: "/unknown", Music: "/music", Backup: "/backup", NAS: "/nas", S3Unknown: "s3:unknown", S3Music: "s3:music", StorageClass: "DEEP_ARCHIVE"}
	if err := store.Save(initial); err != nil {
		t.Fatal(err)
	}
	running := false
	service, err := NewSettingsService(store, func() bool { return running })
	if err != nil {
		t.Fatal(err)
	}
	updated := initial
	updated.StorageClass = "STANDARD"
	if err := service.Update(updated); err != nil || service.Get().StorageClass != "STANDARD" {
		t.Fatalf("Update() = %#v, %v", service.Get(), err)
	}
	running = true
	updated.StorageClass = "GLACIER"
	if err := service.Update(updated); err == nil {
		t.Fatal("update while running accepted")
	}
}

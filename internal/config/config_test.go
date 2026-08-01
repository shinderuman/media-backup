package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func validSettings() Settings {
	return Settings{
		UnknownAlbum: "/source/unknown",
		Music:        "/source/music",
		Backup:       "/destination/backup",
		NAS:          "/destination/nas",
		S3Unknown:    "remote:unknown/",
		S3Music:      "remote:music/",
		StorageClass: "DEEP_ARCHIVE",
	}
}

func TestParseAndFormat(t *testing.T) {
	want := validSettings()
	got, err := Parse(Format(want))
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("Parse(Format()) = %#v, want %#v", got, want)
	}
}

func TestParseDefaultsStorageClass(t *testing.T) {
	contents := strings.Replace(Format(validSettings()), "storage_class = \"DEEP_ARCHIVE\"\n", "", 1)
	got, err := Parse(contents)
	if err != nil {
		t.Fatal(err)
	}
	if got.StorageClass != "DEEP_ARCHIVE" {
		t.Fatalf("storage class = %q", got.StorageClass)
	}
}

func TestParseRejectsInvalidInput(t *testing.T) {
	for _, contents := range []string{
		"unknown_album = \"x\"\n",
		"[sources]\nunknown_album = x\n",
		"[sources]\nunknown_album = \"x\"\n",
	} {
		if _, err := Parse(contents); err == nil {
			t.Fatalf("Parse(%q) error = nil", contents)
		}
	}
}

func TestStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.toml")
	store := Store{Path: path}
	if err := store.Save(validSettings()); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o", info.Mode().Perm())
	}
	got, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got != validSettings() {
		t.Fatalf("Load() = %#v", got)
	}
}

func TestSettingsValidate(t *testing.T) {
	settings := validSettings()
	settings.Music = ""
	settings.S3Music = "remote:bad\nvalue"
	if err := settings.Validate(); err == nil {
		t.Fatal("Validate() error = nil")
	}
}

func TestDirectories(t *testing.T) {
	home := "/Users/example"
	if got := DefaultPath(home); got != filepath.Join(home, "Library", "Application Support", "media-backup", "config.toml") {
		t.Fatalf("DefaultPath() = %q", got)
	}
	if got := DataDirectory(home); !strings.HasSuffix(got, filepath.Join("Application Support", "media-backup")) {
		t.Fatalf("DataDirectory() = %q", got)
	}
	if got := LogDirectory(home); !strings.HasSuffix(got, filepath.Join("Logs", "media-backup")) {
		t.Fatalf("LogDirectory() = %q", got)
	}
}

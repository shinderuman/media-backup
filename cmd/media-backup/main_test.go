package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBuildCaseMap(t *testing.T) {
	entries := caseMapFromNames([]string{"ABC", "Abc", "Other"})
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	if entries[0].Source != "ABC" || entries[1].Source != "Abc" {
		t.Fatalf("unexpected entries: %#v", entries)
	}
	if entries[0].Stored == entries[1].Stored {
		t.Fatalf("conflicting paths share storage: %#v", entries)
	}
	if entries[0].Stored != "conflicts/"+stableID("Music/ABC") {
		t.Fatalf("existing conflict path changed: %#v", entries[0])
	}
}

func TestLoadConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	contents := `[sources]
unknown_album = "/source/unknown"
music = "/source/music"

[destinations]
backup = "/destination/backup"
nas = "/destination/nas"

[s3]
unknown_album = "remote:unknown/"
music = "remote:music/"
storage_class = "DEEP_ARCHIVE"
`
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.S3Music != "remote:music/" || cfg.NAS != "/destination/nas" {
		t.Fatalf("unexpected config: %#v", cfg)
	}
}

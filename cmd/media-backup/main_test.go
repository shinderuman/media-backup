package main

import (
	"os"
	"path/filepath"
	"slices"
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

func TestJobsFor(t *testing.T) {
	for _, tc := range []struct {
		name         string
		music, movie bool
		wantCount    int
		wantCategory string // empty allows a mix of categories
	}{
		{"both omitted", false, false, 6, ""},
		{"music only", true, false, 3, categoryMusic},
		{"movie only", false, true, 3, categoryMovie},
		{"both specified", true, true, 6, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := jobsFor(tc.music, tc.movie)
			if len(got) != tc.wantCount {
				t.Fatalf("got %d jobs, want %d", len(got), tc.wantCount)
			}
			if tc.wantCategory != "" {
				for _, j := range got {
					if j.Category != tc.wantCategory {
						t.Fatalf("job %q has category %q, want %q", j.ID, j.Category, tc.wantCategory)
					}
				}
			}
		})
	}
}

func TestJobsForOrdering(t *testing.T) {
	musicIDs := jobIDs(jobsFor(true, false))
	if want := []string{"music-backup", "music-nas", "music-s3"}; !slices.Equal(musicIDs, want) {
		t.Fatalf("music order = %v, want %v", musicIDs, want)
	}
	movieIDs := jobIDs(jobsFor(false, true))
	if want := []string{"unknown-backup", "unknown-nas", "unknown-s3"}; !slices.Equal(movieIDs, want) {
		t.Fatalf("movie order = %v, want %v", movieIDs, want)
	}
}

func TestAllJobsCategorized(t *testing.T) {
	for _, j := range allJobs() {
		if j.Category != categoryMusic && j.Category != categoryMovie {
			t.Fatalf("job %q has category %q, want music or movie", j.ID, j.Category)
		}
	}
}

func TestLaunchOrderFor(t *testing.T) {
	if got, want := launchOrderFor(6), []int{1, 2, 3, 4, 5, 0}; !slices.Equal(got, want) {
		t.Fatalf("launchOrderFor(6) = %v, want %v", got, want)
	}
	if got, want := launchOrderFor(3), []int{1, 2, 0}; !slices.Equal(got, want) {
		t.Fatalf("launchOrderFor(3) = %v, want %v", got, want)
	}
}

func jobIDs(jobs []job) []string {
	ids := make([]string, len(jobs))
	for i, j := range jobs {
		ids[i] = j.ID
	}
	return ids
}

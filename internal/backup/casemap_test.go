package backup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCaseMap(t *testing.T) {
	entries := CaseMapFromNames([]string{"ABC", "Abc", "Other"})
	if len(entries) != 2 || entries[0].Source != "ABC" || entries[1].Source != "Abc" {
		t.Fatalf("entries = %#v", entries)
	}
	if entries[0].Stored != "conflicts/"+StableID("Music/ABC") || entries[0].Stored == entries[1].Stored {
		t.Fatalf("stored paths = %#v", entries)
	}
	stale := StaleEntries(entries, entries[:1])
	if len(stale) != 1 || stale[0] != entries[1] {
		t.Fatalf("stale = %#v", stale)
	}
}

func TestBuildReadWriteCaseMap(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"ABC", "Other"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := BuildCaseMap(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("BuildCaseMap() = %#v, %v", entries, err)
	}
	entries = CaseMapFromNames([]string{"ABC", "Abc"})
	path := filepath.Join(root, "destination", MapFileName)
	if err := WriteCaseMap(path, entries); err != nil {
		t.Fatal(err)
	}
	result, err := ReadCaseMap(path)
	if err != nil || len(result.Entries) != 2 {
		t.Fatalf("ReadCaseMap() = %#v, %v", result, err)
	}
	if _, err := PreviousCaseMap(filepath.Join(root, "missing.json")); err != nil {
		t.Fatal(err)
	}
}

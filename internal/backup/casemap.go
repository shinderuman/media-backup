package backup

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const MapFileName = "case-map.json"

type CaseMap struct {
	Version int            `json:"version"`
	Entries []CaseMapEntry `json:"entries"`
}

type CaseMapEntry struct {
	Source string `json:"source"`
	Stored string `json:"stored"`
}

func BuildCaseMap(musicRoot string) ([]CaseMapEntry, error) {
	directories, err := os.ReadDir(musicRoot)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", musicRoot, err)
	}
	var names []string
	for _, directory := range directories {
		if directory.IsDir() {
			names = append(names, directory.Name())
		}
	}
	return CaseMapFromNames(names), nil
}

func CaseMapFromNames(names []string) []CaseMapEntry {
	groups := map[string][]string{}
	for _, name := range names {
		key := strings.ToLower(name)
		groups[key] = append(groups[key], name)
	}
	var entries []CaseMapEntry
	for _, group := range groups {
		if len(group) < 2 {
			continue
		}
		sort.Strings(group)
		for _, name := range group {
			legacySource := filepath.ToSlash(filepath.Join("Music", name))
			entries = append(entries, CaseMapEntry{Source: filepath.ToSlash(name), Stored: filepath.ToSlash(filepath.Join("conflicts", StableID(legacySource)))})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Source < entries[j].Source })
	return entries
}

func StableID(source string) string {
	digest := sha256.Sum256([]byte(source))
	return fmt.Sprintf("%x", digest[:8])
}

func ReadCaseMap(path string) (CaseMap, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return CaseMap{}, err
	}
	var result CaseMap
	if err := json.Unmarshal(contents, &result); err != nil {
		return CaseMap{}, fmt.Errorf("read %s: %w", path, err)
	}
	if result.Version != 1 {
		return CaseMap{}, fmt.Errorf("unsupported case map version %d", result.Version)
	}
	return result, nil
}

func WriteCaseMap(path string, entries []CaseMapEntry) error {
	contents, err := json.MarshalIndent(CaseMap{Version: 1, Entries: entries}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, append(contents, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

func PreviousCaseMap(path string) (CaseMap, error) {
	result, err := ReadCaseMap(path)
	if errors.Is(err, os.ErrNotExist) {
		return CaseMap{Version: 1, Entries: []CaseMapEntry{}}, nil
	}
	return result, err
}

func StaleEntries(previous, current []CaseMapEntry) []CaseMapEntry {
	active := map[string]bool{}
	for _, entry := range current {
		active[entry.Stored] = true
	}
	var stale []CaseMapEntry
	for _, entry := range previous {
		if !active[entry.Stored] {
			stale = append(stale, entry)
		}
	}
	return stale
}

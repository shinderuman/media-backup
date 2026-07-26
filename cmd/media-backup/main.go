package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	appName     = "media-backup"
	tmuxName    = "media-backup"
	mapFileName = "case-map.json"

	categoryMusic = "music"
	categoryMovie = "movie" // "Unknown Album" 系ジョブに対応。ID は unknown-* を維持
)

type config struct {
	UnknownAlbum string
	Music        string
	Backup       string
	NAS          string
	S3Unknown    string
	S3Music      string
	StorageClass string
}

type job struct {
	ID       string
	Name     string
	Category string
}

type caseMap struct {
	Version int            `json:"version"`
	Entries []caseMapEntry `json:"entries"`
}

type caseMapEntry struct {
	Source string `json:"source"`
	Stored string `json:"stored"`
}

func main() {
	if len(os.Args) >= 3 && os.Args[1] == "--run-job" {
		cfg, err := loadConfig(defaultConfigPath())
		if err != nil {
			fatal(err.Error())
		}
		dryRun := len(os.Args) == 4 && os.Args[3] == "--dry-run"
		if len(os.Args) != 3 && !dryRun {
			fatal("invalid internal job invocation")
		}
		if err := runJob(cfg, os.Args[2], dryRun); err != nil {
			fmt.Fprintf(os.Stderr, "\n[%s] FAILED: %v\n", appName, err)
			printCloseHints(os.Stderr)
			os.Exit(1)
		}
		fmt.Printf("\n[%s] COMPLETE\n", appName)
		printCloseHints(os.Stdout)
		return
	}

	dryRun := flag.Bool("dry-run", false, "show rclone changes without modifying storage")
	var currentWindow bool
	flag.BoolVar(&currentWindow, "current-window", false, "use the current tmux window when it has one pane")
	flag.BoolVar(&currentWindow, "c", false, "shorthand for --current-window")
	var music bool
	flag.BoolVar(&music, "music", false, "sync only Music")
	flag.BoolVar(&music, "m", false, "shorthand for --music")
	var movie bool
	flag.BoolVar(&movie, "movie", false, "sync only Movie (Unknown Album)")
	flag.BoolVar(&movie, "v", false, "shorthand for --movie")
	flag.Parse()

	if flag.NArg() != 0 {
		fatal("this command has no subcommands")
	}

	cfg, err := loadConfig(defaultConfigPath())
	if err != nil {
		fatal(err.Error())
	}

	jobs := jobsFor(music, movie)
	if len(jobs) == 0 {
		fatal("no jobs selected")
	}
	if err := launchTMUX(cfg, *dryRun, currentWindow, jobs); err != nil {
		fatal(err.Error())
	}
}

func defaultConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "config.toml"
	}
	return filepath.Join(home, "Library", "Application Support", appName, "config.toml")
}

func loadConfig(path string) (config, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return config{}, fmt.Errorf("read config %s: %w", path, err)
	}

	values := map[string]string{}
	section := ""
	for lineNumber, raw := range strings.Split(string(contents), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSuffix(strings.TrimPrefix(line, "["), "]")
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || section == "" {
			return config{}, fmt.Errorf("config line %d: expected section and key = value", lineNumber+1)
		}
		parsed, err := strconv.Unquote(strings.TrimSpace(value))
		if err != nil {
			return config{}, fmt.Errorf("config line %d: values must be quoted strings", lineNumber+1)
		}
		values[section+"."+strings.TrimSpace(key)] = parsed
	}

	cfg := config{
		UnknownAlbum: values["sources.unknown_album"],
		Music:        values["sources.music"],
		Backup:       values["destinations.backup"],
		NAS:          values["destinations.nas"],
		S3Unknown:    values["s3.unknown_album"],
		S3Music:      values["s3.music"],
		StorageClass: values["s3.storage_class"],
	}
	if cfg.StorageClass == "" {
		cfg.StorageClass = "DEEP_ARCHIVE"
	}
	for name, value := range map[string]string{
		"sources.unknown_album": cfg.UnknownAlbum,
		"sources.music":         cfg.Music,
		"destinations.backup":   cfg.Backup,
		"destinations.nas":      cfg.NAS,
		"s3.unknown_album":      cfg.S3Unknown,
		"s3.music":              cfg.S3Music,
	} {
		if value == "" {
			return config{}, fmt.Errorf("config is missing %s", name)
		}
	}
	return cfg, nil
}

func allJobs() []job {
	return []job{
		{ID: "unknown-backup", Name: "Unknown Album -> Backup", Category: categoryMovie},
		{ID: "unknown-nas", Name: "Unknown Album -> NAS", Category: categoryMovie},
		{ID: "unknown-s3", Name: "Unknown Album -> S3", Category: categoryMovie},
		{ID: "music-backup", Name: "Music -> Backup", Category: categoryMusic},
		{ID: "music-nas", Name: "Music -> NAS", Category: categoryMusic},
		{ID: "music-s3", Name: "Music -> S3", Category: categoryMusic},
	}
}

func jobsFor(includeMusic, includeMovie bool) []job {
	if includeMusic == includeMovie {
		return allJobs()
	}
	want := categoryMovie
	if includeMusic {
		want = categoryMusic
	}
	var result []job
	for _, current := range allJobs() {
		if current.Category == want {
			result = append(result, current)
		}
	}
	return result
}

func launchOrderFor(n int) []int {
	order := make([]int, n)
	for i := 0; i < n; i++ {
		order[i] = (i + 1) % n
	}
	return order
}

func launchTMUX(cfg config, dryRun, currentWindow bool, jobs []job) error {
	target, attach, err := newTMUXWindow(currentWindow)
	if err != nil {
		return err
	}
	if err := run("tmux", "set-option", "-t", target, "pane-border-status", "top"); err != nil {
		return err
	}
	if err := run("tmux", "set-option", "-t", target, "pane-border-format", " #{pane_title} "); err != nil {
		return err
	}

	workPane, headerPane, err := addMonitorPane(target)
	if err != nil {
		return err
	}
	if err := run("tmux", "select-pane", "-t", headerPane, "-T", "SYSTEM MONITOR"); err != nil {
		return err
	}
	if err := run("tmux", "respawn-pane", "-k", "-t", headerPane, "if command -v htop >/dev/null 2>&1; then exec htop; else exec top; fi"); err != nil {
		return err
	}

	panes, err := groupedPanes(workPane, len(jobs))
	if err != nil {
		return err
	}
	if len(panes) != len(jobs) {
		return fmt.Errorf("tmux created %d panes, expected %d", len(panes), len(jobs))
	}

	self, err := os.Executable()
	if err != nil {
		return err
	}
	launchOrder := launchOrderFor(len(jobs))
	for _, index := range launchOrder {
		if index == 0 {
			// In current-window mode this respawns the controller's own pane.
			// Select htop first, because the controller cannot select it afterward.
			if err := run("tmux", "select-pane", "-t", headerPane); err != nil {
				return err
			}
		}
		current := jobs[index]
		if err := run("tmux", "set-option", "-p", "-t", panes[index], "remain-on-exit", "on"); err != nil {
			return err
		}
		title := strings.ToUpper(current.Name)
		if err := run("tmux", "select-pane", "-t", panes[index], "-T", title); err != nil {
			return err
		}
		command := shellQuote(self) + " --run-job " + shellQuote(current.ID)
		if dryRun {
			command += " --dry-run"
		}
		if err := run("tmux", "respawn-pane", "-k", "-t", panes[index], command); err != nil {
			return err
		}
	}

	if !attach {
		return nil
	}
	cmd := exec.Command("tmux", "attach-session", "-t", target)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func addMonitorPane(target string) (workPane string, headerPane string, err error) {
	initial, err := output("tmux", "list-panes", "-t", target, "-F", "#{pane_id}")
	if err != nil {
		return "", "", err
	}
	workPane = strings.TrimSpace(initial)
	if workPane == "" {
		return "", "", errors.New("tmux did not create an initial pane")
	}
	headerPane, err = splitPane(workPane, "-v", "-b", "-l", "10")
	return workPane, headerPane, err
}

func groupedPanes(left string, count int) ([]string, error) {
	if left == "" {
		return nil, errors.New("tmux did not create an initial pane")
	}
	switch count {
	case 3:
		return splitColumn(left)
	case 6:
		right, err := splitPane(left, "-h", "-p", "50")
		if err != nil {
			return nil, err
		}
		leftPanes, err := splitColumn(left)
		if err != nil {
			return nil, err
		}
		rightPanes, err := splitColumn(right)
		if err != nil {
			return nil, err
		}
		return append(leftPanes, rightPanes...), nil
	default:
		return nil, fmt.Errorf("unsupported pane count %d (want 3 or 6)", count)
	}
}

func splitColumn(top string) ([]string, error) {
	middle, err := splitPane(top, "-v", "-p", "66")
	if err != nil {
		return nil, err
	}
	bottom, err := splitPane(middle, "-v", "-p", "50")
	if err != nil {
		return nil, err
	}
	return []string{top, middle, bottom}, nil
}

func splitPane(target string, options ...string) (string, error) {
	args := []string{"split-window", "-d", "-P", "-F", "#{pane_id}", "-t", target}
	args = append(args, options...)
	pane, err := output("tmux", args...)
	return strings.TrimSpace(pane), err
}

func newTMUXWindow(currentWindow bool) (target string, attach bool, err error) {
	if currentWindow {
		if os.Getenv("TMUX") == "" {
			return "", false, errors.New("--current-window requires running inside tmux")
		}
		panes, err := output("tmux", "list-panes", "-F", "#{pane_id}")
		if err != nil {
			return "", false, err
		}
		if len(strings.Fields(panes)) != 1 {
			return "", false, errors.New("--current-window requires the current window to have exactly one pane")
		}
		window, err := output("tmux", "display-message", "-p", "#{window_id}")
		return strings.TrimSpace(window), false, err
	}

	if os.Getenv("TMUX") != "" {
		window, err := output("tmux", "new-window", "-P", "-F", "#{window_id}", "-n", tmuxName)
		return strings.TrimSpace(window), false, err
	}
	session, err := output("tmux", "new-session", "-d", "-P", "-F", "#{session_id}", "-s", tmuxName)
	return strings.TrimSpace(session), true, err
}

func runJob(cfg config, id string, dryRun bool) error {
	for _, current := range allJobs() {
		if current.ID == id {
			printJobHeader(current.Name)
			break
		}
	}

	switch id {
	case "unknown-backup":
		return rcloneSync(cfg.UnknownAlbum, filepath.Join(cfg.Backup, "Unknown Album"), true, dryRun, nil, "")
	case "unknown-nas":
		return rcloneSync(cfg.UnknownAlbum, filepath.Join(cfg.NAS, "Unknown Album"), false, dryRun, nil, "")
	case "unknown-s3":
		return rcloneSync(cfg.UnknownAlbum, cfg.S3Unknown, true, dryRun, nil, cfg.StorageClass)
	case "music-backup":
		return rcloneSync(cfg.Music, filepath.Join(cfg.Backup, "Music"), true, dryRun, nil, "")
	case "music-nas":
		return syncMusicNAS(cfg, dryRun)
	case "music-s3":
		return rcloneSync(cfg.Music, cfg.S3Music, true, dryRun, nil, cfg.StorageClass)
	default:
		return fmt.Errorf("unknown job %q", id)
	}
}

func printJobHeader(name string) {
	line := strings.Repeat("=", 78)
	fmt.Printf("\n%s\n%s\n%s\n\n", line, strings.ToUpper(name), line)
}

func printCloseHints(writer *os.File) {
	prefix := tmuxPrefix()
	fmt.Fprintf(writer, "[%s] %s x: close this pane\n", appName, prefix)
	fmt.Fprintf(writer, "[%s] %s &: close this media-backup window\n", appName, prefix)
}

func tmuxPrefix() string {
	prefix, err := output("tmux", "show-options", "-gv", "prefix")
	if err != nil {
		return "tmux prefix"
	}
	key := strings.TrimSpace(prefix)
	switch {
	case strings.HasPrefix(key, "C-"):
		return "Ctrl-" + strings.TrimPrefix(key, "C-")
	case strings.HasPrefix(key, "M-"):
		return "Alt-" + strings.TrimPrefix(key, "M-")
	default:
		return key
	}
}

func rcloneSync(source, destination string, caseSensitive, dryRun bool, excludes []string, storageClass string) error {
	args := []string{"sync", "--progress", "--size-only", "--exclude", ".DS_Store", "--exclude", ".tmp.driveupload/"}
	if caseSensitive {
		args = append(args, "--local-case-sensitive")
	}
	for _, pattern := range excludes {
		args = append(args, "--exclude", pattern)
	}
	if storageClass != "" {
		args = append(args, "--s3-storage-class", storageClass)
	}
	if dryRun {
		args = append(args, "--dry-run")
	}
	args = append(args, source, destination)
	return run("rclone", args...)
}

func syncMusicNAS(cfg config, dryRun bool) error {
	entries, err := buildCaseMap(cfg.Music)
	if err != nil {
		return err
	}
	nasMusic := filepath.Join(cfg.NAS, "Music")
	excludes := make([]string, 0, len(entries))
	for _, entry := range entries {
		excludes = append(excludes, "/"+entry.Source+"/**")
	}
	if err := rcloneSync(cfg.Music, filepath.Join(nasMusic, "mirror"), false, dryRun, excludes, ""); err != nil {
		return err
	}
	for _, entry := range entries {
		source := filepath.Join(cfg.Music, filepath.FromSlash(entry.Source))
		destination := filepath.Join(nasMusic, filepath.FromSlash(entry.Stored))
		if err := rcloneSync(source, destination, false, dryRun, nil, ""); err != nil {
			return err
		}
	}

	mapPath := filepath.Join(nasMusic, mapFileName)
	previous, err := readCaseMap(mapPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !dryRun {
		if err := removeStaleConflicts(nasMusic, previous.Entries, entries); err != nil {
			return err
		}
		return writeCaseMap(mapPath, entries)
	}
	for _, stale := range staleEntries(previous.Entries, entries) {
		fmt.Printf("[%s] dry-run: would remove %s\n", appName, filepath.Join(nasMusic, stale.Stored))
	}
	fmt.Printf("[%s] dry-run: would write %s\n", appName, mapPath)
	return nil
}

func buildCaseMap(musicRoot string) ([]caseMapEntry, error) {
	dirs, err := os.ReadDir(musicRoot)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", musicRoot, err)
	}
	var names []string
	for _, entry := range dirs {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	return caseMapFromNames(names), nil
}

func caseMapFromNames(names []string) []caseMapEntry {
	groups := map[string][]string{}
	for _, name := range names {
		groups[strings.ToLower(name)] = append(groups[strings.ToLower(name)], name)
	}
	var entries []caseMapEntry
	for _, names := range groups {
		if len(names) < 2 {
			continue
		}
		sort.Strings(names)
		for _, name := range names {
			source := filepath.ToSlash(name)
			// Keep existing conflict directories stable after removing the Music level.
			legacySource := filepath.ToSlash(filepath.Join("Music", name))
			entries = append(entries, caseMapEntry{Source: source, Stored: filepath.ToSlash(filepath.Join("conflicts", stableID(legacySource)))})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Source < entries[j].Source })
	return entries
}

func stableID(source string) string {
	digest := sha256.Sum256([]byte(source))
	return fmt.Sprintf("%x", digest[:8])
}

func readCaseMap(path string) (caseMap, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return caseMap{}, err
	}
	var result caseMap
	if err := json.Unmarshal(contents, &result); err != nil {
		return caseMap{}, fmt.Errorf("read %s: %w", path, err)
	}
	return result, nil
}

func writeCaseMap(path string, entries []caseMapEntry) error {
	contents, err := json.MarshalIndent(caseMap{Version: 1, Entries: entries}, "", "  ")
	if err != nil {
		return err
	}
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, append(contents, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

func removeStaleConflicts(nasMusic string, previous, current []caseMapEntry) error {
	for _, stale := range staleEntries(previous, current) {
		if err := run("rclone", "purge", "--progress", filepath.Join(nasMusic, filepath.FromSlash(stale.Stored))); err != nil {
			return err
		}
	}
	return nil
}

func staleEntries(previous, current []caseMapEntry) []caseMapEntry {
	active := map[string]bool{}
	for _, entry := range current {
		active[entry.Stored] = true
	}
	var stale []caseMapEntry
	for _, entry := range previous {
		if !active[entry.Stored] {
			stale = append(stale, entry)
		}
	}
	return stale
}

func run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func output(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	result, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return string(result), nil
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func fatal(message string) {
	fmt.Fprintln(os.Stderr, appName+": "+message)
	os.Exit(1)
}

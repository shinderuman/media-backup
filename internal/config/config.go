package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const appName = "media-backup"

type Settings struct {
	UnknownAlbum string `json:"unknown_album"`
	Music        string `json:"music"`
	Backup       string `json:"backup"`
	NAS          string `json:"nas"`
	S3Unknown    string `json:"s3_unknown_album"`
	S3Music      string `json:"s3_music"`
	StorageClass string `json:"storage_class"`
}

type Store struct {
	Path string
}

func DefaultPath(home string) string {
	return filepath.Join(home, "Library", "Application Support", appName, "config.toml")
}

func DataDirectory(home string) string {
	return filepath.Join(home, "Library", "Application Support", appName)
}

func LogDirectory(home string) string {
	return filepath.Join(home, "Library", "Logs", appName)
}

func (store Store) Load() (Settings, error) {
	contents, err := os.ReadFile(store.Path)
	if err != nil {
		return Settings{}, fmt.Errorf("read config %s: %w", store.Path, err)
	}
	settings, err := Parse(string(contents))
	if err != nil {
		return Settings{}, fmt.Errorf("parse config %s: %w", store.Path, err)
	}
	return settings, nil
}

func (store Store) Save(settings Settings) error {
	if err := settings.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(store.Path), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	contents := Format(settings)
	temporary := store.Path + ".tmp"
	if err := os.WriteFile(temporary, []byte(contents), 0o600); err != nil {
		return fmt.Errorf("write temporary config: %w", err)
	}
	if err := os.Rename(temporary, store.Path); err != nil {
		_ = os.Remove(temporary)
		return fmt.Errorf("replace config: %w", err)
	}
	return nil
}

func Parse(contents string) (Settings, error) {
	values := map[string]string{}
	section := ""
	for lineNumber, raw := range strings.Split(contents, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(line, "["), "]"))
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || section == "" {
			return Settings{}, fmt.Errorf("line %d: expected section and key = value", lineNumber+1)
		}
		parsed, err := strconv.Unquote(strings.TrimSpace(value))
		if err != nil {
			return Settings{}, fmt.Errorf("line %d: values must be quoted strings", lineNumber+1)
		}
		values[section+"."+strings.TrimSpace(key)] = parsed
	}

	settings := Settings{
		UnknownAlbum: values["sources.unknown_album"],
		Music:        values["sources.music"],
		Backup:       values["destinations.backup"],
		NAS:          values["destinations.nas"],
		S3Unknown:    values["s3.unknown_album"],
		S3Music:      values["s3.music"],
		StorageClass: values["s3.storage_class"],
	}
	if settings.StorageClass == "" {
		settings.StorageClass = "DEEP_ARCHIVE"
	}
	if err := settings.Validate(); err != nil {
		return Settings{}, err
	}
	return settings, nil
}

func Format(settings Settings) string {
	return fmt.Sprintf(`# Managed by Media Backup. rclone credentials stay in rclone's own configuration.
[sources]
unknown_album = %s
music = %s

[destinations]
backup = %s
nas = %s

[s3]
unknown_album = %s
music = %s
storage_class = %s
`,
		strconv.Quote(settings.UnknownAlbum),
		strconv.Quote(settings.Music),
		strconv.Quote(settings.Backup),
		strconv.Quote(settings.NAS),
		strconv.Quote(settings.S3Unknown),
		strconv.Quote(settings.S3Music),
		strconv.Quote(settings.StorageClass),
	)
}

func (settings Settings) Validate() error {
	fields := map[string]string{
		"sources.unknown_album": settings.UnknownAlbum,
		"sources.music":         settings.Music,
		"destinations.backup":   settings.Backup,
		"destinations.nas":      settings.NAS,
		"s3.unknown_album":      settings.S3Unknown,
		"s3.music":              settings.S3Music,
		"s3.storage_class":      settings.StorageClass,
	}
	var result error
	for name, value := range fields {
		if strings.TrimSpace(value) == "" {
			result = errors.Join(result, fmt.Errorf("%s is required", name))
		}
		if strings.ContainsAny(value, "\x00\r\n") {
			result = errors.Join(result, fmt.Errorf("%s contains an invalid character", name))
		}
	}
	return result
}

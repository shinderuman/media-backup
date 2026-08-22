package backup

import (
	"bytes"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

type Progress struct {
	Percent          float64 `json:"percent"`
	TransferredBytes int64   `json:"transferred_bytes"`
	TotalBytes       int64   `json:"total_bytes"`
	SpeedBytes       float64 `json:"speed_bytes_per_second"`
	ETASeconds       int64   `json:"eta_seconds"`
}

// rclone --stats-one-line emits lines like
// "2026/08/23 02:47:46 NOTICE:     8.109 MiB / 180 MiB, 5%, 4.109 MiB/s, ETA 41s (xfr#0/6)".
// Percent and ETA are "-" while the totals are still unknown.
var statsPattern = regexp.MustCompile(`(?i)([0-9.]+\s*[kmgtpe]?i?b)\s*/\s*([0-9.]+\s*[kmgtpe]?i?b),\s*(\d+%|-),\s*([0-9.]+\s*[kmgtpe]?i?b)/s,\s*ETA\s*((?:\d+(?:ms|[ywdhms]))+|-)`)

func ParseProgress(line string) (Progress, bool) {
	match := statsPattern.FindStringSubmatch(strings.ReplaceAll(line, "\r", ""))
	if match == nil {
		return Progress{}, false
	}
	if match[3] == "-" {
		return Progress{}, false
	}
	transferred, ok := parseBytes(match[1])
	if !ok {
		return Progress{}, false
	}
	total, ok := parseBytes(match[2])
	if !ok || total <= 0 {
		return Progress{}, false
	}
	percent, err := strconv.ParseFloat(strings.TrimSuffix(match[3], "%"), 64)
	if err != nil {
		return Progress{}, false
	}
	speed, ok := parseBytes(match[4])
	if !ok {
		return Progress{}, false
	}
	return Progress{Percent: percent, TransferredBytes: transferred, TotalBytes: total, SpeedBytes: float64(speed), ETASeconds: parseDurationSeconds(match[5])}, true
}

func ProgressWriter(destination io.Writer, update func(Progress)) io.Writer {
	return &progressWriter{destination: destination, update: update}
}

type progressWriter struct {
	destination io.Writer
	update      func(Progress)
	mu          sync.Mutex
	buffer      []byte
}

func (writer *progressWriter) Write(contents []byte) (int, error) {
	writer.mu.Lock()
	defer writer.mu.Unlock()
	written, err := writer.destination.Write(contents)
	writer.buffer = append(writer.buffer, contents...)
	for {
		index := bytes.IndexAny(writer.buffer, "\r\n")
		if index < 0 {
			break
		}
		line := string(writer.buffer[:index])
		writer.buffer = writer.buffer[index+1:]
		if progress, ok := ParseProgress(line); ok && writer.update != nil {
			writer.update(progress)
		}
	}
	return written, err
}

func parseBytes(value string) (int64, bool) {
	value = strings.TrimSpace(value)
	index := 0
	for index < len(value) && ((value[index] >= '0' && value[index] <= '9') || value[index] == '.') {
		index++
	}
	if index == 0 {
		return 0, false
	}
	number, err := strconv.ParseFloat(value[:index], 64)
	if err != nil {
		return 0, false
	}
	unit := strings.ToUpper(strings.TrimSpace(value[index:]))
	multipliers := map[string]float64{"B": 1, "KB": 1e3, "MB": 1e6, "GB": 1e9, "TB": 1e12, "KIB": 1 << 10, "MIB": 1 << 20, "GIB": 1 << 30, "TIB": 1 << 40, "PIB": 1 << 50, "EIB": 1 << 60}
	multiplier, ok := multipliers[unit]
	if !ok {
		return 0, false
	}
	return int64(number * multiplier), true
}

func parseDurationSeconds(value string) int64 {
	if value == "-" {
		return 0
	}
	var total int64
	for index := 0; index < len(value); {
		start := index
		for index < len(value) && value[index] >= '0' && value[index] <= '9' {
			index++
		}
		amount, err := strconv.ParseInt(value[start:index], 10, 64)
		if err != nil {
			return 0
		}
		unitStart := index
		for index < len(value) && (value[index] < '0' || value[index] > '9') {
			index++
		}
		seconds, ok := durationUnitSeconds(value[unitStart:index])
		if !ok {
			return 0
		}
		total += amount * seconds
	}
	return total
}

func durationUnitSeconds(unit string) (int64, bool) {
	units := map[string]int64{"ms": 0, "s": 1, "m": 60, "h": 3600, "d": 86400, "w": 7 * 86400, "y": 365 * 86400}
	seconds, ok := units[unit]
	return seconds, ok
}

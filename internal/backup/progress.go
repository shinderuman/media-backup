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

var statsPattern = regexp.MustCompile(`(?i)Transferred:\s*([0-9.]+\s*[kmgtpe]?i?B)\s*/\s*([0-9.]+\s*[kmgtpe]?i?B),\s*([0-9.]+)%,\s*([0-9.]+\s*[kmgtpe]?i?B)/s,\s*ETA\s*([^,\s]+)`)

func ParseProgress(line string) (Progress, bool) {
	match := statsPattern.FindStringSubmatch(strings.ReplaceAll(line, "\r", ""))
	if match == nil {
		return Progress{}, false
	}
	transferred, ok := parseBytes(match[1])
	if !ok {
		return Progress{}, false
	}
	total, ok := parseBytes(match[2])
	if !ok {
		return Progress{}, false
	}
	percent, err := strconv.ParseFloat(match[3], 64)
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
	multipliers := map[string]float64{"B": 1, "KB": 1e3, "MB": 1e6, "GB": 1e9, "TB": 1e12, "KIB": 1 << 10, "MIB": 1 << 20, "GIB": 1 << 30, "TIB": 1 << 40}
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
	number := ""
	for _, character := range value {
		if character >= '0' && character <= '9' {
			number += string(character)
			continue
		}
		amount, err := strconv.ParseInt(number, 10, 64)
		if err != nil {
			return 0
		}
		switch character {
		case 'h':
			total += amount * 3600
		case 'm':
			total += amount * 60
		case 's':
			total += amount
		default:
			return 0
		}
		number = ""
	}
	return total
}

package backup

import (
	"bytes"
	"io"
	"testing"
)

func TestParseProgress(t *testing.T) {
	cases := []struct {
		line string
		want Progress
	}{
		{
			line: "2026/08/23 02:45:43 NOTICE:    10.027 MiB / 60 MiB, 17%, 0 B/s, ETA -",
			want: Progress{Percent: 17, TransferredBytes: 10514071, TotalBytes: 62914560},
		},
		{
			line: "2026/08/23 02:47:45 NOTICE:     4.109 MiB / 180 MiB, 2%, 0 B/s, ETA - (xfr#0/6)",
			want: Progress{Percent: 2, TransferredBytes: 4308598, TotalBytes: 188743680},
		},
		{
			line: "2026/08/23 02:45:44 NOTICE:    20.027 MiB / 60 MiB, 33%, 10.027 MiB/s, ETA 3s",
			want: Progress{Percent: 33, TransferredBytes: 20999831, TotalBytes: 62914560, SpeedBytes: 10514071, ETASeconds: 3},
		},
		{
			line: "2026/08/23 02:47:46 NOTICE:     8.109 MiB / 180 MiB, 5%, 4.109 MiB/s, ETA 41s (xfr#0/6)",
			want: Progress{Percent: 5, TransferredBytes: 8502902, TotalBytes: 188743680, SpeedBytes: 4308598, ETASeconds: 41},
		},
		{
			line: "2026/08/23 02:45:48 NOTICE:        60 MiB / 60 MiB, 100%, 10.005 MiB/s, ETA 0s",
			want: Progress{Percent: 100, TransferredBytes: 62914560, TotalBytes: 62914560, SpeedBytes: 10491002, ETASeconds: 0},
		},
		{
			line: "2026/08/23 02:45:45 NOTICE:   512 KiB / 2 GiB, 25%, 1.5 MiB/s, ETA 1m30s",
			want: Progress{Percent: 25, TransferredBytes: 524288, TotalBytes: 2147483648, SpeedBytes: 1572864, ETASeconds: 90},
		},
	}
	for _, testCase := range cases {
		progress, ok := ParseProgress(testCase.line)
		if !ok {
			t.Fatalf("ParseProgress(%q) ok = false", testCase.line)
		}
		if progress != testCase.want {
			t.Fatalf("ParseProgress(%q) = %#v, want %#v", testCase.line, progress, testCase.want)
		}
	}
}

func TestParseProgressRejectsLinesWithoutReportableProgress(t *testing.T) {
	lines := []string{
		"ordinary log line",
		"2026/08/23 02:45:11 INFO  : small.txt: Copied (server-side copy)",
		"2026/08/23 02:45:11 INFO  : Starting bandwidth limiter at 10Mi Byte/s",
		"2026/08/23 02:45:11 NOTICE:            0 B / 0 B, -, 0 B/s, ETA -",
		"2026/08/23 02:45:11 NOTICE:        1.5 MiB / 0 B, -, 0 B/s, ETA -",
	}
	for _, line := range lines {
		if _, ok := ParseProgress(line); ok {
			t.Fatalf("ParseProgress(%q) parsed as progress", line)
		}
	}
}

func TestProgressWriterReportsIntermediateStats(t *testing.T) {
	log := &bytes.Buffer{}
	var updates []Progress
	writer := ProgressWriter(log, func(progress Progress) {
		updates = append(updates, progress)
	})
	for _, line := range []string{
		"2026/08/23 02:45:42 INFO  : Starting bandwidth limiter at 10Mi Byte/s\n",
		"2026/08/23 02:45:42 INFO  : small.txt: Copied (new)\n",
		"2026/08/23 02:45:43 NOTICE:    10.027 MiB / 60 MiB, 17%, 0 B/s, ETA -\n",
		"2026/08/23 02:45:44 NOTICE:    20.027 MiB / 60 MiB, 33%, 10.027 MiB/s, ETA 3s\n",
		"2026/08/23 02:45:48 NOTICE:        60 MiB / 60 MiB, 100%, 10.005 MiB/s, ETA 0s\n",
	} {
		if _, err := io.WriteString(writer, line); err != nil {
			t.Fatal(err)
		}
	}
	if len(updates) != 3 || updates[0].Percent != 17 || updates[1].Percent != 33 || updates[2].Percent != 100 {
		t.Fatalf("updates = %#v", updates)
	}
	if log.Len() == 0 {
		t.Fatal("log passthrough empty")
	}
}

func TestParseDurationSeconds(t *testing.T) {
	cases := map[string]int64{
		"1h2m3s":   3723,
		"41s":      41,
		"1m30s":    90,
		"3d23h47m": 3*86400 + 23*3600 + 47*60,
		"2w3d":     2*7*86400 + 3*86400,
		"500ms":    0,
		"-":        0,
	}
	for value, want := range cases {
		if got := parseDurationSeconds(value); got != want {
			t.Fatalf("parseDurationSeconds(%q) = %d, want %d", value, got, want)
		}
	}
}

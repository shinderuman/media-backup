package backup

import (
	"bytes"
	"io"
	"testing"
	"time"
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
	}, time.Now)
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
	if updates[1].SpeedBytes != 10514071 || updates[1].ETASeconds != 3 {
		t.Fatalf("rclone-provided metrics forwarded = %#v", updates[1])
	}
	if log.Len() == 0 {
		t.Fatal("log passthrough empty")
	}
}

func TestProgressWriterDerivesSpeedAndETAForClonefileStats(t *testing.T) {
	base := time.Unix(0, 0)
	current := base
	clock := func() time.Time { return current }
	log := &bytes.Buffer{}
	var updates []Progress
	writer := ProgressWriter(log, func(progress Progress) {
		updates = append(updates, progress)
	}, clock)
	samples := []struct {
		at   time.Duration
		line string
	}{
		{0, "2026/08/23 02:45:43 NOTICE:    10 MiB / 60 MiB, 16%, 0 B/s, ETA -\n"},
		{2 * time.Second, "2026/08/23 02:45:45 NOTICE:    30 MiB / 60 MiB, 50%, 0 B/s, ETA -\n"},
		{3 * time.Second, "2026/08/23 02:45:46 NOTICE:    30 MiB / 60 MiB, 50%, 0 B/s, ETA -\n"},
		{9 * time.Second, "2026/08/23 02:45:52 NOTICE:    30 MiB / 60 MiB, 50%, 0 B/s, ETA -\n"},
		{10 * time.Second, "2026/08/23 02:45:53 NOTICE:    50 MiB / 60 MiB, 83%, 0 B/s, ETA -\n"},
	}
	for _, sample := range samples {
		current = base.Add(sample.at)
		if _, err := io.WriteString(writer, sample.line); err != nil {
			t.Fatal(err)
		}
	}
	want := []Progress{
		{Percent: 16, TransferredBytes: 10485760, TotalBytes: 62914560},
		{Percent: 50, TransferredBytes: 31457280, TotalBytes: 62914560, SpeedBytes: 10485760, ETASeconds: 3},
		{Percent: 50, TransferredBytes: 31457280, TotalBytes: 62914560, SpeedBytes: 10485760, ETASeconds: 3},
		{Percent: 50, TransferredBytes: 31457280, TotalBytes: 62914560, SpeedBytes: 10485760, ETASeconds: 3},
		{Percent: 83, TransferredBytes: 52428800, TotalBytes: 62914560, SpeedBytes: 4194304, ETASeconds: 2},
	}
	if len(updates) != len(want) {
		t.Fatalf("updates = %#v", updates)
	}
	for index := range want {
		if updates[index] != want[index] {
			t.Fatalf("updates[%d] = %#v, want %#v", index, updates[index], want[index])
		}
	}
}

func TestProgressWriterKeepsRcloneSpeedOverDerivedValues(t *testing.T) {
	base := time.Unix(0, 0)
	current := base
	clock := func() time.Time { return current }
	var updates []Progress
	writer := ProgressWriter(io.Discard, func(progress Progress) {
		updates = append(updates, progress)
	}, clock)
	samples := []struct {
		at   time.Duration
		line string
	}{
		{0, "2026/08/23 02:45:43 NOTICE:    10 MiB / 60 MiB, 16%, 0 B/s, ETA -\n"},
		{2 * time.Second, "2026/08/23 02:45:45 NOTICE:    30 MiB / 60 MiB, 50%, 8 MiB/s, ETA 3s\n"},
		{3 * time.Second, "2026/08/23 02:45:46 NOTICE:    32 MiB / 60 MiB, 53%, 8 MiB/s, ETA 3s\n"},
		{4 * time.Second, "2026/08/23 02:45:47 NOTICE:    33 MiB / 60 MiB, 55%, 0 B/s, ETA -\n"},
	}
	for _, sample := range samples {
		current = base.Add(sample.at)
		if _, err := io.WriteString(writer, sample.line); err != nil {
			t.Fatal(err)
		}
	}
	want := []float64{0, 8388608, 8388608, 1048576}
	wantETA := []int64{0, 3, 3, 27}
	if len(updates) != len(want) {
		t.Fatalf("updates = %#v", updates)
	}
	for index := range want {
		if updates[index].SpeedBytes != want[index] || updates[index].ETASeconds != wantETA[index] {
			t.Fatalf("updates[%d] = %#v, want speed %d eta %d", index, updates[index], int64(want[index]), wantETA[index])
		}
	}
}

func TestProgressWriterSustainsSpeedThroughLargeFileQuietGaps(t *testing.T) {
	base := time.Unix(0, 0)
	current := base
	clock := func() time.Time { return current }
	var updates []Progress
	writer := ProgressWriter(io.Discard, func(progress Progress) {
		updates = append(updates, progress)
	}, clock)
	samples := []struct {
		at   time.Duration
		line string
	}{
		{0, "2026/08/23 02:45:43 NOTICE:        0 B / 1 GiB, 0%, 0 B/s, ETA -\n"},
		{2 * time.Second, "2026/08/23 02:45:45 NOTICE:      256 MiB / 1 GiB, 25%, 0 B/s, ETA -\n"},
		{9 * time.Second, "2026/08/23 02:45:52 NOTICE:      256 MiB / 1 GiB, 25%, 0 B/s, ETA -\n"},
		{45 * time.Second, "2026/08/23 02:46:28 NOTICE:      256 MiB / 1 GiB, 25%, 0 B/s, ETA -\n"},
		{206 * time.Second, "2026/08/23 02:49:09 NOTICE:      256 MiB / 1 GiB, 25%, 0 B/s, ETA -\n"},
		{207 * time.Second, "2026/08/23 02:49:10 NOTICE:      512 MiB / 1 GiB, 50%, 0 B/s, ETA -\n"},
	}
	for _, sample := range samples {
		current = base.Add(sample.at)
		if _, err := io.WriteString(writer, sample.line); err != nil {
			t.Fatal(err)
		}
	}
	want := []Progress{
		{Percent: 0, TransferredBytes: 0, TotalBytes: 1073741824},
		{Percent: 25, TransferredBytes: 268435456, TotalBytes: 1073741824, SpeedBytes: 134217728, ETASeconds: 6},
		{Percent: 25, TransferredBytes: 268435456, TotalBytes: 1073741824, SpeedBytes: 134217728, ETASeconds: 6},
		{Percent: 25, TransferredBytes: 268435456, TotalBytes: 1073741824, SpeedBytes: 134217728, ETASeconds: 6},
		{Percent: 25, TransferredBytes: 268435456, TotalBytes: 1073741824, SpeedBytes: 134217728, ETASeconds: 6},
		{Percent: 50, TransferredBytes: 536870912, TotalBytes: 1073741824, SpeedBytes: float64(512<<20) / 207, ETASeconds: 207},
	}
	if len(updates) != len(want) {
		t.Fatalf("updates = %#v", updates)
	}
	for index := range want {
		if updates[index] != want[index] {
			t.Fatalf("updates[%d] = %#v, want %#v", index, updates[index], want[index])
		}
	}
}

func TestProgressWriterDampensSingleEventSpeedSwings(t *testing.T) {
	base := time.Unix(0, 0)
	current := base
	clock := func() time.Time { return current }
	var updates []Progress
	writer := ProgressWriter(io.Discard, func(progress Progress) {
		updates = append(updates, progress)
	}, clock)
	samples := []struct {
		at   time.Duration
		line string
	}{
		{0, "2026/08/23 02:45:43 NOTICE:        0 B / 1 GiB, 0%, 0 B/s, ETA -\n"},
		{2 * time.Second, "2026/08/23 02:45:45 NOTICE:      200 MiB / 1 GiB, 19%, 0 B/s, ETA -\n"},
		{42 * time.Second, "2026/08/23 02:46:25 NOTICE:      400 MiB / 1 GiB, 39%, 0 B/s, ETA -\n"},
		{44 * time.Second, "2026/08/23 02:46:27 NOTICE:      600 MiB / 1 GiB, 58%, 0 B/s, ETA -\n"},
	}
	for _, sample := range samples {
		current = base.Add(sample.at)
		if _, err := io.WriteString(writer, sample.line); err != nil {
			t.Fatal(err)
		}
	}
	want := []Progress{
		{Percent: 0, TransferredBytes: 0, TotalBytes: 1073741824},
		{Percent: 19, TransferredBytes: 209715200, TotalBytes: 1073741824, SpeedBytes: 104857600, ETASeconds: 8},
		{Percent: 39, TransferredBytes: 419430400, TotalBytes: 1073741824, SpeedBytes: float64(400<<20) / 42, ETASeconds: 65},
		{Percent: 58, TransferredBytes: 629145600, TotalBytes: 1073741824, SpeedBytes: float64(600<<20) / 44, ETASeconds: 31},
	}
	if len(updates) != len(want) {
		t.Fatalf("updates = %#v", updates)
	}
	for index := range want {
		if updates[index] != want[index] {
			t.Fatalf("updates[%d] = %#v, want %#v", index, updates[index], want[index])
		}
	}
	if updates[2].SpeedBytes == 5*1048576 || updates[3].SpeedBytes == 100*1048576 {
		t.Fatalf("display followed a single event speed: %#v", updates)
	}
}

func TestProgressWriterHoldsDerivedMetricsAcrossTotalRevisions(t *testing.T) {
	base := time.Unix(0, 0)
	current := base
	clock := func() time.Time { return current }
	var updates []Progress
	writer := ProgressWriter(io.Discard, func(progress Progress) {
		updates = append(updates, progress)
	}, clock)
	samples := []struct {
		at   time.Duration
		line string
	}{
		{0, "2026/08/23 02:45:43 NOTICE:        0 B / 100 MiB, 0%, 0 B/s, ETA -\n"},
		{10 * time.Second, "2026/08/23 02:45:53 NOTICE:       50 MiB / 100 MiB, 50%, 0 B/s, ETA -\n"},
		{11 * time.Second, "2026/08/23 02:45:54 NOTICE:       50 MiB / 110 MiB, 45%, 0 B/s, ETA -\n"},
		{12 * time.Second, "2026/08/23 02:45:55 NOTICE:       50 MiB / 120 MiB, 41%, 0 B/s, ETA -\n"},
		{20 * time.Second, "2026/08/23 02:46:03 NOTICE:       60 MiB / 120 MiB, 50%, 0 B/s, ETA -\n"},
	}
	for _, sample := range samples {
		current = base.Add(sample.at)
		if _, err := io.WriteString(writer, sample.line); err != nil {
			t.Fatal(err)
		}
	}
	want := []Progress{
		{Percent: 0, TransferredBytes: 0, TotalBytes: 104857600},
		{Percent: 50, TransferredBytes: 52428800, TotalBytes: 104857600, SpeedBytes: 5242880, ETASeconds: 10},
		{Percent: 45, TransferredBytes: 52428800, TotalBytes: 115343360, SpeedBytes: 5242880, ETASeconds: 10},
		{Percent: 41, TransferredBytes: 52428800, TotalBytes: 125829120, SpeedBytes: 5242880, ETASeconds: 10},
		{Percent: 50, TransferredBytes: 62914560, TotalBytes: 125829120, SpeedBytes: 3145728, ETASeconds: 20},
	}
	if len(updates) != len(want) {
		t.Fatalf("updates = %#v", updates)
	}
	for index := range want {
		if updates[index] != want[index] {
			t.Fatalf("updates[%d] = %#v, want %#v", index, updates[index], want[index])
		}
	}
}

func TestProgressWriterHandlesNonMonotonicClockAndZeroElapsed(t *testing.T) {
	base := time.Unix(1000, 0)
	current := base
	clock := func() time.Time { return current }
	var updates []Progress
	writer := ProgressWriter(io.Discard, func(progress Progress) {
		updates = append(updates, progress)
	}, clock)
	samples := []struct {
		at   time.Duration
		line string
	}{
		{0, "2026/08/23 02:45:43 NOTICE:        0 B / 100 MiB, 0%, 0 B/s, ETA -\n"},
		{0, "2026/08/23 02:45:43 NOTICE:       10 MiB / 100 MiB, 10%, 0 B/s, ETA -\n"},
		{10 * time.Second, "2026/08/23 02:45:53 NOTICE:       50 MiB / 100 MiB, 50%, 0 B/s, ETA -\n"},
		{-5 * time.Second, "2026/08/23 02:45:48 NOTICE:       60 MiB / 100 MiB, 60%, 0 B/s, ETA -\n"},
	}
	for _, sample := range samples {
		current = base.Add(sample.at)
		if _, err := io.WriteString(writer, sample.line); err != nil {
			t.Fatal(err)
		}
	}
	want := []Progress{
		{Percent: 0, TransferredBytes: 0, TotalBytes: 104857600},
		{Percent: 10, TransferredBytes: 10485760, TotalBytes: 104857600},
		{Percent: 50, TransferredBytes: 52428800, TotalBytes: 104857600, SpeedBytes: 5242880, ETASeconds: 10},
		{Percent: 60, TransferredBytes: 62914560, TotalBytes: 104857600, SpeedBytes: 5242880, ETASeconds: 10},
	}
	if len(updates) != len(want) {
		t.Fatalf("updates = %#v", updates)
	}
	for index := range want {
		if updates[index] != want[index] {
			t.Fatalf("updates[%d] = %#v, want %#v", index, updates[index], want[index])
		}
	}
}

func TestProgressWriterHandlesCounterResetAndCompletion(t *testing.T) {
	base := time.Unix(0, 0)
	current := base
	clock := func() time.Time { return current }
	var updates []Progress
	writer := ProgressWriter(io.Discard, func(progress Progress) {
		updates = append(updates, progress)
	}, clock)
	samples := []struct {
		at   time.Duration
		line string
	}{
		{0, "2026/08/23 02:45:43 NOTICE:    30 MiB / 60 MiB, 50%, 0 B/s, ETA -\n"},
		{2 * time.Second, "2026/08/23 02:45:45 NOTICE:    50 MiB / 60 MiB, 83%, 0 B/s, ETA -\n"},
		{3 * time.Second, "2026/08/23 02:45:46 NOTICE:     5 MiB / 40 MiB, 12%, 0 B/s, ETA -\n"},
		{5 * time.Second, "2026/08/23 02:45:48 NOTICE:    15 MiB / 40 MiB, 37%, 0 B/s, ETA -\n"},
		{6 * time.Second, "2026/08/23 02:45:49 NOTICE:    40 MiB / 40 MiB, 100%, 0 B/s, ETA -\n"},
		{8 * time.Second, "2026/08/23 02:45:51 NOTICE:   100 MiB / 500 MiB, 20%, 0 B/s, ETA -\n"},
	}
	for _, sample := range samples {
		current = base.Add(sample.at)
		if _, err := io.WriteString(writer, sample.line); err != nil {
			t.Fatal(err)
		}
	}
	want := []Progress{
		{Percent: 50, TransferredBytes: 31457280, TotalBytes: 62914560},
		{Percent: 83, TransferredBytes: 52428800, TotalBytes: 62914560, SpeedBytes: 10485760, ETASeconds: 1},
		{Percent: 12, TransferredBytes: 5242880, TotalBytes: 41943040},
		{Percent: 37, TransferredBytes: 15728640, TotalBytes: 41943040, SpeedBytes: 5242880, ETASeconds: 5},
		{Percent: 100, TransferredBytes: 41943040, TotalBytes: 41943040},
		{Percent: 20, TransferredBytes: 104857600, TotalBytes: 524288000, SpeedBytes: 31457280, ETASeconds: 13},
	}
	if len(updates) != len(want) {
		t.Fatalf("updates = %#v", updates)
	}
	for index := range want {
		if updates[index] != want[index] {
			t.Fatalf("updates[%d] = %#v, want %#v", index, updates[index], want[index])
		}
	}
}

func TestEtaSecondsRequiresKnownRemainingBytes(t *testing.T) {
	cases := []struct {
		progress Progress
		speed    float64
		want     int64
	}{
		{Progress{TransferredBytes: 10, TotalBytes: 0}, 100, 0},
		{Progress{TransferredBytes: 100, TotalBytes: 100}, 100, 0},
		{Progress{TransferredBytes: 10, TotalBytes: 110}, 0, 0},
		{Progress{TransferredBytes: 10, TotalBytes: 110}, 10, 10},
	}
	for _, testCase := range cases {
		if got := etaSeconds(testCase.progress, testCase.speed); got != testCase.want {
			t.Fatalf("etaSeconds(%#v, %v) = %d, want %d", testCase.progress, testCase.speed, got, testCase.want)
		}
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

package backup

import "testing"

func TestParseProgress(t *testing.T) {
	progress, ok := ParseProgress("Transferred: 1.250 MiB / 5 MiB, 25%, 512 KiB/s, ETA 7s")
	if !ok {
		t.Fatal("ParseProgress() ok = false")
	}
	if progress.Percent != 25 || progress.TransferredBytes != 1310720 || progress.TotalBytes != 5242880 || progress.SpeedBytes != 524288 || progress.ETASeconds != 7 {
		t.Fatalf("progress = %#v", progress)
	}
	if _, ok := ParseProgress("ordinary log line"); ok {
		t.Fatal("ordinary line parsed as progress")
	}
}

func TestParseDurationSeconds(t *testing.T) {
	if got := parseDurationSeconds("1h2m3s"); got != 3723 {
		t.Fatalf("duration = %d", got)
	}
}

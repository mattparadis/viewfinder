package format

import (
	"testing"
	"time"
)

func TestSize(t *testing.T) {
	cases := map[int64]string{0: "0 B", 999: "999 B", 1000: "1.0 kB", 1_400_000_000: "1.4 GB", 250_000_000: "250 MB"}
	for n, want := range cases {
		if got := Size(n); got != want {
			t.Errorf("Size(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestParseSize(t *testing.T) {
	cases := map[string]int64{"1GiB": 1 << 30, "1G": 1 << 30, "500MB": 500_000_000, "1024": 1024, "1.5 KiB": 1536}
	for s, want := range cases {
		got, err := ParseSize(s)
		if err != nil || got != want {
			t.Errorf("ParseSize(%q) = %d, %v; want %d", s, got, err, want)
		}
	}
	for _, s := range []string{"", "GB", "1XB", "-1"} {
		if _, err := ParseSize(s); err == nil {
			t.Errorf("ParseSize(%q) accepted", s)
		}
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	cases := map[time.Duration]string{10 * time.Second: "ora", 5 * time.Minute: "5 min fa", 3 * time.Hour: "3 h fa", 30 * time.Hour: "ieri", 4 * 24 * time.Hour: "4 g fa"}
	for d, want := range cases {
		if got := Ago(now.Add(-d), now); got != want {
			t.Errorf("Ago(-%v) = %q, want %q", d, got, want)
		}
	}
}

func TestSizeIEC(t *testing.T) {
	cases := map[int64]string{1 << 30: "1 GiB", 100 << 20: "100 MiB", 1536: "1.5 KiB", 10: "10 B"}
	for n, want := range cases {
		if got := SizeIEC(n); got != want {
			t.Errorf("SizeIEC(%d) = %q, want %q", n, got, want)
		}
	}
}

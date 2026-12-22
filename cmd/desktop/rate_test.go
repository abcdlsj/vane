package main

import (
	"strings"
	"testing"
)

func TestFmtCompactRateStaysWithinSlot(t *testing.T) {
	cases := map[int64]string{
		-5:            "0B",
		0:             "0B",
		999:           "999B",
		1000:          "1.0K",
		1023:          "1.0K",
		102_348:       "99.9K",
		102_349:       "100K",
		1_023_487:     "999K",
		1_023_488:     "1.0M",
		6_081_740:     "5.8M",
		1_073_741_824: "1.0G",
		1 << 50:       "999G",
	}
	for in, want := range cases {
		if got := fmtCompactRate(in); got != want {
			t.Errorf("fmtCompactRate(%d) = %q, want %q", in, got, want)
		}
	}
	for bps := int64(0); bps < 1<<34; bps = bps*3/2 + 1 {
		got := fmtCompactRate(bps)
		num := strings.TrimRight(got, "BKMG")
		digits := strings.ReplaceAll(num, ".", "")
		if len(digits) > 3 {
			t.Fatalf("fmtCompactRate(%d) = %q exceeds 3 significant digits", bps, got)
		}
	}
}

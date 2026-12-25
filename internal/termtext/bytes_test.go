package termtext

import "testing"

func TestRateAndSizeUseDifferentLabelsAtTheSameBoundaries(t *testing.T) {
	for _, tc := range []struct {
		n          int64
		rate, size string
	}{
		{-1, "--", "--"},
		{0, "0 B/s", "0 B"},
		{1023, "1023 B/s", "1023 B"},
		{1024, "1.0 KB/s", "1.0 KiB"},
		{1536, "1.5 KB/s", "1.5 KiB"},
		{1 << 20, "1.0 MB/s", "1.0 MiB"},
		{1 << 30, "1.0 GB/s", "1.0 GiB"},
		{1 << 60, "1.0 EB/s", "1.0 EiB"},
	} {
		if rate, size := Rate(tc.n), Bytes(tc.n); rate != tc.rate || size != tc.size {
			t.Errorf("%d: got %q and %q, want %q and %q", tc.n, rate, size, tc.rate, tc.size)
		}
	}
}

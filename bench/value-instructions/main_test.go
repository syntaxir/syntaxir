package main

import (
	"math"
	"testing"
)

func TestCountPatterns(t *testing.T) {
	tests := []struct {
		goos, stderr string
		want         string
	}{
		{"darwin", "        0.12 real         0.10 user         0.01 sys\n" +
			"            12345678  maximum resident set size\n" +
			"           987654321  instructions retired\n" +
			"           123456789  cycles elapsed\n", "987654321"},
		{"linux", "# started on Mon\n\n4242424242,,instructions:u,1000000,100.00,,\n", "4242424242"},
		{"linux", "<not supported>,,instructions:u,0,100.00,,\n", ""},
		{"darwin", "        0.12 real\n", ""},
	}
	for _, tt := range tests {
		m := countPatterns[tt.goos].FindStringSubmatch(tt.stderr)
		got := ""
		if m != nil {
			got = m[1]
		}
		if got != tt.want {
			t.Errorf("%s: count %q in %q, want %q", tt.goos, got, tt.stderr, tt.want)
		}
	}
}

func TestPerValue(t *testing.T) {
	r := Row{Typed: 3000, Rec: 1000, Values: 4}
	if got := r.PerValue(); got != 500 {
		t.Errorf("PerValue = %v, want 500", got)
	}
	if got := (Row{Typed: 1}).PerValue(); !math.IsNaN(got) {
		t.Errorf("PerValue without values = %v, want NaN", got)
	}
}

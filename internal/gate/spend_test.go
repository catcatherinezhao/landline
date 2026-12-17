package gate

import (
	"math"
	"testing"
)

func TestDecisionsAPIPrices(t *testing.T) {
	// 4,000,000 chars = 1,000,000 tokens; output tokens are free for Decisions APIs.
	cases := []struct {
		model string
		want  float64
	}{
		{"jev-1.14.0", 0.042},
		{"gemini-decision-1", 0.10},
		{"gpt-6-luna", 0.10},
	}
	for _, tc := range cases {
		got := Estimate("decisions", tc.model, 4_000_000, 400_000)
		if math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("Estimate(%q) = %v, want %v", tc.model, got, tc.want)
		}
	}
}

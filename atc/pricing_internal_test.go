package atc

import "testing"

// TestEstimateCost exercises the unexported cost estimator directly. It lives
// in an internal test file so it can call estimateCost without importing the
// store package (which would create an import cycle).
func TestEstimateCost(t *testing.T) {
	tests := []struct {
		name  string
		model string
		in    int
		out   int
		want  float64
	}{
		{"input only", "anthropic/claude-3-5-sonnet", 1000, 0, 1000 * 3e-6},
		{"output only", "openai/gpt-4o", 0, 1000, 1000 * 10e-6},
		{"both", "anthropic/claude-3-5-sonnet", 1000, 2000, 1000*3e-6 + 2000*15e-6},
		{"unknown is zero", "nope/nope", 5000, 5000, 0},
		{"zero tokens", "openai/gpt-4o", 0, 0, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := estimateCost(tc.model, tc.in, tc.out); got != tc.want {
				t.Errorf("estimateCost(%q,%d,%d) = %v, want %v", tc.model, tc.in, tc.out, got, tc.want)
			}
		})
	}
	// case-insensitive + whitespace-tolerant.
	if estimateCost("  ANTHROPIC/Claude-3-5-Sonnet ", 1000, 0) != estimateCost("anthropic/claude-3-5-sonnet", 1000, 0) {
		t.Error("estimateCost should be case-insensitive and whitespace-tolerant")
	}
}

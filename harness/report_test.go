// SPDX-License-Identifier: GPL-2.0
package main

import (
	"math"
	"testing"
)

func TestWilson(t *testing.T) {
	for _, tt := range []struct {
		hits, total        int
		lower, upper, rule float64
	}{
		{0, 100, 0, 0.03699350, 0.03},
		{5, 10, 0.23659309, 0.76340691, 0},
		{10, 10, 0.72246720, 1, 0},
	} {
		got := wilson(tt.hits, tt.total)
		if math.Abs(got.Lower-tt.lower) > 1e-8 || math.Abs(got.Upper-tt.upper) > 1e-8 {
			t.Errorf("%d/%d Wilson interval = [%g, %g], want [%g, %g]", tt.hits, tt.total,
				got.Lower, got.Upper, tt.lower, tt.upper)
		}
		if tt.rule != 0 && (got.RuleOfThree == nil || *got.RuleOfThree != tt.rule) ||
			tt.rule == 0 && got.RuleOfThree != nil {
			t.Errorf("unexpected rule-of-three bound for %d/%d: %+v", tt.hits, tt.total, got)
		}
	}
	if got := wilson(0, 0); got != nil {
		t.Errorf("empty sample has interval %+v", got)
	}
}

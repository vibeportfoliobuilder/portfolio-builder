package divscore

// ladders_test.go - the points each figure earns, at every step of its ladder and just past it, for a
// company and for a REIT.

import (
	"fmt"
	"math"
	"testing"
)

func TestEveryStepOfEveryLadder(t *testing.T) {
	const up, down = 1, -1
	for _, tc := range []struct {
		pillar string
		reit   bool
		worth  float64
		better int
		set    func(*Input, *float64)
		steps  [][2]float64 // figure, points
	}{
		{PillarPayout, false, 15, down, func(in *Input, v *float64) { in.PayoutEarnings = v }, [][2]float64{{40, 15}, {55, 12}, {70, 8}, {85, 4}, {100, 1}}},
		{PillarPayout, false, 15, down, func(in *Input, v *float64) { in.PayoutFCF = v }, [][2]float64{{40, 15}, {55, 12}, {70, 8}, {85, 4}, {100, 1}}},
		{PillarPayout, true, 15, down, func(in *Input, v *float64) { in.PayoutAFFO = v }, [][2]float64{{70, 15}, {80, 12}, {90, 8}, {100, 4}, {110, 1}}},
		{PillarPayout, true, 15, down, func(in *Input, v *float64) { in.PayoutFFO = v }, [][2]float64{{70, 15}, {80, 12}, {90, 8}, {100, 4}, {110, 1}}},
		{PillarBalance, false, 10, down, func(in *Input, v *float64) { in.NetDebtToEBITDA = v }, [][2]float64{{1, 10}, {2, 8}, {3, 6}, {4, 3}, {5, 1}}},
		{PillarBalance, true, 10, down, func(in *Input, v *float64) { in.NetDebtToEBITDA = v }, [][2]float64{{4, 10}, {5, 8}, {6, 6}, {7, 3}, {8, 1}}},
		{PillarBalance, false, 8, up, func(in *Input, v *float64) { in.InterestCover = v }, [][2]float64{{12, 8}, {8, 6}, {5, 4}, {3, 2}, {1.5, 1}}},
		{PillarBalance, false, 7, down, func(in *Input, v *float64) { in.DebtToEquity = v }, [][2]float64{{0.5, 7}, {1, 5}, {1.5, 4}, {2.5, 2}, {4, 1}}},
		{PillarCash, false, 8, up, func(in *Input, v *float64) { in.FCFCover = v }, [][2]float64{{3, 8}, {2, 6}, {1.5, 4}, {1.2, 2}, {1, 1}}},
		{PillarCash, true, 8, up, func(in *Input, v *float64) { in.FFOCover = v }, [][2]float64{{3, 8}, {2, 6}, {1.5, 4}, {1.2, 2}, {1, 1}}},
		{PillarCash, false, 7, up, func(in *Input, v *float64) { in.FCFMargin = v }, [][2]float64{{15, 7}, {10, 5}, {5, 3}, {0.01, 1}}},
		{PillarCash, true, 7, up, func(in *Input, v *float64) { in.FFOMargin = v }, [][2]float64{{40, 7}, {30, 5}, {20, 3}, {0.01, 1}}},
		{PillarRecord, false, 8, up, func(in *Input, v *float64) { in.IncreaseYears = v }, [][2]float64{{25, 8}, {10, 6}, {5, 4}, {1, 2}}},
		{PillarRecord, false, 7, up, func(in *Input, v *float64) { in.PaymentYears = v }, [][2]float64{{25, 7}, {15, 5}, {10, 4}, {5, 2}, {1, 1}}},
		{PillarQuality, false, 5, up, func(in *Input, v *float64) { in.ROIC = v }, [][2]float64{{15, 5}, {10, 4}, {7, 3}, {4, 2}, {0.01, 1}}},
		{PillarQuality, true, 5, up, func(in *Input, v *float64) { in.ROIC = v }, [][2]float64{{8, 5}, {6, 4}, {4, 3}, {2, 2}, {0.01, 1}}},
		{PillarQuality, false, 5, up, func(in *Input, v *float64) { in.OpMargin = v }, [][2]float64{{25, 5}, {15, 4}, {8, 3}, {3, 2}, {0.01, 1}}},
		{PillarRecession, false, 3, down, func(in *Input, v *float64) { in.Beta = v }, [][2]float64{{0.7, 3}, {0.9, 2}, {1.15, 1}}},
		{PillarRecession, false, 2, down, func(in *Input, v *float64) { in.ImpliedB = v }, [][2]float64{{1, 2}, {1.3, 1}}},
	} {
		at := func(v float64) string {
			in := Input{REIT: tc.reit}
			tc.set(&in, &v)
			for _, p := range Compute(in).Pillars {
				if p.Name == tc.pillar {
					return fmt.Sprintf("%g of %g", p.Earned, p.Available)
				}
			}
			return "no pillar"
		}
		for i, s := range tc.steps {
			next := 0.0
			if i+1 < len(tc.steps) {
				next = tc.steps[i+1][1]
			}
			past := s[0] * (1 - float64(tc.better)*0.001)
			if a, b := at(s[0]), at(past); a != fmt.Sprintf("%g of %g", s[1], tc.worth) || b != fmt.Sprintf("%g of %g", next, tc.worth) {
				t.Errorf("%s (reit %v): %v earns %s, %v earns %s; want %v, then %v of %v", tc.pillar, tc.reit, s[0], a, past, b, s[1], next, tc.worth)
			}
		}
		for _, v := range []float64{math.NaN(), math.Inf(1)} {
			if at(v) != "0 of 0" {
				t.Errorf("%s: %v was scored", tc.pillar, v)
			}
		}
	}
}

// The smallest base a score may stand on, and what the caps read.
func TestTheEdgesOfTheScore(t *testing.T) {
	in := safePayer()
	in.PayoutEarnings, in.PayoutFCF = pf(100), pf(101)
	if s := Compute(in); s.Caps[1].Applied {
		t.Error("a payout of exactly 100 is not above it")
	}
	in = safePayer()
	in.PaymentYears = pf(10)
	if s := Compute(in); !s.TenYearRecord || s.Factors.ReturnOnEquity == nil || *s.Factors.ReturnOnEquity != 30 || s.Factors.ReturnBasis != ReturnOnEquity || *s.Factors.Yield != 2.5 {
		t.Errorf("%+v", s.Factors)
	}
	if v, by := Capped(CapCutCeiling, []Cap{{Name: "x", Ceiling: CapCutCeiling, Applied: true}}); v != CapCutCeiling || by != "" {
		t.Errorf("a score on its cap is not held by it: %v %q", v, by)
	}
	// Two companies pay 4 and 2, one nothing: the average is of the payers, and on it is not above it.
	m := func(y float64) Member { return Member{Yield: y, Score: Compute(safePayer())} }
	r := RankSet(map[string]Member{"A": m(4), "B": m(2), "C": m(0), "D": m(3)})
	if r.AverageYield != 3 || !r.Ranks["A"].Gate || r.Ranks["D"].Gate || r.Ranks["B"].Gate || r.Ranks["C"].Gate {
		t.Errorf("%v %+v", r.AverageYield, r.Ranks)
	}
}

func TestTheSmallestBaseAScoreStandsOn(t *testing.T) {
	company := Input{PaysDividend: true, PayoutEarnings: pf(1), PayoutFCF: pf(1)}                                    // 30 points
	reit := Input{PaysDividend: true, REIT: true, PayoutAFFO: pf(1), PayoutFFO: pf(1), OpMargin: pf(5), Beta: pf(1)} // 38
	for _, tc := range []struct {
		name   string
		in     Input
		change func(*Input)
		base   float64
		scored bool
	}{
		{"a company on 55", company, func(in *Input) { in.NetDebtToEBITDA, in.InterestCover, in.DebtToEquity = pf(1), pf(1), pf(1) }, 55, true},
		{"a company on 53", company, func(in *Input) { in.FCFCover, in.FCFMargin, in.IncreaseYears = pf(1), pf(1), pf(1) }, 53, false},
		{"a REIT on 45", reit, func(in *Input) { in.PaymentYears = pf(1) }, 45, true},
		{"a REIT on 43", reit, func(in *Input) { in.ROIC = pf(1) }, 43, false},
	} {
		tc.change(&tc.in)
		if s := Compute(tc.in); s.Scoreable != tc.base || (s.Safety != nil) != tc.scored || (s.Note == "") != tc.scored {
			t.Errorf("%s: %v, %v %q", tc.name, s.Scoreable, s.Safety, s.Note)
		}
	}
}

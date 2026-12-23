package lp

// simplex_test.go - textbook problems with known optima, degenerate and redundant rows,
// infeasible and unbounded ones.

import (
	"math"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-7 }

func TestATextbookMaximum(t *testing.T) {
	// max 3x + 5y s.t. x <= 4, 2y <= 12, 3x + 2y <= 18: x=2, y=6, value 36.
	r := Minimize(Problem{Vars: 2, Objective: []float64{-3, -5}, Constraints: []Constraint{
		{[]float64{1, 0}, LE, 4}, {[]float64{0, 2}, LE, 12}, {[]float64{3, 2}, LE, 18},
	}})
	if r.Status != Optimal || !near(r.Value, -36) || !near(r.X[0], 2) || !near(r.X[1], 6) {
		t.Errorf("%+v", r)
	}
}

func TestEqualityAndGreaterRowsNeedPhaseOne(t *testing.T) {
	// min x + 2y + 3z s.t. x + y + z = 10, y >= 3, z >= 2, x <= 4: x=4, y=4, z=2, value 18.
	r := Minimize(Problem{Vars: 3, Objective: []float64{1, 2, 3}, Constraints: []Constraint{
		{[]float64{1, 1, 1}, EQ, 10}, {[]float64{0, 1}, GE, 3}, {[]float64{0, 0, 1}, GE, 2}, {[]float64{1}, LE, 4},
	}})
	if r.Status != Optimal || !near(r.Value, 18) || !near(r.X[0], 4) || !near(r.X[1], 4) || !near(r.X[2], 2) {
		t.Errorf("%+v", r)
	}
}

func TestANegativeRightHandSideAndARedundantRow(t *testing.T) {
	// -x - y <= -4 is x + y >= 4; the second equality repeats the first.
	r := Minimize(Problem{Vars: 2, Objective: []float64{2, 1}, Constraints: []Constraint{
		{[]float64{-1, -1}, LE, -4}, {[]float64{1, 1}, EQ, 5}, {[]float64{2, 2}, EQ, 10},
	}})
	if r.Status != Optimal || !near(r.Value, 5) || !near(r.X[1], 5) {
		t.Errorf("%+v", r)
	}
}

func TestADegenerateProblemDoesNotCycle(t *testing.T) {
	// Beale's cycling example: Bland's rule ends at the optimum -0.05.
	r := Minimize(Problem{Vars: 4, Objective: []float64{-0.75, 150, -0.02, 6}, Constraints: []Constraint{
		{[]float64{0.25, -60, -0.04, 9}, LE, 0}, {[]float64{0.5, -90, -0.02, 3}, LE, 0}, {[]float64{0, 0, 1}, LE, 1},
	}})
	if r.Status != Optimal || !near(r.Value, -0.05) {
		t.Errorf("%+v", r)
	}
}

func TestInfeasibleAndUnbounded(t *testing.T) {
	if r := Minimize(Problem{Vars: 1, Objective: []float64{1}, Constraints: []Constraint{{[]float64{1}, GE, 5}, {[]float64{1}, LE, 3}}}); r.Status != Infeasible {
		t.Errorf("infeasible: %+v", r)
	}
	if r := Minimize(Problem{Vars: 2, Objective: []float64{-1, 0}, Constraints: []Constraint{{[]float64{0, 1}, LE, 3}}}); r.Status != Unbounded {
		t.Errorf("unbounded: %+v", r)
	}
}

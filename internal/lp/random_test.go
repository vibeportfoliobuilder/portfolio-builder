package lp

// random_test.go - small random problems against a brute-force answer: the optimum of a bounded problem
// lies on a corner, so every corner is tried. Degenerate corners, equal rows and negative right-hand sides
// are likely with these small whole numbers, which is where a pivot rule goes wrong.

import (
	"math"
	"math/rand/v2"
	"testing"
)

// corners is the least objective over every feasible corner; ok is false when there is none.
func corners(p Problem) (best float64, ok bool) {
	type row struct {
		c []float64
		b float64
	}
	var rows []row
	for _, c := range p.Constraints {
		rows = append(rows, row{c.Coef, c.RHS})
	}
	for j := range p.Vars {
		c := make([]float64, p.Vars)
		c[j] = 1
		rows = append(rows, row{c, 0})
	}
	best = math.Inf(1)
	for i := range rows {
		for j := range i {
			for k := range j {
				a, b, c := rows[i].c, rows[j].c, rows[k].c
				det := func(a, b, c []float64) float64 {
					return a[0]*(b[1]*c[2]-b[2]*c[1]) - a[1]*(b[0]*c[2]-b[2]*c[0]) + a[2]*(b[0]*c[1]-b[1]*c[0])
				}
				d := det(a, b, c)
				if math.Abs(d) < 1e-9 {
					continue
				}
				x := make([]float64, 3)
				for v := range x {
					with := func(r row) []float64 {
						s := append([]float64(nil), r.c...)
						s[v] = r.b
						return s
					}
					x[v] = det(with(rows[i]), with(rows[j]), with(rows[k])) / d
				}
				if holds(p, x) {
					best, ok = math.Min(best, dot(p.Objective, x)), true
				}
			}
		}
	}
	return best, ok
}

func dot(a, b []float64) float64 {
	s := 0.0
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}

func holds(p Problem, x []float64) bool {
	for _, v := range x {
		if v < -1e-7 {
			return false
		}
	}
	for _, c := range p.Constraints {
		d := dot(c.Coef, x) - c.RHS
		if c.Sense != GE && d > 1e-7 || c.Sense != LE && d < -1e-7 {
			return false
		}
	}
	return true
}

func TestRandomProblemsAgainstEveryCorner(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	found := map[Status]int{}
	for range 4000 {
		p := Problem{Vars: 3, Objective: []float64{float64(r.IntN(9) - 4), float64(r.IntN(9) - 4), float64(r.IntN(9) - 4)},
			Constraints: []Constraint{{Coef: []float64{1, 1, 1}, Sense: LE, RHS: float64(r.IntN(8))}}} // bounded
		for range 1 + r.IntN(4) {
			c := Constraint{Coef: []float64{float64(r.IntN(7) - 3), float64(r.IntN(7) - 3), float64(r.IntN(7) - 3)}, Sense: Sense(r.IntN(3)), RHS: float64(r.IntN(9) - 4)}
			p.Constraints = append(p.Constraints, c)
			if r.IntN(4) == 0 {
				p.Constraints = append(p.Constraints, c) // a repeated row
			}
		}
		got := Minimize(p)
		found[got.Status]++
		want, ok := corners(p)
		if !ok {
			if got.Status != Infeasible {
				t.Fatalf("%+v: %v, want infeasible", p, got)
			}
			continue
		}
		if got.Status != Optimal || !holds(p, got.X) || math.Abs(got.Value-want) > 1e-6 || math.Abs(dot(p.Objective, got.X)-got.Value) > 1e-6 {
			t.Fatalf("%+v: %+v, want %v", p, got, want)
		}
	}
	if found[Optimal] < 1000 || found[Infeasible] < 500 {
		t.Errorf("the problems are too one-sided: %v", found)
	}
}

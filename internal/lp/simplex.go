// Package lp is a small dense linear-programme solver for pb portfolio solve: a two-phase primal
// simplex with Bland's rule, so it never cycles and the same problem always gives the same answer.
// It is sized for a portfolio (tens of variables and rows), not for large problems.
package lp

import "math"

// Sense is a constraint's relation.
type Sense int

// The three relations.
const (
	LE Sense = iota // Σ a·x <= b
	GE              // Σ a·x >= b
	EQ              // Σ a·x == b
)

// Constraint is one row over the problem's variables; Coef may be shorter than the variable count.
type Constraint struct {
	Coef  []float64
	Sense Sense
	RHS   float64
}

// Problem minimises Objective·x over x >= 0 subject to Constraints.
type Problem struct {
	Vars        int
	Objective   []float64
	Constraints []Constraint
}

// Status is a solve's outcome.
type Status int

// The outcomes.
const (
	Optimal Status = iota
	Infeasible
	Unbounded
	IterationLimit
)

func (s Status) String() string {
	return [...]string{"optimal", "infeasible", "unbounded", "iteration limit"}[s]
}

// Result is the optimum, or why there is none.
type Result struct {
	Status Status
	X      []float64
	Value  float64
}

// Eps is the tolerance on pivots and reduced costs; FeasTol on the phase-one sum of artificials.
const (
	Eps     = 1e-9
	FeasTol = 1e-7
)

const maxIter = 100000

type tableau struct {
	a      [][]float64 // m rows of cols+1 (the last column is the right-hand side)
	basis  []int
	cols   int
	artLo  int // the first artificial column
	banned []bool
}

// Minimize solves p.
func Minimize(p Problem) Result {
	n, m := p.Vars, len(p.Constraints)
	// Columns: the variables, one slack or surplus per inequality, one artificial per >= or == row.
	nSlack, nArt := 0, 0
	rows := make([]Constraint, m)
	for i, c := range p.Constraints {
		coef := make([]float64, n)
		copy(coef, c.Coef)
		rhs, s := c.RHS, c.Sense
		if rhs < 0 {
			for j := range coef {
				coef[j] = -coef[j]
			}
			rhs = -rhs
			switch s {
			case LE:
				s = GE
			case GE:
				s = LE
			}
		}
		rows[i] = Constraint{coef, s, rhs}
		if s != EQ {
			nSlack++
		}
		if s != LE {
			nArt++
		}
	}
	cols := n + nSlack + nArt
	t := &tableau{cols: cols, artLo: n + nSlack, basis: make([]int, m), banned: make([]bool, cols)}
	sl, ar := n, n+nSlack
	for i, c := range rows {
		row := make([]float64, cols+1)
		copy(row, c.Coef)
		row[cols] = c.RHS
		switch c.Sense {
		case LE:
			row[sl] = 1
			t.basis[i] = sl
			sl++
		case GE:
			row[sl] = -1
			sl++
			row[ar] = 1
			t.basis[i] = ar
			ar++
		case EQ:
			row[ar] = 1
			t.basis[i] = ar
			ar++
		}
		t.a = append(t.a, row)
	}
	// Phase one: minimise the sum of the artificials.
	if nArt > 0 {
		c1 := make([]float64, cols)
		for j := t.artLo; j < cols; j++ {
			c1[j] = 1
		}
		st := t.run(c1)
		if st == IterationLimit {
			return Result{Status: st}
		}
		if t.value(c1) > FeasTol*math.Max(1, t.scale()) {
			return Result{Status: Infeasible}
		}
		// Drive the artificials still basic (at zero) out where a real column can take the row.
		for i, b := range t.basis {
			if b < t.artLo {
				continue
			}
			for j := 0; j < t.artLo; j++ {
				if math.Abs(t.a[i][j]) > Eps {
					t.pivot(i, j)
					break
				}
			}
		}
		for j := t.artLo; j < cols; j++ {
			t.banned[j] = true
		}
	}
	c2 := make([]float64, cols)
	copy(c2, p.Objective)
	st := t.run(c2)
	if st != Optimal {
		return Result{Status: st}
	}
	x := make([]float64, n)
	for i, b := range t.basis {
		if b < n {
			x[b] = t.a[i][cols]
		}
	}
	var v float64
	for j := range min(n, len(p.Objective)) {
		v += p.Objective[j] * x[j]
	}
	return Result{Status: Optimal, X: x, Value: v}
}

// run pivots until no column improves c: Bland's rule (the lowest eligible column enters; among
// equal ratios the row whose basic column is lowest leaves).
func (t *tableau) run(c []float64) Status {
	for range maxIter {
		enter := -1
		for j := range t.cols {
			if t.banned[j] || t.isBasic(j) {
				continue
			}
			d := c[j]
			for i, b := range t.basis {
				d -= c[b] * t.a[i][j]
			}
			if d < -Eps {
				enter = j
				break
			}
		}
		if enter < 0 {
			return Optimal
		}
		leave := -1
		var best float64
		for i := range t.a {
			if t.a[i][enter] <= Eps {
				continue
			}
			r := t.a[i][t.cols] / t.a[i][enter]
			if leave < 0 || r < best-Eps || (math.Abs(r-best) <= Eps && t.basis[i] < t.basis[leave]) {
				leave, best = i, r
			}
		}
		if leave < 0 {
			return Unbounded
		}
		t.pivot(leave, enter)
	}
	return IterationLimit
}

func (t *tableau) isBasic(j int) bool {
	for _, b := range t.basis {
		if b == j {
			return true
		}
	}
	return false
}

func (t *tableau) pivot(r, c int) {
	pr := t.a[r]
	pv := pr[c]
	for j := range pr {
		pr[j] /= pv
	}
	pr[c] = 1
	for i, row := range t.a {
		if i == r {
			continue
		}
		f := row[c]
		if f == 0 {
			continue
		}
		for j := range row {
			row[j] -= f * pr[j]
		}
		row[c] = 0
	}
	t.basis[r] = c
}

func (t *tableau) value(c []float64) float64 {
	var v float64
	for i, b := range t.basis {
		v += c[b] * t.a[i][t.cols]
	}
	return v
}

// scale is the largest right-hand side, so the feasibility tolerance is relative.
func (t *tableau) scale() float64 {
	var s float64
	for _, row := range t.a {
		s = math.Max(s, math.Abs(row[t.cols]))
	}
	return s
}

package models

// diff.go - a unified diff of the plan's changes, for pb models apply --dry-run.

import (
	"fmt"
	"strings"
)

// Diff prints every change as a unified diff with two lines of context.
func Diff(p Plan) string {
	var b strings.Builder
	for _, c := range p.Changes {
		from, to := "a/"+c.Path, "b/"+c.Path
		if c.Created {
			from = "/dev/null"
		}
		if c.Removed {
			to = "/dev/null"
		}
		fmt.Fprintf(&b, "--- %s\n+++ %s\n", from, to)
		b.WriteString(unified(lines(c.Old), lines(c.New), 2))
	}
	return b.String()
}

func lines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// unified diffs a against b (longest common subsequence; the files are small).
func unified(a, b []string, ctx int) string {
	n, m := len(a), len(b)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	type op struct {
		k    byte // ' ', '-', '+'
		s    string
		i, j int // line numbers (0-based) in a and b before this op
	}
	var ops []op
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && a[i] == b[j]:
			ops = append(ops, op{' ', a[i], i, j})
			i, j = i+1, j+1
		case i < n && (j == m || lcs[i+1][j] >= lcs[i][j+1]):
			ops = append(ops, op{'-', a[i], i, j})
			i++
		default:
			ops = append(ops, op{'+', b[j], i, j})
			j++
		}
	}
	var out strings.Builder
	for k := 0; k < len(ops); {
		if ops[k].k == ' ' {
			k++
			continue
		}
		lo := max(0, k-ctx)
		hi := k
		for hi < len(ops) {
			if ops[hi].k != ' ' {
				hi++
				continue
			}
			run := hi
			for run < len(ops) && ops[run].k == ' ' {
				run++
			}
			if run-hi > 2*ctx || run == len(ops) {
				hi = min(hi+ctx, len(ops))
				break
			}
			hi = run
		}
		var na, nb int
		for _, o := range ops[lo:hi] {
			if o.k != '+' {
				na++
			}
			if o.k != '-' {
				nb++
			}
		}
		fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", ops[lo].i+min(1, na), na, ops[lo].j+min(1, nb), nb)
		for _, o := range ops[lo:hi] {
			out.WriteString(string(o.k) + o.s + "\n")
		}
		k = hi
	}
	return out.String()
}

package eulerpool

// restreak.go - the streak and CAGR arithmetic, for a ledger summarised elsewhere (a connector's
// dividend payments, the SEC's dividends per share) so every source is judged the same way.

// Restreak recomputes h's payment, no-cut and increase streaks and its CAGRs from h.ByFY, as a
// fetch does: fully paid years only, a cut beyond 0.5% ends the no-cut run, a rise beyond 0.1%
// extends the increase run.
func Restreak(h *DividendHistory) { restreak(h) }

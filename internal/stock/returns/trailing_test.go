package returns

// trailing_test.go - which payments a trailing dividend sums, on made-up ledgers.

import (
	"testing"
	"time"
)

func TestTheTrailingYearEndsAtThePricesDay(t *testing.T) {
	quarters := []string{"2029-02-10", "2029-05-10", "2029-08-10", "2029-11-10", "2030-02-10"}
	for _, tc := range []struct {
		name, day string
		dates     []string
		n         int
	}{
		{"an announced payment is not trailing", "2030-01-20", quarters, 4},
		{"it is on its ex-date", "2030-02-10", quarters, 4},
		{"a ledger weeks behind keeps its four payments", "2030-06-10", quarters, 4},
		{"once the next one is overdue the year ends at the day", "2030-09-10", quarters, 2},
		{"an annual payer, its ex-date a week earlier", "2030-06-20", []string{"2028-06-14", "2029-06-13", "2030-06-06"}, 1},
		{"an annual payer weeks before its next ex-date", "2030-07-10", []string{"2027-06-14", "2028-06-14", "2029-06-13"}, 1},
		{"nothing paid by the day", "2029-01-01", quarters, 0},
	} {
		from, to, ok := TrailingYear(tc.dates, tc.day)
		n := 0
		for _, d := range tc.dates {
			if ok && d > from && d <= to {
				n++
			}
		}
		if n != tc.n || to > tc.day {
			t.Errorf("%s: %d payments in (%s, %s], want %d", tc.name, n, from, to, tc.n)
		}
	}
}

func TestTTMYieldLeavesOutWhatIsNotPaidYet(t *testing.T) {
	ps := []Payment{{"2029-02-10", 1}, {"2029-05-10", 1}, {"2029-08-10", 1}, {"2029-11-10", 1}, {"2030-02-10", 2}}
	if y := TTMYield(ps, 100, time.Date(2030, 1, 20, 0, 0, 0, 0, time.UTC)); !near(y, 4, 1e-9) {
		t.Errorf("yield %v, want 4", *y)
	}
	if got := len(PaidBy(ps, "2029-08-10")); got != 3 {
		t.Errorf("%d payments by 2029-08-10, want 3", got)
	}
}

// Three quarterly years with most of one missing average three payments a year; the year still has four.
func TestTTMYieldOfALedgerWithAHole(t *testing.T) {
	ps := []Payment{{"2027-02-10", 1}, {"2028-08-10", 1}, {"2028-11-10", 1}, {"2029-02-10", 1}, {"2029-05-10", 1}, {"2029-08-10", 1}, {"2029-11-10", 1}, {"2030-02-10", 1}}
	if y := TTMYield(ps, 100, time.Date(2030, 3, 1, 0, 0, 0, 0, time.UTC)); !near(y, 4, 1e-9) {
		t.Errorf("yield %v, want 4", *y)
	}
}

// A raise that is announced confirms the payments before it; it is never itself a special.
func TestAnAnnouncedPaymentIsNoSpecial(t *testing.T) {
	ps := []Payment{{"2029-02-10", 1}, {"2029-05-10", 1}, {"2029-08-10", 1}, {"2029-11-10", 1}, {"2030-02-10", 5}}
	if s := Specials(ps, time.Date(2030, 1, 20, 0, 0, 0, 0, time.UTC)); s != nil {
		t.Errorf("%+v", s)
	}
}

package eulerpool

// priceday_test.go - a stored file that counts a dividend not paid by the price's day, on made-up figures.

import (
	"strings"
	"testing"
)

// early is a quarterly payer at 50, its price from 2030-01-20, whose file counts the February payment;
// the years are the vendor's, each starting a quarter late.
func early() *Dossier {
	d := &Dossier{AsOf: "2030-01-21", Currency: "XTS", PriceCurrency: "XTS"}
	d.Price.Current, d.Price.AsOf = f(50), "2030-01-20"
	h := &DividendHistory{Currency: "XTS", TTMPerShare: f(2.3), Yield: f(4.6), LastExDate: "2030-02-10", PaymentsPerYear: f(4)}
	for _, p := range []struct {
		ex string
		v  float64
	}{{"2027-11-10", 0.4}, {"2028-02-10", 0.4}, {"2028-05-10", 0.45}, {"2028-08-10", 0.45}, {"2028-11-10", 0.45}, {"2029-02-10", 0.45}, {"2029-05-10", 0.55}, {"2029-08-10", 0.55}, {"2029-11-10", 0.55}, {"2030-02-10", 0.65}} {
		h.Payments = append(h.Payments, Payment{ExDate: p.ex, DPS: p.v})
	}
	h.ByFY = []FYTotal{{FiscalYear: 2027, Total: 1.6, Count: 4, FullyPaid: true}, {FiscalYear: 2028, Total: 1.8, Count: 4, FullyPaid: true}, {FiscalYear: 2029, Total: 2.3, Count: 4, FullyPaid: true}}
	streaks(h)
	d.Dividends = h
	return d
}

func TestAStoredFileEndsAtThePricesDay(t *testing.T) {
	d := early()
	before := *d.Dividends
	note := d.ToPriceDay()
	h := d.Dividends
	if val(h.TTMPerShare) != "2.1" || val(h.Yield) != "4.2" || val(d.Ratios.DividendYield) != "4.2" || h.LastExDate != "2029-11-10" || dates(h.Upcoming) != "2030-02-10 0.65" {
		t.Errorf("trailing %s, yield %s, last %s, upcoming %s", val(h.TTMPerShare), val(h.Yield), h.LastExDate, dates(h.Upcoming))
	}
	// All four payments of 2029 by ex-date are paid: the year is summed from them, 2028 as well.
	if h.ByFY[2].Total != 2.1 || !h.ByFY[2].FullyPaid || h.ByFY[1].Total != 1.75 || val(h.CAGR1y) != "20" || h.PaymentYears != 3 {
		t.Errorf("years %+v, growth %s", h.ByFY, val(h.CAGR1y))
	}
	for _, want := range []string{"ex 2030-02-10 (0.65) go ex after the price's day (2030-01-20)", "the trailing dividend is 2.1, not 2.3", "FY2028, FY2029 summed again by ex-date"} {
		if !strings.Contains(note, want) {
			t.Errorf("note %q lacks %q", note, want)
		}
	}
	if d.ToPriceDay() != "" {
		t.Error("a second call changes the file again")
	}
	if val(before.TTMPerShare) != "2.3" || before.ByFY[2].Total != 2.3 {
		t.Error("the history the caller holds changed")
	}
}

// A year short of a payment by ex-date is not paid in full: the growth and the streaks end before it.
func TestAYearThatCountsAFuturePaymentIsOpen(t *testing.T) {
	d := early()
	d.Price.AsOf = "2029-11-01"
	d.Dividends.Payments = d.Dividends.Payments[:9]
	d.Dividends.ByFY = []FYTotal{{FiscalYear: 2027, Total: 1.6, Count: 4, FullyPaid: true}, {FiscalYear: 2028, Total: 1.75, Count: 4, FullyPaid: true}, {FiscalYear: 2029, Total: 2.1, Count: 4, FullyPaid: true}}
	note := d.ToPriceDay()
	h := d.Dividends
	if y := h.ByFY[2]; y.FullyPaid || y.Count != 3 || y.Total != 1.55 || h.PaymentYears != 2 || val(h.CAGR1y) != "9.38" || !strings.Contains(note, "FY2029 counted them") {
		t.Errorf("%+v %d %s %q", y, h.PaymentYears, val(h.CAGR1y), note)
	}
}

func TestAFileThatNeedsNothingIsLeftAlone(t *testing.T) {
	// The newest payment is two months old and its successor not announced: a lag, not a stop.
	d := early()
	d.Price.AsOf = "2030-03-31"
	if note := d.ToPriceDay(); note != "" || val(d.Dividends.TTMPerShare) != "2.3" {
		t.Errorf("%q %s", note, val(d.Dividends.TTMPerShare))
	}
	// Half a year on, a payment is overdue: what the year still holds is the trailing dividend.
	d.Price.AsOf = "2030-08-15"
	if note := d.ToPriceDay(); !strings.Contains(note, "no dividend payment since 2030-02-10") || val(d.Dividends.TTMPerShare) != "1.2" {
		t.Errorf("%q %s", note, val(d.Dividends.TTMPerShare))
	}
}

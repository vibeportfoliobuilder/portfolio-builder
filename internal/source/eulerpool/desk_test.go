package eulerpool

// desk_test.go - the ledger from desk/dividends, on made-up companies: what is no payment goes, what is
// converted is not used, what is estimated is never declared, and a second payment of the same size stays.

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// row is a desk/dividends payment; more is further JSON fields.
func row(ex, pay string, amount float64, ccy, more string) string {
	if more != "" {
		more = "," + more
	}
	return fmt.Sprintf(`{"ex_date":%q,"pay_date":%q,"amount":%g,"adjusted":%g,"currency":%q,"type":"regular"%s}`, ex, pay, amount, amount, ccy, more)
}

func desk(payments, upcoming []string) string {
	return `{"payments_per_year":4,"payments":[` + strings.Join(payments, ",") + `],"upcoming":[` + strings.Join(upcoming, ",") + `],"ttm_yield":99,"track":{"cuts":7}}`
}

// quarters are eight payments of one currency to August 2026, 0.5 and then 0.6.
func quarters(ccy, more string) []string {
	var out []string
	for i, d := range []string{"2024-11-10", "2025-02-10", "2025-05-10", "2025-08-10", "2025-11-10", "2026-02-10", "2026-05-10", "2026-08-10"} {
		v := 0.5
		if i > 3 {
			v = 0.6
		}
		out = append(out, row(d, d[:8]+"25", v, ccy, more))
	}
	return out
}

// dollarPayer is a US-style payer priced at 48 dollars whose desk ledger is body.
func dollarPayer(body string) map[string]string {
	b := dollarReporter("TST", "USD", "48")
	b["desk/dividends"] = body
	return b
}

func fetched(t *testing.T, ctx context.Context, b map[string]string) *Dossier {
	t.Helper()
	d, err := answers(t, b).Fetch(ctx, "TST")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func dates(ps []Payment) string {
	var out []string
	for _, p := range ps {
		out = append(out, strings.TrimSpace(fmt.Sprintf("%s %g %s%s", p.ExDate, p.DPS, p.Status, p.VendorType)))
	}
	return strings.Join(out, ", ")
}

func TestTheLedgerIsTheDesksAndItsSummaryIsNot(t *testing.T) {
	up := []string{row("2026-11-10", "2026-11-25", 0.7, "USD", `"status":"declared"`), row("2027-02-10", "", 0.7, "USD", `"status":"estimated"`), row("2027-05-10", "", 0.7, "USD", `"status":"maybe"`)}
	d := fetched(t, context.Background(), dollarPayer(desk(quarters("USD", ""), up)))
	h := d.Dividends
	if h.Source != SourceDesk || val(h.TTMPerShare) != "2.4" || val(h.Yield) != "5" || h.LastExDate != "2026-08-10" {
		t.Errorf("source %q, trailing %s, yield %s, last %s", h.Source, val(h.TTMPerShare), val(h.Yield), h.LastExDate)
	}
	if got := dates(h.Upcoming); got != "2026-11-10 0.7 declared, 2027-02-10 0.7 estimated, 2027-05-10 0.7" {
		t.Errorf("upcoming: %s", got)
	}
	if strings.Contains(strings.Join(d.DataGaps, "\n"), "no special-dividend flag") {
		t.Errorf("gaps %q", d.DataGaps)
	}
	// 2025 is over and has its four payments; 2026 has three, so it is open.
	if n := len(h.ByFY); n != 3 || h.ByFY[1].Total != 2.1 || !h.ByFY[1].FullyPaid || h.ByFY[2].FullyPaid || h.ByFY[2].Count != 3 {
		t.Errorf("years %+v", h.ByFY)
	}
}

func TestWhatIsNoPaymentLeavesTheLedger(t *testing.T) {
	q := quarters("USD", "")
	q = append(q, row("2026-08-14", "2026-08-25", 0.6, "USD", ""), // the August one again
		row("2026-05-12", "2026-05-25", 0.48, "EUR", ""),   // the May one in another currency
		row("2026-03-01", "2026-03-02", 0.0004, "USD", "")) // a leftover
	d := fetched(t, context.Background(), dollarPayer(desk(q, nil)))
	gaps := strings.Join(d.DataGaps, "\n")
	if val(d.Dividends.TTMPerShare) != "2.4" || !strings.Contains(gaps, "lists a dividend twice, left out once: 2026-05-12 (0.48 EUR), 2026-08-14") || !strings.Contains(gaps, "left out: 2026-03-01 (0.0004 USD)") {
		t.Errorf("trailing %s, gaps %s", val(d.Dividends.TTMPerShare), gaps)
	}
	for _, g := range d.DataGaps {
		if strings.Contains(g, "desk/dividends") && !RouteNote(g) {
			t.Errorf("not a note about a route: %s", g)
		}
	}
	// A supplemental dividend of the regular one's size, paid on its own day, is a payment.
	q = append(quarters("USD", ""), row("2026-08-20", "2026-09-04", 0.6, "USD", ""))
	if d = fetched(t, context.Background(), dollarPayer(desk(q, nil))); val(d.Dividends.TTMPerShare) != "3" {
		t.Errorf("trailing %s, want 3", val(d.Dividends.TTMPerShare))
	}
	// Two on one day, one regular and one special, are two.
	q = append(quarters("USD", ""), strings.Replace(row("2026-08-10", "2026-08-25", 0.6, "USD", ""), "regular", "special", 1))
	if d = fetched(t, context.Background(), dollarPayer(desk(q, nil))); val(d.Dividends.TTMPerShare) != "3" || d.Dividends.Payments[len(d.Dividends.Payments)-1].VendorType != "special" {
		t.Errorf("trailing %s, %s", val(d.Dividends.TTMPerShare), dates(d.Dividends.Payments))
	}
}

// euroLedger is a dollar reporter that pays in euro: the desk has its payments restated in dollars.
func euroLedger() map[string]string {
	b := dollarPayer(desk(quarters("USD", `"converted":true`), []string{row("2026-11-10", "", 0.7, "USD", `"status":"declared"`)}))
	var eq []string
	for _, d := range []string{"2024-11-10", "2025-02-10", "2025-05-10", "2025-08-10", "2025-11-10", "2026-02-10", "2026-05-10", "2026-08-10", "2026-11-10"} {
		eq = append(eq, `{"period":"`+d+`","dividend":0.5,"currency":"EUR"}`)
	}
	b["equity/dividends"] = "[" + strings.Join(eq, ",") + "]"
	b["equity/dividends-by-fy"] = `[{"fiscal_year_end":"2024-12-31","total_dividends_per_fy":2,"dividend_count":4,"expected_freq":4,"fully_paid":"YES"},{"fiscal_year_end":"2025-12-31","total_dividends_per_fy":2,"dividend_count":4,"expected_freq":4,"fully_paid":"YES"},{"fiscal_year_end":"2026-12-31","total_dividends_per_fy":2,"dividend_count":4,"expected_freq":4,"fully_paid":"YES"}]`
	return b
}

func TestConvertedPaymentsAreNotTheLedger(t *testing.T) {
	d := fetched(t, context.Background(), euroLedger())
	h := d.Dividends
	if h.Source != "" || h.Currency != "EUR" || val(h.TTMPerShare) != "2" || h.Yield != nil || h.Declared != nil ||
		!strings.Contains(strings.Join(d.DataGaps, "\n"), "the dividend ledger is equity/dividends, not desk/dividends: it converts 8 payments to USD") {
		t.Errorf("%+v %q", h, d.DataGaps)
	}
	// The November payment is known from both; only the desk says it is declared. The vendor's 2026 counts it.
	if dates(h.Upcoming) != "2026-11-10 0.5 declared" {
		t.Errorf("upcoming %s", dates(h.Upcoming))
	}
	if y := h.ByFY[len(h.ByFY)-1]; y.FullyPaid || y.Count != 3 || y.Total != 1.5 || h.PaymentYears != 2 {
		t.Errorf("2026 %+v, %d years", y, h.PaymentYears)
	}
	// A filing says the company declares in dollars: the yield is struck on those, the years stay the euro's.
	d = fetched(t, WithHints(context.Background(), Hints{DeclaredCurrency: "USD"}), euroLedger())
	h = d.Dividends
	ttm, ps, ccy, ok := d.DeclaredTTM()
	if h.Currency != "EUR" || val(h.TTMPerShare) != "2" || val(h.Yield) != "5" || !ok || ttm != 2.4 || len(ps) != 4 || ccy != "USD" || h.Declared.Converted != 8 || h.PaymentYears != 2 {
		t.Errorf("%+v, declared %v %v %s %v", h, ttm, len(ps), ccy, ok)
	}
	// Another currency than the desk's proves nothing about the desk's amounts.
	if d = fetched(t, WithHints(context.Background(), Hints{DeclaredCurrency: "GBP"}), euroLedger()); d.Dividends.Declared != nil || d.Dividends.Yield != nil {
		t.Errorf("%+v", d.Dividends)
	}
}

func TestYearsSummedByExDate(t *testing.T) {
	pay := func(v float64, days ...string) (out []Payment) {
		for _, d := range days {
			out = append(out, Payment{ExDate: d, DPS: v})
		}
		return out
	}
	year := func(ex string) int { var y int; _, _ = fmt.Sscan(ex[:4], &y); return y }
	end := func(y int) string { return fmt.Sprintf("%d-12-31", y) }
	show := func(ps []Payment, usual float64, day string) string {
		var out []string
		for _, y := range yearsByDate(ps, nil, &usual, year, end, day) {
			out = append(out, fmt.Sprintf("%d:%g/%d/%v", y.FiscalYear, y.value(), y.Count, y.FullyPaid))
		}
		return strings.Join(out, " ")
	}
	// The January 2029 payment slipped into December 2028: both years are whole, each at its usual four.
	slipped := pay(1, "2028-01-05", "2028-04-05", "2028-07-05", "2028-10-05", "2028-12-29", "2029-04-05", "2029-07-05", "2029-10-05", "2030-01-05")
	if got := show(slipped, 4, "2030-02-01"); got != "2028:4/5/true 2029:4/3/true 2030:1/1/false" {
		t.Errorf("slipped: %s", got)
	}
	// A skipped quarter is missing.
	if got := show(pay(1, "2028-01-05", "2028-04-05", "2028-07-05", "2028-10-05", "2029-01-05", "2029-07-05", "2029-10-05", "2030-01-05"), 4, "2030-02-01"); !strings.Contains(got, "2029:3/3/false") {
		t.Errorf("skipped: %s", got)
	}
	// Two a year before it paid four: those years keep their own sum.
	if got := show(pay(1, "2026-05-01", "2026-11-01", "2027-05-01", "2027-11-01", "2028-02-01", "2028-05-01", "2028-08-01", "2028-11-01"), 4, "2029-01-20"); got != "2026:2/2/true 2027:2/2/true 2028:4/4/true" {
		t.Errorf("semi-annual before: %s", got)
	}
	// A payment after the day is in no year.
	if got := show(slipped, 4, "2029-10-04"); !strings.Contains(got, "2029:2/2/false") {
		t.Errorf("to a day: %s", got)
	}
}

// equity/candles answers by ISIN with one listing; in another currency than the price it is not used.
func TestCandlesInAnotherCurrencyAreNotUsed(t *testing.T) {
	b := dollarReporter("TST", "USD", "48")
	b["equity/candles"] = `[{"date":"2026-10-30","close":47,"currency":"USD"},{"date":"2026-11-02","close":48.5,"currency":"USD"}]`
	if d := fetched(t, context.Background(), b); d.Price.AsOf != "2026-11-02" || d.Price.MonthlyCloses["2026-11"] != 48.5 {
		t.Errorf("as of %s, %v", d.Price.AsOf, d.Price.MonthlyCloses)
	}
	b["equity/candles"] = strings.ReplaceAll(b["equity/candles"], "USD", "GBX")
	if d := fetched(t, context.Background(), b); d.Price.AsOf != "2026-11-01" || d.Price.MonthlyCloses["2026-11"] != 3000 {
		t.Errorf("as of %s, %v", d.Price.AsOf, d.Price.MonthlyCloses)
	}
}

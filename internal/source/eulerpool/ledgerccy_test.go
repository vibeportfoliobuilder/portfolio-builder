package eulerpool

// ledgerccy_test.go - a dividend in one currency beside a price in another, on made-up companies: the
// two are never divided, summed or compared without a rate, in a fetch, a renewal or a stored file.

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// euroPayer is a dollar reporter listed in Paris at 40 dollars, whose two payments of the last year
// are 1 and 1.2 in the currencies given.
func euroPayer(first, last string) map[string]string {
	b := dollarReporter("TST.PA", "EUR", "40")
	b["equity/dividends"] = fmt.Sprintf(`[{"period":"2026-06-10","dividend":1.2%s},{"period":"2025-12-10","dividend":1%s}]`, stating(last), stating(first))
	b["equity/dividends-by-fy"] = `[{"fiscal_year_end":"2025-12-31","total_dividends_per_fy":2,"dividend_count":2,"expected_freq":2,"fully_paid":"YES"}]`
	return b
}

func stating(ccy string) string {
	if ccy == "" {
		return ""
	}
	return `,"currency":"` + ccy + `"`
}

// yieldText is the ledger's currency, its trailing dividend, the yield in both places and PEGY.
func yieldText(d *Dossier) string {
	h := d.Dividends
	return strings.Join([]string{h.Currency, val(h.TTMPerShare), val(h.Yield), val(d.Ratios.DividendYield), val(d.Ratios.PEGY)}, " ")
}

func TestAFetchedYieldIsInOneCurrency(t *testing.T) {
	fetch := func(b map[string]string) *Dossier {
		t.Helper()
		d, err := answers(t, b).Fetch(context.Background(), "TST")
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	dollars := yieldText(fetch(euroPayer("USD", "USD")))
	if !strings.HasPrefix(dollars, "USD 2.2 5.5 5.5 ") || strings.HasSuffix(dollars, " -") {
		t.Fatalf("one currency: %s", dollars)
	}
	// The vendor names no currency: the reporting one, as it always was.
	if got := yieldText(fetch(euroPayer("", ""))); got != dollars {
		t.Errorf("no currency stated: %s, want %s", got, dollars)
	}
	d := fetch(euroPayer("EUR", "EUR"))
	if got := yieldText(d); got != "EUR 2.2 - - -" {
		t.Errorf("a euro dividend, a dollar price: %s", got)
	}
	// Renewing the price alone does not divide the two either.
	r, err := answers(t, euroPayer("EUR", "EUR")).Refresh(context.Background(), d, []string{SectionPrice})
	if err != nil || yieldText(r) != "EUR 2.2 - - -" {
		t.Errorf("%v %s", err, yieldText(r))
	}
	// With the rate the yield and PEGY are there, and the ledger's own figures stand.
	d.SetLedgerRate(1.25) // 2.2 EUR = 2.75 USD, over 40
	if got := yieldText(d); !strings.HasPrefix(got, "EUR 2.2 6.88 6.88 ") || strings.HasSuffix(got, " -") || d.Dividends.Payments[1].DPS != 1.2 {
		t.Errorf("at a rate: %s", got)
	}
	if d.SetLedgerRate(0); yieldText(d) != "EUR 2.2 - - -" {
		t.Errorf("no rate: %s", yieldText(d))
	}
}

func TestALedgerNeverAddsTwoCurrencies(t *testing.T) {
	gap := func(d *Dossier) bool {
		return strings.Contains(strings.Join(d.DataGaps, "\n"), "1 dividend payments are in another currency than the newest one (EUR)")
	}
	d, err := answers(t, euroPayer("CHF", "EUR")).Fetch(context.Background(), "TST")
	if err != nil || yieldText(d) != "EUR - - - -" || len(d.Dividends.Payments) != 1 || !gap(d) {
		t.Errorf("%v %s %q", err, yieldText(d), d.DataGaps)
	}
	// Before the trailing year, the other currency costs only its own row.
	b := euroPayer("EUR", "EUR")
	b["equity/dividends"] = strings.TrimSuffix(b["equity/dividends"], "]") + `,{"period":"2024-12-10","dividend":9,"currency":"CHF"}]`
	if d, err = answers(t, b).Fetch(context.Background(), "TST"); err != nil || yieldText(d) != "EUR 2.2 - - -" || len(d.Dividends.Payments) != 2 || !gap(d) {
		t.Errorf("%v %s %q", err, yieldText(d), d.DataGaps)
	}
	// One dividend stated twice, in two currencies, is counted once and hides nothing.
	b["equity/dividends"] = strings.Replace(b["equity/dividends"], "2024-12-10", "2026-06-11", 1)
	b["equity/dividends"] = strings.Replace(b["equity/dividends"], `"2026-06-10"`, `"2026-06-12"`, 1)
	if d, err = answers(t, b).Fetch(context.Background(), "TST"); err != nil || yieldText(d) != "EUR 2.2 - - -" || gap(d) {
		t.Errorf("%v %s %q", err, yieldText(d), d.DataGaps)
	}
}

// A dollar reporter in London pays in pence: the ledger is stored in pounds, its year's total too.
func TestALedgerInPenceIsStoredInPounds(t *testing.T) {
	b := euroPayer("GBX", "GBX")
	b["equity/dividends"] = strings.Replace(strings.Replace(b["equity/dividends"], "1.2", "120", 1), `"dividend":1,`, `"dividend":100,`, 1)
	b["equity/dividends-by-fy"] = `[{"fiscal_year_end":"2025-12-31","total_dividends_per_fy":100,"dividend_count":1,"expected_freq":2,"fully_paid":"YES"}]`
	d, err := answers(t, b).Fetch(context.Background(), "TST")
	if err != nil || yieldText(d) != "GBP 2.2 - - -" || d.Dividends.ByFY[0].Total != 1 {
		t.Errorf("%v %s %+v", err, yieldText(d), d.Dividends)
	}
}

// The cash check and the per-share payout set the ledger against the statements, in their currency.
func TestPerShareChecksConvertTheLedger(t *testing.T) {
	file := func(cash, netIncome float64) *Dossier {
		d := &Dossier{Currency: "USD", PriceCurrency: "USD", Dividends: &DividendHistory{Currency: "EUR", TTMPerShare: f(2), LastExDate: "2026-06-10"}}
		d.Price.Current, d.Shares.Outstanding = f(50), f(100)
		d.TTM = &Period{Statements: Statements{DividendsPaid: f(cash), NetIncome: f(netIncome), EPSDiluted: f(5)}}
		return d
	}
	// 2 EUR × 1.25 = 2.5 USD × 100 m shares = 250: the cash line agrees, though 200 would not.
	d := file(250, 500)
	d.SetLedgerRate(1.25)
	if notes := Repair(d); len(notes) != 0 || *d.TTM.Statements.DividendsPaid != 250 {
		t.Errorf("%q", notes)
	}
	// A cash line of five quarters is replaced by the converted figure, and the note shows both.
	d = file(320, 500)
	d.SetLedgerRate(1.25)
	if notes := strings.Join(Repair(d), "\n"); *d.TTM.Statements.DividendsPaid != 250 || !strings.Contains(notes, "2.5 USD (2 EUR at 1.2500) per share") {
		t.Errorf("%v %q", *d.TTM.Statements.DividendsPaid, notes)
	}
	// Net income including minorities: the payout is the converted dividend over EPS.
	d = file(250, 800)
	d.SetLedgerRate(1.25)
	if Repair(d); val(d.Ratios.PayoutRatio) != "50" {
		t.Errorf("payout %s", val(d.Ratios.PayoutRatio))
	}
	// Without a rate nothing is compared and the cash line stands.
	d = file(320, 500)
	if notes := Repair(d); len(notes) != 0 || *d.TTM.Statements.DividendsPaid != 320 {
		t.Errorf("%q", notes)
	}
}

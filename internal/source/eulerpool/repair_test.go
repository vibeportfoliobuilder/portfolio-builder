package eulerpool

// repair_test.go - every correction pb derive makes to a stored file, on made-up companies: what it
// changes, what the ratios become, and the neighbouring case it must leave alone.

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func val(p *float64) string {
	if p == nil {
		return "-"
	}
	return fmt.Sprintf("%g", *p)
}

func period(end string, s Statements) Period {
	return Period{PeriodEnd: end, FiscalYear: 2029, Statements: s}
}

// halfYears is a company reporting every six months, whose twelve months the vendor summed twice.
func halfYears() *Dossier {
	half := func(end string, k float64) Period {
		return period(end, Statements{Revenue: f(50 * k), GrossProfit: f(30 * k), OpIncome: f(20 * k), NetIncome: f(10 * k), EPSDiluted: f(k), DandA: f(4 * k), OCF: f(16 * k), Capex: f(-6 * k), FCF: f(10 * k), DividendsPaid: f(4 * k)})
	}
	d := &Dossier{Years: []Period{period("2029-12-31", Statements{Revenue: f(105)})}, Quarters: []Period{half("2029-06-30", 1), half("2029-12-31", 1.2)}, TTM: &Period{PeriodEnd: "2029-12-31"}}
	d.TTM.Statements = Statements{Revenue: f(220), GrossProfit: f(132), OpIncome: f(88), NetIncome: f(44), EPSDiluted: f(4.4), DandA: f(17.6), OCF: f(70.4), Capex: f(-26.4), FCF: f(44), DividendsPaid: f(17.6), TotalDebt: f(66)}
	d.Price.MarketCap = f(440)
	return d
}

func TestTwelveMonthsOfHalfYearsAreNotCountedTwice(t *testing.T) {
	d := halfYears()
	notes := Repair(d)
	want := Statements{Revenue: f(110), GrossProfit: f(66), OpIncome: f(44), NetIncome: f(22), EPSDiluted: f(2.2), DandA: f(8.8), OCF: f(35.2), Capex: f(-13.2), FCF: f(22), DividendsPaid: f(8.8), TotalDebt: f(66)}
	if len(notes) != 1 || !strings.Contains(notes[0], "rebuilt from the half-years ending 2029-06-30 and 2029-12-31") || !nearStatements(d.TTM.Statements, want) {
		t.Errorf("%q %s", notes, yamlOf(t, d.TTM.Statements))
	}
	if r := d.Ratios; val(r.PE) != "20" || val(r.PS) != "4" || val(r.PayoutRatio) != "40" || val(r.FCFPayoutRatio) != "40" || val(r.OCFPayoutRatio) != "25" || val(r.DebtToFCF) != "3" {
		t.Errorf("ratios %s", yamlOf(t, r))
	}
	// A line one half-year does not state is halved; one nobody states stays unknown.
	d = halfYears()
	d.Quarters[0].Statements.OCF, d.TTM.Statements.Capex, d.Quarters[1].Statements.Capex = nil, nil, nil
	Repair(d)
	if s := d.TTM.Statements; val(s.OCF) != "35.2" || s.Capex != nil {
		t.Errorf("ocf %s, capex %s", val(s.OCF), val(s.Capex))
	}
	// A half-year listed twice, a few days apart, is one half-year.
	d = halfYears()
	again := d.Quarters[1]
	again.PeriodEnd = "2030-01-03"
	d.Quarters = append(d.Quarters, again)
	if Repair(d); val(d.TTM.Statements.Revenue) != "110" {
		t.Errorf("revenue %s", val(d.TTM.Statements.Revenue))
	}
	for name, change := range map[string]func(*Dossier){
		"quarters":                 func(d *Dossier) { d.Quarters[0].PeriodEnd = "2029-09-30" },
		"nine months apart":        func(d *Dossier) { d.Quarters[0].PeriodEnd = "2029-03-31" },
		"already one year":         func(d *Dossier) { d.TTM.Statements.Revenue = f(110) },
		"another scale":            func(d *Dossier) { d.TTM.Statements.Revenue = f(1100) },
		"one period":               func(d *Dossier) { d.Quarters = d.Quarters[1:] },
		"no year to compare":       func(d *Dossier) { d.Years = nil },
		"no revenue in that year":  func(d *Dossier) { d.Years[0].Statements.Revenue = nil },
		"no twelve months":         func(d *Dossier) { d.TTM.Statements.Revenue = nil },
		"no twelve months at all":  func(d *Dossier) { d.TTM = nil },
		"an unreadable period end": func(d *Dossier) { d.Quarters[0].PeriodEnd = "H1" },
	} {
		d := halfYears()
		change(d)
		before := yamlOf(t, d)
		if notes := Repair(d); len(notes) != 0 || yamlOf(t, d) != before {
			t.Errorf("%s: %q", name, notes)
		}
	}
}

func nearStatements(a, b Statements) bool {
	x, y := reflect.ValueOf(a), reflect.ValueOf(b)
	for i := range x.NumField() {
		p, q := x.Field(i).Interface().(*float64), y.Field(i).Interface().(*float64)
		if (p == nil) != (q == nil) || p != nil && (*p-*q > 1e-9 || *q-*p > 1e-9) {
			return false
		}
	}
	return true
}

// payer has a ledger of one payment per date, each 0.5, and fiscal years of the given counts to 2029.
func payer(perYear float64, dates []string, counts ...int) *Dossier {
	h := &DividendHistory{Currency: "XTS", PaymentsPerYear: f(perYear), LastExDate: dates[len(dates)-1]}
	ttm := 0.0
	for _, d := range dates {
		h.Payments = append(h.Payments, Payment{ExDate: d, DPS: 0.5})
		if d > "2029-01-15" {
			ttm += 0.5
		}
	}
	h.TTMPerShare = f(ttm)
	for i, n := range counts {
		y := FYTotal{FiscalYear: 2030 - len(counts) + i, Total: 0.5 * float64(n), Count: n, FullyPaid: true}
		if n != int(perYear) {
			y.Normalised = f(0.5 * perYear)
		}
		h.ByFY = append(h.ByFY, y)
	}
	restreak(h)
	d := &Dossier{Currency: "XTS", Dividends: h, Years: []Period{period("2029-12-31", Statements{})}}
	d.Price.Current = f(20)
	return d
}

var fourADay = []string{"2028-03-01", "2028-06-01", "2028-09-01", "2028-12-01", "2029-03-01", "2029-06-01", "2029-09-01", "2029-12-01"}

func TestARepeatedPaymentIsDropped(t *testing.T) {
	dates := slices.Insert(slices.Clone(fourADay), 5, "2029-03-08") // a week after 2029-03-01
	d := payer(4, dates, 4, 5)
	d.Dividends.Payments[5].DPS, d.Dividends.ByFY[1].Total, d.Dividends.TTMPerShare = 0.7, 2.7, f(2.7)
	notes := Repair(d)
	h := d.Dividends
	if len(notes) != 1 || !strings.Contains(notes[0], "ex 2029-03-08, 0.7, within a week") || !strings.Contains(notes[0], "FY2029") {
		t.Errorf("%q", notes)
	}
	if want := (FYTotal{FiscalYear: 2029, Total: 2, Count: 4, FullyPaid: true}); h.ByFY[1] != want || val(h.TTMPerShare) != "2" || val(h.Yield) != "10" || len(h.Payments) != 8 || h.NoCutYears != 1 || val(h.CAGR1y) != "0" || val(d.Ratios.DividendYield) != "10" {
		t.Errorf("%+v", h)
	}
	// Eight days apart are two payments.
	dates[5] = "2029-03-09"
	if notes := dedupePayments(payer(4, dates, 4, 5)); len(notes) != 0 {
		t.Errorf("%q", notes)
	}
	// In an older year the twelve months do not move; a year left with another count is put on the usual one.
	d = payer(4, slices.Insert(slices.Clone(fourADay[1:]), 1, "2028-06-04"), 4, 4)
	dedupePayments(d)
	if y := d.Dividends.ByFY[0]; val(d.Dividends.TTMPerShare) != "2" || y.Total != 1.5 || y.Count != 3 || val(y.Normalised) != "2" || d.Dividends.ByFY[1].Normalised != nil {
		t.Errorf("%+v", d.Dividends)
	}
	// Never a year's only payment.
	d = payer(1, []string{"2028-12-30", "2029-01-02"}, 1, 1)
	if dedupePayments(d); d.Dividends.ByFY[1].Total != 0.5 || len(d.Dividends.Payments) != 1 {
		t.Errorf("%+v", d.Dividends)
	}
}

// A special paid within a week of the regular dividend is a payment of its own; the same dividend in another
// unit (a currency, pence for pounds) is not.
func TestASpecialBesideARegularPaymentIsKept(t *testing.T) {
	dates := slices.Insert(slices.Clone(fourADay), 5, "2029-03-02")
	for _, tc := range []struct {
		dps  float64
		kept bool
	}{{0.5, false}, {0.51, false}, {0.8, false}, {0.32, false}, {0.31, true}, {50, false}, {68, false}, {0.005, false}, {0.81, true}, {2.5, true}, {5, true}, {0.1, true}, {30, true}, {100, true}} {
		d := payer(4, dates, 4, 5)
		h := d.Dividends
		h.Payments[5].DPS, h.ByFY[1].Total, h.TTMPerShare = tc.dps, 2+tc.dps, f(2+tc.dps)
		notes := dedupePayments(d)
		if kept := len(h.Payments) == 9 && h.ByFY[1].Count == 5 && val(h.TTMPerShare) == num(2+tc.dps); kept != tc.kept || !kept && (len(h.Payments) != 8 || val(h.TTMPerShare) != "2") {
			t.Errorf("%g beside 0.5: %+v", tc.dps, h)
		}
		if len(notes) != 1 || strings.Contains(notes[0], "repeats a payment") == tc.kept || strings.Contains(notes[0], "both are counted") != tc.kept {
			t.Errorf("%g: %q", tc.dps, notes)
		}
	}
	// The regular one, a special and the regular one again in another currency: only the last is a repeat.
	d := payer(4, slices.Insert(slices.Clone(dates), 6, "2029-03-03"), 4, 6)
	d.Dividends.Payments[5].DPS, d.Dividends.Payments[6].DPS = 5, 0.6
	d.Dividends.ByFY[1].Total, d.Dividends.TTMPerShare = 7.6, f(7.6)
	if notes := dedupePayments(d); len(notes) != 2 || val(d.Dividends.TTMPerShare) != "7" || d.Dividends.ByFY[1].Total != 7 || len(d.Dividends.Payments) != 9 {
		t.Errorf("%q %+v", notes, d.Dividends)
	}
}

func TestWhichFiscalYearAPaymentIsIn(t *testing.T) {
	june := &Dossier{Years: []Period{period("2029-06-30", Statements{})}}
	for _, tc := range []struct {
		d    *Dossier
		ex   string
		want int
	}{
		{&Dossier{}, "2029-12-31", 2029}, {&Dossier{}, "2030-01-01", 2030}, {june, "2029-06-30", 2029}, {june, "2029-07-01", 2030}, {june, "someday", 0},
		{&Dossier{Years: []Period{period("FY29", Statements{})}}, "2029-07-01", 2029},
	} {
		if got := fyOf(tc.d, tc.ex); got != tc.want {
			t.Errorf("%s: %d, want %d", tc.ex, got, tc.want)
		}
	}
}

func TestAMoveToInterimPaymentsIsNoCut(t *testing.T) {
	// Once a year in May until 2028, then an interim in October 2029 as well: FY2029 has two payments of
	// 0.5, halved by the vendor to 0.5 for "one a year".
	dates := []string{"2027-05-20", "2028-05-20", "2029-05-20", "2029-10-01"}
	d := payer(1, dates, 1, 1, 2)
	h := d.Dividends
	h.Payments[3].DPS, h.ByFY[2].Total, h.ByFY[2].Normalised = 0.4, 0.9, f(0.45)
	restreak(h)
	notes := Repair(d)
	if len(notes) != 1 || !strings.Contains(notes[0], "now pays 2 times a year; FY2029 was normalised to 0.45 by the old frequency, read as 0.9") || h.ByFY[2].Normalised != nil || h.IncreaseStreakYears != 1 || h.NoCutYears != 2 {
		t.Errorf("%q %+v", notes, h)
	}
	if val(h.CAGR1y) != "0" || !strings.Contains(notes[0], "0.5 for 2028 against 0.5 for 2027") { // on declared years: May 2029 is 2028's final
		t.Errorf("1y growth %s: %q", val(h.CAGR1y), notes)
	}
	for name, change := range map[string]func(*DividendHistory){
		"the usual count":              func(h *DividendHistory) { h.PaymentsPerYear = f(2) },
		"not normalised":               func(h *DividendHistory) { h.ByFY[2].Normalised = nil },
		"no usual count":               func(h *DividendHistory) { h.PaymentsPerYear = nil },
		"no years":                     func(h *DividendHistory) { h.ByFY = nil },
		"another count in the ledger":  func(h *DividendHistory) { h.Payments = h.Payments[:3] },
		"two payments under 60 days":   func(h *DividendHistory) { h.Payments[2].ExDate = "2029-08-03" },
		"the last ex-date is unknown":  func(h *DividendHistory) { h.LastExDate = "" },
		"an older payment left behind": func(h *DividendHistory) { h.LastExDate = "2030-05-20" },
	} {
		d := payer(1, dates, 1, 1, 2)
		change(d.Dividends)
		if notes := repairFrequencySwitch(d); len(notes) != 0 {
			t.Errorf("%s: %q", name, notes)
		}
	}
}

func TestCashDividendsAgainstTheLedger(t *testing.T) {
	// 2 per share × 100 m shares = 200 m.
	at := func(cash *float64, change func(*Dossier)) (*Dossier, []string) {
		d := payer(4, fourADay, 4, 4)
		d.Shares.Outstanding = f(100)
		d.TTM = &Period{Statements: Statements{DividendsPaid: cash, FCF: f(400), OCF: f(500), NetIncome: f(250), EPSDiluted: f(2.5)}}
		if change != nil {
			change(d)
		}
		return d, repairDividendCash(d)
	}
	for _, tc := range []struct {
		cash *float64
		want string
		says string
	}{
		{f(174), "174", ""}, {f(230), "230", ""}, {f(-200), "-200", ""}, // within the band, whatever the sign
		{f(173), "200", "0.86×: the vendor's trailing window"}, {f(231), "200", "1.16×"}, {f(66), "200", "0.33×"}, {f(600), "200", "3.00×"},
		{f(65), "65", "left as is: needs a look"}, {f(601), "601", "left as is: needs a look"},
		{f(10), "200", "the cash line is missing"}, {f(11), "11", "left as is"}, {nil, "200", "the cash line is missing"},
	} {
		d, notes := at(tc.cash, nil)
		if val(d.TTM.Statements.DividendsPaid) != tc.want || !strings.Contains(strings.Join(notes, ""), tc.says) || (len(notes) == 0) != (tc.says == "") {
			t.Errorf("%s: %s %q, want %s %q", val(tc.cash), val(d.TTM.Statements.DividendsPaid), notes, tc.want, tc.says)
		}
	}
	for name, change := range map[string]func(*Dossier){
		"no ledger": func(d *Dossier) { d.Dividends = nil }, "no twelve months": func(d *Dossier) { d.TTM = nil }, "no trailing dividend": func(d *Dossier) { d.Dividends.TTMPerShare = f(0) },
		"no share count": func(d *Dossier) { d.Shares.Outstanding = nil }, "no shares": func(d *Dossier) { d.Shares.Outstanding = f(0) }, "two currencies": func(d *Dossier) { d.PriceCurrency = "EUR" },
	} {
		if _, notes := at(f(100), change); len(notes) != 0 {
			t.Errorf("%s: %q", name, notes)
		}
	}
	// The ratios follow: 200 of 400, 500 and 250.
	d, _ := at(f(100), func(d *Dossier) { d.PriceCurrency = "xts" })
	d.TTM.Statements.DividendsPaid = f(100)
	Repair(d)
	if r := d.Ratios; val(r.FCFPayoutRatio) != "50" || val(r.OCFPayoutRatio) != "40" || val(r.PayoutRatio) != "80" {
		t.Errorf("%s", yamlOf(t, r))
	}
}

func TestEarningsPerShareAgainstNetIncome(t *testing.T) {
	// EPS 2 × 100 m = 200 m; the dividend is 1, the price 30.
	at := func(ni float64, change func(*Dossier)) (*Dossier, []string) {
		d := &Dossier{Currency: "XTS", Dividends: &DividendHistory{TTMPerShare: f(1)}, TTM: &Period{Statements: Statements{NetIncome: f(ni), EPSDiluted: f(2)}}}
		d.Shares.Outstanding, d.Price.Current, d.Ratios.PE, d.Ratios.PayoutRatio = f(100), f(30), f(9), f(9)
		if change != nil {
			change(d)
		}
		return d, perShareEarnings(d)
	}
	for _, tc := range []struct {
		ni   float64
		want string
	}{{174, "9 9"}, {230, "9 9"}, {173, "15 50"}, {231, "15 50"}, {66, "15 50"}, {600, "15 50"}, {65, "9 9"}, {601, "9 9"}, {-200, "9 9"}, {0, "9 9"}} {
		d, notes := at(tc.ni, nil)
		if got := val(d.Ratios.PE) + " " + val(d.Ratios.PayoutRatio); got != tc.want || (len(notes) == 1) != (tc.want != "9 9") {
			t.Errorf("net income %v: P/E and payout %s, want %s (%q)", tc.ni, got, tc.want, notes)
		}
	}
	for name, tc := range map[string]struct {
		change func(*Dossier)
		want   string
	}{
		"no dividend":    {func(d *Dossier) { d.Dividends = nil }, "15 9"},
		"no price":       {func(d *Dossier) { d.Price.Current = nil }, "9 50"},
		"neither":        {func(d *Dossier) { d.Price.Current, d.Dividends.TTMPerShare = nil, nil }, "9 9"},
		"a loss a share": {func(d *Dossier) { d.TTM.Statements.EPSDiluted = f(-2) }, "9 9"},
		"no EPS":         {func(d *Dossier) { d.TTM.Statements.EPSDiluted = nil }, "9 9"},
		"no net income":  {func(d *Dossier) { d.TTM.Statements.NetIncome = nil }, "9 9"},
		"no share count": {func(d *Dossier) { d.Shares.Outstanding = nil }, "9 9"},
		"two currencies": {func(d *Dossier) { d.PriceCurrency = "EUR" }, "9 9"},
	} {
		d, notes := at(400, tc.change)
		if got := val(d.Ratios.PE) + " " + val(d.Ratios.PayoutRatio); got != tc.want || (len(notes) == 1) != (tc.want != "9 9") {
			t.Errorf("%s: %s, want %s (%q)", name, got, tc.want, notes)
		}
	}
}

func TestADebtThatVanishesOvernight(t *testing.T) {
	at := func(debt float64, change func(*Dossier)) (*Dossier, []string) {
		d := &Dossier{TTM: &Period{PeriodEnd: "2029-12-31", Statements: Statements{TotalDebt: f(debt), Cash: f(10), FCF: f(50)}},
			Years:    []Period{period("2028-12-31", Statements{TotalDebt: f(300), Cash: f(20)})},
			Quarters: []Period{period("2029-06-30", Statements{TotalDebt: f(900)}), period("2029-09-30", Statements{TotalDebt: f(200), Cash: f(20)}), period("2029-12-31", Statements{TotalDebt: f(debt), Cash: f(10)})}}
		if change != nil {
			change(d)
		}
		return d, checkDebtDrop(d)
	}
	for name, tc := range map[string]struct {
		debt   float64
		change func(*Dossier)
		want   string // debt, net debt, debt/FCF
	}{
		"half is believed":                    {100, nil, "100 - -"},
		"less is not":                         {99, nil, "200 190 4"},
		"paid down from cash":                 {40, func(d *Dossier) { d.Quarters[1].Statements.Cash = f(90) }, "40 - -"}, // 80 of a 160 fall
		"half paid from cash is not enough":   {40, func(d *Dossier) { d.Quarters[1].Statements.Cash = f(89) }, "200 190 4"},
		"the cash is not known":               {40, func(d *Dossier) { d.TTM.Statements.Cash = nil }, "200 200 4"},
		"no quarter with debt: the last year": {40, func(d *Dossier) { d.Quarters = d.Quarters[2:] }, "300 290 6"},
		"no free cash flow":                   {40, func(d *Dossier) { d.TTM.Statements.FCF = f(-1) }, "200 190 -"},
		"nothing to compare with":             {40, func(d *Dossier) { d.Quarters, d.Years = nil, nil }, "40 - -"},
		"never any debt":                      {0, func(d *Dossier) { d.Quarters, d.Years[0].Statements.TotalDebt = nil, f(0) }, "0 - -"},
	} {
		d, notes := at(tc.debt, tc.change)
		if got := val(d.TTM.Statements.TotalDebt) + " " + val(d.TTM.Statements.NetDebt) + " " + val(d.Ratios.DebtToFCF); got != tc.want || (len(notes) == 1) == strings.HasSuffix(tc.want, " - -") {
			t.Errorf("%s: %s, want %s (%q)", name, got, tc.want, notes)
		}
	}
	if d := (&Dossier{TTM: &Period{}}); checkDebtDrop(d) != nil || checkDebtDrop(&Dossier{}) != nil {
		t.Error("a debt nobody states")
	}
}

func TestASplitTheLedgerMissed(t *testing.T) {
	// 0.5 a quarter; the payments from 2029-06-01 on should have been 0.25 after a 2-for-1 split.
	d := payer(4, fourADay, 4, 4)
	note := UnsplitLedger(d, 2, "2029-06-01")
	h := d.Dividends
	if !strings.Contains(note, "3 payment(s) from 2029-06-01") || h.Payments[4].DPS != 0.5 || h.Payments[5].DPS != 0.25 || h.ByFY[0].Total != 2 || h.ByFY[1].Total != 1.25 || val(h.TTMPerShare) != "1.25" || val(h.Yield) != "6.25" || val(d.Ratios.DividendYield) != "6.25" || h.NoCutYears != 0 {
		t.Errorf("%q %s", note, yamlOf(t, h))
	}
	d = payer(4, fourADay[3:], 1, 4)
	d.Dividends.ByFY[0].Count = 1
	if UnsplitLedger(d, 2, "2028-01-01"); val(d.Dividends.ByFY[0].Normalised) != "1" || d.Dividends.ByFY[1].Normalised != nil || d.Dividends.ByFY[1].Total != 1 {
		t.Errorf("%+v", d.Dividends.ByFY)
	}
	for _, k := range []float64{0, 1} {
		if n := UnsplitLedger(payer(4, fourADay, 4, 4), k, ""); n != "" {
			t.Errorf("%v: %q", k, n)
		}
	}
	if UnsplitLedger(&Dossier{}, 2, "") != "" || UnsplitLedger(payer(4, fourADay, 4, 4), 2, "2030-01-01") != "" {
		t.Error("nothing to divide, and a note")
	}
}

func TestASpecialDividendLeavesTheYearTotals(t *testing.T) {
	dates := slices.Insert(slices.Clone(fourADay), 3, "2028-10-15")
	d := payer(4, dates, 5, 4)
	d.Dividends.Payments[3].DPS, d.Dividends.ByFY[0].Total, d.Dividends.ByFY[0].Normalised = 3, 5, f(4)
	restreak(d.Dividends)
	note := DropSpecials(d, []string{"2028-10-15", "2020-01-01"})
	h := d.Dividends
	if !strings.Contains(note, "2028-10-15 (3, FY2028)") || h.ByFY[0] != (FYTotal{FiscalYear: 2028, Total: 2, Count: 4, FullyPaid: true}) || val(h.CAGR1y) != "0" || h.NoCutYears != 1 || len(h.Payments) != 9 || val(h.TTMPerShare) != "2" {
		t.Errorf("%q %s", note, yamlOf(t, h))
	}
	if n := DropSpecials(d, []string{"2028-12-01"}); n == "" || val(h.ByFY[0].Normalised) != "2" || h.ByFY[0].Count != 3 {
		t.Errorf("%q %+v", n, h.ByFY[0])
	}
	one := payer(1, []string{"2028-05-20", "2029-05-20"}, 1, 1)
	if DropSpecials(one, []string{"2029-05-20"}) != "" || one.Dividends.ByFY[1].Total != 0.5 || DropSpecials(d, nil) != "" || DropSpecials(&Dossier{}, []string{"2028-10-15"}) != "" {
		t.Error("a year lost its only payment")
	}
}

func TestStreaksCountFullyPaidYearsInARow(t *testing.T) {
	run := func(total ...float64) string { // -x is a year not fully paid
		h := &DividendHistory{}
		for i, v := range total {
			h.ByFY = append(h.ByFY, FYTotal{FiscalYear: 2030 - len(total) + i, Total: max(v, -v), FullyPaid: v >= 0})
		}
		restreak(h)
		return fmt.Sprintf("%d %d %d | %s %s %s %s", h.PaymentYears, h.NoCutYears, h.IncreaseStreakYears, val(h.CAGR1y), val(h.CAGR3y), val(h.CAGR5y), val(h.CAGR10y))
	}
	for _, tc := range []struct {
		total []float64
		want  string
	}{
		{[]float64{1, 1.1}, "2 1 1 | 10 - - -"},
		{[]float64{1, 1.1, -0.3}, "2 1 1 | 10 - - -"}, // the running year does not count
		{[]float64{1000, 995}, "2 1 0 | -0.5 - - -"},  // half a percent is no cut
		{[]float64{1000, 994}, "2 0 0 | -0.6 - - -"},
		{[]float64{1000, 1000.9}, "2 1 0 | 0.09 - - -"}, // under a tenth of a percent is no rise
		{[]float64{1000, 1002}, "2 1 1 | 0.2 - - -"},
		{[]float64{1, 0, 1, 2}, "2 1 1 | 100 25.99 - -"},
		{[]float64{1, -1, 1, 1}, "2 1 0 | 0 0 - -"}, // a year not fully paid ends every run
		{[]float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 1024}, "11 10 10 | 10140 403.97 179.53 100"},
		{[]float64{0, 0}, "0 0 0 | - - - -"},
		{nil, "0 0 0 | - - - -"},
	} {
		if got := run(tc.total...); got != tc.want {
			t.Errorf("%v: %s, want %s", tc.total, got, tc.want)
		}
	}
}

func TestWhichVendorStreaksAreOnlyAtLeast(t *testing.T) {
	type y struct {
		total float64
		n     int
		full  bool
	}
	for name, tc := range map[string]struct {
		years []y // to 2029
		want  map[string]string
	}{
		"every run reaches the start":        {[]y{{1, 4, true}, {1.1, 4, true}, {1.2, 4, true}}, map[string]string{"payment": "reaches the start of the ledger, FY2027", "no_cut": "reaches the start of the ledger, FY2027", "increase": "reaches the start of the ledger, FY2027"}},
		"a partial year before the start":    {[]y{{0.5, 2, false}, {1, 4, true}, {1.1, 4, true}}, nil},
		"a cut is known":                     {[]y{{2, 4, true}, {1, 4, true}, {1.1, 4, true}}, map[string]string{"payment": "reaches the start of the ledger, FY2027"}},
		"a partial year inside":              {[]y{{1, 4, true}, {0.9, 3, false}, {1.1, 4, true}, {1.2, 4, true}}, map[string]string{"payment": "stops at FY2027, which is paid but not fully paid in the ledger", "no_cut": "stops at FY2027, which is paid but not fully paid in the ledger", "increase": "stops at FY2027, which is paid but not fully paid in the ledger"}},
		"a year with no payment inside":      {[]y{{1, 4, true}, {0, 0, false}, {1.1, 4, true}, {1.2, 4, true}}, nil},
		"a cut into a year of five":          {[]y{{1, 4, true}, {1.3, 5, true}, {1.1, 4, true}, {1.2, 4, true}}, map[string]string{"payment": "reaches the start of the ledger, FY2026", "no_cut": "stops at FY2027 with 5 payments (one across the fiscal-year end?)", "increase": "stops at FY2027 with 5 payments (one across the fiscal-year end?)"}},
		"a cut to a year of three":           {[]y{{1, 4, true}, {1.3, 4, true}, {0.9, 3, true}, {1.2, 4, true}}, map[string]string{"payment": "reaches the start of the ledger, FY2026", "no_cut": "stops at FY2028 with 3 payments (one across the fiscal-year end?)", "increase": "stops at FY2028 with 3 payments (one across the fiscal-year end?)"}},
		"the dividend's first year is short": {[]y{{0, 0, true}, {0.5, 2, true}, {0.4, 4, true}}, nil},
		"no full year":                       {[]y{{1, 4, false}}, nil},
	} {
		h := &DividendHistory{PaymentsPerYear: f(4)}
		for i, x := range tc.years {
			h.ByFY = append(h.ByFY, FYTotal{FiscalYear: 2030 - len(tc.years) + i, Total: x.total, Count: x.n, FullyPaid: x.full})
		}
		restreak(h)
		if got := StreakFloors(h); !maps.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	if StreakFloors(nil) != nil {
		t.Error("no history")
	}
}

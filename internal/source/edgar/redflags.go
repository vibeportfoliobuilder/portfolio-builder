package edgar

// redflags.go - the filings that matter when something goes wrong: the late-filing notice (Form
// 12b-25, filed as NT 10-K, NT 10-Q or NT 20-F) and the 8-K items that report trouble. A routine
// 8-K stream pushes these out of "the last five", so they are listed by what they are.

import (
	"slices"
	"sort"
	"strings"
	"time"
)

// The late-filing notices. sameForm keeps each apart from the report it announces.
const (
	FormNT10K = "NT 10-K"
	FormNT10Q = "NT 10-Q"
	FormNT20F = "NT 20-F"
)

// The flags a listed filing carries besides its red-flag item numbers.
const (
	FlagLateFiling = "late_filing"
	FlagAmendment  = "amendment"
)

// RedFlagItem is one 8-K item that reports trouble, with the meaning an agent cites.
type RedFlagItem struct {
	Item    string
	Meaning string
}

// RedFlagItems are the 8-K items that are red flags, in item order.
var RedFlagItems = []RedFlagItem{
	{"1.03", "bankruptcy or receivership"},
	{"2.06", "material impairment"},
	{"3.01", "delisting notice or failure to meet a listing standard"},
	{"4.01", "change of the certifying accountant"},
	{"4.02", "non-reliance on previously issued financial statements (a restatement)"},
	{"5.02", "departure or appointment of a director or officer"},
}

// RedFlagMeaning is the table's meaning for an item number.
func RedFlagMeaning(item string) (string, bool) {
	i := slices.IndexFunc(RedFlagItems, func(r RedFlagItem) bool { return r.Item == item })
	if i < 0 {
		return "", false
	}
	return RedFlagItems[i].Meaning, true
}

// RedFlags returns the red-flag item numbers among an 8-K's items ("4.02,9.01"), in the
// filing's order. EDGAR writes bare numbers; an "Item " prefix is tolerated.
func RedFlags(items string) []string {
	var out []string
	for it := range strings.SplitSeq(items, ",") {
		it = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(it), "Item "))
		if _, ok := RedFlagMeaning(it); ok && !slices.Contains(out, it) {
			out = append(out, it)
		}
	}
	return out
}

// IsLateNotice reports a late-filing notice (an NT form, amended or not).
func IsLateNotice(form string) bool {
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(form)), "NT ")
}

// IsAmendment reports an amended filing: EDGAR writes the suffix as "/A".
func IsAmendment(form string) bool {
	return strings.HasSuffix(strings.ToUpper(strings.TrimSpace(form)), "/A")
}

// Flags are what a listed filing carries: late_filing for an NT form, the red-flag items of an
// 8-K, amendment for an "/A". Nil for a routine filing.
func (f Filing) Flags() []string {
	var out []string
	if IsLateNotice(f.Form) {
		out = append(out, FlagLateFiling)
	}
	if sameForm(f.Form, Form8K) {
		out = append(out, RedFlags(f.Items)...)
	}
	if IsAmendment(f.Form) {
		out = append(out, FlagAmendment)
	}
	return out
}

// Since returns up to n filings of the forms filed on or after from, newest first.
func (s Submissions) Since(from time.Time, n int, forms ...string) []Filing {
	var out []Filing
	for _, f := range s.Rows() {
		if f.Filed.Before(from) || !slices.ContainsFunc(forms, func(w string) bool { return sameForm(f.Form, w) }) {
			continue
		}
		out = append(out, f)
		if len(out) == n {
			break
		}
	}
	return out
}

// RedFlag8Ks returns every 8-K filed on or after from that carries a red-flag item, newest first.
func (s Submissions) RedFlag8Ks(from time.Time) []Filing {
	var out []Filing
	for _, f := range s.Since(from, -1, Form8K) {
		if len(RedFlags(f.Items)) > 0 {
			out = append(out, f)
		}
	}
	return out
}

// MergeFilings joins lists into one, newest first, each accession once.
func MergeFilings(lists ...[]Filing) []Filing {
	var out []Filing
	seen := map[string]bool{}
	for _, l := range lists {
		for _, f := range l {
			if !seen[f.Accession] {
				seen[f.Accession] = true
				out = append(out, f)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Filed.After(out[j].Filed) })
	return out
}

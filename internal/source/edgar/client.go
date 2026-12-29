package edgar

// client.go - the two documents this package reads, and the one header that
// makes either of them answer.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/httpx"
)

// The two origins: www.sec.gov serves the ticker map and the documents,
// data.sec.gov the submissions index. Vars, so a test can redirect them.
const (
	WWWHost  = "www.sec.gov"
	DataHost = "data.sec.gov"
)

var (
	WWWBase  = "https://" + WWWHost
	DataBase = "https://" + DataHost
)

// DefaultPace is the SEC's published ten a second plus 15%. It held 2,608
// requests over five minutes without a refusal, measured 2026-10-04.
const DefaultPace = 115 * time.Millisecond

// UserAgentEnv lets an operator put their own name and address in the header
// the SEC's fair-use policy asks for.
const UserAgentEnv = "SEC_USER_AGENT"

// defaultUserAgent is what the header says when the environment says nothing.
// Probed 2026-08-25: it must carry an @-shaped token, and one naming github.com is 403.
const defaultUserAgent = "portfolio-builder/1.0 (unset-contact@portfolio-builder.invalid)"

// ErrNotARegistrant means the SEC's ticker map does not carry this symbol - a
// sentinel, because a European line files with its own regulator.
var ErrNotARegistrant = errors.New("edgar: not in the SEC's ticker map")

// Client is one run's access to EDGAR. The ticker map is fetched at most once
// and held for the life of the client: it is one 800 KB document for the market.
type Client struct {
	HC        *http.Client
	Pacer     *httpx.Pacer
	UserAgent string

	// Backoff is this client's retry schedule: the wait before each retry, and by
	// its length how many there are. nil is httpx.DefaultBackoff().
	Backoff []time.Duration

	// Docs caches filing documents (a Form 4's XML) across runs; nil asks every time.
	Docs DocCache

	tickersOnce sync.Once
	tickers     map[string]Registrant
	tickersErr  error
}

// New returns a client with this package's pacing and header.
func New(hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{HC: hc, Pacer: httpx.NewPacer(DefaultPace), UserAgent: userAgent()}
}

func userAgent() string {
	if s := strings.TrimSpace(os.Getenv(UserAgentEnv)); s != "" {
		return s
	}
	return defaultUserAgent
}

// get reads one JSON document, through the pacer and with the required header.
// No conditional GET or cache: this package asks for each document once a run.
func (c *Client) get(ctx context.Context, url string, into any) error {
	b, err := c.fetch(ctx, url)
	if err != nil {
		return err
	}
	return decodeJSON(b, url, into)
}

// decodeJSON names the document in the error, which is the whole difference
// between a decode failure a reader can chase and one they cannot.
func decodeJSON(b []byte, url string, into any) error {
	if err := json.Unmarshal(b, into); err != nil {
		return fmt.Errorf("edgar: %s: %w", url, err)
	}
	return nil
}

// Registrant is who the SEC's ticker map says holds a symbol, which is a US
// listing's holder and may be nobody a European line with that symbol knows.
type Registrant struct {
	CIK  int
	Name string
}

// CIK resolves a ticker to its central index key. See Registrant.
func (c *Client) CIK(ctx context.Context, ticker string) (int, error) {
	r, err := c.Registrant(ctx, ticker)
	return r.CIK, err
}

// Registrant resolves a ticker. The SEC's file is keyed by row number, so it is
// inverted once, and a dot is accepted for a class separator.
func (c *Client) Registrant(ctx context.Context, ticker string) (Registrant, error) {
	c.tickersOnce.Do(func() { c.tickers, c.tickersErr = c.loadTickers(ctx) })
	if c.tickersErr != nil {
		return Registrant{}, c.tickersErr
	}
	for _, k := range tickerSpellings(ticker) {
		if r, ok := c.tickers[k]; ok {
			return r, nil
		}
	}
	return Registrant{}, fmt.Errorf("%w: %s", ErrNotARegistrant, strings.ToUpper(ticker))
}

// tickerSpellings is the ticker as this program writes it and as the SEC writes
// it, both tried because the class separator is the only thing that differs.
func tickerSpellings(t string) []string {
	up := strings.ToUpper(strings.TrimSpace(t))
	out := []string{up}
	if strings.ContainsAny(up, ".-") {
		out = append(out, strings.ReplaceAll(up, ".", "-"), strings.ReplaceAll(up, "-", "."))
	}
	return out
}

func (c *Client) loadTickers(ctx context.Context) (map[string]Registrant, error) {
	var raw map[string]struct {
		CIK    int    `json:"cik_str"`
		Ticker string `json:"ticker"`
		Title  string `json:"title"`
	}
	if err := c.get(ctx, WWWBase+"/files/company_tickers.json", &raw); err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, errors.New("edgar: company_tickers.json carried no rows")
	}
	out := make(map[string]Registrant, len(raw))
	for _, r := range raw {
		if r.Ticker != "" {
			out[strings.ToUpper(r.Ticker)] = Registrant{CIK: r.CIK, Name: r.Title}
		}
	}
	return out, nil
}

// Submissions reads one company's filing index. Only the `recent` block: it
// holds the last thousand filings, years past the latest 10-K and proxy.
func (c *Client) Submissions(ctx context.Context, cik int) (Submissions, error) {
	var s Submissions
	url := fmt.Sprintf("%s/submissions/CIK%010d.json", DataBase, cik)
	if err := c.get(ctx, url, &s); err != nil {
		return Submissions{}, err
	}
	s.CIK = cik
	return s, nil
}

// Resolve finds a line's filer by its ticker and its name, so a foreign private issuer (a 20-F
// or 40-F filer) is found whatever its ISIN says. The ticker's registrant wins when the names
// agree or no name is given. A ticker held by a company of another name, or no ticker at all, falls
// back to the one registrant whose name is the same company (SameCompany). A holder whose name only
// opens like the line's (a broker's shortened "Lockheed") is taken, said so in how, unless another
// registrant has the line's exact name: PRUDENTIAL PLC is not the PRU of PRUDENTIAL FINANCIAL. A
// ticker whose holder is another company is refused: a symbol abroad can be a US company's too.
func (c *Client) Resolve(ctx context.Context, ticker, name string) (r Registrant, how string, err error) {
	r, err = c.Registrant(ctx, ticker)
	if err != nil && !errors.Is(err, ErrNotARegistrant) {
		return Registrant{}, "", err
	}
	if err == nil && (strings.TrimSpace(name) == "" || SameCompany(name, r.Name)) {
		return r, "ticker", nil
	}
	opens := err == nil && namePrefix(name, r.Name)
	byName, nerr := c.byName(name)
	switch {
	case nerr == nil && (!opens || slices.Equal(nameWords(name), nameWords(byName.Name))):
		return byName, "name", nil
	case opens:
		return r, "ticker (the SEC's name " + r.Name + " opens like " + strings.TrimSpace(name) + ")", nil
	case err == nil:
		return Registrant{}, "", fmt.Errorf("%w: %s (the symbol is %s's; no SEC registrant named like %q)", ErrNotARegistrant, strings.ToUpper(strings.TrimSpace(ticker)), r.Name, strings.TrimSpace(name))
	}
	return Registrant{}, "", fmt.Errorf("%w: %s (%s)", ErrNotARegistrant, strings.ToUpper(strings.TrimSpace(ticker)), nerr)
}

// byName is the one registrant (by CIK) whose name is the same company as name.
func (c *Client) byName(name string) (Registrant, error) {
	if strings.TrimSpace(name) == "" {
		return Registrant{}, errors.New("no name to match")
	}
	found := map[int]Registrant{}
	for _, r := range c.tickers {
		if SameCompany(name, r.Name) {
			found[r.CIK] = r
		}
	}
	switch len(found) {
	case 0:
		return Registrant{}, fmt.Errorf("no registrant named like %q", name)
	case 1:
		for _, r := range found {
			return r, nil
		}
	}
	return Registrant{}, fmt.Errorf("%d registrants are named like %q", len(found), name)
}

package pbcli

// epquota.go - the Eulerpool request quota on the command line: the budget flags (--max-requests,
// --reserve), the quota every Eulerpool command reports, the files a plan limit leaves in place,
// and pb ep quota.

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

// epLimits are the caps on one run's Eulerpool requests.
type epLimits struct {
	maxRequests int64
	reserve     int
}

// defaultReserve is the margin --reserve keeps by default: the vendor's portal and its headers
// have disagreed on usage, so the last requests of a month are not counted on.
const defaultReserve = 50

// maxRequestsEnv sets --max-requests when the flag is not given.
const maxRequestsEnv = "PB_EP_MAX_REQUESTS"

// quotaNote goes with every quota figure pb shows.
const quotaNote = "the vendor's X-RateLimit headers, which the API enforces; the account portal may count differently"

func addEPLimitFlags(fs *pflag.FlagSet, l *epLimits) {
	fs.Int64Var(&l.maxRequests, "max-requests", 0, "network requests this run may make, retries included (0: no cap; env "+maxRequestsEnv+")")
	fs.IntVar(&l.reserve, "reserve", defaultReserve, "stop once the last known remaining quota is at or below N (-1: off)")
}

// epClient builds the Eulerpool client with its disk cache, the last known quota and the run's caps.
func (e *env) epClient() (*eulerpool.Client, error) {
	c, err := eulerpool.NewClient()
	if err != nil {
		return nil, err
	}
	if d, err := eulerpool.DefaultCacheDir(); err == nil {
		c.Cache = eulerpool.NewDiskCache(d)
		c.QuotaPath = filepath.Join(d, eulerpool.QuotaFile)
		if q, ok := eulerpool.LoadQuota(c.QuotaPath); ok {
			c.SetQuota(q)
		}
	}
	c.MaxRequests = e.ep.maxRequests
	if c.MaxRequests == 0 {
		if n, err := strconv.ParseInt(strings.TrimSpace(os.Getenv(maxRequestsEnv)), 10, 64); err == nil && n > 0 {
			c.MaxRequests = n
		}
	}
	c.Reserve = e.ep.reserve
	return c, nil
}

// quotaView is a quota as pb prints it.
type quotaView struct {
	Limit     int    `json:"limit,omitempty"`
	Remaining int    `json:"remaining"`
	Reset     string `json:"reset,omitempty"`
	Window    string `json:"window,omitempty"`
	AsOf      string `json:"as_of"`
}

func viewQuota(q eulerpool.Quota) quotaView {
	v := quotaView{Limit: q.Limit, Remaining: q.Remaining, Window: q.Window, AsOf: q.AsOf.UTC().Format(time.RFC3339)}
	if !q.Reset.IsZero() {
		v.Reset = q.Reset.UTC().Format(time.RFC3339)
	}
	return v
}

// epTally adds the requests made and the last known quota to a command's report, and keeps the
// quota for the next run.
func epTally(cl *eulerpool.Client, out map[string]any) map[string]any {
	out["requests"] = cl.Requests()
	if q, ok := cl.Quota(); ok {
		out["quota"] = viewQuota(q)
	}
	if err := cl.SaveQuota(); err != nil {
		out["quota_error"] = err.Error()
	}
	return out
}

// estimateReport is what --estimate prints: the routes the command would ask for, against the quota.
func estimateReport(cl *eulerpool.Client) map[string]any {
	out := map[string]any{"would_request": cl.WouldRequest()}
	if q, ok := cl.Quota(); ok {
		out["quota"] = viewQuota(q)
		if q.Current(time.Now()) && cl.WouldRequest() > q.Remaining-max(cl.Reserve, 0) {
			out["over_quota"] = true
		}
	}
	return out
}

// keptNote is the result line for a file a plan limit left in place: why, and the date of the data
// kept ("" when there was no file and none was written).
func (e *env) keptNote(err error, parts ...string) (note, kept string) {
	head := eulerpool.LimitHeadline(err)
	var doc struct {
		AsOf string `yaml:"as_of"`
	}
	ok, rerr := e.readYAML(&doc, parts...)
	if !ok || rerr != nil {
		return head + "; no file written", ""
	}
	return head + "; kept the file from " + cmp.Or(doc.AsOf, "an unknown date"), e.path(parts...)
}

func epQuotaCmd(e *env) *cobra.Command {
	var live bool
	c := &cobra.Command{
		Use:   "quota [--live]",
		Short: "The last known Eulerpool request quota (free), or a fresh one for one request (--live)",
		Long: `Prints the quota the last Eulerpool command saw in the vendor's X-RateLimit-* headers (limit, remaining,
the reset as a UTC time, the window) with its age, kept in os.UserCacheDir()/pb/eulerpool/quota.json. It costs
no request. --live spends one request on a small route to read the headers now.
The headers are what the API enforces; the account portal may count differently. Every Eulerpool command
reports the same "quota" block next to "requests".
Examples:
  pb ep quota
  pb ep quota --live`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if live {
				return e.liveQuota(cmd.Context())
			}
			d, err := eulerpool.DefaultCacheDir()
			if err != nil {
				return err
			}
			q, ok := eulerpool.LoadQuota(filepath.Join(d, eulerpool.QuotaFile))
			if !ok {
				return e.printJSON(map[string]any{"quota": nil, "note": "no quota seen yet: run any pb ep command, or pb ep quota --live (one request)"})
			}
			return e.printJSON(quotaReport(q, e.now()))
		},
	}
	c.Flags().BoolVar(&live, "live", false, "spend one request to read the quota now")
	return c
}

// quotaReport is pb ep quota's answer: the quota, its age, and whether it still applies.
func quotaReport(q eulerpool.Quota, now time.Time) map[string]any {
	age := now.Sub(q.AsOf).Round(time.Minute)
	out := map[string]any{"quota": viewQuota(q), "age": age.String(), "note": quotaNote}
	if !q.Current(now) {
		out["reset_passed"] = true
		out["note"] = "the reset has passed since this was seen, so the count is from the previous window; " + quotaNote
	}
	return out
}

// liveQuota spends one uncached request on a small route (the latest ECB key rate) to read the headers.
func (e *env) liveQuota(ctx context.Context) error {
	cl, err := e.epClient()
	if err != nil {
		return err
	}
	cl.Reserve = -1 // a fresh answer, even with little left
	ferr := cl.ProbeQuota(ctx)
	q, ok := cl.Quota()
	if err := cl.SaveQuota(); err != nil {
		return err
	}
	out := map[string]any{"requests": cl.Requests()}
	if ok {
		for k, v := range quotaReport(q, e.now()) {
			out[k] = v
		}
	} else {
		out["quota"] = nil
		out["note"] = "the response carried no quota headers"
	}
	if ferr != nil {
		out["error"] = ferr.Error()
		if eulerpool.Limited(ferr) {
			out["rate_limited"] = true
		}
	}
	return e.printJSON(out)
}

package pbcli

// epquota.go - the Eulerpool request quota on the command line: the budget flags (--max-requests,
// --reserve), the quota every Eulerpool command reports, the files a plan limit leaves in place,
// and pb ep quota.

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/vibeportfoliobuilder/portfolio-builder/internal/pack"
	"github.com/vibeportfoliobuilder/portfolio-builder/internal/source/eulerpool"
)

// epLimits are the caps on one run's Eulerpool requests and its cache lifetimes. The ones a flag may
// leave unset fall back to the environment, then data/config.yaml's eulerpool block (epSettings).
type epLimits struct {
	maxRequests int64
	reserve     optInt
	dailyLimit  optInt
	maxAgeDays  optInt
}

// defaultReserve is the margin --reserve keeps when neither the flag, PB_EP_RESERVE nor
// data/config.yaml sets one: the vendor's portal and its headers have disagreed on usage, so the
// last requests of a month are not counted on.
const defaultReserve = 50

// maxRequestsEnv sets --max-requests when the flag is not given.
const maxRequestsEnv = "PB_EP_MAX_REQUESTS"

// reserveEnv and dailyLimitEnv set --reserve and --daily-limit when the flag is not given; each
// beats data/config.yaml's eulerpool block.
const (
	reserveEnv    = "PB_EP_RESERVE"
	dailyLimitEnv = "PB_EP_DAILY_LIMIT"
)

// quotaNote goes with every quota figure pb shows.
const quotaNote = "the vendor's X-RateLimit headers, which the API enforces; the account portal may count differently"

// todayNote goes with every count of the day.
const todayNote = "counted here: another tool on the same key is not seen"

// optInt is an int flag that knows whether it was given, so an unset one can fall back.
type optInt struct {
	v   int
	set bool
}

func (o *optInt) String() string {
	if !o.set {
		return ""
	}
	return strconv.Itoa(o.v)
}

func (o *optInt) Set(s string) error {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return fmt.Errorf("not a whole number: %q", s)
	}
	o.v, o.set = n, true
	return nil
}

func (o *optInt) Type() string { return "int" }

func addEPLimitFlags(fs *pflag.FlagSet, l *epLimits) {
	fs.Int64Var(&l.maxRequests, "max-requests", 0, "network requests this run may make, retries included (0: no cap; env "+maxRequestsEnv+")")
	fs.Var(&l.reserve, "reserve", "stop once the last known remaining quota is at or below N; 0 spends to the last request, -1 turns it off (default: env "+reserveEnv+", else data/config.yaml eulerpool.reserve, else 50)")
	fs.Var(&l.dailyLimit, "daily-limit", "refuse a request once this machine counted N today, UTC, retries included; 0: no cap (default: env "+dailyLimitEnv+", else data/config.yaml eulerpool.daily_limit, else none)")
	fs.Var(&l.maxAgeDays, "max-age", "for this run, a cached answer older than D days is asked again and a younger one answers, whatever its route (0: ask everything again; default: the cache lifetimes)")
}

// epSetting is one resolved setting and where it came from.
type epSetting struct {
	Value int    `json:"value" yaml:"value"`
	From  string `json:"from" yaml:"from"`
}

// epSettings are the Eulerpool settings in force: a flag beats the environment, which beats
// data/config.yaml's eulerpool block, which beats pb's default. DailyLimit is absent when no cap is set.
type epSettings struct {
	Reserve       epSetting  `json:"reserve" yaml:"reserve"`
	DailyLimit    *epSetting `json:"daily_limit,omitempty" yaml:"daily_limit,omitempty"`
	QuoteHours    epSetting  `json:"quote_hours" yaml:"quote_hours"`
	FundamentDays epSetting  `json:"fundament_days" yaml:"fundament_days"`
	MaxAgeDays    epSetting  `json:"max_age_days" yaml:"max_age_days"`
}

const fromConfig = "data/config.yaml eulerpool."

// resolveEP reads the settings from the flags in l (nil: none given), the environment and the
// active config.
func resolveEP(l *epLimits) (epSettings, error) {
	cfg := pack.Active().Eulerpool
	pick := func(flag *optInt, flagName, envName string, conf *int, key string, def int) (epSetting, bool, error) {
		if flag != nil && flag.set {
			return epSetting{flag.v, "flag --" + flagName}, true, nil
		}
		if envName != "" {
			if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
				n, err := strconv.Atoi(v)
				if err != nil {
					return epSetting{}, false, fmt.Errorf("%s=%q: not a whole number", envName, v)
				}
				return epSetting{n, "env " + envName}, true, nil
			}
		}
		if conf != nil {
			return epSetting{*conf, fromConfig + key}, true, nil
		}
		return epSetting{def, "default"}, false, nil
	}
	var st epSettings
	var flags epLimits
	if l != nil {
		flags = *l
	}
	var err error
	if st.Reserve, _, err = pick(&flags.reserve, "reserve", reserveEnv, cfg.Reserve, "reserve", defaultReserve); err != nil {
		return st, err
	}
	if st.Reserve.Value < -1 {
		return st, fmt.Errorf("the reserve (%s) is %d; it must be -1 or more", st.Reserve.From, st.Reserve.Value)
	}
	dl, ok, err := pick(&flags.dailyLimit, "daily-limit", dailyLimitEnv, cfg.DailyLimit, "daily_limit", 0)
	if err != nil {
		return st, err
	}
	if dl.Value < 0 {
		return st, fmt.Errorf("the daily limit (%s) is %d; it must be 0 (no cap) or more", dl.From, dl.Value)
	}
	if ok && dl.Value > 0 {
		st.DailyLimit = &dl
	}
	st.QuoteHours, _, _ = pick(nil, "", "", cfg.Cache.QuoteHours, "cache.quote_hours", int(eulerpool.TTLQuote/time.Hour))
	st.FundamentDays, _, _ = pick(nil, "", "", cfg.Cache.FundamentDays, "cache.fundament_days", int(eulerpool.TTLFundament/(24*time.Hour)))
	st.MaxAgeDays, _, _ = pick(nil, "", "", cfg.Cache.MaxAgeDays, "cache.max_age_days", int(eulerpool.DefaultCacheMaxAge/(24*time.Hour)))
	return st, nil
}

// epClient builds the Eulerpool client with its disk cache, the kept quota and day's count, the
// run's caps and the cache lifetimes.
func (e *env) epClient() (*eulerpool.Client, error) {
	st, err := resolveEP(&e.ep)
	if err != nil {
		return nil, err
	}
	c, err := eulerpool.NewClient()
	if err != nil {
		return nil, err
	}
	if d, err := eulerpool.DefaultCacheDir(); err == nil {
		dc := eulerpool.NewDiskCache(d)
		dc.MaxAge = time.Duration(st.MaxAgeDays.Value) * 24 * time.Hour
		c.Cache = dc
		c.QuotaPath = filepath.Join(d, eulerpool.QuotaFile)
		if s, ok := eulerpool.LoadState(c.QuotaPath); ok {
			c.SetState(s)
		}
	}
	c.MaxRequests = e.ep.maxRequests
	if c.MaxRequests == 0 {
		if n, err := strconv.ParseInt(strings.TrimSpace(os.Getenv(maxRequestsEnv)), 10, 64); err == nil && n > 0 {
			c.MaxRequests = n
		}
	}
	c.Reserve = st.Reserve.Value
	if st.DailyLimit != nil {
		c.DailyLimit = st.DailyLimit.Value
	}
	c.Lifetimes = eulerpool.Lifetimes{Quote: time.Duration(st.QuoteHours.Value) * time.Hour, Fundament: time.Duration(st.FundamentDays.Value) * 24 * time.Hour}
	if e.ep.maxAgeDays.set {
		if e.ep.maxAgeDays.v < 0 {
			return nil, fmt.Errorf("--max-age is %d; it must be 0 or more days", e.ep.maxAgeDays.v)
		}
		d := time.Duration(e.ep.maxAgeDays.v) * 24 * time.Hour
		c.MaxAge = &d
	}
	return c, nil
}

// todayView is the day's count as pb prints it: the requests counted on this machine on the UTC
// date, against the daily limit when one is set, and when the day resets.
type todayView struct {
	Date       string `json:"date" yaml:"date"`
	Requests   int    `json:"requests" yaml:"requests"`
	DailyLimit int    `json:"daily_limit,omitempty" yaml:"daily_limit,omitempty"`
	Room       *int   `json:"room,omitempty" yaml:"room,omitempty"`
	Resets     string `json:"resets" yaml:"resets"`
	Line       string `json:"line" yaml:"line"`
	// VendorRefused is when the vendor last refused today's requests (its daily limit), if it did.
	VendorRefused string `json:"vendor_refused,omitempty" yaml:"vendor_refused,omitempty"`
}

func viewToday(d eulerpool.DayCount, limit int, ref *eulerpool.Refusal, now time.Time) todayView {
	v := todayView{Date: d.Date, Requests: d.Count, Resets: eulerpool.NextUTCDay(now).Format(time.RFC3339)}
	if limit > 0 {
		room := max(limit-d.Count, 0)
		v.DailyLimit, v.Room = limit, &room
		v.Line = fmt.Sprintf("today %d of %d (%s)", d.Count, limit, todayNote)
	} else {
		v.Line = fmt.Sprintf("today %d, no daily limit set (%s)", d.Count, todayNote)
	}
	if ref != nil && ref.Window == eulerpool.WindowDaily && ref.Today(now) {
		v.VendorRefused = ref.At.UTC().Format(time.RFC3339)
		if v.Room != nil {
			*v.Room = 0 // the vendor's refusal outranks this machine's count
		}
		v.Line += "; the vendor refused at " + ref.At.UTC().Format("15:04") + " UTC: the daily limit is used up, " + eulerpool.DailyReset(now)
	}
	return v
}

// clientToday is the client's day as pb prints it.
func clientToday(cl *eulerpool.Client) todayView {
	return viewToday(cl.Today(), cl.DailyLimit, cl.LastRefusal(), clientNow(cl))
}

func clientNow(cl *eulerpool.Client) time.Time {
	if cl.Now != nil {
		return cl.Now()
	}
	return time.Now()
}

// quotaView is a quota as pb prints it.
type quotaView struct {
	Limit     int    `json:"limit,omitempty" yaml:"limit,omitempty"`
	Remaining int    `json:"remaining" yaml:"remaining"`
	Reset     string `json:"reset,omitempty" yaml:"reset,omitempty"`
	Window    string `json:"window,omitempty" yaml:"window,omitempty"`
	AsOf      string `json:"as_of" yaml:"as_of"`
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
	out["today"] = clientToday(cl)
	if err := cl.SaveQuota(); err != nil {
		out["quota_error"] = err.Error()
	}
	return out
}

// estimateReport is what --estimate prints: the routes the command would ask for, against the quota.
func estimateReport(cl *eulerpool.Client) map[string]any {
	would := cl.WouldRequest()
	out := map[string]any{"would_request": would}
	if q, ok := cl.Quota(); ok {
		out["quota"] = viewQuota(q)
		if q.Current(time.Now()) && would > q.Remaining-max(cl.Reserve, 0) {
			out["over_quota"] = true
		}
	}
	t := clientToday(cl)
	out["today"] = t
	if cl.DailyLimit > 0 {
		// A step bigger than today's room runs over several days: the same command each day.
		out["days_at_daily_limit"] = (would + cl.DailyLimit - 1) / cl.DailyLimit
		out["today_room"] = *t.Room
		if would > *t.Room {
			out["over_today"] = true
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
		Short: "Eulerpool's request quota: the month (the vendor's headers) and today (counted here), free; or fresh for one request (--live)",
		Long: `Prints both windows, kept in os.UserCacheDir()/pb/eulerpool/quota.json. It costs no request.
  quota         the month, as the last Eulerpool command saw it in the vendor's X-RateLimit-* headers
                (limit, remaining, the reset as a UTC time, the window) with its age. The headers are what
                the API enforces; the account portal may count differently.
  today         this machine's network requests on the UTC date, retries included (another tool on the same
                key is not seen), against the daily limit when one is set (--daily-limit, env
                PB_EP_DAILY_LIMIT, or data/config.yaml eulerpool.daily_limit), its room, and the reset
                (00:00 UTC). At the limit every Eulerpool command refuses itself (a budget error) before
                asking; a daily refusal from the vendor stops every command until the reset.
  last_refusal  the latest quota refusal (429) as the classifier read it: when, the window (daily|monthly),
                the rule that classified it (code, limit_usage, remaining_0, retry_after, same_body) and the
                body's machine fields (code, limit, usage, plan). Never the key or the message text; it is
                kept so a later session can check the classifier against what the vendor really sent.
--live spends one request on a small route to read the headers now. Every Eulerpool command reports the
same "quota" and "today" blocks next to "requests".
Examples:
  pb ep quota
  pb ep quota --live`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if live {
				return e.liveQuota(cmd.Context())
			}
			set, err := resolveEP(&e.ep)
			if err != nil {
				return err
			}
			d, err := eulerpool.DefaultCacheDir()
			if err != nil {
				return err
			}
			st, _ := eulerpool.LoadState(filepath.Join(d, eulerpool.QuotaFile))
			now := e.now()
			out := map[string]any{"quota": nil, "note": "no quota seen yet: run any pb ep command, or pb ep quota --live (one request)"}
			if !st.AsOf.IsZero() {
				out = quotaReport(st.Quota, now)
			}
			day := eulerpool.DayCount{Date: now.UTC().Format("2006-01-02")}
			if st.Today != nil && st.Today.Date == day.Date {
				day.Count = st.Today.Count
			}
			limit := 0
			if set.DailyLimit != nil {
				limit = set.DailyLimit.Value
			}
			out["today"] = viewToday(day, limit, st.LastRefusal, now)
			if st.LastRefusal != nil {
				out["last_refusal"] = st.LastRefusal
			}
			return e.printJSON(out)
		},
	}
	c.Flags().BoolVar(&live, "live", false, "spend one request to read the quota now")
	return c
}

// quotaReport is pb ep quota's answer for the month: the quota, its age, and whether it still applies.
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
	out["today"] = clientToday(cl)
	if r := cl.LastRefusal(); r != nil {
		out["last_refusal"] = r
	}
	if ferr != nil {
		out["error"] = ferr.Error()
		if eulerpool.Limited(ferr) {
			out["rate_limited"] = true
		}
	}
	return e.printJSON(out)
}

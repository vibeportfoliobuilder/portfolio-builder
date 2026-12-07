# The human view: sources and schema

Used by /portfolio-run step 2 for each stock with no current `data/stocks/<T>/human_view.yaml`, and
each fund with no current `data/etfs/<T>/human_view.yaml` (see "Funds" below).

House rule 2: moat and fair value come from human analysts. In this order:
1. a research connector's sync, if one is installed;
2. a file the investor fills;
3. the cited web fallback: `./pb search "<company> economic moat fair value" --ticker <T>`, open the best hit with `./pb fetch-url <url> --ticker <T>`, and write the file from it with the date, `source` (the publisher), `source_url` and a `summary` of two or three sentences in your own words. Never copy the publisher's paragraphs, and never write a figure the page does not state;
4. none found: no file. The agents write "no human view" (DATA UNAVAILABLE).

The schema (`pb derive` and the agents read these keys; leave out what the source does not state):
```yaml
as_of: "<date read>"
source: <the research house or "investor">
source_url: <link, for a web source>
covered: true                 # a human analyst states the moat or fair value; false for a model-only rating
rating: <the house's own overall label, as stated>
moat: Wide | Narrow | None
moat_trend: Positive | Stable | Negative
fair_value: <number>
fair_value_currency: <ISO code; GBX, ZAc and ILA are read as cents>
fair_value_as_of: "<date>"
uncertainty: Low | Medium | High | Very High
capital_allocation: <the house's rating of management's capital allocation, as stated>   # the CEO filter reads it
bull_case: [<point>, …]        # in your own words
bear_case: [<point>, …]
summary: <two or three sentences in your own words>
```
A file with no `covered` key counts as covered when it states a moat or a fair value.

## Funds
A fund has no moat or fair value, so its view has its own block, `fund:`, in
`data/etfs/<T>/human_view.yaml`. Sources, in order: a research connector's sync; a file the
investor fills; else none. There is no web fallback for a fund unless the page states the rating,
its date and the analyst house (then cite it as for a stock: `source_url` and a summary in your own
words).
```yaml
as_of: "<date read>"
source: <the research house or "investor">
covered: true | false          # true: an analyst set the rating; false: the house's model did
coverage: analyst | quantitative
quantitative:                  # only for a model's rating, as for stocks
  rating: <the model's rating>
  note: <that it is the model's, as the house says>
fund:                          # filled either way: a model's rating has pillars too
  medalist: <the overall rating, as stated>
  medalist_as_of: "<date>"
  people: <pillar, as stated>
  process: <pillar>
  parent: <pillar>
  star_rating: <1-5>
  category: <the house's category>
  category_index: <the category's index>
  sustainability: <as stated>
commentary:                    # a model's text keeps its title, which ends "(<house>'s model)"
- {title: <as stated>, text: <your own short summary>}
```
`covered` keeps its meaning: an analyst, not a model, set the rating. A fund file is covered only
when it says `covered: true` (a fund rating alone never implies an analyst). A model's rating is the
common case: the agents call it a "model rating", cite it as such and never drop the fund for
lacking a human view. Pillars are often inherited from an analyst-covered share class of the same
fund; keep them as stated. Read a column across the watchlist with
`./pb get --watchlist human_view.yaml covered fund.medalist --md` (a stock shows "–").

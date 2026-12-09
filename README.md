# Scouty

Jay's deal scout for juneserver. It checks deal sites every Friday evening and Saturday morning, and every 3 hours during sale events. Each deal gets a score, and the best ones go to the **Scouty** Bark group as one digest per run. During events, watch-list hits are also sent right away.

Forked from [Kramerbot](https://github.com/intothevoid/kramerbot) (MIT). Scouty keeps its idea of pluggable scrapers, SQLite deal history, vote thresholds and keyword watching. The Telegram bot, the Australian sources (OzBargain, Amazon AU via CamelCamelCamel), the React UI and the multi-user accounts are gone. The watch-list rules follow [Deals-Scraper](https://github.com/JustSxm/Deals-Scraper): keywords, words to exclude, and a min/max price per item.

## Report page

Port 8106, on the Tailscale hostname or the LAN IP set in `.env`.

It binds only to the addresses in `.env` (`BIND_HOSTS`: localhost, LAN and Tailscale IPs; copy `env.example` to start) on port 8106 (host networking, never 0.0.0.0, no port forwards). The page lists watch-list hits first, then hot deals, then source health. Each deal shows its price, the list price, the real % off, votes, its 90-day low before this run, and flags for likely price errors and fake sales. Each deal has **Open**, **Mute** and **Bought** buttons. Tabs: Past reports, Watch list (edit, mute, mark bought, undo mutes) and Events.

`GET /api/stats` returns a small JSON summary of the latest run, for the Homepage tile:

```json
{"report": 10, "last_run": "Wed 3:59 PM", "deals": 33, "watch_hits": 3, "hot": 30}
```

`deals` is the number of deals kept (watch-list hits plus hot deals), and `last_run` is in Scouty's timezone. Before the first run it returns `"last_run": "never"` with zeros. `GET /healthz` returns `ok`.

## Editing

- **Watch list:** use the Watch list tab, or edit `data/watchlist.yaml`. It's re-read every run, so no restart. On first start it's copied from `watchlist.default.yaml`.
- **Sale-event calendar:** edit `events.yaml`. It's re-read every minute. Dates marked *estimate* (Prime Day, Prime Big Deal Days, Super Bowl) move every year; fix them when they're announced, and add next year's events as each year ends.
- **Schedule, categories, scoring:** edit `config.yaml`, then run `docker compose restart scouty`.

## Sources

| Source | Status |
|---|---|
| Slickdeals (Frontpage + Popular RSS, plus each thread page for final/list price, category, expiry) | Works |
| DealNews RSS (price, retailer, category; "$X off" gives the list price; links to the DealNews page) | Works |
| Ben's Bargains RSS (price and store from the title; store link from the post) | Works; Cloudflare guards parts of the site, so it may break now and then |
| DealCatcher RSS (store and price from the title; links to the DealCatcher page) | Works |
| 9to5Toys RSS (deal posts only; store link from the post, short affiliate links followed to the store) | Works |
| eBay Deals page | Works |
| Brad's Deals, TechBargains, Hip2Save, Dealmoon, DealsPlus | Not used (checked 2026-12-09): Brad's Deals serves a JavaScript check page; TechBargains' and Hip2Save's terms forbid robots and scraping; Dealmoon blocks juneserver (403); DealsPlus doesn't connect |
| r/buildapcsales, r/deals, r/GameDeals | Off: needs an approved Reddit API key (see TODO) |
| Amazon Today's Deals / Lightning, Woot, Best Buy, Walmart, Target, Newegg | Not built: blocked or JavaScript-only (see `config.yaml` → `not_built`) |

When a source breaks, Scouty sends one "<source> is broken" alert with the reason. It sends one "works again" alert when the source recovers. The source also shows as broken in each digest and on the page. The other sources keep running.

Slickdeals hides store links behind its own click tracker, which refuses bots. So a Slickdeals deal links to the plain store URL when the post spells one out, and otherwise to the Slickdeals thread. All other links have affiliate redirects unwrapped and tracking parameters removed. Amazon and eBay links are cut down to `/dp/<ASIN>` and `/itm/<id>`.

## Scoring

Score is 0–100:

- Real % off from the list price: up to 45 points.
- Votes on deal sites: up to 30, full at 25 votes (Kramerbot's "super deal" bar). Deals from the editor-picked RSS feeds (DealNews, Ben's Bargains, DealCatcher, 9to5Toys) have no votes, so they count as 10 votes (12 points), like a modestly upvoted Slickdeals deal (`editor_pick_votes` in `config.yaml`).
- Price history: 25 if this is the lowest price Scouty has seen in 90 days, 10 if it's never been seen, and −20 if it's more than 10% above the 90-day low. A "sale" priced above a recent low is flagged as a fake sale.
- Likely price errors (≥85% off a $50+ list price, or "price error" in the title) get +10 and always show.
- The same deal posted on several sites is merged into one entry that lists every site, and gets +8 per extra site (up to +16).

There's no price cap. Deals outside the categories in `config.yaml` are left out.

## Prices

All sources share one price reader (`deals/deal.go`). When a feed has its own price field (DealNews, a Slickdeals thread page, eBay), that is used. Otherwise the price is the first dollar amount in the title that isn't skipped.

**Skipped amounts:**

- Discounts: an amount followed by "off" ("$100 off", "$15 Off").
- Trade-in, credit, gift card or rewards amounts, when one of those words (trade, trade-in, credit, gift card, rewards) comes:
  - within 3 words after the amount ("$250 off w/ trade", "$100 store credit", "$20 Best Buy rewards"). Another dollar amount, a comma, "+", "plus" or "and" ends the check.
  - or right before it, joined only by linking words: as much as, at least, up to, of, worth, valued at, a, an, bonus, free ("trade-in credit up to $800", "gift card worth $50"). "For" is not a linking word, because it often comes right before a real price.

If nothing is left, the deal has no price. It still shows, but it gets no % off or price-history points.

**List price** (used for the real % off), in this order:

1. "was $X", "Reg. $X", "regularly $X", "MSRP $X" or "list $X".
2. "($70 off)" in brackets: the price plus the discount.
3. A percent right after the price ("$63 at 37% off", "$10 (23% off)"): the price divided by what's left, rounded to cents. A percent elsewhere in the title belongs to another item and is ignored.
4. Another dollar amount in brackets, like "$79 ($109 - $30)".

A list price at or below the price is dropped. 9to5Toys posts often cover several products, so for them "$P (Reg. $Y)" right after the deal's own price in the post wins, and only the title's own cues are used as a fallback. A "$X off" elsewhere in the post body is never used.

**Real titles from the tests:**

| Title | Price | List |
|---|---|---|
| They're back! AirPods Pro 3 at $100 off, AirPods 5 at $89 low – Holiday shipping starting to slip | $89 | $129 (from "AirPods 5 $89 (Reg. $129)" in the post) |
| The palm-sized 2nd-Gen Bose SoundLink Micro Bluetooth speaker just hit a new $59 low ($70 off) | $59 | $129 |
| Refresh your Apple Magic Mouse while it's $63 at 37% off (Best price ever) | $63 | $100 |
| Galaxy Watch 9/Ultra 2: Up to $250 off w/ trade, $100 store credit, more | none | none |
| AirPods $169 + $20 Best Buy rewards | $169 | none |
| trade-in credit for a $799 iPhone | $799 | none |

## Alerts

Alerts go through notify-relay (`NTFY_SCOUTY_URL` in `~/.config/scouty/secrets.env`, mode 600) to the **Scouty** Bark group, never ntfy.sh. Each run sends one digest, and tapping it opens that run's report. During events, each new watch-list hit also gets its own alert, once. Digests sent between 22:00 and 08:00 arrive silently.

## Running

```sh
docker compose up -d --build                         # build + start
docker compose exec scouty /app/scouty run           # one run now (also the "Run now" button)
docker compose exec scouty /app/scouty run test      # one run, digest marked TEST, no other alerts
scripts/test.sh                                      # go vet + all tests, in a Go container
docker logs scouty                                   # what it did
```

`data/` (SQLite and the live watch list) is gitignored.

## TODO (later, not now)

- Coupon codes for stores on the watch list.
- Gift ideas.
- Facebook Marketplace. Needs a logged-in account, ideally a spare one, because automated use can get it restricted.
- Reddit (r/buildapcsales, r/deals, r/GameDeals): the scraper is built but turned off (`reddit: []` in `config.yaml`). It needs an approved Reddit API key; Reddit's API is closed to new apps, and anonymous access is blocked from juneserver.
- Amazon US deal pages, Best Buy, Walmart, Target and Newegg. They need a headless browser or official APIs.
- Woot official API (checked 2026-12-09, skipped): the API is documented, but Woot stopped issuing developer keys on 2026-11-20 and closed its developer program "for the time being". The only alternative Woot offers is its feed through the CJ affiliate network. Revisit if key requests reopen.
- eBay Browse API (checked 2026-12-09, skipped): free, 5,000 calls a day, client-credentials OAuth, and it would allow direct watch-list searches. But eBay limits production use of its Buy APIs to approved eBay Partner Network partners, approval isn't guaranteed, and personal apps are reportedly refused. Sandbox keys only return test listings. The eBay Deals page scraper stays in use.
- Price-error alerts outside events (right now they're flagged and listed first, but only buzz during events when they're also watch-list hits).

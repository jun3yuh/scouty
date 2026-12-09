---
name: scouty
description: Scouty, Jay's weekend and sale-event deal scout on juneserver (Go, a Kramerbot fork; Bark group "Scouty"; report page on port 8106). Use when working on Scouty, the deal scout or deals bot, its watch list, sale-event calendar, deal sources (Slickdeals, DealNews, Ben's Bargains, DealCatcher, 9to5Toys, eBay, or adding or turning off one), price parsing or list prices, scoring, digests and alerts, the report page, /api/stats, or its Homepage tile, or when Scouty is broken, a source is broken, or a price looks wrong.
---

# Scouty

Scouty checks deal sites on Friday evenings and Saturday mornings, and every 3 hours during sale events. It scores every deal and saves a report. It sends one digest per run to the **Scouty** Bark group, and during events also sends instant alerts for watch-list hits.

**Keep this skill current.** Whenever Scouty changes (code, config, sources, rules, paths, alerts, the Homepage tile), update this file in the same session, before you call the work done. Facts here that no longer match the repo are bugs. The file lives in the repo at `.claude/skills/scouty/SKILL.md`, and `~/.claude/skills/scouty` is a symlink to that folder, so there's one file: edit it and commit it together with the Scouty change. Safety net: the nightly skill-files backup (`~/grabber/tools/skill_files_backup.py`, cron 2:45 AM New York, jobrun job `skill-files-backup`, log `~/.local/state/skill-files-backup/backup.log`) commits and pushes this whole skill folder if a session left it uncommitted. It scans the new lines for IPs, Tailscale names and secret values first, and on a hit it doesn't commit and fails (jobrun alerts on the 2nd failure in a row): remove the value and rerun. It's a backup, not a substitute: still commit the skill with the change.

## Hard rules

- **Alerts:** only through notify-relay to the Bark group **Scouty**. The relay URL comes from `NTFY_SCOUTY_URL` in the secrets file. Never post to ntfy.sh, and never add a new ntfy topic.
- **Nothing private in the repo:** no IPs or tailnet name, in code, tests, README, config or commit messages. They live only in the gitignored `.env`. Before every commit, grep the diff for `192.168`, `100.x.x.x` addresses, `ts.net` and the tailnet name.
- **Never print secrets:** not the relay URL, not Reddit keys, not the contents of `secrets.env` or `.env`. Show variable names only.
- **No sudo:** never run it. When something needs it, stop and give Jay the exact command, one short line at a time.
- **Every change is committed and pushed** to the private repo **jun3yuh/scouty**. No `.bak` copies. Rebuild and restart after code changes.
- **Every price-parsing fix gets a test built from a real title,** the one that showed the bug, quoted exactly. Run the new test against the old code first to prove it fails.

## Paths

| What | Where |
|---|---|
| Repo, also the running install | `~/scouty` (Go module `github.com/jun3yuh/scouty`) |
| Bind addresses and public URL | `~/scouty/.env` (gitignored): `BIND_HOSTS` (localhost, LAN and Tailscale IPs, never 0.0.0.0) and `PUBLIC_URL` (`http://<tailscale-hostname>:8106`, used in alert links). Template: `env.example`. |
| Secrets | `~/.config/scouty/secrets.env` (mode 600), mounted read-only at `/run/secrets/scouty.env`. Keys: `NTFY_SCOUTY_URL`, plus `REDDIT_CLIENT_ID` and `REDDIT_CLIENT_SECRET` (empty; Reddit is off). |
| Data (gitignored) | `~/scouty/data/`: `scouty.db` (SQLite: runs, prices, watch prices, alerted, muted, bought, source status, kv) and `watchlist.yaml`, the live watch list. |
| Watch list | `data/watchlist.yaml`, seeded once from `watchlist.default.yaml`. Re-read every run, editable on the page. Items: RAM sticks, SSDs, SATA HDDs. Fields: `keywords` (every word of a phrase must be in the title), `exclude`, `min_price`/`max_price` (0 = no limit), `muted`, `bought`. |
| Sale-event calendar | `events.yaml`: inclusive New York dates, re-read every minute. Dates marked "estimate" need fixing when stores announce them, and next year's events get added as each year ends. |
| Settings | `config.yaml` (needs `docker compose restart scouty`): timezone, `weekend_runs`, `event_every_hours`, `quiet_hours`, `sources`, `not_built`, `rules`, `report_hot_deals`, `digest_top`, `categories`. |
| Compose | `compose.yaml`: container `scouty`, image `scouty:local`, host networking, read-only root, `cap_drop: ALL`. The repo is mounted read-only at `/app/repo`. |

## How it's built

A fork of [Kramerbot](https://github.com/intothevoid/kramerbot) (MIT). It kept the pluggable scrapers, SQLite history, vote thresholds and keyword watching. The Telegram bot, the Australian sources, the React UI and user accounts are gone. The watch-list rules follow Deals-Scraper. History: commit `f3f0404` is where Scouty starts; everything before it is upstream Kramerbot.

- `main.go`: loads config and secrets, opens the store, and builds the sources from `config.yaml` (`buildSources`). It serves the web page on every `BIND_HOSTS` address, retrying every 30 s until Tailscale is up, then runs the scheduler. `scouty run [manual|test]` does one run and exits.
- `scout/`: `scout.go` holds `Run` (scrape, merge, score, match, save, alert), `Due` and `Loop` (the schedule) and source-health alerts. `config.go` loads config and events. `messages.go` builds digest and instant alert text. `notify.go` posts to the relay (Title, Priority, Tags, Click headers).
- `deals/`: the `Deal` type, the price reader (`PricesFromTitle`, `ListFromText`, `ParseMoney`), `Score`, `Merge` (the same deal on several sites becomes one entry with `Sites`), `ProductKey`, categories, the watch list, and `CleanURL` (unwraps affiliate redirects, cuts Amazon to `/dp/<ASIN>` and eBay to `/itm/<id>`).
- `sources/`: one file per kind of source; `source.go` has the interface and the shared HTTP client.
- `store/`: SQLite for reports, price history (90-day lows), mutes, bought items and source status.
- `web/`: report page, history, watch list, events, `POST /run`, `/api/stats` and `/healthz`. HTML templates are in `web/templates/`. Every POST is checked to come from the same site.

## Sources

**On**, each switched in `config.yaml` → `sources`:

- **Slickdeals:** Frontpage and Popular RSS, then each thread page for the final and list price, category and expiry. These have votes. Slickdeals' click tracker refuses bots, so deals link to the store URL when the post names one, otherwise to the thread.
- **DealNews RSS:** price, retailer and category fields. "$X off" gives the list price. Store-wide sales get no price.
- **Ben's Bargains RSS:** price and store from the title. Cloudflare guards parts of the site, so it may break now and then.
- **DealCatcher RSS:** store and price from the title.
- **9to5Toys RSS:** only posts in the Deals or Steals categories. The first store link in the post is used, following short affiliate links.
- **eBay Deals page:** server-rendered tiles. eBay search pages block bots, so watch items are matched against these deals.

The four RSS feeds are editor-picked and have no votes. They count as `editor_pick_votes` (10).

**Off, and why** (checked 2026-12-09; listed under `not_built` and in the README TODO):

- **Reddit** (r/buildapcsales, r/deals, r/GameDeals): the scraper is built, but `reddit: []` keeps it off. It needs an approved API key; Reddit's API is closed to new apps, and anonymous access is blocked from juneserver.
- **Woot:** deals load with JavaScript, and Woot stopped issuing API keys on 2026-11-20.
- **eBay Browse API:** production use is limited to approved eBay Partner Network partners. The Deals-page scraper stays.
- **Amazon** (Today's Deals, Lightning) and **Target:** deals load with JavaScript, and Amazon often answers bots with a captcha.
- **Best Buy:** cuts off non-browsers. **Walmart:** redirects to its block page. **Newegg:** HTTP 403.
- **Brad's Deals** (JavaScript check page), **TechBargains** and **Hip2Save** (terms forbid scraping), **Dealmoon** (403) and **DealsPlus** (doesn't connect).
- **Facebook Marketplace:** not built. It needs a logged-in account, ideally a spare one, because automation can get it restricted.

### Adding a new deal source

1. **Check it's allowed and reachable.** Read its robots.txt and terms, then fetch it once from juneserver with `curl -A` and a browser user-agent. Prefer an RSS feed or server-rendered HTML; JavaScript-only pages and logins are out. Reuse one connection for probes, because juneserver is a single Pi-hole client limited to 1,000 lookups a minute.
2. **Write the scraper** in `sources/`, implementing `Source` (`Name() string`, `Fetch(ctx) ([]deals.Deal, error)`):
   - **RSS:** add a `NewX() Feed` in `sources/feeds.go`, with `Label`, `URL` and a `Parse(ctx, *gofeed.Item) (deals.Deal, bool)`. `Feed.Fetch` already handles fetching, duplicates, `Source`, `Posted`, `PageURL` and editor-pick credit.
   - **HTML:** its own type and file (like `ebay.go`), using the shared `get()` and `sources.Client`. Set `ID`, `Title`, `URL` (cleaned with `deals.CleanURL`), `Store` and `Price`/`ListPrice`. Use the feed's own price fields when it has them, otherwise `deals.PricesFromTitle`, then `deals.ListFromText`.
   - **On failure, return an error, never an empty list:** `ErrEmpty` when the page holds no deals, or a clear reason for blocks. Scouty then sends one "<source> is broken" alert and one "works again".
3. **Switch it on:** add a bool in `scout/config.go` (`Sources`), a line in `config.yaml` → `sources`, and an `append` in `buildSources` in `main.go`.
4. **Test it** with a saved real sample in `sources/feeds_test.go` or `sources/sources_test.go`, served from an `httptest` server. Cover the parsed fields, a broken or blocked page, and editor-pick credit if it has no votes.
5. **Update the README** Sources table, the editor-pick list (README and the `config.yaml` comment) if it has no votes, and this skill.
6. **Ship it:** rebuild and restart, send a test digest, check the new source says "ok, N deals", then commit and push.

## Schedule and alerts

- **Weekends:** Friday 18:00 and Saturday 09:00, New York time. A missed slot is caught up within 6 hours if Scouty was down.
- **Sale events** (`events.yaml`): every `event_every_hours` (3) instead.
- **Digest:** one per run, naming the top `digest_top` (3) watch hits and hot deals, with a link to that run's report. Digests between 22:00 and 08:00 arrive silently (Bark passive, priority 2).
- **Instant alerts:** during event runs only, one per new watch-list hit, sent once (the `alerted` table).
- **Source health:** one alert when a source breaks, with the reason, and one when it recovers. The other sources keep running.
- **Test runs** (`run test`): one digest marked TEST, no instant or source alerts, and source health is left as it was.

## Scoring (0–100, `deals.Score`, settings under `rules:`)

- **Real % off from the list price:** up to 45 points, full at 80% off.
- **Votes:** up to 30, full at `hot_votes` (25). Editor-picked feed deals count as `editor_pick_votes` (10) when they have fewer votes, which is 12 points.
- **Price history:** +25 at the lowest price in 90 days, +10 if never seen, +5 otherwise, −20 if more than `fake_sale_margin` (10%) above the 90-day low. A "sale" priced above that low is flagged as a fake sale.
- **Price errors:** at least `price_error_pct` (85%) off a list price of at least `price_error_min` ($50), or "price error" in the title. They get +10, always show, and sort first.
- **Posted on several sites:** +8 per extra site, up to +16 (`site_points`, default 8).
- **Who makes the report:** a hot deal needs one of the `categories` and a score of at least `min_score` (25), or a price error. The top `report_hot_deals` (30) are listed. Watch-list hits always show. Muted and bought items are skipped.

## Price parsing (`deals/deal.go`; README "Prices")

**Price:** the feed's own price field when there is one (DealNews, Slickdeals thread page, eBay). Otherwise, the first dollar amount in the title that isn't skipped. If nothing is left, the deal has no price: no % off or price-history points.

**Skipped amounts:**

- **"$X off":** any amount followed by "off" ("$100 off", "$15 Off").
- **Trade-in, credit, gift card or rewards amounts,** when one of those words (trade, trade-in, credit, gift card, rewards) comes:
  - within 3 words after the amount (`reTiedNext`). Another `$`, a comma, `+`, "plus" or "and" ends the check (`reNextStop`).
  - or right before it (`reTiedPrev`), joined only by the linking words as much as, at least, up to, of, worth, valued at, a, an, bonus and free. **"For" is not a linking word,** because it comes right before real prices.

**List price, in this order:**

1. A cue: "was", "Reg.", "regularly", "MSRP", "list" or "orig" followed by `$X`.
2. "($70 off)" in brackets: list = price + 70.
3. A percent right after the price ("$63 at 37% off", "$10 (23% off)"): list = price ÷ (1 − pct), rounded to cents. A percent elsewhere belongs to another item.
4. Another bracketed amount, like "$79 ($109 - $30)".

A list price at or below the price is dropped. Feeds without a list-price field also try `ListFromText` ("$X off" or "save $X" add to the price; "N% off" counts in titles only, never "up to N%").

**9to5Toys:** round-ups cover several products. "$P (Reg. $Y)" right after the deal's own price, anywhere in the post, wins. Otherwise only the title's own cues count, never a "$X off" from the post body.

**Real titles in the tests** (`deals/deals_test.go` `TestPricesFromTitle`, `sources/feeds_test.go` `TestFeeds`):

| Title | Price | List |
|---|---|---|
| They’re back! AirPods Pro 3 at $100 off, AirPods 5 at $89 low – Holiday shipping starting to slip | $89 | $129, from "AirPods 5 $89 (Reg. $129)" in the post |
| Apple AirPods 5 with ANC now even lower at new $89 all-time low (Best price ever) | $89 | none (the post's "$350 off" is an iPad's) |
| The palm-sized 2nd-Gen Bose SoundLink Micro Bluetooth speaker just hit a new $59 low ($70 off) | $59 | $129 |
| Refresh your Apple Magic Mouse while it’s $63 at 37% off (Best price ever) | $63 | $100 |
| Galaxy Watch 9/Ultra 2: Up to $250 off w/ trade, $100 store credit, more | none | none |
| Back in-stock with holiday delivery: New Silver (RED) AirPods Max 2 at $100 off | none | none |
| Costco Members: Extra Savings on Select Apparel $15 Off when you Buy 3+ + Free S&H | none | none |
| Apple Watch Series 12 all-time lows at $100 off starting to sell out, deals from $299 | $299 | none |
| 12 Days of Gaming – Day 3: Deals from $3, SAROS at 57% off, more | $3 | none |
| AirPods $169 + $20 Best Buy rewards | $169 | none |
| Galaxy Z Fold 8 $1,799 plus trade-in credit | $1,799 | none |
| trade-in credit for a $799 iPhone | $799 | none |
| gift card of at least $25 with iPad $299 | $299 | none |

Seen live on 2026-12-09 and also tested: "REI Past Season Deals: Up to 82% off + free shipping w/ $100" gets no list price.

## Report page, API and Homepage

- **Port 8106,** on the addresses in `.env` only (localhost, LAN, Tailscale; never 0.0.0.0, no port forwards). `/` shows the latest report, `/r/<id>` a past one.
- **Pages:** History, Watch list (edit, mute, mark bought, undo mutes) and Events. Each deal has **Open**, **Mute** and **Bought** buttons; **Run now** does a manual run.
- **`GET /api/stats`:** `{"report", "last_run" ("Wed 3:59 PM", Scouty's timezone; "never" before the first run), "deals" (watch hits + hot deals), "watch_hits", "hot"}`. No cache. Tested in `web/web_test.go` `TestStats`.
- **`GET /healthz`:** returns `ok`.
- **Homepage tile:** it's in the private repo **jun3yuh/homepage** (`~/homepage`). It's the "Scouty" app in the "Deals" group of `config/services.yaml`: it links to `http://<tailscale-hostname>:8106`, its status dot uses `/healthz`, and a `customapi` widget reads `/api/stats` (Deals, Last run). The icon is `images/deals.svg`. Jay set the tile to the large widget size. If `/api/stats` changes, update that widget, run `~/homepage/tests/run.sh` and commit `~/homepage`.

## Everyday commands (run in `~/scouty`)

```sh
scripts/test.sh                                      # go vet + every test, in a golang:1.24 container (Go isn't installed on juneserver)
scripts/test.sh "go test -count=1 -v -run TestPricesFromTitle ./deals"   # one test
docker compose up -d --build                         # rebuild + restart after a code change
docker compose restart scouty                        # after a config.yaml change only
docker compose exec scouty /app/scouty run test      # one run, one digest marked TEST to the Scouty Bark group, no other alerts
docker compose exec scouty /app/scouty run           # a real manual run
docker logs scouty                                   # what it did
curl -s http://127.0.0.1:8106/api/stats              # quick health and numbers
sqlite3 -readonly data/scouty.db "select price,title from prices where seen=(select max(seen) from prices) and title like '%word%'"   # check a live price
```

To prove a fix, stash the code file (not the test) and run the tests: the new test must fail. Then unstash: `git stash push <file>`, `scripts/test.sh`, `git stash pop`.

**Commit and push:** `git add <files>`, then check the diff is clean of IPs and the tailnet name, then `git commit`, then `git push`. After each task, send Jay a short plain report with `~/.local/bin/claude-report`.

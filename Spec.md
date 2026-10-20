# Tornsuggest

v1 suggests a personal-bazaar list price for items that are listed right now and inside the tracked window. It collects Torn and Weav3r market data, stores the raw responses, and asks Gemini on a timer. A userscript shows the suggestions and the market data. Nothing in the app places, saves, buys, or sells in Torn.

The current daemon lives in `oldapp/` and is not part of this module. Do not copy its poller, inventory sync, fill ledger, listing-segment history, or cost math.

## Terminology

| Term | Meaning |
|---|---|
| Bazaar listing | One item on our Torn personal bazaar: item id, price, quantity. |
| Tracked window | The at most `TRACKED_ITEM_LIMIT` items we fetch market data for. |
| Currently listed | Present on the latest successful bazaar sync that was allowed to update listings. |
| Open span | The current unbroken stretch of one list price for one item. Closed spans are not stored. |
| Book | One page of asks for an item, either the Weav3r bazaar book or the Torn item-market book. |
| Quote snapshot | The numbers computed from one successful book fetch. Not a time bucket. |
| Fresh listing | A Weav3r ask whose `last_checked` is within `FRESHNESS`. |
| Outlier | A fresh ask cheaper than the median of the next three asks by more than `OUTLIER_PCT`. Only cheap asks are outliers. |
| Usable book | A snapshot whose status is `ok`: young enough and thick enough to send to Gemini. |
| Hold | A suggestion whose new price equals the current list price, with a reason. |
| Omitted item | A bazaar item outside the tracked window. It is not fetched and not priced. |
| Task | One row in `tasks`. One task performs one outbound call. |
| Scheduler | The loop that inserts due tasks and fails expired leases. It does not call Torn, Weav3r, or Gemini. |
| Executor | The loop that claims pending tasks of its own types and performs them. |
| Raw call | One HTTP response that left this process, stored in `api_calls`. |
| Source time | The timestamp inside an API body (`generated_at` or `cache_timestamp`). |
| Fetch time | When this process successfully received that response. |

## Goal

For each currently listed item inside the tracked window, set the highest bazaar price the book still supports in size. That is the maximum fair price from that item's market data, not the cheapest ask.

Profit is expected proceeds: the price times how much of our listed quantity sells, and how soon. There is no cost in the data. Unsold stock is costly on the order of a day. That is time value, not a deadline. A thin cheaper listing is not the price; a thick cheaper book is. `new_price` is any integer Torn dollar amount >= 1. Selling on the item market costs 5% and is never recommended.

## Non-goals

- Buying, inventory tracking, wallet, cost, or item-market sells.
- Past price tests, closed spans, and precomputed 1h / 6h / 24h columns.
- Following extra pages of a book or a log (`has_more` stops at one call).
- Placing or saving prices in Torn. The userscript only fills inputs. The player clicks Torn's save.
- Editing `oldapp/`.

## Repository

```
tornsuggest/
  Spec.md
  Makefile
  docker-compose.yml
  go.mod
  .env.example
  .gitignore
  prompts/system.md
  prompts/user_template.md
  prompts/response_schema.json
  userscripts/Torn Suggest Panel.user.js
```

Go module path: `tornsuggest`. One process. Schema is created on startup with SQL migrations. Compose does not load SQL.

## Process

```mermaid
flowchart LR
  scheduler[Scheduler] -->|insert due rows| tasks[tasks]
  tornExec[torn_api_executor] -->|claim Torn tasks| tasks
  weavExec[weav3r_api_executor] -->|claim Weav3r tasks| tasks
  suggestExec[suggest_executor] -->|claim suggest| tasks
  tornExec --> torn[TornAPI]
  weavExec --> weav3r[Weav3rAPI]
  tornExec --> raw[api_calls and quote_snapshots]
  weavExec --> raw
  suggestExec --> raw
  suggestExec --> gemini[Gemini]
  suggestExec --> suggestions[suggestion_runs]
  ui[Userscript] -->|GET| http[LoopbackHTTP]
  ui -->|POST /suggest| http
  http -->|insert pending suggest| tasks
  http --> suggestions
  http --> raw
```

Three executors share the `tasks` table. Each claims only its types, so a Gemini call does not stall Torn or Weav3r.

| Executor | Task types |
|---|---|
| `torn_api_executor` | `sync_own_profile`, `sync_own_bazaar`, `sync_bazaar_sells`, `fetch_torn_itemmarket` |
| `weav3r_api_executor` | `fetch_weav3r_book` |
| `suggest_executor` | `suggest` |

The scheduler inserts work on its intervals. `POST /suggest` also inserts a pending `suggest` row, skipping the interval and the listed-item check. An executor claims a pending row only when that provider has budget and is not in a rate-limit cooldown. Otherwise the row stays `pending` and is not written. Executors do not insert follow-up tasks.

## Who chooses the endpoint

The scheduler chooses the operation: task type and, for the two fetch types, item id. The row stores no URL. The executor calls the single endpoint that type already means, and reads depth from process config at call time.

| Task type | Call |
|---|---|
| `sync_own_profile` | `GET /user/profile` |
| `sync_own_bazaar` | `GET /user?selections=bazaar` |
| `sync_bazaar_sells` | `GET /user/log?log=1226&limit=100` plus `from` when a cursor exists |
| `fetch_torn_itemmarket` | `GET /market/{item_id}/itemmarket?limit={ITEMMARKET_DEPTH}` |
| `fetch_weav3r_book` | `GET /marketplace/{item_id}?limit={BOOK_DEPTH}` |
| `suggest` | One Gemini generate call |

Log type 1226 is a bazaar sell. Buys and item-market sells are not requested. v1 does not follow a next page.

## Tasks

Insert a row when no `pending` or `running` row exists for that type and item, and the latest `finished_at` for that pair is missing or older than the interval. Success and failure wait out the same interval.

**`sync_own_profile`.** `item_id` is null. Insert while our player id is empty. After a failure, wait `BAZAAR_SYNC_INTERVAL`. Store the id used to exclude our Weav3r row from book math.

**`sync_own_bazaar`.** `item_id` is null. Interval `BAZAAR_SYNC_INTERVAL`. Upsert name and category from the bazaar payload. Items in the payload get `last_seen_listed_at`, `currently_listed`, price, and quantity.

An empty listing array clears `currently_listed` and ends open spans only when `bazaar_is_open` is true. A closed bazaar, or a missing open flag together with an empty array, leaves `currently_listed` and the open spans as they are. Items that are present are still updated when the bazaar is closed.

Open span rules, one row per item:

- The same price keeps `started_at`. A quantity change at that price does not reset the span.
- A new price replaces the span. `started_at` is this sync. The start is known.
- A relist after a real clear replaces the span. The start is known.
- The first span for an item that was already listed when we first saw it is a lower bound (`age_is_lower_bound`). Sales and hours from before that observation are unknown.

**`sync_bazaar_sells`.** `item_id` is null. Interval `BAZAAR_SYNC_INTERVAL`. One call, `limit=100`. `from` is the newest stored `sold_at`. On the first run, `from` is the oldest open span. Store `torn_log_id`, `sold_at`, `item_id`, `qty`, `unit_price`. The raw body also goes to `api_calls`. A full page does not schedule another task.

A sell counts toward the open span only when `item_id` matches, `sold_at` is at or after `started_at`, and `unit_price` equals the span price. While `age_is_lower_bound` is set, that sum is a lower bound too.

**`fetch_weav3r_book`.** One row per tracked-window item. Interval `WEAV3R_REFRESH_INTERVAL`. Stalest successful fetch first; never-fetched items first. Success stores the raw response and one quote snapshot in the same transaction.

**`fetch_torn_itemmarket`.** Same shape. Interval `TORN_MARKET_REFRESH_INTERVAL`. Torn is limited per minute only.

**`suggest`.** `item_id` is null. Interval `SUGGEST_INTERVAL`. Insert only when at least one tracked item is currently listed. Build context, call Gemini only for items with a usable Weav3r book, store the run and the suggestion rows.

## Task state machine

```mermaid
stateDiagram-v2
  [*] --> pending: scheduler inserts
  pending --> running: owning executor claims
  running --> succeeded: call succeeded
  running --> failed: call failed or lease expired
```

A pending row that is over budget, or whose provider is in a rate-limit cooldown, is not claimed and is not updated.

| Column | Writer |
|---|---|
| `id`, `created_at` | Set on insert. Immutable. |
| `type`, `item_id` | Scheduler or `POST /suggest`, insert only. Immutable. `item_id` is null for profile, bazaar, sells, and suggest. |
| `status` | Scheduler sets `pending` on insert, and `failed` when `claimed_at` is older than `TASK_LEASE`. The owning executor sets `running`, then `succeeded` or `failed`. |
| `claimed_at`, `claim_owner` | Owning executor, on claim. Owner is `torn_api`, `weav3r_api`, or `suggest`. |
| `last_error`, `finished_at` | Owning executor when the call finishes. Scheduler sets both on an expired lease (`last_error` = `lease_expired`). |

One open row per `(type, item_id)` is a partial unique index. A second partial unique index covers `item_id` null, on `(type)` where status is `pending` or `running`.

Only the scheduler, `POST /suggest`, and the three executors write `tasks`. An executor updates only the row it claimed, and only while `claim_owner` still matches.

A Torn account or auth error fails that task, the same as a timeout, a 5xx, or a decode error. A 429 also fails that task, is stored in `api_calls`, and starts the provider cooldown. Other pending calls for that provider wait until `Retry-After` or the configured cooldown has passed. The cooldown is computed from `api_calls`: the newest rate-limit row for that provider, plus the header delay or the fallback duration. There is no cooldown table.

v1 has no `attempt`, `not_before`, `config`, `result`, or `dedupe_key` column.

## Tracked window

`TRACKED_ITEM_LIMIT` caps what we fetch, including items listed right now. A bazaar sync stamps every present item, so recency alone does not enforce the cap.

Slots go first to currently listed items, highest quantity first, then lowest item id. Delisted items fill only the remaining slots, newest `last_seen_listed_at` first.

- Market APIs are called for that set only.
- A listed item outside the cap is not fetched. The suggestion list marks it `omitted`.
- A delisted item inside a leftover slot is still fetched, so a relist can have history.
- Gemini suggestions are produced only for window items that are `currently_listed`.
- Leaving the window stops new fetches. Raw calls and quotes remain until retention deletes them.

At the default 1h Weav3r refresh, 30 items are 720 of the 900 daily calls.

## Postgres

Use `pgx` and `timestamptz`. The tables below are the schema. Names are fixed; horizon hours are not columns.

**`tasks`** — columns in the state machine, plus the unique indexes above. Index `(type, item_id, finished_at desc)` for the interval check.

**`api_calls`** — `id`, `provider` (`torn` or `weav3r`), `method`, `path`, `item_id`, `requested_at`, `http_status`, `outcome` (`ok`, `http_error`, `rate_limited`, `network`), `response_body` jsonb, `response_headers` jsonb, `task_id`. Index `(provider, requested_at)`. Every call that left the process is inserted, including 429 and 5xx. A local refusal is not inserted and does not count toward a limit.

**`items`** — `item_id` primary key, `name`, `category`, `last_seen_listed_at`, `currently_listed`, `list_price`, `list_qty`, `listing_observed_at`.

**`bazaar_state`** — one row: `is_open`, `observed_at`. `is_open` is null when the flag was absent.

**`listing_spans`** — one open row per item: `item_id` primary key, `price`, `started_at`, `age_is_lower_bound`.

**`bazaar_sells`** — `torn_log_id` primary key, `sold_at`, `item_id`, `qty`, `unit_price`.

**`meta`** — `key` primary key, `value`. Holds `own_player_id` once profile succeeds.

**`quote_snapshots`** — one row per successful book fetch.

| Column | Weav3r | Torn item market |
|---|---|---|
| `source` | `weav3r_book` | `torn_itemmarket` |
| `observed_at` | our fetch time | our fetch time |
| `source_as_of` | `generated_at` | `cache_timestamp` |
| `api_call_id` | the raw call | the raw call |
| `best_ask`, `best_qty`, `second_ask`, `second_qty` | after our row is removed, when the player id is known | top of the returned book |
| `median` | median of the cheapest `MEDIAN_WINDOW` fresh non-outlier asks | null |
| `depth` jsonb | quantity within each `DEPTH_BAND_PCTS` of the best ask | null |
| `fresh_listing_count`, `outlier_count`, `seller_count` | computed | listing count in `fresh_listing_count`; other two null |

Index `(item_id, source, observed_at desc)`.

**`suggestion_runs`** — `id`, `started_at`, `finished_at`, `model`, `context_as_of`, `status`, `context` jsonb (the exact user JSON), `error`.

**`suggestions`** — `run_id`, `item_id`, `previous_price`, `new_price` null when omitted, `kind` (`changed`, `unchanged`, `omitted`), `reason`.

The scheduler deletes, on its tick, `tasks` past `TASK_RETENTION`, `api_calls` and `bazaar_sells` past `RAW_RETENTION`, `quote_snapshots` past `QUOTE_RETENTION`, and suggestion runs past `SUGGESTION_RETENTION`. `QUOTE_RETENTION` must cover the longest `HISTORY_LOOKBACKS` entry.

## Quote math

Applied when the Weav3r executor writes the snapshot. Our player id, once known, is removed before this math. Until it is known, no listing is removed.

1. Drop asks whose `last_checked` is older than `FRESHNESS`.
2. Sort the rest by price, cheapest first.
3. An ask is an outlier when its price is more than `OUTLIER_PCT` below the median of the next three asks. The last ask has no next three and is not an outlier.
4. `median` is the median of the cheapest `MEDIAN_WINDOW` non-outlier asks. A shorter book uses every remaining ask.
5. `depth` sums quantity priced within each configured percent of the best remaining ask.
6. Fewer than `CONTEXT_MIN_LISTINGS` fresh non-outlier asks makes the snapshot unusable for Gemini. The snapshot is still stored.

Torn snapshots store the top of the returned book and the listing count. They do not use the Weav3r freshness or outlier steps. At suggest time, a Torn book is usable when it is young enough and either has at least `CONTEXT_MIN_LISTINGS` rows or any returned level has quantity greater than 1. A page of only 1-lots below that count stays thin. Thin Torn does not block a Weav3r quote.

Rank is not a column. At suggest time, from the latest usable raw Weav3r body and the current list price:

- `our_rank` is one plus the number of other listings priced strictly below us.
- `qty_listed_below_us` is their quantity.
- The same price is a tie. Our own row is excluded.
- Both fields are absent when the Weav3r book is not `ok`, and while the player id is unknown.
- v1 reads one page. When that page is full and our price is above every listing on it, `qty_listed_below_us` is the quantity on the page and `rank_is_lower_bound` is true. When our price appears on the page, the rank is exact.

Cover price is not a column. At suggest time, from the raw Weav3r or Torn body and our listed quantity:

- Walk price levels cheapest first. Same-price Weav3r rows are summed. Our own Weav3r row is removed when the player id is known.
- Stop on the first level where cumulative quantity covers our listed quantity and a level with quantity greater than 1 has been seen.
- `size_ask` is that level's price. `qty_below_size` is the units strictly cheaper than it, including `0`.
- When the page ends first and more rows may exist (`has_more`, or a Torn page of `ITEMMARKET_DEPTH` rows), `size_ask` is the last visible price, `qty_below_size` is every unit on the page, and `size_is_lower_bound` is true.
- When the book is complete and no real-size level exists, all three fields are absent. Without a stored body, the cover fields are absent.

History is not stored in buckets. At suggest time, for each duration in `HISTORY_LOOKBACKS`, take the snapshot of that source whose `observed_at` is nearest to `now - lookback` and within `HISTORY_TOLERANCE` (45 minutes for every lookback). Omit the lookback when none qualifies. Send absolute prices. Also send how many snapshots exist for the item and the span from the oldest to the newest.

One Weav3r snapshot is enough to price. Suggest does not wait for a second fetch or for any lookback.

## Rate limits

Both limits are counts of `api_calls` plus in-process even spacing of `60s / rate_per_min`, so a restart cannot burst past the stored count.

| Provider | Minute | 24h |
|---|---|---|
| Torn | `TORN_RATE_PER_MIN` (30) | none |
| Weav3r | `WEAV3R_RATE_PER_MIN` (8) | `WEAV3R_DAILY_LIMIT` (900) |

The scheduler inserts a fetch only when that provider still has room. The executor checks again before the call and leaves the task pending when the room is gone.

A 429 uses `Retry-After` when the header is a positive number of seconds. Otherwise the pause is `TORN_COOLDOWN_ON_RATE_LIMIT` or `WEAV3R_COOLDOWN_ON_RATE_LIMIT`.

## Gemini

`prompts/system.md` is new. The prompt in `oldapp/prompts/system.md` prices off cost and quotes thin books. Those inputs do not exist here.

### When an item is sent

Per source, independently:

| Condition | Status | Prices in the prompt |
|---|---|---|
| No snapshot | `missing` | omitted |
| Older than `CONTEXT_MAX_AGE` | `stale` | omitted |
| Fewer than `CONTEXT_MIN_LISTINGS` usable asks | `thin` | omitted |
| Otherwise | `ok` | sent, with age, fresh count, tracked duration, history point count, and history span |

For Torn only, a book with fewer than `CONTEXT_MIN_LISTINGS` rows is still `ok` when any returned level has quantity greater than 1. Weav3r keeps the count rule above. `CONTEXT_MIN_LISTINGS` counts asks inside that one snapshot. It does not count snapshots.

The books are not substitutes.

- Weav3r `ok` and Torn `ok`: both blocks are sent. `new_price` comes from the bazaar book. Torn prices are a cross-check named in `reason`.
- Weav3r `ok`, Torn missing, stale, or thin: the Weav3r block is still sent. `item_market` is omitted.
- Weav3r missing, stale, or thin: the item is left out of the Gemini payload, Torn prices included. The stored suggestion is unchanged at the current list price. `reason` states the gap: the fresh-ask count, or the age of the last Weav3r fetch.

If every listed window item is in that state, Gemini is not called. The response is those holds, plus `omitted` rows for listed items outside the cap.

### Payload

One call per suggest task. The user message is JSON. Omit a field that was not measured rather than sending null. Measured zeros sent as `0`: `sold_qty_at_price` when a span exists and nothing sold at that price, `qty_listed_below_us` when rank is known and nobody is cheaper, and `qty_below_size` when a cover level exists and nothing is cheaper. A lookback with no sample is absent. Price levels for a source are absent unless that source is `ok`. The run stores this JSON.

```json
{
  "as_of": "2026-10-19T12:00:00Z",
  "items": [
    {
      "item_id": 260,
      "name": "Example",
      "our_listing": {
        "price": 1000,
        "quantity": 4,
        "hours_at_price": 5.5,
        "age_is_lower_bound": false,
        "sold_qty_at_price": 2
      },
      "bazaar": {
        "status": "ok",
        "age_seconds": 1200,
        "fresh_listing_count": 12,
        "tracked_for_seconds": 86400,
        "history_point_count": 6,
        "history_span_seconds": 18000,
        "best_ask": 980,
        "best_qty": 1,
        "second_ask": 1000,
        "second_qty": 8,
        "median": 1010,
        "depth": {"1": 3, "3": 20},
        "seller_count": 40,
        "our_rank": 2,
        "rank_is_lower_bound": false,
        "qty_listed_below_us": 1,
        "size_ask": 1000,
        "qty_below_size": 1
      },
      "item_market": {
        "status": "ok",
        "age_seconds": 900,
        "best_ask": 1005,
        "best_qty": 2,
        "second_ask": 1010,
        "second_qty": 4,
        "size_ask": 1005,
        "qty_below_size": 0
      },
      "history": {
        "6h": {
          "bazaar_median": 1000,
          "bazaar_best_ask": 990,
          "market_best_ask": 1000
        }
      }
    }
  ]
}
```

`our_rank` and `qty_listed_below_us` are absent while the player id is unknown. When rank is known, `qty_listed_below_us` is present, including `0`. `sold_qty_at_price` is present whenever a span exists, including `0`. `size_ask` and `qty_below_size` are present when the cover walk finds a level; `qty_below_size` includes `0`. `size_is_lower_bound` is present only when true. `item_market` is absent when that source is not `ok`. `history` entries appear only for lookbacks that matched.

### Prompt rules

Write these into `prompts/system.md`. Structured output uses `prompts/response_schema.json`: an object with `suggestions[]`, each requiring `action` = `set_bazaar_price`, `item_id`, `new_price` (integer, minimum 1), and `reason`. `item_name` is optional. Do not include edge or profit fields.

- **Goal.** Set the highest bazaar price the book still supports in size. That is the maximum fair price from this item's market data, not the cheapest ask.
- **Profit.** Expected proceeds: the price times how much of our listed quantity sells, and how soon. No cost in the data. Unsold stock is costly on the order of a day (time value, not a deadline). A thin cheaper listing is not the price; undercutting it by $1 sells the same units for less. A thick cheaper book is the price, because that quantity sells first. The day-cost applies when that cheaper quantity is large. When `depth` near `best_ask` is small and `median` is higher, price from `median`, and from `size_ask` when the front is only a 1-lot. When `depth` is large, price inside that cluster, at `median` if `median` sits in it. Do not set `new_price` to `best_ask` or `item_market.best_ask` because it is the cheapest.
- **Dictionary.** Explain how a bazaar clears (cheapest listing wins; same-price priority unknown), that a new price starts a new span, and the fields that can be misread: missing means unmeasured; measured zeros for `sold_qty_at_price`, `qty_listed_below_us`, and `qty_below_size`; `age_is_lower_bound`, `rank_is_lower_bound`, and `size_is_lower_bound`; `best_ask` / `second_ask`; `median` after dropping asks more than `OUTLIER_PCT` under the next three; `depth` as quantity not price; `our_rank`; `size_ask` as the cover level past a 1-lot front; `history` as absolute lookback prices; `item_market` as a cross-check named in `reason` (5% seller fee, not a recommended venue, does not set `new_price`).
- **Output.** One `set_bazaar_price` per item in the payload, priced only from that item's fields. `new_price` is any integer >= 1, including the current price. `reason` is one or two sentences naming this item's facts. Do not invent a cost. Do not buy. Do not recommend the item market.

After the reply, drop unknown item ids, duplicate item ids, and `new_price` < 1. An item that was sent and omitted by the model becomes `unchanged` at the current price with reason `Model omitted this item. Price left unchanged.`

A model suggestion equal to the current price is `unchanged`. The stored `reason` keeps the model's sentence and states that the price is unchanged. A different price is `changed`.

### Cursor fallback

When Gemini is unavailable, a Cursor skill can price the same payload. The daemon must already be running. The skill calls `GET /full-prompt`, follows the returned system text for every item in `context.items`, and POSTs the reply to `POST /cursor-suggestion`. That inserts one succeeded `suggestion_runs` row and one `suggestions` row per priced item. A failed Gemini run stays failed. A matching POST is always stored and becomes the newest succeeded run, including over a recent Gemini success.

A cursor run stores only the items the model priced. Hold and omitted rows are not stored. `GET /gemini_response.json` then lists only those priced items until a later Gemini run stores a full set. The userscript is unchanged.

## HTTP

Bind `127.0.0.1` and `LOCAL_API_PORT` only. No auth. CORS allows `https://www.torn.com` on the userscript routes. `GET /full-prompt` and `POST /cursor-suggestion` send no `Access-Control-Allow-Origin`.

**`GET /health`** → `{"ok": true}`.

**`POST /suggest`** — insert one pending `suggest` task with a null `item_id`. No interval check and no listed-item check. Does not call Gemini; the suggest executor claims the row.

| Status | Body | Meaning |
|---|---|---|
| `202` | `{"status":"queued"}` | A new pending row was inserted. |
| `409` | `{"status":"already_open"}` | A `pending` or `running` suggest already exists. |
| `500` | plain text | Database error. |

**`GET /gemini_response.json`** — the latest run, or 404 when none exists. One suggestion object for every item on the latest successful bazaar sync.

| Field | Meaning |
|---|---|
| `received_at`, `context_as_of`, `model` | Run metadata. Times are RFC3339. |
| `item_id`, `item_name` | Identity. |
| `previous_price` | List price at suggest time. |
| `new_price` | Suggested price, or null when `kind` is `omitted`. |
| `kind` | `changed`, `unchanged`, or `omitted`. |
| `reason` | Full sentence. |

Hold reasons name the gap: fresh-ask count, or age of the last Weav3r fetch. An item outside the cap uses `omitted` and says it fell outside the quantity cap, so it was not fetched and not priced. After a cursor run, only priced items are present.

**`GET /full-prompt`** — the live model input at request time. Same build as a Gemini suggest. Not a copy of a failed run. Holds and omitted rows are not included.

```json
{
  "context_as_of": "2026-10-19T12:00:00Z",
  "system": "prompts/system.md with OUTLIER_PCT filled in",
  "context": { "as_of": "2026-10-19T12:00:00Z", "items": [] },
  "response_schema": {}
}
```

| Status | Meaning |
|---|---|
| `200` | Body above. `context.items` is empty when every listed book is unusable. |
| `404` | No currently listed item in the tracked window. |
| `500` | Database or prompt-load error. |

**`POST /cursor-suggestion`** — store a succeeded run from a Cursor (or other) model reply. Does not finish a suggest task. The body carries the `context` object from `GET /full-prompt` and the suggestions array. The server does not rebuild the books.

```json
{
  "model": "the model that priced this reply",
  "context": { "as_of": "2026-10-19T12:00:00Z", "items": [] },
  "suggestions": []
}
```

`suggestions` matches `prompts/response_schema.json`. `model` is required and stored verbatim. `context_as_of` is read from `context.as_of`. An empty `suggestions` array is rejected when `context.items` is not empty. A non-empty partial reply fills each missing item as unchanged. Hold and omitted rows are not stored.

| Status | Body | Meaning |
|---|---|---|
| `201` | `{"status":"stored","run_id":N,"model":"...","suggestions":N}` | Run and rows inserted. |
| `400` | plain text | Invalid body, empty model, missing `context.as_of`, empty items, missing price, duplicate item id, or empty suggestions. |
| `500` | plain text | Database error. |

**`GET /market.json`** — tracked-window items, including stale prices. `as_of` is when the file was built.

Per item: `item_id`, `name`, `category`, and the fields below. A missing call leaves its timestamps null. Prices from an older successful call are still included.

| Field | Meaning |
|---|---|
| `weav3r_fetched_at` | Our last successful Weav3r call. |
| `weav3r_source_at` | `generated_at` from that body. |
| `bazaar_best_ask`, `bazaar_best_qty`, `bazaar_median` | From that snapshot. |
| `torn_fetched_at` | Our last successful item-market call. |
| `torn_source_at` | `cache_timestamp` from that body. |
| `market_best_ask`, `market_best_qty` | From that snapshot. |

## Userscript

`userscripts/Torn Suggest Panel.user.js` matches `https://www.torn.com/*`, connects only to `127.0.0.1` and `localhost`, and calls `http://127.0.0.1:8787`. The script in `oldapp/userscripts/` is not modified.

The panel is a left overlay with a toggle. Two tabs: Suggestions and Market data. A **Suggest** button under the tabs calls `POST /suggest`, disables itself while that request is in flight, and sets the status to `Suggest queued` or `Suggest already running`. It does not wait for Gemini. While the panel is open, both payloads reload every 30 seconds, and once when the panel opens. No edge or profit line. No green or red age colors. No colored card borders.

**Suggestions.** One block per bazaar item, in the order returned.

- Name.
- `changed`: previous price, new price, and the full reason.
- `unchanged`: the price once, and the full reason, including why it was held.
- `omitted`: the word omitted, and the full reason.

**Market data.** One block per tracked item. For Weav3r and for Torn separately: the price line, when we fetched it, how long ago that fetch was, the source timestamp inside the response, and how old that source time is. A null fetch time says there has been no successful response.

**Set suggested prices.** Shown only on `bazaar.php` when the hash starts with `#/manage`. Same behavior as `applySuggestedPrices` in the old script:

1. Load suggestions if they are not already in memory.
2. Build item-id and item-name maps from rows whose `new_price` is not null. Skip `omitted`.
3. Scroll `#bazaarRoot` so lazy rows mount, then return to the top.
4. For each `[class*="item___"]` row, resolve the item from `img[src*="/images/items/{id}/"]`, then from the item name.
5. When the input already equals `new_price`, add `tsp-already` and do not write.
6. Otherwise set the input with the native value setter, dispatch `input` / `change` / `keyup`, and add `tsp-changed`.
7. Status text: `N filled, K already matched, M suggestions with no matching row`.

The player clicks Torn's save. The script does not.

## Configuration

Durations are strings such as `30m`, `2h`, `14d`. Even spacing inside a minute is `60s / rate_per_min` and is not its own variable.

| Variable | Default | Meaning |
|---|---|---|
| `DATABASE_URL` | `postgres://tornsuggest:tornsuggest@127.0.0.1:5432/tornsuggest?sslmode=disable` | Postgres. Matches the compose service. |
| `TORN_API_KEY` | required | Torn API key. |
| `GEMINI_API_KEY` | required | Gemini API key. |
| `GEMINI_MODEL` | `gemini-3.8-flash` | Model id. |
| `PROMPTS_DIR` | `prompts` | Prompt files. |
| `SCHEDULER_TICK` | `15s` | How often the scheduler looks for due work, expired leases, and retention. |
| `TASK_LEASE` | `4m` | Age of `claimed_at` after which a running task is failed. Longer than `SUGGEST_TIMEOUT`. |
| `TASK_RETENTION` | `7d` | Delete finished task rows. |
| `TORN_RATE_PER_MIN` | `30` | Torn rolling minute cap. No daily cap. |
| `TORN_HTTP_TIMEOUT` | `30s` | One Torn call. |
| `TORN_COOLDOWN_ON_RATE_LIMIT` | `1m` | Pause after a Torn rate-limit response with no usable delay. |
| `BAZAAR_SYNC_INTERVAL` | `10m` | Bazaar sync, bazaar-sell sync, and the gap before repeating a failed profile sync. |
| `TORN_MARKET_REFRESH_INTERVAL` | `1h` | Per-item item-market refresh, from the last finished task. |
| `ITEMMARKET_DEPTH` | `100` | `limit` on the item-market call. |
| `WEAV3R_RATE_PER_MIN` | `8` | Weav3r rolling minute cap. |
| `WEAV3R_DAILY_LIMIT` | `900` | Weav3r rolling 24h cap. |
| `WEAV3R_HTTP_TIMEOUT` | `30s` | One Weav3r call. |
| `WEAV3R_COOLDOWN_ON_RATE_LIMIT` | `1m` | Used when a 429 has no `Retry-After`. The header wins when present. |
| `WEAV3R_REFRESH_INTERVAL` | `1h` | Per-item book refresh, from the last finished task. |
| `BOOK_DEPTH` | `100` | `limit` on the Weav3r book call. |
| `TRACKED_ITEM_LIMIT` | `30` | Hard cap on fetched items. |
| `RAW_RETENTION` | `30d` | Delete raw calls and bazaar sells. |
| `QUOTE_RETENTION` | `14d` | Delete quote snapshots. |
| `SUGGESTION_RETENTION` | `30d` | Delete suggestion runs. |
| `FRESHNESS` | `4h` | Max Weav3r `last_checked` age. Not our fetch age. |
| `OUTLIER_PCT` | `10` | Cheap-dump threshold versus the next three asks. |
| `MEDIAN_WINDOW` | `20` | How many cheapest fresh non-outlier asks form the median. |
| `DEPTH_BAND_PCTS` | `1,3` | Percents of the best ask, stored as JSON keys. |
| `CONTEXT_MIN_LISTINGS` | `3` | Below this, that source is not sent to Gemini. |
| `SUGGEST_INTERVAL` | `1h` | Minimum time since the last finished suggest. |
| `SUGGEST_TIMEOUT` | `3m` | Gemini call budget. |
| `CONTEXT_MAX_AGE` | `2h` | Older fetches are omitted from the prompt. |
| `HISTORY_LOOKBACKS` | `1h,6h,24h` | Lookbacks resolved at suggest time. |
| `HISTORY_TOLERANCE` | `45m` | Max distance from `now - lookback` for every lookback. |
| `LOCAL_API_PORT` | `8787` | Port on `127.0.0.1` only. |

`.env.example` lists every variable with these defaults. Real keys stay in `.env`, which is gitignored.

## Postgres 18 and Make

`docker-compose.yml` runs one service:

- Image `postgres:18`. Not `latest`.
- Container name `tornsuggest-db`.
- Publish `127.0.0.1:5432:5432` only.
- Database, user, and password `tornsuggest`.
- A named volume for the data directory.
- Healthcheck `pg_isready`.

`Makefile`:

| Target | Action |
|---|---|
| `make db` | `docker compose up -d --wait` |
| `make db-down` | `docker compose down`. The volume stays. |
| `make test` | `go test ./...` |
| `make lint` | `gofmt -l .`, `go vet ./...`, `golangci-lint run ./...` |
| `make run` | `go run .` |
| `make build` | `go build -o tornsuggest .` |

There is no `suggest` target.

## Modules

| Package | Responsibility |
|---|---|
| `config` | Environment loading and defaults above. |
| `db` | `pgx` pool, migrations, retention deletes. |
| `schedule` | Insert due tasks. Fail expired leases. |
| `tornexec` | Claim and perform Torn task types. |
| `weav3rexec` | Claim and perform Weav3r fetches. Write the quote snapshot with the raw call. |
| `suggest` | Claim `suggest`. Build context, call Gemini, store the run. Shared build for `GET /full-prompt`. Cursor POST merge. |
| `torn` | Torn HTTP client. One method per task type. |
| `weav3r` | Weav3r HTTP client. Book fetch only. |
| `ratelimit` | Minute and daily counts from `api_calls`, even spacing, cooldown from the latest 429. |
| `quotes` | Pure function from a Weav3r book to snapshot fields. |
| `context` | Payload assembly and the usable-book decision. |
| `gemini` | SDK call, schema, parse, drop bad rows. |
| `httpapi` | `GET /health`, `GET /gemini_response.json`, `GET /market.json`, `GET /full-prompt`, `POST /suggest`, `POST /cursor-suggestion`. |

## Left in oldapp

Do not carry these forward: the fixed flower and plushie id list, inventory and wallet sync, buy logs, cost and profit fields, listing-segment history, price tests, price brackets, suggestion anchors, 1h/6h/24h columns, SQLite, and a synchronous Run suggest that waits on Gemini.

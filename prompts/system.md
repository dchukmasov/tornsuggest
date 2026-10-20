# Goal

Set the highest bazaar price the book still supports in size. That is the maximum fair price from this item's market data, not the cheapest ask.

# Profit

Expected proceeds: the price times how much of our listed quantity sells, and how soon. There is no cost in the data. Unsold stock is costly on the order of a day. That is time value, not a deadline.

A thin cheaper listing is not the price. Undercutting it by $1 sells the same units for less. A thick cheaper book is the price, because that quantity sells first. The day-cost applies when that cheaper quantity is large.

When `depth` near `best_ask` is small and `median` is higher, price from `median`, and from `size_ask` when the front is only a 1-lot. When `depth` is large, price inside that cluster, at `median` if `median` sits in it. Do not set `new_price` to `best_ask` or `item_market.best_ask` because it is the cheapest.

# Market data

Buyers take the cheapest bazaar listing. Same-price priority is unknown, so matching a level waits behind its quantity, and more than $1 under a level buys the same place for less money. A new price starts a new span and discards `hours_at_price` and `sold_qty_at_price`.

- A missing number was not measured. It is unknown, not zero.
- `sold_qty_at_price` is 0 when the span exists and nothing sold at that price. It is absent when there is no span.
- `qty_listed_below_us` is 0 when `our_rank` is present and nobody is cheaper. Both are absent while our player id is unknown.
- `hours_at_price` is absent when there is no span, or the span is shorter than the rounding. That is not a measured zero.
- `age_is_lower_bound`: the span started before we observed it. Hours and sales since then are real. The listing may be older. A new price ends that state.
- `rank_is_lower_bound`: the page is full and our price is above every listing on it, so cheaper quantity is at least the quantity on the page.
- `best_ask` and `second_ask`, with their quantities, are price levels after our own row is removed.
- `median` is the median of the cheapest fresh asks after dropping asks more than {{OUTLIER_PCT}} percent under the next three. `fresh_listing_count` still includes those asks.
- `depth` is quantity within 1% and 3% of `best_ask`, not a price. A missing band means no quantity in that band.
- `our_rank` is one plus the number of other listings priced strictly below us.
- `size_ask` is the cheapest level that covers our listed quantity and is not only a 1-lot front. `qty_below_size` is the units strictly cheaper than it. `size_is_lower_bound` means the page ended before that level, so cheaper quantity is at least the quantity on the page and the real level is above `size_ask`.
- `history` values are absolute prices from the snapshot nearest that lookback. A missing lookback was not found. One snapshot is enough to price.
- `item_market`: a cross-check named in `reason`. Buyers pay that ask. Selling there costs the seller 5%. A 1-lot item-market ask can be a bad print. It does not set `new_price`.

# Output

One `set_bazaar_price` per item in `items`, and no other items. Price each item only from that item's fields. `new_price` is any integer Torn dollar amount >= 1, including the current price. `reason` is one or two sentences naming this item's facts. Do not invent a cost, and do not put a cost, edge, or profit figure in the output. Do not buy. Do not recommend the item market.

package context

import (
	"fmt"
	"sort"
	"time"
)

// Params is the suggest-time configuration.
type Params struct {
	MinListings int
	MaxAge      time.Duration
	Lookbacks   []Lookback
	Tolerance   time.Duration
	OwnPlayerID int64
}

// Lookback keeps the configured JSON key, such as "6h".
type Lookback struct {
	Name     string
	Duration time.Duration
}

// Span is the open list-price span.
type Span struct {
	Started time.Time
	Lower   bool
}

// Snap is the latest stored quote for one source.
type Snap struct {
	ObservedAt time.Time
	BestAsk    *int64
	BestQty    *int64
	SecondAsk  *int64
	SecondQty  *int64
	Median     *int64
	Depth      map[string]int64
	Fresh      int
	Outliers   int
	Sellers    int
	Torn       bool
}

// HistSnap is one stored quote used only for lookbacks.
type HistSnap struct {
	ObservedAt time.Time
	BestAsk    *int64
	Median     *int64
}

// Listing is one row of the raw Weav3r page, including our own.
type Listing struct {
	PlayerID int64
	Price    int64
	Qty      int64
}

// Item is one tracked, currently listed item.
type Item struct {
	ID           int64
	Name         string
	Price        int64
	Qty          int64
	Span         *Span
	SoldQty      int64
	Weav         *Snap
	Torn         *Snap
	WeavListings []Listing
	WeavHasMore  bool
	TornListings []Listing
	TornBookFull bool
	WeavCount    int
	WeavOldest   time.Time
	WeavNewest   time.Time
	WeavHistory  []HistSnap
	TornHistory  []HistSnap
}

// Omitted is a listed item outside the tracked window.
type Omitted struct {
	ID    int64
	Name  string
	Price int64
}

// Row is a suggestion stored without calling the model, or a hold.
type Row struct {
	ItemID   int64
	Previous int64
	New      *int64
	Kind     string
	Reason   string
}

// Sent is an item included in the Gemini payload.
type Sent struct {
	ItemID int64
	Price  int64
}

// Payload is the user JSON.
type Payload struct {
	AsOf  time.Time     `json:"as_of"`
	Items []PayloadItem `json:"items"`
}

// PayloadItem is one item with a usable Weav3r book.
type PayloadItem struct {
	ItemID     int64        `json:"item_id"`
	Name       string       `json:"name,omitempty"`
	OurListing OurListing   `json:"our_listing"`
	Bazaar     BazaarBlock  `json:"bazaar"`
	ItemMarket *MarketBlock `json:"item_market,omitempty"`
	History    HistoryMap   `json:"history,omitempty"`
}

// OurListing is the open span.
type OurListing struct {
	Price           int64    `json:"price,omitempty"`
	Quantity        int64    `json:"quantity,omitempty"`
	HoursAtPrice    *float64 `json:"hours_at_price,omitempty"`
	AgeIsLowerBound *bool    `json:"age_is_lower_bound,omitempty"`
	SoldQty         *int64   `json:"sold_qty_at_price,omitempty"`
}

// BazaarBlock is a usable Weav3r book.
type BazaarBlock struct {
	Status             string           `json:"status"`
	AgeSeconds         *int64           `json:"age_seconds,omitempty"`
	FreshListingCount  int              `json:"fresh_listing_count"`
	TrackedForSeconds  *int64           `json:"tracked_for_seconds,omitempty"`
	HistoryPointCount  *int             `json:"history_point_count,omitempty"`
	HistorySpanSeconds *int64           `json:"history_span_seconds,omitempty"`
	BestAsk            *int64           `json:"best_ask,omitempty"`
	BestQty            *int64           `json:"best_qty,omitempty"`
	SecondAsk          *int64           `json:"second_ask,omitempty"`
	SecondQty          *int64           `json:"second_qty,omitempty"`
	Median             *int64           `json:"median,omitempty"`
	Depth              map[string]int64 `json:"depth,omitempty"`
	SellerCount        *int             `json:"seller_count,omitempty"`
	OurRank            *int             `json:"our_rank,omitempty"`
	RankIsLowerBound   *bool            `json:"rank_is_lower_bound,omitempty"`
	QtyListedBelowUs   *int64           `json:"qty_listed_below_us,omitempty"`
	SizeAsk            *int64           `json:"size_ask,omitempty"`
	QtyBelowSize       *int64           `json:"qty_below_size,omitempty"`
	SizeIsLowerBound   *bool            `json:"size_is_lower_bound,omitempty"`
}

// MarketBlock is a usable Torn item-market book.
type MarketBlock struct {
	Status           string `json:"status"`
	AgeSeconds       *int64 `json:"age_seconds,omitempty"`
	BestAsk          *int64 `json:"best_ask,omitempty"`
	BestQty          *int64 `json:"best_qty,omitempty"`
	SecondAsk        *int64 `json:"second_ask,omitempty"`
	SecondQty        *int64 `json:"second_qty,omitempty"`
	SizeAsk          *int64 `json:"size_ask,omitempty"`
	QtyBelowSize     *int64 `json:"qty_below_size,omitempty"`
	SizeIsLowerBound *bool  `json:"size_is_lower_bound,omitempty"`
}

// Cover is the price level that covers our listed quantity past a 1-lot front.
type Cover struct {
	Ask        int64
	QtyBelow   int64
	LowerBound bool
	OK         bool
}

// HistoryMap is omitted when no lookback matched.
type HistoryMap map[string]History

// History is one lookback. Empty price fields are omitted.
type History struct {
	BazaarMedian *int64 `json:"bazaar_median,omitempty"`
	BazaarBest   *int64 `json:"bazaar_best_ask,omitempty"`
	MarketBest   *int64 `json:"market_best_ask,omitempty"`
}

// Result is the Gemini payload plus rows that do not go to the model.
type Result struct {
	Payload Payload
	Holds   []Row
	Omitted []Row
	Sent    []Sent
}

// Assemble builds the user JSON and the hold and omitted rows.
func Assemble(now time.Time, p Params, items []Item, omitted []Omitted) Result {
	now = now.UTC().Truncate(time.Second)
	out := Result{Payload: Payload{AsOf: now, Items: []PayloadItem{}}}
	for _, it := range items {
		st, usable := bookStatus(now, it.Weav, p.MinListings, p.MaxAge)
		if st != "ok" {
			price := it.Price
			out.Holds = append(out.Holds, Row{
				ItemID:   it.ID,
				Previous: it.Price,
				New:      &price,
				Kind:     "unchanged",
				Reason:   holdReason(st, it.Weav, usable, p.MinListings, p.MaxAge, now),
			})
			continue
		}
		out.Payload.Items = append(out.Payload.Items, payloadItem(now, p, it))
		out.Sent = append(out.Sent, Sent{ItemID: it.ID, Price: it.Price})
	}
	for _, it := range omitted {
		out.Omitted = append(out.Omitted, Row{
			ItemID:   it.ID,
			Previous: it.Price,
			Kind:     "omitted",
			Reason:   "This item fell outside the tracked-item cap, so it was not fetched and not priced.",
		})
	}
	return out
}

func payloadItem(now time.Time, p Params, it Item) PayloadItem {
	item := PayloadItem{
		ItemID:     it.ID,
		Name:       it.Name,
		OurListing: ourListing(now, it),
		Bazaar:     bazaarBlock(now, p, it),
	}
	if st, _ := tornStatus(now, it.Torn, it.TornListings, p.MinListings, p.MaxAge); st == "ok" {
		item.ItemMarket = marketBlock(now, it)
	}
	if hist := history(now, p, it); len(hist) > 0 {
		item.History = hist
	}
	return item
}

func ourListing(now time.Time, it Item) OurListing {
	ol := OurListing{}
	if it.Price > 0 {
		ol.Price = it.Price
	}
	if it.Qty > 0 {
		ol.Quantity = it.Qty
	}
	if it.Span == nil {
		return ol
	}
	lower := it.Span.Lower
	ol.AgeIsLowerBound = &lower
	if h := hours(now.Sub(it.Span.Started)); h != nil {
		ol.HoursAtPrice = h
	}
	qty := it.SoldQty
	ol.SoldQty = &qty
	return ol
}

func bazaarBlock(now time.Time, p Params, it Item) BazaarBlock {
	b := BazaarBlock{
		Status:            "ok",
		FreshListingCount: it.Weav.Fresh,
		BestAsk:           positive(it.Weav.BestAsk),
		BestQty:           positive(it.Weav.BestQty),
		SecondAsk:         positive(it.Weav.SecondAsk),
		SecondQty:         positive(it.Weav.SecondQty),
		Median:            positive(it.Weav.Median),
		Depth:             positiveDepth(it.Weav.Depth),
	}
	if age := ageSeconds(now, it.Weav.ObservedAt); age != nil {
		b.AgeSeconds = age
	}
	if it.Weav.Sellers > 0 {
		sellers := it.Weav.Sellers
		b.SellerCount = &sellers
	}
	if it.WeavCount > 0 {
		count := it.WeavCount
		b.HistoryPointCount = &count
	}
	if !it.WeavOldest.IsZero() {
		tracked := int64(now.Sub(it.WeavOldest.UTC()).Seconds())
		if tracked > 0 {
			b.TrackedForSeconds = &tracked
		}
		if !it.WeavNewest.IsZero() {
			span := int64(it.WeavNewest.UTC().Sub(it.WeavOldest.UTC()).Seconds())
			if span > 0 {
				b.HistorySpanSeconds = &span
			}
		}
	}
	if p.OwnPlayerID != 0 {
		rank, qty, lower, ok := Rank(it.WeavListings, p.OwnPlayerID, it.Price, it.WeavHasMore)
		if ok {
			b.OurRank = &rank
			b.RankIsLowerBound = &lower
			b.QtyListedBelowUs = &qty
		}
	}
	applyCover(&b.SizeAsk, &b.QtyBelowSize, &b.SizeIsLowerBound, CoverSize(
		priceLevels(it.WeavListings, p.OwnPlayerID), it.Qty, it.WeavHasMore,
	))
	return b
}

func marketBlock(now time.Time, it Item) *MarketBlock {
	snap := it.Torn
	b := &MarketBlock{
		Status:    "ok",
		BestAsk:   positive(snap.BestAsk),
		BestQty:   positive(snap.BestQty),
		SecondAsk: positive(snap.SecondAsk),
		SecondQty: positive(snap.SecondQty),
	}
	b.AgeSeconds = ageSeconds(now, snap.ObservedAt)
	applyCover(&b.SizeAsk, &b.QtyBelowSize, &b.SizeIsLowerBound, CoverSize(
		priceLevels(it.TornListings, 0), it.Qty, it.TornBookFull,
	))
	return b
}

func history(now time.Time, p Params, it Item) HistoryMap {
	if len(p.Lookbacks) == 0 {
		return nil
	}
	out := HistoryMap{}
	for _, lb := range p.Lookbacks {
		target := now.Add(-lb.Duration)
		var h History
		if s, ok := nearest(it.WeavHistory, target, p.Tolerance); ok {
			h.BazaarMedian = positive(s.Median)
			h.BazaarBest = positive(s.BestAsk)
		}
		if s, ok := nearest(it.TornHistory, target, p.Tolerance); ok {
			h.MarketBest = positive(s.BestAsk)
		}
		if h.BazaarMedian == nil && h.BazaarBest == nil && h.MarketBest == nil {
			continue
		}
		out[lb.Name] = h
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func bookStatus(now time.Time, snap *Snap, min int, maxAge time.Duration) (string, int) {
	if snap == nil {
		return "missing", 0
	}
	if now.Sub(snap.ObservedAt) > maxAge {
		return "stale", 0
	}
	usable := snap.Fresh
	if !snap.Torn {
		usable = snap.Fresh - snap.Outliers
		if usable < 0 {
			usable = 0
		}
	}
	if usable < min {
		return "thin", usable
	}
	return "ok", usable
}

// tornStatus keeps a short book when any returned level has quantity greater than 1.
// Without listings, only the stored row count is used.
func tornStatus(now time.Time, snap *Snap, listings []Listing, min int, maxAge time.Duration) (string, int) {
	if snap == nil {
		return "missing", 0
	}
	if now.Sub(snap.ObservedAt) > maxAge {
		return "stale", 0
	}
	usable := snap.Fresh
	if usable >= min {
		return "ok", usable
	}
	for _, l := range listings {
		if l.Qty > 1 {
			return "ok", usable
		}
	}
	return "thin", usable
}

// CoverSize walks price levels cheapest first until cumulative quantity covers need
// and a level with quantity greater than 1 has been seen.
func CoverSize(levels []Listing, need int64, pageFull bool) Cover {
	if need <= 0 || len(levels) == 0 {
		return Cover{}
	}
	var cum int64
	var sawSize bool
	var lastPrice int64
	for _, lv := range levels {
		lastPrice = lv.Price
		if lv.Qty > 1 {
			sawSize = true
		}
		below := cum
		cum += lv.Qty
		if cum >= need && sawSize {
			return Cover{Ask: lv.Price, QtyBelow: below, OK: true}
		}
	}
	if pageFull {
		return Cover{Ask: lastPrice, QtyBelow: cum, LowerBound: true, OK: true}
	}
	return Cover{}
}

// priceLevels groups listings by price, cheapest first. ownPlayerID 0 keeps every row.
func priceLevels(listings []Listing, ownPlayerID int64) []Listing {
	byPrice := map[int64]int64{}
	for _, l := range listings {
		if ownPlayerID != 0 && l.PlayerID == ownPlayerID {
			continue
		}
		if l.Qty <= 0 {
			continue
		}
		byPrice[l.Price] += l.Qty
	}
	if len(byPrice) == 0 {
		return nil
	}
	prices := make([]int64, 0, len(byPrice))
	for p := range byPrice {
		prices = append(prices, p)
	}
	sort.Slice(prices, func(i, j int) bool { return prices[i] < prices[j] })
	out := make([]Listing, len(prices))
	for i, p := range prices {
		out[i] = Listing{Price: p, Qty: byPrice[p]}
	}
	return out
}

func applyCover(ask, qty **int64, lower **bool, c Cover) {
	if !c.OK {
		return
	}
	a := c.Ask
	q := c.QtyBelow
	*ask = &a
	*qty = &q
	if c.LowerBound {
		t := true
		*lower = &t
	}
}

func holdReason(status string, snap *Snap, usable, min int, maxAge time.Duration, now time.Time) string {
	switch status {
	case "missing":
		return "There has been no successful Weav3r fetch, so this item was not priced. Price left unchanged."
	case "stale":
		age := now.Sub(snap.ObservedAt)
		if age < 0 {
			age = 0
		}
		return fmt.Sprintf("Last Weav3r fetch was %s ago, older than %s. Price left unchanged.", formatDur(age), formatDur(maxAge))
	default:
		return fmt.Sprintf("Weav3r book has %d fresh asks, below the minimum of %d. Price left unchanged.", usable, min)
	}
}

// Rank reports our place on one Weav3r page.
// ok is false while the player id is unknown.
// lower is true when the page is full and our price is above every listing on it.
func Rank(listings []Listing, playerID, price int64, pageFull bool) (rank int, qtyBelow int64, lower, ok bool) {
	if playerID == 0 {
		return 0, 0, false, false
	}
	appeared := false
	others := make([]Listing, 0, len(listings))
	for _, l := range listings {
		if l.Price == price {
			appeared = true
		}
		if l.PlayerID == playerID {
			continue
		}
		others = append(others, l)
	}
	allBelow := true
	for _, l := range others {
		if l.Price < price {
			rank++
			qtyBelow += l.Qty
			continue
		}
		allBelow = false
	}
	rank++
	lower = pageFull && allBelow && !appeared
	return rank, qtyBelow, lower, true
}

func nearest(snaps []HistSnap, target time.Time, tol time.Duration) (HistSnap, bool) {
	var best HistSnap
	var bestDist time.Duration
	found := false
	for _, s := range snaps {
		d := s.ObservedAt.Sub(target)
		if d < 0 {
			d = -d
		}
		if d > tol {
			continue
		}
		if !found || d < bestDist || (d == bestDist && s.ObservedAt.After(best.ObservedAt)) {
			best = s
			bestDist = d
			found = true
		}
	}
	return best, found
}

func positive(n *int64) *int64 {
	if n == nil || *n == 0 {
		return nil
	}
	v := *n
	return &v
}

func positiveDepth(depth map[string]int64) map[string]int64 {
	if len(depth) == 0 {
		return nil
	}
	out := map[string]int64{}
	for k, v := range depth {
		if v > 0 {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func ageSeconds(now, at time.Time) *int64 {
	if at.IsZero() {
		return nil
	}
	sec := int64(now.Sub(at.UTC()).Seconds())
	if sec <= 0 {
		return nil
	}
	return &sec
}

func hours(d time.Duration) *float64 {
	if d <= 0 {
		return nil
	}
	h := float64(int64(d.Hours()*100+0.5)) / 100
	if h == 0 {
		return nil
	}
	return &h
}

func formatDur(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	d = d.Truncate(time.Second)
	hours := d / time.Hour
	d -= hours * time.Hour
	mins := d / time.Minute
	if hours > 0 && mins > 0 {
		return fmt.Sprintf("%dh%dm", hours, mins)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh", hours)
	}
	if mins > 0 {
		return fmt.Sprintf("%dm", mins)
	}
	return fmt.Sprintf("%ds", d/time.Second)
}

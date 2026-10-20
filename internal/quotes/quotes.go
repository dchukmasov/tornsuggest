package quotes

import (
	"sort"
	"strconv"
	"time"
)

// Ask is one Weav3r listing used for quote math.
type Ask struct {
	PlayerID    int64
	Price       int64
	Quantity    int64
	LastChecked time.Time
}

// Params controls one Weav3r snapshot.
type Params struct {
	Now          time.Time
	Freshness    time.Duration
	OutlierPct   float64
	MedianWindow int
	DepthBands   []int
	// OwnPlayerID is removed before the math. Zero means the id is unknown.
	OwnPlayerID int64
}

// Snapshot is the Weav3r quote written for one successful book fetch.
// Best and second are price levels: every fresh ask at that price is summed.
type Snapshot struct {
	BestAsk   *int64
	BestQty   *int64
	SecondAsk *int64
	SecondQty *int64
	Median    *int64
	Depth     map[string]int64
	Fresh     int
	Outliers  int
	Sellers   int
	Usable    int
}

// Listing is one Torn item-market row, in returned order.
type Listing struct {
	Price int64
	Qty   int64
}

// TornSnapshot is the top of the returned item-market book.
type TornSnapshot struct {
	BestAsk   *int64
	BestQty   *int64
	SecondAsk *int64
	SecondQty *int64
	Count     int
}

// Weav computes snapshot fields from one book page.
func Weav(asks []Ask, p Params) Snapshot {
	fresh := make([]Ask, 0, len(asks))
	for _, a := range asks {
		if p.OwnPlayerID != 0 && a.PlayerID == p.OwnPlayerID {
			continue
		}
		if p.Now.Sub(a.LastChecked) > p.Freshness {
			continue
		}
		fresh = append(fresh, a)
	}
	sort.SliceStable(fresh, func(i, j int) bool {
		if fresh[i].Price != fresh[j].Price {
			return fresh[i].Price < fresh[j].Price
		}
		if fresh[i].PlayerID != fresh[j].PlayerID {
			return fresh[i].PlayerID < fresh[j].PlayerID
		}
		return fresh[i].Quantity < fresh[j].Quantity
	})

	pct := p.OutlierPct / 100
	if pct < 0 {
		pct = 0
	}
	outlier := make([]bool, len(fresh))
	outlierCount := 0
	for i := range fresh {
		if i+3 >= len(fresh) {
			continue
		}
		ref := medianInts([]int64{fresh[i+1].Price, fresh[i+2].Price, fresh[i+3].Price})
		if ref > 0 && float64(fresh[i].Price) < float64(ref)*(1-pct) {
			outlier[i] = true
			outlierCount++
		}
	}

	var snap Snapshot
	snap.Fresh = len(fresh)
	snap.Outliers = outlierCount
	snap.Usable = len(fresh) - outlierCount

	sellers := map[int64]struct{}{}
	for _, a := range fresh {
		sellers[a.PlayerID] = struct{}{}
	}
	snap.Sellers = len(sellers)

	var bestPrice, bestQty, secondPrice, secondQty int64
	var hasBest, hasSecond bool
	for _, a := range fresh {
		if !hasBest || a.Price != bestPrice {
			if !hasBest {
				bestPrice = a.Price
				bestQty = a.Quantity
				hasBest = true
				continue
			}
			if !hasSecond {
				secondPrice = a.Price
				secondQty = a.Quantity
				hasSecond = true
				continue
			}
			if a.Price == secondPrice {
				secondQty += a.Quantity
			}
			continue
		}
		bestQty += a.Quantity
	}
	if hasBest {
		snap.BestAsk = &bestPrice
		snap.BestQty = &bestQty
	}
	if hasSecond {
		snap.SecondAsk = &secondPrice
		snap.SecondQty = &secondQty
	}

	var non []int64
	for i, a := range fresh {
		if !outlier[i] {
			non = append(non, a.Price)
		}
	}
	window := p.MedianWindow
	if window <= 0 || window > len(non) {
		window = len(non)
	}
	if window > 0 {
		med := medianInts(non[:window])
		snap.Median = &med
	}

	if hasBest && len(p.DepthBands) > 0 {
		snap.Depth = make(map[string]int64, len(p.DepthBands))
		best := float64(bestPrice)
		for _, band := range p.DepthBands {
			if band < 0 {
				continue
			}
			limit := best * (1 + float64(band)/100)
			var qty int64
			for _, a := range fresh {
				if float64(a.Price) <= limit {
					qty += a.Quantity
				}
			}
			if qty > 0 {
				snap.Depth[strconv.Itoa(band)] = qty
			}
		}
	}
	return snap
}

// Torn keeps the first two returned listings and the listing count.
func Torn(listings []Listing) TornSnapshot {
	var snap TornSnapshot
	snap.Count = len(listings)
	if len(listings) > 0 {
		price := listings[0].Price
		qty := listings[0].Qty
		snap.BestAsk = &price
		snap.BestQty = &qty
	}
	if len(listings) > 1 {
		price := listings[1].Price
		qty := listings[1].Qty
		snap.SecondAsk = &price
		snap.SecondQty = &qty
	}
	return snap
}

func medianInts(vals []int64) int64 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]int64(nil), vals...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	mid := len(cp) / 2
	if len(cp)%2 == 0 {
		return (cp[mid-1] + cp[mid]) / 2
	}
	return cp[mid]
}

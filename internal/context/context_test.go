package context

import (
	"encoding/json"
	"testing"
	"time"
)

func TestRankLowerBoundAndExact(t *testing.T) {
	listings := []Listing{
		{PlayerID: 2, Price: 90, Qty: 1},
		{PlayerID: 3, Price: 100, Qty: 4},
		{PlayerID: 9, Price: 110, Qty: 2},
	}
	rank, qty, lower, ok := Rank(listings, 9, 110, true)
	if !ok || lower || rank != 3 || qty != 5 {
		t.Fatalf("on page rank=%d qty=%d lower=%v ok=%v", rank, qty, lower, ok)
	}

	rank, qty, lower, ok = Rank(listings[:2], 9, 200, true)
	if !ok || !lower || rank != 3 || qty != 5 {
		t.Fatalf("above full page rank=%d qty=%d lower=%v", rank, qty, lower)
	}

	rank, qty, lower, ok = Rank(listings[:2], 9, 200, false)
	if !ok || lower || rank != 3 || qty != 5 {
		t.Fatalf("above short page lower=%v rank=%d qty=%d", lower, rank, qty)
	}

	if _, _, _, ok := Rank(listings, 0, 110, true); ok {
		t.Fatal("unknown player should omit rank")
	}
}

func TestAssembleOmitsThinAndZeroFields(t *testing.T) {
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	best := int64(980)
	bestQty := int64(1)
	second := int64(1000)
	secondQty := int64(8)
	median := int64(1010)
	marketBest := int64(1005)
	marketQty := int64(2)
	oldMedian := int64(1000)
	oldBest := int64(990)
	oldMarket := int64(1000)
	items := []Item{{
		ID:      260,
		Name:    "Example",
		Price:   1000,
		Qty:     4,
		SoldQty: 2,
		Span:    &Span{Started: now.Add(-5*time.Hour - 30*time.Minute), Lower: false},
		Weav: &Snap{
			ObservedAt: now.Add(-20 * time.Minute),
			BestAsk:    &best,
			BestQty:    &bestQty,
			SecondAsk:  &second,
			SecondQty:  &secondQty,
			Median:     &median,
			Depth:      map[string]int64{"1": 3, "3": 20},
			Fresh:      12,
			Sellers:    40,
		},
		Torn: &Snap{
			ObservedAt: now.Add(-15 * time.Minute),
			BestAsk:    &marketBest,
			BestQty:    &marketQty,
			SecondAsk:  &second,
			SecondQty:  &secondQty,
			Fresh:      4,
			Torn:       true,
		},
		WeavListings: []Listing{
			{PlayerID: 2, Price: 980, Qty: 1},
			{PlayerID: 3, Price: 990, Qty: 1},
			{PlayerID: 4, Price: 1000, Qty: 8},
			{PlayerID: 9, Price: 1000, Qty: 4},
		},
		WeavCount:  6,
		WeavOldest: now.Add(-24 * time.Hour),
		WeavNewest: now.Add(-20 * time.Minute),
		WeavHistory: []HistSnap{{
			ObservedAt: now.Add(-6 * time.Hour),
			BestAsk:    &oldBest,
			Median:     &oldMedian,
		}},
		TornHistory: []HistSnap{{
			ObservedAt: now.Add(-6 * time.Hour),
			BestAsk:    &oldMarket,
		}},
	}, {
		ID:    261,
		Name:  "Thin",
		Price: 50,
		Qty:   1,
		Weav:  &Snap{ObservedAt: now.Add(-time.Minute), Fresh: 2, Outliers: 0},
	}}
	res := Assemble(now, Params{
		MinListings: 3,
		MaxAge:      2 * time.Hour,
		Tolerance:   45 * time.Minute,
		OwnPlayerID: 9,
		Lookbacks:   []Lookback{{Name: "6h", Duration: 6 * time.Hour}, {Name: "1h", Duration: time.Hour}},
	}, items, []Omitted{{ID: 262, Name: "Cap", Price: 10}})

	if len(res.Payload.Items) != 1 || res.Payload.Items[0].ItemID != 260 {
		t.Fatalf("payload items %+v", res.Payload.Items)
	}
	if len(res.Holds) != 1 || res.Holds[0].Kind != "unchanged" || res.Holds[0].Reason == "" {
		t.Fatalf("holds %+v", res.Holds)
	}
	if len(res.Omitted) != 1 || res.Omitted[0].Kind != "omitted" || res.Omitted[0].New != nil {
		t.Fatalf("omitted %+v", res.Omitted)
	}
	b := res.Payload.Items[0].Bazaar
	if b.OurRank == nil || *b.OurRank != 3 || b.RankIsLowerBound == nil || *b.RankIsLowerBound {
		t.Fatalf("rank %+v lower %+v", b.OurRank, b.RankIsLowerBound)
	}
	if b.QtyListedBelowUs == nil || *b.QtyListedBelowUs != 2 {
		t.Fatalf("qty below %+v", b.QtyListedBelowUs)
	}
	if b.SizeAsk == nil || *b.SizeAsk != 1000 || b.QtyBelowSize == nil || *b.QtyBelowSize != 2 {
		t.Fatalf("bazaar cover size=%v below=%v", b.SizeAsk, b.QtyBelowSize)
	}
	if b.SizeIsLowerBound != nil {
		t.Fatalf("size lower bound %+v", b.SizeIsLowerBound)
	}
	if res.Payload.Items[0].ItemMarket == nil {
		t.Fatal("expected item market")
	}
	if _, ok := res.Payload.Items[0].History["6h"]; !ok {
		t.Fatalf("history %+v", res.Payload.Items[0].History)
	}
	if _, ok := res.Payload.Items[0].History["1h"]; ok {
		t.Fatal("1h lookback should be absent")
	}
	raw, err := json.Marshal(res.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if json.Valid(raw) == false {
		t.Fatal("invalid json")
	}
}

func TestAssembleMeasuredZeros(t *testing.T) {
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	best := int64(1000)
	bestQty := int64(2)
	median := int64(1010)
	weav := &Snap{
		ObservedAt: now.Add(-time.Minute),
		BestAsk:    &best,
		BestQty:    &bestQty,
		Median:     &median,
		Fresh:      5,
	}
	listings := []Listing{{PlayerID: 9, Price: 1000, Qty: 3}}

	withSpan := Assemble(now, Params{
		MinListings: 3,
		MaxAge:      2 * time.Hour,
		OwnPlayerID: 9,
	}, []Item{{
		ID: 1, Price: 1000, Qty: 3, SoldQty: 0,
		Span: &Span{Started: now.Add(-2 * time.Hour), Lower: false},
		Weav: weav, WeavListings: listings,
	}}, nil)
	if len(withSpan.Payload.Items) != 1 {
		t.Fatalf("payload %+v", withSpan.Payload.Items)
	}
	ol := withSpan.Payload.Items[0].OurListing
	if ol.SoldQty == nil || *ol.SoldQty != 0 {
		t.Fatalf("sold qty %+v", ol.SoldQty)
	}
	b := withSpan.Payload.Items[0].Bazaar
	if b.QtyListedBelowUs == nil || *b.QtyListedBelowUs != 0 {
		t.Fatalf("qty below %+v", b.QtyListedBelowUs)
	}
	raw, err := json.Marshal(withSpan.Payload.Items[0])
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	listing := decoded["our_listing"].(map[string]any)
	if listing["sold_qty_at_price"] != float64(0) {
		t.Fatalf("json sold %v", listing["sold_qty_at_price"])
	}
	bazaar := decoded["bazaar"].(map[string]any)
	if bazaar["qty_listed_below_us"] != float64(0) {
		t.Fatalf("json qty below %v", bazaar["qty_listed_below_us"])
	}

	noSpan := Assemble(now, Params{
		MinListings: 3,
		MaxAge:      2 * time.Hour,
		OwnPlayerID: 0,
	}, []Item{{
		ID: 2, Price: 1000, Qty: 1, SoldQty: 0,
		Weav: weav, WeavListings: listings,
	}}, nil)
	if len(noSpan.Payload.Items) != 1 {
		t.Fatalf("no span payload %+v", noSpan.Payload.Items)
	}
	ol = noSpan.Payload.Items[0].OurListing
	if ol.SoldQty != nil {
		t.Fatalf("unmeasured sold %+v", ol.SoldQty)
	}
	b = noSpan.Payload.Items[0].Bazaar
	if b.OurRank != nil || b.QtyListedBelowUs != nil {
		t.Fatalf("unmeasured rank %+v qty %+v", b.OurRank, b.QtyListedBelowUs)
	}
	raw, err = json.Marshal(noSpan.Payload.Items[0])
	if err != nil {
		t.Fatal(err)
	}
	decoded = map[string]any{}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	listing = decoded["our_listing"].(map[string]any)
	if _, ok := listing["sold_qty_at_price"]; ok {
		t.Fatal("sold_qty_at_price should be absent without a span")
	}
	bazaar = decoded["bazaar"].(map[string]any)
	if _, ok := bazaar["qty_listed_below_us"]; ok {
		t.Fatal("qty_listed_below_us should be absent without player id")
	}
	if _, ok := bazaar["our_rank"]; ok {
		t.Fatal("our_rank should be absent without player id")
	}
}

func TestStaleOmitsPrices(t *testing.T) {
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	best := int64(10)
	res := Assemble(now, Params{MinListings: 3, MaxAge: time.Hour}, []Item{{
		ID:    1,
		Price: 10,
		Weav:  &Snap{ObservedAt: now.Add(-3 * time.Hour), BestAsk: &best, Fresh: 5},
	}}, nil)
	if len(res.Payload.Items) != 0 || len(res.Holds) != 1 {
		t.Fatalf("%+v", res)
	}
	if res.Holds[0].New == nil || *res.Holds[0].New != 10 {
		t.Fatalf("hold price %+v", res.Holds[0].New)
	}
}

func TestCoverSizeWalk(t *testing.T) {
	// 1-lot front, then a size level that covers need=4.
	c := CoverSize([]Listing{
		{Price: 980, Qty: 1},
		{Price: 990, Qty: 1},
		{Price: 1000, Qty: 1},
		{Price: 1010, Qty: 10},
	}, 4, false)
	if !c.OK || c.Ask != 1010 || c.QtyBelow != 3 || c.LowerBound {
		t.Fatalf("front then size %+v", c)
	}

	// First level already has size and covers.
	c = CoverSize([]Listing{{Price: 1000, Qty: 5}}, 4, false)
	if !c.OK || c.Ask != 1000 || c.QtyBelow != 0 || c.LowerBound {
		t.Fatalf("first level size %+v", c)
	}

	// Full page that never reaches a size level.
	c = CoverSize([]Listing{
		{Price: 1, Qty: 1},
		{Price: 2, Qty: 1},
		{Price: 3, Qty: 1},
	}, 4, true)
	if !c.OK || c.Ask != 3 || c.QtyBelow != 3 || !c.LowerBound {
		t.Fatalf("full page lower bound %+v", c)
	}

	// Short complete page of 1-lots.
	c = CoverSize([]Listing{
		{Price: 1, Qty: 1},
		{Price: 2, Qty: 1},
	}, 4, false)
	if c.OK {
		t.Fatalf("short 1-lots should omit %+v", c)
	}
}

func TestCoverSizeGroupsWeavAndDropsOwn(t *testing.T) {
	levels := priceLevels([]Listing{
		{PlayerID: 1, Price: 980, Qty: 1},
		{PlayerID: 2, Price: 980, Qty: 1},
		{PlayerID: 9, Price: 1000, Qty: 50},
		{PlayerID: 3, Price: 1010, Qty: 8},
	}, 9)
	c := CoverSize(levels, 4, false)
	if !c.OK || c.Ask != 1010 || c.QtyBelow != 2 {
		t.Fatalf("grouped cover %+v levels %+v", c, levels)
	}
}

func TestTornThinExceptionForSize(t *testing.T) {
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	best := int64(1000)
	bestQty := int64(5)
	median := int64(1010)
	weav := &Snap{
		ObservedAt: now.Add(-time.Minute),
		BestAsk:    &best,
		BestQty:    &bestQty,
		Median:     &median,
		Fresh:      5,
	}
	marketBest := int64(1005)
	marketQty := int64(5)

	withSize := Assemble(now, Params{MinListings: 3, MaxAge: 2 * time.Hour}, []Item{{
		ID: 1, Price: 1000, Qty: 3,
		Weav: weav,
		Torn: &Snap{
			ObservedAt: now.Add(-time.Minute),
			BestAsk:    &marketBest,
			BestQty:    &marketQty,
			Fresh:      1,
			Torn:       true,
		},
		TornListings: []Listing{{Price: 1005, Qty: 5}},
	}}, nil)
	if len(withSize.Payload.Items) != 1 || withSize.Payload.Items[0].ItemMarket == nil {
		t.Fatalf("size row should keep market %+v", withSize.Payload.Items)
	}
	m := withSize.Payload.Items[0].ItemMarket
	if m.SizeAsk == nil || *m.SizeAsk != 1005 || m.QtyBelowSize == nil || *m.QtyBelowSize != 0 {
		t.Fatalf("torn cover %+v", m)
	}

	twoOnes := Assemble(now, Params{MinListings: 3, MaxAge: 2 * time.Hour}, []Item{{
		ID: 2, Price: 1000, Qty: 3,
		Weav: weav,
		Torn: &Snap{
			ObservedAt: now.Add(-time.Minute),
			BestAsk:    &marketBest,
			BestQty:    int64Ptr(1),
			Fresh:      2,
			Torn:       true,
		},
		TornListings: []Listing{{Price: 1005, Qty: 1}, {Price: 1010, Qty: 1}},
	}}, nil)
	if len(twoOnes.Payload.Items) != 1 || twoOnes.Payload.Items[0].ItemMarket != nil {
		t.Fatalf("two 1-lots should stay thin %+v", twoOnes.Payload.Items)
	}
}

func int64Ptr(n int64) *int64 { return &n }

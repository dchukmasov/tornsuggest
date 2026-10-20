package quotes

import (
	"testing"
	"time"
)

func TestWeavPriceLevelsOutliersAndDepth(t *testing.T) {
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	fresh := now.Add(-time.Minute)
	stale := now.Add(-5 * time.Hour)
	asks := []Ask{
		{PlayerID: 7, Price: 500, Quantity: 9, LastChecked: fresh},
		{PlayerID: 1, Price: 800, Quantity: 1, LastChecked: fresh},
		{PlayerID: 2, Price: 800, Quantity: 2, LastChecked: fresh},
		{PlayerID: 3, Price: 1000, Quantity: 4, LastChecked: fresh},
		{PlayerID: 4, Price: 1000, Quantity: 5, LastChecked: fresh},
		{PlayerID: 5, Price: 1100, Quantity: 8, LastChecked: fresh},
		{PlayerID: 6, Price: 100, Quantity: 50, LastChecked: stale},
	}
	// Both 800 asks are more than 10% under the median of the next three.
	// The last three asks have fewer than three after them and are not outliers.
	snap := Weav(asks, Params{
		Now:          now,
		Freshness:    4 * time.Hour,
		OutlierPct:   10,
		MedianWindow: 20,
		DepthBands:   []int{1, 3},
		OwnPlayerID:  7,
	})
	if snap.Fresh != 5 || snap.Outliers != 2 || snap.Usable != 3 {
		t.Fatalf("counts fresh=%d outliers=%d usable=%d", snap.Fresh, snap.Outliers, snap.Usable)
	}
	if snap.Sellers != 5 {
		t.Fatalf("sellers %d", snap.Sellers)
	}
	if *snap.BestAsk != 800 || *snap.BestQty != 3 {
		t.Fatalf("best %d x %d", *snap.BestAsk, *snap.BestQty)
	}
	if *snap.SecondAsk != 1000 || *snap.SecondQty != 9 {
		t.Fatalf("second %d x %d", *snap.SecondAsk, *snap.SecondQty)
	}
	if snap.Median == nil || *snap.Median != 1000 {
		t.Fatalf("median %v", snap.Median)
	}
	if snap.Depth["1"] != 3 || snap.Depth["3"] != 3 {
		t.Fatalf("depth %+v", snap.Depth)
	}
}

func TestWeavKeepsOwnRowUntilPlayerKnown(t *testing.T) {
	now := time.Now()
	asks := []Ask{{PlayerID: 7, Price: 10, Quantity: 1, LastChecked: now}}
	snap := Weav(asks, Params{Now: now, Freshness: time.Hour, OutlierPct: 10, MedianWindow: 20})
	if snap.Fresh != 1 || snap.BestAsk == nil || *snap.BestAsk != 10 {
		t.Fatalf("%+v", snap)
	}
}

func TestWeavLastAsksAreNotOutliers(t *testing.T) {
	now := time.Now()
	asks := []Ask{
		{PlayerID: 1, Price: 1, Quantity: 1, LastChecked: now},
		{PlayerID: 2, Price: 100, Quantity: 1, LastChecked: now},
		{PlayerID: 3, Price: 100, Quantity: 1, LastChecked: now},
		{PlayerID: 4, Price: 100, Quantity: 1, LastChecked: now},
	}
	snap := Weav(asks, Params{Now: now, Freshness: time.Hour, OutlierPct: 10, MedianWindow: 20})
	if snap.Outliers != 1 {
		t.Fatalf("outliers %d", snap.Outliers)
	}
}

func TestTornTopOfBook(t *testing.T) {
	snap := Torn([]Listing{{Price: 5, Qty: 1}, {Price: 5, Qty: 2}, {Price: 9, Qty: 1}})
	if snap.Count != 3 || *snap.BestAsk != 5 || *snap.BestQty != 1 || *snap.SecondAsk != 5 || *snap.SecondQty != 2 {
		t.Fatalf("%+v", snap)
	}
}

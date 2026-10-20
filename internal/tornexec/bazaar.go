package tornexec

import (
	"sort"
	"time"
)

// ItemState is what we already stored for an item.
type ItemState struct {
	Listed bool
}

// SpanState is the open price span.
type SpanState struct {
	Price   int64
	Started time.Time
	Lower   bool
}

// PayloadItem is one row from a bazaar sync.
type PayloadItem struct {
	ID       int64
	Name     string
	Category string
	Price    int64
	Qty      int64
}

// SpanWrite replaces the open span.
type SpanWrite struct {
	ItemID  int64
	Price   int64
	Started time.Time
	Lower   bool
}

// Update is the listing change from one successful bazaar sync.
type Update struct {
	Upserts []PayloadItem
	Spans   []SpanWrite
	Clear   []int64
	IsOpen  *bool
}

// ApplyBazaar applies one bazaar payload.
// A closed bazaar, or a missing open flag with an empty payload, does not clear listings.
// The first span for an item we have never cleared is a lower bound.
// A relist after a real clear has a known start.
func ApplyBazaar(now time.Time, isOpen *bool, payload []PayloadItem, items map[int64]ItemState, spans map[int64]SpanState) Update {
	now = now.UTC()
	present := make(map[int64]struct{}, len(payload))
	up := Update{IsOpen: isOpen}
	for _, p := range payload {
		if p.ID == 0 {
			continue
		}
		if _, ok := present[p.ID]; ok {
			continue
		}
		present[p.ID] = struct{}{}
		up.Upserts = append(up.Upserts, p)

		existing, hasSpan := spans[p.ID]
		item, hasItem := items[p.ID]
		switch {
		case !hasSpan:
			lower := !hasItem || item.Listed
			up.Spans = append(up.Spans, SpanWrite{ItemID: p.ID, Price: p.Price, Started: now, Lower: lower})
		case existing.Price != p.Price:
			up.Spans = append(up.Spans, SpanWrite{ItemID: p.ID, Price: p.Price, Started: now, Lower: false})
		}
	}
	if isOpen == nil || !*isOpen {
		return up
	}
	clearSet := map[int64]struct{}{}
	for id, item := range items {
		if _, ok := present[id]; ok || !item.Listed {
			continue
		}
		clearSet[id] = struct{}{}
	}
	for id := range spans {
		if _, ok := present[id]; ok {
			continue
		}
		clearSet[id] = struct{}{}
	}
	for id := range clearSet {
		up.Clear = append(up.Clear, id)
	}
	sort.Slice(up.Clear, func(i, j int) bool { return up.Clear[i] < up.Clear[j] })
	return up
}

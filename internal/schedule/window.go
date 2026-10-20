package schedule

import (
	"time"

	"tornsuggest/internal/db"
)

// Item is one catalog row used to choose the tracked window.
type Item struct {
	ID       int64
	Name     string
	Category string
	Listed   bool
	Qty      int64
	Price    int64
	LastSeen *time.Time
}

// WindowItems copies catalog rows into the shape Partition expects.
func WindowItems(rows []db.ItemRow) []Item {
	out := make([]Item, len(rows))
	for i, row := range rows {
		var price, qty int64
		if row.Price != nil {
			price = *row.Price
		}
		if row.Qty != nil {
			qty = *row.Qty
		}
		out[i] = Item{
			ID: row.ID, Name: row.Name, Category: row.Category,
			Listed: row.Listed, Qty: qty, Price: price, LastSeen: row.LastSeen,
		}
	}
	return out
}

// Partition assigns slots to currently listed items first, highest quantity
// then lowest item id. Delisted items fill only leftover slots, newest
// last_seen_listed_at first. Omitted items are listed and outside the cap.
func Partition(items []Item, limit int) (tracked, omitted []Item) {
	if limit < 0 {
		limit = 0
	}
	listed := make([]Item, 0, len(items))
	delisted := make([]Item, 0, len(items))
	for _, it := range items {
		if it.Listed {
			listed = append(listed, it)
		} else {
			delisted = append(delisted, it)
		}
	}
	sortListed(listed)
	sortDelisted(delisted)

	n := limit
	if n > len(listed) {
		n = len(listed)
	}
	tracked = append(tracked, listed[:n]...)
	omitted = append(omitted, listed[n:]...)
	remain := limit - len(tracked)
	if remain > len(delisted) {
		remain = len(delisted)
	}
	if remain > 0 {
		tracked = append(tracked, delisted[:remain]...)
	}
	return tracked, omitted
}

func sortListed(items []Item) {
	for i := 1; i < len(items); i++ {
		j := i
		for j > 0 && listedBefore(items[j], items[j-1]) {
			items[j], items[j-1] = items[j-1], items[j]
			j--
		}
	}
}

func sortDelisted(items []Item) {
	for i := 1; i < len(items); i++ {
		j := i
		for j > 0 && delistedBefore(items[j], items[j-1]) {
			items[j], items[j-1] = items[j-1], items[j]
			j--
		}
	}
}

func listedBefore(a, b Item) bool {
	if a.Qty != b.Qty {
		return a.Qty > b.Qty
	}
	return a.ID < b.ID
}

func delistedBefore(a, b Item) bool {
	switch {
	case a.LastSeen == nil && b.LastSeen == nil:
		return a.ID < b.ID
	case a.LastSeen == nil:
		return false
	case b.LastSeen == nil:
		return true
	case !a.LastSeen.Equal(*b.LastSeen):
		return a.LastSeen.After(*b.LastSeen)
	default:
		return a.ID < b.ID
	}
}

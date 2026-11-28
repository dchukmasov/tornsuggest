package schedule

import (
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
			Listed: row.Listed, Qty: qty, Price: price,
		}
	}
	return out
}

// Partition assigns slots to currently listed items only, highest listed
// value (price times quantity) first, then lowest item id. Delisted items
// are ignored. Omitted items are listed and outside the cap.
func Partition(items []Item, limit int) (tracked, omitted []Item) {
	if limit < 0 {
		limit = 0
	}
	listed := make([]Item, 0, len(items))
	for _, it := range items {
		if it.Listed {
			listed = append(listed, it)
		}
	}
	sortListed(listed)

	n := limit
	if n > len(listed) {
		n = len(listed)
	}
	tracked = append(tracked, listed[:n]...)
	omitted = append(omitted, listed[n:]...)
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

func listedBefore(a, b Item) bool {
	av, bv := a.Price*a.Qty, b.Price*b.Qty
	if av != bv {
		return av > bv
	}
	return a.ID < b.ID
}

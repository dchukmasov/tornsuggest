package schedule

import (
	"testing"
	"time"
)

func TestPartitionPrefersListedQuantity(t *testing.T) {
	older := time.Now().Add(-2 * time.Hour)
	newer := time.Now().Add(-time.Minute)
	items := []Item{
		{ID: 3, Listed: true, Qty: 1},
		{ID: 1, Listed: true, Qty: 5},
		{ID: 2, Listed: true, Qty: 5},
		{ID: 9, Listed: false, LastSeen: &older},
		{ID: 8, Listed: false, LastSeen: &newer},
		{ID: 7, Listed: false},
	}
	tracked, omitted := Partition(items, 2)
	if len(tracked) != 2 || len(omitted) != 1 || omitted[0].ID != 3 {
		t.Fatalf("cap filled by listings tracked %+v omitted %+v", tracked, omitted)
	}
	if tracked[0].ID != 1 || tracked[1].ID != 2 {
		t.Fatalf("listed order %+v", tracked)
	}

	tracked, omitted = Partition(items, 4)
	if len(omitted) != 0 || len(tracked) != 4 {
		t.Fatalf("leftover slot tracked %+v omitted %+v", tracked, omitted)
	}
	if tracked[2].ID != 3 || tracked[3].ID != 8 {
		t.Fatalf("delisted filler %+v", tracked)
	}
}

func TestPartitionNoDelistedWhenListedFillsCap(t *testing.T) {
	seen := time.Now()
	tracked, omitted := Partition([]Item{
		{ID: 1, Listed: true, Qty: 2},
		{ID: 2, Listed: true, Qty: 1},
		{ID: 3, Listed: false, LastSeen: &seen},
	}, 1)
	if len(tracked) != 1 || tracked[0].ID != 1 || len(omitted) != 1 || omitted[0].ID != 2 {
		t.Fatalf("tracked %+v omitted %+v", tracked, omitted)
	}
}

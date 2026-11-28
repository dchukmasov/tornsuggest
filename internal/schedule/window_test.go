package schedule

import (
	"testing"
)

func TestPartitionOrdersByListedValue(t *testing.T) {
	items := []Item{
		{ID: 3, Listed: true, Qty: 5, Price: 10},   // value 50
		{ID: 1, Listed: true, Qty: 1, Price: 1000}, // value 1000
		{ID: 2, Listed: true, Qty: 2, Price: 100},  // value 200
		{ID: 9, Listed: false, Qty: 99, Price: 99},
	}
	tracked, omitted := Partition(items, 2)
	if len(tracked) != 2 || len(omitted) != 1 || omitted[0].ID != 3 {
		t.Fatalf("cap filled by value tracked %+v omitted %+v", tracked, omitted)
	}
	if tracked[0].ID != 1 || tracked[1].ID != 2 {
		t.Fatalf("listed order %+v", tracked)
	}
}

func TestPartitionTieBreaksByLowestID(t *testing.T) {
	tracked, omitted := Partition([]Item{
		{ID: 5, Listed: true, Qty: 2, Price: 50},
		{ID: 2, Listed: true, Qty: 1, Price: 100},
		{ID: 3, Listed: true, Qty: 4, Price: 25},
	}, 2)
	if len(tracked) != 2 || len(omitted) != 1 {
		t.Fatalf("tracked %+v omitted %+v", tracked, omitted)
	}
	if tracked[0].ID != 2 || tracked[1].ID != 3 || omitted[0].ID != 5 {
		t.Fatalf("tie order tracked %+v omitted %+v", tracked, omitted)
	}
}

func TestPartitionIgnoresDelisted(t *testing.T) {
	tracked, omitted := Partition([]Item{
		{ID: 1, Listed: true, Qty: 2, Price: 10},
		{ID: 2, Listed: true, Qty: 1, Price: 10},
		{ID: 3, Listed: false, Qty: 100, Price: 100},
	}, 4)
	if len(omitted) != 0 || len(tracked) != 2 {
		t.Fatalf("delisted ignored tracked %+v omitted %+v", tracked, omitted)
	}
	if tracked[0].ID != 1 || tracked[1].ID != 2 {
		t.Fatalf("listed only %+v", tracked)
	}
}

func TestPartitionNoDelistedWhenListedFillsCap(t *testing.T) {
	tracked, omitted := Partition([]Item{
		{ID: 1, Listed: true, Qty: 2, Price: 10},
		{ID: 2, Listed: true, Qty: 1, Price: 10},
		{ID: 3, Listed: false, Qty: 1, Price: 1},
	}, 1)
	if len(tracked) != 1 || tracked[0].ID != 1 || len(omitted) != 1 || omitted[0].ID != 2 {
		t.Fatalf("tracked %+v omitted %+v", tracked, omitted)
	}
}

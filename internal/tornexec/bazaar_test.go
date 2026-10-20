package tornexec

import (
	"testing"
	"time"
)

func TestApplyBazaarSpansAndClear(t *testing.T) {
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	started := now.Add(-time.Hour)
	open := true
	closed := false

	items := map[int64]ItemState{1: {Listed: true}, 2: {Listed: true}, 4: {Listed: false}}
	spans := map[int64]SpanState{
		1: {Price: 10, Started: started, Lower: true},
		2: {Price: 20, Started: started, Lower: true},
	}
	up := ApplyBazaar(now, &open, []PayloadItem{
		{ID: 1, Name: "Same", Category: "Flower", Price: 10, Qty: 3},
		{ID: 3, Name: "New", Category: "Plushie", Price: 30, Qty: 1},
		{ID: 4, Name: "Back", Category: "Flower", Price: 40, Qty: 2},
	}, items, spans)
	if len(up.Clear) != 1 || up.Clear[0] != 2 {
		t.Fatalf("clear %+v", up.Clear)
	}
	if len(up.Spans) != 2 {
		t.Fatalf("spans %+v", up.Spans)
	}
	for _, s := range up.Spans {
		switch s.ItemID {
		case 3:
			if !s.Lower || !s.Started.Equal(now) {
				t.Fatalf("first sight %+v", s)
			}
		case 4:
			if s.Lower {
				t.Fatalf("relist should be known %+v", s)
			}
		default:
			t.Fatalf("unexpected span %d", s.ItemID)
		}
	}

	changed := ApplyBazaar(now, &open, []PayloadItem{{ID: 1, Price: 11, Qty: 3}}, items, spans)
	if len(changed.Spans) != 1 || changed.Spans[0].Lower || changed.Spans[0].Price != 11 {
		t.Fatalf("price change %+v", changed.Spans)
	}

	kept := ApplyBazaar(now, &closed, nil, items, spans)
	if len(kept.Clear) != 0 || len(kept.Upserts) != 0 {
		t.Fatalf("closed empty should keep listings %+v", kept)
	}
	missing := ApplyBazaar(now, nil, nil, items, spans)
	if len(missing.Clear) != 0 {
		t.Fatal("missing flag should keep listings")
	}
}

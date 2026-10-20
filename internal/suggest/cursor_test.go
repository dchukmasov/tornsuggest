package suggest

import (
	"encoding/json"
	"testing"
	"time"
)

func TestPrepareCursorChangedUnchangedAndOmitted(t *testing.T) {
	asOf := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	ctx, err := json.Marshal(map[string]any{
		"as_of": asOf,
		"items": []map[string]any{
			{"item_id": 1, "our_listing": map[string]any{"price": 100}},
			{"item_id": 2, "our_listing": map[string]any{"price": 50}},
			{"item_id": 3, "our_listing": map[string]any{"price": 80}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	sugs, err := json.Marshal([]map[string]any{
		{"action": "set_bazaar_price", "item_id": 1, "new_price": 90, "reason": "Pack below us."},
		{"action": "set_bazaar_price", "item_id": 3, "new_price": 80, "reason": "Hold the pack."},
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := PrepareCursor(CursorBody{Model: "cursor", Context: ctx, Suggestions: sugs})
	if err != nil {
		t.Fatal(err)
	}
	if run.Model != "cursor" || !run.ContextAsOf.Equal(asOf) {
		t.Fatalf("%+v", run)
	}
	if len(run.Rows) != 3 {
		t.Fatalf("rows %+v", run.Rows)
	}
	if run.Rows[0].Kind != "changed" || run.Rows[0].New == nil || *run.Rows[0].New != 90 {
		t.Fatalf("changed %+v", run.Rows[0])
	}
	if run.Rows[1].Kind != "unchanged" || run.Rows[1].Reason != "Model omitted this item. Price left unchanged." {
		t.Fatalf("omitted %+v", run.Rows[1])
	}
	if run.Rows[2].Kind != "unchanged" || run.Rows[2].Reason != "Hold the pack. Price left unchanged." {
		t.Fatalf("same price %+v", run.Rows[2])
	}
}

func TestPrepareCursorRejectsEmptySuggestions(t *testing.T) {
	ctx := []byte(`{"as_of":"2026-10-19T12:00:00Z","items":[{"item_id":1,"our_listing":{"price":100}}]}`)
	_, err := PrepareCursor(CursorBody{Model: "cursor", Context: ctx, Suggestions: []byte(`[]`)})
	if err == nil {
		t.Fatal("expected empty suggestions error")
	}
}

func TestPrepareCursorRejectsMissingModel(t *testing.T) {
	ctx := []byte(`{"as_of":"2026-10-19T12:00:00Z","items":[{"item_id":1,"our_listing":{"price":100}}]}`)
	sugs := []byte(`[{"action":"set_bazaar_price","item_id":1,"new_price":90,"reason":"ok"}]`)
	_, err := PrepareCursor(CursorBody{Context: ctx, Suggestions: sugs})
	if err == nil {
		t.Fatal("expected model error")
	}
}

func TestPrepareCursorRejectsDuplicateItem(t *testing.T) {
	ctx := []byte(`{"as_of":"2026-10-19T12:00:00Z","items":[
		{"item_id":1,"our_listing":{"price":100}},
		{"item_id":1,"our_listing":{"price":110}}
	]}`)
	sugs := []byte(`[{"action":"set_bazaar_price","item_id":1,"new_price":90,"reason":"ok"}]`)
	_, err := PrepareCursor(CursorBody{Model: "cursor", Context: ctx, Suggestions: sugs})
	if err == nil {
		t.Fatal("expected duplicate error")
	}
}

package suggest

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"tornsuggest/internal/db"
	"tornsuggest/internal/gemini"
)

// CursorBody is the POST /cursor-suggestion request.
type CursorBody struct {
	Model       string          `json:"model"`
	Context     json.RawMessage `json:"context"`
	Suggestions json.RawMessage `json:"suggestions"`
}

// CursorRun is a validated cursor suggest ready to store.
type CursorRun struct {
	Model       string
	ContextAsOf time.Time
	Context     json.RawMessage
	Rows        []db.SuggestionRow
}

// PrepareCursor validates the body and merges suggestions into priced rows.
func PrepareCursor(body CursorBody) (CursorRun, error) {
	body.Model = strings.TrimSpace(body.Model)
	if body.Model == "" {
		return CursorRun{}, fmt.Errorf("model is required")
	}
	if len(body.Context) == 0 {
		return CursorRun{}, fmt.Errorf("context is required")
	}
	var payload struct {
		AsOf  time.Time `json:"as_of"`
		Items []struct {
			ItemID     int64 `json:"item_id"`
			OurListing struct {
				Price int64 `json:"price"`
			} `json:"our_listing"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body.Context, &payload); err != nil {
		return CursorRun{}, fmt.Errorf("context: %w", err)
	}
	if payload.AsOf.IsZero() {
		return CursorRun{}, fmt.Errorf("context.as_of is required")
	}
	if len(payload.Items) == 0 {
		return CursorRun{}, fmt.Errorf("context.items is empty")
	}
	seen := map[int64]bool{}
	sent := make([]gemini.Sent, 0, len(payload.Items))
	for _, it := range payload.Items {
		if it.ItemID == 0 {
			return CursorRun{}, fmt.Errorf("context item missing item_id")
		}
		if it.OurListing.Price < 1 {
			return CursorRun{}, fmt.Errorf("item %d missing our_listing.price", it.ItemID)
		}
		if seen[it.ItemID] {
			return CursorRun{}, fmt.Errorf("duplicate item_id %d", it.ItemID)
		}
		seen[it.ItemID] = true
		sent = append(sent, gemini.Sent{ItemID: it.ItemID, Price: it.OurListing.Price})
	}
	raw := body.Suggestions
	if len(raw) == 0 {
		return CursorRun{}, fmt.Errorf("suggestions is required")
	}
	// Accept either {"suggestions":[...]} or a bare array.
	if raw[0] == '[' {
		wrapped, err := json.Marshal(map[string]json.RawMessage{"suggestions": raw})
		if err != nil {
			return CursorRun{}, err
		}
		raw = wrapped
	}
	model, err := gemini.Parse(string(raw))
	if err != nil {
		return CursorRun{}, err
	}
	if len(model) == 0 {
		return CursorRun{}, fmt.Errorf("suggestions is empty")
	}
	merged := gemini.Merge(model, sent)
	rows := make([]db.SuggestionRow, len(merged))
	for i, row := range merged {
		rows[i] = db.SuggestionRow{
			ItemID: row.ItemID, Previous: row.Previous, New: row.New, Kind: row.Kind, Reason: row.Reason,
		}
	}
	return CursorRun{
		Model: body.Model, ContextAsOf: payload.AsOf.UTC(), Context: body.Context, Rows: rows,
	}, nil
}

package torn

import (
	"encoding/json"
	"fmt"
	"time"
)

// BazaarItem is one personal-bazaar row.
type BazaarItem struct {
	ID       int64
	Name     string
	Category string
	Price    int64
	Qty      int64
}

// ParseBazaar reads GET /user?selections=bazaar.
// Category is Torn's item type. A missing open flag leaves isOpen nil.
func ParseBazaar(body []byte) ([]BazaarItem, *bool, error) {
	var raw struct {
		Bazaar json.RawMessage `json:"bazaar"`
		IsOpen *bool           `json:"bazaar_is_open"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, nil, fmt.Errorf("decode bazaar: %w", err)
	}
	if len(raw.Bazaar) == 0 || string(raw.Bazaar) == "null" {
		return nil, raw.IsOpen, nil
	}
	var rows []struct {
		ID       int64  `json:"ID"`
		IDLower  int64  `json:"id"`
		Name     string `json:"name"`
		Type     string `json:"type"`
		Quantity int64  `json:"quantity"`
		Price    int64  `json:"price"`
	}
	if err := json.Unmarshal(raw.Bazaar, &rows); err != nil {
		return nil, nil, fmt.Errorf("decode bazaar items: %w", err)
	}
	items := make([]BazaarItem, 0, len(rows))
	for _, row := range rows {
		id := row.ID
		if id == 0 {
			id = row.IDLower
		}
		if id == 0 {
			continue
		}
		items = append(items, BazaarItem{
			ID: id, Name: row.Name, Category: row.Type, Price: row.Price, Qty: row.Quantity,
		})
	}
	return items, raw.IsOpen, nil
}

// ParseProfile reads the authenticated player id.
func ParseProfile(body []byte) (int64, error) {
	var resp struct {
		Profile struct {
			ID int64 `json:"id"`
		} `json:"profile"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, fmt.Errorf("decode profile: %w", err)
	}
	if resp.Profile.ID == 0 {
		return 0, fmt.Errorf("torn profile: empty player id")
	}
	return resp.Profile.ID, nil
}

// Sell is one bazaar-sell log row.
type Sell struct {
	LogID     string
	SoldAt    time.Time
	ItemID    int64
	Qty       int64
	UnitPrice int64
}

// ParseSells reads log type 1226. Rows that are not a single-item sale are skipped.
func ParseSells(body []byte) ([]Sell, error) {
	var resp struct {
		Log []struct {
			ID        flexID `json:"id"`
			Timestamp int64  `json:"timestamp"`
			Details   struct {
				ID int `json:"id"`
			} `json:"details"`
			Data json.RawMessage `json:"data"`
		} `json:"log"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode logs: %w", err)
	}
	out := make([]Sell, 0, len(resp.Log))
	for _, row := range resp.Log {
		if row.Details.ID != 0 && row.Details.ID != 1226 {
			continue
		}
		if row.ID == "" || row.Timestamp <= 0 {
			continue
		}
		var data struct {
			Items []struct {
				ID  int64 `json:"id"`
				Qty int64 `json:"qty"`
			} `json:"items"`
			CostEach *int64 `json:"cost_each"`
			Price    *int64 `json:"price"`
		}
		if json.Unmarshal(row.Data, &data) != nil || len(data.Items) != 1 {
			continue
		}
		item := data.Items[0]
		if item.ID == 0 || item.Qty <= 0 {
			continue
		}
		var unit int64
		switch {
		case data.CostEach != nil:
			unit = *data.CostEach
		case data.Price != nil:
			unit = *data.Price
		}
		if unit <= 0 {
			continue
		}
		out = append(out, Sell{
			LogID:     string(row.ID),
			SoldAt:    time.Unix(row.Timestamp, 0).UTC(),
			ItemID:    item.ID,
			Qty:       item.Qty,
			UnitPrice: unit,
		})
	}
	return out, nil
}

// MarketListing is one item-market row in returned order.
type MarketListing struct {
	Price int64
	Qty   int64
}

// ParseItemMarket reads the item-market book and cache timestamp.
func ParseItemMarket(body []byte) ([]MarketListing, time.Time, bool, error) {
	var resp struct {
		ItemMarket struct {
			Listings []struct {
				Price  int64 `json:"price"`
				Amount int64 `json:"amount"`
			} `json:"listings"`
			CacheTimestamp int64 `json:"cache_timestamp"`
		} `json:"itemmarket"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, time.Time{}, false, fmt.Errorf("decode itemmarket: %w", err)
	}
	listings := make([]MarketListing, 0, len(resp.ItemMarket.Listings))
	for _, row := range resp.ItemMarket.Listings {
		listings = append(listings, MarketListing{Price: row.Price, Qty: row.Amount})
	}
	if resp.ItemMarket.CacheTimestamp <= 0 {
		return listings, time.Time{}, false, nil
	}
	return listings, time.Unix(resp.ItemMarket.CacheTimestamp, 0).UTC(), true, nil
}

type flexID string

func (f *flexID) UnmarshalJSON(b []byte) error {
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = flexID(s)
		return nil
	}
	*f = flexID(b)
	return nil
}

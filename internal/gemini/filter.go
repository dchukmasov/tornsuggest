package gemini

import "strings"

// Sent is an item that was included in the user JSON.
type Sent struct {
	ItemID int64
	Price  int64
}

// Stored is a suggestion row for one sent item.
type Stored struct {
	ItemID   int64
	Previous int64
	New      *int64
	Kind     string
	Reason   string
}

// Merge drops unknown ids, duplicate ids, and prices below 1.
// A sent item the model left out is unchanged at the current price.
func Merge(model []ModelRow, sent []Sent) []Stored {
	seen := map[int64]bool{}
	got := map[int64]ModelRow{}
	for _, row := range model {
		if row.Action != "set_bazaar_price" || row.ItemID == 0 || row.NewPrice < 1 || seen[row.ItemID] {
			continue
		}
		seen[row.ItemID] = true
		got[row.ItemID] = row
	}
	out := make([]Stored, 0, len(sent))
	for _, item := range sent {
		price := item.Price
		row, ok := got[item.ItemID]
		if !ok {
			out = append(out, Stored{
				ItemID: item.ItemID, Previous: item.Price, New: &price, Kind: "unchanged",
				Reason: "Model omitted this item. Price left unchanged.",
			})
			continue
		}
		if row.NewPrice == item.Price {
			out = append(out, Stored{
				ItemID: item.ItemID, Previous: item.Price, New: &price, Kind: "unchanged",
				Reason: unchangedReason(row.Reason),
			})
			continue
		}
		next := row.NewPrice
		out = append(out, Stored{
			ItemID: item.ItemID, Previous: item.Price, New: &next, Kind: "changed",
			Reason: strings.TrimSpace(row.Reason),
		})
	}
	return out
}

func unchangedReason(model string) string {
	model = strings.TrimSpace(model)
	if model == "" {
		return "Price left unchanged."
	}
	return model + " Price left unchanged."
}

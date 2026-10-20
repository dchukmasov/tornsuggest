package gemini

import "testing"

func TestMergeDropsBadRows(t *testing.T) {
	sent := []Sent{{ItemID: 1, Price: 100}, {ItemID: 2, Price: 50}, {ItemID: 3, Price: 80}}
	model := []ModelRow{
		{Action: "set_bazaar_price", ItemID: 1, NewPrice: 90, Reason: "Pack below us."},
		{Action: "set_bazaar_price", ItemID: 1, NewPrice: 10, Reason: "duplicate"},
		{Action: "buy", ItemID: 2, NewPrice: 40, Reason: "no"},
		{Action: "set_bazaar_price", ItemID: 9, NewPrice: 5, Reason: "unknown"},
		{Action: "set_bazaar_price", ItemID: 3, NewPrice: 80, Reason: "Hold the pack."},
		{Action: "set_bazaar_price", ItemID: 4, NewPrice: 0, Reason: "bad"},
	}
	rows := Merge(model, sent)
	if len(rows) != 3 {
		t.Fatalf("%+v", rows)
	}
	if rows[0].Kind != "changed" || rows[0].New == nil || *rows[0].New != 90 {
		t.Fatalf("changed %+v", rows[0])
	}
	if rows[1].Kind != "unchanged" || rows[1].Reason != "Model omitted this item. Price left unchanged." {
		t.Fatalf("omitted %+v", rows[1])
	}
	if rows[2].Kind != "unchanged" || rows[2].Reason != "Hold the pack. Price left unchanged." {
		t.Fatalf("same price %+v", rows[2])
	}
}

package torn

import "testing"

func TestClassifyRateLimitAndAuth(t *testing.T) {
	outcome, msg := Classify(200, []byte(`{"error":{"code":5,"error":"Too many requests"}}`))
	if outcome != "rate_limited" || msg == "" {
		t.Fatalf("%s %s", outcome, msg)
	}
	outcome, _ = Classify(429, []byte(`{}`))
	if outcome != "rate_limited" {
		t.Fatal(outcome)
	}
	outcome, _ = Classify(200, []byte(`{"error":{"code":2,"error":"Incorrect key"}}`))
	if outcome != "http_error" {
		t.Fatal(outcome)
	}
	outcome, _ = Classify(200, []byte(`{"profile":{"id":1}}`))
	if outcome != "ok" {
		t.Fatal(outcome)
	}
}

func TestParseBazaarProfileSellsAndMarket(t *testing.T) {
	items, open, err := ParseBazaar([]byte(`{
		"bazaar":[{"ID":260,"name":"Example","type":"Flower","quantity":4,"price":1000}],
		"bazaar_is_open":true
	}`))
	if err != nil || open == nil || !*open || len(items) != 1 || items[0].Category != "Flower" {
		t.Fatalf("%+v %v %v", items, open, err)
	}
	items, open, err = ParseBazaar([]byte(`{"bazaar":[],"bazaar_is_open":false}`))
	if err != nil || open == nil || *open || len(items) != 0 {
		t.Fatalf("closed %+v %v", items, open)
	}
	items, open, err = ParseBazaar([]byte(`{"bazaar":[]}`))
	if err != nil || open != nil || len(items) != 0 {
		t.Fatalf("missing flag %+v %v %v", items, open, err)
	}

	id, err := ParseProfile([]byte(`{"profile":{"id":42}}`))
	if err != nil || id != 42 {
		t.Fatal(id, err)
	}

	sells, err := ParseSells([]byte(`{"log":[{
		"id":"abc","timestamp":1700000000,
		"details":{"id":1226},
		"data":{"items":[{"id":260,"qty":2}],"cost_each":1000,"cost_total":2000}
	},{
		"id":99,"timestamp":1700000001,
		"details":{"id":1112},
		"data":{"items":[{"id":1,"qty":1}],"cost_each":1}
	}]}`))
	if err != nil || len(sells) != 1 || sells[0].LogID != "abc" || sells[0].Qty != 2 || sells[0].UnitPrice != 1000 {
		t.Fatalf("%+v %v", sells, err)
	}

	listings, cache, ok, err := ParseItemMarket([]byte(`{"itemmarket":{
		"listings":[{"price":1005,"amount":2},{"price":1010,"amount":4}],
		"cache_timestamp":1700000000
	}}`))
	if err != nil || !ok || len(listings) != 2 || listings[0].Qty != 2 || cache.Unix() != 1700000000 {
		t.Fatalf("%+v %v %v", listings, cache, err)
	}
}

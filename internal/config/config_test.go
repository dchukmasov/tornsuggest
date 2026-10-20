package config

import (
	"testing"
	"time"
)

func TestParseDurationDays(t *testing.T) {
	d, err := parseDuration("14d")
	if err != nil {
		t.Fatal(err)
	}
	if d != 14*24*time.Hour {
		t.Fatalf("got %s", d)
	}
	if _, err := parseDuration("1h"); err != nil {
		t.Fatal(err)
	}
}

func TestParseLookbacks(t *testing.T) {
	lbs, err := parseLookbacks("1h,6h,24h")
	if err != nil {
		t.Fatal(err)
	}
	if len(lbs) != 3 || lbs[1].Name != "6h" || lbs[1].Duration != 6*time.Hour {
		t.Fatalf("%+v", lbs)
	}
}

func TestQuoteRetentionCoversLookback(t *testing.T) {
	t.Setenv("TORN_API_KEY", "k")
	t.Setenv("GEMINI_API_KEY", "g")
	t.Setenv("QUOTE_RETENTION", "30m")
	t.Setenv("HISTORY_LOOKBACKS", "1h")
	if _, err := Load(); err == nil {
		t.Fatal("expected retention error")
	}
}

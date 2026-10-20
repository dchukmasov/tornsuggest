package ratelimit

import (
	"context"
	"testing"
	"time"
)

type fakeStore struct {
	calls   []time.Time
	rateAt  time.Time
	headers []byte
	hasRate bool
}

func (f fakeStore) CountCalls(_ context.Context, _ string, since time.Time) (int, error) {
	n := 0
	for _, c := range f.calls {
		if c.After(since) {
			n++
		}
	}
	return n, nil
}

func (f fakeStore) CallAtOffset(_ context.Context, _ string, since time.Time, offset int) (time.Time, bool, error) {
	var hits []time.Time
	for _, c := range f.calls {
		if c.After(since) {
			hits = append(hits, c)
		}
	}
	if offset < 0 || offset >= len(hits) {
		return time.Time{}, false, nil
	}
	return hits[offset], true, nil
}

func (f fakeStore) LatestRateLimit(context.Context, string) (time.Time, []byte, bool, error) {
	return f.rateAt, f.headers, f.hasRate, nil
}

func TestWaitForSpacingCapAndCooldown(t *testing.T) {
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	store := fakeStore{}
	lim := New(store, "weav3r", 8, 900, time.Minute)
	lim.Mark(now)
	wait, err := lim.Wait(context.Background(), now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if wait != 7500*time.Millisecond-time.Second {
		t.Fatalf("spacing wait %s", wait)
	}

	calls := make([]time.Time, 8)
	for i := range calls {
		calls[i] = now.Add(-50*time.Second + time.Duration(i)*time.Second)
	}
	store.calls = calls
	lim = New(store, "weav3r", 8, 900, time.Minute)
	wait, err = lim.Wait(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	if wait < 9*time.Second || wait > 11*time.Second {
		t.Fatalf("cap wait %s", wait)
	}

	store = fakeStore{rateAt: now.Add(-10 * time.Second), headers: []byte(`{"Retry-After":["30"]}`), hasRate: true}
	lim = New(store, "torn", 30, 0, time.Minute)
	wait, err = lim.Wait(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	if wait != 20*time.Second {
		t.Fatalf("cooldown wait %s", wait)
	}
}

func TestCooldownFallback(t *testing.T) {
	if CooldownDelay(nil, time.Minute) != time.Minute {
		t.Fatal("nil headers")
	}
	if CooldownDelay([]byte(`{"Retry-After":["0"]}`), time.Minute) != time.Minute {
		t.Fatal("non-positive")
	}
	if CooldownDelay([]byte(`{"retry-after":["15"]}`), time.Minute) != 15*time.Second {
		t.Fatal("seconds")
	}
}

func TestHasRoom(t *testing.T) {
	now := time.Now()
	store := fakeStore{calls: []time.Time{now.Add(-time.Second)}}
	lim := New(store, "torn", 1, 0, time.Minute)
	ok, err := lim.HasRoom(context.Background(), now)
	if err != nil || ok {
		t.Fatalf("ok %v err %v", ok, err)
	}
}

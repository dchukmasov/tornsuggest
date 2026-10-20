package ratelimit

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Store reads call history. A local refusal is not a row.
type Store interface {
	CountCalls(ctx context.Context, provider string, since time.Time) (int, error)
	CallAtOffset(ctx context.Context, provider string, since time.Time, offset int) (time.Time, bool, error)
	LatestRateLimit(ctx context.Context, provider string) (at time.Time, headers []byte, ok bool, err error)
}

// Limiter enforces stored caps, a cooldown taken from the latest 429, and
// in-process spacing of one minute divided by the per-minute cap.
type Limiter struct {
	store     Store
	provider  string
	perMin    int
	perDay    int
	spacing   time.Duration
	cooldown  time.Duration
	mu        sync.Mutex
	lastStart time.Time
}

func New(store Store, provider string, perMin, perDay int, cooldown time.Duration) *Limiter {
	spacing := time.Duration(0)
	if perMin > 0 {
		spacing = time.Minute / time.Duration(perMin)
	}
	return &Limiter{
		store:    store,
		provider: provider,
		perMin:   perMin,
		perDay:   perDay,
		spacing:  spacing,
		cooldown: cooldown,
	}
}

// HasRoom reports whether the stored minute and daily caps still have a slot.
// It ignores cooldown and in-process spacing.
func (l *Limiter) HasRoom(ctx context.Context, now time.Time) (bool, error) {
	minute, err := l.store.CountCalls(ctx, l.provider, now.Add(-time.Minute))
	if err != nil {
		return false, err
	}
	if l.perMin > 0 && minute >= l.perMin {
		return false, nil
	}
	if l.perDay > 0 {
		day, err := l.store.CountCalls(ctx, l.provider, now.Add(-24*time.Hour))
		if err != nil {
			return false, err
		}
		if day >= l.perDay {
			return false, nil
		}
	}
	return true, nil
}

// Wait is how long the executor should pause before claiming a task.
// Zero means a call is allowed now.
func (l *Limiter) Wait(ctx context.Context, now time.Time) (time.Duration, error) {
	wait := time.Duration(0)
	l.mu.Lock()
	if !l.lastStart.IsZero() {
		if remain := l.lastStart.Add(l.spacing).Sub(now); remain > wait {
			wait = remain
		}
	}
	l.mu.Unlock()

	if until, ok, err := l.cooldownUntil(ctx); err != nil {
		return 0, err
	} else if ok {
		if remain := until.Sub(now); remain > wait {
			wait = remain
		}
	}

	minuteWait, err := l.windowWait(ctx, now, time.Minute, l.perMin)
	if err != nil {
		return 0, err
	}
	if minuteWait > wait {
		wait = minuteWait
	}
	if l.perDay > 0 {
		dayWait, err := l.windowWait(ctx, now, 24*time.Hour, l.perDay)
		if err != nil {
			return 0, err
		}
		if dayWait > wait {
			wait = dayWait
		}
	}
	if wait < 0 {
		return 0, nil
	}
	return wait, nil
}

// Mark records the start of a call that is about to leave the process.
func (l *Limiter) Mark(now time.Time) {
	l.mu.Lock()
	l.lastStart = now
	l.mu.Unlock()
}

func (l *Limiter) windowWait(ctx context.Context, now time.Time, window time.Duration, limit int) (time.Duration, error) {
	if limit <= 0 {
		return 0, nil
	}
	since := now.Add(-window)
	count, err := l.store.CountCalls(ctx, l.provider, since)
	if err != nil {
		return 0, err
	}
	if count < limit {
		return 0, nil
	}
	offset := count - limit
	at, ok, err := l.store.CallAtOffset(ctx, l.provider, since, offset)
	if err != nil || !ok {
		return 0, err
	}
	remain := at.Add(window).Sub(now) + 50*time.Millisecond
	if remain < time.Millisecond {
		return time.Millisecond, nil
	}
	return remain, nil
}

func (l *Limiter) cooldownUntil(ctx context.Context) (time.Time, bool, error) {
	at, headers, ok, err := l.store.LatestRateLimit(ctx, l.provider)
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	return at.Add(CooldownDelay(headers, l.cooldown)), true, nil
}

// CooldownDelay reads a positive Retry-After in seconds. Otherwise it returns fallback.
func CooldownDelay(headers []byte, fallback time.Duration) time.Duration {
	if len(headers) == 0 || string(headers) == "null" {
		return fallback
	}
	var listed map[string][]string
	if err := json.Unmarshal(headers, &listed); err == nil {
		for k, vals := range listed {
			if strings.EqualFold(k, "Retry-After") && len(vals) > 0 {
				return parseRetry(vals[0], fallback)
			}
		}
		return fallback
	}
	var single map[string]string
	if err := json.Unmarshal(headers, &single); err != nil {
		return fallback
	}
	for k, v := range single {
		if strings.EqualFold(k, "Retry-After") {
			return parseRetry(v, fallback)
		}
	}
	return fallback
}

func parseRetry(v string, fallback time.Duration) time.Duration {
	secs, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || secs <= 0 {
		return fallback
	}
	return time.Duration(secs) * time.Second
}

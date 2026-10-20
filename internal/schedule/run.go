package schedule

import (
	"context"
	"log/slog"
	"time"

	"tornsuggest/internal/config"
	"tornsuggest/internal/db"
	"tornsuggest/internal/ratelimit"
)

// Runner inserts due tasks, fails expired leases, and deletes old rows.
type Runner struct {
	DB   *db.DB
	Torn *ratelimit.Limiter
	Weav *ratelimit.Limiter
	Cfg  config.Config
	Log  *slog.Logger
}

// Run ticks until ctx is cancelled. The first pass runs immediately.
func (r *Runner) Run(ctx context.Context) {
	r.pass(ctx)
	ticker := time.NewTicker(r.Cfg.SchedulerTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.pass(ctx)
		}
	}
}

func (r *Runner) pass(ctx context.Context) {
	now := time.Now().UTC()
	if err := r.DB.FailExpired(ctx, now.Add(-r.Cfg.TaskLease), now); err != nil {
		r.Log.Error("expire leases", "err", err)
	}
	if err := r.DB.Retain(ctx, now, r.Cfg.TaskRetention, r.Cfg.RawRetention, r.Cfg.QuoteRetention, r.Cfg.SuggestionRetention); err != nil {
		r.Log.Error("retention", "err", err)
	}
	if err := r.insert(ctx, now); err != nil {
		r.Log.Error("schedule", "err", err)
	}
}

func (r *Runner) insert(ctx context.Context, now time.Time) error {
	rows, err := r.DB.ListItems(ctx)
	if err != nil {
		return err
	}
	tracked, _ := Partition(WindowItems(rows), r.Cfg.TrackedItemLimit)

	tornRoom, err := r.Torn.HasRoom(ctx, now)
	if err != nil {
		return err
	}
	if tornRoom {
		if err := r.maybeProfile(ctx, now); err != nil {
			return err
		}
		if err := r.maybe(ctx, now, db.TypeBazaar, nil, r.Cfg.BazaarSyncInterval); err != nil {
			return err
		}
		if err := r.maybe(ctx, now, db.TypeSells, nil, r.Cfg.BazaarSyncInterval); err != nil {
			return err
		}
		for _, it := range tracked {
			id := it.ID
			if err := r.maybe(ctx, now, db.TypeTornMarket, &id, r.Cfg.TornMarketRefresh); err != nil {
				return err
			}
		}
	}

	weavRoom, err := r.Weav.HasRoom(ctx, now)
	if err != nil {
		return err
	}
	if weavRoom {
		for _, it := range tracked {
			id := it.ID
			if err := r.maybe(ctx, now, db.TypeWeavBook, &id, r.Cfg.WeavRefresh); err != nil {
				return err
			}
		}
	}

	for _, it := range tracked {
		if it.Listed {
			return r.maybe(ctx, now, db.TypeSuggest, nil, r.Cfg.SuggestInterval)
		}
	}
	return nil
}

func (r *Runner) maybeProfile(ctx context.Context, now time.Time) error {
	id, known, err := r.DB.OwnPlayer(ctx, r.DB.Pool)
	if err != nil {
		return err
	}
	if known && id != 0 {
		return nil
	}
	return r.maybe(ctx, now, db.TypeProfile, nil, r.Cfg.BazaarSyncInterval)
}

func (r *Runner) maybe(ctx context.Context, now time.Time, taskType string, itemID *int64, every time.Duration) error {
	open, err := r.DB.HasOpen(ctx, taskType, itemID)
	if err != nil || open {
		return err
	}
	finished, ok, err := r.DB.LatestFinished(ctx, taskType, itemID)
	if err != nil {
		return err
	}
	if ok && now.Sub(finished) < every {
		return nil
	}
	if err := r.DB.InsertPending(ctx, taskType, itemID); err != nil {
		return err
	}
	r.Log.Info("queued", "type", taskType, "item_id", itemID)
	return nil
}

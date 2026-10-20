package weav3rexec

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"tornsuggest/internal/config"
	"tornsuggest/internal/db"
	"tornsuggest/internal/quotes"
	"tornsuggest/internal/ratelimit"
	"tornsuggest/internal/weav3r"
)

// Executor claims Weav3r book fetches.
type Executor struct {
	DB     *db.DB
	Client *weav3r.Client
	Limit  *ratelimit.Limiter
	Config config.Config
	Log    *slog.Logger
}

// Run claims work until ctx is cancelled.
func (e *Executor) Run(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		wait, err := e.Limit.Wait(ctx, time.Now())
		if err != nil {
			e.Log.Error("weav3r budget", "err", err)
			if !sleep(ctx, time.Second) {
				return
			}
			continue
		}
		if wait > 0 {
			if !sleep(ctx, wait) {
				return
			}
			continue
		}
		task, ok, err := e.DB.ClaimWeav(ctx, time.Now().UTC())
		if err != nil {
			e.Log.Error("claim weav3r", "err", err)
			if !sleep(ctx, time.Second) {
				return
			}
			continue
		}
		if !ok {
			if !sleep(ctx, time.Second) {
				return
			}
			continue
		}
		e.Limit.Mark(time.Now())
		if err := e.perform(ctx, task); err != nil {
			e.Log.Error("weav3r task", "id", task.ID, "err", err)
		}
	}
}

func (e *Executor) perform(ctx context.Context, task db.Task) error {
	if task.ItemID == nil {
		_, err := db.FinishTask(ctx, e.DB.Pool, task.ID, db.OwnerWeav, "failed", "missing item id", time.Now().UTC())
		return err
	}
	res, err := e.Client.Book(ctx, *task.ItemID, e.Config.BookDepth)
	if err != nil {
		_, ferr := db.FinishTask(ctx, e.DB.Pool, task.ID, db.OwnerWeav, "failed", err.Error(), time.Now().UTC())
		return ferr
	}
	outcome, message := weav3r.Classify(res.Status)
	call := db.APICall{
		Provider: db.ProviderWeav, Method: "GET", Path: res.Path, ItemID: task.ItemID,
		RequestedAt: res.RequestedAt, Outcome: outcome, Body: weav3r.BodyJSON(res.Body),
		Headers: weav3r.HeaderJSON(res.Header), TaskID: task.ID, ErrText: message,
	}
	if res.NetworkError != "" {
		call.Outcome = "network"
		call.ErrText = res.NetworkError
	} else if res.Status != 0 {
		status := res.Status
		call.HTTPStatus = &status
	}
	var apply func(pgx.Tx, int64) error
	if call.Outcome == "ok" {
		apply = func(tx pgx.Tx, apiCallID int64) error {
			return e.apply(ctx, tx, task, res, apiCallID)
		}
	}
	err = e.DB.CompleteTask(ctx, call, db.OwnerWeav, apply)
	if err != nil {
		e.Log.Warn("weav3r task finish", "id", task.ID, "err", err)
	} else {
		e.Log.Info("weav3r task", "id", task.ID, "item_id", task.ItemID, "outcome", call.Outcome)
	}
	return err
}

func (e *Executor) apply(ctx context.Context, tx pgx.Tx, task db.Task, res weav3r.Result, apiCallID int64) error {
	book, err := weav3r.ParseBook(res.Body)
	if err != nil {
		return err
	}
	player, known, err := e.DB.OwnPlayer(ctx, tx)
	if err != nil {
		return err
	}
	var own int64
	if known {
		own = player
	}
	observed := res.ReceivedAt
	if observed.IsZero() {
		observed = time.Now().UTC()
	}
	asks := make([]quotes.Ask, len(book.Listings))
	for i, l := range book.Listings {
		asks[i] = quotes.Ask{
			PlayerID: l.PlayerID, Price: l.Price, Quantity: l.Quantity,
			LastChecked: time.Unix(l.LastChecked, 0).UTC(),
		}
	}
	snap := quotes.Weav(asks, quotes.Params{
		Now: observed, Freshness: e.Config.Freshness, OutlierPct: e.Config.OutlierPct,
		MedianWindow: e.Config.MedianWindow, DepthBands: e.Config.DepthBands, OwnPlayerID: own,
	})
	var source *time.Time
	if book.GeneratedAt > 0 {
		at := time.Unix(book.GeneratedAt, 0).UTC()
		source = &at
	}
	outliers, sellers, fresh := snap.Outliers, snap.Sellers, snap.Fresh
	return e.DB.InsertQuote(ctx, tx, db.QuoteInsert{
		ItemID: *task.ItemID, Source: db.SourceWeav, ObservedAt: observed, SourceAsOf: source,
		APICallID: apiCallID, BestAsk: snap.BestAsk, BestQty: snap.BestQty,
		SecondAsk: snap.SecondAsk, SecondQty: snap.SecondQty, Median: snap.Median,
		Depth: snap.Depth, Fresh: fresh, Outliers: &outliers, Sellers: &sellers,
	})
}

func sleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		d = time.Second
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

package tornexec

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"tornsuggest/internal/config"
	"tornsuggest/internal/db"
	"tornsuggest/internal/quotes"
	"tornsuggest/internal/ratelimit"
	"tornsuggest/internal/torn"
)

// Executor claims Torn tasks and performs one outbound call each.
type Executor struct {
	DB     *db.DB
	Client *torn.Client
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
			e.Log.Error("torn budget", "err", err)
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
		task, ok, err := e.DB.ClaimTorn(ctx, time.Now().UTC())
		if err != nil {
			e.Log.Error("claim torn", "err", err)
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
			e.Log.Error("torn task", "id", task.ID, "type", task.Type, "err", err)
		}
	}
}

func (e *Executor) perform(ctx context.Context, task db.Task) error {
	var (
		res torn.Result
		err error
	)
	switch task.Type {
	case db.TypeProfile:
		res, err = e.Client.Profile(ctx)
	case db.TypeBazaar:
		res, err = e.Client.OwnBazaar(ctx)
	case db.TypeSells:
		from, ferr := e.DB.SellCursor(ctx)
		if ferr != nil {
			return e.failLocal(ctx, task, ferr)
		}
		res, err = e.Client.BazaarSells(ctx, from)
	case db.TypeTornMarket:
		if task.ItemID == nil {
			return e.failLocal(ctx, task, errItem)
		}
		res, err = e.Client.ItemMarket(ctx, *task.ItemID, e.Config.ItemMarketDepth)
	default:
		return e.failLocal(ctx, task, errType)
	}
	if err != nil {
		return e.failLocal(ctx, task, err)
	}
	outcome, message := torn.Classify(res.Status, res.Body)
	call := apiCall(task, res, outcome, message)
	var apply func(pgx.Tx, int64) error
	if call.Outcome == "ok" {
		apply = func(tx pgx.Tx, apiCallID int64) error {
			return e.apply(ctx, tx, task, res, apiCallID)
		}
	}
	err = e.DB.CompleteTask(ctx, call, db.OwnerTorn, apply)
	if err != nil {
		e.Log.Warn("torn task finish", "id", task.ID, "type", task.Type, "err", err)
	} else {
		e.Log.Info("torn task", "id", task.ID, "type", task.Type, "item_id", task.ItemID, "outcome", call.Outcome)
	}
	return err
}

func (e *Executor) apply(ctx context.Context, tx pgx.Tx, task db.Task, res torn.Result, apiCallID int64) error {
	switch task.Type {
	case db.TypeProfile:
		id, err := torn.ParseProfile(res.Body)
		if err != nil {
			return err
		}
		return e.DB.SetOwnPlayer(ctx, tx, id)
	case db.TypeBazaar:
		return e.applyBazaar(ctx, tx, res)
	case db.TypeSells:
		sells, err := torn.ParseSells(res.Body)
		if err != nil {
			return err
		}
		rows := make([]db.SellRow, len(sells))
		for i, s := range sells {
			rows[i] = db.SellRow{LogID: s.LogID, SoldAt: s.SoldAt, ItemID: s.ItemID, Qty: s.Qty, UnitPrice: s.UnitPrice}
		}
		return e.DB.InsertSells(ctx, tx, rows)
	case db.TypeTornMarket:
		listings, cache, hasCache, err := torn.ParseItemMarket(res.Body)
		if err != nil {
			return err
		}
		q := make([]quotes.Listing, len(listings))
		for i, l := range listings {
			q[i] = quotes.Listing{Price: l.Price, Qty: l.Qty}
		}
		snap := quotes.Torn(q)
		var source *time.Time
		if hasCache {
			source = &cache
		}
		observed := res.ReceivedAt
		if observed.IsZero() {
			observed = time.Now().UTC()
		}
		return e.DB.InsertQuote(ctx, tx, db.QuoteInsert{
			ItemID: *task.ItemID, Source: db.SourceTorn, ObservedAt: observed, SourceAsOf: source,
			APICallID: apiCallID, BestAsk: snap.BestAsk, BestQty: snap.BestQty,
			SecondAsk: snap.SecondAsk, SecondQty: snap.SecondQty, Fresh: snap.Count,
		})
	default:
		return errType
	}
}

func (e *Executor) applyBazaar(ctx context.Context, tx pgx.Tx, res torn.Result) error {
	payload, isOpen, err := torn.ParseBazaar(res.Body)
	if err != nil {
		return err
	}
	rows, err := e.DB.ListItems(ctx)
	if err != nil {
		return err
	}
	ids := make([]int64, len(rows))
	items := make(map[int64]ItemState, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
		items[row.ID] = ItemState{Listed: row.Listed}
	}
	spanRows, err := e.DB.LoadSpans(ctx, tx, ids)
	if err != nil {
		return err
	}
	spans := make(map[int64]SpanState, len(spanRows))
	for id, s := range spanRows {
		spans[id] = SpanState{Price: s.Price, Started: s.Started, Lower: s.Lower}
	}
	in := make([]PayloadItem, len(payload))
	for i, p := range payload {
		in[i] = PayloadItem{ID: p.ID, Name: p.Name, Category: p.Category, Price: p.Price, Qty: p.Qty}
	}
	observed := res.ReceivedAt
	if observed.IsZero() {
		observed = time.Now().UTC()
	}
	up := ApplyBazaar(observed, isOpen, in, items, spans)
	if err := e.DB.UpsertBazaarState(ctx, tx, up.IsOpen, observed); err != nil {
		return err
	}
	for _, p := range up.Upserts {
		price, qty := p.Price, p.Qty
		if err := e.DB.UpsertItem(ctx, tx, db.ItemRow{
			ID: p.ID, Name: p.Name, Category: p.Category, Price: &price, Qty: &qty,
		}, observed); err != nil {
			return err
		}
	}
	for _, s := range up.Spans {
		if err := e.DB.ReplaceSpan(ctx, tx, s.ItemID, s.Price, s.Started, s.Lower); err != nil {
			return err
		}
	}
	for _, id := range up.Clear {
		if err := e.DB.ClearListing(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

func (e *Executor) failLocal(ctx context.Context, task db.Task, cause error) error {
	msg := "local failure"
	if cause != nil {
		msg = cause.Error()
	}
	_, err := db.FinishTask(ctx, e.DB.Pool, task.ID, db.OwnerTorn, "failed", msg, time.Now().UTC())
	if err != nil {
		return err
	}
	e.Log.Warn("torn task local failure", "id", task.ID, "type", task.Type, "err", msg)
	return nil
}

type strErr string

func (e strErr) Error() string { return string(e) }

const (
	errItem strErr = "missing item id"
	errType strErr = "unknown task type"
)

func apiCall(task db.Task, res torn.Result, outcome, message string) db.APICall {
	call := db.APICall{
		Provider: db.ProviderTorn, Method: httpMethod, Path: res.Path, ItemID: task.ItemID,
		RequestedAt: res.RequestedAt, Outcome: outcome, Body: torn.BodyJSON(res.Body),
		Headers: torn.HeaderJSON(res.Header), TaskID: task.ID, ErrText: message,
	}
	if res.NetworkError != "" {
		call.Outcome = "network"
		call.ErrText = res.NetworkError
	} else if res.Status != 0 {
		status := res.Status
		call.HTTPStatus = &status
	}
	return call
}

const httpMethod = "GET"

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

package suggest

import (
	"context"
	"encoding/json"
	"time"

	"tornsuggest/internal/config"
	itemctx "tornsuggest/internal/context"
	"tornsuggest/internal/db"
	"tornsuggest/internal/schedule"
	"tornsuggest/internal/torn"
	"tornsuggest/internal/weav3r"
)

// Built is one suggest-time context and prompt load.
type Built struct {
	Listed       []schedule.Item
	Omitted      []schedule.Item
	Assembled    itemctx.Result
	Context      json.RawMessage
	System       string
	UserTemplate string
	Schema       json.RawMessage
}

// Builder loads listings and builds the Gemini user JSON.
type Builder struct {
	DB     *db.DB
	Config config.Config
}

// Build returns the same model input the suggest executor would send.
func (b *Builder) Build(ctx context.Context) (Built, error) {
	rows, err := b.DB.ListItems(ctx)
	if err != nil {
		return Built{}, err
	}
	tracked, omitted := schedule.Partition(schedule.WindowItems(rows), b.Config.TrackedItemLimit)
	var listed []schedule.Item
	var ids []int64
	for _, it := range tracked {
		if it.Listed {
			listed = append(listed, it)
			ids = append(ids, it.ID)
		}
	}
	player, known, err := b.DB.OwnPlayer(ctx, b.DB.Pool)
	if err != nil {
		return Built{}, err
	}
	var own int64
	if known {
		own = player
	}
	spans, err := b.DB.LoadSpans(ctx, b.DB.Pool, ids)
	if err != nil {
		return Built{}, err
	}
	sold, err := b.DB.SoldQty(ctx, ids)
	if err != nil {
		return Built{}, err
	}
	snaps, err := b.DB.LoadSnapshots(ctx, ids)
	if err != nil {
		return Built{}, err
	}
	bodies, err := b.loadBooks(ctx, snaps, ids)
	if err != nil {
		return Built{}, err
	}

	lookbacks := make([]itemctx.Lookback, len(b.Config.Lookbacks))
	for i, lb := range b.Config.Lookbacks {
		lookbacks[i] = itemctx.Lookback{Name: lb.Name, Duration: lb.Duration}
	}
	items := make([]itemctx.Item, len(listed))
	for i, it := range listed {
		items[i] = b.item(it, spans, sold, snaps, bodies)
	}
	omittedRows := make([]itemctx.Omitted, len(omitted))
	for i, it := range omitted {
		omittedRows[i] = itemctx.Omitted{ID: it.ID, Name: it.Name, Price: it.Price}
	}
	assembled := itemctx.Assemble(time.Now().UTC(), itemctx.Params{
		MinListings: b.Config.ContextMinListings,
		MaxAge:      b.Config.ContextMaxAge,
		Lookbacks:   lookbacks,
		Tolerance:   b.Config.HistoryTolerance,
		OwnPlayerID: own,
	}, items, omittedRows)
	payload, err := json.Marshal(assembled.Payload)
	if err != nil {
		return Built{}, err
	}
	system, userTmpl, schema, err := loadPrompts(b.Config.PromptsDir, b.Config.OutlierPct)
	if err != nil {
		return Built{}, err
	}
	return Built{
		Listed: listed, Omitted: omitted, Assembled: assembled,
		Context: payload, System: system, UserTemplate: userTmpl, Schema: schema,
	}, nil
}

func (b *Builder) item(it schedule.Item, spans map[int64]db.SpanRow, sold map[int64]int64, snaps []db.SnapshotRow, bodies map[int64][]byte) itemctx.Item {
	out := itemctx.Item{ID: it.ID, Name: it.Name, Price: it.Price, Qty: it.Qty, SoldQty: sold[it.ID]}
	if sp, ok := spans[it.ID]; ok {
		out.Span = &itemctx.Span{Started: sp.Started, Lower: sp.Lower}
	}
	weav := latest(snaps, it.ID, db.SourceWeav)
	market := latest(snaps, it.ID, db.SourceTorn)
	out.Weav = toSnap(weav, false)
	out.Torn = toSnap(market, true)
	out.WeavHistory = hist(snaps, it.ID, db.SourceWeav)
	out.TornHistory = hist(snaps, it.ID, db.SourceTorn)
	if weav != nil {
		out.WeavCount, out.WeavOldest, out.WeavNewest = spanOf(snaps, it.ID, db.SourceWeav)
		if body, ok := bodies[weav.APICallID]; ok {
			if book, err := weav3r.ParseBook(body); err == nil {
				out.WeavHasMore = book.HasMore
				out.WeavListings = make([]itemctx.Listing, len(book.Listings))
				for i, l := range book.Listings {
					out.WeavListings[i] = itemctx.Listing{PlayerID: l.PlayerID, Price: l.Price, Qty: l.Quantity}
				}
			}
		}
	}
	if market != nil {
		if body, ok := bodies[market.APICallID]; ok {
			if listings, _, _, err := torn.ParseItemMarket(body); err == nil {
				out.TornListings = make([]itemctx.Listing, len(listings))
				for i, l := range listings {
					out.TornListings[i] = itemctx.Listing{Price: l.Price, Qty: l.Qty}
				}
				out.TornBookFull = len(listings) >= b.Config.ItemMarketDepth
			}
		}
	}
	return out
}

func (b *Builder) loadBooks(ctx context.Context, snaps []db.SnapshotRow, ids []int64) (map[int64][]byte, error) {
	var callIDs []int64
	seen := map[int64]bool{}
	for _, id := range ids {
		for _, source := range []string{db.SourceWeav, db.SourceTorn} {
			row := latest(snaps, id, source)
			if row == nil || seen[row.APICallID] {
				continue
			}
			seen[row.APICallID] = true
			callIDs = append(callIDs, row.APICallID)
		}
	}
	return b.DB.LoadBodies(ctx, callIDs)
}

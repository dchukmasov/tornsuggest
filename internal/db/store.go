package db

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ItemRow is one items table row.
type ItemRow struct {
	ID       int64
	Name     string
	Category string
	LastSeen *time.Time
	Listed   bool
	Price    *int64
	Qty      *int64
	Observed *time.Time
}

// SpanRow is the open span for one item.
type SpanRow struct {
	ItemID  int64
	Price   int64
	Started time.Time
	Lower   bool
}

// SnapshotRow is one stored quote.
type SnapshotRow struct {
	ItemID     int64
	Source     string
	ObservedAt time.Time
	SourceAsOf *time.Time
	APICallID  int64
	BestAsk    *int64
	BestQty    *int64
	SecondAsk  *int64
	SecondQty  *int64
	Median     *int64
	Depth      map[string]int64
	Fresh      int
	Outliers   *int
	Sellers    *int
}

// QuoteInsert is a new snapshot. The raw call must already exist.
type QuoteInsert struct {
	ItemID     int64
	Source     string
	ObservedAt time.Time
	SourceAsOf *time.Time
	APICallID  int64
	BestAsk    *int64
	BestQty    *int64
	SecondAsk  *int64
	SecondQty  *int64
	Median     *int64
	Depth      map[string]int64
	Fresh      int
	Outliers   *int
	Sellers    *int
}

// SellRow is one bazaar sale.
type SellRow struct {
	LogID     string
	SoldAt    time.Time
	ItemID    int64
	Qty       int64
	UnitPrice int64
}

// SuggestionRow is one stored suggestion.
type SuggestionRow struct {
	ItemID   int64
	Previous int64
	New      *int64
	Kind     string
	Reason   string
}

// RunRow is one suggest attempt.
type RunRow struct {
	Started     time.Time
	Finished    time.Time
	Model       string
	ContextAsOf time.Time
	Status      string
	Context     json.RawMessage
	Error       string
}

// GeminiSuggestion is one object in the userscript payload.
type GeminiSuggestion struct {
	ItemID        int64
	Name          string
	PreviousPrice int64
	NewPrice      *int64
	Kind          string
	Reason        string
}

// GeminiRun is the latest succeeded suggest run.
type GeminiRun struct {
	ReceivedAt  time.Time
	ContextAsOf time.Time
	Model       string
	Suggestions []GeminiSuggestion
}

func (d *DB) ListItems(ctx context.Context) ([]ItemRow, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT item_id, name, category, last_seen_listed_at, currently_listed,
		       list_price, list_qty, listing_observed_at
		FROM items`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ItemRow
	for rows.Next() {
		var it ItemRow
		if err := rows.Scan(&it.ID, &it.Name, &it.Category, &it.LastSeen, &it.Listed, &it.Price, &it.Qty, &it.Observed); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (d *DB) LoadSpans(ctx context.Context, q Querier, ids []int64) (map[int64]SpanRow, error) {
	out := map[int64]SpanRow{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `
		SELECT item_id, price, started_at, age_is_lower_bound
		FROM listing_spans WHERE item_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s SpanRow
		if err := rows.Scan(&s.ItemID, &s.Price, &s.Started, &s.Lower); err != nil {
			return nil, err
		}
		out[s.ItemID] = s
	}
	return out, rows.Err()
}

func (d *DB) OwnPlayer(ctx context.Context, q Querier) (int64, bool, error) {
	var raw *string
	err := q.QueryRow(ctx, `SELECT value FROM meta WHERE key = $1`, MetaOwnPlayerID).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	if raw == nil || *raw == "" {
		return 0, false, nil
	}
	var id int64
	for _, c := range *raw {
		if c < '0' || c > '9' {
			return 0, false, nil
		}
		id = id*10 + int64(c-'0')
	}
	if id == 0 {
		return 0, false, nil
	}
	return id, true, nil
}

func (d *DB) SetOwnPlayer(ctx context.Context, q Querier, id int64) error {
	_, err := q.Exec(ctx, `
		INSERT INTO meta (key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`,
		MetaOwnPlayerID, itoa(id))
	return err
}

func (d *DB) UpsertItem(ctx context.Context, q Querier, it ItemRow, at time.Time) error {
	_, err := q.Exec(ctx, `
		INSERT INTO items (
			item_id, name, category, last_seen_listed_at, currently_listed,
			list_price, list_qty, listing_observed_at
		) VALUES ($1, $2, $3, $4, true, $5, $6, $4)
		ON CONFLICT (item_id) DO UPDATE SET
			name = EXCLUDED.name,
			category = EXCLUDED.category,
			last_seen_listed_at = EXCLUDED.last_seen_listed_at,
			currently_listed = true,
			list_price = EXCLUDED.list_price,
			list_qty = EXCLUDED.list_qty,
			listing_observed_at = EXCLUDED.listing_observed_at`,
		it.ID, it.Name, it.Category, at, it.Price, it.Qty)
	return err
}

func (d *DB) ReplaceSpan(ctx context.Context, q Querier, itemID, price int64, started time.Time, lower bool) error {
	_, err := q.Exec(ctx, `
		INSERT INTO listing_spans (item_id, price, started_at, age_is_lower_bound)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (item_id) DO UPDATE SET
			price = EXCLUDED.price,
			started_at = EXCLUDED.started_at,
			age_is_lower_bound = EXCLUDED.age_is_lower_bound`,
		itemID, price, started, lower)
	return err
}

func (d *DB) ClearListing(ctx context.Context, q Querier, itemID int64) error {
	if _, err := q.Exec(ctx, `UPDATE items SET currently_listed = false WHERE item_id = $1`, itemID); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `DELETE FROM listing_spans WHERE item_id = $1`, itemID)
	return err
}

func (d *DB) UpsertBazaarState(ctx context.Context, q Querier, isOpen *bool, at time.Time) error {
	_, err := q.Exec(ctx, `
		INSERT INTO bazaar_state (singleton, is_open, observed_at)
		VALUES (true, $1, $2)
		ON CONFLICT (singleton) DO UPDATE SET
			is_open = EXCLUDED.is_open,
			observed_at = EXCLUDED.observed_at`, isOpen, at)
	return err
}

func (d *DB) InsertSells(ctx context.Context, q Querier, sells []SellRow) error {
	for _, s := range sells {
		if _, err := q.Exec(ctx, `
			INSERT INTO bazaar_sells (torn_log_id, sold_at, item_id, qty, unit_price)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (torn_log_id) DO NOTHING`,
			s.LogID, s.SoldAt, s.ItemID, s.Qty, s.UnitPrice); err != nil {
			return err
		}
	}
	return nil
}

// SellCursor is the newest stored sale, or the oldest open span on the first run.
func (d *DB) SellCursor(ctx context.Context) (*int64, error) {
	var sold *time.Time
	err := d.Pool.QueryRow(ctx, `SELECT max(sold_at) FROM bazaar_sells`).Scan(&sold)
	if err != nil {
		return nil, err
	}
	if sold != nil {
		unix := sold.Unix()
		return &unix, nil
	}
	var started *time.Time
	err = d.Pool.QueryRow(ctx, `SELECT min(started_at) FROM listing_spans`).Scan(&started)
	if err != nil {
		return nil, err
	}
	if started == nil {
		return nil, nil
	}
	unix := started.Unix()
	return &unix, nil
}

func (d *DB) InsertQuote(ctx context.Context, q Querier, row QuoteInsert) error {
	fresh := row.Fresh
	_, err := q.Exec(ctx, `
		INSERT INTO quote_snapshots (
			item_id, source, observed_at, source_as_of, api_call_id,
			best_ask, best_qty, second_ask, second_qty, median, depth,
			fresh_listing_count, outlier_count, seller_count
		) VALUES (
			$1, $2, $3, $4, $5,
			$6, $7, $8, $9, $10, $11::jsonb,
			$12, $13, $14
		)`,
		row.ItemID, row.Source, row.ObservedAt, row.SourceAsOf, row.APICallID,
		row.BestAsk, row.BestQty, row.SecondAsk, row.SecondQty, row.Median, depthArg(row.Depth),
		fresh, row.Outliers, row.Sellers)
	return err
}

func (d *DB) LoadSnapshots(ctx context.Context, ids []int64) ([]SnapshotRow, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := d.Pool.Query(ctx, `
		SELECT item_id, source, observed_at, source_as_of, api_call_id,
		       best_ask, best_qty, second_ask, second_qty, median, depth,
		       fresh_listing_count, outlier_count, seller_count
		FROM quote_snapshots
		WHERE item_id = ANY($1)
		ORDER BY observed_at ASC`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanSnapshots(rows)
}

func (d *DB) LatestQuotes(ctx context.Context, ids []int64) ([]SnapshotRow, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := d.Pool.Query(ctx, `
		SELECT DISTINCT ON (item_id, source)
		       item_id, source, observed_at, source_as_of, api_call_id,
		       best_ask, best_qty, second_ask, second_qty, median, depth,
		       fresh_listing_count, outlier_count, seller_count
		FROM quote_snapshots
		WHERE item_id = ANY($1)
		ORDER BY item_id, source, observed_at DESC`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanSnapshots(rows)
}

func (d *DB) LoadBodies(ctx context.Context, ids []int64) (map[int64][]byte, error) {
	out := map[int64][]byte{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := d.Pool.Query(ctx, `
		SELECT id, response_body::text FROM api_calls WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var body *string
		if err := rows.Scan(&id, &body); err != nil {
			return nil, err
		}
		if body != nil {
			out[id] = []byte(*body)
		}
	}
	return out, rows.Err()
}

func (d *DB) SoldQty(ctx context.Context, ids []int64) (map[int64]int64, error) {
	out := map[int64]int64{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := d.Pool.Query(ctx, `
		SELECT sp.item_id, COALESCE(SUM(s.qty), 0)
		FROM listing_spans sp
		LEFT JOIN bazaar_sells s
		  ON s.item_id = sp.item_id
		 AND s.sold_at >= sp.started_at
		 AND s.unit_price = sp.price
		WHERE sp.item_id = ANY($1)
		GROUP BY sp.item_id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, qty int64
		if err := rows.Scan(&id, &qty); err != nil {
			return nil, err
		}
		out[id] = qty
	}
	return out, rows.Err()
}

// InsertSucceededRun stores a succeeded run and its suggestion rows. It does not touch tasks.
func (d *DB) InsertSucceededRun(ctx context.Context, run RunRow, rows []SuggestionRow) (int64, error) {
	var runID int64
	err := d.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO suggestion_runs (
				started_at, finished_at, model, context_as_of, status, context, error
			) VALUES ($1, $2, $3, $4, 'succeeded', $5::jsonb, NULL)
			RETURNING id`,
			run.Started, run.Finished, run.Model, run.ContextAsOf, jsonbArg(run.Context),
		).Scan(&runID); err != nil {
			return err
		}
		for _, row := range rows {
			if _, err := tx.Exec(ctx, `
				INSERT INTO suggestions (run_id, item_id, previous_price, new_price, kind, reason)
				VALUES ($1, $2, $3, $4, $5, $6)`,
				runID, row.ItemID, row.Previous, row.New, row.Kind, row.Reason); err != nil {
				return err
			}
		}
		return nil
	})
	return runID, err
}

// FinishSuggest stores the run and, on success, its suggestion rows, then finishes the task.
func (d *DB) FinishSuggest(ctx context.Context, taskID int64, run RunRow, rows []SuggestionRow) error {
	var lost bool
	err := d.Tx(ctx, func(tx pgx.Tx) error {
		var errText any
		if run.Status != "succeeded" && run.Error != "" {
			errText = clip(run.Error, 2000)
		}
		var runID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO suggestion_runs (
				started_at, finished_at, model, context_as_of, status, context, error
			) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7)
			RETURNING id`,
			run.Started, run.Finished, run.Model, run.ContextAsOf, run.Status, jsonbArg(run.Context), errText,
		).Scan(&runID); err != nil {
			return err
		}
		if run.Status == "succeeded" {
			for _, row := range rows {
				if _, err := tx.Exec(ctx, `
					INSERT INTO suggestions (run_id, item_id, previous_price, new_price, kind, reason)
					VALUES ($1, $2, $3, $4, $5, $6)`,
					runID, row.ItemID, row.Previous, row.New, row.Kind, row.Reason); err != nil {
					return err
				}
			}
		}
		ok, err := FinishTask(ctx, tx, taskID, OwnerSuggest, run.Status, run.Error, run.Finished)
		if err != nil {
			return err
		}
		lost = !ok
		return nil
	})
	if err != nil {
		return err
	}
	if lost {
		return ErrLeaseLost
	}
	return nil
}

func (d *DB) LatestGemini(ctx context.Context) (GeminiRun, bool, error) {
	var run GeminiRun
	var asOf *time.Time
	var runID int64
	err := d.Pool.QueryRow(ctx, `
		SELECT finished_at, context_as_of, model, id
		FROM suggestion_runs
		WHERE status = 'succeeded'
		ORDER BY finished_at DESC NULLS LAST, id DESC
		LIMIT 1`).Scan(&run.ReceivedAt, &asOf, &run.Model, &runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return GeminiRun{}, false, nil
	}
	if err != nil {
		return GeminiRun{}, false, err
	}
	if asOf != nil {
		run.ContextAsOf = *asOf
	}
	rows, err := d.Pool.Query(ctx, `
		SELECT s.item_id, COALESCE(i.name, ''), s.previous_price, s.new_price, s.kind, s.reason
		FROM suggestions s
		LEFT JOIN items i ON i.item_id = s.item_id
		WHERE s.run_id = $1
		ORDER BY COALESCE(i.list_qty, 0) DESC, s.item_id ASC`, runID)
	if err != nil {
		return GeminiRun{}, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var s GeminiSuggestion
		if err := rows.Scan(&s.ItemID, &s.Name, &s.PreviousPrice, &s.NewPrice, &s.Kind, &s.Reason); err != nil {
			return GeminiRun{}, false, err
		}
		run.Suggestions = append(run.Suggestions, s)
	}
	if err := rows.Err(); err != nil {
		return GeminiRun{}, false, err
	}
	if run.Suggestions == nil {
		run.Suggestions = []GeminiSuggestion{}
	}
	return run, true, nil
}

func scanSnapshots(rows pgx.Rows) ([]SnapshotRow, error) {
	var out []SnapshotRow
	for rows.Next() {
		var s SnapshotRow
		var depth []byte
		var fresh *int
		if err := rows.Scan(
			&s.ItemID, &s.Source, &s.ObservedAt, &s.SourceAsOf, &s.APICallID,
			&s.BestAsk, &s.BestQty, &s.SecondAsk, &s.SecondQty, &s.Median, &depth,
			&fresh, &s.Outliers, &s.Sellers,
		); err != nil {
			return nil, err
		}
		if fresh != nil {
			s.Fresh = *fresh
		}
		if len(depth) > 0 && string(depth) != "null" {
			if err := json.Unmarshal(depth, &s.Depth); err != nil {
				return nil, err
			}
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func depthArg(depth map[string]int64) any {
	if len(depth) == 0 {
		return nil
	}
	b, err := json.Marshal(depth)
	if err != nil {
		return nil
	}
	return string(b)
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

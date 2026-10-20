package suggest

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"tornsuggest/internal/config"
	itemctx "tornsuggest/internal/context"
	"tornsuggest/internal/db"
	"tornsuggest/internal/gemini"
	"tornsuggest/internal/schedule"
)

// Executor claims suggest tasks, builds context, and stores the run.
type Executor struct {
	DB     *db.DB
	Config config.Config
	Log    *slog.Logger
}

// Run claims suggest tasks until ctx is cancelled.
func (e *Executor) Run(ctx context.Context) {
	var client *gemini.Client
	for {
		if ctx.Err() != nil {
			return
		}
		if client == nil {
			c, err := gemini.New(ctx, e.Config.GeminiAPIKey, e.Config.GeminiModel)
			if err != nil {
				e.Log.Error("gemini client", "err", err)
				if !sleep(ctx, 5*time.Second) {
					return
				}
				continue
			}
			client = c
		}
		task, ok, err := e.DB.ClaimSuggest(ctx, time.Now().UTC())
		if err != nil {
			e.Log.Error("claim suggest", "err", err)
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
		if err := e.perform(ctx, client, task); err != nil {
			e.Log.Error("suggest", "id", task.ID, "err", err)
		}
	}
}

func (e *Executor) perform(ctx context.Context, client *gemini.Client, task db.Task) error {
	started := time.Now().UTC()
	built, err := (&Builder{DB: e.DB, Config: e.Config}).Build(ctx)
	if err != nil {
		return e.fail(ctx, task, err)
	}

	var stored []db.SuggestionRow
	status := "succeeded"
	errText := ""
	if len(built.Assembled.Payload.Items) == 0 {
		stored = combine(built.Listed, built.Omitted, nil, built.Assembled)
	} else {
		user, err := userMessage(built.UserTemplate, built.Context)
		if err != nil {
			return e.fail(ctx, task, err)
		}
		gctx, cancel := context.WithTimeout(ctx, e.Config.SuggestTimeout)
		model, gerr := client.Suggest(gctx, built.System, user, built.Schema)
		cancel()
		if gerr != nil {
			status = "failed"
			errText = gerr.Error()
		} else {
			sent := make([]gemini.Sent, len(built.Assembled.Sent))
			for i, s := range built.Assembled.Sent {
				sent[i] = gemini.Sent{ItemID: s.ItemID, Price: s.Price}
			}
			stored = combine(built.Listed, built.Omitted, gemini.Merge(model, sent), built.Assembled)
		}
	}
	err = e.DB.FinishSuggest(ctx, task.ID, db.RunRow{
		Started: started, Finished: time.Now().UTC(), Model: e.Config.GeminiModel,
		ContextAsOf: built.Assembled.Payload.AsOf, Status: status, Context: built.Context, Error: errText,
	}, stored)
	if err != nil {
		return err
	}
	e.Log.Info("suggest", "id", task.ID, "status", status, "items", len(built.Assembled.Payload.Items), "rows", len(stored))
	return nil
}

func (e *Executor) fail(ctx context.Context, task db.Task, cause error) error {
	msg := "suggest failed"
	if cause != nil {
		msg = cause.Error()
	}
	e.Log.Error("suggest failed", "id", task.ID, "err", msg)
	_, err := db.FinishTask(ctx, e.DB.Pool, task.ID, db.OwnerSuggest, "failed", msg, time.Now().UTC())
	return err
}

func combine(listed, omitted []schedule.Item, model []gemini.Stored, built itemctx.Result) []db.SuggestionRow {
	byID := map[int64]db.SuggestionRow{}
	put := func(id, previous int64, next *int64, kind, reason string) {
		byID[id] = db.SuggestionRow{ItemID: id, Previous: previous, New: next, Kind: kind, Reason: reason}
	}
	for _, row := range built.Holds {
		put(row.ItemID, row.Previous, row.New, row.Kind, row.Reason)
	}
	for _, row := range built.Omitted {
		put(row.ItemID, row.Previous, row.New, row.Kind, row.Reason)
	}
	for _, row := range model {
		put(row.ItemID, row.Previous, row.New, row.Kind, row.Reason)
	}
	var out []db.SuggestionRow
	for _, it := range listed {
		if row, ok := byID[it.ID]; ok {
			out = append(out, row)
		}
	}
	for _, it := range omitted {
		if row, ok := byID[it.ID]; ok {
			out = append(out, row)
		}
	}
	return out
}

func latest(snaps []db.SnapshotRow, itemID int64, source string) *db.SnapshotRow {
	var best *db.SnapshotRow
	for i := range snaps {
		row := &snaps[i]
		if row.ItemID != itemID || row.Source != source {
			continue
		}
		if best == nil || row.ObservedAt.After(best.ObservedAt) {
			best = row
		}
	}
	return best
}

func hist(snaps []db.SnapshotRow, itemID int64, source string) []itemctx.HistSnap {
	var out []itemctx.HistSnap
	for _, row := range snaps {
		if row.ItemID != itemID || row.Source != source {
			continue
		}
		out = append(out, itemctx.HistSnap{ObservedAt: row.ObservedAt, BestAsk: row.BestAsk, Median: row.Median})
	}
	return out
}

func spanOf(snaps []db.SnapshotRow, itemID int64, source string) (int, time.Time, time.Time) {
	var count int
	var oldest, newest time.Time
	for _, row := range snaps {
		if row.ItemID != itemID || row.Source != source {
			continue
		}
		count++
		if oldest.IsZero() || row.ObservedAt.Before(oldest) {
			oldest = row.ObservedAt
		}
		if newest.IsZero() || row.ObservedAt.After(newest) {
			newest = row.ObservedAt
		}
	}
	return count, oldest, newest
}

func toSnap(row *db.SnapshotRow, tornBook bool) *itemctx.Snap {
	if row == nil {
		return nil
	}
	outliers, sellers := 0, 0
	if row.Outliers != nil {
		outliers = *row.Outliers
	}
	if row.Sellers != nil {
		sellers = *row.Sellers
	}
	return &itemctx.Snap{
		ObservedAt: row.ObservedAt,
		BestAsk:    row.BestAsk, BestQty: row.BestQty,
		SecondAsk: row.SecondAsk, SecondQty: row.SecondQty, Median: row.Median,
		Depth: row.Depth, Fresh: row.Fresh, Outliers: outliers, Sellers: sellers, Torn: tornBook,
	}
}

func loadPrompts(dir string, outlierPct float64) (string, string, json.RawMessage, error) {
	system, err := os.ReadFile(filepath.Join(dir, "system.md"))
	if err != nil {
		return "", "", nil, err
	}
	tmpl, err := os.ReadFile(filepath.Join(dir, "user_template.md"))
	if err != nil {
		return "", "", nil, err
	}
	schema, err := os.ReadFile(filepath.Join(dir, "response_schema.json"))
	if err != nil {
		return "", "", nil, err
	}
	text := strings.ReplaceAll(string(system), "{{OUTLIER_PCT}}", strconv.FormatFloat(outlierPct, 'f', -1, 64))
	return text, string(tmpl), schema, nil
}

func userMessage(tmpl string, payload []byte) (string, error) {
	tmpl = strings.TrimSpace(tmpl)
	if !strings.Contains(tmpl, "{{CONTEXT_JSON}}") {
		return "", fmt.Errorf("user template missing {{CONTEXT_JSON}}")
	}
	return strings.ReplaceAll(tmpl, "{{CONTEXT_JSON}}", string(payload)), nil
}

func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

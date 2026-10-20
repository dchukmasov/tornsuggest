package db

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	adminURL = "postgres://tornsuggest:tornsuggest@127.0.0.1:5432/tornsuggest?sslmode=disable"
	testURL  = "postgres://tornsuggest:tornsuggest@127.0.0.1:5432/tornsuggest_test?sslmode=disable"
)

func TestPostgresSchema(t *testing.T) {
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Skipf("postgres not available: %v", err)
	}
	defer func() { _ = admin.Close(ctx) }()

	_, _ = admin.Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = 'tornsuggest_test' AND pid <> pg_backend_pid()`)
	if _, err := admin.Exec(ctx, `DROP DATABASE IF EXISTS tornsuggest_test`); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `CREATE DATABASE tornsuggest_test`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = admin.Exec(cctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = 'tornsuggest_test' AND pid <> pg_backend_pid()`)
		_, _ = admin.Exec(cctx, `DROP DATABASE IF EXISTS tornsuggest_test`)
	})

	database, err := Open(ctx, testURL)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	if err := database.InsertPending(ctx, TypeProfile, nil); err != nil {
		t.Fatal(err)
	}
	if err := database.InsertPending(ctx, TypeProfile, nil); err != nil {
		t.Fatal(err)
	}
	var pending int
	if err := database.Pool.QueryRow(ctx, `SELECT count(*) FROM tasks WHERE type = $1 AND status = 'pending'`, TypeProfile).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if pending != 1 {
		t.Fatalf("open profile tasks %d", pending)
	}

	task, ok, err := database.ClaimTorn(ctx, now)
	if err != nil || !ok || task.Type != TypeProfile {
		t.Fatalf("claim profile %+v %v %v", task, ok, err)
	}
	err = database.CompleteTask(ctx, APICall{
		Provider: ProviderTorn, Method: "GET", Path: "/user/profile",
		RequestedAt: now, HTTPStatus: intPtr(200), Outcome: "ok",
		Body: json.RawMessage(`{"profile":{"id":9}}`), TaskID: task.ID,
	}, OwnerTorn, func(tx pgx.Tx, _ int64) error {
		return database.SetOwnPlayer(ctx, tx, 9)
	})
	if err != nil {
		t.Fatal(err)
	}
	player, known, err := database.OwnPlayer(ctx, database.Pool)
	if err != nil || !known || player != 9 {
		t.Fatalf("player %d known %v err %v", player, known, err)
	}

	never := int64(260)
	seen := int64(261)
	if err := database.InsertPending(ctx, TypeWeavBook, &seen); err != nil {
		t.Fatal(err)
	}
	oldTask, ok, err := database.ClaimWeav(ctx, now.Add(-2*time.Hour))
	if err != nil || !ok {
		t.Fatal(err, ok)
	}
	err = database.CompleteTask(ctx, APICall{
		Provider: ProviderWeav, Method: "GET", Path: "/marketplace/261?limit=100",
		ItemID: &seen, RequestedAt: now.Add(-2 * time.Hour), HTTPStatus: intPtr(200),
		Outcome: "ok", Body: json.RawMessage(`{"listings":[]}`), TaskID: oldTask.ID,
	}, OwnerWeav, func(tx pgx.Tx, apiCallID int64) error {
		return database.InsertQuote(ctx, tx, QuoteInsert{
			ItemID: seen, Source: SourceWeav, ObservedAt: now.Add(-2 * time.Hour),
			APICallID: apiCallID, Fresh: 4,
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.InsertPending(ctx, TypeWeavBook, &seen); err != nil {
		t.Fatal(err)
	}
	if err := database.InsertPending(ctx, TypeWeavBook, &never); err != nil {
		t.Fatal(err)
	}
	next, ok, err := database.ClaimWeav(ctx, now)
	if err != nil || !ok || next.ItemID == nil || *next.ItemID != never {
		t.Fatalf("never-fetched first %+v %v %v", next, ok, err)
	}
	best := int64(980)
	err = database.CompleteTask(ctx, APICall{
		Provider: ProviderWeav, Method: "GET", Path: "/marketplace/260?limit=100",
		ItemID: &never, RequestedAt: now, HTTPStatus: intPtr(200), Outcome: "ok",
		Body: json.RawMessage(`{"listings":[]}`), TaskID: next.ID,
	}, OwnerWeav, func(tx pgx.Tx, apiCallID int64) error {
		return database.InsertQuote(ctx, tx, QuoteInsert{
			ItemID: never, Source: SourceWeav, ObservedAt: now, APICallID: apiCallID,
			BestAsk: &best, Fresh: 3, Depth: map[string]int64{"1": 3},
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	price, qty := int64(1000), int64(4)
	if err := database.UpsertItem(ctx, database.Pool, ItemRow{
		ID: never, Name: "Example", Category: "Flower", Price: &price, Qty: &qty,
	}, now); err != nil {
		t.Fatal(err)
	}
	inserted, err := database.InsertSuggest(ctx)
	if err != nil || !inserted {
		t.Fatalf("insert suggest inserted=%v err=%v", inserted, err)
	}
	inserted, err = database.InsertSuggest(ctx)
	if err != nil || inserted {
		t.Fatalf("second insert suggest inserted=%v err=%v", inserted, err)
	}
	var pendingSuggest int
	if err := database.Pool.QueryRow(ctx, `SELECT count(*) FROM tasks WHERE type = $1 AND status = 'pending'`, TypeSuggest).Scan(&pendingSuggest); err != nil {
		t.Fatal(err)
	}
	if pendingSuggest != 1 {
		t.Fatalf("open suggest tasks %d", pendingSuggest)
	}
	suggestTask, ok, err := database.ClaimSuggest(ctx, now)
	if err != nil || !ok {
		t.Fatal(err, ok)
	}
	newPrice := int64(980)
	if err := database.FinishSuggest(ctx, suggestTask.ID, RunRow{
		Started: now, Finished: now.Add(time.Second), Model: "gemini-3.8-flash",
		ContextAsOf: now, Status: "succeeded",
		Context: json.RawMessage(`{"as_of":"2026-10-19T12:00:00Z","items":[]}`),
	}, []SuggestionRow{{
		ItemID: never, Previous: price, New: &newPrice, Kind: "changed", Reason: "Pack.",
	}}); err != nil {
		t.Fatal(err)
	}
	run, ok, err := database.LatestGemini(ctx)
	if err != nil || !ok || len(run.Suggestions) != 1 || run.Suggestions[0].Name != "Example" || run.Suggestions[0].NewPrice == nil || *run.Suggestions[0].NewPrice != 980 {
		t.Fatalf("%+v ok %v err %v", run, ok, err)
	}

	n, err := database.CountCalls(ctx, ProviderWeav, now.Add(-time.Minute))
	if err != nil || n != 1 {
		t.Fatalf("minute count %d %v", n, err)
	}

	if err := database.Retain(ctx, now.Add(40*24*time.Hour), 7*24*time.Hour, 30*24*time.Hour, 14*24*time.Hour, 30*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := database.LatestGemini(ctx); err != nil || ok {
		t.Fatalf("retention ok=%v err=%v", ok, err)
	}
}

func intPtr(n int) *int { return &n }

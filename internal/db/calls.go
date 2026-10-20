package db

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// APICall is one response that left this process.
type APICall struct {
	Provider    string
	Method      string
	Path        string
	ItemID      *int64
	RequestedAt time.Time
	HTTPStatus  *int
	Outcome     string
	Body        json.RawMessage
	Headers     json.RawMessage
	TaskID      int64
	ErrText     string
}

func (d *DB) CountCalls(ctx context.Context, provider string, since time.Time) (int, error) {
	var n int
	err := d.Pool.QueryRow(ctx, `
		SELECT count(*) FROM api_calls
		WHERE provider = $1 AND requested_at > $2`, provider, since).Scan(&n)
	return n, err
}

func (d *DB) CallAtOffset(ctx context.Context, provider string, since time.Time, offset int) (time.Time, bool, error) {
	var at time.Time
	err := d.Pool.QueryRow(ctx, `
		SELECT requested_at FROM api_calls
		WHERE provider = $1 AND requested_at > $2
		ORDER BY requested_at ASC
		OFFSET $3 LIMIT 1`, provider, since, offset).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	return at, true, nil
}

func (d *DB) LatestRateLimit(ctx context.Context, provider string) (time.Time, []byte, bool, error) {
	var at time.Time
	var headers []byte
	err := d.Pool.QueryRow(ctx, `
		SELECT requested_at, response_headers
		FROM api_calls
		WHERE provider = $1 AND outcome = 'rate_limited'
		ORDER BY requested_at DESC
		LIMIT 1`, provider).Scan(&at, &headers)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil, false, nil
	}
	if err != nil {
		return time.Time{}, nil, false, err
	}
	return at, headers, true, nil
}

func insertAPICall(ctx context.Context, q Querier, call APICall) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `
		INSERT INTO api_calls (
			provider, method, path, item_id, requested_at, http_status,
			outcome, response_body, response_headers, task_id
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9::jsonb, $10
		) RETURNING id`,
		call.Provider, call.Method, call.Path, call.ItemID, call.RequestedAt, call.HTTPStatus,
		call.Outcome, jsonbArg(call.Body), jsonbArg(call.Headers), call.TaskID).Scan(&id)
	return id, err
}

// CompleteTask stores the raw call, applies a successful body, and finishes the task.
func (d *DB) CompleteTask(ctx context.Context, call APICall, owner string, apply func(tx pgx.Tx, apiCallID int64) error) error {
	var lost bool
	err := d.Tx(ctx, func(tx pgx.Tx) error {
		apiCallID, err := insertAPICall(ctx, tx, call)
		if err != nil {
			return err
		}
		status := "succeeded"
		msg := ""
		if call.Outcome != "ok" {
			status = "failed"
			msg = call.ErrText
			if msg == "" {
				msg = call.Outcome
			}
		} else if apply != nil {
			if _, err := tx.Exec(ctx, "SAVEPOINT apply"); err != nil {
				return err
			}
			if err := apply(tx, apiCallID); err != nil {
				if _, rbErr := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT apply"); rbErr != nil {
					return rbErr
				}
				status = "failed"
				msg = err.Error()
			} else if _, err := tx.Exec(ctx, "RELEASE SAVEPOINT apply"); err != nil {
				return err
			}
		}
		ok, err := FinishTask(ctx, tx, call.TaskID, owner, status, msg, time.Now().UTC())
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

func jsonbArg(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}

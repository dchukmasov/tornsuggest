package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Task is a claimed row.
type Task struct {
	ID     int64
	Type   string
	ItemID *int64
}

func (d *DB) HasOpen(ctx context.Context, taskType string, itemID *int64) (bool, error) {
	var open bool
	err := d.Pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM tasks
			WHERE type = $1
			  AND status IN ('pending', 'running')
			  AND item_id IS NOT DISTINCT FROM $2
		)`, taskType, itemID).Scan(&open)
	return open, err
}

func (d *DB) LatestFinished(ctx context.Context, taskType string, itemID *int64) (time.Time, bool, error) {
	var finished *time.Time
	err := d.Pool.QueryRow(ctx, `
		SELECT max(finished_at) FROM tasks
		WHERE type = $1 AND item_id IS NOT DISTINCT FROM $2 AND finished_at IS NOT NULL`,
		taskType, itemID).Scan(&finished)
	if err != nil {
		return time.Time{}, false, err
	}
	if finished == nil {
		return time.Time{}, false, nil
	}
	return *finished, true, nil
}

func (d *DB) InsertPending(ctx context.Context, taskType string, itemID *int64) error {
	_, err := d.Pool.Exec(ctx, `
		INSERT INTO tasks (type, item_id, status) VALUES ($1, $2, 'pending')`, taskType, itemID)
	if isUnique(err) {
		return nil
	}
	return err
}

// InsertSuggest inserts a pending suggest task. inserted is false when one is already open.
func (d *DB) InsertSuggest(ctx context.Context) (inserted bool, err error) {
	_, err = d.Pool.Exec(ctx, `
		INSERT INTO tasks (type, item_id, status) VALUES ($1, NULL, 'pending')`, TypeSuggest)
	if isUnique(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (d *DB) ClaimTorn(ctx context.Context, now time.Time) (Task, bool, error) {
	return d.claim(ctx, now, OwnerTorn, []string{TypeProfile, TypeBazaar, TypeSells, TypeTornMarket}, SourceTorn)
}

func (d *DB) ClaimWeav(ctx context.Context, now time.Time) (Task, bool, error) {
	return d.claim(ctx, now, OwnerWeav, []string{TypeWeavBook}, SourceWeav)
}

func (d *DB) ClaimSuggest(ctx context.Context, now time.Time) (Task, bool, error) {
	var task Task
	err := d.Pool.QueryRow(ctx, `
		UPDATE tasks AS u
		SET status = 'running', claimed_at = $1, claim_owner = $2
		WHERE u.id = (
			SELECT t.id FROM tasks t
			WHERE t.status = 'pending' AND t.type = $3
			ORDER BY t.id
			FOR UPDATE OF t SKIP LOCKED
			LIMIT 1
		)
		RETURNING u.id, u.type, u.item_id`, now, OwnerSuggest, TypeSuggest).Scan(&task.ID, &task.Type, &task.ItemID)
	return scanTask(task, err)
}

func (d *DB) claim(ctx context.Context, now time.Time, owner string, types []string, source string) (Task, bool, error) {
	var task Task
	err := d.Pool.QueryRow(ctx, `
		UPDATE tasks AS u
		SET status = 'running', claimed_at = $1, claim_owner = $2
		WHERE u.id = (
			SELECT t.id
			FROM tasks t
			WHERE t.status = 'pending' AND t.type = ANY($3::text[])
			ORDER BY
				CASE t.type
					WHEN 'sync_own_profile' THEN 0
					WHEN 'sync_own_bazaar' THEN 1
					WHEN 'sync_bazaar_sells' THEN 2
					ELSE 3
				END,
				(
					SELECT max(q.observed_at)
					FROM quote_snapshots q
					WHERE q.item_id = t.item_id AND q.source = $4
				) ASC NULLS FIRST,
				t.item_id ASC NULLS FIRST,
				t.id
			FOR UPDATE OF t SKIP LOCKED
			LIMIT 1
		)
		RETURNING u.id, u.type, u.item_id`, now, owner, types, source).Scan(&task.ID, &task.Type, &task.ItemID)
	return scanTask(task, err)
}

func scanTask(task Task, err error) (Task, bool, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return Task{}, false, nil
	}
	if err != nil {
		return Task{}, false, err
	}
	return task, true, nil
}

// FinishTask updates the claimed row when this owner still holds it.
func FinishTask(ctx context.Context, q Querier, id int64, owner, status, errText string, finished time.Time) (bool, error) {
	var last any
	if status != "succeeded" {
		if errText == "" {
			errText = status
		}
		last = clip(errText, 500)
	}
	tag, err := q.Exec(ctx, `
		UPDATE tasks
		SET status = $3, last_error = $4, finished_at = $5
		WHERE id = $1 AND claim_owner = $2 AND status = 'running'`,
		id, owner, status, last, finished)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Delivery is a processed webhook delivery.
type Delivery struct {
	ID         string
	Event      string
	ReceivedAt int64
	Result     string // e.g. "queued run 12", "ignored: tag push"
}

// AcceptDelivery records a delivery and queues its runs, in one transaction.
// If the delivery was recorded before, nothing is created and duplicate is
// true: this is what makes replaying the inbox after a crash safe.
func (db *DB) AcceptDelivery(ctx context.Context, d Delivery, runs []NewRun) (ids []int64, duplicate bool, err error) {
	err = db.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO deliveries (id, event, received_at, processed_at, result)
			 VALUES (?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING`,
			d.ID, d.Event, d.ReceivedAt, now(), d.Result)
		if err != nil {
			return fmt.Errorf("record delivery %s: %w", d.ID, err)
		}
		if inserted, err := res.RowsAffected(); err != nil || inserted == 0 {
			duplicate = true
			return err
		}
		for _, n := range runs {
			if n.Event == "push" {
				if seen, err := pushSeen(ctx, tx, n); err != nil || seen {
					continue // the reconciliation loop found it first
				}
			}
			id, err := insertRun(ctx, tx, n, "webhook:"+d.ID)
			if err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return nil
	})
	return ids, duplicate, err
}

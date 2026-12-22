package store

import (
	"context"
	"database/sql"
)

// Notification is an event waiting to be sent to one channel.
type Notification struct {
	ID       int64
	Attempts int // failed deliveries so far
	Event    Event
}

// UnqueuedEvents returns up to limit events not yet turned into
// notifications, oldest first.
func (db *DB) UnqueuedEvents(ctx context.Context, limit int) ([]Event, error) {
	rows, err := db.sql.QueryContext(ctx,
		"SELECT id, kind, run_id, env, detail, created_at FROM events WHERE queued_at = 0 ORDER BY id LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.Kind, &e.Run.ID, &e.Env, &e.Detail, &e.At); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range events {
		if events[i].Run, err = db.Run(ctx, events[i].Run.ID); err != nil {
			return nil, err
		}
	}
	return events, nil
}

// QueueEvent turns an event into one notification per channel; none is
// fine. Doing it twice changes nothing.
func (db *DB) QueueEvent(ctx context.Context, eventID int64, channels []string) error {
	return db.tx(ctx, func(tx *sql.Tx) error {
		t := now()
		for _, c := range channels {
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO notifications (event_id, channel, next_at) VALUES (?, ?, ?)", eventID, c, t); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, "UPDATE events SET queued_at = ? WHERE id = ?", t, eventID)
		return err
	})
}

// DueNotifications returns up to limit notifications of a channel that
// are due, oldest first.
func (db *DB) DueNotifications(ctx context.Context, channel string, limit int) ([]Notification, error) {
	rows, err := db.sql.QueryContext(ctx, `SELECT n.id, n.attempts, e.id, e.kind, e.run_id, e.env, e.detail, e.created_at
		FROM notifications n JOIN events e ON e.id = n.event_id
		WHERE n.done_at = 0 AND n.channel = ? AND n.next_at <= ? ORDER BY n.id LIMIT ?`, channel, now(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Notification
	for rows.Next() {
		var n Notification
		if err := rows.Scan(&n.ID, &n.Attempts, &n.Event.ID, &n.Event.Kind, &n.Event.Run.ID, &n.Event.Env, &n.Event.Detail, &n.Event.At); err != nil {
			return nil, err
		}
		list = append(list, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Event.Run, err = db.Run(ctx, list[i].Event.Run.ID); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// NotificationSent marks a notification delivered.
func (db *DB) NotificationSent(ctx context.Context, id int64) error {
	return db.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE notifications SET done_at = ?, error = '' WHERE id = ?", now(), id)
		return err
	})
}

// NotificationFailed records a failed delivery: retried at retryAt, or
// given up when that is 0.
func (db *DB) NotificationFailed(ctx context.Context, id, retryAt int64, reason string) error {
	return db.tx(ctx, func(tx *sql.Tx) error {
		done := int64(0)
		if retryAt == 0 {
			done = now()
		}
		_, err := tx.ExecContext(ctx, "UPDATE notifications SET attempts = attempts + 1, next_at = ?, done_at = ?, error = ? WHERE id = ?",
			retryAt, done, reason, id)
		return err
	})
}

// ChannelStatus is how delivery to one channel is going. Times are Unix
// milliseconds.
type ChannelStatus struct {
	Pending   int    `json:"pending"`
	LastSent  int64  `json:"last_sent,omitempty"`
	LastError string `json:"last_error,omitempty"` // of the newest notification, if it failed
}

// ChannelStatus returns how delivery to a channel is going.
func (db *DB) ChannelStatus(ctx context.Context, channel string) (ChannelStatus, error) {
	var s ChannelStatus
	err := db.sql.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(done_at = 0), 0),
		COALESCE(MAX(CASE WHEN error = '' THEN done_at END), 0),
		COALESCE((SELECT error FROM notifications WHERE channel = ?1 AND (attempts > 0 OR done_at > 0) ORDER BY id DESC LIMIT 1), '')
		FROM notifications WHERE channel = ?1`, channel).Scan(&s.Pending, &s.LastSent, &s.LastError)
	return s, err
}

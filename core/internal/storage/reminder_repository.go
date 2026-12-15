package storage

import (
	"context"
	"database/sql"
	"errors"
)

type ReminderRepository struct {
	db *sql.DB
}

func NewReminderRepository(db *sql.DB) (*ReminderRepository, error) {
	if db == nil {
		return nil, ErrNilDatabase
	}
	return &ReminderRepository{db: db}, nil
}

type Reminder struct {
	ID          string
	Label       string
	ScheduledAt string
	DueMarkedAt *int64
	CanceledAt  *int64
}

const reminderFields = "id, label, scheduled_at, due_marked_at, canceled_at"

const activeReminderOwner = `EXISTS (
	SELECT 1 FROM registrations WHERE id = reminders.owner_id AND status = 1
)`

func (r *ReminderRepository) Create(ctx context.Context, owner, id, label, scheduledAt string, due int64) (Reminder, error) {
	query := `INSERT INTO reminders(id, owner_id, label, scheduled_at, due_epoch)
		SELECT ?, id, ?, ?, ? FROM registrations WHERE id = ? AND status = 1
		ON CONFLICT(owner_id, due_epoch, label) WHERE canceled_at IS NULL
		DO UPDATE SET label = excluded.label
		RETURNING ` + reminderFields
	return scanReminder(r.db.QueryRowContext(ctx, query, id, label, scheduledAt, due, owner))
}

func (r *ReminderRepository) List(ctx context.Context, owner, after string, now int64, limit int) ([]Reminder, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	const markDue = `UPDATE reminders SET due_marked_at = ?
		WHERE owner_id = ? AND due_epoch <= ? AND due_marked_at IS NULL AND canceled_at IS NULL
		AND ` + activeReminderOwner
	if _, err := tx.ExecContext(ctx, markDue, now, owner, now); err != nil {
		return nil, err
	}

	query := `SELECT ` + reminderFields + ` FROM reminders
		WHERE owner_id = ? AND ` + activeReminderOwner + `
		  AND (? = '' OR (due_epoch, id) > (SELECT due_epoch, id FROM reminders WHERE owner_id = ? AND id = ?))
		ORDER BY due_epoch, id LIMIT ?`
	rows, err := tx.QueryContext(ctx, query, owner, after, owner, after, limit)
	if err != nil {
		return nil, err
	}
	reminders, err := readReminders(rows)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return reminders, nil
}

func (r *ReminderRepository) Cancel(ctx context.Context, owner, id string, now int64) (Reminder, error) {
	query := `UPDATE reminders SET canceled_at = COALESCE(canceled_at, ?)
		WHERE owner_id = ? AND id = ? AND ` + activeReminderOwner + ` RETURNING ` + reminderFields
	return scanReminder(r.db.QueryRowContext(ctx, query, now, owner, id))
}

func readReminders(rows *sql.Rows) ([]Reminder, error) {
	defer rows.Close()
	reminders := make([]Reminder, 0)
	for rows.Next() {
		reminder, err := scanReminder(rows)
		if err != nil {
			return nil, err
		}
		reminders = append(reminders, reminder)
	}
	return reminders, rows.Err()
}

func scanReminder(row interface{ Scan(...any) error }) (Reminder, error) {
	var reminder Reminder
	err := row.Scan(&reminder.ID, &reminder.Label, &reminder.ScheduledAt, &reminder.DueMarkedAt, &reminder.CanceledAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Reminder{}, ErrNotFound
	}
	return reminder, err
}

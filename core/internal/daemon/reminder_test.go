package daemon

import (
	"context"
	"database/sql"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GkIgor/jay-ia/core/internal/llm"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

func TestDaemon_LocalReminderStatusAfterRestart(t *testing.T) {
	dir := t.TempDir()
	start := time.Date(2031, 2, 3, 15, 0, 0, 0, time.UTC)
	var clock atomic.Int64
	clock.Store(start.Unix())
	now := func() time.Time { return time.Unix(clock.Load(), 0) }
	var modelCalls atomic.Int32
	provider := providerFunc(func(context.Context) (*llm.Response, error) {
		modelCalls.Add(1)
		return &llm.Response{Text: "Synthetic response"}, nil
	})
	first, socket := startIPCDaemonWithClock(t, dir, provider, now)
	owner := dialIPCTestClient(t, socket, "reminder_owner")
	guest := dialIPCTestClient(t, socket, "reminder_guest")
	owner.call(ipc.MsgRegisterClient, ipc.RegisterClientRequest{}, nil)
	guest.call(ipc.MsgRegisterClient, ipc.RegisterClientRequest{}, nil)

	when := start.Add(time.Minute)
	local := when.In(time.FixedZone("test offset", -3*60*60)).Format(time.RFC3339)
	request := ipc.CreateReminderRequest{Label: "Water the fixture plant", ScheduledAt: local}
	var created, duplicate, future, other ipc.Reminder
	owner.call(ipc.MsgCreateReminder, request, &created)
	request.ScheduledAt = when.Format(time.RFC3339)
	owner.call(ipc.MsgCreateReminder, request, &duplicate)
	guest.call(ipc.MsgCreateReminder, request, &other)
	if created.Status != ipc.ReminderPending || created.ScheduledAt != local || created != duplicate || created.ID == other.ID {
		t.Fatalf("unexpected create or deduplication result: %+v, %+v, %+v", created, duplicate, other)
	}
	owner.call(ipc.MsgCreateReminder, ipc.CreateReminderRequest{
		Label: "Future synthetic reminder", ScheduledAt: start.Add(48 * time.Hour).Format(time.RFC3339),
	}, &future)
	expectLocalToolStatus(owner, ipc.MsgCreateReminder, ipc.CreateReminderRequest{
		Label: "Missing offset", ScheduledAt: "2031-02-03T16:00:00",
	}, ipc.ErrInvalidFormat)
	expectLocalToolStatus(guest, ipc.MsgCancelReminder, ipc.CancelReminderRequest{ID: created.ID}, ipc.ErrNotFound)

	var page ipc.ListRemindersResponse
	owner.call(ipc.MsgListReminders, ipc.ListRemindersRequest{Limit: 1}, &page)
	if len(page.Reminders) != 1 || page.Reminders[0] != created || page.Next != created.ID {
		t.Fatalf("unexpected first reminder page: %+v", page)
	}
	after := page.Next
	page = ipc.ListRemindersResponse{}
	owner.call(ipc.MsgListReminders, ipc.ListRemindersRequest{Limit: 1, After: after}, &page)
	if len(page.Reminders) != 1 || page.Reminders[0] != future || page.Next != "" {
		t.Fatalf("unexpected second reminder page: %+v", page)
	}

	if err := first.Stop(); err != nil {
		t.Fatal(err)
	}
	observed := when.Add(3 * time.Hour)
	clock.Store(observed.Unix())
	second, socket := startIPCDaemonWithClock(t, dir, provider, now)
	owner = dialIPCTestClient(t, socket, owner.id)
	guest = dialIPCTestClient(t, socket, guest.id)

	owner.call(ipc.MsgListReminders, ipc.ListRemindersRequest{}, &page)
	if len(page.Reminders) != 2 || page.Reminders[0].ID != created.ID ||
		page.Reminders[0].Status != ipc.ReminderDue || page.Reminders[0].DueSince != when.Format(time.RFC3339) ||
		page.Reminders[1] != future {
		t.Fatalf("unexpected reminders after downtime: %+v", page)
	}
	due := page.Reminders[0]
	var guestDue *int64
	if err := second.engine.DB().QueryRowContext(t.Context(),
		"SELECT due_marked_at FROM reminders WHERE id = ?", other.ID).Scan(&guestDue); err != nil || guestDue != nil {
		t.Fatalf("listing touched the guest's due state: %v, %v", guestDue, err)
	}

	if err := second.Stop(); err != nil {
		t.Fatal(err)
	}
	clock.Add(60)
	_, socket = startIPCDaemonWithClock(t, dir, provider, now)
	owner = dialIPCTestClient(t, socket, owner.id)
	guest = dialIPCTestClient(t, socket, guest.id)
	owner.call(ipc.MsgListReminders, ipc.ListRemindersRequest{}, &page)
	if len(page.Reminders) != 2 || page.Reminders[0] != due {
		t.Fatal("repeated listing changed the due state")
	}

	var canceled, canceledAgain, canceledFuture ipc.Reminder
	owner.call(ipc.MsgCancelReminder, ipc.CancelReminderRequest{ID: created.ID}, &canceled)
	owner.call(ipc.MsgCancelReminder, ipc.CancelReminderRequest{ID: future.ID}, &canceledFuture)
	clock.Store(start.Add(72 * time.Hour).Unix())
	owner.call(ipc.MsgCancelReminder, ipc.CancelReminderRequest{ID: created.ID}, &canceledAgain)
	owner.call(ipc.MsgListReminders, ipc.ListRemindersRequest{}, &page)
	if canceled.Status != ipc.ReminderCanceled || canceled.CanceledAt == "" || canceled.DueSince != due.DueSince ||
		canceled != canceledAgain || canceledFuture.Status != ipc.ReminderCanceled || canceledFuture.DueSince != "" ||
		len(page.Reminders) != 2 || page.Reminders[0] != canceled || page.Reminders[1] != canceledFuture {
		t.Fatalf("unexpected canceled state: %+v", page)
	}
	clock.Store(start.Unix())
	owner.call(ipc.MsgListReminders, ipc.ListRemindersRequest{}, &page)
	if len(page.Reminders) != 2 || page.Reminders[0] != canceled || page.Reminders[1] != canceledFuture {
		t.Fatalf("clock rollback changed a canceled reminder: %+v", page)
	}

	clock.Store(start.Add(72 * time.Hour).Unix())
	guest.call(ipc.MsgListReminders, ipc.ListRemindersRequest{}, &page)
	if len(page.Reminders) != 1 || page.Reminders[0].ID != other.ID ||
		page.Reminders[0].Status != ipc.ReminderDue || page.Reminders[0].DueSince != when.Format(time.RFC3339) {
		t.Fatalf("guest did not retain an independent reminder: %+v", page)
	}
	if modelCalls.Load() != 0 {
		t.Fatal("a local reminder invoked inference")
	}
}

func TestDaemon_ReminderListPreservesRowsThroughRestart(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2031, 2, 3, 15, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	provider := llm.NewMockClient()
	daemon, socket := startIPCDaemonWithClock(t, dir, provider, clock)
	owner := dialIPCTestClient(t, socket, "read_only_reminder_owner")
	owner.call(ipc.MsgRegisterClient, ipc.RegisterClientRequest{}, nil)

	older := now.Add(-2 * time.Hour)
	newer := now.Add(-time.Hour)
	var legacy, unmarked ipc.Reminder
	owner.call(ipc.MsgCreateReminder, ipc.CreateReminderRequest{Label: "Legacy sample", ScheduledAt: older.Format(time.RFC3339)}, &legacy)
	owner.call(ipc.MsgCreateReminder, ipc.CreateReminderRequest{Label: "Unmarked sample", ScheduledAt: newer.Format(time.RFC3339)}, &unmarked)
	if _, err := daemon.engine.DB().ExecContext(t.Context(),
		"UPDATE reminders SET due_marked_at = ? WHERE id = ?", older.Add(time.Minute).Unix(), legacy.ID); err != nil {
		t.Fatal(err)
	}
	before := snapshotReminderRows(t, daemon.engine.DB())
	if err := daemon.Stop(); err != nil {
		t.Fatal(err)
	}

	daemon, socket = startIPCDaemonWithClock(t, dir, provider, clock)
	owner = dialIPCTestClient(t, socket, owner.id)
	db := daemon.engine.DB()
	writer, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writer.Rollback() })
	if _, err := writer.ExecContext(t.Context(), "UPDATE reminders SET label = label WHERE id = ?", legacy.ID); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		var first, next ipc.ListRemindersResponse
		owner.call(ipc.MsgListReminders, ipc.ListRemindersRequest{Limit: 1}, &first)
		if len(first.Reminders) != 1 || first.Reminders[0] != legacy || first.Next != legacy.ID ||
			legacy.Status != ipc.ReminderDue || legacy.DueSince != older.Format(time.RFC3339) {
			t.Fatalf("unexpected legacy reminder page: %+v", first)
		}
		owner.call(ipc.MsgListReminders, ipc.ListRemindersRequest{Limit: 1, After: first.Next}, &next)
		if len(next.Reminders) != 1 || next.Reminders[0] != unmarked || next.Next != "" ||
			unmarked.Status != ipc.ReminderDue || unmarked.DueSince != newer.Format(time.RFC3339) {
			t.Fatalf("unexpected unmarked reminder page: %+v", next)
		}
	}
	if err := writer.Rollback(); err != nil {
		t.Fatal(err)
	}
	if after := snapshotReminderRows(t, db); !slices.Equal(before, after) {
		t.Fatalf("listing changed stored reminders: before=%+v after=%+v", before, after)
	}
}

type storedReminderRow struct {
	id, owner, label, scheduledAt string
	dueEpoch                      int64
	markedAt, canceledAt          sql.NullInt64
}

func snapshotReminderRows(t *testing.T, db *sql.DB) []storedReminderRow {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `SELECT id, owner_id, label, scheduled_at, due_epoch,
		due_marked_at, canceled_at FROM reminders ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var snapshot []storedReminderRow
	for rows.Next() {
		var row storedReminderRow
		if err := rows.Scan(&row.id, &row.owner, &row.label, &row.scheduledAt, &row.dueEpoch, &row.markedAt, &row.canceledAt); err != nil {
			t.Fatal(err)
		}
		snapshot = append(snapshot, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return snapshot
}

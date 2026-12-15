package storage

var migrationV4DDLs = []string{
	`CREATE TABLE reminders (
		id TEXT PRIMARY KEY NOT NULL,
		owner_id TEXT NOT NULL REFERENCES registrations(id) ON DELETE CASCADE,
		label TEXT NOT NULL CHECK (length(label) BETWEEN 1 AND 240),
		scheduled_at TEXT NOT NULL,
		due_epoch INTEGER NOT NULL,
		due_marked_at INTEGER CHECK (due_marked_at >= due_epoch),
		canceled_at INTEGER
	);`,
	`CREATE INDEX reminders_owner_schedule ON reminders(owner_id, due_epoch, id);`,
	`CREATE UNIQUE INDEX reminders_open_identity ON reminders(owner_id, due_epoch, label)
		WHERE canceled_at IS NULL;`,
}

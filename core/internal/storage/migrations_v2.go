package storage

var migrationV2DDLs = []string{
	`ALTER TABLE messages ADD COLUMN memory_indexed INTEGER NOT NULL DEFAULT 0;`,
	`CREATE TABLE memory_index_opt_in (
		owner_id TEXT PRIMARY KEY NOT NULL REFERENCES registrations(id) ON DELETE CASCADE
	);`,
	`CREATE TABLE memory_inference_opt_in (
		owner_id TEXT PRIMARY KEY NOT NULL REFERENCES registrations(id) ON DELETE CASCADE
	);`,
	`CREATE TABLE memory_episodes (
		id TEXT PRIMARY KEY NOT NULL,
		owner_id TEXT NOT NULL REFERENCES registrations(id) ON DELETE CASCADE,
		category TEXT NOT NULL,
		topic TEXT NOT NULL,
		recorded_at TEXT NOT NULL,
		summary TEXT NOT NULL CHECK (length(summary) BETWEEN 1 AND 160),
		note TEXT,
		message_id TEXT UNIQUE REFERENCES messages(id) ON DELETE CASCADE,
		reviewed INTEGER NOT NULL CHECK (reviewed IN (0, 1)),
		CHECK ((message_id IS NULL AND note IS NOT NULL AND reviewed = 1)
		    OR (message_id IS NOT NULL AND note IS NULL))
	);`,
	`CREATE INDEX memory_episodes_owner_page ON memory_episodes(owner_id, reviewed, recorded_at DESC, id DESC);`,
	`CREATE INDEX memory_episodes_auto_owner ON memory_episodes(owner_id) WHERE message_id IS NOT NULL;`,
	`CREATE VIEW memory_catalog AS
		SELECT e.id, e.owner_id, e.category,
		       CASE WHEN e.message_id IS NULL THEN e.topic ELSE substr(c.title, 1, 100) END AS topic,
		       e.recorded_at, e.summary, e.reviewed, e.message_id, m.chat_id, m.sequence_no
		FROM memory_episodes e
		JOIN registrations r ON r.id = e.owner_id AND r.status = 1
		LEFT JOIN messages m ON m.id = e.message_id
		LEFT JOIN chats c ON c.id = m.chat_id
		WHERE e.message_id IS NULL OR (
			m.status = 1 AND c.status != 3 AND c.owner_registration_id = e.owner_id
			AND EXISTS (SELECT 1 FROM memory_index_opt_in opt WHERE opt.owner_id = e.owner_id)
		);`,
	`CREATE TRIGGER memory_invalidate_message AFTER UPDATE OF content, status ON messages
	WHEN NEW.content != OLD.content OR NEW.status != OLD.status
	BEGIN
		DELETE FROM memory_episodes WHERE message_id = OLD.id;
	END;`,
	`CREATE TRIGGER memory_mark_indexed AFTER INSERT ON memory_episodes
	WHEN NEW.message_id IS NOT NULL
	BEGIN
		UPDATE messages SET memory_indexed = 1 WHERE id = NEW.message_id;
	END;`,
	`CREATE TRIGGER memory_invalidate_chat AFTER UPDATE OF status ON chats
	WHEN NEW.status = 3
	BEGIN
		DELETE FROM memory_episodes WHERE message_id IN (SELECT id FROM messages WHERE chat_id = OLD.id);
	END;`,
	`CREATE TRIGGER memory_disable_index AFTER DELETE ON memory_index_opt_in
	BEGIN
		DELETE FROM memory_episodes WHERE owner_id = OLD.owner_id AND message_id IS NOT NULL;
	END;`,
	`CREATE TRIGGER memory_revoke_index AFTER UPDATE OF status ON registrations
	WHEN OLD.status = 1 AND NEW.status != 1
	BEGIN
		DELETE FROM memory_index_opt_in WHERE owner_id = OLD.id;
		DELETE FROM memory_inference_opt_in WHERE owner_id = OLD.id;
	END;`,
}

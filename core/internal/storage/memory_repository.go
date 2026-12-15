package storage

import (
	"context"
	"database/sql"
	"fmt"
)

const (
	maxAutomaticEpisodes = 200
	maxAutomaticText     = 2000
)

type MemoryRepository struct {
	db *sql.DB
}

func NewMemoryRepository(db *sql.DB) (*MemoryRepository, error) {
	if db == nil {
		return nil, ErrNilDatabase
	}
	return &MemoryRepository{db: db}, nil
}

type MemoryEpisode struct {
	ID         string
	Category   string
	Topic      string
	RecordedAt string
	Summary    string
	Reviewed   bool
	ChatID     string
	MessageID  string
	SequenceNo int
}

type MemoryQuery struct {
	ChatID     string
	Category   string
	Topic      string
	Text       string
	Reviewed   bool
	Limit      int
	From       string
	To         string
	BeforeTime string
	BeforeID   string
}

func (r *MemoryRepository) Save(ctx context.Context, owner, id, category, topic, text string) (MemoryEpisode, error) {
	const query = `
		INSERT INTO memory_episodes(id, owner_id, category, topic, recorded_at, summary, note, reviewed)
		SELECT ?, id, ?, ?, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), substr(?, 1, 160), ?, 1
		FROM registrations WHERE id = ? AND status = 1
		RETURNING id, category, topic, recorded_at, summary, reviewed;
	`
	var episode MemoryEpisode
	err := r.db.QueryRowContext(ctx, query, id, category, topic, text, text, owner).
		Scan(&episode.ID, &episode.Category, &episode.Topic, &episode.RecordedAt, &episode.Summary, &episode.Reviewed)
	if err == sql.ErrNoRows {
		err = ErrNotFound
	}
	return episode, err
}

func (r *MemoryRepository) IndexMessage(ctx context.Context, owner, id, messageID string) error {
	const query = `
		INSERT INTO memory_episodes(id, owner_id, category, topic, recorded_at, summary, message_id, reviewed)
		SELECT ?, c.owner_registration_id, 'conversation', '', m.created_at, substr(m.content, 1, 160), m.id, 0
		FROM messages m
		JOIN chats c ON c.id = m.chat_id
		JOIN registrations r ON r.id = c.owner_registration_id AND r.status = 1
		JOIN memory_index_opt_in opt ON opt.owner_id = c.owner_registration_id
		WHERE m.id = ? AND c.owner_registration_id = ? AND c.status != 3
		  AND m.author_id = c.owner_registration_id AND m.author_type = 1 AND m.role = 1
		  AND m.status = 1 AND m.content_type = 1 AND m.memory_indexed = 0 AND length(m.content) BETWEEN 1 AND ?
		  AND instr(m.content, char(0)) = 0
		  AND (SELECT count(*) FROM memory_episodes e
		       WHERE e.owner_id = c.owner_registration_id AND e.message_id IS NOT NULL) < ?
		ON CONFLICT(message_id) DO NOTHING;
	`
	_, err := r.db.ExecContext(ctx, query, id, messageID, owner, maxAutomaticText, maxAutomaticEpisodes)
	return err
}

const memoryProjection = `
	catalog.id, category, topic, recorded_at, summary, reviewed,
	COALESCE(chat_id, ''), COALESCE(catalog.message_id, ''), COALESCE(sequence_no, 0)
`

const memoryChatScope = `
	AND (catalog.chat_id IS NULL OR catalog.chat_id = ?)
	AND EXISTS (SELECT 1 FROM chats
		WHERE id = ? AND owner_registration_id = catalog.owner_id AND status != 3)
`

func (r *MemoryRepository) Search(ctx context.Context, owner string, q MemoryQuery) ([]MemoryEpisode, error) {
	query := `SELECT ` + memoryProjection + ` FROM memory_catalog catalog
		WHERE owner_id = ? AND reviewed = ?
		  AND (? = '' OR category = ? COLLATE NOCASE)
		  AND (? = '' OR topic = ? COLLATE NOCASE)
		  AND (? = '' OR instr(lower(summary), lower(?)) > 0
		       OR instr(lower(topic), lower(?)) > 0 OR instr(lower(category), lower(?)) > 0)
		  AND (? = '' OR recorded_at >= ?)
		  AND (? = '' OR recorded_at <= ?)
		  AND (? = '' OR (recorded_at, id) < (?, ?))`
	args := []any{owner, q.Reviewed, q.Category, q.Category,
		q.Topic, q.Topic, q.Text, q.Text, q.Text, q.Text, q.From, q.From, q.To, q.To,
		q.BeforeTime, q.BeforeTime, q.BeforeID}
	if q.ChatID != "" {
		query += memoryChatScope
		args = append(args, q.ChatID, q.ChatID)
	}
	query += ` ORDER BY recorded_at DESC, id DESC LIMIT ?;`
	rows, err := r.db.QueryContext(ctx, query, append(args, q.Limit)...)
	return readMemoryEpisodes(rows, err)
}

func (r *MemoryRepository) Related(ctx context.Context, owner, currentChat, text string, limit int) ([]MemoryEpisode, error) {
	query := `SELECT ` + memoryProjection + ` FROM memory_catalog catalog
		JOIN memory_inference_opt_in ON memory_inference_opt_in.owner_id = catalog.owner_id
		WHERE catalog.owner_id = ? AND reviewed = 1 AND (chat_id IS NULL OR chat_id != ?)
		  AND instr(topic, ' ') > 0
		  AND instr(' ' || lower(?) || ' ', ' ' || lower(topic) || ' ') > 0
		ORDER BY recorded_at DESC, catalog.id DESC LIMIT ?;`
	return readMemoryEpisodes(r.db.QueryContext(ctx, query, owner, currentChat, text, limit))
}

func readMemoryEpisodes(rows *sql.Rows, err error) ([]MemoryEpisode, error) {
	if err != nil {
		return nil, fmt.Errorf("storage: search memory: %w", err)
	}
	defer rows.Close()

	episodes := make([]MemoryEpisode, 0)
	for rows.Next() {
		var episode MemoryEpisode
		if err := rows.Scan(memoryFields(&episode)...); err != nil {
			return nil, fmt.Errorf("storage: read memory result: %w", err)
		}
		episodes = append(episodes, episode)
	}
	return episodes, rows.Err()
}

const memorySourceText = `CASE WHEN catalog.message_id IS NULL THEN
			(SELECT note FROM memory_episodes WHERE id = catalog.id)
		ELSE
			(SELECT content FROM messages WHERE id = catalog.message_id)
		END`

func (r *MemoryRepository) Open(ctx context.Context, owner, id string) (MemoryEpisode, string, error) {
	query := `SELECT ` + memoryProjection + `, ` + memorySourceText +
		` FROM memory_catalog catalog WHERE owner_id = ? AND id = ?;`
	var episode MemoryEpisode
	var text string
	err := r.db.QueryRowContext(ctx, query, owner, id).Scan(append(memoryFields(&episode), &text)...)
	if err == sql.ErrNoRows {
		err = ErrNotFound
	}
	return episode, text, err
}

func (r *MemoryRepository) ReadChatExcerpt(ctx context.Context, owner, chatID, id string, limit int) (string, error) {
	query := `SELECT substr(` + memorySourceText + `, 1, ?)
		FROM memory_catalog catalog WHERE owner_id = ? AND id = ? AND reviewed = 1` + memoryChatScope
	var excerpt string
	err := r.db.QueryRowContext(ctx, query, limit, owner, id, chatID, chatID).Scan(&excerpt)
	if err == sql.ErrNoRows {
		return "", ErrNotFound
	}
	return excerpt, err
}

func (r *MemoryRepository) Approve(ctx context.Context, owner, id string) error {
	const query = `UPDATE memory_episodes SET reviewed = 1
		WHERE id IN (SELECT id FROM memory_catalog WHERE owner_id = ? AND id = ? AND message_id IS NOT NULL);`
	return memoryMutation(r.db.ExecContext(ctx, query, owner, id))
}

func (r *MemoryRepository) Forget(ctx context.Context, owner, id string) error {
	const query = `DELETE FROM memory_episodes WHERE owner_id = ? AND id = ?
		AND EXISTS (SELECT 1 FROM registrations WHERE id = ? AND status = 1);`
	return memoryMutation(r.db.ExecContext(ctx, query, owner, id, owner))
}

func (r *MemoryRepository) SetAutoIndex(ctx context.Context, owner string, enabled bool) error {
	return r.setOptIn(ctx, "memory_index_opt_in", owner, enabled)
}

func (r *MemoryRepository) SetInference(ctx context.Context, owner string, enabled bool) error {
	return r.setOptIn(ctx, "memory_inference_opt_in", owner, enabled)
}

func (r *MemoryRepository) setOptIn(ctx context.Context, table, owner string, enabled bool) error {
	if enabled {
		query := `INSERT INTO ` + table + `(owner_id)
			SELECT id FROM registrations WHERE id = ? AND status = 1
			ON CONFLICT(owner_id) DO UPDATE SET owner_id = excluded.owner_id;`
		return memoryMutation(r.db.ExecContext(ctx, query, owner))
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM `+table+` WHERE owner_id = ?;`, owner)
	return err
}

func memoryFields(episode *MemoryEpisode) []any {
	return []any{&episode.ID, &episode.Category, &episode.Topic, &episode.RecordedAt, &episode.Summary,
		&episode.Reviewed, &episode.ChatID, &episode.MessageID, &episode.SequenceNo}
}

func memoryMutation(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

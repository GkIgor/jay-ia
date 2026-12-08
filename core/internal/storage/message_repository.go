package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

type AuthorType int

const (
	AuthorRegistration AuthorType = 1
	AuthorAgent        AuthorType = 2
	AuthorTool         AuthorType = 3
	AuthorSystem       AuthorType = 4
)

type MessageRole int

const (
	RoleUser      MessageRole = 1
	RoleAssistant MessageRole = 2
	RoleSystem    MessageRole = 3
	RoleTool      MessageRole = 4
)

type MessageContentType int

const (
	ContentTypeTextPlain  MessageContentType = 1
	ContentTypeMarkdown   MessageContentType = 2
	ContentTypeJSON       MessageContentType = 3
	ContentTypeToolCall   MessageContentType = 4
	ContentTypeToolResult MessageContentType = 5
)

type MessageStatus int

const (
	MessageSent    MessageStatus = 1
	MessageEdited  MessageStatus = 2
	MessageDeleted MessageStatus = 3
)

type Message struct {
	ID           string
	ChatID       string
	AuthorType   AuthorType
	AuthorID     string
	Role         MessageRole
	Content      string
	ContentType  MessageContentType
	Status       MessageStatus
	SequenceNo   int
	MetadataJSON string
	CreatedAt    string
	UpdatedAt    string
}

type MessageRepository struct {
	db *sql.DB
}

func NewMessageRepository(db *sql.DB) (*MessageRepository, error) {
	if db == nil {
		return nil, ErrNilDatabase
	}
	return &MessageRepository{db: db}, nil
}

func (r *MessageRepository) Create(msg Message) error {
	if strings.TrimSpace(msg.ID) == "" || strings.TrimSpace(msg.ChatID) == "" || strings.TrimSpace(msg.AuthorID) == "" {
		return ErrInvalidArgument
	}

	if msg.Status == MessageDeleted {
		return ErrInvalidArgument
	}

	if msg.Status == 0 {
		msg.Status = MessageSent
	}
	if msg.ContentType == 0 {
		msg.ContentType = ContentTypeTextPlain
	}

	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("storage: failed to start message creation transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if msg.SequenceNo > 0 {

		var count int
		err := tx.QueryRow(`SELECT COUNT(1) FROM messages WHERE chat_id = ? AND sequence_no = ?;`, msg.ChatID, msg.SequenceNo).Scan(&count)
		if err != nil {
			return fmt.Errorf("storage: failed to check explicit sequence_no for uniqueness: %w", err)
		}
		if count > 0 {
			return ErrAlreadyExists
		}
	} else {

		var maxSeq int
		err := tx.QueryRow(`SELECT COALESCE(MAX(sequence_no), 0) + 1 FROM messages WHERE chat_id = ?;`, msg.ChatID).Scan(&maxSeq)
		if err != nil {
			return fmt.Errorf("storage: failed to calculate next sequence_no: %w", err)
		}
		msg.SequenceNo = maxSeq
	}

	query := `
		INSERT INTO messages (id, chat_id, author_type, author_id, role, content, content_type, status, sequence_no, metadata_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);
	`
	_, err = tx.Exec(query, msg.ID, msg.ChatID, msg.AuthorType, msg.AuthorID, msg.Role, msg.Content, msg.ContentType, msg.Status, msg.SequenceNo, msg.MetadataJSON)
	if err != nil {
		return mapMessageError(err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("storage: failed to commit message transaction: %w", err)
	}

	return nil
}

func (r *MessageRepository) FindByID(id string) (*Message, error) {
	if strings.TrimSpace(id) == "" {
		return nil, ErrInvalidArgument
	}

	query := `
		SELECT id, chat_id, author_type, author_id, role, content, content_type, status, sequence_no, metadata_json, created_at, updated_at
		FROM messages
		WHERE id = ? AND status != 3;
	`
	row := r.db.QueryRow(query, id)

	var msg Message
	err := row.Scan(
		&msg.ID, &msg.ChatID, &msg.AuthorType, &msg.AuthorID, &msg.Role,
		&msg.Content, &msg.ContentType, &msg.Status, &msg.SequenceNo,
		&msg.MetadataJSON, &msg.CreatedAt, &msg.UpdatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("storage: failed to find message %s: %w", id, err)
	}

	return &msg, nil
}

func (r *MessageRepository) ListByChat(chatID string, sinceSequenceNo int, limit int) ([]*Message, error) {
	if strings.TrimSpace(chatID) == "" {
		return nil, ErrInvalidArgument
	}

	if limit <= 0 {
		limit = 100
	} else if limit > 500 {
		limit = 500
	}

	query := `
		SELECT id, chat_id, author_type, author_id, role, content, content_type, status, sequence_no, metadata_json, created_at, updated_at
		FROM messages
		WHERE chat_id = ? AND sequence_no > ? AND status != 3
		ORDER BY sequence_no ASC
		LIMIT ?;
	`
	rows, err := r.db.Query(query, chatID, sinceSequenceNo, limit)
	if err != nil {
		return nil, fmt.Errorf("storage: failed to list messages for chat %s: %w", chatID, err)
	}
	return scanMessageRows(rows)
}

func (r *MessageRepository) ListRecentByChat(chatID string, limit int) ([]*Message, error) {
	if strings.TrimSpace(chatID) == "" || limit <= 0 {
		return nil, ErrInvalidArgument
	}

	query := `
		SELECT id, chat_id, author_type, author_id, role, content, content_type, status, sequence_no, metadata_json, created_at, updated_at
		FROM messages
		WHERE chat_id = ? AND status != ?
		ORDER BY sequence_no DESC
		LIMIT ?;
	`
	rows, err := r.db.Query(query, chatID, MessageDeleted, limit)
	if err != nil {
		return nil, fmt.Errorf("storage: failed to list recent messages for chat %s: %w", chatID, err)
	}
	msgs, err := scanMessageRows(rows)
	if err != nil {
		return nil, err
	}
	slices.Reverse(msgs)
	return msgs, nil
}

func scanMessageRows(rows *sql.Rows) ([]*Message, error) {
	defer rows.Close()

	msgs := []*Message{}
	for rows.Next() {
		var msg Message
		err := rows.Scan(
			&msg.ID, &msg.ChatID, &msg.AuthorType, &msg.AuthorID, &msg.Role,
			&msg.Content, &msg.ContentType, &msg.Status, &msg.SequenceNo,
			&msg.MetadataJSON, &msg.CreatedAt, &msg.UpdatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("storage: failed to scan message row: %w", err)
		}
		msgs = append(msgs, &msg)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storage: failed to iterate over message rows: %w", err)
	}

	return msgs, nil
}

func (r *MessageRepository) Update(msg Message) error {
	if strings.TrimSpace(msg.ID) == "" {
		return ErrInvalidArgument
	}

	if msg.Status == MessageDeleted {
		return ErrInvalidArgument
	}

	now := time.Now().UTC().Format(time.RFC3339)
	query := `
		UPDATE messages
		SET content = ?, content_type = ?, metadata_json = ?, status = 2, updated_at = ?
		WHERE id = ? AND status != 3;
	`
	res, err := r.db.Exec(query, msg.Content, msg.ContentType, msg.MetadataJSON, now, msg.ID)
	if err != nil {
		return mapMessageError(err)
	}

	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("storage: failed to get rows affected by message update: %w", err)
	}

	if rows == 0 {
		return ErrNotFound
	}

	return nil
}

func (r *MessageRepository) Delete(id string) error {
	if strings.TrimSpace(id) == "" {
		return ErrInvalidArgument
	}

	now := time.Now().UTC().Format(time.RFC3339)
	query := `UPDATE messages SET status = 3, updated_at = ? WHERE id = ? AND status != 3;`
	_, err := r.db.Exec(query, now, id)
	if err != nil {
		return mapMessageError(err)
	}

	return nil
}

func mapMessageError(err error) error {
	techErr := translateSQLiteError(err)
	switch {
	case errors.Is(techErr, ErrUniqueViolation):
		return ErrAlreadyExists
	case errors.Is(techErr, ErrForeignKeyViolation):
		return ErrInvalidChat
	default:
		return techErr
	}
}

package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

type ChatStatus int

const (
	ChatActive   ChatStatus = 1
	ChatArchived ChatStatus = 2
	ChatDeleted  ChatStatus = 3
)

type ChatFilter int

const (
	ChatFilterActiveOnly      ChatFilter = 0
	ChatFilterIncludeArchived ChatFilter = 1
)

type Chat struct {
	ID                  string
	OwnerRegistrationID string
	Title               string
	Status              ChatStatus
	MetadataJSON        string
	CreatedAt           string
	UpdatedAt           string
}

type ChatRepository struct {
	db *sql.DB
}

func NewChatRepository(db *sql.DB) (*ChatRepository, error) {
	if db == nil {
		return nil, ErrNilDatabase
	}
	return &ChatRepository{db: db}, nil
}

func (r *ChatRepository) Create(chat Chat) error {
	if strings.TrimSpace(chat.ID) == "" || strings.TrimSpace(chat.OwnerRegistrationID) == "" {
		return ErrInvalidArgument
	}

	if chat.Status == ChatDeleted {
		return ErrInvalidArgument
	}

	if chat.Status == 0 {
		chat.Status = ChatActive
	}

	query := `INSERT INTO chats (id, owner_registration_id, title, status, metadata_json) VALUES (?, ?, ?, ?, ?);`
	_, err := r.db.Exec(query, chat.ID, chat.OwnerRegistrationID, chat.Title, chat.Status, chat.MetadataJSON)
	if err != nil {
		return mapChatError(err)
	}

	return nil
}

func (r *ChatRepository) FindByID(id string) (*Chat, error) {
	if strings.TrimSpace(id) == "" {
		return nil, ErrInvalidArgument
	}

	query := `SELECT id, owner_registration_id, title, status, metadata_json, created_at, updated_at FROM chats WHERE id = ? AND status != 3;`
	row := r.db.QueryRow(query, id)

	var chat Chat
	err := row.Scan(&chat.ID, &chat.OwnerRegistrationID, &chat.Title, &chat.Status, &chat.MetadataJSON, &chat.CreatedAt, &chat.UpdatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("storage: failed to find chat %s: %w", id, err)
	}

	return &chat, nil
}

func (r *ChatRepository) ListByOwner(ownerRegistrationID string, filter ChatFilter) ([]*Chat, error) {
	if strings.TrimSpace(ownerRegistrationID) == "" {
		return nil, ErrInvalidArgument
	}

	var query string
	switch filter {
	case ChatFilterIncludeArchived:
		query = `SELECT id, owner_registration_id, title, status, metadata_json, created_at, updated_at FROM chats WHERE owner_registration_id = ? AND status IN (1, 2) ORDER BY updated_at DESC, created_at DESC;`
	default:
		query = `SELECT id, owner_registration_id, title, status, metadata_json, created_at, updated_at FROM chats WHERE owner_registration_id = ? AND status = 1 ORDER BY updated_at DESC, created_at DESC;`
	}

	rows, err := r.db.Query(query, ownerRegistrationID)
	if err != nil {
		return nil, fmt.Errorf("storage: failed to list chats owned by %s: %w", ownerRegistrationID, err)
	}
	defer rows.Close()

	chats := []*Chat{}
	for rows.Next() {
		var chat Chat
		if err := rows.Scan(&chat.ID, &chat.OwnerRegistrationID, &chat.Title, &chat.Status, &chat.MetadataJSON, &chat.CreatedAt, &chat.UpdatedAt); err != nil {
			return nil, fmt.Errorf("storage: failed to scan chat row: %w", err)
		}
		chats = append(chats, &chat)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storage: failed to iterate over chat rows: %w", err)
	}

	return chats, nil
}

func (r *ChatRepository) Update(chat Chat) error {
	if strings.TrimSpace(chat.ID) == "" {
		return ErrInvalidArgument
	}

	if chat.Status == ChatDeleted {
		return ErrInvalidArgument
	}

	now := time.Now().UTC().Format(time.RFC3339)
	query := `UPDATE chats SET title = ?, status = ?, metadata_json = ?, updated_at = ? WHERE id = ? AND status != 3;`
	res, err := r.db.Exec(query, chat.Title, chat.Status, chat.MetadataJSON, now, chat.ID)
	if err != nil {
		return mapChatError(err)
	}

	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("storage: failed to get rows affected by chat update: %w", err)
	}

	if rows == 0 {
		return ErrNotFound
	}

	return nil
}

func (r *ChatRepository) Delete(id string) error {
	if strings.TrimSpace(id) == "" {
		return ErrInvalidArgument
	}

	now := time.Now().UTC().Format(time.RFC3339)
	query := `UPDATE chats SET status = 3, updated_at = ? WHERE id = ? AND status != 3;`
	_, err := r.db.Exec(query, now, id)
	if err != nil {
		return mapChatError(err)
	}

	return nil
}

func mapChatError(err error) error {
	techErr := translateSQLiteError(err)
	switch {
	case errors.Is(techErr, ErrUniqueViolation):
		return ErrAlreadyExists
	case errors.Is(techErr, ErrForeignKeyViolation):
		return ErrInvalidOwner
	default:
		return techErr
	}
}

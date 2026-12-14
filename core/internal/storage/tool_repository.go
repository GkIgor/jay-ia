package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

type ToolStatus int

const (
	ToolAvailable  ToolStatus = 1
	ToolDisabled   ToolStatus = 2
	ToolDeprecated ToolStatus = 3
)

type Tool struct {
	ID             string
	RegistrationID string
	Name           string
	Description    string
	Version        string
	SchemaJSON     string
	Status         ToolStatus
	CreatedAt      string
	UpdatedAt      string
	revision       string
}

type ToolRepository struct {
	db *sql.DB
}

func NewToolRepository(db *sql.DB) (*ToolRepository, error) {
	if db == nil {
		return nil, ErrNilDatabase
	}
	return &ToolRepository{db: db}, nil
}

func (r *ToolRepository) Register(tool Tool) error {
	cleanID := strings.TrimSpace(tool.ID)
	cleanRegID := strings.TrimSpace(tool.RegistrationID)
	cleanName := strings.TrimSpace(tool.Name)

	if cleanID == "" || cleanRegID == "" || cleanName == "" {
		return ErrInvalidArgument
	}

	if strings.TrimSpace(tool.Version) == "" {
		tool.Version = "1.0.0"
	}
	if tool.Status == 0 {
		tool.Status = ToolAvailable
	}
	if strings.TrimSpace(tool.SchemaJSON) == "" {
		tool.SchemaJSON = "{}"
	}

	now := time.Now().UTC().Format(time.RFC3339)
	query := `
		INSERT INTO tools (id, registration_id, name, description, version, schema_json, status, updated_at, revision)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, lower(hex(randomblob(16))))
		ON CONFLICT(id) DO UPDATE SET
			name         = excluded.name,
			description  = excluded.description,
			version      = excluded.version,
			schema_json  = excluded.schema_json,
			status       = excluded.status,
			updated_at   = excluded.updated_at,
			revision     = excluded.revision
		WHERE tools.registration_id = excluded.registration_id;
	`
	res, err := r.db.Exec(query, cleanID, cleanRegID, cleanName, tool.Description, tool.Version, tool.SchemaJSON, tool.Status, now)
	if err != nil {
		return mapToolError(err)
	}

	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("storage: failed to get rows affected by tool registration: %w", err)
	}

	if rows == 0 {
		return ErrOwnershipConflict
	}

	return nil
}

func (r *ToolRepository) FindByID(id string) (*Tool, error) {
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		return nil, ErrInvalidArgument
	}

	query := `
		SELECT id, registration_id, name, description, version, schema_json, status, created_at, updated_at, revision
		FROM tools
		WHERE id = ?;
	`
	row := r.db.QueryRow(query, cleanID)

	var t Tool
	err := row.Scan(&t.ID, &t.RegistrationID, &t.Name, &t.Description, &t.Version, &t.SchemaJSON, &t.Status, &t.CreatedAt, &t.UpdatedAt, &t.revision)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("storage: failed to find tool %s: %w", cleanID, err)
	}

	return &t, nil
}

func (r *ToolRepository) ListByRegistration(registrationID string) ([]*Tool, error) {
	cleanRegID := strings.TrimSpace(registrationID)
	if cleanRegID == "" {
		return nil, ErrInvalidArgument
	}

	query := `
		SELECT id, registration_id, name, description, version, schema_json, status, created_at, updated_at
		FROM tools
		WHERE registration_id = ?
		ORDER BY name ASC;
	`
	rows, err := r.db.Query(query, cleanRegID)
	if err != nil {
		return nil, fmt.Errorf("storage: failed to list tools for registration %s: %w", cleanRegID, err)
	}
	defer rows.Close()

	tools := []*Tool{}
	for rows.Next() {
		var t Tool
		err := rows.Scan(&t.ID, &t.RegistrationID, &t.Name, &t.Description, &t.Version, &t.SchemaJSON, &t.Status, &t.CreatedAt, &t.UpdatedAt)
		if err != nil {
			return nil, fmt.Errorf("storage: failed to scan tool row: %w", err)
		}
		tools = append(tools, &t)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storage: failed to iterate over tool rows: %w", err)
	}

	return tools, nil
}

func (r *ToolRepository) ListAvailable() ([]*Tool, error) {
	query := `
		SELECT id, registration_id, name, description, version, schema_json, status, created_at, updated_at
		FROM tools
		WHERE status = 1
		ORDER BY name ASC;
	`
	rows, err := r.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("storage: failed to list available tools: %w", err)
	}
	defer rows.Close()

	tools := []*Tool{}
	for rows.Next() {
		var t Tool
		err := rows.Scan(&t.ID, &t.RegistrationID, &t.Name, &t.Description, &t.Version, &t.SchemaJSON, &t.Status, &t.CreatedAt, &t.UpdatedAt)
		if err != nil {
			return nil, fmt.Errorf("storage: failed to scan available tool row: %w", err)
		}
		tools = append(tools, &t)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storage: failed to iterate over available tool rows: %w", err)
	}

	return tools, nil
}

func (r *ToolRepository) UpdateStatus(id string, status ToolStatus) error {
	cleanID := strings.TrimSpace(id)
	if cleanID == "" || status < ToolAvailable || status > ToolDeprecated {
		return ErrInvalidArgument
	}

	now := time.Now().UTC().Format(time.RFC3339)
	query := `UPDATE tools SET status = ?, updated_at = ?, revision = lower(hex(randomblob(16))) WHERE id = ?;`
	res, err := r.db.Exec(query, status, now, cleanID)
	if err != nil {
		return mapToolError(err)
	}

	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("storage: failed to get rows affected by tool status update: %w", err)
	}

	if rows == 0 {
		return ErrNotFound
	}

	return nil
}

func (r *ToolRepository) Delete(id string) error {
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		return ErrInvalidArgument
	}

	query := `DELETE FROM tools WHERE id = ?;`
	_, err := r.db.Exec(query, cleanID)
	if err != nil {
		return mapToolError(err)
	}

	return nil
}

func (r *ToolRepository) DeleteIfCurrent(ctx context.Context, expected Tool, ruleRevision *int64) error {
	query := `DELETE FROM tools WHERE id = ? AND registration_id = ? AND revision = ?`
	args := []any{expected.ID, expected.RegistrationID, expected.revision}
	if ruleRevision != nil {
		query += ` AND ? = (SELECT COALESCE(MAX(id), 0) FROM shared_rules WHERE registration_id = ?)`
		args = append(args, *ruleRevision, expected.RegistrationID)
	}

	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return mapToolError(err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrToolChanged
	}
	return nil
}

func mapToolError(err error) error {
	techErr := translateSQLiteError(err)
	switch {
	case errors.Is(techErr, ErrForeignKeyViolation):
		return ErrInvalidRegistration
	case errors.Is(techErr, ErrUniqueViolation):
		return ErrAlreadyExists
	default:
		return techErr
	}
}

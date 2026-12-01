package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

type RegistrationStatus int

const (
	RegistrationActive    RegistrationStatus = 1
	RegistrationInactive  RegistrationStatus = 2
	RegistrationSuspended RegistrationStatus = 3
)

type Registration struct {
	ID           string
	MetadataJSON string
	Status       RegistrationStatus
	CreatedAt    string
	UpdatedAt    string
}

type RegistrationRepository struct {
	db *sql.DB
}

func NewRegistrationRepository(db *sql.DB) (*RegistrationRepository, error) {
	if db == nil {
		return nil, ErrNilDatabase
	}
	return &RegistrationRepository{db: db}, nil
}

func (r *RegistrationRepository) Create(reg Registration) error {
	if strings.TrimSpace(reg.ID) == "" {
		return ErrInvalidArgument
	}

	query := `INSERT INTO registrations (id, metadata_json, status) VALUES (?, ?, ?);`
	_, err := r.db.Exec(query, reg.ID, reg.MetadataJSON, reg.Status)
	if err != nil {
		return mapRegistrationError(err)
	}

	return nil
}

func (r *RegistrationRepository) Upsert(reg Registration) error {
	if strings.TrimSpace(reg.ID) == "" {
		return ErrInvalidArgument
	}

	now := time.Now().UTC().Format(time.RFC3339)
	query := `
		INSERT INTO registrations (id, metadata_json, status, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			metadata_json = excluded.metadata_json,
			status        = excluded.status,
			updated_at    = excluded.updated_at;
	`
	_, err := r.db.Exec(query, reg.ID, reg.MetadataJSON, reg.Status, now)
	if err != nil {
		return mapRegistrationError(err)
	}

	return nil
}

func (r *RegistrationRepository) FindByID(id string) (*Registration, error) {
	if strings.TrimSpace(id) == "" {
		return nil, ErrInvalidArgument
	}

	query := `SELECT id, metadata_json, status, created_at, updated_at FROM registrations WHERE id = ?;`
	row := r.db.QueryRow(query, id)

	var reg Registration
	err := row.Scan(&reg.ID, &reg.MetadataJSON, &reg.Status, &reg.CreatedAt, &reg.UpdatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("storage: failed to find registration %s: %w", id, err)
	}

	return &reg, nil
}

func (r *RegistrationRepository) List() ([]*Registration, error) {
	query := `SELECT id, metadata_json, status, created_at, updated_at FROM registrations ORDER BY created_at ASC;`
	rows, err := r.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("storage: failed to list registrations: %w", err)
	}
	defer rows.Close()

	regs := []*Registration{}
	for rows.Next() {
		var reg Registration
		if err := rows.Scan(&reg.ID, &reg.MetadataJSON, &reg.Status, &reg.CreatedAt, &reg.UpdatedAt); err != nil {
			return nil, fmt.Errorf("storage: failed to scan registration row: %w", err)
		}
		regs = append(regs, &reg)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storage: failed to iterate over registration rows: %w", err)
	}

	return regs, nil
}

func (r *RegistrationRepository) Delete(id string) error {
	if strings.TrimSpace(id) == "" {
		return ErrInvalidArgument
	}

	query := `DELETE FROM registrations WHERE id = ?;`
	_, err := r.db.Exec(query, id)
	if err != nil {
		return mapRegistrationError(err)
	}

	return nil
}

func mapRegistrationError(err error) error {
	techErr := translateSQLiteError(err)
	switch {
	case errors.Is(techErr, ErrUniqueViolation):
		return ErrAlreadyExists
	case errors.Is(techErr, ErrForeignKeyViolation):
		return ErrDeleteRestricted
	default:
		return techErr
	}
}

package storage

import (
	"database/sql"
	"errors"
	"fmt"
)

type MigrationEngine struct {
	db *sql.DB
}

func NewMigrationEngine(db *sql.DB) (*MigrationEngine, error) {
	if db == nil {
		return nil, ErrNilDatabase
	}
	return &MigrationEngine{db: db}, nil
}

func (m *MigrationEngine) Run() error {
	version, err := m.CurrentVersion()
	if err != nil {
		return fmt.Errorf("storage: failed to read schema version: %w", err)
	}

	if version >= 1 {
		return nil
	}

	if err := m.applyV1(); err != nil {
		return err
	}

	return nil
}

func (m *MigrationEngine) CurrentVersion() (int, error) {
	var version int
	if err := m.db.QueryRow("PRAGMA user_version;").Scan(&version); err != nil {
		return 0, fmt.Errorf("storage: failed to query user_version: %w", err)
	}
	return version, nil
}

func (m *MigrationEngine) applyV1() error {
	tx, err := m.db.Begin()
	if err != nil {
		return fmt.Errorf("%w: failed to start v1 migration transaction: %v", ErrMigrationFailed, err)
	}

	stmts := append(migrationV1DDLs, "PRAGMA user_version = 1;")

	for _, stmt := range stmts {
		if _, err := tx.Exec(stmt); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("%w: failed to execute DDL (%s): %v", ErrMigrationFailed, stmt[:min(len(stmt), 60)], err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: failed to commit v1 migration transaction: %v", ErrMigrationFailed, err)
	}

	return nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

var _ = errors.Is(fmt.Errorf("%w", ErrMigrationFailed), ErrMigrationFailed)

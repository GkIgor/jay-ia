package storage

import (
	"database/sql"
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

	for i, statements := range [][]string{migrationV1DDLs, migrationV2DDLs, migrationV3DDLs, migrationV4DDLs} {
		next := i + 1
		if next > version {
			if err := m.apply(next, statements); err != nil {
				return err
			}
		}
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

func (m *MigrationEngine) apply(version int, statements []string) error {
	tx, err := m.db.Begin()
	if err != nil {
		return fmt.Errorf("%w: failed to start v%d migration: %w", ErrMigrationFailed, version, err)
	}
	defer tx.Rollback()

	for _, stmt := range statements {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("%w: failed to execute v%d DDL: %w", ErrMigrationFailed, version, err)
		}
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d;", version)); err != nil {
		return fmt.Errorf("%w: failed to record v%d migration: %w", ErrMigrationFailed, version, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: failed to commit v1 migration transaction: %v", ErrMigrationFailed, err)
	}

	return nil
}

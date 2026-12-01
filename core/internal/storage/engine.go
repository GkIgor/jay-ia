package storage

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

type Config struct {
	DatabasePath  string
	BusyTimeoutMs int
}

type StorageEngine struct {
	db     *sql.DB
	config Config
}

func NewStorageEngine(config Config) (*StorageEngine, error) {
	if strings.TrimSpace(config.DatabasePath) == "" {
		return nil, ErrInvalidConfig
	}

	if config.BusyTimeoutMs <= 0 {
		config.BusyTimeoutMs = 5000
	}

	return &StorageEngine{
		config: config,
	}, nil
}

func (e *StorageEngine) Open() error {
	if e.db != nil {
		return nil
	}

	path := e.config.DatabasePath

	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		dir := filepath.Dir(path)
		if dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0700); err != nil {
				return fmt.Errorf("%w: failed to create database directory %s: %v", ErrStorageInitialization, dir, err)
			}
		}
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrStorageInitialization, err)
	}

	pragmas := []string{
		"PRAGMA foreign_keys = ON;",
		fmt.Sprintf("PRAGMA busy_timeout = %d;", e.config.BusyTimeoutMs),
		"PRAGMA synchronous = NORMAL;",
		"PRAGMA journal_mode = WAL;",
	}

	for _, pragma := range pragmas {
		if _, err := db.Exec(pragma); err != nil {
			_ = db.Close()
			return fmt.Errorf("%w (%s): %v", ErrPragmaFailed, pragma, err)
		}
	}

	e.db = db
	return nil
}

func (e *StorageEngine) Close() error {
	if e.db == nil {
		return nil
	}

	err := e.db.Close()
	e.db = nil
	if err != nil {
		return fmt.Errorf("storage: failed to close database: %w", err)
	}

	return nil
}

func (e *StorageEngine) DB() *sql.DB {
	return e.db
}
